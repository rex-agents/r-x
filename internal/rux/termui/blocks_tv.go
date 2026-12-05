package termui

// The TV blocks (TVScreen and friends) belong only in a workspace's adapt.tv design, which
// the terminal UI never picks (it uses the terminal design, else phone, tablet or desktop). When one
// shows up anyway, it draws as the nearest plain block: a heading, cards and tiles as lines,
// lists and charts with the terminal's own components. The design library's TV pieces keep their
// meaning in the terminal's signal language: an agent card is the status glyph, the title and the
// project; a project pill or tile is the manager's ◆, its name and its rollup; the focus hero
// shows the thread a TV would feature first; the voice hint draws nothing (there's no voice here).
//
// Slots (web/src/render/catalogTv.ts) draw where their region would: a header in place of the
// title line, a card's art/body/overlay/footer in place of its mark, title, status and line, a
// shelf's or list's item template once per row with the same $item as the web
// (tvThreadRow/tvProjectRow). Shelves and lists fire the per-row events from their key handler
// (items.go): the cursor moving is hover, enter is itemPress and itemDoubleClick (then select).

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/uispec"
)

func init() {
	for _, name := range []string{"TVScreen", "TVSection", "TVTabBar"} {
		register(name, block{render: renderTVContainer, degraded: "Stack"})
	}
	register("TVHero", block{render: renderTVHero, degraded: "Heading"})
	register("TVAlert", block{render: renderTVText, degraded: "Callout"})
	register("TVCard", block{render: renderTVCard, degraded: "ListRow"})
	register("TVStatTile", block{render: renderTVStat, degraded: "Metric"})
	register("TVButtonRow", block{render: renderTVButtons, degraded: "Row"})
	register("TVButton", block{render: renderTVButton, focus: true, key: keyTVButton, degraded: "Button"})
	register("TVChart", block{render: renderTVChart, degraded: "Chart"})
	register("TVList", block{render: renderTVList, fill: true, focus: true, key: keyTVList, degraded: "ThreadList"})
	register("TVShelf", block{render: renderTVList, fill: true, focus: true, key: keyTVList, degraded: "ThreadList"})
	register("TVVoiceHint", block{render: func(*Ctx, *node, int, int) []string { return nil }, degraded: "nothing"})
}

func renderTVContainer(c *Ctx, n *node, w, h int) []string {
	var out []string
	if head, ok := c.tvHeader(n, w, h); ok {
		out = append(out, head...)
		out = append(out, "")
	} else if t := cmpOr(str(n.p, "title"), str(n.p, "label")); t != "" {
		if e := str(n.p, "eyebrow"); e != "" {
			out = append(out, c.muted(strings.ToUpper(e)))
		}
		head := c.bold(t)
		if s := str(n.p, "subtitle"); s != "" {
			head += c.muted(" · " + s)
		}
		if cap := str(n.p, "caption"); cap != "" {
			head += "  " + c.muted(cap)
		}
		if end, ok := c.slotLine(n, "headerEnd", max(w-ansi.StringWidth(head)-2, 1)); ok {
			head = spread(head, end, w)
		}
		out = append(out, head, "")
	}
	if n.el.Type == "TVTabBar" {
		out = append(out, c.tvTabs(n, w)...)
	} else if tabs := strs(n.p["tabs"]); len(tabs) > 0 {
		out = append(out, c.muted(strings.Join(tabs, " │ ")))
	}
	return append(out, c.stack(n, w, h-len(out), 0, 1)...)
}

// tvHeader is a header slot: a screen's in place of its titles (headerEnd at the right), a list's
// in place of its title, a section's or shelf's drawn with $item {title, caption} as on the web.
func (c *Ctx) tvHeader(n *node, w, h int) ([]string, bool) {
	if !n.hasSlot("header") {
		return nil, false
	}
	var lines []string
	switch n.el.Type {
	case "TVSection", "TVShelf":
		lines, _ = c.template(n, "header", map[string]any{"title": str(n.p, "title"), "caption": str(n.p, "caption")}, 0, w, max(h, 1))
	default:
		lines, _ = c.slot(n, "header", w, max(h, 1))
		if end, ok := c.slotLine(n, "headerEnd", w/2); ok && len(lines) > 0 {
			lines[0] = spread(ansi.Truncate(lines[0], w-ansi.StringWidth(end)-1, "…"), end, w)
		}
	}
	return lines, true
}

