package termui

// Layout blocks: Stack, Row, Grid, Card, Tabs, Divider, SplitView and SplitPane (its header,
// leading, title, actions, accessory and footer slots replace those parts), and the HIG
// containers (TabView, NavigationStack, Toolbar, DisclosureGroup, PageView, ListSection, Sheet,
// ContextMenu) that read as one of those in the terminal.

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func init() {
	register("Stack", block{render: renderStack})
	register("Row", block{render: renderRow})
	register("Grid", block{render: renderGrid})
	register("Card", block{render: renderCard})
	register("Tabs", block{render: renderTabs, focus: true, key: keyTabs})
	register("Divider", block{render: func(c *Ctx, n *node, w, h int) []string {
		return []string{c.fg(c.Theme.Border).Render(strings.Repeat("─", w))}
	}})
	register("SplitView", block{render: renderSplit, fill: true})
	register("SplitPane", block{render: renderPane, key: keyPaneTabs})

	// HIG containers (catalogHig.ts) in their terminal form.
	register("TabView", block{render: renderTabs, focus: true, key: keyTabs, degraded: "Tabs"})
	register("PageView", block{render: renderTabs, focus: true, key: keyTabs, degraded: "Tabs"})
	register("NavigationStack", block{render: renderNavStack, degraded: "Card"})
	register("ListSection", block{render: renderCard, degraded: "Card"})
	register("DisclosureGroup", block{render: renderDisclosure, focus: true, key: keyDisclosure})
	register("Toolbar", block{render: renderToolbar, degraded: "Row"})
	register("Sheet", block{render: renderSheet, degraded: "Stack"})
	register("ContextMenu", block{render: renderStack, degraded: "Stack"})
}

func renderStack(c *Ctx, n *node, w, h int) []string {
	pad := c.padCols(n.p, "padding")
	padRows := pad / 2
	iw, ih := w-2*pad, h-2*padRows
	if iw < 8 {
		pad, padRows, iw, ih = 0, 0, w, h
	}
	body := c.stack(n, iw, ih, 0, c.gapRows(n.p, "gap"))
	if str(n.p, "align") == "center" {
		for i, l := range body {
			lw := ansi.StringWidth(l)
			body[i] = strings.Repeat(" ", max((iw-lw)/2, 0)) + l
		}
	}
	if pad == 0 && padRows == 0 {
		return body
	}
	out := make([]string, 0, len(body)+2*padRows)
	for i := 0; i < padRows; i++ {
		out = append(out, "")
	}
	for _, l := range body {
		out = append(out, strings.Repeat(" ", pad)+l)
	}
	return out
}

// natural is how wide an element is when given room (its widest line).
func (c *Ctx) natural(key string, w, h int) ([]string, int) {
	lines := c.el(key, w, h, 1)
	nw := 0
	for _, l := range lines {
		nw = max(nw, ansi.StringWidth(strings.TrimRight(l, " ")))
	}
	return lines, nw
}

func renderRow(c *Ctx, n *node, w, h int) []string {
	kids := n.el.Children
	if len(kids) == 0 {
		return nil
	}
	gap := max(c.gapRows(n.p, "gap")*2, 1)
	// Fill blocks share the width evenly; small ones keep their natural width.
	anyFill := false
	for _, k := range kids {
		anyFill = anyFill || c.fills(k)
	}
	if !anyFill {
		blocks := make([][]string, len(kids))
		widths := make([]int, len(kids))
		total := gap * (len(kids) - 1)
		for i, k := range kids {
			blocks[i], widths[i] = c.natural(k, w, h)
			total += widths[i]
		}
		// Spacers without a size take what's left, pushing what follows to the end.
		var spacers []int
		for i, k := range kids {
			if e, _, ok := c.lookup(k); ok && e.Type == "Spacer" && e.Props["size"] == nil {
				spacers = append(spacers, i)
			}
		}
		if total <= w && len(spacers) > 0 {
			left := w - total
			for j, i := range spacers {
				widths[i] = left / len(spacers)
				if j == 0 {
					widths[i] += left % len(spacers)
				}
				blocks[i] = nil
			}
			return side(blocks, widths, gap)
		}
		if total <= w {
			switch str(n.p, "justify") {
			case "between":
				if len(kids) > 1 {
					gap += (w - total) / (len(kids) - 1)
				}
			case "end":
				return side(append([][]string{nil}, blocks...), append([]int{w - total}, widths...), gap)
			case "center":
				return side(append([][]string{nil}, blocks...), append([]int{(w - total) / 2}, widths...), gap)
			}
			return side(blocks, widths, gap)
		}
	}
	if w/len(kids) < 16 || (c.Size == Compact && !anyFill) {
		return c.stack(n, w, h, 0, 0) // wraps: one under the other
	}
	widths := shares(nil, len(kids), w-gap*(len(kids)-1), 1)
	blocks := make([][]string, len(kids))
	for i, k := range kids {
		blocks[i] = c.el(k, widths[i], h, 1)
	}
	return side(blocks, widths, gap)
}

