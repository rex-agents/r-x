package authtui

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/transcript"
)

// The daily view: the list's default filter (y switches it with "all time"). The list shows
// today's lead, today's projects with today's threads under them, and one row per earlier day,
// which expands to that day's threads. Docked beside it (140 columns and up), the selection
// drives the right pane: the Today pane for the lead, the previous-day pane for an earlier day,
// and the conversation with a status card for a thread.
//
// Data: GET /api/days (authapi.Days), GET /api/days/{date} for a past day's recap (which starts
// writing it), and the "day" event on the pack feed when a recap is ready. The filter is the
// authority's view pref (PUT /api/prefs {"view"}), shared with the web app.

// Days is GET /api/days.
func (c *Client) Days() (authapi.Days, error) {
	var d authapi.Days
	err := c.do("GET", "/api/days", nil, &d)
	return d, err
}

// Day is GET /api/days/{date}: the day with its recap. A past day without one starts writing it.
func (c *Client) Day(date string) (authapi.Day, error) {
	var d authapi.Day
	err := c.do("GET", "/api/days/"+url.PathEscape(date), nil, &d)
	return d, err
}

// The daily list's rows.
const (
	rowHead        = iota // a section title, not selectable
	rowNote               // a dim line ("nothing yet today"), not selectable
	rowLead               // today's lead
	rowProject            // one of today's projects
	rowThread             // one of today's threads
	rowDay                // an earlier day
	rowPastThread         // a thread of an expanded earlier day
	rowAgent              // one of a today's task's agents, nested under it
	rowManager            // a project manager active that day (any day), under its project
	rowPastProject        // a project of an expanded earlier day, over its managers and threads; not selectable
)

type dayRow struct {
	kind  int
	key   string
	text  string // a title's or note's text
	day   *authapi.Day
	proj  authapi.DayProject
	th    authapi.DayThread
	gap   bool // a blank line above it
	ag    authapi.AgentSummary
	last  bool // the task's last agent
	mg    authapi.DayManager
	under bool // a thread drawn under its (dead or replaced) manager
}

func (r dayRow) selectable() bool {
	return r.kind != rowHead && r.kind != rowNote && r.kind != rowPastProject
}

// Who has the keys while the daily view is docked.
const (
	paneList  = iota // the list
	paneToday        // the Today pane (the lead selected)
	panePast         // the previous-day pane (an earlier day selected)
)

// The focusable things in the Today and previous-day panes.
const (
	itemCompose = iota
	itemSuggest
	itemOpenDay
	itemPickUp
	itemOpenConv
	itemBring
	itemBack
)

type paneItem struct {
	kind  int
	label string
	text  string // what a suggestion sends
	date  string // the day it's about
}

type dailyState struct {
	days   *authapi.Days            // nil until fetched
	off    bool                     // the authority has no days API: the list stays all time
	recaps map[string]authapi.Recap // by date, from GET /api/days/{date} and "day" events
	asked  map[string]time.Time     // when a day's detail was last asked for
	open   map[string]bool          // EARLIER days expanded
	key    string                   // the selected row
	pick   *int                     // the filter choice, while open: the highlighted choice

	pane     int // paneList, paneToday or panePast
	item     int // the pane's focused item
	in       textinput.Model
	scroll   int
	leadConv bool   // the lead row shows the lead's conversation rather than the Today pane
	leadID   string // the lead thread the last send answered with

	fetching, stale bool
	last            time.Time
	md              *transcript.Renderer
}

func newDaily() dailyState {
	in := textinput.New()
	in.Prompt = "❯ "
	return dailyState{recaps: map[string]authapi.Recap{}, asked: map[string]time.Time{}, open: map[string]bool{},
		in: in, md: transcript.New()}
}

type (
	daysMsg struct {
		d   authapi.Days
		err error
	}
	dayMsg struct {
		date string
		d    authapi.Day
		err  error
	}
	leadSentMsg struct {
		id  string
		err error
	}
	viewSetMsg struct {
		p   authapi.Prefs
		err error
	}
)

// dailyView says the list's filter is daily (the default).
func (m *Model) dailyView() bool { return m.prefs.Normalize().View == authapi.ViewDaily }

