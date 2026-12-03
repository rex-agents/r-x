package rux

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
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
	child := taskThread(t, s, threadMeta{ID: "child", Parent: "B", Token: "child-token", Title: "Check rounding tests", Status: "idle"})
	appendAt(child, time.Now(), `{"type":"assistant","message":{"content":[{"type":"text","text":"The rounding regression passes."}]}}`)
	app, _ := s.routes()
	if addr := os.Getenv("RUX_TASK_DEMO"); addr != "" { // a long-running demo, for screenshots
		earlier := time.Now().Add(-48 * time.Hour)
		taskThread(t, s, threadMeta{ID: "earlier-shop", Project: "acme/shop", Title: "Confirm inventory totals", Status: "idle", Created: earlier, Updated: earlier})
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("demo on http://%s/#/t/T", addr)
		go http.Serve(ln, app)
		time.Sleep(20 * time.Minute)
		return
	}
	srv := httptest.NewServer(s.userOnly(app)) // with the web app's request checks, as rux serve has
	t.Cleanup(srv.Close)
	b := startChrome(t)
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": false})
	b.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `window.__errs = []; addEventListener("error", e => __errs.push(e.message)); addEventListener("unhandledrejection", e => __errs.push(String(e.reason)));`})
	b.navigate(srv.URL + "/?panel&bar#/t/T")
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

	// No stray "null" anywhere: DOM append and replaceChildren print a null child as text.
	if page := strings.Join(strs(`[document.body.innerText]`), ""); regexp.MustCompile(`(^|\s)null(\s|$)`).MatchString(page) {
		t.Errorf("the task page shows a stray null:\n%s", page)
	}

	// The round's filter, where its agents started: one agent, then every step.
	if got := strings.Join(strs(`[...document.querySelectorAll(".tl > .round")].map(e => e.dataset.round + ":" + [...e.querySelectorAll(".rfilter button:not(.timeline-density)")].map(b => b.dataset.agent || b.textContent).join("/"))`), ","); got != "1:All/impl-claude/impl-codex/critic" {
		t.Errorf("the round's filter: %s", got)
	}
	b.eval(`document.querySelector('.round .rfilter button[data-agent="impl-claude"]').click()`, nil)
	waitJS("the filter", `[...document.querySelectorAll(".round-tl .lane")].every(e => e.dataset.agent === "impl-claude") && document.querySelectorAll(".round-tl .lane").length > 0`)
	milestones := b.evalInt(`document.querySelectorAll(".round-tl .lstep").length`)
	b.eval(`[...document.querySelectorAll(".round .rfilter button")].find(e => e.textContent === "every step").click()`, nil)
	waitJS("every step", fmt.Sprintf(`document.querySelectorAll(".round-tl .lstep").length > %d`, milestones))
	b.eval(`[...document.querySelectorAll(".round .rfilter button")].find(e => e.textContent === "All").click()`, nil)
	b.eval(`[...document.querySelectorAll(".round .rfilter button")].find(e => e.textContent === "milestones").click()`, nil)
	waitJS("all agents again", `new Set([...document.querySelectorAll(".round-tl .lane")].map(e => e.dataset.agent)).size >= 2`)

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
	if _, err := s.callManagerTool(th["B"], "report_result", json.RawMessage(`{"summary":"SumExact keeps big.Rat until the end.","status":"done","fields":{"tests":"41 passed","diff":"+64 -12"}}`)); err != nil {
		t.Fatal(err)
	}
	waitJS("the result", `document.querySelector(".tl").innerText.toLowerCase().includes("reported its result") && document.querySelector('#tstrip .acard[data-agent="impl-codex"]').textContent.includes("+64 -12")`)

	// Complete a workflow, then use the roster to address one agent.
	typePrompt := func(text string) {
		b.eval(fmt.Sprintf(`(() => { const ed = document.querySelector("#ftr .ProseMirror"); ed.focus(); document.execCommand("insertText", false, %q); })()`, text), nil)
	}
	keyPrompt := func(key string) {
		b.eval(fmt.Sprintf(`document.querySelector("#ftr .ProseMirror").dispatchEvent(new KeyboardEvent("keydown", {key: %q, bubbles: true, cancelable: true}))`, key), nil)
	}
	typePrompt("/rese")
	waitJS("the workflow suggestion", `document.querySelector('.composer-completion:not([hidden]) [aria-selected="true"]')?.textContent.startsWith("/research")`)
	keyPrompt("Tab")
	waitJS("the completed workflow", `document.querySelector("#ftr .ProseMirror").textContent === "/research "`)
	b.eval(`(() => { const range = document.createRange(); range.selectNodeContents(document.querySelector("#ftr .ProseMirror")); const selection = getSelection(); selection.removeAllRanges(); selection.addRange(range); })()`, nil)
	typePrompt("@impl-")
	waitJS("two matching agents", `document.querySelectorAll('.composer-completion:not([hidden]) [role="option"]').length === 2`)
	keyPrompt("ArrowDown")
	keyPrompt("Tab")
	waitJS("the completed mention", `document.querySelector("#ftr .ProseMirror").textContent === "@impl-codex "`)
	typePrompt("use banker's rounding")
	waitJS("the send button", `!document.querySelector("#ftr .sendup").disabled`)
	b.eval(`document.querySelector("#ftr .sendup").click()`, nil)
	waitJS("the note", `document.querySelector(".tl").innerText.includes("impl-codex: use banker's rounding")`)
	if outboxLen(th["T"]) != 0 {
		t.Error("the orchestrator got the message as a turn")
	}
	if !strings.Contains(lastOutboxText(th["B"]), "use banker's rounding") || strings.Contains(lastOutboxText(th["B"]), "@impl-codex") {
		t.Errorf("impl-codex got %q", lastOutboxText(th["B"]))
	}

	// Drill-down: a card opens the agent; its roster and side panel; esc goes back to the task.
	b.eval(`document.querySelector('#tstrip .acard[data-agent="impl-codex"]').click()`, nil)
	waitJS("the agent's page", `location.hash === "#/t/T/a/impl-codex" && document.querySelectorAll("#tstrip .acard").length === 4 && !!document.querySelector(".agside .akv") && document.querySelector(".agside").offsetWidth > 200`)
	waitJS("its transcript", `document.querySelector(".tx").innerText.includes("Money.SumExact")`)
	side := strings.Join(strs(`[document.querySelector(".agside").innerText]`), "")
	for _, want := range []string{"implementer", "codex", "gpt-5.5", "client-x", "SumExact keeps big.Rat", "41 passed"} {
		if !strings.Contains(side, want) {
			t.Errorf("side panel lacks %q:\n%s", want, side)
		}
	}
	if cur := strs(`[...document.querySelectorAll('#tstrip .acard[aria-current="true"]')].map(e => e.querySelector(".a1 b").textContent)`); len(cur) != 1 || !strings.HasPrefix(cur[0], "impl-codex") {
		t.Errorf("current agent: %v", cur)
	}
	(&webPage{t: t, b: b}).shot("desktop-agent-chat.png")
	b.eval(`document.querySelector(".agent-details-toggle").click()`, nil)
	waitJS("the collapsed desktop inspector", `document.querySelector(".agside").hidden && document.querySelector(".agent-details-toggle").getAttribute("aria-expanded") === "false"`)
	b.eval(`document.querySelector(".agent-details-toggle").click()`, nil)
	b.eval(`document.activeElement?.blur(); document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "]", bubbles: true }))`, nil)
	waitJS("] to the next agent", `location.hash === "#/t/T/a/critic"`)
	b.eval(`document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }))`, nil)
	waitJS("esc back to the task", `location.hash === "#/t/T" && document.querySelectorAll("#tstrip .acard").length === 4`)

	// The phone: one line per agent.
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 2, "mobile": true})
	b.navigate(srv.URL + "/?phone#/t/T")
	waitJS("the mobile thread inspector", `!!document.querySelector('[aria-label="Toggle thread inspector"]')`)
	b.eval(`document.querySelector('[aria-label="Toggle thread inspector"]').click()`, nil)
	waitJS("the phone roster", `document.querySelectorAll(".agent-sheet[open] .mrow").length === 4`)
	(&webPage{t: t, b: b}).shot("task-mobile-agents.png")
	if w := b.evalInt(`document.documentElement.scrollWidth`); w > 390 {
		var wide []string
		b.eval(`[...document.querySelectorAll("body *")].filter(e => e.getBoundingClientRect().right > 391).slice(0, 8).map(e => e.tagName + "." + e.className + " " + Math.round(e.getBoundingClientRect().right))`, &wide)
		t.Errorf("the phone page is %dpx wide", w)
		t.Logf("too wide: %v", wide)
	}
	b.eval(`document.querySelector(".mrow[data-agent=impl-codex]").click()`, nil)
	waitJS("the phone agent transcript", `location.hash === "#/t/T/a/impl-codex" && document.querySelector(".tx")?.innerText.includes("Money.SumExact")`)
	(&webPage{t: t, b: b}).notWiderThan(390)
	(&webPage{t: t, b: b}).shot("phone-agent-chat.png")
	waitJS("the compact reply row", `getComputedStyle(document.querySelector("#ftr .composer-card")).display === "grid" &&
		document.querySelector("#ftr .mpill").offsetWidth === 0`)
	b.eval(`document.querySelector("#ftr .chat-composer-grip").click()`, nil)
	waitJS("the expanded reply composer", `document.querySelector("#ftr .prompt").offsetHeight >= 96 &&
		document.querySelector("#ftr .mpill").offsetWidth > 0`)
	b.eval(`requestAnimationFrame(() => requestAnimationFrame(() => { window.composerPainted = true; }))`, nil)
	waitJS("the painted expanded composer", `window.composerPainted === true`)
	(&webPage{t: t, b: b}).shot("phone-agent-composer-expanded.png")
	b.eval(`document.activeElement.blur()`, nil)
	waitJS("the empty composer collapses on blur", `getComputedStyle(document.querySelector("#ftr .composer-card")).display === "grid"`)
	b.eval(`document.querySelector(".agent-details-toggle").click()`, nil)
	waitJS("the phone inspector", `document.querySelector("dialog.agent-sheet[open] .agside")?.offsetHeight > 0 &&
		document.querySelector("dialog.agent-sheet[open] .agside").innerText.includes("implementer") &&
		Math.abs(document.querySelector("dialog.agent-sheet").getBoundingClientRect().bottom - innerHeight) < 2`)
	b.eval(`requestAnimationFrame(() => requestAnimationFrame(() => { window.agentSheetPainted = true; }))`, nil)
	waitJS("the painted agent sheet", `window.agentSheetPainted === true`)
	(&webPage{t: t, b: b}).shot("phone-agent-details.png")
	b.eval(`document.querySelector(".agent-sheet header button").click(); document.querySelector(".agent-switch button[aria-label='Next agent']").click()`, nil)
	waitJS("the next agent button", `location.hash === "#/t/T/a/critic"`)
	b.navigate(srv.URL + "/#/t/B/s/child")
	waitJS("the read-only nested transcript", `document.querySelector(".tx")?.innerText.includes("The rounding regression passes.") &&
		document.querySelector("#ftr .composer-card.locked") && document.querySelector(".subagent-context a")?.getAttribute("href") === "#/t/B"`)
	(&webPage{t: t, b: b}).shot("phone-nested-agent-chat.png")
}

