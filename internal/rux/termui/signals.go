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
// answerDecision {thread, id, option, decline}, which the terminal UI posts like a session's answer.

import (
	"fmt"
	"regexp"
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
	Decline  string // the 0 option's label; "Not now" when empty ("Deny" for a permission)
	Hint     string // keys added after the footnote ("esc later"); none when empty
	Answered string // what the answer did; replaces the options
	Rule     bool   // a --needs rule above it, and no blank lines (it sits under other content)
	// Variant is the frame (web/src/ds/signals.tsx DecisionVariant): "card" (or ""), "inline"
	// (in a conversation: the options on one row), "row" (a one-line notice), "permission" (a
	// tool asking to run: TUIKit 16's warning box) or "tv" (the card: the terminal has no
	// 10-foot form).
	Variant string
	// Body is drawn between the question and the options, already styled and at most w wide: a
	// suggested edit's diff, a permission's extra detail.
	Body []string
	// A permission's request: the tool, its arguments and what it does (drawn in --needs).
	Tool string
	Args []DecisionArg
	Risk string
	// Slots draws a workspace's parts of the card (the catalog Decision's slots); nil, or ok
	// false, draws the default.
	Slots DecisionSlots
}

// DecisionSlots draws one of a Decision's slots in w columns: header, question, body, footer
// (item nil), option (item an option row, DecisionOptionRows) or answered (item {text}).
type DecisionSlots func(name string, item any, i, w int) ([]string, bool)

func (dc DecisionCard) part(name string, item any, i, w int) ([]string, bool) {
	if dc.Slots == nil {
		return nil, false
	}
	return dc.Slots(name, item, i, w)
}

// DecisionOptionRows are the options as the option slot and the item events see them
// (web/src/ds/signals.tsx decisionOptionRows): {key, label, detail, suggested, decline}, the
// numbered ones then 0.
func DecisionOptionRows(dc DecisionCard) []map[string]any {
	d := dc.Decision
	var rows []map[string]any
	for i, o := range d.Options {
		if i >= 9 {
			break
		}
		detail := cmpOr(o.Detail, o.Does)
		if detail == "" && o.Action != nil && o.Action.Type == "open_pr" {
			detail = "Opens a pull request"
		}
		rows = append(rows, map[string]any{"key": fmt.Sprint(i + 1), "label": o.Label, "detail": detail, "suggested": d.Default != "" && o.ID == d.Default, "decline": false})
	}
	return append(rows, map[string]any{"key": "0", "label": cmpOr(dc.Decline, "Not now"), "detail": "", "suggested": false, "decline": true})
}

// optionLine is option i's template line, when the workspace gave one.
func (dc DecisionCard) optionLine(rows []map[string]any, i, w int) (string, bool) {
	l, ok := dc.part("option", rows[i], i, w)
	if !ok {
		return "", false
	}
	if len(l) == 0 {
		return "", true
	}
	return l[0], true
}

// bodyLines is the card's body: the body slot, else Body.
func (dc DecisionCard) bodyLines(w int) []string {
	if l, ok := dc.part("body", nil, 0, w); ok {
		return l
	}
	return dc.Body
}

// question is the question slot, else the question wrapped in bold.
func (c *Ctx) decisionQuestion(dc DecisionCard, w int) []string {
	if l, ok := dc.part("question", nil, 0, w); ok {
		return l
	}
	return wrap(c.bold(dc.Decision.Question), w)
}

// decisionAnswered is the answered slot ($item {text}), else the answer muted.
func (c *Ctx) decisionAnswered(dc DecisionCard, w int) []string {
	if l, ok := dc.part("answered", map[string]any{"text": dc.Answered}, 0, w); ok {
		return l
	}
	return wrap(c.muted(dc.Answered), w)
}

// DecisionArg is a permission's argument.
type DecisionArg struct{ Name, Value string }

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

// Decision draws a decision in its variant's frame (DecisionCard.Variant): the one treatment,
// "? Decision · source · age", the question, the options numbered 1-9 (the suggested one, else
// the first, highlighted) and 0 to decline. Nothing ever merges from a decision.
func (c *Ctx) Decision(dc DecisionCard, w int) []string {
	if dc.Decision == nil {
		return nil
	}
	w = max(w, 12)
	switch dc.Variant {
	case "inline":
		return c.decisionInline(dc, w)
	case "row":
		return []string{c.decisionRow(dc, w)}
	case "permission":
		return c.decisionPermission(dc, w)
	}
	return c.decisionCard(dc, w)
}

