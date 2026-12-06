// Package termui renders a /next workspace (internal/rux/wsspec) in the terminal: the same
// document, catalog and json-render specs the web app draws with React, drawn with text. Each
// catalog block has a terminal component here (blocks_*.go); blocks with no sensible terminal
// form degrade to one that has (a Graph's map becomes an outline tree, a CodeEditor a card that
// says where to open it). The renderer is pure: Ctx.Workspace returns the frame as text, and
// Ctx.Key turns a key on the focused element into state changes and actions for the host.
package termui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/uispec"
	"github.com/rex-agents/r-x/internal/rux/wsdata"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// Project is a project for the Projects block.
type Project struct {
	ID, Name, Repo string
	Threads        int
	Working        int
}

// Data is the live rux data the live blocks show; the host implements it.
type Data interface {
	Threads() []authapi.ThreadSummary
	Projects() []Project
	// Chat draws a thread's conversation (and composer when it isn't read-only) in w×h.
	Chat(threadID string, w, h int, focused bool) string
	Now() time.Time
}

// Action is what an element asks the host to do: a catalog action (selectThread, openBlock,
// applyThemePreset, askAgent) with its params. State actions are applied by the renderer.
type Action struct {
	Name   string
	Params map[string]any
}

// Size classes, from the terminal's size.
const (
	Compact = "compact" // < 100 columns or < 24 rows: the phone design
	Medium  = "medium"  // 100-159 columns: the tablet design
	Wide    = "wide"    // ≥ 160 columns: the desktop design
)

// SizeClass is the size class of a w×h terminal.
func SizeClass(w, h int) string {
	switch {
	case w < 100 || h < 24:
		return Compact
	case w < 160:
		return Medium
	}
	return Wide
}

// Device is the /next device whose design ("adapt") a size class uses.
func Device(size string) string {
	switch size {
	case Compact:
		return "phone"
	case Medium:
		return "tablet"
	}
	return "desktop"
}

// Ctx is the renderer's state across frames: the theme, the json-render state, which element
// has focus and each element's own UI state (a list's cursor, a tab group's tab).
type Ctx struct {
	// lastClick and lastClickAt find double clicks (gestures.go).
	lastClick   string
	lastClickAt time.Time
	Theme       Theme
	Size        string
	State       *State
	Data        Data
	Guide       *wsspec.Guide
	Focus       string         // the focused element ("panel/key"); "" for none
	Local       map[string]int // per element: cursor, tab, scroll
	// Zones marks the frame for the mouse (bubblezone); Paint fills the theme's background.
	Zones, Paint bool
	// Sizes are split sizes being dragged, by split path, over the layout's own.
	Sizes map[string][]float64

	// Filled by each frame.
	Problems   []string
	focusables []string
	nodes      map[string]*node
	panel      string
	spec       *wsspec.Spec
	panelOrder []string
	groups     map[string]string // panel id → the tab group showing it
	tabSets    []tabSet
	curSplit   string
	zoned      []string
	splits     map[string]splitInfo
	device     string
	// Repeats (scope.go): each repeated copy's item by its key, the item being drawn, and the
	// $computed functions.
	scopes map[string]*scope
	scope  *scope
	fns    map[string]wsdata.Func
	// Data sources' history samples (sources.go), by workspace and source.
	hist map[string]*history
}

// NewCtx is a context with a default theme and empty state.
func NewCtx(d Data, g *wsspec.Guide) *Ctx {
	return &Ctx{Theme: ResolveTheme(nil, true), Size: Wide, State: NewState(), Data: d, Guide: g, Local: map[string]int{}}
}

type node struct {
	scope          *scope // the repeat item it was drawn for, if any
	id, key, panel string
	split          string // the SplitView it is in, for its navigation stack
	el             wsspec.Element
	p              map[string]any
}

type block struct {
	render func(c *Ctx, n *node, w, h int) []string
	fill   bool                                             // takes the height it's given
	focus  bool                                             // can have focus
	key    func(c *Ctx, n *node, k string) (bool, []Action) // keys while focused
	// degraded names what the block becomes in the terminal when it has no terminal form of its own.
	degraded string
	// typing: while focused it takes text, so single-letter keys (q, u, digits) go to it.
	typing bool
}

var registry = map[string]block{}

func register(name string, b block) { registry[name] = b }

// Has reports whether the terminal has a form for a block: its own or a degraded one.
func Has(name string) bool { _, ok := registry[name]; return ok }

// Degraded reports what a block becomes in the terminal, or "" when it renders as itself.
func Degraded(name string) string { return registry[name].degraded }