// tvTabs is a tab bar's line: leading, the tabs (each its template, with $item {id, index, label,
// icon, badge, selected}; the first is the selected one, as on a TV at launch), trailing.
func (c *Ctx) tvTabs(n *node, w int) []string {
	var tabs []string
	custom := false
	for i, t := range asList(n.p["tabs"]) {
		m, _ := t.(map[string]any)
		row := map[string]any{"id": fmt.Sprint(i), "index": i, "label": str(m, "label"), "icon": m["icon"], "badge": m["badge"], "selected": i == 0}
		if l, ok := c.template(n, "tab", row, i, w, 1); ok {
			custom = true
			tabs = append(tabs, strings.Join(l, " "))
		} else {
			tabs = append(tabs, uispec.Str(t))
		}
	}
	lead, hasLead := c.slotLine(n, "leading", w/3)
	trail, hasTrail := c.slotLine(n, "trailing", w/3)
	if !custom && !hasLead && !hasTrail {
		if len(tabs) == 0 {
			return nil
		}
		return []string{c.muted(strings.Join(tabs, " │ "))}
	}
	line := strings.Join(tabs, c.muted(" │ "))
	if hasLead {
		line = lead + "  " + line
	}
	if hasTrail {
		line = spread(line, trail, w)
	}
	return []string{ansi.Truncate(line, w, "…")}
}

func renderTVText(c *Ctx, n *node, w, h int) []string {
	var out []string
	if body, ok := c.slot(n, "body", w, h); ok && n.el.Type == "TVHero" {
		return body // a banner's body slot is its whole text
	}
	if e := str(n.p, "eyebrow"); e != "" {
		out = append(out, c.muted(strings.ToUpper(e)))
	}
	out = append(out, c.fg(c.Theme.Tone(str(n.p, "tone"))).Bold(true).Render(str(n.p, "title")))
	if n.el.Type == "TVAlert" {
		// An alert's body slot stands for its message; its trigger slot draws inside the button.
		if body, ok := c.slot(n, "body", w, max(h-len(out), 1)); ok {
			out = append(out, body...)
		} else {
			out = append(out, wrap(str(n.p, "message"), w)...)
		}
		if t, ok := c.slotLine(n, "trigger", max(w-4, 1)); ok {
			out = append(out, "[ "+t+" ]")
		}
		return out
	}
	return append(out, wrap(cmpOr(str(n.p, "summary"), str(n.p, "message")), w)...)
}

// renderTVHero: a banner is its text (and a brief from the live threads when its source is
// brief); a focus hero shows the thread a TV would feature first: the first live thread that isn't
// the lead or a manager.
func renderTVHero(c *Ctx, n *node, w, h int) []string {
	if str(n.p, "variant") != "focus" {
		art, _ := c.slot(n, "art", w, h)
		out := append(art, renderTVText(c, n, w, h)...)
		if str(n.p, "summary") == "" && str(n.p, "source") == "brief" && c.Data != nil && !n.hasSlot("body") {
			out = append(out, wrap(tvBrief(c.Data.Threads()), w)...)
		}
		if a, ok := c.slot(n, "actions", w, max(h-len(out), 1)); ok {
			out = append(out, a...)
		} else {
			out = append(out, c.stack(n, w, h-len(out), 0, 1)...)
		}
		if p, ok := c.slot(n, "pager", w, 1); ok {
			out = append(out, p...)
		}
		return out
	}
	t, ok := tvFeatured(c)
	if !n.hasSlot("feature") && !n.hasSlot("actions") {
		return c.tvFocusText(n, t, ok, w)
	}
	// $item: the featured card's feature (web TvFeature), or {title, desc} until there's one.
	f := map[string]any{"title": str(n.p, "title"), "desc": str(n.p, "summary")}
	if ok {
		f = c.tvFeature(t)
	}
	out, drew := c.template(n, "feature", f, 0, w, h)
	if !drew {
		out = c.tvFocusText(n, t, ok, w)
	}
	if a, has := c.template(n, "actions", f, 0, w, max(h-len(out), 1)); has && ok {
		out = append(out, a...)
	}
	return out
}

