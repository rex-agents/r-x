package rux

// Spend (#53 phase 4): the model proxy meters every request a thread's engine makes, whatever the
// engine (Claude Code, Codex with an API key or a ChatGPT sign-in, the harness), and rux keeps
// per-thread counters, estimates their cost from a price table, and enforces budgets.
//
//   - Metering: the proxy wraps each response body in a spend.Meter, which reads the usage the
//     provider reports (streamed or not) as the bytes pass; when the body ends the tokens go to
//     the thread, by provider and model. Counters live in the thread's usage.json: totals, a
//     per-model breakdown and hourly buckets for the last 8 days (for today / 7 days and charts),
//     never per-request logs.
//   - Estimates: tokens × the price table (spend.TableVersion, overridable in harness.json's
//     "prices"); unknown models count tokens only. An API key's estimate is what's billed (at list
//     prices); a Claude subscription or ChatGPT sign-in is covered by the plan, and the estimate
//     says what the same use would cost on the API. Providers' rate-limit and quota headers are
//     kept per account, latest only.
//   - Budgets: an agent's Budget (start_thread) and its task's limit (the task's TaskBudget, or
//     its project's default) in dollars (estimated) and/or tokens. At 80% the user is told (an
//     event in the agent's log and the task's timeline, a push); at 100% the proxy refuses the
//     agent's further model calls with a message its engine shows, and the orchestrator (for an
//     agent's budget) and the user are told. Raising a budget (POST /api/threads/{id}/budget)
//     lets the calls through again. A call that's already running finishes: a budget can be
//     overshot by one request.

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/spend"
)

// usageHours is how long hourly buckets are kept: enough for "today" and "the last 7 days" in any
// time zone.
const usageHours = 8 * 24

// Budget thresholds: notify at budgetWarn percent, refuse at 100.
const budgetWarn = 80

// threadUsage is a thread's metered model use, stored as usage.json in its directory.
type threadUsage struct {
	Tokens   authapi.Tokens `json:"tokens"`
	Requests int64          `json:"requests"`
	USD      float64        `json:"usd"`
	Covered  float64        `json:"covered,omitempty"` // of USD, what a subscription or ChatGPT plan covers
	Unpriced int64          `json:"unpriced,omitempty"`
	Plan     string         `json:"plan,omitempty"` // the latest request's
	// Models: provider/model → its share.
	Models map[string]*authapi.ModelUsage `json:"models,omitempty"`
	// Hours: unix hour → that hour's cost and tokens, the last usageHours.
	Hours map[int64]*hourUse `json:"hours,omitempty"`
	// The budget level (0, 80 or 100) last announced: as an agent, and as a task.
	Notified     int `json:"notified,omitempty"`
	TaskNotified int `json:"task_notified,omitempty"`
}

type hourUse struct {
	USD    float64 `json:"usd"`
	Tokens int64   `json:"tokens"`
}

func (t *thread) loadUsage() {
	b, err := os.ReadFile(filepath.Join(t.dir, "usage.json"))
	if err != nil {
		return
	}
	if err := json.Unmarshal(b, &t.usage); err != nil {
		log.Printf("thread %s: usage.json: %v", t.meta.ID, err)
	}
}

// saveUsageLocked writes usage.json. t.mu is held.
func (t *thread) saveUsageLocked() {
	b, _ := json.Marshal(&t.usage)
	tmp := filepath.Join(t.dir, "usage.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		log.Printf("thread %s: saving usage: %v", t.meta.ID, err)
		return
	}
	if err := os.Rename(tmp, filepath.Join(t.dir, "usage.json")); err != nil {
		log.Printf("thread %s: saving usage: %v", t.meta.ID, err)
	}
}

// metered: the proxy has seen this thread's model use.
func (t *thread) metered() bool { return t.usage.Requests > 0 }

// spentLocked is what the thread has spent: the proxy's metering, else (no proxy) what its engine
// reported. t.mu is held.
func (t *thread) spentLocked() (usd float64, tokens int64) {
	if t.metered() {
		return t.usage.USD, t.usage.Tokens.Total()
	}
	return t.cost, t.tokens
}