// dailyOn says the list draws the daily view: the filter is daily and the days have come.
// An authority without the days API keeps the all-time list.
func (m *Model) dailyOn() bool {
	return m.listMode() && m.dailyView() && m.day.days != nil && !m.day.off
}

func (m *Model) fetchDays() tea.Cmd {
	m.day.fetching, m.day.stale, m.day.last = true, false, time.Now()
	c := m.c
	return func() tea.Msg {
		d, err := c.Days()
		return daysMsg{d, err}
	}
}

// dayTick refetches the days when something changed (or a minute went by, for midnight), and
// polls a selected day's recap while it's being written.
func (m *Model) dayTick() tea.Cmd {
	var cmds []tea.Cmd
	if !m.day.fetching && !m.day.off && m.dailyView() {
		since := time.Since(m.day.last)
		if (m.day.stale && since > 2*time.Second) || since > time.Minute {
			cmds = append(cmds, m.fetchDays())
		}
	}
	if m.dailyOn() {
		cmds = append(cmds, m.wantDay())
	}
	return tea.Batch(cmds...)
}

func (m *Model) onDays(msg daysMsg) tea.Cmd {
	m.day.fetching = false
	if msg.err != nil {
		var ae *APIError
		if errors.As(msg.err, &ae) && strings.HasPrefix(ae.Status, "404") {
			m.day.off = true // an older authority: no daily view
		}
		return nil
	}
	d := msg.d
	m.day.days, m.day.off = &d, false
	for _, day := range d.Days {
		if day.Recap != nil {
			m.day.recaps[day.Date] = *day.Recap
		}
	}
	m.fixDaySel()
	return tea.Batch(m.wantDay(), m.syncDock())
}

// takeDay takes a day with its recap: from GET /api/days/{date} or a "day" event.
func (m *Model) takeDay(d authapi.Day) {
	if d.Recap != nil {
		m.day.recaps[d.Date] = *d.Recap
	}
	if ds := m.day.days; ds != nil {
		for i := range ds.Days {
			if ds.Days[i].Date == d.Date {
				ds.Days[i] = d
			}
		}
	}
	m.fixDaySel()
}

// wantDay asks for the selected earlier day's detail (and so its recap) when it has none yet, or
// every few seconds while its recap is being written.
func (m *Model) wantDay() tea.Cmd {
	r := m.daySel()
	if r == nil || r.kind != rowDay {
		return nil
	}
	date := r.day.Date
	if rc, ok := m.day.recaps[date]; ok && rc.Status != authapi.RecapPending {
		return nil
	}
	if t, ok := m.day.asked[date]; ok && time.Since(t) < 4*time.Second {
		return nil
	}
	m.day.asked[date] = time.Now()
	c := m.c
	return func() tea.Msg {
		d, err := c.Day(date)
		return dayMsg{date, d, err}
	}
}

// applyDayEvent takes the feed's "day" event: a recap is ready.
func (m *Model) applyDayEvent(data []byte) {
	var d authapi.Day
	if json.Unmarshal(data, &d) == nil && d.Date != "" {
		m.takeDay(d)
	}
}

// ---- rows ----

// today is the days' today, or nil.
func (m *Model) today() *authapi.Day {
	ds := m.day.days
	if ds == nil || len(ds.Days) == 0 {
		return nil
	}
	for i := range ds.Days {
		if ds.Days[i].Date == ds.Today {
			return &ds.Days[i]
		}
	}
	return &ds.Days[0]
}

// earlier are the days before today, newest first.
func (m *Model) earlier() []*authapi.Day {
	ds := m.day.days
	if ds == nil {
		return nil
	}
	t := m.today()
	var out []*authapi.Day
	for i := range ds.Days {
		if d := &ds.Days[i]; d != t {
			out = append(out, d)
		}
	}
	return out
}

func (m *Model) dayVisible(t authapi.DayThread) bool {
	return m.archived || (!t.Archived && t.Status != "archived")
}