func renderGrid(c *Ctx, n *node, w, h int) []string {
	kids := n.el.Children
	if len(kids) == 0 {
		return nil
	}
	gap := max(c.gapRows(n.p, "gap")*2, 1)
	cellMin := max(int(num(n.p, "minWidth", 200)/8), 12)
	cols := max(min((w+gap)/(cellMin+gap), len(kids)), 1)
	cw := (w - gap*(cols-1)) / cols
	var out []string
	for i := 0; i < len(kids); i += cols {
		var blocks [][]string
		var widths []int
		for j := i; j < min(i+cols, len(kids)); j++ {
			blocks = append(blocks, c.el(kids[j], cw, h, 1))
			widths = append(widths, cw)
		}
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, side(blocks, widths, gap)...)
	}
	return out
}

// cardParts are a Card's header row (header, then actions at its end) and footer slots, drawn
// iw wide; none when the workspace gave neither (ListSection, drawn as a Card, has the same two).
func (c *Ctx) cardParts(n *node, iw, h int) (head, foot []string) {
	if n.hasAnySlot("header", "actions") {
		acts, _ := c.slotInline(n, "actions", iw/2)
		hd, _ := c.slotInline(n, "header", max(iw-ansi.StringWidth(acts)-1, 1))
		head = []string{spread(hd, acts, iw)}
	}
	if f, ok := c.slot(n, "footer", iw, max(h/3, 1)); ok {
		foot = append([]string{c.fg(c.Theme.Border).Render(strings.Repeat("─", max(iw, 0)))}, f...)
	}
	return head, foot
}

func renderCard(c *Ctx, n *node, w, h int) []string {
	title := str(n.p, "title")
	variant := str(n.p, "variant")
	pad := min(c.padCols(n.p, "padding"), 2)
	if variant == "flat" || !c.Theme.Borders || w < 10 {
		var out []string
		if title != "" {
			out = append(out, lipgloss.NewStyle().Bold(true).Render(title))
		}
		head, foot := c.cardParts(n, w, h)
		out = append(out, head...)
		return append(append(out, c.stack(n, w, h-len(out)-len(foot), 0, c.gapRows(n.p, "gap"))...), foot...)
	}
	iw := w - 2 - 2*pad
	head, foot := c.cardParts(n, iw, h)
	body := append(head, c.stack(n, iw, max(h-2-len(head)-len(foot), 1), 0, 1)...)
	body = append(body, foot...)
	for i, l := range body {
		body[i] = strings.Repeat(" ", pad) + l
	}
	ch := min(len(body)+2, h)
	if c.fills(n.key) {
		ch = h
	}
	b := c.Theme.BorderStyle()
	col := c.Theme.Border
	if variant == "accent" {
		col = c.Theme.Accent
	}
	st := c.fg(col)
	t := ""
	if title != "" {
		t = " " + lipgloss.NewStyle().Bold(true).Render(ansi.Truncate(title, w-6, "…")) + " "
	}
	out := []string{st.Render(b.TopLeft+b.Top) + t + st.Render(strings.Repeat(b.Top, max(w-3-ansi.StringWidth(t), 0))+b.TopRight)}
	for _, l := range box(body, w-2, ch-2) {
		out = append(out, st.Render(b.Left)+l+st.Render(b.Right))
	}
	return append(out, st.Render(b.BottomLeft+strings.Repeat(b.Bottom, w-2)+b.BottomRight))
}

