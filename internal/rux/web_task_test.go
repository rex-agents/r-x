package rux

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// appendAt stores an event as if it happened at ts, for fixtures with a past.
func appendAt(th *thread, ts time.Time, ev string) {
	th.mu.Lock()
	defer th.mu.Unlock()
	se := storedEvent{ID: int64(len(th.events)) + 1, TS: ts.UnixMilli(), Src: "runner", Ev: json.RawMessage(ev)}
	line, _ := json.Marshal(se)
	th.events = append(th.events, line)
	th.logf.Write(append(line, '\n'))
	th.addCost(line)
	th.noteRoster(se.Ev)
	th.statusFromEventLocked(se.Ev)
}

// taskDemo is a task like the mockups' (docs/research/multi-agent-mockups/thread.html): an
// orchestrator, Claude Code and Codex implementers, and a reviewer on the harness.
func taskDemo(t *testing.T) (*server, map[string]*thread) {
	s, _, _ := testServer(t)
	s.name = "jarvis" // past the first-run setup
	s.projects = map[string]*project{"acme/shop": {ID: "acme/shop", Name: "acme/shop", Repo: "https://github.com/acme/shop.git"}}
	now := time.Now()
	at := func(min float64) time.Time { return now.Add(-time.Duration(min * float64(time.Minute))) }
	mk := func(m threadMeta) *thread {
		m.Project, m.Token, m.PromptSent, m.Backend = "acme/shop", m.ID+"-tok", true, "rox"
		th := taskThread(t, s, m)
		th.mu.Lock()
		th.send = make(chan wireMsg, 100) // connected
		th.mu.Unlock()
		return th
	}
	task := mk(threadMeta{ID: "T", Title: "Fix multi-currency rounding in cart totals", Branch: "task/cart-rounding", Model: "opus", Status: "idle", Created: at(17)})
	impl := mk(threadMeta{ID: "A", Title: "Claude's try", Name: "impl-claude", Role: "implementer", Parent: "T", Model: "opus", Status: "idle", Created: at(14), Accounts: map[string]string{"anthropic": "work"},
		Branch: "task/cart-rounding.claude", Budget: nil})
	codex := mk(threadMeta{ID: "B", Title: "Codex's try", Name: "impl-codex", Role: "implementer", Parent: "T", Model: "codex/gpt-5.5", Status: "idle", Created: at(13.9), Accounts: map[string]string{"openai": "client-x"}})
	critic := mk(threadMeta{ID: "C", Title: "review both", Name: "critic", Role: "reviewer", Parent: "T", Engine: "harness", Model: "deepseek/v4", Status: "provisioning", Created: at(13.8)})

	appendAt(task, at(17), `{"type":"rux_user","text":"/bake-off Cart totals are off by a cent when a percentage discount applies to a EUR cart shown in USD. Fix it, with a regression test. Have Claude and Codex both try; deepseek reviews."}`)
	appendAt(task, at(16), `{"type":"assistant","message":{"content":[{"type":"text","text":"Plan: the bug is in `+"`cart.Total`"+`, which converts each line and rounds per line before summing. I'm starting two implementers on their own guests and a reviewer for after."}]}}`)
	appendAt(task, at(14), `{"type":"rux_agent","op":"spawn","name":"impl-claude","id":"A","role":"implementer"}`)
	appendAt(task, at(13.9), `{"type":"rux_agent","op":"spawn","name":"impl-codex","id":"B","role":"implementer"}`)
	appendAt(task, at(13.8), `{"type":"rux_agent","op":"spawn","name":"critic","id":"C","role":"reviewer"}`)
	appendAt(task, at(13.7), `{"type":"result","subtype":"success","duration_ms":200000,"total_cost_usd":0.41,"usage":{"input_tokens":30000,"output_tokens":8000}}`)
	appendAt(task, at(13.6), `{"type":"rux_user","text":"[rux] wake"}`)
	appendAt(task, at(13.5), `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"w1","name":"mcp__rux__wait_agents","input":{"names":["impl-claude","impl-codex"]}}]}}`)

	appendAt(impl, at(14), `{"type":"rux_user","text":"Fix rounding in cart.Total for converted carts with percentage discounts. Add a regression test for EUR→USD with 15% off. Report: diff summary, test output, risks."}`)
	appendAt(impl, at(13.5), `{"type":"assistant","message":{"content":[{"type":"text","text":"I'll read the cart code and find every caller of `+"`Money.Round`"+` before changing anything."}]}}`)
	for i, st := range [][2]string{{"Read", "cart/total.go"}, {"Read", "cart/money.go"}, {"Grep", "Round\\\\( in **/*.go"}, {"Edit", "cart/total.go"}, {"Write", "cart/total_rounding_test.go"}} {
		key := map[string]string{"Read": "file_path", "Grep": "pattern", "Edit": "file_path", "Write": "file_path"}[st[0]]
		appendAt(impl, at(13-float64(i)), fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a%d","name":%q,"input":{%q:%q}}]}}`, i, st[0], key, st[1]))
		appendAt(impl, at(12.9-float64(i)), fmt.Sprintf(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a%d","content":"ok"}]}}`, i))
	}
	appendAt(impl, at(7), `{"type":"result","subtype":"success","duration_ms":400000,"total_cost_usd":1.62,"usage":{"input_tokens":4000,"output_tokens":20000,"cache_read_input_tokens":171000,"cache_creation_input_tokens":9000}}`)
	appendAt(impl, at(6.9), `{"type":"rux_user","text":"Run the tests."}`)
	appendAt(impl, at(1), `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a9","name":"Bash","input":{"command":"go test ./cart/... -run Rounding"}}]}}`)

	appendAt(codex, at(13.9), `{"type":"rux_user","text":"Fix rounding in cart.Total (Codex's try)."}`)
	appendAt(codex, at(12), `{"type":"assistant","message":{"content":[{"type":"text","text":"The rounding should happen once, in the display currency, after the discount. I'm adding a `+"`Money.SumExact`"+` that keeps minor units as `+"`big.Rat`"+` until the end."}]}}`)
	appendAt(codex, at(11), `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"c1","name":"shell","input":{"command":"rg -n \"Round\\(\" cart/ pricing/"}}]}}`)
	appendAt(codex, at(10.9), `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"c1","content":"ok"}]}}`)
	appendAt(codex, at(2), `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"c2","name":"apply_patch","input":{"target":"cart/money.go"}}]}}`)
	appendAt(task, at(3), `{"type":"rux_agent","op":"message","from":"you","to":"impl-codex","id":"B","text":"Also cover JPY (no minor units)."}`)
	_ = critic
	for _, th := range []*thread{task, impl, codex} {
		th.mu.Lock()
		th.meta.Status = "running"
		th.saveMeta()
		th.mu.Unlock()
	}
	return s, map[string]*thread{"T": task, "A": impl, "B": codex, "C": critic}
}

// The task page in headless Chrome: the roster, the timeline and its filters, drill-down into an
// agent and esc back, a message to one agent with @name, the roster drawn only on status changes,
// and the phone's one-line roster.
func TestWebTaskPage(t *testing.T) {
	s, th := taskDemo(t)
	app, _ := s.routes()
	if addr := os.Getenv("RUX_TASK_DEMO"); addr != "" { // a long-running demo, for screenshots
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("demo on http://%s/#/t/T", addr)
		go http.Serve(ln, app)
		time.Sleep(20 * time.Minute)
		return
	}
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	b := startChrome(t)
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": false})
	b.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `window.__errs = []; addEventListener("error", e => __errs.push(e.message)); addEventListener("unhandledrejection", e => __errs.push(String(e.reason)));`})
	b.navigate(srv.URL + "/#/t/T")
	waitJS := func(what, expr string) {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			var ok bool
			b.eval(expr, &ok)
			if ok {
				return
			}
		}
		var page string
		b.eval(`location.hash + " errors: " + JSON.stringify(window.__errs) + " strip: " + document.querySelector("#tstrip").outerHTML.slice(0, 600) + " main: " + document.querySelector("#main").innerText.slice(0, 600)`, &page)
		t.Fatalf("timed out waiting for %s; page: %s", what, page)
	}
	strs := func(expr string) []string {
		var v []string
		b.eval(expr, &v)
		return v
	}

	// The roster: the orchestrator first, then the agents in the order they started.
	waitJS("the roster", `document.querySelectorAll("#tstrip .acard").length === 4`)
	if got := strings.Join(strs(`[...document.querySelectorAll("#tstrip .acard")].map(e => e.dataset.agent)`), ","); got != "orchestrator,impl-claude,impl-codex,critic" {
		t.Errorf("roster: %s", got)
	}
	card := strs(`[...document.querySelectorAll('#tstrip .acard[data-agent="impl-claude"] > div')].map(e => e.textContent)`)
	if j := strings.Join(card, " | "); !strings.Contains(j, "implementer") || !strings.Contains(j, "claude-code · opus") || !strings.Contains(j, "anthropic@work") ||
		!strings.Contains(j, "Bash go test ./cart/... -run Rounding") || !strings.Contains(j, "$1.62") || !strings.Contains(j, "204k tok") {
		t.Errorf("impl-claude's card: %s", j)
	}
	if j := strings.Join(strs(`[...document.querySelectorAll('#tstrip .acard[data-agent="critic"] > div')].map(e => e.textContent)`), " | "); !strings.Contains(j, "harness · deepseek/v4") || !strings.Contains(j, "starting") {
		t.Errorf("critic's card: %s", j)
	}

	// The timeline: your message, the orchestrator's plan, the starts, each agent's lane, the direct message.
	waitJS("the timeline", `document.querySelectorAll(".tl .lane").length >= 3`)
	lanes := strings.Join(strs(`[...document.querySelectorAll(".tl .lane")].map(e => e.dataset.agent)`), ",")
	if !strings.Contains(lanes, "orchestrator") || !strings.Contains(lanes, "impl-claude") || !strings.Contains(lanes, "impl-codex") {
		t.Errorf("lanes: %s", lanes)
	}
	tlText := strings.Join(strs(`[document.querySelector(".tl").innerText]`), "")
	for _, want := range []string{"/bake-off Cart totals", "Plan: the bug is in", "started 3 agents", "you → impl-codex: Also cover JPY", "open impl-claude ›", "Money.SumExact"} {
		if !strings.Contains(tlText, want) {
			t.Errorf("timeline lacks %q:\n%s", want, tlText)
		}
	}

	// Filter: one agent, then every step.
	b.eval(`[...document.querySelectorAll(".tfilter button")].find(e => e.textContent === "impl-claude").click()`, nil)
	waitJS("the filter", `[...document.querySelectorAll(".tl .lane")].every(e => e.dataset.agent === "impl-claude") && document.querySelectorAll(".tl .lane").length > 0`)
	milestones := b.evalInt(`document.querySelectorAll(".tl .lstep").length`)
	b.eval(`[...document.querySelectorAll(".tfilter button")].find(e => e.textContent === "every step").click()`, nil)
	waitJS("every step", fmt.Sprintf(`document.querySelectorAll(".tl .lstep").length > %d`, milestones))
	b.eval(`[...document.querySelectorAll(".tfilter button")].find(e => e.textContent === "all agents").click()`, nil)
	b.eval(`[...document.querySelectorAll(".tfilter button")].find(e => e.textContent === "milestones").click()`, nil)
	waitJS("all agents again", `new Set([...document.querySelectorAll(".tl .lane")].map(e => e.dataset.agent)).size >= 3`)

	// Text and events that change no status never redraw the roster; a new step redraws one card.
	b.eval(`window.__rosterRenders = 0`, nil)
	for i := 0; i < 30; i++ {
		emit(th["A"], fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"text","text":"still reading %d"}]}}`, i))
	}
	waitJS("the timeline to update", `document.querySelector(".tl").innerText.includes("still reading 29")`)
	time.Sleep(1500 * time.Millisecond)
	if n := b.evalInt(`window.__rosterRenders`); n != 0 {
		t.Errorf("text redrew the roster %d times", n)
	}
	emit(th["A"], `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"z1","name":"Edit","input":{"file_path":"cart/total.go"}}]}}`)
	waitJS("the new step", `document.querySelector('#tstrip .acard[data-agent="impl-claude"] .a3').textContent.includes("Edit cart/total.go")`)
	time.Sleep(1500 * time.Millisecond)
	if n := b.evalInt(`window.__rosterRenders`); n != 1 {
		t.Errorf("a step redrew %d cards, want 1", n)
	}

	// A result shows on the card and in the timeline.
	if _, err := s.callManagerTool(th["B"], "report_result", json.RawMessage(`{"summary":"SumExact keeps big.Rat until the end.","status":"ok","tests":{"passed":41,"failed":0},"diff_stat":"+64 -12"}`)); err != nil {
		t.Fatal(err)
	}
	waitJS("the result", `document.querySelector(".tl").innerText.includes("reported its result") && document.querySelector('#tstrip .acard[data-agent="impl-codex"]').textContent.includes("+64 -12")`)

	// @name sends to one agent; the orchestrator gets a note, not a message.
	b.eval(`(() => { const ed = document.querySelector("#ftr .ProseMirror"); ed.focus(); document.execCommand("insertText", false, "@impl-codex use banker's rounding"); })()`, nil)
	waitJS("the send button", `!document.querySelector("#ftr .sendup").disabled`)
	b.eval(`document.querySelector("#ftr .sendup").click()`, nil)
	waitJS("the note", `document.querySelector(".tl").innerText.includes("impl-codex: use banker's rounding")`)
	if outboxLen(th["T"]) != 0 {
		t.Error("the orchestrator got the message as a turn")
	}
	if !strings.Contains(lastOutboxText(th["B"]), "use banker's rounding") || strings.Contains(lastOutboxText(th["B"]), "@impl-codex") {
		t.Errorf("impl-codex got %q", lastOutboxText(th["B"]))
	}

	// Drill-down: a card opens the agent; its chips and side panel; esc goes back to the task.
	b.eval(`document.querySelector('#tstrip .acard[data-agent="impl-codex"]').click()`, nil)
	waitJS("the agent's page", `location.hash === "#/t/T/a/impl-codex" && document.querySelectorAll("#tstrip .achip").length === 5 && !!document.querySelector(".agside .akv") && document.querySelector(".agside").offsetWidth > 200`)
	waitJS("its transcript", `document.querySelector(".tx").innerText.includes("Money.SumExact")`)
	side := strings.Join(strs(`[document.querySelector(".agside").innerText]`), "")
	for _, want := range []string{"implementer", "codex", "gpt-5.5", "client-x", "SumExact keeps big.Rat", "41 passed"} {
		if !strings.Contains(side, want) {
			t.Errorf("side panel lacks %q:\n%s", want, side)
		}
	}
	if cur := strs(`[...document.querySelectorAll('#tstrip .achip[aria-current="true"]')].map(e => e.textContent)`); len(cur) != 1 || !strings.HasPrefix(cur[0], "impl-codex") {
		t.Errorf("current chip: %v", cur)
	}
	b.eval(`document.activeElement?.blur(); document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "]", bubbles: true }))`, nil)
	waitJS("] to the next agent", `location.hash === "#/t/T/a/critic"`)
	b.eval(`document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }))`, nil)
	waitJS("esc back to the task", `location.hash === "#/t/T" && document.querySelectorAll("#tstrip .acard").length === 4`)

	// The phone: one line per agent.
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 2, "mobile": true})
	b.navigate(srv.URL + "/?phone#/t/T")
	waitJS("the phone roster", `document.querySelectorAll("#tstrip .mroster .mrow").length === 4 && !document.querySelector("#tstrip .acard")`)
	if w := b.evalInt(`document.documentElement.scrollWidth`); w > 390 {
		var wide []string
		b.eval(`[...document.querySelectorAll("body *")].filter(e => e.getBoundingClientRect().right > 391).slice(0, 8).map(e => e.tagName + "." + e.className + " " + Math.round(e.getBoundingClientRect().right))`, &wide)
		t.Errorf("the phone page is %dpx wide", w)
		t.Logf("too wide: %v", wide)
	}
}

func lastOutboxText(th *thread) string {
	th.mu.Lock()
	defer th.mu.Unlock()
	if len(th.outbox) == 0 {
		return ""
	}
	return th.outbox[len(th.outbox)-1].Msg.Text
}
