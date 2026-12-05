package authtui

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// dailyNow is the daily fixture's clock: Saturday, November 28, 4pm.
var dailyNow = time.Date(2026, 11, 28, 16, 0, 0, 0, time.UTC)

func at(d time.Duration) string { return dailyNow.Add(-d).Format(time.RFC3339) }

const (
	pSite    = "chrisdmacrae/chrisdmacrae.com"
	pRux     = "rex-agents/r-x"
	pInreach = "up360inc/inreachxr"
)

// dailyFixture is about four days across three projects: today (two projects, five threads), and
// yesterday, thursday and last thursday.
func dailyFixture() (authapi.Pack, authapi.Days) {
	type th struct {
		id, proj, title, status, guest string
		ago                            time.Duration
	}
	today := []th{
		{"t-tree", pRux, "Tree rendering setting (focused|all)", "running", "rv-host-d54b1a3a8e7a", 10 * time.Second},
		{"t-rebase", pRux, "Rebase PR #2 (ux) onto main", "destroyed", "rv-host-8a2b7dafb240", 6 * time.Minute},
		{"t-archive", pRux, "Archive threads on remove_thread", "destroyed", "rv-host-215429396164", time.Hour},
		{"t-green", pSite, "Green accent color", "destroyed", "rv-host-8e8e8ef37191", 5 * time.Hour},
		{"t-red", pSite, "Red accent color", "destroyed", "rv-host-96213472d45e", 5 * time.Hour},
	}
	yesterday := []th{
		{"t-iphone", pInreach, "Capture iPhone signing", "destroyed", "", 26 * time.Hour},
		{"t-proxy", pInreach, "Dev proxy 502", "idle", "rv-host-0b1c2d3e4f50", 27 * time.Hour},
		{"t-csrf", pInreach, "CSRF origin mismatch", "destroyed", "", 28 * time.Hour},
	}
	thursday := []th{
		{"t-push", pInreach, "Push notifications on Android", "destroyed", "", 50 * time.Hour},
		{"t-sso", pInreach, "SSO callback loop", "destroyed", "", 52 * time.Hour},
		{"t-cask", pRux, "Fix Homebrew cask", "destroyed", "", 53 * time.Hour},
	}
	lastThu := []th{
		{"t-og", pSite, "Open Graph images", "destroyed", "", 9 * 24 * time.Hour},
		{"t-rss", pSite, "RSS feed for notes", "archived", "", 9*24*time.Hour + time.Hour},
	}
	var threads []authapi.ThreadSummary
	dayThreads := func(ts []th, new bool) []authapi.DayThread {
		var out []authapi.DayThread
		for _, t := range ts {
			threads = append(threads, authapi.ThreadSummary{ID: t.id, Project: t.proj, Title: t.title, Status: t.status, Authority: "mac",
				Guest: t.guest, Updated: at(t.ago), Archived: t.status == "archived"})
			out = append(out, authapi.DayThread{ID: t.id, Title: t.title, Project: t.proj, Status: t.status, Guest: t.guest,
				Last: at(t.ago), Created: at(t.ago + time.Hour), New: new, Archived: t.status == "archived"})
		}
		return out
	}
	mgr := func(id, proj, st string) authapi.ThreadSummary {
		return authapi.ThreadSummary{ID: id, Project: proj, Title: proj + " · manager", Status: st, Authority: "mac", Kind: "manager", Updated: at(time.Hour)}
	}
	threads = append(threads, mgr("m-site", pSite, "destroyed"), mgr("m-rux", pRux, "idle"),
		authapi.ThreadSummary{ID: "lead-27", Title: "lead", Status: "idle", Authority: "mac", Kind: authapi.LeadPastKind, Updated: at(26 * time.Hour)})
	proj := func(id string, n int, mgr string) authapi.DayProject {
		return authapi.DayProject{ID: id, Name: id, Threads: n, Manager: mgr}
	}
	days := authapi.Days{TZ: "Europe/London", Today: "2026-11-28", Days: []authapi.Day{
		{Date: "2026-11-28", Label: "today", Short: "sat, nov 28", Long: "saturday, november 28", Threads: dayThreads(today, true),
			Projects: []authapi.DayProject{proj(pSite, 2, "destroyed"), proj(pRux, 3, "idle")}},
		{Date: "2026-11-27", Label: "yesterday", Short: "fri, nov 27", Long: "friday, november 27", Threads: dayThreads(yesterday, true),
			Projects: []authapi.DayProject{proj(pInreach, 3, "")}, Lead: &authapi.DayLead{ID: "lead-27", Status: "idle", ReadOnly: true}},
		{Date: "2026-11-26", Label: "thursday", Short: "thu, nov 26", Long: "thursday, november 26", Threads: dayThreads(thursday, true),
			Projects: []authapi.DayProject{proj(pRux, 1, "idle"), proj(pInreach, 2, "")}},
		{Date: "2026-11-19", Label: "last thursday", Short: "thu, nov 19", Long: "thursday, november 19", Threads: dayThreads(lastThu, true),
			Projects: []authapi.DayProject{proj(pSite, 2, "destroyed")}},
	}}
	pack := authapi.Pack{Leader: "mac", Term: 1, VaultHost: "mac", VaultOK: true, Authorities: []authapi.AuthorityInfo{
		{Name: "mac", URL: "http://mac:7700", Status: "up", Local: true, Started: at(48 * time.Hour), Threads: threads}}}
	return pack, days
}