func lastOutboxText(th *thread) string {
	th.mu.Lock()
	defer th.mu.Unlock()
	if len(th.outbox) == 0 {
		return ""
	}
	return th.outbox[len(th.outbox)-1].Msg.Text
}

// researchDemo is a research fan-out (the /research skill): three scouts with no checkout
// (workspace none) in the task's guest, on three engines, each reporting the fields the
// orchestrator asked for (answer, confidence, sources, monthly cost, open questions) plus links
// and a shared file; then the orchestrator asks the user which way to go. Nothing in it is code.
func researchDemo(t *testing.T) (*server, map[string]*thread) {
	s, _, _ := testServer(t)
	s.name, s.memory = "jarvis", "4G"
	s.projects = map[string]*project{"acme/billing": {ID: "acme/billing", Name: "acme/billing", Repo: "https://github.com/acme/billing.git"}}
	now := time.Now()
	at := func(min float64) time.Time { return now.Add(-time.Duration(min * float64(time.Minute))) }
	const guest = "rv-billing-0123456789ab"
	mk := func(m threadMeta) *thread {
		m.Project, m.Token, m.PromptSent, m.Backend, m.Guest = "acme/billing", m.ID+"-tok", true, "rox", guest
		if m.Parent != "" {
			m.Placement, m.Workspace, m.SharedGuest, m.Worktree = "shared", authapi.WorkspaceNone, true, "/home/u/work/rux-R-"+m.Name
		}
		th := taskThread(t, s, m)
		th.mu.Lock()
		th.send = make(chan wireMsg, 100)
		th.mu.Unlock()
		return th
	}
	task := mk(threadMeta{ID: "R", Title: "Which job queue for billing retries?", Branch: "main", WorkDir: "/home/u/work/billing", Model: "opus", Status: "idle", Created: at(26)})
	pg := mk(threadMeta{ID: "P", Title: "Postgres as the queue", Name: "scout-pg", Role: "researcher", Parent: "R", Model: "opus", Status: "idle", Created: at(24)})
	nats := mk(threadMeta{ID: "N", Title: "NATS JetStream", Name: "scout-nats", Role: "researcher", Parent: "R", Model: "codex/gpt-5.5", Status: "idle", Created: at(23.9)})
	sqs := mk(threadMeta{ID: "Q", Title: "SQS", Name: "scout-sqs", Role: "researcher", Parent: "R", Engine: "harness", Model: "deepseek/v4", Status: "idle", Created: at(23.8)})
	appendAt(task, at(26), `{"type":"rux_user","text":"/research Which job queue should billing use for retries? We run Postgres 16 already; ~40k jobs/day, spiky at month end."}`)
	appendAt(task, at(25), `{"type":"assistant","message":{"content":[{"type":"text","text":"Three candidates, one scout each, no checkout needed. Each reports: answer, confidence, sources, cost per month, open questions."}]}}`)
	for _, a := range [][3]string{{"scout-pg", "P", "researcher"}, {"scout-nats", "N", "researcher"}, {"scout-sqs", "Q", "researcher"}} {
		appendAt(task, at(24), `{"type":"rux_agent","op":"spawn","name":"`+a[0]+`","id":"`+a[1]+`","role":"`+a[2]+`"}`)
	}
	appendAt(pg, at(24), `{"type":"rux_user","text":"Research Postgres (SKIP LOCKED) as billing's retry queue."}`)
	appendAt(pg, at(9), `{"type":"result","subtype":"success","duration_ms":800000,"total_cost_usd":0.94,"usage":{"input_tokens":9000,"output_tokens":14000,"cache_read_input_tokens":90000}}`)
	appendAt(nats, at(23.9), `{"type":"rux_user","text":"Research NATS JetStream as billing's retry queue."}`)
	appendAt(nats, at(8), `{"type":"result","subtype":"success","duration_ms":900000,"total_cost_usd":0.71,"usage":{"input_tokens":12000,"output_tokens":11000}}`)
	appendAt(sqs, at(23.8), `{"type":"rux_user","text":"Research SQS as billing's retry queue."}`)
	appendAt(sqs, at(6), `{"type":"result","subtype":"success","duration_ms":1000000,"total_cost_usd":0.12,"usage":{"input_tokens":20000,"output_tokens":9000}}`)
	notes, _, err := s.shareAssetBytes(pg, []byte("# SKIP LOCKED at 40k jobs/day\n\nbench notes\n"), "pg-bench.md", "with scout-pg's result")
	if err != nil {
		t.Fatal(err)
	}
	report := func(th *thread, r authapi.AgentResult) {
		t.Helper()
		if err := s.reportResult(th, r); err != nil {
			t.Fatal(err)
		}
	}
	report(pg, authapi.AgentResult{Summary: "**Postgres fits.** `SELECT … FOR UPDATE SKIP LOCKED` on a jobs table handles 40k/day with headroom; retries are a column update in the same transaction as the billing write.", Status: "done",
		Fields: authapi.Fields{{Key: "answer", Value: "Postgres (SKIP LOCKED)"}, {Key: "confidence", Value: "high"}, {Key: "sources", Value: 7.0}, {Key: "cost / month", Value: "$0 (existing db)"}, {Key: "transactional", Value: true}, {Key: "open questions", Value: "vacuum load at month end"}},
		Links:  []authapi.ResultLink{{Title: "PG docs: SKIP LOCKED", URL: "https://www.postgresql.org/docs/16/sql-select.html"}}, Files: []authapi.ResultFile{{Path: "notes/pg-bench.md", File: notes, URL: "/api/threads/P/assets/" + notes}}})
	report(nats, authapi.AgentResult{Summary: "JetStream works and is fast, but it's a new service to run and the retry can't share the billing transaction.", Status: "done",
		Fields: authapi.Fields{{Key: "answer", Value: "NATS JetStream"}, {Key: "confidence", Value: "medium"}, {Key: "sources", Value: 5.0}, {Key: "cost / month", Value: "~$90 (3 small nodes)"}, {Key: "transactional", Value: false}, {Key: "open questions", Value: "who runs it on call"}},
		Links:  []authapi.ResultLink{{Title: "JetStream docs", URL: "https://docs.nats.io/nats-concepts/jetstream"}}})
	report(sqs, authapi.AgentResult{Summary: "SQS is cheap and managed; the outbox pattern is needed for exactly-once with the billing write.", Status: "partial",
		Fields: authapi.Fields{{Key: "answer", Value: "SQS + outbox"}, {Key: "confidence", Value: "medium"}, {Key: "sources", Value: 4.0}, {Key: "cost / month", Value: "~$1"}, {Key: "transactional", Value: false}, {Key: "region", Value: "eu-west-1 only"}}})
	appendAt(task, at(5), `{"type":"assistant","message":{"content":[{"type":"text","text":"All three reported. Postgres is the clear fit on cost and transactions; asking you."}]}}`)
	if _, err := s.requestDecision(context.Background(), task, decisionReq{Question: "Which queue should billing use for retries?", Default: "pg", Options: []authapi.DecisionOption{
		{ID: "pg", Label: "Postgres (SKIP LOCKED)", Detail: "no new service; retries in the billing transaction"},
		{ID: "nats", Label: "NATS JetStream", Detail: "fast, but a new service to run"},
		{ID: "more", Label: "Dig deeper on SQS", Detail: "scout-sqs keeps going on the outbox", Action: &authapi.DecisionAction{Type: authapi.ActionNone}},
		{ID: "stop", Label: "Stop the scouts", Action: &authapi.DecisionAction{Type: authapi.ActionStopAgents, Names: []string{"scout-pg", "scout-nats", "scout-sqs"}}},
	}}); err != nil {
		t.Fatal(err)
	}
	return s, map[string]*thread{"R": task, "P": pg, "N": nats, "Q": sqs}
}

