package termui

// Routes in the terminal (the workspace document v2, wsspec/routes.go): the route's surface is
// drawn like any workspace (a scene is one full panel; a route's layout tiles its panels), then
// the route's overlays in their terminal forms (web/src/shell/routes.ts ADAPT):
//
//	dialog  → a centered box          sheet → a full-screen box
//	popover → an inline list (bottom)  drawer → a side column
//	toast   → a status-line message    menu  → a menu box
//
// A route presented as a dialog or sheet draws its scene the same way, over the route under it.
// While a box is open, focus stays inside it.

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// RouteState is what the host keeps for a routed workspace: the path and the open overlays.
type RouteState struct {
	Path string
	Open []string // overlay ids, the last on top
	// Dismissed is the decision the person set aside with esc (it waits in its thread).
	Dismissed string
	// Filled by each frame.
	Resolved wsspec.Resolved
	Toast    string // a toast to show in the status line
	// Decision is the decision shown as this workspace's own dialog: the route's thread's
	// (1-9 answer, 0 declines). Decisions from elsewhere are the lead's (its system layer).
	Decision       *authapi.Decision
	DecisionThread string
}

// GoMenu is the id of the terminal's own "go to" menu (every route and overlay of the workspace).
const GoMenu = "_go"

// OverlayPrefix starts the panel id of an overlay's elements ("ov-filters/key").
const OverlayPrefix = "ov-"

// TerminalForm is how an overlay kind or presented route draws in the terminal.
func TerminalForm(kind string) string {
	switch kind {
	case "dialog":
		return "centered box"
	case "sheet":
		return "full-screen box"
	case "popover":
		return "inline list"
	case "drawer":
		return "side column"
	case "toast":
		return "status-line message"
	case "menu":
		return "menu box"
	}
	return "centered box"
}

// RouteWorkspace draws ws at the state's path, with its presented route and open overlays.
func (c *Ctx) RouteWorkspace(appTheme json.RawMessage, ws wsspec.Workspace, rs *RouteState, w, h int, termDark bool) []string {
	r := ws.Resolve(rs.Path)
	rs.Resolved, rs.Toast = r, ""
	themes := append([]json.RawMessage{ws.Theme}, r.Themes...)
	theme, _ := json.Marshal(wsspec.MergeTheme(themes...))
	sw := surfaceWorkspace(ws, r, theme)

	type layer struct {
		id string
		o  wsspec.Overlay
	}
	var layers []layer
	if r.Content != nil {
		layers = append(layers, layer{"route", wsspec.Overlay{Kind: kindOfPresent(r.Present), Title: r.Content.Title, Spec: r.Content.Spec}})
	}
	open := rs.Open[:0:0]
	for _, id := range rs.Open {
		o, ok := r.Overlays[id]
		if id == GoMenu {
			o, ok = c.goMenu(ws, r), true
		}
		if !ok {
			continue // not this route's
		}
		open = append(open, id)
		if o.Kind == "toast" {
			rs.Toast = ToastText(o)
			continue
		}
		layers = append(layers, layer{id, o})
	}
	rs.Open = open

	// A drawer takes a column beside the surface; everything else draws over it.
	bw := w
	var drawer *layer
	for i := len(layers) - 1; i >= 0; i-- {
		if layers[i].o.Kind == "drawer" {
			drawer = &layers[i]
			bw = max(w-min(max(w/3, minPanelW), 48), 20)
			break
		}
	}
	lines := c.Workspace(appTheme, sw, bw, h, termDark)
	if drawer != nil {
		col := c.overlayBox(drawer.id, drawer.o, w-bw, h)
		if drawer.o.Anchor == "start" {
			lines = side([][]string{col, lines[:]}, []int{w - bw, bw}, 0)
		} else {
			lines = side([][]string{lines, col}, []int{bw, w - bw}, 0)
		}
	}
	top := ""
	if drawer != nil {
		top = drawer.id
	}
	for _, l := range layers {
		if l.o.Kind == "drawer" {
			continue
		}
		top = l.id
		bx, by, bwid, bh := placeOverlay(l.o, len(l.o.Spec.Elements), w, h)
		box := c.overlayBox(l.id, l.o, bwid, bh)
		lines = spliceBox(lines, box, bx, by)
	}
	// A decision from the thread this route is about: the Decision card in a centered box, on top.
	rs.Decision, rs.DecisionThread = nil, ""
	if id := r.Params["thread"]; id != "" && c.Data != nil {
		for _, t := range c.Data.Threads() {
			if t.ID == id && t.Decision != nil && t.Decision.ID != rs.Dismissed {
				rs.Decision, rs.DecisionThread = t.Decision, id
				bw := min(max(w*3/5, 44), w-2)
				card := c.Decision(DecisionCard{Decision: t.Decision, Source: DecisionSource(t, c.Data.Projects()), Age: DecisionAge(t.Decision, c.Data.Now()), Hint: "1-9 answer · 0 declines · esc later"}, bw-4)
				bh := min(len(card)+2, h)
				for i, l := range card {
					card[i] = " " + l
				}
				lines = spliceBox(lines, c.frame(cmpOr(t.Title, "Decision"), card, bw, bh, true), (w-bw)/2, (h-bh)/2)
				c.focusables = nil // modal: the number keys answer it, esc sets it aside
			}
		}
	}
	if top != "" {
		// Focus stays in the top box while it's open.
		var keep []string
		for _, f := range c.focusables {
			if strings.HasPrefix(f, OverlayPrefix+top+"/") {
				keep = append(keep, f)
			}
		}
		c.focusables = keep
	}
	return lines
}

