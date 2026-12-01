package rux

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rex-agents/r-x/internal/review"
	"github.com/rex-agents/r-x/internal/sim/simdfake"
)

// hostSimRig is a review rig with a fake rox-simd as this Mac's own, an ios-sim run in thread
// t1, and the runner listener's host-sim route on loopback.
type hostSimRig struct {
	*reviewRig
	simdURL  string
	simd     *simdfake.Server
	run      *toolRun
	callback *httptest.Server
	mu       sync.Mutex
	deleted  []string
}

func newHostSimRig(t *testing.T) *hostSimRig {
	t.Helper()
	rig := &hostSimRig{reviewRig: newReviewRig(t)}
	simd := fakeSimd(t)
	simd.AddDevice("RUX-T1-UDID", "rux-t1", "Booted")
	rig.simdURL, rig.simd = simd.URL, simd
	u, _ := url.Parse(simd.URL)
	h := rig.s.reviews
	h.simdAddr = u.Host
	h.openTunnel = func(string, int) (int, error) {
		t.Error("a host-sim review opened a tunnel into the guest")
		return 0, nil
	}
	h.deleteDevice = func(udid string) error {
		rig.mu.Lock()
		rig.deleted = append(rig.deleted, udid)
		rig.mu.Unlock()
		return nil
	}
	rig.run = &toolRun{ID: "run1", Tool: iosSimTool, Thread: "t1", notify: make(chan struct{}), state: "running", token: "run-secret"}
	rig.s.tools.runs[rig.run.ID] = rig.run
	mux := http.NewServeMux()
	mux.HandleFunc("POST /tools/runs/{run}/host-sim", rig.s.handleHostSim)
	rig.callback = httptest.NewServer(mux) // on 127.0.0.1, like the run's calls
	t.Cleanup(rig.callback.Close)
	return rig
}

func (rig *hostSimRig) call(t *testing.T, run, token, body string, out any) int {
	t.Helper()
	return rcall(t, http.DefaultClient, "POST", rig.callback.URL+"/tools/runs/"+run+"/host-sim",
		map[string]string{"Authorization": "Bearer " + token}, body, out)
}

func (rig *hostSimRig) deletedDevices() []string {
	rig.mu.Lock()
	defer rig.mu.Unlock()
	return append([]string(nil), rig.deleted...)
}

const startRux = `{"action":"start","device":"RUX-T1-UDID","device_name":"rux-t1 · iPhone 17 Pro"}`

// Only the run, with its token, on loopback, while it lasts, can start a host-sim review.
func TestHostSimReviewOnlyFromRunCallback(t *testing.T) {
	rig := newHostSimRig(t)
	if code := rig.call(t, "run1", "wrong", startRux, nil); code != 403 {
		t.Fatalf("wrong token: %d", code)
	}
	if code := rig.call(t, "nope", "run-secret", startRux, nil); code != 403 {
		t.Fatalf("unknown run: %d", code)
	}
	// From a guest's address, even with the right token.
	req := httptest.NewRequest("POST", "/tools/runs/run1/host-sim", strings.NewReader(startRux))
	req.RemoteAddr = "192.168.64.7:50000"
	req.Header.Set("Authorization", "Bearer run-secret")
	req.SetPathValue("run", "run1")
	w := httptest.NewRecorder()
	rig.s.handleHostSim(w, req)
	if w.Code != 403 {
		t.Fatalf("from a guest: %d", w.Code)
	}
	// Another action's run has a token too, but can't.
	rig.s.tools.runs["run2"] = &toolRun{ID: "run2", Tool: "testflight", Thread: "t1", notify: make(chan struct{}), token: "other"}
	if code := rig.call(t, "run2", "other", startRux, nil); code != 403 {
		t.Fatalf("another action: %d", code)
	}
	// The thread's own guest can't make one with its thread token on the guest API: POST /review
	// only makes tunnel reviews.
	if code := rig.call(t, "run1", "tok", startRux, nil); code != 403 {
		t.Fatalf("thread token: %d", code)
	}
	if code := rig.call(t, "run1", "run-secret", `{"action":"start","device":"../../etc"}`, nil); code != 400 {
		t.Fatalf("bad udid: %d", code)
	}
	if len(rig.reviews()) != 0 {
		t.Fatalf("reviews: %+v", rig.reviews())
	}

	var v reviewView
	if code := rig.call(t, "run1", "run-secret", startRux, &v); code != 201 {
		t.Fatalf("start: %d", code)
	}
	if v.Placement != placementHostSim || v.Kind != review.KindSim || v.Device != "RUX-T1-UDID" || v.Thread != "t1" || v.URL == "" {
		t.Fatalf("view: %+v", v)
	}
	if up, err := rig.s.reviews.Upstream(context.Background(), v.ID); err != nil || "http://"+up.Host != rig.simdURL {
		t.Fatalf("upstream %v %v, want %s", up, err, rig.simdURL)
	}
	// Again is the same review.
	var v2 reviewView
	if rig.call(t, "run1", "run-secret", startRux, &v2); v2.ID != v.ID {
		t.Fatalf("again: %+v", v2)
	}
	// A device rox-simd doesn't have is refused.
	if code := rig.call(t, "run1", "run-secret", `{"action":"start","device":"NO-SUCH"}`, nil); code != http.StatusBadGateway {
		t.Fatalf("unknown device: %d", code)
	}
	// Once the run ends, its token is dead.
	rig.run.mu.Lock()
	rig.run.ended = true
	rig.run.mu.Unlock()
	if code := rig.call(t, "run1", "run-secret", `{"action":"stop"}`, nil); code != 403 {
		t.Fatalf("ended run: %d", code)
	}
}