// webPage opens path of app in headless Chrome at width × height (a phone when mobile).
type webPage struct {
	t   *testing.T
	b   *browser
	url string
}

func openWebPage(t *testing.T, app http.Handler, path string, width, height int, mobile bool) *webPage {
	t.Helper()
	srv := httptest.NewServer(app) // callers pass the app behind s.userOnly, as rux serve has
	t.Cleanup(srv.Close)
	b := startChrome(t)
	scale := 1
	if mobile {
		scale = 2
	}
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": height, "deviceScaleFactor": scale, "mobile": mobile})
	b.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `window.__errs = []; addEventListener("error", e => __errs.push(e.message)); addEventListener("unhandledrejection", e => __errs.push(String(e.reason))); window.alert = (m) => __errs.push("alert: " + m);`})
	b.navigate(srv.URL + path)
	return &webPage{t: t, b: b, url: srv.URL}
}

func (p *webPage) wait(what, expr string) {
	p.t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		var ok bool
		p.b.eval(expr, &ok)
		if ok {
			return
		}
	}
	var page string
	p.b.eval(`location.hash + " errors: " + JSON.stringify(window.__errs) + " main: " + document.querySelector("#main").innerText.slice(0, 800)`, &page)
	p.t.Fatalf("timed out waiting for %s; page: %s", what, page)
}

func (p *webPage) text(sel string) string {
	var v string
	p.b.eval(`(document.querySelector(`+"`"+sel+"`"+`) || {}).innerText || ""`, &v)
	return v
}

func (p *webPage) noErrors() {
	p.t.Helper()
	var errs []string
	p.b.eval(`window.__errs`, &errs)
	if len(errs) > 0 {
		p.t.Errorf("page errors: %v", errs)
	}
}

func (p *webPage) notWiderThan(w int) {
	p.t.Helper()
	if got := p.b.evalInt(`document.documentElement.scrollWidth`); got > w {
		var wide []string
		p.b.eval(fmt.Sprintf(`[...document.querySelectorAll("body *")].filter(e => e.getBoundingClientRect().right > %d && !e.closest(".rwrap")).slice(0, 8).map(e => e.tagName + "." + e.className + " " + Math.round(e.getBoundingClientRect().right))`, w+1), &wide)
		p.t.Errorf("the page is %dpx wide: %v", got, wide)
	}
}

// shot saves a screenshot to dir/name when RUX_SHOTS names a folder: for looking at.
func (p *webPage) shot(name string) {
	dir := os.Getenv("RUX_SHOTS")
	if dir == "" {
		return
	}
	var r struct{ Data string }
	json.Unmarshal(p.b.call("Page.captureScreenshot", map[string]any{"format": "png", "captureBeyondViewport": true}), &r)
	data, _ := base64.StdEncoding.DecodeString(r.Data)
	os.WriteFile(filepath.Join(dir, name), data, 0o644)
}

