package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/rex-agents/r-x/internal/rux/quorum"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// PackSource is where /api/pack, /api/pack/stream and /api/threads?authority= get the pack's
// state. The authority ships localPack, a pack of one (leader = self, term 0, vault host =
// self) built from this authority's own threads. The quorum replaces it with the pack-wide
// view when this authority is the leader (or a proxy to the leader on a member) by calling
// SetPackSource. Implementations must be safe for concurrent use.
type PackSource interface {
	// Pack is the current snapshot.
	Pack(ctx context.Context) (authapi.Pack, error)
	// Subscribe streams live events (pack.delta, thread.event, thread.status) until ctx ends.
	// The channel is closed when the subscription ends. Slow readers may miss events.
	Subscribe(ctx context.Context) (<-chan authapi.PackEvent, error)
	// Threads lists the threads of one authority ("" for every authority in the pack).
	Threads(ctx context.Context, authority string) ([]authapi.ThreadSummary, error)
}

// A pack-wide PackSource (the quorum's) must keep the per-thread endpoints working for threads on
// other authorities: GET /api/threads/{id}/events, /events/page and /subagents/{sub}/events[/page]
// are plain /api requests, so the leader proxies them to the authority that owns the thread (found
// from ThreadSummary.authority) and streams the reply through unchanged.

// SetPackSource swaps in another pack view, such as the quorum's.
func (s *server) SetPackSource(p PackSource) {
	s.packMu.Lock()
	s.pack = p
	s.packMu.Unlock()
}

func (s *server) packSource() PackSource {
	s.packMu.Lock()
	defer s.packMu.Unlock()
	if s.pack != nil { // set by SetPackSource
		return s.pack
	}
	if s.node != nil && s.node.InPack() {
		if s.packAdapter == nil {
			s.packAdapter = &quorumPack{s: s, PackAdapter: quorum.NewPackAdapter(s.node)}
		}
		return s.packAdapter
	}
	if s.packLocal == nil {
		s.packLocal = &localPack{s: s}
	}
	return s.packLocal
}

// packHub fans events of this authority's threads out to subscribers.
type packHub struct {
	mu   sync.Mutex
	subs map[chan authapi.PackEvent]struct{}
}

func (h *packHub) subscribe() (chan authapi.PackEvent, func()) {
	ch := make(chan authapi.PackEvent, 256)
	h.mu.Lock()
	if h.subs == nil {
		h.subs = map[chan authapi.PackEvent]struct{}{}
	}
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		if _, ok := h.subs[ch]; ok {
			delete(h.subs, ch)
			close(ch)
		}
		h.mu.Unlock()
	}
}

func (h *packHub) active() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs) > 0
}

func (h *packHub) publish(ev authapi.PackEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- ev:
		default: // slow client: drop; it resyncs on the next snapshot
		}
	}
}

// localPack is the PackSource of an authority outside a quorum.
type localPack struct{ s *server }

func (p *localPack) Pack(ctx context.Context) (authapi.Pack, error) {
	return p.s.localPackView(), nil
}

func (p *localPack) Threads(ctx context.Context, authority string) ([]authapi.ThreadSummary, error) {
	if authority != "" && authority != p.s.authName() {
		return []authapi.ThreadSummary{}, nil
	}
	return p.s.threadSummaries(), nil
}

func (p *localPack) Subscribe(ctx context.Context) (<-chan authapi.PackEvent, error) {
	in, cancel := p.s.hub.subscribe()
	out := make(chan authapi.PackEvent, 256)
	go func() {
		defer close(out)
		defer cancel()
		tick := time.NewTicker(3 * time.Second)
		defer tick.Stop()
		var last []byte
		cw, stopCW := p.s.clients.watch()
		defer stopCW()
		lastClients := clientKey(p.s.clients.list())
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-in:
				if !ok {
					return
				}
				select {
				case out <- ev:
				default:
				}
			case <-cw:
				cs := p.s.clients.list()
				if k := clientKey(cs); k != lastClients {
					lastClients = k
					select {
					case out <- authapi.PackEvent{Type: authapi.EventPackClients, Data: cs}:
					default:
					}
				}
			case <-tick.C:
				info := p.s.localAuthority()
				info.Threads = nil
				b, _ := json.Marshal(info)
				if bytes.Equal(b, last) {
					continue
				}
				last = b
				select {
				case out <- authapi.PackEvent{Type: authapi.EventPackDelta, Data: info}:
				default:
				}
			}
		}
	}()
	return out, nil
}