// planOf is how the credential the proxy used pays.
func planOf(c Credential) string {
	switch c.Kind {
	case "oauth":
		return authapi.PlanSubscription
	case "chatgpt":
		return authapi.PlanChatGPT
	case "api_key":
		return authapi.PlanAPI
	}
	return authapi.PlanNone
}

// covered: a plan whose use the plan pays for, so its cost is an estimate, not a bill.
func covered(plan string) bool {
	return plan == authapi.PlanSubscription || plan == authapi.PlanChatGPT
}

// prices is the price table: the built-in one with harness.json's overrides.
func (p *modelProxy) prices() *spend.Table { return spend.NewTable(p.config().Prices) }

// ---- metering at the proxy ----

// meteredBody passes a response body through, feeding it to a meter; done runs once, when the body
// ends or is closed.
type meteredBody struct {
	rc   io.ReadCloser
	m    *spend.Meter
	once sync.Once
	done func(*spend.Meter)
}

func (b *meteredBody) Read(p []byte) (int, error) {
	n, err := b.rc.Read(p)
	if n > 0 {
		b.m.Write(p[:n])
	}
	if err != nil {
		b.finish()
	}
	return n, err
}

func (b *meteredBody) Close() error {
	err := b.rc.Close()
	b.finish()
	return err
}

func (b *meteredBody) finish() { b.once.Do(func() { b.done(b.m) }) }

// meterResponse wraps a proxied response's body so its usage is recorded for t when it ends, and
// keeps the account's quota headers.
func (s *server) meterResponse(resp *http.Response, t *thread, provider, account, plan, fallbackModel string) {
	p := s.proxy
	if q := spend.Quota(resp.Header, p.now()); q != nil {
		p.noteQuota(provider, account, q)
	}
	if resp.Body == nil || resp.Body == http.NoBody {
		return
	}
	resp.Body = &meteredBody{rc: resp.Body, m: spend.NewMeter(resp.Header.Get("Content-Type")), done: func(m *spend.Meter) {
		tok, model, ok := m.Result()
		if ok && tok.Total() > 0 {
			s.recordUsage(t, provider, account, plan, cmpOr(model, fallbackModel), tok)
		}
	}}
}

// recordUsage adds one response's tokens to a thread's counters, then checks its budgets.
func (s *server) recordUsage(t *thread, provider, account, plan, model string, tok authapi.Tokens) {
	price, priced := s.proxy.prices().Lookup(model)
	usd := 0.0
	if priced {
		usd = price.Cost(tok)
	}
	now := s.proxy.now()
	t.mu.Lock()
	u := &t.usage
	u.Tokens.Add(tok)
	u.Requests++
	u.USD += usd
	u.Plan = plan
	if covered(plan) {
		u.Covered += usd
	}
	if !priced {
		u.Unpriced += tok.Total()
	}
	if u.Models == nil {
		u.Models = map[string]*authapi.ModelUsage{}
	}
	key := provider + "/" + cmpOr(model, "unknown")
	mu := u.Models[key]
	if mu == nil {
		mu = &authapi.ModelUsage{Provider: provider, Model: cmpOr(model, "unknown")}
		u.Models[key] = mu
	}
	mu.Tokens.Add(tok)
	mu.Requests++
	mu.USD += usd
	mu.Priced = priced
	if u.Hours == nil {
		u.Hours = map[int64]*hourUse{}
	}
	hour := now.Unix() / 3600
	h := u.Hours[hour]
	if h == nil {
		h = &hourUse{}
		u.Hours[hour] = h
		for k := range u.Hours {
			if k <= hour-usageHours {
				delete(u.Hours, k)
			}
		}
	}
	h.USD += usd
	h.Tokens += tok.Total()
	t.saveUsageLocked()
	s.rosterChanged(t)
	t.mu.Unlock()
	s.checkBudgets(t)
}

// ---- quota ----

type quotaSeen struct {
	q  []authapi.Quota
	at time.Time
}

