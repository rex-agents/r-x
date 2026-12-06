// Package tuinext is rux's terminal UI (bare rux): the authority's /next workspaces drawn in the terminal with
// terminal components (internal/rux/termui), live as they change, with a design chat (ctrl+e)
// that asks the composer to change them through the server's design conversation
// (internal/rux/next_design.go). It's a client of the authority's HTTP API, like bare rux.
package tuinext

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/authtui"
	"github.com/rex-agents/r-x/internal/rux/chatview"
	"github.com/rex-agents/r-x/internal/rux/termui"
	"github.com/rex-agents/r-x/internal/rux/transcript"
	"github.com/rex-agents/r-x/internal/rux/uispec"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// Options configure the TUI.
type Options struct {
	Guide     []byte // guide.json, the catalog's schemas (nil: props aren't checked)
	Workspace string // open only this workspace, as an app of its own
	File      string // run the workspace document in this file instead of the authority's
	Paint     bool   // fill the theme's background instead of keeping the terminal's
	Route     string // open the workspace at this route ("/t/97/files"; routes.go)
	Void      bool   // open on the void (bare rux): the lead's home, not a workspace
	// Agent opens on the lead chat drilled into this thread (rux agent REF, and the Rex panes
	// that run it); "lead" is the lead's own conversation.
	Agent string
}

// Run opens the TUI on the authority at url.
func Run(url string, o Options) error {
	zone.NewGlobal()
	m := New(authtui.NewClient(url), o)
	m.termDark = darkTerminal(os.Getenv("COLORFGBG"))
	_, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run()
	return err
}

// API is what the TUI needs of the authority (authtui.Client; a fake in tests).
type API interface {
	Workspace(rev int) (authtui.WorkspaceState, error)
	CommitWorkspace(doc json.RawMessage, label string) (authtui.WorkspaceState, error)
	MoveWorkspace(op string, v int) (authtui.WorkspaceState, error)
	WorkspaceViewing(name, device string) error
	Design(conversation, prompt, workspace string, client authtui.DesignClient) (string, error)
	DesignConversation(id string) (authtui.DesignConv, error)
	Threads(authority string) ([]authapi.ThreadSummary, error)
	Projects() ([]authtui.Project, error)
	ThreadEvents(id string, min int) ([]authtui.StoredEvent, error)
	Send(id, text string) error
	GetJSON(path string, out any) error
	Call(method, path string, body map[string]any) error // the "api" action's writes (sources.go)
	StartLead(text string) (string, error)
	CreateThread(r authtui.CreateReq) (string, error)
	Decide(task, id, option string, decline bool) (authapi.DecisionOutcome, error)
	Interrupt(id string) error
}

type chatState struct {
	view   *chatview.View
	events []authtui.StoredEvent
	status string
	dirty  bool
}

// Model is the TUI's state.
type Model struct {
	lastFocus string // the element that had focus, for hoverStart/hoverEnd (termui/gestures.go)
	api       API
	ctx       *termui.Ctx
	w, h      int
	termDark  bool

	doc      wsspec.Doc
	only     string // the one workspace shown (rux ws NAME)
	file     string // the workspace file (rux tui --file)
	fileMod  time.Time
	local    bool // showing the built-in defaults: the authority has no workspace yet
	rev      int
	version  int
	canUndo  bool
	canRedo  bool
	active   int
	viewing  string
	threads  []authapi.ThreadSummary
	projects []termui.Project
	chats    map[string]*chatState
	flash    string
	flashAt  time.Time

	// Insight data, fetched only while a block on screen shows it.
	overview   *termui.Overview
	metrics    *termui.Metrics
	history    *termui.History
	historyRev int
	live       []termui.LivePoint
	want       map[string]bool // insight sources the last frame used
	shown      map[string]bool // threads whose chat the last frame drew
	drag       *dragState
	briefed    map[string]bool // threads told about widgets this run
	insightN   int

	// The design chat.
	panel    bool
	input    textarea.Model
	conv     authtui.DesignConv
	convID   string
	sending  bool
	panelErr string

	// Routes (routes.go): each workspace's route and open overlays, by name; the route to start at.
	routes     map[string]*routeNav
	startRoute string

	// Data sources (sources.go): reads by URL, and an api write waiting to be confirmed.
	src        map[string]*fetched
	confirmKey string
	confirmAt  time.Time
}

// New makes the model.
func New(api API, o Options) *Model {
	var g *wsspec.Guide
	if len(o.Guide) > 0 {
		g, _ = wsspec.ParseGuide(o.Guide)
	}
	ta := textarea.New()
	ta.Placeholder = "Describe a change: \"a review workspace with my threads and the chat\""
	ta.ShowLineNumbers = false
	ta.SetHeight(3)
	ta.CharLimit = 4000
	m := &Model{api: api, chats: map[string]*chatState{}, want: map[string]bool{}, shown: map[string]bool{}, briefed: map[string]bool{}, input: ta, termDark: true, doc: termui.Default(), local: true}
	m.only, m.file, m.startRoute = strings.TrimSpace(o.Workspace), o.File, o.Route
	m.ctx = termui.NewCtx(dataAdapter{m}, g)
	m.ctx.Zones, m.ctx.Paint = true, o.Paint
	g.ExpandLegacy(&m.doc) // the built-in defaults name blocks that are presets now
	if o.Void {
		startHome(m)
	}
	if o.Agent != "" {
		startAgent(m, o.Agent)
	}
	// Agents' replies draw /next specs inline, as widgets in the conversation.
	transcript.InlineSpec = func(spec string, w int) (string, bool) {
		if !termui.TakesInline([]byte(spec)) {
			return "", false
		}
		out, err := m.ctx.Inline([]byte(spec), w)
		return out, err == nil
	}
	return m
}