// authName is this authority's name in the pack: ~/.rux/authority.json "name", else the host name.
func (s *server) authName() string {
	if n := s.personaName(); n != "" {
		return n
	}
	h, _ := os.Hostname()
	if i := strings.IndexByte(h, '.'); i > 0 {
		h = h[:i]
	}
	if h == "" {
		h = "local"
	}
	return h
}

// localHost reads this machine's OS, CPUs, memory and load, and counts guest slots.
func (s *server) localHost() authapi.HostInfo {
	h := authapi.HostInfo{OS: runtime.GOOS, CPUs: runtime.NumCPU()}
	switch runtime.GOOS {
	case "linux":
		if b, err := os.ReadFile("/proc/meminfo"); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if f := strings.Fields(line); len(f) >= 2 && f[0] == "MemTotal:" {
					kb, _ := strconv.ParseUint(f[1], 10, 64)
					h.Mem = kb << 10
				}
			}
		}
		if b, err := os.ReadFile("/proc/meminfo"); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if f := strings.Fields(line); len(f) >= 2 && f[0] == "MemAvailable:" {
					kb, _ := strconv.ParseUint(f[1], 10, 64)
					if h.Mem > kb<<10 {
						h.MemUsed = h.Mem - kb<<10
					}
				}
			}
		}
		if b, err := os.ReadFile("/proc/loadavg"); err == nil {
			if f := strings.Fields(string(b)); len(f) > 0 {
				h.Load, _ = strconv.ParseFloat(f[0], 64)
			}
		}
	default:
		oh := hostInfo()
		if oh.CPUs > 0 {
			h.CPUs = oh.CPUs
		}
		h.Mem = uint64(max(oh.MemBytes, 0))
		h.MemUsed = darwinMemUsed()
		if len(oh.Load) > 0 {
			h.Load = oh.Load[0]
		}
	}
	h.Disk, h.DiskFree = hostDiskSpace()
	// One guest per CPU, and per 4 GiB of memory (slotMem, the default guest size).
	h.GuestsMax = h.CPUs
	if h.Mem > 0 {
		h.GuestsMax = min(h.GuestsMax, int(h.Mem/slotMem))
	}
	h.GuestsMax = max(h.GuestsMax, 1)
	h.Caps = s.capKinds()
	h.Update = s.updateStatus()
	h.GuestsUsed = s.guestsUsed()
	return h
}

// guestsUsed counts the guest slots in use on this host: the guests that are running, not the
// threads that name one. A thread's guest holds one slot, or one per 4 GiB of memory for a bigger
// one (a 12G Xcode guest holds three), since a slot stands for memory, when rox ls lists it as
// running, or while the thread is starting or waking it (rox may not list it yet). An idle or
// asleep thread whose guest is stopped, or whose guest was removed or never came back, holds
// none: counting every thread with a guest name filled a pack's slots with guests that weren't
// there. A guest shared by a task's agents counts once. Running rox guests no thread here uses
// (spares, sub-agents' guests, ones made with rox directly) take the host's room too, a slot
// each. Guests on another machine (Fly, Railway, Proxmox) take none. The rox list is the cached
// one, so a report never waits on rox ls; until rox ls has answered once, a thread counts unless
// it's asleep or gone.
func (s *server) guestsUsed() int {
	var gs []roxGuest
	known := true
	if s.guestLister != nil {
		gs = s.guestLister()
	} else {
		gs, known = cachedRoxGuestsKnown()
	}
	listed := make(map[string]roxGuest, len(gs))
	for _, g := range gs {
		listed[g.Name] = g
	}
	s.mu.Lock()
	ts := make([]*thread, 0, len(s.threads))
	for _, t := range s.threads {
		ts = append(ts, t)
	}
	s.mu.Unlock()
	slots := map[string]int{} // guest name -> the slots it holds
	owned := map[string]bool{}
	for _, t := range ts {
		t.mu.Lock()
		guest, backend, status, memory, runtime := t.meta.Guest, t.meta.Backend, t.meta.Status, t.meta.Memory, t.meta.Runtime
		t.mu.Unlock()
		if guest == "" || backend == "local" || remoteRuntime(runtime) { // Fly, Railway and Proxmox guests use another machine's room
			continue
		}
		owned[guest] = true
		g, ok := listed[guest]
		if ok && remoteRuntime(g.Backend) {
			continue
		}
		var use bool
		switch {
		case threadStarting(status):
			use = true
		case known:
			use = ok && guestRunning(g.Phase)
		default: // rox ls hasn't answered: count what may be running
			use = !threadDormant(status)
		}
		if use {
			slots[guest] = max(slots[guest], slotsFor(memoryBytes(memory)))
		}
	}
	for _, g := range gs {
		if !owned[g.Name] && !remoteRuntime(g.Backend) && guestRunning(g.Phase) {
			slots[g.Name] = max(slots[g.Name], 1)
		}
	}
	n := 0
	for _, k := range slots {
		n += k
	}
	return n
}

