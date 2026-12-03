package rux

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// taskFixture is a task (a worker thread) and agents made directly, without guests.
func taskFixture(t *testing.T) (*server, *thread) {
	t.Helper()
	s, _, _ := testServer(t)
	task := taskThread(t, s, threadMeta{ID: "T", Token: "T-tok", Status: "idle", Title: "fix rounding", Project: "p", PromptSent: true})
	return s, task
}

func taskThread(t *testing.T, s *server, m threadMeta) *thread {
	t.Helper()
	if m.Backend == "" {
		m.Backend = "rox"
	}
	if m.Created.IsZero() {
		m.Created = time.Now()
	}
	th, err := openThread(filepath.Join(s.dataDir, "threads", m.ID), &m)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.threads[m.ID] = th
	s.mu.Unlock()
	s.attach(th)
	return th
}

func addAgent(t *testing.T, s *server, task *thread, id, name, role string) *thread {
	t.Helper()
	return taskThread(t, s, threadMeta{ID: id, Token: id + "-tok", Status: "idle", Title: name, Project: task.meta.Project, Parent: task.meta.ID,
		Name: name, Role: role, PromptSent: true, Created: time.Now().Add(time.Duration(len(s.threads)) * time.Millisecond)})
}

func emit(th *thread, ev string) {
	th.mu.Lock()
	th.appendLocked("runner", 0, json.RawMessage(ev))
	th.statusFromEventLocked(json.RawMessage(ev))
	th.mu.Unlock()
}

func toolText(t *testing.T) func([]any, error) string {
	return func(out []any, err error) string { return toolTextOf(t, out, err) }
}

func toolTextOf(t *testing.T, out []any, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	var parts []struct{ Text string }
	json.Unmarshal(b, &parts)
	var s []string
	for _, p := range parts {
		s = append(s, p.Text)
	}
	return strings.Join(s, "\n")
}