// Focusables are the focusable elements of the last frame, in order.
func (c *Ctx) Focusables() []string { return c.focusables }

// FocusedType is the block type of the focused element, or "".
func (c *Ctx) FocusedType() string {
	if n := c.nodes[c.Focus]; n != nil {
		return n.el.Type
	}
	return ""
}

// FocusedProps are the focused element's resolved props.
func (c *Ctx) FocusedProps() map[string]any {
	if n := c.nodes[c.Focus]; n != nil {
		return n.p
	}
	return nil
}

// Panels is the panels of the last frame in layout order (the ones on screen).
func (c *Ctx) Panels() []string { return c.panelOrder }

// MoveFocus moves focus by d among the focusable elements, wrapping.
func (c *Ctx) MoveFocus(d int) {
	f := c.focusables
	if len(f) == 0 {
		c.Focus = ""
		return
	}
	i := -1
	for j, id := range f {
		if id == c.Focus {
			i = j
		}
	}
	if i < 0 {
		if d < 0 {
			c.Focus = f[len(f)-1]
		} else {
			c.Focus = f[0]
		}
		return
	}
	c.Focus = f[(i+d+len(f))%len(f)]
}

// Key handles a key on the focused element. It reports whether the key was used, and the
// actions it fired (state actions are already applied).
func (c *Ctx) Key(k string) (bool, []Action) {
	n := c.nodes[c.Focus]
	if n == nil {
		return false, nil
	}
	b := registry[n.el.Type]
	if b.key != nil {
		if ok, acts := b.key(c, n, k); ok {
			return ok, c.apply(acts)
		}
	}
	ok, acts := c.gestureKey(n, k)
	return ok, c.apply(acts)
}

// Fire runs an element's event binding ("press", "submit", ...) and returns the actions for the host.
func (c *Ctx) fire(n *node, event string) []Action {
	b, ok := n.el.On[event]
	if !ok {
		return nil
	}
	var out []Action
	var add func(v any)
	add = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				add(e)
			}
		case map[string]any:
			name, _ := x["action"].(string)
			params, _ := c.resolve(x["params"], n.scope).(map[string]any)
			if name != "" {
				out = append(out, Action{Name: name, Params: params})
			}
		}
	}
	add(b)
	return out
}

// apply runs the state actions and returns the rest for the host.
func (c *Ctx) apply(acts []Action) []Action {
	var out []Action
	for _, a := range acts {
		// json-render's built-in state actions name the path statePath; path is the older spelling.
		path, _ := a.Params["statePath"].(string)
		if path == "" {
			path, _ = a.Params["path"].(string)
		}
		switch a.Name {
		case "setState":
			c.State.Set(path, a.Params["value"])
		case "pushState":
			c.State.Push(path, a.Params["value"])
		case "removeState":
			idx, _ := a.Params["index"].(float64)
			c.State.Remove(path, int(idx))
		case "selectThread":
			if id, ok := a.Params["threadId"].(string); ok {
				c.State.Set("/selection/thread", id)
			}
			out = append(out, a)
		default:
			out = append(out, a)
		}
	}
	return out
}

// Panel renders one panel's spec into w×h (no frame).
func (c *Ctx) Panel(id string, p wsspec.Panel, w, h int) []string {
	if c.nodes == nil {
		c.nodes = map[string]*node{}
	}
	c.panel, c.spec = id, &p.Spec
	if _, ok := p.Spec.Elements[p.Spec.Root]; !ok {
		return box([]string{c.muted("(this panel has no root element)")}, w, h)
	}
	if c.fills(p.Spec.Root) {
		return box(c.el(p.Spec.Root, w, h, 0), w, h)
	}
	// Content taller than the panel scrolls (pgup/pgdown, the wheel), with a line saying so.
	lines := c.el(p.Spec.Root, w, 500, 0)
	for len(lines) > 0 && strings.TrimSpace(ansi.Strip(lines[len(lines)-1])) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) <= h || h < 3 {
		c.Local["scroll:"+id] = 0
		return box(lines, w, h)
	}
	maxOff := len(lines) - (h - 1)
	off := min(max(c.Local["scroll:"+id], 0), maxOff)
	c.Local["scroll:"+id] = off
	c.Local["scrollpage:"+id] = h - 2
	shown := append([]string{}, lines[off:off+h-1]...)
	more := fmt.Sprintf("↓ %d more · pgdn", len(lines)-off-(h-1))
	if off == maxOff {
		more = "↑ pgup"
	}
	return box(append(shown, c.muted(more)), w, h)
}