// tabStrip draws labels with the current one highlighted.
func (c *Ctx) tabStrip(labels []string, cur int, focused bool, w int) string {
	var parts []string
	for i, l := range labels {
		switch {
		case i == cur && focused:
			parts = append(parts, lipgloss.NewStyle().Bold(true).Foreground(c.Theme.AccentText).Background(c.Theme.Accent).Render(" "+l+" "))
		case i == cur:
			parts = append(parts, lipgloss.NewStyle().Bold(true).Underline(true).Foreground(c.Theme.Accent).Render(" "+l+" "))
		default:
			parts = append(parts, c.muted(" "+l+" "))
		}
	}
	return fit(strings.Join(parts, " "), w)
}

func tabLabels(n *node) []string {
	// HIG TabView/PageView items may be objects ({label, icon}): their labels, not their JSON.
	if l, ok := n.p["tabs"].([]any); ok && len(l) > 0 {
		if _, obj := l[0].(map[string]any); obj {
			var out []string
			for _, x := range l {
				m, _ := x.(map[string]any)
				out = append(out, str(m, "label"))
			}
			return out
		}
	}
	for _, k := range []string{"labels", "tabs", "items"} {
		if l := strs(n.p[k]); len(l) > 0 {
			return l
		}
	}
	return nil
}

// tabRow is a tab as $item and /event/item: {label, index, selected}, and a TabView's icon and
// badge (web/src/blocks/content.tsx tabsRow, blocks/hig.tsx tabRow).
func tabRow(n *node, i int, label string, cur int) map[string]any {
	row := map[string]any{"label": label, "index": i, "selected": i == cur}
	if n.el.Type == "TabView" {
		row["icon"], row["badge"] = nil, nil
		if l, ok := n.p["tabs"].([]any); ok && i < len(l) {
			if m, ok := l[i].(map[string]any); ok {
				row["icon"], row["badge"] = m["icon"], m["badge"]
			}
		}
	}
	return row
}

func renderTabs(c *Ctx, n *node, w, h int) []string {
	labels := tabLabels(n)
	kids := n.el.Children
	for len(labels) < len(kids) {
		labels = append(labels, "Tab "+itoa(len(labels)+1))
	}
	if len(kids) == 0 {
		return []string{c.tabStrip(labels, 0, false, w)}
	}
	cur := min(c.Local[n.id], len(kids)-1)
	labels = labels[:len(kids)]
	// The workspace's parts: a tab template for each label, a header above, a footer below and
	// something trailing the strip.
	if n.hasSlot("tab") {
		drawn := make([]string, len(labels))
		for i, l := range labels {
			drawn[i], _ = c.templateInline(n, "tab", tabRow(n, i, l, cur), i, w)
		}
		labels = drawn
	}
	var out []string
	if hd, ok := c.slot(n, "header", w, max(h-2, 1)); ok {
		out = append(out, hd...)
	}
	foot, _ := c.slot(n, "footer", w, max(h/3, 1))
	if t, ok := c.slotInline(n, "trailing", w/3); ok {
		out = append(out, spread(strings.TrimRight(c.tabStrip(labels, cur, c.Focus == n.id, max(w-ansi.StringWidth(t)-1, 1)), " "), t, w))
	} else {
		out = append(out, c.tabStrip(labels, cur, c.Focus == n.id, w))
	}
	out = append(out, c.el(kids[cur], w, max(h-len(out)-len(foot), 1), 1)...)
	return append(out, foot...)
}

// keyTabs: ←→ change the tab (select, with the tab as /event/item); enter and m are the tab's
// per-row events when bound.
func keyTabs(c *Ctx, n *node, k string) (bool, []Action) {
	cnt := len(n.el.Children)
	if cnt == 0 {
		return false, nil
	}
	labels := tabLabels(n)
	label := func(i int) string {
		if i < len(labels) {
			return labels[i]
		}
		return "Tab " + itoa(i+1)
	}
	switch k {
	case "left", "h":
		c.Local[n.id] = (c.Local[n.id] - 1 + cnt) % cnt
	case "right", "l":
		c.Local[n.id] = (c.Local[n.id] + 1) % cnt
	default:
		cur := min(c.Local[n.id], cnt-1)
		return c.rowKey(n, k, tabRow(n, cur, label(cur), cur))
	}
	cur := c.Local[n.id]
	return true, c.itemEvent(n, "select", tabRow(n, cur, label(cur), cur))
}

