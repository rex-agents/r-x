package termui

// The mouse, and painting the theme's background. With Ctx.Zones set, each frame carries
// bubblezone marks: "n:NODE" around each focusable block, "t:GROUP:I" around each tab of a tab
// group, "p:PANEL" around each panel's body and "s:SPLIT:I" around each child of a split. The
// host finds the innermost zone under a click (bubblezone's Get/InBounds) and calls Click with
// the position inside it; a drag on the edge between two split children resizes them (Sizes),
// and ResizeLayout saves the new sizes into the workspace when the drag ends.

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

type splitInfo struct {
	row   bool
	n     int
	total int
}

func splitZone(path string, i int) string { return "s:" + path + ":" + strconv.Itoa(i) }

// mark wraps lines in a zone, padding them to w (when w > 0) so the zone is a rectangle.
func (c *Ctx) mark(id string, lines []string, w int) []string {
	if !c.Zones || len(lines) == 0 || zone.DefaultManager == nil {
		return lines
	}
	c.zoned = append(c.zoned, id)
	if w > 0 {
		lines = append([]string{}, lines...)
		for i, l := range lines {
			lines[i] = fit(l, w)
		}
	}
	return strings.Split(zone.Mark(id, strings.Join(lines, "\n")), "\n")
}

// Zoned is the zones of the last frame, outermost first.
func (c *Ctx) Zoned() []string { return c.zoned }

// rows records how a list block lays out its items, for clicks: head lines before the first
// item, per lines per item, start the first item shown.
func (c *Ctx) rows(n *node, head, per, start int) {
	c.Local[n.id+":head"], c.Local[n.id+":per"], c.Local[n.id+":start"] = head, per, start
}

// Click handles a click at (x, y) inside zone id. It reports whether it did something, and
// the actions it fired.
func (c *Ctx) Click(id string, x, y int) (bool, []Action) {
	kind, rest, _ := strings.Cut(id, ":")
	switch kind {
	case "t": // a tab of a tab group
		i := strings.LastIndex(rest, ":")
		path := rest[:i]
		n, _ := strconv.Atoi(rest[i+1:])
		for _, s := range c.tabSets {
			if s.path == path && n < len(s.ids) {
				c.Local[path] = n
				c.Focus = s.ids[n] + "/"
				return true, nil
			}
		}
	case "p": // a panel's body, outside any focusable block
		c.Focus = rest + "/"
		return true, nil
	case "n":
		n := c.nodes[rest]
		if n == nil {
			return false, nil
		}
		c.Focus = rest
		if c.doubleClicked(id) {
			if ok, acts := c.gesture(n, "doubleClick", "mouse"); ok {
				return ok, c.apply(acts)
			}
		}
		if per := c.Local[rest+":per"]; per > 0 {
			row := y - c.Local[rest+":head"]
			if row < 0 {
				return true, nil
			}
			c.Local[rest] = c.Local[rest+":start"] + row/per
			return c.Key("enter")
		}
		switch n.el.Type {
		case "Chat", "AgentSession", "LeadChat", "NewThread", "TextField", "SearchField":
			return true, nil // focus is the point: the composer takes the keys
		case "SegmentedControl", "Picker", "Tabs":
			return c.Key("right")
		}
		return c.Key("enter")
	}
	return false, nil
}

// Wheel scrolls what's under the pointer: a list moves its cursor; a panel scrolls.
func (c *Ctx) Wheel(id string, down bool) bool {
	kind, rest, _ := strings.Cut(id, ":")
	k := "up"
	if down {
		k = "down"
	}
	switch kind {
	case "n":
		if c.Local[rest+":per"] > 0 {
			c.Focus = rest
			ok, _ := c.Key(k)
			return ok
		}
	case "p":
		return c.Scroll(rest, map[bool]int{true: 3, false: -3}[down])
	}
	return false
}

// Scroll scrolls a panel whose content is taller than it by d lines (it reports whether the
// panel scrolls). Page is the panel's page size.
func (c *Ctx) Scroll(panel string, d int) bool {
	if _, ok := c.Local["scrollpage:"+panel]; !ok {
		return false
	}
	c.Local["scroll:"+panel] = max(c.Local["scroll:"+panel]+d, 0)
	return true
}