// tvFocusText is a focus hero's own text: the featured thread's project, title and status.
func (c *Ctx) tvFocusText(n *node, t authapi.ThreadSummary, ok bool, w int) []string {
	if !ok {
		return []string{c.bold(cmpOr(str(n.p, "title"), "Your agents"))}
	}
	s := ThreadStatus(t)
	out := []string{c.muted(ansi.Truncate(cmpOr(tvProjectName(c, t.Project), "thread")+" · thread", w, "…")), c.bold(ansi.Truncate(cmpOr(t.Title, t.ID), w, "…"))}
	line := c.StatusBadge(s)
	if t.Step != "" {
		line += c.muted(" · " + t.Step)
	}
	return append(out, ansi.Truncate(line, w, "…"))
}

// tvStatusWord is web/src/ds/tvModel.ts TV_STATUS_WORD.
var tvStatusWord = map[Status]string{
	StatusProvisioning: "Provisioning", StatusWorking: "Working", StatusIdle: "Idle", StatusWaiting: "Waiting for you", StatusFailed: "Failed", StatusDone: "Done",
}

// tvThreadRow is what a live thread card's or row's template sees as $item (web blocks/tv.tsx
// tvThreadRow): {id, threadId, kind, title, project, glyph, status, statusWord, line, caption}.
func (c *Ctx) tvThreadRow(t authapi.ThreadSummary) map[string]any {
	project := ""
	if t.Project != "" {
		project = tvProjectName(c, t.Project)
	}
	st := ThreadStatus(t)
	title := cmpOr(t.Title, "Untitled thread")
	line := t.Step
	if line == "" {
		line = tvStatusWord[st]
		if st == StatusWaiting {
			line = "Waiting on your answer"
		}
	}
	row := map[string]any{"id": t.ID, "threadId": t.ID, "kind": "thread", "title": title, "status": string(st), "statusWord": tvStatusWord[st], "line": line, "caption": title + " · " + line}
	if project != "" {
		row["project"], row["glyph"] = project, strings.ToLower(Monogram(project))
	}
	return row
}

// tvFeature is the focus hero's $item for a thread (web tvModel.ts threadFeature, with threadId).
func (c *Ctx) tvFeature(t authapi.ThreadSummary) map[string]any {
	r := c.tvThreadRow(t)
	eyebrow := "thread"
	if p, _ := r["project"].(string); p != "" {
		eyebrow = p + " · thread"
	}
	action := "Open thread"
	if ThreadStatus(t) == StatusWaiting {
		action = "Decide now"
	}
	return map[string]any{"kind": "thread", "glyph": r["glyph"], "eyebrow": eyebrow, "title": r["title"], "status": r["status"], "statusWord": r["statusWord"],
		"line": r["line"], "action": action, "threadId": t.ID}
}

// tvProjectStatus is a project's one status (tvModel.ts projectStatus).
func tvProjectStatus(r ProjectRollup) Status {
	switch {
	case r.Waiting() > 0:
		return StatusWaiting
	case r.Failed() > 0:
		return StatusFailed
	case r.Working() > 0:
		return StatusWorking
	}
	return StatusIdle
}

// tvProjectRow is a live project card's $item (web tvProjectRow): the thread row's fields with the
// rollup's counts, threadId the project's manager.
func tvProjectRow(r ProjectRollup) map[string]any {
	plural := func(n int, w string) string {
		if n == 1 {
			return "1 " + w
		}
		return fmt.Sprintf("%d %ss", n, w)
	}
	var parts []string
	if r.Waiting() > 0 {
		parts = append(parts, fmt.Sprintf("%d waiting for you", r.Waiting()))
	}
	if r.Failed() > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", r.Failed()))
	}
	if r.Working() > 0 {
		parts = append(parts, plural(r.Working(), "thread")+" working")
	}
	if len(parts) == 0 {
		if r.Total > 0 {
			parts = append(parts, plural(r.Total, "thread")+", none working")
		} else {
			parts = append(parts, "No threads yet")
		}
	}
	line := strings.Join(parts, " · ")
	st := tvProjectStatus(r)
	word := map[Status]string{StatusWaiting: "Needs you", StatusFailed: "Failed", StatusWorking: "Working"}[st]
	row := map[string]any{"id": r.ID, "kind": "project", "title": r.Name, "glyph": strings.ToLower(Monogram(r.Name)), "status": string(st), "statusWord": cmpOr(word, "Project"),
		"line": line, "caption": r.Name + " · " + line, "working": r.Working(), "waiting": r.Waiting(), "failed": r.Failed(), "total": r.Total}
	if r.Manager != nil {
		row["threadId"] = r.Manager.ID
	}
	return row
}