func TestWebPhoneWorkNavigation(t *testing.T) {
	s, _ := taskDemo(t)
	earlier := time.Now().Add(-48 * time.Hour)
	taskThread(t, s, threadMeta{ID: "earlier-shop", Project: "acme/shop", Title: "Confirm inventory totals", Status: "idle", Created: earlier, Updated: earlier})
	s.vaultDefault = "leader"
	app, _ := s.routes()
	p := openWebPage(t, s.userOnly(app), "/#/home/today?view=daily", 390, 844, true)
	p.wait("collapsed Work options", `!!document.querySelector(".pack.daily") &&
		document.querySelector("#work-controls").offsetWidth > 0 &&
		getComputedStyle(document.querySelector("#toptools")).display === "none"`)
	p.notWiderThan(390)
	p.shot("phone-work.png")
	p.wait("the Earlier day", `!!document.querySelector(".daily-earlier .lday .lrow")`)
	p.b.eval(`document.querySelector(".daily-earlier .lday .lrow").click()`, nil)
	p.wait("Earlier threads visibly indented under their project", `(() => {
		const folder = document.querySelector(".earlier-project svg");
		const thread = document.querySelector(".earlier-thread .lrow");
		return !!folder && !!thread && thread.getBoundingClientRect().left - folder.getBoundingClientRect().left > 16;
	})()`)
	p.b.eval(`document.querySelector(".earlier-project").scrollIntoView({block: "center"})`, nil)
	p.shot("phone-earlier-nesting.png")

	p.b.eval(`document.querySelector("#work-controls").click(), true`, new(bool))
	p.wait("expanded Work options", `document.querySelector("#work-controls").getAttribute("aria-expanded") === "true" &&
		document.querySelector("#toptools").offsetHeight > 0 &&
		document.querySelector("#toptools [aria-label='New thread']").offsetWidth === 0 &&
		document.querySelector("#work-compose").offsetWidth > 0`)
	p.notWiderThan(390)
	p.wait("icon-only List toggle with hover text", `document.querySelector("#toptools [aria-label='List view'] svg").getBoundingClientRect().width > 0 &&
		document.querySelector("#toptools [aria-label='List view']").title === "List view" &&
		document.querySelector("#work-compose").title === "New thread" &&
		document.querySelector("#work-controls").title === "Work view options"`)
	p.b.eval(`requestAnimationFrame(() => requestAnimationFrame(() => { window.listControlsPainted = true; }))`, nil)
	p.wait("the painted List controls", `window.listControlsPainted === true`)
	p.shot("phone-work-options.png")
	p.b.navigate(p.url + "/#/home/today?view=daily&layout=tree")
	p.wait("the Tree header", `document.querySelector(".pack.treeview") && document.querySelector("#tree-heading").offsetWidth > 0 &&
		document.querySelector("#tree-summary").textContent.includes("threads working") &&
		getComputedStyle(document.querySelector("#toptools")).display === "none"`)
	p.notWiderThan(390)
	p.shot("phone-tree.png")
	p.b.eval(`document.querySelector("#work-controls").click(), true`, new(bool))
	p.wait("Tree layout controls", `document.querySelector("#toptools").offsetHeight > 0`)
	p.wait("one row of Tree controls including Search", `(() => {
		const tools = document.querySelector("#toptools"), search = tools.querySelector(".tree-search");
		const center = el => { const r = el.getBoundingClientRect(); return (r.top + r.bottom) / 2; };
		const controls = [...tools.children].filter(el => el.getBoundingClientRect().width > 0);
		return search.getBoundingClientRect().width > 0 && getComputedStyle(tools).flexWrap === "nowrap" &&
			controls.every(el => Math.abs(center(el) - center(search)) < 2);
	})()`)
	p.b.eval(`requestAnimationFrame(() => requestAnimationFrame(() => { window.treeControlsPainted = true; }))`, nil)
	p.wait("the painted Tree controls", `window.treeControlsPainted === true`)
	p.notWiderThan(390)
	p.shot("phone-tree-options.png")
	p.b.navigate(p.url + "/#/home/today?view=all")
	p.wait("the all-time project card", `document.querySelector(".pack.all-time .work-projects .l1") &&
		document.querySelector(".mobile-today-head h1").textContent === "All time"`)
	p.notWiderThan(390)
	p.shot("phone-all-time.png")
	p.b.eval(`document.querySelector(".mobile-today-head .palette-trigger").click(), true`, new(bool))
	p.wait("the phone search palette", `document.querySelector("#command-palette[open] .palette-results h2")`+" !== null")
	p.notWiderThan(390)
	p.shot("phone-command-palette.png")
	p.b.eval(`(() => { const input = document.querySelector("#command-palette input"); input.value = "> new"; input.dispatchEvent(new Event("input")); })()`, nil)
	p.wait("command-only search", `document.querySelectorAll(".palette-results h2").length === 1 && document.querySelectorAll(".palette-results a").length === 2`)
	p.b.eval(`document.querySelector(".palette-input button").click()`, nil)
	p.b.eval(`document.querySelector("#work-compose").click(), true`, new(bool))
	p.wait("new thread composer", `!!document.querySelector(".composer-card")`)
	p.noErrors()
	p.b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1440, "height": 900, "deviceScaleFactor": 1, "mobile": false})
	p.b.navigate(p.url + "/#/home/today?view=daily")
	p.wait("the desktop search bar", `document.querySelector(".pack.split .sidebar-search")?.offsetWidth > 0`)
	p.wait("the compact desktop Today rows", `document.querySelector(".pack.split.daily .l0 .lrow")?.offsetHeight === 30 &&
		document.querySelector(".pack.split.daily .l1 .daily-row-icon")?.offsetWidth > 0`)
	p.wait("the desktop compose icon and layout tooltips", `(() => {
		const tools = document.querySelector("#toptools"), create = tools.querySelector("[aria-label='New thread']");
		return create.title === "New thread" && create.textContent.trim() === "" &&
			create.querySelector("path").getAttribute("d") === document.querySelector("#work-compose path").getAttribute("d") &&
			create.querySelector("path").getAttribute("d").includes("11.5 1.5") &&
			[...tools.querySelectorAll(".seg2 button")].every(button => button.title === button.getAttribute("aria-label"));
	})()`)
	p.shot("desktop-today.png")
	p.wait("the Today activity card", `!!document.querySelector(".sofar .scard")`)
	if got := p.text(".sofar"); strings.HasSuffix(strings.TrimSpace(got), "null") {
		t.Fatalf("Today activity ends with a placeholder: %q", got)
	}
	p.b.eval(`document.querySelector(".sofar").scrollIntoView({block: "end"})`, nil)
	p.shot("desktop-today-activity.png")
	p.b.eval(`document.querySelector(".sidebar-search").click()`, nil)
	p.wait("the desktop shortcut hints", `document.querySelectorAll("#command-palette[open] .palette-row-status kbd").length === 4`)
	p.shot("desktop-command-palette.png")
	p.b.eval(`document.elementFromPoint(1, 1).dispatchEvent(new MouseEvent("click", { bubbles: true, clientX: 1, clientY: 1 }))`, nil)
	p.wait("palette dismissed by the backdrop", `!document.querySelector("#command-palette[open]")`)
	for _, create := range []struct{ action, view, selector, shot string }{
		{"New thread", "daily", ".composer-card", "desktop-new-thread.png"},
		{"New project", "all", "button.run", "desktop-new-project.png"},
	} {
		p.b.navigate(p.url + "/#/home/today?view=" + create.view)
		p.wait("the "+create.view+" sidebar", `location.hash.endsWith("view=" + `+fmt.Sprintf("%q", create.view)+`) && document.querySelector(".pack.split .sidebar-search")?.offsetWidth > 0`)
		p.b.eval(fmt.Sprintf(`[...document.querySelectorAll("#toptools a, .daily-sidebar-footer a")].find(a => a.title === %q).click()`, create.action), nil)
		p.wait(create.action+" inside Work", fmt.Sprintf(`(() => {
			const frame = document.querySelector(".pack.split .apanel-f:not([hidden])");
			return document.querySelector(".sidebar-search")?.offsetWidth > 0 &&
				!!frame?.contentDocument?.querySelector(%q) && !!frame.contentDocument.querySelector("button.back");
		})()`, create.selector))
		if create.action == "New thread" {
			p.wait("the Codex label without a credential source", `document.querySelector(".apanel-f").contentDocument
				.querySelector("select[aria-label='provider type'] option[value=codex]")?.textContent === "codex"`)
			p.b.eval(`(() => {
				const sel = document.querySelector(".apanel-f").contentDocument.querySelector("select[aria-label='provider type']");
				sel.value = "codex";
				sel.dispatchEvent(new Event("change", { bubbles: true }));
			})()`, nil)
		}
		p.shot(create.shot)
		p.b.eval(`document.querySelector(".apanel-f").contentDocument.querySelector("button.back").click()`, nil)
		p.wait("return to the "+create.view+" selection", `!location.hash.includes("create=") && document.querySelector(".pack.split .sidebar-search")?.offsetWidth > 0`)
	}
	p.b.navigate(p.url + "/#/home/t/T?view=all&layout=tree")
	p.wait("the selected task preview", `document.querySelector(".tree-preview:not([hidden])")?.offsetWidth > 0 && document.querySelectorAll(".tree-preview a").length === 4`)
	p.b.eval(`document.querySelector(".tzoom [aria-label='Fit all']").click()`, nil)
	p.wait("the fitted graph", `(() => { const graph = document.querySelector(".tw").getBoundingClientRect(); return graph.left >= 0 && graph.right <= innerWidth; })()`)
	p.wait("one desktop Tree heading", `document.querySelector("#work-context-title").textContent === "All projects" &&
		document.querySelector("#work-context-title").offsetWidth > 0 && !document.querySelector("#tree-heading").offsetWidth`)
	p.shot("desktop-tree-preview.png")
	p.b.eval(`document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "p", bubbles: true }))`, nil)
	p.wait("New project retains the Tree sidebar", `location.hash.includes("layout=tree&create=project") &&
		document.querySelector(".pack.treeview.split .pack-main")?.offsetWidth > 0 &&
		!!document.querySelector(".apanel-f").contentDocument?.querySelector("form.nt button.run")`)
	p.shot("desktop-tree-new-project.png")
	p.b.eval(`document.querySelector(".apanel-f").contentDocument.querySelector("button.back").click()`, nil)
	p.wait("the Tree and its selection restored", `location.hash.includes("/t/T?") && !location.hash.includes("create=") &&
		document.querySelector(".pack.treeview .tv")?.offsetWidth > 0`)

	p.b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 2, "mobile": true})
	p.b.eval(`document.querySelector(".tzoom [aria-label='Fit all']").click()`, nil)
	p.wait("the fitted phone graph", `(() => { const graph = document.querySelector(".tw").getBoundingClientRect(); return graph.left >= 0 && graph.right <= innerWidth; })()`)
	p.shot("phone-tree-fit.png")
	p.b.navigate(p.url + "/#/home/today?view=daily")
	p.b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 768, "height": 900, "deviceScaleFactor": 1, "mobile": false})
	p.wait("the mobile list at 768px", `document.querySelector(".pack.daily:not(.split) .work-projects")?.offsetWidth > 0 &&
		document.querySelector("#work-controls").offsetWidth > 0 && getComputedStyle(document.querySelector("#toptools")).display === "none"`)
	p.notWiderThan(768)
	p.shot("today-768.png")
	p.b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1024, "height": 900, "deviceScaleFactor": 1, "mobile": false})
	p.wait("the desktop split list at 1024px", `document.querySelector(".pack.daily.split .apanel")?.offsetWidth > 0 &&
		document.querySelector(".pack.split .sidebar-search").offsetWidth > 0 && document.querySelector("#work-controls").offsetWidth === 0`)
	p.notWiderThan(1024)
	p.shot("today-1024.png")
	p.b.navigate(p.url + "/#/t/T")
	p.wait("a full-height Daily sidebar on the task timeline", `(() => {
		const sidebar = document.querySelector(".pack.split .pack-main"), top = document.querySelector("#top"),
			frame = document.querySelector(".apanel-f");
		if (!sidebar || !frame?.contentDocument) return false;
		const box = sidebar.getBoundingClientRect();
		return location.hash.startsWith("#/home/t/T?") && box.top === 0 && box.bottom === innerHeight && top.getBoundingClientRect().left === box.right &&
			sidebar.querySelector(".pack-body").offsetWidth > 0 &&
			document.querySelector("#work-context-title").textContent.includes("currency") &&
			top.querySelector("#work-thread-tools [aria-label=\"Collapse thread details\"]") && !top.querySelector("#work-thread-tools .seg2") &&
			frame.contentDocument.querySelector(".pane-bar").offsetHeight === 0;
	})()`)
	p.notWiderThan(1024)
	p.shot("desktop-work-task.png")
	p.b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1440, "height": 900, "deviceScaleFactor": 1, "mobile": false})
	p.wait("the wide Work task layout", `innerWidth === 1440 && document.querySelector("#top").offsetHeight < 65 &&
		Math.abs(document.querySelector(".apanel").getBoundingClientRect().left - document.querySelector(".pack-main").getBoundingClientRect().right) < 1 &&
		!!document.querySelector(".apanel-f").contentDocument?.querySelector(".tl .lane")`)
	p.wait("visible inspector beside the task timeline", `(() => {
		const doc = document.querySelector(".apanel-f").contentDocument;
		const inspector = doc.querySelector(".task-inspector");
		return inspector?.offsetWidth > 0 && inspector.querySelectorAll(".task-inspector-agent").length === 3 &&
			inspector.querySelector(".task-stop-all")?.textContent === "Stop all" && !doc.querySelector("#ftr .to-row, #ftr select[aria-label=\"send to\"]") &&
			inspector.getBoundingClientRect().left >= doc.querySelector("#ftr").getBoundingClientRect().right - 1;
	})()`)
	p.wait("the desktop sidebar view and footer controls", `document.querySelectorAll(".work-sidebar-brand .seg2 button").length === 3 &&
		document.querySelectorAll(".daily-sidebar-footer a").length === 3 &&
		!document.querySelector("#top [aria-label='Open full screen']")`)
	p.wait("thread title status and metadata", `document.querySelector("#work-context-status.pill.ok:not([hidden])") &&
		document.querySelector("#work-context-meta").textContent.includes("task/cart-rounding") &&
		document.querySelector("#work-context-meta").textContent.includes("opus")`)
	p.wait("the details toggle is the final Work toolbar action", `document.querySelector("#work-thread-tools").lastElementChild.matches(".work-details-toggle[aria-expanded=true]")`)
	p.b.eval(`requestAnimationFrame(() => requestAnimationFrame(() => { window.openDetailsPainted = true; }))`, nil)
	p.wait("painted open inspector", `window.openDetailsPainted`)
	p.wait("Archived directly above the sidebar footer", `document.querySelector(".work-archived").nextElementSibling.matches(".daily-sidebar-footer") &&
		!document.querySelector("#toptools input[type=checkbox]")`)
	p.b.eval(`document.querySelector(".work-archived input").click()`, nil)
	p.wait("the sidebar toggle stays checked after redraw", `document.querySelector(".work-archived input").checked`)
	p.b.eval(`document.querySelector(".work-archived input").click()`, nil)
	p.shot("desktop-details-open.png")
	p.b.eval(`document.querySelector("#top .work-details-toggle").click()`, nil)
	p.wait("the thread inspector collapses and the chat fills its column", `(() => {
		const doc = document.querySelector(".apanel-f").contentDocument;
		return document.querySelector(".work-details-toggle").getAttribute("aria-expanded") === "false" &&
			doc.querySelector(".task-inspector.details-collapsed")?.offsetWidth === 0 &&
			doc.querySelector("#main").getBoundingClientRect().right === doc.documentElement.clientWidth;
	})()`)
	p.shot("desktop-details-collapsed.png")
	p.b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 1, "mobile": true})
	p.wait("the selected task on mobile", `location.hash === "#/t/T" && !!document.querySelector(".tl .lane")`)
	p.wait("the mobile info button is the last header action", `document.querySelector(".task-phone-actions").lastElementChild.matches("[aria-label='Toggle thread inspector']")`)
	p.b.eval(`document.querySelector(".task-phone-actions").lastElementChild.click()`, nil)
	p.wait("mobile details sheet", `document.querySelector(".agent-sheet[open] .task-inspector")?.offsetWidth > 0`)
	p.shot("phone-details-sheet.png")
	p.b.eval(`document.querySelector(".agent-sheet[open]").close()`, nil)
	p.wait("the mobile reply floats with rounded bottom corners", `(() => {
		const card = document.querySelector("#ftr .composer-card"), box = card.getBoundingClientRect();
		return box.left >= 8 && innerWidth - box.right >= 8 && innerHeight - box.bottom >= 7 &&
			parseFloat(getComputedStyle(card).borderBottomLeftRadius) >= 20;
	})()`)
	p.shot("phone-resized-task.png")
	p.b.eval(`document.querySelector("#ftr .prompt").focus()`, nil)
	p.wait("the focused mobile reply stays inset", `(() => {
		const card = document.querySelector("#ftr .composer-card"), box = card.getBoundingClientRect();
		return card.matches(":focus-within") && box.left >= 8 && innerWidth - box.right >= 8 &&
			parseFloat(getComputedStyle(card).borderBottomRightRadius) >= 20;
	})()`)
	p.shot("phone-floating-composer-focused.png")

	p.b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1440, "height": 900, "deviceScaleFactor": 1, "mobile": false})
	p.wait("the selected task after widening", `location.hash.startsWith("#/home/t/T?") &&
		!!document.querySelector(".apanel-f").contentDocument?.querySelector(".task-inspector-agent")`)
	p.wait("the inspector remains collapsed after returning to desktop", `document.querySelector(".work-details-toggle")?.getAttribute("aria-expanded") === "false"`)
	p.b.eval(`document.querySelector(".work-details-toggle").click()`, nil)
	p.wait("details expanded again", `document.querySelector(".apanel-f").contentDocument.querySelector(".task-inspector").offsetWidth > 170`)
	p.b.eval(`document.querySelector("[aria-label='Collapse sidebar']").click()`, nil)
	p.wait("a collapsed Work sidebar", `!document.querySelector(".pack-main").offsetWidth &&
		document.querySelector("#work-sidebar-expand").offsetWidth > 0 &&
		document.querySelector(".apanel").getBoundingClientRect().left === 0`)
	p.shot("desktop-work-sidebar-collapsed.png")
	p.b.eval(`document.querySelector("#work-sidebar-expand").click()`, nil)
	p.wait("an expanded Work sidebar", `(() => {
		const sidebar = document.querySelector(".pack-main").getBoundingClientRect();
		const pane = document.querySelector(".apanel").getBoundingClientRect();
		return sidebar.width >= 263 && Math.abs(pane.left - sidebar.right) < 1 &&
			Math.abs(document.querySelector("#top").getBoundingClientRect().left - sidebar.right) < 1;
	})()`)
	p.wait("the left-aligned view switcher has centered icons", `(() => {
		const header = document.querySelector(".work-sidebar-brand");
		const switcher = header.querySelector(".seg2");
		const inset = switcher.getBoundingClientRect().left - header.getBoundingClientRect().left;
		return Math.abs(inset - parseFloat(getComputedStyle(header).paddingLeft)) < 1 &&
			[...switcher.querySelectorAll("button")].every(button => {
				const b = button.getBoundingClientRect(), icon = button.querySelector("svg").getBoundingClientRect();
				return Math.abs((b.left + b.right) - (icon.left + icon.right)) < 1 &&
					Math.abs((b.top + b.bottom) - (icon.top + icon.bottom)) < 1;
			});
	})()`)
	p.b.eval(`(() => {
		const sidebar = document.querySelector(".pack-main");
		const inspector = document.querySelector(".apanel-f").contentDocument.querySelector(".task-inspector");
		window.sizesBefore = [sidebar.offsetWidth, inspector.offsetWidth];
		inspector.querySelector(".pane-resizer").dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }));
	})()`, nil)
	handleX := p.b.evalInt(`Math.floor(document.querySelector(".pack-main .pane-resizer").getBoundingClientRect().left + 3)`)
	p.b.call("Input.dispatchMouseEvent", map[string]any{"type": "mousePressed", "button": "left", "buttons": 1, "clickCount": 1, "x": handleX, "y": 380})
	p.b.call("Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "button": "left", "buttons": 1, "x": handleX + 24, "y": 380})
	p.b.call("Input.dispatchMouseEvent", map[string]any{"type": "mouseReleased", "button": "left", "clickCount": 1, "x": handleX + 24, "y": 380})
	p.wait("both panes resize", `document.querySelector(".pack-main").offsetWidth > window.sizesBefore[0] &&
		document.querySelector(".apanel-f").contentDocument.querySelector(".task-inspector").offsetWidth > window.sizesBefore[1]`)
	p.shot("desktop-work-resized-panes.png")
	p.shot("desktop-work-task-wide.png")
	p.b.eval(`document.querySelector(".apanel-f").contentDocument.querySelector(".task-inspector-agent[href$='/impl-codex']").click()`, nil)
	p.wait("agent chat inside the Work sidebar", `(() => {
		const frame = document.querySelector(".apanel-f"), doc = frame.contentDocument;
		return location.hash.startsWith("#/home/t/T/a/impl-codex?") && frame.contentWindow.location.hash === "#/t/T/a/impl-codex" &&
			doc.querySelector(".agmain .tx")?.innerText.includes("Money.SumExact") && document.querySelector(".pack-body").offsetWidth > 0 && doc.querySelector(".agent-inspector").offsetWidth > 0;
	})()`)
	p.shot("desktop-work-agent.png")
	p.b.eval(`document.querySelector(".apanel-f").contentDocument.querySelector(".agent-chat-header .back").click()`, nil)
	p.wait("the Daily list restored on the task timeline", `document.querySelector(".pack.daily .pack-body")?.offsetWidth > 0 &&
		document.querySelector(".apanel-f").contentDocument.querySelector(".task-inspector") !== null`)
	p.b.navigate(p.url + "/#/t/t1")
	p.wait("a regular thread shares the desktop Work shell", `(() => {
		const frame = document.querySelector(".apanel-f"), doc = frame?.contentDocument;
		return location.hash.startsWith("#/home/t/t1?") && document.querySelector(".pack.split .pack-body")?.offsetWidth > 0 &&
			!!doc?.querySelector(".embedded-thread-header") &&
			!!doc.querySelector(".pane > .basic-inspector:not([hidden])") && !doc.body.hasAttribute("data-task") &&
			doc.querySelector(".pane-bar").offsetHeight === 0 && !!document.querySelector("#work-thread-tools [aria-label=More]");
	})()`)
	p.wait("a fixed harness label and an editable model in an existing thread", `(() => {
		const doc = document.querySelector(".apanel-f").contentDocument;
		return doc.querySelector("#ftr .provider-fixed")?.textContent === "Claude Code" &&
			!doc.querySelector("#ftr select[aria-label='provider type']") &&
			!!doc.querySelector("#ftr select[aria-label='model']");
	})()`)
	p.wait("a full-height inspector and chat scrolling behind the composer", `(() => {
		const doc = document.querySelector(".apanel-f").contentDocument;
		const main = doc.querySelector("#main").getBoundingClientRect();
		const card = doc.querySelector(".basic-inspector").getBoundingClientRect();
		const composer = doc.querySelector("#ftr .composer-card").getBoundingClientRect();
		return Math.abs(card.top - main.top) < 1 && Math.abs(card.bottom - main.bottom) < 1 && main.bottom > composer.bottom &&
			!document.querySelector(".pack-main a[href*='/a/']");
	})()`)
	p.wait("the review queue inside thread details", `(() => {
		const doc = document.querySelector(".apanel-f").contentDocument;
		return doc.querySelector(".basic-inspector section[aria-label='Review'] .rv-empty")?.textContent.includes("No reviews yet") &&
			!doc.querySelector(".rvwrap") && !document.querySelector("#work-thread-tools .rvbtn");
	})()`)
	p.shot("desktop-work-thread.png")
	p.b.eval(`document.querySelector(".apanel-f").contentDocument.querySelector("#ftr .prompt").focus()`, nil)
	p.wait("reply text starts near the top when focused", `(() => {
		const doc = document.querySelector(".apanel-f").contentDocument;
		const card = doc.querySelector("#ftr .composer-card"), prompt = card.querySelector(".prompt");
		return card.matches(":focus-within") &&
			prompt.getBoundingClientRect().top - card.getBoundingClientRect().top < 16;
	})()`)
	p.shot("desktop-thread-composer-focused.png")

	p.wait("conversation controls keep their left inset when the composer collapses", `(() => {
		const doc = document.querySelector(".apanel-f").contentDocument;
		const card = doc.querySelector("#ftr .composer-card");
		const picks = card.querySelector(".picks");
		const inset = () => picks.getBoundingClientRect().left - card.getBoundingClientRect().left;
		const expanded = inset();
		card.querySelector(".prompt").blur();
		return !card.matches(":focus-within") && Math.abs(inset() - expanded) < 1;
	})()`)
	p.shot("desktop-thread-composer-collapsed.png")

	p.b.navigate(p.url + "/#/home/p/acme%2Fshop?view=daily")
	p.wait("project settings in the card beneath the single toolbar", `(() => {
		const doc = document.querySelector(".apanel-f")?.contentDocument;
		return doc?.querySelector(".tpanel-h .project-card-settings")?.offsetWidth > 0 && doc.querySelector(".pane-bar").offsetHeight === 0;
	})()`)
	p.shot("desktop-project-card.png")
	p.b.eval(`document.querySelector(".apanel-f").contentDocument.querySelector(".project-card-settings").click()`, nil)
	p.wait("project settings opens from the card", `document.querySelector(".apanel-f").contentWindow.location.hash === "#/p/acme%2Fshop/settings"`)
	p.noErrors()
	p.b.navigate(p.url + "/#/settings")
	p.wait("the Codex credential source in Settings", `document.querySelector(".native-settings")?.innerText.includes("Credential source: pack vault host")`)
	p.b.eval(`[...document.querySelectorAll(".psec")].find(p => p.textContent.includes("Credential source: pack vault host")).scrollIntoView({block: "center"})`, nil)
	p.shot("desktop-codex-credentials.png")
}

