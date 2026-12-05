package kit

// Signals: the kit draws the hierarchy marks (◉ lead, ◆ manager, ● thread, ◦ sub-agent), the
// status glyphs and decisions with termui's signals (termui/signals.go), so the kit, the void,
// the lead chat and the workspace blocks look the same. These are thin adapters from the kit's
// strings (a role, a raw status) to termui's Level and Status.

import (
	"github.com/rex-agents/r-x/internal/rux/termui"
)

// Agent roles: termui's levels.
const (
	RoleLead     = string(termui.LevelLead)
	RoleManager  = string(termui.LevelManager)
	RoleThread   = string(termui.LevelThread)
	RoleSubAgent = string(termui.LevelSubAgent)
)

// Mark is an agent's mark (termui.AgentMark) by role and raw status; tag follows a manager's
// mark ("◆ rx").
func (s Style) Mark(role, status, tag string) string {
	l := termui.Level(role)
	if l.Glyph() == "" {
		l = termui.LevelThread
	}
	st := termui.StatusOf(status)
	if status == "" && l == termui.LevelThread {
		st = termui.StatusWorking
	}
	m := s.c.AgentMark(l, st)
	if tag != "" {
		m += s.fg(s.T.Agent).Render(" " + tag)
	}
	return m
}

// StatusGlyph is a raw status's glyph: · provisioning, ● working, ○ idle, ? waiting, ✕ failed,
// ✓ done.
func StatusGlyph(status string) string { return termui.StatusOf(status).Glyph() }

// StatusTone is the theme tone a raw status draws in (agent, needs, danger, muted).
func StatusTone(status string) string { return termui.StatusOf(status).Tone() }

// Status is a raw status's glyph, and label when given ("? waiting"), in its tone.
func (s Style) Status(status, label string) string {
	if label == "" {
		return s.c.StatusGlyph(termui.StatusOf(status))
	}
	return s.Tone(StatusTone(status), StatusGlyph(status)+" "+label)
}

// Decision is the one decision treatment (termui.Decision): the question an agent asked, its
// options answered with 1–9, 0 to decline.
type Decision = termui.DecisionCard

// Decision draws a decision w wide.
func (s Style) Decision(d Decision, w int) []string { return Block(s.c.Decision(d, w), w, -1) }
