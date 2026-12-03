package authtui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/rex-agents/r-x/internal/rux/transcript"
)

const (
	cardH     = 6
	gutterW   = 3
	cardW     = 25
	logoW     = 42
	logoH     = 15
	previewW  = 32
	minPrevW  = 90 // narrower terminals drop the preview column
	sparkRune = "▁▂▃▄▅▆▇█"
	boxH      = 3 // the thread's input box
)

func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	if pad := w - lipgloss.Width(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

func blank(w int) string { return strings.Repeat(" ", max(w, 0)) }

func (m *Model) View() string {
	if m.w < 24 || m.h < 7 {
		return "rux: terminal too small"
	}
	m.zones = map[string]func(){}
	var out []string
	out = append(out, m.header())
	banners := m.banners()
	out = append(out, banners...)
	out = append(out, blank(m.w))   // space under the top bar
	bodyH := max(m.h-len(out)-2, 1) // the footer, and a blank row above it
	m.bodyTop = len(out)
	var body []string
	switch {
	case m.setup != nil:
		body = center(m.setup.view(m.w), m.w, bodyH)
	case m.pform != nil:
		body = center(m.projFormView(), m.w, bodyH)
	case m.form != nil:
		body = center(m.formView(), m.w, bodyH)
	case m.help:
		body = center(m.helpView(), m.w, bodyH)
	case m.tab == tabThread:
		body = m.threadView(bodyH)
	case m.tab == tabMonitor && !m.monCols:
		body = m.dashboardView(bodyH)
	case m.tab == tabMonitor:
		body = m.monitorView(bodyH)
	case m.tab == tabSettings:
		body = m.settingsView(bodyH)
	default:
		body = m.packView(bodyH)
	}
	out = append(out, body...)
	out = append(out, blank(m.w), m.footer())
	return zone.Scan(strings.Join(out, "\n"))
}

func center(box string, w, h int) []string {
	lines := strings.Split(box, "\n")
	top := max((h-len(lines))/2, 0)
	left := max((w-lipgloss.Width(box))/2, 0)
	out := make([]string, h)
	for i := range out {
		out[i] = blank(w)
		if j := i - top; j >= 0 && j < len(lines) {
			out[i] = fit(blank(left)+lines[j], w)
		}
	}
	return out
}

// ---- header and footer ----

func (m *Model) header() string {
	state, st := "live", "up"
	switch {
	case !m.live:
		state, st = "offline", "down"
	case m.pack.Degraded:
		state, st = "degraded", "provisioning"
	}
	// Just whether it's live: the vault and a degraded pack get banners of their own, and the
	// leader, term, uptime and address are in MONITOR.
	pieces := []string{dot(st) + " " + stText.Render(state)}
	for {
		right := strings.Join(pieces, "  ")
		left, ok := m.headerLeft(m.w - 2 - lipgloss.Width(right))
		if ok || len(pieces) <= 1 {
			gap := max(m.w-lipgloss.Width(left)-lipgloss.Width(right), 1)
			return fit(left+blank(gap)+right, m.w)
		}
		// Keep the live dot first; drop the URL, then uptime, then the rest from the end.
		pieces = pieces[:len(pieces)-1]
	}
}

func (m *Model) banners() []string {
	var out []string
	warn := lipgloss.NewStyle().Foreground(hYellow)
	bad := lipgloss.NewStyle().Foreground(hRed)
	if m.pack.Degraded {
		out = append(out, warn.Render("▲ degraded: no pack leader is reachable, showing this authority only"))
	}
	if m.havePack && !m.pack.VaultOK {
		out = append(out, bad.Render("▲ vault unreachable: cached keys work until their TTL, new credentialed work will fail"))
	}
	if !m.live {
		out = append(out, warn.Render("▲ live feed disconnected, reconnecting…"))
	}
	if m.err != "" && !m.havePack {
		out = append(out, bad.Render("▲ "+m.err))
	}
	if n := authapi.DiskNotice(m.pack); n != "" {
		out = append(out, bad.Render("▲ "+n))
	}
	if c := m.current(); c != nil {
		if n := authapi.HealthNotice(c.th); n != "" {
			out = append(out, warn.Render("▲ "+n))
		}
	}
	// From the statuses the pack carries: the authorities check GitHub, the TUI never does.
	if n := authapi.UpdateNotice(m.pack); n != "" {
		out = append(out, lipgloss.NewStyle().Foreground(hAccent).Render("↑ "+n))
	}
	for i := range out {
		out[i] = fit(out[i], m.w)
	}
	return out
}

func (m *Model) breadcrumb() string {
	if m.tab == tabSettings {
		return stDim.Render("settings")
	}
	if m.tab == tabMonitor {
		var parts []string
		for c := 0; c <= m.mfocus; c++ {
			if n := m.mselected(c); n != nil {
				parts = append(parts, n.name)
			}
		}
		return stDim.Render("monitor") + stText.Render(strings.Join(append([]string{""}, parts...), " › "))
	}
	if m.dailyOn() {
		return m.dailyCrumb()
	}
	var parts []string
	for c := 0; c <= m.focus && c < numCols; c++ {
		if n := m.selected(c); n != nil {
			parts = append(parts, n.name)
		}
	}
	return stText.Render(strings.Join(parts, " › "))
}

func chip(k, label string) string {
	return lipgloss.NewStyle().Foreground(hText).Background(transcript.ChipBg).Padding(0, 1).Render(k) + " " + stDim.Render(label)
}

func (m *Model) footer() string {
	if m.setup != nil {
		return blank(m.w)
	}
	if m.downAsk != nil {
		return fit(lipgloss.NewStyle().Foreground(hYellow).Bold(true).Render(m.downAsk.text()), m.w)
	}
	if m.flash != "" {
		return fit(lipgloss.NewStyle().Foreground(hYellow).Render(m.flash), m.w)
	}
	var chips []string
	switch {
	case m.pform != nil && m.pform.tab == projLocal:
		chips = []string{chip("enter", "open"), chip("ctrl+a", "add"), chip("←", "up"), chip("tab", "github"), chip("esc", "cancel")}
	case m.pform != nil:
		chips = []string{chip("enter", "add"), chip("↑↓", "pick"), chip("tab", "local directory"), chip("esc", "cancel")}
	case m.form != nil:
		chips = []string{chip("enter", "create"), chip("tab", "field"), chip("ctrl+l", "local"), chip("esc", "cancel")}
	case m.tab == tabThread:
		esc := chip("esc", "back")
		if m.working() {
			esc = chip("esc", "interrupt") + "  " + chip("tab", "back")
		}
		switch {
		case m.chat.LinkSel() >= 0:
			esc = chip("enter", "open the link") + "  " + chip("esc", "let go")
		case len(m.linkBack) > 0:
			esc = chip("esc", "back to the "+m.linkBackName())
		}
		chips = []string{chip("enter", "send"), esc, m.linkChip(), chip("ctrl+o", "commands"), chip("ctrl+t", "native"), chip("ctrl+e", "expand"), chip("↑↓", "scroll"), chip("ctrl+c", "quit")}
		if ac := m.agentChips("back"); ac != nil && m.chat.LinkSel() < 0 && len(m.linkBack) == 0 {
			chips = ac
		}
	case m.tab == tabMonitor && !m.monCols:
		chips = m.dashboardChips()
	case m.tab == tabMonitor:
		chips = m.monitorChips()
	case m.tab == tabSettings:
		chips = m.settingsChips()
	case m.docked():
		chips = m.dockChips()
	default:
		open := []string{chip("enter", "open"), chip("o/O", "pane/native")}
		if m.opts.Simple { // enter opens the agent outside the TUI; N natively
			open = []string{chip("enter", "open"), chip("N", "native")}
		}
		chips = append([]string{chip("←↑↓→", "move")}, open...)
		chips = append(chips, chip("v", map[bool]string{true: "tree", false: "list"}[m.listMode()]), chip("y", m.filterLabel()), chip("z", map[bool]string{true: "show all", false: "focus"}[m.focusedTree()]), chip("n", "new thread"), chip("p", "new project"), chip("m", "monitor"), chip(",", "settings"),
			chip("?", "help"), chip("q", "quit"))
	}
	chips = slices.DeleteFunc(chips, func(c string) bool { return c == "" })
	left := m.breadcrumb()
	if m.tab == tabThread { // the header already shows where we are
		left = ""
	}
	for len(chips) > 0 {
		right := strings.Join(chips, " ")
		if lipgloss.Width(left)+2+lipgloss.Width(right) <= m.w {
			gap := m.w - lipgloss.Width(left) - lipgloss.Width(right)
			return left + blank(gap) + right
		}
		chips = chips[:len(chips)-1]
	}
	return fit(left, m.w)
}

func (m *Model) threadPreview(id string, n *node, w int) []string {
	t := n.th
	kv := func(k, v string) string {
		return stFaint.Render(fmt.Sprintf("%-7s", k)) + stText.Render(ansi.Truncate(v, w-7, "…"))
	}
	where := "vm"
	if t.Placement.Local {
		where = "local"
	}
	d := decodeThread(m.events[id])
	var recent []string
	for _, e := range d.Entries {
		if l := oneLine(e, w); l != "" {
			recent = append(recent, l)
		}
	}
	lines := []string{kv("status", t.Status), kv("on", t.Authority+" · "+where), kv("guest", cmpOr(t.Guest, "none")),
		kv("stats", fmt.Sprintf("%s · %d turns", uptime(durMs(d.MS)), d.Turns)), "", stFaint.Render("FILES")}
	if len(d.Files) == 0 {
		lines = append(lines, stDim.Render("  none"))
	}
	for _, f := range d.Files[max(len(d.Files)-3, 0):] {
		lines = append(lines, stText.Render("  ▤ "+ansi.Truncate(f, w-4, "…")))
	}
	lines = append(lines, "", stFaint.Render("RECENT"))
	if len(recent) == 0 {
		lines = append(lines, stDim.Render("  no events"))
	}
	for _, r := range recent[max(len(recent)-8, 0):] {
		lines = append(lines, r)
	}
	return lines
}

// ---- other tabs ----

// threadView is the open conversation, drawn by chatview (as rux agent draws it).
// A task's conversation has its AGENTS block on top (an agent's, its bar), cached in agentBlock.
func (m *Model) threadView(h int) []string {
	w := m.convW()
	top := m.agentBlock(w)
	if len(top) > h/2 { // a short terminal keeps room for the transcript
		top = top[:h/2]
	}
	m.chat.SetSize(w, h-len(top))
	out := append(append([]string(nil), top...), strings.Split(m.chat.View(), "\n")...)
	for i := range out {
		out[i] = fit(out[i], w)
	}
	for len(out) < h {
		out = append(out, blank(w))
	}
	return out[:h]
}

// simpleHint is what enter on n says in rux --simple, which has no chat.
func (m *Model) simpleHint(n *node) string {
	switch {
	case n == nil:
		return ""
	case n.th != nil:
		return "no chat in rux --simple: rux agent " + n.th.ID + " talks to it"
	case n.kind == colLeader:
		return "no chat in rux --simple: rux agent lead talks to it"
	case n.kind == colProject && !n.scratch:
		return "no chat in rux --simple: rux agent " + n.project + " talks to its manager"
	case n.sub != nil:
		if t := m.selected(colThread); t != nil && t.th != nil {
			return "no chat in rux --simple: rux agent " + t.th.ID + "/" + n.sub.ID + " shows it"
		}
	}
	return ""
}

func (m *Model) formView() string {
	f := m.form
	row := func(i int, label, val string) string {
		mark := "  "
		if f.field == i {
			mark = stAccent.Render("▸ ")
		}
		return mark + stFaint.Render(fmt.Sprintf("%-10s", label)) + val
	}
	place := "● VM   ○ local"
	if f.local {
		place = "○ VM   ● local"
	}
	proj := cmpOr(f.projLabel, scratchName)
	// The task is typed in the TUI's one composer (transcript.Composer), like every message.
	cw := min(m.w-4, 74) - 4 // the form's width less its padding
	f.prompt.Width = max(cw-8, 4)
	task := transcript.Composer{Width: cw, Border: fg(hFaint), For: stText.Render("new thread") + stDim.Render(" · "+proj),
		Input: f.prompt.View(), Harness: "claude code", Send: "enter run ↑"}
	if f.field == 0 {
		task.Border = fg(hAccent)
	}
	body := []string{
		stBold.Render("New thread") + stDim.Render("  in "+proj),
		"",
		task.View(),
		"",
		row(1, "placement", stText.Render(place)),
		row(2, "authority", stText.Render("‹ "+f.choices[f.auth]+" ›")),
		"",
		stDim.Render("enter creates · tab changes field · ←→ changes the choice · esc cancels"),
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(hAccent).Padding(1, 2).
		Width(min(m.w-4, 74)).Render(strings.Join(body, "\n"))
}

func (m *Model) helpView() string {
	keys := [][2]string{
		{"← ↑ ↓ →  h j k l", "move between and within columns"},
		{"enter", "open a thread or a project's manager; a missing manager opens as an empty conversation; step into the next column"},
		{"→ on a thread", "its sub-agents, read-only; enter opens one"},
		{"n", "new thread in the selected project (VM by default)"},
		{"p", "new project: from one of your GitHub repos, or from a git checkout on this machine (ctrl+a adds the highlighted folder)"},
		{"m / ,", "MONITOR (clients, hosts, guests) / SETTINGS; esc goes back"},
		{"enter  o", "on a MONITOR guest or host: enter opens a shell on it (a new Rex pane when inside Rex); o opens the guest's thread"},
		{"s  d", "on a MONITOR guest: s sleeps it (stops it, keeps its disk) or wakes it if it's asleep; d downs it (removes it) after a y/n"},
		{"v", "WORK as a tree or a list"},
		{"y", "the list's filter: daily (today's lead, projects and threads, earlier days one row each) or all time. Saved on the authority"},
		{"tab", "daily, docked: on the lead, the Today pane (talk to the lead, suggestions, pick up yesterday); on an earlier day, its pane (ask about it, bring it into today)"},
		{"z", "tree rendering: all (every branch open) or focused (only the selected branch's threads; the rest show +N). Saved on the authority, for every screen"},
		{"archived", "in the daily list, today's archived threads are under Earlier today and an earlier day's under that day, dimmed; the tree and all-time list leave them out"},
		{"a task", "its agents nest under it in the list; its conversation has an AGENTS block: ↑↓ pick an agent, enter opens it, x interrupts it, @name text in the composer messages one. In an agent, [ ] go to the previous/next one and esc back to the task. No tab: tab goes back to the list"},
		{"esc", "back to the pack"},
		{"q  ctrl+c", "quit"},
	}
	var b []string
	b = append(b, stBold.Render("Keys"), "")
	for _, k := range keys {
		b = append(b, stAccent.Render(fmt.Sprintf("%-18s", k[0]))+stText.Render(k[1]))
	}
	b = append(b, "", stDim.Render("press any key to close"))
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(hFaint).Padding(1, 2).Render(strings.Join(b, "\n"))
}

// authorityUptime is how long the attached authority has been up (its "started" time), or
// how long the feed has been connected when the authority doesn't say.
func (m *Model) authorityUptime() string {
	for _, a := range m.pack.Authorities {
		if !a.Local {
			continue
		}
		if t, err := time.Parse(time.RFC3339, a.Started); err == nil {
			return uptime(m.opts.Now().Sub(t))
		}
	}
	if m.live && !m.since.IsZero() {
		return uptime(m.opts.Now().Sub(m.since))
	}
	return ""
}

// subLabel names the open sub-agent: its name and where it runs.
func (m *Model) subLabel(t *authapi.ThreadSummary) string {
	for _, s := range t.SubAgents {
		if s.ID == m.convSub {
			return cmpOr(s.Name, s.ID) + stDim.Render(" on "+cmpOr(s.Authority, t.Authority))
		}
	}
	return m.convSub
}

// headerLeft is the top bar's left side in at most w cells: nothing on the nav view, and the path
// to what's open over it (MONITOR, SETTINGS or a conversation) after a ‹ that goes back. (The
// authority's name isn't shown: there it reads as the app's name.) ok is false if it can't fit.
func (m *Model) headerLeft(w int) (string, bool) {
	const sep = " › "
	active := lipgloss.NewStyle().Bold(true).Foreground(hAccent).Underline(true)
	if m.tab == tabPack {
		return "", true
	}
	lead := zone.Mark("crumb:pack", stAccent.Render("‹")) + " "
	m.zones["crumb:pack"] = m.closeConv
	if m.tab != tabThread {
		s := lead + active.Render(map[tab]string{tabMonitor: "MONITOR", tabSettings: "SETTINGS"}[m.tab])
		return s, lipgloss.Width(s) <= w
	}
	crumbs := m.crumbs()
	budget := w - lipgloss.Width(lead)
	plainW := func(c []string) int {
		n := 0
		for i, s := range c {
			n += lipgloss.Width(s)
			if i > 0 {
				n += lipgloss.Width(sep)
			}
		}
		return n
	}
	if plainW(crumbs) > budget && len(crumbs) > 1 {
		crumbs = crumbs[len(crumbs)-1:] // drop the project (and title, under a sub-agent) first
	}
	if over := plainW(crumbs) - budget; over > 0 {
		last := len(crumbs) - 1
		keep := lipgloss.Width(crumbs[last]) - over
		if keep < 6 {
			return "", false
		}
		crumbs[last] = ansi.Truncate(crumbs[last], keep, "…")
	}
	var parts []string
	for i, c := range crumbs {
		if i == len(crumbs)-1 {
			parts = append(parts, active.Render(c))
		} else {
			parts = append(parts, stDim.Render(c))
		}
	}
	return lead + strings.Join(parts, stFaint.Render(sep)), true
}

// crumbs are the open conversation's path: its project, its title, its sub-agent.
func (m *Model) crumbs() []string {
	var out []string
	if g := m.mgr; g != nil {
		if g.lead {
			return append(out, "lead")
		}
		return append(out, cmpOr(g.name, m.projectName(g.project)), "manager")
	}
	if task := m.openTask(); task != nil && task.ID != m.convID { // an agent: under its task
		name := m.convID
		if i := agentIndex(task, m.convID); i >= 0 {
			name = task.Agents[i].Name
		}
		return append(out, m.projectName(task.Project), cmpOr(task.Title, task.ID), "agent "+name)
	}
	t := m.threadByID(m.convID)
	if t == nil {
		return append(out, m.convID)
	}
	out = append(out, m.projectName(t.Project), cmpOr(t.Title, t.ID))
	if m.convSub != "" {
		name := m.convSub
		for _, s := range t.SubAgents {
			if s.ID == m.convSub {
				name = cmpOr(s.Name, s.ID)
			}
		}
		out = append(out, "sub-agent "+name)
	}
	return out
}

// closeConv leaves the open conversation for the pack.
func (m *Model) closeConv() {
	m.mgr, m.tab, m.linkBack = nil, tabPack, nil
	m.chat.Blur()
}

// monitorChips are the MONITOR tab's key hints for the selected node.
func (m *Model) monitorChips() []string {
	chips := []string{chip("←↑↓→", "move")}
	if n := m.mselected(m.mfocus); n != nil {
		if argv, _ := m.shellArgv(n); len(argv) > 0 || n.host != nil {
			chips = append(chips, chip("enter", "shell"))
		}
		if _, _, thread, phase, ok := m.selectedGuest(); ok {
			if thread != "" {
				chips = append(chips, chip("o", "open thread"))
			}
			sl := "sleep"
			if guestAsleep(phase) {
				sl = "wake"
			}
			chips = append(chips, chip("s", sl), chip("d", "down"))
		}
	}
	return append(chips, chip("g", "dashboard"), chip("esc", "back"), chip("?", "help"), chip("q", "quit"))
}
