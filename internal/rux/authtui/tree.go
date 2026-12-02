package authtui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/transcript"
)

// The WORK tab draws the whole pack, in one of two layouts (v switches):
//
//   - the tree: the leader, every project beside it and every project's threads beside that,
//     joined by lines, with the selected card held in the middle of the screen;
//   - the list: a file explorer from the top, scrolled just enough to keep the selected row in view.
//
// Terminals narrower than listOnlyW always get the list.

const listOnlyW = 100

// treeGap is the room between the tree's columns, where the lines run.
const treeGap = 9

type packDrag struct {
	x, y, px, py int
	moved        bool
}

// packHit is a card (or list row) on screen: a click selects it, a click on the selection opens it.
type packHit struct {
	x, y, w, h    int
	level, pi, ti int
}

// listMode says the WORK tab shows the list.
func (m *Model) listMode() bool { return m.packList || m.w < listOnlyW }

func (m *Model) threadNode(t *authapi.ThreadSummary) node {
	where := cmpOr(t.Authority, "?")
	if t.Guest != "" {
		where += " · " + t.Guest
	} else if t.Placement.Local {
		where += " · local"
	}
	kind := "by hand"
	if t.Parent != "" {
		kind = "worker"
	}
	if len(t.Agents) > 0 {
		kind = taskMeta(t)
	}
	return node{kind: colThread, key: t.ID, name: cmpOr(t.Title, t.ID), th: t, status: t.Status, spark: []string{t.ID},
		body: [3]string{t.Status, where, kind}}
}

// ---- moving ----

// packUpDown is ↑↓. In the tree they stay on one level, and threads run on from one project's
// into the next one's; in the list they walk the rows.
func (m *Model) packUpDown(d int) {
	if m.listMode() {
		m.listMove(d)
		return
	}
	switch m.focus {
	case colLeader:
		if d > 0 && m.selected(colProject) != nil {
			m.focus = colProject
		}
	case colProject:
		if d < 0 && m.sel[colProject] == 0 {
			m.focus = colLeader
			return
		}
		m.move(d)
	case colThread:
		gs := m.groups()
		pi := min(max(m.sel[colProject], 0), len(gs)-1)
		if pi < 0 {
			return
		}
		if ti := m.sel[colThread] + d; ti >= 0 && ti < len(gs[pi].threads) {
			m.sel[colThread] = ti
			return
		}
		for j := pi + d; j >= 0 && j < len(gs); j += d {
			if n := len(gs[j].threads); n > 0 {
				m.sel[colProject], m.sel[colThread] = j, 0
				if d < 0 {
					m.sel[colThread] = n - 1
				}
				return
			}
		}
	}
}

// packLeft is ←: up a level; in the list it first folds an open project.
func (m *Model) packLeft() {
	if g := m.selGroup(); m.listMode() && m.focus == colProject && g != nil && len(g.threads) > 0 && !m.folded[g.id] {
		m.folded[g.id] = true
		return
	}
	m.focus = max(m.focus-1, 0)
}

// packRight is →: down a level; in the list it first unfolds a folded project.
func (m *Model) packRight() {
	if g := m.selGroup(); m.listMode() && m.focus == colProject && g != nil && m.folded[g.id] {
		delete(m.folded, g.id)
		return
	}
	if m.focus < colThread && m.selected(m.focus+1) != nil {
		if !m.listMode() { // the child nearest the card, not the first
			g := m.treeGeom()
			switch m.focus {
			case colLeader:
				m.sel[colProject] = nearest(g.py, g.ly)
			case colProject:
				if pi := min(max(m.sel[colProject], 0), len(g.ty)-1); pi >= 0 {
					m.sel[colThread] = nearest(g.ty[pi], g.py[pi])
				}
			}
		}
		m.focus++
	}
}

// nearest is the index of the value closest to y.
func nearest(ys []int, y int) int {
	best := 0
	for i, v := range ys {
		if abs(v-y) < abs(ys[best]-y) {
			best = i
		}
	}
	return best
}

func (m *Model) selGroup() *projectGroup {
	if p := m.selected(colProject); p != nil {
		return m.group(p.project)
	}
	return nil
}

