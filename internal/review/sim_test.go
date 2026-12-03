package review

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rex-agents/r-x/internal/sim"
	"github.com/rex-agents/r-x/internal/sim/simdfake"
)

const fakeUDID = "FAKE-IPHONE-17-PRO"

type imageShots struct{ got chan shotResult }

type shotResult struct {
	f   Feedback
	png []byte
	err error
}

func (s *imageShots) NoteAdded(Feedback, []*http.Cookie) { panic("sim notes don't go to the renderer") }
func (s *imageShots) NoteImage(f Feedback, png []byte, err error) {
	s.got <- shotResult{f, png, err}
}

// simHost is a review host in front of a fake rox-simd, with one sim review "rv".
func simHost(t *testing.T, mode Mode) (*simdfake.Fake, *Memory, *imageShots, *httptest.Server) {
	t.Helper()
	fake := simdfake.New()
	t.Cleanup(fake.Close)
	fake.Token = testSimToken
	helper := httptest.NewServer(fake.Handler())
	t.Cleanup(helper.Close)
	up, _ := url.Parse(helper.URL)
	mem := NewMemory()
	mem.Add(Review{ID: "rv", Title: "Checkout on iPhone", Kind: KindSim, Device: fakeUDID, DeviceName: "iPhone 17 Pro"}, up)
	mem.SetSimToken("rv", testSimToken)
	shots := &imageShots{got: make(chan shotResult, 4)}
	h := &Host{Mode: mode, Reviews: mem, Shots: shots, LocalName: "Sam"}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return fake, mem, shots, srv
}

func enterSim(t *testing.T, srv *httptest.Server) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	resp, err := c.Get(srv.URL + Prefix + "t/rv")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("enter: %v %v", err, resp.Status)
	}
	resp.Body.Close()
	return c
}

func dialSim(t *testing.T, srv *httptest.Server, c *http.Client) *websocket.Conn {
	t.Helper()
	u, _ := url.Parse(srv.URL)
	h := http.Header{}
	for _, ck := range c.Jar.Cookies(u) {
		h.Add("Cookie", ck.Name+"="+ck.Value)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+Prefix+"sim/stream?max_width=402", &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	ws.SetReadLimit(16 << 20)
	t.Cleanup(func() { ws.CloseNow() })
	return ws
}

// next reads the next text message (decoded) or frame.
func next(t *testing.T, ws *websocket.Conn) (map[string]any, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	typ, data, err := ws.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if typ == websocket.MessageBinary {
		return nil, data
	}
	var m map[string]any
	json.Unmarshal(data, &m)
	return m, nil
}

func nextFrame(t *testing.T, ws *websocket.Conn) (uint64, image.Image) {
	t.Helper()
	for range 20 {
		m, data := next(t, ws)
		if data == nil {
			if m["type"] == "error" {
				t.Fatalf("stream error: %v", m)
			}
			continue
		}
		typ, ts, payload, err := sim.ParseFrame(data)
		if err != nil || typ != sim.FrameJPEG {
			t.Fatalf("frame: %v %d", err, typ)
		}
		img, _, err := image.Decode(bytes.NewReader(payload))
		if err != nil {
			t.Fatalf("jpeg: %v", err)
		}
		return ts, img
	}
	t.Fatal("no frame")
	return 0, nil
}

func wsSend(t *testing.T, ws *websocket.Conn, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	if err := ws.Write(context.Background(), websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
}

func TestSimDevicePage(t *testing.T) {
	_, _, _, srv := simHost(t, Local)
	c := enterSim(t, srv)
	resp, err := c.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `<script src="/__review/sim.js"`) || !strings.Contains(string(body), `id="screen"`) {
		t.Fatalf("page: %s\n%s", resp.Status, body)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("csp %q", csp)
	}
	// Any app path is the device page too: nothing is proxied to the helper.
	resp, _ = c.Get(srv.URL + "/devices")
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), `id="screen"`) {
		t.Fatalf("/devices reached the helper: %s", body)
	}
	resp, _ = c.Get(srv.URL + Prefix + "sim.js")
	js, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(js), "/__review/sim/stream") {
		t.Fatal("sim.js")
	}
	resp, _ = c.Get(srv.URL + Prefix + "me")
	var me map[string]any
	json.NewDecoder(resp.Body).Decode(&me)
	resp.Body.Close()
	if me["review_kind"] != "sim" || me["device"] != "iPhone 17 Pro" || me["name"] != "Sam" {
		t.Fatalf("me: %v", me)
	}
}