// noteQuota keeps an account's latest quota windows.
func (p *modelProxy) noteQuota(provider, account string, q []authapi.Quota) {
	p.mu.Lock()
	if p.quotas == nil {
		p.quotas = map[string]quotaSeen{}
	}
	p.quotas[provider+"@"+account] = quotaSeen{q, p.now()}
	p.mu.Unlock()
}

// quotaOf is an account's latest quota windows, if seen in the last day.
func (s *server) quotaOf(provider, account string) []authapi.Quota {
	p := s.proxy
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	qs, ok := p.quotas[provider+"@"+account]
	if !ok || p.now().Sub(qs.at) > 24*time.Hour {
		return nil
	}
	return qs.q
}

// ---- views ----

// usageViewLocked is the thread's Usage for summaries, or nil when the proxy hasn't metered it.
// t.mu is held.
func (s *server) usageViewLocked(t *thread, now time.Time) *authapi.Usage {
	if !t.metered() {
		return nil
	}
	u := t.usage
	v := &authapi.Usage{Tokens: u.Tokens, Requests: u.Requests, USD: round4(u.USD), Unpriced: u.Unpriced, Plan: u.Plan,
		EngineUSD: round4(t.cost), PriceTable: spend.TableVersion}
	today, week := u.windows(now)
	v.USDToday, v.USDWeek = round4(today), round4(week)
	keys := make([]string, 0, len(u.Models))
	for k := range u.Models {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		m := *u.Models[k]
		m.USD = round4(m.USD)
		v.Models = append(v.Models, m)
	}
	v.Quota = s.quotaOf(s.threadProvider(&t.meta), s.threadAccount(&t.meta))
	if b := t.meta.Budget; b != nil {
		v.BudgetPct = round1(budgetPct(b, u.USD, u.Tokens.Total()))
	}
	v.Blocked = u.Notified >= 100 || (v.BudgetPct >= 100)
	return v
}

// windows is the cost today and over the last 7 days (today included), in local days.
func (u *threadUsage) windows(now time.Time) (today, week float64) {
	now = now.In(time.Local)
	day0 := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	start := day0.AddDate(0, 0, -6)
	for hr, h := range u.Hours {
		at := time.Unix(hr*3600, 0)
		if at.Before(start) {
			continue
		}
		week += h.USD
		if !at.Before(day0) {
			today += h.USD
		}
	}
	return today, week
}

func round4(f float64) float64 { return math.Round(f*1e4) / 1e4 }

// ---- budgets ----

// budgetPct is how much of b is used: the larger of the dollar and token shares (only the ones b
// sets); 0 without either.
func budgetPct(b *authapi.Budget, usd float64, tokens int64) float64 {
	if b == nil {
		return 0
	}
	pct := 0.0
	if b.USD > 0 {
		pct = usd * 100 / b.USD
	}
	if b.Tokens > 0 {
		pct = max(pct, float64(tokens)*100/float64(b.Tokens))
	}
	return pct
}

func hasLimit(b *authapi.Budget) bool { return b != nil && (b.USD > 0 || b.Tokens > 0) }

// levelOf is the announced level a share reaches: 0, budgetWarn or 100.
func levelOf(pct float64) int {
	switch {
	case pct >= 100:
		return 100
	case pct >= budgetWarn:
		return budgetWarn
	}
	return 0
}

// taskOf is the task t's spend counts toward: its parent when that's a local thread, else nil.
func (s *server) taskOf(t *thread) *thread {
	t.mu.Lock()
	parent, pa := t.meta.Parent, t.meta.ParentAuthority
	t.mu.Unlock()
	if parent == "" || (pa != "" && pa != s.authName()) {
		return nil
	}
	return s.get(parent)
}

