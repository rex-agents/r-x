package authtui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// Tasks with agents (#53). A task is a thread whose agent (the orchestrator) started other
// threads with start_thread: its agents, listed on its ThreadSummary.Agents. Here:
//
//   - the lists nest a task's agents under it, one line each, and leave them out as rows of
//     their own;
//   - a task's conversation has an AGENTS block over the transcript: the orchestrator, then
//     each agent, in fixed columns. ↑↓ move in it, enter opens an agent, x interrupts one, esc
//     goes back;
//   - an agent's conversation has a bar naming it in place of the block; [ ] go to the
//     previous and next agent, esc back to the task;
//   - the task's composer talks to the orchestrator; "@name text" sends text to one agent.
//
// There is no tab binding: tab already hands the keys back to the list.
//
// The block is drawn from the pack (thread.status and agent.status) and kept as drawn: it is
// drawn again only when what it shows changes, never for a spinner frame. Drawing anything
// per frame is what made the old sub-agent tabs lag (#29).

// rosterState is the AGENTS block's selection and whether it has the keys.
type rosterState struct {
	sel int // 0 the orchestrator, i the task's agent i-1
	// keys: the block (or an agent's bar) has the keys rather than the composer. A task's or an
	// agent's conversation opens this way; typing hands the keys to the composer, esc takes them back.
	keys  bool
	cache rosterCache
}

// rosterCache is the block as last drawn, and what it was drawn from.
type rosterCache struct {
	key     string
	lines   []string
	renders int // how many times it was drawn, for the tests
}

// paletteGen counts theme changes, so the cached block is drawn again in the new colors.
var paletteGen int

// Engine colors, as the web app's (--e-claude, --e-codex; the harness is the violet).
var (
	engClaude = lipgloss.Color("#e8a46b")
	engCodex  = lipgloss.Color("#7fb4ff")
)

// engineKind is what runs an agent: claude-code, codex or harness.
func engineKind(engine, model string) string {
	switch {
	case engine == "codex" || strings.HasPrefix(model, "codex") || strings.HasPrefix(model, "gpt"):
		return "codex"
	case engine == "harness":
		return "harness"
	}
	return "claude-code"
}

func engineColor(kind string) lipgloss.Color {
	switch kind {
	case "codex":
		return engCodex
	case "harness":
		return hViolet
	}
	return engClaude
}

// engineLabel is "claude-code/opus-4-5", "codex/gpt-5.5", "deepseek/v4" (the harness's model
// names its provider).
func engineLabel(engine, model string) string {
	k := engineKind(engine, model)
	model = strings.TrimPrefix(model, "claude-")
	switch {
	case model == "":
		return k
	case k == "harness" && strings.Contains(model, "/"):
		return model
	}
	return k + "/" + model
}

// ---- finding tasks and agents ----

// taskOf is the task the thread id belongs to: itself when it has agents, else the task whose
// roster lists it. nil for any other thread.
func (m *Model) taskOf(id string) *authapi.ThreadSummary {
	if id == "" {
		return nil
	}
	if t := m.threadByID(id); t != nil && len(t.Agents) > 0 {
		return t
	}
	return findThread(m.pack, func(t *authapi.ThreadSummary) bool { return agentIndex(t, id) >= 0 })
}

// agentIndex is id's place in task's roster, or -1.
func agentIndex(task *authapi.ThreadSummary, id string) int {
	for i := range task.Agents {
		if task.Agents[i].ID == id {
			return i
		}
	}
	return -1
}

// agentByName is task's agent called name, or nil.
func agentByName(task *authapi.ThreadSummary, name string) *authapi.AgentSummary {
	for i := range task.Agents {
		if strings.EqualFold(task.Agents[i].Name, name) {
			return &task.Agents[i]
		}
	}
	return nil
}

// agentSet is the ids of every task's agents: rows of their task's, not of their own.
func (m *Model) agentSet() map[string]bool {
	out := map[string]bool{}
	for _, a := range m.pack.Authorities {
		for _, t := range a.Threads {
			for _, ag := range t.Agents {
				out[ag.ID] = true
			}
		}
	}
	return out
}

