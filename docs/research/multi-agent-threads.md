# Multi-agent threads and per-project skills

Research spike, 2026-12-02. No product code changes. Mockups: [multi-agent-mockups/](multi-agent-mockups/index.html) (static HTML; open `index.html`, ◐ or `?light` for the light preset). Screenshots: [multi-agent-mockups/shots/](multi-agent-mockups/shots/).

Two asks:

1. **One thread, several agents, several providers.** A *work task* runs, for example, Claude Code and Codex implementing the same change while a cheaper harness model reviews. Skills can drive it. The thread shows that several agents are running, reports each one's progress, and lets you drill into any of them.
2. **A per-project Skills setting** that decides which AI skills are copied into the project's guests.

## TL;DR: recommendations

- **An agent is a thread; a task is a thread with agents.** Keep the runner's rule of one agent process per thread (`internal/rux/codex_bridge.go:20-24`). A task's agents are child threads (`Parent`, `internal/rux/server.go:101`) carrying a `task` role. Placement decides whether they share the task's guest: rux already runs several runners in one guest (`SharedGuest`, `server.go:122`, `server.go:1501-1506`). The work is mostly in the API, events and UI. The runner needs little change.
- **Shared guest by default, a git worktree per writing agent.** One guest per task with one worktree and branch per writer (`task/X.<agent>`). Readers (reviewer, critic) read the others' worktrees. `placement: "own"` gives an agent its own guest when it needs isolation or its own size.
- **Extend `start_thread`, don't fork it.** Add `engine`, `name`, `role`, `placement`, `access` and `budget`. Add `wait_agents` (fan-in) and `report_result` (a structured result an agent sends its parent). A skill such as `/bake-off` is just a prompt that uses those tools.
- **The UI is one route with two zoom levels.** The thread page gains an *agents strip* (roster) and a *combined timeline*. Opening an agent is navigation to `rux:thread/ID/AGENT`, the same as agent links today. It is not tab state inside the chat view. That is the lesson of #29 (see [why the tabs went](#why-the-sub-agent-tabs-were-removed-29)).
- **Measure tokens and cost at the model proxy.** Every engine's traffic already goes through `/proxy/NAME` (`internal/rux/authority_proxy.go:29-32`), so per-agent tokens and budgets can be counted and enforced in one place. Today only Claude Code reports cost (`internal/rux/authapi/authapi.go:171-173`).
- **Skills become an explicit per-project list, synced by rix.** Today rix copies *every* skill on the host into every guest, configured globally per agent (`internal/rix/push.go:177-199`, `internal/rix/config.go:42-62`). Add `project.Skills`, passed down the same path as named accounts (`rox up --skills` → `contract.Launch` (`internal/contract/contract.go:94-101`) → rix sync filter). Show it as a *skills* section in project settings. "All on" stays the default, so nothing changes until someone chooses.

---

## 1. What exists today

### Threads, sub-agents, engines

