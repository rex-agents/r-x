package termui

// AgentSession: a whole agent conversation as a block, the way Claude Code is one: a status line
// (who, what it's doing, its model and spend), the transcript with tool calls and inline
// widgets, a question the agent asked (request_decision) as an inline prompt, and a composer.
// LeadChat and NewThread are AgentSessions too (agent "lead", agent "new").
//
// agent is "lead", "project/NAME" (the project's manager), "thread/ID", or "new" (a composer
// that starts a thread on the first message). With no thread yet the block draws its own
// composer; the host starts the thread (action startSession) and records its id in state at
// /sessions/NODE, so the block follows it from then on.

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// WidgetBrief is what an AgentSession with widgets tells its agent, ahead of the first message.
const WidgetBrief = "You're talking to me in a terminal that draws json-render specs. When a table, chart, list of options or status is clearer than prose, " +
	"reply with a fenced ```json-render block holding {root, elements} made of /next catalog blocks (rux workspace --catalog lists them), " +
	"for example Metric, KeyValue, Chart, Callout, Badge, ListRow. Keep prose short around it."

// Chat and Conversation are conversations too (blocks_conversation.go): registered here, after
// blocks_live.go's older Chat (init runs in file-name order), so the kit draws them all.
func init() {
	for _, name := range []string{"AgentSession", "LeadChat", "NewThread", "Chat", "Conversation"} {
		register(name, block{render: renderSession, fill: true, focus: true, key: keySession})
	}
}

// sessionAgent is the block's agent: its agent prop, from its type for LeadChat and NewThread,
// from threadId for Chat and thread for Conversation ("selected" follows /selection/thread).
func sessionAgent(n *node) string {
	switch n.el.Type {
	case "LeadChat":
		return "lead"
	case "NewThread":
		return "new"
	case "Chat":
		if id := str(n.p, "threadId"); id != "" {
			return "thread/" + id
		}
		return "selected"
	case "Conversation":
		switch th := cmpOr(str(n.p, "thread"), "selected"); {
		case th == "selected" || th == "lead" || strings.HasPrefix(th, "project/") || strings.HasPrefix(th, "thread/"):
			return th
		default:
			return "thread/" + th
		}
	}
	return cmpOr(str(n.p, "agent"), "lead")
}

// sessionThread is the thread an AgentSession shows, or "" when it has none yet.
func (c *Ctx) sessionThread(n *node) string {
	agent := sessionAgent(n)
	if id := c.State.Str("/sessions/" + sessionKey(n)); id != "" {
		return id
	}
	if c.Data == nil {
		return ""
	}
	switch {
	case agent == "selected":
		return c.selected()
	case agent == "lead":
		for _, t := range c.Data.Threads() {
			if t.Kind == "lead" && !deadStatus(t.Status) {
				return t.ID
			}
		}
	case strings.HasPrefix(agent, "thread/"):
		return strings.TrimPrefix(agent, "thread/")
	case strings.HasPrefix(agent, "project/"):
		p := strings.TrimPrefix(agent, "project/")
		for _, t := range c.Data.Threads() {
			if t.Kind == "manager" && (t.Project == p || strings.HasSuffix(t.Project, "/"+p)) && !deadStatus(t.Status) {
				return t.ID
			}
		}
	}
	return ""
}

// sessionKey names a session in state: its node id, flattened.
func sessionKey(n *node) string { return strings.NewReplacer("/", ".", "~", ".").Replace(n.id) }

func deadStatus(s string) bool { return s == "destroyed" || s == "archived" }

func (c *Ctx) draftPath(n *node) string { return "/drafts/" + sessionKey(n) }

func renderSession(c *Ctx, n *node, w, h int) []string {
	agent := sessionAgent(n)
	id := c.sessionThread(n)
	focused := c.Focus == n.id
	// With the kit and the host's transcript: the library's conversation (blocks_conversation.go).
	if id != "" && c.Data != nil {
		o := convOptsOf(n)
		if o.header == "" || o.header == "auto" {
			o.header = "centered"
			if agent == "lead" {
				o.header = "lead"
			}
		}
		if lines, ok := c.kitConversation(n, id, o, w, h); ok {
			return lines
		}
	}
	// Before there's a conversation, the workspace's empty slot is what it shows (a session that
	// starts one keeps its composer under it: sessionIntro).
	if id == "" && (n.el.Type == "Chat" || agent == "selected") {
		if l, ok := c.slot(n, "empty", w, h); ok {
			return l
		}
	}
	// The older Chat: the host's chat view, as before.
	if n.el.Type == "Chat" {
		if id == "" {
			return []string{c.muted("Pick a thread to see its conversation.")}
		}
		if c.Data == nil {
			return []string{c.muted("(no connection)")}
		}
		return strings.Split(c.Data.Chat(id, w, h, focused), "\n")
	}
	if id == "" && agent == "selected" {
		return []string{c.muted("Pick a thread to see its conversation.")}
	}
	t, known := c.threadByID(id)
	who := agent
	switch {
	case agent == "lead":
		who = "lead"
	case agent == "new":
		who = "new thread"
	case known:
		who = cmpOr(t.Title, id)
	}
	// The status line: who, status, step, model, spend.
	// The mark by level (signals.go): ◉ the lead, ◆ a manager, else the thread's status glyph.
	level, status := LevelThread, StatusIdle
	switch {
	case known:
		level, status = ThreadLevel(t), ThreadStatus(t)
	case agent == "lead":
		level = LevelLead
	case strings.HasPrefix(agent, "project/"):
		level = LevelManager
	}
	head := c.AgentMark(level, status) + " " + c.bold(ansi.Truncate(who, max(w/2, 8), "…"))
	if known {
		head += " " + c.StatusBadge(status)
	}
	var right []string
	if known {
		right = nonEmpty(t.Model, money0(t.Cost))
	}
	out := []string{spread(head, c.muted(strings.Join(right, " · ")), w)}
	if known && t.Step != "" && t.Status == "working" {
		out = append(out, c.muted("  ⎿ "+ansi.Truncate(t.Step, w-4, "…")))
	}
	if l, ok := c.slot(n, "header", w, 4); ok {
		out = l
	}
	var dec []string
	if known && t.Decision != nil {
		dec = c.decision(t, w)
	}
	bodyH := h - len(out) - len(dec)
	if id == "" {
		out = append(out, c.sessionIntro(n, agent, w, bodyH)...)
		return append(out, dec...)
	}
	if c.Data == nil {
		return append(out, c.muted("(no connection)"))
	}
	if bodyH >= 3 {
		out = append(out, strings.Split(c.Data.Chat(id, w, bodyH, focused), "\n")...)
	}
	return append(out, dec...)
}

