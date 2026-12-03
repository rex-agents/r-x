package authtui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/chatview"
)

// Update handles msg, then asks the authority about agent links the transcript drew but doesn't know.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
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

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.layoutConversation()
	case tickMsg:
		m.phase += 0.25
		if int(m.phase*4)%20 == 0 {
			m.shiftActivity()
		}
		return m, tea.Batch(tick(), m.dayTick())
	case packMsg:
		m.setPack(msg.pack)
		m.day.stale = true
		m.repaint()
		m.clamp()
		return m, tea.Batch(m.wantPreview(), m.adoptLead())
	case daysMsg:
		return m, m.onDays(msg)
	case dayMsg:
		if msg.err == nil {
			m.takeDay(msg.d)
		}
		return m, nil
	case leadSentMsg:
		return m, m.onLeadSent(msg)
	case viewSetMsg:
		if msg.err != nil { // the switch didn't stick: back to what the authority has
			m.flash = "view: " + errMessage(msg.err)
			return m, m.fetchPrefs()
		}
		m.applyPrefs(msg.p)
		return m, nil
	case settingsDoneMsg:
		m.settingsDone(msg)
		if msg.err != nil && msg.prefs != nil { // the switch didn't stick: back to what the authority has
			m.flash = "tree: " + errMessage(msg.err)
			return m, m.fetchPrefs()
		}
		return m, nil
	case themeMsg:
		if msg.err == nil {
			m.applyTheme(msg.t)
		}
		return m, nil
	case prefsMsg:
		if msg.err == nil { // an older authority has no prefs: the tree stays as it is
			m.applyPrefs(msg.p)
		}
		return m, nil
	case personaMsg:
		if msg.err == nil {
			m.persona = msg.p
			if !msg.p.Setup {
				m.setup = newSetup(m.c, m.opts, msg.p)
				return m, m.setup.Init()
			}
		}
	case setupNamedMsg, setupDrawnMsg, setupKeptMsg, setupTickMsg:
		if m.setup == nil {
			return m, nil
		}
		cmd := m.setup.update(msg)
		m.finishSetup()
		return m, cmd
	case projectsMsg:
		for _, p := range msg.ps {
			m.projects[p.ID] = p
		}
	case liveMsg:
		m.live = bool(msg)
		if m.live {
			m.since = m.opts.Now()
		}
		return m, m.waitFeed()
	case feedMsg:
		cmd := m.applyFeed(msg.ev)
		return m, tea.Batch(m.waitFeed(), m.wantPreview(), cmd)
	case errMsg:
		m.err = msg.err.Error()
	case eventsMsg:
		m.events[msg.id] = msg.evs
		if m.convSlot() == msg.id {
			m.refreshConversation()
		}
	case createdMsg:
		if msg.err != nil {
			m.flash = "new thread failed: " + msg.err.Error()
			return m, nil
		}
		m.flash = "thread created"
		cmds := []tea.Cmd{m.fetchPack()}
		if msg.id != "" {
			cmds = append(cmds, m.openThread(msg.id))
		}
		return m, tea.Batch(cmds...)
	case mgrStartedMsg:
		msg.mgr.starting = false
		if msg.err != nil {
			msg.mgr.err = "the manager did not start: " + msg.err.Error()
			if m.mgr == msg.mgr {
				m.chat.SetValue(msg.mgr.text)
				m.flash = msg.mgr.err
				m.repaint()
			}
			return m, nil
		}
		cmds := []tea.Cmd{m.fetchPack()}
		if m.mgr == msg.mgr && msg.id != "" {
			m.mgr = nil
			cmds = append(cmds, m.openThread(msg.id))
		}
		return m, tea.Batch(cmds...)
	case guestActMsg:
		if msg.err != nil {
			m.flash = "guest: " + errMessage(msg.err)
		} else {
			m.flash = msg.done
		}
		return m, m.fetchPack()
	case openedMsg:
		m.flash = msg.flash
		return m, nil
	case shellDoneMsg:
		if msg.err != nil {
			m.flash = "shell: " + errMessage(msg.err)
		} else {
			m.flash = ""
		}
	case sentMsg:
		if msg.err != nil {
			m.flash = "send failed: " + msg.err.Error()
		}
	case decidedMsg:
		m.flash = decidedText(msg)
		m.repaint()
	case spinner.TickMsg:
		c := m.chat.Tick(msg)
		if m.setup != nil {
			c = tea.Batch(c, m.setup.update(msg))
		}
		return m, c
	case chatview.LogoTick:
		return m, m.chat.Tick(msg)
	case reposMsg, dirsMsg, projectMsg:
		cmd, _ := m.projUpdate(msg)
		return m, cmd
	case monitorMsg, monitorTickMsg:
		return m, m.monitorUpdate(msg)
	case tea.MouseMsg:
		return m, m.mouse(msg)
	case tea.KeyMsg:
		return m.key(msg)
	}
	return m, nil
}

