package termui

// Navigation and list blocks (web/src/render/catalogNav.ts; web/src/blocks/nav.tsx) in the
// terminal, drawn the way TUIKit draws them (docs/design/agentic-os-homescreen/TUIKit.dc.html):
// the kit's Tabs (18) for TabStrip and Rail, its Status line (27) for StatusBar and AgentPath,
// its Select (6) for OptionList, its File browser (05) for TreeList, and the side list of the lead
// chat for the ThreadList variants (blocks_live.go). termui/kit imports termui, so these draw
// the kit's look with termui's own roles rather than calling the kit.
//
// Keys: TabStrip ←/→ (h/l) switch tabs; OptionList and TreeList ↑/↓ move, enter picks (a folder
// folds); a SidebarSection's project rows set /selection/project on enter.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

func init() {
	register("WorkspaceHeader", block{render: renderWorkspaceHeader})
	register("Rail", block{render: renderRail})
	register("Sidebar", block{render: renderSidebar, fill: true})
	register("SidebarSection", block{render: renderSidebarSection, focus: true, key: keySidebarSection})
	register("PinnedStrip", block{render: renderPinnedStrip})
	register("TabStrip", block{render: renderTabStrip, focus: true, key: keyTabStrip})
	register("StatusBar", block{render: renderStatusBar})
	register("AgentPath", block{render: renderAgentPath})
	register("TreeList", block{render: renderTreeList, fill: true, focus: true, key: keyTreeList})
	register("OptionList", block{render: renderOptionList, focus: true, key: keyOptionList})
}

// sel is a selected row: bold on the theme's selection fill (reverse video without one).
func (c *Ctx) sel(s string) string {
	st := lipgloss.NewStyle().Bold(true)
	if c.Theme.Selection != nil {
		return st.Foreground(c.Theme.Text).Background(c.Theme.Selection).Render(s)
	}
	return st.Reverse(true).Render(s)
}

func (c *Ctx) agentFg(s string) string { return c.fg(c.Theme.Agent).Render(s) }
func (c *Ctx) rule(w int) string {
	return c.fg(c.Theme.Border).Faint(true).Render(strings.Repeat("─", max(w, 0)))
}
func (c *Ctx) warn(s string) string { return c.fg(c.Theme.Warning).Render(s) }

// glyphOf is a project's two letters, as monogram on the web ("rox-macos" → "rm").
func glyphOf(name string) string {
	var words []string
	for _, f := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }) {
		words = append(words, f)
	}
	switch len(words) {
	case 0:
		return "··"
	case 1:
		if len(words[0]) < 2 {
			return words[0]
		}
		return words[0][:2]
	}
	return words[0][:1] + words[1][:1]
}