// decisionPrimary is the highlighted option: the suggested one, else the first.
func decisionPrimary(d *authapi.Decision) int {
	for i, o := range d.Options {
		if o.ID == d.Default && i < 9 {
			return i
		}
	}
	return 0
}

// keyCell is a numbered option's key, " 1 ": on the selection fill when it's the highlighted
// one (reverse video when the theme's colors aren't known).
func (c *Ctx) keyCell(k string, hi bool) string {
	st := lipgloss.NewStyle().Bold(true)
	if hi {
		if c.Theme.Selection != nil {
			st = st.Foreground(c.Theme.Text).Background(c.Theme.Selection)
		} else {
			st = st.Reverse(true)
		}
	}
	return st.Render(" " + k + " ")
}

func (c *Ctx) decisionHead(dc DecisionCard, w int) string {
	if l, ok := dc.part("header", nil, 0, w); ok {
		if len(l) == 0 {
			return ""
		}
		return l[0]
	}
	head := c.fg(c.Theme.Needs).Render("?") + " " + c.bold("Decision")
	if meta := strings.Join(nonEmpty(dc.Source, dc.Age), " · "); meta != "" {
		head += " " + c.muted("· "+meta)
	}
	return ansi.Truncate(head, w, "…")
}

// decisionCard is the card (TUIKit 08): the head, the question, one option a line, then the
// footnote, with a blank line between (none when Rule: under other content).
func (c *Ctx) decisionCard(dc DecisionCard, w int) []string {
	d := dc.Decision
	gap := func(out []string) []string {
		if dc.Rule {
			return out
		}
		return append(out, "")
	}
	var out []string
	if dc.Rule {
		out = append(out, c.fg(c.Theme.Needs).Render(strings.Repeat("─", w)))
	}
	out = gap(append(out, c.decisionHead(dc, w)))
	out = append(out, c.decisionQuestion(dc, w)...)
	for _, l := range dc.bodyLines(w) {
		out = append(out, ansi.Truncate(l, w, "…"))
	}
	out = gap(out)
	if dc.Answered != "" {
		return append(out, c.decisionAnswered(dc, w)...)
	}
	primary := decisionPrimary(d)
	n := min(len(d.Options), 9)
	rows := DecisionOptionRows(dc)
	for i := 0; i < n; i++ {
		if l, ok := dc.optionLine(rows, i, w-2); ok {
			out = append(out, "  "+l)
			continue
		}
		o := d.Options[i]
		label := o.Label
		if o.ID == d.Default {
			label += c.muted(" (suggested)")
		}
		if o.Action != nil && o.Action.Type == "open_pr" {
			label += c.muted(" · opens a PR")
		}
		out = append(out, "  "+c.keyCell(fmt.Sprint(i+1), i == primary)+" "+ansi.Truncate(label, w-6, "…"))
	}
	if extra := len(d.Options) - n; extra > 0 {
		out = append(out, c.muted(fmt.Sprintf("  (%d more in the conversation)", extra)))
	}
	if l, ok := dc.optionLine(rows, n, w-2); ok {
		out = append(out, "  "+l)
	} else {
		out = append(out, "  "+c.keyCell("0", false)+" "+c.muted(cmpOr(dc.Decline, "Not now")))
	}
	if l, ok := dc.part("footer", nil, 0, w); ok {
		return append(gap(out), l...)
	}
	foot := DecisionFootnote
	if dc.Hint != "" {
		foot += " · " + dc.Hint
	}
	return append(gap(out), c.muted(ansi.Truncate(foot, w, "…")))
}

// decisionInline is a decision in a conversation's stream (TUIChat): no frame, the options on
// one row ("1 trust  2 diff  0 not now"), wrapped when they don't fit.
func (c *Ctx) decisionInline(dc DecisionCard, w int) []string {
	d := dc.Decision
	out := []string{c.decisionHead(dc, w)}
	out = append(out, c.decisionQuestion(dc, w)...)
	for _, l := range dc.bodyLines(w) {
		out = append(out, ansi.Truncate(l, w, "…"))
	}
	if dc.Answered != "" {
		return append(out, c.decisionAnswered(dc, w)...)
	}
	primary := decisionPrimary(d)
	rows := DecisionOptionRows(dc)
	var parts []string
	for i, o := range d.Options {
		if i >= 9 {
			break
		}
		if l, ok := dc.optionLine(rows, i, w); ok {
			parts = append(parts, l)
			continue
		}
		parts = append(parts, c.keyCell(fmt.Sprint(i+1), i == primary)+" "+o.Label)
	}
	if l, ok := dc.optionLine(rows, len(rows)-1, w); ok {
		parts = append(parts, l)
	} else {
		parts = append(parts, c.keyCell("0", false)+" "+c.muted(cmpOr(dc.Decline, "Not now")))
	}
	out = append(out, optionRows(parts, w)...)
	if l, ok := dc.part("footer", nil, 0, w); ok {
		out = append(out, l...)
	}
	return out
}

