package termui

// Live rux blocks: ThreadList (its variants: blocks_threadrows.go), Chat and ThreadInfo (the agent
// tree is the Graph block, blocks_graph.go). Blocks with no
// terminal form yet render a card naming what they are and where to open them.

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

func init() {
	register("ThreadList", block{render: renderThreadList, fill: true, focus: true, key: keyThreadList})
	register("ThreadInfo", block{render: renderThreadInfo})
	register("AskUI", block{render: renderAskUI, focus: true, key: keyAskUI})

	// Not in the terminal yet: a card that says what the block is and where it lives.
	for name, note := range map[string]string{
		"Access":       "Access registry: open in /next",
		"BlockGallery": "Block gallery: open in /next",
	} {
		register(name, block{render: placeholder(name, note), degraded: "card"})
	}
}

func placeholder(name, note string) func(c *Ctx, n *node, w, h int) []string {
	return func(c *Ctx, n *node, w, h int) []string {
		out := []string{lipgloss.NewStyle().Bold(true).Render(name)}
		return append(out, wrap(c.muted(note), w)...)
	}
}

// statusColor is a thread status's color.
func (c *Ctx) statusColor(s string) lipgloss.TerminalColor {
	switch s {
	case "working", "running", "up":
		return c.Theme.Success
	case "waiting", "blocked", "starting", "provisioning":
		return c.Theme.Warning
	case "failed", "error", "destroyed":
		return c.Theme.Danger
	}
	return c.Theme.Muted
}

// threads is the threads a list shows, newest first.
func (c *Ctx) threads(p map[string]any) []authapi.ThreadSummary {
	if c.Data == nil {
		return nil
	}
	filter := cmpOr(str(p, "filter"), "active")
	project := str(p, "project")
	var out []authapi.ThreadSummary
	for _, t := range c.Data.Threads() {
		if project != "" && t.Project != project {
			continue
		}
		if t.Parent != "" || t.Kind == "lead" {
			continue // sub-agents show under their parent in the tree; the lead has its own block
		}
		switch filter {
		case "active":
			if t.Archived || t.Status == "archived" || t.Status == "destroyed" {
				continue
			}
		case "working":
			if t.Status != "working" {
				continue
			}
		case "waiting":
			if t.Status != "waiting" {
				continue
			}
		}
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated > out[j].Updated })
	return out
}

