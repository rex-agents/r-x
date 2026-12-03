package authtui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/transcript"
)

// The daily view's drawing: the list (dailyListView), and the panes docked beside it.

// seg is a run of text in one style, for a list line.
type seg struct {
	s  string
	st lipgloss.Style
}

func sg(s string, st lipgloss.Style) seg { return seg{s, st} }

var plainSt = lipgloss.NewStyle()

// dayLine is one line of a list row, w wide: segs from the left, right at the right edge. The
// selected row is tinted across, with an accent edge on its left, as the all-time list's.
func dayLine(sel bool, w int, right seg, segs ...seg) string {
	bg, edge := lipgloss.NewStyle(), " "
	if sel {
		bg = lipgloss.NewStyle().Background(transcript.ChipBg)
		edge = bg.Foreground(hAccent).Render("▌")
	}
	rw := lipgloss.Width(right.s)
	room := max(w-1-rw, 1)
	var b strings.Builder
	used := 0
	for _, x := range segs {
		if used >= room {
			break
		}
		t := x.s
		if used+lipgloss.Width(t) > room {
			t = ansi.Truncate(t, room-used, "…")
		}
		b.WriteString(x.st.Inherit(bg).Render(t))
		used += lipgloss.Width(t)
	}
	out := edge + b.String() + bg.Render(blank(max(w-1-used-rw, 0)))
	if rw > 0 {
		out += right.st.Inherit(bg).Render(right.s)
	}
	return out
}