const yesterdayRecap = "Shipped the **CSRF fix** and iPhone signing capture.\n\n- Still open: the dev proxy 502\n- Next: retry the proxy with the new certs"

// bootDaily is boot on the daily fixture, as the list on a wide terminal, with its days loaded.
func bootDaily(t *testing.T, w, h int) (*Model, *fake) {
	t.Helper()
	f := newFake(t)
	pack, days := dailyFixture()
	f.pack, f.days = pack, &days
	f.recaps = map[string]authapi.Recap{"2026-11-27": {Status: authapi.RecapReady, Text: yesterdayRecap, Source: "model"}}
	m := boot(t, f, w, h)
	m.opts.Now = func() time.Time { return dailyNow }
	m.persona = authapi.Persona{Name: "jarvis", Setup: true}
	m.packList = true
	runCmd(m, m.fetchDays())
	if !m.dailyOn() {
		t.Fatal("the daily view isn't on")
	}
	return m, f
}

// left is the list column of a docked view.
func leftCol(m *Model) string {
	var out []string
	for _, l := range strings.Split(plain(m.View()), "\n") {
		r := []rune(l)
		out = append(out, string(r[:min(len(r), m.dockListW())]))
	}
	return strings.Join(out, "\n")
}

func selectRow(t *testing.T, m *Model, key string) {
	t.Helper()
	for range 40 {
		if m.day.key == key {
			return
		}
		press(m, "down")
	}
	t.Fatalf("no row %q", key)
}

func TestDailyList(t *testing.T) {
	m, _ := bootDaily(t, 160, 50)
	l := leftCol(m)
	for _, want := range []string{"TODAY sat, nov 28", "daily ▾", "jarvis  today's lead", "fresh session · 1/", "threads working",
		"TODAY'S PROJECTS", pSite, "manager destroyed · 2 threads", pRux, "manager idle · 3 threads",
		"│ ● Green accent color", "│   destroyed · rv-host-8e8e8ef37191 · 5h", "│   running · rv-host-d54b1a3a8e7a · now",
		"EARLIER ─", "yesterday fri, nov 27", "3 threads · inreachxr", "thursday thu, nov 26", "3 threads · r-x, inreachxr",
		"last thursday thu, nov 19", "1 thread · 1 archived · chrisdmacrae.com"} {
		if !strings.Contains(l, want) {
			t.Errorf("the list lacks %q", want)
		}
	}
	// Nesting: projects in order, each thread under its own project.
	order := []string{"TODAY'S PROJECTS", pSite, "Green accent color", "Red accent color", pRux, "Tree rendering setting", "EARLIER", "yesterday"}
	at := 0
	for _, s := range order {
		i := strings.Index(l[at:], s)
		if i < 0 {
			t.Fatalf("%q isn't after the one before it:\n%s", s, l)
		}
		at += i
	}
	if strings.Contains(l, "Capture iPhone signing") || strings.Contains(l, "Open Graph") {
		t.Fatalf("an earlier day is open before it's expanded:\n%s", l)
	}
	if strings.Contains(l, "RSS feed") {
		t.Fatal("an archived thread shows")
	}

	// Expand yesterday: its threads by project, as the web app has them, each with its status (destroyed reads done).
	selectRow(t, m, "day:2026-11-27")
	if strings.Contains(leftCol(m), "▾") && strings.Contains(leftCol(m), "Capture iPhone") {
		t.Fatal("selecting a day shouldn't expand it")
	}
	press(m, "enter")
	l = leftCol(m)
	for _, want := range []string{"▭ up360inc/inreachxr 3 threads", "│ ● Capture iPhone signing", "│   done", "│   idle", "CSRF origin mismatch"} {
		if !strings.Contains(l, want) {
			t.Errorf("expanded: lacks %q:\n%s", want, l)
		}
	}
	if strings.Contains(l, "Push notifications") {
		t.Fatal("thursday opened too")
	}
	press(m, "down")
	if m.day.key != "pt:2026-11-27:t-iphone" {
		t.Fatalf("down from the day: %q", m.day.key)
	}
	press(m, "left") // folds the day, back on it
	if m.day.key != "day:2026-11-27" || m.day.open["2026-11-27"] {
		t.Fatalf("left: %q open %v", m.day.key, m.day.open)
	}
	press(m, "right")
	if !m.day.open["2026-11-27"] {
		t.Fatal("right didn't expand the day")
	}
}

