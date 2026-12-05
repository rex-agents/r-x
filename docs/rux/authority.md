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
| `rux` | Starts the local authority if it isn't running (detached, `~/.rux/authority.sock` + HTTP), then opens the **authority TUI** attached to the pack leader (or the local authority when not in a pack). |
| `rux agent [PROMPT]` | Today's harness TUI (`runHarness`), in the current context: on the host, or inside a VM. Flags unchanged (`--model`, `--agent-model`, `--effort`). |
| `rux agent spawn\|ls\|read\|send\|wait\|focus\|stop` | Deprecated (hidden from `rux help`, still run for one release with a notice): see [the replacements](threads-cli.md#deprecated-the-rex-pane-commands). |
| `rux thread ls\|open\|start\|archive` | The authority's threads by id or name: see [`rux thread`](threads-cli.md#rux-thread). |
| `rux authority [start\|stop\|status\|logs\|rename\|mascot\|tree\|caps\|push]` | Manage the daemon, list, test and revoke the devices that get [notifications](notifications.md) (`push devices\|test\|revoke`), name it (`rename NAME`), draw its mascot (`mascot "DESCRIPTION"`, `mascot --reset`) and set the [tree rendering](theming.md#tree-rendering) (`tree all\|focused`). `start --foreground` is what `rux serve` used to be. `rux serve` stays as a hidden alias of `rux authority start --foreground`. |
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

## The authority TUI

Node graph, left to right: **leader → project agents → threads**, with a preview column on the
right (the selected node's last events, files, cost). rux's existing palette (`harness_palette.go`); the
animated T-rex (`harness_logo.go`) shows in SETTINGS. WORK is **LEAD → PROJECTS → THREADS** (a project's manager and its workers), drawn as a tree or a list (`v`). MONITOR is a dashboard (see [the authority TUI](authority-tui.md#monitor)), with **CLIENTS → HOSTS → GUESTS** columns behind `g` (see [the authority TUI](authority-tui.md)). Header tabs: `PACK` `MONITOR` (an open conversation shows as a `PACK › project › thread` breadcrumb); header
right: live/degraded dot, leader name, term, vault status, uptime. Footer: breadcrumb and key hints
(`←↑↓→` move, `enter` open, `n` new thread, `v` tree or list, `z` focused or all, `m` monitor, `,` settings, `a` archived, `?` help, `q` quit). `enter` on a
thread opens it (its conversation, the same as the web app's thread page); `n` creates a thread via
`POST /api/threads`.

## Persona and first run

An authority has a **name** (`authority.json`) and may have a **mascot** (`mascot.json`) that replaces the
T-rex. Both come from the first-run setup, which the TUI and the web app run through the same endpoints:

| Endpoint | Does |
| --- | --- |
| `GET /api/persona` | `authapi.Persona`: `{"name","host_name","setup","mascot","default"}`. `setup` is false while the authority has no name, which is when a client shows the setup screen. `default` is the T-rex mask. A client that gets 404 is talking to an older authority and skips setup. |
| `PUT /api/persona/name` | `{"name"}`: 1 to 32 lowercase letters, digits and hyphens. Saved to `authority.json` and applied live, including to the pack. 409 when the authority is in a pack (leave it first). |
| `POST /api/persona/mascot` | `{"prompt","save"}`: the authority asks its model for a mascot, checks it, retries once, and returns it (`authapi.Mascot`: `prompt`, `mask`, `colors`, `model`, `created`). Without `save` it is a preview. 502 when the model can't produce a valid one; the old mascot stays. |
| `PUT /api/persona/mascot` | keep a mascot (a previewed one the user accepted) |
| `DELETE /api/persona/mascot` | back to the T-rex |

The TUI's setup is a screen with a name field (default: the host name), a "Describe your agent (blank
keeps the T-rex)" field, a spinner while the model draws, then a preview you accept, regenerate or drop.
The web app shows the same steps full-screen. `rux agent` runs the same screen before the conversation opens
when the authority has no name and there is a terminal. The name shows in the TUI header, the web
app's header and `rux agent`'s welcome, and is what the lead calls itself; see [serve](serve.md#your-authoritys-name-and-mascot-first-run).

Settings change all of this later, along with the **theme** (`GET|PUT|DELETE /api/theme`, saved in
`theme.json`, published as `theme` and `persona` events on the pack feed); see [settings and themes](theming.md).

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