func fg(c lipgloss.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

// dailyListView is the daily list, h rows of w, scrolled to keep the selection in view.
func (m *Model) dailyListView(h, w int) []string {
	rows := m.dayRows()
	m.hits = m.hits[:0]
	type placed struct {
		y     int
		lines []string
	}
	var all []placed
	si, y := 0, 0
	for i, r := range rows {
		if r.gap && i > 0 {
			y++
		}
		sel := r.key == m.day.key && r.selectable()
		if sel {
			si = i
		}
		ls := m.dayLines(r, sel, w)
		all = append(all, placed{y, ls})
		y += len(ls)
	}
	top := 0
	if len(all) > 0 {
		top = max(0, all[si].y+len(all[si].lines)+2-h)
	}
	out := make([]string, h)
	for i, p := range all {
		for j, l := range p.lines {
			if sy := p.y + j - top; sy >= 0 && sy < h {
				out[sy] = l
			}
		}
		if rows[i].selectable() {
			m.hits = append(m.hits, packHit{x: 0, y: m.bodyTop + p.y - top, w: w, h: len(p.lines), level: -1, pi: i})
		}
	}
	for i := range out {
		if out[i] == "" {
			out[i] = blank(w)
		}
	}
	return out
}

// leadStatus is how today's lead is: "fresh session" until it's started, else its status.
func (m *Model) leadStatus() string {
	if l := m.leadThread(); l != nil {
		return l.Status
	}
	if t := m.today(); t != nil && t.Lead != nil {
		return t.Lead.Status
	}
	return "fresh session"
}

func (m *Model) dayLines(r dayRow, sel bool, w int) []string {
	none := seg{}
	nameSt := stBold
	if sel {
		nameSt = stBold.Foreground(hAccent)
	}
	switch r.kind {
	case rowHead:
		if r.key == "h:today" {
			return []string{dayLine(false, w, none, sg("TODAY", stAccent.Bold(true)), sg(" "+r.day.Short, stDim))}
		}
		if r.key == "h:earlier" {
			label := r.text + " "
			return []string{dayLine(false, w, none, sg(label, stFaint), sg(strings.Repeat("─", max(w-2-len(label), 0)), stFaint))}
		}
		return []string{dayLine(false, w, none, sg(r.text, stFaint))}
	case rowNote:
		return []string{dayLine(false, w, none, sg("  "+r.text, stDim))}
	case rowLead:
		st, name := "up", m.brand()
		if ns := m.leaderNodes(); len(ns) > 0 {
			st, name = ns[0].status, ns[0].name
		}
		work := ""
		if ns := m.leaderNodes(); len(ns) > 0 {
			work = " · " + ns[0].body[2]
		}
		return []string{
			dayLine(sel, w, none, sg("●", fg(statusColor(st))), sg(" ", plainSt), sg(name, nameSt), sg(" ", plainSt),
				sg(" today's lead ", lipgloss.NewStyle().Foreground(hDim).Background(transcript.ChipBg))),
			dayLine(sel, w, none, sg("  "+m.leadStatus()+work, stDim)),
		}
	case rowProject:
		mgr := "no manager"
		if r.proj.Manager != "" {
			mgr = "manager " + r.proj.Manager
		}
		return []string{
			dayLine(sel, w, none, sg("●", fg(statusColor(cmpOr(r.proj.Manager, "none")))), sg(" ", plainSt), sg(m.dayProjName(r.proj), nameSt)),
			dayLine(sel, w, none, sg("  "+mgr+" · "+m.threadCount(r.day, r.proj.ID, false), stDim)),
		}
	case rowPastProject:
		return []string{dayLine(false, w, none, sg("  ▭ ", stFaint), sg(m.dayProjName(r.proj), stDim),
			sg(" "+m.threadCount(r.day, r.proj.ID, false), stFaint))}
	case rowManager:
		ts := stText
		if sel {
			ts = nameSt
		}
		what := "manager"
		if !r.mg.Current {
			what = "earlier manager"
		}
		meta := filled(what, r.mg.Status)
		if r.mg.Live > 0 {
			meta = append(meta, plural(r.mg.Live, "live thread"))
		}
		if a := age(m.opts.Now(), r.mg.Last); a != "" && r.day == m.today() {
			meta = append(meta, a)
		}
		return []string{
			dayLine(sel, w, none, sg("  │ ", stFaint), sg("◆", fg(statusColor(r.mg.Status))), sg(" ", plainSt), sg(m.managerName(&r), ts)),
			dayLine(sel, w, none, sg("  │   ", stFaint), sg(strings.Join(meta, " · "), stDim)),
		}
	case rowAgent:
		return []string{m.agentLine(sel, w, "  │   ", r.ag, r.last)}
	case rowThread:
		meta := strings.Join(filled(r.th.Status, r.th.Guest, age(m.opts.Now(), r.th.Last)), " · ")
		if task := m.threadByID(r.th.ID); task != nil && len(task.Agents) > 0 {
			meta = taskMeta(task)
		}
		ts := stText
		if sel {
			ts = nameSt
		}
		in := treeIn(r.under)
		return []string{
			dayLine(sel, w, none, sg(in+"  │ ", stFaint), sg("●", fg(statusColor(r.th.Status))), sg(" ", plainSt), sg(cmpOr(r.th.Title, r.th.ID), ts)),
			dayLine(sel, w, none, sg(in+"  │   ", stFaint), sg(meta, stDim)),
		}
	case rowDay:
		arrow := "▸ "
		if m.day.open[r.day.Date] {
			arrow = "▾ "
		}
		var names []string
		for _, p := range r.day.Projects {
			names = append(names, shortName(m.dayProjName(p)))
		}
		meta := m.threadCount(r.day, "", true)
		if len(names) > 0 {
			meta += " · " + strings.Join(names, ", ")
		}
		return []string{
			dayLine(sel, w, sg(arrow, stFaint), sg(r.day.Label, nameSt), sg(" "+r.day.Short, stDim)),
			dayLine(sel, w, none, sg(meta, stDim)),
		}
	case rowPastThread:
		st := pastStatus(r.th.Status)
		ts := stText
		if sel {
			ts = nameSt
		}
		in := treeIn(r.under)
		return []string{
			dayLine(sel, w, none, sg(in+"  │ ", stFaint), sg("●", fg(statusColor(st))), sg(" ", plainSt), sg(cmpOr(r.th.Title, r.th.ID), ts)),
			dayLine(sel, w, none, sg(in+"  │   ", stFaint), sg(st, stDim)),
		}
	}
	return nil
}

// treeIn is the extra indent of a thread drawn under its manager.
func treeIn(under bool) string {
	if under {
		return "  │ "
	}
	return ""
}

// threadCount is a day's (or a project's on it) "3 threads · 2 archived": the threads that show,
// and the archived ones, counted whether a shows them or not.
func (m *Model) threadCount(d *authapi.Day, pid string, all bool) string {
	n, a := len(m.dayThreads(d, pid, all)), m.dayArchived(d, pid, all)
	switch {
	case a == 0:
		return plural(n, "thread")
	case n == 0: // only archived threads, hidden
		return fmt.Sprintf("%d archived", a)
	}
	return plural(n, "thread") + fmt.Sprintf(" · %d archived", a)
}

// ---- the filter's indicator and its choice ----

// withFilter puts the filter's indicator ("daily ▾") at the top right of the list, and its
// choice under it while y has it open.
func (m *Model) withFilter(rows []string, w int) []string {
	if len(rows) == 0 || w < 30 {
		return rows
	}
	tag := stDim.Render(m.filterLabel()) + stFaint.Render(" ▾") + " "
	if m.day.pick != nil {
		tag = stAccent.Render(m.filterLabel()+" ▴") + " "
	}
	rows[0] = overlay(rows[0], tag, w)
	if m.day.pick == nil {
		return rows
	}
	box := m.pickBox()
	for i, l := range box {
		if i+1 < len(rows) {
			rows[i+1] = overlay(rows[i+1], l+" ", w)
		}
	}
	return rows
}

// overlay puts s over the right end of line, w wide.
func overlay(line, s string, w int) string {
	sw := lipgloss.Width(s)
	return fit(ansi.Truncate(line, max(w-sw, 0), ""), max(w-sw, 0)) + s
}

func (m *Model) pickBox() []string {
	const inner = 18
	bs := fg(hAccent)
	out := []string{bs.Render("╭─") + stFaint.Render(" show ") + bs.Render(strings.Repeat("─", inner-7)+"╮")}
	for i, c := range viewChoices {
		mark, st := "○ ", stText
		if c.view == m.prefs.Normalize().View {
			mark = "● "
		}
		line := mark + c.label
		if i == *m.day.pick {
			st = stBold.Foreground(hAccent)
			line = "▸ " + line
		} else {
			line = "  " + line
		}
		out = append(out, bs.Render("│")+" "+st.Render(fit(line, inner-2))+" "+bs.Render("│"))
	}
	return append(out, bs.Render("╰"+strings.Repeat("─", inner)+"╯"))
}

// ---- the panes ----

// dailyPane is the right of the docked daily view, for the selection.
func (m *Model) dailyPane(h, w int) []string {
	r := m.daySel()
	if r == nil {
		return center(stDim.Render("nothing selected"), w, h)
	}
	switch r.kind {
	case rowLead:
		if m.day.leadConv && (m.mgr != nil || m.dockTarget() != "") {
			return m.threadView(h)
		}
		return m.todayPane(h, w)
	case rowDay:
		return m.pastPane(h, w)
	case rowAgent, rowManager: // the agent's bar is over its conversation; a manager's is its own
		if m.dockTarget() != "" {
			return m.threadView(h)
		}
		return center(stDim.Render(map[bool]string{true: "this manager", false: "this agent"}[r.kind == rowManager]+" is no longer on the authority"), w, h)
	case rowThread, rowPastThread:
		card := m.threadCard(r, w)
		if m.dockTarget() != "" && h > len(card)+4 {
			return append(card, m.threadView(h-len(card))...)
		}
		return append(card, center(stDim.Render("this thread is no longer on the authority"), w, max(h-len(card), 0))...)
	}
	if m.dockTarget() != "" {
		return m.threadView(h)
	}
	hint := "enter starts this project's manager"
	if r.proj.ID == "" {
		hint = "pick a thread"
	}
	return center(stDim.Render(hint), w, h)
}

// box draws body in a rounded box w wide, with title on its top edge.
func box(w int, border lipgloss.Color, title string, body []string) []string {
	bs := fg(border)
	top := bs.Render("╭" + strings.Repeat("─", max(w-2, 0)) + "╮")
	if title != "" {
		tw := lipgloss.Width(title)
		top = bs.Render("╭─") + " " + title + " " + bs.Render(strings.Repeat("─", max(w-5-tw, 0))+"╮")
	}
	out := []string{top}
	for _, l := range body {
		out = append(out, bs.Render("│")+" "+fit(l, w-4)+" "+bs.Render("│"))
	}
	return append(out, bs.Render("╰"+strings.Repeat("─", max(w-2, 0))+"╯"))
}

// spread puts left and right w apart.
func spread(left, right string, w int) string {
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return fit(left, max(w-lipgloss.Width(right)-1, 0)) + " " + right
	}
	return left + blank(gap) + right
}