// agentThread is an agent's thread: from the pack, or made from its roster entry when the pack
// doesn't carry it (yet), so its conversation still opens.
func (m *Model) agentThread(task *authapi.ThreadSummary, ag authapi.AgentSummary) *authapi.ThreadSummary {
	if t := m.threadByID(ag.ID); t != nil {
		return t
	}
	return &authapi.ThreadSummary{ID: ag.ID, Title: cmpOr(ag.Title, ag.Name), Name: ag.Name, Role: ag.Role, Status: ag.Status,
		Authority: cmpOr(ag.Authority, task.Authority), Guest: ag.Guest, Project: task.Project, Parent: task.ID,
		Engine: ag.Engine, Model: ag.Model, Account: ag.Account, Cost: ag.Cost, Step: ag.Step, Tokens: ag.Tokens, Created: ag.Created}
}

// openTask is the task the open conversation is (or is an agent of); nil for anything else.
func (m *Model) openTask() *authapi.ThreadSummary {
	if m.mgr != nil || m.convSub != "" {
		return nil
	}
	return m.taskOf(m.convID)
}

// applyAgentStatus takes an agent.status event: the task's roster entry, and the agent's own
// thread's figures.
func (m *Model) applyAgentStatus(s authapi.AgentStatus) {
	if task := m.threadByID(s.Task); task != nil {
		if i := agentIndex(task, s.Agent.ID); i >= 0 {
			if s.Agent.Round == 0 { // an event that didn't say keeps the round the summary gave
				s.Agent.Round = task.Agents[i].Round
			}
			task.Agents[i] = s.Agent
		} else {
			task.Agents = append(task.Agents, s.Agent)
		}
	}
	if t := m.threadByID(s.Agent.ID); t != nil {
		t.Status, t.Step, t.Tokens, t.Cost = s.Agent.Status, s.Agent.Step, s.Agent.Tokens, s.Agent.Cost
		t.Result = s.Agent.Result
	}
	if m.convID == s.Agent.ID || m.convID == s.Task {
		m.repaint()
	}
}

// ---- the AGENTS block ----

// rosterRow is one row of the block, as text: what the cache key is made of.
type rosterRow struct {
	id, name, status, kind, eng, state, cost, tok, time string
	needs                                               bool
	bud                                                 string  // the share of its budget used, "72%"; "" without one
	pct                                                 float64 // the same, as a number
	round                                               int     // the round of agents it started in (rux's rounds.go); 0 unknown
	usd                                                 float64 // its cost, for its round's total
	reported                                            bool
}

// rosterRows are the task's orchestrator and agents, as the block shows them.
func (m *Model) rosterRows(t *authapi.ThreadSummary) []rosterRow {
	now := m.opts.Now()
	o := authapi.AgentSummary{ID: t.ID, Name: "orchestrator", Status: t.Status, Engine: t.Engine, Model: t.Model,
		Step: t.Step, Tokens: t.Tokens, Cost: t.Cost, Created: t.Created, Replied: t.Updated, Result: t.Result, Usage: t.Usage}
	rows := []rosterRow{agentRow(o, now, true)}
	for _, a := range t.Agents {
		rows = append(rows, agentRow(a, now, false))
	}
	return rows
}

func agentRow(a authapi.AgentSummary, now time.Time, orch bool) rosterRow {
	k := engineKind(a.Engine, a.Model)
	cost := fmt.Sprintf("$%.2f", a.Cost)
	if a.Cost == 0 && k != "claude-code" && a.Usage == nil { // not metered: codex and the harness report no cost
		cost = "–"
	}
	r := rosterRow{id: a.ID, name: a.Name, status: a.Status, kind: k, eng: engineLabel(a.Engine, a.Model),
		state: agentState(a, orch), cost: cost, tok: tokens(a.Tokens), time: elapsed(a, now), needs: a.NeedsInput,
		round: a.Round, usd: a.Cost, reported: a.Result != nil}
	if b := a.Budget; b != nil && (b.USD > 0 || b.Tokens > 0) {
		r.pct = budgetShare(a)
		r.bud = fmt.Sprintf("%.0f%%", r.pct)
	}
	return r
}