func (rig *hostSimRig) reviews() []reviewView {
	var out []reviewView
	for _, v := range rig.s.reviews.threadViews("t1") {
		if !v.Stopped {
			out = append(out, v)
		}
	}
	return out
}

// A reviewer on a host-sim review's device page drives only the thread's device on the Mac's
// rox-simd, whatever udid they send.
func TestHostSimReviewerTapReachesHelper(t *testing.T) {
	rig := newHostSimRig(t)
	var v reviewView
	if code := rig.call(t, "run1", "run-secret", startRux, &v); code != 201 {
		t.Fatalf("start: %d", code)
	}
	sam := map[string]string{"Tailscale-User-Login": "sam@example.com", "Tailscale-User-Name": "Sam"}
	reviewer := jarClient()
	rcall(t, reviewer, "GET", rig.tailnet.URL+review.Prefix+"t/"+v.ID, sam, "", nil)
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
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(rig.tailnet.URL, "http")+review.Prefix+"sim/stream", &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	ws.SetReadLimit(16 << 20)
	for { // wait for the first frame
		typ, _, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if typ == websocket.MessageBinary {
			break
		}
	}
	b, _ := json.Marshal(map[string]any{"op": "tap", "x": 100, "y": 200, "udid": "FAKE-IPHONE-17-PRO"})
	ws.Write(ctx, websocket.MessageText, b)
	fake := rig.simd
	for i := 0; i < 200 && len(fake.Inputs()) == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	ins := fake.Inputs()
	if len(ins) != 1 || ins[0].Op != "tap" || ins[0].Device != "RUX-T1-UDID" || ins[0].Via != "ws" {
		t.Fatalf("inputs: %+v", ins)
	}
}

// Stopping a host-sim review deletes its device; so does archiving the thread.
func TestHostSimCleanup(t *testing.T) {
	rig := newHostSimRig(t)
	var v reviewView
	rig.call(t, "run1", "run-secret", startRux, &v)
	// The agent stops it from the guest, like any review.
	if code := rcall(t, http.DefaultClient, "DELETE", rig.app.URL+"/review/"+v.ID+"?thread=t1", agent, "", nil); code != 200 {
		t.Fatalf("stop: %d", code)
	}
	if d := rig.deletedDevices(); len(d) != 1 || d[0] != "RUX-T1-UDID" {
		t.Fatalf("deleted after stop: %v", d)
	}
	// The run's stop.
	rig.call(t, "run1", "run-secret", startRux, &v)
	var stopped struct{ Stopped []string }
	if code := rig.call(t, "run1", "run-secret", `{"action":"stop"}`, &stopped); code != 200 || len(stopped.Stopped) != 1 {
		t.Fatalf("run stop: %d %+v", code, stopped)
	}
	if d := rig.deletedDevices(); len(d) != 2 {
		t.Fatalf("deleted after the run's stop: %v", d)
	}
	// Archiving the thread.
	rig.call(t, "run1", "run-secret", startRux, &v)
	rig.th.mu.Lock()
	rig.th.meta.Status, rig.th.meta.Guest = "destroyed", "" // its guest is already gone
	rig.th.mu.Unlock()
	rig.s.archiveThread(rig.th)
	for i := 0; i < 200 && len(rig.deletedDevices()) < 3; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if d := rig.deletedDevices(); len(d) != 3 || len(rig.reviews()) != 0 {
		t.Fatalf("after archive: deleted %v, live %+v", d, rig.reviews())
	}
}

// With no rox-simd in the guest, rux sim points to the thread's host-sim review.
func TestSimHintsAtHostSimReview(t *testing.T) {
	rig := newHostSimRig(t)
	t.Setenv("RUX_UI_URL", rig.app.URL+"/ui?thread=t1")
	t.Setenv("RUX_CRED_TOKEN", "tok")
	t.Setenv("ROX_SIMD_SOCK", filepath.Join(t.TempDir(), "none"))
	if _, err := simRun(t, "devices"); err == nil || strings.Contains(err.Error(), "Mac's iOS Simulator") {
		t.Fatalf("before: %v", err)
	}
	var v reviewView
	rig.call(t, "run1", "run-secret", startRux, &v)
	_, err := simRun(t, "devices")
	if err == nil || !strings.Contains(err.Error(), "Mac's iOS Simulator") || !strings.Contains(err.Error(), v.URL) {
		t.Fatalf("hint: %v", err)
	}
}