// indent shifts lines right by n.
func indent(lines []string, n int) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = blank(n) + l
	}
	return out
}

func centered(s string, w int) string { return blank(max((w-lipgloss.Width(s))/2, 0)) + s }

// pill is a chip of text on the chip background; pillFocus the focused one.
func pill() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(hText).Background(transcript.ChipBg).Padding(0, 1)
}

func pillFocus() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(hAccent).Background(transcript.ChipBg).Bold(true).Padding(0, 1)
}

// pillDot is a pill with a status dot.
func pillDot(status, text string) string {
	bg := lipgloss.NewStyle().Background(transcript.ChipBg)
	return bg.Render(" ") + bg.Foreground(statusColor(status)).Render("●") + bg.Foreground(hText).Render(" "+text+" ")
}

// focused says the pane's item is focused.
func (m *Model) focused(pane, kind int, label string) bool {
	if m.day.pane != pane {
		return false
	}
	items := m.paneItems()
	if m.day.item >= len(items) {
		return false
	}
	it := items[m.day.item]
	return it.kind == kind && (label == "" || it.label == label)
}

// action draws a pane's action: accent, and tinted while focused.
func (m *Model) action(pane, kind int, label string) string {
	if m.focused(pane, kind, label) {
		return pillFocus().Render(label)
	}
	return stAccent.Render(label)
}

