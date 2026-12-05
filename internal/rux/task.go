package rux

// Multi-agent threads, phase 1 (#53; docs/rux/lead-and-sub-agents.md).
//
// A task is a thread with agents, and an agent is a thread: one the task started with
// start_thread, so its Parent is the task. It has a name (unique in the task), a role, an engine,
// model and account, and maybe a budget (stored and shown; not enforced yet) and a result it
// reported with report_result. Everything else (guests, the runner, events, accounts, placement,
// zones) is a thread's. The task's own agent, the orchestrator, is the task thread itself.
//
// What this file adds on top of threads:
//   - rosters: each agent's status, current step, tokens, cost and result (AgentSummary), kept up
//     to date from events as they arrive, published as "agent.status" at most once a second per
//     agent and only when something a roster shows changed (the #29 rule: never per frame);
//   - the combined timeline: the task's and its agents' events, digested into milestones once
//     (cached per thread) and merged by time on request;
//   - wait_agents and report_result, the fan-in and the free-form result;
//   - direct messages: the user can message one agent; the task's log gets a note of it
//     ("you → impl-codex: …"), and the orchestrator hears of it with the agent's next news.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rix"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// orchestratorName is how the task's own agent is called in rosters, timelines and @mentions.
const orchestratorName = "orchestrator"

var agentNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)

// reservedAgentNames can't name an agent: they mean something else in a task.
var reservedAgentNames = map[string]bool{orchestratorName: true, "all": true, "you": true, "user": true}

// validAgentName checks a name an agent was asked to have.
func validAgentName(n string) error {
	if !agentNameRe.MatchString(n) {
		return fmt.Errorf("name %q: use 1 to 32 lowercase letters, digits, '.', '_' or '-', starting with a letter or digit", n)
	}
	if strings.Contains(n, "..") || strings.HasSuffix(n, ".lock") || strings.HasSuffix(n, ".") {
		return fmt.Errorf("name %q: it names a git branch, so no \"..\" and no trailing \".\" or \".lock\"", n)
	}
	if reservedAgentNames[n] {
		return fmt.Errorf("name %q is reserved; pick another", n)
	}
	return nil
}

// bossKind says whether a thread of this kind starts project threads rather than agents: a
// project's manager, or the lead (today's or an earlier day's).
func bossKind(kind string) bool {
	return kind == "manager" || kind == "lead" || kind == authapi.LeadPastKind
}

// isWorker says whether m is a thread a project's manager or the lead started (its "worker"): a
// thread of its own in the project, linked to whoever started it (Parent, the started-by link),
// never that thread's agent. Workers rux starts now say so (Worker); older ones are told by the
// kind of the thread that started them, when it's here, else by having no agent name (a task's
// agents always have one).
func (s *server) isWorker(m *threadMeta) bool {
	if m.Parent == "" || m.Kind != "" {
		return false
	}
	if m.Worker {
		return true
	}
	if m.ParentAuthority == "" || m.ParentAuthority == s.authName() {
		if p := s.get(m.Parent); p != nil {
			p.mu.Lock()
			k := p.meta.Kind
			p.mu.Unlock()
			return bossKind(k)
		}
	}
	return m.Name == ""
}

// isAgent says whether m is a task's agent: a thread another (non-manager, non-lead) thread
// started in it with start_thread.
func (s *server) isAgent(m *threadMeta) bool {
	return m.Parent != "" && m.Kind == "" && !s.isWorker(m)
}

// startedBy lists the local threads parent started, oldest first: a task's agents, or a manager's
// or the lead's threads.
func (s *server) startedBy(parent *thread) []*thread {
	s.mu.Lock()
	var out []*thread
	for _, t := range s.threads {
		if t != parent && t.meta.Parent == parent.meta.ID && cmpOr(t.meta.ParentAuthority, s.authName()) == cmpOr(parent.authority, s.authName()) {
			out = append(out, t)
		}
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].meta.Created.Before(out[j].meta.Created) })
	return out
}

// childrenOf lists a task's local agents, oldest first. A manager or the lead has none: the
// threads it starts are threads of their own (startedBy lists them).
func (s *server) childrenOf(parent *thread) []*thread {
	parent.mu.Lock()
	kind := parent.meta.Kind
	parent.mu.Unlock()
	if bossKind(kind) {
		return nil
	}
	out := s.startedBy(parent)
	return slices.DeleteFunc(out, func(t *thread) bool {
		t.mu.Lock()
		w := t.meta.Worker
		t.mu.Unlock()
		return w
	})
}

// agentNameFor picks the name of a new agent of parent: the one asked for, which must be free, or
// one made from the role or title, made unique with -2, -3, ….
func (s *server) agentNameFor(parent *thread, asked, role, title string) (string, error) {
	taken := map[string]bool{}
	for _, c := range s.childrenOf(parent) {
		c.mu.Lock()
		if !c.meta.Archived {
			taken[c.meta.Name] = true
		}
		c.mu.Unlock()
	}
	if asked = strings.TrimSpace(asked); asked != "" {
		if err := validAgentName(asked); err != nil {
			return "", err
		}
		if taken[asked] {
			return "", fmt.Errorf("this task already has an agent named %s (list_threads shows them)", asked)
		}
		return asked, nil
	}
	base := slug(cmpOr(role, title))
	if len(base) > 24 {
		base = strings.Trim(base[:24], "-")
	}
	if base == "" || base == "scratch" || reservedAgentNames[base] {
		base = "agent"
	}
	name := base
	for i := 2; taken[name]; i++ {
		name = base + "-" + strconv.Itoa(i)
	}
	return name, nil
}

