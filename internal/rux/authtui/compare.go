package authtui

// The compare table (#53 phase 2): r on a task's AGENTS block shows its agents' results side by
// side, one row per agent (tests, diff, the reviewer's score and risks, cost, time), the reviewer's
// verdict and where the pick stands; p picks the selected agent (a PR from its branch; the others
// stop; nothing merges). It's built from the pack's summaries with authapi.BuildResults, as the web
// app's compare view is.

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// pickedMsg is a pick's answer.
type pickedMsg struct {
	agent string
	pick  authapi.TaskPick
	err   error
}

// taskResults is the task's compare data.
func (m *Model) taskResults(task *authapi.ThreadSummary) authapi.TaskResults {
	return authapi.BuildResults(authapi.ResultsInput{Task: task.ID, Agents: task.Agents, Pick: task.Pick, Now: m.opts.Now()})
}

// compareKey is what the table shows, for the block's cache.
func compareKey(task *authapi.ThreadSummary, sel int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "cmp|%d|%v|%v", sel, task.NeedsPick, task.Pick)
	for _, a := range task.Agents {
		fmt.Fprintf(&b, "|%s %s %v", a.Name, a.Status, a.Result)
	}
	return b.String()
}

// drawCompare is the compare table w wide; sel is the selected row (an agent's column).
func drawCompare(r authapi.TaskResults, task *authapi.ThreadSummary, w, sel int, keys bool) []string {
	const (
		cTests = 12
		cDiff  = 14
		cRev   = 9
		cCost  = 7
		cTime  = 6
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
	out := []string{" " + stFaint.Render(fit("RESULTS", 4+nameW)+right("tests", cTests)+right("diff", cDiff)+right("review", cRev)+right("cost", cCost)+right("time", cTime))}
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
		switch {
		case c.Picked:
			name += " ◆"
		case c.Recommended:
			name += " ★"
		}
		ns := stText
		if i == sel && keys {
			ns = stBold
		}
		tests, tst := "–", stDim
		if c.Working {
			tests, tst = "working", fg(hYellow)
		} else if t := a.Result.Tests; t != nil && (t.Passed > 0 || t.Failed > 0) {
			tests = fmt.Sprintf("%d/%d", t.Passed, t.Passed+t.Failed)
			if c.TestsPass != nil && *c.TestsPass {
				tests, tst = tests+" ✓", fg(hGreen)
			} else {
				tests, tst = tests+" ✗", fg(hRed)
			}
		} else if c.TestsPass != nil && !*c.TestsPass {
			tests, tst = "failed", fg(hRed)
		}
		diff := "–"
		if d := cmpDiff(c); d.Known {
			diff = fmt.Sprintf("+%d −%d", d.Added, d.Deleted)
			if !c.Diff.Known {
				diff += "?" // as the agent reported it; rux hasn't read it from git yet
			}
			if d.Files > 0 {
				diff += fmt.Sprintf(" %df", d.Files)
			}
		}
		rev, rst := "–", stDim
		if c.Score != nil {
			rev, rst = fmt.Sprintf("%.1f", *c.Score), stText
		}
		if n := len(c.ReviewRisks); n > 0 {
			rev, rst = rev+fmt.Sprintf(" ⚠%d", n), fg(hYellow)
		}
		cost := "–"
		if a.Cost > 0 {
			cost = fmt.Sprintf("$%.2f", a.Cost)
		}
		el := (time.Duration(c.ElapsedMS) * time.Millisecond).Round(time.Minute)
		tm := fmt.Sprintf("%dm", int(el.Minutes()))
		line := mark + fg(statusColor(agentDot(a.Status, a.NeedsInput))).Render("●") + " " + ns.Render(fit(name, nameW)) +
			tst.Render(right(tests, cTests)) + stText.Render(right(diff, cDiff)) + rst.Render(right(rev, cRev)) + stText.Render(right(cost, cCost)) + stDim.Render(right(tm, cTime))
		out = append(out, " "+line)
	}
	for _, rv := range r.Reviewers {
		s := rv.Agent.Name + ": " + strings.Join(strings.Fields(strings.NewReplacer("**", "", "`", "").Replace(rv.Agent.Result.Summary)), " ")
		out = append(out, " "+stDim.Render(fit("  "+s, inner)))
	}
	switch p := r.Pick; {
	case p != nil:
		s := "◆ picked " + p.Agent
		if p.PR > 0 {
			s += fmt.Sprintf(" · PR #%d", p.PR)
		}
		if p.Reason != "" {
			s += " · " + p.Reason
		}
		out = append(out, " "+fg(hGreen).Render(fit("  "+s+" · not merged", inner)))
	case r.Approval != nil:
		// A pick the orchestrator (or auto-pick) asked for: confirm it in the app, or pick here (p).
		s := "● confirm the pick in the app: " + r.Approval.Agent + " (commit " + shortCommit(r.Approval.Commit) + ")"
		out = append(out, " "+fg(hYellow).Render(fit("  "+s, inner)))
	case r.Compare:
		s := "● needs your pick"
		if task.NeedsPick || !r.Settings.Auto {
			s += ": auto-pick is off"
		}
		switch {
		case r.Decision.Clear:
			s += " · " + r.Decision.Agent + " is the clear winner (" + r.Decision.Reason + ")"
		case r.Decision.Suggest != "":
			s += " · " + r.Decision.Suggest + " looks like the winner (" + r.Decision.SuggestReason + ")"
		}
		out = append(out, " "+fg(hYellow).Render(fit("  "+s, inner)))
	}
	return append(out, " "+stFaint.Render(strings.Repeat("─", min(inner, 4+nameW+cTests+cDiff+cRev+cCost+cTime))))
}

// compareKeyPress takes a key while the compare table is up; ok false leaves it to the block.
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
	case "p":
		if n == 0 {
			return true, nil
		}
		c := r.Columns[min(m.roster.rsel, n-1)]
		if c.Working {
			m.flash = c.Agent.Name + " hasn't reported a result yet"
			return true, nil
		}
		m.flash = "Picking " + c.Agent.Name + "…"
		cl, tid, name := m.c, task.ID, c.Agent.Name
		return true, func() tea.Msg {
			p, err := cl.Pick(tid, name)
			return pickedMsg{agent: name, pick: p, err: err}
		}
	}
	return false, nil
}

// pickedText is the flash after a pick.
func pickedText(msg pickedMsg) string {
	if msg.err != nil {
		return "Couldn't pick " + msg.agent + ": " + msg.err.Error()
	}
	s := "Picked " + msg.agent
	switch {
	case msg.pick.PR > 0:
		s += fmt.Sprintf(": PR #%d (not merged)", msg.pick.PR)
	case msg.pick.Error != "":
		s += ": " + msg.pick.Error
	}
	return s
}

// cmpDiff is a column's diff size: rux's own (from git) when it has one, else the reported.
func cmpDiff(c authapi.ResultColumn) authapi.DiffSize {
	if c.Diff.Known {
		return c.Diff
	}
	return c.ReportedDiff
}

func shortCommit(c string) string {
	if len(c) > 7 {
		return c[:7]
	}
	return c
}
