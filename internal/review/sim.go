package review

// iOS Simulator reviews. A review of Kind "sim" has no web app to proxy: its upstream is the
// rox-simd helper in the agent's guest (docs/research/rox-simd-spec.md), reached the same way as
// a dev server (a rox tunnel to its port). The host serves its own device page instead of the
// app, and proxies one WebSocket to the helper's stream for it:
//
//   - frames go to the browser newest-first: a slow reviewer drops frames, never lags;
//   - input from the browser is checked and rebuilt, so a reviewer can touch, type and press
//     buttons, but not boot, install, launch or read the screen as text;
//   - "hold" (not sent on) keeps the frame the reviewer is annotating, so the note's screenshot
//     is what they saw, taken from the stream by the host rather than sent by the browser.
//
// Coordinates are screen pixels of the device's current orientation, as in the spec.

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/rex-agents/r-x/internal/sim"
)

//go:embed sim.js
var simJS []byte

//go:embed sim.html
var simHTML []byte

// Kinds of review.
const (
	KindWeb = "web"
	KindSim = "sim"
)

// SimInfo is what the host knows about the screen a note was left on. It's set by the host,
// never taken from the note's body.
type SimInfo struct {
	Device      string `json:"device"` // the simulator's udid
	Name        string `json:"name,omitempty"`
	W           int    `json:"w"` // screen size in pixels, in the note's orientation
	H           int    `json:"h"`
	Orientation string `json:"orientation,omitempty"`
	App         string `json:"app,omitempty"` // the frontmost app's bundle id, when the helper said
	AppName     string `json:"app_name,omitempty"`
	// Element is the innermost accessibility element under a pin, when the helper gave one.
	Element *sim.Element `json:"element,omitempty"`
	// Seen is true when the screenshot is the frame the reviewer annotated, false when it was
	// taken after they saved the note.
	Seen bool `json:"seen,omitempty"`
}

// ImageShots, when a Host's Shots implements it, gets a sim note's screenshot (a PNG with the
// reviewer's mark), or why there isn't one. The host makes these itself: no browser is needed.
type ImageShots interface {
	NoteImage(f Feedback, png []byte, err error)
}

// simHold is the frame a reviewer is annotating.
type simHold struct {
	at          time.Time
	ts          uint64
	frame       []byte // JPEG, as streamed
	w, h        int    // the screen in pixels
	orientation string
	snap        *sim.Snapshot
	snapDone    chan struct{}
}

const (
	holdTTL       = 15 * time.Minute
	maxHolds      = 500
	maxSimText    = 500
	maxSimMsg     = 16 << 10
	maxFrameBytes = 16 << 20
)

type simState struct {
	mu    sync.Mutex
	holds map[string]*simHold
}

func (h *Host) holdKey(s Session) string {
	return s.Review + "|" + s.Who.Kind + "|" + s.Who.Login + "|" + s.Who.Link
}

func (h *Host) putHold(key string, hold *simHold) {
	h.sims.mu.Lock()
	defer h.sims.mu.Unlock()
	if h.sims.holds == nil {
		h.sims.holds = map[string]*simHold{}
	}
	now := time.Now()
	for k, v := range h.sims.holds {
		if now.Sub(v.at) > holdTTL || len(h.sims.holds) > maxHolds {
			delete(h.sims.holds, k)
		}
	}
	h.sims.holds[key] = hold
}

// takeHold returns and forgets the reviewer's hold of frame ts.
func (h *Host) takeHold(key string, ts uint64) *simHold {
	h.sims.mu.Lock()
	defer h.sims.mu.Unlock()
	hold := h.sims.holds[key]
	if hold == nil || hold.ts != ts || time.Since(hold.at) > holdTTL {
		return nil
	}
	delete(h.sims.holds, key)
	return hold
}

// simRoute serves a sim review's paths. Everything outside Prefix is the device page.
func (h *Host) simRoute(w http.ResponseWriter, r *http.Request, sess Session, rv Review) {
	switch p := r.URL.Path; {
	case p == Prefix+"sim.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(simJS)
	case p == Prefix+"sim/stream":
		h.simStream(w, r, sess, rv)
	case strings.HasPrefix(p, Prefix):
		http.NotFound(w, r)
	default:
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; img-src 'self' blob: data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write(simHTML)
	}
}