// optionRows lays numbered options out in a row, two spaces apart, wrapping when they don't fit.
func optionRows(parts []string, w int) []string {
	var out []string
	line := ""
	for _, p := range parts {
		switch {
		case line == "":
			line = p
		case ansi.StringWidth(line)+2+ansi.StringWidth(p) > w:
			out = append(out, ansi.Truncate(line, w, "…"))
			line = p
		default:
			line += "  " + p
		}
	}
	return append(out, ansi.Truncate(line, w, "…"))
}

// decisionRow is a decision as one line (a notice): "? question · source   1 option  0 not now".
func (c *Ctx) decisionRow(dc DecisionCard, w int) string {
	d := dc.Decision
	lead := c.fg(c.Theme.Needs).Render("?") + " "
	if dc.Answered != "" {
		return ansi.Truncate(lead+d.Question+c.muted(" · "+dc.Answered), w, "…")
	}
	// The suggested option with its label and the decline, else only their keys: whichever leaves
	// the question room.
	decline := c.keyCell("0", false) + " " + c.muted(cmpOr(dc.Decline, "Not now"))
	rights := []string{decline, c.keyCell("0", false)}
	if len(d.Options) > 0 {
		p := decisionPrimary(d)
		k := c.keyCell(fmt.Sprint(p+1), true)
		rights = []string{k + " " + d.Options[p].Label + "  " + decline, k + " " + d.Options[p].Label, k + " " + c.keyCell("0", false)}
	}
	q := d.Question
	if l, ok := dc.part("question", nil, 0, w); ok && len(l) > 0 {
		q = l[0]
	}
	if dc.Source != "" {
		q += c.muted(" · " + dc.Source)
	}
	want := min(ansi.StringWidth(q), 24)
	right := rights[len(rights)-1]
	for _, r := range rights {
		if w-2-ansi.StringWidth(r)-2 >= want {
			right = r
			break
		}
	}
	room := w - 2 - ansi.StringWidth(right) - 2
	if room < 6 {
		return ansi.Truncate(lead+q, w, "…")
	}
	q = ansi.Truncate(q, room, "…")
	return lead + q + strings.Repeat(" ", max(w-2-ansi.StringWidth(q)-ansi.StringWidth(right), 2)) + right
}

// askerMark is the mark and name of who asks, from its source: "◆ hl", "home-lab" for
// "home-lab manager"; "◉", "lead" for the lead; a waiting thread's mark otherwise.
func (c *Ctx) askerMark(source string) (mark, who string) {
	switch {
	case source == "lead" || source == "":
		return c.AgentMark(LevelLead, ""), cmpOr(source, "lead")
	case strings.HasSuffix(source, " manager"):
		name := strings.TrimSuffix(source, " manager")
		return c.AgentMark(LevelManager, "") + " " + c.fg(c.agentColor()).Render(strings.ToLower(Monogram(name))), name
	}
	return c.AgentMark(LevelThread, StatusWaiting), source
}

func (c *Ctx) agentColor() lipgloss.TerminalColor {
	if c.Theme.Agent != nil {
		return c.Theme.Agent
	}
	return c.Theme.Success
}

var domainTLD = regexp.MustCompile(`\.[a-z]{2,6}$`)

// Monogram is a name's two letters: "home-lab" → "HL", "rox-macos" → "RM", "r-x" → "RX". A
// domain drops its TLD, and a long one-word domain takes its first and middle letters:
// "chrisdmacrae.com" → "CM" (web/src/ds/signalsModel.ts monogram is the same rule).
func Monogram(name string) string {
	f := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == ' ' || r == '.' || r == '/' })
	if domainTLD.MatchString(strings.ToLower(strings.TrimSpace(name))) && len(f) > 1 {
		f = f[:len(f)-1]
		if w := []rune(f[0]); len(f) == 1 && len(w) >= 8 {
			return strings.ToUpper(string([]rune{w[0], w[len(w)/2]}))
		}
	}
	var out []rune
	for _, p := range f {
		if r := []rune(p); len(r) > 0 {
			out = append(out, r[0])
		}
		if len(out) == 2 {
			break
		}
	}
	if len(out) < 2 {
		r := []rune(strings.Join(f, ""))
		out = r[:min(2, len(r))]
	}
	return strings.ToUpper(string(out))
}