// workspaceGlyph is a workspace's two capitals (navModel.ts workspaceGlyph).
func workspaceGlyph(name string) string {
	f := strings.FieldsFunc(name, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') })
	if len(f) >= 2 {
		return strings.ToUpper(f[0][:1] + f[1][:1])
	}
	if len(f) == 0 {
		return "··"
	}
	w := f[0]
	next := ""
	for _, r := range w[1:] {
		if strings.ContainsRune("bcdfghjklmnpqrstvwxyzBCDFGHJKLMNPQRSTVWXYZ0123456789", r) {
			next = string(r)
			break
		}
	}
	if next == "" && len(w) > 1 {
		next = w[1:2]
	}
	return strings.ToUpper(w[:1] + next)
}

func (c *Ctx) projectName(id string) string {
	if c.Data != nil {
		for _, p := range c.Data.Projects() {
			if p.ID == id {
				return cmpOr(p.Name, p.ID)
			}
		}
	}
	return id
}

// ---- WorkspaceHeader: "◆ rx r-x  feat/splitview ……… ◉ ◦ ◦  C  [ Run ]" over a rule ----

func renderWorkspaceHeader(c *Ctx, n *node, w, h int) []string {
	t, _ := c.threadByID(c.selected())
	title := str(n.p, "title")
	glyph := str(n.p, "glyph")
	if str(n.p, "switcher") == "projects" {
		if p := cmpOr(c.State.Str("/selection/project"), t.Project); p != "" {
			title = c.projectName(p)
			glyph = cmpOr(glyph, glyphOf(title))
		}
	}
	sub := str(n.p, "subtitle")
	if str(n.p, "branch") == "selected" {
		sub = t.Branch
	}
	left := ""
	if glyph != "" {
		left = c.agentFg("◆ "+glyph) + " "
	}
	if str(n.p, "variant") == "wordmark" {
		left += c.bold(title)
	} else {
		left += c.bold(title)
		if str(n.p, "switcher") != "" {
			left += c.muted(" ▾")
		}
	}
	if sub != "" {
		left += "  " + c.muted(sub)
	}
	var right []string
	if s, ok := n.p["search"].(map[string]any); ok && w >= 60 {
		left += "   " + c.agentFg("●") + " " + c.muted(str(s, "placeholder")) + " " + c.accent(str(s, "shortcut"))
	}
	if boolp(n.p, "presence") {
		p := c.AgentMark(LevelLead, StatusIdle)
		helpers := 0
		for _, x := range c.threadsAll() {
			if ThreadStatus(x) == StatusWorking && ThreadLevel(x) != LevelLead && helpers < 3 {
				helpers++
				p += c.agentFg("◦")
			}
		}
		if y := str(n.p, "you"); y != "" {
			p += " " + c.fg(c.Theme.Accent).Render(y)
		}
		right = append(right, p)
	}
	if acts, ok := n.p["actions"].([]any); ok {
		for _, a := range acts {
			if m, ok := a.(map[string]any); ok {
				right = append(right, c.accent("[ "+str(m, "label")+" ]"))
			}
		}
	}
	return []string{spread(left, strings.Join(right, "  "), w), c.rule(w)}
}

// ---- Rail: the kit's numbered tabs, one per workspace or project ----

func (c *Ctx) railItems(p map[string]any) (labels []string, active int, badges []int) {
	active = -1
	if items, ok := p["items"].([]any); ok {
		for i, x := range items {
			m, _ := x.(map[string]any)
			labels = append(labels, str(m, "label"))
			badges = append(badges, int(num(m, "badge", 0)))
			if boolp(m, "active") {
				active = i
			}
		}
		return
	}
	if str(p, "source") == "projects" {
		sel := c.State.Str("/selection/project")
		for i, r := range c.Rollup() {
			labels = append(labels, glyphOf(r.Name)+" "+r.Name)
			badges = append(badges, r.Waiting())
			if r.ID == sel {
				active = i
			}
		}
		return
	}
	// workspaces: what the host lists (Workspaces), the open one active.
	names, cur := c.workspaceNames()
	for i, name := range names {
		labels = append(labels, workspaceGlyph(name)+" "+name)
		badges = append(badges, 0)
		if name == cur {
			active = i
		}
	}
	return
}

func (c *Ctx) numberedTabs(labels []string, active int, badges []int, w int) string {
	if k := navKit(); k != nil {
		ls := append([]string(nil), labels...)
		for i := range ls {
			if i < len(badges) && badges[i] > 0 {
				ls[i] += fmt.Sprintf(" ?%d", badges[i])
			}
		}
		if out := k.Tabs(c.Theme, KitTabs{Labels: ls, Active: active}, w); len(out) > 0 {
			return out[0]
		}
	}
	var parts []string
	for i, l := range labels {
		lab := fmt.Sprintf(" %d %s ", i+1, l)
		if i == active {
			lab = c.sel(lab)
		} else {
			lab = c.muted(lab)
		}
		if i < len(badges) && badges[i] > 0 {
			lab += c.warn(fmt.Sprintf("?%d", badges[i]))
		}
		parts = append(parts, lab)
	}
	return fit(strings.Join(parts, " "), w)
}

func renderRail(c *Ctx, n *node, w, h int) []string {
	labels, active, badges := c.railItems(n.p)
	if len(labels) == 0 {
		return nil
	}
	return []string{c.numberedTabs(labels, active, badges, w)}
}

// ---- Sidebar: title (and rail), the search hint, then its children ----

func renderSidebar(c *Ctx, n *node, w, h int) []string {
	var out []string
	if r, ok := n.p["rail"].(map[string]any); ok {
		if labels, active, badges := c.railItems(r); len(labels) > 0 {
			out = append(out, c.numberedTabs(labels, active, badges, w), "")
		}
	}
	if t := str(n.p, "title"); t != "" {
		head := c.bold(t)
		if s := str(n.p, "subtitle"); s != "" {
			head += "  " + c.muted(s)
		}
		out = append(out, head)
	}
	if s := str(n.p, "search"); s != "" {
		q := c.State.Str("/nav/query")
		if q == "" {
			out = append(out, c.muted("/ "+s))
		} else {
			out = append(out, c.accent("/ ")+q)
		}
	}
	if len(out) > 0 {
		out = append(out, "")
	}
	return append(out, c.stack(n, w, max(h-len(out), 1), 1, 1)...)
}

// ---- SidebarSection: an eyebrow, rows, then its children ----

type navRow struct {
	id, label, mark, detail string
	badge                   int
	active                  bool
}

func (c *Ctx) sectionRows(p map[string]any) []navRow {
	var rows []navRow
	if items, ok := p["items"].([]any); ok {
		for _, x := range items {
			m, _ := x.(map[string]any)
			mark := ""
			switch {
			case str(m, "glyph") != "":
				mark = c.agentFg("◆ " + str(m, "glyph"))
			case str(m, "status") != "":
				mark = c.StatusGlyph(StatusOf(str(m, "status")))
			}
			rows = append(rows, navRow{id: cmpOr(str(m, "id"), str(m, "label")), label: str(m, "label"), mark: mark, detail: str(m, "detail"), badge: int(num(m, "badge", 0)), active: boolp(m, "active")})
		}
		return rows
	}
	switch str(p, "source") {
	case "lead":
		id := ""
		for _, t := range c.threadsAll() {
			if ThreadLevel(t) == LevelLead {
				id = t.ID
				break
			}
		}
		rows = append(rows, navRow{id: id, label: "Lead", mark: c.AgentMark(LevelLead, StatusIdle), detail: "all context", active: id != "" && id == c.selected()})
	case "projects":
		sel := c.State.Str("/selection/project")
		for _, r := range c.Rollup() {
			rows = append(rows, navRow{id: r.ID, label: r.Name, mark: c.agentFg("◆ " + glyphOf(r.Name)), badge: r.Waiting(), active: r.ID == sel})
		}
	}
	if q := strings.ToLower(strings.TrimSpace(c.State.Str("/nav/query"))); q != "" {
		var kept []navRow
		for _, r := range rows {
			if strings.Contains(strings.ToLower(r.label), q) {
				kept = append(kept, r)
			}
		}
		rows = kept
	}
	return rows
}

func renderSidebarSection(c *Ctx, n *node, w, h int) []string {
	var out []string
	if t := str(n.p, "title"); t != "" {
		out = append(out, c.muted(strings.ToUpper(t)))
	}
	rows := c.sectionRows(n.p)
	cur := min(c.Local[n.id], max(len(rows)-1, 0))
	focused := c.Focus == n.id
	for i, r := range rows {
		right := c.muted(r.detail)
		if r.badge > 0 {
			right = c.warn(fmt.Sprintf("? %d", r.badge))
		}
		label := r.label
		if r.mark != "" {
			label = r.mark + " " + label
		}
		line := spread(" "+label, right+" ", w)
		switch {
		case focused && i == cur:
			line = c.sel(ansi.Strip(line))
		case r.active:
			line = c.sel(ansi.Strip(line))
		}
		out = append(out, line)
	}
	if len(n.el.Children) > 0 {
		out = append(out, c.stack(n, w, max(h-len(out), 1), 1, 0)...)
	}
	return out
}

func keySidebarSection(c *Ctx, n *node, k string) (bool, []Action) {
	rows := c.sectionRows(n.p)
	if len(rows) == 0 {
		return false, nil
	}
	cur := min(c.Local[n.id], len(rows)-1)
	switch k {
	case "up", "k":
		c.Local[n.id] = max(cur-1, 0)
	case "down", "j":
		c.Local[n.id] = min(cur+1, len(rows)-1)
	case "enter":
		r := rows[cur]
		switch str(n.p, "source") {
		case "projects":
			if c.State.Str("/selection/project") == r.id {
				c.State.Set("/selection/project", nil)
			} else {
				c.State.Set("/selection/project", r.id)
			}
		case "lead":
			if r.id != "" {
				return true, []Action{{Name: "selectThread", Params: map[string]any{"threadId": r.id}}}
			}
		}
	default:
		return false, nil
	}
	return true, nil
}

// ---- PinnedStrip: "◉ Lead  ◆ rx r-x ?1  ◆ rm rox-macos" ----

func renderPinnedStrip(c *Ctx, n *node, w, h int) []string {
	var parts []string
	if items, ok := n.p["items"].([]any); ok {
		for _, x := range items {
			m, _ := x.(map[string]any)
			parts = append(parts, c.pin(str(m, "kind"), str(m, "name"), str(m, "glyph"), int(num(m, "badge", 0))))
		}
	} else {
		parts = append(parts, c.pin("lead", "Lead", "", 0))
		for _, r := range c.Rollup() {
			parts = append(parts, c.pin("project", r.Name, "", r.Waiting()))
		}
	}
	return []string{fit(strings.Join(parts, "  "), w)}
}

func (c *Ctx) pin(kind, name, glyph string, badge int) string {
	s := ""
	switch kind {
	case "lead":
		s = c.AgentMark(LevelLead, StatusIdle) + " " + name
	default:
		s = c.agentFg("◆ "+cmpOr(glyph, glyphOf(name))) + " " + name
	}
	if badge > 0 {
		s += " " + c.warn(fmt.Sprintf("?%d", badge))
	}
	return s
}

// ---- TabStrip: the kit's numbered tabs over a rule; with children, the active tab's child ----

type stripTab struct {
	id, label    string
	dirty, agent bool
}

func stripTabs(p map[string]any) []stripTab {
	var out []stripTab
	tabs, _ := p["tabs"].([]any)
	for _, x := range tabs {
		m, _ := x.(map[string]any)
		out = append(out, stripTab{id: cmpOr(str(m, "id"), str(m, "label")), label: str(m, "label"), dirty: boolp(m, "dirty"), agent: boolp(m, "agent")})
	}
	return out
}

func (c *Ctx) tabIndex(n *node, tabs []stripTab) int {
	if v := str(n.p, "value"); v != "" {
		for i, t := range tabs {
			if t.id == v {
				return i
			}
		}
	}
	return min(c.Local[n.id], max(len(tabs)-1, 0))
}

func renderTabStrip(c *Ctx, n *node, w, h int) []string {
	tabs := stripTabs(n.p)
	cur := c.tabIndex(n, tabs)
	var out []string
	if k := navKit(); k != nil {
		var ls []string
		for _, t := range tabs {
			l := t.label
			if t.agent || t.dirty {
				l += " ●"
			}
			ls = append(ls, l)
		}
		out = k.Tabs(c.Theme, KitTabs{Labels: ls, Active: cur, Rule: true}, w)
	} else {
		out = c.ownTabs(tabs, cur, w)
	}
	if kids := n.el.Children; len(kids) > 0 {
		out = append(out, c.el(kids[min(cur, len(kids)-1)], w, max(h-len(out), 1), 1)...)
	}
	return out
}

// ownTabs is the kit's tab strip drawn without the kit: numbered, the active on the selection
// fill, the agent's and unsaved dots after, over a rule.
func (c *Ctx) ownTabs(tabs []stripTab, cur, w int) []string {
	var parts []string
	for i, t := range tabs {
		lab := fmt.Sprintf(" %d %s ", i+1, t.label)
		if i == cur {
			lab = c.sel(lab)
		} else {
			lab = c.muted(lab)
		}
		switch {
		case t.agent:
			lab += c.agentFg("●")
		case t.dirty:
			lab += c.accent("●")
		}
		parts = append(parts, lab)
	}
	return []string{fit(strings.Join(parts, " "), w), c.rule(w)}
}

func keyTabStrip(c *Ctx, n *node, k string) (bool, []Action) {
	tabs := stripTabs(n.p)
	if len(tabs) == 0 {
		return false, nil
	}
	cur := c.tabIndex(n, tabs)
	switch k {
	case "left", "h":
		cur = (cur - 1 + len(tabs)) % len(tabs)
	case "right", "l":
		cur = (cur + 1) % len(tabs)
	default:
		return false, nil
	}
	c.Local[n.id] = cur
	if path := bindPath(n, "value"); path != "" {
		c.State.Set(path, tabs[cur].id)
	}
	return true, c.fire(n, "change")
}

// ---- StatusBar: the kit's status line (27) ----

func (c *Ctx) statusItem(m map[string]any) string {
	l := str(m, "label")
	switch str(m, "kind") {
	case "agent":
		return c.StatusGlyph(StatusOf(cmpOr(str(m, "status"), "working"))) + " " + c.agentFg(l)
	case "needs":
		return c.warn("? " + l)
	}
	return c.muted(l)
}

func (c *Ctx) liveStatus() []string {
	t, ok := c.threadByID(c.selected())
	if !ok {
		return nil
	}
	var out []string
	for _, r := range c.Rollup() {
		if r.ID == t.Project {
			out = append(out, c.StatusGlyph(StatusWorking)+" "+c.agentFg(fmt.Sprintf("%s · %d working", r.Name, r.Working())))
			if r.Waiting() > 0 {
				defer func(n int) { out = append(out, c.warn(fmt.Sprintf("? %d", n))) }(r.Waiting())
			}
		}
	}
	if t.Branch != "" {
		out = append(out, c.muted(t.Branch))
	}
	return out
}

func renderStatusBar(c *Ctx, n *node, w, h int) []string {
	var left, right []string
	items := func(k string) (out []string, given bool) {
		xs, ok := n.p[k].([]any)
		for _, x := range xs {
			if m, ok := x.(map[string]any); ok {
				out = append(out, c.statusItem(m))
			}
		}
		return out, ok
	}
	l, given := items("left")
	if k := navKit(); k != nil && !given {
		if line, ok := c.kitStatus(k, n, w); ok {
			return []string{line}
		}
	}
	if !given || boolp(n.p, "live") {
		left = c.liveStatus()
	}
	left = append(left, l...)
	right, _ = items("right")
	sep := c.muted(" │ ")
	return []string{spread(strings.Join(left, sep), strings.Join(right, c.muted(" · ")), w)}
}

// ---- AgentPath: "◉ lead ◆ r-x › ● splitview" ----

type crumb struct {
	level        Level
	label, glyph string
	status       Status
}

func (c *Ctx) agentPath(id string) []crumb {
	out := []crumb{{level: LevelLead, label: "lead"}}
	t, ok := c.threadByID(id)
	if !ok || ThreadLevel(t) == LevelLead {
		return out
	}
	if t.Project != "" {
		name := c.projectName(t.Project)
		out = append(out, crumb{level: LevelManager, label: name, glyph: glyphOf(name)})
	}
	if ThreadLevel(t) == LevelManager {
		return out
	}
	var chain []authapi.ThreadSummary
	seen := map[string]bool{}
	for cur, ok := t, true; ok && !seen[cur.ID] && ThreadLevel(cur) != LevelManager && ThreadLevel(cur) != LevelLead; cur, ok = c.threadByID(cur.Parent) {
		seen[cur.ID] = true
		chain = append([]authapi.ThreadSummary{cur}, chain...)
		if cur.Parent == "" {
			break
		}
	}
	for i, x := range chain {
		l := LevelThread
		if i > 0 {
			l = LevelSubAgent
		}
		out = append(out, crumb{level: l, label: cmpOr(x.Name, x.Title, x.ID), status: ThreadStatus(x)})
	}
	return out
}

func renderAgentPath(c *Ctx, n *node, w, h int) []string {
	var path []crumb
	if ps, ok := n.p["path"].([]any); ok {
		for _, x := range ps {
			m, _ := x.(map[string]any)
			path = append(path, crumb{level: Level(str(m, "level")), label: str(m, "label"), glyph: str(m, "glyph"), status: StatusOf(str(m, "status"))})
		}
	} else {
		id := str(n.p, "thread")
		if id == "" || id == "selected" {
			id = c.selected()
		}
		path = c.agentPath(id)
	}
	if k := navKit(); k != nil && str(n.p, "align") != "center" {
		return []string{k.StatusLine(c.Theme, KitStatusLine{Path: kitPath(path)}, w)}
	}
	var b strings.Builder
	for i, p := range path {
		switch p.level {
		case LevelLead:
			b.WriteString(c.AgentMark(LevelLead, StatusIdle) + " " + c.agentFg(p.label))
		case LevelManager:
			b.WriteString(" " + c.agentFg("◆ "+p.label))
		default:
			if i > 1 {
				b.WriteString(" " + c.muted("›"))
			}
			name := p.label
			if i == len(path)-1 {
				name = c.bold(name)
			}
			b.WriteString(" " + c.AgentMark(p.level, p.status) + " " + name)
		}
	}
	line := b.String()
	if str(n.p, "align") == "center" {
		line = strings.Repeat(" ", max((w-ansi.StringWidth(line))/2, 0)) + line
	}
	return []string{fit(line, w)}
}

// ---- TreeList: the kit's file browser (05) ----

type treeLine struct {
	id, label, marker string
	depth             int
	folder, open      bool
	group, active     bool
	status            string
}

func (c *Ctx) treeItems(n *node) []treeLine {
	var out []treeLine
	isOpen := func(id string, dflt bool) bool {
		v, set := c.Local[n.id+"#open:"+id]
		if !set {
			return dflt
		}
		return v == 1
	}
	var walk func(items []any, depth int, parent string)
	walk = func(items []any, depth int, parent string) {
		for _, x := range items {
			m, _ := x.(map[string]any)
			label := str(m, "label")
			id := cmpOr(str(m, "id"), strings.TrimPrefix(parent+"/"+label, "/"))
			kids, _ := m["children"].([]any)
			folder := len(kids) > 0
			group := depth == 0 && folder && str(m, "glyph") != ""
			open := folder && isOpen(id, true) // a hand-written tree is short: open unless folded
			out = append(out, treeLine{id: id, label: label, marker: str(m, "marker"), depth: depth, folder: folder, open: open, group: group, active: boolp(m, "active"), status: str(m, "status")})
			if open {
				walk(kids, depth+1, id)
			}
		}
	}
	if items, ok := n.p["items"].([]any); ok {
		walk(items, 0, "")
		return out
	}
	ide := c.ide()
	th := c.filesThread(n)
	if ide == nil || th == "" {
		return nil
	}
	t := ide.IDEFiles(th, false)
	if t == nil {
		return nil
	}
	paths := t.Paths
	if str(n.p, "source") == "docs" {
		var md []string
		for _, p := range paths {
			if strings.HasSuffix(p, ".md") || strings.HasSuffix(p, ".markdown") || strings.HasSuffix(p, ".txt") {
				md = append(md, p)
			}
		}
		paths = md
	}
	file := c.State.Str("/ide/file")
	for _, r := range fileRows(paths, func(dir string) bool { return c.dirOpen(n, dir) || isOpen(dir+"/", false) }) {
		out = append(out, treeLine{id: r.path, label: r.name, depth: r.depth, folder: r.dir, open: r.dir && (c.dirOpen(n, r.path) || isOpen(r.path+"/", false)), active: !r.dir && r.path == file})
	}
	return out
}

func renderTreeList(c *Ctx, n *node, w, h int) []string {
	var out []string
	if t := str(n.p, "title"); t != "" {
		head := c.muted(strings.ToUpper(t))
		if r := str(n.p, "root"); r != "" {
			head += "  " + c.muted(r)
		}
		out = append(out, head)
	} else if r := str(n.p, "root"); r != "" {
		out = append(out, c.bold(r))
	}
	if str(n.p, "source") == "notes" && n.p["items"] == nil {
		return append(out, c.muted("Notes folders aren't connected yet."))
	}
	rows := c.treeItems(n)
	if len(rows) == 0 {
		if c.ide() == nil && n.p["items"] == nil {
			return append(out, c.noIDE()...)
		}
		return append(out, c.muted("Nothing here yet."))
	}
	focused := c.Focus == n.id
	cur := min(c.Local[n.id], len(rows)-1)
	room := max(h-len(out), 1)
	start := scrollTo(cur, len(rows), room)
	for i := start; i < len(rows) && i < start+room; i++ {
		r := rows[i]
		indent := strings.Repeat("│ ", max(r.depth, 0))
		mark := "  "
		if r.folder && !r.group {
			mark = "▸ "
			if r.open {
				mark = "▾ "
			}
		}
		label := r.label
		switch {
		case r.group:
			label = c.agentFg("◆ "+glyphOf(r.label)) + " " + c.bold(r.label)
		case r.folder:
			label = c.accent(r.label)
		}
		right := ""
		if r.status != "" {
			right = c.StatusGlyph(StatusOf(r.status))
		}
		if r.marker != "" {
			right += " " + c.agentFg(r.marker)
		}
		line := spread(c.muted(indent)+mark+label, right+" ", w)
		if (focused && i == cur) || (!focused && r.active) {
			line = c.sel(ansi.Strip(line))
		}
		out = append(out, line)
	}
	return out
}

func keyTreeList(c *Ctx, n *node, k string) (bool, []Action) {
	rows := c.treeItems(n)
	if len(rows) == 0 {
		return false, nil
	}
	cur := min(c.Local[n.id], len(rows)-1)
	r := rows[cur]
	setOpen := func(open bool) {
		key := r.id
		if n.p["items"] == nil {
			key = r.id + "/"
		}
		v := 0
		if open {
			v = 1
		}
		c.Local[n.id+"#open:"+key] = v
		if n.p["items"] == nil {
			c.Local[n.id+"#open:"+r.id] = v
		}
	}
	switch k {
	case "up", "k":
		c.Local[n.id] = max(cur-1, 0)
	case "down", "j":
		c.Local[n.id] = min(cur+1, len(rows)-1)
	case "right", "l":
		if r.folder {
			setOpen(true)
		}
	case "left", "h":
		if r.folder {
			setOpen(false)
		}
	case "enter":
		if r.folder {
			setOpen(!r.open)
			return true, nil
		}
		if n.p["items"] != nil {
			if path := bindPath(n, "value"); path != "" {
				c.State.Set(path, r.id)
			}
			return true, c.fire(n, "select")
		}
		c.State.Set("/ide/thread", c.filesThread(n))
		c.State.Set("/ide/file", r.id)
	default:
		return false, nil
	}
	return true, nil
}

// ---- OptionList: the kit's select (6) ----

type option struct{ id, label, detail, mark string }

func (c *Ctx) options(n *node) []option {
	var out []option
	if items, ok := n.p["items"].([]any); ok {
		for _, x := range items {
			m, _ := x.(map[string]any)
			mark := ""
			switch {
			case str(m, "glyph") != "":
				mark = c.agentFg(str(m, "glyph"))
			case str(m, "status") != "":
				mark = c.StatusGlyph(StatusOf(str(m, "status")))
			}
			out = append(out, option{id: str(m, "id"), label: str(m, "label"), detail: str(m, "detail"), mark: mark})
		}
	} else {
		switch str(n.p, "source") {
		case "projects":
			for _, r := range c.Rollup() {
				d := ""
				if r.Waiting() > 0 {
					d = fmt.Sprintf("%d waiting", r.Waiting())
				}
				out = append(out, option{id: r.ID, label: r.Name, detail: d, mark: c.agentFg(glyphOf(r.Name))})
			}
		case "threads":
			for _, t := range c.threadsAll() {
				if t.Archived || ThreadLevel(t) == LevelLead {
					continue
				}
				out = append(out, option{id: t.ID, label: cmpOr(t.Title, t.ID), detail: c.projectName(t.Project), mark: c.StatusGlyph(ThreadStatus(t))})
			}
		case "workspaces":
			names, _ := c.workspaceNames()
			for _, name := range names {
				out = append(out, option{id: name, label: name, mark: c.agentFg(workspaceGlyph(name))})
			}
		}
	}
	q := strings.ToLower(strings.TrimSpace(str(n.p, "query")))
	if q == "" {
		return dedupeOptions(out)
	}
	type ranked struct {
		o    option
		r, i int
	}
	var rs []ranked
	for i, o := range out {
		l := strings.ToLower(o.label)
		r := 3
		switch {
		case strings.HasPrefix(l, q):
			r = 0
		case strings.Contains(l, q):
			r = 1
		case strings.Contains(strings.ToLower(o.detail), q):
			r = 2
		}
		if r < 3 {
			rs = append(rs, ranked{o, r, i})
		}
	}
	sort.SliceStable(rs, func(a, b int) bool { return rs[a].r < rs[b].r })
	out = out[:0]
	for _, r := range rs {
		out = append(out, r.o)
	}
	return out
}

func dedupeOptions(os []option) []option {
	seen := map[string]bool{}
	var out []option
	for _, o := range os {
		if !seen[o.id] {
			seen[o.id] = true
			out = append(out, o)
		}
	}
	return out
}

func (c *Ctx) optionPicked(n *node) map[string]bool {
	out := map[string]bool{}
	switch v := n.p["value"].(type) {
	case string:
		out[v] = true
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok {
				out[s] = true
			}
		}
	}
	return out
}

