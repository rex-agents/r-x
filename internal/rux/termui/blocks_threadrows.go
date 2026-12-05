package termui

// ThreadList variants (web/src/blocks/navModel.ts threadRows; the lead chat's side list in
// TUIChat): rich is the mark, title and time, then the mono project line and the preview; flat
// is one line, "title · project · preview  time"; dense the mark, title and project; cards rich
// in a rounded box per thread, the selected one framed in the agents' green. The lead is never a
// row; a manager is one only while it waits on you; sub-agents sit under their task (nest,
// default true, false in flat; false leaves them out). A Sidebar's search (/nav/query) filters.

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

type listRow struct {
	id, title, project, meta, preview, updated, glyph string
	status                                            Status
	level                                             Level
	depth                                             int
}

func (c *Ctx) listRows(p map[string]any) []listRow {
	all := c.threadsAll()
	byID := map[string]authapi.ThreadSummary{}
	for _, t := range all {
		byID[t.ID] = t
	}
	isSub := func(t authapi.ThreadSummary) bool {
		par, ok := byID[t.Parent]
		return t.Parent != "" && ok && ThreadLevel(par) != LevelManager && ThreadLevel(par) != LevelLead
	}
	filter := cmpOr(str(p, "filter"), "active")
	project := str(p, "project")
	shown := func(t authapi.ThreadSummary) bool {
		l, s := ThreadLevel(t), ThreadStatus(t)
		if l == LevelLead || (l == LevelManager && s != StatusWaiting) || t.Status == "destroyed" {
			return false
		}
		if project != "" && t.Project != project {
			return false
		}
		switch filter {
		case "working":
			return s == StatusWorking || s == StatusProvisioning
		case "waiting":
			return s == StatusWaiting
		case "all":
			return true
		}
		return !t.Archived && s != StatusDone
	}
	q := strings.ToLower(strings.TrimSpace(c.State.Str("/nav/query")))
	matches := func(t authapi.ThreadSummary) bool {
		return q == "" || strings.Contains(strings.ToLower(t.Title), q) || strings.Contains(strings.ToLower(c.projectName(t.Project)), q) || strings.Contains(strings.ToLower(t.Branch), q)
	}
	newest := func(xs []authapi.ThreadSummary) {
		sort.SliceStable(xs, func(i, j int) bool { return xs[i].Updated > xs[j].Updated })
	}
	subs := map[string][]authapi.ThreadSummary{}
	var tops []authapi.ThreadSummary
	for _, t := range all {
		if !shown(t) {
			continue
		}
		if isSub(t) {
			subs[t.Parent] = append(subs[t.Parent], t)
		} else {
			tops = append(tops, t)
		}
	}
	newest(tops)
	nest := str(p, "variant") != "flat"
	if v, ok := p["nest"].(bool); ok {
		nest = v
	}
	row := func(t authapi.ThreadSummary, depth int) listRow {
		pname := ""
		if t.Project != "" {
			pname = c.projectName(t.Project)
		}
		sub := isSub(t)
		n := len(subs[t.ID])
		if n == 0 {
			n = len(t.SubAgents)
		}
		var meta string
		switch {
		case sub:
			meta = strings.Join(nonEmpty("sub-agent", prefixed("guest ", t.Guest)), " · ")
		case n > 0:
			meta = strings.Join(nonEmpty(pname, "task", fmt.Sprintf("%d sub-agent%s", n, plural(n))), " · ")
		default:
			branch := t.Branch
			if branch == "main" || branch == "master" {
				branch = ""
			}
			cost := ""
			if t.Cost >= 0.005 {
				cost = fmt.Sprintf("$%.2f", t.Cost)
			}
			parts := nonEmpty(pname, branch, cost)
			if len(parts) < 2 && t.Guest != "" {
				parts = append(parts, "guest "+t.Guest)
			}
			meta = strings.Join(parts, " · ")
		}
		level := LevelThread
		if sub {
			level = LevelSubAgent
		} else if ThreadLevel(t) == LevelManager {
			level = LevelManager
		}
		glyph := ""
		if pname != "" {
			glyph = glyphOf(pname)
		}
		return listRow{id: t.ID, title: cmpOr(t.Title, t.ID), project: pname, meta: meta, glyph: glyph, preview: strings.Join(strings.Fields(cmpOr(t.Last, t.Step)), " "),
			updated: t.Updated, status: ThreadStatus(t), level: level, depth: depth}
	}
	var out []listRow
	for _, t := range tops {
		var kids []authapi.ThreadSummary
		if nest {
			kids = subs[t.ID]
			newest(kids)
		}
		var kept []authapi.ThreadSummary
		for _, k := range kids {
			if matches(k) {
				kept = append(kept, k)
			}
		}
		if !matches(t) && len(kept) == 0 {
			continue
		}
		out = append(out, row(t, 0))
		if q != "" && !matches(t) {
			kids = kept
		}
		for _, k := range kids {
			out = append(out, row(k, 1))
		}
	}
	return out
}