// dayThreads are d's threads in project pid ("all" for every one) that show. A task's agents
// aren't: they're rows of their task's.
func (m *Model) dayThreads(d *authapi.Day, pid string, all bool) []authapi.DayThread {
	var out []authapi.DayThread
	agents := m.agentSet()
	for _, t := range d.Threads {
		if (all || t.Project == pid) && m.dayVisible(t) && !agents[t.ID] {
			out = append(out, t)
		}
	}
	return out
}

// dayArchived is how many of d's threads in project pid ("all" for every one) are archived: the
// count a day's and a project's rows show, whether or not a lists them.
func (m *Model) dayArchived(d *authapi.Day, pid string, all bool) int {
	n := 0
	agents := m.agentSet()
	for _, t := range d.Threads {
		if (all || t.Project == pid) && (t.Archived || t.Status == "archived") && !agents[t.ID] {
			n++
		}
	}
	return n
}

// dayManagers are d's managers in project pid (the authority picked them: see authapi.Day.Managers).
func dayManagers(d *authapi.Day, pid string) []authapi.DayManager {
	var out []authapi.DayManager
	for _, mg := range d.Managers {
		if mg.Project == pid {
			out = append(out, mg)
		}
	}
	return out
}

// projectRows are a project's rows on day d, under its project row: its managers, each dead or
// replaced one with its threads under it (they're why it shows), then the project's other
// threads. today says they're today's rows (a task's agents nest under it), else an earlier day's.
func (m *Model) projectRows(d *authapi.Day, p authapi.DayProject, today bool) []dayRow {
	ths := m.dayThreads(d, p.ID, false)
	thRow := func(th authapi.DayThread, under bool) []dayRow {
		if !today {
			return []dayRow{{kind: rowPastThread, key: "pt:" + d.Date + ":" + th.ID, day: d, th: th, proj: p, under: under}}
		}
		out := []dayRow{{kind: rowThread, key: "t:" + th.ID, day: d, th: th, proj: p, under: under}}
		if task := m.threadByID(th.ID); task != nil {
			for i, ag := range task.Agents {
				out = append(out, dayRow{kind: rowAgent, key: "a:" + ag.ID, day: d, th: th, proj: p, ag: ag, last: i == len(task.Agents)-1})
			}
		}
		return out
	}
	var rows []dayRow
	done := map[string]bool{}
	for _, mg := range dayManagers(d, p.ID) {
		rows = append(rows, dayRow{kind: rowManager, key: "m:" + d.Date + ":" + mg.ID, day: d, proj: p, mg: mg})
		if mg.Current {
			continue
		}
		for _, th := range ths {
			if th.Parent == mg.ID && !done[th.ID] {
				done[th.ID] = true
				rows = append(rows, thRow(th, true)...)
			}
		}
	}
	for _, th := range ths {
		if !done[th.ID] {
			rows = append(rows, thRow(th, false)...)
		}
	}
	return rows
}

// dayShows says project p has something to show on day d: a thread that shows, an archived one
// to count, or a manager.
func (m *Model) dayShows(d *authapi.Day, p authapi.DayProject) bool {
	return len(m.dayThreads(d, p.ID, false)) > 0 || m.dayArchived(d, p.ID, false) > 0 || len(dayManagers(d, p.ID)) > 0
}

func (m *Model) dayRows() []dayRow {
	t := m.today()
	if t == nil {
		return nil
	}
	rows := []dayRow{{kind: rowHead, key: "h:today", day: t}, {kind: rowLead, key: "lead", day: t, gap: true},
		{kind: rowHead, key: "h:projects", text: "TODAY'S PROJECTS", gap: true}}
	some := false
	for _, p := range t.Projects {
		if !m.dayShows(t, p) {
			continue
		}
		some = true
		rows = append(rows, dayRow{kind: rowProject, key: "proj:" + p.ID, day: t, proj: p, gap: true})
		rows = append(rows, m.projectRows(t, p, true)...)
	}
	if !some {
		rows = append(rows, dayRow{kind: rowNote, key: "n:today", text: "nothing yet today · n starts a thread", gap: true})
	}
	if es := m.earlier(); len(es) > 0 {
		rows = append(rows, dayRow{kind: rowHead, key: "h:earlier", text: "EARLIER", gap: true})
		for _, d := range es {
			rows = append(rows, dayRow{kind: rowDay, key: "day:" + d.Date, day: d, gap: true})
			if !m.day.open[d.Date] {
				continue
			}
			// As the web app's: the day's threads by project, each project's managers first.
			for _, p := range d.Projects {
				if !m.dayShows(d, p) {
					continue
				}
				rows = append(rows, dayRow{kind: rowPastProject, key: "pp:" + d.Date + ":" + p.ID, day: d, proj: p})
				rows = append(rows, m.projectRows(d, p, false)...)
			}
		}
	}
	return rows
}