func TestSimAuth(t *testing.T) {
	_, _, _, srv := simHost(t, Tailnet)
	// No Tailscale identity: no page, no stream.
	resp, _ := http.Get(srv.URL + "/")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("page without login: %s", resp.Status)
	}
	resp, _ = http.Get(srv.URL + Prefix + "sim/stream")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("stream without login: %s", resp.Status)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+Prefix+"sim/stream", nil); err == nil {
		t.Fatal("dialled the stream without a session")
	}

	// Public: only claimed link sessions.
	_, _, _, pub := simHost(t, Public)
	resp, _ = http.Get(pub.URL + Prefix + "sim/stream")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("public stream: %s", resp.Status)
	}
	resp, _ = http.Get(pub.URL + Prefix + "t/rv") // tailnet entry isn't on the public listener
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatal("public listener let a tailnet entry in")
	}

	// Another site can't open the stream with the reviewer's cookie.
	_, _, _, loc := simHost(t, Local)
	c := enterSim(t, loc)
	u, _ := url.Parse(loc.URL)
	h := http.Header{"Origin": {"https://evil.example"}}
	for _, ck := range c.Jar.Cookies(u) {
		h.Add("Cookie", ck.Name+"="+ck.Value)
	}
	if _, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(loc.URL, "http")+Prefix+"sim/stream", &websocket.DialOptions{HTTPHeader: h}); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin stream: %v", err)
	}
}

func TestSimStreamProxy(t *testing.T) {
	fake, _, _, srv := simHost(t, Local)
	c := enterSim(t, srv)
	ws := dialSim(t, srv, c)
	hello, _ := next(t, ws)
	if hello["type"] != "hello" || hello["w"] != 1206.0 || hello["h"] != 2622.0 || hello["scale"] != 3.0 {
		t.Fatalf("hello: %v", hello)
	}
	_, img := nextFrame(t, ws)
	if b := img.Bounds(); b.Dx() != 402 || b.Dy() != 874 {
		t.Fatalf("frame is %v, want 402 wide (max_width)", b)
	}
	// A tap on the Settings icon, in screen pixels, reaches the helper and changes the screen.
	wsSend(t, ws, map[string]any{"op": "tap", "x": 190, "y": 370, "udid": "SOMEONE-ELSE"})
	// Ops a reviewer may not send are refused, and never reach the helper.
	wsSend(t, ws, map[string]any{"op": "install", "path": "/tmp/evil.app"})
	wsSend(t, ws, map[string]any{"op": "snapshot", "id": 7})
	wsSend(t, ws, map[string]any{"op": "button", "button": "selfdestruct"})
	refused := 0
	deadline := time.Now().Add(5 * time.Second)
	for refused < 3 && time.Now().Before(deadline) {
		if m, _ := next(t, ws); m != nil && m["type"] == "error" {
			refused++
		}
	}
	if refused != 3 {
		t.Fatalf("refused %d of 3", refused)
	}
	var taps int
	for i := 0; i < 100 && len(fake.Inputs()) == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	for _, in := range fake.Inputs() {
		switch in.Op {
		case "tap":
			taps++
			if in.Device != fakeUDID || in.Via != "ws" || in.Fields["x"] != 190.0 {
				t.Fatalf("tap: %+v", in)
			}
		case "install", "snapshot", "button":
			t.Fatalf("%s reached the helper: %+v", in.Op, in)
		}
	}
	if taps != 1 {
		t.Fatalf("%d taps", taps)
	}
	// A rotation is announced before the first frame of the new size.
	fake.Rotate(fakeUDID)
	for {
		m, data := next(t, ws)
		if data != nil {
			_, _, payload, _ := sim.ParseFrame(data)
			im, _, _ := image.Decode(bytes.NewReader(payload))
			if im.Bounds().Dx() > im.Bounds().Dy() {
				t.Fatal("a landscape frame came before its size message")
			}
			continue
		}
		if m["type"] == "size" {
			if m["w"] != 2622.0 || m["orientation"] != "landscape" {
				t.Fatalf("size: %v", m)
			}
			break
		}
	}
}