// agentOfTask finds parent's agent by its thread id or its name.
func (s *server) agentOfTask(parent *thread, ref string) *thread {
	ref = strings.TrimPrefix(strings.TrimSpace(ref), "@")
	if ref == "" {
		return nil
	}
	if t := s.get(ref); t != nil && t != parent && t.meta.Parent == parent.meta.ID {
		if t.view().Worker || bossKind(parent.view().Kind) {
			return nil // a manager's or the lead's thread is nobody's agent
		}
		return t
	}
	var found *thread
	for _, c := range s.childrenOf(parent) {
		c.mu.Lock()
		name, archived := c.meta.Name, c.meta.Archived
		c.mu.Unlock()
		if name == ref && (found == nil || !archived) {
			found = c
		}
	}
	return found
}

// ---- rosters ----

// noteRoster keeps what a roster shows from each event as it's stored: the step, tokens, turns
// and an open question. t.mu is held. Cheap for the events that don't matter.
func (t *thread) noteRoster(ev json.RawMessage) {
	if len(ev) == 0 {
		return
	}
	switch {
	case bytes.Contains(ev, []byte(`"tool_use"`)) && bytes.Contains(ev, []byte(`"assistant"`)):
		var e struct {
			Type    string
			Message struct {
				Content []struct {
					Type, Name string
					Input      map[string]any
				}
			}
		}
		if json.Unmarshal(ev, &e) != nil || e.Type != "assistant" {
			return
		}
		for _, p := range e.Message.Content {
			if p.Type == "tool_use" {
				t.step = stepText(p.Name, p.Input)
			}
		}
	case bytes.Contains(ev, []byte(`"result"`)):
		var e struct {
			Type  string
			Usage struct {
				In      int64 `json:"input_tokens"`
				Out     int64 `json:"output_tokens"`
				CacheW  int64 `json:"cache_creation_input_tokens"`
				CacheR  int64 `json:"cache_read_input_tokens"`
				Reasons int64 `json:"reasoning_tokens"`
			}
		}
		if json.Unmarshal(ev, &e) != nil || e.Type != "result" {
			return
		}
		t.step = ""
		t.turns++
		t.tokens += e.Usage.In + e.Usage.Out + e.Usage.CacheW + e.Usage.CacheR + e.Usage.Reasons
	case bytes.Contains(ev, []byte(`"rux_ui"`)) && bytes.Contains(ev, []byte(`"ask":true`)):
		var e struct{ Type, UI string }
		if json.Unmarshal(ev, &e) == nil && e.Type == "rux_ui" {
			t.asked = e.UI
		}
	case bytes.Contains(ev, []byte(`"rux_ui_answer"`)):
		var e struct{ Type, UI string }
		if json.Unmarshal(ev, &e) == nil && e.Type == "rux_ui_answer" && e.UI == t.asked {
			t.asked = ""
		}
	case bytes.Contains(ev, []byte(`"rux_exit"`)) || bytes.Contains(ev, []byte(`"rux_interrupt"`)):
		t.step = ""
	case bytes.Contains(ev, []byte(`"rux_user"`)):
		t.asked = "" // a new message moves on from the question
	}
}

// stepText is a tool call as a roster shows it: "Bash go test ./cart/...".
func stepText(name string, in map[string]any) string {
	name = strings.TrimPrefix(name, "mcp__rux__")
	arg := ""
	for _, k := range []string{"command", "file_path", "pattern", "url", "query", "description", "target", "path", "title", "thread_id"} {
		if v, ok := in[k].(string); ok && v != "" {
			arg = v
			break
		}
	}
	arg = strings.Join(strings.Fields(arg), " ")
	return clipText(strings.TrimSpace(name+" "+arg), 79)
}

// needsInputLocked: the agent waits for an answer, to a question it asked with rux ui --ask or
// that its last turn ended with. t.mu is held.
func (t *thread) needsInputLocked() bool {
	if t.asked != "" {
		return true
	}
	return t.meta.Status == "idle" && t.meta.Kind == "" && endsWithQuestion(t.lastText)
}

// agentSummaryLocked is the roster's view of t. t.mu is held.
func (s *server) agentSummaryLocked(t *thread) authapi.AgentSummary {
	m := &t.meta
	status := m.Status
	if m.Archived {
		status = "archived"
	}
	a := authapi.AgentSummary{
		ID: m.ID, Name: m.Name, Role: m.Role, Title: m.Title, Status: status, NeedsInput: t.needsInputLocked(),
		Engine: m.Engine, Model: m.Model, Provider: s.threadProvider(m), Account: s.threadAccount(m),
		Tokens: t.tokens, Cost: t.cost, Turns: t.turns, Guest: m.Guest, Branch: m.Branch,
		Authority: s.authName(), Budget: m.Budget, Result: m.Result, Created: m.Created.UTC().Format("2006-01-02T15:04:05.000Z07:00"),
		Workspace: workspaceOf(m), Worktree: m.Worktree, Base: m.WorktreeBase, WorkBranch: workBranchOf(*m), Work: m.Work,
	}
	if a.Workspace != "" {
		a.Access = accessOf(m)
	}
	if s.agentOf(m.Model) == "codex" && m.Engine != "harness" {
		a.Engine = "codex"
	}
	if !m.Replied.IsZero() {
		a.Replied = m.Replied.UTC().Format(time.RFC3339)
	}
	if status == "running" {
		a.Step = t.step
	}
	// Spend: the proxy's metering when there is any (every engine), else what the engine reported.
	usd, tok := t.spentLocked()
	a.Cost, a.Tokens, a.Usage = round4(usd), tok, s.usageViewLocked(t, time.Now())
	return a
}