// daySel is the selected row, or nil.
func (m *Model) daySel() *dayRow {
	for _, r := range m.dayRows() {
		if r.key == m.day.key && r.selectable() {
			return &r
		}
	}
	return nil
}

// cutAny is strings.CutPrefix with the first of prefixes s has.
func cutAny(s string, prefixes ...string) (string, bool) {
	for _, p := range prefixes {
		if rest, ok := strings.CutPrefix(s, p); ok {
			return rest, true
		}
	}
	return s, false
}

// fixDaySel keeps the selection on a row that's there: a thread or manager of a day folded away selects
// the day; anything else gone selects the lead.
func (m *Model) fixDaySel() {
	if m.day.days == nil || m.daySel() != nil {
		return
	}
	if rest, ok := cutAny(m.day.key, "pt:", "m:"); ok {
		if date, _, ok := strings.Cut(rest, ":"); ok {
			m.day.key = "day:" + date
			if m.daySel() != nil {
				return
			}
		}
	}
	m.day.key = "lead"
}

// dayMove moves the selection d selectable rows.
func (m *Model) dayMove(d int) {
	rows := m.dayRows()
	at := -1
	for i, r := range rows {
		if r.key == m.day.key {
			at = i
		}
	}
	for i := at + d; i >= 0 && i < len(rows); i += d {
		if rows[i].selectable() {
			m.selectDayRow(rows[i].key)
			return
		}
	}
}

func (m *Model) selectDayRow(key string) {
	if key != m.day.key {
		m.day.leadConv, m.day.scroll = false, 0
	}
	m.day.key = key
}

// daySelected is what follows a new selection: the day's recap, the thread's events, the panel.
func (m *Model) daySelected() tea.Cmd {
	return tea.Batch(m.wantDay(), m.wantPreview(), m.syncDock())
}

// dayNode is the selected row as a node, for what the list's other keys do (o, O, n, enter in
// --simple): the lead, a project (its manager) or a thread. An earlier day is none.
func (m *Model) dayNode() *node {
	r := m.daySel()
	if r == nil {
		return nil
	}
	switch r.kind {
	case rowLead:
		if ns := m.leaderNodes(); len(ns) > 0 {
			return &ns[0]
		}
	case rowProject:
		if g := m.group(r.proj.ID); g != nil {
			n := m.projectNode(g)
			return &n
		}
		return &node{kind: colProject, key: r.proj.ID, project: r.proj.ID, name: m.dayProjName(r.proj),
			noMgr: true, scratch: r.proj.ID == "", status: "none"}
	case rowThread, rowPastThread:
		return &node{kind: colThread, key: r.th.ID, name: cmpOr(r.th.Title, r.th.ID), status: r.th.Status, th: m.threadByID(r.th.ID)}
	case rowAgent:
		if task := m.threadByID(r.th.ID); task != nil {
			n := m.agentNode(task, r.ag)
			return &n
		}
	case rowManager: // the manager's own conversation, a dead or replaced one's too
		return &node{kind: colThread, key: r.mg.ID, project: r.mg.Project, name: m.managerName(r), status: r.mg.Status, th: m.threadByID(r.mg.ID)}
	}
	return nil
}

// managerName names a manager row: "manager", or "earlier manager" for a dead or replaced one.
func (m *Model) managerName(r *dayRow) string {
	if r.mg.Current {
		return m.dayProjName(r.proj) + " · manager"
	}
	return m.dayProjName(r.proj) + " · earlier manager"
}