func TestDailyTodayPane(t *testing.T) {
	m, f := bootDaily(t, 160, 50)
	v := plain(m.View())
	for _, want := range []string{"SATURDAY, NOVEMBER 28", "› what's on today?", "Every day starts a fresh session with jarvis, your lead agent.",
		"stay in the sidebar.", "● fresh session", "5 threads today", "● 1 working now", "talk to your lead agent…",
		"what's running right now?", "clean up destroyed threads", "summarize today's work", "start a thread in rex-agents/r-x",
		"YESTERDAY fri, nov 27 · 3 threads · inreachxr", "open the day ›", "Dev proxy 502", "↳ pick up where yesterday left off",
		"TODAY SO FAR", "Tree rendering setting", "running · now"} {
		if !strings.Contains(v, want) {
			t.Errorf("the Today pane lacks %q", want)
		}
	}
	if t.Failed() {
		t.Fatal(v)
	}
	// The mascot heads the pane when there's room for everything.
	if strings.Contains(v, "T-REX") {
		t.Fatal("the mascot shouldn't crowd out the pane at 50 rows")
	}
	tall, _ := bootDaily(t, 160, 72)
	if v := plain(tall.View()); !strings.Contains(v, "<<<< T-REX") || !strings.Contains(v, "TODAY SO FAR") {
		t.Fatalf("no mascot at 72 rows:\n%s", v)
	}

	// tab gives the pane the keys, on the composer; enter sends to today's lead.
	press(m, "tab")
	if m.day.pane != paneToday || !m.day.in.Focused() {
		t.Fatalf("tab: pane %d", m.day.pane)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("hello")})
	press(m, "enter")
	if len(f.leads) != 1 || f.leads[0] != "hello" {
		t.Fatalf("POST /api/lead: %q", f.leads)
	}
	if !m.day.leadConv || m.mgr == nil || !m.mgr.lead {
		t.Fatalf("after sending: conv %v mgr %+v", m.day.leadConv, m.mgr)
	}
	if v := plain(m.View()); !strings.Contains(v, "hello") {
		t.Fatalf("the lead's conversation doesn't show the message:\n%s", v)
	}

	// A suggestion is sent as is.
	m.day.leadConv, m.mgr = false, nil
	press(m, "tab", "down", "down", "enter")
	if f.leads[len(f.leads)-1] != "clean up destroyed threads" {
		t.Fatalf("suggestion: %q", f.leads)
	}

	// Pick up where yesterday left off: yesterday's recap and what's still open.
	m.day.leadConv, m.mgr = false, nil
	press(m, "tab")
	for range 10 {
		if it := m.paneItems()[m.day.item]; it.kind == itemPickUp {
			break
		}
		press(m, "tab")
	}
	press(m, "enter")
	got := f.leads[len(f.leads)-1]
	for _, want := range []string{"Pick up where yesterday (fri, nov 27) left off.", "Shipped the **CSRF fix**", "Still open from that day:", `"Dev proxy 502" · up360inc/inreachxr · idle · thread t-proxy`} {
		if !strings.Contains(got, want) {
			t.Errorf("pick up lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Capture iPhone") {
		t.Errorf("pick up carries a destroyed thread:\n%s", got)
	}
}

func TestDailyPastPane(t *testing.T) {
	m, f := bootDaily(t, 160, 50)
	selectRow(t, m, "day:2026-11-27")
	if len(f.dayAsks) == 0 || f.dayAsks[len(f.dayAsks)-1] != "2026-11-27" {
		t.Fatalf("selecting the day didn't ask for it: %v", f.dayAsks)
	}
	v := plain(m.View())
	for _, want := range []string{"yesterday · fri, nov 27", "past day · read only", "back to today ›", "FRIDAY, NOVEMBER 27",
		"› what you did yesterday", "THREADS", "PROJECTS", "LEAD SESSION", "saved", "› JARVIS'S RECAP", "Shipped the CSRF fix",
		"Still open: the dev proxy 502", "▭ up360inc/inreachxr 3 threads", "Capture iPhone signing", "done", "↳ bring this into today",
		"ask jarvis about yesterday…"} {
		if !strings.Contains(v, want) {
			t.Errorf("the past pane lacks %q", want)
		}
	}
	if t.Failed() {
		t.Fatal(v)
	}

	// Bring it into today: the lead gets the recap and the open items, and shows.
	press(m, "tab", "tab", "enter")
	got := f.leads[len(f.leads)-1]
	if !strings.Contains(got, "Bring yesterday (fri, nov 27) into today") || !strings.Contains(got, "Shipped the **CSRF fix**") || !strings.Contains(got, "Dev proxy 502") {
		t.Fatalf("bring: %s", got)
	}
	if m.day.key != "lead" || !m.day.leadConv {
		t.Fatalf("after bringing: on %q conv %v", m.day.key, m.day.leadConv)
	}

	// Ask about the day: the question, with the day's recap and threads.
	selectRow(t, m, "day:2026-11-27")
	press(m, "tab")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("why the 502?")})
	press(m, "enter")
	got = f.leads[len(f.leads)-1]
	for _, want := range []string{"why the 502?", "yesterday, fri, nov 27", "Shipped the **CSRF fix**", `"Capture iPhone signing" · up360inc/inreachxr · done`} {
		if !strings.Contains(got, want) {
			t.Errorf("ask lacks %q:\n%s", want, got)
		}
	}

	// A day whose recap is still being written; then the "day" event brings it.
	selectRow(t, m, "day:2026-11-26")
	if v := plain(m.View()); !strings.Contains(v, "writing the recap…") || !strings.Contains(v, "what you did on thursday") || !strings.Contains(v, "none") {
		t.Fatalf("pending:\n%s", v)
	}
	d := f.days.Days[2]
	d.Recap = &authapi.Recap{Status: authapi.RecapReady, Text: "Android push works.", Source: "summary"}
	b, _ := json.Marshal(authapi.PackEvent{Type: authapi.EventDay, Data: d})
	m.Update(feedMsg{SSE{Name: "day", Data: string(b)}})
	if v := plain(m.View()); !strings.Contains(v, "Android push works.") || !strings.Contains(v, "put together from the threads' statuses") {
		t.Fatalf("day event:\n%s", v)
	}
}

