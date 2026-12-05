package tuinext

// The void and the lead chat: what bare tui-next opens on (Options.Void), drawn by the
// terminal kit (termui/kit). The void is the terminal's home: the lead's presence, a composer
// to message your agents, suggestions (1–9 runs one) and @ to pick a workspace (↑↓, ↵ picks,
// esc closes; a name no workspace has makes a new one). Sending opens the lead chat: the
// conversation with the lead, and the threads, health and sources beside it. ctrl+h comes back
// to the void from anywhere; alt+1–9 opens a workspace; ctrl+e opens the design chat on it.
//
// It hooks into the model like the IDE panes (ide.go): an update hook takes keys and the mouse
// while a home screen shows, and View draws homeView instead of the workspace.

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/chatview"
	"github.com/rex-agents/r-x/internal/rux/termui"
	"github.com/rex-agents/r-x/internal/rux/termui/kit"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// What shows: the workspaces (the model's own view), the void, or the lead chat.
const (
	showWorkspaces = iota
	showVoid
	showLead
)

type homeState struct {
	show   int
	value  string // the void's composer
	chip   string // the workspace the void's message is for
	pick   int    // the highlighted suggestion
	active int    // the highlighted workspace while @ is open
	draft  string // the lead chat's composer
	scroll int    // the lead chat, lines up from the end
	lead   string // the lead's thread, once known
}

var (
	homeMu     sync.Mutex
	homeStates = map[*Model]*homeState{}
)

func homeOf(m *Model) *homeState {
	homeMu.Lock()
	defer homeMu.Unlock()
	h := homeStates[m]
	if h == nil {
		h = &homeState{}
		homeStates[m] = h
	}
	return h
}

func init() { updateHooks = append(updateHooks, homeUpdate) }

// startHome opens the model on the void (New, with Options.Void).
func startHome(m *Model) { homeOf(m).show = showVoid }

func homeUpdate(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	h := homeOf(m)
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if h.show == showWorkspaces {
			if msg.String() == "ctrl+h" && !m.ctx.Typing() && m.focusedChat() == nil {
				h.show = showVoid
				return true, nil
			}
			return false, nil
		}
		return homeKey(m, h, msg)
	case tea.MouseMsg:
		if h.show == showWorkspaces {
			return false, nil
		}
		if msg.Action == tea.MouseActionPress {
			switch msg.Button {
			case tea.MouseButtonWheelUp:
				h.wheel(-1)
			case tea.MouseButtonWheelDown:
				h.wheel(1)
			}
		}
		return true, nil
	}
	return false, nil
}

func (h *homeState) wheel(d int) {
	if h.show == showLead {
		h.scroll = max(h.scroll-d*3, 0)
	} else {
		h.pick = max(h.pick+d, 0)
	}
}

// leave shows the workspaces again.
func (h *homeState) leave(m *Model) {
	h.show = showWorkspaces
	m.ctx.Focus = ""
}

func homeKey(m *Model, h *homeState, k tea.KeyMsg) (bool, tea.Cmd) {
	s := k.String()
	switch s {
	case "ctrl+c":
		return false, nil
	case "ctrl+e":
		h.leave(m) // the design chat works on the workspace on screen
		return false, nil
	}
	if n, ok := strings.CutPrefix(s, "alt+"); ok && len(n) == 1 && n[0] >= '1' && n[0] <= '9' {
		h.leave(m)
		return true, m.switchTo(int(n[0] - '1'))
	}
	if h.show == showLead {
		return true, leadKey(m, h, k)
	}
	return true, voidKey(m, h, k)
}

// typed is the text a key types: a rune, a paste, a space; "" for any other key.
func typed(k tea.KeyMsg) string {
	switch {
	case k.Type == tea.KeyRunes && !k.Alt:
		return string(k.Runes)
	case k.Type == tea.KeySpace:
		return " "
	}
	return ""
}

func dropRune(s string) string {
	_, n := utf8.DecodeLastRuneInString(s)
	return s[:len(s)-n]
}