// dayProject is the project the selection is in, if any.
func (m *Model) dayProject() (string, bool) {
	r := m.daySel()
	if r == nil {
		return "", false
	}
	switch r.kind {
	case rowProject:
		return r.proj.ID, true
	case rowThread, rowPastThread, rowAgent:
		return r.th.Project, true
	case rowManager:
		return r.mg.Project, true
	}
	return "", false
}

func (m *Model) dayProjName(p authapi.DayProject) string {
	if p.Name != "" && p.Name != p.ID {
		return p.Name
	}
	return m.projectName(p.ID)
}

// dayProjectName names a project id as the day lists it.
func (m *Model) dayProjectName(d *authapi.Day, id string) string {
	for _, p := range d.Projects {
		if p.ID == id {
			return m.dayProjName(p)
		}
	}
	return m.projectName(id)
}

// shortName is a project's name after its last "/": "inreachxr" for up360inc/inreachxr.
func shortName(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[i+1:]
	}
	return name
}

// pastStatus is a thread's status as an earlier day tells it: a destroyed thread is done.
func pastStatus(s string) string {
	if s == "destroyed" {
		return "done"
	}
	return s
}

// openDayThread says a day's thread is still open: not destroyed or archived.
func openDayThread(t authapi.DayThread) bool {
	return t.Status != "destroyed" && t.Status != "archived" && !t.Archived
}

