package authtui

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/charmbracelet/x/ansi"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// taskThreads is a task in project proj with three agents, as the pack carries it at now: the
// task (its orchestrator idle), impl-claude running a test, impl-codex editing, critic queued.
// The agents are threads of their own too.
func taskThreads(now time.Time, proj string) []authapi.ThreadSummary {
	ts := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	agents := []authapi.AgentSummary{
		{ID: "a-claude", Name: "impl-claude", Role: "implementer", Status: "running", Model: "opus", Step: "Bash go test ./cart/... -run Rounding",
			Tokens: 204_000, Cost: 1.62, Created: ts(14 * time.Minute), Authority: "mac", Budget: &authapi.Budget{USD: 4},
			Provider: "anthropic", Account: "work", Branch: "task/cart-rounding-claude"},
		{ID: "a-codex", Name: "impl-codex", Role: "implementer", Status: "running", Engine: "codex", Model: "gpt-5.5", Step: "edit money.go",
			Tokens: 131_000, Created: ts(14 * time.Minute), Authority: "mac"},
		{ID: "a-critic", Name: "critic", Role: "reviewer", Status: "provisioning", Engine: "harness", Model: "deepseek/v4", Authority: "mac"},
	}
	out := []authapi.ThreadSummary{{ID: "t-task", Project: proj, Title: "Fix multi-currency rounding", Status: "idle", Authority: "mac",
		Model: "opus", Cost: 0.41, Tokens: 38_000, Created: ts(17 * time.Minute), Updated: ts(0), Agents: agents}}
	for _, a := range agents {
		out = append(out, authapi.ThreadSummary{ID: a.ID, Project: proj, Title: a.Name, Name: a.Name, Role: a.Role, Status: a.Status,
			Authority: "mac", Parent: "t-task", ParentAuthority: "mac", Engine: a.Engine, Model: a.Model, Step: a.Step,
			Tokens: a.Tokens, Cost: a.Cost, Created: a.Created, Updated: ts(time.Minute)})
	}
	return out
}

var taskNow = time.Date(2026, 12, 2, 10, 17, 0, 0, time.UTC)

// bootTask is boot on the usual fixture with the task added to project web, as the all-time list.
func bootTask(t *testing.T, w, h int) (*Model, *fake) {
	t.Helper()
	f := newFake(t)
	f.pack.Authorities[0].Threads = append(f.pack.Authorities[0].Threads, taskThreads(taskNow, "web")...)
	m := boot(t, f, w, h)
	m.opts.Now = func() time.Time { return taskNow }
	m.packList = true
	return m, f
}

// bootDailyTask is the daily fixture with the task among today's threads (its agents too, as
// the days list them).
func bootDailyTask(t *testing.T, w, h int) (*Model, *fake) {
	t.Helper()
	f := newFake(t)
	pack, days := dailyFixture()
	ths := taskThreads(dailyNow, pRux)
	pack.Authorities[0].Threads = append(pack.Authorities[0].Threads, ths...)
	var dts []authapi.DayThread
	for _, th := range ths {
		dts = append(dts, authapi.DayThread{ID: th.ID, Title: th.Title, Project: th.Project, Status: th.Status, Last: at(0), Created: th.Created, New: true})
	}
	days.Days[0].Threads = append(dts, days.Days[0].Threads...)
	f.pack, f.days = pack, &days
	m := boot(t, f, w, h)
	m.opts.Now = func() time.Time { return dailyNow }
	m.persona = authapi.Persona{Name: "jarvis", Setup: true}
	m.packList = true
	runCmd(m, m.fetchDays())
	if !m.dailyOn() {
		t.Fatal("the daily view isn't on")
	}
	return m, f
}

func (f *fake) stops() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.stopped, " ")
}

func (f *fake) sends() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.sent, "\n")
}

