package rux

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// roundNames is rounds as "a,b | c": each round's agents, in order.
func roundNames(rs []taskRound) string {
	var out []string
	for i, r := range rs {
		if r.N != i+1 {
			return fmt.Sprintf("round %d numbered %d", i+1, r.N)
		}
		var names []string
		for _, a := range r.Agents {
			names = append(names, a.Name)
		}
		out = append(out, strings.Join(names, ","))
	}
	return strings.Join(out, " | ")
}

func TestComputeRounds(t *testing.T) {
	const min = int64(time.Minute / time.Millisecond)
	ev := int64(0)
	it := func(kind string, ts int64, name string) tlItem {
		ev++
		return tlItem{Ev: ev, TS: ts, Kind: kind, To: name, AgentID: strings.ToUpper(name)}
	}
	for _, c := range []struct {
		name   string
		digest []tlItem
		kids   []roundKid
		want   string
	}{
		{"one turn, text between the starts", []tlItem{it("user", 0, ""), it("spawn", 1*min, "a"), it("text", 2*min, ""), it("spawn", 9*min, "b"), it("end", 10*min, "")}, nil, "a,b"},
		{"a later turn that says something", []tlItem{it("spawn", 0, "a"), it("end", 1, ""), it("text", 2, ""), it("spawn", 3, "b")}, nil, "a | b"},
		{"a wake's turn within the window, nothing said", []tlItem{it("spawn", 0, "a"), it("end", 1, ""), it("spawn", 1*min, "b")}, nil, "a,b"},
		{"a wake's turn past the window", []tlItem{it("spawn", 0, "a"), it("end", 1, ""), it("spawn", 3*min, "b")}, nil, "a | b"},
		{"your message between, same turn", []tlItem{it("spawn", 0, "a"), it("user", 1, ""), it("spawn", 2, "b")}, nil, "a | b"},
		{"three rounds", []tlItem{it("spawn", 0, "a"), it("spawn", 0, "b"), it("end", 1, ""), it("user", 10*min, ""), it("spawn", 11*min, "c"), it("end", 12*min, ""),
			it("user", 20*min, ""), it("spawn", 21*min, "d"), it("spawn", 21*min, "e")}, nil, "a,b | c | d,e"},
		{"an agent with no spawn, by its creation", []tlItem{it("spawn", 0, "a"), it("end", 1, ""), it("user", 10*min, "")},
			[]roundKid{{ID: "A", Name: "a", Created: 0}, {ID: "X", Name: "x", Created: 11 * min}}, "a | x"},
		{"a spawn counted once", []tlItem{it("spawn", 0, "a"), it("spawn", 1, "a")}, []roundKid{{ID: "A", Name: "a", Created: 5}}, "a"},
		{"no agents", []tlItem{it("user", 0, ""), it("text", 1, "")}, nil, ""},
	} {
		if got := roundNames(computeRounds(c.digest, c.kids)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// The start is the first agent's, with its spawn's event; an inferred start has none.
	rs := computeRounds([]tlItem{{Ev: 7, TS: 100, Kind: "spawn", To: "a", AgentID: "A"}, {Ev: 8, TS: 200, Kind: "end"}}, []roundKid{{ID: "B", Name: "b", Created: 10 * min}})
	if len(rs) != 2 || rs[0].Start != 100 || rs[0].Ev != 7 || rs[1].Start != 10*min || rs[1].Ev != 0 {
		t.Errorf("starts: %+v", rs)
	}
}

// roundsDemo is a task with two rounds of agents: two implementers (both reported), then, after
// you asked for more, a reviewer still at work and a tester that reported; and a question.
func roundsDemo(t *testing.T) (*server, map[string]*thread) {
	s, _, _ := testServer(t)
	s.name = "jarvis"
	s.projects = map[string]*project{"acme/shop": {ID: "acme/shop", Name: "acme/shop", Repo: "https://github.com/acme/shop.git"}}
	now := time.Now()
	at := func(min float64) time.Time { return now.Add(-time.Duration(min * float64(time.Minute))) }
	mk := func(m threadMeta) *thread {
		m.Project, m.Token, m.PromptSent, m.Backend = "acme/shop", m.ID+"-tok", true, "rox"
		th := taskThread(t, s, m)
		th.mu.Lock()
		th.send = make(chan wireMsg, 100)
		th.mu.Unlock()
		return th
	}
	task := mk(threadMeta{ID: "T2", Title: "Fix multi-currency rounding in cart totals", Branch: "task/cart-rounding", Model: "opus", Status: "idle", Created: at(45)})
	a := mk(threadMeta{ID: "A1", Title: "Claude's try", Name: "impl-claude", Role: "implementer", Parent: "T2", Model: "opus", Status: "idle", Created: at(40)})
	b := mk(threadMeta{ID: "B1", Title: "Codex's try", Name: "impl-codex", Role: "implementer", Parent: "T2", Model: "codex/gpt-5.5", Status: "idle", Created: at(39.9)})
	c := mk(threadMeta{ID: "C2", Title: "Review impl-claude's fix", Name: "critic", Role: "reviewer", Parent: "T2", Engine: "harness", Model: "deepseek/v4", Status: "idle", Created: at(14)})
	d := mk(threadMeta{ID: "D2", Title: "Run the JPY cases", Name: "tester", Role: "tester", Parent: "T2", Model: "opus", Status: "idle", Created: at(13.9)})

	appendAt(task, at(45), `{"type":"rux_user","text":"/bake-off Cart totals are off by a cent when a percentage discount applies to a EUR cart shown in USD. Have Claude and Codex both try."}`)
	appendAt(task, at(44), `{"type":"assistant","message":{"content":[{"type":"text","text":"Starting two implementers, one per engine."}]}}`)
	appendAt(task, at(40), `{"type":"rux_agent","op":"spawn","name":"impl-claude","id":"A1","role":"implementer"}`)
	appendAt(task, at(39.9), `{"type":"rux_agent","op":"spawn","name":"impl-codex","id":"B1","role":"implementer"}`)
	appendAt(task, at(39.8), `{"type":"result","subtype":"success","duration_ms":200000,"total_cost_usd":0.41,"usage":{"input_tokens":30000,"output_tokens":8000}}`)

	appendAt(a, at(40), `{"type":"rux_user","text":"Fix rounding in cart.Total."}`)
	appendAt(a, at(38), `{"type":"assistant","message":{"content":[{"type":"text","text":"Rounding per line is the bug; I'll round once after the discount."}]}}`)
	appendAt(a, at(37), `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a1","name":"Edit","input":{"file_path":"cart/total.go"}}]}}`)
	appendAt(a, at(36.9), `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a1","content":"ok"}]}}`)
	appendAt(a, at(30), `{"type":"result","subtype":"success","duration_ms":600000,"total_cost_usd":1.62,"usage":{"input_tokens":4000,"output_tokens":20000}}`)
	appendAt(b, at(39.9), `{"type":"rux_user","text":"Fix rounding in cart.Total (Codex's try)."}`)
	appendAt(b, at(36), `{"type":"assistant","message":{"content":[{"type":"text","text":"Adding Money.SumExact that keeps big.Rat until the end."}]}}`)
	appendAt(b, at(35), `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"b1","name":"apply_patch","input":{"target":"cart/money.go"}}]}}`)
	appendAt(b, at(28), `{"type":"result","subtype":"success","duration_ms":700000,"total_cost_usd":0.88,"usage":{"input_tokens":12000,"output_tokens":11000}}`)
	if err := s.reportResult(a, authapi.AgentResult{Summary: "Rounds once, after the discount, in the display currency.", Status: "done",
		Fields: authapi.Fields{{Key: "tests", Value: "41 passed"}, {Key: "diff", Value: "+38 -9"}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.reportResult(b, authapi.AgentResult{Summary: "SumExact keeps big.Rat until the end.", Status: "done",
		Fields: authapi.Fields{{Key: "tests", Value: "40 passed, 1 failed"}, {Key: "diff", Value: "+64 -12"}}}); err != nil {
		t.Fatal(err)
	}
	appendAt(task, at(27), `{"type":"assistant","message":{"content":[{"type":"text","text":"Both reported. impl-claude's fix is smaller and its tests pass."}]}}`)
	appendAt(task, at(26.9), `{"type":"result","subtype":"success","duration_ms":20000,"total_cost_usd":0.05,"usage":{"input_tokens":3000,"output_tokens":800}}`)

	appendAt(task, at(15), `{"type":"rux_user","text":"Good. Have a reviewer look at impl-claude's fix, and a tester run the JPY cases."}`)
	appendAt(task, at(14.5), `{"type":"assistant","message":{"content":[{"type":"text","text":"Starting a reviewer and a tester."}]}}`)
	appendAt(task, at(14), `{"type":"rux_agent","op":"spawn","name":"critic","id":"C2","role":"reviewer"}`)
	appendAt(task, at(13.9), `{"type":"rux_agent","op":"spawn","name":"tester","id":"D2","role":"tester"}`)
	appendAt(c, at(14), `{"type":"rux_user","text":"Review impl-claude's fix."}`)
	appendAt(c, at(10), `{"type":"assistant","message":{"content":[{"type":"text","text":"Reading the diff against main."}]}}`)
	appendAt(c, at(2), `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"c1","name":"Read","input":{"file_path":"cart/total.go"}}]}}`)
	appendAt(d, at(13.9), `{"type":"rux_user","text":"Run the JPY cases."}`)
	appendAt(d, at(9), `{"type":"assistant","message":{"content":[{"type":"text","text":"JPY has no minor units; all 6 cases pass."}]}}`)
	appendAt(d, at(6), `{"type":"result","subtype":"success","duration_ms":300000,"total_cost_usd":0.31,"usage":{"input_tokens":2000,"output_tokens":5000}}`)
	if err := s.reportResult(d, authapi.AgentResult{Summary: "All 6 JPY cases pass on impl-claude's branch.", Status: "done",
		Fields: authapi.Fields{{Key: "cases", Value: 6.0}, {Key: "currency", Value: "JPY"}}}); err != nil {
		t.Fatal(err)
	}
	for _, th := range []*thread{task, c} {
		th.mu.Lock()
		th.meta.Status = "running"
		th.saveMeta()
		th.mu.Unlock()
	}
	if _, err := s.requestDecision(context.Background(), task, decisionReq{Question: "Ship impl-claude's fix once the review is in?", Default: "yes", Options: []authapi.DecisionOption{
		{ID: "yes", Label: "Yes, after the review"}, {ID: "no", Label: "Not yet"},
	}}); err != nil {
		t.Fatal(err)
	}
	return s, map[string]*thread{"T2": task, "A1": a, "B1": b, "C2": c, "D2": d}
}

// The API gives the page what it groups rounds by: the rounds in the roster and the timeline,
// each agent's round, each item's round, and one round's items with ?round=N.
func TestRoundsAPI(t *testing.T) {
	s, th := roundsDemo(t)
	r := s.rosterOf(th["T2"])
	if got := roundNames(r.Rounds); got != "impl-claude,impl-codex | critic,tester" {
		t.Fatalf("roster rounds: %q", got)
	}
	for _, a := range r.Agents {
		want := map[string]int{"impl-claude": 1, "impl-codex": 1, "critic": 2, "tester": 2}[a.Name]
		if a.Round != want {
			t.Errorf("%s: round %d, want %d", a.Name, a.Round, want)
		}
	}
	if r.Rounds[0].Ev == 0 || r.Rounds[1].Start <= r.Rounds[0].Start {
		t.Errorf("starts: %+v", r.Rounds)
	}
	app, _ := s.routes()
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	get := func(q string) (out struct {
		Items  []tlEntry
		Rounds []taskRound
	}) {
		t.Helper()
		resp, err := srv.Client().Get(srv.URL + "/api/threads/T2/timeline?" + q)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	all := get("")
	if got := roundNames(all.Rounds); got != "impl-claude,impl-codex | critic,tester" {
		t.Errorf("timeline rounds: %q", got)
	}
	for _, e := range all.Items {
		want := 0
		switch {
		case e.Agent == "impl-claude" || e.Agent == "impl-codex":
			want = 1
		case e.Agent == "critic" || e.Agent == "tester":
			want = 2
		case e.Kind == "spawn":
			want = map[string]int{"impl-claude": 1, "impl-codex": 1, "critic": 2, "tester": 2}[e.To]
		case e.Kind == "decision":
			want = 2 // asked after round 2 started
		}
		if e.Round != want {
			t.Errorf("%s %s %q: round %d, want %d", e.Agent, e.Kind, e.Text, e.Round, want)
		}
	}
	two := get("round=2&mode=steps")
	if len(two.Items) == 0 {
		t.Fatal("round 2 has no items")
	}
	for _, e := range two.Items {
		if e.Round != 2 {
			t.Errorf("round=2 gave %s %s (round %d)", e.Agent, e.Kind, e.Round)
		}
	}
	// The pack's summaries carry each agent's round too, for the TUI.
	for _, sum := range s.threadSummaries() {
		if sum.ID != "T2" {
			continue
		}
		var got []string
		for _, a := range sum.Agents {
			got = append(got, fmt.Sprintf("%s:%d", a.Name, a.Round))
		}
		if strings.Join(got, ",") != "impl-claude:1,impl-codex:1,critic:2,tester:2" {
			t.Errorf("summary agents: %v", got)
		}
	}
}

// Two rounds in headless Chrome: each is a block where it started, in order, with its own filter
// and its results after its timeline; filtering one leaves the other alone; a finished round folds
// to a summary line and opens again; the phone has the same at 390px.
func TestWebAgentRounds(t *testing.T) {
	s, th := roundsDemo(t)
	app, _ := s.routes()
	if addr := os.Getenv("RUX_ROUNDS_DEMO"); addr != "" { // a long-running demo, for trying it (go test -timeout 0)
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("demo on http://%s/#/t/T2", addr)
		go http.Serve(ln, app)
		select {}
	}
	p := openWebPage(t, s.userOnly(app), "/?panel&bar#/t/T2", 1440, 900, false)
	strs := func(expr string) []string {
		var v []string
		p.b.eval(expr, &v)
		return v
	}
	p.wait("two rounds", `document.querySelectorAll(".tl > .round").length === 2 && !!document.querySelector('.round[data-round="2"] .res:not([hidden]) .rcard')`)
	if got := strings.Join(strs(`[...document.querySelectorAll(".tl > .round")].map(e => e.dataset.round)`), ","); got != "1,2" {
		t.Errorf("rounds in order: %s", got)
	}
	// Chronological: the plan, round 1, the orchestrator's verdict, your ask, round 2.
	var order []string
	p.b.eval(`[...document.querySelectorAll(".tl > *")].map(e => e.matches(".round") ? "round " + e.dataset.round : e.matches(".ubub") ? "you: " + e.innerText.split("\n").pop().slice(0, 12) : e.matches(".lane") ? e.dataset.agent + ": " + e.querySelector(".bubble")?.innerText.slice(0, 12) : e.className)`, &order)
	if got := strings.Join(order, " | "); got != "you: /bake-off Ca | orchestrator: Starting two | round 1 | orchestrator: Both reporte | you: Good. Have a | orchestrator: Starting a r | round 2" {
		t.Errorf("the conversation: %s", got)
	}
	// Round 1 is done and not the latest: folded to a summary line.
	r1 := `.round[data-round="1"]`
	p.wait("round 1 folded", `document.querySelector('`+r1+` .round-toggle').getAttribute("aria-expanded") === "false" && !document.querySelector('`+r1+` .round-body')`)
	if sum := p.text(r1); !strings.Contains(sum, "Round 1") || !strings.Contains(sum, "started 2 agents") || !strings.Contains(sum, "2 reported") || !strings.Contains(sum, "$2.50") || !strings.Contains(sum, "impl-claude, impl-codex") {
		t.Errorf("round 1's summary: %q", sum)
	}
	// Round 2 runs: open, live, its filter at its start, its results (the tester's, the question) after
	// its timeline; the reviewer, still at work, has no card yet.
	r2 := `.round[data-round="2"]`
	if st := strs(`[document.querySelector('` + r2 + `').dataset.state, document.querySelector('` + r2 + ` .round-sum').innerText]`); st[0] != "running" || !strings.Contains(st[1], "1 working") {
		t.Errorf("round 2's state: %v", st)
	}
	if got := strings.Join(strs(`[...document.querySelectorAll('`+r2+` .rfilter button:not(.timeline-density)')].map(e => e.textContent)`), ","); got != "All,Ccritic,Ctester" && got != "All,Hcritic,Ctester" {
		t.Errorf("round 2's filter: %s", got)
	}
	if got := strings.Join(strs(`[...document.querySelectorAll('`+r2+` .round-body > *')].map(e => e.className.split(" ")[0])`), ","); got != "rfilter,round-tl,res" {
		t.Errorf("round 2's parts: %s", got)
	}
	if got := strings.Join(strs(`[...document.querySelectorAll('`+r2+` .rcard')].map(e => e.dataset.agent)`), ","); got != "tester" {
		t.Errorf("round 2's result cards: %s", got)
	}
	p.wait("the question in round 2", `!!document.querySelector('`+r2+` .res .pnote2.decide') && !document.querySelector('`+r1+` .pnote2.decide')`)
	// Open round 1: its filter, its two result cards, no question.
	p.b.eval(`document.querySelector('`+r1+` .round-toggle').click()`, nil)
	p.wait("round 1 open", `!!document.querySelector('`+r1+` .rfilter') && document.querySelectorAll('`+r1+` .rcard').length === 2`)
	if got := strings.Join(strs(`[...document.querySelectorAll('`+r1+` .rfilter button:not(.timeline-density)')].map(e => e.querySelector(".agent-avatar") ? e.textContent.slice(1) : e.textContent)`), ","); got != "All,impl-claude,impl-codex" {
		t.Errorf("round 1's filter: %s", got)
	}
	lanes := func(sel string) string {
		return strings.Join(strs(`[...new Set([...document.querySelectorAll('`+sel+` .round-tl .lane')].map(e => e.dataset.agent))]`), ",")
	}
	if l := lanes(r1); l != "impl-claude,impl-codex" {
		t.Errorf("round 1's lanes: %s", l)
	}
	if l := lanes(r2); l != "critic,tester" {
		t.Errorf("round 2's lanes: %s", l)
	}
	p.notWiderThan(1440)
	// Filter round 1 to impl-codex: its lanes and cards narrow; round 2's don't.
	p.b.eval(`[...document.querySelectorAll('`+r1+` .rfilter button')].find(e => e.textContent.endsWith("impl-codex")).click()`, nil)
	p.wait("round 1 filtered", `[...document.querySelectorAll('`+r1+` .round-tl .lane')].every(e => e.dataset.agent === "impl-codex") && document.querySelectorAll('`+r1+` .rcard').length === 1`)
	if l := lanes(r2); l != "critic,tester" {
		t.Errorf("round 2's lanes after filtering round 1: %s", l)
	}
	if got := strings.Join(strs(`[...document.querySelectorAll('`+r2+` .rfilter button[aria-pressed=true]')].map(e => e.textContent)`), ","); !strings.HasPrefix(got, "All") {
		t.Errorf("round 2's filter after filtering round 1: %s", got)
	}
	if got := strings.Join(strs(`[...document.querySelectorAll('`+r1+` .rcard')].map(e => e.dataset.agent)`), ","); got != "impl-codex" {
		t.Errorf("round 1's filtered cards: %s", got)
	}
	// And round 2 to the tester: round 1 stays on impl-codex.
	p.b.eval(`[...document.querySelectorAll('`+r2+` .rfilter button')].find(e => e.textContent.endsWith("tester")).click()`, nil)
	p.wait("round 2 filtered", `lanes = [...document.querySelectorAll('`+r2+` .round-tl .lane')], lanes.length > 0 && lanes.every(e => e.dataset.agent === "tester")`)
	if l := lanes(r1); l != "impl-codex" {
		t.Errorf("round 1's lanes after filtering round 2: %s", l)
	}
	// Every step, in one round only.
	p.b.eval(`[...document.querySelectorAll('`+r1+` .rfilter button')].find(e => e.textContent === "every step").click()`, nil)
	p.wait("round 1's every step", `document.querySelector('`+r1+` .timeline-density[aria-pressed=true]').textContent === "every step" && document.querySelector('`+r2+` .timeline-density[aria-pressed=true]').textContent === "milestones"`)
	// The agent's own chat still opens from its lane.
	p.b.eval(`document.querySelector('`+r1+` .lane .open').click()`, nil)
	p.wait("impl-codex's chat", `location.hash === "#/t/T2/a/impl-codex" && document.querySelector(".tx")?.innerText.includes("Money.SumExact")`)
	p.noErrors()

	// Live: the reviewer reports; round 2 shows its card after its timeline.
	p.b.navigate(p.url + "/?panel&bar#/t/T2")
	p.wait("round 2 again", `document.querySelectorAll('`+r2+` .rcard').length >= 1`)
	if err := s.reportResult(th["C2"], authapi.AgentResult{Summary: "The fix is right; one nit on naming.", Status: "done"}); err != nil {
		t.Fatal(err)
	}
	p.wait("the reviewer's card in round 2", `[...document.querySelectorAll('`+r2+` .rcard')].map(e => e.dataset.agent).join() === "critic,tester" && document.querySelectorAll('`+r1+` .rcard').length === 2`)

	// The phone.
	p.b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 2, "mobile": true})
	p.b.navigate(p.url + "/?phone#/t/T2")
	p.wait("the phone's rounds", `document.querySelectorAll(".tl > .round").length === 2 && !!document.querySelector('`+r2+` .rfilter .agent-avatar')`)
	p.notWiderThan(390)
	p.noErrors()
	roundShots(p, r1)
}

// roundShots saves the screenshots of rounds (RUX_SHOTS): the desktop's Work view at 1440 and the
// phone at 390, each with round 1 folded, both rounds open, and round 1 filtered to one agent.
func roundShots(p *webPage, r1 string) {
	if os.Getenv("RUX_SHOTS") == "" {
		return
	}
	for _, v := range []struct {
		name, path string
		w, h       int
		mobile     bool
		doc        string
	}{
		{"desktop", "/#/t/T2", 1440, 1300, false, `document.querySelector(".apanel-f")?.contentDocument`},
		{"phone", "/?phone#/t/T2", 390, 1500, true, `document`},
	} {
		scale := 1
		if v.mobile {
			scale = 2
		}
		p.b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": v.w, "height": v.h, "deviceScaleFactor": scale, "mobile": v.mobile})
		p.b.eval(`localStorage.removeItem("rux.round.T2.1"), true`, new(bool))
		p.b.navigate(p.url + v.path)
		d := `(` + v.doc + `)`
		p.wait(v.name+" rounds", d+`?.querySelectorAll(".tl > .round").length === 2 && !!`+d+`.querySelector('.round[data-round="2"] .rcard')`)
		p.b.eval(d+`.querySelector('`+r1+`').scrollIntoView({block: "start"})`, nil)
		time.Sleep(300 * time.Millisecond)
		p.shot("rounds-collapsed-" + v.name + ".png")
		p.b.eval(d+`.querySelector('`+r1+` .round-toggle').click()`, nil)
		p.wait(v.name+" round 1 open", d+`.querySelectorAll('`+r1+` .rcard').length === 2`)
		p.b.eval(d+`.querySelector('`+r1+`').scrollIntoView({block: "start"})`, nil)
		time.Sleep(300 * time.Millisecond)
		p.shot("rounds-two-" + v.name + ".png")
		p.b.eval(`[...`+d+`.querySelectorAll('`+r1+` .rfilter button')].find(e => e.textContent.endsWith("impl-codex")).click()`, nil)
		p.wait(v.name+" round 1 filtered", d+`.querySelectorAll('`+r1+` .rcard').length === 1`)
		p.b.eval(d+`.querySelector('`+r1+`').scrollIntoView({block: "start"})`, nil)
		time.Sleep(300 * time.Millisecond)
		p.shot("rounds-filtered-" + v.name + ".png")
	}
}