// age is how long ago ts was: "now", "6m", "5h", "3d".
func age(now time.Time, ts string) string {
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// ---- the filter ----

var viewChoices = []struct{ view, label string }{{authapi.ViewDaily, "Daily"}, {authapi.ViewAll, "All time"}}

// filterLabel is the filter's indicator: "daily ▾" or "all time ▾".
func (m *Model) filterLabel() string {
	if m.dailyView() {
		return "daily"
	}
	return "all time"
}

// openPick is y: the choice between Daily and All time.
func (m *Model) openPick() {
	i := 0
	if !m.dailyView() {
		i = 1
	}
	m.day.pick = &i
}

func (m *Model) pickKey(s string) tea.Cmd {
	p := m.day.pick
	switch s {
	case "up", "k", "down", "j", "tab":
		*p = 1 - *p
	case "d":
		return m.setView(authapi.ViewDaily)
	case "a":
		return m.setView(authapi.ViewAll)
	case "enter", " ":
		return m.setView(viewChoices[*p].view)
	case "esc", "y", "q":
		m.day.pick = nil
	}
	return nil
}

// setView switches the list's filter here at once, and on the authority (PUT /api/prefs), which
// tells the other screens.
func (m *Model) setView(v string) tea.Cmd {
	m.day.pick = nil
	if m.prefs.Normalize().View == v {
		return nil
	}
	p := m.prefs
	p.View = v
	m.applyPrefs(p)
	c := m.c
	cmds := []tea.Cmd{func() tea.Msg {
		p, err := c.SetPrefs(authapi.PrefsUpdate{View: v})
		return viewSetMsg{p, err}
	}}
	if v == authapi.ViewDaily && m.day.days == nil && !m.day.fetching {
		cmds = append(cmds, m.fetchDays())
	}
	return tea.Batch(cmds...)
}

// ---- keys ----

// dailyKey takes the list's keys in the daily view; ok is false for the ones it leaves to the
// all-time list's handling (enter on a thread, o, O, n…).
func (m *Model) dailyKey(s string) (bool, tea.Cmd) {
	r := m.daySel()
	switch s {
	case "up", "k", "down", "j":
		d := 1
		if s == "up" || s == "k" {
			d = -1
		}
		m.dayMove(d)
		return true, m.daySelected()
	case "right", "l":
		if r != nil && r.kind == rowDay && !m.day.open[r.day.Date] {
			m.day.open[r.day.Date] = true
		}
		return true, nil
	case "left", "h":
		switch {
		case r != nil && r.kind == rowDay:
			delete(m.day.open, r.day.Date)
		case r != nil && (r.kind == rowPastThread || (r.kind == rowManager && r.day != m.today())):
			delete(m.day.open, r.day.Date)
			m.selectDayRow("day:" + r.day.Date)
			return true, m.daySelected()
		}
		return true, nil
	case "tab":
		if r != nil && m.docked() {
			switch r.kind {
			case rowLead:
				return true, m.focusPane(paneToday)
			case rowDay:
				return true, m.focusPane(panePast)
			}
		}
		return true, nil
	case "f":
		if r != nil && r.kind == rowLead && m.docked() {
			if l := m.leadThread(); l != nil {
				return true, m.openConv(l.ID, "")
			}
			return true, nil
		}
	case "enter":
		if r == nil {
			return true, nil
		}
		switch r.kind {
		case rowDay:
			if !m.day.open[r.day.Date] {
				m.day.open[r.day.Date] = true
				return true, m.wantDay()
			}
			if m.docked() {
				return true, m.focusPane(panePast)
			}
			delete(m.day.open, r.day.Date)
			return true, nil
		case rowLead:
			if m.opts.Simple || !m.docked() {
				return false, nil // as the all-time list: the lead's conversation, or rux agent lead
			}
			if m.leadThread() != nil { // its conversation, as before
				m.day.leadConv = true
				return true, tea.Batch(m.syncDock(), m.dockTalk())
			}
			return true, m.focusPane(paneToday)
		case rowThread, rowPastThread:
			if m.threadByID(r.th.ID) == nil {
				m.flash = "that thread is no longer on the authority"
				return true, nil
			}
		case rowManager:
			if m.threadByID(r.mg.ID) == nil {
				m.flash = "that manager is no longer on the authority"
				return true, nil
			}
		}
	}
	return false, nil
}

// focusPane gives the Today or previous-day pane the keys, on its composer.
func (m *Model) focusPane(p int) tea.Cmd {
	m.day.pane, m.day.item = p, 0
	m.dockFocus = false
	m.day.in.SetValue("")
	return m.syncPaneFocus()
}

func (m *Model) syncPaneFocus() tea.Cmd {
	items := m.paneItems()
	if m.day.pane != paneList && m.day.item < len(items) && items[m.day.item].kind == itemCompose {
		return m.day.in.Focus()
	}
	m.day.in.Blur()
	return nil
}

// paneItems are what tab walks in the focused pane.
func (m *Model) paneItems() []paneItem {
	r := m.daySel()
	if r == nil {
		return nil
	}
	items := []paneItem{{kind: itemCompose}}
	switch r.kind {
	case rowLead:
		for _, s := range m.suggestions() {
			items = append(items, paneItem{kind: itemSuggest, label: s, text: s})
		}
		if es := m.earlier(); len(es) > 0 {
			items = append(items, paneItem{kind: itemOpenDay, label: "open the day ›", date: es[0].Date},
				paneItem{kind: itemPickUp, label: "↳ pick up where " + es[0].Label + " left off", date: es[0].Date})
		}
		if m.leadThread() != nil {
			items = append(items, paneItem{kind: itemOpenConv, label: "open today's conversation ›"})
		}
	case rowDay:
		items = append(items, paneItem{kind: itemBring, label: "↳ bring this into today", date: r.day.Date},
			paneItem{kind: itemBack, label: "back to today ›"})
	}
	return items
}

// suggestions are the Today pane's starting points.
func (m *Model) suggestions() []string {
	out := []string{"what's running right now?", "clean up destroyed threads", "summarize today's work"}
	if p := m.activeProject(); p != "" {
		out = append(out, "start a thread in "+p)
	}
	return out
}

// activeProject is the project with the most recent activity, by name.
func (m *Model) activeProject() string {
	if t := m.today(); t != nil {
		for _, th := range t.Threads {
			if th.Project != "" {
				return m.dayProjectName(t, th.Project)
			}
		}
	}
	best, last := "", ""
	for _, th := range m.allThreads() {
		if th.Project != "" && th.Kind == "" && th.Updated > last {
			best, last = th.Project, th.Updated
		}
	}
	if best == "" {
		return ""
	}
	return m.projectName(best)
}

// paneKey takes the keys while the Today or previous-day pane has them.
func (m *Model) paneKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	items := m.paneItems()
	if len(items) == 0 {
		m.day.pane = paneList
		return m, nil
	}
	m.day.item = min(m.day.item, len(items)-1)
	it := items[m.day.item]
	switch s := k.String(); s {
	case "esc":
		m.day.pane = paneList
		m.day.in.Blur()
		return m, nil
	case "tab", "down", "shift+tab", "up":
		d := 1
		if s == "shift+tab" || s == "up" {
			d = len(items) - 1
		}
		m.day.item = (m.day.item + d) % len(items)
		return m, m.syncPaneFocus()
	case "pgdown":
		m.day.scroll += 5
		return m, nil
	case "pgup":
		m.day.scroll = max(m.day.scroll-5, 0)
		return m, nil
	case "enter":
		return m, m.paneDo(it)
	}
	if it.kind == itemCompose {
		var cmd tea.Cmd
		m.day.in, cmd = m.day.in.Update(k)
		return m, cmd
	}
	return m, nil
}