// Page is the page size of the panel the focus is in, or 0 when it doesn't scroll.
func (c *Ctx) Page() (string, int) {
	panel, _, _ := strings.Cut(c.Focus, "/")
	return panel, c.Local["scrollpage:"+panel]
}

// SplitEdge reports whether zone id is a split child whose far edge (the column or row next
// to its neighbour) is at (x, y) inside it, given the zone's size; it returns the split's path
// and the child's index.
func (c *Ctx) SplitEdge(id string, x, y, w, h int) (string, int, bool) {
	rest, ok := strings.CutPrefix(id, "s:")
	if !ok {
		return "", 0, false
	}
	i := strings.LastIndex(rest, ":")
	path := rest[:i]
	n, _ := strconv.Atoi(rest[i+1:])
	s, ok := c.splits[path]
	if !ok || n >= s.n-1 {
		return "", 0, false
	}
	if (s.row && x == w-1) || (!s.row && y == h-1) {
		return path, n, true
	}
	return "", 0, false
}

// Drag moves the edge after child i of the split at path to pos cells from the split's start
// (extents are the children's sizes now, in cells). It updates Sizes for the next frame.
func (c *Ctx) Drag(path string, i, pos int, extents []int) {
	s, ok := c.splits[path]
	if !ok || len(extents) != s.n || i >= s.n-1 {
		return
	}
	lo := minPanelW
	if !s.row {
		lo = minPanelH
	}
	start := 0
	for j := 0; j < i; j++ {
		start += extents[j]
	}
	pair := extents[i] + extents[i+1]
	a := min(max(pos-start+1, lo), pair-lo)
	if a < lo {
		return
	}
	ex := append([]int{}, extents...)
	ex[i], ex[i+1] = a, pair-a
	sizes := make([]float64, s.n)
	for j, e := range ex {
		sizes[j] = float64(int(float64(e)/float64(s.total)*1000)) / 10
	}
	if c.Sizes == nil {
		c.Sizes = map[string][]float64{}
	}
	c.Sizes[path] = sizes
}

// SplitCount is how many children the split at path has, and whether it's a row.
func (c *Ctx) SplitCount(path string) (int, bool) { s := c.splits[path]; return s.n, s.row }

// Device is the device design the last frame used (phone, tablet, desktop, terminal).
func (c *Ctx) Device() string { return c.device }

// ResizeLayout sets the sizes of the split at path ("ws:NAME/0/1": child indexes from the
// root) in ws's layout for device (its adapt variant when it has one). It reports whether
// there was such a split.
func ResizeLayout(ws *wsspec.Workspace, device, path string, sizes []float64) bool {
	root := &ws.Layout
	if v, ok := ws.Adapt[device]; ok && v.Layout != nil {
		root = v.Layout
	}
	_, rest, _ := strings.Cut(path, "/")
	l := root
	for _, seg := range strings.Split(rest, "/") {
		if seg == "" {
			continue
		}
		i, err := strconv.Atoi(seg)
		if err != nil || i >= len(l.Children) {
			return false
		}
		if len(l.Children) == 1 {
			l = &l.Children[0]
			continue
		}
		l = &l.Children[i]
	}
	for len(l.Children) == 1 {
		l = &l.Children[0]
	}
	if len(l.Children) != len(sizes) {
		return false
	}
	l.Sizes = sizes
	return true
}

// PaintLines fills each line's background with the theme's, w wide (rux tui-next --paint).
func (c *Ctx) PaintLines(lines []string, w int) []string {
	probe := lipgloss.NewStyle().Background(c.Theme.Background).Render("\x00")
	on, _, _ := strings.Cut(probe, "\x00")
	if on == "" {
		return lines // a profile with no colors
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		l = strings.ReplaceAll(l, "\x1b[0m", "\x1b[0m"+on)
		l = strings.ReplaceAll(l, "\x1b[m", "\x1b[m"+on)
		pad := max(w-ansi.StringWidth(l), 0)
		out[i] = on + l + strings.Repeat(" ", pad) + "\x1b[0m"
	}
	return out
}
