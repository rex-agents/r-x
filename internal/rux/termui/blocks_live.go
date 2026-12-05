package termui

// Live rux blocks: ThreadList (its variants: blocks_threadrows.go), Chat, ThreadInfo, Fleet, Projects and the thread tree (ThreadTree,
// and AgentMap, whose pannable canvas becomes the same outline in the terminal). Blocks with no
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
	register("Chat", block{render: renderChat, fill: true, focus: true})
	register("ThreadInfo", block{render: renderThreadInfo})
	register("Fleet", block{render: renderFleet})
	register("Projects", block{render: renderProjects, focus: true, key: keyProjects})
	register("ThreadTree", block{render: renderTree, fill: true, focus: true, key: keyThreadList})
	register("AgentMap", block{render: renderTree, fill: true, focus: true, key: keyThreadList, degraded: "ThreadTree"})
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
	if str(n.p, "variant") != "" {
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

func keyThreadList(c *Ctx, n *node, k string) (bool, []Action) {
	var ids []string
	if n.el.Type == "ThreadList" && str(n.p, "variant") != "" {
		for _, r := range c.listRows(n.p) {
			ids = append(ids, r.id)
		}
	} else if n.el.Type == "ThreadList" {
		for _, t := range c.threads(n.p) {
			ids = append(ids, t.ID)
		}
	} else {
		for _, r := range c.treeRows(n.p) {
			ids = append(ids, r.id)
		}
	}
	if len(ids) == 0 {
		return false, nil
	}
	cur := min(c.Local[n.id], len(ids)-1)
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

func renderChat(c *Ctx, n *node, w, h int) []string {
	id := cmpOr(str(n.p, "threadId"), c.selected())
	if id == "" {
		return []string{c.muted("Pick a thread to see its conversation.")}
	}
	if c.Data == nil {
		return []string{c.muted("(no connection)")}
	}
	return strings.Split(c.Data.Chat(id, w, h, c.Focus == n.id), "\n")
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
		return []string{c.muted("No thread selected.")}
	}
	out := []string{lipgloss.NewStyle().Bold(true).Render(cmpOr(t.Title, t.ID)), ""}
	rows := [][2]string{
		{"Status", c.StatusBadge(ThreadStatus(t))},
		{"Project", t.Project}, {"Branch", t.Branch}, {"Guest", t.Guest},
		{"Model", strings.Join(nonEmpty(t.Engine, t.Model, t.Effort), " ")},
		{"Spend", fmt.Sprintf("$%.2f", t.Cost)},
		{"Today", fmt.Sprintf("$%.2f", t.CostToday)},
		{"ID", t.ID},
	}
	for _, r := range rows {
		if strings.TrimSpace(ansi.Strip(r[1])) == "" {
			continue
		}
		out = append(out, c.muted(fit(r[0], 9))+r[1])
	}
	if len(t.SubAgents) > 0 {
		out = append(out, "", c.muted(fmt.Sprintf("%d sub-agent(s)", len(t.SubAgents))))
	}
	return out
}

func renderFleet(c *Ctx, n *node, w, h int) []string {
	counts := map[string]int{}
	var live []authapi.ThreadSummary
	if c.Data != nil {
		for _, t := range c.Data.Threads() {
			if t.Archived {
				continue
			}
			counts[t.Status]++
			if t.Status == "working" || t.Status == "waiting" {
				live = append(live, t)
			}
		}
	}
	var out []string
	if t := str(n.p, "title"); t != "" {
		out = append(out, lipgloss.NewStyle().Bold(true).Render(t))
	}
	var tiles []string
	for _, s := range []string{"working", "waiting", "asleep", "failed"} {
		tiles = append(tiles, c.StatusGlyph(StatusOf(s))+" "+c.fg(c.statusColor(s)).Render(fmt.Sprint(counts[s]))+" "+c.muted(s))
	}
	out = append(out, strings.Join(tiles, "   "))
	for _, t := range live {
		out = append(out, "  "+c.AgentMark(ThreadLevel(t), ThreadStatus(t))+" "+ansi.Truncate(cmpOr(t.Title, t.ID), w-4, "…"))
	}
	return out
}

func renderProjects(c *Ctx, n *node, w, h int) []string {
	if c.Data == nil {
		return nil
	}
	ps := c.Data.Projects()
	if len(ps) == 0 {
		return []string{c.muted("No projects yet.")}
	}
	var out []string
	focused := c.Focus == n.id
	cur := min(c.Local[n.id], len(ps)-1)
	c.Local[n.id] = cur
	sel := c.State.Str("/selection/project")
	per := 2
	if h < len(ps)*2 {
		per = 1
	}
	start := scrollTo(cur, len(ps), max(h/per, 1))
	c.rows(n, 0, per, start)
	for i, p := range ps {
		if i < start || len(out) >= h {
			continue
		}
		count := c.muted(fmt.Sprintf("%d threads", p.Threads))
		if p.Working > 0 {
			count = c.fg(c.Theme.Success).Render(fmt.Sprintf("%d working", p.Working)) + c.muted(fmt.Sprintf(" · %d", p.Threads))
		}
		mark, st := "", lipgloss.NewStyle().Bold(true)
		switch {
		case focused && i == cur:
			mark, st = c.accent("▸ "), st.Foreground(c.Theme.Accent)
		case p.ID == sel:
			mark = c.accent("▌ ")
		case focused || sel != "":
			mark = "  "
		}
		name := mark + st.Render(cmpOr(p.Name, p.ID))
		gap := w - ansi.StringWidth(name) - ansi.StringWidth(count)
		out = append(out, name+strings.Repeat(" ", max(gap, 1))+count)
		if per == 1 {
			continue
		}
		if p.Repo != "" {
			out = append(out, c.muted("  "+p.Repo))
		}
	}
	return out
}

func keyProjects(c *Ctx, n *node, k string) (bool, []Action) {
	if c.Data == nil || len(c.Data.Projects()) == 0 {
		return false, nil
	}
	ps := c.Data.Projects()
	cur, ok, enter := listKey(c.Local[n.id], len(ps), k)
	c.Local[n.id] = cur
	if enter {
		c.State.Set("/selection/project", ps[cur].ID)
		return true, c.fire(n, "select")
	}
	return ok, nil
}

type treeRow struct {
	id, line string
}

// treeRows is the lead, projects, threads and sub-agents as an outline.
func (c *Ctx) treeRows(p map[string]any) []treeRow {
	if c.Data == nil {
		return nil
	}
	all := c.Data.Threads()
	show := boolp(p, "showFinished")
	byProject := map[string][]authapi.ThreadSummary{}
	var projects []string
	for _, t := range all {
		if t.Parent != "" || (!show && t.Archived) {
			continue
		}
		if _, ok := byProject[t.Project]; !ok {
			projects = append(projects, t.Project)
		}
		byProject[t.Project] = append(byProject[t.Project], t)
	}
	sort.Strings(projects)
	var rows []treeRow
	for pi, proj := range projects {
		last := pi == len(projects)-1
		branch, stem := "├─ ", "│  "
		if last {
			branch, stem = "└─ ", "   "
		}
		mark := "" // a project is its manager's (◆); threads without one have none
		if proj != "" {
			mark = c.AgentMark(LevelManager, StatusIdle) + " "
		}
		rows = append(rows, treeRow{"", c.muted(branch) + mark + lipgloss.NewStyle().Bold(true).Render(cmpOr(proj, "(no project)"))})
		ts := byProject[proj]
		for ti, t := range ts {
			tb := "├─ "
			ts2 := "│  "
			if ti == len(ts)-1 {
				tb, ts2 = "└─ ", "   "
			}
			rows = append(rows, treeRow{t.ID, c.muted(stem+tb) + c.AgentMark(ThreadLevel(t), ThreadStatus(t)) + " " + cmpOr(t.Title, t.ID)})
			for si, s := range t.SubAgents {
				sb := "├─ "
				if si == len(t.SubAgents)-1 {
					sb = "└─ "
				}
				rows = append(rows, treeRow{t.ID, c.muted(stem+ts2+sb) + c.AgentMark(LevelSubAgent, StatusOf(s.Status)) + " " + c.muted(cmpOr(s.Name, s.ID))})
			}
		}
	}
	return rows
}

func renderTree(c *Ctx, n *node, w, h int) []string {
	rows := c.treeRows(n.p)
	out := []string{c.AgentMark(LevelLead, StatusIdle) + " " + lipgloss.NewStyle().Bold(true).Render("lead")}
	if len(rows) == 0 {
		return append(out, c.muted("  No agents yet."))
	}
	cur := min(c.Local[n.id], len(rows)-1)
	start := scrollTo(cur, len(rows), h-1)
	c.rows(n, 1, 1, start)
	for i := start; i < len(rows) && i < start+h-1; i++ {
		l := rows[i].line
		if c.Focus == n.id && i == cur {
			l = c.accent("▸") + l
		} else {
			l = " " + l
		}
		out = append(out, l)
	}
	return out
}

func renderAskUI(c *Ctx, n *node, w, h int) []string {
	ph := cmpOr(str(n.p, "placeholder"), "Ask the agent to change this interface…")
	field := c.muted(ph)
	if c.Focus == n.id {
		return []string{c.accent("✦ ") + field + "  " + c.accent("[enter]")}
	}
	return []string{c.muted("✦ ") + field}
}

func keyAskUI(c *Ctx, n *node, k string) (bool, []Action) {
	if k != "enter" {
		return false, nil
	}
	return true, []Action{{Name: "askAgent", Params: map[string]any{"prompt": ""}}}
}