func prefixed(p, s string) string {
	if s == "" {
		return ""
	}
	return p + s
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func renderThreadRows(c *Ctx, n *node, w, h int) []string {
	rows := c.listRows(n.p)
	variant := cmpOr(str(n.p, "variant"), "rich") // a slotted list with no variant: rich rows
	if c.Size == Compact && variant == "rich" {
		variant = "flat" // phones get flat rows, as on the web
	}
	var out []string
	if l, ok := c.slot(n, "header", w, max(h/3, 1)); ok {
		out = append(out, l...)
	} else {
		if l, ok := c.slotLine(n, "title", w); ok {
			out = append(out, l)
		} else if t := str(n.p, "title"); t != "" {
			out = append(out, c.muted(strings.ToUpper(t)))
		}
		if l, ok := c.slotLine(n, "search", w); ok {
			out = append(out, l)
		}
	}
	if c.Data == nil {
		if l, ok := c.slot(n, "loading", w, max(h-len(out), 1)); ok {
			return append(out, l...)
		}
	}
	if len(rows) == 0 {
		if l, ok := c.slot(n, "empty", w, max(h-len(out), 1)); ok {
			return append(out, l...)
		}
		return append(out, c.muted("No threads yet."))
	}
	per := map[string]int{"rich": 2, "cards": 4}[variant]
	if per == 0 {
		per = 1
	}
	now := time.Now()
	if c.Data != nil {
		now = c.Data.Now()
	}
	sel := c.selected()
	// An item template draws each row in as many lines as it draws the first.
	tpl := func(i int) ([]string, bool) {
		return c.template(n, "item", threadItem(rows[i], rows[i].id == sel, now), i, max(w-2*rows[i].depth, 1), 4)
	}
	if l, ok := tpl(0); ok {
		per = max(len(l), 1)
	}
	showPreview := true
	if v, ok := n.p["preview"].(bool); ok {
		showPreview = v
	}
	focused := c.Focus == n.id
	cur := min(c.Local[n.id], len(rows)-1)
	c.Local[n.id] = cur
	room := max((h-len(out))/per, 1)
	start := scrollTo(cur, len(rows), room)
	c.rows(n, len(out), per, start)
	for i := start; i < len(rows) && i < start+room; i++ {
		r := rows[i]
		indent := strings.Repeat("  ", r.depth)
		mark := c.AgentMark(r.level, r.status)
		when := c.muted(ago(now, r.updated))
		hi := (focused && i == cur) || (!focused && r.id == sel)
		paint := func(s string) string {
			if hi {
				return c.sel(ansi.Strip(s))
			}
			return s
		}
		full := func(s string) string { return fit(s, w) }
		if l, ok := tpl(i); ok {
			for j := 0; j < per; j++ {
				line := ""
				if j < len(l) {
					line = l[j]
				}
				out = append(out, paint(full(indent+line)))
			}
			continue
		}
		switch variant {
		case "dense":
			line := indent + mark + " " + r.title
			if r.project != "" && r.depth == 0 {
				line += "  " + c.muted(r.project)
			}
			out = append(out, paint(full(line)))
		case "flat":
			line := indent + mark + " " + c.bold(r.title)
			if r.project != "" {
				line += c.muted(" · ") + c.agentFg(r.project)
			}
			if showPreview && r.preview != "" {
				line += c.muted(" · " + r.preview)
			}
			out = append(out, paint(spread(ansi.Truncate(line, max(w-ansi.StringWidth(when)-1, 4), "…"), when, w)))
		case "cards":
			sub := r.preview
			if !showPreview || sub == "" {
				sub = r.meta
			}
			iw := w - len(indent)
			body := []string{mark + " " + c.bold(ansi.Truncate(r.title, max(iw-6, 4), "…")), "  " + c.muted(ansi.Truncate(sub, max(iw-6, 4), "…"))}
			for _, l := range c.cardBox(body, iw, hi) {
				out = append(out, indent+l)
			}
		default: // rich
			head := indent + mark + " " + c.bold(ansi.Truncate(r.title, max(w-len(indent)-4-ansi.StringWidth(when), 4), "…"))
			out = append(out, paint(spread(head, when, w)))
			sub := c.agentFg(r.meta)
			if showPreview && r.preview != "" {
				sub += c.muted(" · " + r.preview)
			}
			out = append(out, paint(full(indent+"  "+ansi.Truncate(sub, max(w-len(indent)-2, 4), "…"))))
		}
	}
	return out
}

// cardBox draws lines in a rounded box w wide; the selected card's frame is the agents' green.
func (c *Ctx) cardBox(lines []string, w int, hi bool) []string {
	col := c.Theme.Border
	if hi {
		col = c.Theme.Agent
	}
	st := c.fg(col)
	iw := max(w-4, 1)
	out := []string{st.Render("╭" + strings.Repeat("─", max(w-2, 0)) + "╮")}
	for _, l := range lines {
		out = append(out, st.Render("│")+" "+fit(l, iw)+" "+st.Render("│"))
	}
	return append(out, st.Render("╰"+strings.Repeat("─", max(w-2, 0))+"╯"))
}