func voidKey(m *Model, h *homeState, k tea.KeyMsg) tea.Cmd {
	v := m.voidState()
	_, open := v.Query()
	s := k.String()
	switch s {
	case "esc":
		switch {
		case open:
			h.value = v.WithoutQuery()
		case h.value == "" && h.chip != "":
			h.chip = ""
		default:
			h.value = ""
		}
		return nil
	case "up", "down":
		d := 1
		if s == "up" {
			d = -1
		}
		if open {
			n := max(len(v.Matches()), 1)
			h.active = (h.active + d + n) % n
		} else if n := min(len(v.Suggestions), 9); n > 0 {
			h.pick = (h.pick + d + n) % n
		}
		return nil
	case "enter", "tab":
		if open {
			return m.pickSpace(h, v)
		}
		if s == "tab" {
			return nil
		}
		text := strings.TrimSpace(h.value)
		switch {
		case text == "" && h.chip != "":
			return m.openSpace(h, h.chip)
		case text == "":
			return m.runSuggestion(h, v, h.pick)
		}
		return m.askLead(h, text)
	case "backspace", "ctrl+h":
		switch {
		case h.value != "":
			h.value = dropRune(h.value)
		case h.chip != "":
			h.chip = ""
		}
		h.active = 0
		return nil
	case "ctrl+u":
		h.value = ""
		return nil
	case "ctrl+k":
		// What needs you: the lead's question in the lead chat, else the asking thread.
		return m.openNeeds(h)
	}
	if h.value == "" && !open {
		switch {
		case s == "q":
			return tea.Quit
		case len(s) == 1 && s[0] >= '1' && s[0] <= '9':
			return m.runSuggestion(h, v, int(s[0]-'1'))
		}
	}
	if t := typed(k); t != "" {
		h.value += t
		h.active = 0
	}
	return nil
}

// pickSpace picks the highlighted workspace for the message, or makes the one named.
func (m *Model) pickSpace(h *homeState, v kit.Void) tea.Cmd {
	q, _ := v.Query()
	ms := v.Matches()
	if len(ms) == 0 {
		name := strings.TrimSpace(q)
		if name == "" {
			return nil
		}
		h.value = v.WithoutQuery()
		return m.newSpace(h, name)
	}
	h.chip = ms[min(h.active, len(ms)-1)].Name
	h.value, h.active = v.WithoutQuery(), 0
	return nil
}

// openSpace shows the workspace named name.
func (m *Model) openSpace(h *homeState, name string) tea.Cmd {
	i := findWorkspace(m.doc, name)
	if i < 0 {
		return nil
	}
	h.leave(m)
	h.chip = ""
	return m.switchTo(i)
}

// newSpace adds a starter workspace called name, shows it and opens the design chat on it.
func (m *Model) newSpace(h *homeState, name string) tea.Cmd {
	if m.file != "" {
		return func() tea.Msg { return flashMsg(errFileMode.Error()) }
	}
	cmd := m.change("New workspace "+name, func(d *wsspec.Doc, _ int) {
		d.Workspaces = append(d.Workspaces, starter(name))
	})
	i := findWorkspace(m.doc, name)
	if i < 0 {
		return cmd
	}
	h.leave(m)
	m.active, m.panel = i, true
	return tea.Batch(cmd, m.input.Focus(), m.noteViewing())
}

// runSuggestion sends suggestion i to the lead.
func (m *Model) runSuggestion(h *homeState, v kit.Void, i int) tea.Cmd {
	if i < 0 || i >= len(v.Suggestions) {
		return nil
	}
	sg := v.Suggestions[i]
	h.pick = i
	if sg.Workspace != "" {
		h.chip = sg.Workspace
	}
	return m.askLead(h, sg.Text)
}

// askLead sends text to the lead (starting it when there's none) and opens the lead chat.
func (m *Model) askLead(h *homeState, text string) tea.Cmd {
	if h.chip != "" {
		text = "@" + h.chip + " " + text
	}
	h.value, h.chip, h.show, h.scroll = "", "", showLead, 0
	m.ctx.Focus = ""
	id := m.leadThread()
	if id == "" {
		return func() tea.Msg {
			id, err := m.api.StartLead(text)
			if err != nil {
				return flashMsg("not started: " + errText(err))
			}
			homeOf(m).lead = id
			return sessionMsg{"home.lead", id}
		}
	}
	return tea.Batch(func() tea.Msg {
		if err := m.api.Send(id, text); err != nil {
			return flashMsg("not sent: " + errText(err))
		}
		return nil
	}, m.fetchEvents(id))
}

// openNeeds opens what's waiting on you: the lead chat when the lead asks, else the first
// thread that asks, where the selection shows.
func (m *Model) openNeeds(h *homeState) tea.Cmd {
	if t, ok := m.threadByID(m.leadThread()); ok && t.Decision != nil {
		h.show, h.scroll = showLead, 0
		return nil
	}
	for _, t := range m.threads {
		if t.Decision != nil || t.Status == "waiting" {
			m.ctx.State.Set("/selection/thread", t.ID)
			h.leave(m)
			return m.fetchEvents(t.ID)
		}
	}
	return nil
}

