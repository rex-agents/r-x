package authtui

import (
	"context"
	"encoding/json"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/chatview"
	"github.com/rex-agents/r-x/internal/rux/transcript"
)

// `rux agent` is one conversation with an authority thread, full screen: the lead, a project's
// manager, a thread or a sub-agent (read-only). It's drawn by chatview, as the authority TUI's
// conversation is, and fed by the same API: the pack for the thread's status and sub-agents,
// its events, and the pack stream for what's new.

// Target is what `rux agent` talks to.
type Target struct {
	Lead bool // the authority's lead agent
	// Project is a project's manager (its id), named ProjectName.
	Project, ProjectName string
	// Thread is a thread's id; Sub one of its sub-agents (read-only).
	Thread, Sub string
}

// chatModel is the bubbletea model of `rux agent`.
type chatModel struct {
	c    *Client
	opts Options
	tg   Target
	chat *chatview.View
	w, h int

	pack     authapi.Pack
	havePack bool
	persona  authapi.Persona
	thread   string                   // the thread talked to, once known (the lead's or manager's, once started)
	sub      string                   // the sub-agent shown, "" for the thread
	events   map[string][]StoredEvent // by thread id, or id/sub
	fetched  map[string]bool
	pending  string // the first message to a lead or manager that isn't started yet
	starting bool
	err      string
	links    linkCache
	linkBack []linkStop    // the conversations agent links were opened from, latest last
	dec      decodedEvents // the shown conversation's events, decoded

	feed   chan tea.Msg
	cancel context.CancelFunc
}

type (
	chatStartedMsg struct {
		id  string
		err error
	}
	chatPollMsg struct{}
)

func newChat(c *Client, tg Target, o Options) *chatModel {
	zone.NewGlobal()
	return &chatModel{c: c, opts: o, tg: tg, chat: chatview.New(), thread: tg.Thread, sub: tg.Sub,
		events: map[string][]StoredEvent{}, fetched: map[string]bool{}, feed: make(chan tea.Msg, 256)}
}

// RunChat opens `rux agent` on the authority at baseURL.
func RunChat(baseURL string, tg Target, o Options) error {
	m := newChat(NewClient(baseURL), tg, o)
	_, err := runProgram(o, m)
	if m.cancel != nil {
		m.cancel()
	}
	return err
}

func (m *chatModel) Init() tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	go func() {
		for ctx.Err() == nil {
			_ = m.c.Stream(ctx, "/api/pack/stream", func(e SSE) { m.feed <- feedMsg{e} })
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}()
	return tea.Batch(m.fetchPack(), m.fetchPersona(), m.fetchTheme(), m.waitFeed(), m.chat.Init(), m.poll())
}

func (m *chatModel) waitFeed() tea.Cmd { return func() tea.Msg { return <-m.feed } }

func (m *chatModel) fetchPack() tea.Cmd {
	return func() tea.Msg {
		p, err := m.c.Pack()
		if err != nil {
			return errMsg{err}
		}
		return packMsg{p}
	}
}

func (m *chatModel) fetchPersona() tea.Cmd {
	return func() tea.Msg { p, err := m.c.Persona(); return personaMsg{p, err} }
}

func (m *chatModel) fetchTheme() tea.Cmd {
	return func() tea.Msg { t, err := m.c.Theme(); return themeMsg{t, err} }
}

// poll refetches a sub-agent's events now and then: the pack stream carries its parent's.
func (m *chatModel) poll() tea.Cmd {
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg { return chatPollMsg{} })
}

func (m *chatModel) slot() string {
	if m.sub != "" {
		return m.thread + "/" + m.sub
	}
	return m.thread
}

func (m *chatModel) fetchEvents() tea.Cmd {
	if m.thread == "" {
		return nil
	}
	id, sub, key := m.thread, m.sub, m.slot()
	m.fetched[key] = true
	return func() tea.Msg {
		var evs []StoredEvent
		var err error
		if sub != "" {
			evs, err = m.c.SubAgentEvents(id, sub, 200)
		} else {
			evs, err = m.c.ThreadEvents(id, 200)
		}
		if err != nil {
			return errMsg{err}
		}
		return eventsMsg{key, evs}
	}
}

// threadSummary is the thread talked to, from the pack.
func (m *chatModel) threadSummary() *authapi.ThreadSummary {
	if m.thread == "" {
		return nil
	}
	return findThread(m.pack, func(t *authapi.ThreadSummary) bool { return t.ID == m.thread })
}

