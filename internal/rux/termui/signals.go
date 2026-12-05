package termui

// Signals in the terminal: the four agent levels, the six statuses and the one Decision
// treatment, drawn with single-width glyphs (docs/design/agentic-os-homescreen/Signals.dc.html
// and TUIKit.dc.html). The web's twin is web/src/ds/signals.tsx (rules in signalsModel.ts).
//
//	◉ lead   ◆ manager   ● thread (its status glyph)   ◦ sub-agent
//	· provisioning   ● working   ○ idle   ? waiting (for you)   ✕ failed   ✓ done
//
// Status is never color alone: each has its own glyph, and badges add the word. Colors are the
// theme's signal roles, Theme.Agent and Theme.Needs (theme.go).
//
// For other blocks and hosts:
//
//	ThreadStatus(t), ThreadLevel(t), StatusOf("running")   API data to a Status or a Level
//	c.AgentMark(level, status)                              the colored mark
//	c.StatusGlyph(status), c.StatusBadge(status)            glyph; glyph and word
//	c.Decision(DecisionCard{...}, w)                        the Decision card's lines
//	DecisionKey(key, d)                                     what "1"-"9" / "0" answer
//
// The catalog blocks AgentMark, StatusBadge and Decision (web/src/render/catalogSignals.ts) are
// registered here. A live Decision answers through the host: its keys return the action
// answerDecision {thread, id, option, decline}, which tui-next posts like a session's answer.

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// Level is an agent's place in the hierarchy.
type Level string

const (
	LevelLead     Level = "lead"
	LevelManager  Level = "manager"
	LevelThread   Level = "thread"
	LevelSubAgent Level = "subagent"
)

// Levels are the levels, top down.
var Levels = []Level{LevelLead, LevelManager, LevelThread, LevelSubAgent}

// Status is what a thread is doing, as signals show it.
type Status string

const (
	StatusProvisioning Status = "provisioning"
	StatusWorking      Status = "working"
	StatusIdle         Status = "idle"
	StatusWaiting      Status = "waiting" // for you: a decision or a question
	StatusFailed       Status = "failed"
	StatusDone         Status = "done"
)

// Statuses are the six statuses, in the canvas's order.
var Statuses = []Status{StatusProvisioning, StatusWorking, StatusIdle, StatusWaiting, StatusFailed, StatusDone}

var levelLook = map[Level]struct{ glyph, label string }{
	LevelLead: {"◉", "lead"}, LevelManager: {"◆", "manager"}, LevelThread: {"●", "thread"}, LevelSubAgent: {"◦", "sub-agent"},
}

var statusLook = map[Status]struct{ glyph, label, tone string }{
	StatusProvisioning: {"·", "provisioning", "muted"},
	StatusWorking:      {"●", "working", "agent"},
	StatusIdle:         {"○", "idle", "muted"},
	StatusWaiting:      {"?", "waiting", "needs"},
	StatusFailed:       {"✕", "failed", "danger"},
	StatusDone:         {"✓", "done", "muted"},
}

// Glyph is the level's terminal glyph.
func (l Level) Glyph() string { return levelLook[l].glyph }

// Label is the level's name: lead, manager, thread, sub-agent.
func (l Level) Label() string { return levelLook[l].label }

// Glyph is the status's terminal glyph.
func (s Status) Glyph() string { return statusLook[s].glyph }

// Word is the status's word (waiting, not "waiting for you": terminal rows are narrow).
func (s Status) Word() string { return statusLook[s].label }

// Tone is the theme role the status draws in (agent, needs, danger, muted; Theme.Tone).
func (s Status) Tone() string { return statusLook[s].tone }

// StatusOf maps a raw thread status ("running", "asleep", "lost", …) to a Status.
func StatusOf(raw string) Status {
	switch strings.ToLower(raw) {
	case "done", "finished", "complete", "completed", "archived", "destroyed", "destroying", "removed", "stopped", "exited":
		return StatusDone
	case "waiting", "blocked":
		return StatusWaiting
	case "failed", "lost", "error":
		return StatusFailed
	case "provisioning", "starting", "waking", "creating", "queued", "pending":
		return StatusProvisioning
	case "running", "working", "native", "busy":
		return StatusWorking
	}
	return StatusIdle
}