func TestWebPhoneMonitor(t *testing.T) {
	s, _ := taskDemo(t)
	app, _ := s.routes()
	p := openWebPage(t, s.userOnly(app), "/#/monitor", 390, 844, true)
	p.wait("the Monitor overview", `!!document.querySelector(".mon-dash[data-monitor-view=overview] .ui-stat") &&
		document.querySelector(".monitor-updated").textContent.startsWith("Updated")`)
	p.notWiderThan(390)
	p.shot("phone-monitor.png")
	p.b.eval(`document.querySelector(".monitor-nav button:nth-child(2)").click(), true`, new(bool))
	p.wait("the Hosts view", `!!document.querySelector(".mon-dash[data-monitor-view=hosts]")`)
	p.notWiderThan(390)
	p.noErrors()
}

// managerDemo is a project whose manager has started two workers, has a message queued and has
// shared a file: what its details panel shows.
func managerDemo(t *testing.T) *server {
	s, _, _ := testServer(t)
	s.name = "jarvis"
	s.projects = map[string]*project{"acme/shop": {ID: "acme/shop", Name: "acme/shop", Repo: "https://github.com/acme/shop.git"}}
	now := time.Now()
	mk := func(m threadMeta) *thread {
		m.Project, m.Token, m.PromptSent, m.Backend, m.Connected = "acme/shop", m.ID+"-tok", true, "rox", true
		if m.Updated.IsZero() {
			m.Updated = now.Add(-2 * time.Minute)
		}
		th := taskThread(t, s, m)
		th.mu.Lock()
		th.send = make(chan wireMsg, 100) // connected
		th.mu.Unlock()
		return th
	}
	mgr := mk(threadMeta{ID: "M", Kind: "manager", Title: "acme/shop", Branch: "main", Model: "opus", Effort: "high", Guest: "rux-mgr-acme",
		Runtime: "container", CPUs: 4, Memory: "8G", Status: "idle", Created: now.Add(-time.Hour), Accounts: map[string]string{"anthropic": "work"},
		Budget: &authapi.Budget{USD: 5}})
	mk(threadMeta{ID: "W1", Title: "Fix the checkout totals", Parent: "M", Worker: true, Model: "opus", Status: "running", Created: now.Add(-30 * time.Minute)})
	// W2 is a thread an older build's manager started with an agent name: still a thread, not an agent.
	mk(threadMeta{ID: "W2", Title: "Update the price fixtures", Parent: "M", Name: "fixtures", Model: "opus", Status: "idle", Created: now.Add(-20 * time.Minute)})
	appendAt(mgr, now.Add(-50*time.Minute), `{"type":"rux_user","text":"Fix the totals and update the fixtures."}`)
	appendAt(mgr, now.Add(-49*time.Minute), `{"type":"assistant","message":{"content":[{"type":"text","text":"I've started two threads: [the totals](rux:thread/W1) and [the fixtures](rux:thread/M/fixtures)."}]}}`)
	appendAt(mgr, now.Add(-48*time.Minute), `{"type":"result","subtype":"success","duration_ms":60000,"total_cost_usd":0.37,"usage":{"input_tokens":12000,"output_tokens":3000}}`)
	for _, ev := range []string{
		`{"type":"rux_asset","name":"plan.md","url":"/api/threads/M/assets/plan.md","mime":"text/markdown","size":2048,"caption":"the plan"}`,
		`{"type":"rux_queued","mid":"q1","text":"Also check JPY carts."}`,
	} {
		mgr.mu.Lock()
		se := storedEvent{ID: int64(len(mgr.events)) + 1, TS: now.UnixMilli(), Src: "rux", Ev: json.RawMessage(ev)}
		line, _ := json.Marshal(se)
		mgr.events = append(mgr.events, line)
		mgr.logf.Write(append(line, '\n'))
		mgr.mu.Unlock()
	}
	return s
}