// The all-time list: the task is one row with its agents nested under it, and the agents
// aren't rows of their own; enter on one opens its conversation.
func TestTaskListNestsAgents(t *testing.T) {
	m, _ := bootTask(t, 120, 50)
	for _, g := range m.groups() {
		for _, th := range g.threads {
			if th.Parent == "t-task" {
				t.Fatalf("agent %s is a row of its own", th.ID)
			}
		}
	}
	v := plain(m.View())
	for _, want := range []string{"Fix multi-currency rounding", "task · 3 agents · 2 working · $2.03", "├ ■ impl-claude", "● Bash · 14m", "├ ■ impl-codex", "└ ■ critic", "● queued"} {
		if !strings.Contains(v, want) {
			t.Fatalf("the list has no %q:\n%s", want, v)
		}
	}
	for range 30 {
		if n := m.current(); n != nil && n.ag != nil && n.ag.Name == "impl-codex" {
			break
		}
		press(m, "down")
	}
	if n := m.current(); n == nil || n.ag == nil || n.ag.Name != "impl-codex" {
		t.Fatalf("can't select the nested agent: %+v", m.current())
	}
	press(m, "enter")
	if m.tab != tabThread || m.convID != "a-codex" {
		t.Fatalf("enter on the agent: tab %v conv %q", m.tab, m.convID)
	}
	v = plain(m.View())
	if !strings.Contains(v, "‹ impl-codex  codex/gpt-5.5") || !strings.Contains(v, "agent 3 of 4") || !strings.Contains(v, "to impl-codex") {
		t.Fatalf("the agent's bar or composer:\n%s", v)
	}
}

// The daily list nests them too, and the docked task shows its AGENTS block.
func TestDailyTaskNestsAgents(t *testing.T) {
	m, _ := bootDailyTask(t, 160, 50)
	rows := m.dayRows()
	var keys []string
	for _, r := range rows {
		if r.kind == rowThread || r.kind == rowAgent {
			keys = append(keys, r.key)
		}
	}
	if got := strings.Join(keys, " "); !strings.Contains(got, "t:t-task a:a-claude a:a-codex a:a-critic t:") || strings.Contains(got, "t:a-") {
		t.Fatalf("daily rows: %s", got)
	}
	selectRow(t, m, "t:t-task")
	left, v := leftCol(m), plain(m.View())
	if !strings.Contains(left, "task · 3 agents · 2 working · $2.03") || !strings.Contains(left, "└ ■ critic") {
		t.Fatalf("the list:\n%s", left)
	}
	if !strings.Contains(v, "AGENTS") || !strings.Contains(v, "❯ ● orchestrator") || !strings.Contains(v, "to orchestrator") {
		t.Fatalf("the docked task:\n%s", v)
	}
	selectRow(t, m, "a:a-claude")
	if m.convID != "a-claude" || !strings.Contains(plain(m.View()), "‹ impl-claude") {
		t.Fatalf("the docked agent: %q\n%s", m.convID, plain(m.View()))
	}
	press(m, "enter")
	if !m.dockFocus || !m.roster.keys || m.chat.Focused() {
		t.Fatalf("enter on the agent: dock %v keys %v composer %v", m.dockFocus, m.roster.keys, m.chat.Focused())
	}
}

// The AGENTS block: the orchestrator first, then one row per agent in fixed columns.
func TestTaskRosterBlock(t *testing.T) {
	m, _ := bootTask(t, 160, 45)
	runCmd(m, m.openConv("t-task", ""))
	block := plain(strings.Join(m.agentBlock(m.convW()), "\n"))
	lines := strings.Split(block, "\n")
	if len(lines) != 6 || !strings.HasPrefix(strings.TrimSpace(lines[0]), "AGENTS") || !strings.HasSuffix(lines[0], "cost   tok   bud   time") {
		t.Fatalf("block:\n%s", block)
	}
	for i, want := range [][]string{
		{"❯ ● orchestrator", "claude-code/opus", "‖ waiting", "$0.41", "38k", "17m"},
		{"● impl-claude", "claude-code/opus", "Bash go test ./cart/... -run Rounding", "$1.62", "204k", "40%", "14m"},
		{"● impl-codex", "codex/gpt-5.5", "edit money.go", "–", "131k", "14m"},
		{"● critic", "deepseek/v4", "queued", "–", "0", "–"},
	} {
		for _, w := range want {
			if !strings.Contains(lines[i+1], w) {
				t.Fatalf("row %d has no %q:\n%s", i, w, block)
			}
		}
	}
	// Fixed columns: the cost column lines up.
	col := func(l, s string) int { return utf8.RuneCountInString(l[:strings.Index(l, s)]) }
	if col(lines[1], "$0.41") != col(lines[2], "$1.62") || col(lines[2], "204k") != col(lines[3], "131k") {
		t.Fatalf("columns don't line up:\n%s", block)
	}
	if v := plain(m.View()); !strings.Contains(v, "Read auth.go") {
		t.Fatalf("no transcript under the block:\n%s", v)
	}
}