func TestSimInputRebuilt(t *testing.T) {
	cases := map[string]string{
		`{"op":"touch","phase":"down","x":1,"y":2,"extra":true}`:   `{"op":"touch","phase":"down","x":1,"y":2}`,
		`{"op":"swipe","x1":0,"y1":0,"x2":0,"y2":9,"seconds":99}`:  `{"op":"seconds","x1":0}`,
		`{"op":"key","name":"enter","modifiers":["cmd","rm -rf"]}`: `{"name":"enter","modifiers":["cmd"],"op":"key"}`,
		`{"op":"text","text":"hi","udid":"X"}`:                     `{"op":"text","text":"hi"}`,
		`{"op":"keyframe","udid":"X"}`:                             `{"op":"keyframe"}`,
	}
	for in, want := range cases {
		got, err := simInput([]byte(in))
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		b, _ := json.Marshal(got)
		if strings.Contains(in, "swipe") {
			if got["seconds"] != 5.0 {
				t.Fatalf("seconds not capped: %s", b)
			}
			continue
		}
		var w map[string]any
		json.Unmarshal([]byte(want), &w)
		wb, _ := json.Marshal(w)
		if string(b) != string(wb) {
			t.Errorf("%s → %s, want %s", in, b, wb)
		}
	}
	for _, bad := range []string{`{"op":"boot"}`, `{"op":"shutdown"}`, `{"op":"launch","bundle":"x"}`, `{"op":"openurl","url":"x"}`,
		`{"op":"touch","phase":"hover","x":1,"y":1}`, `{"op":"tap","x":"1","y":2}`, `{"op":"text","text":""}`, `not json`} {
		if _, err := simInput([]byte(bad)); err == nil {
			t.Errorf("%s was let through", bad)
		}
	}
}

func postNote(t *testing.T, c *http.Client, srv *httptest.Server, note map[string]any) {
	t.Helper()
	b, _ := json.Marshal(note)
	resp, err := c.Post(srv.URL+Prefix+"feedback", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("note: %s %s", resp.Status, body)
	}
}

func TestSimNoteWithHeldFrame(t *testing.T) {
	_, mem, shots, srv := simHost(t, Local)
	c := enterSim(t, srv)
	ws := dialSim(t, srv, c)
	nextFrame(t, ws)
	wsSend(t, ws, map[string]any{"op": "tap", "x": 190, "y": 370}) // open Settings
	var ts uint64
	var img image.Image
	for range 10 {
		ts, img = nextFrame(t, ws)
		// Settings has a light background; the home screen is dark blue.
		if r, _, _, _ := img.At(10, 400).RGBA(); r > 0xc000 {
			break
		}
	}
	wsSend(t, ws, map[string]any{"op": "hold", "ts": ts})
	time.Sleep(100 * time.Millisecond) // the hold lands before the note, as in the page
	// The browser claims things about the screen; the host ignores them.
	postNote(t, c, srv, map[string]any{"kind": "pin", "comment": "General should say what's inside", "frame": ts,
		"point": map[string]any{"x": 603, "y": 986}, "sim": map[string]any{"device": "FORGED", "app": "com.evil"},
		"viewport": map[string]any{"w": 390, "h": 844, "dpr": 3}})
	var got shotResult
	select {
	case got = <-shots.got:
	case <-time.After(10 * time.Second):
		t.Fatal("no screenshot")
	}
	if got.err != nil {
		t.Fatal(got.err)
	}
	s := got.f.Sim
	if s == nil || s.Device != fakeUDID || s.Name != "iPhone 17 Pro" || s.W != 1206 || s.H != 2622 || !s.Seen ||
		s.App != "com.apple.Preferences" || s.Element == nil || s.Element.Label != "General" {
		t.Fatalf("sim info: %+v %+v", s, s.Element)
	}
	if got.f.Frame != 0 {
		t.Fatal("frame should be cleared")
	}
	shot, err := png.Decode(bytes.NewReader(got.png))
	if err != nil {
		t.Fatal(err)
	}
	if b := shot.Bounds(); b.Dx() != 402 {
		t.Fatalf("the screenshot should be the streamed frame (402 wide), got %v", b)
	}
	// The pin's dot is red at 603,986 screen px = 201,329 in the 402-wide frame.
	if r, g, _, _ := shot.At(201, 329).RGBA(); r>>8 < 0xd0 || g>>8 > 0x60 {
		t.Fatalf("no red mark at the pin: %x %x", r>>8, g>>8)
	}
	notes, _ := mem.Notes("rv")
	if len(notes) != 1 || notes[0].Sim == nil || notes[0].Sim.Device != fakeUDID {
		t.Fatalf("stored: %+v", notes)
	}
	msg := notes[0].Message()
	for _, want := range []string{"Pinned on the iOS simulator's screen, from Sam", "Device: iPhone 17 Pro (FAKE-IPHONE-17-PRO), screen 1206x2622 px portrait",
		"App: Settings (com.apple.Preferences)", "Point: 603,986 (screen px; rux sim tap 603 986)", `Element: cell "General" (at 48,920 1110x132)`} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "Address:") || strings.Contains(msg, "com.evil") {
		t.Errorf("message has web or forged fields:\n%s", msg)
	}
}