func tvFeatured(c *Ctx) (authapi.ThreadSummary, bool) {
	if c.Data == nil {
		return authapi.ThreadSummary{}, false
	}
	for _, t := range c.Data.Threads() {
		if l := ThreadLevel(t); l == LevelLead || l == LevelManager || t.Archived || ThreadStatus(t) == StatusDone {
			continue
		}
		return t, true
	}
	return authapi.ThreadSummary{}, false
}

func tvProjectName(c *Ctx, id string) string {
	if c.Data != nil {
		for _, p := range c.Data.Projects() {
			if p.ID == id {
				return p.Name
			}
		}
	}
	return id
}

var tvWords = []string{"no", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}

// tvBrief is web/src/ds/tvModel.ts briefSummary over the live threads (the lead's own aside).
func tvBrief(ts []authapi.ThreadSummary) string {
	var working, idle, need int
	for _, t := range ts {
		if t.Archived || ThreadLevel(t) == LevelLead {
			continue
		}
		switch ThreadStatus(t) {
		case StatusWorking:
			working++
		case StatusIdle:
			idle++
		case StatusWaiting, StatusFailed:
			need++
		}
	}
	word := func(n int) string {
		if n < len(tvWords) {
			return tvWords[n]
		}
		return fmt.Sprint(n)
	}
	var parts []string
	if working > 0 {
		parts = append(parts, word(working)+map[bool]string{true: " thread is", false: " threads are"}[working == 1]+" running")
	}
	if idle > 0 {
		parts = append(parts, word(idle)+map[bool]string{true: " is", false: " are"}[idle == 1]+" ready for review")
	}
	if need > 0 {
		parts = append(parts, word(need)+map[bool]string{true: " needs", false: " need"}[need == 1]+" you")
	}
	if len(parts) == 0 {
		return "All quiet: nothing is running and nothing needs you."
	}
	s := parts[0]
	if len(parts) > 1 {
		s = strings.Join(parts[:len(parts)-1], ", ") + ", and " + parts[len(parts)-1]
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

// renderTVCard: a card as a line (mark, title, status or badge) and a second line (the activity
// line, subtitle or progress). Its slots take those places: art the mark, body the title, overlay
// the right side, footer the second line.
func renderTVCard(c *Ctx, n *node, w, h int) []string {
	part := func(name string, w int, def string) string {
		if l, ok := c.slotLine(n, name, max(w, 1)); ok {
			return l
		}
		return def
	}
	foot := func(def []string) []string {
		if l, ok := c.slot(n, "footer", max(w-2, 1), max(h-1, 1)); ok {
			for i := range l {
				l[i] = "  " + l[i]
			}
			return l
		}
		return def
	}
	switch style := str(n.p, "style"); style {
	case "agent", "project-pill", "project-tile":
		mark := ""
		if style == "agent" {
			mark = c.fg(c.Theme.Agent).Render(LevelThread.Glyph()) + " "
		} else {
			mark = c.fg(c.Theme.Agent).Render(LevelManager.Glyph()) + " "
		}
		right := str(n.p, "project")
		if st := str(n.p, "status"); st != "" {
			right = c.StatusBadge(StatusOf(st)) + "  " + c.muted(right)
		}
		if a, ok := c.slotLine(n, "art", w/3); ok {
			mark = a + " "
		}
		out := []string{spread(mark+part("body", max(w-24, 8), c.bold(ansi.Truncate(str(n.p, "title"), max(w-24, 8), "…"))), part("overlay", 22, right), w)}
		var line []string
		if l := str(n.p, "line"); l != "" {
			line = []string{"  " + c.muted(ansi.Truncate(l, w-2, "…"))}
		}
		return append(out, foot(line)...)
	case "create":
		return []string{part("body", w, c.muted("+ "+cmpOr(str(n.p, "title"), "New project")))}
	}
	right := part("overlay", 12, c.muted(cmpOr(str(n.p, "badge"), str(n.p, "status"))))
	mark := c.fg(c.Theme.Tone(str(n.p, "tone"))).Render("▪ ")
	if a, ok := c.slotLine(n, "art", w/3); ok {
		mark = a + " "
	}
	out := []string{spread(mark+part("body", w-12, c.bold(ansi.Truncate(str(n.p, "title"), w-12, "…"))), right, w)}
	var more []string
	if s := str(n.p, "subtitle"); s != "" {
		more = append(more, "  "+c.muted(ansi.Truncate(s, w-2, "…")))
	}
	if p, ok := n.p["progress"]; ok {
		more = append(more, "  "+c.bar(uispec.Num(p, 0), w-4, c.Theme.Accent))
	}
	if n.hasSlot("footer") {
		// The footer stands for the bottom edge (the progress bar); the subtitle stays.
		if s := str(n.p, "subtitle"); s != "" {
			more = more[:1]
		} else {
			more = nil
		}
		more = foot(more)
	}
	return append(out, more...)
}

func renderTVStat(c *Ctx, n *node, w, h int) []string {
	v := uispec.Str(n.p["value"]) + str(n.p, "unit")
	label, _ := c.slotLine(n, "label", w)
	if !n.hasSlot("label") {
		label = c.muted(str(n.p, "label"))
	}
	val, ok := c.slotLine(n, "value", w/2)
	if !ok {
		val = c.bold(v)
	}
	foot, ok := c.slotLine(n, "footer", max(w-ansi.StringWidth(val)-1, 1))
	if !ok {
		foot = c.muted(str(n.p, "delta"))
	}
	out := []string{label, val + " " + foot}
	if t, ok := c.slot(n, "trend", w, 1); ok {
		return append(out, t...)
	}
	var d []float64
	for _, x := range asList(n.p["trend"]) {
		d = append(d, uispec.Num(x, 0))
	}
	if len(d) > 1 {
		out = append(out, c.spark(d, w))
	}
	return out
}

func renderTVButtons(c *Ctx, n *node, w, h int) []string {
	var bs []string
	for _, b := range asList(n.p["buttons"]) {
		if m, ok := b.(map[string]any); ok {
			bs = append(bs, "[ "+str(m, "label")+" ]")
		}
	}
	if len(n.el.Children) == 0 {
		return []string{ansi.Truncate(strings.Join(bs, " "), w, "…")}
	}
	// TVButton children: each its own focusable button, after the row's own.
	var out []string
	if len(bs) > 0 {
		out = append(out, ansi.Truncate(strings.Join(bs, " "), w, "…"))
	}
	return append(out, renderRow(c, n, w, max(h-len(out), 1))...)
}

// renderTVButton: one TV button, "[ label ]" (its content slot inside the brackets); enter presses it.
func renderTVButton(c *Ctx, n *node, w, h int) []string {
	label := str(n.p, "label")
	if ic := str(n.p, "icon"); ic != "" {
		label = Icon(ic) + " " + label
	}
	if l, ok := c.slotLine(n, "content", max(w-4, 1)); ok {
		label = l
	}
	st := lipgloss.NewStyle()
	switch str(n.p, "role") {
	case "primary":
		st = st.Bold(true).Foreground(c.Theme.Accent)
	case "destructive":
		st = st.Foreground(c.Theme.Danger)
	}
	if c.Focus == n.id {
		st = lipgloss.NewStyle().Bold(true).Foreground(c.Theme.AccentText).Background(c.Theme.Accent)
	}
	return []string{st.Render("[ " + label + " ]")}
}

func keyTVButton(c *Ctx, n *node, k string) (bool, []Action) {
	if k != "enter" && k != " " && k != "space" {
		return false, nil
	}
	return true, append(tvBinding(n.p["action"]), c.fire(n, "press")...)
}

// tvBinding is a catalog action binding ({action, params}) as the host's action.
func tvBinding(v any) []Action {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	name, _ := m["action"].(string)
	if name == "" {
		return nil
	}
	params, _ := m["params"].(map[string]any)
	return []Action{{Name: name, Params: params}}
}

func renderTVChart(c *Ctx, n *node, w, h int) []string {
	var d []float64
	for _, x := range asList(n.p["data"]) {
		d = append(d, uispec.Num(x, 0))
	}
	out, ok := c.slot(n, "header", w, max(h-1, 1))
	if !ok {
		out = []string{c.bold(str(n.p, "title"))}
	}
	if len(d) == 0 {
		return append(out, c.muted(cmpOr(str(n.p, "summary"), "no data")))
	}
	out = append(out, c.columns(d, w-6, max(min(h-3, 6), 2), str(n.p, "unit"))...)
	return append(out, "      "+c.muted(axis(strs(n.p["labels"]), w-6)))
}

func renderTVList(c *Ctx, n *node, w, h int) []string {
	if head, ok := c.tvHeader(n, w, h); ok {
		// The header slot stands for the title (and caption): the rest draws without them.
		p := make(map[string]any, len(n.p))
		for k, v := range n.p {
			if k != "title" && k != "caption" {
				p[k] = v
			}
		}
		rest := *n
		rest.p = p
		return append(head, renderTVRows(c, &rest, w, max(h-len(head), 1))...)
	}
	return renderTVRows(c, n, w, h)
}

// renderTVRows draws a shelf's or list's title and rows: projects, items, TVCard children or threads.
func renderTVRows(c *Ctx, n *node, w, h int) []string {
	if str(n.p, "source") == "projects" {
		return renderTVProjects(c, n, w, h)
	}
	if items := asList(n.p["items"]); len(items) > 0 {
		var out []string
		if t := str(n.p, "title"); t != "" || !n.hasSlot("header") {
			out = append(out, c.bold(t))
		}
		for i, it := range items {
			lead := c.tvCursor(n, i)
			if l, ok := c.template(n, "item", tvItemRow(it), i, max(w-2, 1), max(h-len(out), 1)); ok {
				out = append(out, indent(l, lead)...)
				continue
			}
			if m, ok := it.(map[string]any); ok {
				out = append(out, spread(lead+cmpOr(str(m, "title"), str(m, "label")), c.muted(cmpOr(str(m, "value"), str(m, "badge"))), w))
			} else {
				out = append(out, lead+fmt.Sprint(it))
			}
		}
		return out
	}
	if str(n.p, "source") == "" && len(n.el.Children) > 0 {
		out := []string{}
		if t := str(n.p, "title"); t != "" {
			out = append(out, c.bold(t))
		}
		return append(out, c.stack(n, w, h-len(out), 0, 0)...)
	}
	if n.hasSlot("item") || n.hasSlot("empty") {
		var out []string
		if t := str(n.p, "title"); t != "" {
			out = append(out, c.bold(t))
		}
		ts := c.threads(n.p)
		if len(ts) == 0 {
			if e, ok := c.slot(n, "empty", w, max(h-len(out), 1)); ok {
				return append(out, e...)
			}
		} else if n.hasSlot("item") {
			c.Local[n.id] = min(c.Local[n.id], len(ts)-1)
			for i, t := range ts {
				if len(out) >= h {
					break
				}
				l, _ := c.template(n, "item", c.tvThreadRow(t), i, max(w-2, 1), h-len(out))
				out = append(out, indent(l, c.tvCursor(n, i))...)
			}
			return out
		}
	}
	n.el.Type = "ThreadList" // a live source: the thread list it stands for
	return renderThreadList(c, n, w, h)
}

// tvCursor is a row's lead: the cursor on the focused block's current row, else two spaces.
func (c *Ctx) tvCursor(n *node, i int) string {
	if c.Focus == n.id && i == c.Local[n.id] {
		return c.accent("▸ ")
	}
	return "  "
}

// indent puts lead before a template's first line and lines up the rest under it.
func indent(lines []string, lead string) []string {
	for j := range lines {
		if j == 0 {
			lines[j] = lead + lines[j]
		} else {
			lines[j] = "  " + lines[j]
		}
	}
	return lines
}

// tvItemRow is a TVList item as its template's $item: the item as given, without its action.
func tvItemRow(it any) any {
	m, ok := it.(map[string]any)
	if !ok {
		return it
	}
	row := make(map[string]any, len(m))
	for k, v := range m {
		if k != "action" {
			row[k] = v
		}
	}
	return row
}

// tvRow is one row a TV shelf or list moves over: its $item, the thread it selects, its action.
type tvRow struct {
	row    any
	thread string
	action any
}

// tvRows are a shelf's or list's rows in drawing order; none for a shelf of TVCard children (each
// card is its own block). live reports a thread source, whose keys are the ThreadList's.
func (c *Ctx) tvRows(n *node) (rows []tvRow, live bool) {
	switch {
	case str(n.p, "source") == "projects":
		for _, r := range c.Rollup() {
			row := tvProjectRow(r)
			id, _ := row["threadId"].(string)
			rows = append(rows, tvRow{row: row, thread: id})
		}
	case len(asList(n.p["items"])) > 0:
		for _, it := range asList(n.p["items"]) {
			m, _ := it.(map[string]any)
			rows = append(rows, tvRow{row: tvItemRow(it), action: m["action"]})
		}
	case str(n.p, "source") == "" && len(n.el.Children) > 0:
	default:
		for _, t := range c.threads(n.p) {
			rows = append(rows, tvRow{row: c.tvThreadRow(t), thread: t.ID})
		}
		return rows, true
	}
	return rows, false
}

// keyTVList moves over a shelf's or list's rows and fires the per-row events: the cursor moving
// is itemHoverEnd/itemHoverStart, enter itemPress and itemDoubleClick then the row's own action
// (selecting its thread fires select), m or shift+f10 itemContextMenu.
func keyTVList(c *Ctx, n *node, k string) (used bool, acts []Action) {
	rows, live := c.tvRows(n)
	if len(rows) == 0 {
		return false, nil
	}
	cur := min(c.Local[n.id], len(rows)-1)
	prev := cur
	defer func() {
		if now := min(c.Local[n.id], len(rows)-1); now != prev {
			acts = append(acts, c.itemMoved(n, rows[prev].row, rows[now].row)...)
		}
	}()
	r := rows[cur]
	switch k {
	case "m", "shift+f10":
		return c.itemKey(n, k, r.row)
	case "enter":
		_, ev := c.itemKey(n, k, r.row)
		var own []Action
		switch {
		case live:
			_, own = keyThreadList(c, n, k)
		case r.thread != "":
			own = []Action{{Name: "selectThread", Params: map[string]any{"threadId": r.thread}}}
		default:
			own = tvBinding(r.action)
		}
		if r.thread != "" {
			ev = append(ev, c.itemEvent(n, "select", r.row)...)
		}
		return true, append(own, ev...)
	}
	if live {
		return keyThreadList(c, n, k)
	}
	switch k {
	case "up", "k":
		cur = max(cur-1, 0)
	case "down", "j":
		cur = min(cur+1, len(rows)-1)
	case "home", "g":
		cur = 0
	case "end", "G":
		cur = len(rows) - 1
	default:
		return false, nil
	}
	c.Local[n.id] = cur
	return true, nil
}

// renderTVProjects: a project shelf as one row per project agent: ◆, the name, the status a TV
// tile shows in its corner and the rollup's counts; then "+ New project" when it has a create card.
func renderTVProjects(c *Ctx, n *node, w, h int) []string {
	var out []string
	if t := str(n.p, "title"); t != "" {
		head := c.bold(t)
		if cap := str(n.p, "caption"); cap != "" {
			head += "  " + c.muted(cap)
		}
		out = append(out, head)
	}
	rs := c.Rollup()
	if len(rs) == 0 {
		if e, ok := c.slot(n, "empty", w, max(h-len(out), 1)); ok {
			return append(out, e...)
		}
		return append(out, c.muted(cmpOr(str(n.p, "empty"), "No projects yet")))
	}
	for i, r := range rs {
		if l, ok := c.template(n, "item", tvProjectRow(r), i, max(w-2, 1), max(h-len(out), 1)); ok {
			out = append(out, indent(l, c.tvCursor(n, i))...)
			continue
		}
		st := StatusIdle
		switch {
		case r.Waiting() > 0:
			st = StatusWaiting
		case r.Failed() > 0:
			st = StatusFailed
		case r.Working() > 0:
			st = StatusWorking
		}
		var counts []string
		for _, s := range []Status{StatusWaiting, StatusFailed, StatusWorking} {
			if k := r.Counts[s]; k > 0 {
				counts = append(counts, fmt.Sprintf("%d %s", k, s.Word()))
			}
		}
		if len(counts) == 0 {
			counts = append(counts, fmt.Sprintf("%d threads", r.Total))
		}
		out = append(out, spread(c.tvCursor(n, i)+c.fg(c.Theme.Agent).Render(LevelManager.Glyph())+" "+c.bold(r.Name)+"  "+c.StatusGlyph(st), c.muted(strings.Join(counts, " · ")), w))
	}
	if boolp(n.p, "create") {
		if l, ok := c.slotLine(n, "create", max(w-2, 1)); ok {
			out = append(out, "  "+l)
		} else {
			out = append(out, "  "+c.muted("+ "+cmpOr(str(n.p, "createLabel"), "New project")))
		}
	}
	return out
}
