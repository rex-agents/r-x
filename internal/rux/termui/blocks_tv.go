package termui

// The TV blocks (TVScreen and friends) belong only in a workspace's adapt.tv design, which
// tui-next never picks (it uses the terminal design, else phone, tablet or desktop). When one
// shows up anyway, it draws as the nearest plain block: a heading, cards and tiles as lines,
// lists and charts with the terminal's own components. The design library's TV pieces keep their
// meaning in the terminal's signal language: an agent card is the status glyph, the title and the
// project; a project pill or tile is the manager's ◆, its name and its rollup; the focus hero
// shows the thread a TV would feature first; the voice hint draws nothing (there's no voice here).

import (
	"fmt"
	"strings"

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
	register("TVChart", block{render: renderTVChart, degraded: "Chart"})
	register("TVList", block{render: renderTVList, fill: true, focus: true, key: keyThreadList, degraded: "ThreadList"})
	register("TVShelf", block{render: renderTVList, fill: true, focus: true, key: keyThreadList, degraded: "ThreadList"})
	register("TVVoiceHint", block{render: func(*Ctx, *node, int, int) []string { return nil }, degraded: "nothing"})
}

func renderTVContainer(c *Ctx, n *node, w, h int) []string {
	var out []string
	if t := cmpOr(str(n.p, "title"), str(n.p, "label")); t != "" {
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
		out = append(out, head, "")
	}
	if tabs := strs(n.p["tabs"]); len(tabs) > 0 {
		out = append(out, c.muted(strings.Join(tabs, " │ ")))
	}
	return append(out, c.stack(n, w, h-len(out), 0, 1)...)
}

func renderTVText(c *Ctx, n *node, w, h int) []string {
	var out []string
	if e := str(n.p, "eyebrow"); e != "" {
		out = append(out, c.muted(strings.ToUpper(e)))
	}
	out = append(out, c.fg(c.Theme.Tone(str(n.p, "tone"))).Bold(true).Render(str(n.p, "title")))
	return append(out, wrap(cmpOr(str(n.p, "summary"), str(n.p, "message")), w)...)
}

// renderTVHero: a banner is its text (and a brief from the live threads when its source is
// brief); a focus hero shows the thread a TV would feature first: the first live thread that isn't
// the lead or a manager.
func renderTVHero(c *Ctx, n *node, w, h int) []string {
	if str(n.p, "variant") != "focus" {
		out := renderTVText(c, n, w, h)
		if str(n.p, "summary") == "" && str(n.p, "source") == "brief" && c.Data != nil {
			out = append(out, wrap(tvBrief(c.Data.Threads()), w)...)
		}
		return append(out, c.stack(n, w, h-len(out), 0, 1)...)
	}
	t, ok := tvFeatured(c)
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

func renderTVCard(c *Ctx, n *node, w, h int) []string {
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
		out := []string{spread(mark+c.bold(ansi.Truncate(str(n.p, "title"), max(w-24, 8), "…")), right, w)}
		if l := str(n.p, "line"); l != "" {
			out = append(out, "  "+c.muted(ansi.Truncate(l, w-2, "…")))
		}
		return out
	case "create":
		return []string{c.muted("+ " + cmpOr(str(n.p, "title"), "New project"))}
	}
	right := c.muted(cmpOr(str(n.p, "badge"), str(n.p, "status")))
	out := []string{spread(c.fg(c.Theme.Tone(str(n.p, "tone"))).Render("▪ ")+c.bold(ansi.Truncate(str(n.p, "title"), w-12, "…")), right, w)}
	if s := str(n.p, "subtitle"); s != "" {
		out = append(out, "  "+c.muted(ansi.Truncate(s, w-2, "…")))
	}
	if p, ok := n.p["progress"]; ok {
		out = append(out, "  "+c.bar(uispec.Num(p, 0), w-4, c.Theme.Accent))
	}
	return out
}

func renderTVStat(c *Ctx, n *node, w, h int) []string {
	v := uispec.Str(n.p["value"]) + str(n.p, "unit")
	out := []string{c.muted(str(n.p, "label")), c.bold(v) + " " + c.muted(str(n.p, "delta"))}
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
	return []string{ansi.Truncate(strings.Join(bs, " "), w, "…")}
}

func renderTVChart(c *Ctx, n *node, w, h int) []string {
	var d []float64
	for _, x := range asList(n.p["data"]) {
		d = append(d, uispec.Num(x, 0))
	}
	out := []string{c.bold(str(n.p, "title"))}
	if len(d) == 0 {
		return append(out, c.muted(cmpOr(str(n.p, "summary"), "no data")))
	}
	out = append(out, c.columns(d, w-6, max(min(h-3, 6), 2), str(n.p, "unit"))...)
	return append(out, "      "+c.muted(axis(strs(n.p["labels"]), w-6)))
}

func renderTVList(c *Ctx, n *node, w, h int) []string {
	if str(n.p, "source") == "projects" {
		return renderTVProjects(c, n, w, h)
	}
	if items := asList(n.p["items"]); len(items) > 0 {
		out := []string{c.bold(str(n.p, "title"))}
		for _, it := range items {
			if m, ok := it.(map[string]any); ok {
				out = append(out, spread("  "+cmpOr(str(m, "title"), str(m, "label")), c.muted(cmpOr(str(m, "value"), str(m, "badge"))), w))
			} else {
				out = append(out, "  "+fmt.Sprint(it))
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
	n.el.Type = "ThreadList" // a live source: the thread list it stands for
	return renderThreadList(c, n, w, h)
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
		return append(out, c.muted(cmpOr(str(n.p, "empty"), "No projects yet")))
	}
	for _, r := range rs {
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
		out = append(out, spread("  "+c.fg(c.Theme.Agent).Render(LevelManager.Glyph())+" "+c.bold(r.Name)+"  "+c.StatusGlyph(st), c.muted(strings.Join(counts, " · ")), w))
	}
	if boolp(n.p, "create") {
		out = append(out, "  "+c.muted("+ "+cmpOr(str(n.p, "createLabel"), "New project")))
	}
	return out
}
