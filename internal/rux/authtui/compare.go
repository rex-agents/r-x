package authtui

// The results table: r on a task's AGENTS block shows its agents' results, one row per agent
// with the fields they reported as columns (the union of their keys, as many as fit), rux's own
// diff size, cost and time; then the question the orchestrator asked, if one waits. 1–8 answer
// it with that option (its action, such as open_pr, runs once you do), x declines it. It's built
// from the pack's summaries with authapi.BuildResults, as the web app's results view is.

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// decidedMsg is a decision's answer.
type decidedMsg struct {
	label string
	out   authapi.DecisionOutcome
	err   error
}

// taskResults is the task's results data.
func (m *Model) taskResults(task *authapi.ThreadSummary) authapi.TaskResults {
	r := authapi.BuildResults(authapi.ResultsInput{Task: task.ID, Agents: task.Agents, PR: task.PR, Now: m.opts.Now()})
	r.Decision = task.Decision
	return r
}

// compareKey is what the table shows, for the block's cache.
func compareKey(task *authapi.ThreadSummary, sel int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "cmp|%d|%+v|%+v", sel, task.Decision, task.PR)
	for _, a := range task.Agents {
		fmt.Fprintf(&b, "|%s %s %+v %+v", a.Name, a.Status, a.Result, a.Work)
	}
	return b.String()
}

// fieldCell is a field's value in a cell: one line.
func fieldCell(v any) string {
	switch v {
	case nil:
		return "–"
	case true:
		return "yes"
	case false:
		return "no"
	}
	return strings.Join(strings.Fields(authapi.FieldText(v)), " ")
}

// drawCompare is the results table w wide; sel is the selected row (an agent).
func drawCompare(r authapi.TaskResults, task *authapi.ThreadSummary, w, sel int, keys bool) []string {
	const (
		cDiff = 12
		cCost = 7
		cTime = 6
		cMax  = 18 // a field column's widest
	)
	nameW := 10
	for _, c := range r.Columns {
		nameW = max(nameW, min(lipgloss.Width(c.Agent.Name)+2, 18))
	}
	inner := w - 2
	right := func(s string, n int) string {
		if lipgloss.Width(s) > n {
			s = fit(s, n)
		}
		return blank(n-lipgloss.Width(s)) + s
	}
	// The field columns that fit, in the order they were first reported.
	room := inner - (4 + nameW + cDiff + cCost + cTime)
	type col struct {
		key string
		w   int
	}
	var cols []col
	for _, k := range r.Keys {
		cw := min(max(lipgloss.Width(k), 4), cMax)
		for _, c := range r.Columns {
			if c.Agent.Result != nil {
				cw = min(max(cw, lipgloss.Width(fieldCell(c.Agent.Result.Fields.Get(k)))), cMax)
			}
		}
		cw += 2
		if cw > room {
			break
		}
		room -= cw
		cols = append(cols, col{k, cw})
	}
	head := fit("RESULTS", 4+nameW)
	for _, c := range cols {
		head += right(c.key, c.w)
	}
	out := []string{" " + stFaint.Render(head+right("diff", cDiff)+right("cost", cCost)+right("time", cTime))}
	if len(r.Columns) == 0 {
		out = append(out, " "+stDim.Render("  no agent has reported a result yet"))
	}
	for i, c := range r.Columns {
		a := c.Agent
		mark := "  "
		if i == sel {
			st := stFaint
			if keys {
				st = stAccent
			}
			mark = st.Render("❯ ")
		}
		name := a.Name
		if c.PR {
			name += " ◆"
		}
		ns := stText
		if i == sel && keys {
			ns = stBold
		}
		cells := ""
		for _, k := range cols {
			v, st := "–", stDim
			if c.Working {
				v, st = "…", fg(hYellow)
			} else if x := a.Result.Fields.Get(k.key); x != nil {
				v, st = fieldCell(x), stText
			}
			cells += st.Render(right(v, k.w))
		}
		diff := "–"
		if d := c.Diff; d.Known {
			diff = fmt.Sprintf("+%d −%d", d.Added, d.Deleted)
		}
		cost := "–"
		if a.Cost > 0 {
			cost = fmt.Sprintf("$%.2f", a.Cost)
		}
		el := (time.Duration(c.ElapsedMS) * time.Millisecond).Round(time.Minute)
		tm := fmt.Sprintf("%dm", int(el.Minutes()))
		line := mark + fg(statusColor(agentDot(a.Status, a.NeedsInput))).Render("●") + " " + ns.Render(fit(name, nameW)) +
			cells + stText.Render(right(diff, cDiff)) + stText.Render(right(cost, cCost)) + stDim.Render(right(tm, cTime))
		out = append(out, " "+line)
	}
	// The selected agent's summary, under the table.
	if n := len(r.Columns); n > 0 {
		c := r.Columns[min(sel, n-1)]
		if c.Agent.Result != nil {
			s := c.Agent.Name + ": " + strings.Join(strings.Fields(strings.NewReplacer("**", "", "`", "").Replace(c.Agent.Result.Summary)), " ")
			out = append(out, " "+stDim.Render(fit("  "+s, inner)))
		}
		if hidden := len(r.Keys) - len(cols); hidden > 0 {
			out = append(out, " "+stFaint.Render(fit(fmt.Sprintf("  +%d more fields (widen the terminal, or open the results in the app)", hidden), inner)))
		}
	}
	if p := r.PR; p != nil {
		s := "◆ " + p.Agent + "'s work"
		if p.PR > 0 {
			s += fmt.Sprintf(" · PR #%d", p.PR)
		}
		out = append(out, " "+fg(hGreen).Render(fit("  "+s+" · not merged", inner)))
	}
	if d := r.Decision; d != nil {
		out = append(out, " "+fg(hYellow).Render(fit("  ● asks you: "+d.Question, inner)))
		for i, o := range d.Options {
			s := fmt.Sprintf("    %d  %s", i+1, o.Label)
			if o.ID == d.Default {
				s += " (suggested)"
			}
			if o.Does != "" {
				s += " · " + o.Does
			}
			out = append(out, " "+stText.Render(fit(s, inner)))
		}
		out = append(out, " "+stFaint.Render(fit("    x  decline", inner)))
	}
	return append(out, " "+stFaint.Render(strings.Repeat("─", min(inner, max(4+nameW+cDiff+cCost+cTime, inner-room)))))
}

// compareKeyPress takes a key while the results table is up; ok false leaves it to the block.
func (m *Model) compareKeyPress(task *authapi.ThreadSummary, s string) (bool, tea.Cmd) {
	r := m.taskResults(task)
	n := len(r.Columns)
	switch s {
	case "r", "esc":
		m.roster.results = false
		m.flash = ""
		return true, nil
	case "up", "k", "down", "j":
		d := 1
		if s == "up" || s == "k" {
			d = -1
		}
		m.roster.rsel = min(max(m.roster.rsel+d, 0), max(n-1, 0))
		return true, nil
	case "enter":
		if n > 0 {
			return true, m.showConv(r.Columns[min(m.roster.rsel, n-1)].Agent.ID)
		}
		return true, nil
	case "x", "1", "2", "3", "4", "5", "6", "7", "8":
		d := r.Decision
		if d == nil {
			return s != "x", nil
		}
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