func ago(now time.Time, rfc string) string {
	t, err := time.Parse(time.RFC3339, rfc)
	if err != nil {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// scrollTo keeps the cursor in view: the first row to show of n in h.
func scrollTo(cursor, n, h int) int {
	if n <= h || cursor < h/2 {
		return 0
	}
	return min(cursor-h/2, n-h)
}

func (c *Ctx) selected() string { return c.State.Str("/selection/thread") }

func renderThreadList(c *Ctx, n *node, w, h int) []string {
	if str(n.p, "variant") != "" || threadSlotted(n) {
		return renderThreadRows(c, n, w, h)
	}
	ts := c.threads(n.p)
	var out []string
	if t := str(n.p, "title"); t != "" {
		out = append(out, lipgloss.NewStyle().Bold(true).Render(t))
	}
	if len(ts) == 0 {
		return append(out, c.muted("No threads yet."))
	}
	compact := boolp(n.p, "compact") || h < 8
	focused := c.Focus == n.id
	cur := min(c.Local[n.id], len(ts)-1)
	c.Local[n.id] = cur
	per := 2
	if compact {
		per = 1
	}
	rows := max((h-len(out))/per, 1)
	start := scrollTo(cur, len(ts), rows)
	c.rows(n, len(out), per, start)
	now := time.Now()
	if c.Data != nil {
		now = c.Data.Now()
	}
	sel := c.selected()
	for i := start; i < len(ts) && i < start+rows; i++ {
		t := ts[i]
		mark := "  "
		title := cmpOr(t.Title, t.ID)
		st := lipgloss.NewStyle()
		switch {
		case focused && i == cur:
			mark = c.accent("▸ ")
			st = st.Bold(true).Foreground(c.Theme.Accent)
		case t.ID == sel:
			mark = c.accent("▌ ")
			st = st.Bold(true)
		}
		when := c.muted(ago(now, t.Updated))
		head := mark + c.AgentMark(ThreadLevel(t), ThreadStatus(t)) + " " + st.Render(ansi.Truncate(title, max(w-8-ansi.StringWidth(when), 4), "…"))
		gap := w - ansi.StringWidth(head) - ansi.StringWidth(when)
		out = append(out, head+strings.Repeat(" ", max(gap, 1))+when)
		if !compact {
			sub := strings.Join(nonEmpty(t.Project, ThreadStatus(t).Word(), t.Branch), " · ")
			out = append(out, "    "+c.muted(ansi.Truncate(sub, w-4, "…")))
		}
	}
	return out
}

func nonEmpty(xs ...string) []string {
	var out []string
	for _, x := range xs {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

// threadSlotted reports whether a ThreadList was given a slot: it then draws rows (rich unless a
// variant says otherwise), as the original list has no rows to put a template in.
func threadSlotted(n *node) bool {
	if n.el.Type != "ThreadList" {
		return false
	}
	for _, s := range []string{"header", "title", "search", "item", "empty", "loading"} {
		if n.hasSlot(s) {
			return true
		}
	}
	return false
}

func keyThreadList(c *Ctx, n *node, k string) (used bool, acts []Action) {
	var ids []string
	var rows []listRow
	if n.el.Type == "ThreadList" && (str(n.p, "variant") != "" || threadSlotted(n)) {
		rows = c.listRows(n.p)
		for _, r := range rows {
			ids = append(ids, r.id)
		}
	} else {
		for _, t := range c.threads(n.p) {
			ids = append(ids, t.ID)
		}
	}
	if len(ids) == 0 {
		return false, nil
	}
	cur := min(c.Local[n.id], len(ids)-1)
	// A ThreadList's rows fire the per-row events (a TV list that shares these keys doesn't).
	item := func(i int, selected bool) map[string]any { return c.threadRowItem(rows, ids[i], selected) }
	if n.el.Type == "ThreadList" {
		defer func() {
			if now := min(c.Local[n.id], len(ids)-1); now != cur {
				acts = append(acts, c.itemMoved(n, item(cur, ids[cur] == c.selected()), item(now, ids[now] == c.selected()))...)
			}
		}()
		switch k {
		case "m", "shift+f10":
			return c.itemKey(n, k, item(cur, ids[cur] == c.selected()))
		case "enter":
			if ids[cur] != "" {
				used, acts = keyThreadListMove(c, n, k, ids, cur)
				_, ev := c.itemKey(n, k, item(cur, true))
				return used, append(append(acts, ev...), c.itemEvent(n, "select", item(cur, true))...)
			}
		}
	}
	return keyThreadListMove(c, n, k, ids, cur)
}

// threadRowItem is a thread's $item: its row in the list's rows, else (the original list, which
// keeps every thread) its row as the rich list would read it, else {id, title}.
func (c *Ctx) threadRowItem(rows []listRow, id string, selected bool) map[string]any {
	now := time.Now()
	if c.Data != nil {
		now = c.Data.Now()
	}
	if rows == nil {
		rows = c.listRows(map[string]any{"filter": "all", "nest": false})
	}
	for _, r := range rows {
		if r.id == id {
			return threadItem(r, selected, now)
		}
	}
	t, _ := c.threadByID(id)
	return map[string]any{"id": id, "title": cmpOr(t.Title, id), "selected": selected}
}

func keyThreadListMove(c *Ctx, n *node, k string, ids []string, cur int) (bool, []Action) {
	switch k {
	case "up", "k":
		cur = max(cur-1, 0)
	case "down", "j":
		cur = min(cur+1, len(ids)-1)
	case "home", "g":
		cur = 0
	case "end", "G":
		cur = len(ids) - 1
	case "pgup":
		cur = max(cur-10, 0)
	case "pgdown":
		cur = min(cur+10, len(ids)-1)
	case "enter", "right", "l":
		c.Local[n.id] = cur
		if ids[cur] == "" {
			return true, nil // a project row
		}
		if n.split != "" {
			c.Local[n.split+":stack"] = 1 // a stacked SplitView pushes its content
			c.Focus = n.panel + "/"
		}
		return true, []Action{{Name: "selectThread", Params: map[string]any{"threadId": ids[cur]}}}
	default:
		return false, nil
	}
	c.Local[n.id] = cur
	return true, nil
}

func (c *Ctx) threadByID(id string) (authapi.ThreadSummary, bool) {
	if c.Data == nil {
		return authapi.ThreadSummary{}, false
	}
	for _, t := range c.Data.Threads() {
		if t.ID == id {
			return t, true
		}
	}
	return authapi.ThreadSummary{}, false
}

// ChatThread is the thread the focused Chat shows, or "".
func (c *Ctx) ChatThread() string {
	n := c.nodes[c.Focus]
	switch {
	case n == nil:
		return ""
	case isSession(n.el.Type):
		return c.sessionThread(n)
	case n.el.Type != "Chat":
		return ""
	}
	return cmpOr(str(n.p, "threadId"), c.selected())
}

func renderThreadInfo(c *Ctx, n *node, w, h int) []string {
	id := cmpOr(str(n.p, "threadId"), c.selected())
	t, ok := c.threadByID(id)
	if !ok {
		if e, ok := c.slot(n, "empty", w, h); ok {
			return e
		}
		return []string{c.muted("No thread selected.")}
	}
	// The workspace's parts: header and footer templates with the thread as $item, an item
	// template per row ($item = {label, value}).
	var row map[string]any
	if n.hasAnySlot("header", "footer") {
		row = threadInfoRow(t)
	}
	out := []string{lipgloss.NewStyle().Bold(true).Render(cmpOr(t.Title, t.ID)), ""}
	if hd, ok := c.template(n, "header", row, 0, w, max(h/3, 1)); ok {
		out = append(hd, "")
	}
	rows := [][2]string{
		{"Status", c.StatusBadge(ThreadStatus(t))},
		{"Project", t.Project}, {"Branch", t.Branch}, {"Guest", t.Guest},
		{"Model", strings.Join(nonEmpty(t.Engine, t.Model, t.Effort), " ")},
		{"Spend", fmt.Sprintf("$%.2f", t.Cost)},
		{"Today", fmt.Sprintf("$%.2f", t.CostToday)},
		{"ID", t.ID},
	}
	for i, r := range rows {
		if strings.TrimSpace(ansi.Strip(r[1])) == "" {
			continue
		}
		if n.hasSlot("item") {
			v := r[1]
			if i == 0 {
				v = string(ThreadStatus(t)) // the status word, not its badge
			}
			l, _ := c.template(n, "item", map[string]any{"label": r[0], "value": v}, i, w, max(h-len(out), 1))
			out = append(out, l...)
			continue
		}
		out = append(out, c.muted(fit(r[0], 9))+r[1])
	}
	if len(t.SubAgents) > 0 {
		out = append(out, "", c.muted(fmt.Sprintf("%d sub-agent(s)", len(t.SubAgents))))
	}
	if f, ok := c.template(n, "footer", row, 0, w, max(h-len(out)-1, 1)); ok {
		out = append(append(out, ""), f...)
	}
	return out
}

func renderAskUI(c *Ctx, n *node, w, h int) []string {
	ph := cmpOr(str(n.p, "placeholder"), "Ask the agent to change this interface…")
	field := c.muted(ph)
	// The workspace's parts: header above, actions in place of the [enter] hint, footer below.
	head, _ := c.slot(n, "header", w, max(h/3, 1))
	foot, _ := c.slot(n, "footer", w, max(h/3, 1))
	line := c.muted("✦ ") + field
	if c.Focus == n.id {
		line = c.accent("✦ ") + field + "  " + c.accent("[enter]")
	}
	if a, ok := c.slotInline(n, "actions", w/2); ok {
		line = spread(line, a, w)
		if c.Focus == n.id {
			line = spread(c.accent("✦ ")+field, a, w)
		}
	}
	return append(append(head, line), foot...)
}

func keyAskUI(c *Ctx, n *node, k string) (bool, []Action) {
	if k != "enter" {
		return false, nil
	}
	return true, []Action{{Name: "askAgent", Params: map[string]any{"prompt": ""}}}
}
