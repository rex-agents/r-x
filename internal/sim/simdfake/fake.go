// Package simdfake is a fake rox-simd (docs/research/rox-simd-spec.md) for tests and demos: the
// JSON-lines Unix socket, GET /devices, GET /devices/{udid}/screenshot and the WebSocket stream
// with its binary JPEG frames, error codes included. Its "simulators" are drawn in Go: a home
// screen and a few Settings pages that respond to taps, typing and the home button, so a client
// can be driven end to end without a Mac.
//
// Behaviour the spec leaves open is chosen here the way rux expects it (docs/rux/sim.md,
// "Protocol assumptions"), so tests pin those choices down.
package simdfake

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/rex-agents/r-x/internal/sim"
)

// Input is one input or lifecycle request the fake received.
type Input struct {
	Device string         `json:"device"`
	Op     string         `json:"op"`
	Fields map[string]any `json:"fields"`
	Via    string         `json:"via"` // "socket" or "ws"
}

// Fake is a fake rox-simd.
type Fake struct {
	// CheckOutput is what `rox-simd check` prints (rux sim doctor shows it).
	CheckOutput string
	// Token, when set, is the launch token HTTP requests must carry, as rox-simd requires; they
	// also need a loopback Host and no Origin but their own.
	Token string

	mu          sync.Mutex
	devices     []*device
	inputs      []Input
	unsupported map[string]string
	changed     chan struct{}
	frames      int
	dir         string
	stop        chan struct{}
	stopOnce    sync.Once
}

type point struct{ x, y float64 }

type device struct {
	sim.Device
	orientation string
	screen      string // home, settings, general, about, safari, demo
	search      string
	address     string
	focus       string // the focused field's label
	touch       *point // the last tap, drawn for one frame
	down        *point // touch down, until up
	apps        []sim.App
	gen         uint64
}

// New returns a fake with a booted iPhone and a shut-down iPad.
func New() *Fake {
	dir, _ := os.MkdirTemp("", "simdfake-")
	f := &Fake{changed: make(chan struct{}), unsupported: map[string]string{}, dir: dir, stop: make(chan struct{}),
		CheckOutput: "rox-simd (fake) 0.0.0\nxcode 26.1 (17B55)\nframes      ok\ninput       ok\naccessibility ok\n"}
	system := []sim.App{{Bundle: "com.apple.Preferences", Name: "Settings", Type: "system"}, {Bundle: "com.apple.mobilesafari", Name: "Safari", Type: "system"}}
	f.devices = []*device{
		{Device: sim.Device{UDID: "FAKE-IPHONE-17-PRO", Name: "iPhone 17 Pro", Runtime: "iOS 26.1", State: "Booted",
			Size: sim.Size{W: 1206, H: 2622}, Scale: 3}, orientation: "portrait", screen: "home", apps: slices.Clone(system)},
		{Device: sim.Device{UDID: "FAKE-IPAD-AIR", Name: "iPad Air 11-inch (M3)", Runtime: "iOS 26.1", State: "Shutdown",
			Size: sim.Size{W: 1640, H: 2360}, Scale: 2}, orientation: "portrait", screen: "home", apps: slices.Clone(system)},
	}
	return f
}

// Close stops animation and removes the fake's screenshots.
func (f *Fake) Close() {
	f.stopOnce.Do(func() { close(f.stop) })
	os.RemoveAll(f.dir)
}

// Inputs are the requests received so far, oldest first.
func (f *Fake) Inputs() []Input {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.inputs)
}

// Frames is how many frames the fake has streamed.
func (f *Fake) Frames() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.frames
}

// SetUnsupported makes op fail with code unsupported and msg.
func (f *Fake) SetUnsupported(op, msg string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unsupported[op] = msg
}

// AddDevice adds an iPhone 17 Pro-shaped device, as `simctl create` would (the ios-sim action
// makes one per thread), in state ("Booted", "Shutdown").
func (f *Fake) AddDevice(udid, name, state string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.devices = append(f.devices, &device{Device: sim.Device{UDID: udid, Name: name, Runtime: "iOS 26.1", State: state,
		Size: sim.Size{W: 1206, H: 2622}, Scale: 3}, orientation: "portrait", screen: "home", apps: slices.Clone(f.devices[0].apps)})
}