// composer is a pane's input box, w wide: the TUI's one composer (transcript.Composer), to
// today's lead, with its harness, model and effort (the defaults until today's session starts).
func (m *Model) composer(pane int, placeholder string, w int) []string {
	m.day.in.Placeholder = placeholder
	m.day.in.Width = max(w-8, 4)
	on := m.focused(pane, itemCompose, "")
	c := transcript.Composer{Width: w, Border: fg(hFaint), For: stText.Render(cmpOr(m.persona.Name, "lead")) + stDim.Render(" · today's lead"),
		Placeholder: "❯ " + placeholder, Harness: "claude code", Send: "tab to type"}
	if lead := findThread(m.pack, func(t *authapi.ThreadSummary) bool { return t.Kind == "lead" && t.Status != "destroyed" }); lead != nil {
		c.Harness, c.Model, c.Effort = transcript.ComposerHarness(lead.Engine, lead.Model), lead.Model, lead.Effort
		c.Where = lead.Authority
	}
	if on {
		c.Border, c.Input, c.Send = fg(hAccent), m.day.in.View(), "enter send ↑"
	}
	return strings.Split(c.View(), "\n")
}

// todayPane is the lead selected: what's on today, a way to talk to the lead, yesterday, and
// today's threads so far.
func (m *Model) todayPane(h, w int) []string {
	t := m.today()
	if t == nil {
		return center(stDim.Render("loading today…"), w, h)
	}
	name := cmpOr(m.persona.Name, "your lead")
	cw := min(w-6, 86)
	left := max((w-cw)/2, 0)
	var body []string
	add := func(ls ...string) { body = append(body, ls...) }
	block := func(ls []string) { add(indent(ls, left)...) }
	ctr := func(s string) string { return centered(s, w) }

	add(ctr(stAccent.Render(strings.ToUpper(t.Long))))
	add(ctr(stAccent.Bold(true).Render("›") + " " + stBold.Render("what's on today?")))
	add("")
	explain := "Every day starts a fresh session with " + name + ", your lead agent. It works across every project, talks to their managers and reports back here. Earlier days stay in the sidebar."
	for _, l := range strings.Split(lipgloss.NewStyle().Width(min(cw, 78)).Align(lipgloss.Center).Render(explain), "\n") {
		add(ctr(stDim.Render(strings.TrimSpace(l))))
	}
	add("")
	ths := m.dayThreads(t, "", true)
	working := 0
	for _, th := range ths {
		if isWorking(th.Status) {
			working++
		}
	}
	ls := m.leadStatus()
	chips := []string{
		pillDot(map[bool]string{true: "idle", false: ls}[ls == "fresh session"], ls),
		pill().Render(plural(len(ths), "thread") + " today"),
		pillDot(map[bool]string{true: "running", false: "idle"}[working > 0], fmt.Sprintf("%d working now", working)),
	}
	add(ctr(strings.Join(chips, "  ")))
	add("")
	block(m.composer(paneToday, "talk to your lead agent…", cw))
	add("")
	var ps []string
	for _, s := range m.suggestions() {
		if m.focused(paneToday, itemSuggest, s) {
			ps = append(ps, pillFocus().Render("▸ "+s))
		} else {
			ps = append(ps, pill().Render(s))
		}
	}
	for _, l := range joinWrap(ps, "  ", cw) {
		add(ctr(l))
	}
	if m.leadThread() != nil {
		add("", ctr(m.action(paneToday, itemOpenConv, "open today's conversation ›")+stFaint.Render("  (enter on "+name+")")))
	}
	if es := m.earlier(); len(es) > 0 {
		add("")
		block(m.dayCard(es[0], cw))
	}
	add("", indent([]string{stFaint.Render("TODAY SO FAR")}, left)[0])
	if len(ths) == 0 {
		block([]string{stDim.Render("nothing yet: talk to " + name + ", or n starts a thread")})
	}
	tw, pw := cw*9/20, cw*7/20
	for _, th := range ths {
		meta := dot(th.Status) + " " + stDim.Render(strings.Join(filled(th.Status, age(m.opts.Now(), th.Last)), " · "))
		block([]string{fit(stText.Render(cmpOr(th.Title, th.ID)), tw-1) + " " + fit(stDim.Render(m.dayProjectName(t, th.Project)), pw-1) + " " + meta})
	}

	// The mascot on top when there's room for it.
	var mascot []string
	if m.haveLogo() {
		art := strings.Split(m.logo(m.phase), "\n")
		aw := 0
		for _, l := range art {
			aw = max(aw, lipgloss.Width(l))
		}
		if len(body)+len(art)+2 <= h {
			mascot = append(indent(art, max((w-aw)/2, 0)), "")
		}
	}
	body = append(mascot, body...)
	return m.paneLines(body, h, w, true)
}

