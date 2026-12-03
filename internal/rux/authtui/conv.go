package authtui

import (
	"encoding/json"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/chatview"
	"github.com/rex-agents/r-x/internal/rux/transcript"
)

// The open conversation is drawn by chatview, the view `rux agent` uses too: this file turns
// the authority's threads and events into what it shows (convSource → chatview.Conv) and does
// what its keys ask.

// decodeThread decodes a thread's stored events for the transcript.
func decodeThread(evs []StoredEvent) chatview.Data {
	raw, ts := make([]json.RawMessage, len(evs)), make([]int64, len(evs))
	for i, se := range evs {
		raw[i], ts[i] = se.Ev, se.TS
	}
	return chatview.DecodeAt(raw, ts)
}

// convSource is everything a conversation's view is made from.
type convSource struct {
	t    *authapi.ThreadSummary // the thread; nil while a lead or manager isn't started
	sub  string                 // a sub-agent of t, shown read-only
	data chatview.Data          // t's (or sub's) decoded events

	// For a lead or manager with no thread yet: the first message once sent, whether it is
	// starting, and why it didn't.
	lead              bool
	project, projName string
	pending, err      string
	starting          bool

	brand string               // the authority's name
	logo  func(float64) string // its mascot; nil for none

	// here is the authority the TUI is attached to, and leader the pack's leader: a thread on
	// another authority is read-only here unless here leads the pack (docs/rux/quorum.md).
	here, leader string
}

// elsewhere is the authority t runs on when this TUI can only read it there: it isn't here, and
// here isn't the pack leader, which acts on any member's threads.
func (s convSource) elsewhere() string {
	if s.t == nil || s.t.Authority == "" || s.here == "" || s.t.Authority == s.here || s.leader == s.here {
		return ""
	}
	return s.t.Authority
}

// subOf is t's sub-agent id, or nil.
func subOf(t *authapi.ThreadSummary, id string) *authapi.SubAgentSummary {
	if t == nil {
		return nil
	}
	for i := range t.SubAgents {
		if t.SubAgents[i].ID == id {
			return &t.SubAgents[i]
		}
	}
	return nil
}

// role is what a thread is to the user: "lead", "manager", or its title.
func role(t *authapi.ThreadSummary) string {
	switch t.Kind {
	case "lead":
		return "lead"
	case "manager":
		return "manager"
	}
	return ansi.Truncate(cmpOr(t.Title, t.ID), 24, "…")
}

