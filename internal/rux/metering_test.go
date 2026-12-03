package rux

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/spend"
)

// meterUpstream answers like the providers, from the spend package's golden fixtures: Anthropic
// Messages streamed (with the subscription's quota headers on an OAuth token, an API key's
// otherwise), OpenAI Chat Completions streamed (Gemini's compatible API), OpenAI Responses
// streamed (also what the ChatGPT backend answers Codex), and JSON when the body doesn't stream.
func meterUpstream(t *testing.T) *httptest.Server {
	t.Helper()
	fixture := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("spend", "testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		stream := bytes.Contains(body, []byte(`"stream":true`))
		ct, name := "application/json", ""
		switch {
		case strings.HasSuffix(r.URL.Path, "/messages"):
			name = "anthropic.json"
			if stream {
				name = "anthropic_stream.sse"
			}
			if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer sk-ant-oat") {
				w.Header().Set("anthropic-ratelimit-unified-5h-utilization", "0.42")
				w.Header().Set("anthropic-ratelimit-unified-5h-reset", "1795950000")
			} else {
				w.Header().Set("anthropic-ratelimit-tokens-limit", "1000000")
				w.Header().Set("anthropic-ratelimit-tokens-remaining", "900000")
			}
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			name = "chat.json"
			if stream {
				name = "chat_stream.sse"
			}
		case strings.HasSuffix(r.URL.Path, "/responses"):
			name = "responses.json"
			if stream {
				name = "responses_stream.sse"
			}
			w.Header().Set("x-codex-primary-used-percent", "12")
			w.Header().Set("x-codex-primary-window-minutes", "300")
		default:
			http.NotFound(w, r)
			return
		}
		if stream {
			ct = "text/event-stream"
		}
		w.Header().Set("Content-Type", ct)
		w.Write(fixture(name))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// meterServer is a task fixture whose model proxy sends anthropic, openai and gemini to up, and
// the ChatGPT backend there too.
func meterServer(t *testing.T, up string, v *fakeVault, cfg harnessConfig) (*server, *thread, *httptest.Server) {
	t.Helper()
	s, task := taskFixture(t)
	s.vaults = map[string]VaultSource{"local": v}
	s.proxy = newModelProxy(s)
	if cfg.Providers == nil {
		cfg.Providers = map[string]providerConf{}
	}
	cfg.Providers["gemini"] = providerConf{Kind: "openai", BaseURL: up + "/v1beta/openai", Key: "GEMINI_API_KEY"}
	s.proxy.config = func() harnessConfig { return cfg }
	for _, p := range []string{"anthropic", "openai"} {
		s.proxy.upstreams[p], _ = url.Parse(up)
	}
	s.proxy.chatgpt, _ = url.Parse(up + "/backend-api/codex")
	mux := http.NewServeMux()
	mux.HandleFunc("/proxy/{provider}/{path...}", s.handleProxy)
	mux.HandleFunc("GET /api/threads/{id}/usage", s.handleUsage)
	mux.HandleFunc("POST /api/threads/{id}/budget", s.handleBudget)
	mux.HandleFunc("GET /api/threads/{id}/agents", s.handleAgents)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return s, task, srv
}

// proxyCall makes one model request through the proxy as a thread's engine would; it returns the
// status and body.
func proxyCall(t *testing.T, srv *httptest.Server, token, path, body string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest("POST", srv.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept-Encoding", "gzip, br")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func usageOf(th *thread) threadUsage {
	th.mu.Lock()
	defer th.mu.Unlock()
	u := th.usage
	return u
}

func near(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }

func TestProxyMetersEachShapeAndAttributes(t *testing.T) {
	up := meterUpstream(t)
	v := &fakeVault{cred: Credential{Kind: "api_key", Value: "sk-real"}, secrets: map[string]string{"GEMINI_API_KEY": "g-key"},
		named: map[string]Credential{
			"anthropic@work": {Kind: "oauth", Value: "sk-ant-oat-sub"},
			"openai@me":      {Kind: "chatgpt", Value: "chatgpt-access", Account: "acct-1"},
		}}
	s, task, srv := meterServer(t, up.URL, v, harnessConfig{})
	claude := addAgent(t, s, task, "A", "impl-claude", "implementer")
	codex := addAgent(t, s, task, "B", "impl-codex", "implementer")
	gem := addAgent(t, s, task, "C", "impl-gemini", "implementer")
	claude.mu.Lock()
	claude.meta.Accounts = map[string]string{"anthropic": "work"}
	claude.mu.Unlock()
	codex.mu.Lock()
	codex.meta.Model, codex.meta.Accounts = "codex/gpt-5.1-codex", map[string]string{"openai": "me"}
	codex.mu.Unlock()
	gem.mu.Lock()
	gem.meta.Engine, gem.meta.Model = "harness", "gemini/gemini-2.5-flash"
	gem.mu.Unlock()

	// Claude Code on a subscription: streamed, then not.
	if code, body, _ := proxyCall(t, srv, "A-tok", "/proxy/anthropic/v1/messages", `{"model":"claude-opus-5-5","stream":true}`); code != 200 || !strings.Contains(body, "message_stop") {
		t.Fatalf("anthropic stream: %d %s", code, body)
	}
	proxyCall(t, srv, "A-tok", "/proxy/anthropic/v1/messages", `{"model":"claude-haiku-4-5"}`)
	// Codex signed in with ChatGPT: the Responses stream from the ChatGPT backend.
	if code, body, _ := proxyCall(t, srv, "B-tok", "/proxy/openai/v1/responses", `{"model":"gpt-5.1-codex","stream":true}`); code != 200 {
		t.Fatalf("codex: %d %s", code, body)
	}
	// The harness on Gemini's OpenAI-compatible API, streamed; the orchestrator on an API key.
	proxyCall(t, srv, "C-tok", "/proxy/gemini/v1/chat/completions", `{"model":"gemini-2.5-flash","stream":true}`)
	proxyCall(t, srv, "T-tok", "/proxy/openai/v1/chat/completions", `{"model":"gpt-4.1"}`)

	// The meter records when the body ends, which happens before the client sees EOF; give it a moment.
	waitFor(t, "metering", func() bool { return usageOf(task).Requests == 1 && usageOf(gem).Requests == 1 })

	a := usageOf(claude)
	if a.Requests != 2 || a.Plan != authapi.PlanSubscription || a.Tokens != (authapi.Tokens{Input: 112, Output: 370, CacheRead: 30000, CacheWrite: 2048}) {
		t.Fatalf("claude: %+v", a)
	}
	opus, haiku := a.Models["anthropic/claude-opus-5-5-20261101"], a.Models["anthropic/claude-haiku-4-5-20251001"]
	if opus == nil || haiku == nil || !opus.Priced {
		t.Fatalf("claude's models: %+v", a.Models)
	}
	// Opus 5.5 at $5/$25, cache read $0.50, write $6.25; Haiku 4.5 at $1/$5.
	wantOpus := (12*5 + 350*25 + 30000*0.5 + 2048*6.25) / 1e6
	wantHaiku := (100*1 + 20*5) / 1e6
	if !near(opus.USD, wantOpus) || !near(a.USD, wantOpus+wantHaiku) || !near(a.Covered, a.USD) {
		t.Fatalf("claude's cost: %v (opus %v), want %v", a.USD, opus.USD, wantOpus+wantHaiku)
	}
	b := usageOf(codex)
	if b.Plan != authapi.PlanChatGPT || b.Tokens != (authapi.Tokens{Input: 1000, CacheRead: 8000, Output: 700, Reasoning: 512}) || b.Models["openai/gpt-5.1-codex"] == nil {
		t.Fatalf("codex: %+v", b)
	}
	if want := (1000*1.25 + 8000*0.125 + 700*10) / 1e6; !near(b.USD, want) {
		t.Fatalf("codex cost %v, want %v", b.USD, want)
	}
	c := usageOf(gem)
	if c.Plan != authapi.PlanAPI || c.Tokens.CacheRead != 1000 || c.Models["gemini/gemini-2.5-flash"] == nil {
		t.Fatalf("gemini: %+v", c)
	}
	if o := usageOf(task); o.Plan != authapi.PlanAPI || o.Tokens.Input != 500 {
		t.Fatalf("orchestrator: %+v", o)
	}

	// The roster: every engine's cost now comes from the proxy, with account and quota.
	r := s.rosterOf(task)
	byName := map[string]authapi.AgentSummary{}
	for _, ag := range r.Agents {
		byName[ag.Name] = ag
	}
	ca := byName["impl-claude"]
	if ca.Usage == nil || ca.Account != "work" || !near(ca.Cost, round4(a.USD)) || ca.Tokens != a.Tokens.Total() {
		t.Fatalf("claude's roster entry: %+v", ca)
	}
	if q := ca.Usage.Quota; len(q) != 1 || q[0].Name != "5h" || q[0].UsedPct != 42 {
		t.Fatalf("claude's quota: %+v", q)
	}
	if cx := byName["impl-codex"]; cx.Usage == nil || cx.Cost == 0 || len(cx.Usage.Quota) != 1 || cx.Usage.Quota[0].Name != "5h" {
		t.Fatalf("codex's roster entry: %+v", cx)
	}
	total := round4(a.USD) + round4(b.USD) + round4(c.USD) + r.Orchestrator.Cost
	if r.Spend == nil || !near(round4(r.Spend.USD), round4(total)) || r.Spend.Limit != nil || !near(r.Spend.Covered, round4(round4(a.USD)+round4(b.USD))) {
		t.Fatalf("task spend %+v, want $%v", r.Spend, total)
	}
	// The API.
	var got threadUsageResp
	if code := getJSON(t, srv.URL+"/api/threads/A/usage", &got); code != 200 {
		t.Fatalf("usage API: %d", code)
	}
	if got.Usage == nil || got.Usage.Requests != 2 || got.TaskID != "T" || got.Task == nil || len(got.Usage.Models) != 2 || got.Usage.PriceTable != spend.TableVersion {
		t.Fatalf("usage API: %+v", got)
	}
}

func TestProxyBudgetWarnsRefusesAndRaises(t *testing.T) {
	up := meterUpstream(t)
	v := &fakeVault{cred: Credential{Kind: "api_key", Value: "sk-real"}}
	s, task, srv := meterServer(t, up.URL, v, harnessConfig{})
	ag := addAgent(t, s, task, "A", "impl", "implementer")
	// One non-streamed Haiku answer costs $0.0002: a budget of $0.0005 warns on the 2nd, is reached on the 3rd.
	ag.mu.Lock()
	ag.meta.Budget = &authapi.Budget{USD: 0.0005, Minutes: 30}
	ag.mu.Unlock()
	msg := func() (int, string, http.Header) {
		return proxyCall(t, srv, "A-tok", "/proxy/anthropic/v1/messages", `{"model":"claude-haiku-4-5"}`)
	}
	for i := 0; i < 2; i++ {
		if code, _, _ := msg(); code != 200 {
			t.Fatalf("call %d: %d", i, code)
		}
	}
	waitFor(t, "metering", func() bool { return usageOf(ag).Notified == budgetWarn })
	if !hasEvent(ag, `"rux_budget"`, `"level":80`) {
		t.Fatal("no 80% event")
	}
	ag.mu.Lock()
	notes := strings.Join(ag.directNotes, "\n")
	ag.mu.Unlock()
	if !strings.Contains(notes, "80% of its budget") {
		t.Fatalf("the orchestrator's note: %q", notes)
	}
	msg()
	waitFor(t, "metering", func() bool { return usageOf(ag).Notified == 100 })
	// The orchestrator is woken with the news.
	if !outboxHas(task, "reached its budget") {
		t.Fatal("the orchestrator wasn't told")
	}
	// Now the proxy refuses, in the provider's error shape, with a message the engine shows.
	code, body, hdr := msg()
	if code != http.StatusPaymentRequired || hdr.Get("x-should-retry") != "false" || !strings.Contains(body, "budget reached: $0.0006 of $0.0005 for agent impl") ||
		!strings.Contains(body, `"type":"error"`) {
		t.Fatalf("refusal: %d %s %v", code, body, hdr)
	}
	if usageOf(ag).Requests != 3 {
		t.Fatal("the refused call reached the upstream")
	}
	// OpenAI clients get theirs in OpenAI's shape.
	if code, body, _ := proxyCall(t, srv, "A-tok", "/proxy/openai/v1/chat/completions", `{}`); code != 402 || !strings.Contains(body, `"code":"budget_exceeded"`) {
		t.Fatalf("openai refusal: %d %s", code, body)
	}
	// The user raises it: calls go through again, and the orchestrator hears.
	var out map[string]any
	postJSON(t, srv.URL+"/api/threads/A/budget", `{"usd":0.01}`, &out)
	if code, _, _ := msg(); code != 200 {
		t.Fatalf("after raising: %d", code)
	}
	ag.mu.Lock()
	b := *ag.meta.Budget
	ag.mu.Unlock()
	if b.USD != 0.01 || b.Minutes != 30 {
		t.Fatalf("raised budget %+v", b)
	}
	if !outboxHas(task, "raised impl's budget") || !hasEvent(ag, `"raised":true`) {
		t.Fatal("the raise wasn't announced")
	}
	// The roster's view of it.
	r := s.rosterOf(task)
	if u := r.Agents[0].Usage; u == nil || u.Blocked || u.BudgetPct <= 0 || u.BudgetPct >= 100 {
		t.Fatalf("roster usage after raising: %+v", u)
	}
}

func TestTaskLimitAndProjectDefault(t *testing.T) {
	up := meterUpstream(t)
	v := &fakeVault{cred: Credential{Kind: "api_key", Value: "sk-real"}}
	s, task, srv := meterServer(t, up.URL, v, harnessConfig{})
	a := addAgent(t, s, task, "A", "one", "implementer")
	addAgent(t, s, task, "B", "two", "reviewer")
	// The project's default limit: 1,000 tokens for the task. One Haiku answer is 120 tokens.
	s.mu.Lock()
	s.projects = map[string]*project{"p": {ID: "p", TaskBudget: &authapi.Budget{Tokens: 1000}}}
	s.mu.Unlock()
	if lim, from := s.taskLimit(task); lim == nil || from != "project" {
		t.Fatalf("project default: %v %q", lim, from)
	}
	if lim, _ := s.taskLimit(a); lim != nil {
		t.Fatal("an agent of a task got the project's task limit")
	}
	for i := 0; i < 7; i++ { // 840 tokens: past 80%
		proxyCall(t, srv, []string{"A-tok", "B-tok", "T-tok"}[i%3], "/proxy/anthropic/v1/messages", `{}`)
	}
	waitFor(t, "metering", func() bool { return usageOf(task).TaskNotified == budgetWarn })
	proxyCall(t, srv, "B-tok", "/proxy/anthropic/v1/messages", `{}`)
	proxyCall(t, srv, "B-tok", "/proxy/anthropic/v1/messages", `{}`) // 1,080
	waitFor(t, "metering", func() bool { return usageOf(task).TaskNotified == 100 })
	for _, tok := range []string{"A-tok", "B-tok", "T-tok"} {
		if code, body, _ := proxyCall(t, srv, tok, "/proxy/anthropic/v1/messages", `{}`); code != 402 || !strings.Contains(body, "the task's 1k tokens limit") {
			t.Fatalf("%s at the task limit: %d %s", tok, code, body)
		}
	}
	if r := s.rosterOf(task); r.Spend == nil || !r.Spend.Blocked || r.Spend.LimitFrom != "project" || r.Spend.Tokens != 1080 {
		t.Fatalf("task spend %+v", r.Spend)
	}
	// A limit set on the task wins over the project's.
	var out map[string]any
	postJSON(t, srv.URL+"/api/threads/T/budget", `{"task":true,"tokens":5000}`, &out)
	if code, _, _ := proxyCall(t, srv, "A-tok", "/proxy/anthropic/v1/messages", `{}`); code != 200 {
		t.Fatalf("after raising the task's limit: %d", code)
	}
	if r := s.rosterOf(task); r.Spend.LimitFrom != "task" || r.Spend.Blocked {
		t.Fatalf("task spend after raising: %+v", r.Spend)
	}
	// Removing the task's own limit falls back to the project's (reached again), and says so.
	postJSON(t, srv.URL+"/api/threads/T/budget", `{"task":true,"tokens":0}`, &out)
	if !hasEvent(task, `"raised":true`, "budget now 1k tokens", "reached") {
		t.Error("no removal notice")
	}
	if code, _, _ := proxyCall(t, srv, "A-tok", "/proxy/anthropic/v1/messages", `{}`); code != 402 {
		t.Fatalf("back on the project's limit: %d", code)
	}
	postJSON(t, srv.URL+"/api/threads/T/budget", `{"task":true,"tokens":5000}`, &out)
	// The summary carries it for the pack.
	sum := s.summaryOf(task)
	if sum.Spend == nil || sum.TaskBudget == nil || sum.TaskBudget.Tokens != 5000 || sum.Usage == nil {
		t.Fatalf("summary: %+v %+v", sum.Spend, sum.TaskBudget)
	}
}

func TestUsagePersistsAndPrunes(t *testing.T) {
	up := meterUpstream(t)
	v := &fakeVault{cred: Credential{Kind: "api_key", Value: "sk-real"}}
	s, task, srv := meterServer(t, up.URL, v, harnessConfig{Prices: map[string]spend.Price{"claude-haiku-4-5": {Input: 10, Output: 10}}})
	// An old bucket, from 9 days ago, goes when a new hour starts.
	task.mu.Lock()
	task.usage.Hours = map[int64]*hourUse{time.Now().Add(-9*24*time.Hour).Unix() / 3600: {USD: 5}}
	task.mu.Unlock()
	proxyCall(t, srv, "T-tok", "/proxy/anthropic/v1/messages", `{}`)
	waitFor(t, "metering", func() bool { return usageOf(task).Requests == 1 })
	u := usageOf(task)
	if len(u.Hours) != 1 {
		t.Fatalf("hours %v", u.Hours)
	}
	// The override's price: 120 tokens at $10/M.
	if !near(u.USD, 120*10/1e6) {
		t.Fatalf("override price: %v", u.USD)
	}
	// Reopened (an authority restart), the counters are there, and the summary's windows use them.
	again, err := openThread(task.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := usageOf(again); got.Requests != 1 || got.Tokens != u.Tokens || !near(got.USD, u.USD) {
		t.Fatalf("after reopening: %+v", got)
	}
	s.mu.Lock()
	s.threads["T"] = again
	s.mu.Unlock()
	if sum := s.summaryOf(again); !near(sum.CostToday, round4(u.USD)) || !near(sum.CostWeek, round4(u.USD)) || sum.Usage == nil {
		t.Fatalf("summary windows: %+v", sum)
	}
}

// The engine's own cost (Claude Code's result events) is kept beside the proxy's estimate, and
// used only when the proxy never saw the thread.
func TestEngineCostFallbackAndReconcile(t *testing.T) {
	s, task := taskFixture(t)
	emit(task, `{"type":"result","subtype":"success","total_cost_usd":0.25,"usage":{"input_tokens":10,"output_tokens":5}}`)
	task.mu.Lock()
	a := s.agentSummaryLocked(task)
	task.mu.Unlock()
	if a.Cost != 0.25 || a.Usage != nil {
		t.Fatalf("unmetered: %+v", a)
	}
	s.proxy = newModelProxy(s)
	s.recordUsage(task, "anthropic", "", authapi.PlanAPI, "claude-sonnet-4-5", authapi.Tokens{Input: 1000, Output: 1000})
	task.mu.Lock()
	a = s.agentSummaryLocked(task)
	task.mu.Unlock()
	if !near(a.Cost, 0.018) || a.Usage == nil || a.Usage.EngineUSD != 0.25 || a.Tokens != 2000 {
		t.Fatalf("metered: %+v %+v", a, a.Usage)
	}
	if txt := usageText(a.Usage, nil); !strings.Contains(txt, "$0.02 est. (API key, billed)") {
		t.Fatalf("usage text: %s", txt)
	}
}

func hasEvent(th *thread, subs ...string) bool {
	th.mu.Lock()
	defer th.mu.Unlock()
	for _, l := range th.events {
		all := true
		for _, s := range subs {
			all = all && bytes.Contains(l, []byte(s))
		}
		if all {
			return true
		}
	}
	return false
}

func outboxHas(th *thread, sub string) bool {
	th.mu.Lock()
	defer th.mu.Unlock()
	for _, o := range th.outbox {
		if strings.Contains(o.Msg.Text, sub) {
			return true
		}
	}
	return false
}

func postJSON(t *testing.T, u, body string, v any) {
	t.Helper()
	resp, err := http.Post(u, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("POST %s: %d %s", u, resp.StatusCode, b)
	}
	json.NewDecoder(resp.Body).Decode(v)
}

// A mascot an agent asks for is a model call on the authority's account: it's metered to the
// agent's thread, and agents get one drawing per guestMascotEvery.
func TestGuestMascotMeteredAndLimited(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		b, _ := json.Marshal(map[string]any{"model": mascotModel, "stop_reason": "end_turn",
			"content": []map[string]string{{"type": "text", "text": fakeMask()}},
			"usage":   map[string]int{"input_tokens": 1000, "output_tokens": 2000}})
		w.Write(b)
	}))
	t.Cleanup(up.Close)
	t.Setenv("RUX_ANTHROPIC_URL", up.URL)
	s, task, _ := meterServer(t, up.URL, &fakeVault{cred: Credential{Kind: "api_key", Value: "sk-real"}}, harnessConfig{})
	mux := http.NewServeMux()
	mux.HandleFunc("/settings/{path...}", s.handleGuestSettings)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	task.mu.Lock()
	id, tok := task.meta.ID, task.meta.Token
	task.mu.Unlock()
	post := func() int {
		req, _ := http.NewRequest("POST", srv.URL+"/settings/persona/mascot?thread="+id, strings.NewReader(`{"prompt":"a robot"}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := post(); code != 200 {
		t.Fatalf("first mascot: %d", code)
	}
	if u := usageOf(task); u.Requests != 1 || u.Tokens.Output != 2000 || u.USD <= 0 {
		t.Errorf("mascot not metered to the thread: %+v", u)
	}
	if code := post(); code != 429 {
		t.Errorf("second mascot within the limit: %d", code)
	}
	s.mascotMu.Lock()
	s.mascotAt = time.Now().Add(-guestMascotEvery - time.Second)
	s.mascotMu.Unlock()
	if code := post(); code != 200 {
		t.Errorf("mascot after the wait: %d", code)
	}
}