// findThread is the first live thread of p that ok accepts, preferring the local authority's.
func findThread(p authapi.Pack, ok func(*authapi.ThreadSummary) bool) *authapi.ThreadSummary {
	var best *authapi.ThreadSummary
	for i := range p.Authorities {
		a := &p.Authorities[i]
		for j := range a.Threads {
			t := &a.Threads[j]
			if t.Status == "destroyed" || t.Archived || !ok(t) {
				continue
			}
			if best == nil || a.Local {
				best = t
			}
		}
	}
	return best
}

// resolve finds the lead's or the manager's thread in the pack, once it exists.
func (m *chatModel) resolve() tea.Cmd {
	// A lead or a project's manager can be replaced (its guest destroyed, a new one started, maybe on
	// another authority): follow the live one rather than stay on the dead thread.
	if m.thread != "" && m.havePack && (m.tg.Lead || m.tg.Project != "") && m.sub == "" {
		if cur := packThread(m.pack, m.thread); cur == nil || deadThread(cur) {
			if next := m.liveTarget(); next != nil && next.ID != m.thread {
				m.thread = next.ID
				return m.fetchEvents()
			}
		}
	}
	if m.thread != "" || !m.havePack {
		return nil
	}
	t := m.liveTarget()
	if t == nil {
		return nil
	}
	m.thread = t.ID
	return m.fetchEvents()
}

func (m *chatModel) source() convSource {
	s := convSource{lead: m.tg.Lead, project: m.tg.Project, projName: m.tg.ProjectName, brand: m.persona.Name,
		pending: m.pending, starting: m.starting, err: m.err, sub: m.sub}
	if m.persona.Mascot != nil && m.opts.Mascot != nil {
		mascot := m.persona.Mascot
		s.logo = func(p float64) string { return m.opts.Mascot(mascot, p) }
	} else if m.opts.Logo != nil {
		s.logo = m.opts.Logo
	}
	s.t = m.threadSummary()
	if s.t != nil {
		s.pending, s.starting, s.err = "", false, ""
		s.data = m.decoded()
		if s.project == "" {
			s.project = s.t.Project
		}
	} else if m.thread != "" {
		// Not in the pack (yet): show its events.
		s.t = &authapi.ThreadSummary{ID: m.thread, Status: "idle"}
		s.data = m.decoded()
	}
	return s
}

func (m *chatModel) repaint() {
	c := buildConv(m.source())
	c.Links = m.links.lookup(&m.pack)
	c.PRs = m.links.prLookup()
	c.Notice = authapi.UpdateNotice(m.pack) // the pack's cached statuses: no network here
	if n := authapi.HealthNotice(packThread(m.pack, m.thread)); n != "" {
		c.Notice = "▲ " + n // what keeps this conversation from working comes first
	} else if n := authapi.DiskNotice(m.pack); n != "" {
		c.Notice = "▲ " + n
	}
	m.chat.EscBack = len(m.linkBack) > 0
	m.chat.Set(c)
}

// Update handles msg, then asks the authority about agent links the transcript drew but doesn't know.
func (m *chatModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.links.handle(msg) {
		m.repaint()
		return m, m.links.fetchAll(m.c)
	}
	mm, cmd := m.update(msg)
	if f := m.links.fetchAll(m.c); f != nil {
		cmd = tea.Batch(cmd, f)
	}
	return mm, cmd
}

