---
sidebar:
  order: 1
---

# Authorities, threads and the pack (design contract)

Status: design contract for the authority/quorum rework. Parallel branches implement it; anything a
branch needs to change here must be called out in its report.

## Words

| Word | Meaning |
| --- | --- |
| **host** | A machine (Mac or Linux) that can start rox guests. |
| **authority** | The rux daemon on a host (`rux authority`, evolved from `rux serve`). Owns that host's threads, sub-agents, guests and its local vault access. |
| **thread** | A project agent that manages sub-agents (previously "lead"; in `rux serve`, threads and managers). Runs in a rox guest by default. |
| **sub-agent** | An agent a thread runs inside its own work: one its engine spawns in-process, or a task's agent. A thread a project's manager or the lead starts is a thread of its own (a worker), not a sub-agent. |
| **quorum / pack** | Authorities joined together. |
| **pack leader** | The authority that aggregates the pack's hosts and workloads, and places new work. |
| **vault host** | The authority whose rix serves credentials to the pack (default: the pack leader at quorum creation). |

## CLI

| Command | Does |
| --- | --- |
| `rux` | Starts the local authority if it isn't running (detached, `~/.rux/authority.sock` + HTTP), then opens the [terminal UI](tui-next.md): the web app's workspaces, drawn in the terminal. |
| `rux agent [PROMPT]` | Today's harness TUI (`runHarness`), in the current context: on the host, or inside a VM. Flags unchanged (`--model`, `--agent-model`, `--effort`). |
| `rux agent spawn\|ls\|read\|send\|wait\|focus\|stop` | Deprecated (hidden from `rux help`, still run for one release with a notice): see [the replacements](threads-cli.md#deprecated-the-rex-pane-commands). |
| `rux thread ls\|open\|start\|archive` | The authority's threads by id or name: see [`rux thread`](threads-cli.md#rux-thread). |
| `rux authority [start\|stop\|status\|logs\|tree\|caps\|push]` | Manage the daemon, list, test and revoke the devices that get [notifications](notifications.md) (`push devices\|test\|revoke`) and set the [tree rendering](theming.md#tree-rendering) (`tree all\|focused`). `status` shows its name, which is its host's ([below](#the-authoritys-name)). `start --foreground` is what `rux serve` used to be. `rux serve` stays as a hidden alias of `rux authority start --foreground`. |
| `rux quorum create\|join HOST\|leave\|status\|promote HOST\|policy` | Pack membership (see below). |
| `rux PROMPT...` | Gone: an unknown command (exit 2). Use `rux agent` or `rux claude`. |

## Where work runs

- Default: every thread and every sub-agent runs in its own rox guest.
- Opt-out: `--local` on `rux agent` / thread creation (`"placement": {"local": true}`) runs on the host itself, for
  projects whose [zone](projects-and-managers.md#zoning-a-project) lists `host` (unzoned projects don't allow it).
- Pinning: `"placement": {"authority": "NAME"}` (CLI `--on NAME`) pins to an authority; otherwise the pack leader places it.
- A thread in a VM runs `rux agent` under `rux runner` (the existing serve runner). It spawns sub-agents
  by calling its authority's guest MCP endpoint (`/mcp`, thread-scoped token), which forwards placement to the leader.

## Credentials: the model proxy and the vault

- Model keys never enter guests. Each authority serves a **model proxy** on its guest listener:
  `/proxy/anthropic/...`, `/proxy/openai/...` (OpenAI-compatible). Guests get
  `ANTHROPIC_BASE_URL` / `OPENAI_BASE_URL` pointing at it and a thread-scoped token as the API key;
  the authority swaps in the real key. Claude Code subscription tokens (`sk-ant-oat…`) are injected
  the same way.
- The authority gets credentials from its **vault source**: `local` (its own rix) or `leader`
  (the vault host's authority over the quorum link). Precedence: spawn flag `--vault` > project setting >
  `~/.rux/authority.json` `"vault"` > pack default (`leader`). Outside a pack: `local`.
- Fetched credentials are held in memory only, with a TTL (default 10 min), never written to disk.
- GitHub token: `rux git-credential` → own authority → the thread's vault source. Action secrets → the
  thread's vault source. The repo picker and pull request cards → the authority's default vault source.
  A `leader` source never falls back to the member's own rix.
- Git SSH keys: the vault host's rix runs an `ssh-agent` per member guest; the member authority serves a
  relay socket (`/quorum/ssh-agent/{guest}` WebSocket) that rox forwards into the guest. It applies to
  guests that get a Git agent (`rux agent` guests) on members whose vault is the leader's; thread guests
  clone over HTTPS with `--no-git-agent`. See [quorum: Git keys](quorum.md#git-keys).
- The vault host enforces a policy: `{"members": {"NAME": {"allow": ["ANTHROPIC_API_KEY", "github", ...]}}}`
  (`rux quorum policy`). Every vault request is audited (member, thread, secret name, time).

## Quorum

- Transport: HTTPS/WebSocket over the tailnet between authorities (`/quorum/*` on the authority's quorum
  listener, default port 7710). Membership auth: `rux quorum join HOST` prints a one-time code on the
  leader (`rux quorum create` / `rux quorum invite`); joining exchanges per-member bearer credentials,
  stored 0600 in `~/.rux/quorum.json`.
- Members are the source of truth for their own workloads. They push a **host report** to the leader
  every 2s and on change: `{"authority","host":{"os","cpus","mem","load","guests_max"},"threads":[...],"subagents":[...],"term"}`.
- Replicated config (small): members, succession order, vault host, vault policy, project defaults.
- Leader election: with ≥3 authorities, `hashicorp/raft` over the quorum link elects the leader and
  replicates the config log. With 2, no automatic failover: `rux quorum promote HOST`.
- Fencing: every placement carries the leader's raft term; authorities reject placements from an older term.
- During a failover, running work continues; placement requests queue on members and retry.
- Vault host is a separate role and does not move automatically. If it's unreachable: cached model keys
  keep working until TTL, Git push stops for relayed agents, new credentialed work fails with a clear
  error, members with `vault: local` are unaffected. The TUI and web app show "vault unreachable".
- Scheduling: pinned → that authority; else the member with the most free guest slots, then lowest
  load, then the requesting authority (locality) on ties.

## One API, two clients (TUI and web app in sync)

The TUI and the web app are both clients of the same authority HTTP API; neither has features or state
the other can't see. The web app's existing `/api/*` endpoints stay and gain:

| Endpoint | Returns |
| --- | --- |
| `GET /api/pack` | `{"leader","term","vault_host","vault_ok","authorities":[{"name","url","status","host":{...,"caps":[...]},"local":bool,"guests":[...],"nodes":[...]}],"clients":[...],"nodes":[...]}`. The top-level `nodes` are the [Proxmox nodes](#proxmox-nodes) the pack reaches, one per node; an authority's `nodes` are its own reads. `rux authority status` prints a `node:` line for each |
| `GET /api/pack/stream` | SSE: `pack` snapshots, then `pack.delta`, `pack.clients` and `thread.*` events. The single live feed both clients render from. Each open stream is a connected client (see below). |
| `GET /api/threads?authority=NAME` | Threads across the pack (each with `authority`, `guest`, `placement`, `subagents`). |
| `POST /api/threads` | Gains `placement` and `vault`. |
| `GET /api/capabilities` | `{"authority","kinds":[...],"missing":{kind: why},"checked"}`: the guest types this authority can run. `POST` checks again. |
| `GET /api/update` | `{"current","latest","available","method","command","url","checked","error","disabled"}`: the r-x release this authority runs and whether a newer one is out ([updates](updates.md)). It is also in `/api/pack` as each authority's `host.update`. `POST` checks GitHub now. |
| `POST /api/threads/{id}/restart` | Stops the thread's guest and starts it again with its runner (a guest whose disk went read-only). 409 for a guest rux didn't start; 507 while the host's disk is critically low. |

A thread's summary carries `health` when something keeps it from working: `{"storage","runner","runner_free","runner_read_only","undelivered"}` (a write to its files failed; its guest's disk is read-only, nearly full or failing writes; messages not delivered after 5 sends). Both clients show it as a banner on the thread, and show a host whose `host.disk_free` is under 5 GB or 5% of `host.disk` (warning) or under 1 GB (critical: new threads and guests are refused with 507). See [storage and delivery](serve.md#storage-and-delivery).

The leader serves the pack-wide view; a member's `/api/pack*` proxies to the leader (or serves its local
view, flagged `"degraded": true`, when there is none). Every mutating action in the TUI is a call to this
API; anything the TUI can do, the web app gets the same endpoint for, and the web app gains a pack view
(leader → project agents → threads) and a monitor (clients → hosts → guests). Shared Go types live in `internal/rux/authapi` (JSON tags are
the wire format; the web app mirrors them).

### Manager, guests and clients

The pack view carries three more things, all additive:

- **Thread `kind`.** A thread summary has `"kind": "manager"` when it is a project's manager (see [projects and managers](projects-and-managers.md)); it is omitted for every other thread. A manager's workers are the threads whose `parent` is the manager's id. `POST /api/projects/{id}/manager` with `{"text": ...}` starts a project's manager when it has none.
- **Guests.** Each authority in the pack lists the rox guests on its host in `guests`: `{"name","phase","backend","cpu","mem_bytes","mem_limit","thread","exposed"}`. `phase` is `running`, `stopped`, `starting`, and so on; `backend` is `container`, `linux`, `macos`, `proxmox`, `proxmox-vm`, `fly` or `railway`; `cpu` is a percent of one CPU; `thread` is the id of the thread whose `guest` is this one, if any. `exposed` lists the guest's ports the host's Tailscale serves, each `{"port","https","path","url","access"}`: `port` is the guest's, `https` and `path` are on the host's tailnet name, and `access` is `tailnet` (`rox serve`) or `public` (`rox funnel`); it is omitted when there are none. CPU and memory come from the host's container stats, which refresh while a pack stream or the overview is open. Guests travel in `pack.delta` with the rest of the authority.
- **Clients.** `clients` lists the UIs connected to the pack right now, each a live `GET /api/pack/stream` connection: `{"id","kind","device","authority","since","last_seen"}`. `kind` is `tui` or `web`: the TUI sends `X-Rux-Client: tui` and `X-Rux-Device: <host name>`, and anything else is `web`. `device` is `X-Rux-Device`, else the tailnet peer name or remote host. `authority` is the authority the client connected through. `last_seen` is refreshed on every keepalive (20 s). Each authority reports its own clients to the leader with its host report, so the leader lists every client exactly once, under the authority it came through; a member that proxies a stream to the leader sets `X-Rux-Via: <its name>` and the leader uses that name. The `pack.clients` event carries the whole list (`[]ClientInfo`) whenever clients connect or leave (not when only `last_seen` changes).
- **Proxmox nodes.** <a id="proxmox-nodes"></a>A [Proxmox VE](../rox/proxmox.md) node isn't an authority, but guests run on it, so the pack lists it as a host of its own. Each authority whose rox config has a `proxmox` section reads the node through its API every 10 s (5 s timeout per request, backing off to 2 min while it fails) and reports what it read in its `nodes`; the top-level `nodes` merges those, one per node. A node is `{"key","kind","name","url","fingerprint","via","down","status","error","missing","checked","version","cpu","cpus","cores","load","mem","mem_used","swap","swap_used","rootfs","rootfs_used","uptime","storage","storage_type","disk","disk_used","caps","guests"}`:

  | Field | Meaning |
  | --- | --- |
  | `key` | `proxmox:NODE@FINGERPRINT` (the SHA-256 of the node's TLS certificate, read on every connection, pinned or not), or `proxmox:NODE@HOST:PORT` before the node has been reached |
  | `kind`, `name`, `url` | `proxmox`, the node's name, its API |
  | `via`, `down` | the authorities that reach it, and those that report it unreachable |
  | `status` | `up`; `partial` when the token can't read part of it (`missing` lists what, with the privilege it needs); `unreachable` with `error` |
  | `checked`, `version` | when it was read (RFC 3339); the Proxmox VE release |
  | `cpu`, `cpus`, `cores`, `load` | CPU use in percent of all its CPUs, logical CPUs, physical cores, the 1/5/15 minute load averages |
  | `mem`, `mem_used`, `swap`, `swap_used`, `rootfs`, `rootfs_used`, `uptime` | bytes, and seconds |
  | `storage`, `storage_type`, `disk`, `disk_used` | the storage rox puts guests on (`proxmox.storage`), its type and bytes |
  | `caps` | the guest types an authority that reaches it can run there now: `proxmox`, `proxmox-vm` |
  | `guests` | `{"vmid","name","type","status","cpu","cpus","mem","maxmem","disk","maxdisk","uptime","tags","rox","thread","authority"}`: `type` is `lxc` or `qemu`, `cpu` is a percent of one CPU (as for `guests` above), `rox` marks the guests rox made (its `rox` tag), and `thread` is the thread using it, on `authority` |

  Two authorities' reads are the same node when they share its name and either the API's host and port (case and the default port 8006 aside) or the certificate's fingerprint, so one that reaches it by IP and one by DNS name still meet. The merged node is the most complete, freshest read, with `via` and `down` from all of them, and each guest takes its thread from whichever authority runs it. A node only authorities that are down report shows `unreachable`. Proxmox guests are also in their authority's `guests` (rox lists them); clients show them under the node instead. Nodes travel in `pack.delta` with the rest of the authority; clients merge the authorities' `nodes` themselves (`authapi.MergeNodes`) so a delta keeps them current.

## Environment

| Variable | Does |
| --- | --- |
| `RUX_AUTHORITY_URL` | attach to an already running authority at this URL instead of starting the local one |


## The monitor

`GET /api/monitor` is a dashboard the authority builds as one [rux ui](rich-ui.md) spec
(`{"at", "spec"}`), which any client that draws rux ui can render (the classic TUI and the old web
app did; the web app's Monitor workspace is built from its own blocks instead):

- **Summary**: hosts up, devices connected, guests running, ports exposed (warned when any is public), threads working, agent turns today and this
  week, and the Claude subscription's 5-hour use when it's known.
- **Claude subscription**: a meter per limit (5-hour, weekly, weekly per model) with when it resets,
  from Anthropic's usage endpoint (what Claude Code's `/usage` shows). That needs the credential in
  rix to be a subscription token with the `user:profile` scope; otherwise the card says why.
- **Activity**: agent turns per day for two weeks and per project. (No spend: on a subscription the per-turn price is an API estimate, which misleads.)
- **Spend by account** (only once a [named model account](../rix/accounts.md) exists, in this authority's rix or
  pinned by any thread in the pack): a tile and a row per provider and account (`claude · work`, `claude · default`,
  `gemini · research`) with the estimated cost today, over the last 7 days (today included) and all time, tokens,
  whether it's billed (an API key) or covered by a plan (a Claude subscription or ChatGPT sign-in), the account's
  quota when the provider reports one, and the thread count; then each thread's 7-day cost beside its account and
  authority. It covers every thread in the pack: each authority counts its threads' cost in its own local days and
  reports `cost_today` / `cost_week` on its thread summaries. The figure is the [model proxy's estimate](spend.md) for
  every engine, Codex and the harness included; only a thread the proxy never saw falls back to its engine's report
  (Claude Code's, or **not tracked**); a `*` marks an account where only some threads are tracked.
- **Connections**: your devices (the web app and terminal UIs holding the pack feed), the hosts they reach (Proxmox nodes too, with a PVE badge and the authorities they're reached through; their guests and the threads using them hang off the node, and guests rox didn't make are one "other guests" box),
  and each host's guests, live links animated.
- **Hosts**: a card each, with CPU and memory for the last six hours and the guest slots in use,
  and what it can run (the guest types placement matches against a project's zone; `host` is marked).
  The authority samples the pack every 30 seconds and keeps a day. A Proxmox node gets a card too: Proxmox VE release, CPUs, memory and uptime, who reaches it, its CPU, memory and disk history, meters for CPU (with load), memory (with swap), the guest storage and the root disk, guests running and stopped, a table of rox's guests with the thread using each, the other guests by name, what can run there, and what the API token can't read.
- **Guests**: a table (host, phase, backend, CPU, memory, exposed ports, thread) and the running guests' CPU over
  the last two hours.
- **Tailscale**: every guest port a host serves to the tailnet ([`rox serve`](../rox/funnels-and-tailscale.md#rox-serve)) or the
  internet (`rox funnel`): host, guest, `guest:https` ports (with the path when it isn't `/`), access
  (`tailnet` or `public`) and the URL.

A client refreshes it every ten seconds or so; the samples behind it are kept for a day.

## The authority's name

An authority is named after the machine it runs on: the host name without its domain
(`Chriss-MacBook-Pro.local` is `Chriss-MacBook-Pro`; on macOS, the local host name from System Settings ›
General › Sharing). Nothing is stored and there is nothing to set: the name is read when it's used (at
most a few seconds stale), so renaming the machine renames the authority. In a [pack](#quorum) the authority
keeps the name it created or joined the pack under, since the other members know it by that; leave
and join again to take the new one. There is no mascot and no first-run setup.

| Endpoint | Does |
| --- | --- |
| `GET /api/persona` | `authapi.Persona`: `{"name"}`. `GET /api/overview`'s `host.name` is the same name. |

The name shows in the apps' headers, in `rux authority status`, and is what threads are told they work for.

Settings hold the **theme** (`GET|PUT|DELETE /api/theme`, saved in
`theme.json`, published as `theme` events on the pack feed); see [settings and themes](theming.md).

Authority settings also hold the **default skills list** (`skills.json`, `GET /api/skills`, `PUT /api/skills/default`,
`rux authority skills`): which of the machine's skills go into the guests of projects that haven't chosen their own.
See [skills](projects-and-managers.md#skills).

## Rex is optional: the rex rox hook

rox must not assume a Rex server on every host or guest. Everything Rex moves behind rox's hook
protocol (`docs/rox/rix-contract.md`) as a second provider:

- rox gets **multiple hook providers**: `"hooks": ["rix", "rex"]` (also `ROX_HOOKS=rix,rex`), called in
  order per event; replies are merged (`done`/`warnings` concatenated; the first non-empty
  `agent_socket`/`forward`/`known_hosts` wins). Default: each of `rix`, `rox-rex` found on `PATH`.
- New events for the Rex provider: `post-boot` (install and start Rex in the guest), `post-provision`
  (create the project's Rex session; reply gains `"session"`), `resume` (restore the Rex tunnel),
  `down` (remove the Rex host entry), and `open-shell` (open a shell in the Rex app).
- The hook program is `rox-rex` (built from this repo, `cmd/rox-rex`), and holds `rexbridge`, Rex
  host registration, the app-opening code and `rox-rex install`.
- rox core uses plain SSH (and the tailnet for guests on other hosts) for `exec`, `shell` and the
  remote host path; remote hosts become authorities (`rox up --host NAME` goes through that host's
  authority when rux is present, else SSH over the tailnet). It never needs Rex.
- rux uses Rex panes only for `rux agent spawn` when `REX_SESSION` is set; nothing in a
  guest or an authority requires Rex.

Implemented as: `"hooks": ["rix", "rox-rex"]` (the provider is named `rox-rex`, not `rex`), `ROX_HOOKS`, the
reply fields `session` and `endpoint`, the `open-shell` event, and a host-transport interface in rox
(`docs/rox/remote-hosts.md#host-transports`) for the authority to implement. See `docs/rox/rex-hook.md`.
Without `REX_SESSION`, `rux agent spawn` runs the sub-agent headless and `rux agent read` prints its log.