// ThreadStatus is the status a thread shows: a decision or a question waiting outranks what it's
// doing (it can't go on without you); archived threads are done.
func ThreadStatus(t authapi.ThreadSummary) Status {
	s := StatusOf(t.Status)
	switch {
	case t.Archived || s == StatusDone:
		return StatusDone
	case t.Decision != nil || t.NeedsInput:
		return StatusWaiting
	}
	return s
}

// ThreadLevel is a thread's level: kind lead or manager, a sub-agent when another thread started
// it (a parent, or a task's named agent), else a thread.
func ThreadLevel(t authapi.ThreadSummary) Level {
	switch {
	case t.Kind == "lead":
		return LevelLead
	case t.Kind == "manager":
		return LevelManager
	case t.Parent != "" || t.Name != "":
		return LevelSubAgent
	}
	return LevelThread
}

// StatusGlyph is the status's glyph in its color.
func (c *Ctx) StatusGlyph(s Status) string {
	if _, ok := statusLook[s]; !ok {
		s = StatusIdle
	}
	return c.fg(c.Theme.Tone(s.Tone())).Render(s.Glyph())
}

// StatusBadge is the glyph and the word: "? waiting".
func (c *Ctx) StatusBadge(s Status) string {
	if _, ok := statusLook[s]; !ok {
		s = StatusIdle
	}
	return c.StatusGlyph(s) + " " + s.Word()
}

// AgentMark is an agent's mark: ◉ lead (bold), ◆ manager, a thread's status glyph, ◦ a sub-agent
// (in the color of a waiting or failed status, else muted).
func (c *Ctx) AgentMark(l Level, s Status) string {
	switch l {
	case LevelLead:
		return c.fg(c.Theme.Agent).Bold(true).Render("◉")
	case LevelManager:
		return c.fg(c.Theme.Agent).Render("◆")
	case LevelSubAgent:
		col := c.Theme.Muted
		if s == StatusWaiting || s == StatusFailed {
			col = c.Theme.Tone(s.Tone())
		}
		return c.fg(col).Render("◦")
	}
	return c.StatusGlyph(s)
}

// ---- Decision ----

// DecisionCard is what the Decision card draws.
type DecisionCard struct {
	Decision *authapi.Decision
	Source   string // who asks: "rox-macos manager", "lead", a thread's title
	Age      string // how long it has waited: "3d" (DecisionAge)
	Decline  string // the 0 option's label; "Not now" when empty
	Hint     string // the key hint at the bottom; "1-N answer · 0 declines" when empty
	Answered string // what the answer did; replaces the options
	Rule     bool   // a --needs rule above it (when it sits under other content)
	// Variant is the frame (web/src/ds/signals.tsx DecisionVariant): "card" (or ""), "inline"
	// (in a conversation), "row" (a one-line notice), "permission" (a tool asking to run) or
	// "tv". Today every variant draws the card; stream D fills them in.
	Variant string
	// Body is drawn between the question and the options, already styled and at most w wide: a
	// suggested edit's diff, a permission's tool and arguments.
	Body []string
}

// DecisionVariants are the Variant values.
var DecisionVariants = []string{"card", "inline", "row", "permission", "tv"}

// DecisionFootnote is the card's promise: an option may open a PR, but nothing merges.
const DecisionFootnote = "opening a PR is safe · nothing merges"

// DecisionAge is how long a decision has waited, "3d", from its created time.
func DecisionAge(d *authapi.Decision, now time.Time) string {
	if d == nil {
		return ""
	}
	return ago(now, d.Created)
}

// DecisionSource names who asks: "lead", "<project> manager", or the thread's title.
func DecisionSource(t authapi.ThreadSummary, projects []Project) string {
	switch t.Kind {
	case "lead":
		return "lead"
	case "manager":
		name := t.Project
		for _, p := range projects {
			if p.ID == t.Project && p.Name != "" {
				name = p.Name
			}
		}
		if name == "" {
			return "manager"
		}
		return name + " manager"
	}
	return cmpOr(strings.Join(strings.Fields(t.Title), " "), t.Project)
}

// DecisionKey is what a key answers: "1"-"9" an option that exists (its id), "0" declines.
func DecisionKey(k string, d *authapi.Decision) (option string, decline, ok bool) {
	if d == nil || len(k) != 1 || k[0] < '0' || k[0] > '9' {
		return "", false, false
	}
	n := int(k[0] - '0')
	if n == 0 {
		return "", true, true
	}
	if n > len(d.Options) {
		return "", false, false
	}
	return d.Options[n-1].ID, false, true
}