// budgetShare is the share of an agent's budget used: the proxy's figure, else from its cost and tokens.
func budgetShare(a authapi.AgentSummary) float64 {
	if a.Usage != nil {
		return a.Usage.BudgetPct
	}
	pct := 0.0
	if a.Budget.USD > 0 {
		pct = a.Cost * 100 / a.Budget.USD
	}
	if a.Budget.Tokens > 0 {
		pct = max(pct, float64(a.Tokens)*100/float64(a.Budget.Tokens))
	}
	return pct
}

// pctStyle colors a budget share: amber from 80%, red at 100% (where the proxy refuses calls).
func pctStyle(pct float64) lipgloss.Style {
	switch {
	case pct >= 100:
		return fg(hRed)
	case pct >= 80:
		return fg(hYellow)
	}
	return stDim
}

// meter is a share as a w-cell bar: "███░░░".
func meter(pct float64, w int) string {
	n := int(min(max(pct, 0), 100)*float64(w)/100 + 0.5)
	if pct > 0 && n == 0 {
		n = 1
	}
	return pctStyle(pct).Render(strings.Repeat("█", n)) + stFaint.Render(strings.Repeat("░", w-n))
}

// budgetLimit is a budget's enforced limits: "$5", "2.0M tok", or both.
func budgetLimit(b *authapi.Budget) string {
	var parts []string
	if b.USD > 0 {
		parts = append(parts, "$"+strconv.FormatFloat(b.USD, 'f', -1, 64))
	}
	if b.Tokens > 0 {
		parts = append(parts, tokens(b.Tokens)+" tok")
	}
	return strings.Join(parts, " / ")
}

// planNote is how an agent's estimate is paid: "billed" (an API key) or "plan" (a subscription or ChatGPT sign-in).
func planNote(u *authapi.Usage) string {
	if u == nil {
		return ""
	}
	switch u.Plan {
	case authapi.PlanAPI:
		return "est., billed"
	case authapi.PlanSubscription, authapi.PlanChatGPT:
		return "est., covered by plan"
	}
	return "est."
}

// agentState is the block's step-or-state column: the tool it's running, or how it is.
func agentState(a authapi.AgentSummary, orch bool) string {
	switch {
	case a.NeedsInput:
		return "needs input"
	case a.Step != "" && isWorking(a.Status):
		return a.Step
	case a.Status == "provisioning" || a.Status == "starting":
		return "queued"
	case isWorking(a.Status):
		return "working"
	case a.Result != nil:
		// Its result, in order with its round: the status, then the summary's first line.
		st := "reported " + cmpOr(a.Result.Status, "ok")
		if sum, _, _ := strings.Cut(strings.TrimSpace(a.Result.Summary), "\n"); sum != "" && !orch {
			st += ": " + strings.NewReplacer("**", "", "`", "").Replace(sum)
		}
		return st
	case a.Status == "idle" && orch:
		return "‖ waiting"
	}
	return a.Status
}

// agentDot is the status an agent's dot is colored by.
func agentDot(status string, needs bool) string {
	if needs {
		return "blocked"
	}
	return status
}

// tokens is a token count as the block shows it: 812, 38k, 1.2M.
func tokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%dk", n/1000)
	}
	return fmt.Sprint(n)
}

// elapsed is how long an agent has run: until now while it works, else until its last reply.
func elapsed(a authapi.AgentSummary, now time.Time) string {
	start, err := time.Parse(time.RFC3339, a.Created)
	if err != nil || a.Status == "provisioning" || a.Status == "starting" { // queued: not at work yet
		return "–"
	}
	end := now
	if !isWorking(a.Status) && a.Status != "starting" && a.Status != "provisioning" {
		if t, err := time.Parse(time.RFC3339, a.Replied); err == nil {
			end = t
		}
	}
	if end.Before(start) {
		return "–"
	}
	return uptime(end.Sub(start))
}