func money0(v float64) string {
	if v <= 0 {
		return ""
	}
	return money(v)
}

// sessionIntro is what a session with no thread yet shows: a line saying what sending does,
// the prompt it was given, and its own composer.
func (c *Ctx) sessionIntro(n *node, agent string, w, h int) []string {
	var out []string
	empty, designed := c.slot(n, "empty", w, max(h-2, 1))
	switch {
	case designed && (agent == "lead" || agent == "new"):
		out = empty
	case agent == "lead":
		out = append(out, "", c.muted("No lead yet. Your first message starts it."))
	case agent == "new":
		where := cmpOr(str(n.p, "project"), "a new thread")
		out = append(out, "", c.muted(fmt.Sprintf("Describe the work; enter starts %s.", where)))
	default:
		out = append(out, "", c.muted("No such agent yet: "+agent))
		return out
	}
	if p := str(n.p, "prompt"); p != "" && !designed {
		out = append(out, c.muted("  "+ansi.Truncate(p, w-2, "…")))
	}
	draft := c.State.Str(c.draftPath(n))
	shown := draft
	if shown == "" {
		shown = c.muted("Message…")
	}
	if c.Focus == n.id {
		shown += c.accent("▏")
	}
	for len(out) < h-2 {
		out = append(out, "")
	}
	bar := c.fg(c.Theme.Border).Render(strings.Repeat("─", max(w, 1)))
	if c.Focus == n.id {
		bar = c.accent(strings.Repeat("─", max(w, 1)))
	}
	return append(out, bar, "> "+ansi.Truncate(shown, w-2, "…"))
}

// decision draws the question a session's agent asked as the Decision card (signals.go).
func (c *Ctx) decision(t authapi.ThreadSummary, w int) []string {
	var projects []Project
	if c.Data != nil {
		projects = c.Data.Projects()
	}
	age := ""
	if c.Data != nil {
		age = DecisionAge(t.Decision, c.Data.Now())
	}
	return c.Decision(DecisionCard{Decision: t.Decision, Source: DecisionSource(t, projects), Age: age, Rule: true,
		Hint: "1-9 answer (with an empty composer) · 0 declines"}, w)
}

// SessionDecision is the decision waiting in the focused AgentSession, and its thread.
func (c *Ctx) SessionDecision() (string, *authapi.Decision) {
	n := c.nodes[c.Focus]
	if n == nil || !isSession(n.el.Type) {
		return "", nil
	}
	id := c.sessionThread(n)
	if t, ok := c.threadByID(id); ok && t.Decision != nil {
		return id, t.Decision
	}
	return "", nil
}

func isSession(t string) bool {
	return t == "AgentSession" || t == "LeadChat" || t == "NewThread" || t == "Chat" || t == "Conversation"
}

// keySession types into a session that has no thread yet; a session with a thread hands its
// keys to the host's chat view (ChatThread).
func keySession(c *Ctx, n *node, k string) (bool, []Action) {
	if c.sessionThread(n) != "" {
		// The host's chat view has no message cursor: shift+f10 is the context menu (or long
		// press) of the latest message, as the web's right click on one is.
		if k == "shift+f10" && (n.el.On["itemContextMenu"] != nil || n.el.On["itemLongPress"] != nil) {
			if row := c.latestMessage(n); row != nil {
				return c.itemKey(n, k, row)
			}
		}
		return false, nil
	}
	agent := sessionAgent(n)
	if agent != "lead" && agent != "new" {
		return false, nil
	}
	p := c.draftPath(n)
	val := c.State.Str(p)
	switch k {
	case "enter":
		text := strings.TrimSpace(val)
		if text == "" {
			return true, nil
		}
		if pr := str(n.p, "prompt"); pr != "" {
			text = pr + "\n\n" + text
		}
		if boolp(n.p, "widgets") || str(n.p, "widgets") != "" {
			text = WidgetBrief + "\n\n" + text
		}
		c.State.Set(p, "")
		return true, []Action{{Name: "startSession", Params: map[string]any{"agent": agent, "text": text, "project": str(n.p, "project"), "model": str(n.p, "model"), "key": sessionKey(n)}}}
	case "backspace":
		if val != "" {
			r := []rune(val)
			c.State.Set(p, string(r[:len(r)-1]))
		}
		return true, nil
	case "space":
		k = " "
	}
	if utf8.RuneCountInString(k) == 1 {
		c.State.Set(p, val+k)
		return true, nil
	}
	return false, nil
}