// SetState sets a device's state ("Booted", "Shutdown", "Booting").
func (f *Fake) SetState(udid, state string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d := f.find(udid); d != nil {
		d.State = state
		f.bumpLocked(d)
	}
}

// Rotate turns a device between portrait and landscape; viewers get "size" first.
func (f *Fake) Rotate(udid string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d := f.find(udid); d != nil {
		d.Size.W, d.Size.H = d.Size.H, d.Size.W
		d.orientation = map[string]string{"portrait": "landscape", "landscape": "portrait"}[d.orientation]
		f.bumpLocked(d)
	}
}

// Animate changes every booted screen every interval (the status bar's clock), so a viewer gets
// a stream of frames without input.
func (f *Fake) Animate(every time.Duration) {
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-f.stop:
				return
			case <-t.C:
				f.mu.Lock()
				for _, d := range f.devices {
					if d.Booted() {
						f.bumpLocked(d)
					}
				}
				f.mu.Unlock()
			}
		}
	}()
}

func (f *Fake) bumpLocked(d *device) {
	d.gen++
	close(f.changed)
	f.changed = make(chan struct{})
}

func (f *Fake) find(key string) *device {
	for _, d := range f.devices {
		if d.UDID == key || strings.EqualFold(d.Name, key) {
			return d
		}
	}
	return nil
}

func apiErr(code, format string, a ...any) *sim.Error {
	return &sim.Error{Code: code, Message: fmt.Sprintf(format, a...)}
}

// ---- the screens ----

var yes = true

func el(role, label, value string, x, y, w, h float64, depth int) sim.Element {
	return sim.Element{Role: role, Label: label, Value: value, Frame: sim.Rect{X: x, Y: y, W: w, H: h}, Depth: depth, Enabled: &yes}
}

func (d *device) app() sim.App {
	switch d.screen {
	case "home":
		return sim.App{Bundle: "com.apple.springboard", Name: "Home Screen"}
	case "safari":
		return sim.App{Bundle: "com.apple.mobilesafari", Name: "Safari"}
	case "demo":
		return sim.App{Bundle: "com.example.demo", Name: "Demo"}
	}
	return sim.App{Bundle: "com.apple.Preferences", Name: "Settings"}
}

// elements are the screen's accessibility elements, in device pixels of portrait.
// elements are the snapshot's elements: the app element itself isn't one, and its children have
// depth 0, as in rox-simd.
func (d *device) elements() []sim.Element {
	var out []sim.Element
	for _, e := range d.tree() {
		if e.Depth == 0 {
			continue // the app (a full-screen group)
		}
		e.Depth--
		out = append(out, e)
	}
	return out
}

// tree is the screen with its app element, in screen pixels.
func (d *device) tree() []sim.Element {
	w := float64(d.Size.W)
	cells := func(y float64, rows ...[2]string) []sim.Element {
		var out []sim.Element
		for i, r := range rows {
			out = append(out, el("cell", r[0], r[1], 48, y+float64(i)*140, w-96, 132, 2))
		}
		return out
	}
	page := func(title string) []sim.Element {
		return []sim.Element{el("group", "", "", 0, 0, w, float64(d.Size.H), 0), el("heading", title, "", 48, 300, w-96, 110, 1)}
	}
	switch d.screen {
	case "home":
		out := []sim.Element{el("group", "", "", 0, 0, w, float64(d.Size.H), 0)}
		for i, a := range d.apps {
			col, row := i%4, i/4
			out = append(out, el("button", a.Name, "", 80+float64(col)*(w-160)/4, 260+float64(row)*330, 220, 220, 1))
		}
		return out
	case "settings":
		out := page("Settings")
		out = append(out, el("searchfield", "Search", d.search, 48, 460, w-96, 110, 1))
		return append(out, cells(640, [2]string{"Wi-Fi", "On"}, [2]string{"Bluetooth", "On"}, [2]string{"General", ""},
			[2]string{"Accessibility", ""}, [2]string{"Privacy & Security", ""})...)
	case "general":
		out := page("General")
		out = append(out, el("button", "Settings", "", 24, 170, 300, 100, 1))
		return append(out, cells(480, [2]string{"About", ""}, [2]string{"Software Update", ""}, [2]string{"AirDrop", ""})...)
	case "about":
		out := page("About")
		out = append(out, el("button", "General", "", 24, 170, 300, 100, 1))
		return append(out, cells(480, [2]string{"Name", "iPhone"}, [2]string{"iOS Version", strings.TrimPrefix(d.Runtime, "iOS ")},
			[2]string{"Model Name", d.Name})...)
	case "safari":
		out := []sim.Element{el("group", "", "", 0, 0, w, float64(d.Size.H), 0),
			el("textfield", "Address", d.address, 48, float64(d.Size.H)-300, w-96, 120, 1)}
		if strings.HasSuffix(d.address, "\n") || strings.Contains(d.address, ".") && d.focus == "" {
			out = append(out, el("heading", "Loaded "+strings.TrimSpace(d.address), "", 48, 300, w-96, 110, 1))
		}
		return out
	case "demo":
		out := page("Demo")
		return append(out, el("button", "Buy now", "", 48, 600, w-96, 140, 1), el("text", "Total: 0.00", "", 48, 800, w-96, 90, 1))
	}
	return nil
}

