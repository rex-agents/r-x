package rux

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// fakeGitHubREST answers the REST calls a pick makes (the repo, opening a PR, finding an open one)
// and records every request, so tests can tell nothing merged, closed or deleted anything.
type fakeGitHubREST struct {
	mu     sync.Mutex
	reqs   []string // "METHOD path"
	bodies []map[string]any
	next   int
	exists bool // POST pulls answers 422 "already exists"
}

func newFakeGitHubREST(t *testing.T) *fakeGitHubREST {
	t.Helper()
	f := &fakeGitHubREST{next: 12}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.reqs = append(f.reqs, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/repos/o/r":
			fmt.Fprint(w, `{"default_branch":"trunk"}`)
		case r.Method == "POST" && r.URL.Path == "/repos/o/r/pulls":
			var body map[string]any
			b, _ := io.ReadAll(r.Body)
			json.Unmarshal(b, &body)
			f.bodies = append(f.bodies, body)
			if f.exists {
				w.WriteHeader(422)
				fmt.Fprintf(w, `{"message":"Validation Failed","errors":[{"message":"A pull request already exists for o:%s."}]}`, body["head"])
				return
			}
			w.WriteHeader(201)
			fmt.Fprintf(w, `{"number":%d,"html_url":"https://github.com/o/r/pull/%d"}`, f.next, f.next)
			f.next++
		case r.Method == "GET" && r.URL.Path == "/repos/o/r/pulls":
			fmt.Fprint(w, `[{"number":7,"html_url":"https://github.com/o/r/pull/7"}]`)
		default:
			w.WriteHeader(404)
			fmt.Fprint(w, `{"message":"Not Found"}`)
		}
	}))
	t.Cleanup(srv.Close)
	old := ghRESTURL
	ghRESTURL = srv.URL + "/"
	t.Cleanup(func() { ghRESTURL = old })
	return f
}

// destructive is any request that would merge, close or delete.
func (f *fakeGitHubREST) destructive() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.reqs {
		if strings.Contains(r, "merge") || strings.HasPrefix(r, "DELETE") || strings.HasPrefix(r, "PATCH") || strings.HasPrefix(r, "PUT") {
			out = append(out, r)
		}
	}
	return out
}

// bakeOff is a task with two implementers that reported (impl-claude's tests pass, impl-codex's
// fail) and a reviewer, in a project on GitHub (o/r).
func bakeOff(t *testing.T, auto bool) (*server, *thread, *thread, *thread, *thread) {
	t.Helper()
	s, task := taskFixture(t)
	s.mu.Lock()
	if s.projects == nil {
		s.projects = map[string]*project{}
	}
	s.projects["p"] = &project{ID: "p", Name: "shop", Repo: "https://github.com/o/r.git", AutoPick: auto}
	s.mu.Unlock()
	s.gh = &github{token: "tok", tokenAt: time.Now()}
	claude := addAgent(t, s, task, "A1", "impl-claude", "implementer")
	codex := addAgent(t, s, task, "A2", "impl-codex", "implementer")
	critic := addAgent(t, s, task, "A3", "critic", "reviewer")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.reportResult(claude, authapi.AgentResult{Summary: "Sums in the cart currency, rounds once.", Status: "ok",
		Tests: &authapi.AgentTests{Passed: 41}, DiffStat: "+97 -7 in 2 files", Branch: "task/cart.impl-claude"}))
	must(s.reportResult(codex, authapi.AgentResult{Summary: "Adds Money.SumExact (big.Rat).", Status: "ok",
		Tests: &authapi.AgentTests{Passed: 38, Failed: 2, Failing: []string{"TestTotal/JPY", "TestInvoice"}}, DiffStat: "+143 -22 in 4 files", Branch: "task/cart.impl-codex"}))
	must(s.reportResult(critic, authapi.AgentResult{Summary: "Recommend impl-claude.", Status: "ok",
		Review: &authapi.AgentReview{Recommend: "impl-claude", Scores: map[string]float64{"impl-claude": 8.6, "impl-codex": 7.4},
			Risks: map[string][]string{"impl-codex": {"changes invoice.Lines without a test"}}}}))
	return s, task, claude, codex, critic
}

func lastEventOf(t *testing.T, th *thread, typ string) map[string]any {
	t.Helper()
	th.mu.Lock()
	defer th.mu.Unlock()
	for i := len(th.events) - 1; i >= 0; i-- {
		var se storedEvent
		json.Unmarshal(th.events[i], &se)
		var e map[string]any
		json.Unmarshal(se.Ev, &e)
		if e["type"] == typ {
			return e
		}
	}
	return nil
}