// rosterKey is everything the block depends on: drawn again only when it changes.
func rosterKey(mode string, rows []rosterRow, w, sel int, keys bool, extra string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%d|%d|%v|%d|%s", mode, w, sel, keys, paletteGen, extra)
	for _, r := range rows {
		fmt.Fprintf(&b, "\x00%+v", r)
	}
	return b.String()
}

// agentBlock is what goes over the open conversation's transcript: the AGENTS block on a task,
// an agent's bar on one of its agents, nothing on any other conversation. It's cached: a frame
// that changes nothing it shows (a spinner tick, a key in the composer) costs a key compare.
func (m *Model) agentBlock(w int) []string {
	task := m.openTask()
	if task == nil {
		return nil
	}
	rows := m.rosterRows(task)
	m.roster.sel = min(max(m.roster.sel, 0), len(rows)-1)
	mode, extra := "task", ""
	if m.convID != task.ID {
		mode, extra = "agent", m.convID+"|"+task.Title+"|"+agentExtra(task, m.convID)
	} else if sp := task.Spend; sp != nil {
		extra = fmt.Sprintf("%.2f|%d|%v|%.0f", sp.USD, sp.Tokens, sp.Limit, sp.Pct)
	}
	if mode == "task" && task.Decision != nil {
		extra += fmt.Sprintf("%+v", *task.Decision)
	}
	keys := m.roster.keys && (m.tab == tabThread || m.dockFocus) // docked, the list may have them
	key := rosterKey(mode, rows, w, m.roster.sel, keys, extra)
	c := &m.roster.cache
	if c.key == key && c.lines != nil {
		return c.lines
	}
	c.key, c.renders = key, c.renders+1
	if mode == "task" {
		c.lines = append(drawDecision(task.Decision, w), drawRoster(rows, w, m.roster.sel, keys, task.Spend)...)
	} else {
		c.lines = drawAgentBar(task, rows, m.convID, w)
	}
	return c.lines
}

// agentExtra is what the agent's bar shows that the rows don't: its budget, account, role, branch.
func agentExtra(task *authapi.ThreadSummary, id string) string {
	i := agentIndex(task, id)
	if i < 0 {
		return ""
	}
	a := task.Agents[i]
	u := ""
	if a.Usage != nil {
		u = fmt.Sprintf("%v|%s|%v", a.Usage.Tokens, a.Usage.Plan, a.Usage.Quota)
	}
	return fmt.Sprintf("%v|%s|%s|%s|%s|%s|%s|%s|%s", a.Budget, a.Account, a.Provider, a.Role, a.Branch, a.Workspace, a.Worktree, a.Access, u)
}

// Column widths of the block.
const (
	rcCost = 7
	rcTok  = 6
	rcTime = 7
	rcBud  = 6
)