// el renders the element key of the current spec into w columns and at most h rows.
func (c *Ctx) el(key string, w, h, depth int) []string {
	if w <= 0 || h <= 0 {
		return nil
	}
	e, sc, ok := c.lookup(key)
	if !ok || depth > 24 {
		return nil
	}
	// A repeated copy draws with its item, and so does everything inside it.
	if sc != nil {
		prev := c.scope
		c.scope = sc
		defer func() { c.scope = prev }()
	}
	sc = c.scope
	if e.Visible != nil && !c.cond(e.Visible, sc) {
		return nil
	}
	id := c.panel + "/" + key
	if sc != nil && !strings.Contains(key, "#") {
		id += "#" + sc.id
	}
	c.expand(&e, sc)
	n := &node{id: id, key: key, panel: c.panel, split: c.curSplit, el: e, p: c.props(e.Props, sc), scope: sc}
	b, known := registry[e.Type]
	if !known {
		if len(e.Children) > 0 {
			return c.stack(n, w, h, depth, 0)
		}
		c.Problems = append(c.Problems, fmt.Sprintf("%s: no terminal form for %q", n.id, e.Type))
		return clip([]string{c.muted("‹" + e.Type + "›")}, w, h)
	}
	focusable := b.focus || bindsGesture(e.On)
	if focusable {
		c.focusables = append(c.focusables, n.id)
	}
	c.nodes[n.id] = n
	out := clip(b.render(c, n, w, h), w, h)
	if focusable {
		out = c.mark("n:"+n.id, out, w)
	}
	return out
}

// fills reports whether an element takes all the height it's given.
func (c *Ctx) fills(key string) bool {
	e, _, ok := c.lookup(key)
	if !ok {
		return false
	}
	if b, ok := registry[e.Type]; ok && b.fill {
		return true
	}
	for _, k := range e.Children {
		if c.fills(k) {
			return true
		}
	}
	return false
}

// stack lays children out top to bottom: natural ones first, the rest of the height shared by
// the ones that fill.
func (c *Ctx) stack(n *node, w, h, depth, gap int) []string {
	kids := n.el.Children
	parts := make([][]string, len(kids))
	used, fillers := 0, 0
	for i, k := range kids {
		if c.fills(k) {
			fillers++
			continue
		}
		parts[i] = c.el(k, w, max(h-used, 1), depth+1)
		used += len(parts[i])
		if len(parts[i]) > 0 {
			used += gap
		}
	}
	if fillers > 0 {
		left := max(h-used, fillers)
		each, extra := left/fillers, left%fillers
		for i, k := range kids {
			if parts[i] == nil && c.fills(k) {
				fh := each
				if extra > 0 {
					fh++
					extra--
				}
				parts[i] = c.el(k, w, fh, depth+1)
			}
		}
	}
	var out []string
	for _, p := range parts {
		if len(p) == 0 {
			continue
		}
		if len(out) > 0 {
			for j := 0; j < gap; j++ {
				out = append(out, "")
			}
		}
		out = append(out, p...)
	}
	return out
}

// ---- state ----

// State is the json-render state tree: JSON pointer paths, shared by every panel of a workspace.
type State struct{ doc uispec.Doc }

// NewState is an empty state.
func NewState() *State { return &State{doc: uispec.Doc{State: map[string]any{}}} }

// Get reads a path ("/selection/thread").
func (s *State) Get(path string) any { return s.doc.Get(path) }

// Str reads a path as text.
func (s *State) Str(path string) string { return uispec.Str(s.doc.Get(path)) }

// Resolve evaluates the expressions in v ($state, $bindState, $template, $cond).
func (s *State) Resolve(v any) any { return s.doc.Resolve(v) }

// Props resolves an element's props.
func (s *State) Props(p map[string]any) map[string]any {
	return s.doc.Props(uispec.Element{Props: p})
}

// Visible evaluates a visibility condition.
func (s *State) Visible(cond any) bool { return s.doc.Cond(cond) }

func split(path string) []string {
	var out []string
	for _, p := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if p != "" {
			out = append(out, strings.ReplaceAll(strings.ReplaceAll(p, "~1", "/"), "~0", "~"))
		}
	}
	return out
}

// Set writes v at path, making objects on the way.
func (s *State) Set(path string, v any) {
	parts := split(path)
	if len(parts) == 0 {
		return
	}
	m, _ := s.doc.State.(map[string]any)
	if m == nil {
		m = map[string]any{}
		s.doc.State = m
	}
	for _, p := range parts[:len(parts)-1] {
		next, ok := m[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[p] = next
		}
		m = next
	}
	m[parts[len(parts)-1]] = v
}

// Push appends v to the list at path.
func (s *State) Push(path string, v any) {
	l, _ := s.Get(path).([]any)
	s.Set(path, append(append([]any{}, l...), v))
}

