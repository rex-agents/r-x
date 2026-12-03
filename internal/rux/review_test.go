package rux

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/review"
	"github.com/rex-agents/r-x/internal/sim"
)

type reviewRig struct {
	s       *server
	th      *thread
	runner  *httptest.Server
	app     *httptest.Server
	tailnet *httptest.Server
	public  *httptest.Server
	dev     *httptest.Server
	tunnels []string
	closed  []string
	// simTokenReads counts reads of a guest's rox-simd launch token.
	simTokenReads atomic.Int32
}

func newReviewRig(t *testing.T) *reviewRig {
	t.Helper()
	s, th, runner := testServer(t)
	rig := &reviewRig{s: s, th: th, runner: runner}
	rig.dev = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<html><body><h1>Shop</h1></body></html>")
	}))
	t.Cleanup(rig.dev.Close)
	devURL, _ := url.Parse(rig.dev.URL)
	devPort, _ := strconv.Atoi(devURL.Port())
	h, err := newReviewHub(s)
	if err != nil {
		t.Fatal(err)
	}
	h.openTunnel = func(guest string, port int) (int, error) {
		rig.tunnels = append(rig.tunnels, guest+":"+strconv.Itoa(port))
		return devPort, nil // the "tunnel" reaches the dev server
	}
	h.closeTunnel = func(guest string, port int) error {
		rig.closed = append(rig.closed, guest+":"+strconv.Itoa(port))
		return nil
	}
	h.guestSimToken = func(_ context.Context, guest string) (string, error) {
		rig.simTokenReads.Add(1)
		return sim.ReadToken() // the guest's token file is fakeSimd's
	}
	h.serveLocal = func(public bool, candidates []int, local int) (int, string, error) {
		if public {
			return 10000, "https://mac.tail1.ts.net:10000/", nil
		}
		return 8443, "https://mac.tail1.ts.net:8443/", nil
	}
	s.reviews = h
	rig.tailnet = httptest.NewServer(&review.Host{Mode: review.Tailnet, Reviews: h, Shots: h})
	rig.public = httptest.NewServer(&review.Host{Mode: review.Public, Reviews: h, Sessions: h.links})
	t.Cleanup(rig.tailnet.Close)
	t.Cleanup(rig.public.Close)
	h.tailnet.addr, h.public.addr = "127.0.0.1:7702", "127.0.0.1:7703"

	mux := http.NewServeMux()
	mux.HandleFunc("POST /review", s.handleReviewStart)
	mux.HandleFunc("GET /review", s.handleReviewList)
	mux.HandleFunc("DELETE /review/{rid}", s.handleReviewStop)
	mux.HandleFunc("POST /review/{rid}/again", s.handleReviewAgain)
	mux.HandleFunc("GET /api/threads/{id}/reviews", s.handleThreadReviews)
	mux.HandleFunc("DELETE /api/threads/{id}/reviews/{rid}", s.handleReviewStop)
	mux.HandleFunc("POST /api/threads/{id}/reviews/{rid}/links", s.handleReviewLinkCreate)
	mux.HandleFunc("DELETE /api/threads/{id}/reviews/{rid}/links/{lid}", s.handleReviewLinkRevoke)
	mux.HandleFunc("PATCH /api/threads/{id}/review-notes/{nid}", s.handleReviewNoteStatus)
	mux.HandleFunc("POST /api/threads/{id}/review-notes/send", s.handleReviewSend)
	rig.app = httptest.NewServer(mux)
	t.Cleanup(rig.app.Close)
	return rig
}

func rcall(t *testing.T, c *http.Client, method, u string, headers map[string]string, body string, out any) int {
	t.Helper()
	req, _ := http.NewRequest(method, u, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("%s %s: %d %s", method, u, resp.StatusCode, data)
		}
	}
	return resp.StatusCode
}

func jarClient() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

var agent = map[string]string{"Authorization": "Bearer tok"}

func (rig *reviewRig) events(kind string) []map[string]any {
	rig.th.mu.Lock()
	defer rig.th.mu.Unlock()
	var out []map[string]any
	for _, l := range rig.th.events {
		var se storedEvent
		json.Unmarshal(l, &se)
		var e map[string]any
		json.Unmarshal(se.Ev, &e)
		if e["type"] == kind {
			out = append(out, e)
		}
	}
	return out
}