// streamURL is the helper's stream for the device, as a WebSocket URL.
func streamURL(up *url.URL, device string, maxWidth, fps int) string {
	u := *up
	u.Scheme = map[string]string{"https": "wss"}[up.Scheme]
	if u.Scheme == "" {
		u.Scheme = "ws"
	}
	u.Path = "/devices/" + url.PathEscape(device) + "/stream"
	q := url.Values{"format": {"jpeg"}}
	if maxWidth > 0 {
		q.Set("max_width", strconv.Itoa(maxWidth))
	}
	if fps > 0 {
		q.Set("fps", strconv.Itoa(fps))
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func clampInt(s string, lo, hi, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return min(max(n, lo), hi)
}

// simStream proxies the reviewer's WebSocket to the helper's stream.
func (h *Host) simStream(w http.ResponseWriter, r *http.Request, sess Session, rv Review) {
	if h.Mode == Render {
		http.Error(w, "no", http.StatusForbidden)
		return
	}
	up, err := h.Reviews.Upstream(r.Context(), rv.ID)
	if err != nil {
		code := http.StatusBadGateway
		if errors.Is(err, ErrWaking) {
			code = http.StatusServiceUnavailable
		}
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	q := r.URL.Query()
	maxWidth, fps := clampInt(q.Get("max_width"), 160, 2400, 1200), clampInt(q.Get("fps"), 1, 60, 30)
	// The default Origin check (same host as the request) stops other sites from opening the
	// stream with the reviewer's cookie.
	client, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer client.CloseNow()
	client.SetReadLimit(maxSimMsg)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	hdr, err := h.simHeader(ctx, rv.ID)
	if err != nil {
		log.Printf("review %s: the simulator helper's token: %v", rv.ID, err)
		b, _ := json.Marshal(map[string]string{"type": "error", "code": "unreachable", "message": "The simulator helper in the agent's guest isn't ready. The agent may need to restart it (rux sim doctor)."})
		client.Write(ctx, websocket.MessageText, b)
		client.Close(websocket.StatusTryAgainLater, "upstream")
		return
	}
	dctx, dcancel := context.WithTimeout(ctx, 15*time.Second)
	upc, _, err := websocket.Dial(dctx, streamURL(up, rv.Device, maxWidth, fps), &websocket.DialOptions{HTTPHeader: hdr})
	dcancel()
	if err != nil {
		log.Printf("review %s: the simulator's stream: %v", rv.ID, err)
		b, _ := json.Marshal(map[string]string{"type": "error", "code": "unreachable", "message": "The simulator helper in the agent's guest isn't answering. The agent may need to start it (rux sim doctor)."})
		client.Write(ctx, websocket.MessageText, b)
		client.Close(websocket.StatusTryAgainLater, "upstream")
		return
	}
	defer upc.CloseNow()
	upc.SetReadLimit(maxFrameBytes)

	p := &simProxy{h: h, sess: sess, rv: rv, client: client, up: upc, latest: make(chan []byte, 1),
		pending: map[string]*simHold{}}
	go p.writeFrames(ctx)
	go func() {
		defer cancel()
		p.fromClient(ctx)
	}()
	p.fromUpstream(ctx)
	client.Close(websocket.StatusNormalClosure, "")
}

type simProxy struct {
	h      *Host
	sess   Session
	rv     Review
	client *websocket.Conn
	up     *websocket.Conn
	latest chan []byte // the newest frame not yet sent; older ones are dropped

	mu          sync.Mutex
	recent      [][]byte // the last few frames, for holds
	w, hgt      int
	orientation string
	pending     map[string]*simHold // snapshot requests made for holds
	seq         int
}

const recentFrames = 6

func (p *simProxy) writeFrames(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case f := <-p.latest:
			if err := p.client.Write(ctx, websocket.MessageBinary, f); err != nil {
				return
			}
		}
	}
}

func (p *simProxy) fromUpstream(ctx context.Context) {
	for {
		typ, data, err := p.up.Read(ctx)
		if err != nil {
			if ctx.Err() == nil {
				b, _ := json.Marshal(map[string]string{"type": "error", "code": "closed", "message": "The simulator's stream ended."})
				p.client.Write(ctx, websocket.MessageText, b)
			}
			return
		}
		if typ == websocket.MessageBinary {
			if len(data) < sim.FrameHeader {
				continue
			}
			p.mu.Lock()
			p.recent = append(p.recent, data)
			if len(p.recent) > recentFrames {
				p.recent = p.recent[1:]
			}
			p.mu.Unlock()
			// Newest wins: replace a frame the client hasn't taken yet.
			select {
			case <-p.latest:
			default:
			}
			p.latest <- data
			continue
		}
		var msg struct {
			Type        string  `json:"type"`
			ID          any     `json:"id"`
			W           int     `json:"w"`
			H           int     `json:"h"`
			Orientation string  `json:"orientation"`
			OK          bool    `json:"ok"`
			App         sim.App `json:"app"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		if id, ok := msg.ID.(string); ok && strings.HasPrefix(id, "rx-") {
			p.snapshotReply(id, msg.OK, data)
			continue // the host's own request: the tree isn't for the browser
		}
		if msg.ID != nil {
			continue // the browser sends no ids, so this answers nobody
		}
		if msg.Type == "hello" || msg.Type == "size" {
			p.mu.Lock()
			p.w, p.hgt, p.orientation = msg.W, msg.H, msg.Orientation
			p.mu.Unlock()
		}
		if err := p.client.Write(ctx, websocket.MessageText, data); err != nil {
			return
		}
	}
}

func (p *simProxy) snapshotReply(id string, ok bool, data []byte) {
	p.mu.Lock()
	hold := p.pending[id]
	delete(p.pending, id)
	p.mu.Unlock()
	if hold == nil {
		return
	}
	if ok {
		var s sim.Snapshot
		if json.Unmarshal(data, &s) == nil {
			hold.snap = &s
		}
	}
	close(hold.snapDone)
}

var simButtons = map[string]bool{"home": true, "lock": true, "side": true, "siri": true, "volumeup": true, "volumedown": true}

// simInput checks one message from the browser and rebuilds it with only the fields its op
// takes. ok is false for anything a reviewer may not send.
func simInput(data []byte) (map[string]any, error) {
	var in map[string]any
	if err := json.Unmarshal(data, &in); err != nil {
		return nil, errors.New("bad JSON")
	}
	op, _ := in["op"].(string)
	out := map[string]any{"op": op}
	numbers := func(keys ...string) error {
		for _, k := range keys {
			n, ok := in[k].(float64)
			if !ok || math.IsNaN(n) || math.IsInf(n, 0) || n < -100000 || n > 100000 {
				return fmt.Errorf("%s needs a number %s", op, k)
			}
			out[k] = n
		}
		return nil
	}
	switch op {
	case "touch":
		phase, _ := in["phase"].(string)
		if phase != "down" && phase != "move" && phase != "up" {
			return nil, errors.New("touch phase must be down, move or up")
		}
		out["phase"] = phase
		return out, numbers("x", "y")
	case "tap":
		return out, numbers("x", "y")
	case "swipe":
		if err := numbers("x1", "y1", "x2", "y2"); err != nil {
			return nil, err
		}
		out["seconds"] = 0.3
		if s, ok := in["seconds"].(float64); ok && !math.IsNaN(s) {
			out["seconds"] = math.Min(math.Max(s, 0.05), 5)
		}
		return out, nil
	case "key":
		if k, ok := in["name"].(string); ok && k != "" && len(k) <= 12 {
			out["name"] = k
		} else if u, ok := in["usage"].(float64); ok && u >= 0 && u < 256 && u == math.Trunc(u) {
			out["usage"] = u
		} else {
			return nil, errors.New("key needs a name or a usage")
		}
		var mods []string
		if ms, ok := in["modifiers"].([]any); ok {
			for _, m := range ms {
				switch m {
				case "cmd", "shift", "ctrl", "alt":
					mods = append(mods, m.(string))
				}
			}
		}
		if len(mods) > 0 {
			out["modifiers"] = mods
		}
		return out, nil
	case "text":
		s, _ := in["text"].(string)
		if s == "" || len([]rune(s)) > maxSimText {
			return nil, fmt.Errorf("text must be 1-%d characters", maxSimText)
		}
		out["text"] = s
		return out, nil
	case "button":
		b, _ := in["button"].(string)
		if !simButtons[b] {
			return nil, errors.New("unknown button")
		}
		out["button"] = b
		return out, nil
	case "keyframe":
		return out, nil
	}
	return nil, fmt.Errorf("reviewers can't send %q", op)
}

func (p *simProxy) fromClient(ctx context.Context) {
	for {
		typ, data, err := p.client.Read(ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			continue
		}
		if !p.h.limiter.allow(fmt.Sprintf("simin:%p", p), 200, time.Second) {
			continue
		}
		var head struct {
			Op string  `json:"op"`
			TS float64 `json:"ts"`
			X  *float64
			Y  *float64
		}
		json.Unmarshal(data, &head)
		if head.Op == "hold" {
			p.hold(ctx, uint64(head.TS))
			continue
		}
		msg, err := simInput(data)
		if err != nil {
			b, _ := json.Marshal(map[string]string{"type": "error", "code": sim.CodeBadRequest, "message": err.Error()})
			p.client.Write(ctx, websocket.MessageText, b)
			continue
		}
		b, _ := json.Marshal(msg)
		if err := p.up.Write(ctx, websocket.MessageText, b); err != nil {
			return
		}
	}
}

// hold keeps the frame with timestamp ts (or the newest) for the reviewer's next note, and asks
// the helper for the screen's elements so a pin can name what's under it.
func (p *simProxy) hold(ctx context.Context, ts uint64) {
	p.mu.Lock()
	var frame []byte
	if n := len(p.recent); n > 0 {
		frame = p.recent[n-1] // the newest, unless the page's frame is still here
	}
	for _, f := range p.recent {
		if _, fts, _, _ := sim.ParseFrame(f); fts == ts {
			frame = f
		}
	}
	if frame == nil {
		p.mu.Unlock()
		return
	}
	typ, fts, payload, _ := sim.ParseFrame(frame)
	if typ != sim.FrameJPEG {
		p.mu.Unlock()
		return
	}
	p.seq++
	id := fmt.Sprintf("rx-%d", p.seq)
	hold := &simHold{at: time.Now(), ts: fts, frame: payload, w: p.w, h: p.hgt, orientation: p.orientation, snapDone: make(chan struct{})}
	p.pending[id] = hold
	p.mu.Unlock()
	if fts != ts {
		// Tell the page which frame it is, so its note names the one kept.
		b, _ := json.Marshal(map[string]any{"type": "held", "ts": fts})
		p.client.Write(ctx, websocket.MessageText, b)
	}
	p.h.putHold(p.h.holdKey(p.sess), hold)
	defer func() {
		b, _ := json.Marshal(map[string]any{"op": "snapshot", "id": id})
		p.up.Write(ctx, websocket.MessageText, b)
	}()
	go func() {
		select {
		case <-hold.snapDone:
		case <-time.After(3 * time.Second):
			p.mu.Lock()
			if p.pending[id] == hold {
				delete(p.pending, id)
				close(hold.snapDone)
			}
			p.mu.Unlock()
		}
	}()
}

// simNote fills in a sim note's SimInfo from the reviewer's hold, and makes its screenshot in
// the background.
func (h *Host) simNote(sess Session, rv Review, f *Feedback) *simHold {
	f.Element, f.URL, f.Title, f.Scroll = nil, "", "", nil
	f.Sim = &SimInfo{Device: rv.Device, Name: rv.DeviceName}
	hold := h.takeHold(h.holdKey(sess), f.Frame)
	f.Frame = 0
	if hold != nil {
		f.Sim.W, f.Sim.H, f.Sim.Orientation, f.Sim.Seen = hold.w, hold.h, hold.orientation, true
		var s *sim.Snapshot
		select {
		case <-hold.snapDone: // snap is written before this closes, and never after
			s = hold.snap
		case <-time.After(3 * time.Second):
		}
		if s != nil {
			f.Sim.App, f.Sim.AppName = cut(s.App.Bundle, 200), cut(s.App.Name, 200)
			if f.Point != nil {
				if e, ok := sim.ElementAt(s.Elements, f.Point.X, f.Point.Y); ok {
					e.Label, e.Value, e.Identifier, e.Role = cut(e.Label, maxText), cut(e.Value, maxText), cut(e.Identifier, 200), cut(e.Role, 50)
					f.Sim.Element = &e
				}
			}
		}
	}
	return hold
}

func (h *Host) simShot(rv Review, hold *simHold, f Feedback) ([]byte, error) {
	var img []byte
	w, hgt := f.Sim.W, f.Sim.H
	if hold != nil {
		img = hold.frame
	} else {
		// No frame was held (a note left without the page's buttons): the screen as it is now.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		up, err := h.Reviews.Upstream(ctx, rv.ID)
		if err != nil {
			return nil, err
		}
		u := *up
		u.Path, u.RawQuery = "/devices/"+url.PathEscape(rv.Device)+"/screenshot", "format=png"
		hdr, err := h.simHeader(ctx, rv.ID)
		if err != nil {
			return nil, err
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		req.Header = hdr
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxFrameBytes))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != 200 {
			var e struct {
				Error *sim.Error `json:"error"`
			}
			if json.Unmarshal(data, &e) == nil && e.Error != nil {
				return nil, fmt.Errorf("the simulator helper: %s", e.Error.Message)
			}
			return nil, fmt.Errorf("the simulator helper answered %s", resp.Status)
		}
		img = data
	}
	return MarkSim(img, w, hgt, f)
}

var markRed = color.RGBA{0xef, 0x44, 0x44, 0xff}

// MarkSim draws a sim note's mark (its pin, the element under it, its drawing) in red on a
// screenshot of the screen, and returns a PNG. screenW and screenH are the screen's size in
// pixels, which the note's coordinates are in; the image may be scaled down from it. Zero
// means the image is at screen size.
func MarkSim(data []byte, screenW, screenH int, f Feedback) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("reading the screenshot: %w", err)
	}
	b := src.Bounds()
	img := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(img, img.Bounds(), src, b.Min, draw.Src)
	sx, sy := 1.0, 1.0
	if screenW > 0 && screenH > 0 {
		sx, sy = float64(b.Dx())/float64(screenW), float64(b.Dy())/float64(screenH)
	}
	unit := math.Max(2, float64(b.Dx())/200) // line width, about 2 px on a 400 px image
	disc := func(cx, cy, r float64) {
		for y := int(cy - r); y <= int(cy+r); y++ {
			for x := int(cx - r); x <= int(cx+r); x++ {
				if dx, dy := float64(x)-cx, float64(y)-cy; dx*dx+dy*dy <= r*r && image.Pt(x, y).In(img.Bounds()) {
					img.SetRGBA(x, y, markRed)
				}
			}
		}
	}
	line := func(x1, y1, x2, y2 float64) {
		n := int(math.Hypot(x2-x1, y2-y1)/(unit/2)) + 1
		for i := 0; i <= n; i++ {
			t := float64(i) / float64(n)
			disc(x1+(x2-x1)*t, y1+(y2-y1)*t, unit/2)
		}
	}
	if f.Sim != nil && f.Sim.Element != nil {
		r := f.Sim.Element.Frame
		x1, y1, x2, y2 := r.X*sx, r.Y*sy, (r.X+r.W)*sx, (r.Y+r.H)*sy
		line(x1, y1, x2, y1)
		line(x2, y1, x2, y2)
		line(x2, y2, x1, y2)
		line(x1, y2, x1, y1)
	}
	for _, s := range f.Strokes {
		for i := 1; i < len(s); i++ {
			line(s[i-1].X*sx, s[i-1].Y*sy, s[i].X*sx, s[i].Y*sy)
		}
		if len(s) == 1 {
			disc(s[0].X*sx, s[0].Y*sy, unit)
		}
	}
	if p := f.Point; p != nil {
		cx, cy, r := p.X*sx, p.Y*sy, unit*7
		// A ring with a dot: visible on light and dark screens.
		for a := 0.0; a < 2*math.Pi; a += 0.02 {
			disc(cx+r*math.Cos(a), cy+r*math.Sin(a), unit*0.8)
		}
		disc(cx, cy, unit*1.6)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// simHeader is the headers for the host's own requests to a sim review's helper: its launch
// token, when the Reviews has one (SimTokens).
func (h *Host) simHeader(ctx context.Context, id string) (http.Header, error) {
	hdr := http.Header{}
	st, ok := h.Reviews.(SimTokens)
	if !ok {
		return hdr, nil
	}
	tok, err := st.SimToken(ctx, id)
	if err != nil {
		return nil, err
	}
	if tok != "" {
		sim.Authorize(hdr, tok)
	}
	return hdr, nil
}