// tapAt acts on the element under a tap.
func (d *device) tapAt(x, y float64) {
	d.touch = &point{x, y}
	e, ok := sim.ElementAt(d.elements(), x, y)
	if !ok {
		return
	}
	d.focus = ""
	switch {
	case d.screen == "home" && e.Role == "button":
		for _, a := range d.apps {
			if a.Name == e.Label {
				d.launch(a)
			}
		}
	case e.Role == "searchfield" || e.Role == "textfield":
		d.focus = e.Label
	case e.Label == "General" && (d.screen == "settings" || d.screen == "about"):
		d.screen = "general"
	case e.Label == "Settings" && d.screen == "general":
		d.screen = "settings"
	case e.Label == "About" && d.screen == "general":
		d.screen = "about"
	}
}

func (d *device) launch(a sim.App) {
	switch a.Bundle {
	case "com.apple.Preferences":
		d.screen = "settings"
	case "com.apple.mobilesafari":
		d.screen = "safari"
	default:
		d.screen = "demo"
	}
}

var keyNames = map[string]bool{"enter": true, "escape": true, "backspace": true, "tab": true, "space": true,
	"up": true, "down": true, "left": true, "right": true, "home": true, "end": true, "pageup": true, "pagedown": true}

func validKey(name string) bool {
	if len([]rune(name)) == 1 {
		return true // a single character, as on a US keyboard
	}
	if keyNames[name] {
		return true
	}
	if n, ok := strings.CutPrefix(name, "f"); ok {
		i, err := strconv.Atoi(n)
		return err == nil && i >= 1 && i <= 12
	}
	return false
}

// ---- requests ----

func num(v any) (float64, bool) {
	n, ok := v.(float64)
	return n, ok && !math.IsNaN(n)
}