// Remove drops item i of the list at path.
func (s *State) Remove(path string, i int) {
	l, _ := s.Get(path).([]any)
	if i < 0 || i >= len(l) {
		return
	}
	s.Set(path, append(append([]any{}, l[:i]...), l[i+1:]...))
}

// ---- text helpers ----

// fit truncates or pads s to exactly w columns.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	sw := ansi.StringWidth(s)
	if sw > w {
		s = ansi.Truncate(s, w, "…")
		sw = ansi.StringWidth(s)
	}
	return s + strings.Repeat(" ", max(w-sw, 0))
}

// clip keeps at most h lines, each at most w wide.
func clip(lines []string, w, h int) []string {
	if len(lines) > h {
		lines = lines[:h]
	}
	for i, l := range lines {
		if ansi.StringWidth(l) > w {
			lines[i] = ansi.Truncate(l, w, "…")
		}
	}
	return lines
}

// box is lines as exactly h lines of exactly w columns.
func box(lines []string, w, h int) []string {
	out := make([]string, h)
	for i := range out {
		if i < len(lines) {
			out[i] = fit(lines[i], w)
		} else {
			out[i] = strings.Repeat(" ", max(w, 0))
		}
	}
	return out
}

// wrap word-wraps s (which may hold styles) to w columns.
func wrap(s string, w int) []string {
	if w < 1 {
		return nil
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		out = append(out, strings.Split(ansi.Wrap(para, w, ""), "\n")...)
	}
	return out
}

// side lays blocks side by side, each widths[i] wide, gap columns apart.
func side(blocks [][]string, widths []int, gap int) []string {
	h := 0
	for _, b := range blocks {
		h = max(h, len(b))
	}
	out := make([]string, h)
	for row := 0; row < h; row++ {
		var sb strings.Builder
		for i, b := range blocks {
			if i > 0 {
				sb.WriteString(strings.Repeat(" ", gap))
			}
			l := ""
			if row < len(b) {
				l = b[row]
			}
			sb.WriteString(fit(l, widths[i]))
		}
		out[row] = sb.String()
	}
	return out
}

func (c *Ctx) fg(col lipgloss.TerminalColor) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(col)
}
func (c *Ctx) muted(s string) string  { return c.fg(c.Theme.Muted).Render(s) }
func (c *Ctx) accent(s string) string { return c.fg(c.Theme.Accent).Render(s) }

// frame draws a titled border around w×h (the content is w-2 × h-2).
func (c *Ctx) frame(title string, body []string, w, h int, focused bool) []string {
	if w < 4 || h < 2 {
		return box(body, w, h)
	}
	b := c.Theme.BorderStyle()
	col := c.Theme.Border
	if focused {
		col = c.Theme.Accent
	}
	st := c.fg(col)
	t := ""
	if title != "" {
		ts := lipgloss.NewStyle().Bold(true)
		if focused {
			ts = ts.Foreground(c.Theme.Accent)
		}
		t = " " + ts.Render(ansi.Truncate(title, w-6, "…")) + " "
	}
	top := st.Render(b.TopLeft+b.Top) + t
	top += st.Render(strings.Repeat(b.Top, max(w-2-1-ansi.StringWidth(t), 0)) + b.TopRight)
	out := []string{top}
	inner := box(body, w-2, h-2)
	for _, l := range inner {
		out = append(out, st.Render(b.Left)+l+st.Render(b.Right))
	}
	out = append(out, st.Render(b.BottomLeft+strings.Repeat(b.Bottom, w-2)+b.BottomRight))
	return out
}

// ---- props ----

func str(p map[string]any, k string) string { return uispec.Str(p[k]) }

func num(p map[string]any, k string, def float64) float64 { return uispec.Num(p[k], def) }

func boolp(p map[string]any, k string) bool { b, _ := p[k].(bool); return b }

func strs(v any) []string {
	l, _ := v.([]any)
	out := make([]string, 0, len(l))
	for _, x := range l {
		out = append(out, uispec.Str(x))
	}
	return out
}

// gapRows is a catalog gap (0-12 theme units) in terminal rows.
func (c *Ctx) gapRows(p map[string]any, k string) int {
	g := num(p, k, 2)
	r := int(g+1) / 4
	if c.Theme.Density == 0 {
		r = int(g) / 6
	}
	return min(r, 2)
}

// padCols is a catalog padding in columns (and rows: half as many).
func (c *Ctx) padCols(p map[string]any, k string) int {
	g := num(p, k, 0)
	return min(int(g+1)/2, 4)
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