func leadKey(m *Model, h *homeState, k tea.KeyMsg) tea.Cmd {
	s := k.String()
	id := m.leadThread()
	if t, ok := m.threadByID(id); ok && t.Decision != nil && h.draft == "" && len(s) == 1 && s[0] >= '0' && s[0] <= '9' {
		return m.decide(id, t.Decision, int(s[0]-'0'))
	}
	switch s {
	case "esc":
		if h.draft != "" {
			h.draft = ""
		} else {
			h.show = showVoid
		}
		return nil
	case "ctrl+h", "backspace":
		if h.draft != "" {
			h.draft = dropRune(h.draft)
		} else if s == "ctrl+h" {
			h.show = showVoid
		}
		return nil
	case "ctrl+u":
		h.draft = ""
		return nil
	case "enter":
		text := strings.TrimSpace(h.draft)
		if text == "" {
			return nil
		}
		h.draft = ""
		return m.askLead(h, text)
	case "pgup", "up":
		h.scroll += 5
		return nil
	case "pgdown", "down":
		h.scroll = max(h.scroll-5, 0)
		return nil
	case "ctrl+k":
		return m.openNeeds(h)
	}
	if t := typed(k); t != "" {
		h.draft += t
	}
	return nil
}

// ---- data ----

// leadThread is the lead's thread: the one the home started, else the live lead.
func (m *Model) leadThread() string {
	if id := homeOf(m).lead; id != "" {
		return id
	}
	if id := m.ctx.State.Str("/sessions/home.lead"); id != "" {
		return id
	}
	for _, t := range m.threads {
		if t.Kind == "lead" && t.Status != "destroyed" && t.Status != "archived" {
			return t.ID
		}
	}
	return ""
}

func (m *Model) threadByID(id string) (authapi.ThreadSummary, bool) {
	for _, t := range m.threads {
		if t.ID == id && id != "" {
			return t, true
		}
	}
	return authapi.ThreadSummary{}, false
}

// others are the threads that aren't the lead, live ones first, newest first.
func (m *Model) others() []authapi.ThreadSummary {
	var out []authapi.ThreadSummary
	for _, t := range m.threads {
		if t.Kind == "lead" || t.Archived || t.Parent != "" {
			continue
		}
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated > out[j].Updated })
	return out
}

func short(s string, n int) string { return ansi.Truncate(s, n, "…") }

// presence is what the lead is doing, long and short.
func (m *Model) presence() (state, detail, brief string) {
	working, projects := 0, len(m.projects)
	for _, t := range m.others() {
		if t.Status == "working" {
			working++
		}
	}
	detail = fmt.Sprintf("watching %d projects, %d threads working", projects, working)
	brief = fmt.Sprintf("%d projects, %d working", projects, working)
	t, ok := m.threadByID(m.leadThread())
	switch {
	case !ok:
		return "Asleep", "your first message wakes it", "say something"
	case t.Status == "working":
		if t.Step != "" {
			return "Working", short(t.Step, 40), short(t.Step, 24)
		}
		return "Working", detail, brief
	case t.Status == "waiting":
		return "Waiting on you", detail, brief
	}
	return "Awake", detail, brief
}

func (m *Model) hostName() string {
	if o := (dataAdapter{m}).Overview(); o != nil && o.Host.Name != "" {
		return o.Host.Name
	}
	if t, ok := m.threadByID(m.leadThread()); ok && t.Title != "" && !strings.EqualFold(t.Title, "lead") {
		return t.Title
	}
	h, _ := os.Hostname()
	h, _, _ = strings.Cut(h, ".")
	return h
}

func (m *Model) versionLabel() string {
	if m.local || m.file != "" {
		return ""
	}
	return fmt.Sprintf("v%d", m.version)
}