// drawRoster draws the AGENTS block w wide: a title with the right-hand columns' names, a row
// per agent, and a rule under them.
func drawRoster(rows []rosterRow, w, sel int, keys bool, spend *authapi.TaskSpend) []string {
	nameW, engW, budW := 8, 10, 0
	for _, r := range rows {
		nameW = max(nameW, min(lipgloss.Width(r.name), 16))
		engW = max(engW, min(lipgloss.Width(r.eng), 22))
		if r.bud != "" {
			budW = rcBud
		}
	}
	nameW++
	engW++
	inner := w - 2 // a space each side, as chatview's header
	fixed := 4 + nameW + rcCost + rcTok + rcTime + budW
	if inner-fixed-engW < 12 { // narrow: no engine column
		engW = 0
	}
	stateW := min(max(inner-fixed-engW, 4), 40) // the figures stay near the names on a wide pane
	right := func(s string, n int) string { return blank(n-lipgloss.Width(s)) + s }
	budHead := ""
	if budW > 0 {
		budHead = right("bud", budW)
	}
	head := stFaint.Render(fit("AGENTS", 4+nameW+engW+stateW)) +
		stFaint.Render(right("cost", rcCost)+right("tok", rcTok)+budHead+right("time", rcTime))
	out := []string{" " + head}
	for i, r := range rows {
		if i > 0 && r.round > 0 && r.round != rows[i-1].round {
			out = append(out, " "+ansi.Truncate(roundHeader(rows[i:], r.round), inner, "…"))
		}
		mark := "  "
		if i == sel {
			st := stFaint
			if keys {
				st = stAccent
			}
			mark = st.Render("❯ ")
		}
		ns := stText
		if i == sel && keys {
			ns = stBold
		}
		line := mark + fg(statusColor(agentDot(r.status, r.needs))).Render("●") + " " + ns.Render(fit(r.name, nameW))
		if engW > 0 {
			line += fg(engineColor(r.kind)).Render(fit(r.eng, engW))
		}
		sst := stDim
		if r.needs {
			sst = fg(hYellow)
		}
		line += sst.Render(fit(r.state, stateW)) + stText.Render(right(r.cost, rcCost)+right(r.tok, rcTok))
		if budW > 0 {
			line += pctStyle(r.pct).Render(right(r.bud, budW))
		}
		line += stDim.Render(right(r.time, rcTime))
		out = append(out, " "+line)
	}
	if spend != nil && (spend.USD > 0 || spend.Limit != nil) {
		// The task's total against its limit: "task $2.43 est. · 1.8M tok · limit $10 ██░░░░░░ 24%".
		tl := stFaint.Render("  task ") + stText.Render(fmt.Sprintf("$%.2f", spend.USD)) + stDim.Render(" est. · "+tokens(spend.Tokens)+" tok")
		if spend.Limit != nil {
			tl += stDim.Render(" · limit "+budgetLimit(spend.Limit)+" ") + meter(spend.Pct, 10) + " " + pctStyle(spend.Pct).Render(fmt.Sprintf("%.0f%%", spend.Pct))
			if spend.Blocked {
				tl += fg(hRed).Render(" reached")
			}
		}
		out = append(out, " "+ansi.Truncate(tl, inner, "…"))
	}
	return append(out, " "+stFaint.Render(strings.Repeat("─", fixed+engW+stateW)))
}

// roundHeader is the line over a round's agents (from rows, which start with them): "ROUND 2 ·
// 2 agents · 1 working · $0.31". A round is the agents the orchestrator started together, as
// rux's rounds.go has it.
func roundHeader(rows []rosterRow, n int) string {
	agents, working, reported, failed, usd := 0, 0, 0, 0, 0.0
	for _, r := range rows {
		if r.round != n {
			break
		}
		agents++
		usd += r.usd
		switch {
		case isWorking(r.status) || r.status == "provisioning" || r.status == "starting":
			working++
		case r.status == "failed" || r.status == "lost":
			failed++
		}
		if r.reported {
			reported++
		}
	}
	parts := []string{fmt.Sprintf("%d agent%s", agents, map[bool]string{true: "s"}[agents != 1])}
	if working > 0 {
		parts = append(parts, fmt.Sprintf("%d working", working))
	}
	if reported > 0 {
		parts = append(parts, fmt.Sprintf("%d reported", reported))
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", failed))
	}
	if working == 0 && reported == 0 && failed == 0 {
		parts = append(parts, "done")
	}
	if usd > 0 {
		parts = append(parts, fmt.Sprintf("$%.2f", usd))
	}
	return stFaint.Render(fmt.Sprintf("─ ROUND %d · ", n)) + stDim.Render(strings.Join(parts, " · "))
}

// agentWhere says where an agent works: "shared guest · wt/impl-a" (a worktree in its task's
// guest), "shared guest · checkout", "shared guest · no checkout" or "own guest", with "read"
// for read access.
func agentWhere(a authapi.AgentSummary) string {
	s := ""
	switch a.Workspace {
	case authapi.WorkspaceWorktree:
		wt := a.Worktree
		if i := strings.Index(wt, "/.rux/wt/"); i >= 0 {
			wt = wt[i+len("/.rux/"):]
		}
		s = "shared guest · " + wt
	case authapi.WorkspaceShared:
		s = "shared guest · checkout"
	case authapi.WorkspaceNone:
		s = "shared guest · no checkout"
	case authapi.WorkspaceOwnGuest:
		s = "own guest"
	default:
		return ""
	}
	if a.Access == authapi.AccessRead {
		s += " · read"
	}
	return s
}