// ---- the list ----

type listRow struct {
	level, pi, ti int
	ai            int // a task's agent (level colSub): its place in the task's roster
	n             node
	folded, kids  bool
	last          bool // the task's last agent
}

func (m *Model) listRows() []listRow {
	var rows []listRow
	for _, n := range m.leaderNodes() {
		rows = append(rows, listRow{level: colLeader, n: n})
	}
	for pi, g := range m.groups() {
		open := m.branchOpen(pi, g) // shut when folded by hand, or (focused) when it isn't the selected branch
		rows = append(rows, listRow{level: colProject, pi: pi, n: m.projectNode(g), folded: !open, kids: len(g.threads) > 0})
		if !open {
			continue
		}
		for ti, t := range g.threads {
			rows = append(rows, listRow{level: colThread, pi: pi, ti: ti, n: m.threadNode(t)})
			for ai, ag := range t.Agents { // a task's agents, nested under it
				rows = append(rows, listRow{level: colSub, pi: pi, ti: ti, ai: ai, n: m.agentNode(t, ag), last: ai == len(t.Agents)-1})
			}
		}
	}
	return rows
}

// listIndex is the row of the current selection.
func (m *Model) listIndex(rows []listRow) int {
	for i, r := range rows {
		if r.level == m.focus && (r.level == colLeader || r.pi == m.sel[colProject]) && (r.level < colThread || r.ti == m.sel[colThread]) &&
			(r.level < colSub || r.ai == m.sel[colSub]) {
			return i
		}
	}
	return 0
}

func (m *Model) listMove(d int) {
	rows := m.listRows()
	i := m.listIndex(rows) + d
	if i < 0 || i >= len(rows) {
		return
	}
	r := rows[i]
	m.focus = r.level
	if r.level >= colProject {
		m.sel[colProject] = r.pi
	}
	if r.level >= colThread {
		m.sel[colThread] = r.ti
	}
	if r.level == colSub {
		m.sel[colSub] = r.ai
	}
}

func (m *Model) listView(h, w int) []string {
	rows := m.listRows()
	si := m.listIndex(rows)
	m.hits = m.hits[:0]
	out := make([]string, h)
	// Each row is two lines (the name, then its context), and each project has a blank line above.
	type placed struct {
		y     int
		lines []string
		r     listRow
	}
	var all []placed
	y := 0
	for i, r := range rows {
		if r.level == colProject {
			y++
		}
		ls := m.listLines(r, i == si, w)
		all = append(all, placed{y, ls, r})
		y += len(ls)
	}
	top := 0
	if len(all) > 0 { // top aligned; scroll once the selection nears the bottom
		top = max(0, all[si].y+len(all[si].lines)+2-h)
	}
	for _, p := range all {
		for j, l := range p.lines {
			if sy := p.y + j - top; sy >= 0 && sy < h {
				out[sy] = l
			}
		}
		m.hits = append(m.hits, packHit{x: 0, y: m.bodyTop + p.y - top, w: w, h: len(p.lines), level: p.r.level, pi: p.r.pi, ti: p.r.ti})
	}
	for i := range out {
		if out[i] == "" {
			out[i] = blank(w)
		}
	}
	return out
}