// Decision draws the one decision treatment: "? Decision · source · age", the question, the
// options numbered 1-9 (the suggested one, else the first, highlighted), 0 to decline, and the
// footnote with the keys.
func (c *Ctx) Decision(dc DecisionCard, w int) []string {
	d := dc.Decision
	if d == nil {
		return nil
	}
	w = max(w, 12)
	needs := c.fg(c.Theme.Needs)
	var out []string
	if dc.Rule {
		out = append(out, needs.Render(strings.Repeat("─", w)))
	}
	head := needs.Render("?") + " " + c.bold("Decision")
	if meta := strings.Join(nonEmpty(dc.Source, dc.Age), " · "); meta != "" {
		head += " " + c.muted("· "+meta)
	}
	out = append(out, ansi.Truncate(head, w, "…"))
	out = append(out, wrap(c.bold(d.Question), w)...)
	for _, l := range dc.Body {
		out = append(out, ansi.Truncate(l, w, "…"))
	}
	if dc.Answered != "" {
		return append(out, wrap(c.muted(dc.Answered), w)...)
	}
	primary := 0
	for i, o := range d.Options {
		if o.ID == d.Default && i < 9 {
			primary = i
		}
	}
	chip := func(k string, hi bool) string {
		st := lipgloss.NewStyle().Bold(true)
		if hi {
			st = st.Reverse(true)
		}
		return st.Render(" " + k + " ")
	}
	n := min(len(d.Options), 9)
	for i := 0; i < n; i++ {
		o := d.Options[i]
		label := o.Label
		if o.ID == d.Default {
			label += c.muted(" (suggested)")
		}
		if o.Action != nil && o.Action.Type == "open_pr" {
			label += c.muted(" · opens a PR")
		}
		out = append(out, "  "+chip(fmt.Sprint(i+1), i == primary)+" "+ansi.Truncate(label, w-6, "…"))
	}
	if extra := len(d.Options) - n; extra > 0 {
		out = append(out, c.muted(fmt.Sprintf("  (%d more in the conversation)", extra)))
	}
	out = append(out, "  "+chip("0", false)+" "+c.muted(cmpOr(dc.Decline, "Not now")))
	hint := dc.Hint
	if hint == "" {
		keys := "1"
		if n > 1 {
			keys = fmt.Sprintf("1-%d", n)
		}
		hint = keys + " answer · 0 declines"
	}
	return append(out, c.muted(ansi.Truncate(DecisionFootnote+" · "+hint, w, "…")))
}

// ---- The catalog blocks ----

func init() {
	register("AgentMark", block{render: renderAgentMark})
	register("StatusBadge", block{render: renderStatusBadge})
	// typing: while focused, digits answer it instead of switching workspaces.
	register("Decision", block{render: renderDecision, focus: true, typing: true, key: keyDecision})
}

// liveThread is the thread a block's thread prop names ("selected" or omitted: the selection).
func (c *Ctx) liveThread(p map[string]any) (authapi.ThreadSummary, bool) {
	id := str(p, "thread")
	if id == "" || id == "selected" {
		id = c.selected()
	}
	if id == "" {
		return authapi.ThreadSummary{}, false
	}
	return c.threadByID(id)
}

func renderStatusBadge(c *Ctx, n *node, w, h int) []string {
	s := Status(str(n.p, "status"))
	if _, ok := statusLook[s]; !ok {
		s = StatusIdle
		if t, ok := c.liveThread(n.p); ok {
			s = ThreadStatus(t)
		}
	}
	if boolp(n.p, "compact") {
		return []string{c.StatusGlyph(s)}
	}
	if l := str(n.p, "label"); l != "" {
		return []string{ansi.Truncate(c.StatusGlyph(s)+" "+l, w, "…")}
	}
	return []string{c.StatusBadge(s)}
}

