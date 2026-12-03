package rux

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// spendDemo is taskDemo with the model proxy's metering: Claude Code on a subscription (72% of a
// $2.50 budget), Codex on a ChatGPT sign-in (with its 5h quota, past 80% of a token budget),
// the orchestrator on an API key, and a $10 task limit.
func spendDemo(t *testing.T) (*server, map[string]*thread) {
	s, th := taskDemo(t)
	s.proxy = newModelProxy(s)
	s.proxy.config = func() harnessConfig { return harnessConfig{} }
	rec := func(id, provider, account, plan, model string, tok authapi.Tokens) {
		s.recordUsage(th[id], provider, account, plan, model, tok)
	}
	th["A"].mu.Lock()
	th["A"].meta.Budget = &authapi.Budget{USD: 2.5}
	th["A"].mu.Unlock()
	th["B"].mu.Lock()
	th["B"].meta.Budget = &authapi.Budget{Tokens: 150000, Minutes: 30}
	th["B"].mu.Unlock()
	th["T"].mu.Lock()
	th["T"].meta.TaskBudget = &authapi.Budget{USD: 10}
	th["T"].mu.Unlock()
	rec("T", "anthropic", "", authapi.PlanAPI, "claude-opus-5-5", authapi.Tokens{Input: 6000, Output: 9000, CacheRead: 300000, CacheWrite: 20000})
	// $1.80 on Opus: 72% of $2.50.
	rec("A", "anthropic", "work", authapi.PlanSubscription, "claude-opus-5-5", authapi.Tokens{Input: 4000, Output: 20000, CacheRead: 1200000, CacheWrite: 107200})
	rec("A", "anthropic", "work", authapi.PlanSubscription, "claude-haiku-4-5", authapi.Tokens{Input: 3000, Output: 600})
	rec("B", "openai", "client-x", authapi.PlanChatGPT, "gpt-5.1-codex", authapi.Tokens{Input: 21000, CacheRead: 104000, Output: 6000, Reasoning: 3500})
	s.proxy.noteQuota("anthropic", "work", []authapi.Quota{{Name: "5h", UsedPct: 42, Reset: time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)}, {Name: "7d", UsedPct: 11}})
	s.proxy.noteQuota("openai", "client-x", []authapi.Quota{{Name: "5h", UsedPct: 17}, {Name: "7d", UsedPct: 3}})
	return s, th
}