func (m *chatModel) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.chat.SetSize(m.w, m.h)
		m.repaint()
		return m, nil
	case packMsg:
		m.pack, m.havePack = msg.pack, true
		cmd := m.resolve()
		if m.thread != "" && !m.fetched[m.slot()] {
			cmd = tea.Batch(cmd, m.fetchEvents())
		}
		m.repaint()
		return m, cmd
	case personaMsg:
		if msg.err == nil {
			m.persona = msg.p
			m.repaint()
		}
		return m, nil
	case themeMsg:
		if msg.err == nil {
			transcript.ApplyTheme(msg.t)
			m.repaint()
		}
		return m, nil
	case feedMsg:
		return m, tea.Batch(m.waitFeed(), m.applyFeed(msg.ev))
	case eventsMsg:
		m.events[msg.id] = msg.evs
		m.repaint()
		return m, nil
	case errMsg:
		m.chat.Flash = errMessage(msg.err)
		return m, nil
	case sentMsg:
		if msg.err != nil {
			m.chat.Flash = "send failed: " + errMessage(msg.err)
		}
		return m, nil
	case chatStartedMsg:
		m.starting = false
		if msg.err != nil && m.thread != "" {
			m.chat.Flash = "send failed: " + errMessage(msg.err)
		} else if msg.err != nil {
			m.err = "it did not start: " + errMessage(msg.err)
			m.chat.SetValue(m.pending)
		} else if m.thread == "" && msg.id != "" {
			m.thread, m.pending = msg.id, ""
			m.repaint()
			return m, tea.Batch(m.fetchEvents(), m.fetchPack())
		}
		m.repaint()
		return m, nil
	case chatPollMsg:
		var cmd tea.Cmd
		if m.sub != "" {
			cmd = m.fetchEvents()
		}
		return m, tea.Batch(cmd, m.poll())
	case tea.MouseMsg:
		cmd, act := m.chat.Mouse(msg)
		return m, tea.Batch(cmd, m.do(act))
	case ShiftEnterMsg:
		m.chat.InsertNewline()
		return m, nil
	case tea.KeyMsg:
		cmd, act := m.chat.Key(msg)
		return m, tea.Batch(cmd, m.do(act))
	}
	if c := m.chat.Tick(msg); c != nil {
		return m, c
	}
	return m, m.chat.Update(msg)
}

// ShiftEnterMsg is what rux's keyboard filter sends for shift+enter, where the terminal reports
// it: a new line in the input.
type ShiftEnterMsg struct{}