func renderOptionList(c *Ctx, n *node, w, h int) []string {
	var out []string
	if t := str(n.p, "title"); t != "" {
		head := c.bold(t)
		if boolp(n.p, "hints") {
			head = spread(head, c.muted("↑↓ move  ⏎ pick  esc"), w)
		}
		out = append(out, head)
	}
	opts := c.options(n)
	if create := str(n.p, "create"); create != "" {
		opts = append(opts, option{id: "\x00create", label: "+ " + create})
	}
	if len(opts) == 0 {
		return append(out, c.muted("Nothing matches"))
	}
	lw := 0
	for _, o := range opts {
		lw = max(lw, ansi.StringWidth(o.label))
	}
	lw = min(lw+2, max(w/2, 8))
	picked := c.optionPicked(n)
	multi := boolp(n.p, "multi")
	cur := min(c.Local[n.id], len(opts)-1)
	focused := c.Focus == n.id
	q := str(n.p, "query")
	for i, o := range opts {
		box := ""
		if multi && o.id != "\x00create" {
			box = "[ ] "
			if picked[o.id] {
				box = "[x] "
			}
		}
		mark := ""
		if o.mark != "" {
			mark = o.mark + " "
		}
		if focused && i == cur || (!focused && !multi && picked[o.id]) {
			out = append(out, c.sel(fit("› "+box+ansi.Strip(mark)+pad(o.label, lw)+o.detail, w)))
			continue
		}
		label := o.label
		if q != "" {
			if j := strings.Index(strings.ToLower(label), strings.ToLower(q)); j >= 0 {
				label = label[:j] + c.accent(label[j:j+len(q)]) + label[j+len(q):]
			}
		}
		out = append(out, fit("  "+box+mark+label+strings.Repeat(" ", max(lw-ansi.StringWidth(o.label), 1))+c.muted(o.detail), w))
	}
	return out
}