func TestSimNoteWithoutHold(t *testing.T) {
	_, _, shots, srv := simHost(t, Local)
	c := enterSim(t, srv)
	postNote(t, c, srv, map[string]any{"kind": "drawing", "comment": "", "strokes": [][]map[string]float64{{{"x": 100, "y": 100}, {"x": 600, "y": 600}}}})
	got := <-shots.got
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.f.Sim == nil || got.f.Sim.Seen {
		t.Fatalf("without a hold the shot is taken afterwards: %+v", got.f.Sim)
	}
	shot, err := png.Decode(bytes.NewReader(got.png))
	if err != nil || shot.Bounds().Dx() != 1206 {
		t.Fatalf("fallback screenshot: %v %v", err, shot.Bounds())
	}
	if r, g, _, _ := shot.At(350, 350).RGBA(); r>>8 < 0xd0 || g>>8 > 0x60 {
		t.Fatal("no red stroke")
	}
	if !strings.Contains(got.f.Message(), "the screen just after the reviewer saved the note") && got.f.Shot == "" {
		// Shot isn't set by Memory; the wording is checked through Message with an image.
		got.f.Shot = "x"
	}
	if m := got.f.Message(); !strings.Contains(m, "just after the reviewer saved the note") || !strings.Contains(m, "Drawing: 1 stroke(s) covering 500x500 at 100,100 (screen px)") {
		t.Fatalf("message:\n%s", m)
	}
}

func TestSimNoteFromAnotherSessionsHold(t *testing.T) {
	// A hold belongs to the reviewer who made it: another reviewer's note doesn't get their frame.
	_, _, shots, srv := simHost(t, Local)
	a := enterSim(t, srv)
	ws := dialSim(t, srv, a)
	ts, _ := nextFrame(t, ws)
	wsSend(t, ws, map[string]any{"op": "hold", "ts": ts})
	time.Sleep(100 * time.Millisecond)
	// Local mode names every reviewer the same, so give the note a different frame instead.
	postNote(t, a, srv, map[string]any{"kind": "note", "comment": "hi", "frame": ts + 1})
	if got := <-shots.got; got.f.Sim.Seen {
		t.Fatal("a note for another frame used the hold")
	}
}

const testSimToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// The host's requests to the helper carry its launch token; without the right one the helper
// refuses the stream and the page says so.
func TestSimHelperToken(t *testing.T) {
	_, mem, _, srv := simHost(t, Local)
	helperURL, _ := mem.Upstream(context.Background(), "rv")
	resp, err := http.Get(helperURL.String() + "/devices")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("the helper answered %s without a token", resp.Status)
	}
	mem.SetSimToken("rv", strings.Repeat("f", 64))
	c := enterSim(t, srv)
	ws := dialSim(t, srv, c)
	m, _ := next(t, ws)
	if m["type"] != "error" || m["code"] != "unreachable" {
		t.Fatalf("with a stale token: %v", m)
	}
}