// rosterKeyLocked is what a roster shows of t, to tell whether it changed. t.mu is held.
func (s *server) rosterKeyLocked(t *thread) string {
	work := ""
	if w := t.meta.Work; w != nil {
		work = w.Commit + w.Error
	}
	return fmt.Sprintf("%s|%v|%s|%d|%.4f|%d|%v|%t|%d|%d|%v|%v|%d|%s", t.meta.Status, t.meta.Archived, t.step, t.tokens, t.cost, t.turns, t.meta.Result != nil, t.needsInputLocked(),
		t.usage.Requests, t.usage.Tokens.Total(), t.meta.Budget, t.meta.TaskBudget, t.usage.Notified, work)
}

// taskRoster is GET /api/threads/{id}/agents and the task stream's "roster" event: the task's
// orchestrator (the thread itself, named "orchestrator") and its agents, oldest first.
type taskRoster struct {
	Task         string                 `json:"task"`
	Orchestrator authapi.AgentSummary   `json:"orchestrator"`
	Agents       []authapi.AgentSummary `json:"agents"`
	// Guest is the task's guest when agents share it (worktree.go): its size and what they reserve.
	Guest *guestShare `json:"guest,omitempty"`
	// Spend is the task's total (the orchestrator and every agent, on any authority) against its limit.
	Spend *authapi.TaskSpend `json:"spend,omitempty"`
	// Rounds are its agents in rounds (rounds.go); each agent's Round says which.
	Rounds []taskRound `json:"rounds"`
}

func (s *server) rosterOf(task *thread) taskRoster {
	task.mu.Lock()
	o := s.agentSummaryLocked(task)
	task.mu.Unlock()
	o.Name, o.Role = orchestratorName, cmpOr(o.Role, orchestratorName)
	r := taskRoster{Task: o.ID, Orchestrator: o, Agents: []authapi.AgentSummary{}}
	for _, c := range s.childrenOf(task) {
		c.mu.Lock()
		a := s.agentSummaryLocked(c)
		c.mu.Unlock()
		r.Agents = append(r.Agents, a)
	}
	r.Agents = append(r.Agents, s.remoteAgents(context.Background(), task.meta.ID)...)
	r.Rounds = s.labelRounds(task, r.Agents)
	for _, a := range r.Agents {
		if a.Workspace != "" && a.Workspace != authapi.WorkspaceOwnGuest && a.Status != "archived" && a.Status != "destroyed" {
			g := s.guestShareOf(task)
			r.Guest = &g
			break
		}
	}
	lim, from := s.taskLimit(task)
	r.Spend = taskSpendOf(lim, from, append([]authapi.AgentSummary{o}, r.Agents...))
	return r
}

// taskSpendOf is a task's spend from its roster: the orchestrator's and its agents' (remote ones
// included) against its limit.
func taskSpendOf(lim *authapi.Budget, from string, list []authapi.AgentSummary) *authapi.TaskSpend {
	var usd, cov float64
	var tok int64
	for _, a := range list {
		usd += a.Cost
		tok += a.Tokens
		if a.Usage != nil && covered(a.Usage.Plan) {
			cov += a.Usage.USD
		}
	}
	return taskSpendFor(lim, from, usd, tok, cov)
}

// remoteAgents are a task's agents on other authorities of the pack, from the pack's summaries.
func (s *server) remoteAgents(ctx context.Context, taskID string) []authapi.AgentSummary {
	if s.node == nil || !s.node.InPack() {
		return nil
	}
	if t := s.get(taskID); t != nil && bossKind(t.view().Kind) {
		return nil // a manager's or the lead's threads aren't its agents
	}
	p, err := s.packSource().Pack(ctx)
	if err != nil {
		return nil
	}
	var out []authapi.AgentSummary
	for _, a := range p.Authorities {
		if a.Name == s.authName() {
			continue
		}
		for _, t := range a.Threads {
			if t.Parent == taskID && !t.Worker && cmpOr(t.ParentAuthority, a.Name) == s.authName() && s.remoteAgentOn(s.get(taskID), t.ID, a.Name) {
				out = append(out, agentFromSummary(t, a.Name))
			}
		}
	}
	return out
}

// agentFromSummary is an agent's roster entry from its thread summary.
func agentFromSummary(t authapi.ThreadSummary, authority string) authapi.AgentSummary {
	return authapi.AgentSummary{ID: t.ID, Name: cmpOr(t.Name, t.ID), Role: t.Role, Title: t.Title, Status: t.Status, Engine: t.Engine,
		Model: t.Model, Provider: t.Provider, Account: t.Account, Step: t.Step, Tokens: t.Tokens, Cost: t.Cost, Created: t.Created,
		Guest: t.Guest, Authority: authority, Budget: t.Budget, Result: t.Result, Usage: t.Usage}
}

// rosterHub coalesces roster changes: an agent's change is published at most once a second, and
// only when what a roster shows changed. Task pages' streams are poked on every event of the task
// or its agents, and coalesce on their side.
type rosterHub struct {
	mu      sync.Mutex
	pending map[string]*time.Timer // agent id → its publish, scheduled
	last    map[string]time.Time   // agent id → when it was last published
	status  map[string]string      // agent id → the status it was last published with
	watch   map[string]map[chan struct{}]struct{}
}

const rosterEvery = time.Second

// rosterChanged is called (t.mu held) when what a roster shows of t changed.
func (s *server) rosterChanged(t *thread) {
	id, parent := t.meta.ID, t.meta.Parent
	h := &s.roster
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pending == nil {
		h.pending, h.last, h.status = map[string]*time.Timer{}, map[string]time.Time{}, map[string]string{}
	}
	if h.pending[id] != nil {
		return // already on its way, and it reads t when it goes
	}
	wait := max(rosterEvery-time.Since(h.last[id]), 0)
	h.pending[id] = time.AfterFunc(wait, func() { s.publishRoster(t, parent) })
}