// do runs one request against the fake. It's shared by the socket and the WebSocket (where the
// device is the stream's).
func (f *Fake) do(op string, req map[string]any, via string) (map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if msg, ok := f.unsupported[op]; ok {
		return nil, apiErr(sim.CodeUnsupported, "%s", msg)
	}
	switch op {
	case "devices":
		return map[string]any{"devices": f.deviceList()}, nil
	case "check":
		return f.checkLocked(), nil
	case "version":
		return map[string]any{"version": "fake"}, nil
	}
	key, _ := req["udid"].(string)
	if key == "" && op == "boot" {
		key, _ = req["name"].(string)
	}
	if key == "" {
		return nil, apiErr(sim.CodeBadRequest, "%s needs a udid", op)
	}
	d := f.find(key)
	if d == nil || (op != "boot" && d.UDID != key) {
		return nil, apiErr(sim.CodeNotFound, "No simulator with udid %s. `rux sim devices` lists them.", key)
	}
	fields := map[string]any{}
	for k, v := range req {
		if k != "id" && k != "op" && k != "udid" {
			fields[k] = v
		}
	}
	f.inputs = append(f.inputs, Input{Device: d.UDID, Op: op, Fields: fields, Via: via})
	switch op {
	case "boot":
		if d.State != "Booted" {
			d.State, d.screen = "Booted", "home"
			f.bumpLocked(d)
		}
		return map[string]any{"udid": d.UDID, "state": d.State, "settled": true, "elapsed_ms": 1}, nil
	case "shutdown":
		d.State = "Shutdown"
		f.bumpLocked(d)
		return map[string]any{"udid": d.UDID, "state": d.State}, nil
	}
	switch d.State {
	case "Booted":
	case "Booting":
		return nil, apiErr(sim.CodeBooting, "%s is still booting", d.Name)
	default:
		return nil, apiErr(sim.CodeNotBooted, "%s isn't booted. Boot it with `rux sim boot`.", d.Name)
	}
	defer f.bumpLocked(d)
	switch op {
	case "install":
		p, _ := req["path"].(string)
		if p == "" {
			return nil, apiErr(sim.CodeBadRequest, "install needs a path")
		}
		name := strings.TrimSuffix(filepath.Base(p), ".app")
		bundle := "com.example." + strings.ToLower(name)
		if !slices.ContainsFunc(d.apps, func(a sim.App) bool { return a.Bundle == bundle }) {
			d.apps = append(d.apps, sim.App{Bundle: bundle, Name: name, Type: "user"})
		}
		return map[string]any{"bundle": bundle}, nil
	case "launch":
		b, _ := req["bundle"].(string)
		n, _ := req["name"].(string)
		for _, a := range d.apps {
			if (b != "" && a.Bundle == b) || (n != "" && strings.EqualFold(a.Name, n)) {
				d.launch(a)
				return map[string]any{"frontmost": true, "bundle": a.Bundle, "pid": 4242}, nil
			}
		}
		return nil, apiErr(sim.CodeNotFound, "No app %s%s on %s. `rux sim apps` lists them.", b, n, d.Name)
	case "terminate":
		b, _ := req["bundle"].(string)
		if d.app().Bundle == b {
			d.screen = "home"
		}
		return nil, nil
	case "openurl":
		u, _ := req["url"].(string)
		if u == "" {
			return nil, apiErr(sim.CodeBadRequest, "openurl needs a url")
		}
		d.screen, d.address = "safari", u
		return nil, nil
	case "apps":
		apps := slices.Clone(d.apps)
		slices.SortStableFunc(apps, func(a, b sim.App) int {
			if a.User() != b.User() {
				if a.User() {
					return -1
				}
				return 1
			}
			return 0
		})
		return map[string]any{"apps": apps}, nil
	case "screenshot":
		format, _ := req["format"].(string)
		data, ext, err := f.encodeLocked(d, 0, format)
		if err != nil {
			return nil, err
		}
		p := filepath.Join(f.dir, fmt.Sprintf("%s-%d.%s", d.UDID, time.Now().UnixNano(), ext))
		if err := os.WriteFile(p, data, 0o600); err != nil {
			return nil, apiErr(sim.CodeInternal, "%v", err)
		}
		return map[string]any{"path": p, "w": d.Size.W, "h": d.Size.H}, nil
	case "snapshot":
		els := d.elements()
		if b, _ := req["interactive_only"].(bool); b {
			els = slices.DeleteFunc(els, func(e sim.Element) bool { return !e.Interactive() })
		}
		app := d.app()
		app.PID = 4242
		return map[string]any{"app": app, "size": d.Size, "orientation": d.orientation, "settled": true, "elapsed_ms": 5, "elements": els}, nil
	case "tap":
		x, okx := num(req["x"])
		y, oky := num(req["y"])
		if !okx || !oky {
			return nil, apiErr(sim.CodeBadRequest, "tap needs x and y")
		}
		d.tapAt(x, y)
		return nil, nil
	case "touch":
		x, okx := num(req["x"])
		y, oky := num(req["y"])
		phase, _ := req["phase"].(string)
		if !okx || !oky {
			return nil, apiErr(sim.CodeBadRequest, "touch needs x and y")
		}
		switch phase {
		case "down":
			d.down = &point{x, y}
		case "move":
		case "up":
			if d.down != nil && math.Hypot(d.down.x-x, d.down.y-y) < 30 {
				d.tapAt(d.down.x, d.down.y)
			} else if d.down != nil && x-d.down.x > 200 && d.down.x < 60 {
				d.back()
			}
			d.down = nil
		default:
			return nil, apiErr(sim.CodeBadRequest, "touch phase must be down, move or up")
		}
		return nil, nil
	case "swipe":
		var p [4]float64
		for i, k := range []string{"x1", "y1", "x2", "y2"} {
			n, ok := num(req[k])
			if !ok {
				return nil, apiErr(sim.CodeBadRequest, "swipe needs x1, y1, x2 and y2")
			}
			p[i] = n
		}
		if p[2]-p[0] > 200 && p[0] < 60 {
			d.back()
		}
		return nil, nil
	case "key":
		name, _ := req["name"].(string)
		if _, isUsage := num(req["usage"]); !isUsage && !validKey(name) {
			return nil, apiErr(sim.CodeBadRequest, "unknown key %q", name)
		}
		if name == "enter" && d.focus != "" {
			d.focus = ""
		}
		if name == "backspace" && d.focus == "Search" && d.search != "" {
			d.search = d.search[:len(d.search)-1]
		}
		return nil, nil
	case "text":
		s, ok := req["text"].(string)
		if !ok {
			s, _ = req["string"].(string)
		}
		var bad []string
		for _, r := range s {
			if (r < 0x20 || r > 0x7e) && r != '\n' && r != '\t' {
				bad = append(bad, strconv.QuoteRune(r))
			}
		}
		if len(bad) > 0 {
			return nil, apiErr(sim.CodeBadRequest, "can't type %s on a US keyboard; nothing was typed", strings.Join(bad, ", "))
		}
		switch d.focus {
		case "Search":
			d.search += s
		case "Address":
			d.address += s
		}
		return map[string]any{"typed": len([]rune(s))}, nil
	case "button":
		b, ok := req["button"].(string)
		if !ok {
			b, _ = req["name"].(string)
		}
		switch b {
		case "home":
			d.screen, d.focus = "home", ""
		case "lock", "side", "siri", "volumeup", "volumedown":
		default:
			return nil, apiErr(sim.CodeBadRequest, "unknown button %q", b)
		}
		return nil, nil
	case "keyframe":
		return nil, nil
	}
	return nil, apiErr(sim.CodeBadRequest, "unknown op %q", op)
}