// ---- messages ----

type (
	wsMsg struct {
		st  authtui.WorkspaceState
		err error
	}
	dataMsg struct {
		threads  []authapi.ThreadSummary
		projects []authtui.Project
		err      error
	}
	eventsMsg struct {
		id  string
		evs []authtui.StoredEvent
	}
	designMsg struct {
		conv authtui.DesignConv
		err  error
	}
	designStarted struct {
		id  string
		err error
	}
	insightMsg struct {
		overview *termui.Overview
		metrics  *termui.Metrics
		history  *termui.History
		rev      int
	}
	sessionMsg struct{ key, id string }
	tickMsg    struct{ kind string }
	flashMsg   string
)

// tick schedules a poll (a variable so tests can run without waiting).
var tick = func(kind string, d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return tickMsg{kind} })
}

func (m *Model) fetchWorkspace() tea.Cmd {
	rev := m.rev
	return func() tea.Msg {
		st, err := m.api.Workspace(rev)
		return wsMsg{st, err}
	}
}

func (m *Model) fetchData() tea.Cmd {
	return func() tea.Msg {
		ts, err := m.api.Threads("")
		ps, _ := m.api.Projects()
		return dataMsg{ts, ps, err}
	}
}

func (m *Model) fetchEvents(id string) tea.Cmd {
	return func() tea.Msg {
		evs, err := m.api.ThreadEvents(id, 200)
		if err != nil {
			return nil
		}
		return eventsMsg{id, evs}
	}
}

func (m *Model) fetchDesign() tea.Cmd {
	id := m.convID
	return func() tea.Msg {
		c, err := m.api.DesignConversation(id)
		return designMsg{c, err}
	}
}

// Init starts the polls.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.fetchDoc(), m.fetchData(), tick("ws", 2*time.Second), tick("data", 3*time.Second), tick("chat", 1500*time.Millisecond), tick("insights", 500*time.Millisecond), tick("sources", time.Second), m.initHooks(), m.checkAuthority())
}

// checkAuthority warns when the authority is older than this terminal UI (it has no design chat).
func (m *Model) checkAuthority() tea.Cmd {
	if m.file != "" {
		return nil
	}
	return func() tea.Msg {
		var out any
		if err := m.api.GetJSON("/api/next/design", &out); err != nil {
			if old := ErrOldAuthority(err); old != err {
				return flashMsg(old.Error())
			}
		}
		return nil
	}
}

func (m *Model) initHooks() tea.Cmd {
	var cmds []tea.Cmd
	for _, h := range initHooks {
		cmds = append(cmds, h(m))
	}
	return tea.Batch(cmds...)
}

// fetchInsights fetches what the blocks on screen need: the overview every 5 s, the metrics
// every 30 s, the version history when the workspace's revision moved.
func (m *Model) fetchInsights(metrics bool) tea.Cmd {
	want, rev, hrev := m.want, m.rev, m.historyRev
	m.want = map[string]bool{}
	if !want["overview"] && !(metrics && want["metrics"]) && !(want["history"] && (rev != hrev || m.history == nil)) {
		return nil
	}
	return func() tea.Msg {
		var out insightMsg
		if want["overview"] {
			var o termui.Overview
			if m.api.GetJSON("/api/overview", &o) == nil {
				out.overview = &o
			}
		}
		if metrics && want["metrics"] {
			var mt termui.Metrics
			if m.api.GetJSON("/api/next/metrics", &mt) == nil {
				out.metrics = &mt
			}
		}
		if want["history"] && (rev != hrev || m.history == nil) {
			var h termui.History
			if m.api.GetJSON("/api/next/workspace/history", &h) == nil {
				out.history, out.rev = &h, rev
			}
		}
		return out
	}
}

// Extensions (the IDE panes, ide.go) hook into the model without changing it: initHooks run
// once at Init; updateHooks see every message first and may take it.
var (
	initHooks   []func(m *Model) tea.Cmd
	updateHooks []func(m *Model, msg tea.Msg) (taken bool, cmd tea.Cmd)
)