// voidState is the void as the data has it now.
func (m *Model) voidState() kit.Void {
	h := homeOf(m)
	state, detail, brief := m.presence()
	v := kit.Void{Host: m.hostName(), Version: m.versionLabel(), Presence: state, Detail: detail, Short: brief,
		Value: h.value, Chip: h.chip, Focused: true, Pick: h.pick, Active: h.active}
	for _, w := range m.doc.Workspaces {
		var titles []string
		for _, k := range sortedPanels(w) {
			if t := w.Panels[k].Title; t != "" {
				titles = append(titles, t)
			}
		}
		v.Spaces = append(v.Spaces, kit.Space{Name: w.Name, Desc: strings.Join(titles, " · ")})
	}
	// Suggestions: what's failing and waiting first, then the usual ones about workspaces you have.
	var sugg []kit.Suggestion
	failed, waiting := []authapi.ThreadSummary{}, []authapi.ThreadSummary{}
	for _, t := range m.others() {
		switch {
		case t.Status == "failed" || t.Status == "error":
			failed = append(failed, t)
		case t.Decision != nil || t.Status == "waiting":
			waiting = append(waiting, t)
		}
	}
	sugg = append(sugg, kit.DefaultSuggestions[0])
	if len(failed) > 0 {
		sugg = append(sugg, kit.Suggestion{Text: "Why did " + short(cmpOr(failed[0].Title, failed[0].ID), 28) + " fail?"})
	}
	if len(waiting) > 0 {
		sugg = append(sugg, kit.Suggestion{Text: "What’s waiting on me?"})
	}
	for _, sg := range kit.DefaultSuggestions[1:] {
		if sg.Workspace != "" && findWorkspace(m.doc, sg.Workspace) < 0 {
			sg.Workspace = ""
		}
		sugg = append(sugg, sg)
	}
	v.Suggestions = sugg[:min(len(sugg), 9)]
	v.Pick = min(v.Pick, len(v.Suggestions)-1)
	// Bodies: the managers, then the working threads.
	for _, t := range m.threads {
		if t.Kind == "manager" && !t.Archived {
			v.Bodies = append(v.Bodies, kit.Body{Role: kit.RoleManager, Status: t.Status, Tag: projectTag(t.Project)})
		}
	}
	for _, t := range m.others() {
		if t.Kind == "" && t.Status == "working" {
			v.Bodies = append(v.Bodies, kit.Body{Role: kit.RoleThread, Status: t.Status, Name: strings.ToLower(short(cmpOr(t.Title, t.ID), 14))})
		}
	}
	// Notices: decisions waiting, then failures.
	if len(waiting) > 0 || m.leadAsks() {
		n := len(waiting)
		who := ""
		if m.leadAsks() {
			n++
			who = "lead"
		} else {
			who = askerName(waiting[0])
		}
		label := fmt.Sprintf("%d decision", n)
		if n > 1 {
			label += "s"
		}
		v.Notices = append(v.Notices, kit.Notice{Status: "waiting", Label: label, Detail: who, Key: "ctrl+k"})
	}
	if len(failed) > 0 {
		v.Notices = append(v.Notices, kit.Notice{Status: "failed", Label: short(cmpOr(failed[0].Title, failed[0].ID), 40) + " failed"})
	}
	return v
}

func (m *Model) leadAsks() bool {
	t, ok := m.threadByID(m.leadThread())
	return ok && t.Decision != nil
}

func askerName(t authapi.ThreadSummary) string {
	if t.Kind == "manager" {
		return projectName(t.Project) + " manager"
	}
	return short(cmpOr(t.Title, t.ID), 30)
}

func projectName(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// projectTag is a project's two-letter tag on its manager's mark ("r-x": rx, "home-lab": hl).
func projectTag(p string) string {
	name := strings.ToLower(projectName(p))
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == '.' || r == ' ' })
	switch {
	case len(parts) >= 2:
		return string([]rune(parts[0])[:1]) + string([]rune(parts[1])[:1])
	case len(parts) == 1:
		return strings.ToLower(kit.Glyph(parts[0]))
	}
	return "··"
}