// buildConv is what chatview draws for s.
func buildConv(s convSource) chatview.Conv {
	t := s.t
	var c chatview.Conv
	status := ""
	switch {
	case t == nil && s.lead:
		c.Key = "lead"
	case t == nil:
		c.Key = "mgr:" + s.project
	case s.sub != "":
		c.Key = t.ID + "/" + s.sub
		status = "running"
		if sa := subOf(t, s.sub); sa != nil {
			status = sa.Status
		}
	default:
		c.Key = t.ID
		status = t.Status
	}
	c.Snap = s.data.Snapshot(status)
	if t == nil { // not started: what's been sent so far
		if s.pending != "" {
			c.Snap.Entries = append(c.Snap.Entries, harness.Entry{Kind: "user", From: "you", Text: s.pending})
		}
		if s.err != "" {
			c.Snap.Entries = append(c.Snap.Entries, harness.Entry{Kind: "error", Text: s.err})
		}
		c.Snap.Status = harness.Waiting
		if s.starting {
			c.Snap.Status, c.Snap.Detail = harness.Starting, "starting"
		}
		st := "not started"
		if s.starting {
			st = "starting"
		}
		c.Header = dot(st) + " " + stDim.Render(st)
	} else {
		st := status
		c.Header = dot(st) + " " + stDim.Render(t.Authority+" · "+st)
		if x := s.data.StatsLine(); x != "" && s.sub == "" {
			c.Header += stDim.Render(" · " + x)
		}
		c.Where = t.Authority
		if t.Guest != "" {
			c.Where += " · " + t.Guest
		}
	}
	// The composer's hint row: the harness, model and effort it runs (the defaults until it starts).
	c.Harness, c.Model, c.Effort = "claude code", "", ""
	if t != nil {
		c.Harness, c.Model, c.Effort = transcript.ComposerHarness(t.Engine, t.Model), t.Model, t.Effort
		if t.Account != "" {
			c.Harness += " · " + t.Account // its named model account, as the web app shows it
		}
	}
	lead := s.lead || (t != nil && t.Kind == "lead")
	mgr := !lead && (t == nil || t.Kind == "manager")
	name := cmpOr(s.brand, "your lead agent")
	switch {
	case s.sub != "":
		c.ReadOnly = true
		c.Placeholder = "a sub-agent's conversation · esc goes back"
		if sa := subOf(t, s.sub); sa != nil {
			c.Left = cmpOr(sa.Name, sa.ID) + stDim.Render(" on "+cmpOr(sa.Authority, t.Authority))
			if sa.Guest != "" {
				c.Where = cmpOr(sa.Authority, t.Authority) + " · " + sa.Guest
			}
		} else {
			c.Left = s.sub
		}
	case t != nil && t.Kind == authapi.LeadPastKind: // an earlier day's lead session: kept, read-only
		c.ReadOnly = true
		c.Placeholder = "an earlier day's lead session · today's lead takes messages"
		c.Left = stText.Render(cmpOr(s.brand, "lead")) + stDim.Render(" · an earlier day")
	case s.elsewhere() != "": // another authority's thread, and this one doesn't lead the pack
		where := s.elsewhere()
		c.ReadOnly = true
		c.Placeholder = "runs on " + where + " · read-only here: act on it on " + where
		if s.leader != "" && s.leader != where {
			c.Placeholder += " or on the pack leader, " + s.leader
		}
		c.Left = stText.Render(transcript.Truncate(cmpOr(t.Title, t.ID), 40)) + stDim.Render(" on "+where)
	case lead:
		c.Placeholder = "Talk to " + name
		c.Left = stText.Render(cmpOr(s.brand, "lead"))
	case mgr:
		c.Placeholder = "Tell the manager what to do"
		c.Left = stText.Render(cmpOr(s.projName, s.project) + " manager")
	case t != nil && len(t.Agents) > 0: // a task: its orchestrator, or one agent with @name
		c.Placeholder = "Message the orchestrator · @name text messages one agent"
		c.Left = stDim.Render("to ") + stAccent.Render("orchestrator") + stFaint.Render("  (@name: one agent)")
	case t != nil && t.Name != "" && t.Parent != "" && !t.Worker: // a task's agent (a manager's or the lead's thread is no agent)
		c.Placeholder = "Message " + t.Name + " · it reads it when its step ends"
		c.Left = stDim.Render("to ") + fg(engineColor(engineKind(t.Engine, t.Model))).Render(t.Name)
	default:
		c.Placeholder = "Message this thread"
		if t != nil {
			c.Left = stText.Render(transcript.Truncate(cmpOr(t.Title, t.ID), 40)) // who it's for
		}
	}
	if s.sub == "" && (lead || mgr) {
		w := &chatview.Welcome{Logo: s.logo}
		if lead {
			w.Title = "Welcome to " + cmpOr(s.brand, "rux")
			w.Lines = []string{"Your lead agent works across every project: it", "talks to their managers and starts work where", "it's needed. Say hello to start it."}
		} else {
			w.Title = cmpOr(s.projName, s.project) + "'s manager"
			w.Lines = []string{"This project has no manager yet. Tell it what", "to work on; it starts sub-agents for the work."}
			w.Rows = [][2]string{{"project", s.project}}
		}
		if t != nil {
			w.Rows = append(w.Rows, [2]string{"on", t.Authority})
		}
		c.Welcome = w
	}
	c.Attach = t != nil && !c.ReadOnly // files go with a message to a conversation that's started
	return c
}

// convSource is the open conversation's source.
func (m *Model) convSource() convSource {
	s := convSource{brand: m.persona.Name, logo: m.logoFn(), data: m.conv}
	if g := m.mgr; g != nil {
		s.lead, s.project, s.projName = g.lead, g.project, cmpOr(g.name, m.projectName(g.project))
		s.pending, s.err, s.starting = g.text, g.err, g.starting
		s.data = chatview.Data{}
		return s
	}
	s.t, s.sub = m.threadByID(m.convID), m.convSub
	s.leader = m.pack.Leader
	for _, a := range m.pack.Authorities {
		if a.Local {
			s.here = a.Name
		}
	}
	if s.t != nil {
		s.project, s.projName = s.t.Project, m.projectName(s.t.Project)
	}
	return s
}