// threadStarting is a thread status while its guest is being made or started.
func threadStarting(status string) bool {
	return status == "provisioning" || status == "starting" || status == "waking"
}

// threadDormant is a thread status whose guest isn't running: asleep, or gone.
func threadDormant(status string) bool {
	switch status {
	case "asleep", "sleeping", "failed", "lost", "destroying", "destroyed":
		return true
	}
	return false
}

// guestRunning reports whether a guest in rox ls takes the host's room: anything but stopped or
// failed. A phase rox doesn't report (an older rox) counts as running.
func guestRunning(phase string) bool {
	return !guestStopped(phase) && phase != "failed"
}

func (s *server) localAuthority() authapi.AuthorityInfo {
	return authapi.AuthorityInfo{
		Name: s.authName(), URL: s.selfURL, Status: "up", Host: s.localHost(), Local: true, Started: s.started.UTC().Format(time.RFC3339),
		Threads: s.threadSummaries(),
		Guests:  s.localGuests(),
		Nodes:   s.localNodes(),
	}
}

func (s *server) localPackView() authapi.Pack {
	name := s.authName()
	a := s.localAuthority()
	return authapi.Pack{
		Leader: name, Term: 0, VaultHost: name, VaultOK: true,
		Authorities: []authapi.AuthorityInfo{a}, Clients: s.clients.list(), Nodes: authapi.MergeNodes([]authapi.AuthorityInfo{a}),
	}
}

// threadSummaries lists every thread, newest first: a task with its agents, a manager or the lead
// with the threads it started (StartedThreads; they're threads of their own, not its agents).
func (s *server) threadSummaries() []authapi.ThreadSummary {
	s.mu.Lock()
	ts := make([]*thread, 0, len(s.threads))
	for _, t := range s.threads {
		ts = append(ts, t)
	}
	s.mu.Unlock()
	metas := make([]threadMeta, len(ts))
	costs := make([]threadCost, len(ts))
	ags := make([]authapi.AgentSummary, len(ts))
	lasts := make([]string, len(ts))
	now := time.Now()
	for i, t := range ts {
		t.mu.Lock()
		metas[i], costs[i], ags[i], lasts[i] = t.meta, t.costsLocked(now), s.agentSummaryLocked(t), t.lastSnip
		t.mu.Unlock()
	}
	children := map[string][]authapi.SubAgentSummary{}
	agents := map[string][]authapi.AgentSummary{}
	workers := map[string]bool{}
	for i, m := range metas {
		if m.Parent != "" && (m.ParentAuthority == "" || m.ParentAuthority == s.authName()) {
			children[m.Parent] = append(children[m.Parent], authapi.SubAgentSummary{ID: m.ID, Name: m.Title, Status: m.Status, Guest: m.Guest, Authority: s.authName()})
			if s.isWorker(&metas[i]) {
				workers[m.ID] = true // a manager's or the lead's thread: no agent of it
			} else {
				agents[m.Parent] = append(agents[m.Parent], ags[i])
			}
		}
	}
	out := make([]authapi.ThreadSummary, len(metas))
	order := make([]int, len(metas))
	for i := range metas {
		order[i] = i
	}
	sort.Slice(order, func(a, b int) bool { return metas[order[a]].Updated.After(metas[order[b]].Updated) })
	for n, i := range order {
		out[n] = s.summarize(metas[i], costs[i], children[metas[i].ID])
		out[n].Step, out[n].Tokens, out[n].Agents = ags[i].Step, ags[i].Tokens, sortAgents(agents[metas[i].ID])
		out[n].NeedsInput, out[n].Last = ags[i].NeedsInput, lasts[i]
		out[n].Worker = workers[metas[i].ID] || s.isWorker(&metas[i]) // its starter may be on another authority
		s.labelRounds(ts[i], out[n].Agents)
		s.addSpend(ts[i], &out[n], ags[i])
	}
	return out
}

