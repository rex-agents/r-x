package termui

// Tiling a workspace's layout tree in the terminal. A split's sizes are percentages of its
// columns (row) or rows (column); a split whose panels would get too narrow or too short turns
// into a tab group, so the same layout reads on an 80×24 terminal and a 240×60 one. Each panel is
// a titled frame around its spec; the focused panel's frame is in the accent color.

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

const (
	minPanelW = 28 // narrower than this, a row split becomes tabs
	minPanelH = 7  // shorter than this, a column split becomes tabs
)

// Workspace renders ws into w×h with the app theme under it. termDark is whether the
// terminal's background is dark.
func (c *Ctx) Workspace(appTheme json.RawMessage, ws wsspec.Workspace, w, h int, termDark bool) []string {
	c.ComputeSources(ws) // sources.go: /data from what the host has read
	c.Size = SizeClass(w, h)
	device := Device(c.Size)
	if _, ok := ws.Adapt["terminal"]; ok {
		device = "terminal" // a design made for terminals wins over the one for the screen size
	}
	layout, panels, vt := ws.ForDevice(device)
	c.Theme = ResolveTheme(wsspec.MergeTheme(appTheme, ws.Theme, vt), termDark)
	c.focusables, c.nodes, c.Problems, c.panelOrder, c.groups, c.tabSets = nil, map[string]*node{}, nil, nil, map[string]string{}, nil
	c.scopes, c.scope = map[string]*scope{}, nil
	c.zoned, c.splits, c.device = nil, map[string]splitInfo{}, device
	if c.Paint {
		// Painting the theme's background: colors are chosen against it, not the terminal's.
		th := ResolveTheme(wsspec.MergeTheme(appTheme, ws.Theme, vt), termDark)
		termDark = th.Mode == "dark"
	}
	if c.Size == Compact {
		// The phone design: every panel a tab, in layout order (the most important first).
		layout = wsspec.Layout{Tabs: layout.Panels()}
	}
	return box(c.tile(layout, panels, w, h, "ws:"+ws.Name), w, h)
}