// publishRoster sends an agent's roster entry: "agent.status" for its task, and its task's
// summary as "thread.status" when its status changed (so pack trees nest it right).
func (s *server) publishRoster(t *thread, parent string) {
	t.mu.Lock()
	a := s.agentSummaryLocked(t)
	t.mu.Unlock()
	h := &s.roster
	h.mu.Lock()
	delete(h.pending, a.ID)
	h.last[a.ID] = time.Now()
	statusChanged := h.status[a.ID] != a.Status
	h.status[a.ID] = a.Status
	h.mu.Unlock()
	s.taskPoke(a.ID)
	if parent == "" {
		return
	}
	s.taskPoke(parent)
	if !s.hub.active() {
		return
	}
	if p := s.get(parent); p != nil {
		one := []authapi.AgentSummary{a}
		s.labelRounds(p, one) // its spawn in the task's log says which round
		a = one[0]
	}
	s.hub.publish(authapi.PackEvent{Type: authapi.EventAgentStatus, Data: authapi.AgentStatus{Task: parent, Authority: s.authName(), Agent: a}})
	if p := s.get(parent); p != nil && statusChanged {
		s.hub.publish(authapi.PackEvent{Type: authapi.EventThreadStatus, Data: s.summaryOf(p)})
	}
}

// taskPoke tells the streams watching task id that something happened in it.
func (s *server) taskPoke(id string) {
	h := &s.roster
	h.mu.Lock()
	for ch := range h.watch[id] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	h.mu.Unlock()
}

func (s *server) taskWatch(id string) (chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	h := &s.roster
	h.mu.Lock()
	if h.watch == nil {
		h.watch = map[string]map[chan struct{}]struct{}{}
	}
	if h.watch[id] == nil {
		h.watch[id] = map[chan struct{}]struct{}{}
	}
	h.watch[id][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.watch[id], ch)
		if len(h.watch[id]) == 0 {
			delete(h.watch, id)
		}
		h.mu.Unlock()
	}
}

// handleAgents is GET /api/threads/{id}/agents: the task's roster.
func (s *server) handleAgents(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	writeJSONResp(w, 200, s.rosterOf(t))
}

// handleTaskStream is GET /api/threads/{id}/agents/stream, the task page's feed (SSE):
//
//	event: roster    data: taskRoster, on connect and whenever what it shows changes
//	event: timeline  data: {"ts": ms}, when the task or an agent has new events (GET …/timeline again)
//
// Both are coalesced to at most one every half second. Spinner frames and text never reach it.
func (s *server) handleTaskStream(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		httpErr(w, 500, "no streaming")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	ch, stop := s.taskWatch(t.meta.ID)
	defer stop()
	// Its agents' events poke it too: they're watched under their own ids.
	var kidStops []func()
	watched := map[string]bool{}
	watchKids := func() {
		for _, c := range s.childrenOf(t) {
			if watched[c.meta.ID] {
				continue
			}
			watched[c.meta.ID] = true
			kc, ks := s.taskWatch(c.meta.ID)
			kidStops = append(kidStops, ks)
			go func() {
				for {
					select {
					case <-r.Context().Done():
						return
					case _, ok := <-kc:
						if !ok {
							return
						}
						select {
						case ch <- struct{}{}:
						default:
						}
					}
				}
			}()
		}
	}
	defer func() {
		for _, ks := range kidStops {
			ks()
		}
	}()
	send := func(ev string, v any) bool {
		b, _ := json.Marshal(v)
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, b); err != nil {
			return false
		}
		fl.Flush()
		return true
	}
	watchKids()
	lastRoster := ""
	sendRoster := func() bool {
		ro := s.rosterOf(t)
		b, _ := json.Marshal(ro)
		if string(b) == lastRoster {
			return true
		}
		lastRoster = string(b)
		return send("roster", ro)
	}
	if !sendRoster() {
		return
	}
	lastEv := s.taskEvents(t)
	keep := time.NewTicker(25 * time.Second)
	defer keep.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-keep.C:
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
			fl.Flush()
		case <-ch:
			select { // coalesce a burst
			case <-r.Context().Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
			select {
			case <-ch:
			default:
			}
			watchKids() // a new agent
			if !sendRoster() {
				return
			}
			if n := s.taskEvents(t); n != lastEv {
				lastEv = n
				if !send("timeline", map[string]int64{"ts": time.Now().UnixMilli()}) {
					return
				}
			}
		}
	}
}

// taskEvents counts the events of a task and its agents, to tell whether its timeline changed.
func (s *server) taskEvents(task *thread) int {
	n := 0
	for _, t := range append([]*thread{task}, s.childrenOf(task)...) {
		t.mu.Lock()
		n += int(t.lastIDLocked())
		t.mu.Unlock()
	}
	return n
}

// ---- the combined timeline ----

// tlItem is one milestone or step of a thread's log, as the timeline shows it.
type tlItem struct {
	Ev   int64  `json:"ev"`             // the event's id in its thread's log
	TS   int64  `json:"ts"`             // unix ms
	Kind string `json:"kind"`           // user, text, step, steps, spawn, message, result, end, error
	Text string `json:"text,omitempty"` // a message, a reply (clipped), an error, a result's summary
	Tool string `json:"tool,omitempty"` // step: the tool
	Arg  string `json:"arg,omitempty"`  // step: what it ran on
	// OK is a step's outcome once its result is in; an "end" item's too (false: an error or a stop).
	OK *bool `json:"ok,omitempty"`
	N  int   `json:"n,omitempty"` // steps: how many were folded
	// To and AgentID: the agent a spawn, a message or a result is about.
	To      string `json:"to,omitempty"`
	AgentID string `json:"agent_id,omitempty"`
	From    string `json:"from,omitempty"` // message: "you", or the orchestrator
	toolID  string
	first   int64 // steps: the first folded step's time
}