// The project manager's chat has a thread's details panel: the same toggle at the end of the Work
// toolbar, the same collapse state and, on a phone, the same ⓘ sheet; it shows what the manager
// runs, where, what it spent, its workers, what's queued and shared, and its actions.
func TestWebManagerDetails(t *testing.T) {
	s := managerDemo(t)
	app, _ := s.routes()
	p := openWebPage(t, s.userOnly(app), "/#/home/p/acme%2Fshop?view=daily", 1440, 900, false)
	p.wait("the manager's details beside its chat", `(() => {
		const doc = document.querySelector(".apanel-f")?.contentDocument, card = doc?.querySelector(".pane > .basic-inspector:not([hidden])");
		if (!card || card.getAttribute("aria-label") !== "Manager details" || card.offsetWidth < 170) return false;
		const text = card.innerText;
		return ["acme/shop · manager", "opus · effort high", "claude-code", "work", "rux-mgr-acme", "container", "4 CPUs · 8G", "main",
			"1 message waiting", "plan.md", "restart manager", "No reviews yet"].every(s => text.includes(s)) &&
			[...card.querySelectorAll("section[aria-label='Threads it started'] a")].map(a => a.getAttribute("href")).join() === "#/t/W1,#/t/W2" &&
			card.querySelector("section[aria-label='Threads it started'] a").textContent.includes("Fix the checkout totals") &&
			!card.querySelector("section[aria-label=Agents], section[aria-label=Workers], section[aria-label=Sub-agents], a[href*='/a/'], a[href*='/s/']") &&
			!text.includes("with its") &&
			!!card.querySelector(".akv") && card.querySelector(".akv").innerText.includes("budget") &&
			card.getBoundingClientRect().left >= doc.querySelector("#main").getBoundingClientRect().right - 1;
	})()`)
	p.wait("the details toggle is the final Work toolbar action", `document.querySelector("#work-thread-tools").lastElementChild.matches(".work-details-toggle[aria-expanded=true][aria-label='Collapse manager details']")`)
	p.wait("the manager's links to its threads are thread cards", `(() => {
		const doc = document.querySelector(".apanel-f")?.contentDocument, cards = [...(doc?.querySelectorAll("#main .alink") || [])];
		return cards.length === 2 && cards.every(c => c.querySelector(".al-k")?.textContent === "thread" && c.getAttribute("aria-disabled") === "false") &&
			cards[1].innerText.includes("Update the price fixtures");
	})()`)
	p.noErrors()
	p.shot("desktop-manager-details.png")
	p.b.eval(`document.querySelector("#top .work-details-toggle").click()`, nil)
	p.wait("the manager's details collapse and the chat fills the column", `(() => {
		const doc = document.querySelector(".apanel-f").contentDocument;
		return document.querySelector(".work-details-toggle").getAttribute("aria-expanded") === "false" &&
			doc.querySelector(".basic-inspector.details-collapsed")?.offsetWidth === 0 &&
			Math.abs(doc.querySelector("#main").getBoundingClientRect().right - doc.documentElement.clientWidth) < 1;
	})()`)
	p.shot("desktop-manager-details-collapsed.png")
	p.b.navigate(p.url + "/#/t/W1")
	p.wait("a thread keeps the collapsed state", `document.querySelector(".apanel-f")?.contentDocument?.querySelector(".basic-inspector.details-collapsed") &&
		document.querySelector(".work-details-toggle").getAttribute("aria-label") === "Expand thread details"`)
	p.b.eval(`document.querySelector("#top .work-details-toggle").click()`, nil)

	p.b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 2, "mobile": true})
	p.b.navigate(p.url + "/#/p/acme%2Fshop")
	p.wait("the manager's ⓘ in the phone header", `document.querySelector("#hdr .thread-info[aria-label='Manager info']")?.offsetWidth > 0 &&
		!document.querySelector("#main .scard2")?.offsetWidth`)
	p.notWiderThan(390)
	p.shot("phone-manager.png")
	p.b.eval(`document.querySelector("#hdr .thread-info").click()`, nil)
	p.wait("the manager's details sheet", `(() => {
		const sheet = document.querySelector(".thread-sheet[open]");
		return sheet?.querySelector("h2")?.textContent === "Manager details" && sheet.querySelector(".scard2")?.offsetWidth > 0 &&
			sheet.querySelectorAll("section[aria-label='Threads it started'] a[href^='#/t/W']").length === 2 && sheet.getBoundingClientRect().bottom <= innerHeight + 1;
	})()`)
	p.shot("phone-manager-details.png")
	p.b.eval(`document.querySelector(".thread-sheet[open]").scrollTop = 99999`, nil)
	p.shot("phone-manager-details-end.png")
	p.noErrors()
}

