---
sidebar:
  order: 12
---

# The authority, serve and threads

The **authority** (`rux authority`, which grew out of `rux serve`) is the rux daemon on a host. It runs Claude Code threads in guests, serves a web app (a PWA) you drive from your phone over Tailscale, and serves the [model proxy](credentials.md#the-model-proxy) guests use instead of model keys. See the [design contract](authority.md) for how authorities form a pack.

## How threads work

```
phone (PWA) ──HTTPS (tailscale serve)──▶ rux serve        (Mac: web app, thread store, runs `rox up`)
                                          ▲ WebSocket, dialed by the guest
                                     rux runner           (in each guest: owns `claude -p` stream-json)
```

- The runner owns the `claude` process and keeps a numbered event log, so restarting `rux serve`
  doesn't kill a thread. On reconnect it replays whatever the server is missing.
- If `claude` exits, the next message restarts it with `--resume` on the same session.
- A Codex thread runs the same way: the runner owns a `rux codex-bridge` process in place of `claude`, which runs each
  message as a `codex exec` turn and resumes the same Codex thread after a restart.
- Messages to a thread (the first prompt, what you type, a manager's wake-ups) wait in
  `outbox.jsonl` until the runner acks them. The server sends every unacked message each time a
  runner connects, under a stable `id`; the runner stores a message in `~/.rux/THREAD/inbox/` before
  it acks, and ignores an id it already dispatched. A dropped connection, a restart or a sleeping
  guest therefore doesn't lose a message (durable delivery). Delivery to claude has three steps: the
  runner announces the turn with a `rux_user` event (id as `mid`), writes the whole message to
  claude's stdin pipe, and then records a `rux_delivered` event with the id. That record means the
  pipe write completed (dispatch), not that claude has started, finished or even read the turn. If
  claude can't start or the write fails, the runner keeps the message and retries with a backoff,
  without announcing it again. A crash after the write but before the `rux_delivered` record replays
  that one message on restart: at-least-once, not exactly-once. Runners from
  before acks (no `acks` in hello) get each message once, best effort, as before, and a new runner
  still takes messages with no id.
- If the repo can't be cloned, the thread is `failed` with a `rux_setup_failed` event (the manager is
  told too) and claude doesn't start in an empty directory. The next message tries the clone again,
  into a fresh directory beside the workspace; a directory that already has files is never replaced.
  A thread with no repo still starts in a new empty git repo.
- Threads are stored in `~/.rux/threads/ID/` (`meta.json`, `events.jsonl`, and `queued.jsonl`, the
  messages queued for the runner, which its `rux_user` events are matched to).
- The authority keeps only a thread's latest events in memory (up to 4000, and 16 MB of them, plus
  any still waiting for the disk); the apps' earlier pages, and anything else that reaches back
  further, are read from `events.jsonl`. At startup each log is read once for its totals (cost,
  tokens, activity), and only its latest events are kept.
- One event is at most 4 MB. A bigger one (a long tool output, a large image a tool read) is stored
  cut down: its longest strings are shortened and its images replaced by a note saying how much was
  left out. Files and screenshots a guest shares aren't events and have their own limits.
- What a runner may add to a thread's log is limited: its agent's stream (Claude Code's stream-json,
  or the codex bridge's) and the events about itself (`rux_user`, `rux_delivered`, `rux_setup`,
  `rux_preparing`, `rux_checkout`, `rux_ready`, `rux_setup_failed`, `rux_error`, `rux_interrupt`,
  `rux_claude_start`, `rux_stdout`, `rux_stderr`, `rux_exit`, `rux_native`, `rux_native_held`). Any
  other `rux_` event from a runner is stored as an inert `rux_runner_event` that only names its type.
  A runner's `rux_user` is shown from the message the server queued under that `mid` (stored with
  `src` `rux`); one whose `mid` the server didn't queue, such as a turn typed in a native session and
  imported on handback, is stored as `rux_imported` and shown as text the guest reported, not as
  yours. A `rux_checkout` keeps its branch only if it's a valid branch name, and its dir only if it's
  the dir rux gave the runner (a task agent's worktree, the local backend's checkout, rox's checkout)
  or else a clean absolute path in the guest user's home. A log written by an older rux is read back
  the same way, so turns it can't match (a manager's wake-ups from before v0.13.0, messages from
  before v0.10.0) show as reported text. The web app draws `rux_` events only from `rux`, apart from
  the runner's own.
- The web app is served with a Content-Security-Policy: only its own scripts run (`index.html`'s inline
  script by its hash), images, media and requests stay on the authority (plus `data:` and `blob:`
  images), and only the app itself may frame it. Links and image sources from events and UI specs
  must be http(s), a path on the authority, or (images) `data:image/…`; anything else isn't a link.
- A removed thread's token no longer connects a runner or posts UI.
- <a id="storage-and-delivery"></a>**Storage and delivery.** Every write to a thread's files is checked: `meta.json`,
  `usage.json` and the runner's inbox go through a synced temporary file and a rename; `events.jsonl`, `outbox.jsonl` and
  the runner's event log are appended to with checked writes, and a short write is cut back off. A failed write (a full
  or read-only disk) marks the thread's storage degraded (`health.storage` in its summary, a banner in the apps) until
  writes work again: events that couldn't be written wait in memory and are written in order before the next, and
  `meta.json` is saved again. Loading a log drops a half-written last line. Event ids stay unique: ids lost before
  they reached the disk become `rux_gap` placeholders (which the apps skip), and the web app reloads a thread if the
  stream ever sends an id it has seen.