// listLines is a list row: its name, and under it its context. The selected row is tinted across,
// with an accent edge on its left.
func (m *Model) listLines(r listRow, sel bool, w int) []string {
	if r.level == colSub && r.n.ag != nil { // a task's agent: one line under it
		return []string{m.agentLine(sel, w, "     │   ", *r.n.ag, r.last)}
	}
	bg, edge := lipgloss.NewStyle(), " "
	if sel {
		bg = lipgloss.NewStyle().Background(transcript.ChipBg)
		edge = bg.Foreground(hAccent).Render("▌")
	}
	on := func(st lipgloss.Style) lipgloss.Style { return st.Inherit(bg) }
	sp := func(n int) string { return on(lipgloss.NewStyle()).Render(blank(n)) }
	var lead1, lead2 string // what comes before the dot, and under it
	switch r.level {
	case colLeader:
		lead1, lead2 = sp(1), sp(1)
	case colProject:
		c := "  "
		if r.kids {
			c = "▾ "
			if r.folded {
				c = "▸ "
			}
		}
		lead1, lead2 = sp(2)+on(stFaint).Render(c), sp(4)
	case colThread:
		lead1 = sp(5) + on(stFaint).Render("│ ")
		lead2 = lead1
	}
	ns := on(stText)
	if r.level < colThread {
		ns = on(stBold)
	}
	if sel {
		ns = on(stBold.Foreground(hAccent))
	}
	var meta string
	switch r.level {
	case colLeader:
		meta = r.n.body[1] + " · " + r.n.body[2]
	case colProject:
		meta = r.n.body[0] + " · " + plural(r.n.threads, "thread")
		if r.folded && r.kids { // shut: say how many rows it hides
			meta = r.n.body[0] + " · +" + plural(r.n.threads, "thread")
		}
	default:
		meta = strings.Join(filled(r.n.body[0], r.n.body[1], r.n.body[2]), " · ")
	}
	row := func(lead, text string, st lipgloss.Style) string {
		room := w - 1 - lipgloss.Width(lead)
		t := ansi.Truncate(text, max(room, 1), "…")
		return edge + lead + st.Render(t) + sp(max(room-lipgloss.Width(t), 0))
	}
	dot := on(lipgloss.NewStyle().Foreground(statusColor(r.n.status))).Render("●") + sp(1)
	return []string{
		row(lead1+dot, r.n.name, ns),
		row(lead2+sp(2), meta, on(stDim)),
	}
}

// ---- the tree ----

// treeCanvas is the whole tree drawn once: three card columns and the two gutters between them,
// H rows tall. at is the selected card's top row.
type treeCanvas struct {
	cols    [3][]string
	gutters [2][]string
	h, at   int
}

// treeGeom is where the tree's cards go: each project centred on its threads, the leader centred
// on the projects. Rows are each card's top.
type treeGeom struct {
	ly, h int
	py    []int
	ty    [][]int
}

func (m *Model) treeGeom() treeGeom {
	gs := m.groups()
	g := treeGeom{py: make([]int, len(gs)), ty: make([][]int, len(gs))}
	y := 0
	for gi, gr := range gs {
		n := 1 // a shut branch (focused tree) is one card tall
		if m.branchOpen(gi, gr) {
			n = max(len(gr.threads), 1)
			for ti := range gr.threads {
				g.ty[gi] = append(g.ty[gi], y+ti*cardH)
			}
		}
		g.py[gi] = y + (n-1)*cardH/2
		y += n*cardH + 1
	}
	g.h = max(y-1, cardH)
	if len(gs) > 0 {
		g.ly = (g.py[0] + g.py[len(gs)-1]) / 2
	}
	return g
}

func (m *Model) buildTree() treeCanvas {
	gs := m.groups()
	geo := m.treeGeom()
	py, ty, ly, H := geo.py, geo.ty, geo.ly, geo.h
	var tc treeCanvas
	tc.h = H
	for c := range tc.cols {
		tc.cols[c] = blanks(H, cardW)
	}
	for g := range tc.gutters {
		tc.gutters[g] = blanks(H, treeGap)
	}
	paint := func(c, y0 int, n node, state int) {
		for j, l := range m.card(n, cardW, state > 0, state == 2) {
			if y := y0 + j; y >= 0 && y < H {
				tc.cols[c][y] = l
			}
		}
	}
	// state: 0 plain, 1 on the selected path, 2 the selected card
	state := func(c int, on bool) int {
		switch {
		case !on || m.focus < c:
			return 0
		case m.focus == c:
			return 2
		}
		return 1
	}
	pi := min(max(m.sel[colProject], 0), len(gs)-1)
	for _, n := range m.leaderNodes() {
		paint(colLeader, ly, n, state(colLeader, true))
	}
	mid := cardH/2 - 1 // the row a card's line meets
	var pmid []int
	for gi := range gs {
		pmid = append(pmid, py[gi]+mid)
	}
	selP := -1
	if m.focus >= colProject && pi >= 0 {
		selP = py[pi] + mid
	}
	bus(tc.gutters[0], ly+mid, pmid, selP)
	tc.at = ly
	for gi, g := range gs {
		onP := gi == pi
		paint(colProject, py[gi], m.projectNode(g), state(colProject, onP))
		if onP && m.focus == colProject {
			tc.at = py[gi]
		}
		if len(g.threads) > 0 && !m.branchOpen(gi, g) { // focused: a shut branch shows what it hides
			y := py[gi] + mid
			bus(tc.gutters[1], y, []int{y}, -1)
			tc.cols[colThread][y] = fit(stFaint.Render("+"+plural(len(g.threads), "thread")), cardW)
			continue
		}
		var tmid []int
		selT := -1
		for ti, t := range g.threads {
			onT := onP && ti == m.sel[colThread]
			paint(colThread, ty[gi][ti], m.threadNode(t), state(colThread, onT))
			tmid = append(tmid, ty[gi][ti]+mid)
			if onT && m.focus == colThread {
				selT, tc.at = ty[gi][ti]+mid, ty[gi][ti]
			}
		}
		if len(g.threads) == 0 {
			if y := py[gi] + mid; y < H {
				tc.cols[colThread][y] = fit(stFaint.Render("  no threads · n starts one"), cardW)
			}
			continue
		}
		bus(tc.gutters[1], py[gi]+mid, tmid, selT)
	}
	return tc
}