// logoFn is the authority's logo, or nil when there's none.
func (m *Model) logoFn() func(float64) string {
	if !m.haveLogo() {
		return nil
	}
	return m.logo
}

func (m *Model) layoutConversation() {
	m.chat.SetSize(m.convW(), max(m.h-6, 5))
}

// convStatus is the status of the open thread, or of the open sub-agent.
func (m *Model) convStatus() string {
	t := m.threadByID(m.convID)
	if t == nil {
		return ""
	}
	if m.convSub != "" {
		if s := subOf(t, m.convSub); s != nil {
			return s.Status
		}
	}
	return t.Status
}

// working reports whether the open thread is running a turn, which esc interrupts.
func (m *Model) working() bool { return m.convSub == "" && m.convStatus() == "running" }

// refreshConversation decodes the open thread's events and draws them.
func (m *Model) refreshConversation() {
	if m.convID == "" {
		return
	}
	m.conv = decodeThread(m.events[m.convSlot()])
	m.repaint()
}

// repaint gives the view what it shows now.
func (m *Model) repaint() {
	if m.mgr == nil && m.convID == "" {
		return
	}
	c := buildConv(m.convSource())
	c.Links = m.links.lookup(&m.pack)
	c.PRs = m.links.prLookup()
	// While a task's block (or an agent's bar) has the keys, esc goes back: x interrupts.
	m.chat.EscBack = len(m.linkBack) > 0 || (m.roster.keys && m.openTask() != nil)
	m.chat.Set(c)
}

// doChat does what the conversation's keys and clicks ask.
func (m *Model) doChat(a chatview.Action) tea.Cmd {
	switch a.Kind {
	case chatview.Quit:
		m.Close()
		return tea.Quit
	case chatview.Back:
		if cmd, ok := m.linkReturn(); ok {
			return cmd
		}
		m.tab = tabPack
		if m.mgr != nil {
			m.mgr = nil
		}
		m.chat.Blur()
	case chatview.OpenLink:
		return m.openLink(a)
	case chatview.Interrupt:
		id := m.convID
		m.flash = "Interrupted " + id
		return func() tea.Msg { return sentMsg{m.c.Interrupt(id)} }
	case chatview.Send:
		text := a.Text
		if g := m.mgr; g != nil {
			if g.starting {
				return nil
			}
			g.text, g.starting, g.err = text, true, ""
			m.repaint()
			return func() tea.Msg {
				start := func() (string, error) { return m.c.StartManager(g.project, text) }
				if g.lead {
					start = func() (string, error) { return m.c.StartLead(text) }
				}
				id, err := start()
				return mgrStartedMsg{g, id, err}
			}
		}
		id, body, name, ok := routeAt(m.openTask(), m.convID, text)
		switch {
		case !ok:
			m.flash = "no agent named " + name + " in this task"
			m.chat.SetValue(text) // keep it, to fix the name
			return nil
		case body == "":
			m.flash = "type a message after @" + name
			m.chat.SetValue(text)
			return nil
		case name != "":
			m.flash = "sent to " + name
		}
		files := a.Files
		return func() tea.Msg { return sentMsg{m.c.SendFiles(id, body, files)} }
	}
	return nil
}

// oneLine is an entry as a single line, for the preview; empty for the kinds it skips.
func oneLine(e harness.Entry, w int) string {
	first := strings.Join(strings.Fields(e.Text), " ")
	switch e.Kind {
	case "user":
		if e.From != "you" {
			return stDim.Render(ansi.Truncate("◂ "+e.From+" "+first, w, "…"))
		}
		return stAccent.Render("❯ ") + stText.Render(ansi.Truncate(first, w-2, "…"))
	case "text":
		return stDim.Render("  " + ansi.Truncate(first, w-2, "…"))
	case "tool":
		d := lipgloss.NewStyle().Foreground(hGreen)
		if e.IsError {
			d = lipgloss.NewStyle().Foreground(hRed)
		}
		label := strings.Join(strings.Fields(e.Label), " ")
		return d.Render("● ") + stBold.Render(e.Tool) + " " + stDim.Render(ansi.Truncate(label, max(w-lipgloss.Width(e.Tool)-3, 4), "…"))
	case "error":
		return lipgloss.NewStyle().Foreground(hRed).Render("✗ " + ansi.Truncate(first, w-2, "…"))
	}
	return ""
}