func renderDisclosure(c *Ctx, n *node, w, h int) []string {
	open := c.Local[n.id] == 1
	if _, set := c.Local[n.id]; !set && boolp(n.p, "expanded") {
		open, c.Local[n.id] = true, 1
	}
	arrow := "▸"
	if open {
		arrow = "▾"
	}
	head := arrow + " " + lipgloss.NewStyle().Bold(true).Render(cmpOr(str(n.p, "title"), str(n.p, "label")))
	if c.Focus == n.id {
		head = c.accent(arrow+" ") + lipgloss.NewStyle().Bold(true).Foreground(c.Theme.Accent).Render(cmpOr(str(n.p, "title"), str(n.p, "label")))
	}
	// The workspace's title, leading (after the arrow) and trailing (at the row's end).
	if n.hasAnySlot("title", "leading", "trailing") {
		trail, _ := c.slotInline(n, "trailing", w/3)
		a := arrow + " "
		if c.Focus == n.id {
			a = c.accent(a)
		}
		title, ok := c.slotInline(n, "title", max(w-ansi.StringWidth(trail)-4, 1))
		if !ok {
			title = lipgloss.NewStyle().Bold(true).Render(cmpOr(str(n.p, "title"), str(n.p, "label")))
		}
		if lead, ok := c.slotInline(n, "leading", w/3); ok {
			title = lead + " " + title
		}
		head = spread(a+title, trail, w)
	}
	if !open {
		return []string{head}
	}
	body := c.stack(n, w-2, h-1, 0, 0)
	out := []string{head}
	for _, l := range body {
		out = append(out, "  "+l)
	}
	return out
}

func keyDisclosure(c *Ctx, n *node, k string) (bool, []Action) {
	switch k {
	case "enter", " ", "space", "right", "left", "l", "h":
		c.Local[n.id] = 1 - c.Local[n.id]
		return true, nil
	}
	return false, nil
}

// ---- SplitView ----

type pane struct {
	key, role string
	p         map[string]any
}

func (c *Ctx) panes(n *node) []pane {
	var out []pane
	kids := n.el.Children
	for i, k := range kids {
		e, sc, ok := c.lookup(k)
		if !ok || e.Type != "SplitPane" {
			continue
		}
		if sc == nil {
			sc = c.scope
		}
		p := c.props(e.Props, sc)
		role := str(p, "role")
		if role == "" {
			role = defaultRole(i, len(kids))
		}
		out = append(out, pane{k, role, p})
	}
	return out
}

func defaultRole(i, n int) string {
	switch {
	case n <= 1:
		return "content"
	case i == 0:
		return "sidebar"
	case i == 1:
		return "content"
	}
	return "inspector"
}

// stacked reports whether a SplitView shows as a navigation stack at width w.
func (c *Ctx) stacked(n *node, w int) bool {
	if sb, ok := n.p["stackBelow"].(float64); ok {
		return sb > 0 && float64(w*8) < sb
	}
	return c.Size == Compact || w < 72
}

func renderSplit(c *Ctx, n *node, w, h int) []string {
	ps := c.panes(n)
	if len(ps) == 0 {
		return c.stack(n, w, h, 0, 0)
	}
	saved := c.curSplit
	c.curSplit = n.id
	defer func() { c.curSplit = saved }()
	if c.stacked(n, w) {
		// A navigation stack: the sidebar, then the content pushed over it (esc goes back).
		level := c.Local[n.id+":stack"]
		show := ps[0]
		for _, p := range ps {
			if (level == 0 && p.role == "sidebar") || (level == 1 && p.role == "content") {
				show = p
			}
		}
		if level == 0 && show.role != "sidebar" {
			c.Local[n.id+":stack"] = 1
		}
		lines := c.el(show.key, w, h, 1)
		if show.role == "content" && len(ps) > 1 && len(lines) > 0 {
			lines[0] = c.accent("‹ ") + c.muted("esc ") + strings.TrimLeft(lines[0], " ")
		}
		return lines
	}
	contentMin := max(int(num(n.p, "contentMinWidth", 320)/8), 30)
	widths := make([]int, len(ps))
	var show []int
	left := w
	for i, p := range ps {
		if p.role == "content" {
			continue
		}
		if boolp(p.p, "collapsed") && c.Local[n.id+":open:"+p.key] == 0 {
			continue
		}
		def := 240.0
		if p.role == "inspector" {
			def = 280
		}
		pw := int(num(p.p, "width", def) / 8)
		pw = max(pw, int(num(p.p, "minWidth", def*0.75)/8))
		pw = min(pw, int(num(p.p, "maxWidth", def*1.75)/8))
		if left-pw-1 < contentMin {
			continue // no room: the inspector (or sidebar) hides
		}
		widths[i] = pw
		left -= pw + 1
	}
	for i, p := range ps {
		if p.role == "content" {
			widths[i] = left
		}
		if widths[i] > 0 {
			show = append(show, i)
		}
	}
	var blocks [][]string
	var ws []int
	sep := make([]string, h)
	for i := range sep {
		sep[i] = c.fg(c.Theme.Border).Render("│")
	}
	for j, i := range show {
		if j > 0 {
			blocks = append(blocks, sep)
			ws = append(ws, 1)
		}
		blocks = append(blocks, box(c.el(ps[i].key, widths[i], h, 1), widths[i], h))
		ws = append(ws, widths[i])
	}
	return side(blocks, ws, 0)
}