func sortedPanels(w wsspec.Workspace) []string {
	var ks []string
	for k := range w.Panels {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// leadState is the lead chat as the data has it now.
func (m *Model) leadState(st kit.Style) kit.Lead {
	h := homeOf(m)
	id := m.leadThread()
	state, detail, _ := m.presence()
	l := kit.Lead{Active: -1, Presence: strings.ToLower(state[:1]) + state[1:] + " · " + detail, Host: m.hostName(), Version: m.versionLabel(), Scroll: h.scroll}
	if state == "Awake" {
		l.Presence = detail
	}
	for i, w := range m.doc.Workspaces {
		l.Tabs = append(l.Tabs, w.Name)
		if strings.EqualFold(w.Name, "lead") {
			l.Active = i
		}
	}
	t, known := m.threadByID(id)
	if known {
		l.Status = t.Status
	}
	var snap harness.Snapshot
	if id != "" {
		m.shown[id] = true // the chat poll fetches its events
		cs := m.chat(id)
		raw := make([]json.RawMessage, len(cs.events))
		ts := make([]int64, len(cs.events))
		for i, e := range cs.events {
			raw[i], ts[i] = e.Ev, e.TS
		}
		snap = chatview.DecodeAt(raw, ts).Snapshot(cs.status)
	}
	l.Chat.Messages = transcriptMessages(st, snap.Entries)
	if known && t.Decision != nil {
		l.Deciding = true
		d := kitDecision(t.Decision)
		item := kit.Item{Kind: "decision", Decision: &d}
		if n := len(l.Chat.Messages); n > 0 && l.Chat.Messages[n-1].Role != "you" {
			l.Chat.Messages[n-1].Items = append(l.Chat.Messages[n-1].Items, item)
		} else {
			l.Chat.Messages = append(l.Chat.Messages, kit.Message{Role: kit.RoleLead, Name: "lead", Items: []kit.Item{item}})
		}
	}
	if len(l.Chat.Messages) == 0 {
		l.Chat.Messages = []kit.Message{{Role: kit.RoleLead, Name: "lead", Status: l.Status, Text: "Starting up…"}}
	}
	if snap.Status == harness.Working && len(l.Chat.Messages) > 0 {
		last := &l.Chat.Messages[len(l.Chat.Messages)-1]
		if last.Role != "you" {
			last.Spinner = "⠋"
		}
	}
	var mentions []string
	for i, p := range m.projects {
		if i == 4 {
			break
		}
		mentions = append(mentions, "@"+cmpOr(p.Name, p.ID))
	}
	l.Composer = kit.Composer{Value: h.draft, Focused: true, Placeholder: "Message your lead…"}
	if len(mentions) > 0 {
		l.Composer.Below = []string{st.Completions(mentions)}
	}
	if tok := snap.Usage.Input + snap.Usage.Output; tok > 0 {
		l.Tokens = fmt.Sprintf("%dk tok", (tok+500)/1000)
	} else if known && t.Cost > 0 {
		l.Tokens = fmt.Sprintf("$%.2f", t.Cost)
	}
	// The right column.
	now := time.Now()
	byProject := map[string]int{}
	working, waiting := 0, 0
	for _, o := range m.others() {
		if len(l.Threads) < 7 {
			l.Threads = append(l.Threads, kit.ThreadRow{Status: threadStatus(o), Title: cmpOr(o.Title, o.ID), Project: projectName(o.Project), Age: agoShort(now, o.Updated)})
		}
		switch {
		case o.Status == "working":
			working++
			byProject[projectName(o.Project)]++
		case o.Decision != nil || o.Status == "waiting":
			waiting++
		}
		if o.Status == "working" || o.Status == "failed" {
			act := kit.Activity{Status: threadStatus(o), Name: strings.ToLower(short(cmpOr(o.Title, o.ID), 14)), Text: cmpOr(o.Step, o.Status), Detail: strings.Join(nonEmptyStr(projectName(o.Project), money(o.Cost)), " · ")}
			if o.Status == "working" {
				act.Spinner = "⠋"
			}
			if len(l.Activity) < 3 {
				l.Activity = append(l.Activity, act)
			}
		}
	}
	if m.leadAsks() {
		waiting++
	}
	l.Needs = waiting
	hl := &kit.Health{Stats: []kit.Stat{{Label: "working", Value: fmt.Sprint(working), Tone: "good"}, {Label: "needs you", Value: fmt.Sprint(waiting), Tone: "warn"}, {Label: "threads", Value: fmt.Sprint(len(m.others()))}}}
	if live := (dataAdapter{m}).Live(); len(live) > 1 {
		var loads []float64
		for _, p := range live {
			loads = append(loads, p.Load)
		}
		hl.Meters = append(hl.Meters, kit.Bar{Label: "load", Spark: loads[max(len(loads)-30, 0):], Value: fmt.Sprintf("%.1f", loads[len(loads)-1])})
	}
	most := 0
	for _, n := range byProject {
		most = max(most, n)
	}
	for _, p := range sortedCounts(byProject) {
		hl.Projects = append(hl.Projects, kit.Bar{Label: p, Frac: float64(byProject[p]) / float64(max(most, 1)), Value: fmt.Sprint(byProject[p])})
	}
	l.Health = hl
	repos := false
	for _, p := range m.projects {
		state, tone := "idle", "muted"
		if p.Working > 0 {
			state, tone = fmt.Sprintf("%d working", p.Working), "good"
		}
		l.Sources = append(l.Sources, kit.Source{Name: cmpOr(p.Name, p.ID), State: state, Tone: tone})
		repos = repos || p.Repo != ""
	}
	if repos {
		l.Sources = append(l.Sources, kit.Source{Name: "github", Service: true, State: "connected"})
	}
	return l
}

func sortedCounts(m map[string]int) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool {
		if m[ks[i]] != m[ks[j]] {
			return m[ks[i]] > m[ks[j]]
		}
		return ks[i] < ks[j]
	})
	return ks
}