// The results in headless Chrome, with fields nothing in rux knows: the roster cards show each
// scout's summary and first fields; the results show themselves, as a table with the agents across
// and the union of their fields down (in the order first reported), links and the shared file,
// cost and time; the decision card asks, and only its tap answers; the phone keeps the table in
// its own scroller.
func TestWebResultsGeneric(t *testing.T) {
	s, th := researchDemo(t)
	app, _ := s.routes()
	if addr := os.Getenv("RUX_RESEARCH_DEMO"); addr != "" { // a long-running demo, for screenshots
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("demo on http://%s/#/t/R", addr)
		go http.Serve(ln, app)
		time.Sleep(20 * time.Minute)
		return
	}
	p := openWebPage(t, s.userOnly(app), "/?panel&bar#/t/R", 1280, 900, false)
	p.wait("the results", `location.hash === "#/t/R" && document.querySelectorAll(".rtab thead th.rh").length === 3 && !document.querySelector(".res").hidden`)
	// The round's result cards, after its timeline; Details in a dialog; Compare fields for the table.
	p.wait("the result cards in the round", `[...document.querySelectorAll('.round[data-round="1"] .round-body > .res .rcard')].map(e => e.dataset.agent).join() === "scout-pg,scout-nats,scout-sqs" &&
		document.querySelector('.round[data-round="1"] .round-body').lastElementChild.matches(".res")`)
	// One question card, in its round: none left behind, hidden, in the view of what has no round.
	if n := p.b.evalInt(`document.querySelectorAll(".pnote2.decide").length`); n != 1 || p.b.evalInt(`document.querySelectorAll('.round-body .pnote2.decide').length`) != 1 {
		t.Errorf("%d decision cards, want one, in the round", n)
	}
	p.b.eval(`document.querySelector('.rcard[data-agent="scout-nats"] .result-open').click()`, nil)
	p.wait("the NATS result's details", `document.querySelector("dialog.result-detail[open]")?.innerText.includes("JetStream works")`)
	p.b.eval(`document.querySelector("dialog.result-detail[open] header button").click()`, nil)
	p.b.eval(`document.querySelector(".result-view-switch button").click()`, nil)
	p.wait("the comparison table", `!!document.querySelector(".rwrap:not([hidden])") && !!document.querySelector(".result-stack[hidden]")`)
	var cols, keys []string
	p.b.eval(`[...document.querySelectorAll(".rtab thead th.rh")].map(e => e.dataset.agent)`, &cols)
	p.b.eval(`[...document.querySelectorAll(".rtab tbody tr")].map(e => e.dataset.key)`, &keys)
	if strings.Join(cols, ",") != "scout-pg,scout-nats,scout-sqs" {
		t.Errorf("columns: %v", cols)
	}
	if strings.Join(keys, ",") != "summary,answer,confidence,sources,cost / month,transactional,open questions,region,links,files,cost,time" {
		t.Errorf("rows: %v", keys)
	}
	cell := func(key, agent string) string {
		return p.text(`.rtab tr[data-key="` + key + `"] td[data-agent="` + agent + `"]`)
	}
	for _, c := range [][3]string{{"answer", "scout-pg", "Postgres (SKIP LOCKED)"}, {"sources", "scout-nats", "5"}, {"transactional", "scout-pg", "yes"}, {"transactional", "scout-sqs", "no"},
		{"region", "scout-pg", "—"}, {"region", "scout-sqs", "eu-west-1 only"}, {"summary", "scout-sqs", "partial"}, {"links", "scout-pg", "PG docs: SKIP LOCKED"}, {"files", "scout-pg", "notes/pg-bench.md"}, {"cost", "scout-pg", "$0.94"}} {
		if got := cell(c[0], c[1]); !strings.Contains(got, c[2]) {
			t.Errorf("%s / %s: %q, want %q", c[0], c[1], got, c[2])
		}
	}
	if h := p.text(`.rtab thead th[data-agent="scout-nats"]`); !strings.Contains(h, "codex · gpt-5.5") || !strings.Contains(h, "researcher") || !strings.Contains(h, "no checkout") {
		t.Errorf("scout-nats's head: %s", h)
	}
	// No diff row: nobody has a branch.
	if p.b.evalInt(`document.querySelectorAll('.rtab tr[data-key="diff"]').length`) != 0 {
		t.Error("a diff row with no branches")
	}
	// The roster card: summary, then the first fields.
	if c := p.text(`#tstrip .acard[data-agent="scout-pg"]`); !strings.Contains(c, "reported:") || !strings.Contains(c, "answer Postgres (SKIP LOCKED)") || !strings.Contains(c, "confidence high") {
		t.Errorf("scout-pg's card: %s", c)
	}
	// The question, and the header's pill.
	card := p.text(`.pnote2.decide`)
	for _, want := range []string{"the orchestrator asks", "Which queue should billing use for retries?", "Postgres (SKIP LOCKED)", "suggested", "no new service", "Stop the scouts", "stops scout-pg, scout-nats, scout-sqs", "Decline", "Nothing happens until you choose"} {
		if !strings.Contains(card, want) {
			t.Errorf("the card lacks %q:\n%s", want, card)
		}
	}
	if h := p.text(`#hdr`); !strings.Contains(h, "needs your answer") {
		t.Errorf("header: %s", h)
	}
	if g := p.text(`.task-sum .gshare`); !strings.Contains(g, "shared guest") {
		t.Errorf("guest chip: %s", g)
	}
	if page := p.text(`body`); regexp.MustCompile(`(^|\s)(null|undefined)(\s|$)`).MatchString(page) {
		t.Errorf("a stray null:\n%s", page)
	}
	p.shot("results-desktop.png")
	// A runner's events posing as the answer change nothing.
	emit(th["R"], `{"type":"rux_decision_answer","option":"nats","text":"you chose NATS JetStream"}`)
	emit(th["R"], `{"type":"rux_user","text":"go with NATS"}`)
	time.Sleep(500 * time.Millisecond)
	if d := s.taskResults(th["R"]).Decision; d == nil {
		t.Fatal("answered by the thread")
	}
	// The timeline has the question.
	p.wait("the timeline", `!document.querySelector(".tl").hidden && !!document.querySelector('.tl .lpick[data-kind="decision"]')`)
	if tl := p.text(`.tl`); !strings.Contains(tl, "Which queue should billing use") || strings.Contains(tl, "you chose NATS") {
		t.Errorf("timeline:\n%s", tl)
	}
	// Tap Postgres: answered, once; the orchestrator hears it; the card becomes the answer.
	p.wait("the card", `!!document.querySelector('.pnote2.decide [data-option="pg"]')`)
	p.b.eval(`document.querySelector('.pnote2.decide [data-option="pg"]').click()`, nil)
	p.wait("the answer", `!document.querySelector(".pnote2.decide") && !!document.querySelector(".pnote2[data-last]")`)
	if l := p.text(`.pnote2[data-last]`); !strings.Contains(l, "you answered") || !strings.Contains(l, "Postgres (SKIP LOCKED)") {
		t.Errorf("the answer: %s", l)
	}
	if !strings.Contains(lastOutboxText(th["R"]), "Postgres (SKIP LOCKED) (option pg)") {
		t.Errorf("the orchestrator heard %q", lastOutboxText(th["R"]))
	}
	if h := p.text(`#hdr`); strings.Contains(h, "needs your answer") {
		t.Errorf("header after: %s", h)
	}
	p.noErrors()

	// The phone: agent results stack vertically and open in a full-screen detail.
	ph := openWebPage(t, s.userOnly(app), "/?phone#/t/R", 390, 844, true)
	if _, err := s.requestDecision(context.Background(), th["R"], decisionReq{Question: "Open a follow-up task for the vacuum question?", Options: []authapi.DecisionOption{{ID: "yes", Label: "Yes"}, {ID: "no", Label: "No"}}}); err != nil {
		t.Fatal(err)
	}
	ph.wait("the phone's stacked results", `(() => {
		const cards = [...document.querySelectorAll(".result-stack article")];
		return cards.length === 3 && !document.querySelector(".rtab") && !!document.querySelector(".pnote2.decide") &&
			cards.every((card, i) => !i || card.getBoundingClientRect().top >= cards[i-1].getBoundingClientRect().bottom);
	})()`)
	ph.notWiderThan(390)
	ph.b.eval(`document.querySelector(".result-stack").scrollIntoView({block:"start"})`, nil)
	ph.shot("results-mobile.png")
	ph.wait("the phone's round filter", `document.querySelectorAll(".round .rfilter .agent-avatar").length === 3`)
	ph.b.eval(`document.querySelector("#main").scrollTop = 0`, nil)
	ph.shot("task-mobile.png")
	ph.b.eval(`document.querySelector(".task-phone-menu summary").click()`, nil)
	ph.wait("the phone's task actions", `document.querySelector(".task-phone-menu[open]")?.innerText.includes("Set limit")`)
	ph.shot("task-mobile-actions.png")
	ph.b.eval(`document.querySelector(".task-phone-menu summary").click()`, nil)
	ph.b.eval(`document.querySelector(".result-open").click()`, nil)
	ph.wait("the result detail", `document.querySelector("dialog.result-detail[open]")?.innerText.includes("Postgres fits")`)
	ph.notWiderThan(390)
	ph.shot("result-mobile-detail.png")
	ph.b.eval(`document.querySelector("dialog.result-detail header button").click()`, nil)
	ph.wait("back to results", `!document.querySelector("dialog.result-detail[open]")`)
	ph.noErrors()
}