// PermissionQuestion is a permission's question when it has none of its own.
func PermissionQuestion(source string) string {
	return cmpOr(source, "An agent") + " wants to call a tool"
}

// PermissionOptions are a permission's answers when it names none (0 is "Deny").
var PermissionOptions = []string{"Allow once", "Always allow"}

// decisionPermission is a tool asking to run (TUIKit 16): a --needs box titled "permission",
// who asks, the tool (a service), its arguments, what it does, then 1 once · 2 always · 0 deny.
func (c *Ctx) decisionPermission(dc DecisionCard, w int) []string {
	d := dc.Decision
	needs := c.fg(c.Theme.Needs)
	mark, who := c.askerMark(dc.Source)
	iw := max(w-4, 8)
	var body []string
	if dc.Tool != "" {
		body = append(body, ansi.Truncate(mark+" "+c.bold(who)+" wants to call a tool", iw, "…"))
		if l, ok := dc.part("question", nil, 0, iw); ok {
			body = append(body, l...)
		} else if q := d.Question; q != "" && q != PermissionQuestion(dc.Source) {
			body = append(body, wrap(c.bold(q), iw)...)
		}
		svc := c.Theme.Service
		if svc == nil {
			svc = c.Theme.Info
		}
		body = append(body, "", ansi.Truncate(c.fg(svc).Render(dc.Tool), iw, "…"))
		aw := 0
		for _, a := range dc.Args {
			aw = max(aw, ansi.StringWidth(a.Name)+2)
		}
		for _, a := range dc.Args {
			k := a.Name + ":"
			body = append(body, ansi.Truncate(c.muted("  "+k+strings.Repeat(" ", aw-ansi.StringWidth(k)))+a.Value, iw, "…"))
		}
	} else {
		body = append(body, ansi.Truncate(mark+" "+c.bold(who), iw, "…"))
		body = append(body, c.decisionQuestion(dc, iw)...)
	}
	for _, l := range dc.bodyLines(iw) {
		body = append(body, ansi.Truncate(l, iw, "…"))
	}
	if dc.Risk != "" {
		body = append(body, "")
		for _, l := range wrap(dc.Risk, iw) {
			body = append(body, needs.Render(l))
		}
	}
	body = append(body, "")
	if dc.Answered != "" {
		body = append(body, c.decisionAnswered(dc, iw)...)
	} else {
		primary := decisionPrimary(d)
		if dc.Decline == "" {
			dc.Decline = "Deny"
		}
		rows := DecisionOptionRows(dc)
		var parts []string
		for i, o := range d.Options {
			if i >= 9 {
				break
			}
			if l, ok := dc.optionLine(rows, i, iw); ok {
				parts = append(parts, l)
				continue
			}
			parts = append(parts, c.keyCell(fmt.Sprint(i+1), i == primary)+" "+strings.ToLower(o.Label))
		}
		if l, ok := dc.optionLine(rows, len(rows)-1, iw); ok {
			parts = append(parts, l)
		} else {
			parts = append(parts, c.keyCell("0", false)+" "+strings.ToLower(cmpOr(dc.Decline, "Deny")))
		}
		body = append(body, optionRows(parts, iw)...)
	}
	return c.toneBox("permission", body, w, c.Theme.Needs)
}