// paneLines fits a pane's lines to h rows: scrolled by the wheel (or pgup and pgdown), and a
// little way down from the top when there's room.
func (m *Model) paneLines(body []string, h, w int, lift bool) []string {
	top := 0
	if len(body) < h && lift {
		top = (h - len(body)) / 3
	}
	m.day.scroll = min(m.day.scroll, max(len(body)-h, 0))
	body = body[m.day.scroll:]
	out := make([]string, h)
	for i := range out {
		out[i] = blank(w)
		if j := i - top; j >= 0 && j < len(body) {
			out[i] = fit(body[j], w)
		}
	}
	return out
}

// dayCard is the Today pane's card of the latest earlier day: its threads, and the ways into it.
func (m *Model) dayCard(d *authapi.Day, w int) []string {
	ths := m.dayThreads(d, "", true)
	var names []string
	for _, p := range d.Projects {
		names = append(names, shortName(m.dayProjName(p)))
	}
	head := stBold.Render(strings.ToUpper(d.Label)) + " " + stDim.Render(strings.Join(filled(d.Short, m.threadCount(d, "", true), strings.Join(names, ", ")), " · "))
	body := []string{spread(head, m.action(paneToday, itemOpenDay, "open the day ›"), w-4), ""}
	const most = 5
	for i, th := range ths {
		if i == most {
			body = append(body, stFaint.Render(fmt.Sprintf("  +%d more", len(ths)-most)))
			break
		}
		body = append(body, spread("  "+dot(pastStatus(th.Status))+" "+stText.Render(cmpOr(th.Title, th.ID)), stDim.Render(m.dayProjectName(d, th.Project)), w-4))
	}
	body = append(body, "", m.action(paneToday, itemPickUp, "↳ pick up where "+d.Label+" left off"))
	return box(w, hFaint, "", body)
}

