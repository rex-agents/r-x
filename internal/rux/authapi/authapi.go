// Package authapi holds the wire types shared by the rux authority HTTP API
// and its clients (the authority TUI and the web app). JSON tags are the wire
// format; the web app mirrors them. See docs/rux/authority.md.
package authapi

import "fmt"

// Pack is the GET /api/pack response: the leader's view of every authority.
type Pack struct {
	Leader      string          `json:"leader"`
	Term        uint64          `json:"term"`
	VaultHost   string          `json:"vault_host"`
	VaultOK     bool            `json:"vault_ok"`
	Degraded    bool            `json:"degraded,omitempty"` // local view served because no leader is reachable
	Authorities []AuthorityInfo `json:"authorities"`
	// Clients are the UIs connected to the pack right now (live GET /api/pack/stream connections).
	Clients []ClientInfo `json:"clients"`
	// Nodes are the Proxmox VE nodes the authorities reach, one per node (MergeNodes of the
	// authorities' Nodes); absent when none does, or from an authority older than nodes.
	Nodes []NodeInfo `json:"nodes,omitempty"`
}

// ClientInfo is a UI connected to the pack.
type ClientInfo struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`      // "tui" or "web"
	Device    string `json:"device"`    // machine or device name
	Authority string `json:"authority"` // the authority it connected through
	Since     string `json:"since"`     // RFC 3339
	LastSeen  string `json:"last_seen"` // RFC 3339
}

// GuestInfo is a rox guest on an authority's host.
type GuestInfo struct {
	Name     string  `json:"name"`
	Phase    string  `json:"phase"`             // running, stopped, starting, ...
	Backend  string  `json:"backend,omitempty"` // container, linux, macos, fly, railway
	CPU      float64 `json:"cpu"`               // percent of one CPU
	MemBytes int64   `json:"mem_bytes"`
	MemLimit int64   `json:"mem_limit,omitempty"`
	Thread   string  `json:"thread,omitempty"` // the thread ID using it
	// Agents are the task's agents sharing it (#53 phase 3), by thread ID.
	Agents []string `json:"agents,omitempty"`
	// Exposed are the guest's ports the host's Tailscale serves: rox serve (tailnet) and rox funnel (public).
	Exposed []Exposure `json:"exposed,omitempty"`
}

// Exposure is a guest port that the host's Tailscale serves at URL: guest port Port, at HTTPS port
// HTTPS and Path of the host's tailnet name. Access is "tailnet" (rox serve) or "public" (rox funnel).
type Exposure struct {
	Port   int    `json:"port"`
	HTTPS  int    `json:"https"`
	Path   string `json:"path,omitempty"`
	URL    string `json:"url"`
	Access string `json:"access"`
}

// Ports is the exposure as internal:external, with the path when it isn't /: 3000:8443/app.
func (e Exposure) Ports() string {
	s := fmt.Sprintf("%d:%d", e.Port, e.HTTPS)
	if e.Path != "" && e.Path != "/" {
		s += e.Path
	}
	return s
}

// AuthorityInfo is one authority in the pack.
type AuthorityInfo struct {
	Name    string          `json:"name"`
	URL     string          `json:"url"`
	Status  string          `json:"status"` // "up", "down", "joining"
	Host    HostInfo        `json:"host"`
	Local   bool            `json:"local"`             // the authority answering the request
	Started string          `json:"started,omitempty"` // RFC 3339 time the authority started, for uptime
	Threads []ThreadSummary `json:"threads,omitempty"`
	Guests  []GuestInfo     `json:"guests,omitempty"` // rox guests on this host
	// Nodes are the Proxmox VE nodes this authority's rox config points at, as it last read them
	// (Via is just this authority). Pack.Nodes is them merged across the pack.
	Nodes []NodeInfo `json:"nodes,omitempty"`
}

// HostInfo describes the machine an authority runs on.
type HostInfo struct {
	OS         string  `json:"os"`
	CPUs       int     `json:"cpus"`
	Mem        uint64  `json:"mem"`                 // total bytes
	MemUsed    uint64  `json:"mem_used,omitempty"`  // bytes in use, where the host reports it
	Disk       uint64  `json:"disk,omitempty"`      // the size of the volume guests live on, bytes
	DiskFree   uint64  `json:"disk_free,omitempty"` // bytes free there
	Load       float64 `json:"load"`
	GuestsMax  int     `json:"guests_max"`
	GuestsUsed int     `json:"guests_used"`
	// Caps is the kinds of guest the authority can run (macos, macos:xcode, linux, container:apple, container:docker,
	// container:podman, fly, railway, host), from its latest check; absent before the first.
	Caps []string `json:"caps,omitempty"`
	// Update is the authority's version and whether a newer r-x release is out; absent from an
	// authority older than update checks.
	Update *UpdateStatus `json:"update,omitempty"`
}

// Host disk levels (DiskLevel): under 5 GB or 5% free is a warning; under 1 GB is critical,
// and the authority refuses new guests and threads until there's more space.
const (
	DiskWarn     = "warn"
	DiskCritical = "critical"
)

// DiskLevel is "", DiskWarn or DiskCritical for a volume of total bytes with free bytes free.
func DiskLevel(total, free uint64) string {
	switch {
	case total == 0:
		return ""
	case free < 1<<30:
		return DiskCritical
	case free < 5<<30 || free*20 < total:
		return DiskWarn
	}
	return ""
}

// UpdateStatus is GET /api/update, and HostInfo.Update: the r-x release an authority runs
// (rux, rox, rix and rox-rex ship together), the latest one, and how to update to it.
type UpdateStatus struct {
	Current   string `json:"current"`            // the running version, such as v0.9.0, or "development"
	Latest    string `json:"latest,omitempty"`   // the latest release, from the last check
	Available bool   `json:"available"`          // Latest is newer than Current
	Method    string `json:"method"`             // how it was installed: homebrew, archive or dev
	Command   string `json:"command,omitempty"`  // the command that updates it, on its host, when Available
	URL       string `json:"url,omitempty"`      // Latest's release notes
	Checked   string `json:"checked,omitempty"`  // RFC 3339 time GitHub last answered
	Error     string `json:"error,omitempty"`    // why the last check failed (offline, rate limit)
	Disabled  bool   `json:"disabled,omitempty"` // checks are off here (RUX_NO_UPDATE_CHECK, or update_check: false)
}

// Capabilities is GET /api/capabilities: what an authority can run, and why not the rest.
type Capabilities struct {
	Authority string            `json:"authority"`
	Kinds     []string          `json:"kinds"`
	Missing   map[string]string `json:"missing"`            // kind → why it isn't available
	Checked   string            `json:"checked,omitempty"`  // RFC 3339; empty before the first check
	Checking  bool              `json:"checking,omitempty"` // a check is running
}

// Placement says where a thread or sub-agent runs.
type Placement struct {
	Local     bool   `json:"local,omitempty"`     // on the host, not in a guest
	Authority string `json:"authority,omitempty"` // pin to this authority
}

// SubAgentSummary is a thread another thread started, in brief: a task's agent (ThreadSummary.SubAgents),
// or a manager's or the lead's thread (ThreadSummary.StartedThreads).
type SubAgentSummary struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Status string `json:"status"`
	Guest  string `json:"guest,omitempty"`
	// Authority is where the sub-agent runs; it can differ from its parent's.
	Authority string `json:"authority,omitempty"`
}

// Budget is what an agent (or a task) may spend. The model proxy enforces USD (against the
// estimated cost it meters) and Tokens: at 80% the user is told, at 100% the agent's further model
// calls are refused (spend.go). Minutes and Turns are shown, not enforced.
type Budget struct {
	USD     float64 `json:"usd,omitempty"`
	Tokens  int64   `json:"tokens,omitempty"`
	Minutes int     `json:"minutes,omitempty"`
	Turns   int     `json:"turns,omitempty"`
}

// Tokens are model tokens by kind, as the model proxy metered them from the providers' responses.
// Input excludes cached input (OpenAI's prompt_tokens include it; the proxy splits it out);
// Output includes reasoning, and Reasoning says how much of it was, where the provider reports it.
type Tokens struct {
	Input      int64 `json:"input,omitempty"`
	Output     int64 `json:"output,omitempty"`
	CacheRead  int64 `json:"cache_read,omitempty"`
	CacheWrite int64 `json:"cache_write,omitempty"`
	Reasoning  int64 `json:"reasoning,omitempty"`
}

// Total is every token billed: input, output and cache reads and writes (reasoning is in output).
func (t Tokens) Total() int64 { return t.Input + t.Output + t.CacheRead + t.CacheWrite }

// Add adds o to t.
func (t *Tokens) Add(o Tokens) {
	t.Input += o.Input
	t.Output += o.Output
	t.CacheRead += o.CacheRead
	t.CacheWrite += o.CacheWrite
	t.Reasoning += o.Reasoning
}

// Plans: how an account pays for its model calls, from the credential the proxy used.
const (
	PlanAPI          = "api"          // an API key: the estimate is what the provider bills (at list prices)
	PlanSubscription = "subscription" // a Claude subscription: covered by the plan; the estimate is what it would cost on the API
	PlanChatGPT      = "chatgpt"      // a ChatGPT sign-in (Codex): likewise covered by the plan
	PlanNone         = "none"         // no key (a local or keyless provider)
)

// Quota is one rate-limit or plan-quota window a provider reported in its response headers
// (Anthropic's anthropic-ratelimit-*, OpenAI's x-ratelimit-*, the ChatGPT backend's x-codex-*).
type Quota struct {
	Name      string  `json:"name"`                // requests, tokens, input-tokens, output-tokens, 5h, 7d, …
	Limit     int64   `json:"limit,omitempty"`     // when the provider gives counts
	Remaining int64   `json:"remaining,omitempty"` // likewise
	UsedPct   float64 `json:"used_pct,omitempty"`  // percent of the window used, when it gives a share instead
	Reset     string  `json:"reset,omitempty"`     // RFC 3339
	Status    string  `json:"status,omitempty"`    // e.g. allowed, allowed_warning, rejected
}

// ModelUsage is one model's share of a thread's metered use.
type ModelUsage struct {
	Provider string  `json:"provider"`
	Model    string  `json:"model"`
	Tokens   Tokens  `json:"tokens"`
	USD      float64 `json:"usd"`
	Requests int64   `json:"requests"`
	Priced   bool    `json:"priced"` // the price table knows the model; otherwise USD is 0 and only tokens count
}

// Usage is a thread's model use as the authority's model proxy metered it: every request the
// thread's engine made through the proxy, whatever the engine.
type Usage struct {
	Tokens   Tokens  `json:"tokens"`
	Requests int64   `json:"requests"`
	USD      float64 `json:"usd"`                 // estimated at list prices (spend.PriceTable); "est." in the UI
	USDToday float64 `json:"usd_today,omitempty"` // the same, today (the authority's local day)
	USDWeek  float64 `json:"usd_week,omitempty"`  // the last 7 days, today included
	// Unpriced counts tokens of models the price table doesn't know: they're in Tokens, not in USD.
	Unpriced int64 `json:"unpriced,omitempty"`
	// Plan is how the account it ran on pays: PlanAPI (billed), PlanSubscription or PlanChatGPT
	// (covered by the plan; USD is what it would cost on the API), PlanNone.
	Plan string `json:"plan,omitempty"`
	// EngineUSD is the cost the engine itself reported (Claude Code's total_cost_usd), for
	// comparison; the proxy's estimate is the one rux uses.
	EngineUSD float64      `json:"engine_usd,omitempty"`
	Models    []ModelUsage `json:"models,omitempty"`
	// Quota is the account's rate-limit or plan windows, from the latest response headers.
	Quota []Quota `json:"quota,omitempty"`
	// BudgetPct is the share of its budget (the tighter of USD and tokens) used, 0 without one;
	// Blocked is set once a budget (its own or its task's) is reached and the proxy refuses its calls.
	BudgetPct  float64 `json:"budget_pct,omitempty"`
	Blocked    bool    `json:"blocked,omitempty"`
	PriceTable string  `json:"price_table,omitempty"` // the price table's version
}

// TaskSpend is a task's total (its orchestrator and its agents) against the task's limit.
type TaskSpend struct {
	USD    float64 `json:"usd"`
	Tokens int64   `json:"tokens"`
	Limit  *Budget `json:"limit,omitempty"`
	// LimitFrom says where the limit comes from: "task" (set on the task) or "project" (the project's default).
	LimitFrom string  `json:"limit_from,omitempty"`
	Pct       float64 `json:"pct,omitempty"` // share of the limit used
	Blocked   bool    `json:"blocked,omitempty"`
	// Covered is the part of USD that a subscription or ChatGPT sign-in covers (an estimate, not billed).
	Covered float64 `json:"covered,omitempty"`
}

// AgentSummary is one agent of a task: a thread the task started, with its name and role. A task
// is a thread with agents; the task's own agent, the orchestrator, isn't listed (it is the thread).
type AgentSummary struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Role   string `json:"role,omitempty"`
	Title  string `json:"title,omitempty"`
	Status string `json:"status"` // the thread's status: provisioning, starting, running, idle, failed, asleep, destroyed, archived
	// NeedsInput is set when the agent waits for an answer (an unanswered question it asked).
	NeedsInput bool   `json:"needs_input,omitempty"`
	Engine     string `json:"engine,omitempty"`   // "", codex or harness, as ThreadSummary.Engine
	Model      string `json:"model,omitempty"`    // as ThreadSummary.Model
	Provider   string `json:"provider,omitempty"` // the model proxy provider
	Account    string `json:"account,omitempty"`  // the named account it's pinned to; "" for the default
	// Step is what it's doing: the last tool it started in the current turn ("Bash go test ./..."),
	// at most 80 characters; empty between turns. It changes on tool starts, never on text deltas.
	Step    string  `json:"step,omitempty"`
	Tokens  int64   `json:"tokens,omitempty"` // tokens it used: the model proxy's metering (Usage), else what its engine's turns reported
	Cost    float64 `json:"cost"`             // estimated cost: the proxy's metering (Usage.USD), else what its engine reported (Claude Code)
	Turns   int     `json:"turns,omitempty"`
	Created string  `json:"created,omitempty"` // RFC 3339
	Replied string  `json:"replied,omitempty"` // RFC 3339: when it last finished a turn
	Guest   string  `json:"guest,omitempty"`
	Branch  string  `json:"branch,omitempty"`
	// Authority is where it runs; it can differ from its task's.
	Authority string       `json:"authority,omitempty"`
	Budget    *Budget      `json:"budget,omitempty"`
	Result    *AgentResult `json:"result,omitempty"`
	// Where it works (start_thread's workspace and access): Workspace is worktree (its own git
	// worktree and branch of the task's checkout, in the task's guest), shared (the task's checkout
	// itself), none (an empty folder in the task's guest) or own-guest (a guest of its own); Access
	// is write or read. Worktree is the folder it works in, in the task's guest; Base the task's
	// branch it started from.
	Workspace string `json:"workspace,omitempty"`
	Access    string `json:"access,omitempty"`
	Worktree  string `json:"worktree,omitempty"`
	Base      string `json:"base,omitempty"`
	// WorkBranch is the branch rux made for it (its worktree's, or the one its own guest checked
	// out): an open_pr action's PR comes from there, never from the branch its report names.
	WorkBranch string `json:"work_branch,omitempty"`
	// Work is what rux worked out itself about its work: its commit and its diff's size from git.
	Work *AgentWork `json:"work,omitempty"`
	// Usage is its model use as the proxy metered it; nil when nothing went through the proxy.
	Usage *Usage `json:"usage,omitempty"`
	// Round is the round of agents it was started in, from 1 (rounds.go in rux has the rule); 0
	// when not known.
	Round int `json:"round,omitempty"`
}

// ThreadSummary is a thread as shown in the pack view.
type ThreadSummary struct {
	ID      string `json:"id"`
	Project string `json:"project,omitempty"`
	Branch  string `json:"branch,omitempty"`
	Title   string `json:"title"`
	// Status is the thread's status, or "archived" for an archived thread.
	Status    string    `json:"status"`
	Archived  bool      `json:"archived,omitempty"`
	Authority string    `json:"authority"`
	Guest     string    `json:"guest,omitempty"`
	Placement Placement `json:"placement"`
	// SubAgents are the threads it started: a task's agents. Deprecated for a project's manager and
	// the lead, whose threads it still lists for one release: use StartedThreads.
	SubAgents []SubAgentSummary `json:"subagents"`
	// StartedThreads are the threads a project's manager or the lead started: threads of their
	// own in their projects (each with StartedBy and Worker set), never its agents or sub-agents.
	StartedThreads []SubAgentSummary `json:"started_threads,omitempty"`
	// StartedBy is the thread that started this one, on StartedByAuthority: a task, whose agent it
	// is, or a project's manager or the lead, when Worker is set.
	StartedBy          string `json:"started_by,omitempty"`
	StartedByAuthority string `json:"started_by_authority,omitempty"`
	// Worker: a project's manager or the lead started it. It's a project thread of its own, linked
	// as rux:thread/ID, not an agent of the thread that started it.
	Worker bool `json:"worker,omitempty"`
	// Parent and ParentAuthority are StartedBy and StartedByAuthority. Deprecated for a worker: they
	// stay set for one release; from then on only a task's agents have them.
	Parent          string  `json:"parent,omitempty"`
	ParentAuthority string  `json:"parent_authority,omitempty"`
	Cost            float64 `json:"cost"`
	Updated         string  `json:"updated"`           // RFC 3339
	Created         string  `json:"created,omitempty"` // RFC 3339
	Kind            string  `json:"kind,omitempty"`    // "manager" for a project's manager, else ""
	// ZoneFlag says why the thread runs outside its project's zone, e.g. "runs on linux, outside
	// zone container:podman"; empty when it fits. Zone changes flag threads; they don't stop them.
	ZoneFlag string `json:"zone_flag,omitempty"`
	// CPUs and Memory are the guest's size when the thread asked for one (rox up --cpus, --memory).
	CPUs   int    `json:"cpus,omitempty"`
	Memory string `json:"memory,omitempty"`
	// Model, Effort and Engine are what the thread runs (empty: the defaults), for the composer's hint row.
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	Engine string `json:"engine,omitempty"`
	// Provider is the model proxy provider the thread's model uses (anthropic, openai, gemini, …), and
	// Account the named account it's pinned to for it; empty is the default account.
	Provider string `json:"provider,omitempty"`
	Account  string `json:"account,omitempty"`
	// CostToday and CostWeek are what it cost today and in the last 7 days (today included), in the
	// local time of the authority that runs it: the model proxy's estimate (Usage) for every engine,
	// else (no proxy) what its engine reported, which only Claude Code does.
	CostToday float64 `json:"cost_today,omitempty"`
	CostWeek  float64 `json:"cost_week,omitempty"`
	// Name and Role are set on a task's agent (a thread started with start_thread's name and role):
	// "scout-1", "researcher". The role is a label only: it changes nothing. Agents are listed on
	// the task's Agents too.
	Name   string         `json:"name,omitempty"`
	Role   string         `json:"role,omitempty"`
	Budget *Budget        `json:"budget,omitempty"`
	Result *AgentResult   `json:"result,omitempty"`
	Step   string         `json:"step,omitempty"`   // as AgentSummary.Step
	Tokens int64          `json:"tokens,omitempty"` // as AgentSummary.Tokens
	Agents []AgentSummary `json:"agents,omitempty"` // a task's agents, oldest first; never a manager's or the lead's threads
	// Usage is its model use as the proxy metered it (as AgentSummary.Usage).
	Usage *Usage `json:"usage,omitempty"`
	// Health is set when something keeps the thread from working normally: its files can't be
	// written, its guest's disk is read-only or nearly full, or messages aren't being delivered.
	Health *ThreadHealth `json:"health,omitempty"`
	// TaskBudget is the limit set on this task (its orchestrator and agents together); Spend its
	// total against that limit or the project's default, on a task with agents or a limit.
	TaskBudget *Budget    `json:"task_budget,omitempty"`
	Spend      *TaskSpend `json:"spend,omitempty"`
	// Decision is the question a task's orchestrator asked the user (request_decision) that's
	// waiting for an answer; PR the PR an open_pr action opened for the task.
	Decision *Decision `json:"decision,omitempty"`
	PR       *TaskPR   `json:"pr,omitempty"`
	// NeedsInput is set when the thread waits for the user's answer: a question it asked with
	// rux ui --ask, or a last turn that ended with a question (as AgentSummary.NeedsInput).
	NeedsInput bool `json:"needs_input,omitempty"`
	// Last is the agent's latest message as one short line (markdown and code blocks stripped,
	// secrets masked, at most LastSnippetMax characters), for lists such as the daily brief.
	// Empty before the agent has said anything.
	Last string `json:"last,omitempty"`
}

// LastSnippetMax is the most characters ThreadSummary.Last holds (an ellipsis follows a cut).
const LastSnippetMax = 140

// ThreadHealth is what's wrong with a thread's storage or delivery; see ThreadSummary.Health.
type ThreadHealth struct {
	// Storage: a write to the thread's files on the authority failed (a full or read-only disk);
	// the error. Events wait in memory and are written once writes work.
	Storage string `json:"storage,omitempty"`
	// Runner: what the thread's runner reported about its guest: a read-only disk, a message it
	// couldn't store, low free space. RunnerFree is the guest's free space in bytes.
	Runner         string `json:"runner,omitempty"`
	RunnerFree     uint64 `json:"runner_free,omitempty"`
	RunnerReadOnly bool   `json:"runner_read_only,omitempty"`
	// Undelivered counts queued messages the runner hasn't taken after several sends.
	Undelivered int `json:"undelivered,omitempty"`
}

// Event types carried by PackEvent.
const (
	EventPack         = "pack"
	EventPackDelta    = "pack.delta"
	EventThreadEvent  = "thread.event"
	EventThreadStatus = "thread.status"
	EventPackClients  = "pack.clients" // payload: []ClientInfo, sent when the set changes
	EventTheme        = "theme"        // payload: ThemeInfo, sent when the theme changes
	EventPersona      = "persona"      // payload: Persona, sent when the name or mascot changes
	EventPrefs        = "prefs"        // payload: Prefs, sent when a display preference changes
	// EventAgentStatus is sent when an agent of a task changes what a roster shows (its status,
	// step, tokens, cost or result), at most once a second per agent. Payload: AgentStatus.
	EventAgentStatus = "agent.status"
)

// AgentStatus is the payload of "agent.status": the agent, and the task it belongs to.
type AgentStatus struct {
	Task      string       `json:"task"`
	Authority string       `json:"authority,omitempty"`
	Agent     AgentSummary `json:"agent"`
}

// PackEvent is the envelope of every SSE event on GET /api/pack/stream. There is one form:
//
//	event: <Type>
//	data: {"type":"<Type>","data":<payload>}
//
// The payload is Pack for "pack", AuthorityInfo (without threads) for "pack.delta",
// ThreadEvent for "thread.event" and ThreadSummary for "thread.status".
type PackEvent struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

// ThreadEvent is a conversation event of a thread. Event is the stored event record exactly
// as GET /api/threads/{id}/events and /events/page return it: {"id","ts","src","rseq","ev"}.
// A sub-agent's conversation is at /api/threads/{thread}/subagents/{id}/events (and /events/page).
type ThreadEvent struct {
	Thread    string `json:"thread"`
	Authority string `json:"authority,omitempty"`
	Event     any    `json:"event"`
}

// Mascot is the custom logo that replaces the rux T-rex. Mask is the shape, one string per row,
// "#" where a dot is drawn and " " elsewhere (at most 40 wide and 16 tall). Colors are three
// "#rrggbb" gradient stops, drawn from the top left to the bottom right.
type Mascot struct {
	Prompt  string   `json:"prompt,omitempty"` // what the user asked for
	Mask    []string `json:"mask"`
	Colors  []string `json:"colors"`
	Model   string   `json:"model,omitempty"`   // the model that drew it
	Created string   `json:"created,omitempty"` // RFC 3339
}

// Persona is GET /api/persona: who this authority is. Name is empty until the first-run setup
// has named it (Setup is false then, and clients show the setup screen). Mascot is nil while the
// authority uses the T-rex.
type Persona struct {
	Name     string  `json:"name"`
	HostName string  `json:"host_name"` // the default name to suggest: this host's name
	Setup    bool    `json:"setup"`     // the authority has been named
	Mascot   *Mascot `json:"mascot,omitempty"`
	// Default is the T-rex, so a client that draws the mascot has a shape when Mascot is nil.
	Default *Mascot `json:"default,omitempty"`
}

// PersonaName is the body of PUT /api/persona/name. The name is lowercase letters, digits and
// hyphens, 1 to 32 characters. An authority that is in a pack can't be renamed (the API answers 409).
type PersonaName struct {
	Name string `json:"name"`
}

// MascotRequest is the body of POST /api/persona/mascot: draw a mascot for Prompt. The answer
// is the Mascot; with Save it is also kept, otherwise it is only a preview (keep it with
// PUT /api/persona/mascot). DELETE /api/persona/mascot goes back to the T-rex.
type MascotRequest struct {
	Prompt string `json:"prompt"`
	Save   bool   `json:"save,omitempty"`
}

// NativeHandoff is the answer to POST /api/threads/{id}/native, which hands the thread's
// session from rux's runner to its native harness (Claude Code or Codex) for an interactive
// terminal, and to POST /api/threads/{id}/native/release, which hands it back.
type NativeHandoff struct {
	State   string   `json:"state"`             // handed_off, busy, error; released or attached for a release
	Error   string   `json:"error,omitempty"`   // why it isn't handed off
	Harness string   `json:"harness,omitempty"` // claude or codex
	Session string   `json:"session,omitempty"` // Claude Code's session id or Codex's thread id
	Attach  []string `json:"attach,omitempty"`  // run this where the runner runs (in Guest, or on the host) to attach
	Dir     string   `json:"dir,omitempty"`
	Thread  string   `json:"thread"`
	Guest   string   `json:"guest,omitempty"`
	Backend string   `json:"backend,omitempty"` // "local" for a thread on the host itself
	// Authority is the authority that runs the thread, and so the rox host its guest is on.
	Authority string `json:"authority"`
	Already   bool   `json:"already,omitempty"`
	Imported  int    `json:"imported,omitempty"` // turns taken natively, added to the thread's events
}