func (c *Ctx) tile(n wsspec.Layout, panels map[string]wsspec.Panel, w, h int, path string) []string {
	switch {
	case n.Panel != "":
		return c.framePanel(n.Panel, panels, w, h)
	case len(n.Tabs) > 0:
		return c.tabGroup(n.Tabs, panels, w, h, path)
	}
	kids := n.Children
	if len(kids) == 0 {
		return box(nil, w, h)
	}
	if len(kids) == 1 {
		return c.tile(kids[0], panels, w, h, path+"/0")
	}
	row := n.Split != "column"
	if (row && w/len(kids) < minPanelW) || (!row && h/len(kids) < minPanelH) {
		return c.tabGroup(n.Panels(), panels, w, h, path)
	}
	total := w
	if !row {
		total = h
	}
	want := n.Sizes
	if s, ok := c.Sizes[path]; ok && len(s) == len(kids) {
		want = s
	}
	sizes := shares(want, len(kids), total, map[bool]int{true: minPanelW, false: minPanelH}[row])
	c.splits[path] = splitInfo{row: row, n: len(kids), total: total}
	parts := make([][]string, len(kids))
	for i, k := range kids {
		if row {
			parts[i] = c.mark(splitZone(path, i), c.tile(k, panels, sizes[i], h, path+"/"+itoa(i)), sizes[i])
		} else {
			parts[i] = c.mark(splitZone(path, i), c.tile(k, panels, w, sizes[i], path+"/"+itoa(i)), w)
		}
	}
	if row {
		return side(parts, sizes, 0)
	}
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// shares splits total into n parts by the percentages in sizes (equal when they don't fit),
// each at least lo when there's room.
func shares(sizes []float64, n, total, lo int) []int {
	if len(sizes) != n {
		sizes = nil
	}
	sum := 0.0
	for _, s := range sizes {
		sum += max(s, 0)
	}
	out := make([]int, n)
	used := 0
	for i := range out {
		f := 1.0 / float64(n)
		if sum > 0 {
			f = max(sizes[i], 0) / sum
		}
		out[i] = int(f * float64(total))
		if lo*n <= total {
			out[i] = max(out[i], lo)
		}
		used += out[i]
	}
	// Give or take the rounding from the largest part.
	big := 0
	for i := range out {
		if out[i] > out[big] {
			big = i
		}
	}
	out[big] += total - used
	return out
}

func (c *Ctx) framePanel(id string, panels map[string]wsspec.Panel, w, h int) []string {
	p, ok := panels[id]
	if !ok {
		return box(nil, w, h)
	}
	c.panelOrder = append(c.panelOrder, id)
	focused := strings.HasPrefix(c.Focus, id+"/")
	title := strings.TrimSpace(Icon(p.Icon) + " " + p.Title)
	if !c.Theme.Borders {
		head := lipgloss.NewStyle().Bold(true)
		if focused {
			head = head.Foreground(c.Theme.Accent)
		}
		body := c.mark("p:"+id, c.Panel(id, p, w-2, h-1), w-2)
		out := []string{" " + head.Render(title)}
		for _, l := range body {
			out = append(out, " "+l+" ")
		}
		return box(out, w, h)
	}
	body := c.mark("p:"+id, c.Panel(id, p, w-4, h-2), w-4)
	for i, l := range body {
		body[i] = " " + l
	}
	return c.frame(title, body, w, h, focused)
}

// tabGroup shows one of several panels with a tab strip above it.
func (c *Ctx) tabGroup(ids []string, panels map[string]wsspec.Panel, w, h int, path string) []string {
	var have []string
	for _, id := range ids {
		if _, ok := panels[id]; ok {
			have = append(have, id)
		}
	}
	if len(have) == 0 {
		return box(nil, w, h)
	}
	if len(have) == 1 {
		return c.framePanel(have[0], panels, w, h)
	}
	for _, id := range have {
		c.groups[id] = path
		if strings.HasPrefix(c.Focus, id+"/") {
			// Focus moved into a panel of this group (a jump, a selection): show it.
			for i, x := range have {
				if x == id {
					c.Local[path] = i
				}
			}
		}
	}
	cur := min(max(c.Local[path], 0), len(have)-1)
	c.Local[path] = cur
	c.tabSets = append(c.tabSets, tabSet{path, have})
	var tabs []string
	for i, id := range have {
		label := strings.TrimSpace(Icon(panels[id].Icon) + " " + panels[id].Title)
		if i == cur {
			tabs = append(tabs, lipgloss.NewStyle().Bold(true).Foreground(c.Theme.AccentText).Background(c.Theme.Accent).Render(" "+label+" "))
		} else {
			tabs = append(tabs, c.muted(" "+label+" "))
		}
	}
	for i := range tabs {
		tabs[i] = c.mark("t:"+path+":"+itoa(i), []string{tabs[i]}, 0)[0]
	}
	strip := strings.Join(tabs, c.muted("│"))
	return append([]string{fit(strip, w)}, c.framePanel(have[cur], panels, w, h-1)...)
}

type tabSet struct {
	path string
	ids  []string
}

// CycleTabs switches the tab group holding the focused panel (or the first group on screen)
// by d, and moves focus into the panel it shows. It reports whether there was a group.
func (c *Ctx) CycleTabs(d int) bool {
	if len(c.tabSets) == 0 {
		return false
	}
	set := c.tabSets[0]
	panel, _, _ := strings.Cut(c.Focus, "/")
	if g, ok := c.groups[panel]; ok {
		for _, s := range c.tabSets {
			if s.path == g {
				set = s
			}
		}
	}
	n := len(set.ids)
	c.Local[set.path] = (c.Local[set.path] + d + n) % n
	c.Focus = set.ids[c.Local[set.path]] + "/"
	return true
}

// Blurred is the focus when nothing is focused on purpose (esc out of a chat, a workspace
// whose only focusable elements take typing): tab or a click focuses again.
const Blurred = "-"

// Blur lets go of focus.
func (c *Ctx) Blur() { c.Focus = Blurred }

func (c *Ctx) typingNode(id string) bool {
	was := c.Focus
	c.Focus = id
	t := c.Typing()
	c.Focus = was
	return t
}

// FocusPanel puts focus on the first focusable element of a panel after the next frame (the
// frame shows the panel when it's in a tab group).
func (c *Ctx) FocusPanel(id string) { c.Focus = id + "/" }

// SettleFocus fixes focus after a frame: a panel-only focus ("panel/") moves to the panel's
// first focusable element, and focus on something no longer on screen moves to the first one.
func (c *Ctx) SettleFocus() {
	if c.Focus == Blurred {
		return
	}
	for _, f := range c.focusables {
		if f == c.Focus {
			return
		}
	}
	if c.Focus == "" {
		// Arriving on a workspace: focus the first element that doesn't take typing, so keys
		// like 1-9 still switch workspaces; with only typing ones, focus nothing until tab.
		for _, f := range c.focusables {
			if !c.typingNode(f) {
				c.Focus = f
				return
			}
		}
		if len(c.focusables) > 0 {
			c.Focus = Blurred
		}
		return
	}
	if strings.HasSuffix(c.Focus, "/") {
		for _, f := range c.focusables {
			if strings.HasPrefix(f, c.Focus) {
				c.Focus = f
				return
			}
		}
		return // a panel with nothing focusable keeps the panel focus
	}
	if len(c.focusables) > 0 {
		c.Focus = c.focusables[0]
	} else {
		c.Focus = ""
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

// Icon is a one-cell glyph for a catalog icon name.
func Icon(name string) string {
	switch name {
	case "":
		return ""
	case "chat", "message", "messages":
		return "✉"
	case "list", "threads", "inbox":
		return "☰"
	case "home", "house":
		return "⌂"
	case "activity", "pulse", "chart", "bar-chart", "trending-up":
		return "↗"
	case "server", "cpu", "monitor", "host":
		return "▣"
	case "info":
		return "ℹ"
	case "settings", "gear", "sliders":
		return "⚙"
	case "tree", "git-branch", "network", "map":
		return "⑂"
	case "folder", "files", "file":
		return "▤"
	case "code", "terminal":
		return "›"
	case "palette", "sparkles", "wand":
		return "✦"
	case "history", "clock":
		return "◷"
	case "users", "user", "bot":
		return "◉"
	case "star":
		return "★"
	case "search":
		return "⌕"
	case "plus":
		return "+"
	case "crown":
		return "♛"
	case "dollar":
		return "$"
	case "layout", "grid", "window":
		return "▦"
	}
	return "•"
}
