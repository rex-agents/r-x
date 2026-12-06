---
sidebar:
  order: 10
---

# Projects and managers

In [`rux serve`](serve.md), threads are grouped into projects, and each project has a manager thread that runs workers for you.

## Projects and managers

Threads are grouped into projects, one per repo; blank threads go in `scratch`. A project has defaults
for new threads (branch, model, effort, and the guest's CPUs and memory) and notes that every thread in it
gets in its system prompt. The guest size defaults (`PATCH /api/projects/ID {"cpus": 4, "memory": "8G"}`,
or project settings in the app; `0` and `""` clear them) apply to each new thread that doesn't set its own;
see [guest size](serve.md#guest-size). A project can also be [zoned](#zoning-a-project) to the kinds of
guest its threads may run on; in a pack, a thread goes only to an authority that can run one of those
kinds *and* is big enough for its size.

The project page is a conversation with the project's **manager**: a long-lived thread, started by
your first message, with the repo checked out. It runs worker threads through an MCP server that
`rux serve` provides on the runner listener (`/mcp`), scoped to its own project: it can start,
message, read, interrupt and remove workers, view their shared files, and edit the project notes.
When one of its workers finishes a turn or fails, it gets a `[rux] ...` message automatically.
Workers push branches; only you merge.

**A worker is a thread, not the manager's agent.** Each one is a thread of its own in the project, with
its own guest, conversation and page, listed under the project like any thread. The manager only
started it: the thread records that (`started_by`, `worker: true` in `/api/threads` and `/api/pack`), and
the manager is told when it finishes a turn, can wait for it (`wait_agents`), read it, message it,
interrupt it and remove it, all **by thread id**. `start_thread`'s reply links it as `rux:thread/ID`.
Workers have no agent name or role, aren't in the manager's roster, rounds or results, and their spend
isn't the manager's: each is a task of its own, with the project's default limit. They're in the sidebar under
their project like any thread; the manager's details panel doesn't list them again. Only a [task's
agents](lead-and-sub-agents.md#tasks-and-their-agents), which run in their task's guest (or one the task
started for them) and report into its results, are agents.

### Adding a project

There are two ways, both through the API (`rux thread start` in a checkout makes its project too: the
checkout's own directory, or the GitHub repo of its origin remote):

- **From GitHub**: pick one of your repositories, or type owner/name or a URL. `POST /api/projects {"repo": "acme/web"}`
  makes the project (or returns the existing one). Every thread clones the repo in its own guest, set up
  by the repo's [`.rox.json` and `.rox.sh`](#the-repos-roxjson-and-roxsh) when it has them.
- **From a local directory** on the authority's machine: `POST /api/projects {"dir": "/Users/you/code/app"}`.
  The directory must be inside your home directory and the root of a git checkout, with at least one commit,
  a branch checked out and a remote. rux never runs `git init` or changes the directory; the error says what
  to do instead. The project's ID and name come from the directory name (made unique with `-2`, `-3`... if
  taken). If the remote is a GitHub repo it's kept as the project's `repo` for display and links; threads
  still use the local copy. The project records the authority that owns the directory (`authority`),
  because the directory only exists on that machine.

A local-directory project's threads (workers, the manager, and a task's agents started with `start_thread`) are
started with `rox up RUNTIME --local`, run inside the directory. That means:

- **Each new thread gets a snapshot of the directory as it is at that moment**: its commits (including
  unpushed ones) and its uncommitted, non-ignored files. The guest first clones the checkout's remote (the
  branch's upstream remote, else `origin`) and rox puts your work on top, so the guest has to be able to reach
  that remote, with the keys rox lends it for the clone. The copy lands in `~/<directory-name>` in the guest
  and the runner works there instead of cloning.
- **Changes in the guest don't flow back** unless the thread pushes them. Later edits on the host don't reach
  threads that already exist either.
- The checkout's own `.rox.json` and `.rox.sh` apply, and the project's branch setting is ignored (`--local`
  copies whatever is checked out).
- Only local runtimes work (`container`, `linux`, `macos`). `fly`, `railway`, `proxmox` and `proxmox-vm` guests, an
  existing guest (`guest`) and unsandboxed `placement.local` threads are refused with an error.
- Threads for the project always run on the authority that owns the directory. In a pack, a request for the
  project is placed there whatever the leader would choose, and one pinned to another authority is refused.

### The repo's .rox.json and .rox.sh

A thread in a repo project gets the setup `rox up` would give that repo. When the thread starts, the
authority looks for rox's [project files](../rox/project-settings.md) at the tip of the thread's branch
(or the default branch). It does a shallow fetch of just the commit and its trees, plus `.rox.json` itself,
using the same GitHub token the guest gets, so private repos work too.

- **Neither file:** nothing changes. rux starts an empty guest (`rox up RUNTIME --no-project`) and the
  runner clones the repo into `~/work/NAME`.
- **`.rox.json`, `.rox.sh` or both:** rux runs `rox up RUNTIME --project NAME --repo URL --branch BRANCH --clone-here --hook-output --no-git-agent`.
  rox fetches the branch on the authority and copies it into the guest as a Git bundle
  ([`--clone-here`](../rox/creating-guests.md#rox-up)), so the guest still gets no SSH keys or token while
  it's set up. rox then applies `.rox.json` (image, CPUs, memory, prebuild, agents), and either runs
  `.rox.sh` or uses the project image it was baked into. A changed `.rox.sh` rebuilds that image, as it
  does for `rox up`. The runner works in rox's checkout, `~/NAME`. The setup log says which files it found.
- **`.rox.sh`'s output** streams into the thread's setup log. If it fails, so does the thread, with the
  error `rox up failed: the project's .rox.sh failed on BRANCH…`, and the guest is kept for `rox shell`, as
  rox does. A `.rox.json` that rox rejects fails the thread with rox's message.
- **In an existing guest** (`guest`), rux adds the branch with `rox add GUEST --project rux-THREAD --clone-here --no-agents …`.
  The checkout lands in `~/rux-THREAD`, and `.rox.sh` runs there.
- **If the authority can't read the branch** (a network error, or no access), the thread starts as if it had
  neither file, and the setup log says why.

What wins when settings disagree:

1. What rux sets wins over `.rox.json`. That covers the thread's `cpus` and `memory`, the project's
   resource defaults in rux, the runtime (from the request or the project's [zone](#zoning-a-project)) and
   the zone's container engine. `.rox.json`'s `backend` is therefore never used, because rux always names the runtime.
2. `.rox.json` wins over rux's built-in defaults. A `.rox.json` that sets `memory` for the thread's runtime
   replaces `rux serve --memory` (4G for containers). This also holds for local-directory projects.
3. Agents add up: rox installs the thread's agent and any agents `.rox.json` lists.
4. Settings that only make sense on your own machine never reach a thread. `.rox.local.json` isn't read,
   because rux runs rox outside any checkout. rox itself rejects launcher-only keys in `.rox.json`, such as
   `engine`, `user` or `identity`.

Sub-agents started with `rux agent` already get all of this, because they run a full `rox up --repo` with
your own Git access. Local-directory projects get it through `--local` (see above), except that no project
image is used.

Adding a local directory, and the directory browser behind the picker (`GET /api/fs/dirs`), is only allowed
from the machine itself: over the authority's unix socket or from loopback. A request that came through
`tailscale serve` (or any proxy that sets `Tailscale-User-Login`, `X-Forwarded-For` or `Forwarded`), or from
another host, gets 403. The web app on your phone can add GitHub projects but not directories.

### Zoning a project

A project's **zone** limits the kinds of guest its threads run on. Each entry names a rox runtime and,
for containers, the engine:

| Zone value | Where threads run |
| --- | --- |
| `container` | a container on any engine |
| `container:apple`, `container:docker`, `container:podman` | a container on that engine (rox's engine `container` is Apple's) |
| `linux`, `macos` | a Tart VM (Apple Silicon Macs). `macos` covers `macos:xcode` too, as `container` covers every engine |
| `macos:xcode` | a Tart macOS VM from the authority's Xcode template, for the iOS Simulator ([iOS guests](../rox/templates.md#ios-guests)) |
| `proxmox`, `proxmox-vm` | an LXC container or a Linux VM on a Proxmox VE node, over Tailscale |
| `fly`, `railway` | a cloud guest, over Tailscale |
| `host` | no guest: the runner runs unsandboxed on the authority's machine (`placement.local`) |

**`host` is off unless a zone lists it.** An unzoned project allows every guest type but not `host`, so
`"placement": {"local": true}` (and `local` in the TUI's new-thread form) is refused for it, with an error
saying to add `host` to the zone. This is a change: before zoning, any project could run threads on the
host. To keep doing that, zone the project with `host` plus the guest types it may also use, e.g.
`rux project zone acme-web container host`. A zone of `host` alone runs every new thread on the host.

Set it from the authority's machine, or in the app's project settings (the **zone** checkboxes; `host`
is unchecked by default and carries a warning):

```sh
rux project ls                                   # projects, their zones, and how many threads are outside them
rux project zone acme-web                        # show one, with the threads outside its zone
rux project zone acme-web container:docker fly   # zone it (replaces the zone)
rux project zone acme-web --clear                # unzone it
rux project zone container:podman                # this checkout's project (from its origin remote)
```

It's stored in the project's file as `"zone": [...]` and served on `GET /api/projects` and
`GET /api/projects/{id}`; `PATCH /api/projects/{id} {"zone": [...]}` sets it (`[]` clears it) and returns
the project with its `flagged` threads. Unknown values are refused with the list of valid ones. Agents in
threads can't change it: `rux project` refuses to run in a thread, and the guest settings API doesn't
expose it.

#### What each authority can run

Every authority checks which of these it can run, at startup and every 10 minutes:

- `macos`, `linux`: Apple Silicon, with `tart` installed and `tart list` working.
- `macos:xcode`: `macos`, and a macOS template marked `xcode` in rox's config (`rox template ls --json`;
  build one with `rox template macos --xcode`). Without one, `rux authority caps` says so.
- `container:apple`: Apple Silicon, with Apple's `container` CLI installed.
- `container:docker`, `container:podman`: the engine installed and running (`docker info`, `podman info`).
- `fly`, `railway`: the CLI installed, signed in (`fly auth whoami`, `railway whoami`, or `FLY_API_TOKEN`,
  `RAILWAY_TOKEN`), and Tailscale running, which cloud guests use to reach rux.
- `proxmox`, `proxmox-vm`: rox's config has a `proxmox` section whose node answers with the API token
  (`GET /version` and `/nodes`, 15 s timeout) and a `template` (or `vm_template`), `ssh-keyscan` is installed,
  and Tailscale is running, which Proxmox guests use to reach rux.
- `host`: always.

`rux authority caps` shows the result and why the rest are missing; `--refresh` checks again now.
`GET /api/capabilities` serves it and `POST /api/capabilities` re-checks. Each authority reports its list
to the pack as `host.caps` in `GET /api/pack`; `rux authority status` and the monitor (each
host's card, "can run", in the app and the TUI) show every authority's.

#### Where it's enforced

The zone applies wherever a guest is chosen for the project's threads (workers, the manager, and
sub-agents from `start_thread`, which takes an optional `runtime`):

- **Placement.** In a pack, the leader only places a thread on an authority that can run a kind of guest
  the zone allows (or the one asked for), the one with the most free slots among them. Pinning to an
  authority that can't fails with 409, naming what it can run. An authority that hasn't reported its
  capabilities yet (just started, or an older rux) is skipped for a zoned project, and pinning a zoned
  project's thread to it fails saying so; an unzoned project can still use it. The zone travels with the placed request; the authority that runs it also applies its own project's
  zone (the thread gets what both allow).
- **The type.** A thread that names a `runtime` the zone doesn't allow fails with a 400 that names the zone;
  one the authority can't run fails naming what it can. `runtime` also takes `container:ENGINE`, which runs
  `rox up container --engine ENGINE`. A thread that doesn't name one gets a type both the zone allows and
  the authority can run: a container if there is one (on the host's default engine when it can), else the
  first in the order `container:*`, `linux`, `macos`, `macos:xcode`, `proxmox`, `proxmox-vm`, `fly`, `railway`.
- **Xcode guests.** `runtime: "macos:xcode"` (or a zone that allows only that) runs
  `rox up macos --image TEMPLATE`, where `TEMPLATE` is rox's Xcode template (the default template if it
  has Xcode, else the first that does), recorded on the thread as `guest_image`. Unless the thread or its
  project sets a size, the guest gets 6 CPUs (on a host with more) and 12G of memory (8G, or the template's own size, on a smaller
  host). Before the runner starts, the guest runs `xcrun simctl help`; if that fails, the thread fails with
  `rox up failed: this guest can't run the iOS Simulator from template …` and how to rebuild it. `runtime: "macos"`
  always means the default template, even in a zone of `macos`.
- **Existing guests.** A `guest` is checked with `rox inspect`; one of another kind is refused. rox reports
  an Xcode guest as `macos`, so a zone of only `macos:xcode` refuses existing guests; zone it `macos` to attach one.
- **The host.** `placement.local` needs `host` in the zone (above).

#### Flagged threads

Threads already running keep their guests. Those that no longer fit are **flagged**, not stopped: when a
zone change leaves their guest outside it, or when their authority can no longer run their guest's type
(Docker stopped, say: `"host demo can no longer run container:docker"`, from its latest capability check).
The flag is worked out each time it's shown, so it clears when the zone or the capability comes back. It shows as
`zone_flag` on the thread in `GET /api/threads`, `GET /api/threads/{id}` and the pack's thread summaries
(e.g. `"runs on linux, outside zone container:podman"`), `flagged` on the project, a ⚠ line in the app's
thread lists and the nav view's tree and list, `rux project ls` and `rux project zone`, and the manager's `list_threads`.
Remove a flagged thread and start it again to move it. Threads in an unzoned project that run on the host
(from before `host` became opt-in) are flagged as outside the zone. A thread on a container whose engine
rox chose is flagged once rux has asked rox which engine it got.

A local-directory project's zone must include `container`, `linux` or `macos`, which can take a copy of
the checkout.

Managers also have a `thread_stats` tool, and answer "how's it going?" with a [dashboard](rich-ui.md). Project settings is also where you turn [actions](actions.md) on.

### Model accounts

Opt-in: this appears only once rix has a [named model account](../rix/accounts.md) (`rix auth claude --account work`,
`rix secret set GEMINI_API_KEY --account research`, …). A project can then choose, per model provider, which
account its new threads use; a provider it doesn't list uses the default account.

- **App:** project settings → *model accounts*, a picker per provider that has at least one named account.
- **CLI:** `rux project accounts [PROJECT]` shows them; `rux project accounts web anthropic=work openai=client-x`
  sets them (`anthropic=default` drops one), `--clear` goes back to the defaults, `--json` prints the project.
- **API:** `PATCH /api/projects/{id}` with `{"accounts": {"anthropic": "work"}}` replaces the whole choice (`{}` clears
  it); `GET /api/projects/{id}` returns it; `GET /api/accounts` lists the named accounts this authority's rix has,
  `{"providers": {"anthropic": ["work"], "gemini": ["research"]}}` (empty when there are none).

Keys are the model proxy's provider names: `anthropic` (Claude Code threads and `anthropic/…` harness models), `openai`
(Codex threads), `gemini`, `openrouter`, or any provider in `harness.json` that has a `key`. Where this authority's
own rix is the vault, a name rix doesn't have is refused; with the pack's vault host it's checked when used.

**Pinned per thread.** A thread records its accounts when it's created (`accounts` on the thread, shown as e.g.
`claude · work` in the app's thread header and details, the thread lists, the TUI's composer row, and `list_threads` /
`read_thread`). Changing the project affects new threads only. The project's manager uses the project's accounts,
and the workers it or the lead starts get the project's accounts at that moment; a worker's own sub-agents use its
accounts. The lead uses the defaults. There's no per-thread choice: the create API ignores `accounts`. See the
[model proxy](credentials.md#named-accounts) for how a request finds the credential, and the
[monitor](authority.md#the-monitor) for spend by account.

### Skills

Skills are folders (a `SKILL.md` plus files) that Claude Code and Codex load on demand. A project chooses which
of the machine's skills go into its guests; the repo's own come with the checkout.

**Where they come from.**

| Source | Where | In the guest |
| --- | --- | --- |
| The machine | `~/.claude/skills`, `~/.codex/skills`, `~/.agents/skills` on the machine whose vault the thread uses: this one, or in a [pack](quorum.md) the **vault host** (a thread on the leader vault). rix copies them ([agent setup sync](../rix/agent-setup-sync.md)). | The same folders |
| The repo | `.claude/skills`, `.agents/skills` on the project's branch (or in its directory). Always on. | Come with the checkout |

**Which engine can use a skill** follows from the folder it's in: Claude Code reads `.claude/skills`; Codex reads
`.codex/skills` and `.agents/skills`. So a skill in `~/.claude/skills` reaches Claude Code threads only. rux's harness
loads no skills yet. The app shows this as engine chips, struck through where an engine can't use the skill.

**Choosing.** Each project is either *all on* (every skill, as rix always synced) or *choose for this project*
(only the ones switched on). The authority has a **default list** (authority settings → *Skills*, or
`rux authority skills`); a project with no choice of its own follows it, and a project that starts choosing starts
from what it gets now. The default default is *all on*, so nothing changes until someone chooses. In choose mode a
skill that appears later is **new**, and off until switched on.

- **App:** project settings → *skills*: skills grouped by source, a toggle each, engine chips, a filter, warnings, and
  the sync status of each of the project's guests.
- **CLI:** `rux project skills [PROJECT]` lists them; `--choose`, `on NAME...`, `off NAME...`, `--all`,
  `--default` (follow the authority's), `--json`. `rux authority skills` does the same for the default list.
- **API:** `GET /api/skills?project=ID` (without `project`: the default list); `PATCH /api/projects/{id}` with
  `{"skills": {"mode": "choose", "enabled": ["go-testing"]}}`, or `{"skills": null}` to follow the default;
  `PUT /api/skills/default` with the same object; `POST /api/skills/rescan?project=ID` reads the skills again.

**Warnings.**

- **secret found:** a file in the skill looks like a credential (by name, such as `.env` or `id_rsa`, or by content,
  such as an AWS, OpenAI, Anthropic or GitHub token). It's never copied; the rest of the skill is. See
  [skill sync hardening](../rix/agent-setup-sync.md#skill-sync-hardening) for the rules, links and the size cap.
- **same name:** the repo has a skill of the same name. The repo's copy wins inside the project: the machine's isn't
  sent to its guests at all (Claude Code would otherwise prefer the personal one).
- **too large:** over 10 MB or 2,000 files; never copied.

Skills can run code: switching one on is a trust decision for the project's agents.

**When guests get them.** A new guest gets the project's list at start (`rox up --skills`; in a pack, rux fetches
the chosen skills from the vault host, which audits it as `skills`, and passes them with `--skills-from`). After a
change, or a *rescan* that finds one, running guests get the new list **between turns**: rux waits until the thread
is idle, runs `rix apply GUEST --setup-only --skills ...`, and holds the thread's next message until it's done. A
guest that's busy shows *change waiting*; one that's asleep syncs when it wakes, before the runner restarts. When
an engine notices a new skill (next turn or next session) is up to the engine. A thread placed on another
authority in the pack takes the policy of the project it was placed from. Guests rux didn't start (a shared guest)
keep what they have.

## The lead agent

Above the projects is your **lead agent**: the authority's own agent, on the leader node at the top
of the nav view (in the web app and the `rux` TUI). It starts with your first message there, as a
thread of kind `lead` (`POST /api/lead {"text"}` starts it or messages it). It has its own guest and
the same MCP tools as a manager, across every project: `list_threads` shows every thread with its
project (managers included), `send_message` reaches any of them, and `start_thread` takes a
`project`. It's told to hand work inside one project to that project's manager, and to start workers
itself for quick or cross-project jobs. Like a manager's, the lead's workers are threads of their own in
their projects, not its agents. The monitor is on its own button (`m`). When you ask it to do something in
your workspace, it uses your open screen with `screen_look` and `screen_act`
([agents on your screen](screen-driving.md)).

## Where a task's agents work

A task's agents share the task's guest by default, each in a worktree of its own. A project's
**`agent_workspace_default`** changes what they get when the orchestrator doesn't say: `auto` (the
default: a worktree when it can, a guest of its own when it can't), `worktree`, `shared` (the task's
checkout itself) or `own-guest`. Set it in the project's settings (**agents**), with
`rux project workspace [PROJECT] [auto|worktree|shared|own-guest]`, or with
`PATCH /api/projects/{id} {"agent_workspace_default": "own-guest"}`. The orchestrator can still ask for any
mode per agent, `none` included; see [workspaces and access](lead-and-sub-agents.md#workspaces-and-access).
The auto-pick settings of earlier builds (`auto_pick`, `auto_pick_max_lines`, `auto_pick_reviewer`) are
ignored: rux never keeps an agent's work without your answer to a
[decision](lead-and-sub-agents.md#decisions).