// taskLimit is task's limit and where it comes from: the one set on it ("task"), else its
// project's default ("project") when it's a top-level worker (not a manager or a lead, and not an
// agent of another worker), else none.
func (s *server) taskLimit(task *thread) (*authapi.Budget, string) {
	task.mu.Lock()
	m := task.meta
	task.mu.Unlock()
	if hasLimit(m.TaskBudget) {
		return m.TaskBudget, "task"
	}
	if m.Kind != "" {
		return nil, ""
	}
	if m.Parent != "" {
		if p := s.get(m.Parent); p != nil {
			p.mu.Lock()
			pk := p.meta.Kind
			p.mu.Unlock()
			if pk == "" {
				return nil, "" // an agent of a task: its spend is its task's
			}
		}
	}
	s.mu.Lock()
	var def *authapi.Budget
	if p := s.projects[m.Project]; p != nil && hasLimit(p.TaskBudget) {
		b := *p.TaskBudget
		def = &b
	}
	s.mu.Unlock()
	if def == nil {
		return nil, ""
	}
	return def, "project"
}

// taskSpentLocal is what task and its local agents have spent, and how much of it a plan covers.
func (s *server) taskSpentLocal(task *thread) (usd float64, tokens int64, cov float64) {
	for _, t := range append([]*thread{task}, s.childrenOf(task)...) {
		t.mu.Lock()
		u, k := t.spentLocked()
		usd, tokens, cov = usd+u, tokens+k, cov+t.usage.Covered
		t.mu.Unlock()
	}
	return usd, tokens, cov
}

// budgetRefusal is why the proxy refuses t's model calls, or "": its own budget or its task's is
// reached.
func (s *server) budgetRefusal(t *thread) string {
	t.mu.Lock()
	b, name := t.meta.Budget, cmpOr(t.meta.Name, t.meta.ID)
	usd, tok := t.spentLocked()
	t.mu.Unlock()
	if hasLimit(b) && budgetPct(b, usd, tok) >= 100 {
		return fmt.Sprintf("rux: budget reached: %s of %s for agent %s; ask the user to raise it (the agent's page, or rux thread budget)", spentText(b, usd, tok), budgetLimitText(b), name)
	}
	for _, task := range []*thread{t, s.taskOf(t)} {
		if task == nil {
			continue
		}
		lim, _ := s.taskLimit(task)
		if !hasLimit(lim) {
			continue
		}
		usd, tok, _ := s.taskSpentLocal(task)
		if budgetPct(lim, usd, tok) >= 100 {
			task.mu.Lock()
			title := cmpOr(task.meta.Title, task.meta.ID)
			task.mu.Unlock()
			return fmt.Sprintf("rux: budget reached: %s of the task's %s limit (task %q); ask the user to raise it (the task's page, or rux thread budget --task)", spentText(lim, usd, tok), budgetLimitText(lim), title)
		}
	}
	return ""
}

// spentText is what was spent, in the units b limits: "$4.12" or "812k tokens" or both.
func spentText(b *authapi.Budget, usd float64, tok int64) string {
	var parts []string
	if b.USD > 0 {
		f := "$%.2f"
		if b.USD < 1 { // a small budget needs the cents' fractions
			f = "$%.4f"
		}
		parts = append(parts, fmt.Sprintf(f, usd))
	}
	if b.Tokens > 0 {
		parts = append(parts, tokText(tok)+" tokens")
	}
	return strings.Join(parts, " / ")
}

// budgetLimitText is a budget's enforced limits: "$5" or "2M tokens" or both.
func budgetLimitText(b *authapi.Budget) string {
	var parts []string
	if b.USD > 0 {
		parts = append(parts, "$"+strconv.FormatFloat(b.USD, 'f', -1, 64))
	}
	if b.Tokens > 0 {
		parts = append(parts, tokText(b.Tokens)+" tokens")
	}
	return strings.Join(parts, " / ")
}

// tokText is a token count, short: 812, 41k, 1.2M.
func tokText(n int64) string {
	switch {
	case n >= 1e6:
		return strconv.FormatFloat(math.Round(float64(n)/1e5)/10, 'f', -1, 64) + "M"
	case n >= 1e3:
		return strconv.FormatInt((n+500)/1000, 10) + "k"
	}
	return strconv.FormatInt(n, 10)
}