// drawAgentBar is an agent's bar, w wide: its name, engine and state; the task it's in; what it
// has spent, against its budget, and the account it runs on.
func drawAgentBar(task *authapi.ThreadSummary, rows []rosterRow, id string, w int) []string {
	i := agentIndex(task, id)
	if i < 0 {
		return nil
	}
	a, r := task.Agents[i], rows[i+1]
	inner := w - 2
	l1 := stAccent.Render("‹ ") + stBold.Render(r.name) + "  " + fg(engineColor(r.kind)).Render(r.eng) + "  " +
		fg(statusColor(agentDot(r.status, r.needs))).Render("●") + " " + stText.Render(r.state) + stDim.Render(" · "+r.time)
	where := []string{cmpOr(task.Title, task.ID), fmt.Sprintf("agent %d of %d", i+2, len(rows))}
	l2 := strings.Join(where, " › ")
	if more := strings.Join(filled(a.Role, agentWhere(a), a.Branch), " · "); more != "" {
		l2 += " · " + more
	}
	spend := r.cost
	if n := planNote(a.Usage); n != "" {
		spend += " " + n
	}
	tok := r.tok + " tok"
	if u := a.Usage; u != nil {
		tok += fmt.Sprintf(" (in %s · out %s · cache %s)", tokens(u.Tokens.Input), tokens(u.Tokens.Output), tokens(u.Tokens.CacheRead+u.Tokens.CacheWrite))
	}
	acct := ""
	if a.Provider != "" || a.Account != "" {
		acct = strings.Trim(a.Provider+"@"+a.Account, "@")
	}
	if u := a.Usage; u != nil {
		var q []string
		for _, w := range u.Quota {
			if w.UsedPct > 0 {
				q = append(q, fmt.Sprintf("%s %.0f%%", w.Name, w.UsedPct))
			}
		}
		if len(q) > 0 {
			acct += " quota " + strings.Join(q, " ")
		}
	}
	l3 := stDim.Render(strings.Join(filled(spend, tok, acct), " · "))
	if b := a.Budget; b != nil && (b.USD > 0 || b.Tokens > 0) {
		l3 = stDim.Render("budget "+budgetLimit(b)+" ") + meter(r.pct, 8) + " " + pctStyle(r.pct).Render(r.bud) + stDim.Render(" · ") + l3
	}
	return []string{
		" " + ansi.Truncate(l1, inner, "…"),
		" " + stDim.Render(ansi.Truncate(l2, inner, "…")),
		" " + ansi.Truncate(l3, inner, "…"),
		" " + stFaint.Render(strings.Repeat("─", max(inner, 0))),
	}
}

// ---- the lists' nested rows ----

// agentLine is an agent nested under its task in a list: "├ ■ impl-claude   ● Bash · 14m".
func (m *Model) agentLine(sel bool, w int, lead string, ag authapi.AgentSummary, last bool) string {
	branch := "├ "
	if last {
		branch = "└ "
	}
	k := engineKind(ag.Engine, ag.Model)
	nameSt := stText
	if sel {
		nameSt = stBold.Foreground(hAccent)
	}
	state := agentState(ag, false)
	if f := strings.Fields(state); len(f) > 0 && ag.Step != "" && isWorking(ag.Status) && !ag.NeedsInput {
		state = f[0] // the tool, without its argument: the row is narrow
	}
	meta := state
	if isWorking(ag.Status) {
		meta += " · " + elapsed(ag, m.opts.Now())
	}
	return dayLine(sel, w, seg{}, sg(lead, stFaint), sg(branch, stFaint), sg("■", fg(engineColor(k))), sg(" ", plainSt),
		sg(fit(cmpOr(ag.Name, ag.ID), 14), nameSt), sg(" ", plainSt), sg("●", fg(statusColor(agentDot(ag.Status, ag.NeedsInput)))),
		sg(" "+meta, stDim))
}

