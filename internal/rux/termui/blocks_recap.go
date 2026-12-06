package termui

// ThreadRecap, the daily brief, in the terminal: what needs you (questions, decisions, failures,
// threads stuck starting), then today's threads (working first) and the days before. A port of
// web/src/blocks/recapModel.ts; enter selects a thread like ThreadList.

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
	register("ThreadRecap", block{render: renderRecap, fill: true, focus: true, key: keyRecap})
}

const recapStuck = 10 * time.Minute

func recapState(t authapi.ThreadSummary, now time.Time) string {
	switch {
	case t.Archived || t.Status == "archived" || t.Status == "destroyed" || t.Status == "destroying":
		return "archived"
	case t.Decision != nil:
		return "decision"
	case t.NeedsInput:
		return "question"
	case t.Status == "failed" || t.Status == "lost":
		return "failed"
	case t.Status == "provisioning" || t.Status == "starting" || t.Status == "waking":
		if at, err := time.Parse(time.RFC3339, t.Updated); err == nil && now.Sub(at) > recapStuck {
			return "stuck"
		}
		return "starting"
	case t.Status == "running" || t.Status == "working" || t.Status == "native":
		return "working"
	case t.Status == "asleep" || t.Status == "sleeping":
		return "asleep"
	}
	return "done"
}

var recapLook = map[string]struct{ glyph, tone, label string }{
	"decision": {"?", "warning", "Decision"}, "question": {"✉", "warning", "Waiting"}, "failed": {"✕", "danger", "Failed"},
	"stuck": {"◷", "warning", "Stuck"}, "working": {"●", "accent", "Working"}, "starting": {"↻", "info", "Starting"},
	"done": {"✓", "success", "Done"}, "asleep": {"☾", "default", "Asleep"}, "archived": {"▪", "default", "Archived"},
}

var recapNeeds = []string{"decision", "question", "failed", "stuck"}

type recapRow struct {
	t     authapi.ThreadSummary
	state string
}

type recapSection struct {
	id, header string // id as recapModel.ts's: needs, today, day:YYYY-MM-DD
	rows       []recapRow
}

// recapIcon is recapModel.ts's icon per state, for a template's $item.
var recapIcon = map[string]string{
	"decision": "bell", "question": "chat", "failed": "close", "stuck": "clock", "working": "bolt",
	"starting": "refresh", "done": "check", "asleep": "moon", "archived": "tray",
}

// item is the row as an item template's $item and /event/item: recapModel.ts's RecapRow.
func (r recapRow) item(value, subtitle string) map[string]any {
	look := recapLook[r.state]
	return map[string]any{"id": r.t.ID, "title": cmpOr(r.t.Title, r.t.ID), "subtitle": subtitle, "value": value,
		"icon": recapIcon[r.state], "tone": look.tone, "state": r.state, "running": r.state == "working"}
}

// value is the row's right-hand word: its PR, else its state's label.
func (r recapRow) value() string {
	if r.t.PR != nil && r.t.PR.PR > 0 {
		return fmt.Sprintf("#%d", r.t.PR.PR)
	}
	return recapLook[r.state].label
}

// subtitle is the row's second line: the project and the latest words (the question for a decision).
func (r recapRow) subtitle() string {
	snippet := r.t.Last
	if r.state == "decision" && r.t.Decision != nil {
		snippet = r.t.Decision.Question
	} else if snippet == "" && r.state == "working" {
		snippet = r.t.Step
	}
	return strings.Join(nonEmpty(r.t.Project, strings.Join(strings.Fields(snippet), " ")), " · ")
}

func (c *Ctx) recap(p map[string]any) []recapSection {
	if c.Data == nil {
		return nil
	}
	now := c.Data.Now()
	days := min(max(int(num(p, "days", 2)), 1), 14)
	show := true
	if _, ok := p["showFinished"]; ok {
		show = boolp(p, "showFinished")
	}
	project := strings.ToLower(str(p, "project"))
	day := func(at time.Time) string { return at.Local().Format("2006-01-02") }
	today := day(now)
	window := map[string]int{}
	for i := 0; i < days; i++ {
		window[day(now.AddDate(0, 0, -i))] = i
	}
	var needs []recapRow
	byDay := map[string][]recapRow{}
	for _, t := range c.Data.Threads() {
		if t.Kind != "" || t.Parent != "" {
			continue // managers, the lead, sub-agents
		}
		if project != "" && strings.ToLower(t.Project) != project {
			continue
		}
		s := recapState(t, now)
		at, err := time.Parse(time.RFC3339, cmpOr(t.Updated, t.Created))
		d := today
		if err == nil {
			d = day(at)
		}
		_, inWindow := window[d]
		isNeed := false
		for _, n := range recapNeeds {
			isNeed = isNeed || n == s
		}
		if isNeed && (s == "decision" || s == "question" || inWindow) {
			needs = append(needs, recapRow{t, s})
			continue
		}
		if !inWindow || (!show && s != "working" && s != "starting") {
			continue
		}
		byDay[d] = append(byDay[d], recapRow{t, s})
	}
	newest := func(rs []recapRow) func(i, j int) bool {
		return func(i, j int) bool { return rs[i].t.Updated > rs[j].t.Updated }
	}
	var out []recapSection
	if len(needs) > 0 {
		rank := func(s string) int {
			for i, n := range recapNeeds {
				if n == s {
					return i
				}
			}
			return 9
		}
		sort.SliceStable(needs, func(i, j int) bool {
			if rank(needs[i].state) != rank(needs[j].state) {
				return rank(needs[i].state) < rank(needs[j].state)
			}
			return needs[i].t.Updated > needs[j].t.Updated
		})
		out = append(out, recapSection{"needs", "Needs you", needs})
	}
	work := func(s string) int {
		switch s {
		case "working":
			return 0
		case "starting":
			return 1
		}
		return 2
	}
	td := byDay[today]
	sort.SliceStable(td, func(i, j int) bool {
		if work(td[i].state) != work(td[j].state) {
			return work(td[i].state) < work(td[j].state)
		}
		return td[i].t.Updated > td[j].t.Updated
	})
	out = append(out, recapSection{"today", "Today", td})
	for i := 1; i < days; i++ {
		at := now.AddDate(0, 0, -i)
		rs := byDay[day(at)]
		if len(rs) == 0 {
			continue
		}
		sort.SliceStable(rs, newest(rs))
		h := at.Format("Jan 2")
		if i == 1 {
			h = "Yesterday · " + h
		}
		out = append(out, recapSection{"day:" + day(at), h, rs})
	}
	return out
}