func TestTaskResultsAssembly(t *testing.T) {
	s, task, _, _, _ := bakeOff(t, false)
	r := s.taskResults(task)
	if !r.Compare || !r.Settled || len(r.Columns) != 2 || len(r.Reviewers) != 1 || r.Repo != "o/r" || r.Settings.Auto || r.Settings.MaxLines != 400 {
		t.Fatalf("results: %+v", r)
	}
	if c := r.Columns[1]; c.Agent.Name != "impl-codex" || strings.Join(c.Agent.Result.Tests.Failing, ",") != "TestTotal/JPY,TestInvoice" ||
		c.DiffURL != "https://github.com/o/r/compare/task/cart.impl-codex" || len(c.ReviewRisks) != 1 {
		t.Errorf("impl-codex: %+v", c)
	}
	if !r.Decision.Clear || r.Decision.Agent != "impl-claude" {
		t.Errorf("decision: %+v", r.Decision)
	}
	// Over HTTP.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/threads/T/results", nil)
	req.SetPathValue("id", "T")
	s.handleResults(rec, req)
	var got authapi.TaskResults
	json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != 200 || len(got.Columns) != 2 || got.Reviewers[0].Review.Recommend != "impl-claude" {
		t.Errorf("GET results: %d %s", rec.Code, rec.Body)
	}
	// The text task_results gives the orchestrator.
	txt := toolText(t)(s.callManagerTool(task, "task_results", nil))
	for _, want := range []string{"Reviewer critic: Recommend impl-claude.", "impl-codex (claude-code", "failing: TestTotal/JPY, TestInvoice",
		"diff: +143 -22 in 4 files (165 lines)", "reviewer's risk: changes invoice.Lines without a test", "Auto-pick is off", "rux:thread/T"} {
		if !strings.Contains(txt, want) {
			t.Errorf("task_results lacks %q:\n%s", want, txt)
		}
	}
}

// The user picks: a PR from the agent's branch (into the repo's default branch), the others
// stopped, their branches kept, nothing merged; switching opens the other's PR and keeps the first.
func TestPickOpensPR(t *testing.T) {
	gh := newFakeGitHubREST(t)
	s, task, _, codex, _ := bakeOff(t, false)
	codex.mu.Lock()
	codex.meta.Status, codex.send = "running", make(chan wireMsg, 1)
	codex.mu.Unlock()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/threads/T/pick", strings.NewReader(`{"agent":"impl-claude","reason":"smaller, keeps int64"}`))
	req.SetPathValue("id", "T")
	s.handlePick(rec, req)
	if rec.Code != 200 {
		t.Fatalf("pick: %d %s", rec.Code, rec.Body)
	}
	p := task.view().Pick
	if p == nil || p.Agent != "impl-claude" || p.PR != 12 || p.PRURL != "https://github.com/o/r/pull/12" || p.Base != "trunk" ||
		p.Branch != "task/cart.impl-claude" || p.By != "user" || strings.Join(p.Stopped, ",") != "impl-codex" || p.Error != "" {
		t.Fatalf("pick: %+v", p)
	}
	if b := gh.bodies[0]; b["head"] != "task/cart.impl-claude" || b["base"] != "trunk" || b["title"] != "fix rounding" ||
		!strings.Contains(b["body"].(string), "smaller, keeps int64") || !strings.Contains(b["body"].(string), "rux never merges") {
		t.Errorf("PR request: %+v", b)
	}
	select {
	case m := <-codex.send:
		if m.T != "interrupt" {
			t.Errorf("impl-codex got %+v", m)
		}
	default:
		t.Error("impl-codex wasn't interrupted")
	}
	if e := lastEventOf(t, task, "rux_pick"); e == nil || e["text"] != "you picked impl-claude: smaller, keeps int64 · PR #12" {
		t.Errorf("rux_pick event: %v", e)
	}
	if sum := s.summaryOf(task); sum.Pick == nil || sum.Pick.PR != 12 || sum.NeedsPick {
		t.Errorf("summary: %+v", sum.Pick)
	}
	// Saved with the task.
	re, err := openThread(task.dir, nil)
	if err != nil || re.meta.Pick == nil || re.meta.Pick.PR != 12 {
		t.Errorf("reloaded: %v %+v", err, re.meta.Pick)
	}
	// Picking it again changes nothing.
	if p2, err := s.pickAgent(context.Background(), task, "impl-claude", "user", "", true); err != nil || p2.PR != 12 || len(gh.bodies) != 1 {
		t.Errorf("again: %+v %v (%d PRs)", p2, err, len(gh.bodies))
	}
	// Switching: the other's PR (already there), the first kept open.
	gh.mu.Lock()
	gh.exists = true
	gh.mu.Unlock()
	p, err = s.pickAgent(context.Background(), task, "impl-codex", "user", "", true)
	if err != nil || p.PR != 7 || p.Previous != "impl-claude" {
		t.Errorf("switch: %+v %v", p, err)
	}
	// A reviewer isn't picked; an unknown agent isn't either.
	if _, err := s.pickAgent(context.Background(), task, "critic", "user", "", true); err == nil || !strings.Contains(err.Error(), "reviewer") {
		t.Errorf("picking the reviewer: %v", err)
	}
	if _, err := s.pickAgent(context.Background(), task, "nobody", "user", "", true); err == nil {
		t.Error("picking nobody")
	}
	if d := gh.destructive(); len(d) > 0 {
		t.Errorf("a pick merged, closed or deleted: %v", d)
	}
	// Every agent is still there, with its branch.
	for _, c := range s.childrenOf(task) {
		if v := c.view(); v.Archived || v.Result == nil || (v.Name != "critic" && v.Result.Branch == "") {
			t.Errorf("%s after the picks: %+v", v.Name, v)
		}
	}
}