func TestDailyThreadCard(t *testing.T) {
	m, _ := bootDaily(t, 160, 50)
	selectRow(t, m, "t:t-green")
	if m.convID != "t-green" {
		t.Fatalf("the panel is on %q", m.convID)
	}
	v := plain(m.View())
	for _, want := range []string{"● Green accent color", "chrisdmacrae/chrisdmacrae.com · destroyed · rv-host-8e8e8ef37191 · last active 5h ago", "Message this thread"} {
		if !strings.Contains(v, want) {
			t.Errorf("the thread pane lacks %q:\n%s", want, v)
		}
	}
	m.events["t-green"] = append(m.events["t-green"], StoredEvent{ID: 99, Ev: json.RawMessage(`{"type":"rux_checkout","branch":"green-accent-color","dir":"/w"}`)})
	if v := plain(m.View()); !strings.Contains(v, "⎇ green-accent-color") {
		t.Fatalf("no branch:\n%s", v)
	}
	press(m, "enter")
	if !m.dockFocus {
		t.Fatal("enter didn't talk to the thread")
	}
}

// The first message starts today's lead: its conversation shows the message while it starts,
// and switches to the lead's thread once the pack has it. From then on, enter on the lead opens
// that conversation, as it did before the daily view.
func TestDailyLeadConversation(t *testing.T) {
	m, f := bootDaily(t, 160, 50)
	press(m, "enter") // no lead yet: the Today pane's composer
	if m.day.pane != paneToday {
		t.Fatalf("enter on a fresh lead: pane %d", m.day.pane)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("morning")})
	press(m, "enter")
	if m.mgr == nil || !m.mgr.starting || m.day.leadID != "lead-today" {
		t.Fatalf("starting: mgr %+v id %q", m.mgr, m.day.leadID)
	}
	f.mu.Lock()
	f.pack.Authorities[0].Threads = append(f.pack.Authorities[0].Threads,
		authapi.ThreadSummary{ID: "lead-today", Title: "lead", Status: "running", Authority: "mac", Kind: "lead", Updated: at(0)})
	f.mu.Unlock()
	p, _ := m.c.Pack()
	_, cmd := m.Update(packMsg{p})
	runCmd(m, cmd)
	if m.mgr != nil || m.convID != "lead-today" || !m.dockFocus {
		t.Fatalf("adopted: mgr %+v conv %q focus %v", m.mgr, m.convID, m.dockFocus)
	}
	press(m, "tab", "down", "up") // back to the list, off the lead and on again: the Today pane
	if m.day.leadConv || !strings.Contains(plain(m.View()), "open today's conversation ›") || !strings.Contains(plain(m.View()), "● running") {
		t.Fatalf("back on the lead:\n%s", plain(m.View()))
	}
	press(m, "enter")
	if !m.day.leadConv || m.convID != "lead-today" || !m.dockFocus {
		t.Fatalf("enter on the lead: conv %v %q focus %v", m.day.leadConv, m.convID, m.dockFocus)
	}
	if v := plain(m.View()); !strings.Contains(v, "Talk to jarvis") {
		t.Fatalf("the lead's conversation:\n%s", v)
	}
}

