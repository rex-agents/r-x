package kit

// PLACEHOLDERS for the signals components another branch builds in termui/signals.go
// (AgentMark ◉◆●◦, StatusBadge, Decision answered by 1–9/0). Every glyph and decision the kit,
// the void and the lead chat draw goes through these three functions, so wiring the real
// components means changing only their bodies. They draw the artboards' forms meanwhile.

import (
	"fmt"
	"strings"
)

// Agent roles and statuses, as the signals artboard names them.
const (
	RoleLead     = "lead"     // ◉ sees all context
	RoleManager  = "manager"  // ◆ a project's own agent
	RoleThread   = "thread"   // ● runs in a guest on a branch
	RoleSubAgent = "subagent" // ◦ races on a task
)

// Mark is an agent's mark: its glyph by role, colored by its status (working green, waiting
// amber, failed red, the rest muted); tag follows a manager's mark ("◆ rx").
//
// PLACEHOLDER(signals): AgentMark.
func (s Style) Mark(role, status, tag string) string {
	g := "●"
	tone := "good"
	switch role {
	case RoleLead:
		g, tone = "◉", "goodbold"
	case RoleManager:
		g = "◆"
	case RoleSubAgent:
		g, tone = "◦", "muted"
	}
	switch status {
	case "waiting":
		tone = "warn"
	case "failed":
		tone = "bad"
	case "idle", "done", "asleep", "provisioning":
		if role == RoleThread {
			tone = "muted"
		}
	}
	if tag != "" {
		g += " " + tag
	}
	return s.Tone(tone, g)
}

// StatusGlyph is a thread status as its glyph: · provisioning, ● working, ○ idle, ? waiting,
// ✕ failed, ✓ done.
func StatusGlyph(status string) string {
	switch status {
	case "provisioning", "starting":
		return "·"
	case "working", "running":
		return "●"
	case "idle", "asleep":
		return "○"
	case "waiting":
		return "?"
	case "failed", "error":
		return "✕"
	case "done", "archived", "destroyed":
		return "✓"
	}
	return "●"
}

// StatusTone is the tone a status is drawn in.
func StatusTone(status string) string {
	switch StatusGlyph(status) {
	case "●":
		return "good"
	case "?":
		return "warn"
	case "✕":
		return "bad"
	}
	return "muted"
}

// Status is a status badge: its glyph, and label when given ("? waiting"), in its tone.
//
// PLACEHOLDER(signals): StatusBadge.
func (s Style) Status(status, label string) string {
	g := StatusGlyph(status)
	if label != "" {
		g += " " + label
	}
	return s.Tone(StatusTone(status), g)
}

// Decision is a question an agent asked, with numbered options (1–9) and 0 to decline.
type Decision struct {
	Question string
	From     string   // who asks and how long ago ("rox-macos manager · 3d")
	Options  []string // the labels, in order
	Decline  string   // the label of 0 ("not now"); "" for none
	Selected int      // the highlighted option, 1-based (0: the first)
	Note     string   // a footnote ("opening a PR is safe · nothing merges")
}

// DecisionInline draws a decision inside a conversation: "? question", then the options on one
// line when they fit in w (stacked otherwise), then the note.
//
// PLACEHOLDER(signals): Decision.
func (s Style) DecisionInline(d Decision, w int, stacked bool) []string {
	out := []string{s.Warn("?") + " " + s.Strong(Trunc(d.Question, w-2))}
	if d.From != "" && stacked {
		out = append(out, s.Muted(Trunc(d.From, w)))
	}
	sel := max(d.Selected, 1)
	var opts []string
	for i, o := range d.Options {
		if i == 9 {
			break
		}
		opts = append(opts, s.Key(fmt.Sprint(i+1), i+1 == sel)+" "+o)
	}
	if d.Decline != "" {
		opts = append(opts, s.Key("0", false)+" "+d.Decline)
	}
	one := "  " + strings.Join(opts, "   ")
	if !stacked && W(one) <= w {
		out = append(out, one)
	} else {
		if stacked {
			out = append(out, "")
		}
		for _, o := range opts {
			out = append(out, "  "+Trunc(o, w-2))
		}
		if stacked {
			out = append(out, "")
		}
	}
	if d.Note != "" {
		out = append(out, s.Muted(Trunc(d.Note, w)))
	}
	return out
}

// DecisionCard draws a decision on its own (the kit's Decision): a heading, the question
// wrapped, the options stacked and the note.
//
// PLACEHOLDER(signals): Decision.
func (s Style) DecisionCard(d Decision, w int) []string {
	out := []string{s.Warn("?") + " " + s.Strong("Decision") + s.Muted(" · "+d.From), ""}
	out = append(out, Wrap(d.Question, w)...)
	out = append(out, "")
	sel := max(d.Selected, 1)
	for i, o := range d.Options {
		out = append(out, "  "+s.Key(fmt.Sprint(i+1), i+1 == sel)+" "+o)
	}
	if d.Decline != "" {
		out = append(out, "  "+s.Key("0", false)+" "+d.Decline)
	}
	if d.Note != "" {
		out = append(out, "", s.Muted(d.Note))
	}
	return Block(out, w, -1)
}