// pastPane is an earlier day selected: what was done, the lead's recap, the day's threads by
// project, and ways to bring it into today or ask about it.
func (m *Model) pastPane(h, w int) []string {
	r := m.daySel()
	d := r.day
	name := cmpOr(m.persona.Name, "your lead")
	badge := lipgloss.NewStyle().Foreground(hDim).Background(transcript.ChipBg).Padding(0, 1).Render("past day · read only")
	head := " " + stBold.Render(d.Label) + stDim.Render(" · "+d.Short) + "  " + badge
	top := []string{spread(head, m.action(panePast, itemBack, "back to today ›")+" ", w), stFaint.Render(strings.Repeat("─", w))}

	cw := min(w-6, 90)
	left := max((w-cw)/2, 0)
	var body []string
	block := func(ls []string) { body = append(body, indent(ls, left)...) }
	what := "what you did on " + d.Label
	if d.Label == "yesterday" {
		what = "what you did yesterday"
	}
	block([]string{"", stAccent.Render(strings.ToUpper(d.Long)), stAccent.Bold(true).Render("›") + " " + stBold.Render(what), ""})

	ths := m.dayThreads(d, "", true)
	session := "none"
	if d.Lead != nil {
		session = "saved"
	}
	tw := (cw - 4) / 3
	tiles := [][]string{
		box(tw, hFaint, "", []string{stFaint.Render("THREADS"), stBold.Render(fmt.Sprint(len(ths)))}),
		box(tw, hFaint, "", []string{stFaint.Render("PROJECTS"), stBold.Render(fmt.Sprint(len(d.Projects)))}),
		box(cw-2*tw-4, hFaint, "", []string{stFaint.Render("LEAD SESSION"), stBold.Render(session)}),
	}
	for i := range tiles[0] {
		block([]string{tiles[0][i] + "  " + tiles[1][i] + "  " + tiles[2][i]})
	}
	body = append(body, "")

	var recap []string
	rc, ok := m.day.recaps[d.Date]
	switch {
	case !ok || rc.Status == authapi.RecapPending:
		recap = []string{stDim.Render("writing the recap…")}
	case rc.Status == authapi.RecapFailed:
		recap = []string{lipgloss.NewStyle().Foreground(hRed).Render("the recap failed: " + cmpOr(rc.Error, "no reason given"))}
	case rc.Status == authapi.RecapNone || trim(rc.Text) == "":
		recap = []string{stDim.Render("nothing to recap")}
	default:
		recap = strings.Split(m.day.md.Markdown(trim(rc.Text), cw-6), "\n")
		if rc.Source == "summary" {
			recap = append(recap, "", stFaint.Render("put together from the threads' statuses"))
		}
	}
	block(box(cw, hFaint, stAccent.Render("›")+" "+stBold.Render(strings.ToUpper(name)+"'S RECAP"), recap))

	for _, p := range d.Projects {
		if !m.dayShows(d, p) {
			continue
		}
		var rows []string
		for _, mg := range dayManagers(d, p.ID) {
			what := map[bool]string{true: "manager", false: "earlier manager"}[mg.Current]
			if mg.Live > 0 {
				what += " · " + plural(mg.Live, "live thread")
			}
			rows = append(rows, spread(fg(statusColor(mg.Status)).Render("◆")+" "+stText.Render(what), stDim.Render(mg.Status), cw-4))
		}
		for _, th := range m.dayThreads(d, p.ID, false) {
			st := pastStatus(th.Status)
			rows = append(rows, spread(dot(st)+" "+stText.Render(cmpOr(th.Title, th.ID)), stDim.Render(st), cw-4))
		}
		if len(rows) == 0 {
			rows = append(rows, stDim.Render("only archived threads · a shows them"))
		}
		body = append(body, "")
		block(box(cw, hFaint, stBold.Render("▭ "+m.dayProjName(p))+" "+stDim.Render(m.threadCount(d, p.ID, false)), rows))
	}
	body = append(body, "")
	block([]string{m.action(panePast, itemBring, "↳ bring this into today")})

	comp := indent(m.composer(panePast, "ask "+name+" about "+d.Label+"…", cw), left)
	mid := max(h-len(top)-len(comp)-1, 1)
	out := append(top, m.paneLines(body, mid, w, false)...)
	out = append(out, blank(w))
	out = append(out, comp...)
	for i := range out {
		out[i] = fit(out[i], w)
	}
	return out[:min(len(out), h)]
}