func blanks(n, w int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = blank(w)
	}
	return out
}

// bus draws a gutter's lines from the src row to each target row: a vertical spine in the middle
// column with a stub out on each side. The stretch from src to sel (if sel >= 0) is the accent.
func bus(g []string, src int, targets []int, sel int) {
	if len(targets) == 0 {
		return
	}
	lo, hi := src, src
	isT := map[int]bool{}
	for _, t := range targets {
		lo, hi = min(lo, t), max(hi, t)
		isT[t] = true
	}
	for r := max(lo, 0); r <= hi && r < len(g); r++ {
		up, down, left, right := r > lo, r < hi, r == src, isT[r]
		if !up && !down && !left && !right {
			continue
		}
		lw := len([]rune(ansi.Strip(g[r]))) / 2 // the spine's column
		rw := len([]rune(ansi.Strip(g[r]))) - lw - 1
		l, rr := blank(lw), blank(rw)
		if left {
			l = strings.Repeat("─", lw)
		}
		if right {
			rr = strings.Repeat("─", rw)
		}
		st := stFaint
		if sel >= 0 && r >= min(src, sel) && r <= max(src, sel) {
			st = lipgloss.NewStyle().Foreground(hAccent)
		}
		g[r] = st.Render(l + boxRune(up, down, left, right) + rr)
	}
}

func boxRune(up, down, left, right bool) string {
	k := 0
	for i, b := range []bool{up, down, left, right} {
		if b {
			k |= 1 << i
		}
	}
	return map[int]string{
		0: " ", 1: "│", 2: "│", 3: "│", 4: "─", 8: "─", 12: "─",
		10: "┌", 6: "┐", 9: "└", 5: "┘", 11: "├", 7: "┤", 14: "┬", 13: "┴", 15: "┼",
	}[k]
}