func pad(s string, w int) string { return s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 1)) }

func keyOptionList(c *Ctx, n *node, k string) (bool, []Action) {
	opts := c.options(n)
	if str(n.p, "create") != "" {
		opts = append(opts, option{id: "\x00create"})
	}
	if len(opts) == 0 {
		return false, nil
	}
	cur := min(c.Local[n.id], len(opts)-1)
	switch k {
	case "up", "k":
		c.Local[n.id] = (cur - 1 + len(opts)) % len(opts)
	case "down", "j":
		c.Local[n.id] = (cur + 1) % len(opts)
	case "enter", " ":
		o := opts[cur]
		if o.id == "\x00create" {
			return true, c.fire(n, "create")
		}
		var v any = o.id
		if boolp(n.p, "multi") {
			picked := c.optionPicked(n)
			picked[o.id] = !picked[o.id]
			var ids []any
			for _, x := range opts {
				if picked[x.id] {
					ids = append(ids, x.id)
				}
			}
			v = ids
		}
		if path := bindPath(n, "value"); path != "" {
			c.State.Set(path, v)
		}
		var acts []Action
		if n.p["items"] == nil && str(n.p, "source") == "threads" {
			acts = append(acts, Action{Name: "selectThread", Params: map[string]any{"threadId": o.id}})
		}
		return true, append(acts, c.fire(n, "select")...)
	default:
		return false, nil
	}
	return true, nil
}

