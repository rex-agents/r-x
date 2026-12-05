package rux

// End to end: a review registered from a thread whose dev server runs in its guest, reached the
// way the authority reaches it (a tunnel to the guest's loopback), through the review host's
// tailnet listener, the ?next= redirect included. And what happens when the tunnel goes bad:
// it dies and its local port becomes another program's, or its ssh stays up with nothing
// behind it. Those used to leave reviewers on a page that never loaded, with no request ever
// reaching the guest.

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/review"
)

// devGuest is a dev server on the guest's loopback only, and the paths it was asked for. Like
// many dev servers it handles one request at a time when serial is set (a busy single-threaded
// server doesn't answer anything else until it's done). POST /slow takes slow to answer;
// GET /sse streams events, one every 200ms.
type devGuest struct {
	srv    *httptest.Server
	mu     sync.Mutex
	paths  []string
	serial bool
	slow   time.Duration
	busy   sync.Mutex
}

func newDevGuest(t *testing.T) *devGuest {
	g := &devGuest{}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.paths = append(g.paths, r.URL.Path)
		serial, slow := g.serial, g.slow
		g.mu.Unlock()
		if serial {
			g.busy.Lock()
			defer g.busy.Unlock()
		}
		switch r.URL.Path {
		case "/slow":
			io.Copy(io.Discard, r.Body)
			time.Sleep(slow)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"ok":true}`)
			return
		case "/sse":
			w.Header().Set("Content-Type", "text/event-stream")
			for i := 0; i < 5; i++ {
				fmt.Fprintf(w, "data: %d\n\n", i)
				w.(http.Flusher).Flush()
				time.Sleep(200 * time.Millisecond)
			}
			return
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<html><body><h1>guest app at "+r.URL.Path+"</h1></body></html>")
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *devGuest) port() int {
	u, _ := url.Parse(g.srv.URL)
	p, _ := strconv.Atoi(u.Port())
	return p
}

func (g *devGuest) saw(path string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, p := range g.paths {
		if p == path {
			return true
		}
	}
	return false
}

// fakeForward is what an ssh -L tunnel is to the review host: a local listener that forwards
// each connection to the guest. A dead one still accepts connections, like an ssh whose
// connection to the guest is gone, but nothing comes back.
type fakeForward struct {
	ln    net.Listener
	to    string
	dead  bool
	mu    sync.Mutex
	conns []net.Conn
}

// kill is ssh -O exit: the listener and every connection through it go.
func (f *fakeForward) kill() {
	f.ln.Close()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conns {
		c.Close()
	}
}

func startForward(t *testing.T, addr, to string) *fakeForward {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0") // the old port is taken: move, like rox
		if err != nil {
			t.Fatal(err)
		}
	}
	f := &fakeForward{ln: ln, to: to}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			dead := f.dead
			f.conns = append(f.conns, c)
			f.mu.Unlock()
			if dead {
				go func() { time.Sleep(time.Minute); c.Close() }()
				continue
			}
			go func() {
				defer c.Close()
				up, err := net.Dial("tcp", f.to)
				if err != nil {
					return // ssh closes the channel when nothing listens in the guest
				}
				defer up.Close()
				go io.Copy(up, c)
				io.Copy(c, up)
			}()
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return f
}

func (f *fakeForward) port() int { return f.ln.Addr().(*net.TCPAddr).Port }

// tunnelRig is a review rig whose "rox tunnel" is a fakeForward to a devGuest.
type tunnelRig struct {
	*reviewRig
	guest      *devGuest
	fwd        *fakeForward
	roxThinks  bool // rox believes the current forward is up (its ssh -O check passes)
	opens      int
	closes     int
	tailnetURL string
}

func newTunnelRig(t *testing.T) *tunnelRig {
	rig := &tunnelRig{reviewRig: newReviewRig(t), guest: newDevGuest(t)}
	h := rig.s.reviews
	h.openTunnel = func(guest string, port int) (int, error) {
		rig.opens++
		if port != 7820 || guest != "rv-x-0123456789ab" {
			t.Errorf("tunnel to %s:%d", guest, port)
		}
		if rig.fwd != nil && rig.roxThinks {
			return rig.fwd.port(), nil
		}
		addr := "127.0.0.1:0"
		if rig.fwd != nil {
			addr = rig.fwd.ln.Addr().String() // rox tries the tunnel's old port first
		}
		rig.fwd, rig.roxThinks = startForward(t, addr, rig.guest.srv.Listener.Addr().String()), true
		return rig.fwd.port(), nil
	}
	h.findTunnel = func(guest string, port int) (int, bool, error) {
		if rig.fwd == nil {
			return 0, false, nil
		}
		return rig.fwd.port(), rig.roxThinks, nil
	}
	h.closeTunnel = func(string, int) error {
		rig.closes++
		if rig.fwd != nil && rig.roxThinks {
			rig.fwd.kill()
		}
		rig.roxThinks = false
		return nil
	}
	// The guest's port 7820 is the fake guest's.
	rig.tailnetURL = rig.tailnet.URL
	return rig
}

// register starts a review of port 7820 as rux review in the guest would.
func (rig *tunnelRig) register(t *testing.T) (reviewView, error) {
	t.Helper()
	t.Setenv("RUX_UI_URL", rig.app.URL+"/ui?thread=t1")
	t.Setenv("RUX_CRED_TOKEN", "tok")
	var v reviewView
	err := reviewRequest("POST", "", map[string]any{"port": 7820, "path": "/next/", "title": "Next"}, &v)
	return v, err
}

// open follows a review link the way a reviewer's browser on the tailnet does.
func (rig *tunnelRig) open(t *testing.T, c *http.Client, link string) (int, string, string) {
	t.Helper()
	u := strings.Replace(link, "https://mac.tail1.ts.net:8443", rig.tailnetURL, 1)
	return rig.get(t, c, u)
}

func (rig *tunnelRig) get(t *testing.T, c *http.Client, u string) (int, string, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("Tailscale-User-Login", "me@x.com")
	req.Header.Set("Accept", "text/html")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", u, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Request.URL.Path, string(b)
}

// The guest's port 7820 is really the fake guest's port: the forward goes there whatever port
// the review names, as ssh -L 127.0.0.1:LOCAL:127.0.0.1:7820 would.

func TestReviewLinkReachesGuestThroughTunnel(t *testing.T) {
	rig := newTunnelRig(t)
	v, err := rig.register(t)
	if err != nil {
		t.Fatal(err)
	}
	if v.Placement != placementTunnel || rig.opens != 1 || !strings.Contains(v.URL, "/__review/t/"+v.ID+"?next=%2Fnext%2F") {
		t.Fatalf("registered %+v after %d opens", v, rig.opens)
	}
	if !rig.guest.saw("/__rux_review_probe") {
		t.Error("registration didn't check the port through the tunnel")
	}
	code, path, body := rig.open(t, jarClient(), v.URL)
	if code != 200 || path != "/next/" || !strings.Contains(body, "guest app at /next/") || !strings.Contains(body, "/__review/overlay.js") {
		t.Fatalf("review link: %d %s %q", code, path, body)
	}
	if !rig.guest.saw("/next/") {
		t.Error("the guest never got the request")
	}
}

func TestReviewStaleTunnelPortTakenIsReopened(t *testing.T) {
	rig := newTunnelRig(t)
	v, err := rig.register(t)
	if err != nil {
		t.Fatal(err)
	}
	c := jarClient()
	if code, _, _ := rig.open(t, c, v.URL); code != 200 {
		t.Fatal(code)
	}
	// The tunnel's ssh dies (the guest slept, rux restarted…) and another program takes its port.
	old := rig.fwd.ln.Addr().String()
	rig.fwd.ln.Close()
	rig.roxThinks = false
	var otherHits int
	other := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHits++
		io.WriteString(w, "<html><body>someone else's app</body></html>")
	})}
	ln, err := net.Listen("tcp", old)
	if err != nil {
		t.Skipf("couldn't take the old port: %v", err)
	}
	go other.Serve(ln)
	t.Cleanup(func() { other.Close() })
	// No request has failed; the trust window just passed. rox's record says the ssh is gone.
	rig.s.reviews.mu.Lock()
	rig.s.reviews.reach[v.ID].checked = time.Time{}
	rig.s.reviews.mu.Unlock()
	code, _, body := rig.get(t, c, rig.tailnetURL+"/next/")
	if code != 200 || !strings.Contains(body, "guest app at /next/") || otherHits != 0 {
		t.Fatalf("after the port was taken: %d %q (other app hit %d times)", code, body, otherHits)
	}
	if rig.fwd.ln.Addr().String() == old {
		t.Error("the tunnel didn't move off the taken port")
	}
}

func TestReviewDeadTunnelIsReopenedNotHung(t *testing.T) {
	defer func(d time.Duration) { probeTimeout = d }(probeTimeout)
	probeTimeout = 300 * time.Millisecond
	rig := newTunnelRig(t)
	v, err := rig.register(t)
	if err != nil {
		t.Fatal(err)
	}
	c := jarClient()
	if code, _, _ := rig.open(t, c, v.URL); code != 200 {
		t.Fatal(code)
	}
	// ssh is still up as far as rox can tell, but nothing comes back through it.
	rig.fwd.mu.Lock()
	rig.fwd.dead = true
	rig.fwd.mu.Unlock()
	rig.s.reviews.mu.Lock()
	rig.s.reviews.reach[v.ID].valid = false
	rig.s.reviews.mu.Unlock()
	opens, closes := rig.opens, rig.closes
	start := time.Now()
	code, _, body := rig.get(t, c, rig.tailnetURL+"/next/")
	if code != 200 || !strings.Contains(body, "guest app at /next/") {
		t.Fatalf("through a dead tunnel: %d %q", code, body)
	}
	if rig.closes != closes+1 || rig.opens < opens+2 || time.Since(start) > 10*time.Second {
		t.Errorf("closes %d→%d opens %d→%d in %s", closes, rig.closes, opens, rig.opens, time.Since(start))
	}
}

func TestReviewUnreachablePortIsReportedAtRegistration(t *testing.T) {
	rig := newTunnelRig(t)
	rig.guest.srv.Close() // nothing listens on the port in the guest
	_, err := rig.register(t)
	if err == nil || !strings.Contains(err.Error(), "can't reach port 7820 in guest rv-x-0123456789ab") ||
		!strings.Contains(err.Error(), "no link was made") {
		t.Fatalf("registration: %v", err)
	}
}

func TestReviewPageSaysWhyAppIsUnreachable(t *testing.T) {
	rig := newTunnelRig(t)
	v, err := rig.register(t)
	if err != nil {
		t.Fatal(err)
	}
	c := jarClient()
	if code, _, _ := rig.open(t, c, v.URL); code != 200 {
		t.Fatal(code)
	}
	rig.guest.srv.CloseClientConnections()
	rig.guest.srv.Listener.Close() // the dev server stops
	rig.s.reviews.mu.Lock()
	rig.s.reviews.reach[v.ID].valid = false
	rig.s.reviews.mu.Unlock()
	code, _, body := rig.get(t, c, rig.tailnetURL+"/next/")
	if code != http.StatusBadGateway || !strings.Contains(body, "can&#39;t reach port 7820 in guest rv-x-0123456789ab") ||
		!strings.Contains(body, `http-equiv="refresh"`) {
		t.Fatalf("page: %d %q", code, body)
	}
}

// A request that gets no answer through the proxy ends with a page saying so, not a tab that
// loads forever.
func TestReviewProxyTimesOut(t *testing.T) {
	defer func(d time.Duration) { review.ProxyHeaderTimeout = d }(review.ProxyHeaderTimeout)
	review.ProxyHeaderTimeout = 300 * time.Millisecond
	rig := newTunnelRig(t)
	host := httptest.NewServer(&review.Host{Mode: review.Tailnet, Reviews: rig.s.reviews})
	t.Cleanup(host.Close)
	rig.tailnetURL = host.URL
	v, err := rig.register(t)
	if err != nil {
		t.Fatal(err)
	}
	c := jarClient()
	if code, _, _ := rig.open(t, c, v.URL); code != 200 {
		t.Fatal(code)
	}
	rig.fwd.mu.Lock()
	rig.fwd.dead = true // the reach check is still fresh, so the proxy finds out first
	rig.fwd.mu.Unlock()
	rig.guest.srv.CloseClientConnections() // the proxy's kept connection went with the old ssh
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", host.URL+"/next/", nil)
	req.Header.Set("Tailscale-User-Login", "me@x.com")
	req.Header.Set("Accept", "text/html")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("hung: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(string(b), "The app on port 7820 in guest rv-x-0123456789ab sent no response within 300ms, the review host&#39;s limit for one request") {
		t.Fatalf("%d %q", resp.StatusCode, b)
	}
	// The next request checks the tunnel again rather than trusting it.
	rig.s.reviews.mu.Lock()
	valid := rig.s.reviews.reach[v.ID].valid
	rig.s.reviews.mu.Unlock()
	if valid {
		t.Error("a failed request didn't make the next one check the tunnel")
	}
}

// post sends a POST through the review host as the reviewer's page would.
func (rig *tunnelRig) post(t *testing.T, c *http.Client, u, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", u, strings.NewReader(body))
	req.Header.Set("Tailscale-User-Login", "me@x.com")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", u, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// A long request through a review isn't cut off by the review host checking its tunnel while
// it runs, even when the dev server is too busy with it to answer the check.
func TestReviewLongRequestSurvivesTunnelChecks(t *testing.T) {
	defer func(a, b time.Duration) { reachTrust, probeTimeout = a, b }(reachTrust, probeTimeout)
	reachTrust, probeTimeout = 50*time.Millisecond, 300*time.Millisecond
	rig := newTunnelRig(t)
	v, err := rig.register(t)
	if err != nil {
		t.Fatal(err)
	}
	c := jarClient()
	if code, _, _ := rig.open(t, c, v.URL); code != 200 {
		t.Fatal(code)
	}
	rig.guest.mu.Lock()
	rig.guest.serial, rig.guest.slow = true, 2*time.Second
	rig.guest.mu.Unlock()
	closes := rig.closes
	done := make(chan string, 1)
	go func() {
		req, _ := http.NewRequest("POST", rig.tailnetURL+"/slow", strings.NewReader(`{"q":1}`))
		req.Header.Set("Tailscale-User-Login", "me@x.com")
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.Do(req)
		if err != nil {
			done <- err.Error()
			return
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		done <- strconv.Itoa(resp.StatusCode) + " " + string(b)
	}()
	// While it runs, the page makes other requests (another tab, a poll, an asset).
	for i := 0; i < 3; i++ {
		time.Sleep(400 * time.Millisecond)
		go func() {
			req, _ := http.NewRequest("GET", rig.tailnetURL+"/next/", nil)
			req.Header.Set("Tailscale-User-Login", "me@x.com")
			if resp, err := jarClientWith(c).Do(req); err == nil {
				resp.Body.Close()
			}
		}()
	}
	select {
	case got := <-done:
		if got != `200 {"ok":true}` {
			t.Fatalf("long POST: %s", got)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("long POST hung")
	}
	if rig.closes != closes {
		t.Errorf("the tunnel was torn down %d times under a running request", rig.closes-closes)
	}
}

// jarClientWith is another client sharing c's cookies (another tab).
func jarClientWith(c *http.Client) *http.Client { return &http.Client{Jar: c.Jar} }

// Server-sent events come through as they're sent, not when the stream ends.
func TestReviewStreamsServerSentEvents(t *testing.T) {
	rig := newTunnelRig(t)
	v, err := rig.register(t)
	if err != nil {
		t.Fatal(err)
	}
	c := jarClient()
	if code, _, _ := rig.open(t, c, v.URL); code != 200 {
		t.Fatal(code)
	}
	req, _ := http.NewRequest("GET", rig.tailnetURL+"/sse", nil)
	req.Header.Set("Tailscale-User-Login", "me@x.com")
	req.Header.Set("Accept", "text/event-stream")
	start := time.Now()
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	line, err := bufio.NewReader(resp.Body).ReadString('\n')
	if err != nil || line != "data: 0\n" || time.Since(start) > 600*time.Millisecond {
		t.Fatalf("first event %q %v after %s (the stream takes 1s)", line, err, time.Since(start))
	}
}