// ↑↓ move in the block, enter opens an agent, [ ] go to its neighbours, esc goes back to the
// task, then to the list. x interrupts the selected agent; no tab binding cycles agents.
func TestTaskRosterKeys(t *testing.T) {
	m, f := bootTask(t, 120, 45)
	runCmd(m, m.openConv("t-task", ""))
	if !m.roster.keys || m.chat.Focused() {
		t.Fatal("the block doesn't have the keys")
	}
	press(m, "down", "down")
	if m.roster.sel != 2 {
		t.Fatalf("sel %d", m.roster.sel)
	}
	press(m, "x")
	if f.stops() != "t-task/agents:impl-codex" {
		t.Fatalf("x: %q", f.stops())
	}
	press(m, "enter")
	if m.convID != "a-codex" || m.tab != tabThread {
		t.Fatalf("enter: %q", m.convID)
	}
	press(m, "]")
	if m.convID != "a-critic" {
		t.Fatalf("]: %q", m.convID)
	}
	press(m, "]") // the last: stays
	press(m, "[", "[")
	if m.convID != "a-claude" {
		t.Fatalf("[ [: %q", m.convID)
	}
	press(m, "esc")
	if m.convID != "t-task" || m.roster.sel != 1 || m.tab != tabThread {
		t.Fatalf("esc in the agent: %q sel %d", m.convID, m.roster.sel)
	}
	press(m, "esc")
	if m.tab != tabPack {
		t.Fatal("esc on the task didn't go back")
	}
	if f.stops() != "t-task/agents:impl-codex" {
		t.Fatalf("esc interrupted: %q", f.stops())
	}
	runCmd(m, m.openConv("t-task", ""))
	press(m, "tab")
	if m.tab != tabPack {
		t.Fatal("tab is the list's")
	}
}

// The task's composer talks to the orchestrator; @name text goes to that agent; inside an
// agent it talks to the agent.
func TestTaskComposerRoutesAtName(t *testing.T) {
	m, f := bootTask(t, 120, 45)
	runCmd(m, m.openConv("t-task", ""))
	if !strings.Contains(plain(m.View()), "to orchestrator  (@name: one agent)") {
		t.Fatalf("no to line:\n%s", plain(m.View()))
	}
	press(m, "@")
	if m.roster.keys || m.chat.Value() != "@" {
		t.Fatalf("@: keys %v value %q", m.roster.keys, m.chat.Value())
	}
	m.Update(keyRunes("impl-codex also cover JPY"))
	press(m, "enter")
	m.Update(keyRunes("how is it going?"))
	press(m, "enter")
	m.Update(keyRunes("@nobody hi"))
	press(m, "enter")
	if m.chat.Value() != "@nobody hi" || !strings.Contains(m.flash, "no agent named nobody") {
		t.Fatalf("unknown agent: value %q flash %q", m.chat.Value(), m.flash)
	}
	m.chat.SetValue("")
	press(m, "esc") // the block takes the keys back
	if !m.roster.keys {
		t.Fatal("esc didn't give the block the keys")
	}
	press(m, "down", "enter") // into impl-claude
	press(m, "h")             // typing hands the keys to the composer
	m.Update(keyRunes("i there"))
	press(m, "enter")
	want := "a-codex:also cover JPY\nt-task:how is it going?\na-claude:hi there"
	if got := f.sends(); got != want {
		t.Fatalf("sent:\n%s\nwant:\n%s", got, want)
	}
}