func renderAgentMark(c *Ctx, n *node, w, h int) []string {
	l, s := Level(str(n.p, "level")), Status(str(n.p, "status"))
	label := str(n.p, "label")
	if t, ok := c.liveThread(n.p); ok && str(n.p, "thread") != "" {
		if _, known := levelLook[l]; !known {
			l = ThreadLevel(t)
		}
		if _, known := statusLook[s]; !known {
			s = ThreadStatus(t)
		}
		if label == "" {
			label = cmpOr(t.Title, t.ID)
			if l == LevelManager {
				label = cmpOr(t.Project, label)
			}
		}
	}
	if _, ok := levelLook[l]; !ok {
		l = LevelThread
	}
	if _, ok := statusLook[s]; !ok {
		s = StatusIdle
	}
	line := c.AgentMark(l, s)
	if label != "" {
		line += " " + c.bold(label)
	}
	if d := str(n.p, "detail"); d != "" {
		line += "  " + c.muted(d)
	}
	return []string{ansi.Truncate(line, w, "…")}
}

// decisionOf is the decision a Decision block shows: its own (question and options), or a live
// thread's (thread: an id, "selected" or omitted, or "next", the oldest waiting anywhere).
func (c *Ctx) decisionOf(n *node) (dc DecisionCard, thread string) {
	if q := str(n.p, "question"); q != "" {
		d := &authapi.Decision{ID: "static", Question: q}
		opts, _ := n.p["options"].([]any)
		for i, o := range opts {
			m, _ := o.(map[string]any)
			d.Options = append(d.Options, authapi.DecisionOption{ID: fmt.Sprint(i + 1), Label: str(m, "label"), Detail: str(m, "detail")})
		}
		return DecisionCard{Decision: d, Source: str(n.p, "source"), Age: str(n.p, "age"), Decline: str(n.p, "declineLabel"),
			Answered: c.State.Str("/decisions/" + sessionKey(n))}, ""
	}
	var t authapi.ThreadSummary
	var ok bool
	if str(n.p, "thread") == "next" {
		t, ok = c.nextDecision()
	} else {
		t, ok = c.liveThread(n.p)
	}
	if !ok || t.Decision == nil {
		return DecisionCard{}, ""
	}
	var projects []Project
	now := time.Now()
	if c.Data != nil {
		projects, now = c.Data.Projects(), c.Data.Now()
	}
	return DecisionCard{Decision: t.Decision, Source: DecisionSource(t, projects), Age: DecisionAge(t.Decision, now)}, t.ID
}

// nextDecision is the thread whose decision has waited longest.
func (c *Ctx) nextDecision() (authapi.ThreadSummary, bool) {
	if c.Data == nil {
		return authapi.ThreadSummary{}, false
	}
	var best authapi.ThreadSummary
	found := false
	for _, t := range c.Data.Threads() {
		if t.Decision == nil || t.Archived {
			continue
		}
		// Oldest first; a decision with no time sorts last.
		if !found || (t.Decision.Created != "" && (best.Decision.Created == "" || t.Decision.Created < best.Decision.Created)) {
			best, found = t, true
		}
	}
	return best, found
}

func renderDecision(c *Ctx, n *node, w, h int) []string {
	dc, _ := c.decisionOf(n)
	if dc.Decision == nil {
		return []string{c.muted("Nothing is waiting for you.")}
	}
	return c.Decision(dc, w)
}

// keyDecision answers with 1-9 or 0: a live decision through the host (answerDecision), a static
// one by running the option's action (or on.decline).
func keyDecision(c *Ctx, n *node, k string) (bool, []Action) {
	dc, thread := c.decisionOf(n)
	if dc.Decision == nil || dc.Answered != "" {
		return false, nil
	}
	option, decline, ok := DecisionKey(k, dc.Decision)
	if !ok {
		return false, nil
	}
	if thread != "" {
		return true, []Action{{Name: "answerDecision", Params: map[string]any{"thread": thread, "id": dc.Decision.ID, "option": option, "decline": decline}}}
	}
	path := "/decisions/" + sessionKey(n)
	if decline {
		c.State.Set(path, "declined")
		return true, c.fire(n, "decline")
	}
	i := int(k[0] - '1')
	c.State.Set(path, "answered: "+dc.Decision.Options[i].Label)
	opts, _ := n.p["options"].([]any)
	m, _ := opts[i].(map[string]any)
	var acts []Action
	if b, ok := m["action"].(map[string]any); ok {
		if name, _ := b["action"].(string); name != "" {
			params, _ := c.State.Resolve(b["params"]).(map[string]any)
			acts = append(acts, Action{Name: name, Params: params})
		}
	}
	return true, append(acts, c.fire(n, "answer")...)
}