// toneBox is a rounded box w wide in a color with its title set into the top edge, the kit's
// Box (termui/kit imports termui, so the blocks here draw its look themselves). The body is w-4
// wide: a space each side.
func (c *Ctx) toneBox(title string, body []string, w int, col lipgloss.TerminalColor) []string {
	if w < 6 {
		return box(body, w, len(body))
	}
	if col == nil {
		col = c.Theme.Border
	}
	edge := c.fg(col)
	top := edge.Render("╭" + strings.Repeat("─", w-2) + "╮")
	if title != "" {
		t := ansi.Truncate(title, w-6, "…")
		top = edge.Render("╭─ ") + edge.Bold(true).Render(t) + edge.Render(" "+strings.Repeat("─", max(w-5-ansi.StringWidth(t), 0))+"╮")
	}
	out := []string{top}
	for _, l := range body {
		out = append(out, edge.Render("│")+" "+fit(l, w-4)+" "+edge.Render("│"))
	}
	return append(out, edge.Render("╰"+strings.Repeat("─", w-2)+"╯"))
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
	variant := str(n.p, "variant")
	perm := variant == "permission"
	var args []DecisionArg
	if perm {
		as, _ := n.p["args"].([]any)
		for _, a := range as {
			m, _ := a.(map[string]any)
			args = append(args, DecisionArg{Name: str(m, "name"), Value: str(m, "value")})
		}
	}
	look := func(dc DecisionCard) DecisionCard {
		dc.Variant = variant
		if perm {
			dc.Tool, dc.Args, dc.Risk = str(n.p, "tool"), args, str(n.p, "risk")
		}
		return dc
	}
	tool := str(n.p, "tool")
	if q := str(n.p, "question"); q != "" || (perm && tool != "") {
		source := str(n.p, "source")
		if q == "" {
			q = PermissionQuestion(source)
		}
		d := &authapi.Decision{ID: "static", Question: q}
		opts, _ := n.p["options"].([]any)
		for i, o := range opts {
			m, _ := o.(map[string]any)
			d.Options = append(d.Options, authapi.DecisionOption{ID: fmt.Sprint(i + 1), Label: str(m, "label"), Detail: str(m, "detail")})
		}
		decline := str(n.p, "declineLabel")
		if perm && len(d.Options) == 0 {
			for i, l := range PermissionOptions {
				d.Options = append(d.Options, authapi.DecisionOption{ID: fmt.Sprint(i + 1), Label: l})
			}
		}
		if perm {
			decline = cmpOr(decline, "Deny")
		}
		return look(DecisionCard{Decision: d, Source: source, Age: str(n.p, "age"), Decline: decline,
			Answered: c.State.Str("/decisions/" + sessionKey(n))}), ""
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
	return look(DecisionCard{Decision: t.Decision, Source: DecisionSource(t, projects), Age: DecisionAge(t.Decision, now)}), t.ID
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
		if l, ok := c.slot(n, "empty", w, h); ok {
			return l
		}
		return []string{c.muted("Nothing is waiting for you.")}
	}
	dc.Slots = c.decisionSlots(n)
	return c.Decision(dc, w)
}

// decisionSlots draws a Decision (or SuggestedEdit) element's slots into its card; nil without any.
func (c *Ctx) decisionSlots(n *node) DecisionSlots {
	if len(n.el.Slots) == 0 {
		return nil
	}
	return func(name string, item any, i, w int) ([]string, bool) {
		if item == nil {
			return c.slot(n, name, w, 40)
		}
		return c.template(n, name, item, i, w, 40)
	}
}

// decisionChosen fires the item events of an answer, by key: the option row's select and itemPress.
func (c *Ctx) decisionChosen(n *node, dc DecisionCard, k string) []Action {
	rows := DecisionOptionRows(dc)
	row := rows[len(rows)-1]
	if k != "0" {
		row = rows[int(k[0]-'1')]
	}
	return append(c.itemEvent(n, "select", row), c.itemEvent(n, "itemPress", row)...)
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
	if dc.Variant == "permission" {
		dc.Decline = cmpOr(dc.Decline, "Deny")
	}
	chosen := c.decisionChosen(n, dc, k)
	if thread != "" {
		return true, append([]Action{{Name: "answerDecision", Params: map[string]any{"thread": thread, "id": dc.Decision.ID, "option": option, "decline": decline}}}, chosen...)
	}
	path := "/decisions/" + sessionKey(n)
	if decline {
		c.State.Set(path, "declined")
		return true, append(chosen, c.fire(n, "decline")...)
	}
	i := int(k[0] - '1')
	c.State.Set(path, "answered: "+dc.Decision.Options[i].Label)
	opts, _ := n.p["options"].([]any)
	var m map[string]any
	if i < len(opts) { // a permission's default answers have no actions
		m, _ = opts[i].(map[string]any)
	}
	var acts []Action
	if b, ok := m["action"].(map[string]any); ok {
		if name, _ := b["action"].(string); name != "" {
			params, _ := c.resolveFor(n, b["params"]).(map[string]any)
			acts = append(acts, Action{Name: name, Params: params})
		}
	}
	return true, append(append(acts, chosen...), c.fire(n, "answer")...)
}