// checkBudgets announces t's budget levels, and its task's, as they're crossed.
func (s *server) checkBudgets(t *thread) {
	t.mu.Lock()
	b := t.meta.Budget
	usd, tok := t.spentLocked()
	t.mu.Unlock()
	if hasLimit(b) {
		s.announce(t, "agent", b, usd, tok, false)
	}
	for _, task := range []*thread{t, s.taskOf(t)} {
		if task == nil {
			continue
		}
		if lim, _ := s.taskLimit(task); hasLimit(lim) {
			usd, tok, _ := s.taskSpentLocal(task)
			s.announce(task, "task", lim, usd, tok, false)
		}
	}
}

// announce tells of a budget level once it's crossed (or, raised, resets what was told). scope is
// "agent" (t's own budget) or "task" (t is the task).
func (s *server) announce(t *thread, scope string, b *authapi.Budget, usd float64, tok int64, raised bool) {
	pct := budgetPct(b, usd, tok)
	lvl := levelOf(pct)
	t.mu.Lock()
	told := &t.usage.Notified
	if scope == "task" {
		told = &t.usage.TaskNotified
	}
	was := *told
	if lvl == was || (lvl < was && !raised) {
		t.mu.Unlock()
		return
	}
	*told = lvl
	t.saveUsageLocked()
	m := t.meta
	name := cmpOr(m.Name, cmpOr(m.Title, m.ID))
	var text string
	switch {
	case raised && !hasLimit(b):
		text = fmt.Sprintf("%s's budget removed: %s spent", map[string]string{"agent": name, "task": "the task"}[scope], usdText(usd))
	case raised:
		text = fmt.Sprintf("budget now %s: %s spent (%.0f%%)", budgetLimitText(b), spentText(b, usd, tok), pct)
		if lvl == 100 {
			text += ", reached: model calls are refused"
		}
	case lvl == 100 && scope == "agent":
		text = fmt.Sprintf("%s reached its budget: %s of %s. Its model calls are refused until you raise it.", name, spentText(b, usd, tok), budgetLimitText(b))
	case lvl == 100:
		text = fmt.Sprintf("the task reached its limit: %s of %s. Its agents' model calls are refused until you raise it.", spentText(b, usd, tok), budgetLimitText(b))
	case scope == "agent":
		text = fmt.Sprintf("%s has used %.0f%% of its budget: %s of %s", name, pct, spentText(b, usd, tok), budgetLimitText(b))
	default:
		text = fmt.Sprintf("the task has used %.0f%% of its limit: %s of %s", pct, spentText(b, usd, tok), budgetLimitText(b))
	}
	lim := map[string]any{}
	if b.USD > 0 {
		lim["usd"] = b.USD
	}
	if b.Tokens > 0 {
		lim["tokens"] = b.Tokens
	}
	t.appendLocked("rux", 0, ruxEv("rux_budget", "scope", scope, "level", lvl, "raised", raised, "usd", round4(usd), "tokens", tok, "limit", lim, "text", text))
	if scope == "agent" && lvl == budgetWarn && !raised {
		t.directNotes = append(t.directNotes, "rux: "+text) // the orchestrator hears with the agent's next news
	}
	parent, pa := m.Parent, m.ParentAuthority
	t.mu.Unlock()
	if scope != "agent" || parent == "" {
		return
	}
	switch {
	case lvl == 100 && !raised:
		s.wakeParent(parent, pa, fmt.Sprintf("%s%s stopped: it reached its budget (%s of %s), so rux refuses its model calls. Ask the user to raise its budget if it should go on, or work with what it has (read_thread %s).",
			wakePrefix, name, spentText(b, usd, tok), budgetLimitText(b), m.ID))
	case raised && was == 100 && lvl < 100:
		s.wakeParent(parent, pa, fmt.Sprintf("%sThe user raised %s's budget to %s (%s spent). Its turn ended at the old limit; send_message to %s to have it carry on.",
			wakePrefix, name, budgetLimitText(b), spentText(b, usd, tok), name))
	}
}

// ---- raising a budget ----