// The roster with budgets in headless Chrome: each card's estimate and bar, the task header's total
// against its limit, the agent panel's breakdown and quota, raising a budget from the API, and the
// phone. RUX_TEST_SCREENSHOTS=DIR saves screenshots.
func TestWebTaskBudgets(t *testing.T) {
	s, th := spendDemo(t)
	app, _ := s.routes()
	srv := httptest.NewServer(s.userOnly(app)) // with the web app's request checks, as rux serve has
	t.Cleanup(srv.Close)
	b := startChrome(t)
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": false})
	b.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `window.__errs = []; addEventListener("error", e => __errs.push(e.message)); addEventListener("unhandledrejection", e => __errs.push(String(e.reason)));`})
	shots := os.Getenv("RUX_TEST_SCREENSHOTS")
	shot := func(name string) {
		if shots == "" {
			return
		}
		time.Sleep(300 * time.Millisecond)
		var r struct{ Data string }
		json.Unmarshal(b.call("Page.captureScreenshot", map[string]any{"format": "png"}), &r)
		png, _ := base64.StdEncoding.DecodeString(r.Data)
		os.WriteFile(filepath.Join(shots, name+".png"), png, 0o644)
	}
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
		b.eval(`location.hash + " errors: " + JSON.stringify(window.__errs) + " strip: " + (document.querySelector("#tstrip")?.innerText || "").slice(0, 800)`, &page)
		t.Fatalf("timed out waiting for %s; page: %s", what, page)
	}
	text := func(expr string) string {
		var v string
		b.eval(expr, &v)
		return v
	}

	b.navigate(srv.URL + "/?panel&bar#/t/T")
	waitJS("the roster", `document.querySelectorAll("#tstrip .acard").length === 4`)
	claude := text(`document.querySelector('#tstrip .acard[data-agent="impl-claude"]').innerText`)
	for _, want := range []string{"$1.80", "est. · plan", "of $2.5"} {
		if !strings.Contains(claude, want) {
			t.Errorf("impl-claude's card lacks %q: %s", want, claude)
		}
	}
	if pct := b.evalInt(`Number(document.querySelector('#tstrip .acard[data-agent="impl-claude"] .bbar').getAttribute("aria-valuenow"))`); pct != 72 {
		t.Errorf("impl-claude's bar at %d%%", pct)
	}
	if cls := text(`document.querySelector('#tstrip .acard[data-agent="impl-codex"] .bbar').className`); cls != "bbar warn" {
		t.Errorf("impl-codex's bar (87%% of its tokens): %q", cls)
	}
	codex := text(`document.querySelector('#tstrip .acard[data-agent="impl-codex"]').innerText`)
	if !strings.Contains(codex, "131k tok") || !strings.Contains(codex, "of 150k tok") || strings.Contains(codex, "—") {
		t.Errorf("impl-codex's card: %s", codex)
	}
	if orch := text(`document.querySelector('#tstrip .acard[data-agent="orchestrator"]').innerText`); !strings.Contains(orch, "est.") || strings.Contains(orch, "plan") {
		t.Errorf("the orchestrator's card (API key): %s", orch)
	}
	waitJS("the task header", `document.querySelector("#tstrip .task-sum").innerText.includes("limit")`)
	head := text(`document.querySelector("#tstrip .task-sum").innerText`)
	if h := strings.Join(strings.Fields(head), " "); !strings.Contains(h, "est.") || !strings.Contains(h, "limit $10 / task") {
		t.Errorf("task header: %q", head)
	}
	r := s.rosterOf(th["T"])
	if r.Spend == nil || r.Spend.Pct <= 0 || r.Spend.Pct >= 80 {
		t.Fatalf("task spend %+v", r.Spend)
	}
	shot("roster-budgets")

	// The agent's panel: the breakdown, the plan, the quota, the budget.
	b.eval(`document.querySelector('#tstrip .acard[data-agent="impl-claude"]').click()`, nil)
	waitJS("the agent's panel", `location.hash === "#/t/T/a/impl-claude" && !!document.querySelector(".agside .akv .bbar")`)
	side := text(`document.querySelector(".agside").innerText`)
	for _, want := range []string{"$1.80 est.", "Claude subscription · covered by plan", "cache read", "1.2M", "opus-5-5", "haiku-4-5", "quota · anthropic@work", "42% used", "$2.5 · 72% used", "change budget"} {
		if !strings.Contains(strings.ToLower(side), strings.ToLower(want)) { // headings are upper-cased by CSS
			t.Errorf("side panel lacks %q:\n%s", want, side)
		}
	}
	shot("agent-panel")

	// Over budget: the card turns red; raised (as the app's prompt does), it's back under.
	s.recordUsage(th["A"], "anthropic", "work", authapi.PlanSubscription, "claude-opus-5-5", authapi.Tokens{Output: 40000})
	waitJS("the red bar", `document.querySelector('#tstrip .achip, #tstrip .acard') && !!document.querySelector(".agside .bbar.over")`)
	waitJS("the notice in its transcript", `document.querySelector(".tx").innerText.includes("budget · impl-claude reached its budget")`)
	if msg := s.budgetRefusal(th["A"]); !strings.Contains(msg, "budget reached") {
		t.Errorf("refusal: %q", msg)
	}
	b.eval(`api("POST", "/api/threads/A/budget", { usd: 5 })`, nil)
	waitJS("the raised budget", `document.querySelector(".agside").innerText.includes("$5 ·") && !document.querySelector(".agside .bbar.over")`)
	if msg := s.budgetRefusal(th["A"]); msg != "" {
		t.Errorf("still refused after raising: %q", msg)
	}

	// The phone: one line per agent, with the budget's share.
	// The task's timeline has the agent's budget news.
	b.navigate(srv.URL + "/?panel&bar#/t/T")
	waitJS("the budget in the timeline", `document.querySelector(".tl") && document.querySelector(".tl").innerText.includes("reached its budget")`)

	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 2, "mobile": true})
	b.navigate(srv.URL + "/?phone#/t/T")
	waitJS("the mobile thread inspector", `!!document.querySelector('[aria-label="Toggle thread inspector"]')`)
	b.eval(`document.querySelector('[aria-label="Toggle thread inspector"]').click()`, nil)
	waitJS("the phone roster", `document.querySelectorAll("#main .mroster:not([hidden]) .mrow").length === 4`)
	if row := text(`document.querySelector('#main .mrow[data-agent="impl-codex"]').innerText`); !strings.Contains(row, "87%") {
		t.Errorf("phone row: %s", row)
	}
	if w := b.evalInt(`document.documentElement.scrollWidth`); w > 390 {
		t.Errorf("the phone page is %dpx wide", w)
	}
	shot("roster-budgets-phone")
	var errs []string
	b.eval(`window.__errs`, &errs)
	if len(errs) > 0 {
		t.Errorf("page errors: %v", errs)
	}
}