func TestReviewFlow(t *testing.T) {
	rig := newReviewRig(t)
	c := http.DefaultClient
	// The agent starts a review of port 5173 in its guest.
	var v reviewView
	if code := rcall(t, c, "POST", rig.app.URL+"/review?thread=t1", map[string]string{"Authorization": "Bearer wrong"}, `{"port":5173}`, nil); code != 403 {
		t.Fatalf("bad token: %d", code)
	}
	if code := rcall(t, c, "POST", rig.app.URL+"/review?thread=t1", agent, `{"port":5173,"title":"Checkout","path":"/cart"}`, &v); code != 201 {
		t.Fatalf("start: %d %+v", code, v)
	}
	if v.Placement != "tunnel" || len(rig.tunnels) != 1 || rig.tunnels[0] != "rv-x-0123456789ab:5173" {
		t.Fatalf("placement %+v tunnels %v", v, rig.tunnels)
	}
	if v.URL != "https://mac.tail1.ts.net:8443/__review/t/"+v.ID+"?next=%2Fcart" {
		t.Fatalf("url %q", v.URL)
	}
	// Starting again for the same port updates the review instead of making another.
	var v2 reviewView
	rcall(t, c, "POST", rig.app.URL+"/review?thread=t1", agent, `{"port":5173,"title":"Checkout v2"}`, &v2)
	if v2.ID != v.ID || v2.Title != "Checkout v2" {
		t.Fatalf("restart made %+v", v2)
	}
	if len(rig.events("rux_review")) != 2 {
		t.Errorf("rux_review events %v", rig.events("rux_review"))
	}

	// A tailnet reviewer opens it and leaves a note.
	sam := map[string]string{"Tailscale-User-Login": "sam@example.com", "Tailscale-User-Name": "Sam"}
	reviewer := jarClient()
	enter := rig.tailnet.URL + review.Prefix + "t/" + v.ID + "?next=/cart"
	if code := rcall(t, reviewer, "GET", enter, sam, "", nil); code != 200 {
		t.Fatalf("enter: %d", code)
	}
	var created map[string]any
	if code := rcall(t, reviewer, "POST", rig.tailnet.URL+review.Prefix+"feedback", sam, `{"kind":"note","comment":"Make the total bigger","url":"https://x/cart"}`, &created); code != 201 {
		t.Fatalf("note: %d %v", code, created)
	}
	rcall(t, reviewer, "POST", rig.tailnet.URL+review.Prefix+"feedback", sam, `{"kind":"note","comment":"typo in footer"}`, nil)
	evs := rig.events("rux_review_note")
	if len(evs) != 2 || evs[0]["text"] != "Sam: Make the total bigger" || evs[0]["verified"] != true {
		t.Fatalf("note events %v", evs)
	}
	m := rig.th.view()
	if n := pushNoteFor(&m, mustEv(t, rig, "rux_review_note"), "", ""); n == nil || !strings.Contains(n.Body, "Sam: typo in footer") {
		t.Errorf("push for a note: %+v", n)
	}

	// The developer sees the queue.
	var q struct {
		Reviews []reviewView
		Notes   []review.Feedback
	}
	rcall(t, c, "GET", rig.app.URL+"/api/threads/t1/reviews", nil, "", &q)
	if len(q.Reviews) != 1 || len(q.Notes) != 2 || q.Reviews[0].Counts["new"] != 2 {
		t.Fatalf("queue %+v", q)
	}
	// Dismiss the second, send the first with a word of their own.
	if code := rcall(t, c, "PATCH", rig.app.URL+"/api/threads/t1/review-notes/"+q.Notes[1].ID, nil, `{"status":"dismissed"}`, nil); code != 200 {
		t.Fatalf("dismiss: %d", code)
	}
	if code := rcall(t, c, "PATCH", rig.app.URL+"/api/threads/t1/review-notes/"+q.Notes[1].ID, nil, `{"status":"sent"}`, nil); code != 400 {
		t.Errorf("PATCH to sent: %d", code)
	}
	fr := dialRunner(t, rig.runner, true)
	drainPrompt(t, fr)
	if code := rcall(t, c, "POST", rig.app.URL+"/api/threads/t1/review-notes/send", nil, `{"notes":["`+q.Notes[0].ID+`"],"text":"Please do this first."}`, nil); code != 202 {
		t.Fatalf("send: %d", code)
	}
	select {
	case msg := <-fr.user:
		for _, want := range []string{"The developer sent you 1 note from the review \"Checkout v2\"", "Please do this first.", "Make the total bigger", "Sam (verified on the tailnet)"} {
			if !strings.Contains(msg.Text, want) {
				t.Errorf("message lacks %q:\n%s", want, msg.Text)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the agent got no message")
	}
	// Reviewers see the dismissed note gone.
	var seen []review.Feedback
	rcall(t, reviewer, "GET", rig.tailnet.URL+review.Prefix+"feedback", sam, "", &seen)
	if len(seen) != 1 || seen[0].Status != review.StatusSent {
		t.Fatalf("reviewer sees %+v", seen)
	}

	// The agent made the change: a new round, and sent notes are done.
	var again reviewView
	if code := rcall(t, c, "POST", rig.app.URL+"/review/"+v.ID+"/again?thread=t1", agent, "", &again); code != 200 || again.Round != 1 {
		t.Fatalf("again: %d %+v", code, again)
	}
	rcall(t, c, "GET", rig.app.URL+"/api/threads/t1/reviews", nil, "", &q)
	if q.Notes[0].Status != review.StatusDone {
		t.Errorf("after again: %+v", q.Notes[0])
	}

	// A public reviewer link, claimed on the public listener.
	var link struct {
		URL  string
		Link review.LinkView
	}
	if code := rcall(t, c, "POST", rig.app.URL+"/api/threads/t1/reviews/"+v.ID+"/links", nil, `{"name":"Pat"}`, &link); code != 201 {
		t.Fatalf("link: %d", code)
	}
	if !strings.HasPrefix(link.URL, "https://mac.tail1.ts.net:10000/__review/r/") || link.Link.MaxDevices != 1 {
		t.Fatalf("link %+v", link)
	}
	token := strings.TrimPrefix(link.URL, "https://mac.tail1.ts.net:10000/__review/r/")
	pat := jarClient()
	if code := rcall(t, pat, "POST", rig.public.URL+review.Prefix+"r/"+token+"/claim", nil, "{}", nil); code != 200 {
		t.Fatalf("claim: %d", code)
	}
	rcall(t, pat, "POST", rig.public.URL+review.Prefix+"feedback", nil, `{"kind":"note","comment":"from Pat"}`, nil)
	if evs := rig.events("rux_review_note"); evs[len(evs)-1]["text"] != "Pat: from Pat" || evs[len(evs)-1]["verified"] != false {
		t.Errorf("Pat's note %v", evs[len(evs)-1])
	}
	if code := rcall(t, c, "DELETE", rig.app.URL+"/api/threads/t1/reviews/"+v.ID+"/links/"+link.Link.ID, nil, "", nil); code != 200 {
		t.Fatalf("revoke: %d", code)
	}
	if code := rcall(t, pat, "GET", rig.public.URL+"/", nil, "", nil); code != 401 {
		t.Errorf("revoked link still works: %d", code)
	}

	// The agent stops the review: its tunnel closes and the link stops working.
	if code := rcall(t, c, "DELETE", rig.app.URL+"/review/"+v.ID+"?thread=t1", agent, "", nil); code != 200 {
		t.Fatalf("stop: %d", code)
	}
	if len(rig.closed) != 1 {
		t.Errorf("tunnels closed %v", rig.closed)
	}
	if code := rcall(t, reviewer, "GET", rig.tailnet.URL+"/", sam, "", nil); code != 401 {
		t.Errorf("stopped review still serves: %d", code)
	}
}

func mustEv(t *testing.T, rig *reviewRig, kind string) json.RawMessage {
	t.Helper()
	evs := rig.events(kind)
	b, _ := json.Marshal(evs[len(evs)-1])
	return b
}

// drainPrompt takes the thread's first prompt off the fake runner.
func drainPrompt(t *testing.T, fr *fakeRunner) {
	t.Helper()
	select {
	case <-fr.user:
	case <-time.After(5 * time.Second):
		t.Fatal("no prompt")
	}
}

func TestReviewUpstreamPlacement(t *testing.T) {
	rig := newReviewRig(t)
	h := rig.s.reviews
	var v reviewView
	rcall(t, http.DefaultClient, "POST", rig.app.URL+"/review?thread=t1", agent, `{"port":5173}`, &v)
	// An asleep thread is woken, and the reviewer waits.
	rig.th.mu.Lock()
	rig.th.meta.Status = "asleep"
	rig.th.mu.Unlock()
	rig.s.roxBin = "/nonexistent/rox"
	if _, err := h.Upstream(context.Background(), v.ID); !errors.Is(err, review.ErrWaking) {
		t.Errorf("asleep: %v", err)
	}
	// A thread on this host is proxied straight to its port, without a tunnel.
	host, err := openThread(rig.s.dataDir+"/threads/t2", &threadMeta{ID: "t2", Token: "tok2", Status: "idle", Backend: "local"})
	if err != nil {
		t.Fatal(err)
	}
	rig.s.threads["t2"] = host
	tunnels := len(rig.tunnels)
	var hv reviewView
	rcall(t, http.DefaultClient, "POST", rig.app.URL+"/review?thread=t2", map[string]string{"Authorization": "Bearer tok2"}, `{"port":3000}`, &hv)
	u, err := h.Upstream(context.Background(), hv.ID)
	if hv.Placement != "host" || err != nil || u.Host != "127.0.0.1:3000" || len(rig.tunnels) != tunnels {
		t.Errorf("host placement %+v %v %v", hv, u, err)
	}
}

func TestReviewTailscaleFailureIsReported(t *testing.T) {
	rig := newReviewRig(t)
	h := rig.s.reviews
	h.serveLocal = func(public bool, _ []int, _ int) (int, string, error) {
		return 0, "", errors.New("Tailscale isn't running")
	}
	var v reviewView
	rcall(t, http.DefaultClient, "POST", rig.app.URL+"/review?thread=t1", agent, `{"port":5173}`, &v)
	if v.URL != "" || !strings.Contains(v.URLError, "Tailscale isn't running") {
		t.Errorf("view %+v", v)
	}
	var out map[string]string
	if code := rcall(t, http.DefaultClient, "POST", rig.app.URL+"/api/threads/t1/reviews/"+v.ID+"/links", nil, `{"name":"Pat"}`, &out); code != http.StatusBadGateway || !strings.Contains(out["error"], "Funnel") {
		t.Errorf("link without funnel: %d %v", code, out)
	}
}

func TestReviewAllow(t *testing.T) {
	s := &server{allowUser: "me@x.com"}
	if f := s.reviewAllow(""); f == nil || !f("ME@x.com") || f("sam@x.com") {
		t.Error("default should be --allow-user")
	}
	if f := s.reviewAllow("tailnet"); f != nil {
		t.Error("tailnet should allow everyone")
	}
	if f := s.reviewAllow("a@x.com, b@x.com"); !f("b@x.com") || f("me@x.com") {
		t.Error("list")
	}
}

func TestParseDevURL(t *testing.T) {
	for in, want := range map[string]string{
		"http://localhost:5173/shop?x=1": "5173 /shop?x=1",
		"127.0.0.1:3000":                 "3000 /",
		"https://0.0.0.0:8443/a/b":       "8443 /a/b",
	} {
		p, path, err := parseDevURL(in)
		if err != nil || strconv.Itoa(p)+" "+path != want {
			t.Errorf("%s: %d %s %v", in, p, path, err)
		}
	}
	if _, _, err := parseDevURL("http://localhost/"); err == nil {
		t.Error("no port accepted")
	}
	if m := devURLRe.FindStringSubmatch("  ➜  Local:   http://localhost:5174/\n"); m == nil || m[1] != "5174" {
		t.Errorf("vite banner: %v", m)
	}
}

func TestReviewCLIAgainstAuthority(t *testing.T) {
	rig := newReviewRig(t)
	t.Setenv("RUX_UI_URL", rig.app.URL+"/ui?thread=t1")
	t.Setenv("RUX_CRED_TOKEN", "tok")
	devURL, _ := url.Parse(rig.dev.URL)
	runReview([]string{"--url", "http://localhost:" + devURL.Port() + "/shop", "--title", "Shop"})
	vs := rig.s.reviews.threadViews("t1")
	if len(vs) != 1 || vs[0].Path != "/shop" || vs[0].Title != "Shop" || vs[0].Port == 0 {
		t.Fatalf("after rux review: %+v", vs)
	}
	runReview([]string{"again"})
	runReview([]string{"stop"})
	vs = rig.s.reviews.threadViews("t1")
	if vs[0].Round != 1 || !vs[0].Stopped {
		t.Fatalf("after again and stop: %+v", vs[0])
	}
}

func TestReviewScreenshotsAndRounds(t *testing.T) {
	rig := newReviewRig(t)
	h, c := rig.s.reviews, http.DefaultClient
	png := []byte("\x89PNG\r\n\x1a\nfake")
	type call struct {
		note    review.Feedback
		cookies []*http.Cookie
	}
	calls := make(chan call, 4)
	fail := false
	h.render = func(_ context.Context, f review.Feedback, cookies []*http.Cookie) ([]byte, error) {
		calls <- call{f, cookies}
		if fail {
			return nil, errors.New("chromium crashed")
		}
		return png, nil
	}
	var v reviewView
	rcall(t, c, "POST", rig.app.URL+"/review?thread=t1", agent, `{"port":5173}`, &v)
	sam := map[string]string{"Tailscale-User-Login": "sam@example.com", "Tailscale-User-Name": "Sam", "Cookie": review.AppCookiePrefix(v.ID) + "cart=3; unrelated=1"}
	reviewer := jarClient()
	rcall(t, reviewer, "GET", rig.tailnet.URL+review.Prefix+"t/"+v.ID, sam, "", nil)
	note := func(comment string) {
		t.Helper()
		if code := rcall(t, reviewer, "POST", rig.tailnet.URL+review.Prefix+"feedback", sam,
			`{"kind":"pin","comment":"`+comment+`","url":"https://x/shop","viewport":{"w":390,"h":844,"dpr":3},"scroll":{"x":0,"y":300}}`, nil); code != 201 {
			t.Fatalf("note: %d", code)
		}
	}
	queue := func() (q struct {
		Notes    []review.Feedback
		ShotsOff string `json:"shots_off"`
	}) {
		rcall(t, c, "GET", rig.app.URL+"/api/threads/t1/reviews", nil, "", &q)
		return q
	}
	waitShot := func() map[string]any {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if evs := rig.events("rux_review_shot"); len(evs) > 0 {
				return evs[len(evs)-1]
			}
		}
		t.Fatal("no rux_review_shot event")
		return nil
	}

	note("Make it green")
	got := <-calls
	if got.note.Scroll == nil || got.note.Scroll.Y != 300 || got.note.Review != v.ID || len(got.cookies) != 1 || got.cookies[0].String() != "cart=3" {
		t.Fatalf("render got %+v %v", got.note, got.cookies)
	}
	ev := waitShot()
	q := queue()
	if n := q.Notes[0]; n.Shot != "/api/threads/t1/review-notes/"+n.ID+"/shot" || ev["note"] != n.ID || ev["url"] != nil || n.ShotNote != "" || q.ShotsOff != "" {
		t.Fatalf("note after its screenshot: %+v (%v)", n, ev)
	}

	// Until it's sent, a friend watching the thread can't get to it: it isn't in the events or
	// the shared files, and its own route is the owner's.
	rig.s.allowUser = "me@github"
	if err := rig.s.saveMembers([]member{{Login: "pat@github"}}); err != nil {
		t.Fatal(err)
	}
	rig.s.setShared(rig.th, "pat@github", true)
	routes, _ := rig.s.routes()
	app := rig.s.userOnly(routes)
	get := func(login, path string) (int, string) {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "100.64.0.9:5555" // via tailscale serve
		r.Host = "mac.tail1.ts.net"
		r.Header.Set("Tailscale-User-Login", login)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	shot := q.Notes[0].Shot
	if code, body := get("me@github", shot); code != 200 || body != string(png) {
		t.Fatalf("the owner's screenshot: %d %q", code, body)
	}
	if code, _ := get("pat@github", "/api/threads/t1"); code != 200 {
		t.Fatalf("the friend can't see the shared thread: %d", code)
	}
	if code, body := get("pat@github", shot); code != 403 || strings.Contains(body, string(png)) {
		t.Fatalf("a friend got the screenshot: %d", code)
	}
	if code, body := get("pat@github", "/api/threads/t1/reviews"); code != 403 {
		t.Fatalf("a friend got the queue: %d %s", code, body)
	}
	if code, _ := get("me@github", "/api/threads/t1/review-notes/n-nope/shot"); code != 404 {
		t.Errorf("a missing note's screenshot: %d", code)
	}
	if files, _ := os.ReadDir(rig.th.assetsDir()); len(files) != 0 {
		t.Fatalf("an unsent screenshot is in the shared files: %v", files)
	}

	// The developer sends it: the screenshot goes with the message, as its first image, and is
	// then in the conversation for the friend too.
	fr := dialRunner(t, rig.runner, true)
	drainPrompt(t, fr)
	rcall(t, c, "POST", rig.app.URL+"/api/threads/t1/review-notes/send", nil, `{"notes":["`+q.Notes[0].ID+`"]}`, nil)
	select {
	case msg := <-fr.user:
		if len(msg.Files) != 1 || string(msg.Files[0].Data) != string(png) || msg.Files[0].Mime != "image/png" ||
			!strings.Contains(msg.Text, "Screenshot: image 1 of this message") {
			t.Fatalf("message %q with %d files", msg.Text, len(msg.Files))
		}
		if code, body := get("pat@github", msg.Files[0].URL); code != 200 || body != string(png) {
			t.Errorf("the sent screenshot, for a friend: %d", code)
		}
		if code, _ := get("pat@github", shot); code != 403 {
			t.Errorf("the queue's copy, for a friend, once sent: %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the agent got no message")
	}

	// A failed render leaves the note, saying why there's no picture.
	fail = true
	rig.th.mu.Lock()
	rig.th.events = nil
	rig.th.mu.Unlock()
	note("Footer typo")
	<-calls
	if ev := waitShot(); ev["error"] != "no screenshot: chromium crashed" {
		t.Errorf("failed shot event %v", ev)
	}
	if n := queue().Notes[1]; n.Shot != "" || n.ShotNote != "no screenshot: chromium crashed" || n.Status != review.StatusNew {
		t.Errorf("note after a failed render: %+v", n)
	}

	// The agent made changes: round 2. Reviewers see the sent note done, and new notes are round 2's.
	rcall(t, c, "POST", rig.app.URL+"/review/"+v.ID+"/again?thread=t1", agent, "", nil)
	h.render = nil
	note("Better now")
	var seen []review.Feedback
	rcall(t, reviewer, "GET", rig.tailnet.URL+review.Prefix+"feedback", sam, "", &seen)
	if len(seen) != 3 || seen[0].Status != review.StatusDone || seen[0].Round != 0 || seen[2].Round != 1 || seen[0].Shot != "" {
		t.Fatalf("reviewer sees %+v", seen)
	}
	var me map[string]any
	rcall(t, reviewer, "GET", rig.tailnet.URL+review.Prefix+"me", sam, "", &me)
	if me["round"] != float64(1) {
		t.Errorf("me %v", me)
	}
	if n := queue().Notes[2]; n.ShotNote != "" {
		t.Errorf("no renderer, yet %+v", n)
	}

	// Screenshots still rendering when rux stops are given up on when it starts.
	h.mu.Lock()
	h.recs[0].Notes[2].ShotNote = shotRendering
	h.saveLocked()
	h.mu.Unlock()
	h2, err := newReviewHub(rig.s)
	if err != nil {
		t.Fatal(err)
	}
	if n := h2.recs[0].Notes[2]; n.ShotNote == shotRendering || n.ShotNote == "" {
		t.Errorf("after a restart: %q", n.ShotNote)
	}
}

func TestReviewShotsLimitAndScope(t *testing.T) {
	s, th, _ := testServer(t)
	data := []byte("png")
	var notes []review.Feedback
	for i := 0; i < maxShotsPerSend+2; i++ {
		id := strconv.Itoa(i)
		u, err := storeShot(th, id, data)
		if err != nil {
			t.Fatal(err)
		}
		notes = append(notes, review.Feedback{ID: id, Shot: u})
	}
	notes = append(notes[:1], append([]review.Feedback{{ID: "other", Shot: "/api/threads/t2/review-notes/other/shot"}}, notes[1:]...)...)
	files := s.reviewShots(th, notes)
	if len(files) != maxShotsPerSend {
		t.Fatalf("%d files", len(files))
	}
	if files[0].URL == notes[0].Shot || !strings.HasPrefix(files[0].URL, "/api/threads/t1/assets/") {
		t.Errorf("attached as %q", files[0].URL)
	}
	if notes[1].Shot != "" || notes[len(notes)-1].Shot != "" || notes[0].Shot == "" {
		t.Errorf("shots kept on %+v", notes)
	}
}