func (s *server) summarize(m threadMeta, cost threadCost, subs []authapi.SubAgentSummary) authapi.ThreadSummary {
	if subs == nil {
		subs = []authapi.SubAgentSummary{}
	}
	parentAuth := ""
	if m.Parent != "" {
		parentAuth = cmpOr(m.ParentAuthority, s.authName())
	}
	status := m.Status
	if m.Archived {
		status = "archived"
	}
	var started []authapi.SubAgentSummary
	if bossKind(m.Kind) && len(subs) > 0 {
		// A manager's or the lead's threads are threads of their own; subagents keeps them for
		// one release, for clients that read them from there.
		started = subs
	}
	return authapi.ThreadSummary{
		StartedThreads: started, StartedBy: m.Parent, StartedByAuthority: parentAuth, Worker: m.Worker,
		ID: m.ID, Project: m.Project, Title: m.Title, Status: status, Archived: m.Archived,
		Authority: s.authName(), Guest: m.Guest, Placement: authapi.Placement{Local: m.Backend == "local", Authority: s.authName()},
		SubAgents: subs, Cost: cost.Total, CostToday: cost.Today, CostWeek: cost.Week, Updated: m.Updated.UTC().Format(time.RFC3339),
		Parent: m.Parent, ParentAuthority: parentAuth, Kind: publicKind(&m), Created: m.Created.UTC().Format(time.RFC3339),
		ZoneFlag: s.zoneFlagOf(&m), CPUs: m.CPUs, Memory: m.Memory, Branch: m.Branch, Model: m.Model, Effort: m.Effort, Engine: m.Engine,
		Provider: s.threadProvider(&m), Account: s.threadAccount(&m), Name: m.Name, Role: m.Role, Budget: m.Budget, Result: m.Result, Decision: m.Decision, PR: m.PR,
	}
}

// lastSnippet is an agent's latest message as ThreadSummary.Last shows it: one line, without
// markdown furniture or code blocks, secrets masked (as a push notification's body), clipped.
func lastSnippet(text string) string {
	return clipText(pushBody(text), authapi.LastSnippetMax)
}

// summaryOf summarizes one thread.
func (s *server) summaryOf(t *thread) authapi.ThreadSummary {
	t.mu.Lock()
	m, cost, self, health, last := t.meta, t.costsLocked(time.Now()), s.agentSummaryLocked(t), t.healthLocked(), t.lastSnip
	t.mu.Unlock()
	var subs []authapi.SubAgentSummary
	var agents []authapi.AgentSummary
	s.mu.Lock()
	for _, c := range s.threads {
		if c == t {
			continue
		}
		c.mu.Lock()
		if c.meta.Parent == m.ID && (c.meta.ParentAuthority == "" || c.meta.ParentAuthority == s.authName()) {
			subs = append(subs, authapi.SubAgentSummary{ID: c.meta.ID, Name: c.meta.Title, Status: c.meta.Status, Guest: c.meta.Guest, Authority: s.authName()})
			if !bossKind(m.Kind) && !c.meta.Worker {
				agents = append(agents, s.agentSummaryLocked(c)) // a task's agent
			}
		}
		c.mu.Unlock()
	}
	s.mu.Unlock()
	sum := s.summarize(m, cost, subs)
	sum.Worker = s.isWorker(&m)
	sum.Step, sum.Tokens, sum.Agents, sum.Health = self.Step, self.Tokens, sortAgents(agents), health
	sum.NeedsInput, sum.Last = self.NeedsInput, last
	s.addSpend(t, &sum, self)
	return sum
}