func nonEmptyStr(xs ...string) []string {
	var out []string
	for _, x := range xs {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

func money(v float64) string {
	if v <= 0 {
		return ""
	}
	return fmt.Sprintf("$%.2f", v)
}

func threadStatus(t authapi.ThreadSummary) string {
	if t.Decision != nil {
		return "waiting"
	}
	return t.Status
}

func agoShort(now time.Time, rfc string) string {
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

func kitDecision(d *authapi.Decision) kit.Decision {
	out := kit.Decision{Question: d.Question, Decline: "not now", From: "lead"}
	for i, o := range d.Options {
		out.Options = append(out.Options, o.Label)
		if o.ID == d.Default {
			out.Selected = i + 1
		}
	}
	return out
}

// you is your avatar letter.
func you() string {
	for _, k := range []string{"RUX_USER", "USER", "USERNAME"} {
		if v := os.Getenv(k); v != "" {
			return strings.ToUpper(v[:1])
		}
	}
	return "Y"
}

// transcriptMessages turns a conversation's entries into the kit's messages: each of your
// messages, then the lead's turn (its text, tool calls and notes) as one message.
func transcriptMessages(st kit.Style, es []harness.Entry) []kit.Message {
	var out []kit.Message
	var cur *kit.Message
	at := func(e harness.Entry) string {
		if e.At.IsZero() {
			return ""
		}
		return e.At.Local().Format("15:04")
	}
	lead := func(e harness.Entry) *kit.Message {
		if cur == nil {
			out = append(out, kit.Message{Role: kit.RoleLead, Name: "lead", At: at(e)})
			cur = &out[len(out)-1]
		}
		return cur
	}
	for _, e := range es {
		switch e.Kind {
		case "user":
			name := cmpOr(e.From, "you")
			out = append(out, kit.Message{Role: "you", Name: name, Initial: you(), At: at(e), Text: e.Text})
			cur = nil
		case "text":
			msg := lead(e)
			if msg.Text == "" && len(msg.Items) == 0 {
				msg.Text = e.Text
			} else {
				msg.Items = append(msg.Items, kit.Item{Kind: "blank"}, kit.Item{Kind: "text", Text: e.Text})
			}
		case "tool":
			st := "done"
			switch {
			case e.Running:
				st = "working"
			case e.IsError:
				st = "failed"
			}
			lead(e).Items = append(lead(e).Items, kit.Item{Kind: "tool", Status: st, Verb: strings.ToLower(cmpOr(e.Tool, "tool")), Target: e.Label})
		case "note":
			lead(e).Items = append(lead(e).Items, kit.Item{Kind: "text", Text: st.Muted(e.Text)})
		case "error":
			lead(e).Items = append(lead(e).Items, kit.Item{Kind: "text", Text: st.Bad("✕ " + e.Text)})
		case "ui":
			lead(e).Items = append(lead(e).Items, kit.Item{Kind: "text", Text: st.Muted("◆ " + cmpOr(e.Label, "widget"))})
		}
	}
	return out
}

// homeView draws the void or the lead chat, when one shows.
func homeView(m *Model) (string, bool) {
	h := homeOf(m)
	if h.show == showWorkspaces {
		return "", false
	}
	// The app's theme (the void belongs to no workspace).
	st := kit.NewStyle(termui.ResolveTheme(wsspec.MergeTheme(m.doc.Theme), m.termDark))
	var lines []string
	if h.show == showLead {
		lines = m.leadState(st).Render(st, m.w, m.h)
	} else {
		lines = m.voidState().Render(st, m.w, m.h)
	}
	if m.flash != "" && time.Since(m.flashAt) < 6*time.Second && len(lines) > 0 {
		lines[len(lines)-1] = fitW(" "+st.Accent(m.flash), m.w)
	}
	if m.ctx.Paint {
		lines = m.ctx.PaintLines(lines, m.w)
	}
	return strings.Join(lines, "\n"), true
}