// threadCard is the status card over a thread's conversation: its project, status, guest, last
// activity and branch.
func (m *Model) threadCard(r *dayRow, w int) []string {
	th := r.th
	status, guest, last := th.Status, th.Guest, th.Last
	live := m.threadByID(th.ID)
	if live != nil {
		status, guest = live.Status, cmpOr(live.Guest, guest)
		if live.Updated > last {
			last = live.Updated
		}
	}
	when := "last active " + age(m.opts.Now(), last) + " ago"
	if a := age(m.opts.Now(), last); a == "now" || a == "" {
		when = map[bool]string{true: "active now", false: ""}[a == "now"]
	}
	parts := filled(m.dayProjectName(r.day, th.Project), status, cmpOr(guest, "no guest"), when)
	if b := branchOf(m.events[th.ID]); b != "" {
		parts = append(parts, "⎇ "+b)
	}
	title := dot(status) + " " + stBold.Render(cmpOr(th.Title, th.ID))
	if r.kind == rowPastThread {
		title += stFaint.Render("  " + r.day.Label + " · " + r.day.Short)
	}
	body := []string{title}
	for _, l := range joinWrap(parts, " · ", w-4) {
		body = append(body, stDim.Render(l))
	}
	return box(w, hFaint, "", body)
}

// joinWrap joins parts with sep into lines at most w wide, breaking between parts.
func joinWrap(parts []string, sep string, w int) []string {
	var out []string
	line := ""
	for _, p := range parts {
		switch {
		case line == "":
			line = p
		case lipgloss.Width(line+sep+p) <= w:
			line += sep + p
		default:
			out = append(out, line)
			line = p
		}
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

// branchOf is the branch a thread's guest checked out, from its rux_checkout event, if seen.
func branchOf(evs []StoredEvent) string {
	for i := len(evs) - 1; i >= 0; i-- {
		var e struct{ Type, Branch string }
		if json.Unmarshal(evs[i].Ev, &e) == nil && e.Type == "rux_checkout" && e.Branch != "" {
			return e.Branch
		}
	}
	return ""
}

// dailyCrumb is the footer's path to the selection.
func (m *Model) dailyCrumb() string {
	r := m.daySel()
	parts := []string{"daily"}
	if r != nil {
		switch r.kind {
		case rowLead:
			parts = append(parts, m.brand())
		case rowProject:
			parts = append(parts, m.dayProjName(r.proj))
		case rowManager:
			if r.day != m.today() {
				parts = append(parts, r.day.Label+" · "+r.day.Short)
			}
			parts = append(parts, m.dayProjName(r.proj), map[bool]string{true: "manager", false: "earlier manager"}[r.mg.Current])
		case rowThread:
			parts = append(parts, m.dayProjectName(r.day, r.th.Project), cmpOr(r.th.Title, r.th.ID))
		case rowAgent:
			parts = append(parts, m.dayProjectName(r.day, r.th.Project), cmpOr(r.th.Title, r.th.ID), cmpOr(r.ag.Name, r.ag.ID))
		case rowDay:
			parts = append(parts, r.day.Label+" · "+r.day.Short)
		case rowPastThread:
			parts = append(parts, r.day.Label+" · "+r.day.Short, cmpOr(r.th.Title, r.th.ID))
		}
	}
	return stDim.Render(parts[0]) + stText.Render(strings.Join(append([]string{""}, parts[1:]...), " › "))
}

// dailyChips are the footer's keys in the daily view.
func (m *Model) dailyChips() []string {
	if m.day.pane != paneList {
		return []string{chip("enter", "send / do"), chip("tab", "next"), chip("esc", "list"), chip("ctrl+c", "quit")}
	}
	r := m.daySel()
	chips := []string{chip("↑↓", "move")}
	docked := m.docked()
	if r != nil {
		switch r.kind {
		case rowLead:
			if docked && m.leadThread() != nil {
				chips = append(chips, chip("enter", "talk"), chip("tab", "today"), chip("f", "full screen"))
			} else if docked {
				chips = append(chips, chip("enter", "talk"))
			} else {
				chips = append(chips, chip("enter", "open"))
			}
		case rowDay:
			if m.day.open[r.day.Date] && docked {
				chips = append(chips, chip("enter", "ask"), chip("←", "fold"))
			} else {
				chips = append(chips, chip("enter", "expand"))
			}
		default:
			if docked && m.dockTarget() != "" {
				chips = append(chips, chip("enter", "talk"), chip("f", "full screen"))
			} else {
				chips = append(chips, chip("enter", "open"))
			}
		}
	}
	return append(chips, chip("a", map[bool]string{true: "hide archived", false: "archived"}[m.archived]), chip("y", m.filterLabel()), chip("v", "tree"), chip("n", "new thread"), chip("p", "new project"), chip("m", "monitor"), chip(",", "settings"), chip("q", "quit"))
}