// attach wires a thread's events and status changes into the pack stream.
func (s *server) attach(t *thread) {
	t.mu.Lock()
	id := t.meta.ID
	rkey := s.rosterKeyLocked(t)
	t.onEvent = func(line []byte) {
		s.pushObserve(t, line) // needs input, finished, errored: Web Push (push.go)
		// Rosters (task.go): only what a roster shows, coalesced; and the task pages watching.
		if k := s.rosterKeyLocked(t); k != rkey {
			rkey = k
			s.rosterChanged(t)
		} else {
			s.taskPoke(id)
			if t.meta.Parent != "" {
				s.taskPoke(t.meta.Parent)
			}
		}
		if !s.hub.active() {
			return
		}
		s.hub.publish(authapi.PackEvent{Type: authapi.EventThreadEvent, Data: authapi.ThreadEvent{
			Thread: id, Authority: s.authName(), Event: json.RawMessage(line)}})
	}
	t.onStatus = func() {
		go s.checkPastLead(t) // an earlier day's lead sleeps once its workers are done (leadsleep.go)
		if !s.hub.active() {
			return
		}
		go func() { // the caller holds t.mu, which summaryOf takes
			s.hub.publish(authapi.PackEvent{Type: authapi.EventThreadStatus, Data: s.summaryOf(t)})
		}()
	}
	t.mu.Unlock()
}

// ---- HTTP ----

func (s *server) handlePack(w http.ResponseWriter, r *http.Request) {
	p, err := s.packSource().Pack(r.Context())
	if err != nil {
		httpErr(w, 502, err.Error())
		return
	}
	writeJSONResp(w, 200, p)
}

// handlePackStream is the SSE feed: a `pack` snapshot, then `pack.delta`, `thread.event` and
// `thread.status`. Each SSE event's name is its type and its data is the PackEvent envelope.
func (s *server) handlePackStream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		httpErr(w, 500, "streaming unsupported")
		return
	}
	id, gone := s.clients.add(s.clientOf(r))
	defer gone()
	monitorWatchers.Add(1) // the pack view shows guest CPU and memory
	defer monitorWatchers.Add(-1)
	s.clientsChanged()
	defer s.clientsChanged()
	src := s.packSource()
	ch, err := src.Subscribe(r.Context())
	if err != nil {
		httpErr(w, 502, err.Error())
		return
	}
	snap, err := src.Pack(r.Context())
	if err != nil {
		httpErr(w, 502, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	send := func(ev authapi.PackEvent) {
		b, _ := json.Marshal(ev)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, b)
		fl.Flush()
	}
	send(authapi.PackEvent{Type: authapi.EventPack, Data: snap})
	keep := time.NewTicker(20 * time.Second)
	defer keep.Stop()
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return
			}
			send(ev)
		case <-keep.C:
			s.clients.touch(id)
			fmt.Fprint(w, ": keepalive\n\n")
			fl.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

// threadView is a thread in GET /api/threads: the web app's fields plus the pack fields.
type threadView struct {
	threadMeta
	Authority string                    `json:"authority"`
	Placement authapi.Placement         `json:"placement"`
	SubAgents []authapi.SubAgentSummary `json:"subagents"` // as ThreadSummary.SubAgents (deprecated for a manager or the lead)
	// StartedThreads, StartedBy and StartedByAuthority are as ThreadSummary's: a manager's or the
	// lead's threads, and the thread that started this one (Parent, which stays for one release).
	StartedThreads     []authapi.SubAgentSummary `json:"started_threads,omitempty"`
	StartedBy          string                    `json:"started_by,omitempty"`
	StartedByAuthority string                    `json:"started_by_authority,omitempty"`
	Cost               float64                   `json:"cost"`
	Provider           string                    `json:"provider,omitempty"` // the proxy provider its model uses
	Account            string                    `json:"account,omitempty"`  // the named account its model uses, "" for the default
	Agents             []authapi.AgentSummary    `json:"agents,omitempty"`   // a task's agents (task.go)
	Step               string                    `json:"step,omitempty"`
	Tokens             int64                     `json:"tokens,omitempty"`
	Health             *authapi.ThreadHealth     `json:"health,omitempty"` // storage.go
	// Usage is its own model use as the proxy metered it; Spend its total with the threads it
	// started (a task's agents, a manager's workers), against its limit (metering.go).
	Usage *authapi.Usage     `json:"usage,omitempty"`
	Spend *authapi.TaskSpend `json:"spend,omitempty"`
	// NeedsInput and Last are authapi.ThreadSummary's: the daily brief's "Needs you" and snippet.
	NeedsInput bool   `json:"needs_input,omitempty"`
	Last       string `json:"last,omitempty"`
}