| Thing | Today | Where |
| --- | --- | --- |
| Thread | One agent process in one guest. `threadMeta` has one `Kind` (worker / `manager` / `lead`), one `Model`, one `Engine`, one `Accounts` map pinned at creation. | `internal/rux/server.go:96-138` |
| Runner | One process per thread. Claude Code via `claude -p --input-format stream-json …`; Codex via `rux codex-bridge`, which translates Codex events to Claude stream-json; the harness via `rux headless --model … --model-proxy …`. | `internal/rux/runner.go:418-489`, `docs/rux/serve.md:15-22` |
| Sub-agent | A thread whose `Parent` is the starting thread, created with the `start_thread` MCP tool. Depth is limited to 3 (`maxAgentDepth`) for non-manager callers. A sub-agent inherits its parent's accounts and, on the harness, its engine. | `internal/rux/manager.go:223-230`, `:433-474`; `internal/rux/authority.go:431-444` |
| `start_thread` params | `prompt, title, branch, model, effort, cpus, memory, authority, runtime, project` (`project` for the lead only). No engine, role or placement. A worker can already get Codex through `model: "codex[/M]"` (`agentFor`, `codex_bridge.go:29-34`). | `manager.go:223-230` |
| Shared guest | A thread can run in an existing guest (`Guest` set means `SharedGuest`). It then gets its own folder `~/work/rux-ID`. The runner binary is renamed into place because "other threads' runners in the same guest may be running it". | `server.go:122`, `server.go:1501-1506`, `server.go:904` |
| Managers on Codex | Refused: "managers and the lead run on Claude Code; Codex is for workers". | `runner.go:482-484` |
| Engines / providers | `claude-code`, `codex`, or a harness model `provider/model`. Built-in providers live in `~/.rux/harness.json`. Guests reach them only through the authority's model proxy, using the thread token as the key. | `internal/rux/provider_config.go:29-86`, `models_providers.go:18-34`, `authority_proxy.go:29-32`, `:672-674` |
| Named accounts (#39) | Per provider; the project's `accounts` override the defaults; pinned per thread; spend is reported by account. | `internal/rux/accounts.go:111-160`, `docs/rux/credentials.md`, `docs/rux/projects-and-managers.md:213-227` |
| Pack / feed | `ThreadSummary` already has `SubAgents []SubAgentSummary {id,name,status,guest,authority}`, built from children's `Parent`. The SSE envelope carries `pack`, `pack.delta`, `thread.event`, `thread.status`, … A sub-agent's conversation is at `/api/threads/{t}/subagents/{id}/events`. | `authapi/authapi.go:129-209`, `authority_pack.go:325-378`, `server.go:1941-1944` |
| Stored event | `{id, ts, src, rseq, ev}`, with one log per thread. | `server.go:140-146` |
| Cost / stats | `addCost` sums Claude's `total_cost_usd`. The harness reports 0 and Codex reports none. `thread_stats` gives turns, busy seconds, tool calls and errors, and hides the cost on purpose. No tokens are stored. | `server.go:561-582`, `headless.go:195`, `manager.go:573-603` |
| Claude Code's own Task subagents | Rendered as one flat tool step. Nothing groups by `parent_tool_use_id`. Native session import drops `isSidechain` lines. | `chatview/decode.go:34-131`, `harness/claudecode.go:108-164`, `native.go:353-357` |
| Agent links | `rux:thread/ID[/SUB]` cards in transcripts, opened by navigation (`GET /api/links`). | `docs/rux/agent-links.md`, `internal/rux/agentlink.go` |

**Gaps for a work task:**
- Nothing groups several agents under one piece of work, other than the parent/child tree.
- `start_thread` can't choose the harness, a role, or the parent's guest.
- There's no fan-in primitive. Today the parent is told when a worker finishes a turn and reads it with `read_thread`.
- There's no structured result.
- There are no per-agent tokens and no cost outside Claude Code.

### Why the sub-agent tabs were removed (#29)

PR #29 (`d599853`, commit `5dbadfa`, 2026-11-30, branch `fix/rux-tui-tabs-lag`): "drop the chat view's sub-agent tabs; stop re-rendering the whole transcript every frame". It removed the agents strip above the composer, the tab/shift+tab and ctrl+n/ctrl+p cycling, the "Go to" palette items and the shortcuts row. "Sub-agents still open from the PACK tree, from agent links, and as rux agent THREAD/SUB."

The commit gives no product reason beyond that. The evidence points to three problems:

1. **The strip lived in the frame loop.** Every spinner frame (12/s) re-rendered every entry. On 2,000 entries a frame took 24 ms and 59,939 allocations, against 1.1 ms and 43 allocations after the fix. The strip was part of the chat view's per-frame state (`Conv.Agents/Sel`).
2. **Tabs were modal state inside one conversation view.** `tab` was already taken by the composer and the docked panel (`docs/rux/authority-tui.md:52`: `tab` hands the keys back). Switching swapped the event source under one view. A day earlier, agent links (`4edf10b`) had made "open another agent" a navigation that `esc` undoes, so the tabs were a second way to do the same thing.
3. **Sub-agents were framed as delegation, not places you work.** The same doc: "Sub-agents aren't in either: they're how a thread's agent delegates, not places you work."

**What this design keeps from that:**
- The roster is drawn from status events only. It is cached like other transcript entries and never ticks with the spinner.
- Opening an agent is a route (`#/t/ID/a/NAME`, `rux:thread/ID/NAME`), not a selected tab. `esc` goes back, as it does for links.
- There's no `tab` binding: `↑↓` in the roster, `[` `]` between agents, `@name` in the composer.
- Task agents *are* places you can work: you can message or interrupt one. That is the difference from today's sub-agents, and the reason to bring a roster back.

Housekeeping: `docs/rux/lead-and-sub-agents.md:51,61-62,71,89` still describes the removed strip and tab switching.

### Skills: how they reach guests today

| Path | What | From → to | When | Scope |
| --- | --- | --- | --- | --- |
| **rix agent-setup sync** | `skills`: every folder with a `SKILL.md` under the skills roots; `rox` is always excluded; symlinks are followed; `.git` is skipped. Also `instructions` (CLAUDE.md / AGENTS.md), remote `mcp`, and `settings` minus host-bound keys. | Host `~/.claude/skills` (Claude); `~/.codex/skills` and `~/.agents/skills` (Codex) → the same paths in the guest. `CLAUDE_CONFIG_DIR` / `CODEX_HOME` are honoured. | rox's `post-provision` hook, once per launch (a failure is a warning), or `rix apply NAME`. No live watch. `~/.rox/synced.json` removes skills that are no longer synced. | **Global per agent**: `agents.<agent>.sync` in `~/.config/rix/config.json`. Skills are all-or-nothing. Sync ignores `contract.Launch.Project` and per-guest accounts. | 
| **`rox skill`** | Installs the bundled `rox` skill into the **host's** `~/.claude/skills/rox` or `~/.codex/skills/rox`. `RefreshSkills` re-installs it after a rox self-update. | Embedded `internal/assets/skills/rox` → host | `rox skill install`, rox update | Host only. rix never copies it to guests. |
| **`rux skill install`** (hidden, deprecated) | The rux skill. | Embedded `internal/rux/skills/rux/SKILL.md` → host `~/.claude/skills/rux`, `~/.codex/skills/rux` | Manually | Host. It then reaches guests through rix sync like any host skill. |
| **rux's guest instructions** | Not a skill: `shareSystemPrompt` (screenshot, share, diff, ui, review, action, theme), role text and project notes. | System prompt: `--append-system-prompt` for Claude; `codex-bridge --system` / `developer_instructions` for Codex. The rux MCP server goes in with `--mcp-config` (not on the harness). | Every thread start | Per thread |
| **Repo skills** | `.claude/skills`, `.agents/skills` in the checkout. | Come with the clone | Clone | Per repo |
| **Plugins** | `~/.claude/plugins` is **not** copied. `enabledPlugins` and `extraKnownMarketplaces` are stripped from settings. `~/.claude/agents` and `~/.claude/commands` are not copied either. | — | — | — |
| **Harness** | `internal/harness` has no skill handling. | — | — | — |

Sources:
- `docs/rix/agent-setup-sync.md:22-62`
- `internal/rix/push.go:154-199`, `:239-334`, `:380-394`, `:457-476`, `:536-618`
- `internal/rix/hook.go:120-131`
- `internal/rix/cli.go:414-461`, `:587`
- `internal/rox/service.go:268-379`, `internal/rox/cli.go:744-766`
- `internal/rux/skill.go:13-105`, `internal/rux/share.go:18-27`, `internal/rux/agentprompt.go:64-78`, `internal/rux/native.go:80-105`

**Security notes found on the way:**
- Skill folders are copied with **no secret filtering**, and **symlinks are followed** (`push.go:557`, "Links are followed."). A symlink inside a skill can pull any readable host file into every guest.
- Remote MCP definitions are copied as they are, tokens included (documented in `docs/rix/security-model.md:20-25`).

### The design system

- **Web app** (`internal/rux/web/index.html`):
  - Tokens: `--bg --panel --raise --line --text --bright --muted --faint --accent --accent2 --ok --warn --err --ink`, set per theme by `GET /api/theme`. Presets are in `internal/rux/authapi/theme.go:79-100`; `paper` is the light one.
  - Monospace throughout (JetBrains Mono).
  - Components used here: `.pill` and `.dot` status, `.thdr` thread header, `.amsg` assistant messages with `.avatar`, `.step` tool rows, `.alink` agent cards, `.tool-item` and `.field` settings rows, `.seg2`, `.panel`, `.push-note`.
- **Rich UI** (`rux ui --catalog`): Card, Stack, Grid, Tabs, Stat, Meter, Table, List (with `status`), AgentLink, Timeline (lanes), Chart, Graph, Choice and Toggle. A skill could report a comparison through `rux ui` today, with no new UI at all (see phase 2).
- **TUI** (`internal/rux/authtui`): lipgloss palette shared through package `transcript` (`style.go`), `●` status dots, the daily/all-time list with a docked pane at ≥140 columns (`docs/rux/authority-tui.md`).

The mockups copy the tokens and these rules (`multi-agent-mockups/mock.css`). New rules are marked `NEW`.

---

## 2. Problem and goals

Today, "try it with Claude and with Codex and compare" means:
1. Two workers, started by hand or by a manager. Each gets its own guest, which is slow and doubles the slots.
2. Two places to look.
3. No shared view of progress.
4. No common result format.
5. No cost picture outside Claude.

**Goals:**
- **One unit of work, many agents.** One title, branch, budget and place to look. Agents can be on different engines and providers, and on different named accounts.
- **Legible while running.** At a glance: who is working, on what step, for how long, at what cost, and what each is waiting for.
- **Drill down and steer.** Open any agent's full transcript. Message, interrupt or stop one agent without disturbing the others.
- **Structured results.** Compare outcomes (tests, diff size, review score) and pick, or combine.
- **Skills can orchestrate.** A skill is enough to express fan-out/fan-in. No new code per pattern.
- **Phone-first degradation.** The roster stays readable at 390 px.
- **Cheap.** Agents share a guest unless they need not to.

**Non-goals:**
- Agent-to-agent chat outside the orchestrator.
- Automatic merging.
- A new engine.

## 3. Concepts

| Term | Meaning | Maps to |
| --- | --- | --- |
| **Task** | A unit of work with a goal, a branch, a budget and a set of agents. What the user sees as "the thread". | The parent thread, with a new `task` block. A plain thread is a task with one agent. |
| **Agent** | One engine process (claude-code, codex or harness `provider/model`) with a name, a role and an account. | A thread (`threadMeta`) with `Parent` = the task, `Role`, `Name`. |
| **Orchestrator** | The task's own agent. It plans, spawns, waits and decides. | The parent thread's process. Claude Code, as managers are today (`runner.go:482-484`). |
| **Thread** | Unchanged: the conversation and event log of one agent. | — |

### Sharing

| | Shared guest (default) | Own guest |
| --- | --- | --- |
| Guest | The task's guest. The agent's runner starts there like today's `SharedGuest` threads. | Its own `rox up`, like a worker today |
| Checkout | A **git worktree** of the task's clone: `.rux/wt/<name>` on branch `task/<slug>.<name>`. Readers get no worktree and read the others'. | Its own clone, same branch naming |
| Transcript | Its own event log. The task's view merges them. | Same |
| Good for | 2–4 agents on one repo; reviewers; cheap models | Heavy builds; different runtimes (macOS:xcode); untrusted models; a different authority |

**Shared-guest trade-offs:**
- *Isolation:* agents can see each other's files. That's fine for one user's task. Use `access: read` to keep reviewers from writing.
- *Cost:* one boot and one slot reservation. The guest is sized for the sum; the proposed default is 8 GiB for two or more writers.
- *Conflicts:* worktrees separate the files. Remaining shared resources are ports (give each agent `PORT_BASE`), build caches (safe for Go and npm), `~/.claude` and `~/.codex` (safe for concurrent processes), and CPU.
- Use worktrees rather than today's per-thread full clone (`~/work/rux-ID`): they're faster, and branches are shared, so the orchestrator can `git diff task/x.claude task/x.codex`.

### Coordination patterns

All of these are prompts over the same tools (§4):

| Pattern | Shape | Example |
| --- | --- | --- |
| **Orchestrator** | One agent plans and spawns the others as needed | Default for `/task` |
| **Fan-out / fan-in** | N agents in parallel on parts; wait for all; merge | "migrate these 6 packages" |
| **Race / compare** | N agents on the *same* job, different engines; compare; pick | `/bake-off` (mockups 1–3) |
| **Reviewer / critic** | A read-only agent judges others' output; cheap model | `critic` on deepseek |
| **Pipeline** | A → B → C, each consuming the previous result | spec → implement → test-writer |

### Provider, account, cost and limits per agent

- **Engine and model:** set per agent. Spawn validates them against the authority's providers (`models_providers.go`).
- **Account:** the provider's account comes from the project's `accounts`, or explicitly as `account: "anthropic@work"`. It is pinned at spawn, the same rule as #39: no silent fallback.
- **Spend:** the proxy counts tokens per thread token. The proxy already resolves the thread for each request (`credential(vault, thread, account, route)`, `authority_proxy.go:245`). It prices them with a per-model table, and Claude Code's own `total_cost_usd` stays the source when present. A ChatGPT sign-in has no price: show "quota" and tokens.
- **Limits:**
  - `budget: {usd, tokens, minutes, turns}` per agent and per task.
  - The proxy enforces the money and token caps (HTTP 429 with a clear error the agent sees). The runner enforces minutes and turns.
  - At 80% of a cap, the agent's card turns `warn` and the orchestrator gets an event.

## 4. How skills use it: API

### MCP (the rux server every Claude/Codex thread already has)

Extend **`start_thread`** rather than adding a parallel tool; one way to start agents keeps scoping (`inScope`), depth and accounts in one place:

```jsonc
start_thread {
  "prompt": "…", "title": "…",
  "name": "impl-codex",                // NEW: short, unique in the task; used in refs and @mentions
  "role": "implementer",               // NEW: free text; shown as a badge (orchestrator, implementer, reviewer…)
  "engine": "codex",                   // NEW: claude-code | codex | harness ; model keeps its meaning
  "model": "gpt-5.5",
  "account": "openai@work",            // NEW, optional: else the project's/task's
  "placement": "shared",               // NEW: shared (task's guest, worktree) | own (new guest, as today)
  "access": "write",                   // NEW: write (own worktree+branch) | read (no worktree; can't push)
  "budget": {"usd": 4, "minutes": 30}, // NEW
  "branch": "task/cart-rounding.codex" // defaults to task/<slug>.<name> for writers
}
→ {"id": "…", "ref": "rux:thread/T/impl-codex", "worktree": ".rux/wt/impl-codex"}
```

**New tools:**
- **`wait_agents {names?, until: "all"|"any", timeout_s}`**: blocks until the agents report a result or go idle. It returns their statuses and results. This is the fan-in; today a parent polls with `read_thread`.
- **`report_result {summary, status: ok|failed|partial, branch?, tests?: {passed, failed, cmd}, diffstat?, risks?: [], score?: number, data?: {}}`**: called by a child. It is stored as a `rux_result` event in the child's log, mirrored to the parent, and drives the compare view. If an agent ends its turn without calling it, its last message becomes the summary.
- **`agent_status {names?}`**: a cheap snapshot (state, current step, elapsed, tokens, cost) for orchestrators that check in between waits. It is `thread_stats` scoped to the task.
- `send_message`, `interrupt_thread`, `read_thread` and `remove_thread` take `name` as well as `id`.

**Rules:**
- Agents of a task can't spawn agents in another task.
- `maxAgentDepth` still applies.
- The orchestrator must be Claude Code (as with managers) until Codex can host the MCP loop as reliably.

### CLI (for skills that shell out, and for people)

```
rux agents spawn NAME --engine codex --model gpt-5.5 --role implementer --placement shared -- "prompt"
rux agents ls [--json]            # roster: name, engine/model, state, step, tokens, cost, elapsed
rux agents wait [NAME…] [--any] [--timeout 30m] [--json]
rux agents result --status ok --summary "…" [--tests-passed 41 --tests-failed 0] [--json FILE]
rux agents send NAME "message" | rux agents stop NAME
```

### A skill: `/bake-off` (shipped by rux, phase 2)

```markdown
---
name: bake-off
description: Implement a change with two engines in parallel, have a third model review, compare and let the user pick.
---
1. Read the request; write a 5-line plan and the acceptance test you'll hold both to.
2. start_thread name=impl-claude engine=claude-code access=write placement=shared role=implementer, with the plan.
   start_thread name=impl-codex  engine=codex       access=write placement=shared role=implementer, same prompt.
   Tell each: work only in your worktree; finish with report_result (tests, diffstat, risks).
3. wait_agents until=all timeout_s=2400. If one fails, continue with the other and say so.
4. start_thread name=critic engine=harness model=<project's review model> access=read role=reviewer:
   "Compare branches task/X.impl-claude and task/X.impl-codex against the plan; score 0-10; recommend one; list what to take from the other."
5. wait_agents [critic]. Then show the comparison (rux ui, or the results view) and ask the user to pick. Never merge.
```

**Other skills follow the same shape:**
- `/fanout-migrate`: one agent per package, readers merge.
- `/review-pr`: two reviewers on different providers, then a reconcile step.
- `/spec-impl-test`: a pipeline.

## 5. Data model

### threadMeta (server.go:96)

```go
Name   string      `json:"name,omitempty"`   // agent name in its task: "impl-codex"; "" = the task's own agent
Role   string      `json:"role,omitempty"`   // free text badge; distinct from Kind (worker/manager/lead)
Task   *TaskMeta   `json:"task,omitempty"`   // set on a task (the parent): see below
Access string      `json:"access,omitempty"` // "", "write", "read"
Placement string   `json:"placement,omitempty"` // "shared" | "own"
Worktree string    `json:"worktree,omitempty"`
Budget  *Budget    `json:"budget,omitempty"`
// Engine, Model, Accounts, Parent, Depth: unchanged; Guest = the task's guest for shared agents
// GuestOwner string: the thread whose lifecycle owns the guest. Today SharedGuest means
// "rux didn't start it and mustn't stop it"; a task's guest is owned by the task, not by the user.

type TaskMeta struct {
  Skill  string   `json:"skill,omitempty"`  // "bake-off"
  Phases []string `json:"phases,omitempty"` // declared by the skill via set_phase / agents phase
  Phase  string   `json:"phase,omitempty"`
  Budget *Budget  `json:"budget,omitempty"`
  Picked string   `json:"picked,omitempty"` // agent name, after the user picks
}
```

### Pack: ThreadSummary (authapi.go:139)

Generalize `SubAgents []SubAgentSummary` into `Agents []AgentSummary`, and keep `SubAgents` for one release:

```go
type AgentSummary struct {
  ID, Name, Role, Status string        // status: starting|working|waiting|idle|done|failed|stopped
  Engine, Model, Provider, Account string
  Step     string  `json:"step,omitempty"`     // "Bash go test ./cart/..." — last tool start, ≤80 chars
  Started, Ended int64
  Tokens   int64   ; Cost float64 ; CostKnown bool   // CostKnown=false → "quota"
  Placement, Guest, Authority, Worktree, Branch string
  Result   *AgentResult `json:"result,omitempty"`
}
// ThreadSummary.Task *TaskSummary {Skill, Phases, Phase, Tokens, Cost, Budget, Picked}
```

### Events

- **Per-agent logs stay as they are.** One log per thread keeps paging, `read_thread` and agent links unchanged.
- **New SSE type `agent.status`** `{thread, agent, status, step, tokens, cost}`:
  - Coalesced to at most 1/s per agent, and only when a field changes.
  - The roster listens to this and `thread.status` only. That is the #29 rule.
  - `step` changes on tool start, not on deltas.
- **New stored events in the task's own log:**
  - `rux_agent {op: spawn|end|phase|message}`: "started 3 agents", "user → impl-codex: …". The orchestrator also sees these, so a direct message is never a surprise.
  - `rux_result`, mirrored from the child.
- **Combined timeline** `GET /api/threads/{t}/timeline?mode=milestones|steps&before=`:
  - A server-side k-way merge of the task's and its agents' logs by `ts`.
  - It reuses `storedEvent.Src` (`server.go:143`) to say which agent each event came from.
  - *Milestones* are: user and agent messages, spawn/end, results, errors, and the first/last tool of a run. Runs of tools fold into "12 steps".
- **Claude Code Task subagents:** group by `parent_tool_use_id` in `harness/claudecode.go` and `chatview`, as a nested, collapsible step (mockup 2). This is independent of tasks and small.

### Runner and guest

- **Shared placement:**
  - The task's guest starts as today. Each agent gets a runner in that guest, launched through the existing `SharedGuest` path (`server.go:1501-1506`).
  - Its `--dir` is a worktree (`git worktree add .rux/wt/NAME -b task/SLUG.NAME`) instead of a fresh clone.
  - Codex still runs through `codex-bridge`, and the harness through `rux headless`. **No multi-process runner is needed.**
- **Alternative considered: one runner hosting N processes.** Rejected for now. It breaks the one-process-per-thread invariant (`codex_bridge.go:20-24`) and multiplexes one websocket. It also mixes logs and makes interrupting a single agent harder. The only gain would be one fewer process per agent.
- **Slots:** a shared guest reserves `max(4 GiB, 2 GiB × writers + 1 GiB × readers)`, rounded up to slots ("one per 4 GiB").
- **Teardown:** an agent's end removes its worktree only after its branch is pushed or the task is picked. The guest sleeps or ends with the task.

## 6. UI design

All in [the mockups](multi-agent-mockups/index.html).

### Web: the task (mockup 1, `thread.html`)

- **Header:** as today, plus a pill `3 agents · 2 working` and the task branch.
- **Task summary row:**
  - The skill's phases as chips (`plan ✓ → implement ×2 → review → compare → pick`).
  - Totals: cost, tokens, elapsed, and the cap.
- **Agents strip (roster):** one card per agent, plus the orchestrator first. Each card shows:
  - name and role badge
  - an engine/model badge, coloured by engine (claude, codex, harness)
  - the account
  - a status dot and the **current step** (`● Bash go test ./cart/...`)
  - a progress bar, only if the agent reports phases
  - `cost · tokens · elapsed · worktree`

  A waiting agent says what for ("queued: starts when both implementers finish"). Clicking a card opens it (drill-down).
- **Combined timeline:**
  - One lane mark per agent: an initial in the agent's colour, with a vertical rule.
  - It shows **milestones** by default: messages, step summaries ("12 steps"), spawn and result events.
  - Filters: *all agents* or one agent, and *milestones* or *every step*.
  - Each lane block ends with `open impl-claude ›`.
- **Composer:** `to orchestrator ▾` by default. `@impl-codex` addresses one agent. `■ stop all` sits next to it.

### Web: drill-down (mockup 2, `agent.html`)

- **Route `#/t/ID/a/NAME`**, the same page as a thread:
  - The roster folds to chips (`all · timeline`, then one chip per agent with its step). Chips are links, not tabs.
  - Breadcrumb: `task › impl-claude`.
- **Transcript:** the agent's own log, rendered exactly as a thread is today. Its first message is the orchestrator's prompt, labelled `orchestrator → impl-claude`. Claude Code's Task subagents are a nested, collapsible group.
- **Side panel:**
  - agent: role, engine, model, account, started by
  - where: guest, worktree, branch, diffstat
  - spend: tokens, cost against its cap (meter), turns
  - actions: **interrupt**, **diff**, **stop agent**
- **Composer:** addressed to this agent. A message is queued until the current step ends, and the orchestrator sees it in the timeline.

### Web: results / compare (mockup 3, `compare.html`)

- **When:** the view appears when at least two agents have a `rux_result` and the task is in a *compare* or *pick* phase. A `timeline | results` toggle switches between the two.
- **Reviewer's verdict:** a card on top with the recommendation, the reasons, and a per-agent score bar.
- **One column per result:**
  - tests, diffstat, vet/lint, an optional benchmark, time and cost
  - the agent's summary
  - **Pick & open PR**, which fast-forwards the task branch to that agent's branch and opens a PR (the user merges, as always), plus **transcript** and **diff**
- **Combine column:** "Ask impl-claude to combine", seeded with the critic's list.
- **Cleanup note:** says what happens to the other branches (kept for 7 days).
- **Fallback:** before this view exists (phase 2), the same comparison renders with `rux ui` (Table, Stat, AgentLink, Buttons with `--ask`).

### Phone (mockup 4, `phone.html`)

- Below 900 px the roster becomes **one line per agent**: colour edge, dot, name, step, then cost and time on the right. A summary line above it folds it to one row (`implement ×2 → review → pick · $2.84 · 17m ▴`).
- The timeline shows milestones only, the composer targets the orchestrator, and tapping a row drills down.
- The desktop cards at 390 px (horizontal scroll) were tried and are worse: the second card is cut off, and the phases wrap.

### TUI (mockup 6, `tui.html`)

- **List:** the daily list nests a task's agents under it (`├ ■ impl-claude ● Bash · 14m`). `enter` on one opens it.
- **Docked task pane (≥140 cols):**
  - The title, a meta line and the phases.
  - An **AGENTS** block of one row per agent with fixed columns (`cost tok time`). It is drawn only on status events, so the spinner stays in the step line.
  - The combined timeline with lane initials, and the composer with a `to` target.
- **Keys:**

  | Key | Does |
  | --- | --- |
  | `↑↓` | move in the AGENTS block |
  | `enter` | open an agent |
  | `@` | message one agent |
  | `x` | interrupt one agent |
  | `r` | results |
  | `[` `]` | previous/next agent, inside an agent |
  | `esc` | back |

  There is no `tab` binding.
- **Narrow (<100 cols):** one agent full screen, with a header line of engine, step, cap, tokens and account.

## 7. Per-project skills settings (mockup 5, `skills.html`)

### Which skills exist (inventory)

`GET /api/skills?project=ID`, built from:

| Source | Where | Badge |
| --- | --- | --- |
| rux built-ins | Embedded, versioned with rux. Proposed: `bake-off` (phase 2), `rux-ui` (today's `shareSystemPrompt` as a skill, phase 3). | `rux` |
| Your machine | `~/.claude/skills`, `~/.codex/skills`, `~/.agents/skills` on the **vault host**. That is where rix sync reads them today, and it's the machine whose keys guests rely on. | the folder |
| Plugins | Skills inside enabled Claude Code plugins (`~/.claude/plugins/…/skills`). Listed; copied only as skill folders. A plugin's hooks, MCP servers and commands are never copied. | `plugin · NAME` |
| Repo | `.claude/skills`, `.agents/skills` in the project's default branch. Read-only rows: they come with the checkout. | `repo` |

For each skill:
- name and description, from the `SKILL.md` frontmatter
- source, file count and size
- whether it **runs code** (has `scripts/` or executables)
- tools it mentions (`gh`, Python)
- **engine support**: Claude Code reads `~/.claude/skills` and project `.claude/skills`; Codex reads `~/.codex/skills` and `~/.agents/skills` (per rix's own roots, `push.go:177-183`). Rux copies an enabled skill to every engine's folder, so support depends on the skill, not on where it came from. A skill whose frontmatter is engine-specific (for example Claude's `allowed-tools`) is marked for that engine only.
- the harness: no skills today. Proposed: `rux headless` reads the same folders, puts the names and descriptions in its system prompt, and gives the agent a `read_skill` tool (phase 6).

### What the page shows

- **Placement:** a **skills** section in project settings (`showProjectSettings`, `index.html:3375-3510`), next to *actions* and following the same `drawTools`/`toolState` checkbox pattern.
- **Header:** "9 of 14 go into this project's guests". A one-paragraph explainer: skills can run code.
- **Mode:** `all on (as today)` | `choose for this project`.
- **Rows:** grouped by source. Each row has name, source badge, description, engine chips (struck through when unsupported), notes ("scripts/ runs Python · 2.1 MB"), and a **toggle**. Repo skills say *always on*.
- **Warnings inline:**
  - **secret found**: `.env`, `*.pem`, `id_*`, `credentials*`, `*.p12`, or high-entropy `KEY=` lines. The file is never copied; the rest of the skill can be.
  - **same name**: the repo's copy wins for that engine's project folder; yours still lands in the home folder.
  - **too large**: over 10 MB, refused.
- **Sync:** *when* is either *on guest start*, or *on guest start and live to running guests* (the default). There is one card per guest of the project: synced N ago, a change waiting (busy, syncs after the turn), or asleep (syncs on wake).
- **Save:** one `PATCH /api/projects/{id}` with `skills`.

### Data and plumbing

- **Project field:**

  ```go
  // projects.go Project
  Skills *SkillPolicy `json:"skills,omitempty"` // nil = all (today's behaviour)
  type SkillPolicy struct {
    Mode string   `json:"mode"`          // "all" | "choose"
    On   []string `json:"on,omitempty"`  // ids: "rux:bake-off", "mac:release-notes", "plugin:acme-tools/ui-polish"
    Off  []string `json:"off,omitempty"` // in "all" mode, the exceptions
    Live *bool    `json:"live,omitempty"`
  }
  ```

- **Path to the guest:** the same path as named accounts.
  1. `project.Skills` is resolved at thread start into a concrete list and **pinned on the thread**, as accounts are (`server.go:132`).
  2. rux passes `rox up --skills a,b,c` (cf. `roxAccountArgs`, `accounts.go:138-146`).
  3. That lands in `contract.Launch.Skills`.
  4. `SyncSetup` filters `launcherSkills` by it (`push.go:185-199`).
  5. The guest's `~/.rox/synced.json` already handles removal.
- **Validation:** against `rix sync show --json` before the lock, as accounts are (`projects.go:297-305`).
- **Defaults:**
  - A new project gets `nil`, which means all, so nothing changes for existing users.
  - In *choose* mode, newly discovered skills are **off** until switched on. They're flagged *new* in the list.
  - An authority-wide default list in authority settings is open question 5.
- **Live sync:**
  - On save, or on a rescan that finds a change, rux runs `rix apply GUEST --only skills` for each running guest of the project.
  - It runs **between turns**: the runner holds it while its agent is mid-turn. Claude Code and Codex read the skill list at session or turn start, so a skill never appears halfway through a tool call.
  - Asleep guests sync on wake.
- **Conflicts:**
  - Same name in two home sources: `~/.agents/skills` wins for Codex and `~/.claude/skills` for Claude (today's behaviour). The UI shows one row with both sources.
  - Repo vs home: the engine's own precedence applies (the project folder wins), and the UI says so.

### Security

- **Skills run code.** The toggle is the trust decision, and the explainer says so.
- **Default-deny files:** `.env*`, `*.pem`, `*.key`, `id_rsa*`, `*.p12`, `credentials*`, `.netrc`, `.git/` (already skipped), and anything over the size cap. The scan runs on the vault host before the archive is built.
- **Symlinks:** stop following symlinks that point outside the skill folder (`push.go:557` follows them today). This is worth fixing now, independent of the UI.
- **No settings or hooks:** plugin hooks, `settings.json` hooks and stdio MCP stay excluded, as today (`push.go:154-157`, `:240-251`).
- **Remote runtimes** (fly, railway, proxmox): the same list. The sync card shows *remote* so it's clear the files leave the machine.
- **Audit:** each sync records skill ids and content hashes in the guest's `synced.json` and on the thread, so "what did this agent have" is answerable later.

## 8. Phased plan

| # | Phase | Size | Ships |
| --- | --- | --- | --- |
| 0 | **Doc fix** | XS | `docs/rux/lead-and-sub-agents.md` no longer describes the removed strip. Symlink containment in rix skill sync. |
| 1 | **Agents in a thread, separate guests** | M (1–1.5 wk) | `start_thread` gains `name/role/engine/account`. `AgentSummary` and `agent.status`. Web roster, combined timeline (milestones) and drill-down route. TUI AGENTS block and nested list. Uses today's one-guest-per-thread. |
| 2 | **Results and fan-in** | M (1 wk) | `report_result`, `wait_agents`, `agent_status`. Compare view. `/bake-off` shipped as a rux skill. The results view can start as `rux ui` output. |
| 3 | **Shared guest + worktrees** | L (2–3 wk) | `placement: shared`, worktrees per writer, `access: read`, guest ownership by the task, slot sizing, per-agent ports. |
| 4 | **Spend and limits** | M (1 wk) | Per-thread token counting and pricing at the model proxy. `budget` enforced at the proxy and runner. Cards and caps in the UI and monitor. |
| 5 | **Skills settings** | M (1–1.5 wk) | `/api/skills` inventory, `project.Skills`, `rox up --skills` → rix filter, secret scan, settings section, sync cards (on start). |
| 6 | **Live sync, harness skills, plugins** | M | Live sync between turns, the harness `read_skill`, plugin skill rows. |
| — | Claude Code Task grouping | S | Group by `parent_tool_use_id` in the transcript. Independent; any time. |

Phases 1 and 5 are independent and can run in parallel.

## 9. Open questions for the user

1. **Direct messages to an agent:** allowed (the recommendation, with a copy to the orchestrator's timeline), or only through the orchestrator?
2. **Default placement:** shared guest from day one (needs phase 3), or ship phase 1 on separate guests first? The recommendation is separate guests first: it is less work and proves the UI.
3. **Orchestrator engine:** keep "Claude Code only" (as for managers), or allow Codex orchestrators once `wait_agents` exists?
4. **Who picks:** always the user (the recommendation), or allow a skill to auto-pick when the reviewer's score gap is large and tests pass?
5. **Skills defaults:** in *choose* mode, are new skills off (the recommendation) or on? Do we want an authority-wide default list that projects inherit?
6. **Where "your skills" come from in a quorum:** the vault host (today's rix behaviour, the recommendation) or the machine the user is on?
7. **Cost for sign-in plans** (ChatGPT, Claude subscriptions): show tokens and "quota" only, or estimate an API-price equivalent (which `thread_stats` deliberately hides today)?
8. **Should a task appear as one row in the PACK tree** (with agents as its children) **or as N threads?** The recommendation is one row, with agents nested.