func kindOfPresent(p string) string {
	switch p {
	case "sheet", "drawer", "popover":
		return p
	}
	return "dialog"
}

// surfaceWorkspace is the workspace the surface draws as: the workspace itself on "/", or a
// stand-in with the route's scene or layout.
func surfaceWorkspace(ws wsspec.Workspace, r wsspec.Resolved, theme json.RawMessage) wsspec.Workspace {
	s := r.Surface
	switch {
	case s.Base:
		out := ws
		out.Theme = theme
		return out
	case s.Scene != nil:
		title := ws.Name
		if r.Under != nil {
			title += " · " + r.Under.Title
		} else if r.Pattern != "/" {
			title += " · " + r.Title
		}
		return wsspec.Workspace{Name: ws.Name, Theme: theme, Layout: wsspec.Layout{Panel: "scene"},
			Panels: map[string]wsspec.Panel{"scene": {Title: title, Icon: "layout", Spec: *s.Scene}}}
	}
	return wsspec.Workspace{Name: ws.Name, Theme: theme, Layout: s.Layout, Panels: s.Panels}
}

// placeOverlay is where an overlay's box goes in w×h: x, y, width, height.
func placeOverlay(o wsspec.Overlay, n, w, h int) (int, int, int, int) {
	switch o.Kind {
	case "sheet":
		return 0, 0, w, h
	case "popover":
		bh := min(max(n+3, 6), h/2, 14)
		bw := min(w, 56)
		return 0, h - bh, bw, bh
	case "menu":
		bw, bh := min(w-2, 40), min(h-2, max(n+3, 6))
		return (w - bw) / 2, (h - bh) / 2, bw, bh
	}
	bw := min(max(w*3/5, 40), w-2)
	bh := min(max(h*3/5, 8), h-2)
	if o.Size == "full" {
		return 0, 0, w, h
	}
	if o.Size == "fit" {
		bh = min(max(n*2+4, 6), h-2)
	}
	return (w - bw) / 2, (h - bh) / 2, bw, bh
}

// overlayBox draws an overlay's spec in a framed box (its elements are "ov-<id>/<key>").
func (c *Ctx) overlayBox(id string, o wsspec.Overlay, w, h int) []string {
	pid := OverlayPrefix + id
	title := o.Title
	if o.Kind != "popover" && o.Kind != "menu" {
		title += "  esc closes"
	}
	if w < 6 || h < 3 {
		return box(nil, w, h)
	}
	body := c.mark("p:"+pid, c.Panel(pid, wsspec.Panel{Title: o.Title, Spec: o.Spec}, w-4, h-2), w-4)
	for i, l := range body {
		body[i] = " " + l
	}
	return c.frame(title, body, w, h, true)
}

// spliceBox draws box over lines at column x, row y.
func spliceBox(lines, box []string, x, y int) []string {
	out := append([]string{}, lines...)
	for i, b := range box {
		row := y + i
		if row < 0 || row >= len(out) {
			continue
		}
		bw := ansi.StringWidth(b)
		l := out[row]
		left := ansi.Truncate(l, x, "")
		left += strings.Repeat(" ", max(x-ansi.StringWidth(left), 0))
		right := ansi.TruncateLeft(l, x+bw, "")
		out[row] = left + "\x1b[m" + b + "\x1b[m" + right
	}
	return out
}

// ToastText is a toast's message: its title and the first text in its spec.
func ToastText(o wsspec.Overlay) string {
	keys := make([]string, 0, len(o.Spec.Elements))
	for k := range o.Spec.Elements {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range append([]string{o.Spec.Root}, keys...) {
		if t, ok := o.Spec.Elements[k].Props["text"].(string); ok && t != "" && t != o.Title {
			return o.Title + ": " + t
		}
	}
	return o.Title
}

// goMenu is the terminal's "go to" menu: the workspace's routes (those its current params can
// fill) and the overlays of the route on screen.
func (c *Ctx) goMenu(ws wsspec.Workspace, r wsspec.Resolved) wsspec.Overlay {
	els := map[string]wsspec.Element{}
	var kids []string
	add := func(label string, action string, params map[string]any) {
		k := "b" + itoa(len(kids))
		els[k] = wsspec.Element{Type: "Button", Props: map[string]any{"label": label, "variant": "ghost"},
			On: map[string]any{"press": map[string]any{"action": action, "params": params}}}
		kids = append(kids, k)
	}
	for _, p := range ws.Patterns() {
		path, ok := wsspec.FillPath(p, r.Params)
		if !ok {
			continue
		}
		mark := "  "
		if path == r.Path {
			mark = "● "
		}
		add(mark+ws.Resolve(path).Title+"  "+path, "navigate", map[string]any{"to": path})
	}
	ids := make([]string, 0, len(r.Overlays))
	for id := range r.Overlays {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		add("  open "+r.Overlays[id].Title+" ("+r.Overlays[id].Kind+")", "openOverlay", map[string]any{"id": id})
	}
	els["s"] = wsspec.Element{Type: "Stack", Props: map[string]any{"gap": 0.0}, Children: kids}
	return wsspec.Overlay{Kind: "menu", Title: "Go to", Spec: wsspec.Spec{Root: "s", Elements: els}}
}