// wantPreview fetches the selected thread's events when we don't have them.
func (m *Model) wantPreview() tea.Cmd {
	id := m.previewThread()
	if id == "" {
		return nil
	}
	if _, ok := m.events[id]; ok {
		return nil
	}
	m.events[id] = []StoredEvent{} // mark as requested
	return m.fetchEvents(id, "")
}

func (m *Model) key(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	s := k.String()
	if s == "ctrl+c" {
		m.Close()
		return m, tea.Quit
	}
	m.flash = ""
	if m.setup != nil {
		return m.setupKey(k)
	}
	switch {
	case m.pform != nil:
		return m.projKey(k)
	case m.form != nil:
		return m.formKey(k)
	case m.help:
		m.help = false
		return m, nil
	case m.downAsk != nil:
		return m, m.downKey(s)
	case m.day.pick != nil && m.tab == tabPack:
		return m, m.pickKey(s)
	case m.day.pane != paneList && m.tab == tabPack && m.dailyOn() && m.docked():
		return m.paneKey(k)
	case m.tab == tabThread:
		return m.convKey(k)
	case m.dockFocus && m.docked():
		return m.dockKey(k)
	case m.tab == tabSettings && m.settingsEditing():
		return m.settingsKey(k)
	}
	switch s {
	case "q":
		m.Close()
		return m, tea.Quit
	case "?":
		m.help = true
	// MONITOR and SETTINGS open over the nav view like a thread does; esc goes back.
	case "m":
		if m.tab == tabPack {
			return m, m.openMonitor()
		}
	case ",":
		if m.tab == tabPack {
			m.tab = tabSettings
			return m, nil
		}
	case "a":
		m.archived = !m.archived
		m.clamp()
		m.fixDaySel()
	case "n":
		m.openForm()
		return m, textinput.Blink
	case "p":
		if m.tab == tabPack {
			return m, m.openProjForm()
		}
	case "esc":
		m.tab = tabPack
	}
	if m.tab == tabMonitor && !m.monCols {
		return m, m.dashboardKey(s)
	}
	if m.tab == tabMonitor {
		if s == "g" {
			m.monCols = false
			return m, nil
		}
		cmd := m.monitorKey(s)
		return m, cmd
	}
	if m.tab == tabSettings {
		return m.settingsKey(k)
	}
	if m.tab != tabPack {
		return m, nil
	}
	if s == "y" { // the list's filter: daily or all time
		m.openPick()
		return m, nil
	}
	if m.dailyOn() {
		if ok, cmd := m.dailyKey(s); ok {
			return m, cmd
		}
	}
	switch s {
	case "up", "k", "down", "j", "left", "h", "right", "l":
		m.panX, m.panY = 0, 0
	}
	switch s {
	case "up", "k":
		m.packUpDown(-1)
	case "down", "j":
		m.packUpDown(1)
	case "left", "h":
		m.packLeft()
	case "right", "l":
		m.packRight()
	case "v":
		m.packList = !m.packList
		m.dockFocus = false
		m.focus = min(m.focus, colThread) // the tree has no agent cards: their task's
	case "z":
		return m, m.toggleTree()
	case "f":
		if id := m.dockTarget(); m.docked() && id != "" {
			return m, m.openConv(id, "")
		}
	case "o", "O", "N": // the selected agent outside the TUI: as rux shows it (o) or in its own harness (O, N)
		native := s != "o"
		if m.opts.Simple {
			return m, m.simpleOpen(native)
		}
		if id := m.agentTarget(); id != "" && s != "N" {
			return m, m.openAgentPane(id, native)
		}
	case "enter":
		if m.opts.Simple { // no chat here: open it in a Rex pane or a terminal window
			return m, m.simpleOpen(false)
		}
		if m.docked() && m.dockTarget() != "" {
			return m, m.dockTalk()
		}
		n := m.current()
		switch {
		case n == nil:
		case n.th != nil:
			return m, m.openThread(n.th.ID)
		case n.kind == colProject && n.noMgr && !n.scratch:
			return m, m.openManagerConv(n, "")
		case n.kind == colLeader: // no lead agent yet: its empty conversation, where enter starts it
			m.mgr = &mgrConv{name: "lead", lead: true}
			m.convID, m.convSub, m.tab = "", "", tabThread
			m.chat.SetValue("")
			m.layoutConversation()
			m.repaint()
			return m, m.chat.Focus()
		case n.sub != nil:
			if t := m.selected(colThread); t != nil {
				return m, m.openConv(t.th.ID, n.sub.ID)
			}
		default: // scratch has no conversation of its own: step into its threads
			m.packRight()
		}
	default:
		// Typing on a project that has no manager starts one with what's typed.
		if n := m.current(); !m.opts.Simple && !m.dailyOn() && len(k.Runes) > 0 && m.focus == colProject && n != nil && n.noMgr && !n.scratch && !strings.ContainsRune("q?anvm,foONzy", k.Runes[0]) {
			return m, m.openManagerConv(n, string(k.Runes))
		}
	}
	return m, tea.Batch(m.wantPreview(), m.syncDock())
}

