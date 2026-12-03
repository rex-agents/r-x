package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rex-agents/r-x/internal/review"
	"github.com/rex-agents/r-x/internal/sim"
)

// A sim review end to end: rux review --sim in the guest, the authority's tunnel to rox-simd,
// a tailnet reviewer on the device page who taps and pins a note, its screenshot, and the
// message the agent gets.
func TestSimReviewThroughAuthority(t *testing.T) {
	rig := newReviewRig(t)
	simd := fakeSimd(t)
	simURL, _ := url.Parse(simd.URL)
	simPort, _ := strconv.Atoi(simURL.Port())
	h := rig.s.reviews
	h.openTunnel = func(guest string, port int) (int, error) {
		rig.tunnels = append(rig.tunnels, guest+":"+strconv.Itoa(port))
		return simPort, nil // the "tunnel" reaches the fake helper
	}
	t.Setenv("RUX_UI_URL", rig.app.URL+"/ui?thread=t1")
	t.Setenv("RUX_CRED_TOKEN", "tok")

	v, err := startSimReview("iPhone 17 Pro", simPort, "")
	if err != nil {
		t.Fatal(err)
	}
	if v.Kind != "sim" || v.Device != "FAKE-IPHONE-17-PRO" || v.DevName != "iPhone 17 Pro" || !strings.HasPrefix(v.Title, "iPhone 17 Pro · ") || v.URL == "" {
		t.Fatalf("view: %+v", v)
	}
	if rig.simTokenReads.Load() == 0 {
		t.Fatal("the authority checked the guest's rox-simd without reading its launch token")
	}
	if ev := rig.events("rux_review"); len(ev) != 1 || ev[0]["kind"] != "sim" || ev[0]["device_name"] != "iPhone 17 Pro" {
		t.Fatalf("event: %v", ev)
	}
	// Again for the same device is the same review; a shut-down device is refused.
	if v2, err := startSimReview("FAKE-IPHONE-17-PRO", simPort, "Checkout"); err != nil || v2.ID != v.ID || v2.Title != "Checkout" {
		t.Fatalf("again: %+v %v", v2, err)
	}
	if _, err := startSimReview("iPad Air 11-inch (M3)", simPort, ""); err == nil || !strings.Contains(err.Error(), "isn't booted") {
		t.Fatalf("shut-down iPad: %v", err)
	}
	// The authority checks the helper itself, and only takes udids.
	if code := rcall(t, http.DefaultClient, "POST", rig.app.URL+"/review?thread=t1", agent, `{"kind":"sim","device":"../../etc","port":7790}`, nil); code != 400 {
		t.Fatalf("bad udid: %d", code)
	}
	simd.SetState("FAKE-IPHONE-17-PRO", "Shutdown")
	if code := rcall(t, http.DefaultClient, "POST", rig.app.URL+"/review?thread=t1", agent, `{"kind":"sim","device":"FAKE-IPHONE-17-PRO","port":`+strconv.Itoa(simPort)+`}`, nil); code != http.StatusBadGateway {
		t.Fatalf("not booted: %d", code)
	}
	simd.SetState("FAKE-IPHONE-17-PRO", "Booted")

	// A tailnet reviewer opens the device page.
	sam := map[string]string{"Tailscale-User-Login": "sam@example.com", "Tailscale-User-Name": "Sam"}
	reviewer := jarClient()
	rcall(t, reviewer, "GET", rig.tailnet.URL+review.Prefix+"t/"+v.ID, sam, "", nil)
	req, _ := http.NewRequest("GET", rig.tailnet.URL+"/", nil)
	for k, val := range sam {
		req.Header.Set(k, val)
	}
	resp, err := reviewer.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(page), "/__review/sim.js") {
		t.Fatalf("device page: %s", page)
	}
	tu, _ := url.Parse(rig.tailnet.URL)
	hdr := http.Header{}
	for k, val := range sam {
		hdr.Set(k, val)
	}
	for _, ck := range reviewer.Jar.Cookies(tu) {
		hdr.Add("Cookie", ck.Name+"="+ck.Value)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(rig.tailnet.URL, "http")+review.Prefix+"sim/stream?max_width=600", &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	ws.SetReadLimit(16 << 20)
	var ts uint64
	for ts == 0 {
		typ, data, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if typ == websocket.MessageBinary {
			_, ts, _, _ = sim.ParseFrame(data)
		}
	}
	b, _ := json.Marshal(map[string]any{"op": "hold", "ts": ts})
	ws.Write(ctx, websocket.MessageText, b)
	time.Sleep(100 * time.Millisecond)
	if code := rcall(t, reviewer, "POST", rig.tailnet.URL+review.Prefix+"feedback", sam,
		`{"kind":"pin","comment":"The Settings icon is too dark","frame":`+strconv.FormatUint(ts, 10)+`,"point":{"x":190,"y":370},"viewport":{"w":390,"h":844,"dpr":3}}`, nil); code != 201 {
		t.Fatalf("note: %d", code)
	}
	// Its screenshot is made without a browser (none is set on this hub).
	var shotEv map[string]any
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && shotEv == nil; time.Sleep(20 * time.Millisecond) {
		if evs := rig.events("rux_review_shot"); len(evs) > 0 {
			shotEv = evs[0]
		}
	}
	if shotEv == nil || shotEv["error"] != "" {
		t.Fatalf("shot event: %v", shotEv)
	}
	var q struct {
		Notes []review.Feedback
	}
	rcall(t, http.DefaultClient, "GET", rig.app.URL+"/api/threads/t1/reviews", nil, "", &q)
	n := q.Notes[0]
	if n.Sim == nil || n.Sim.Element == nil || n.Sim.Element.Label != "Settings" || n.Shot == "" || n.Reviewer.Login != "sam@example.com" {
		t.Fatalf("note: %+v sim %+v", n, n.Sim)
	}
	data, err := os.ReadFile(shotPath(rig.th, n.ID))
	if err != nil {
		t.Fatal(err)
	}
	if img, err := png.Decode(bytes.NewReader(data)); err != nil || img.Bounds().Dx() != 600 {
		t.Fatalf("screenshot: %v", err)
	}

	// Sent to the agent, it reads as a note on the simulator, with its screenshot.
	fr := dialRunner(t, rig.runner, true)
	drainPrompt(t, fr)
	if code := rcall(t, http.DefaultClient, "POST", rig.app.URL+"/api/threads/t1/review-notes/send", nil, `{"notes":["`+n.ID+`"]}`, nil); code != 202 {
		t.Fatalf("send: %d", code)
	}
	select {
	case msg := <-fr.user:
		for _, want := range []string{"Pinned on the iOS simulator's screen, from Sam (verified on the tailnet)", "Device: iPhone 17 Pro (FAKE-IPHONE-17-PRO)",
			`Element: button "Settings"`, "Screenshot: image 1 of this message, the screen as the reviewer saw it", "The Settings icon is too dark"} {
			if !strings.Contains(msg.Text, want) {
				t.Errorf("message lacks %q:\n%s", want, msg.Text)
			}
		}
		if len(msg.Files) != 1 {
			t.Errorf("files: %d", len(msg.Files))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no message")
	}

	// rux review ls in the guest shows the simulator.
	vs := h.threadViews("t1")
	if len(vs) != 1 || vs[0].Kind != "sim" {
		t.Fatalf("views %+v", vs)
	}
	if err := h.stop(rig.th, v.ID); err != nil {
		t.Fatal(err)
	}
	resp, _ = reviewer.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("after stop: %s", resp.Status)
	}
}