// tlEntry is a timeline item with the agent it came from.
type tlEntry struct {
	Agent    string `json:"agent"`              // "orchestrator" or the agent's name
	ThreadID string `json:"thread"`             // the thread whose log it's in
	First    int64  `json:"first_ts,omitempty"` // steps: when the run began
	// Round is the round of agents it belongs to (rounds.go): an agent's items, the orchestrator's
	// spawns of and messages to it, and a question or PR after a round started; 0 for the rest of
	// the orchestrator's conversation.
	Round int `json:"round,omitempty"`
	tlItem
}

var bTrue, bFalse = true, false

// digestLocked brings t's timeline digest up to date with its log and returns it. t.mu is held.
func (t *thread) digestLocked() []tlItem {
	if t.digested < t.evBase { // events no longer in memory: from the log
		t.diskReaderLocked().each(t.digested+1, t.evBase, func(id int64, line []byte) bool {
			t.digestLine(line)
			t.digested = id
			return true
		})
		t.digested = t.evBase
	}
	for ; t.digested < t.lastIDLocked(); t.digested++ {
		t.digestLine(t.memEventLocked(t.digested + 1))
	}
	if over := len(t.digest) - maxDigest; over > maxDigest/4 { // the timeline reaches back this far
		t.digest = append([]tlItem(nil), t.digest[over:]...)
	}
	return t.digest
}

// maxDigest is how many timeline items a thread keeps.
const maxDigest = 20000

func (t *thread) digestLine(line []byte) {
	var se storedEvent
	if json.Unmarshal(line, &se) == nil {
		t.digestEvent(se)
	}
}

func (t *thread) digestEvent(se storedEvent) {
	var e struct {
		Type, Subtype, Text, Op, To, ID, Name, Role, From, Summary, Agent string
		Code                                                              int
		IsError                                                           bool `json:"is_error"`
		Message                                                           struct {
			Content json.RawMessage
		}
	}
	if json.Unmarshal(se.Ev, &e) != nil {
		return
	}
	add := func(it tlItem) {
		it.Ev, it.TS = se.ID, se.TS
		t.digest = append(t.digest, it)
	}
	switch e.Type {
	case "rux_user":
		if !strings.HasPrefix(e.Text, wakePrefix) {
			add(tlItem{Kind: "user", Text: clipText(e.Text, 2000)})
		}
	case "assistant":
		var parts []struct {
			Type, Text, Name, ID string
			Input                map[string]any
		}
		json.Unmarshal(e.Message.Content, &parts)
		for _, p := range parts {
			switch p.Type {
			case "text":
				if txt := strings.TrimSpace(p.Text); txt != "" {
					add(tlItem{Kind: "text", Text: clipText(txt, 1500)})
				}
			case "tool_use":
				st := stepText(p.Name, p.Input)
				tool, arg, _ := strings.Cut(st, " ")
				add(tlItem{Kind: "step", Tool: tool, Arg: arg, toolID: p.ID})
			}
		}
	case "user":
		var parts []struct {
			Type      string
			ToolUseID string `json:"tool_use_id"`
			IsError   bool   `json:"is_error"`
		}
		json.Unmarshal(e.Message.Content, &parts)
		for _, p := range parts {
			if p.Type != "tool_result" {
				continue
			}
			for i := len(t.digest) - 1; i >= 0 && i >= len(t.digest)-200; i-- {
				if t.digest[i].toolID == p.ToolUseID {
					if p.IsError {
						t.digest[i].OK = &bFalse
					} else {
						t.digest[i].OK = &bTrue
					}
					break
				}
			}
		}
	case "result":
		ok := !e.IsError && (e.Subtype == "" || e.Subtype == "success")
		it := tlItem{Kind: "end", OK: &bTrue}
		if !ok {
			it.OK, it.Text = &bFalse, cmpOr(e.Subtype, "error")
		}
		add(it)
	case "rux_error", "rux_setup_failed":
		add(tlItem{Kind: "error", Text: clipText(e.Text, 500)})
	case "rux_exit":
		if e.Code != 0 {
			add(tlItem{Kind: "error", Text: fmt.Sprintf("the agent exited (%d)", e.Code)})
		}
	case "rux_interrupt":
		add(tlItem{Kind: "end", OK: &bFalse, Text: "stopped"})
	case "rux_agent":
		switch e.Op {
		case "spawn":
			add(tlItem{Kind: "spawn", To: e.Name, AgentID: e.ID, Text: e.Role})
		case "message":
			add(tlItem{Kind: "message", To: e.To, AgentID: e.ID, From: cmpOr(e.From, "you"), Text: clipText(e.Text, 2000)})
		}
	case "rux_result":
		if se.Src == "rux" {
			add(tlItem{Kind: "result", Text: clipText(e.Summary, 1500)})
		}
	case "rux_decision", "rux_decision_answer", "rux_pr":
		// Only rux writes these; a runner's forged one is no decision.
		if se.Src == "rux" {
			kind := map[string]string{"rux_decision": "decision", "rux_decision_answer": "decision_answer", "rux_pr": "pr"}[e.Type]
			add(tlItem{Kind: kind, To: e.Agent, AgentID: e.ID, Text: clipText(e.Text, 600)})
		}
	case "rux_budget":
		add(tlItem{Kind: "budget", Text: clipText(e.Text, 500)})
	}
}