// Update handles a message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	for _, h := range updateHooks {
		if taken, cmd := h(m, msg); taken {
			return m, cmd
		}
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.input.SetWidth(m.panelWidth() - 4)
		return m, m.noteViewing()
	case tickMsg:
		switch msg.kind {
		case "ws":
			return m, tea.Batch(m.fetchDoc(), tick("ws", 2*time.Second))
		case "data":
			return m, tea.Batch(m.fetchData(), tick("data", 3*time.Second))
		case "chat":
			cmds := []tea.Cmd{tick("chat", 1500*time.Millisecond)}
			ids := map[string]bool{}
			if id := m.ctx.State.Str("/selection/thread"); id != "" {
				ids[id] = true
			}
			for id := range m.shown {
				ids[id] = true
			}
			m.shown = map[string]bool{}
			for id := range ids {
				cmds = append(cmds, m.fetchEvents(id))
			}
			return m, tea.Batch(cmds...)
		case "insights":
			m.insightN++
			return m, tea.Batch(m.fetchInsights(m.insightN%6 == 1 || m.metrics == nil), tick("insights", 5*time.Second))
		case "sources": // the workspace's data sources (sources.go)
			return m, tea.Batch(m.pollSources(nil), tick("sources", time.Second))
		case "design":
			if m.convID != "" && m.conv.Status != "idle" {
				return m, tea.Batch(m.fetchDesign(), tick("design", 1200*time.Millisecond))
			}
		}
		return m, nil
	case insightMsg:
		if msg.overview != nil {
			m.overview = msg.overview
			m.sample()
		}
		if msg.metrics != nil {
			m.metrics = msg.metrics
		}
		if msg.history != nil {
			m.history, m.historyRev = msg.history, msg.rev
		}
		return m, nil
	case sessionMsg:
		m.ctx.State.Set("/sessions/"+msg.key, msg.id)
		return m, tea.Batch(m.fetchData(), m.fetchEvents(msg.id), m.syncFocus())
	case fileMsg:
		if msg.err != nil {
			m.flash, m.flashAt = msg.err.Error(), time.Now()
			return m, nil
		}
		m.doc, m.fileMod = msg.doc, msg.mod
		m.ctx.Guide.ExpandLegacy(&m.doc) // legacy blocks (Fleet, Pulse…) are presets now
		m.selectActive(m.workspace().Name)
		return m, nil
	case wsMsg:
		if msg.err != nil || msg.st.Unchanged {
			return m, nil
		}
		m.applyState(msg.st)
		return m, m.noteViewing()
	case dataMsg:
		if msg.err == nil {
			m.threads = msg.threads
			m.projects = m.projects[:0]
			for _, p := range msg.projects {
				m.projects = append(m.projects, termui.Project{ID: p.ID, Name: p.Name, Repo: p.Repo, Threads: p.Threads, Working: m.working(p.ID)})
			}
			for _, t := range m.threads {
				if cs := m.chats[t.ID]; cs != nil && cs.status != t.Status {
					cs.status, cs.dirty = t.Status, true
				}
			}
		}
		return m, nil
	case eventsMsg:
		cs := m.chat(msg.id)
		if len(msg.evs) != len(cs.events) || (len(msg.evs) > 0 && msg.evs[len(msg.evs)-1].ID != cs.events[len(cs.events)-1].ID) {
			cs.events, cs.dirty = msg.evs, true
		}
		return m, nil
	case designStarted:
		m.sending = false
		if msg.err != nil {
			m.panelErr = errText(ErrOldAuthority(msg.err))
			m.conv.Status = "idle"
			return m, nil
		}
		m.convID, m.conv.Status = msg.id, "composing"
		return m, tea.Batch(m.fetchDesign(), tick("design", 1200*time.Millisecond))
	case designMsg:
		if msg.err != nil {
			m.panelErr = errText(ErrOldAuthority(msg.err))
			return m, nil
		}
		was := m.conv.Status
		m.conv = msg.conv
		if was == "composing" && msg.conv.Status == "idle" {
			return m, m.fetchWorkspace() // the composer committed a version: show it now
		}
		return m, nil
	case flashMsg:
		m.flash, m.flashAt = string(msg), time.Now()
		return m, nil
	case tea.KeyMsg:
		return m, m.key(msg)
	case tea.MouseMsg:
		return m, m.mouse(msg)
	}
	// Spinner and blink ticks for the chat views.
	var cmds []tea.Cmd
	for _, cs := range m.chats {
		cmds = append(cmds, cs.view.Tick(msg))
	}
	if m.panel {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

func errText(err error) string {
	if e, ok := err.(*authtui.APIError); ok {
		return e.Message()
	}
	return err.Error()
}

func (m *Model) working(project string) int {
	n := 0
	for _, t := range m.threads {
		if t.Project == project && t.Status == "working" {
			n++
		}
	}
	return n
}

// applyState shows a version from the server.
func (m *Model) applyState(st authtui.WorkspaceState) {
	m.rev, m.version, m.canUndo, m.canRedo = st.Rev, st.Cursor, st.CanUndo, st.CanRedo
	if len(st.Doc) == 0 || st.Cursor == 0 {
		return // nothing on the server yet: keep the built-in defaults
	}
	var d wsspec.Doc
	if err := json.Unmarshal(st.Doc, &d); err != nil || len(d.Workspaces) == 0 {
		return
	}
	name := m.workspace().Name
	m.ctx.Guide.ExpandLegacy(&d) // legacy blocks (Fleet, Pulse, AgentMap…) are presets now
	m.doc, m.local = d, false
	m.selectActive(name)
	if st.Entry != nil && st.Entry.By != "you" {
		m.flash, m.flashAt = fmt.Sprintf("v%d: %s (%s)", st.Entry.V, st.Entry.Label, cmpOr(st.Entry.Who, st.Entry.By)), time.Now()
	}
}

func (m *Model) workspace() wsspec.Workspace {
	if m.only != "" {
		if i := findWorkspace(m.doc, m.only); i >= 0 {
			return m.doc.Workspaces[i]
		}
		return missingWorkspace(m.only)
	}
	if m.active < len(m.doc.Workspaces) {
		return m.doc.Workspaces[m.active]
	}
	if len(m.doc.Workspaces) > 0 {
		return m.doc.Workspaces[0]
	}
	return wsspec.Workspace{}
}

func (m *Model) noteViewing() tea.Cmd {
	name := m.workspace().Name
	key := name + "@" + termui.Device(termui.SizeClass(m.w, m.h))
	if name == "" || key == m.viewing || m.local || m.file != "" {
		return nil
	}
	m.viewing = key
	dev := termui.Device(termui.SizeClass(m.w, m.h))
	return func() tea.Msg { m.api.WorkspaceViewing(name, dev); return nil }
}

func (m *Model) chat(id string) *chatState {
	cs := m.chats[id]
	if cs == nil {
		cs = &chatState{view: chatview.New(), dirty: true}
		cs.view.Tr.Threads = func() []authapi.ThreadSummary { return m.threads } // an Agents roster's rows
		for _, t := range m.threads {
			if t.ID == id {
				cs.status = t.Status
			}
		}
		m.chats[id] = cs
	}
	return cs
}

func (m *Model) focusedChat() *chatState {
	if id := m.ctx.ChatThread(); id != "" {
		return m.chat(id)
	}
	return nil
}

// ---- keys ----

func (m *Model) key(k tea.KeyMsg) tea.Cmd {
	s := k.String()
	switch s {
	case "ctrl+c":
		return tea.Quit
	case "ctrl+r": // refresh now: the workspace, the threads, the design chat
		cmds := []tea.Cmd{m.fetchWorkspace(), m.fetchData()}
		if m.convID != "" {
			cmds = append(cmds, m.fetchDesign())
		}
		return tea.Batch(cmds...)
	case "ctrl+e":
		m.panel = !m.panel
		if m.panel {
			return m.input.Focus()
		}
		m.input.Blur()
		return nil
	}
	if m.panel && m.input.Focused() {
		return m.panelKey(k)
	}
	if cmd, ok := m.routeKey(s); ok { // routes.go: esc closes an overlay, backspace goes back, ctrl+g
		return cmd
	}
	typing := m.ctx.Typing()
	if !typing {
		switch s { // only ctrl+c quits (above): q and esc never close the app
		case "ctrl+z", "u":
			return m.move("undo")
		case "ctrl+y", "U":
			return m.move("redo")
		case "[":
			m.ctx.CycleTabs(-1)
			return nil
		case "]":
			m.ctx.CycleTabs(1)
			return nil
		}
	}
	switch s {
	case "tab":
		m.ctx.MoveFocus(1)
		return m.syncFocus()
	case "shift+tab":
		m.ctx.MoveFocus(-1)
		return m.syncFocus()
	}
	if task, d := m.ctx.SessionDecision(); d != nil && len(s) == 1 && s[0] >= '0' && s[0] <= '9' {
		if cs := m.focusedChat(); cs == nil || cs.view.Value() == "" {
			return m.decide(task, d, int(s[0]-'0'))
		}
	}
	if cs := m.focusedChat(); cs != nil {
		if s == "esc" && cs.view.Value() == "" && !cs.view.Working() {
			if !m.ctx.Back() {
				m.ctx.Blur() // let go of the chat, so keys are commands again
			}
			return m.syncFocus()
		}
		cmd, act := cs.view.Key(k)
		return tea.Batch(cmd, m.chatAction(m.ctx.ChatThread(), act))
	}
	if s == "esc" {
		if m.ctx.Back() {
			return m.syncFocus()
		}
		if m.ctx.Typing() {
			m.ctx.Blur()
			return nil
		}
		if m.panel {
			m.panel = false
			return nil
		}
		// Nothing else wants it: back to the void, where its chat and the palette (ctrl+k) go
		// to another workspace. Not in a one-workspace app (rux ws NAME) or a file's.
		if m.only == "" && m.file == "" {
			homeOf(m).show = showVoid
			m.ctx.Focus = ""
		}
		return nil
	}
	ok, acts := m.ctx.Key(s)
	if !ok && s == "enter" && m.panel {
		return m.input.Focus()
	}
	if !ok && (s == "pgdown" || s == "pgup") {
		if panel, page := m.ctx.Page(); page > 0 {
			if s == "pgup" {
				page = -page
			}
			m.ctx.Scroll(panel, page)
		}
	}
	return tea.Batch(m.actions(acts), m.syncFocus())
}

// switchTo shows workspace i (not in a one-workspace app).
func (m *Model) switchTo(i int) tea.Cmd {
	if i >= len(m.doc.Workspaces) || m.only != "" {
		return nil
	}
	m.active, m.ctx.Focus = i, ""
	return tea.Batch(m.syncFocus(), m.noteViewing())
}

// syncFocus gives the focused chat's composer the keys, and takes them from the others.
func (m *Model) syncFocus() tea.Cmd {
	m.render() // focus can land on elements the frame only now shows
	m.ctx.SettleFocus()
	var gestures tea.Cmd
	if m.ctx.Focus != m.lastFocus {
		gestures = m.actions(m.ctx.FocusEvents(m.lastFocus)) // hoverStart, focus … (termui/gestures.go)
		m.lastFocus = m.ctx.Focus
	}
	id := m.ctx.ChatThread()
	var cmd tea.Cmd
	for tid, cs := range m.chats {
		if tid == id {
			cmd = cs.view.Focus()
		} else {
			cs.view.Blur()
		}
	}
	return tea.Batch(cmd, gestures)
}

func (m *Model) chatAction(id string, a chatview.Action) tea.Cmd {
	switch a.Kind {
	case chatview.Send:
		text := a.Text
		// An AgentSession with widgets tells its agent once per run that this terminal draws specs.
		if p := m.ctx.FocusedProps(); p != nil && m.ctx.FocusedType() == "AgentSession" && p["widgets"] != nil && p["widgets"] != false && p["widgets"] != "" && !m.briefed[id] {
			m.briefed[id] = true
			text = termui.WidgetBrief + "\n\n" + text
		}
		return func() tea.Msg {
			if err := m.api.Send(id, text); err != nil {
				return flashMsg("not sent: " + errText(err))
			}
			return nil
		}
	case chatview.Interrupt:
		return func() tea.Msg {
			if err := m.api.Interrupt(id); err != nil {
				return flashMsg("not interrupted: " + errText(err))
			}
			return flashMsg("interrupted")
		}
	case chatview.OpenLink:
		// rux:thread/ID[/SUB]: show that thread where the selection shows (the Chat blocks follow).
		ref := strings.TrimPrefix(a.Text, "rux:")
		if rest, ok := strings.CutPrefix(ref, "thread/"); ok {
			tid, _, _ := strings.Cut(rest, "/")
			m.ctx.State.Set("/selection/thread", tid)
			return tea.Batch(m.fetchEvents(tid), func() tea.Msg { return flashMsg("opened " + a.Text) })
		}
		return func() tea.Msg { return flashMsg("open " + a.Text + " in the web app") }
	case chatview.Quit: // ctrl+d or /quit in a chat: only ctrl+c closes the TUI
		return func() tea.Msg { return flashMsg("ctrl+c quits") }
	case chatview.Back:
		m.ctx.Blur()
		return m.syncFocus()
	}
	return nil
}

func (m *Model) panelKey(k tea.KeyMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		m.input.Blur()
		if strings.TrimSpace(m.input.Value()) == "" {
			m.panel = false
		}
		return nil
	case "tab":
		m.input.Blur()
		return nil
	case "enter":
		text := strings.TrimSpace(m.input.Value())
		switch text {
		case "":
			return nil
		case "/undo", "/redo":
			m.input.Reset()
			return m.move(text[1:])
		case "/new":
			m.input.Reset()
			m.convID, m.conv = "", authtui.DesignConv{}
			return nil
		}
		m.input.Reset()
		return m.ask(text)
	case "alt+enter", "ctrl+j":
		m.input.InsertString("\n")
		return nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(k)
	return cmd
}

// ask sends a request to the composer.
func (m *Model) ask(text string) tea.Cmd {
	if m.file != "" {
		m.panelErr = errFileMode.Error()
		return nil
	}
	if m.conv.Status == "composing" || m.sending {
		m.panelErr = "the composer is still working on your last request"
		return nil
	}
	m.sending, m.panelErr = true, ""
	m.conv.Turns = append(m.conv.Turns, authtui.DesignTurn{Role: "user", Text: text, At: time.Now()})
	m.conv.Status = "composing"
	conv, ws := m.convID, cmpOr(m.only, m.workspace().Name)
	if m.local {
		ws = ""
	}
	client := authtui.DesignClient{Kind: "terminal", Cols: m.w, Rows: m.h}
	return func() tea.Msg {
		id, err := m.api.Design(conv, text, ws, client)
		return designStarted{id, err}
	}
}

func (m *Model) move(op string) tea.Cmd {
	if m.file != "" {
		return func() tea.Msg { return flashMsg(errFileMode.Error()) }
	}
	return func() tea.Msg {
		st, err := m.api.MoveWorkspace(op, 0)
		if err != nil {
			return flashMsg(errText(err))
		}
		return wsMsg{st: st}
	}
}

// decide answers the question an agent asked: option n (1-based), or 0 to decline.
func (m *Model) decide(task string, d *authapi.Decision, n int) tea.Cmd {
	if n > len(d.Options) {
		return nil
	}
	opt, decline := "", n == 0
	if !decline {
		opt = d.Options[n-1].ID
	}
	return m.answer(task, d.ID, opt, decline)
}

// answer posts the answer to decision id of task: an option, or a decline.
func (m *Model) answer(task, id, opt string, decline bool) tea.Cmd {
	return func() tea.Msg {
		out, err := m.api.Decide(task, id, opt, decline)
		if err != nil {
			return flashMsg("not answered: " + errText(err))
		}
		return flashMsg(cmpOr(out.Result, "answered: "+cmpOr(out.Label, "declined")))
	}
}

// sample adds a live point for Pulse, at most one per 4 seconds.
func (m *Model) sample() {
	p := termui.LivePoint{}
	for _, t := range m.threads {
		if t.Archived {
			continue
		}
		switch t.Status {
		case "working", "running":
			p.Working++
		case "waiting":
			p.Waiting++
		}
	}
	if o := m.overview; o != nil {
		if len(o.Host.Load) > 0 {
			p.Load = o.Host.Load[0]
		}
		for _, g := range o.Guests {
			if g.Phase == "running" {
				p.Guests++
			}
		}
	}
	m.live = append(m.live, p)
	if len(m.live) > 180 {
		m.live = m.live[len(m.live)-180:]
	}
}

// actions does what elements asked for.
func (m *Model) actions(acts []termui.Action) tea.Cmd {
	var cmds []tea.Cmd
	for _, a := range acts {
		switch a.Name {
		case "api", "refresh": // sources.go
			cmds = append(cmds, m.dataAction(a))
		case "selectThread":
			if id, _ := a.Params["threadId"].(string); id != "" {
				cmds = append(cmds, m.fetchEvents(id))
			}
		case "startSession":
			agent, _ := a.Params["agent"].(string)
			text, _ := a.Params["text"].(string)
			project, _ := a.Params["project"].(string)
			key, _ := a.Params["key"].(string)
			cmds = append(cmds, func() tea.Msg {
				var id string
				var err error
				if agent == "lead" {
					id, err = m.api.StartLead(text)
				} else {
					id, err = m.api.CreateThread(authtui.CreateReq{Project: project, Prompt: text})
				}
				if err != nil {
					return flashMsg("not started: " + errText(err))
				}
				return sessionMsg{key, id}
			})
		case "answerDecision": // a Decision block's 1-9 / 0 (termui/signals.go)
			thread, _ := a.Params["thread"].(string)
			id, _ := a.Params["id"].(string)
			option, _ := a.Params["option"].(string)
			decline, _ := a.Params["decline"].(bool)
			if thread != "" && id != "" {
				cmds = append(cmds, m.answer(thread, id, option, decline))
			}
		case "restoreVersion":
			v := int(uispec.Num(a.Params["v"], 0))
			if v > 0 && m.file == "" {
				cmds = append(cmds, func() tea.Msg {
					st, err := m.api.MoveWorkspace("restore", v)
					if err != nil {
						return flashMsg(errText(err))
					}
					return wsMsg{st: st}
				})
			}
		case "askAgent":
			m.panel = true
			cmds = append(cmds, m.input.Focus())
			if p, _ := a.Params["prompt"].(string); strings.TrimSpace(p) != "" {
				cmds = append(cmds, m.ask(p))
			}
		case "applyThemePreset":
			name, _ := a.Params["preset"].(string)
			th, ok := m.ctx.ThemePresets()[name]
			if !ok {
				cmds = append(cmds, func() tea.Msg { return flashMsg("no theme preset " + name) })
				continue
			}
			cmds = append(cmds, m.change(fmt.Sprintf("Theme: %s", name), func(d *wsspec.Doc, i int) {
				if a.Params["scope"] == "app" {
					d.Theme = json.RawMessage(th)
					for j := range d.Workspaces {
						d.Workspaces[j].Theme = nil
					}
				} else {
					d.Workspaces[i].Theme = json.RawMessage(th)
				}
			}))
		case "openBlock":
			block, _ := a.Params["block"].(string)
			title, _ := a.Params["title"].(string)
			props, _ := a.Params["props"].(map[string]any)
			cmds = append(cmds, m.change("Opened "+cmpOr(title, block), func(d *wsspec.Doc, i int) {
				w := &d.Workspaces[i]
				id := strings.ToLower(block)
				for n := 2; w.Panels[id].Title != ""; n++ {
					id = fmt.Sprintf("%s%d", strings.ToLower(block), n)
				}
				if w.Panels == nil {
					w.Panels = map[string]wsspec.Panel{}
				}
				w.Panels[id] = wsspec.Panel{Title: cmpOr(title, block), Spec: wsspec.Spec{Root: "b", Elements: map[string]wsspec.Element{"b": {Type: block, Props: props}}}}
				w.Layout = wsspec.Layout{Split: "row", Sizes: []float64{70, 30}, Children: []wsspec.Layout{w.Layout, {Panel: id}}}
			}))
		default:
			if cmd, ok := m.routeAction(a); ok { // routes.go: navigate, openOverlay, closeOverlay
				cmds = append(cmds, cmd)
			}
		}
	}
	return tea.Batch(cmds...)
}

// change edits the workspace on screen and commits it as a new version by the person.
func (m *Model) change(label string, edit func(d *wsspec.Doc, active int)) tea.Cmd {
	b, _ := json.Marshal(m.doc)
	var d wsspec.Doc
	json.Unmarshal(b, &d)
	if len(d.Workspaces) == 0 {
		return nil
	}
	i := min(m.active, len(d.Workspaces)-1)
	if m.only != "" {
		if i = findWorkspace(d, m.only); i < 0 {
			return nil
		}
	}
	edit(&d, i)
	if m.file != "" {
		m.doc = d // a file's workspace changes here only; the file stays as it is
		return nil
	}
	m.doc, m.local = d, false
	out, _ := json.Marshal(d)
	return func() tea.Msg {
		st, err := m.api.CommitWorkspace(out, label)
		if err != nil {
			return flashMsg("not saved: " + errText(err))
		}
		st.Doc = out
		return wsMsg{st: st}
	}
}

// ---- data for the live blocks ----

type dataAdapter struct{ m *Model }

func (d dataAdapter) Threads() []authapi.ThreadSummary { return d.m.threads }
func (d dataAdapter) Projects() []termui.Project       { return d.m.projects }
func (d dataAdapter) Now() time.Time                   { return time.Now() }

// Read answers a data source's read from what sources.go fetched (termui.Reader).
func (d dataAdapter) Read(url string) (any, bool, string, time.Time) {
	f := d.m.src[url]
	if f == nil {
		return nil, false, "", time.Time{}
	}
	return f.data, f.loaded, f.err, f.at
}

func (d dataAdapter) Overview() *termui.Overview { d.m.want["overview"] = true; return d.m.overview }
func (d dataAdapter) Metrics() *termui.Metrics   { d.m.want["metrics"] = true; return d.m.metrics }
func (d dataAdapter) History() *termui.History   { d.m.want["history"] = true; return d.m.history }
func (d dataAdapter) Live() []termui.LivePoint {
	d.m.want["overview"] = true
	return d.m.live
}

func (d dataAdapter) Chat(id string, w, h int, focused bool) string {
	d.m.shown[id] = true
	cs := d.m.chat(id)
	cs.view.SetSize(w, h)
	if cs.dirty {
		cs.dirty = false
		raw, ts := make([]json.RawMessage, len(cs.events)), make([]int64, len(cs.events))
		for i, e := range cs.events {
			raw[i], ts[i] = e.Ev, e.TS
		}
		title := id
		for _, t := range d.m.threads {
			if t.ID == id {
				title = cmpOr(t.Title, id)
			}
		}
		cs.view.Set(chatview.Conv{Key: id, Snap: chatview.DecodeAt(raw, ts).Snapshot(cs.status), Header: title + " · " + cmpOr(cs.status, "…"),
			Placeholder: "Message the agent…", Left: "you", Where: id})
	}
	return cs.view.View()
}

// ---- view ----

func (m *Model) panelWidth() int {
	if m.w < 100 {
		return m.w
	}
	return min(max(m.w/3, 40), 60)
}

// render draws the workspace into the body's area and returns its lines.
func (m *Model) render() []string {
	bw, bh := m.w, m.h-2
	if m.panel && m.w >= 100 {
		bw = m.w - m.panelWidth()
	}
	if bw < 10 || bh < 3 {
		return nil
	}
	return m.drawWorkspace(bw, bh) // routes.go
}

// View draws the frame, with the agents' cursors over it (drive.go).
func (m *Model) View() string {
	if m.w == 0 {
		return ""
	}
	return driveView(m, m.frame())
}

// frame is the screen with its zones still marked: drive.go reads where things are from it.
func (m *Model) frame() string {
	if out, ok := homeView(m); ok {
		return systemView(m, out) // system.go: the palette, the keys, toasts
	}
	body := m.render()
	m.ctx.SettleFocus()
	if m.panel {
		pw := m.panelWidth()
		pane := m.designPanel(pw, m.h-2)
		if m.w < 100 {
			body = pane
		} else {
			for i := range body {
				body[i] += pane[i]
			}
		}
	}
	out := append([]string{m.topBar()}, body...)
	out = append(out, m.statusLine())
	if m.ctx.Paint {
		out = m.ctx.PaintLines(out, m.w)
	}
	return systemView(m, strings.Join(out, "\n"))
}

func (m *Model) topBar() string {
	t := m.ctx.Theme
	brand := lipgloss.NewStyle().Bold(true).Foreground(t.Accent).Render(" rux ") + lipgloss.NewStyle().Foreground(t.Muted).Render("next ")
	// Only the workspace on screen: no tabs. Others are a palette (ctrl+k) or the void (esc) away.
	var tabs []string
	if w := m.workspace(); w.Name != "" {
		tabs = append(tabs, lipgloss.NewStyle().Bold(true).Render(" "+w.Name+m.routeLabel(w)+" "))
	}
	right := "built-in workspace"
	if m.file != "" {
		right = filepath.Base(m.file)
	} else if !m.local {
		right = fmt.Sprintf("v%d", m.version)
	}
	right = lipgloss.NewStyle().Foreground(t.Muted).Render(right + " · ctrl+e design ")
	left := brand + strings.Join(tabs, "")
	gap := m.w - ansi.StringWidth(left) - ansi.StringWidth(right)
	if gap < 1 {
		return fitW(left, m.w)
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m *Model) statusLine() string {
	t := m.ctx.Theme
	muted := lipgloss.NewStyle().Foreground(t.Muted)
	if m.flash != "" && time.Since(m.flashAt) < 6*time.Second {
		return fitW(" "+lipgloss.NewStyle().Foreground(t.Accent).Render(m.flash), m.w)
	}
	hints := append([]string{"tab focus", "[ ] tabs"}, m.routeHints()...)
	if m.only == "" && m.file == "" {
		hints = append(hints, "esc the void", "ctrl+k palette")
	} else {
		hints = append(hints, "ctrl+k palette")
	}
	if m.canUndo {
		hints = append(hints, "ctrl+z undo")
	}
	if m.canRedo {
		hints = append(hints, "ctrl+y redo")
	}
	hints = append(hints, "ctrl+c quit")
	if m.ctx.Typing() {
		hints = []string{"enter send", "tab next", "esc back"}
	}
	s := " " + strings.Join(hints, " · ")
	if n := len(m.ctx.Problems); n > 0 {
		s += lipgloss.NewStyle().Foreground(t.Warning).Render(fmt.Sprintf("  ⚠ %d block(s) not shown", n))
	}
	return fitW(muted.Render(s), m.w)
}

// designPanel is the design chat: the conversation with the composer and a composer box.
func (m *Model) designPanel(w, h int) []string {
	t := m.ctx.Theme
	bold := lipgloss.NewStyle().Bold(true)
	muted := lipgloss.NewStyle().Foreground(t.Muted)
	acc := lipgloss.NewStyle().Foreground(t.Accent)
	iw := w - 4
	var lines []string
	lines = append(lines, acc.Render("✦ ")+bold.Render("Design this workspace"), muted.Render("The composer changes what's on screen; every change is a version (ctrl+z undoes)."), "")
	if len(m.conv.Turns) == 0 {
		for _, s := range []string{"a review workspace: threads, chat and details", "make it calm and dark with a green accent", "add a dashboard of my fleet and projects"} {
			lines = append(lines, muted.Render("· "+s))
		}
	}
	for _, turn := range m.conv.Turns {
		switch turn.Role {
		case "user":
			lines = append(lines, acc.Render("you"))
			lines = append(lines, wrapW(turn.Text, iw)...)
		default:
			lines = append(lines, acc.Render("composer")+muted.Render(versionNote(turn)))
			if turn.Error != "" {
				lines = append(lines, wrapW(lipgloss.NewStyle().Foreground(t.Danger).Render("✗ "+turn.Error), iw)...)
			} else {
				lines = append(lines, wrapW(turn.Text, iw)...)
			}
			for _, p := range turn.Problems {
				lines = append(lines, wrapW(muted.Render("  repaired: "+p), iw)...)
			}
		}
		lines = append(lines, "")
	}
	if m.conv.Status == "composing" {
		lines = append(lines, acc.Render("⠿ ")+muted.Render(cmpOr(m.conv.Phase, "composing")+"…"))
	}
	if m.panelErr != "" {
		lines = append(lines, lipgloss.NewStyle().Foreground(t.Danger).Render(m.panelErr))
	}
	inputH := 5
	room := h - 2 - inputH
	if len(lines) > room {
		lines = lines[len(lines)-room:]
	}
	for len(lines) < room {
		lines = append(lines, "")
	}
	m.input.SetWidth(iw)
	in := strings.Split(m.input.View(), "\n")
	lines = append(lines, muted.Render(strings.Repeat("─", iw)))
	lines = append(lines, in...)
	lines = append(lines, muted.Render("enter send · /undo /redo /new · esc close"))
	b := lipgloss.RoundedBorder()
	col := t.Border
	if m.input.Focused() {
		col = t.Accent
	}
	st := lipgloss.NewStyle().Foreground(col)
	out := []string{st.Render(b.TopLeft + strings.Repeat(b.Top, w-2) + b.TopRight)}
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		out = append(out, st.Render(b.Left)+" "+fitW(l, w-4)+" "+st.Render(b.Right))
	}
	return append(out, st.Render(b.BottomLeft+strings.Repeat(b.Bottom, w-2)+b.BottomRight))
}

func versionNote(t authtui.DesignTurn) string {
	if t.Version > 0 {
		return fmt.Sprintf(" · v%d, %s", t.Version, cmpOr(t.Scope, "workspace"))
	}
	return ""
}

func fitW(s string, w int) string {
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0))
}

func wrapW(s string, w int) []string {
	var out []string
	for _, p := range strings.Split(s, "\n") {
		out = append(out, strings.Split(ansi.Wrap(p, max(w, 8), ""), "\n")...)
	}
	return out
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// darkTerminal guesses whether the terminal's background is dark from COLORFGBG ("15;0" is light
// text on a dark background), and assumes dark without it. Asking the terminal (OSC 11) can stall
// startup for seconds on terminals that don't answer.
func darkTerminal(colorfgbg string) bool {
	parts := strings.Split(colorfgbg, ";")
	bg, err := strconv.Atoi(parts[len(parts)-1])
	if colorfgbg == "" || err != nil {
		return true
	}
	return bg != 7 && bg != 15 // light grey or white: a light terminal
}