// renderPane draws a SplitPane: its header (the slots header, or leading, title and actions),
// an accessory line, the tabs, the body and a footer slot at the foot.
func renderPane(c *Ctx, n *node, w, h int) []string {
	var out []string
	title := str(n.p, "title")
	var acts []string
	if l, ok := n.p["actions"].([]any); ok {
		for _, a := range l {
			if m, ok := a.(map[string]any); ok {
				acts = append(acts, c.muted("["+str(m, "label")+"]"))
			}
		}
	}
	if l, ok := c.slot(n, "header", w, 2); ok {
		out = append(out, l...)
	} else {
		head := " " + lipgloss.NewStyle().Bold(true).Render(title)
		if s, ok := c.slotLine(n, "title", w/2); ok {
			head = " " + s
		}
		if s, ok := c.slotLine(n, "leading", w/4); ok {
			head = " " + s + head
		}
		right := strings.Join(acts, " ")
		if s, ok := c.slotLine(n, "actions", w/2); ok {
			right = s
		}
		if title != "" || len(acts) > 0 || n.hasSlot("title") || n.hasSlot("leading") || n.hasSlot("actions") {
			gap := w - ansi.StringWidth(head) - ansi.StringWidth(right) - 1
			if gap < 1 {
				right, gap = "", w-ansi.StringWidth(head)
			}
			out = append(out, head+strings.Repeat(" ", max(gap, 0))+right)
		}
	}
	if l, ok := c.slot(n, "accessory", w-1, 1); ok {
		for _, x := range l {
			out = append(out, " "+x)
		}
	}
	foot := len(n.el.Slots["footer"])
	withFoot := func(lines []string) []string {
		if foot == 0 {
			return lines
		}
		for len(lines) < h-foot {
			lines = append(lines, "")
		}
		f, _ := c.slot(n, "footer", w, foot)
		return append(lines, f...)
	}
	tabs := strs(n.p["tabs"])
	kids := n.el.Children
	if len(tabs) > 1 && len(kids) > 0 {
		cur := min(c.Local[n.id], len(kids)-1)
		focused := strings.HasPrefix(c.Focus, n.panel+"/") && c.Focus == n.id
		out = append(out, " "+c.tabStrip(tabs, cur, focused, w-1))
		c.focusables = append(c.focusables, n.id)
		pad := max(c.padCols(n.p, "padding"), 1)
		for _, l := range c.el(kids[cur], w-2*pad, h-len(out)-foot, 1) {
			out = append(out, strings.Repeat(" ", pad)+l)
		}
		return withFoot(out)
	}
	if len(out) > 0 {
		out = append(out, c.fg(c.Theme.Border).Render(strings.Repeat("─", w)))
	}
	pad := max(c.padCols(n.p, "padding"), 1)
	body := c.stack(n, w-2*pad, h-len(out)-foot, 0, 1)
	for _, l := range body {
		out = append(out, strings.Repeat(" ", pad)+l)
	}
	return withFoot(out)
}

func keyPaneTabs(c *Ctx, n *node, k string) (bool, []Action) { return keyTabs(c, n, k) }

// Back handles esc on the focused element: it pops a stacked SplitView back to its sidebar.
// It reports whether it did.
func (c *Ctx) Back() bool {
	n := c.nodes[c.Focus]
	if n == nil || n.split == "" || c.Local[n.split+":stack"] == 0 {
		return false
	}
	c.Local[n.split+":stack"] = 0
	c.Focus = n.panel + "/"
	return true
}

func cmpOr(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