// The block is drawn only when what it shows changes: never for a spinner frame (the lag #29
// fixed), once for an agent.status that changes a row.
func TestTaskRosterRendersOnlyOnChange(t *testing.T) {
	m, _ := bootTask(t, 160, 45)
	runCmd(m, m.openConv("t-task", ""))
	m.View()
	before := m.roster.cache.renders
	if before == 0 {
		t.Fatal("the block was never drawn")
	}
	for range 200 {
		m.Update(spinner.TickMsg{ID: m.chat.Tr.Spin.ID()})
		m.View()
	}
	m.Update(keyRunes("@")) // typing in the composer doesn't redraw it either
	m.Update(keyRunes("impl"))
	m.View()
	m.chat.SetValue("")
	if n := m.roster.cache.renders - before; n != 1 { // the one for the block losing the keys to the composer
		t.Fatalf("%d redraws over 200 spinner frames and typing", n)
	}
	before = m.roster.cache.renders
	st := authapi.AgentStatus{Task: "t-task", Authority: "mac", Agent: m.threadByID("t-task").Agents[1]}
	st.Agent.Step, st.Agent.Tokens = "Bash go test ./...", 140_000
	b, _ := json.Marshal(authapi.PackEvent{Type: authapi.EventAgentStatus, Data: st})
	m.Update(feedMsg{SSE{Name: authapi.EventAgentStatus, Data: string(b)}})
	for range 20 {
		m.Update(spinner.TickMsg{ID: m.chat.Tr.Spin.ID()})
		m.View()
	}
	if n := m.roster.cache.renders - before; n != 1 {
		t.Fatalf("%d redraws for one agent.status", n)
	}
	if v := plain(m.View()); !strings.Contains(v, "Bash go test ./...") || !strings.Contains(v, "140k") {
		t.Fatalf("the status didn't show:\n%s", v)
	}
}

// BenchmarkTaskFrame is a spinner frame of an open task: the block costs a key compare.
func BenchmarkTaskFrame(b *testing.B) {
	f := newFake(b)
	f.pack.Authorities[0].Threads = append(f.pack.Authorities[0].Threads, taskThreads(taskNow, "web")...)
	m := New(NewClient(f.srv.URL), Options{Now: func() time.Time { return taskNow }})
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 45})
	m.Update(packMsg{f.pack})
	m.openConv("t-task", "")
	m.View()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.Update(spinner.TickMsg{ID: m.chat.Tr.Spin.ID()})
		m.View()
	}
}