// treeView draws the tree into avail×h, the selected card in the middle both ways.
func (m *Model) treeView(h int, l layout) []string {
	tc := m.buildTree()
	order := []int{colLeader, colProject, colThread}
	line := func(y int) string {
		var b strings.Builder
		for i, c := range order {
			if i > 0 {
				b.WriteString(tc.gutters[i-1][y])
			}
			b.WriteString(tc.cols[c][y])
		}
		return b.String()
	}
	x0 := l.xs[colLeader] + m.panX
	place := func(s string) string {
		if x0 > 0 {
			s = blank(x0) + s
		} else if x0 < 0 {
			s = ansi.Cut(s, -x0, -x0+l.avail)
		}
		return fit(s, l.avail)
	}
	out := make([]string, h)
	var tb strings.Builder
	for i, c := range order {
		if i > 0 {
			tb.WriteString(blank(treeGap))
		}
		ts := stFaint
		if c == m.focus {
			ts = stAccent
		}
		tb.WriteString(fit(ts.Render(colTitles[c]), cardW))
	}
	out[0] = place(tb.String())
	body := h - 1
	top := tc.at + cardH/2 - body/2 - m.panY // canvas row on screen row 1
	m.hits = m.hits[:0]
	geo := m.treeGeom()
	colX := func(c int) int { return x0 + c*(cardW+treeGap) }
	hit := func(c, y0, pi, ti int) {
		if sy := y0 - top + 1; sy+cardH > 1 && sy < h {
			m.hits = append(m.hits, packHit{x: colX(c), y: m.bodyTop + sy, w: cardW, h: cardH, level: c, pi: pi, ti: ti})
		}
	}
	hit(colLeader, geo.ly, 0, 0)
	for pi := range geo.py {
		hit(colProject, geo.py[pi], pi, 0)
		for ti, y := range geo.ty[pi] {
			hit(colThread, y, pi, ti)
		}
	}
	for y := 0; y < body; y++ {
		cy := top + y
		if cy < 0 || cy >= tc.h {
			out[y+1] = blank(l.avail)
			continue
		}
		out[y+1] = place(line(cy))
	}
	return out
}

// ---- the mouse ----

// packMouse drags the tree around (or scrolls it with the wheel) and picks cards: a click selects
// one, a click on the selected one opens it.
func (m *Model) packMouse(msg tea.MouseMsg) tea.Cmd {
	if m.docked() && msg.X > m.dockListW() { // the agent panel: like a thread's
		if m.dailyOn() && m.dockTarget() == "" && m.mgr == nil { // the Today or previous-day pane: the wheel scrolls it
			switch msg.Button {
			case tea.MouseButtonWheelUp:
				m.day.scroll = max(m.day.scroll-3, 0)
			case tea.MouseButtonWheelDown:
				m.day.scroll += 3
			}
			return nil
		}
		if msg.Action == tea.MouseActionRelease || msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
			return m.convMouse(msg)
		}
		return nil
	}
	tree := !m.listMode()
	switch {
	case msg.Button == tea.MouseButtonWheelUp && tree:
		m.panY += 3
	case msg.Button == tea.MouseButtonWheelDown && tree:
		m.panY -= 3
	case msg.Button == tea.MouseButtonWheelLeft && tree:
		m.panX += 6
	case msg.Button == tea.MouseButtonWheelRight && tree:
		m.panX -= 6
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
		m.drag = &packDrag{x: msg.X, y: msg.Y, px: m.panX, py: m.panY}
	case msg.Action == tea.MouseActionMotion && m.drag != nil:
		if tree && (msg.X != m.drag.x || msg.Y != m.drag.y) {
			m.drag.moved = true
			m.panX, m.panY = m.drag.px+msg.X-m.drag.x, m.drag.py+msg.Y-m.drag.y
		}
	case msg.Action == tea.MouseActionRelease:
		d := m.drag
		m.drag = nil
		if d != nil && d.moved {
			return nil
		}
		for _, h := range m.hits {
			if msg.X < h.x || msg.X >= h.x+h.w || msg.Y < h.y || msg.Y >= h.y+h.h {
				continue
			}
			if h.level < 0 { // a daily row: a click selects it, a click on the selection opens it
				rows := m.dayRows()
				if h.pi >= len(rows) {
					return nil
				}
				if rows[h.pi].key == m.day.key {
					_, cmd := m.key(tea.KeyMsg{Type: tea.KeyEnter})
					return cmd
				}
				m.selectDayRow(rows[h.pi].key)
				return m.daySelected()
			}
			if h.level == m.focus && (h.level == colLeader || h.pi == m.sel[colProject]) && (h.level < colThread || h.ti == m.sel[colThread]) {
				_, cmd := m.key(tea.KeyMsg{Type: tea.KeyEnter})
				return cmd
			}
			m.focus = h.level
			if h.level >= colProject {
				m.sel[colProject] = h.pi
			}
			if h.level == colThread {
				m.sel[colThread] = h.ti
			}
			m.panX, m.panY = 0, 0
			return tea.Batch(m.wantPreview(), m.syncDock())
		}
	}
	return nil
}

func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}