// timeline merges a task's digest with its agents' by time. mode "steps" keeps every step;
// "milestones" (the default) folds each run of one agent's steps into one "steps" item. agent
// keeps one agent's items ("orchestrator" for the task's own). It returns at most limit items,
// the latest ones before before (unix ms; 0 for now), and whether there are earlier ones.
func (s *server) timeline(task *thread, mode, agent string, round int, before int64, limit int) ([]tlEntry, []taskRound, bool) {
	type src struct {
		name string
		t    *thread
	}
	srcs := []src{{orchestratorName, task}}
	var kids []authapi.AgentSummary
	for _, c := range s.childrenOf(task) {
		c.mu.Lock()
		n := cmpOr(c.meta.Name, c.meta.ID)
		kids = append(kids, authapi.AgentSummary{ID: c.meta.ID, Name: n, Created: c.meta.Created.UTC().Format(time.RFC3339Nano)})
		c.mu.Unlock()
		srcs = append(srcs, src{n, c})
	}
	kids = append(kids, s.remoteAgents(context.Background(), task.meta.ID)...)
	rounds := s.roundsOf(task, kids)
	rx := indexRounds(rounds)
	var all []tlEntry
	for i, sr := range srcs {
		if agent != "" && agent != sr.name {
			continue
		}
		sr.t.mu.Lock()
		items := append([]tlItem(nil), sr.t.digestLocked()...)
		id := sr.t.meta.ID
		sr.t.mu.Unlock()
		for _, it := range items {
			// An agent's messages come from the orchestrator (its tool steps show them) or from you
			// (the task's log has a note of each), so the timeline has them once.
			if i > 0 && it.Kind == "user" {
				continue
			}
			if before > 0 && it.TS >= before {
				continue
			}
			e := tlEntry{Agent: sr.name, ThreadID: id, tlItem: it}
			switch {
			case i > 0:
				e.Round = rx.of(id, sr.name)
			case it.Kind == "spawn" || it.Kind == "message":
				e.Round = rx.of(it.AgentID, it.To)
			case it.Kind == "decision" || it.Kind == "decision_answer" || it.Kind == "pr":
				e.Round = latestRound(rounds, it.TS)
			}
			if round > 0 && e.Round != round {
				continue
			}
			all = append(all, e)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].TS < all[j].TS })
	if mode != "steps" {
		// An agent's run of steps goes on, across other agents' news, until it says something else;
		// the folded item moves down to its latest step, so agents working side by side don't
		// shred the timeline into one-step blocks.
		var out []tlEntry
		open := map[string]bool{} // agents with a run of steps open, which is then out's item of theirs
		for _, e := range all {
			if e.Kind != "step" {
				delete(open, e.Agent)
				out = append(out, e)
				continue
			}
			if open[e.Agent] {
				for i := len(out) - 1; i >= 0; i-- {
					if r := out[i]; r.Agent == e.Agent && r.Kind == "steps" {
						r.N++
						r.Tool, r.Arg, r.OK, r.Ev, r.TS = e.Tool, e.Arg, e.OK, e.Ev, e.TS
						out = append(append(out[:i], out[i+1:]...), r)
						break
					}
				}
				continue
			}
			e.Kind, e.N, e.First = "steps", 1, e.TS
			open[e.Agent] = true
			out = append(out, e)
		}
		all = out
	}
	more := false
	if limit > 0 && len(all) > limit {
		all, more = all[len(all)-limit:], true
	}
	return all, rounds, more
}

// handleTimeline is GET /api/threads/{id}/timeline?mode=milestones|steps&agent=NAME&round=N&before=MS&limit=N:
// the task's combined timeline, {"items": [...], "more": bool, "rounds": [...]}. round keeps one
// round's items (rounds.go); rounds are all of the task's.
func (s *server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	q := r.URL.Query()
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit <= 0 {
		limit = 300
	}
	round, _ := strconv.Atoi(q.Get("round"))
	items, rounds, more := s.timeline(t, q.Get("mode"), q.Get("agent"), round, before, min(limit, 2000))
	if items == nil {
		items = []tlEntry{}
	}
	if rounds == nil {
		rounds = []taskRound{}
	}
	writeJSONResp(w, 200, map[string]any{"items": items, "more": more, "rounds": rounds})
}

// ---- direct messages ----

// noteDirectMessage records that the user messaged agent t directly: a note in its task's log
// (not a turn for the orchestrator), and the text for the orchestrator's next news of the agent.
func (s *server) noteDirectMessage(t *thread, text string) {
	t.mu.Lock()
	parent, name, id := t.meta.Parent, t.meta.Name, t.meta.ID
	local := t.meta.ParentAuthority == "" || t.meta.ParentAuthority == s.authName()
	if parent != "" && local {
		t.addDirectNoteLocked(clipText(text, 1000))
	}
	t.mu.Unlock()
	p := s.get(parent)
	if p == nil || !local || bossKind(p.view().Kind) {
		return // a manager's or the lead's thread isn't its agent
	}
	p.event(ruxEv("rux_agent", "op", "message", "from", "you", "to", cmpOr(name, id), "id", id, "text", clipText(text, 4000)))
}

// directNotesTextLocked is the orchestrator's note of what the user told t directly since it last
// heard from t, and forgets them. t.mu is held.
func (t *thread) directNotesTextLocked() string {
	if len(t.directNotes) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nThe user messaged it directly meanwhile:")
	for _, n := range t.directNotes {
		b.WriteString("\n- " + strings.ReplaceAll(n, "\n", " "))
	}
	t.directNotes = nil
	return b.String()
}