func (d *device) back() {
	switch d.screen {
	case "general":
		d.screen = "settings"
	case "about":
		d.screen = "general"
	}
}

func (f *Fake) deviceList() []sim.Device {
	var out []sim.Device
	for _, d := range f.devices {
		out = append(out, d.Device)
	}
	return out
}

// ---- drawing ----

var (
	bg      = color.RGBA{0xf2, 0xf2, 0xf7, 0xff}
	ink     = color.RGBA{0x11, 0x11, 0x11, 0xff}
	grey    = color.RGBA{0x8e, 0x8e, 0x93, 0xff}
	blue    = color.RGBA{0x0a, 0x84, 0xff, 0xff}
	white   = color.RGBA{0xff, 0xff, 0xff, 0xff}
	field   = color.RGBA{0xe3, 0xe3, 0xe8, 0xff}
	iconBGs = []color.RGBA{{0x8e, 0x8e, 0x93, 0xff}, {0x0a, 0x84, 0xff, 0xff}, {0xff, 0x9f, 0x0a, 0xff}, {0x30, 0xd1, 0x58, 0xff}, {0xbf, 0x5a, 0xf2, 0xff}}
)

// render draws the device's screen at most maxW pixels wide (0: native).
func (f *Fake) renderLocked(d *device, maxW int) image.Image {
	W, H := float64(d.Size.W), float64(d.Size.H)
	s := 1.0
	if maxW > 0 && float64(maxW) < W {
		s = float64(maxW) / W
	}
	img := image.NewRGBA(image.Rect(0, 0, int(W*s+0.5), int(H*s+0.5)))
	fill := func(x, y, w, h float64, c color.Color) {
		draw.Draw(img, image.Rect(int(x*s), int(y*s), int((x+w)*s+0.5), int((y+h)*s+0.5)), image.NewUniform(c), image.Point{}, draw.Src)
	}
	text := func(str string, x, y, px float64, c color.Color) { drawText(img, str, x*s, y*s, px*s, c) }
	screenBG := bg
	if d.screen == "home" {
		screenBG = color.RGBA{0x1c, 0x3d, 0x5a, 0xff}
	}
	if !d.Booted() {
		screenBG = color.RGBA{0, 0, 0, 0xff}
	}
	fill(0, 0, W, H, screenBG)
	if !d.Booted() {
		return img
	}
	// The status bar: a clock that moves with each change, so frames differ.
	clock := fmt.Sprintf("9:%02d", 41+int(d.gen%19))
	barInk := color.Color(ink)
	if d.screen == "home" {
		barInk = white
	}
	text(clock, 90, 70, 9, barInk)
	text(fmt.Sprintf("FRAME %d", d.gen), W-90-textWidth(fmt.Sprintf("FRAME %d", d.gen), 5), 80, 5, grey)
	for i, e := range d.elements() {
		r := e.Frame
		switch e.Role {
		case "heading":
			text(e.Label, r.X, r.Y+20, 12, ink)
		case "cell":
			fill(r.X, r.Y, r.W, r.H, white)
			text(e.Label, r.X+48, r.Y+r.H/2-28, 8, ink)
			if e.Value != "" {
				text(e.Value, r.X+r.W-90-textWidth(e.Value, 8), r.Y+r.H/2-28, 8, grey)
			} else {
				text(">", r.X+r.W-80, r.Y+r.H/2-28, 8, grey)
			}
		case "searchfield", "textfield":
			fill(r.X, r.Y, r.W, r.H, field)
			v, c := e.Value, ink
			if v == "" {
				v, c = e.Label, grey
			}
			if d.focus == e.Label {
				v += "_"
			}
			text(strings.TrimSpace(v), r.X+40, r.Y+r.H/2-24, 7, c)
		case "button":
			if d.screen == "home" {
				fill(r.X, r.Y, r.W, r.H, iconBGs[i%len(iconBGs)])
				text(e.Label[:1], r.X+r.W/2-30, r.Y+r.H/2-42, 12, white)
				text(e.Label, r.X+r.W/2-textWidth(e.Label, 4)/2, r.Y+r.H+20, 4, white)
			} else if r.H >= 130 {
				fill(r.X, r.Y, r.W, r.H, blue)
				text(e.Label, r.X+r.W/2-textWidth(e.Label, 8)/2, r.Y+r.H/2-28, 8, white)
			} else {
				text("< "+e.Label, r.X, r.Y+r.H/2-28, 8, blue)
			}
		case "text":
			text(e.Label, r.X, r.Y, 7, ink)
		}
	}
	if t := d.touch; t != nil {
		rad := 46.0
		for yy := -rad; yy <= rad; yy++ {
			half := math.Sqrt(rad*rad - yy*yy)
			fill(t.x-half, t.y+yy, 2*half, 1, color.RGBA{0x66, 0x66, 0x66, 0xff})
		}
		d.touch = nil
	}
	return img
}