// monitorKey moves the MONITOR tab's cursor; enter on a guest opens its thread.
func (m *Model) monitorKey(s string) tea.Cmd {
	switch s {
	case "up", "k", "down", "j":
		d := 1
		if s == "up" || s == "k" {
			d = -1
		}
		if n := len(m.monitorColumn(m.mfocus)); n > 0 {
			m.msel[m.mfocus] = min(max(m.msel[m.mfocus]+d, 0), n-1)
		}
		switch m.mfocus {
		case mcClient: // the client's host is the one it connected through
			if c := m.mselected(mcClient); c != nil {
				for i, a := range m.pack.Authorities {
					if a.Name == c.client.Authority {
						m.msel[mcHost] = i
					}
				}
			}
			m.msel[mcGuest] = 0
		case mcHost:
			m.msel[mcGuest] = 0
		}
	case "left", "h":
		m.mfocus = max(m.mfocus-1, 0)
	case "right", "l":
		if m.mfocus+1 < numMCols && len(m.monitorColumn(m.mfocus+1)) > 0 {
			m.mfocus++
		}
	case "s", "d":
		return m.guestKey(s)
	case "enter":
		return m.shellKey()
	case "o":
		if n := m.mselected(m.mfocus); n != nil && n.guest != nil && n.guest.Thread != "" {
			return m.openThread(n.guest.Thread)
		}
	}
	m.clamp()
	return nil
}

func (m *Model) move(d int) {
	n := len(m.column(m.focus))
	if n == 0 {
		return
	}
	m.sel[m.focus] = min(max(m.sel[m.focus]+d, 0), n-1)
	// Children of a different parent start at the top.
	for c := m.focus + 1; c < numCols; c++ {
		m.sel[c] = 0
	}
	m.clamp()
}

// ---- conversation ----

func (m *Model) openThread(id string) tea.Cmd { return m.openConv(id, "") }

// openConv opens a thread's conversation, or one of its sub-agents' (read-only). In simple
// mode there's no chat: it says how to open one with rux agent.
func (m *Model) openConv(id, sub string) tea.Cmd {
	if m.opts.Simple {
		ref := id
		if sub != "" {
			ref += "/" + sub
		}
		return m.openOutside(ref, false)
	}
	m.convID, m.convSub, m.tab, m.mgr = id, sub, tabThread, nil
	m.chat.SetValue("")
	m.layoutConversation()
	m.refreshConversation()
	cmd := m.chat.Focus()
	if m.roster.keys = sub == "" && m.taskOf(id) != nil; m.roster.keys { // a task or an agent: its block has the keys
		m.roster.sel = 0
		if task := m.taskOf(id); task.ID != id {
			m.roster.sel = agentIndex(task, id) + 1
		}
		cmd = nil
		m.repaint()
	}
	if sub != "" || m.roster.keys {
		m.chat.Blur()
	}
	if sub == "" {
		cmd = tea.Batch(cmd, m.wakeSoon(id))
	}
	if len(m.events[m.convSlot()]) > 0 {
		return cmd
	}
	return tea.Batch(m.fetchEvents(id, sub), cmd)
}

// wakeSoon starts waking a sleeping thread as it's opened, so it's usually up by the time
// the message is typed.
func (m *Model) wakeSoon(id string) tea.Cmd {
	t := m.threadByID(id)
	if t == nil || (t.Status != "asleep" && t.Status != "sleeping") {
		return nil
	}
	return func() tea.Msg { m.c.Wake(id); return nil }
}