// threadsAll is every thread the host knows.
func (c *Ctx) threadsAll() []authapi.ThreadSummary {
	if c.Data == nil {
		return nil
	}
	return c.Data.Threads()
}

// Workspaces is what a Data that knows the workspace document adds: the workspaces' names in
// order and the open one, for a Rail or OptionList of workspaces.
type Workspaces interface {
	WorkspaceNames() (names []string, active string)
}

func (c *Ctx) workspaceNames() ([]string, string) {
	if w, ok := c.Data.(Workspaces); ok {
		return w.WorkspaceNames()
	}
	return nil, ""
}

// kitStatus is a live StatusBar as the kit's status line: the selected thread's agent path,
// branch, project folder and what waits, with the right items as its tokens slot.
func (c *Ctx) kitStatus(k KitNavPainter, n *node, w int) (string, bool) {
	t, ok := c.threadByID(c.selected())
	if !ok {
		return "", false
	}
	x := KitStatusLine{Path: kitPath(c.agentPath(t.ID)), Branch: t.Branch}
	for _, r := range c.Rollup() {
		if r.ID == t.Project {
			x.Needs = r.Waiting()
		}
	}
	var right []string
	if xs, ok := n.p["right"].([]any); ok {
		for _, v := range xs {
			if m, ok := v.(map[string]any); ok {
				right = append(right, str(m, "label"))
			}
		}
	}
	x.Tokens = strings.Join(right, " · ")
	return k.StatusLine(c.Theme, x, w), true
}