func (f *Fake) encodeLocked(d *device, maxW int, format string) ([]byte, string, error) {
	img := f.renderLocked(d, maxW)
	var buf bytes.Buffer
	switch format {
	case "", "png":
		png.Encode(&buf, img)
		return buf.Bytes(), "png", nil
	case "jpeg", "jpg":
		jpeg.Encode(&buf, img, &jpeg.Options{Quality: 70})
		return buf.Bytes(), "jpg", nil
	}
	return nil, "", apiErr(sim.CodeBadRequest, "format must be png or jpeg")
}

// ---- the socket ----

// ServeSocket answers JSON lines on ln until it closes.
func (f *Fake) ServeSocket(ln net.Listener) error {
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		go f.serveConn(c)
	}
}

func (f *Fake) serveConn(c net.Conn) {
	defer c.Close()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 1<<16), 1<<20)
	for sc.Scan() {
		var req map[string]any
		var resp map[string]any
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			resp = map[string]any{"ok": false, "error": apiErr(sim.CodeBadRequest, "bad JSON: %v", err)}
		} else {
			op, _ := req["op"].(string)
			if op == "keyframe" {
				op = "" // a stream op
			}
			out, err := f.do(op, req, "socket")
			resp = map[string]any{"ok": err == nil}
			for k, v := range out {
				resp[k] = v
			}
			if err != nil {
				resp["error"] = asAPI(err)
			}
			resp["id"] = req["id"]
		}
		line, _ := json.Marshal(resp)
		if _, err := c.Write(append(line, '\n')); err != nil {
			return
		}
	}
}

