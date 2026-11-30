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

### Adding a project

There are two ways, both in the [authority TUI](authority-tui.md#new-project) (`p` on the nav view):

- **From GitHub**: pick one of your repositories, or type owner/name or a URL. `POST /api/projects {"repo": "acme/web"}`
  makes the project (or returns the existing one). Every thread clones the repo in its own guest.
- **From a local directory** on the authority's machine: `POST /api/projects {"dir": "/Users/you/code/app"}`.
  The directory must be inside your home directory and the root of a git checkout, with at least one commit,
  a branch checked out and a remote. rux never runs `git init` or changes the directory; the error says what
  to do instead. The project's ID and name come from the directory name (made unique with `-2`, `-3`... if
  taken). If the remote is a GitHub repo it's kept as the project's `repo` for display and links; threads
  still use the local copy. The project records the authority that owns the directory (`authority`),
  because the directory only exists on that machine.

A local-directory project's threads (workers, the manager, and sub-agents started with `start_thread`) are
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
- Only local runtimes work (`container`, `linux`, `macos`). `fly` and `railway` guests, an existing guest
  (`guest`) and unsandboxed `placement.local` threads are refused with an error.
- Threads for the project always run on the authority that owns the directory. In a pack, a request for the
  project is placed there whatever the leader would choose, and one pinned to another authority is refused.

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
  first in the order `container:*`, `linux`, `macos`, `macos:xcode`, `fly`, `railway`.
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

## The lead agent

Above the projects is your **lead agent**: the authority's own agent, on the leader node at the top
of the nav view (in the web app and the `rux` TUI). It starts with your first message there, as a
thread of kind `lead` (`POST /api/lead {"text"}` starts it or messages it). It has its own guest and
the same MCP tools as a manager, across every project: `list_threads` shows every thread with its
project (managers included), `send_message` reaches any of them, and `start_thread` takes a
`project`. It's told to hand work inside one project to that project's manager, and to start workers
itself for quick or cross-project jobs. The monitor is on its own button (`m`).