// y opens the filter's choice; picking All time saves it (PUT /api/prefs) and shows the
// all-time list; Daily brings the daily view back.
func TestDailyFilterToggle(t *testing.T) {
	m, f := bootDaily(t, 160, 50)
	press(m, "y")
	if m.day.pick == nil {
		t.Fatal("y didn't open the choice")
	}
	l := leftCol(m)
	if !strings.Contains(l, "● Daily") || !strings.Contains(l, "○ All time") {
		t.Fatalf("the choice:\n%s", l)
	}
	press(m, "down", "enter")
	if m.day.pick != nil || m.dailyOn() || f.prefs.View != authapi.ViewAll {
		t.Fatalf("all time: here %q authority %q", m.prefs.View, f.prefs.View)
	}
	l = leftCol(m)
	if !strings.Contains(l, "all time ▾") || strings.Contains(l, "TODAY'S PROJECTS") || !strings.Contains(l, "Open Graph images") {
		t.Fatalf("the all-time list:\n%s", l)
	}
	press(m, "y", "up", "enter")
	if !m.dailyOn() || f.prefs.View != authapi.ViewDaily {
		t.Fatalf("daily again: here %q authority %q", m.prefs.View, f.prefs.View)
	}
	// z keeps the view.
	press(m, "z")
	if !m.dailyOn() || m.prefs.View != authapi.ViewDaily {
		t.Fatal("z reset the view")
	}
}

// A change made elsewhere arrives as a "prefs" event.
func TestDailyPrefsEvent(t *testing.T) {
	m, _ := bootDaily(t, 160, 50)
	send := func(p authapi.Prefs) {
		b, _ := json.Marshal(authapi.PackEvent{Type: authapi.EventPrefs, Data: p})
		m.Update(feedMsg{SSE{Name: "prefs", Data: string(b)}})
	}
	send(authapi.Prefs{Tree: authapi.TreeAll, View: authapi.ViewAll})
	if m.dailyOn() || !strings.Contains(leftCol(m), "all time ▾") {
		t.Fatal("the prefs event didn't switch to all time")
	}
	send(authapi.Prefs{Tree: authapi.TreeAll, View: authapi.ViewDaily})
	if !m.dailyOn() || !strings.Contains(leftCol(m), "TODAY'S PROJECTS") {
		t.Fatal("the prefs event didn't switch back to daily")
	}
}