// paneDo does what enter on a pane's item asks.
func (m *Model) paneDo(it paneItem) tea.Cmd {
	r := m.daySel()
	if r == nil {
		return nil
	}
	switch it.kind {
	case itemCompose:
		text := trim(m.day.in.Value())
		if text == "" {
			m.flash = "type something first"
			return nil
		}
		m.day.in.SetValue("")
		if r.kind == rowDay {
			d, rc, names := *r.day, m.recapOf(r.day.Date), m.projNamer(r.day)
			return m.sendLead(text, func(c *Client) string { return askPrompt(text, d, fillRecap(c, d, rc), names) })
		}
		return m.sendLead(text, nil)
	case itemSuggest:
		return m.sendLead(it.text, nil)
	case itemOpenDay:
		m.day.pane = paneList
		m.day.in.Blur()
		m.selectDayRow("day:" + it.date)
		return m.daySelected()
	case itemPickUp, itemBring:
		d := m.dayByDate(it.date)
		if d == nil {
			return nil
		}
		day, rc, names := *d, m.recapOf(d.Date), m.projNamer(d)
		head := "Pick up where " + d.Label + " (" + d.Short + ") left off."
		if it.kind == itemBring {
			head = "Bring " + d.Label + " (" + d.Short + ") into today: here's what happened that day and what's still open. Pick up what needs picking up, and tell me what you're doing about each."
		}
		return m.sendLead(strings.TrimPrefix(it.label, "↳ "), func(c *Client) string {
			return carryPrompt(head, day, fillRecap(c, day, rc), names)
		})
	case itemOpenConv:
		m.day.pane = paneList
		m.day.in.Blur()
		m.day.leadConv = true
		return tea.Batch(m.syncDock(), m.dockTalk())
	case itemBack:
		m.day.pane = paneList
		m.day.in.Blur()
		m.selectDayRow("lead")
		return m.daySelected()
	}
	return nil
}

func (m *Model) dayByDate(date string) *authapi.Day {
	if ds := m.day.days; ds != nil {
		for i := range ds.Days {
			if ds.Days[i].Date == date {
				return &ds.Days[i]
			}
		}
	}
	return nil
}

func (m *Model) recapOf(date string) *authapi.Recap {
	if rc, ok := m.day.recaps[date]; ok {
		return &rc
	}
	return nil
}

// fillRecap is the day's recap: the one we have when it's ready, else asked for now (in the
// command's goroutine).
func fillRecap(c *Client, d authapi.Day, rc *authapi.Recap) *authapi.Recap {
	if rc != nil && rc.Status == authapi.RecapReady {
		return rc
	}
	if got, err := c.Day(d.Date); err == nil && got.Recap != nil {
		return got.Recap
	}
	return rc
}

// projNamer names a day's projects, captured for a command's goroutine.
func (m *Model) projNamer(d *authapi.Day) func(string) string {
	names := map[string]string{}
	for _, p := range d.Projects {
		names[p.ID] = m.dayProjName(p)
	}
	return func(id string) string { return cmpOr(names[id], cmpOr(id, scratchName)) }
}