// agentNode is a task's agent as a node: the lists' nested row, whose thread opens.
func (m *Model) agentNode(task *authapi.ThreadSummary, ag authapi.AgentSummary) node {
	return node{kind: colSub, key: ag.ID, name: cmpOr(ag.Name, ag.ID), status: agentDot(ag.Status, ag.NeedsInput),
		th: m.agentThread(task, ag), ag: &ag, body: [3]string{agentState(ag, false), engineLabel(ag.Engine, ag.Model), task.Title}}
}

// kidsLine is a thread card's last line: a task's agents, or its sub-agents; for the lead or a
// manager, the threads it started (threads of their own, never its agents).
func kidsLine(t *authapi.ThreadSummary) string {
	if isBoss(t) {
		return plural(len(startedThreads(t)), "thread") + " started"
	}
	if len(t.Agents) > 0 {
		return taskMeta(t)
	}
	return plural(len(t.SubAgents), "sub-agent")
}

// isBoss: the lead (today's or an earlier day's) or a project's manager. The threads it starts
// are threads of their own in their projects, not its agents or sub-agents.
func isBoss(t *authapi.ThreadSummary) bool {
	return t != nil && (t.Kind == "lead" || t.Kind == "manager" || t.Kind == authapi.LeadPastKind)
}

// startedThreads are the threads the lead or a manager started (an older authority lists them as
// its sub-agents).
func startedThreads(t *authapi.ThreadSummary) []authapi.SubAgentSummary {
	if t.StartedThreads != nil {
		return t.StartedThreads
	}
	return t.SubAgents
}

// taskMeta is a task's line in a list: "task · 3 agents · 2 working · $2.84".
func taskMeta(t *authapi.ThreadSummary) string {
	working, cost := 0, t.Cost
	for _, a := range t.Agents {
		if isWorking(a.Status) {
			working++
		}
		cost += a.Cost
	}
	parts := []string{"task", plural(len(t.Agents), "agent")}
	if working > 0 {
		parts = append(parts, fmt.Sprintf("%d working", working))
	}
	if cost > 0 {
		parts = append(parts, fmt.Sprintf("$%.2f", cost))
	}
	return strings.Join(parts, " · ")
}

// ---- keys ----

// agentKey takes a key while a task's or an agent's conversation is open; ok is false for the
// ones it leaves to the conversation.
func (m *Model) agentKey(k tea.KeyMsg) (bool, tea.Cmd) {
	task := m.openTask()
	if task == nil {
		return false, nil
	}
	s := k.String()
	if !m.roster.keys { // the composer has them: esc takes them back, unless it interrupts
		if s == "esc" && !m.working() && m.chat.LinkSel() < 0 {
			m.roster.keys = true
			m.chat.Blur()
			m.repaint()
			return true, nil
		}
		return false, nil
	}
	inAgent := m.convID != task.ID
	n := len(task.Agents) + 1
	if !inAgent && task.Decision != nil {
		if ok, cmd := m.decisionKey(task, s); ok {
			m.repaint()
			return true, cmd
		}
	}
	switch s {
	case "up", "k", "down", "j":
		if inAgent {
			return false, nil // the transcript scrolls
		}
		d := 1
		if s == "up" || s == "k" {
			d = -1
		}
		m.roster.sel = min(max(m.roster.sel+d, 0), n-1)
		return true, nil
	case "[", "]":
		if !inAgent {
			return true, nil
		}
		i := agentIndex(task, m.convID) + 1
		if s == "[" {
			i--
		} else {
			i++
		}
		if i < 1 || i >= n {
			return true, nil // no wrap: the orchestrator is esc away
		}
		m.roster.sel = i
		return true, m.showConv(task.Agents[i-1].ID)
	case "x":
		return true, m.interruptAgent(task, inAgent)
	case "enter":
		if inAgent || m.roster.sel == 0 { // talk to it
			return true, m.typeHere()
		}
		return true, m.showConv(task.Agents[m.roster.sel-1].ID)
	case "esc":
		if inAgent {
			m.roster.sel = agentIndex(task, m.convID) + 1
			return true, m.showConv(task.ID)
		}
		// Back to the list, without interrupting: x does that here.
		if m.tab == tabThread {
			m.closeConv()
		} else {
			m.dockFocus = false
			m.chat.Blur()
		}
		return true, nil
	case "@":
		cmd := m.typeHere()
		m.chat.SetValue("@")
		return true, cmd
	}
	if k.Type == tea.KeyRunes && !k.Alt { // typing: the composer takes the keys, and this one
		cmd := m.typeHere()
		c2, act := m.chat.Key(k)
		return true, tea.Batch(cmd, c2, m.doChat(act))
	}
	return false, nil
}