// budgetReq is POST /api/threads/{id}/budget: set an agent's budget, or (task) the task's limit.
// usd and tokens replace the enforced limits (0 clears one); minutes and turns are kept.
type budgetReq struct {
	USD    *float64 `json:"usd"`
	Tokens *int64   `json:"tokens"`
	Task   bool     `json:"task"`
}

func (s *server) handleBudget(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	var req budgetReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpErr(w, 400, "bad JSON")
		return
	}
	b, err := s.setBudget(t, req)
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	writeJSONResp(w, 200, map[string]any{"budget": b, "usage": s.threadUsageView(t)})
}

// setBudget changes t's budget (or task limit) and announces it.
func (s *server) setBudget(t *thread, req budgetReq) (*authapi.Budget, error) {
	if req.USD == nil && req.Tokens == nil {
		return nil, fmt.Errorf("give usd and/or tokens")
	}
	if (req.USD != nil && (*req.USD < 0 || *req.USD > 1e6 || math.IsNaN(*req.USD))) || (req.Tokens != nil && (*req.Tokens < 0 || *req.Tokens > 1e13)) {
		return nil, fmt.Errorf("usd is 0 to 1,000,000 and tokens 0 to 10^13 (0 clears it)")
	}
	t.mu.Lock()
	cur := t.meta.Budget
	if req.Task {
		cur = t.meta.TaskBudget
	}
	var b authapi.Budget
	if cur != nil {
		b = *cur
	}
	if req.USD != nil {
		b.USD = *req.USD
	}
	if req.Tokens != nil {
		b.Tokens = *req.Tokens
	}
	nb := &b
	if b == (authapi.Budget{}) {
		nb = nil
	}
	if req.Task {
		t.meta.TaskBudget = nb
	} else {
		t.meta.Budget = nb
	}
	if err := t.saveMeta(); err != nil {
		t.mu.Unlock()
		return nil, err
	}
	s.rosterChanged(t)
	usd, tok := t.spentLocked()
	t.mu.Unlock()
	if req.Task {
		lim, _ := s.taskLimit(t)
		usd, tok, _ = s.taskSpentLocal(t)
		if lim == nil {
			lim = &authapi.Budget{}
		}
		s.announce(t, "task", lim, usd, tok, true)
		for _, c := range s.childrenOf(t) {
			c.mu.Lock()
			s.rosterChanged(c)
			c.mu.Unlock()
		}
	} else {
		s.announce(t, "agent", &b, usd, tok, true)
	}
	if p := s.taskOf(t); p != nil {
		s.taskPoke(p.meta.ID)
	}
	s.taskPoke(t.meta.ID)
	return nb, nil
}

// ---- the usage API ----

// threadUsageView is GET /api/threads/{id}/usage: the thread's usage, budget, and its task's spend.
type threadUsageResp struct {
	Thread string             `json:"thread"`
	Name   string             `json:"name,omitempty"`
	Usage  *authapi.Usage     `json:"usage"`
	Budget *authapi.Budget    `json:"budget,omitempty"`
	Task   *authapi.TaskSpend `json:"task,omitempty"`
	// TaskID is the task the thread's spend counts toward (itself when it's one).
	TaskID string `json:"task_id,omitempty"`
}

func (s *server) threadUsageView(t *thread) threadUsageResp {
	t.mu.Lock()
	out := threadUsageResp{Thread: t.meta.ID, Name: t.meta.Name, Usage: s.usageViewLocked(t, time.Now()), Budget: t.meta.Budget}
	t.mu.Unlock()
	if out.Usage == nil {
		out.Usage = &authapi.Usage{PriceTable: spend.TableVersion}
	}
	task := s.taskOf(t)
	if task == nil {
		task = t
	}
	if ts := s.taskSpendLocal(task); ts != nil {
		out.Task, out.TaskID = ts, task.meta.ID
	}
	return out
}