// Without a PR: marked chosen; without GitHub or a branch, the pick stands and says why.
func TestPickWithoutPR(t *testing.T) {
	gh := newFakeGitHubREST(t)
	s, task, claude, _, _ := bakeOff(t, false)
	p, err := s.pickAgent(context.Background(), task, "impl-claude", "user", "", false)
	if err != nil || p.PR != 0 || p.Error != "" || len(gh.reqs) != 0 {
		t.Errorf("pr false: %+v %v %v", p, err, gh.reqs)
	}
	s.gh.off = true
	if p, _ := s.pickAgent(context.Background(), task, "impl-codex", "user", "", true); p.PR != 0 || !strings.Contains(p.Error, "GitHub is off") {
		t.Errorf("GitHub off: %+v", p)
	}
	s.gh.off = false
	claude.mu.Lock()
	claude.meta.Result.Branch, claude.meta.Branch = "", ""
	claude.mu.Unlock()
	if p, _ := s.pickAgent(context.Background(), task, "impl-claude", "user", "", true); p.PR != 0 || !strings.Contains(p.Error, "no branch") {
		t.Errorf("no branch: %+v", p)
	}
	s.mu.Lock()
	s.projects["p"].Repo = ""
	s.mu.Unlock()
	if p, _ := s.pickAgent(context.Background(), task, "impl-codex", "user", "", true); p.PR != 0 || !strings.Contains(p.Error, "isn't a GitHub repo") {
		t.Errorf("no repo: %+v", p)
	}
}