// typeHere gives the composer the keys.
func (m *Model) typeHere() tea.Cmd {
	m.roster.keys = false
	m.repaint() // esc interrupts again
	return m.chat.Focus()
}

// showConv switches the open conversation to a task's or an agent's, in place: full screen
// stays full screen, the docked panel stays docked. The block (or bar) keeps the keys.
func (m *Model) showConv(id string) tea.Cmd {
	m.convID, m.convSub, m.mgr, m.linkBack = id, "", nil, nil
	m.roster.keys = true
	m.chat.SetValue("")
	m.chat.Blur()
	m.layoutConversation()
	m.refreshConversation()
	if len(m.events[id]) > 0 {
		return nil
	}
	return m.fetchEvents(id, "")
}

// interruptAgent is x: the open agent, or the block's selection (the orchestrator interrupts
// the task's own turn).
func (m *Model) interruptAgent(task *authapi.ThreadSummary, inAgent bool) tea.Cmd {
	id, name := task.ID, "orchestrator"
	switch {
	case inAgent:
		if i := agentIndex(task, m.convID); i >= 0 {
			id, name = m.convID, task.Agents[i].Name
		}
	case m.roster.sel > 0 && m.roster.sel <= len(task.Agents):
		a := task.Agents[m.roster.sel-1]
		id, name = a.ID, a.Name
	}
	m.flash = "Interrupted " + name
	c, tid := m.c, task.ID
	if id == tid {
		return func() tea.Msg { return sentMsg{c.Interrupt(tid)} }
	}
	return func() tea.Msg { return sentMsg{c.InterruptAgents(tid, []string{name})} }
}

// routeAt is where a message typed in a task's composer goes: "@name text" to that agent
// (without the @name), anything else to the open conversation. ok is false for an @name that
// isn't one of the task's agents.
func routeAt(task *authapi.ThreadSummary, open, text string) (id, body, name string, ok bool) {
	if task == nil || !strings.HasPrefix(text, "@") {
		return open, text, "", true
	}
	head, rest, _ := strings.Cut(text[1:], " ")
	head = strings.TrimRight(head, ":,")
	if strings.EqualFold(head, "orchestrator") {
		return task.ID, strings.TrimSpace(rest), "orchestrator", true
	}
	a := agentByName(task, head)
	if a == nil {
		return "", "", head, false
	}
	return a.ID, strings.TrimSpace(rest), a.Name, true
}

// agentChips are the footer's keys while a task's or an agent's conversation is open.
func (m *Model) agentChips(back string) []string {
	task := m.openTask()
	if task == nil {
		return nil
	}
	if !m.roster.keys {
		return []string{chip("enter", "send"), chip("@name", "one agent"), chip("esc", "agents"), chip("tab", "list"), chip("ctrl+c", "quit")}
	}
	if m.convID == task.ID && task.Decision != nil {
		return []string{chip("1-"+strconv.Itoa(len(task.Decision.Options)), "answer"), chip("x", "decline"), chip("↑↓", "agent"), chip("enter", "open agent"), chip("esc", back)}
	}
	if m.convID != task.ID {
		return []string{chip("[ ]", "prev/next agent"), chip("x", "interrupt"), chip("esc", "back to the task"), chip("enter", "message it"), chip("↑↓", "scroll")}
	}
	return []string{chip("↑↓", "agent"), chip("enter", "open agent"), chip("@", "message one"), chip("x", "interrupt one"), chip("esc", back), chip("ctrl+c", "quit")}
}