// An authority without the days API keeps the all-time list.
func TestDailyOlderAuthority(t *testing.T) {
	f := newFake(t)
	m := boot(t, f, 160, 50)
	m.packList = true
	runCmd(m, m.fetchDays())
	if m.dailyOn() || !m.day.off {
		t.Fatal("no days API should mean the all-time list")
	}
}

// rux --simple draws the daily list too, full width, and enter opens the agent outside.
func TestDailySimple(t *testing.T) {
	m, _ := bootDaily(t, 160, 50)
	m.opts.Simple = true
	v := plain(m.View())
	if m.docked() || !strings.Contains(v, "TODAY'S PROJECTS") || !strings.Contains(v, "today's lead") {
		t.Fatalf("simple:\n%s", v)
	}
	if ref := m.simpleRef(m.current()); ref != "lead" {
		t.Fatalf("simple ref on the lead: %q", ref)
	}
	selectRow(t, m, "t:t-tree")
	if ref := m.simpleRef(m.current()); ref != "t-tree" {
		t.Fatalf("simple ref on a thread: %q", ref)
	}
}

// The plain-text dumps of the daily view at 160x50, for looking at:
// DAILY_DUMP=docs/design/daily-view/tui-dump.txt go test ./internal/rux/authtui -run TestDailyDump
func TestDailyDump(t *testing.T) {
	p := os.Getenv("DAILY_DUMP")
	if p == "" {
		t.Skip("DAILY_DUMP names the file")
	}
	var b strings.Builder
	shot := func(title string, m *Model) {
		b.WriteString("==== " + title + " ====\n")
		for _, l := range strings.Split(plain(m.View()), "\n") {
			b.WriteString(strings.TrimRight(l, " ") + "\n")
		}
		b.WriteString("\n")
	}
	m, _ := bootDaily(t, 160, 50)
	shot("1. daily list, the lead selected: the Today pane", m)
	selectRow(t, m, "day:2026-11-27")
	press(m, "enter")
	shot("2. yesterday expanded: the previous-day pane", m)
	m, _ = bootDaily(t, 160, 50)
	selectRow(t, m, "t:t-green")
	m.events["t-green"] = append(m.events["t-green"], StoredEvent{ID: 99, Ev: json.RawMessage(`{"type":"rux_checkout","branch":"green-accent-color","dir":"/w"}`)})
	shot("3. a thread selected: its status card over the conversation", m)
	m, _ = bootDaily(t, 160, 50)
	press(m, "y")
	shot("4. y: the filter's choice", m)
	m = bootWith(t, dailyArchivedFixture)
	selectRow(t, m, "day:2026-11-26")
	press(m, "enter")
	shot("5. today's archived thread under Earlier today; thursday expanded, archived threads dimmed", m)
	m = bootWith(t, dailyManagersFixture)
	selectRow(t, m, "day:2026-11-27")
	press(m, "enter")
	shot("6. one manager per project: a replaced manager's live worker is the project's thread; yesterday expanded", m)
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// dailyArchivedFixture is the daily fixture with archived threads on every day, and a project
// (chrisdmacrae.com on thursday) whose only thread that day is archived.
func dailyArchivedFixture() (authapi.Pack, authapi.Days) {
	pack, days := dailyFixture()
	add := func(day int, id, proj string, ago time.Duration) {
		d := &days.Days[day]
		d.Threads = append(d.Threads, authapi.DayThread{ID: id, Title: "archived " + id, Project: proj, Status: "archived", Archived: true, Last: at(ago)})
		found := false
		for i := range d.Projects {
			if d.Projects[i].ID == proj {
				d.Projects[i].Threads++
				found = true
			}
		}
		if !found {
			d.Projects = append(d.Projects, authapi.DayProject{ID: proj, Name: proj, Threads: 1})
		}
		pack.Authorities[0].Threads = append(pack.Authorities[0].Threads,
			authapi.ThreadSummary{ID: id, Project: proj, Title: "archived " + id, Status: "archived", Archived: true, Authority: "mac", Updated: at(ago)})
	}
	add(0, "a-today", pRux, 2*time.Hour)        // today: 1
	add(1, "a-y1", pInreach, 26*time.Hour)      // yesterday: 2
	add(1, "a-y2", pInreach, 27*time.Hour)      //
	add(2, "a-thu-site", pSite, 51*time.Hour)   // thursday: 3, one in a project with nothing else
	add(2, "a-thu-rux", pRux, 52*time.Hour)     //
	add(2, "a-thu-inr", pInreach, 53*time.Hour) //
	return pack, days                           // last thursday: its own 1 (t-rss)
}

func bootWith(t *testing.T, fixture func() (authapi.Pack, authapi.Days)) *Model {
	pack, days := fixture()
	t.Helper()
	f := newFake(t)
	f.pack, f.days = pack, &days
	m := boot(t, f, 160, 90)
	m.opts.Now = func() time.Time { return dailyNow }
	m.persona = authapi.Persona{Name: "jarvis", Setup: true}
	m.packList = true
	runCmd(m, m.fetchDays())
	if !m.dailyOn() {
		t.Fatal("the daily view isn't on")
	}
	return m
}

// No archived toggle: today lists only its live threads, and today's archived ones are under
// Earlier today, by project, first in EARLIER. An earlier day counts its archived threads and,
// expanded, lists them under their projects after its live ones.
func TestDailyArchivedCounts(t *testing.T) {
	m := bootWith(t, dailyArchivedFixture)
	today := m.today().Date
	l := leftCol(m)
	for _, want := range []string{
		"manager idle · 3 threads",                              // today's r-x: its archived one is in Earlier today
		"manager destroyed · 2 threads",                         // today's chrisdmacrae.com
		"Earlier today 1 archived thread",                       // Earlier today
		"▭ rex-agents/r-x 1 archived",                           // its project
		"archived a-today",                                      // and the thread itself
		"3 threads · 2 archived · inreachxr",                    // yesterday
		"3 threads · 3 archived · r-x, inreachxr, chrisdmacrae", // thursday
		"1 thread · 1 archived · chrisdmacrae.com",              // last thursday
	} {
		if !strings.Contains(l, want) {
			t.Errorf("the list lacks %q", want)
		}
	}
	if strings.Contains(l, "3 threads · 1 archived") {
		t.Error("today's project counts its archived thread")
	}
	// Earlier today is first in EARLIER, before yesterday; a-today isn't among today's projects.
	e, et, y := strings.Index(l, "EARLIER"), strings.Index(l, "Earlier today"), strings.Index(l, "yesterday")
	if e < 0 || et < e || y < et || strings.Index(l, "archived a-today") < et {
		t.Errorf("Earlier today isn't first in EARLIER:\n%s", l)
	}
	if strings.Contains(l, "archived a-y") || strings.Contains(l, "archived a-thu") {
		t.Fatalf("a folded day lists its threads:\n%s", l)
	}
	if t.Failed() {
		t.Fatal(l)
	}
	if v := plain(m.View()); strings.Contains(v, "a  archived") || strings.Contains(v, "hide archived") {
		t.Errorf("the footer still has the a toggle:\n%s", v)
	}
	// a does nothing now.
	press(m, "a")
	if l2 := leftCol(m); l2 != l {
		t.Errorf("a changed the list:\n%s", l2)
	}
	// Today's archived thread is a row to select (and open); ← doesn't fold Earlier today.
	selectRow(t, m, "pa:"+today+":a-today")
	press(m, "left")
	if m.day.key != "pa:"+today+":a-today" {
		t.Errorf("← on Earlier today moved to %q", m.day.key)
	}

	// Expanded: each project counts its archived threads and lists them; one with only archived
	// threads still shows.
	selectRow(t, m, "day:2026-11-26")
	press(m, "enter")
	l = leftCol(m)
	for _, want := range []string{"▭ chrisdmacrae/chrisdmacrae.com 1 archived", "▭ rex-agents/r-x 1 thread · 1 archived", "▭ up360inc/inreachxr 2 threads · 1 archived",
		"archived a-thu-site", "archived a-thu-rux", "archived a-thu-inr"} {
		if !strings.Contains(l, want) {
			t.Errorf("expanded thursday lacks %q:\n%s", want, l)
		}
	}
	// The past pane lists them too.
	if v := plain(m.View()); !strings.Contains(v, "▭ up360inc/inreachxr 2 threads · 1 archived") || !strings.Contains(v, "archived a-thu-inr") {
		t.Errorf("the past pane's project box:\n%s", v)
	}
	// A thread archived while selected under Today moves to Earlier today.
	m = bootWith(t, dailyArchivedFixture)
	selectRow(t, m, "t:t-tree")
	for i := range m.day.days.Days[0].Threads {
		if th := &m.day.days.Days[0].Threads[i]; th.ID == "t-tree" {
			th.Archived, th.Status = true, "archived"
		}
	}
	m.fixDaySel()
	if m.day.key != "pa:"+today+":t-tree" {
		t.Errorf("the archived thread's selection is %q", m.day.key)
	}
}

// dailyManagersFixture is the user's report: r-x has its manager, plus a replaced one (m-rux-old)
// whose worker is still live today, and inreachxr's manager worked today with no threads of its
// own that day (only that earlier manager's live worker, t-inr-live), and yesterday too.
func dailyManagersFixture() (authapi.Pack, authapi.Days) {
	pack, days := dailyFixture()
	ts := &pack.Authorities[0].Threads
	*ts = append(*ts,
		authapi.ThreadSummary{ID: "m-rux-old", Project: pRux, Title: "r-x · manager", Status: "destroyed", Authority: "mac", Kind: "manager", Updated: at(30 * time.Hour)},
		authapi.ThreadSummary{ID: "t-live", Project: pRux, Title: "Dark mode", Status: "running", Authority: "mac", Parent: "m-rux-old", Updated: at(time.Minute)},
		authapi.ThreadSummary{ID: "m-inr", Project: pInreach, Title: "inreach · manager", Status: "asleep", Authority: "mac", Kind: "manager", Updated: at(time.Hour)})
	today, yday := &days.Days[0], &days.Days[1]
	today.Threads = append(today.Threads, authapi.DayThread{ID: "t-live", Title: "Dark mode", Project: pRux, Status: "running", Parent: "m-rux-old", Last: at(time.Minute)})
	for i := range today.Projects {
		if today.Projects[i].ID == pRux {
			today.Projects[i].Threads++
			today.Projects[i].ManagerActive = true
		}
	}
	today.Projects = append(today.Projects, authapi.DayProject{ID: pInreach, Name: pInreach, Manager: "asleep", ManagerActive: true})
	yday.Projects[0].ManagerActive = true
	return pack, days
}

// A project's managers are never rows: the project row stands for its manager (enter opens it),
// a replaced manager's live worker is one of the project's threads, and a project whose manager
// alone worked that day still shows, with no threads.
func TestDailyManagers(t *testing.T) {
	m := bootWith(t, dailyManagersFixture)
	l := leftCol(m)
	for _, bad := range []string{"◆", "earlier manager", "· manager", "live thread"} {
		if strings.Contains(l, bad) {
			t.Fatalf("the list has a manager row (%q):\n%s", bad, l)
		}
	}
	order := []string{pRux, "manager idle · 4 threads", "Tree rendering setting", "│ ● Dark mode", pInreach, "manager asleep · 0 threads"}
	at := 0
	for _, s := range order {
		i := strings.Index(l[at:], s)
		if i < 0 {
			t.Fatalf("%q isn't after the one before it:\n%s", s, l)
		}
		at += i
	}
	if strings.Count(l, "Dark mode") != 1 {
		t.Fatalf("the replaced manager's thread is listed twice:\n%s", l)
	}
	for _, r := range m.dayRows() {
		if r.kind == rowThread && r.th.ID == "t-live" && r.proj.ID != pRux {
			t.Fatalf("t-live is under %q", r.proj.ID)
		}
	}
	// The project row opens the project's manager.
	selectRow(t, m, "proj:"+pInreach)
	if n := m.dayNode(); n == nil || n.kind != colProject {
		t.Fatalf("the project row's node: %+v", n)
	}

	// An earlier day: the project, with no manager row, in the list and the past pane.
	selectRow(t, m, "day:2026-11-27")
	press(m, "enter")
	l = leftCol(m)
	if !strings.Contains(l, "▭ up360inc/inreachxr") || strings.Contains(l, "◆") {
		t.Fatalf("yesterday:\n%s", l)
	}
	if v := plain(m.View()); strings.Contains(v, "◆") || strings.Contains(v, "earlier manager") {
		t.Errorf("the past pane lists a manager:\n%s", v)
	}
}