// applyFeed takes a pack stream event: status changes and new events of what's shown.
func (m *chatModel) applyFeed(e SSE) tea.Cmd {
	var env struct {
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal([]byte(e.Data), &env) != nil {
		return nil
	}
	switch env.Type {
	case authapi.EventPack:
		var p authapi.Pack
		if json.Unmarshal(env.Data, &p) == nil {
			m.pack, m.havePack = p, true
			cmd := m.resolve()
			m.repaint()
			return cmd
		}
	case authapi.EventThreadStatus:
		var t authapi.ThreadSummary
		if json.Unmarshal(env.Data, &t) == nil {
			m.upsert(t)
			cmd := m.resolve()
			m.repaint()
			return cmd
		}
	case authapi.EventPersona:
		var p authapi.Persona
		if json.Unmarshal(env.Data, &p) == nil && p.Setup {
			m.persona = p
			m.repaint()
		}
	case authapi.EventTheme:
		var t authapi.ThemeInfo
		if json.Unmarshal(env.Data, &t) == nil {
			transcript.ApplyTheme(t)
			m.repaint()
		}
	case authapi.EventThreadEvent:
		var te authapi.ThreadEvent
		if json.Unmarshal(env.Data, &te) != nil {
			return nil
		}
		key := te.Thread
		if m.sub != "" && te.Thread == m.sub { // a local sub-agent is a thread of its own
			key = m.slot()
		}
		if key != m.slot() {
			return nil
		}
		if se, ok := decodeStored(te.Event); ok {
			m.events[key] = appendEvent(m.events[key], se)
			m.repaint()
		}
	}
	return nil
}

// upsert puts a thread's new summary in the pack.
func (m *chatModel) upsert(t authapi.ThreadSummary) {
	for i := range m.pack.Authorities {
		a := &m.pack.Authorities[i]
		for j := range a.Threads {
			if a.Threads[j].ID == t.ID {
				a.Threads[j] = t
				return
			}
		}
	}
	for i := range m.pack.Authorities {
		if a := &m.pack.Authorities[i]; a.Name == t.Authority {
			a.Threads = append(a.Threads, t)
			return
		}
	}
}

// do does what the view asks.
func (m *chatModel) do(a chatview.Action) tea.Cmd {
	switch a.Kind {
	case chatview.Quit:
		return tea.Quit
	case chatview.Back:
		if n := len(m.linkBack); n > 0 { // back to the conversation the link was in
			st := m.linkBack[n-1]
			m.linkBack = m.linkBack[:n-1]
			cmd := m.show(st.tg, st.thread, st.sub, "")
			m.chat.FocusLink(st.sel)
			return cmd
		}
		if m.sub != "" { // back to the thread from its sub-agent
			return m.selectSub("")
		}
		m.chat.Flash = "ctrl+c quits"
	case chatview.Interrupt:
		id := m.thread
		m.chat.Flash = "Interrupted"
		return func() tea.Msg { return sentMsg{m.c.Interrupt(id)} }
	case chatview.OpenLink:
		l, known := m.links.lookup(&m.pack)(a.Text)
		if why := openable(l, known); why != "" {
			m.chat.Flash = why
			return nil
		}
		m.linkBack = append(m.linkBack, linkStop{thread: m.thread, sub: m.sub, tg: m.tg, sel: a.Index})
		return m.show(Target{Thread: l.Thread, Sub: l.Sub}, l.Thread, l.Sub, linkQuote(m.chat, a.Index))
	case chatview.Send:
		if len(a.Files) > 0 && m.thread != "" { // attachments go to the conversation that's open (chatview.Conv.Attach)
			id, text, files := m.thread, a.Text, a.Files
			return func() tea.Msg { return sentMsg{m.c.SendFiles(id, text, files)} }
		}
		return m.send(a.Text)
	}
	return nil
}

func (m *chatModel) selectSub(sub string) tea.Cmd {
	m.sub = sub
	if sub == "" {
		m.chat.Focus()
	} else {
		m.chat.Blur()
	}
	m.repaint()
	if m.fetched[m.slot()] && sub == "" {
		return nil
	}
	return m.fetchEvents()
}

// send sends text: to the thread, or to the lead or manager, which starts it if need be.
func (m *chatModel) send(text string) tea.Cmd {
	lead, project := m.tg.Lead, m.tg.Project
	if m.thread == "" {
		if m.starting {
			return nil
		}
		m.pending, m.starting, m.err = text, true, ""
		m.repaint()
	}
	if !lead && project == "" {
		id := m.thread
		return func() tea.Msg { return sentMsg{m.c.Send(id, text)} }
	}
	// POST /api/lead and /api/projects/{id}/manager send to the live one, or start it.
	return func() tea.Msg {
		var id string
		var err error
		if lead {
			id, err = m.c.StartLead(text)
		} else {
			id, err = m.c.StartManager(project, text)
		}
		return chatStartedMsg{id, err}
	}
}

func (m *chatModel) View() string {
	if m.w == 0 {
		return ""
	}
	return zone.Scan(m.chat.View())
}

// show switches the view to another conversation (an agent link's, or back), marking the
// message quote names once it's there.
func (m *chatModel) show(tg Target, thread, sub, quote string) tea.Cmd {
	m.tg, m.thread, m.sub = tg, thread, sub
	m.pending, m.starting, m.err = "", false, ""
	m.chat.SetValue("")
	if sub == "" {
		m.chat.Focus()
	} else {
		m.chat.Blur()
	}
	m.repaint()
	m.chat.Highlight(quote)
	cmd := m.resolve()
	if m.thread != "" {
		cmd = tea.Batch(cmd, m.fetchEvents())
	}
	return cmd
}

// decodedEvents is a conversation's events as decoded last, and which events they were.
type decodedEvents struct {
	slot  string
	first *StoredEvent // the slice's first event: a refetch or a trim moves it
	n     int
	data  chatview.Data
}

// decoded is the shown conversation's events, decoded. They're decoded again only when they
// changed: every repaint (a pack update, any thread's status) used to decode them all.
func (m *chatModel) decoded() chatview.Data {
	evs := m.events[m.slot()]
	var first *StoredEvent
	if len(evs) > 0 {
		first = &evs[0]
	}
	if d := &m.dec; d.slot != m.slot() || d.first != first || d.n != len(evs) || first == nil {
		*d = decodedEvents{slot: m.slot(), first: first, n: len(evs), data: decodeThread(evs)}
	}
	return m.dec.data
}

// liveTarget is the lead's or the project's manager thread that's alive now, if any.
func (m *chatModel) liveTarget() *authapi.ThreadSummary {
	switch {
	case m.tg.Lead:
		return findThread(m.pack, func(t *authapi.ThreadSummary) bool { return t.Kind == "lead" })
	case m.tg.Project != "":
		return findThread(m.pack, func(t *authapi.ThreadSummary) bool { return t.Kind == "manager" && t.Project == m.tg.Project })
	}
	return nil
}

// packThread is the thread with id in p, live or not.
func packThread(p authapi.Pack, id string) *authapi.ThreadSummary {
	for i := range p.Authorities {
		for j := range p.Authorities[i].Threads {
			if t := &p.Authorities[i].Threads[j]; t.ID == id {
				return t
			}
		}
	}
	return nil
}