// sendLead sends text to today's lead (POST /api/lead, which starts it with the day's first
// message) and shows its conversation. build, when given, makes the message sent in the
// command's goroutine (it may fetch a recap); text is what shows meanwhile.
func (m *Model) sendLead(text string, build func(c *Client) string) tea.Cmd {
	m.day.pane = paneList
	m.day.in.Blur()
	m.selectDayRow("lead")
	m.day.leadConv = true
	var cmd tea.Cmd
	if l := m.leadThread(); l != nil {
		m.mgr = nil
		cmd = m.syncDock()
	} else {
		m.mgr = &mgrConv{name: "lead", lead: true, text: text, starting: true}
		m.convID, m.convSub = "", ""
		m.layoutConversation()
		m.repaint()
	}
	c := m.c
	return tea.Batch(cmd, func() tea.Msg {
		msg := text
		if build != nil {
			msg = build(c)
		}
		id, err := c.StartLead(msg)
		return leadSentMsg{id, err}
	})
}

func (m *Model) onLeadSent(msg leadSentMsg) tea.Cmd {
	if msg.err != nil {
		if g := m.mgr; g != nil && g.lead {
			g.starting, g.err = false, "the lead did not start: "+errMessage(msg.err)
			m.repaint()
		}
		m.flash = "lead: " + errMessage(msg.err)
		return nil
	}
	m.day.leadID, m.day.stale = msg.id, true
	cmd := m.adoptLead()
	if m.mgr == nil && m.day.leadConv && m.docked() && m.dailyOn() { // the lead's conversation has the keys
		cmd = tea.Batch(cmd, m.dockTalk())
	}
	return tea.Batch(cmd, m.fetchPack())
}

// adoptLead switches a lead conversation that was starting to its thread, once the pack has it.
func (m *Model) adoptLead() tea.Cmd {
	g := m.mgr
	if g == nil || !g.lead || m.day.leadID == "" || m.threadByID(m.day.leadID) == nil {
		return nil
	}
	m.mgr = nil
	m.convID, m.convSub = m.day.leadID, ""
	m.refreshConversation()
	cmd := m.fetchEvents(m.convID, "")
	if m.docked() && m.dailyOn() {
		cmd = tea.Batch(cmd, m.dockTalk())
	}
	return cmd
}

// carryPrompt is what bringing a day into today sends the lead: its recap and what's still open.
func carryPrompt(head string, d authapi.Day, rc *authapi.Recap, proj func(string) string) string {
	var b strings.Builder
	b.WriteString(head)
	writeRecap(&b, d, rc)
	var open []authapi.DayThread
	for _, t := range d.Threads {
		if openDayThread(t) {
			open = append(open, t)
		}
	}
	if len(open) == 0 {
		b.WriteString("\n\nNothing was left open that day.")
		return b.String()
	}
	b.WriteString("\n\nStill open from that day:")
	for _, t := range open {
		fmt.Fprintf(&b, "\n- %q · %s · %s · thread %s", t.Title, proj(t.Project), t.Status, t.ID)
	}
	return b.String()
}

// askPrompt is a question about an earlier day, with the day for context.
func askPrompt(q string, d authapi.Day, rc *authapi.Recap, proj func(string) string) string {
	var b strings.Builder
	b.WriteString(q)
	fmt.Fprintf(&b, "\n\n(This is about %s, %s: an earlier day, so its sessions are read-only.)", d.Label, d.Short)
	writeRecap(&b, d, rc)
	if len(d.Threads) > 0 {
		b.WriteString("\n\nThat day's threads:")
		for _, t := range d.Threads {
			fmt.Fprintf(&b, "\n- %q · %s · %s · thread %s", t.Title, proj(t.Project), pastStatus(t.Status), t.ID)
		}
	}
	return b.String()
}

func writeRecap(b *strings.Builder, d authapi.Day, rc *authapi.Recap) {
	if rc != nil && rc.Status == authapi.RecapReady && trim(rc.Text) != "" {
		fmt.Fprintf(b, "\n\nThe recap of %s (%s):\n%s", d.Label, d.Short, trim(rc.Text))
		return
	}
	fmt.Fprintf(b, "\n\nThere's no recap of %s (%s) yet.", d.Label, d.Short)
}