// recapLines lays the sections out: a line per header, two per thread; ids maps line → thread.
func (c *Ctx) recapLines(n *node, w int) ([]string, []string) {
	var lines, ids []string
	var order []string
	for _, s := range c.recap(n.p) {
		for _, r := range s.rows {
			order = append(order, r.t.ID)
		}
	}
	cur := -1
	if len(order) > 0 {
		cur = min(c.Local[n.id], len(order)-1)
		c.Local[n.id] = cur
	}
	focused := c.Focus == n.id
	sel := c.selected()
	idx := 0
	for si, s := range c.recap(n.p) {
		if si > 0 {
			lines, ids = append(lines, ""), append(ids, "")
		}
		// The workspace's group template draws the section's header (its $item as recap.tsx's).
		if l, ok := c.template(n, "group", map[string]any{"id": s.id, "header": s.header, "total": float64(len(s.rows)), "more": 0.0}, si, w, 1); ok {
			lines, ids = append(lines, l...), append(ids, make([]string, len(l))...)
		} else {
			lines, ids = append(lines, c.fg(c.Theme.Muted).Bold(true).Render(strings.ToUpper(s.header))), append(ids, "")
		}
		if len(s.rows) == 0 {
			if l, ok := c.slot(n, "empty", w, 2); ok {
				lines, ids = append(lines, l...), append(ids, make([]string, len(l))...)
			} else {
				lines, ids = append(lines, c.muted("  Nothing yet today.")), append(ids, "")
			}
		}
		for _, r := range s.rows {
			look := recapLook[r.state]
			value := r.value()
			mark, st := "  ", lipgloss.NewStyle()
			switch {
			case focused && idx == cur:
				mark, st = c.accent("▸ "), st.Bold(true).Foreground(c.Theme.Accent)
			case r.t.ID == sel:
				mark, st = c.accent("▌ "), st.Bold(true)
			}
			sub := r.subtitle()
			// An item template draws the row (up to its two lines) after the cursor's mark.
			if l, ok := c.template(n, "item", r.item(value, sub), idx, max(w-2, 1), 2); ok {
				if len(l) == 0 {
					l = []string{""}
				}
				for i, x := range l {
					m := mark
					if i > 0 {
						m = "  "
					}
					lines, ids = append(lines, m+x), append(ids, r.t.ID)
				}
				idx++
				continue
			}
			right := c.fg(c.Theme.Tone(look.tone)).Render(value)
			head := mark + c.fg(c.Theme.Tone(look.tone)).Render(look.glyph+" ") + st.Render(ansi.Truncate(cmpOr(r.t.Title, r.t.ID), max(w-8-ansi.StringWidth(value), 4), "…"))
			lines, ids = append(lines, spread(head, right, w)), append(ids, r.t.ID)
			lines, ids = append(lines, "    "+c.muted(ansi.Truncate(sub, max(w-4, 1), "…"))), append(ids, r.t.ID)
			idx++
		}
	}
	return lines, ids
}

func renderRecap(c *Ctx, n *node, w, h int) []string {
	if c.Data == nil {
		return c.waiting("the brief")
	}
	lines, ids := c.recapLines(n, w)
	// Keep the cursor's thread in view.
	want := -1
	order := 0
	for i, id := range ids {
		if id != "" && (i == 0 || ids[i-1] != id) {
			if order == c.Local[n.id] {
				want = i
			}
			order++
		}
	}
	start := 0
	if want >= h-1 {
		start = want - h + 3
	}
	c.Local[n.id+":top"] = start
	if start > 0 {
		lines = lines[start:]
	}
	return lines
}

func keyRecap(c *Ctx, n *node, k string) (used bool, acts []Action) {
	var order []recapRow
	for _, s := range c.recap(n.p) {
		order = append(order, s.rows...)
	}
	if len(order) == 0 {
		return false, nil
	}
	item := func(i int) map[string]any { r := order[i]; return r.item(r.value(), r.subtitle()) }
	prev := min(c.Local[n.id], len(order)-1)
	// The cursor is the terminal's pointer: the row it lands on gets itemHoverStart.
	defer func() {
		if now := min(c.Local[n.id], len(order)-1); now != prev {
			acts = append(acts, c.itemMoved(n, item(prev), item(now))...)
		}
	}()
	if k == "m" || k == "shift+f10" {
		return c.itemKey(n, k, item(prev))
	}
	cur, ok, enter := listKey(c.Local[n.id], len(order), k)
	c.Local[n.id] = cur
	if enter {
		if n.split != "" {
			c.Local[n.split+":stack"] = 1
			c.Focus = n.panel + "/"
		}
		_, more := c.itemKey(n, k, item(cur))
		more = append(c.itemEvent(n, "select", item(cur)), more...)
		return true, append([]Action{{Name: "selectThread", Params: map[string]any{"threadId": order[cur].t.ID}}}, more...)
	}
	return ok, nil
}