// The text snapshots of a task, for looking at:
// TASK_DUMP=/tmp go test ./internal/rux/authtui -run TestTaskDump
// writes tui-task-160.txt (the daily list with the task docked) and tui-agent-90.txt (one agent
// full screen at 90 columns), and .ansi versions with the colors.
func TestTaskDump(t *testing.T) {
	dir := os.Getenv("TASK_DUMP")
	if dir == "" {
		t.Skip("TASK_DUMP names the directory")
	}
	lipgloss.SetColorProfile(termenv.TrueColor) // the .ansi files keep the colors
	write := func(name string, m *Model) {
		v := m.View()
		var b strings.Builder
		for _, l := range strings.Split(plain(v), "\n") {
			b.WriteString(strings.TrimRight(l, " ") + "\n")
		}
		if err := os.WriteFile(dir+"/"+name+".txt", []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir+"/"+name+".ansi", []byte(v+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m, _ := bootDailyTask(t, 160, 48)
	selectRow(t, m, "t:t-task")
	press(m, "enter")
	write("tui-task-160", m)
	m, _ = bootDailyTask(t, 90, 40)
	selectRow(t, m, "a:a-claude")
	press(m, "enter")
	write("tui-agent-90", m)
}

// Decisions stay available while viewing the parent thread and its agent roster.
func TestTaskDecisionInThread(t *testing.T) {
	f := newFake(t)
	ths := taskThreads(taskNow, "web")
	ag := ths[0].Agents
	ag[0].Status, ag[1].Status, ag[2].Status = "idle", "idle", "idle"
	ag[0].Result = &authapi.AgentResult{Summary: "rounds once", Status: "done", Fields: authapi.Fields{{Key: "sources", Value: 7.0}, {Key: "confidence", Value: "high"}}, Reported: taskNow.Add(-2 * time.Minute).Format(time.RFC3339)}
	ag[0].Work = &authapi.AgentWork{Commit: "abc", Diff: authapi.DiffSize{Added: 97, Deleted: 7, Files: 2, Known: true}}
	ag[1].Result = &authapi.AgentResult{Summary: "SumExact", Fields: authapi.Fields{{Key: "confidence", Value: "medium"}, {Key: "transactional", Value: false}}, Reported: taskNow.Add(-1 * time.Minute).Format(time.RFC3339)}
	ag[2].Result = &authapi.AgentResult{Summary: "**Recommend impl-claude.** Smaller.", Fields: authapi.Fields{{Key: "recommend", Value: "impl-claude"}}, Reported: taskNow.Format(time.RFC3339)}
	ths[0].Decision = &authapi.Decision{ID: "d1", Question: "Which becomes the PR?", Default: "a", Options: []authapi.DecisionOption{
		{ID: "a", Label: "impl-claude's", Does: "opens a PR from rux/t-task/impl-claude"}, {ID: "b", Label: "impl-codex's"}, {ID: "c", Label: "Keep going"}}}
	f.pack.Authorities[0].Threads = append(f.pack.Authorities[0].Threads, ths...)
	m := boot(t, f, 140, 45)
	m.opts.Now = func() time.Time { return taskNow }
	m.packList = true
	runCmd(m, m.openConv("t-task", ""))
	block := plain(strings.Join(m.agentBlock(m.convW()), "\n"))
	for _, want := range []string{"AGENTS", "Which becomes the PR?", "1  impl-claude's (suggested)", "3  Keep going", "x  decline"} {
		if !strings.Contains(block, want) {
			t.Errorf("thread controls lack %q:\n%s", want, block)
		}
	}
	if v := plain(m.View()); !strings.Contains(v, "1-3  answer") || !strings.Contains(v, "x  decline") {
		t.Errorf("no answer keys in the footer:\n%s", v)
	}
	press(m, "2")
	if got := f.stops(); !strings.Contains(got, "t-task/decision:d1:b:false") {
		t.Fatalf("answer: %q", got)
	}
	if !strings.Contains(m.flash, "Answered impl-codex's: PR #12") {
		t.Errorf("flash: %q", m.flash)
	}
	press(m, "x")
	if got := f.stops(); !strings.Contains(got, "t-task/decision:d1::true") {
		t.Fatalf("decline: %q", got)
	}

}

// An agent's bar says where it works: its workspace in its task's guest (with read access if so),
// or a guest of its own. A role is only a label.
func TestAgentBarSaysWhere(t *testing.T) {
	now := time.Now()
	task := taskThreads(now, "acme/shop")[0]
	task.Agents[0].Workspace, task.Agents[0].Worktree = "worktree", "/home/u/work/shop/.rux/wt/impl-claude"
	task.Agents[1].Workspace = "own-guest"
	task.Agents[2].Workspace, task.Agents[2].Access = "none", "write"
	rows := []rosterRow{agentRow(authapi.AgentSummary{Name: "orchestrator"}, now, true)}
	for _, a := range task.Agents {
		rows = append(rows, agentRow(a, now, false))
	}
	for id, want := range map[string]string{
		"a-claude": "shared guest · wt/impl-claude",
		"a-codex":  "implementer · own guest",
		"a-critic": "reviewer · shared guest · no checkout",
	} {
		bar := ansi.Strip(strings.Join(drawAgentBar(&task, rows, id, 200), "\n"))
		if !strings.Contains(bar, want) {
			t.Errorf("%s's bar lacks %q:\n%s", id, want, bar)
		}
		if id == "a-critic" && strings.Contains(bar, "read") {
			t.Errorf("a reviewer without access read shows as read:\n%s", bar)
		}
	}
	task.Agents[2].Access = "read"
	rows[3] = agentRow(task.Agents[2], now, false)
	if bar := ansi.Strip(strings.Join(drawAgentBar(&task, rows, "a-critic", 200), "\n")); !strings.Contains(bar, "no checkout · read") {
		t.Errorf("access read:\n%s", bar)
	}
	if agentExtra(&task, "a-claude") == agentExtra(&authapi.ThreadSummary{Agents: append([]authapi.AgentSummary{{ID: "a-claude"}}, task.Agents[1:]...)}, "a-claude") {
		t.Error("agentExtra ignores where an agent works")
	}
}

// Spend: the AGENTS block's task line against its limit, and the agent bar's estimate, plan,
// token breakdown, budget meter and quota.
func TestRosterSpend(t *testing.T) {
	now := time.Now()
	task := &authapi.ThreadSummary{ID: "T", Title: "fix rounding", Status: "running", Created: now.Format(time.RFC3339),
		Spend: &authapi.TaskSpend{USD: 8.6, Tokens: 2_400_000, Limit: &authapi.Budget{USD: 10}, Pct: 86},
		Agents: []authapi.AgentSummary{{ID: "A", Name: "impl-claude", Status: "running", Model: "opus", Cost: 1.8, Tokens: 1_300_000,
			Provider: "anthropic", Account: "work", Budget: &authapi.Budget{USD: 2.5},
			Usage: &authapi.Usage{Plan: authapi.PlanSubscription, BudgetPct: 72, Tokens: authapi.Tokens{Input: 7000, Output: 21000, CacheRead: 1_200_000, CacheWrite: 107000},
				Quota: []authapi.Quota{{Name: "5h", UsedPct: 42}}}}}}
	m := &Model{opts: Options{Now: func() time.Time { return now }}}
	rows := m.rosterRows(task)
	block := plain(strings.Join(drawRoster(rows, 140, 0, false, task.Spend), "\n"))
	if !strings.Contains(block, "task $8.60 est. · 2.4M tok · limit $10 █████████░ 86%") || !strings.Contains(block, "72%") {
		t.Fatalf("block:\n%s", block)
	}
	bar := plain(strings.Join(drawAgentBar(task, rows, "A", 160), "\n"))
	for _, want := range []string{"budget $2.5 ██████░░ 72%", "$1.80 est., covered by plan", "1.3M tok (in 7k · out 21k · cache 1.3M)", "anthropic@work quota 5h 42%"} {
		if !strings.Contains(bar, want) {
			t.Errorf("agent bar lacks %q:\n%s", want, bar)
		}
	}
}

// Rounds: a header line over each round's agents, in order, with how it's doing and its cost;
// each agent's result follows its name in its round; ↑↓ still move by agent.
func TestTaskRosterRounds(t *testing.T) {
	rows := []rosterRow{
		agentRow(authapi.AgentSummary{ID: "T", Name: "orchestrator", Status: "idle"}, time.Now(), true),
		agentRow(authapi.AgentSummary{ID: "A", Name: "impl-a", Status: "idle", Cost: 1.62, Round: 1, Result: &authapi.AgentResult{Summary: "Rounds **once**.\nMore.", Status: "done"}}, time.Now(), false),
		agentRow(authapi.AgentSummary{ID: "B", Name: "impl-b", Status: "idle", Cost: 0.88, Round: 1, Result: &authapi.AgentResult{Summary: "SumExact.", Status: "done"}}, time.Now(), false),
		agentRow(authapi.AgentSummary{ID: "C", Name: "critic", Status: "running", Cost: 0.31, Round: 2}, time.Now(), false),
	}
	block := plain(strings.Join(drawRoster(rows, 120, 3, true, nil), "\n"))
	lines := strings.Split(block, "\n")
	want := []string{"AGENTS", "orchestrator", "ROUND 1 · 2 agents · 2 reported · $2.50", "impl-a", "impl-b", "ROUND 2 · 1 agent · 1 working · $0.31", "❯ ● critic"}
	if len(lines) < len(want) {
		t.Fatalf("block:\n%s", block)
	}
	for i, w := range want {
		if !strings.Contains(lines[i], w) {
			t.Fatalf("line %d has no %q:\n%s", i, w, block)
		}
	}
	if !strings.Contains(lines[3], "reported done: Rounds once.") || strings.Contains(lines[3], "More.") {
		t.Errorf("impl-a's result: %q", lines[3])
	}
	// No rounds known: no headers, as before.
	for i := range rows {
		rows[i].round = 0
	}
	if b := plain(strings.Join(drawRoster(rows, 120, 0, true, nil), "\n")); strings.Contains(b, "ROUND") {
		t.Errorf("headers with no rounds:\n%s", b)
	}
}

// A manager's or the lead's threads are threads, never its agents or sub-agents: the manager's card
// counts the threads it started, the sub-agents column stays empty for it, and a thread an older
// build's manager started with a name talks like a thread, not like an agent.
func TestBossThreadsAreThreads(t *testing.T) {
	mgr := &authapi.ThreadSummary{ID: "M", Kind: "manager", Project: "web", Authority: "mac", Status: "idle",
		SubAgents:      []authapi.SubAgentSummary{{ID: "W1", Name: "fix totals", Status: "running"}, {ID: "W2", Name: "fixtures", Status: "idle"}},
		StartedThreads: []authapi.SubAgentSummary{{ID: "W1", Name: "fix totals", Status: "running"}, {ID: "W2", Name: "fixtures", Status: "idle"}}}
	if got := kidsLine(mgr); got != "2 threads started" {
		t.Errorf("manager card: %q", got)
	}
	old := &authapi.ThreadSummary{ID: "L", Kind: "lead", SubAgents: []authapi.SubAgentSummary{{ID: "W3"}}} // an older authority: no started_threads
	if got := kidsLine(old); got != "1 thread started" {
		t.Errorf("lead card: %q", got)
	}
	w := &authapi.ThreadSummary{ID: "W2", Title: "fixtures", Name: "fixtures", Parent: "M", StartedBy: "M", Worker: true, Project: "web", Authority: "mac", Status: "idle"}
	c := buildConv(convSource{t: w})
	if strings.Contains(c.Placeholder, "it reads it when its step ends") || c.Placeholder != "Message this thread" {
		t.Errorf("a manager's thread's composer: %q", c.Placeholder)
	}
	agent := &authapi.ThreadSummary{ID: "A", Title: "impl", Name: "impl", Parent: "T", StartedBy: "T", Project: "web", Authority: "mac", Status: "idle"}
	if c := buildConv(convSource{t: agent}); !strings.Contains(c.Placeholder, "Message impl") {
		t.Errorf("a task's agent's composer: %q", c.Placeholder)
	}
}

// Another authority's thread takes messages on the pack leader, and is read-only on another
// member, whose composer says where to act on it.
func TestConvRemoteThread(t *testing.T) {
	th := &authapi.ThreadSummary{ID: "T", Title: "fix it", Authority: "b"}
	if c := buildConv(convSource{t: th, here: "a", leader: "a"}); c.ReadOnly {
		t.Errorf("read-only on the leader: %+v", c)
	}
	if c := buildConv(convSource{t: th, here: "b", leader: "a"}); c.ReadOnly {
		t.Errorf("read-only on its own authority: %+v", c)
	}
	c := buildConv(convSource{t: th, here: "c", leader: "a"})
	if !c.ReadOnly || c.Attach || c.Placeholder != "runs on b · read-only here: act on it on b or on the pack leader, a" {
		t.Errorf("on member c: read-only %v, placeholder %q", c.ReadOnly, c.Placeholder)
	}
	if c := buildConv(convSource{t: th, here: "c", leader: "b"}); c.Placeholder != "runs on b · read-only here: act on it on b" {
		t.Errorf("when b leads, on c: %q", c.Placeholder)
	}
}