// start_thread takes name, role, engine, account and budget; an agent keeps them in its meta (saved
// with it), in its summary, in its task's roster and pack summary, and in list_threads.
func TestStartThreadAgentFields(t *testing.T) {
	withAccounts(t, []rixAccount{
		{Provider: "anthropic", Name: "work", Kind: "oauth", Agent: "claude"},
		{Provider: "openai", Name: "client-x", Kind: "api_key", Agent: "codex"},
	})
	s, _ := resourceServer(t)
	t.Cleanup(func() { settle(t, s) })
	s.mu.Lock()
	p := s.ensureProjectLocked("https://github.com/acme/shop.git")
	p.Model = "opus"
	p.Accounts = map[string]string{"openai": "client-x"} // the accounts its agents may use
	s.mu.Unlock()
	task, err := s.createThread(createReq{Project: p.ID, Prompt: "fix the cart rounding", Title: "Fix rounding"})
	if err != nil {
		t.Fatal(err)
	}
	out := toolText(t)(s.callManagerTool(task, "start_thread", json.RawMessage(`{"prompt":"implement it","title":"codex try","name":"impl-codex","role":"implementer","engine":"codex","model":"gpt-5.5","account":"client-x","budget":{"usd":4,"minutes":30}}`)))
	if !strings.Contains(out, "Started agent impl-codex") || !strings.Contains(out, "rux:thread/"+task.meta.ID+"/impl-codex") {
		t.Fatalf("start_thread: %s", out)
	}
	toolText(t)(s.callManagerTool(task, "start_thread", json.RawMessage(`{"prompt":"review it","role":"reviewer"}`)))
	kids := s.childrenOf(task)
	if len(kids) != 2 {
		t.Fatalf("%d agents", len(kids))
	}
	codex, rev := kids[0].view(), kids[1].view()
	if codex.Name != "impl-codex" || codex.Role != "implementer" || codex.Model != "codex/gpt-5.5" || codex.Accounts["openai"] != "client-x" ||
		codex.Budget == nil || codex.Budget.USD != 4 || codex.Budget.Minutes != 30 || codex.Parent != task.meta.ID {
		t.Errorf("codex agent: %+v", codex)
	}
	// No engine: the task's (its model, not the project's for another engine); the name from the role.
	if rev.Name != "reviewer" || rev.Role != "reviewer" || rev.Model != task.view().Model {
		t.Errorf("reviewer: name %q role %q model %q (task's %q)", rev.Name, rev.Role, rev.Model, task.view().Model)
	}
	// Saved with the thread.
	re, err := openThread(kids[0].dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if re.meta.Name != "impl-codex" || re.meta.Role != "implementer" || re.meta.Budget == nil || re.meta.Budget.USD != 4 {
		t.Errorf("reloaded: %+v", re.meta)
	}

	// Names are unique in the task, and some are reserved; a guest to share is needed for a workspace in it.
	for args, want := range map[string]string{
		`{"prompt":"x","name":"impl-codex"}`:      "already has an agent named impl-codex",
		`{"prompt":"x","name":"orchestrator"}`:    "reserved",
		`{"prompt":"x","name":"Bad Name"}`:        "lowercase",
		`{"prompt":"x","placement":"shared"}`:     "workspace worktree:",
		`{"prompt":"x","engine":"gemini-cli"}`:    `engine is "claude-code", "codex" or "harness"`,
		`{"prompt":"x","account":"anthropic@no"}`: "anthropic accounts default only",
		`{"prompt":"x","account":"work"}`:         "anthropic accounts default only",
		`{"prompt":"x","account":"openai@nope"}`:  "openai accounts default, client-x only",
	} {
		if _, err := s.callManagerTool(task, "start_thread", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}

	// The task's roster and its pack summary list both, oldest first; the agents' summaries say who they are.
	ro := s.rosterOf(task)
	if ro.Orchestrator.Name != "orchestrator" || len(ro.Agents) != 2 || ro.Agents[0].Name != "impl-codex" || ro.Agents[0].Engine != "codex" ||
		ro.Agents[0].Account != "client-x" || ro.Agents[0].Provider != "openai" || ro.Agents[1].Name != "reviewer" {
		t.Errorf("roster: %+v", ro)
	}
	var sum, agentSum authapi.ThreadSummary
	for _, ts := range s.threadSummaries() {
		switch ts.ID {
		case task.meta.ID:
			sum = ts
		case codex.ID:
			agentSum = ts
		}
	}
	if len(sum.Agents) != 2 || sum.Agents[0].Name != "impl-codex" || sum.Agents[1].Role != "reviewer" || len(sum.SubAgents) != 2 {
		t.Errorf("task summary agents: %+v", sum.Agents)
	}
	if agentSum.Name != "impl-codex" || agentSum.Role != "implementer" || agentSum.Budget == nil || agentSum.Parent != task.meta.ID {
		t.Errorf("agent summary: %+v", agentSum)
	}
	if one := s.summaryOf(task); len(one.Agents) != 2 {
		t.Errorf("summaryOf: %+v", one.Agents)
	}
	// The task's log notes each start.
	if tl, _, _ := s.timeline(task, "", "", 0, 0, 100); !hasItem(tl, "spawn", "impl-codex") || !hasItem(tl, "spawn", "reviewer") {
		t.Errorf("timeline: %+v", tl)
	}
	list := toolText(t)(s.callManagerTool(task, "list_threads", nil))
	if !strings.Contains(list, "agent impl-codex (implementer) · engine codex") || !strings.Contains(list, "account client-x") {
		t.Errorf("list_threads:\n%s", list)
	}
	// Tools take an agent's name for its thread id.
	if rt := toolText(t)(s.callManagerTool(task, "read_thread", json.RawMessage(`{"thread_id":"impl-codex"}`))); !strings.Contains(rt, "agent impl-codex (implementer)") || !strings.Contains(rt, "budget $4 · 30m") {
		t.Errorf("read_thread by name:\n%s", rt)
	}
}

func hasItem(tl []tlEntry, kind, to string) bool {
	for _, e := range tl {
		if e.Kind == kind && (to == "" || e.To == to || e.Agent == to) {
			return true
		}
	}
	return false
}

// A manager's or the lead's start_thread starts a thread of its own in the project, never an agent:
// a thread link (rux:thread/ID), no name or role, no spawn note, no roster entry, no task spend;
// its wait_agents, read_thread and list_threads work on it by thread id.
func TestManagerThreadsAreThreads(t *testing.T) {
	s, _ := resourceServer(t)
	t.Cleanup(func() { settle(t, s) })
	s.mu.Lock()
	p := s.ensureProjectLocked("https://github.com/acme/shop.git")
	s.mu.Unlock()
	mgr, err := s.createThread(createReq{Project: p.ID, Prompt: "plan", Kind: "manager"})
	if err != nil {
		t.Fatal(err)
	}
	out := toolText(t)(s.callManagerTool(mgr, "start_thread", json.RawMessage(`{"prompt":"one","title":"fix cart","name":"impl","role":"implementer"}`)))
	ws := s.startedBy(mgr)
	if len(ws) != 1 {
		t.Fatalf("started: %d", len(ws))
	}
	w := ws[0]
	wm := w.view()
	if !strings.Contains(out, "Started thread "+wm.ID) || !strings.Contains(out, "(rux:thread/"+wm.ID+")") ||
		strings.Contains(out, "Started agent") || strings.Contains(out, "rux:thread/"+mgr.meta.ID+"/") || !strings.Contains(out, "name and role are for a task's agents") {
		t.Errorf("start_thread from a manager:\n%s", out)
	}
	if !wm.Worker || wm.Name != "" || wm.Role != "" || wm.Parent != mgr.meta.ID || !s.isWorker(&wm) || s.isAgent(&wm) {
		t.Errorf("worker meta: worker %v name %q role %q parent %q", wm.Worker, wm.Name, wm.Role, wm.Parent)
	}
	if k := s.childrenOf(mgr); len(k) != 0 {
		t.Errorf("a manager has agents: %d", len(k))
	}
	if tl, _, _ := s.timeline(mgr, "", "", 0, 0, 50); hasItem(tl, "spawn", "") {
		t.Errorf("a manager's log has spawn notes: %+v", tl)
	}
	if r := s.rosterOf(mgr); len(r.Agents) != 0 || len(r.Rounds) != 0 {
		t.Errorf("a manager's roster: %+v", r)
	}
	sum := s.summaryOf(mgr)
	if len(sum.Agents) != 0 || len(sum.StartedThreads) != 1 || sum.StartedThreads[0].ID != wm.ID || sum.Spend != nil {
		t.Errorf("manager summary: agents %d, started %+v, spend %+v", len(sum.Agents), sum.StartedThreads, sum.Spend)
	}
	if len(sum.SubAgents) != 1 { // deprecated, kept for a release
		t.Errorf("manager subagents: %+v", sum.SubAgents)
	}
	if ws := s.summaryOf(w); !ws.Worker || ws.StartedBy != mgr.meta.ID || ws.StartedByAuthority != s.authName() || ws.Parent != mgr.meta.ID {
		t.Errorf("worker summary: %+v", ws)
	}
	for _, x := range s.threadSummaries() {
		if x.ID == mgr.meta.ID && (len(x.Agents) != 0 || len(x.StartedThreads) != 1) {
			t.Errorf("pack: manager agents %d started %d", len(x.Agents), len(x.StartedThreads))
		}
		if x.ID == wm.ID && (!x.Worker || x.StartedBy != mgr.meta.ID) {
			t.Errorf("pack: worker %+v", x)
		}
	}
	if s.taskOf(w) != nil {
		t.Error("a manager's thread's spend counts toward the manager")
	}
	if v := s.viewOf(mgr); len(v.StartedThreads) != 1 || len(v.Agents) != 0 {
		t.Errorf("manager view: started %d agents %d", len(v.StartedThreads), len(v.Agents))
	}

	// wait_agents takes its threads, by thread id; not by a name.
	settle(t, s)
	w.mu.Lock()
	w.meta.Status, w.meta.PromptSent, w.outbox = "idle", true, nil
	w.mu.Unlock()
	out = toolText(t)(s.callManagerTool(mgr, "wait_agents", json.RawMessage(`{"timeout_s":2}`)))
	if !strings.Contains(out, "All 1 threads are done") || !strings.Contains(out, `"id": "`+wm.ID+`"`) || !strings.Contains(out, `"title": "fix cart"`) ||
		strings.Contains(out, `"name"`) || !strings.Contains(out, "rux:thread/ID") || strings.Contains(out, "/NAME") {
		t.Errorf("wait_agents (all):\n%s", out)
	}
	if out = toolText(t)(s.callManagerTool(mgr, "wait_agents", json.RawMessage(`{"names":["`+wm.ID+`"],"timeout_s":2}`))); !strings.Contains(out, `"state": "done"`) {
		t.Errorf("wait_agents (by id):\n%s", out)
	}
	if _, err := s.callManagerTool(mgr, "wait_agents", json.RawMessage(`{"names":["impl"]}`)); err == nil || !strings.Contains(err.Error(), "use a thread id") {
		t.Errorf("wait_agents by an agent name: %v", err)
	}
	// read_thread and list_threads: by thread id, linked as a thread, not called an agent.
	if out = toolText(t)(s.callManagerTool(mgr, "read_thread", json.RawMessage(`{"thread_id":"`+wm.ID+`"}`))); !strings.Contains(out, "(rux:thread/"+wm.ID+" ") {
		t.Errorf("read_thread:\n%s", out)
	}
	if out = toolText(t)(s.callManagerTool(mgr, "list_threads", nil)); !strings.Contains(out, wm.ID) || strings.Contains(out, "agent ") || !strings.Contains(out, "started by you") {
		t.Errorf("list_threads:\n%s", out)
	}
	// task_results is a task's.
	if _, err := s.callManagerTool(mgr, "task_results", nil); err == nil || !strings.Contains(err.Error(), "not your agents") {
		t.Errorf("task_results from a manager: %v", err)
	}
	// Its report_result reaches the manager with its next wake-up, not as an agent's note.
	if out = toolText(t)(s.callManagerTool(w, "report_result", json.RawMessage(`{"summary":"fixed"}`))); !strings.Contains(out, "The thread that started you") {
		t.Errorf("report_result from a manager's thread: %s", out)
	}
	if tl, _, _ := s.timeline(mgr, "", "", 0, 0, 50); hasItem(tl, "result", "") {
		t.Errorf("a manager's log has an agent result: %+v", tl)
	}

	// A thread an older build's manager started with a name is still a thread, not an agent.
	old := taskThread(t, s, threadMeta{ID: "OLD", Token: "OLD-tok", Status: "idle", Title: "old", Project: p.ID, Parent: mgr.meta.ID, Name: "legacy", PromptSent: true})
	om := old.view()
	if !s.isWorker(&om) || len(s.childrenOf(mgr)) != 0 || s.agentOfTask(mgr, "legacy") != nil || s.agentOfTask(mgr, "OLD") != nil {
		t.Errorf("a named legacy worker counts as an agent")
	}
	if sum := s.summaryOf(mgr); len(sum.Agents) != 0 || len(sum.StartedThreads) != 2 {
		t.Errorf("legacy: manager agents %d started %d", len(sum.Agents), len(sum.StartedThreads))
	}

	// The lead's threads are threads too.
	lead, err := s.createThread(createReq{Prompt: "hello", Kind: "lead"})
	if err != nil {
		t.Fatal(err)
	}
	out = toolText(t)(s.callManagerTool(lead, "start_thread", json.RawMessage(`{"prompt":"two","title":"docs","project":"`+p.ID+`"}`)))
	lw := s.startedBy(lead)
	if len(lw) != 1 || !lw[0].view().Worker || !strings.Contains(out, "(rux:thread/"+lw[0].meta.ID+")") || len(s.childrenOf(lead)) != 0 {
		t.Errorf("lead start_thread:\n%s", out)
	}
}

// wait_agents returns when the agents end their turn or need input, or at the timeout.
func TestWaitAgents(t *testing.T) {
	s, task := taskFixture(t)
	a := addAgent(t, s, task, "A", "impl-claude", "implementer")
	b := addAgent(t, s, task, "B", "impl-codex", "implementer")
	a.setStatus("running")
	b.setStatus("running")
	wait := func(args string) (string, time.Duration) {
		t0 := time.Now()
		out := toolText(t)(s.callManagerTool(task, "wait_agents", json.RawMessage(args)))
		return out, time.Since(t0)
	}

	// Timeout: both still working.
	out, took := wait(`{"timeout_s":1}`)
	if !strings.Contains(out, "Timed out") || !strings.Contains(out, `"state": "working"`) || took < time.Second || took > 5*time.Second {
		t.Errorf("timeout (%s): %s", took, out)
	}

	// Done: A ends its turn while it waits for A.
	go func() {
		time.Sleep(300 * time.Millisecond)
		emit(a, `{"type":"assistant","message":{"content":[{"type":"text","text":"Fixed: sum, then round once."}]}}`)
		emit(a, `{"type":"result","subtype":"success","duration_ms":1000,"usage":{"input_tokens":100,"output_tokens":20}}`)
	}()
	out, took = wait(`{"names":["impl-claude"],"timeout_s":10}`)
	if !strings.Contains(out, `"state": "done"`) || !strings.Contains(out, "Fixed: sum, then round once.") || took > 5*time.Second {
		t.Errorf("done (%s): %s", took, out)
	}

	// any: A is done, B still works: it returns at once.
	if out, took = wait(`{"until":"any","timeout_s":10}`); !strings.Contains(out, "An agent is done or waiting") || took > 2*time.Second {
		t.Errorf("any (%s): %s", took, out)
	}

	// Needs input: B asks a question.
	emit(b, `{"type":"rux_ui","ui":"u1","ask":true,"title":"which currency?"}`)
	if out, _ = wait(`{"names":["B"],"timeout_s":5}`); !strings.Contains(out, `"state": "needs_input"`) {
		t.Errorf("needs input: %s", out)
	}
	// …until it's answered and B goes on working.
	emit(b, `{"type":"rux_ui_answer","ui":"u1","action":"usd"}`)
	if out, _ = wait(`{"names":["B"],"timeout_s":1}`); !strings.Contains(out, `"state": "working"`) {
		t.Errorf("answered: %s", out)
	}
	// A message it hasn't taken yet means it's about to work.
	emit(a, `{"type":"rux_status","status":"idle"}`)
	a.mu.Lock()
	a.outbox = append(a.outbox, outItem{})
	a.mu.Unlock()
	if out, _ = wait(`{"names":["impl-claude"],"timeout_s":1}`); !strings.Contains(out, "Timed out") {
		t.Errorf("queued message: %s", out)
	}

	for args, want := range map[string]string{`{"names":["nobody"]}`: `no agent "nobody"`, `{"until":"most"}`: `until is "all" or "any"`} {
		if _, err := s.callManagerTool(task, "wait_agents", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", args, err)
		}
	}
	other, _ := taskFixture(t)
	lone := taskThread(t, other, threadMeta{ID: "L", Token: "L", Status: "idle"})
	if _, err := other.callManagerTool(lone, "wait_agents", nil); err == nil || !strings.Contains(err.Error(), "no agents") {
		t.Errorf("no agents: %v", err)
	}
	// The request's context ends the wait.
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	if _, err := s.waitAgents(ctx, task, []string{"B"}, false, time.Minute); err == nil {
		t.Error("a cancelled wait should fail")
	}
}

// report_result records the result on the agent (saved), notes it in the task's log and timeline,
// shows in the roster and in the orchestrator's next news of the agent.
func TestReportResult(t *testing.T) {
	s, task := taskFixture(t)
	a := addAgent(t, s, task, "A", "impl-claude", "implementer")
	if _, err := s.callManagerTool(task, "report_result", json.RawMessage(`{"summary":"x"}`)); err == nil || !strings.Contains(err.Error(), "another thread started") {
		t.Errorf("a task reporting: %v", err)
	}
	if _, err := s.callManagerTool(a, "report_result", json.RawMessage(`{"summary":" "}`)); err == nil || !strings.Contains(err.Error(), "summary is required") {
		t.Errorf("no summary: %v", err)
	}
	out := toolText(t)(s.callManagerTool(a, "report_result", json.RawMessage(`{"summary":"Summed exactly, rounded once.","status":"great, honestly","fields":{"tests":"41 passed","risks":"invoices round per line"},"branch":"task/cart.impl-claude"}`)))
	if !strings.Contains(out, "Reported") {
		t.Fatal(out)
	}
	r := a.view().Result
	if r == nil || r.Summary != "Summed exactly, rounded once." || r.Status != "great, honestly" || r.Fields.Get("tests") != "41 passed" ||
		r.Branch != "task/cart.impl-claude" || r.Reported == "" {
		t.Fatalf("result: %+v", r)
	}
	if re, _ := openThread(a.dir, nil); re.meta.Result == nil || re.meta.Result.Fields.Get("tests") != "41 passed" {
		t.Errorf("not saved: %+v", re.meta.Result)
	}
	if ro := s.rosterOf(task); ro.Agents[0].Result == nil || ro.Agents[0].Result.Fields.Get("risks") != "invoices round per line" {
		t.Errorf("roster: %+v", ro.Agents[0])
	}
	tl, _, _ := s.timeline(task, "", "", 0, 0, 100)
	if !hasItem(tl, "result", "impl-claude") {
		t.Errorf("timeline: %+v", tl)
	}
	if rt := toolText(t)(s.callManagerTool(task, "read_thread", json.RawMessage(`{"thread_id":"A"}`))); !strings.Contains(rt, "tests: 41 passed") || !strings.Contains(rt, "risks: invoices round per line") {
		t.Errorf("read_thread:\n%s", rt)
	}
	a.mu.Lock()
	wake := a.wakeTextLocked(json.RawMessage(`{"type":"result","subtype":"success"}`))
	again := a.wakeTextLocked(json.RawMessage(`{"type":"result","subtype":"success"}`))
	a.mu.Unlock()
	if !strings.Contains(wake, "It reported its result: Summed exactly") || strings.Contains(again, "reported its result") {
		t.Errorf("wake:\n%s\nagain:\n%s", wake, again)
	}
}

// A message to one agent goes to it; its task's log gets a note (not a turn for the
// orchestrator), and the orchestrator hears of it with the agent's next news.
func TestDirectMessageToAgent(t *testing.T) {
	s, task := taskFixture(t)
	a := addAgent(t, s, task, "A", "impl-codex", "implementer")
	a.mu.Lock()
	a.send = make(chan wireMsg, 10) // connected
	a.mu.Unlock()
	task.mu.Lock()
	task.send = make(chan wireMsg, 10)
	task.mu.Unlock()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/threads/A/messages", strings.NewReader(`{"text":"Also cover JPY (no minor units)."}`))
	r.SetPathValue("id", "A")
	s.handleMessage(w, r)
	if w.Code != 202 {
		t.Fatalf("message: %d %s", w.Code, w.Body)
	}
	if outboxLen(a) != 1 || outboxLen(task) != 0 {
		t.Errorf("outboxes: agent %d, task %d (the orchestrator gets no turn)", outboxLen(a), outboxLen(task))
	}
	task.mu.Lock()
	last := string(task.events[len(task.events)-1])
	task.mu.Unlock()
	if !strings.Contains(last, `"type":"rux_agent"`) || !strings.Contains(last, `"op":"message"`) || !strings.Contains(last, `"to":"impl-codex"`) || !strings.Contains(last, "Also cover JPY") {
		t.Errorf("task's note: %s", last)
	}
	tl, _, _ := s.timeline(task, "", "", 0, 0, 100)
	if !hasItem(tl, "message", "impl-codex") {
		t.Errorf("timeline: %+v", tl)
	}
	a.mu.Lock()
	wake := a.wakeTextLocked(json.RawMessage(`{"type":"result","subtype":"success"}`))
	a.mu.Unlock()
	if !strings.Contains(wake, "The user messaged it directly meanwhile:\n- Also cover JPY (no minor units).") {
		t.Errorf("wake: %s", wake)
	}
	// send_message from the orchestrator works as before, by name too, and isn't noted twice.
	if out := toolText(t)(s.callManagerTool(task, "send_message", json.RawMessage(`{"thread_id":"impl-codex","text":"go on"}`))); out != "Sent." {
		t.Errorf("send_message: %s", out)
	}
	n := 0
	task.mu.Lock()
	for _, l := range task.events {
		if strings.Contains(string(l), `"op":"message"`) {
			n++
		}
	}
	task.mu.Unlock()
	if n != 1 {
		t.Errorf("%d message notes, want 1", n)
	}

	// Interrupt one agent, or all of the task.
	a.setStatus("running")
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/api/threads/T/agents/interrupt", strings.NewReader(`{}`))
	r.SetPathValue("id", "T")
	s.handleAgentsInterrupt(w, r)
	if !strings.Contains(w.Body.String(), `"impl-codex":"interrupted"`) || !strings.Contains(w.Body.String(), `"orchestrator":"idle"`) {
		t.Errorf("interrupt all: %s", w.Body)
	}
	select {
	case m := <-a.send:
		if m.T != "interrupt" {
			t.Errorf("sent %+v", m)
		}
	default:
		t.Error("no interrupt sent")
	}
}

// The roster changes only when what it shows does: text, thinking and spinner-rate events don't
// publish agent.status; a tool start does, coalesced to at most one a second.
func TestRosterOnlyOnStatusChanges(t *testing.T) {
	s, task := taskFixture(t)
	a := addAgent(t, s, task, "A", "impl-claude", "implementer")
	ch, stop := s.hub.subscribe()
	defer stop()
	a.setStatus("running")
	count := func(d time.Duration) (n int, last authapi.AgentSummary) {
		deadline := time.After(d)
		for {
			select {
			case ev := <-ch:
				if ev.Type == authapi.EventAgentStatus {
					n++
					last = ev.Data.(authapi.AgentStatus).Agent
				}
			case <-deadline:
				return
			}
		}
	}
	if n, last := count(1500 * time.Millisecond); n != 1 || last.Status != "running" {
		t.Fatalf("status change: %d (%+v)", n, last)
	}
	for i := 0; i < 200; i++ {
		emit(a, `{"type":"assistant","message":{"content":[{"type":"text","text":"thinking about it"}]}}`)
	}
	if n, _ := count(1200 * time.Millisecond); n != 0 {
		t.Errorf("text published %d roster updates", n)
	}
	for i := 0; i < 20; i++ {
		emit(a, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t`+string(rune('a'+i))+`","name":"Bash","input":{"command":"go test ./cart/..."}}]}}`)
	}
	if n, last := count(1500 * time.Millisecond); n != 1 || last.Step != "Bash go test ./cart/..." {
		t.Errorf("tool starts: %d updates (want 1), step %q", n, last.Step)
	}
}

// The timeline merges the task's and its agents' events by time: milestones fold each run of an
// agent's steps; every step keeps them; a filter keeps one agent; an agent's own messages (from
// the orchestrator or you) don't show twice.
func TestTimeline(t *testing.T) {
	s, task := taskFixture(t)
	a := addAgent(t, s, task, "A", "impl-claude", "implementer")
	emit(task, `{"type":"rux_user","text":"/bake-off fix the rounding"}`)
	emit(task, `{"type":"assistant","message":{"content":[{"type":"text","text":"Plan: two implementers."}]}}`)
	emit(a, `{"type":"rux_user","text":"implement it"}`)
	for i, c := range []string{"Read cart/total.go", "Edit cart/total.go", "Bash go test ./cart/..."} {
		name, arg, _ := strings.Cut(c, " ")
		key := map[string]string{"Read": "file_path", "Edit": "file_path", "Bash": "command"}[name]
		id := "tu" + string(rune('0'+i))
		emit(a, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"`+id+`","name":"`+name+`","input":{"`+key+`":"`+arg+`"}}]}}`)
		if i < 2 {
			emit(a, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"`+id+`","content":"ok"}]}}`)
		}
	}
	emit(task, `{"type":"rux_user","text":"[rux] worker A (\"impl\") finished a turn"}`)
	tl, _, more := s.timeline(task, "milestones", "", 0, 0, 100)
	var kinds []string
	for _, e := range tl {
		kinds = append(kinds, e.Agent+":"+e.Kind)
	}
	if got := strings.Join(kinds, " "); got != "orchestrator:user orchestrator:text impl-claude:steps" || more {
		t.Fatalf("milestones: %s", got)
	}
	st := tl[2]
	if st.N != 3 || st.Tool != "Bash" || st.Arg != "go test ./cart/..." || st.OK != nil || st.First == 0 || st.ThreadID != "A" {
		t.Errorf("steps: %+v", st)
	}
	steps, _, _ := s.timeline(task, "steps", "impl-claude", 0, 0, 100)
	if len(steps) != 3 || steps[0].Kind != "step" || steps[0].OK == nil || !*steps[0].OK || steps[2].OK != nil {
		t.Errorf("every step: %+v", steps)
	}
	if last2, _, more := s.timeline(task, "steps", "", 0, 0, 2); len(last2) != 2 || !more {
		t.Errorf("limit: %d %v", len(last2), more)
	}
	if orch, _, _ := s.timeline(task, "", orchestratorName, 0, 0, 100); len(orch) != 2 {
		t.Errorf("orchestrator only: %+v", orch)
	}

	// Over HTTP, with the roster.
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/threads/{id}/timeline", s.handleTimeline)
	mux.HandleFunc("GET /api/threads/{id}/agents", s.handleAgents)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	var got struct {
		Items []tlEntry
		More  bool
	}
	getJSON(t, srv.URL+"/api/threads/T/timeline?mode=steps", &got)
	if len(got.Items) != 5 || got.Items[4].Agent != "impl-claude" {
		t.Errorf("GET timeline: %+v", got)
	}
	var ro taskRoster
	getJSON(t, srv.URL+"/api/threads/T/agents", &ro)
	if ro.Orchestrator.ID != "T" || len(ro.Agents) != 1 || ro.Agents[0].Name != "impl-claude" {
		t.Errorf("GET agents: %+v", ro)
	}
}

