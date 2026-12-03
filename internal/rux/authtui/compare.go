package authtui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

type decidedMsg struct {
	label string
	out   authapi.DecisionOutcome
	err   error
}

func drawDecision(d *authapi.Decision, w int) []string {
	if d == nil {
		return nil
	}
	out := []string{fg(hYellow).Render(fit("  ● asks you: "+d.Question, w))}
	for i, o := range d.Options {
		line := fmt.Sprintf("    %d  %s", i+1, o.Label)
		if o.ID == d.Default {
			line += " (suggested)"
		}
		if o.Does != "" {
			line += " · " + o.Does
		}
		out = append(out, stText.Render(fit(line, w)))
	}
	return append(out, stFaint.Render(fit("    x  decline", w)))
}

func (m *Model) decisionKey(task *authapi.ThreadSummary, s string) (bool, tea.Cmd) {
	d := task.Decision
	switch s {
	case "x", "1", "2", "3", "4", "5", "6", "7", "8":
		cl, tid, id := m.c, task.ID, d.ID
		if s == "x" {
			m.flash = "Declining…"
			return true, func() tea.Msg {
				out, err := cl.Decide(tid, id, "", true)
				return decidedMsg{label: "declined", out: out, err: err}
			}
		}
		i := int(s[0] - '1')
		if i >= len(d.Options) {
			return true, nil
		}
		o := d.Options[i]
		m.flash = "Answering " + o.Label + "…"
		return true, func() tea.Msg {
			out, err := cl.Decide(tid, id, o.ID, false)
			return decidedMsg{label: o.Label, out: out, err: err}
		}
	}
	return false, nil
}

// decidedText is the flash after an answer.
func decidedText(msg decidedMsg) string {
	if msg.err != nil {
		return "Couldn't answer: " + msg.err.Error()
	}
	if msg.out.Declined {
		return "Declined"
	}
	s := "Answered " + msg.label
	switch {
	case msg.out.Error != "":
		s += ": " + msg.out.Action + " failed: " + msg.out.Error
	case msg.out.Result != "":
		s += ": " + msg.out.Result
	}
	return s
}