// After wait_agents: with auto-pick on and a clear winner, rux picks it; otherwise it asks the
// user once per set of results.
func TestAutoPickAfterFanIn(t *testing.T) {
	t.Run("on, clear winner", func(t *testing.T) {
		gh := newFakeGitHubREST(t)
		s, task, _, _, _ := bakeOff(t, true)
		out := toolText(t)(s.callManagerTool(task, "wait_agents", json.RawMessage(`{"timeout_s":5}`)))
		if !strings.Contains(out, "Auto-pick (on for this project) kept impl-claude's work: tests pass, impl-codex's fail.") || !strings.Contains(out, "PR #12") {
			t.Fatalf("wait_agents: %s", out)
		}
		p := task.view().Pick
		if p == nil || p.By != "auto" || p.PR != 12 || p.Reason != "tests pass, impl-codex's fail" {
			t.Errorf("pick: %+v", p)
		}
		if len(gh.destructive()) > 0 {
			t.Error(gh.destructive())
		}
		// Notified: "auto-picked impl-claude: tests pass, impl-codex's fail · PR #12", to the compare view.
		m := task.view()
		n := pushNoteFor(&m, evJSON(lastEventOf(t, task, "rux_pick")), "", "")
		if n == nil || n.Kind != authapi.PushFinished || n.Body != "auto-picked impl-claude: tests pass, impl-codex's fail · PR 12" || n.URL != "#/t/T/results" || !n.Direct {
			t.Errorf("note: %+v", n)
		}
		// Once: waiting again says nothing more.
		if out := toolText(t)(s.callManagerTool(task, "wait_agents", json.RawMessage(`{"timeout_s":5}`))); strings.Contains(out, "Auto-pick") || strings.Contains(out, "the user picks") {
			t.Errorf("again: %s", out)
		}
	})
	t.Run("off", func(t *testing.T) {
		gh := newFakeGitHubREST(t)
		s, task, _, _, _ := bakeOff(t, false)
		out := toolText(t)(s.callManagerTool(task, "wait_agents", json.RawMessage(`{"timeout_s":5}`)))
		if !strings.Contains(out, "the user picks (auto-pick is off for this project; impl-claude looks like the winner (tests pass, impl-codex's fail))") {
			t.Fatalf("wait_agents: %s", out)
		}
		if task.view().Pick != nil || len(gh.reqs) != 0 {
			t.Errorf("picked with auto-pick off: %+v %v", task.view().Pick, gh.reqs)
		}
		if !s.summaryOf(task).NeedsPick {
			t.Error("no needs_pick")
		}
		m := task.view()
		n := pushNoteFor(&m, evJSON(lastEventOf(t, task, "rux_pick_needed")), "", "")
		if n == nil || n.Kind != authapi.PushInput || !strings.HasPrefix(n.Body, "needs your pick: auto-pick is off") || n.URL != "#/t/T/results" {
			t.Errorf("note: %+v", n)
		}
		// A new result is a new set: asked again.
		codex := s.agentOfTask(task, "impl-codex")
		time.Sleep(1100 * time.Millisecond) // a new Reported second
		s.reportResult(codex, authapi.AgentResult{Summary: "fixed JPY", Tests: &authapi.AgentTests{Passed: 40}, DiffStat: "+150 -22"})
		if out := toolText(t)(s.callManagerTool(task, "wait_agents", json.RawMessage(`{"timeout_s":5}`))); !strings.Contains(out, "the user picks") {
			t.Errorf("after a new result: %s", out)
		}
	})
	t.Run("on, not clear", func(t *testing.T) {
		gh := newFakeGitHubREST(t)
		s, task, _, _, critic := bakeOff(t, true)
		s.reportResult(critic, authapi.AgentResult{Summary: "impl-claude, but", Review: &authapi.AgentReview{Recommend: "impl-claude",
			Risks: map[string][]string{"impl-claude": {"rounds twice on refunds"}}}})
		out := toolText(t)(s.callManagerTool(task, "wait_agents", json.RawMessage(`{"timeout_s":5}`)))
		if !strings.Contains(out, "the user picks (the reviewer flagged 1 risk for impl-claude: rounds twice on refunds)") || task.view().Pick != nil || len(gh.reqs) != 0 {
			t.Errorf("wait_agents: %s", out)
		}
	})
	t.Run("not settled", func(t *testing.T) {
		s, task, _, _, critic := bakeOff(t, true)
		critic.mu.Lock()
		critic.meta.Status = "running"
		critic.mu.Unlock()
		if out := s.afterFanIn(context.Background(), task); out != "" || task.view().PickAsked != "" {
			t.Errorf("a reviewer still working: %q", out)
		}
	})
}

// pick_result honours the setting: auto only when it's on and the winner is clear (and the one
// named); otherwise only the agent the user named.
func TestPickResultTool(t *testing.T) {
	newFakeGitHubREST(t)
	s, task, _, _, _ := bakeOff(t, false)
	call := func(args string) (string, error) {
		out, err := s.callManagerTool(task, "pick_result", json.RawMessage(args))
		if err != nil {
			return "", err
		}
		return toolTextOf(t, out, nil), nil
	}
	if _, err := call(`{"agent":"impl-claude","auto":true}`); err == nil || !strings.Contains(err.Error(), "auto-pick is off") {
		t.Errorf("auto, setting off: %v", err)
	}
	if _, err := call(`{"agent":"impl-claude"}`); err == nil || !strings.Contains(err.Error(), "only the user picks") {
		t.Errorf("not named by the user: %v", err)
	}
	// "impl-claude-2" isn't impl-claude.
	emit(task, `{"type":"rux_user","text":"go with impl-claude-2"}`)
	if _, err := call(`{"agent":"impl-claude"}`); err == nil {
		t.Error("a longer name counted")
	}
	emit(task, `{"type":"rux_user","text":"Let's keep impl-claude."}`)
	out, err := call(`{"agent":"impl-claude","reason":"the user chose it"}`)
	if err != nil || !strings.Contains(out, "PR #12 is open from task/cart.impl-claude into trunk") || !strings.Contains(out, "Never merge") {
		t.Fatalf("relayed: %q %v", out, err)
	}
	if p := task.view().Pick; p.By != "orchestrator" || p.Reason != "the user chose it" {
		t.Errorf("pick: %+v", p)
	}

	s2, task2, _, _, _ := bakeOff(t, true)
	call2 := func(args string) error {
		_, err := s2.callManagerTool(task2, "pick_result", json.RawMessage(args))
		return err
	}
	if err := call2(`{"agent":"impl-codex","auto":true}`); err == nil || !strings.Contains(err.Error(), "the winner is impl-claude") {
		t.Errorf("auto, the wrong one: %v", err)
	}
	if err := call2(`{"agent":"impl-claude","auto":true}`); err != nil || task2.view().Pick.By != "auto" {
		t.Errorf("auto, clear: %v", err)
	}
	// Not clear: refused.
	s3, task3, _, _, _ := bakeOff(t, true)
	s3.mu.Lock()
	s3.projects["p"].AutoPickMaxLines = 50
	s3.mu.Unlock()
	if _, err := s3.callManagerTool(task3, "pick_result", json.RawMessage(`{"agent":"impl-claude","auto":true}`)); err == nil || !strings.Contains(err.Error(), "over the 50-line limit") {
		t.Errorf("auto, too big: %v", err)
	}
}