// handleAgentsInterrupt is POST /api/threads/{id}/agents/interrupt {"names": [...]}: interrupt
// the turns of the listed agents ("orchestrator" for the task's own), or, with none listed, of the
// task and every agent. It answers with what each one did: interrupted, idle or an error.
func (s *server) handleAgentsInterrupt(w http.ResponseWriter, r *http.Request) {
	task := s.get(r.PathValue("id"))
	if task == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	var req struct{ Names []string }
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req)
	targets := map[string]*thread{}
	if len(req.Names) == 0 {
		targets[orchestratorName] = task
		for _, c := range s.childrenOf(task) {
			targets[cmpOr(c.view().Name, c.meta.ID)] = c
		}
	}
	for _, n := range req.Names {
		if n == orchestratorName {
			targets[n] = task
		} else if c := s.agentOfTask(task, n); c != nil {
			targets[n] = c
		} else {
			httpErr(w, 404, "no agent "+n+" in this task")
			return
		}
	}
	out := map[string]string{}
	for n, t := range targets {
		out[n] = interruptTurn(t)
	}
	writeJSONResp(w, 200, out)
}

// interruptTurn ends t's turn if it's in one: "interrupted", "idle" (nothing to stop), or why not.
func interruptTurn(t *thread) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.meta.Status != "running" {
		return "idle"
	}
	if t.send == nil {
		return "not connected"
	}
	select {
	case t.send <- wireMsg{T: "interrupt"}:
		return "interrupted"
	default:
		return "busy; try again"
	}
}

// ---- wait_agents and report_result ----

// agentState is an agent as wait_agents reports it.
type agentState struct {
	Name    string               `json:"name,omitempty"`  // a task's agent's name
	Title   string               `json:"title,omitempty"` // a manager's or the lead's thread's title
	ID      string               `json:"id"`
	State   string               `json:"state"`  // working, done, needs_input, failed, asleep, removed
	Status  string               `json:"status"` // the thread's status
	Last    string               `json:"last_message,omitempty"`
	Result  *authapi.AgentResult `json:"result,omitempty"`
	Elapsed string               `json:"elapsed,omitempty"`
}

// waitStateLocked is where t stands for wait_agents. t.mu is held.
func (t *thread) waitStateLocked() string {
	m := t.meta
	switch {
	case m.Archived || m.Status == "destroyed" || m.Status == "destroying":
		return "removed"
	case m.Status == "failed" || m.Status == "lost":
		return "failed"
	case t.asked != "":
		return "needs_input"
	case len(t.outbox) > 0 || m.Status == "running" || m.Status == "provisioning" || m.Status == "starting" || m.Status == "waking" || m.Status == "native" || !m.PromptSent:
		return "working" // a message it hasn't taken yet counts: it's about to work
	case asleepStatus(m.Status):
		return "asleep"
	case endsWithQuestion(t.lastText):
		return "needs_input"
	}
	return "done"
}

// waitAgents is wait_agents: for a task, its agents (by name or id); for a project's manager or
// the lead, the threads it started (by thread id), which are threads of their own, not agents.
func (s *server) waitAgents(ctx context.Context, task *thread, names []string, anyOne bool, timeout time.Duration) (string, error) {
	boss := bossKind(task.view().Kind)
	noun := "agent"
	if boss {
		noun = "thread"
	}
	var targets []*thread
	if len(names) == 0 {
		kids := s.childrenOf(task)
		if boss {
			kids = s.startedBy(task)
		}
		for _, c := range kids {
			if v := c.view(); !v.Archived && v.Status != "destroyed" {
				targets = append(targets, c)
			}
		}
		if len(targets) == 0 {
			if boss {
				return "", errors.New("you have no threads to wait for (start_thread starts one; list_threads shows the project's)")
			}
			return "", errors.New("this task has no agents to wait for (start_thread starts one)")
		}
	}
	for _, n := range names {
		var c *thread
		if boss {
			if t := s.get(strings.TrimSpace(n)); t != nil && s.inScope(task, t) {
				c = t
			}
			if c == nil {
				return "", fmt.Errorf("no thread %q you can wait for: use a thread id (list_threads shows them)", n)
			}
		} else if c = s.agentOfTask(task, n); c == nil {
			return "", fmt.Errorf("no agent %q in this task (list_threads shows them)", n)
		}
		targets = append(targets, c)
	}
	start := time.Now()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	timedOut := false
	var states []agentState
	for {
		states = states[:0]
		settled := 0
		for _, c := range targets {
			c.mu.Lock()
			st := agentState{Name: cmpOr(c.meta.Name, c.meta.ID), ID: c.meta.ID, State: c.waitStateLocked(), Status: c.meta.Status, Result: c.meta.Result}
			if boss {
				st.Name, st.Title = "", c.meta.Title
			}
			last := c.lastText
			if last == "" {
				last = c.lastAssistantTextLocked()
			}
			st.Last = clipText(last, 1500)
			st.Elapsed = time.Since(c.meta.Created).Round(time.Second).String()
			c.mu.Unlock()
			if st.State != "working" {
				settled++
			}
			states = append(states, st)
		}
		if settled == len(targets) || anyOne && settled > 0 || timedOut {
			break
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-deadline.C:
			timedOut = true
		case <-tick.C:
		}
	}
	head := fmt.Sprintf("All %d %ss are done or waiting (%s).", len(states), noun, time.Since(start).Round(time.Second))
	switch {
	case timedOut:
		head = fmt.Sprintf("Timed out after %s; some %ss are still working. Call wait_agents again to keep waiting.", timeout, noun)
	case anyOne && len(states) > 1:
		head = fmt.Sprintf("%s is done or waiting (%s).", map[string]string{"agent": "An agent", "thread": "A thread"}[noun], time.Since(start).Round(time.Second))
	}
	b, _ := json.MarshalIndent(states, "", " ")
	tail := "\nread_thread has an agent's full transcript; link one for the user as [name](rux:thread/" + task.meta.ID + "/NAME). task_results shows the results side by side."
	if boss {
		tail = "\nread_thread has a thread's full transcript; link one for the user as [title](rux:thread/ID)."
	}
	return head + " States: done (ended its turn), needs_input (asked something), failed, asleep, removed, working.\n" + string(b) + tail, nil
}