// taskSpendLocal is a task's spend against its limit from its local threads; nil when it has
// neither agents nor a limit.
func (s *server) taskSpendLocal(task *thread) *authapi.TaskSpend {
	lim, from := s.taskLimit(task)
	if !hasLimit(lim) && len(s.childrenOf(task)) == 0 {
		return nil
	}
	usd, tok, cov := s.taskSpentLocal(task)
	return taskSpendFor(lim, from, usd, tok, cov)
}

func taskSpendFor(lim *authapi.Budget, from string, usd float64, tok int64, cov float64) *authapi.TaskSpend {
	ts := &authapi.TaskSpend{USD: round4(usd), Tokens: tok, Covered: round4(cov)}
	if hasLimit(lim) {
		ts.Limit, ts.LimitFrom = lim, from
		ts.Pct = round1(budgetPct(lim, usd, tok))
		ts.Blocked = ts.Pct >= 100
	}
	return ts
}

func (s *server) handleUsage(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	writeJSONResp(w, 200, s.threadUsageView(t))
}

// usageText is a thread's usage as read_thread and task_results show it:
// "spend: $1.23 est. (api key, billed) · 412k tokens (in 12k · out 30k · cache 370k) · budget $5 (25%)".
func usageText(u *authapi.Usage, b *authapi.Budget) string {
	if u == nil || u.Requests == 0 {
		if hasLimit(b) {
			return "spend: nothing metered yet · budget " + budgetLimitText(b)
		}
		return ""
	}
	t := u.Tokens
	s := fmt.Sprintf("spend: %s est. (%s) · %s tokens (in %s · out %s · cache read %s · cache write %s)", usdText(u.USD), planText(u.Plan),
		tokText(t.Total()), tokText(t.Input), tokText(t.Output), tokText(t.CacheRead), tokText(t.CacheWrite))
	if u.Unpriced > 0 {
		s += fmt.Sprintf(" · %s tokens unpriced", tokText(u.Unpriced))
	}
	if hasLimit(b) {
		s += fmt.Sprintf(" · budget %s (%.0f%%)", budgetLimitText(b), u.BudgetPct)
		if u.Blocked {
			s += ", reached: model calls refused"
		}
	}
	return s
}

func usdText(v float64) string {
	if v > 0 && v < 0.01 {
		return "<$0.01"
	}
	return fmt.Sprintf("$%.2f", v)
}

// planText says how an account pays: billed, or covered by a plan.
func planText(plan string) string {
	switch plan {
	case authapi.PlanAPI:
		return "API key, billed"
	case authapi.PlanSubscription:
		return "Claude subscription, covered by plan"
	case authapi.PlanChatGPT:
		return "ChatGPT sign-in, covered by plan"
	case authapi.PlanNone:
		return "no key"
	}
	return "unknown plan"
}

// taskSpendText is a task's total as task_results shows it.
func taskSpendText(ts *authapi.TaskSpend) string {
	if ts == nil {
		return ""
	}
	s := fmt.Sprintf("task spend: %s est. · %s tokens", usdText(ts.USD), tokText(ts.Tokens))
	if ts.Covered > 0 {
		s += fmt.Sprintf(" (%s of it covered by a plan)", usdText(ts.Covered))
	}
	if ts.Limit != nil {
		s += fmt.Sprintf(" · limit %s (%.0f%%, %s)", budgetLimitText(ts.Limit), ts.Pct, map[string]string{"task": "set on the task", "project": "the project's default"}[ts.LimitFrom])
		if ts.Blocked {
			s += ", reached"
		}
	}
	return s
}

// addSpend puts a thread's usage, its task limit and, on a task (agents or a limit), the task's
// spend on its summary. self is its own roster entry; sum.Agents are its local agents.
func (s *server) addSpend(t *thread, sum *authapi.ThreadSummary, self authapi.AgentSummary) {
	sum.Usage = self.Usage
	t.mu.Lock()
	sum.TaskBudget = t.meta.TaskBudget
	t.mu.Unlock()
	lim, from := s.taskLimit(t)
	if len(sum.Agents) == 0 && !hasLimit(lim) {
		return
	}
	sum.Spend = taskSpendOf(lim, from, append([]authapi.AgentSummary{self}, sum.Agents...))
}