// The decision card's open_pr in headless Chrome: the option says what it does (the branch rux
// made, the commit, never merged); nothing happens until the tap; then the task's PR. A second
// question declined leaves it alone. The project's agent_workspace_default saves from settings.
func TestWebDecisionOpenPR(t *testing.T) {
	gh := newFakeGitHubREST(t)
	s, th := taskDemo(t)
	s.gh = &github{token: "tok", tokenAt: time.Now()}
	s.mu.Lock()
	s.projects["acme/shop"].Repo = "https://github.com/o/r.git" // the fake GitHub's repo
	s.mu.Unlock()
	for _, id := range []string{"A", "B"} {
		th[id].mu.Lock()
		th[id].meta.Status, th[id].meta.Placement, th[id].meta.Workspace, th[id].meta.AgentBranch = "idle", "own", authapi.WorkspaceOwnGuest, agentWorkBranch("T", th[id].meta.Name)
		th[id].mu.Unlock()
	}
	for id, f := range map[string]authapi.Fields{"A": {{Key: "tests", Value: "41 passed"}, {Key: "acceptance", Value: "yes"}}, "B": {{Key: "tests", Value: "38 passed, 2 failed"}, {Key: "acceptance", Value: "partly"}}} {
		if err := s.reportResult(th[id], authapi.AgentResult{Summary: th[id].meta.Title + " is done.", Fields: f}); err != nil {
			t.Fatal(err)
		}
		s.noteWork(context.Background(), th[id])
	}
	ask := func(q string) {
		t.Helper()
		if _, err := s.requestDecision(context.Background(), th["T"], decisionReq{Question: q, Default: "claude", Options: []authapi.DecisionOption{
			{ID: "claude", Label: "impl-claude's", Action: &authapi.DecisionAction{Type: authapi.ActionOpenPR, Agent: "impl-claude"}},
			{ID: "codex", Label: "impl-codex's", Action: &authapi.DecisionAction{Type: authapi.ActionOpenPR, Agent: "impl-codex"}},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	ask("Which becomes the PR?")
	app, _ := s.routes()
	p := openWebPage(t, s.userOnly(app), "/?panel&bar#/t/T", 1280, 900, false)
	p.wait("the card", `!!document.querySelector('.pnote2.decide [data-option="claude"]')`)
	if c := p.text(`.pnote2.decide`); !strings.Contains(c, "opens a PR into the default branch from rux/T/impl-claude (impl-claude's commit aaaaaaa); never merged") {
		t.Errorf("the card: %s", c)
	}
	if d := p.text(`.rtab tr[data-key="diff"] td[data-agent="impl-claude"]`); !strings.Contains(d, "+60") || !strings.Contains(d, "view ↗") {
		t.Errorf("impl-claude's diff: %q", d)
	}
	if p.text(`.pnote2.kept`) != "" || th["T"].view().PR != nil || len(gh.bodies) != 0 {
		t.Fatal("a PR before the tap")
	}
	p.shot("decision-desktop.png")
	p.b.eval(`document.querySelector('.pnote2.decide [data-option="claude"]').click()`, nil)
	p.wait("the PR", `!!document.querySelector('.pnote2.kept[data-pr="impl-claude"]') && !document.querySelector(".pnote2.decide")`)
	if k := p.text(`.pnote2.kept`); !strings.Contains(k, "PR #12") || !strings.Contains(k, "not merged") || !strings.Contains(k, "commit aaaaaaa") {
		t.Errorf("the PR note: %s", k)
	}
	if h := p.text(`#hdr`); !strings.Contains(h, "impl-claude · PR #12") {
		t.Errorf("header: %s", h)
	}
	if pr := th["T"].view().PR; pr == nil || pr.PR != 12 || pr.Commit != sha('a') {
		t.Errorf("PR: %+v", pr)
	}
	// Declined: nothing changes.
	ask("Switch to impl-codex's?")
	p.b.navigate(p.url + "/?panel&bar#/t/T")
	p.wait("the second card", `!!document.querySelector(".pnote2.decide [data-decline]")`)
	p.b.eval(`document.querySelector(".pnote2.decide [data-decline]").click()`, nil)
	p.wait("declined", `!document.querySelector(".pnote2.decide") && document.querySelector(".pnote2[data-last]")?.innerText.includes("you declined")`)
	if pr := th["T"].view().PR; pr == nil || pr.Agent != "impl-claude" || len(gh.bodies) != 1 {
		t.Errorf("after declining: %+v", pr)
	}
	if d := gh.destructive(); len(d) > 0 {
		t.Errorf("merged or deleted: %v", d)
	}
	p.noErrors()

	// The project's default workspace, from its settings page.
	p.b.navigate(p.url + "/#/p/acme%2Fshop/settings")
	p.wait("the settings", `!!document.querySelector("#set-workspace") && !document.querySelector("#set-autopick")`)
	time.Sleep(300 * time.Millisecond)
	p.b.eval(`(() => { const s = document.querySelector("#set-workspace"); s.value = "own-guest"; document.querySelector("form.new").requestSubmit(); })()`, nil)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && s.projectWorkspaceDefault("acme/shop") != "own-guest"; time.Sleep(100 * time.Millisecond) {
	}
	if d := s.projectWorkspaceDefault("acme/shop"); d != "own-guest" {
		t.Errorf("agent_workspace_default after saving: %s", d)
	}
	p.noErrors()
}