- The runner nacks a message it can't store (`{"t":"nack","id","text"}`), and the server sends unacked messages again
  every 30 seconds on a live connection; after 5 sends the thread shows `health.undelivered`. The runner reports its
  guest's disk (`{"t":"health","info":{"free","total","read_only","error"}}`) when it connects, every minute and when a
  write starts or stops failing; a read-only disk, a failing write or under 1 GB free shows as `health.runner`, with
  **restart guest** (`POST /api/threads/{id}/restart`: `rox stop`, then `rox start` and the runner).
- A thread that says `running` or `idle` with no runner connected (its `meta.json` couldn't be saved when the guest
  stopped, say) isn't stuck: at startup, and every 2 minutes for threads whose runner has been away that long, the
  authority asks `rox ls` about the guest. Stopped makes the thread `asleep`, gone makes it `lost`, running leaves it.
  A message or `POST /api/threads/{id}/wake` for such a thread asks at once and starts the guest again; `/wake` takes
  any thread whose runner is away.
- The host's disk (`host.disk` and `host.disk_free`): under 5 GB or 5% free is a warning (a banner in the apps, a push,
  the monitor); under 1 GB new threads and new guests are refused with HTTP 507. Messages to running threads still go
  through. See [a full disk](troubleshooting.md#a-full-disk).
- A thread starts from a repo (picked from your GitHub list, `owner/name`, or an HTTPS URL) or from a
  blank workspace (an empty git repo, for starting something new).
- A thread's guest is stopped when it has been idle (`--sleep-after`) and started again by the next message.
- If `rox up` fails before it makes a guest, the thread is `failed`. Removing it (**restart manager** for
  a manager) needs no `rox down`, and the project's next message starts a new manager.
- If a guest no longer exists (`rox stop`, `rox start` or `rox exec` says "No managed workspace", or that
  its container or VM "no longer exists", for example after the container host was reset), the thread becomes `lost` (event `rux_guest_lost`) and
  isn't retried. The next message, manager wake-up or UI answer provisions a fresh guest on the same
  repo, branch, runtime and model (status `provisioning`, then `starting`), with a new agent session.
  The first message it gets starts with a recap: the original prompt and the last ~10 user and
  assistant turns (up to 8 KB). Unpushed work from the old guest is gone. A thread in a guest rux
  didn't start (`--guest`) is never replaced: sending to it returns 409.

Threads are grouped in [projects with managers](projects-and-managers.md). In a thread, agents can [share screenshots and files](screenshots-and-files.md), show [rich UI](rich-ui.md), open [reviews](review.md) of their dev servers and trigger [actions](actions.md). GitHub access is described under [credentials](credentials.md#github-access).

## The daemon

| Command | Does |
| --- | --- |
| `rux authority start [--foreground] [FLAGS]` | start the daemon, detached (pidfile, log and socket in `~/.rux/`), and wait until it answers. `--foreground` runs it in this terminal. The flags are the ones below. |
| `rux authority stop` | stop it |
| `rux authority status` | pid, URL, and the pack summary (exit status 1 when it isn't running) |
| `rux authority logs [-f]` | the last 200 lines of the log, and follow it with `-f` |
| `rux authority rename NAME`, `rux authority mascot "DESCRIPTION" \| --reset` | name the authority and draw its mascot (see [below](#your-authoritys-name-and-mascot-first-run)) |
| `rux serve [FLAGS]` | a hidden alias of `rux authority start --foreground` |

| File | Holds |
| --- | --- |
| `~/.rux/authority.pid`, `authority.url` | the running daemon's pid and HTTP base URL |
| `~/.rux/authority.sock` | the same HTTP API on a unix socket (mode 0600, trusted like loopback, so `--allow-user` doesn't apply) |
| `~/.rux/authority.log` | output of a detached daemon |
| `~/.rux/authority.json` | `{"name": "jarvis", "vault": "local"}`. `push_contact` is the [notifications](notifications.md#the-vapid-key-and-devices) contact. The first-run setup sets `name` (see [below](#your-authoritys-name-and-mascot-first-run)); until then the pack uses the host name. `vault` is the default [vault source](credentials.md#the-model-proxy) |
| `~/.rux/theme.json` | the theme: `{"preset": "matrix", "colors": {"accent": "#ff8a3d"}}`; no file is the default. See [settings and themes](theming.md) |
| `~/.rux/mascot.json` | the custom mascot, if you made one |

Go code (the TUI) calls `rux.EnsureAuthority()` to start the daemon if needed and get its base URL, or
`rux.AuthorityClient()` for an HTTP client that dials the socket.

### The pack API

`GET /api/pack` returns `authapi.Pack` (leader, term, vault host, and each authority with its host's
OS, CPUs, memory, load and guest slots, plus its threads). `GET /api/pack/stream` is the live feed
(server-sent events: a `pack` snapshot, then `pack.delta`, `thread.event` and `thread.status`; each
event's data is `{"type", "data"}`). Outside a quorum this is a pack of one: the leader is the
authority itself, term 0. `started` on each authority is its start time (for uptime), and an archived
thread has status `archived` (and `archived: true`). A thread's sub-agents are openable at
`/api/threads/{thread}/subagents/{id}/events` (SSE) and `/events/page`; both are answered only for a
sub-agent the thread started. A leader proxies all `/api/threads/{id}/...` requests for another
authority's threads to that authority. `GET /api/threads` also returns `authority`, `placement`, `subagents`
(a manager's workers) and `cost` for each thread; `?authority=NAME` or `?authority=all` lists another
authority's or the whole pack's threads. The Go types are in `internal/rux/authapi`.

### Your authority's name and mascot (first run)

The first time you open rux (bare `rux`, or `rux agent`), it asks two things: **what to call your
authority** (say `jarvis`) and **what your agent should look like**. A model draws a mascot from the
description (a `#` mask of dots in three gradient colours), and it replaces the rux T-rex on the
authority TUI, the harness welcome screen and the web app. Blank keeps the T-rex. Answering the name
marks the setup done, so it never shows again. A run with no terminal, `--headless`, and the runner
in a guest never wait on it (`RUX_NO_SETUP=1` also skips it).

The name goes in `~/.rux/authority.json` (`{"name": "jarvis", "vault": "local"}`) and the mascot in
`~/.rux/mascot.json` (`{"prompt", "mask", "colors", "model", "created"}`). The name is the authority's
name in the pack, the header of the TUI and web app, and what the lead agent calls itself: the
harness lead's system prompt says "You are jarvis, ...", it introduces itself that way, and its tab,
prompt box, welcome screen and the speaker on its messages to sub-agents show `jarvis` instead of
"lead". Threads are told which authority they work for. Without a name the wording stays as it was.
A name is 1 to 32 lowercase letters, digits and hyphens.

| Command | Does |
| --- | --- |
| `rux authority rename NAME` | rename the authority. It applies live to a running daemon; open sessions keep the name they started with, new sessions use the new one. An authority that's in a pack can't be renamed (the other members know it by its name): it says so and asks you to `rux quorum leave` first |
| `rux authority mascot "DESCRIPTION"` | draw a mascot, keep it and print it |
| `rux authority mascot --reset` | back to the T-rex |

The model runs on the authority, through the same vault the model proxy uses, so no client holds a
key. The default is `claude-haiku-5-5` (set `RUX_MASCOT_MODEL` for another Claude model). The reply is
checked (at most 40 wide and 16 tall, only `#` and spaces, not nearly empty, three `#rrggbb` colours)
and asked for again once if it isn't usable; if it still isn't, the request fails and the previous
mascot (or the T-rex) stays.

The API (types in `authapi`): `GET /api/persona` returns `{"name","host_name","setup","mascot","default"}`
(`setup` is false until the authority has a name; `default` is the T-rex, for clients that draw);
`PUT /api/persona/name {"name"}` (400 for a bad name, 409 when in a pack);
`POST /api/persona/mascot {"prompt","save"}` draws one (a preview unless `save`; 502 and the T-rex stays
on failure); `PUT /api/persona/mascot` keeps a previewed mascot; `DELETE /api/persona/mascot` resets.
The TUI and the web app run the same setup through these calls.

### Who may drive the web app

The web app (the owner's and the [friend app](sharing.md) alike) checks every request before it reaches a
handler:

- **Same origin only for changes.** A request other than GET, HEAD or OPTIONS made by a browser must come
  from the app's own pages: its `Sec-Fetch-Site` must be `same-origin` (or `none`), or, from a browser that
  doesn't send that, its `Origin` must be the host and port it was sent to. Anything else gets 403, a page on
  another port of the same `*.ts.net` name (a [review host](review.md), say) included. Requests without
  those headers (the rux CLI and TUI, `curl`) aren't from a browser and pass, over the socket or loopback.
- **JSON bodies.** Such a request with a body must have `Content-Type: application/json` (415 otherwise).
- **Known host names.** The `Host` must be an IP address, `localhost`, a single-label name, a `*.ts.net`
  name or one listed with `--allow-host` (421 otherwise), so a browser can't be pointed at the app under
  someone else's DNS name. Add your own name with `--allow-host` if you front rux with something other than
  `tailscale serve`.
- **Headers.** Responses carry `X-Frame-Options: SAMEORIGIN` and `Content-Security-Policy: frame-ancestors
  'self'` (only the app itself frames the app, for its agent panel), `X-Content-Type-Options: nosniff` and
  `Referrer-Policy: same-origin`.

The web app has no websockets of its own; the runner listener's is for guests and needs a thread token.

### Projects from a local directory

`POST /api/projects {"dir": PATH}` makes a project from a git checkout on this machine, and
`GET /api/fs/dirs?path=P&hidden=1` lists the folders under P (default `$HOME`; each has `name`, `path` and
`git`; at most 500; dot-folders only with `hidden=1`; nothing outside the home directory, and symlinks that
lead out of it are skipped). Both are **loopback-only**: they work over `~/.rux/authority.sock` or a direct
connection from 127.0.0.1 or ::1 that isn't from a browser (no `Origin` or `Sec-Fetch-*` headers: a page open in a
browser on this machine isn't necessarily yours), and answer 403 to anything that arrives through `tailscale serve` (its proxy
headers give it away; the check doesn't depend on `--allow-user`), from the tailnet, or from another
authority. A reverse proxy of your own on the same machine that sets no forwarding header would look local, so
don't put one in front of rux. [Adding a project](projects-and-managers.md#adding-a-project) says what the
project's threads do.

### Local sessions

[`rux claude` and `rux codex`](rux-claude.md) run an agent CLI on this machine as the lead or a project's
manager, with the same MCP tools a lead or manager thread has. Threads authenticate to the guest listener's
`/mcp` with their thread's token; a local session gets a token of its own from the web app:

- `POST /api/local/sessions {"project","lead","dir","repo","client"}` mints one. The scope is the lead with
  `lead`, the project named by `project` (an id or a name; 404 if there's none), else the project whose local
  directory holds `dir` (the deepest), else the one whose repo is `repo` (an origin URL), else the lead. It
  returns `{"token","id","kind","project","project_name","name","mcp_path","system_prompt","tools"}`: the
  system prompt is the lead's or the manager's, for a local session, with the project's notes.
- `POST /api/local/mcp` with `Authorization: Bearer TOKEN` is the same MCP server as `/mcp`, scoped like a
  lead (every thread) or that project's manager (its workers). Workers it starts have the session as their
  parent; nothing wakes the session when they finish.
- `DELETE /api/local/sessions` with the token ends it. `rux claude` and `rux codex` do this when the CLI exits.

All three are **local-only**, with the same check as `/api/fs/dirs`: over `~/.rux/authority.sock` or straight
from loopback without browser headers, and 403 for anything through `tailscale serve` or another proxy that sets forwarding headers,
from the tailnet, or from another authority (the pack proxy only forwards reads of `/api/threads/…`). Requiring a local caller for the MCP calls too, not just for minting, means a token that
leaks can't be used from elsewhere. Tokens are 256-bit random, kept only in memory (an authority restart ends
every session), lapse after 12 hours unused, and aren't thread tokens, so the guest listener's `/mcp`
refuses them. `rux claude` mints over the unix socket (mode 0600) and hands Claude Code the token in a
temporary 0600 file, `rux codex` in an environment variable, never on a command line.

### Placement

`POST /api/threads` takes two more fields:

```json
{"prompt": "...", "placement": {"local": true, "authority": "mac-studio"}, "vault": "local"}
```

By default a thread runs in its own rox guest. `"local": true` runs its runner as a process on the host
instead (unsandboxed, in `~/.rux/threads/ID/work`), which only a project whose [zone](projects-and-managers.md#zoning-a-project)
lists `host` allows; unzoned projects can't. `authority` pins to an authority; until the host is
in a quorum only its own name is accepted. `vault` (`local` or `leader`) picks where the thread's model
keys come from. `runtime` (`container`, `container:apple|docker|podman`, `linux`, `macos`, `proxmox`, `proxmox-vm`, `fly` or `railway`)
picks the guest type, within the project's [zone](projects-and-managers.md#zoning-a-project).

### Guest size

`POST /api/threads` and the `start_thread` tool take the guest's size:

```json
{"prompt": "...", "cpus": 4, "memory": "8G"}
```

`cpus` is a positive whole number and `memory` a size such as `8G` or `512M` (a number and `K`, `M`, `G`
or `T`, as `rox up --memory` takes it). They go to `rox up` as `--cpus` and `--memory`, only when set.
Unset, a thread gets the repo's `.rox.json` value for its runtime, if the branch sets one (see
[the repo's .rox.json and .rox.sh](projects-and-managers.md#the-repos-roxjson-and-roxsh)). Otherwise a
container gets `--memory` from `rux serve --memory` (4G), and other runtimes get rox's own defaults. A [project](projects-and-managers.md) can set
defaults for both, used where a thread leaves them unset.

The size is saved with the thread (`cpus` and `memory` in `/api/threads`, the thread's `ThreadSummary` in
the pack, and `list_threads` and `read_thread` for managers). A size doesn't apply to an existing
`guest`, an unsandboxed `placement.local` thread, or a `railway` guest (Railway sizes sandboxes by plan),
so asking for one there is a 400; a project's defaults are simply not used for them. A request for more
CPUs or memory than the authority's host has is refused with a 400 that says what the host has (`fly`,
`proxmox` and `proxmox-vm` guests, which run elsewhere, aren't checked).

A [zone](projects-and-managers.md#zoning-a-project) can pick the runtime, so the size is checked against
the runtime the thread actually gets: a zone that lands it on the host or on Railway refuses a size the
request sets itself (and a zone with only those kinds refuses it before placing), while the project's
defaults are just left out. Within a zone the size reaches the chosen runtime as usual, next to
`--engine` for a zoned container engine.

In a pack the size travels with the request. The project's defaults travel too, apart from the
request's own (`default_cpus`, `default_memory`), since the authority it lands on may not have the
project, and only that authority knows which runtime the zone picks there. The leader filters by both
zone and size: an authority must be able to run one of the guest kinds the request may use (a zoned
project skips authorities that haven't reported what they can run) *and* have at least that many CPUs
and that much memory (hosts that don't report their size count as big enough). Size only filters when
one of those kinds runs on the authority's own host: a request that can only become a Fly or Railway
guest isn't held to the host's size. If no capable authority is big enough, or the pinned one is too
small, the answer is 400, `no authority in the pack has the CPUs and memory asked for`, with each capable
host's CPUs and memory. One that no authority can run at all is 409, as zoning describes.

## Run it

```sh
rux authority start --allow-user you@example.com   # or: rux serve --allow-user ... in the foreground
tailscale serve --bg 7700       # HTTPS on your tailnet -> 127.0.0.1:7700
```

Open the `https://<machine>.<tailnet>.ts.net` URL on your phone, then Share → Add to Home Screen, and turn on notifications in settings. See [the installed app and notifications](notifications.md): HTTPS is what makes installing and push work.

`rux serve` flags:

| Flag | Default | Meaning |
| --- | --- | --- |
| `--listen` | `127.0.0.1:7700` | the web app's address |
| `--allow-user LOGIN` | | only this Tailscale login through `tailscale serve` (recommended) |
| `--allow-host NAMES` | | comma-separated extra host names the web app is served at; IP addresses, `localhost`, single-label and `*.ts.net` names always work (see [who may drive the web app](#who-may-drive-the-web-app)) |
| `--runner-listen` | `0.0.0.0:7701` | where guests' runners connect |
| `--advertise HOST:PORT` | per runtime; see below | the address every local guest dials to reach the runner listener |
| `--guest-cidrs` | the container network's subnet and this host's vmnet networks | networks allowed to reach the runner listener, replacing the defaults (loopback always allowed) |
| `--data DIR` | `~/.rux` | data directory |
| `--agent claude\|codex` | `claude` | agent CLI for threads with no model; see [Codex threads](#codex-threads) |
| `--backend rox\|local` | `rox` | see [testing without Rox](#testing-without-rox) |
| `--rox BIN` | `rox` | the rox binary |
| `--claude BIN` | `claude` | only to list the models Claude Code offers |
| `--memory` | `4G` | guest memory |
| `--sleep-after DURATION` | `15m` | stop an idle thread's guest, and start it again on the next message; `0` keeps guests running |
| `--files-per-thread SIZE` | `1G` | the most one thread's [shared files](screenshots-and-files.md#screenshots-and-files) may take together |
| `--files-total SIZE` | `20G` | the most all threads' shared files may take together |
| `--runner-bin PATH` | | the Linux `rux` served to guests |
| `--github` | on | GitHub access for guests and the repo picker |
| `--model-proxy` | on | serve `/proxy/NAME` for every [configured provider](credentials.md#the-model-proxy) (`anthropic`, `openai`, the other built-ins, `harness.json`'s) on the runner listener, and give guests those instead of model keys |
| `--vault local\|leader` | `authority.json`, else `local` | the default vault source for model keys |
| `--review` | on | the [review host](review.md) for `rux review` |
| `--review-listen` | `127.0.0.1:7702` | review listener rux serves to the tailnet (`tailscale serve`) |
| `--review-public-listen` | `127.0.0.1:7703` | review listener rux funnels for reviewer links, once the first is made |
| `--review-https PORTS` | `8443,7443,9443` | tailnet HTTPS ports to try for reviews |
| `--review-public-https PORTS` | `10000,8443,443` | Funnel ports to try for reviewer links |
| `--review-allow LOGINS` | `--allow-user`, else the tailnet | tailnet logins that may review; `tailnet` for anyone on it |
| `--review-browser PATH` | the first Chromium or Chrome found | renders [note screenshots](review.md#screenshots); `none` turns them off |

Guests run the Linux `rux` for their architecture. A release build downloads it from its own release
the first time a guest asks, checks it against the signed `checksums.txt` ([updates](updates.md#signed-checksums)), and caches it in `~/.rux/runner/`.
The command that starts a runner carries the SHA-256 of the binary the authority serves for that guest, and the
guest checks its download against it before running it.
A development build serves `rux-linux-arm64` or `rux-linux-amd64` from beside `rux` (`make install`
builds them).

### One-time host setup

```sh
brew install container && container system start
claude setup-token && rix auth claude    # Claude Code credentials for guests
rix auth github                          # optional: a GitHub token, instead of gh's login
```

Guests reach the runner listener on port 7701 of this host, at an address that depends on where they
run:

| Guests | Address they dial | Allowed by default |
| --- | --- | --- |
| Apple `container` | the gateway of its default network (`container network inspect default`) | that network's subnet |
| Tart VMs (`linux`, `macos`) | their own default gateway (`ip route` on Linux, `route -n get default` on macOS), which on vmnet's NAT network is always this host; if they can't find one, this host's address on its vmnet bridge | any peer on one of this host's vmnet bridges (`bridge100` and up), and the subnet `com.apple.vmnet.plist` pins with `Shared_Net_Address`/`Shared_Net_Mask`, if it does |
| Fly.io, Railway | this host's tailnet name | the tailnet |

Tart's network isn't Apple container's: macOS picks vmnet's NAT subnet when the first VM starts
(`192.168.64.0/24`, or the next free one, such as `192.168.65.0/24`, when Apple container holds that),
so rux doesn't guess it in advance. The vmnet bridges only exist while VMs run, so rux checks them as
peers connect. The Thunderbolt bridge (`bridge0`) never counts.

`--advertise HOST:PORT` makes every local guest dial that address, with no gateway lookup.
`--guest-cidrs` replaces the default allowlist, vmnet bridges included; loopback is always allowed.
Each thread also has its own token.

rux starts each guest's runner with `rox exec` once `rox up` finishes, so guests need SSH but not Rex. If that
fails, the thread fails at once with rox's message. If the runner started but hasn't connected after 2
minutes, the thread says whether the guest ever downloaded the runner, and quotes the last line of its log
(`~/.rux/runner.log`). It also says which address the guest was told to dial, the guest's own address, and
whether the runner listener refuses it.

### Testing without Rox

`rux serve --backend local` clones the repo on the host and runs the runner there. It is
**unsandboxed** and only for exercising the app.

## Codex threads

A thread runs on Claude Code unless you pick Codex. The names are the ones the harness and `rux agent` use:

- **Per thread or project**: choose the model `codex` or `codex/MODEL` (such as `codex/gpt-5`) in the app's model
  picker, in the project's model setting, or as `model` when creating a thread. `claude-code/MODEL` and the Claude
  models (`opus`, `sonnet`) pick Claude Code. Effort is passed on as Codex's reasoning effort.
- **For every new thread**: `rux serve --agent codex` makes Codex the default for threads and projects with no model.
- rox installs the chosen CLI in the thread's guest (`--agents codex`) and rix signs it in with `rix auth codex`.
  A thread's existing guest (`guest` when creating) needs `codex` installed.

Codex runs in its guest without Codex's sandbox, since the guest is the sandbox. A thread keeps its agent: changing a
thread from Claude to Codex (or back) is refused, so start a new thread. Codex threads get rux's tools like any
thread ([threads are project agents](#threads-are-project-agents)), so a project's manager or the lead can run on
Codex too, and gets the same prompt as on Claude Code.

## In a pack

The authority always runs a quorum node (`internal/rux/quorum`; see [quorum](quorum.md)) and listens for
other authorities on `--quorum-listen` (default `0.0.0.0:7710`, advertised as `--quorum-url`, default
the tailnet address). Without `~/.rux/quorum.json` it's a pack of one. `rux quorum create` and
`rux quorum join` bring it into a pack through the admin socket without a restart. In a pack:

- `/api/pack` and `/api/pack/stream` are the quorum's view: the leader's, or a member's copy of it, or,
  when there's no leader, this authority alone with `degraded: true`. Each authority pushes its host and
  thread summaries to the leader every 2s. The stream carries this authority's own `thread.event` and
  `thread.status` events too, and the status changes of other authorities' threads (their conversation events stay
  on their authority: open the thread, which is proxied).
- `POST /api/threads` without `placement.local` asks the leader where to run (pinned by
  `placement.authority`, else the authority with the most free guest slots among those that can run a
  guest type the project's [zone](projects-and-managers.md#zoning-a-project) allows, from the `caps` each reports). If another authority is
  chosen, the create is forwarded to it with the leader's placement, which it checks with the leader
  (and its term: fencing) before it starts a sandboxed thread of its own, and its thread is returned.
- A `GET` of a thread on another authority (the thread, events, events/page, assets, images, sub-agent
  events, and a task's agents, diffs, results, usage and timeline) is proxied over the quorum link
  (`/quorum/proxy/`, member credentials) to the owning authority, so any authority's API reads the whole pack.
  Requests that act on a thread (messages, interrupt, wake, sleep, restart, answers, decisions, budget,
  settings, archive, destroy) go to the authority that runs it, or through the pack leader, which forwards
  them to that authority (`/quorum/act/`, the leader's credential and term), where they're carried out and
  audited. Through another member they get 403 naming the owner and the leader. Sharing, guest actions and
  deleting for good are done only on the owner. See [quorum](quorum.md#threads-on-other-authorities).
- Model keys come from the `leader` vault source (the vault host, over the quorum link, with the policy
  and audit of `rux quorum policy`) unless the thread, `--vault` or `authority.json` says `local`. The
  audit names every thread that uses a key: a cached use is reported to the vault host once per thread per 10 minutes.

Threads a thread starts through `/mcp` (a task's agents, a manager's or the lead's workers) are placed like
any thread: anywhere in the pack unless `start_thread` is given an `authority`. The child records who started
it and where (`started_by`, `started_by_authority` in `ThreadSummary`, and `depth`; `parent` and
`parent_authority` are the same, deprecated for workers and kept for one release), and a worker says so
(`worker: true`). A parent's `subagents` include children on
other authorities; `read_thread`, `send_message`, `interrupt_thread` and `remove_thread` reach them over
the quorum link (`/quorum/mcp`), their wake-ups go back to the parent's authority (`/quorum/wake`, accepted only
from an authority the parent started a sub-agent on), and
`/api/threads/{parent}/subagents/{id}/events[/page]` is proxied to the child's authority.
`thread_stats` only covers local sub-agents.

## Threads are project agents

Every thread can start sub-agents, whatever its engine. The authority's guest `/mcp` endpoint accepts
any live thread's token and serves the same tools to all of them (`start_thread`, `list_threads`,
`send_message`, `read_thread`, `view_file`, `interrupt_thread`, `remove_thread`, `thread_stats`,
`get_project`, `update_notes`). A [project's manager](projects-and-managers.md) manages every worker in
its project; any other thread manages the agents it started. A manager's or the lead's workers are
threads of their own in their projects, never its agents: they're listed in its `started_threads` (and,
deprecated, for one release in its `subagents`), never in its `agents`, and are linked as
`rux:thread/ID`. A task's agents are threads too, with `parent` set; they show up in the task's `agents`
and `subagents` in `/api/pack`. Either way the starter is woken when one finishes a turn, and they can
nest three deep. A sub-agent inherits its parent's engine,
model and vault unless `start_thread` sets them; a thread that starts agents is a task (see
[below](#tasks-and-the-mcp-tools)).

A thread's **engine** is chosen with `"engine"` on `POST /api/threads`:

| Engine | Runs in the guest | Model |
| --- | --- | --- |
| `claude-code` (default) | `rux runner` → `claude -p`, with the authority's MCP server in its config | Claude Code's: aliases such as `opus`, subscription or API key through the proxy |
| `claude-code` with model `codex[/MODEL]` | `rux runner` → `rux codex-bridge` → `codex exec`, with the authority's MCP server in its `-c` config (bearer from `$RUX_THREAD_TOKEN`, tools approved) | Codex's, through the proxy ([Codex threads](#codex-threads)) |
| `harness` | `rux runner` → `rux headless`, rux's own agent loop (`internal/harness`) without a UI | `PROVIDER/MODEL` on any provider the [model proxy](credentials.md#the-model-proxy) serves: `anthropic/…`, `openai/…`, `ollama/…`, or one in the authority's `~/.rux/harness.json` ([models](models.md#local-and-self-hosted-servers)) |

`rux headless` speaks claude's stream-json on stdin and stdout, so the runner, the thread store and the
app need no changes. It has the harness's coding tools in the thread's directory plus the authority's MCP
tools. (`rux agent --headless`, its old alias, went with the in-process harness.)
Limits: a restarted harness agent replays only the text of its last 20 turns, not its tool history;
cost isn't tracked (`cost` stays 0); a model change on a running harness thread ends its turn and the next
message starts it on the new model. The authority tells the runner what API a harness thread's provider
speaks (`anthropic` or `openai`), so no `harness.json` goes into the guest.

Thread and sub-agent guests are launched with `rox up --credentials=false --no-git-agent`, so rix pushes no
Claude Code or Codex sign-in and no Git SSH agent into them (setup sync still applies); their models go through
the proxy and git uses the GitHub token on demand ([credentials](credentials.md)).

## Tasks and the MCP tools

A **task** is a thread with **agents**: threads it started (`parent` = the task), by default in the task's
guest, each in a workspace of its own
([tasks and their agents](lead-and-sub-agents.md#tasks-and-their-agents),
[workspaces and access](lead-and-sub-agents.md#workspaces-and-access)). A project's manager and the lead
start workers, threads of their own in the project (`worker: true`; `name`, `role`, `workspace` and
`access` don't apply, and the reply links `rux:thread/ID`); any other thread's `start_thread` starts an
agent of its task. Nothing in the tools
assumes what the agents are for: workflows live in skills ([built-in skills](lead-and-sub-agents.md#built-in-skills)).

| Tool | Does |
| --- | --- |
| `start_thread` | as before, plus `name` (unique in the task, `[a-z0-9-]`; picked from the role or title if not given), `role` (a display label only), `engine` (`claude-code`, `codex` or `harness`; the parent's by default), `model`, `account` (`PROVIDER@NAME` or `NAME`; pinned when the agent starts; one of the project's `accounts` for that provider, the one its parent runs on, or `default`), `budget` (`{"usd", "tokens", "minutes", "turns"}`: `usd`, estimated at list prices, and `tokens` are enforced at the model proxy, `minutes` and `turns` shown; see [spend and budgets](spend.md)), `workspace` (`worktree`, the default: its own worktree and branch of the task's checkout in the task's guest; `shared`: the task's checkout itself; `none`: an empty folder in the task's guest; `own-guest`: a guest of its own; the project's `agent_workspace_default` applies when it's not given) and `access` (`write`, the default, or `read`: no editing tools, pushes refused; never inferred from the role). Memory is advisory: past the guest's, the reply warns and the agent still starts. A CLI the task's guest lacks is installed there first. The reply links the agent as `rux:thread/TASK/NAME`, and a note goes into the task's transcript. The `placement` of earlier builds still works (`shared` = `worktree`, `own` = `own-guest`). |
| `wait_agents` | waits until the listed agents (`names`, by name or id; default all of the caller's; for a manager or the lead, the threads it started, by thread id) end their turn or need input (`until`: `all`, the default, or `any`), or `timeout_s` passes (default 600, at most 1800). Returns each agent's state (`done`, `needs_input`, `failed`, `asleep`, `removed`, or `working` on a timeout), its last message and its result. |
| `report_result` | an agent records its result: `summary` (required), and optionally `fields` (name → text, number or yes/no, in order; up to 40), `links` (`[{"title", "url"}]`), `files` (paths in its workspace, shared from its guest), `status` (free text) and `branch` (display only). Calling it again replaces the result. The orchestrator's next wake-up includes it. Results saved by earlier builds load with their old parts as fields (`tests`, `diff`, `risks`, `recommends`). |
| `task_results` | a task's only (a manager or the lead gets its threads' results with their wake-ups, `list_threads` and `read_thread`): the results as text: each agent's summary, status, fields, links, files, workspace and branch, rux's own diff, estimated cost, tokens and time; the task's PR; the question waiting or the last answer; and the task's spend against its limit |
| `request_decision` | the orchestrator only: `{"question", "options": [{"id", "label", "detail", "action"}], "default"}` (1–8 options; ids default to 1, 2, …) asks the user with a decision card and returns at once. `action` is `{"type": "open_pr", "agent"}` (the task's PR from the branch rux made for the agent; bound to its commit, head, base and repo as shown), `{"type": "stop_agents", "names"}` or `{"type": "none"}`. Only the owner's answer through the app counts ([who can answer](lead-and-sub-agents.md#who-can-answer)); rux runs the chosen action once and wakes the orchestrator with what the user chose and what happened. A new question replaces one waiting. |
| `list_threads`, `read_thread` | show each agent's name, role, engine, budget and result, and a `spend:` line (estimate, plan, tokens by kind, budget used); `thread_id` also takes an agent's name |

Depth limits and permissions are as for any sub-agent. Every engine's orchestrator can start agents: Codex
threads reach rux's MCP server too (see [models](models.md)).

The API (the agents' fields are `authapi.AgentSummary`; a thread's `name`, `role`, `budget` and `result`
are in its `ThreadSummary` too, and a task's `agents`, with `step` and `tokens`, in `/api/pack`):

| Endpoint | Does |
| --- | --- |
| `GET /api/threads/{id}/agents` | the roster: `{"task", "orchestrator", "agents", "spend"}`, the orchestrator and each agent as an `AgentSummary` (name, role, status, `needs_input`, engine, model, provider, account, step, tokens, cost, turns, guest, branch, budget, result, `usage`, and `workspace`, `access`, `worktree`, `base`, `work_branch` and `work`: its `commit` and `diff` from git), and `guest` when agents share the task's guest: `{"name", "memory", "cpus", "need", "writers", "readers", "warning"}` (bytes: the guest's memory and roughly what its agents need; `warning` when that's more, advisory). The task's `spend` against its limit is in `spend` ([spend and budgets](spend.md)). |
| `GET /api/threads/{id}/agents/{name}/diff` | a worktree agent's diff: `{"agent", "branch", "base", "stat", "patch", "uncommitted", "truncated"}`, its branch against the task's base (`git diff base...branch`, the patch capped at 400 KB) and its worktree's `git status --short` |
| `GET /api/threads/{id}/usage` | the thread's metered `usage` (tokens by kind, `usd` est., plan, per model, quota, `budget_pct`, `blocked`), its `budget`, and its task's `task` spend |
| `POST /api/threads/{id}/budget` | `{"usd", "tokens"}` sets an agent's budget (0 removes one; `minutes` and `turns` are kept), or with `"task": true` the task's limit; refused calls go through again once it's raised |
| `GET /api/threads/{id}/agents/stream` | SSE: `roster` (the roster, on connect and when it changes) and `timeline` (`{"ts"}`: fetch the timeline again) |
| `GET /api/threads/{id}/timeline?mode=milestones\|steps&agent=NAME&before=MS&limit=N` | the combined timeline of the task and its agents, `{"items", "more"}`; `milestones` folds each agent's run of steps into one item |
| `POST /api/threads/{id}/agents/interrupt` | `{"names": [...]}` interrupts those agents' turns (`orchestrator` is the task's own); no names interrupts the task and every agent |
| `GET /api/threads/{id}/results` | the results, `authapi.TaskResults`: `columns` (each agent as an `AgentSummary` with its `result`, plus `working`, `elapsed_ms`, `diff` (rux's, from git; `known` once worked out), `diff_url` and `pr` when the task's PR has its work), `keys` (the union of the field names reported, in order), `compare` (two or more reported), `settled`, `decision` (the question waiting: `id`, `question`, `options` with each one's `does` and `bind`, `default`, `created`), `last_decision` (the last answer: `option`, `label`, `declined`, `action`, `result`, `error`), `pr` (the task's PR, `authapi.TaskPR`), `repo`, `base`, `base_commit` (pinned when the task started), `task_ref` (`rux/task-<id>`, when a worktree agent is in it) and `busy` |
| `POST /api/threads/{id}/decision` | the owner's answer (friends and guests can't reach it): `{"id", "option"}` answers the decision waiting with that option and runs its action once; `{"id", "decline": true}` declines it. Answers the `DecisionOutcome` (`option`, `label`, `declined`, `action`, `result`, `error`). A wrong id, an unknown option, or an expired or used decision answers 409 and changes nothing; an action refused because what the card showed changed (`open_pr`'s commit, head, base or repo) uses the decision up and says why in `error`. Answers of one task run one at a time. A thread's `decision` and `task_pr` are in its `ThreadSummary` too |
| `POST /api/threads/{agent}/messages` | as for any thread; on an agent it also puts a copy in the task's transcript as a note, and in the orchestrator's next wake-up |

The pack stream adds `agent.status` (`{"task", "authority", "agent"}`), sent only when an agent's state,
step, spend, turns or result changes, at most once a second per agent; the task's `thread.status` follows
when an agent's status does.

## Not yet

For `rux serve` threads: SQLite storage and a scheduler. (Push notifications: see [notifications](notifications.md).) Tools are pre-allowed
(`--allowedTools`) and anything else is denied (`--permission-prompts none`), so a thread has no approval prompts.