// The task stream sends the roster on connect, and again only when it changes; new events send
// "timeline".
func TestTaskStream(t *testing.T) {
	s, task := taskFixture(t)
	a := addAgent(t, s, task, "A", "impl-claude", "implementer")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/threads/{id}/agents/stream", s.handleTaskStream)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/threads/T/agents/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	evs := make(chan string, 100)
	go func() {
		buf := make([]byte, 1<<16)
		for {
			n, err := resp.Body.Read(buf)
			for _, l := range strings.Split(string(buf[:n]), "\n") {
				if strings.HasPrefix(l, "event: ") {
					evs <- strings.TrimPrefix(l, "event: ")
				}
			}
			if err != nil {
				close(evs)
				return
			}
		}
	}()
	next := func() string {
		select {
		case e := <-evs:
			return e
		case <-time.After(5 * time.Second):
			return "(none)"
		}
	}
	if e := next(); e != "roster" {
		t.Fatalf("first: %s", e)
	}
	emit(a, `{"type":"assistant","message":{"content":[{"type":"text","text":"reading"}]}}`)
	if e := next(); e != "timeline" {
		t.Errorf("after text: %s (want timeline only)", e)
	}
	a.setStatus("running")
	got := map[string]bool{}
	for i := 0; i < 2; i++ {
		got[next()] = true
	}
	if !got["roster"] {
		t.Errorf("after a status change: %v", got)
	}
}