// reportResult records an agent's result on itself, and a note of it in its task's log.
func (s *server) reportResult(t *thread, res authapi.AgentResult) error {
	res.Summary = strings.TrimSpace(res.Summary)
	if res.Summary == "" {
		return errors.New("summary is required")
	}
	res.Summary = clipText(res.Summary, 4000)
	res.Reported = time.Now().UTC().Format(time.RFC3339)
	t.mu.Lock()
	t.meta.Result, t.resultNew = &res, true
	t.saveMeta()
	b, _ := json.Marshal(res)
	ev := map[string]json.RawMessage{}
	json.Unmarshal(b, &ev)
	ev["type"] = json.RawMessage(`"rux_result"`)
	evb, _ := json.Marshal(ev)
	t.appendLocked("rux", 0, evb)
	s.rosterChanged(t)
	parent, name, id := t.meta.Parent, cmpOr(t.meta.Name, t.meta.ID), t.meta.ID
	m := t.meta
	t.mu.Unlock()
	// A task's log notes its agent's result. A manager's or the lead's thread isn't its agent: the
	// result reaches it with the thread's next wake-up ("It reported its result: …").
	if p := s.get(parent); p != nil && !s.isWorker(&m) {
		p.event(ruxEv("rux_agent", "op", "result", "name", name, "id", id, "text", res.Summary))
	}
	return nil
}

// sortAgents orders a task's agents oldest first. Created is RFC 3339, to the millisecond for this
// authority's agents (two can start in the same second; browsers parse milliseconds) and maybe to the second for others', so it's
// compared as a time, not as text; the id breaks exact ties.
func sortAgents(a []authapi.AgentSummary) []authapi.AgentSummary {
	at := func(s string) time.Time { t, _ := time.Parse(time.RFC3339Nano, s); return t }
	sort.SliceStable(a, func(i, j int) bool {
		ti, tj := at(a[i].Created), at(a[j].Created)
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return a[i].ID < a[j].ID
	})
	return a
}

// pinAgentAccount pins the account start_thread asked for, PROVIDER@NAME or NAME for the agent's
// own provider, on top of the accounts it would get anyway (its task's, else the project's).
func (s *server) pinAgentAccount(req *createReq, acct string) error {
	provider, name, ok := strings.Cut(acct, "@")
	if !ok {
		provider, name = "", acct
		switch {
		case req.Provider == "codex", req.Engine != "harness" && s.agentOf(req.Model) == "codex":
			provider = "openai"
		case req.Engine == "harness":
			p, _, err := splitModel(req.Model)
			if err != nil {
				return fmt.Errorf("account %s: say which provider's, as PROVIDER@NAME", acct)
			}
			provider = p
		default:
			provider = "anthropic"
		}
	}
	// An agent may use only the accounts its project grants (and the default): the project's
	// account for the provider, or the one its parent already runs on.
	allowed := []string{rix.DefaultAccount}
	s.mu.Lock()
	if p := s.projects[req.Project]; p != nil && p.Accounts[provider] != "" {
		allowed = append(allowed, p.Accounts[provider])
	}
	s.mu.Unlock()
	if a := req.Accounts[provider]; a != "" && !contains(allowed, a) {
		allowed = append(allowed, a)
	}
	if name != "" && !contains(allowed, name) {
		return fmt.Errorf("account %s: this project's agents can use %s accounts %s only (set the project's accounts to allow another)",
			acct, provider, strings.Join(allowed, ", "))
	}
	got, err := s.validProjectAccounts(map[string]string{provider: name})
	if err != nil {
		return err
	}
	if req.Accounts == nil {
		s.mu.Lock()
		if p := s.projects[req.Project]; p != nil {
			req.Accounts = copyAccounts(p.Accounts)
		}
		s.mu.Unlock()
		if req.Accounts == nil {
			req.Accounts = map[string]string{}
		}
	}
	for k, v := range got {
		if v == "" || v == rix.DefaultAccount {
			delete(req.Accounts, k)
		} else {
			req.Accounts[k] = v
		}
	}
	return nil
}

// budgetText is a budget as read_thread shows it: "$4 · 30m".
func budgetText(b *authapi.Budget) string {
	var parts []string
	if b.USD > 0 {
		parts = append(parts, "$"+strconv.FormatFloat(b.USD, 'f', -1, 64))
	}
	if b.Tokens > 0 {
		parts = append(parts, strconv.FormatInt(b.Tokens, 10)+" tokens")
	}
	if b.Minutes > 0 {
		parts = append(parts, strconv.Itoa(b.Minutes)+"m")
	}
	if b.Turns > 0 {
		parts = append(parts, strconv.Itoa(b.Turns)+" turns")
	}
	return cmpOr(strings.Join(parts, " · "), "none")
}

// engineName is what a thread runs on, as start_thread's engine: claude-code, codex or harness.
func engineName(m *threadMeta) string {
	switch {
	case m.Engine == "harness":
		return "harness"
	case strings.HasPrefix(m.Model, codexEngine):
		return "codex"
	}
	return "claude-code"
}

// addDirectNoteLocked keeps a note for the orchestrator's next news of t: the latest 10.
// Hold t.mu.
func (t *thread) addDirectNoteLocked(note string) {
	t.directNotes = append(t.directNotes, note)
	if len(t.directNotes) > 10 {
		t.directNotes = append([]string(nil), t.directNotes[len(t.directNotes)-10:]...)
	}
}