func (s *server) viewOf(t *thread) threadView {
	sum := s.summaryOf(t)
	sum.SubAgents = append(sum.SubAgents, s.remoteChildren(context.Background())[sum.ID]...)
	sum.Agents = sortAgents(append(sum.Agents, s.remoteAgents(context.Background(), sum.ID)...))
	s.labelRounds(t, sum.Agents)
	m := t.view()
	m.ZoneFlag, m.Worker = sum.ZoneFlag, sum.Worker
	if bossKind(m.Kind) {
		sum.StartedThreads = sum.SubAgents
	}
	return threadView{threadMeta: m, Authority: sum.Authority, Placement: sum.Placement, SubAgents: sum.SubAgents, Cost: sum.Cost, Provider: sum.Provider, Account: sum.Account,
		Agents: sum.Agents, Step: sum.Step, Tokens: sum.Tokens, Health: sum.Health, Usage: sum.Usage, Spend: sum.Spend,
		NeedsInput: sum.NeedsInput, Last: sum.Last,
		StartedThreads: sum.StartedThreads, StartedBy: sum.StartedBy, StartedByAuthority: sum.StartedByAuthority}
}

// subAgent serves a thread's sub-agent through one of the thread handlers: the sub-agent must
// have been started by the thread in the URL.
func (s *server) subAgent(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		child := s.get(r.PathValue("sub"))
		if child == nil {
			// A sub-agent on another authority: its owner serves it.
			parent := s.get(r.PathValue("id"))
			if parent != nil {
				if owner := s.remoteChild(r.Context(), parent, r.PathValue("sub")); owner != "" {
					r2 := r.Clone(r.Context())
					r2.URL.Path = "/api/threads/" + r.PathValue("sub") + strings.TrimPrefix(r.URL.Path, "/api/threads/"+r.PathValue("id")+"/subagents/"+r.PathValue("sub"))
					s.proxyTo(owner, w, r2)
					return
				}
			}
			httpErr(w, 404, "no such sub-agent")
			return
		}
		child.mu.Lock()
		parent := child.meta.Parent
		child.mu.Unlock()
		if parent == "" || parent != r.PathValue("id") {
			httpErr(w, 404, "no such sub-agent")
			return
		}
		r.SetPathValue("id", child.meta.ID)
		h(w, r)
	}
}

// clientsChanged makes a member tell the leader about its clients now.
func (s *server) clientsChanged() {
	if s.node != nil && s.node.InPack() {
		s.node.NotifyChange()
	}
}

// darwinMemUsed is the memory macOS counts as used (what Activity Monitor calls "memory used":
// app, wired and compressed pages), from vm_stat. 0 if it can't tell.
func darwinMemUsed() uint64 {
	out, err := exec.Command("vm_stat").Output()
	if err != nil {
		return 0
	}
	page := uint64(4096)
	if m := regexp.MustCompile(`page size of (\d+) bytes`).FindSubmatch(out); m != nil {
		page, _ = strconv.ParseUint(string(m[1]), 10, 64)
	}
	pages := map[string]uint64{}
	for _, line := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(v), "."), 10, 64)
		if err == nil {
			pages[strings.TrimSpace(k)] = n
		}
	}
	app := pages["Anonymous pages"] - min(pages["Pages purgeable"], pages["Anonymous pages"])
	return (app + pages["Pages wired down"] + pages["Pages occupied by compressor"]) * page
}

// slotMem is the memory a guest slot stands for: the default guest size.
const slotMem = 4 << 30

// slotsFor is the slots a guest of mem bytes holds: one, or one per slotMem, rounded up.
func slotsFor(mem uint64) int {
	return max(1, int((mem+slotMem-1)/slotMem))
}