func asAPI(err error) *sim.Error {
	var e *sim.Error
	if errors.As(err, &e) {
		return e
	}
	return &sim.Error{Code: sim.CodeInternal, Message: err.Error()}
}

// ---- HTTP and WebSocket ----

var httpStatus = map[string]int{sim.CodeNotFound: 404, sim.CodeNotBooted: 409, sim.CodeBooting: 409,
	sim.CodeUnsupported: 501, sim.CodeBadRequest: 400, sim.CodeTimeout: 504, sim.CodeInternal: 500}

// Handler serves GET /devices, GET /devices/{udid}/screenshot and the stream.
func (f *Fake) Handler() http.Handler {
	mux := http.NewServeMux()
	fail := func(w http.ResponseWriter, err error) {
		e := asAPI(err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(httpStatus[e.Code])
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": e})
	}
	mux.HandleFunc("GET /devices", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		list := f.deviceList()
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "devices": list})
	})
	mux.HandleFunc("GET /devices/{udid}/screenshot", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		d := f.find(r.PathValue("udid"))
		if d == nil || d.UDID != r.PathValue("udid") {
			f.mu.Unlock()
			fail(w, apiErr(sim.CodeNotFound, "No simulator with udid %s.", r.PathValue("udid")))
			return
		}
		if !d.Booted() {
			f.mu.Unlock()
			fail(w, apiErr(sim.CodeNotBooted, "%s isn't booted.", d.Name))
			return
		}
		data, ext, err := f.encodeLocked(d, 0, r.URL.Query().Get("format"))
		f.mu.Unlock()
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Content-Type", map[string]string{"png": "image/png", "jpg": "image/jpeg"}[ext])
		w.Write(data)
	})
	mux.HandleFunc("GET /devices/{udid}/stream", f.stream)
	mux.HandleFunc("GET /check", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		out := f.checkLocked()
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.Token != "" {
			host := strings.ToLower(r.Host)
			name := host
			if h, _, err := net.SplitHostPort(host); err == nil {
				name = h
			}
			if name != "127.0.0.1" && name != "localhost" || (r.Header.Get("Origin") != "" && strings.ToLower(r.Header.Get("Origin")) != "http://"+host) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			if r.Header.Get("Authorization") != "Bearer "+f.Token {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func (f *Fake) stream(w http.ResponseWriter, r *http.Request) {
	udid := r.PathValue("udid")
	f.mu.Lock()
	d := f.find(udid)
	if d != nil && d.UDID != udid {
		d = nil
	}
	f.mu.Unlock()
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := r.Context()
	sendErr := func(e *sim.Error) {
		b, _ := json.Marshal(map[string]any{"type": "error", "code": e.Code, "message": e.Message})
		c.Write(ctx, websocket.MessageText, b)
	}
	if d == nil {
		sendErr(apiErr(sim.CodeNotFound, "No simulator with udid %s.", udid))
		c.Close(websocket.StatusPolicyViolation, "not_found")
		return
	}
	q := r.URL.Query()
	if fm := q.Get("format"); fm != "" && fm != "jpeg" {
		sendErr(apiErr(sim.CodeUnsupported, "format %s is phase B; this helper streams jpeg", fm))
		c.Close(websocket.StatusPolicyViolation, "unsupported")
		return
	}
	maxW, _ := strconv.Atoi(q.Get("max_width"))
	fps, _ := strconv.Atoi(q.Get("fps"))
	if fps < 1 || fps > 60 {
		fps = 30
	}
	keyframe := make(chan struct{}, 1)
	go func() {
		for {
			typ, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			if typ != websocket.MessageText {
				continue
			}
			var req map[string]any
			if json.Unmarshal(data, &req) != nil {
				sendErr(apiErr(sim.CodeBadRequest, "bad JSON"))
				continue
			}
			op, _ := req["op"].(string)
			req["udid"] = udid
			out, err := f.do(op, req, "ws")
			if op == "keyframe" {
				select {
				case keyframe <- struct{}{}:
				default:
				}
			}
			id, hasID := req["id"]
			switch {
			case err != nil:
				e := asAPI(err)
				m := map[string]any{"type": "error", "code": e.Code, "message": e.Message}
				if hasID {
					m["id"] = id
				}
				b, _ := json.Marshal(m)
				c.Write(ctx, websocket.MessageText, b)
			case hasID:
				resp := map[string]any{"type": "result", "id": id, "ok": err == nil}
				for k, v := range out {
					resp[k] = v
				}
				b, _ := json.Marshal(resp)
				c.Write(ctx, websocket.MessageText, b)
			}
		}
	}()
	var sentGen uint64
	var sentSize sim.Size
	first := true
	minGap := time.Second / time.Duration(fps)
	var last time.Time
	for {
		f.mu.Lock()
		changed := f.changed
		gen, size := d.gen, d.Size
		if first || size != sentSize {
			typ := "hello"
			if !first {
				typ = "size"
			}
			fw, fh := size.W, size.H
			if maxW > 0 && maxW < fw {
				fw, fh = maxW, int(float64(size.H)*float64(maxW)/float64(size.W)+0.5)
			}
			hello, _ := json.Marshal(sim.Hello{Type: typ, W: size.W, H: size.H, FrameW: fw, FrameH: fh, Scale: d.Scale, Orientation: d.orientation, Format: "jpeg"})
			f.mu.Unlock()
			if c.Write(ctx, websocket.MessageText, hello) != nil {
				return
			}
			f.mu.Lock()
			sentSize = size
		}
		var frame []byte
		if first || gen != sentGen {
			data, _, _ := f.encodeLocked(d, maxW, "jpeg")
			frame = sim.EncodeFrame(sim.FrameJPEG, uint64(time.Now().UnixMicro()), data)
			f.frames++
		}
		f.mu.Unlock()
		first = false
		if frame != nil {
			if wait := minGap - time.Since(last); wait > 0 {
				time.Sleep(wait)
			}
			last = time.Now()
			if c.Write(ctx, websocket.MessageBinary, frame) != nil {
				return
			}
			sentGen = gen
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-f.stop:
			c.Close(websocket.StatusGoingAway, "")
			return
		case <-changed:
		case <-keyframe:
			sentGen = ^uint64(0)
		}
	}
}

// Server is a fake listening on a socket and a TCP address.
type Server struct {
	*Fake
	Sock string // the Unix socket
	URL  string // http://127.0.0.1:PORT
	sl   net.Listener
	hs   *http.Server
}

// Start runs f on a Unix socket at sock and HTTP on addr ("127.0.0.1:0" for any port).
func Start(f *Fake, sock, addr string) (*Server, error) {
	os.MkdirAll(filepath.Dir(sock), 0o700)
	os.Remove(sock)
	sl, err := net.Listen("unix", sock)
	if err != nil {
		return nil, err
	}
	os.Chmod(sock, 0o600)
	tl, err := net.Listen("tcp", addr)
	if err != nil {
		sl.Close()
		return nil, err
	}
	s := &Server{Fake: f, Sock: sock, URL: "http://" + tl.Addr().String(), sl: sl, hs: &http.Server{Handler: f.Handler()}}
	go f.ServeSocket(sl)
	go s.hs.Serve(tl)
	return s, nil
}

// Close stops the listeners and the fake.
func (s *Server) Close() {
	s.Fake.Close()
	s.sl.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	s.hs.Shutdown(ctx)
	s.hs.Close()
}

// checkLocked is the check report (the socket's check op and GET /check).
func (f *Fake) checkLocked() map[string]any {
	feats := []map[string]any{}
	for _, name := range []string{"gui-session", "lifecycle", "coresimulator", "frames", "input", "snapshot"} {
		ok, detail := true, "fake"
		for op, msg := range f.unsupported {
			if op == name || (name == "snapshot" && op == "snapshot") {
				ok, detail = false, msg
			}
		}
		feats = append(feats, map[string]any{"feature": name, "ok": ok, "detail": detail})
	}
	return map[string]any{"version": "fake", "xcode": "27.2 (27B52)", "macos": "26.6.2", "developer_dir": "/Applications/Xcode.app/Contents/Developer",
		"gui_session": true, "features": feats}
}