// report_result keeps a reviewer's verdict, files and failing tests; bounded.
func TestReportResultReview(t *testing.T) {
	s, task := taskFixture(t)
	rev := addAgent(t, s, task, "R", "critic", "reviewer")
	toolText(t)(s.callManagerTool(rev, "report_result", json.RawMessage(`{"summary":"impl-a","files":["a.go"," ",""],
		"tests":{"passed":3,"failed":1,"failing":["TestX"]},
		"review":{"recommend":"@impl-a","clearly_better":true,"scores":{"impl-a":12,"impl-b":-1},"risks":{"impl-b":["x"],"impl-a":[]},"take":["b's test"]}}`)))
	r := rev.view().Result
	if r == nil || r.Review == nil || r.Review.Recommend != "impl-a" || !r.Review.ClearlyBetter || r.Review.Scores["impl-a"] != 10 || r.Review.Scores["impl-b"] != 0 ||
		len(r.Review.Risks) != 1 || len(r.Review.Risks["impl-b"]) != 1 || strings.Join(r.Files, ",") != "a.go" || strings.Join(r.Tests.Failing, ",") != "TestX" {
		t.Errorf("result: %+v review %+v", r, r.Review)
	}
}

// The project setting: off by default, set over the API with a size limit.
func TestAutoPickSetting(t *testing.T) {
	s, _ := taskFixture(t)
	s.mu.Lock()
	if s.projects == nil {
		s.projects = map[string]*project{}
	}
	s.projects["p"] = &project{ID: "p", Name: "shop"}
	s.mu.Unlock()
	patch := func(body string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("PATCH", "/api/projects/p", strings.NewReader(body))
		req.SetPathValue("id", "p")
		s.handleProjectUpdate(rec, req)
		return rec.Code
	}
	if _, _, set := s.pickTarget(&threadMeta{Project: "p"}); set.Auto || set.MaxLines != 400 {
		t.Errorf("default: %+v", set)
	}
	if c := patch(`{"auto_pick":true,"auto_pick_max_lines":250}`); c != 200 {
		t.Fatal(c)
	}
	if _, _, set := s.pickTarget(&threadMeta{Project: "p"}); !set.Auto || set.MaxLines != 250 {
		t.Errorf("set: %+v", set)
	}
	if c := patch(`{"auto_pick_max_lines":-3}`); c != 400 {
		t.Errorf("a negative limit: %d", c)
	}
	if c := patch(`{"auto_pick":false}`); c != 200 || s.projects["p"].AutoPick || s.projects["p"].AutoPickMaxLines != 250 {
		t.Errorf("off: %d %+v", c, s.projects["p"])
	}
}

// The timeline shows picks and the ask.
func TestTimelinePick(t *testing.T) {
	newFakeGitHubREST(t)
	s, task, _, _, _ := bakeOff(t, false)
	s.afterFanIn(context.Background(), task)
	s.pickAgent(context.Background(), task, "impl-claude", "user", "", true)
	tl, _ := s.timeline(task, "", "", 0, 100)
	if !hasItem(tl, "pick_needed", "") || !hasItem(tl, "pick", "impl-claude") {
		t.Errorf("timeline: %+v", tl)
	}
	// read_thread on the task says so too.
	txt := task.condensed(100000)
	if !strings.Contains(txt, "(you picked impl-claude · PR #12)") || !strings.Contains(txt, "(needs your pick: auto-pick is off") {
		t.Errorf("condensed:\n%s", txt)
	}
}

func evJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