// convKey takes the open conversation's keys: tab goes back to the nav view without
// interrupting a working agent; the rest are chatview's (esc interrupts a working thread, or
// goes back).
func (m *Model) convKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if k.String() == "tab" {
		m.closeConv()
		return m, nil
	}
	if ok, cmd := m.agentKey(k); ok {
		return m, cmd
	}
	if k.String() == "ctrl+t" && m.convID != "" && m.convSub == "" { // this agent in its own harness, outside the TUI
		return m, m.openAgentPane(m.convID, true)
	}
	if k.String() == "esc" {
		m.repaint() // whether esc interrupts depends on the status now
	}
	cmd, act := m.chat.Key(k)
	return m, tea.Batch(cmd, m.doChat(act))
}

// mouse opens a tool call that's clicked, and scrolls the open conversation with the wheel.
func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	if m.form != nil || m.pform != nil || m.help || m.setup != nil {
		return nil
	}
	if m.tab == tabPack {
		return m.packMouse(msg)
	}
	if m.tab == tabMonitor && !m.monCols {
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.monScroll -= 3
		case tea.MouseButtonWheelDown:
			m.monScroll += 3
		}
		return nil
	}
	if m.tab != tabThread {
		return nil
	}
	return m.convMouse(msg)
}

// convMouse is the conversation's mouse: the crumbs, then chatview's clicks and wheel.
func (m *Model) convMouse(msg tea.MouseMsg) tea.Cmd {
	if msg.Action == tea.MouseActionRelease && msg.Button == tea.MouseButtonLeft {
		for id, f := range m.zones {
			if zone.Get(id).InBounds(msg) {
				f()
				return nil
			}
		}
	}
	cmd, act := m.chat.Mouse(msg)
	return tea.Batch(cmd, m.doChat(act))
}

// ---- new thread ----

func (m *Model) openForm() {
	in := textinput.New()
	in.Prompt = "❯ "
	in.Placeholder = "what should the thread do?"
	in.Focus()
	f := &newForm{prompt: in, choices: []string{"auto (the leader places it)"}}
	for _, a := range m.pack.Authorities {
		f.choices = append(f.choices, a.Name)
	}
	if m.dailyOn() {
		if pid, ok := m.dayProject(); ok && pid != "" {
			f.project, f.projLabel = pid, m.projectName(pid)
		}
	} else if n := m.selected(colProject); n != nil {
		f.project, f.projLabel = n.project, n.name
	}
	m.form = f
}

// openManagerConv opens the conversation with a project's manager, which has no thread yet;
// seed goes into the input.
func (m *Model) openManagerConv(n *node, seed string) tea.Cmd {
	m.mgr = &mgrConv{project: n.project, name: n.name}
	m.convID, m.convSub, m.tab = "", "", tabThread
	m.chat.SetValue(seed)
	m.layoutConversation()
	m.repaint()
	return m.chat.Focus()
}

func (m *Model) formKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	f := m.form
	switch k.String() {
	case "esc":
		m.form = nil
		return m, nil
	case "tab", "down":
		f.field = (f.field + 1) % 3
		f.syncFocus()
		return m, nil
	case "shift+tab", "up":
		f.field = (f.field + 2) % 3
		f.syncFocus()
		return m, nil
	case "ctrl+l":
		f.local = !f.local
		return m, nil
	case "enter":
		prompt := trim(f.prompt.Value())
		if prompt == "" {
			m.flash = "type a prompt first"
			return m, nil
		}
		req := CreateReq{Project: f.project, Prompt: prompt, Placement: authapi.Placement{Local: f.local}}
		if f.auth > 0 {
			req.Placement.Authority = f.choices[f.auth]
		}
		m.form = nil
		return m, func() tea.Msg {
			id, err := m.c.CreateThread(req)
			return createdMsg{id, err}
		}
	}
	switch f.field {
	case 0:
		var cmd tea.Cmd
		f.prompt, cmd = f.prompt.Update(k)
		return m, cmd
	case 1:
		switch k.String() {
		case "left", "right", " ", "h", "l":
			f.local = !f.local
		}
	case 2:
		switch k.String() {
		case "left", "h":
			f.auth = (f.auth + len(f.choices) - 1) % len(f.choices)
		case "right", "l", " ":
			f.auth = (f.auth + 1) % len(f.choices)
		}
	}
	return m, nil
}

func (f *newForm) syncFocus() {
	if f.field == 0 {
		f.prompt.Focus()
	} else {
		f.prompt.Blur()
	}
}

func uptime(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
}

var _ = strings.TrimSpace

func durMs(ms int64) time.Duration { return time.Duration(ms) * time.Millisecond }
