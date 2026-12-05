package tuinext

// Routes in the terminal UI: a workspace with routes (wsspec/routes.go) draws the route it's on, with
// its overlays in their terminal forms (termui/routes.go). `rux ws Messages /t/97/files` opens a
// route; the navigate, openOverlay and closeOverlay actions move about; picking a thread goes to
// its route (/t/<id>), and a route's :thread selects that thread. Keys: esc closes the top
// overlay (or a route shown as a dialog), backspace goes back a level, ctrl+g lists the routes
// and overlays to go to.

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/rex-agents/r-x/internal/rux/termui"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// routeNav is one workspace's place: its route state and the selection it last followed.
type routeNav struct {
	termui.RouteState
	sel string
}

func usesRoutes(ws wsspec.Workspace) bool { return ws.Routed() || len(ws.Overlays) > 0 }

// nav is the route state of the workspace on screen (made on first use, at the start route
// given on the command line for the first workspace shown).
func (m *Model) nav(ws wsspec.Workspace) *routeNav {
	if m.routes == nil {
		m.routes = map[string]*routeNav{}
	}
	key := strings.ToLower(ws.Name)
	n := m.routes[key]
	if n == nil {
		n = &routeNav{RouteState: termui.RouteState{Path: "/"}}
		if m.startRoute != "" {
			n.Path, m.startRoute = m.startRoute, ""
		}
		m.routes[key] = n
	}
	return n
}

// drawWorkspace draws the workspace on screen: as before, or at its route with its overlays.
func (m *Model) drawWorkspace(w, h int) []string {
	ws := m.workspace()
	if !usesRoutes(ws) {
		return m.ctx.Workspace(m.doc.Theme, ws, w, h, m.termDark)
	}
	n := m.nav(ws)
	// A thread picked in a list moves the route to it (/t/<id>).
	if sel := m.ctx.State.Str("/selection/thread"); sel != "" && sel != n.sel && ws.Routed() {
		if to := ws.PathForSelection(ws.Resolve(n.Path), "thread", sel); to != "" {
			n.Path, n.Open = to, nil
		}
	}
	lines := m.ctx.RouteWorkspace(m.doc.Theme, ws, &n.RouteState, w, h, m.termDark)
	r := n.Resolved
	n.Path = r.Path
	m.ctx.State.Set("/route", map[string]any{"path": r.Path, "pattern": r.Pattern, "params": stringMap(r.Params)})
	for k, at := range wsspec.ParamState {
		if v := r.Params[k]; v != "" && m.ctx.State.Str(at) != v {
			m.ctx.State.Set(at, v)
		}
	}
	n.sel = m.ctx.State.Str("/selection/thread")
	return lines
}

func stringMap(m map[string]string) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

// routeLabel is the route shown after the workspace's name in the top bar ("" on "/").
func (m *Model) routeLabel(ws wsspec.Workspace) string {
	if !usesRoutes(ws) || m.routes == nil {
		return ""
	}
	if n := m.routes[strings.ToLower(ws.Name)]; n != nil && n.Path != "/" && n.Path != "" {
		return " " + n.Path
	}
	return ""
}

// routeAction does the route actions (navigate, openOverlay, closeOverlay); ok is false for others.
func (m *Model) routeAction(a termui.Action) (tea.Cmd, bool) {
	ws := m.workspace()
	switch a.Name {
	case "navigate":
		to, _ := a.Params["to"].(string)
		n := m.nav(ws)
		if p := ws.Link(ws.Resolve(n.Path), to); p != "" {
			n.Path, n.Open = p, nil
			m.ctx.Focus = ""
		}
		return m.syncFocus(), true
	case "openOverlay":
		id, _ := a.Params["id"].(string)
		n := m.nav(ws)
		o, ok := ws.Resolve(n.Path).Overlays[id]
		if !ok {
			return nil, true
		}
		if o.Kind == "toast" { // the system layer's toast box (system.go), bottom right
			text := strings.TrimPrefix(termui.ToastText(o), o.Title+": ")
			if text == o.Title {
				text = ""
			}
			m.showToast("lead", "", o.Title, text, "")
			return nil, true
		}
		n.Open = append(without(n.Open, id), id)
		m.ctx.Focus = ""
		return m.syncFocus(), true
	case "closeOverlay":
		id, _ := a.Params["id"].(string)
		m.closeOverlay(ws, id)
		return m.syncFocus(), true
	}
	return nil, false
}

func without(xs []string, x string) []string {
	var out []string
	for _, v := range xs {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}

// closeOverlay closes an overlay (the top one without an id), else a presented route.
func (m *Model) closeOverlay(ws wsspec.Workspace, id string) bool {
	n := m.nav(ws)
	switch {
	case id != "":
		n.Open = without(n.Open, id)
	case len(n.Open) > 0:
		n.Open = n.Open[:len(n.Open)-1]
	default:
		r := ws.Resolve(n.Path)
		if r.Under == nil {
			return false
		}
		n.Path = r.Under.Path
	}
	m.ctx.Focus = ""
	return true
}

// routeKey handles the route keys: esc, backspace and ctrl+g.
func (m *Model) routeKey(s string) (tea.Cmd, bool) {
	ws := m.workspace()
	if !usesRoutes(ws) {
		return nil, false
	}
	n := m.nav(ws)
	if d := n.Decision; d != nil { // this route's thread's decision, as the workspace's own dialog
		if s == "esc" {
			n.Dismissed = d.ID
			return m.syncFocus(), true
		}
		if len(s) == 1 && s[0] >= '0' && s[0] <= '9' {
			return m.decide(n.DecisionThread, d, int(s[0]-'0')), true
		}
	}
	switch s {
	case "esc":
		if m.closeOverlay(ws, "") {
			return m.syncFocus(), true
		}
	case "backspace":
		if m.ctx.Typing() {
			return nil, false
		}
		if to := ws.Back(ws.Resolve(n.Path)); to != "" {
			n.Path, n.Open = to, nil
			m.ctx.Focus = ""
			return m.syncFocus(), true
		}
	case "ctrl+g":
		if len(n.Open) > 0 && n.Open[len(n.Open)-1] == termui.GoMenu {
			n.Open = n.Open[:len(n.Open)-1]
		} else {
			n.Open = append(without(n.Open, termui.GoMenu), termui.GoMenu)
		}
		m.ctx.Focus = ""
		return m.syncFocus(), true
	}
	return nil, false
}

// routeHints are the status line's hints for a routed workspace.
func (m *Model) routeHints() []string {
	ws := m.workspace()
	if !usesRoutes(ws) {
		return nil
	}
	if n := m.routes[strings.ToLower(ws.Name)]; n != nil && n.Decision != nil {
		return []string{"1-9 answer", "0 decline", "esc later"}
	}
	hints := []string{"ctrl+g go"}
	if n := m.routes[strings.ToLower(ws.Name)]; n != nil && (len(n.Open) > 0 || n.Resolved.Under != nil) {
		hints = append(hints, "esc close")
	} else if n != nil && n.Path != "/" {
		hints = append(hints, "⌫ back")
	}
	return hints
}
