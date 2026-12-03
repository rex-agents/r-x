`esc` | leave the conversation (interrupt it first, if it is working) or a dialog |---
sidebar:
  order: 2
---

# The authority TUI

Bare `rux` opens the authority TUI: a node graph of your pack, **leader → project agents → threads**, with a preview of whatever is selected, and a monitor of who is connected and what is running where. It starts the local [authority](authority.md) if it isn't running, then attaches to it (the pack leader when you're in a pack). The web app has the same view at **pack**, from the same data.

To talk to one agent full screen without the nav view, use [`rux agent`](lead-and-sub-agents.md): the same conversation view, on its own.

## rux --simple

`rux --simple` is the authority TUI with no chat at all: the nav view (list or tree), MONITOR and SETTINGS. There is no agent panel beside the list, and typing on a project doesn't start its manager. Instead, `enter` on a thread, a project (its manager), the leader or a sub-agent opens that agent **outside the TUI**, running `rux agent REF` (`rux agent t-8f2c1a`, `rux agent api`, `rux agent lead`, `rux agent t-8f2c1a/s-1`). `N` (or `O`) does the same with `--native`: the agent's own harness on its session ([rux in Rex](rex.md)). `o` is `enter`. rux tries these in order, and the footer says which worked ("opened t-8f2c1a · rux in a Rex pane", "… in iTerm"):

1. **A Rex pane** beside the TUI, when the TUI runs in Rex (`REX_BLOCK` is set).
2. **A new Rex tab** (`rex run`), when the [rux Rex actions](rex.md#rex-actions) are installed (`rux rex install`) and `rex` is on `PATH`.
3. **A new terminal window.** On macOS that's the terminal the TUI runs in, from `$TERM_PROGRAM`: iTerm (`iTerm.app`), Ghostty, WezTerm or kitty (`KITTY_WINDOW_ID`), else Terminal (through `osascript`), which is also the fallback when the others fail. On Linux it's the first of `$TERMINAL`, `x-terminal-emulator`, `gnome-terminal`, `konsole`, `kitty`, `alacritty` and `wezterm` on `PATH`, when there's a display (`DISPLAY` or `WAYLAND_DISPLAY`). Over ssh there's no window, except on Linux with a forwarded display, because a window would open on the machine's own screen.
4. **Nothing.** The footer shows the command to run and why nothing opened, for example *rux agent t-8f2c1a opens it · over ssh, a new window would open on the Mac's own screen*.

The command carries `--authority URL`, so the new pane or window talks to the same authority. Everything else (new threads and projects, the monitor, shells into guests, settings) works as usual.

## The window

```
                                                                                  ● live
LEADER                                       PROJECT AGENTS              THREADS                   ╭ preview ───────────────╮
╭────────────────────────────────────────╮   ╭───────────────────────╮   ╭───────────────────────╮ │ ● fix the login bug    │
│ ● mac                                  │   │ ● api                 │   │ ● fix the login bug   │ │ status running         │
│ term 3 · vault ok                      │─┐ │ no manager yet        │ ┌─│ running               │ │ on     mac · vm        │
│ 2/2 authorities up                     │ │ │ enter starts one      │ │ │ mac · g-t1            │ │ stats  12s · 3 turns…  │
│ 3/7 threads working           ▁▂▄▃▆▂▁▅ │ │ ╰───────────────────────╯ │ │ 2 sub-agents ▁▂▄▃▆▂▁▅ │ │ FILES / RECENT         │
╰────────────────────────────────────────╯ │ ╭───────────────────────╮ │ ╰───────────────────────╯ ╰────────────────────────╯
<T-rex>                                    └─│ ● web app             │─┘ ╭───────────────────────╮
                                             │ manager running       │   │ ● hand started        │
                                             │ 2/3 workers working   │   │ idle                  │
                                             │ $2.68 · 4 threads     │   │ mac · g-t6            │
                                             ╰───────────────────────╯   ╰───────────────────────╯
pack › mac › web app › fix the login bug     ←↑↓→ move  enter open  n new thread  tab monitor  a archived  ? help  q quit
```

The columns:

- **LEADER**: one card for the quorum leader: its name, term and vault status, authorities up out of total, and threads working out of total across the pack. The other authorities are in the monitor. The T-rex sits under it.
- **PROJECT AGENTS**: one card per project, showing its **manager**, the agent that runs all of the project's work: its status, how many of its workers are working out of the total, and the project's cost. A project that has threads but no manager yet says *no manager yet*; `enter` on it (or just typing) opens an empty conversation with the project's manager (typing seeds the input); the first message you send starts it (`POST /api/projects/{id}/manager`). Threads with no project go under a **scratch** card, which never has a manager. `enter` on a card with a manager opens the manager's conversation.
- **THREADS**: the selected project's threads, newest first: the manager's workers (threads whose `parent` is the manager) and the threads you started by hand in that project. Each card has its status, authority and guest, and a count of its own sub-agents. `→` steps into a **SUB-AGENTS** column (shown only then) and `enter` there opens a sub-agent's conversation, read-only. Archived threads stay hidden until you press `a`.

- **Cards** show a status dot, the name, three short lines and, on most, a small activity sparkline (events in the last ~40 seconds). The selected card has a bright border, and a line connects the selected path from the leader to its threads.
- **Preview** (far right) describes the selected node: for the leader the term, vault host and each authority's status; for a project its repo, cost, workers and its manager's conversation; for a thread its placement, guest, `duration · turns · cost`, shared files and the last few events; for a sub-agent its status and guest. `enter` on a sub-agent opens its conversation, read-only.
- **Header**: the tabs, then a live/degraded/offline dot, the pack leader, its term, whether the vault is reachable, how long the authority has been up and the URL. A yellow banner says *degraded* when the authority can't reach a leader and is showing only its own view; a red one says *vault unreachable* when the vault host is down (cached keys still work until their TTL; new credentialed work fails).
- **Tree or list.** WORK draws the whole pack. The **tree** has the leader, every project beside it and every project's threads beside that, joined by lines, with the selected card held in the middle of the screen; drag it with the mouse or scroll to look around, click a card to select it and click it again to open it, and any key brings the selection back to the middle. The **list** is a file explorer from the top: each node is two lines (its name, then its status and where it runs), projects fold, and it scrolls to keep the selected row in view. There's no preview panel. `v` switches; it starts as the list, and terminals under 100 columns always get the list. **Tree rendering** (`z`, or the Tree row in SETTINGS) is `all` (every branch open) or `focused` (only the selected project's threads; the other projects are one card with a `+N threads` badge, and in the list a folded row): see [tree rendering](theming.md#tree-rendering).
- **Agent panel.** In the list on a terminal 140 columns or wider, the selected thread's (or project manager's) conversation is docked to the right of the list instead of opening over it, and follows the selection. `enter` talks in it, `esc` (or `tab`, while the agent works) hands the keys back to the list, and `f` opens it full screen. Sub-agents aren't in either: they're how a thread's agent delegates, not places you work.
- **Small terminals**: the preview drops below 90 columns.

## Daily and all time

The list has a filter, shown at its top right as `daily ▾` or `all time ▾`. `y` opens a small choice between **Daily** and **All time** (`↑` `↓` and `enter`, or `d` / `a`; `esc` closes it). The choice is the authority's `view` pref (`PUT /api/prefs {"view": "daily"|"all"}`), so it follows you to the web app and back, and a change made elsewhere arrives as a `prefs` event on the pack feed, the way the tree rendering (`z`) does. **All time** is the list described above, unchanged. **Daily** is the default. An authority without the days API (older than `GET /api/days`) keeps the all-time list.

```
 TODAY sat, nov 28                              daily ▾ │ (the right pane, for the selection)
                                                        │
▌● jarvis  today's lead                                 │
▌  fresh session · 1/15 threads working                 │
                                                        │
 TODAY'S PROJECTS                                       │
                                                        │
 ● chrisdmacrae/chrisdmacrae.com                        │
   manager destroyed · 2 threads                        │
   │ ● Green accent color                               │
   │   destroyed · rv-host-8e8e8ef37191 · 5h            │
                                                        │
 EARLIER ────────────────────────────────────────────── │
                                                        │
 yesterday fri, nov 27                                ▾ │
 3 threads · inreachxr                                  │
   │ ● Capture iPhone signing                           │
   │   up360inc/inreachxr · done                        │
```

The daily list comes from `GET /api/days` and has three parts:

- **TODAY**: the authority's name with a *today's lead* tag, and under it *fresh session* (or the lead's status, once today's first message has started it) and how many threads are working out of the total. Every local day starts a fresh lead session; an earlier day's is kept, read-only.
- **TODAY'S PROJECTS**: only the projects that have threads today, each with its manager's status and its count, and today's threads nested under it (the title, then *status · guest · age*).
- **EARLIER**: one row per earlier day with threads, newest first: its label (*yesterday*, *thursday*, *last thursday*, *nov 12*) and date, and *N threads · project short names*. `enter` or `→` expands it to that day's threads (*project · status*, where a destroyed thread reads *done*), `←` folds it.

`↑` `↓` walk the rows. On a terminal 140 columns or wider the selection drives the pane docked on the right:

- **The lead: the Today pane.** The mascot (when there's room), the date, *what's on today?*, a line on how the lead works, chips for the lead's status, today's threads and how many are working, a box to talk to the lead, suggestions (*what's running right now?*, *clean up destroyed threads*, *summarize today's work*, *start a thread in* the most recently active project), a card for the latest earlier day with *open the day ›* and *↳ pick up where yesterday left off*, and **TODAY SO FAR** (today's threads with project, status and age). `tab` gives the pane the keys: type and `enter` to send, `tab` / `↓` (`shift+tab` / `↑`) to move between the box, the suggestions and the actions, `enter` to send or do one, `esc` back to the list. Everything sent goes to today's lead with `POST /api/lead` (which starts it with the day's first message), and the pane then shows the lead's conversation. *Pick up where yesterday left off* sends the lead yesterday's recap (`GET /api/days/{date}`) and its threads that are still open (not destroyed or archived). Once today's lead has a conversation, `enter` on the lead opens it, as in the all-time list (and `f` full screen).
- **An earlier day: the previous-day pane.** *yesterday · fri, nov 27* with a *past day · read only* badge and *back to today ›*; *what you did yesterday* (or *on thursday*) with tiles for its threads, projects and whether a lead session was saved; the lead's **recap** as markdown (*writing the recap…* while the authority writes it: opening a day starts it, and a `day` event on the pack feed says it's ready); the day's threads by project; *↳ bring this into today*, which seeds today's lead with the day's recap and open items; and a box, *ask jarvis about yesterday…*, which sends the lead your question with the day's recap and threads as context. `enter` on an expanded day (or `tab`) gives the pane the keys.
- **A thread: its conversation**, as in the all-time list, under a status card: project, status, guest, last activity, and the branch when its events show the checkout. A task's has its [AGENTS block](#tasks-and-their-agents) between the two.
- **A task's agent: its conversation**, under the agent's bar (see [Tasks and their agents](#tasks-and-their-agents)).
- **A project**: its manager's conversation, as in the all-time list.

Below 140 columns there's no pane: the daily list takes the width, and `enter` opens the lead, a manager or a thread full screen as the all-time list does. `rux --simple` draws the daily list too, and `enter` opens the agent outside the TUI as described above. The tree (`v`), its rendering (`z`) and MONITOR (`m`) are the same in both views.

## Tasks and their agents

A **task** is a thread whose agent (the *orchestrator*) started other threads with `start_thread`: its **agents**, each with a name (`impl-claude`), a role and an engine. The pack carries them on the task (`ThreadSummary.agents`, oldest first), and the TUI shows them in three places.

**The lists.** A task is one row, *task · 3 agents · 2 working · $2.84* under its title, with its agents nested under it, one line each: the engine's color (`■`: Claude Code orange, Codex blue, the rux harness violet), the name, a status dot and the tool it's running (or *queued*, *needs input*, *reported ok*), with how long it has worked. Both the daily and the all-time list do this; agents never show as rows of their own. `↑` `↓` walk onto them, and `enter` (or, docked, just selecting one) opens an agent's conversation. The tree draws the task's card, with the same line, and no agent cards.

```
   │ ● Fix multi-currency rounding                      │ AGENTS                                                cost   tok   time
   │   task · 3 agents · 2 working · $2.03              │ ❯ ● orchestrator claude-code/opus ‖ waiting          $0.41   38k    17m
   │   ├ ■ impl-claude    ● Bash · 14m                  │   ● impl-claude  claude-code/opus Bash go test ./…   $1.62  204k    14m
   │   ├ ■ impl-codex     ● edit · 14m                  │   ● impl-codex   codex/gpt-5.5    edit money.go          –  131k    14m
   │   └ ■ critic         ● queued                      │   ● critic       deepseek/v4      queued                 –     0      –
                                                        │ ──────────────────────────────────────────────────────────────────────
```

**The AGENTS block.** A task's conversation (docked or full screen) has the block over its transcript: the orchestrator first, then one row per agent, in fixed columns: a marker, the status dot, the name, engine/model in the engine's color, the step or state, estimated cost (from the [model proxy's metering](spend.md); *–* when nothing was metered and the engine reports none), tokens, *bud* (the share of its budget used, amber from 80%, red at 100%; only when an agent has a budget), and time (since it started, until its last reply once it stops). Under the rows, the task's total against its limit with a meter. An open agent's bar has its budget meter, its estimate and plan (*est., billed* or *est., covered by plan*), its tokens by kind and its account's quota. Opening a task gives the block the keys:

| Key | Does |
| --- | --- |
| `↑` `↓` | move in the block |
| `enter` | open the selected agent; on the orchestrator, type to it |
| `x` | interrupt the selected agent (`POST /api/threads/{task}/agents/interrupt {"names":[name]}`); on the orchestrator, the task's own turn |
| `@` | start a message to one agent (`@name …` in the composer) |
| `r` | the results: the block becomes the results table (below) |
| any other letter | starts typing in the composer, to the orchestrator |
| `esc` | back to the list, without interrupting anything |

**The results.** `r` turns the block into a results table of the agents that reported (or are still working): a row per agent, a column per field they reported (the union, as many as fit; "+N more fields" says what didn't), rux's diff (+added −deleted), cost and time; ◆ marks the agent whose work is in the task's PR. Under the rows: the selected agent's summary, the task's PR, and the orchestrator's question when one waits, with its options numbered. `↑` `↓` choose an agent, `1`–`8` answer the question with that option (its action, such as opening the PR, runs then; `POST /api/threads/{task}/decision`), `x` declines it, `enter` opens the agent, and `r` or `esc` go back to the agents. See [results](lead-and-sub-agents.md#results) and [decisions](lead-and-sub-agents.md#decisions).

In the composer, the top border reads *to orchestrator (@name: one agent)*: a message goes to the orchestrator, and one that starts with `@name` goes to that agent alone, without the `@name` (`POST /api/threads/{agent}/messages`; the authority notes a copy in the orchestrator's log). An unknown name stays in the box with *no agent named …*. `esc` in the composer gives the block the keys back (unless the orchestrator is working: then it interrupts, as in any conversation).

**An agent.** `enter` on an agent opens its conversation, an ordinary thread's, under a bar: *‹ impl-claude claude-code/opus ● Bash go test … · 14m*, then the task and *agent 2 of 4*, its role and branch, then what it has spent against its budget, its tokens and the account it runs on. The bar has the keys first: `[` and `]` go to the previous and next agent, `x` interrupts it, `esc` goes back to the task (with the agent selected in the block), and `enter` or any letter types to it: the composer reads *to impl-claude*, and the agent reads the message when its current step ends.

**There is no `tab` binding for agents**: `tab` hands the keys back to the list, as in every conversation. The block, the bar and the nested rows come from `thread.status` and `agent.status` (one agent's row, at most once a second) on the pack feed. The block is drawn only when what it shows changes, and kept as drawn otherwise: the spinner is in the transcript's step line, not the block, so a spinner frame never redraws it (drawing per frame is what made the old sub-agent tabs lag, #29).

## Keys

| Key | Does |
| --- | --- |
| `←` `→` `h` `l` | up and down a level (leader, project, thread); in the tree, `→` picks the child nearest the card, not the first; in the list, `←` folds an open project and `→` unfolds it |
| `↑` `↓` `j` `k` | in the tree, move within a level (threads run on from one project into the next); in the list, move a row |
| `v` | tree or list |
| `z` | tree rendering: `all` or `focused` (saved on the authority, so the web app follows) |
| `y` | the list's filter: **Daily** (the default) or **All time**, saved on the authority (see [Daily and all time](#daily-and-all-time)) |
| `tab` | in the daily list, docked: on the lead, the Today pane takes the keys; on an earlier day, the previous-day pane |
| `enter` | on a thread or a project's manager: open its conversation; on a project with no manager: open its empty conversation, where `enter` starts one; elsewhere: step into the next column |
| `o` / `O` | open the selected agent (thread, manager, lead or sub-agent) outside the TUI: as rux shows it (`o`, `rux agent REF`), or in its own harness on its session (`O`, `--native`). In Rex, in a pane beside the TUI; elsewhere `o` opens the conversation here and `O` runs the harness in this terminal (in `rux --simple`, see above). See [rux in Rex](rex.md) |
| `n` | new thread in the selected project |
| `p` | new project, from GitHub or a local directory |
| `m` / `,` | open MONITOR / SETTINGS over the nav view; `esc` goes back |
| `a` | show or hide archived threads |
| `?` | help |
| `esc` | leave the conversation or a dialog |
| `[` `]`, `x`, `@name` | in a task and its agents: see [Tasks and their agents](#tasks-and-their-agents) (no `tab` binding) |
| `q`, `ctrl+c` | quit (`ctrl+c` anywhere; `q` outside text fields) |

### Conversation

`enter` on a thread opens it. It is the view [`rux agent`](lead-and-sub-agents.md#the-window) draws, from the same package (`internal/rux/chatview`): a status line, markdown text, tool calls with their results under `└`, rux ui cards, a spinner and a "working… esc to interrupt" line, messages from other agents as `◂ name`, errors in red, a task's AGENTS block above the transcript (see below), and the prompt in the composer: who it's for and where it runs on the top border, harness · model · effort and the send key on the bottom one (the same box as the Today pane, a past day's "ask", and the new thread form's task). `ctrl+o` opens its commands and `?` (on an empty prompt) its shortcuts. Type in the box at the bottom and press `enter` to send a message (`POST /api/threads/{id}/messages`). Click a tool call (or press `ctrl+e` for all of them) to open it. `↑`/`↓`/`pgup`/`pgdown`/`home`/`end` and the mouse wheel scroll. The header shows the path as `‹ project › thread` (click `‹` to go back). `esc` interrupts a working thread (`POST /api/threads/{id}/interrupt`) and, otherwise, returns to the nav view; `tab` returns without interrupting. A sub-agent's conversation, and an earlier day's lead session, are read-only: the composer stays, locked, with the reason. `ctrl+t` opens the agent in its own harness (Claude Code or Codex, on its session) outside the TUI: in a Rex pane, or a new terminal window ([rux in Rex](rex.md)). [Agent links](agent-links.md) are cards in the conversation: `ctrl+g` picks one, `enter` opens it and `esc` comes back.

A project with no manager (or the leader, with no lead yet) opens the same view, titled *project › manager* with the status *not started*, showing the welcome (the mascot, and what the manager or lead does) and the box "Tell the manager what to do". `enter` sends the first message: it shows as your message with the starting spinner, and when the API returns the manager's thread the view switches to it and its events stream in. If starting fails, the text goes back into the box and the error shows in the transcript. `esc` returns to the graph.

### New thread

`n` opens a small form for the selected project: the **prompt**, **placement** (a VM by default, or `local` for the host itself; `ctrl+l` toggles) and **authority** (`auto`, where the pack leader places it, or a specific authority). `local` needs `host` in the project's [zone](projects-and-managers.md#zoning-a-project). `enter` creates it with `POST /api/threads`:

```json
{"project": "web", "prompt": "write docs", "placement": {"authority": "nuc", "local": true}}
```

and opens the new thread.

### New project

`p` opens a dialog with two tabs (`tab` switches). `esc` cancels, and errors show inside the dialog.

- **GitHub**: your repositories (`GET /api/repos`), filtered as you type. A name you type that looks like a
  repo (`owner/name`, a URL, `git@github.com:owner/name`) gets a "use as typed" row on top. `enter` adds the
  highlighted row.
- **Local directory**: a browser for the authority's machine, starting at your home directory
  (`GET /api/fs/dirs`; only folders inside home). Git checkouts are marked `git`. `enter` or `→` opens the
  highlighted folder, `←` or backspace (with an empty filter) goes up, and typing filters (start with `.` to
  see dot-folders). `enter` on the first row, "this directory", adds the folder you're in, and `ctrl+a` adds
  the highlighted one without opening it. To enter a path by hand, type it starting with `/` or `~` and press
  `enter` on the first row. A folder that isn't a usable checkout comes back with the server's reason in the
  dialog, for example *not a git repository; run git init and commit first*.

Both end in `POST /api/projects` (`{"repo": ...}` or `{"dir": ...}`; see
[Adding a project](projects-and-managers.md#adding-a-project)), and the new project is selected in the
PROJECT AGENTS column. A directory project's card and preview show its path, with `~` for home. Browsing and
adding directories only work from the machine itself, so the TUI there talks to the authority's unix socket.

### Monitor

MONITOR has three columns in the same card style, from the same feed. `←` `→` move between them, `↑` `↓` within one. `enter` opens a shell on the selected guest or host (nothing on a client), and `o` opens a guest's thread.

- **CLIENTS**: every UI connected to the pack right now (`clients` in the pack view): TUI or web, the device, the authority it connected through, when it connected and when it was last seen. Selecting one selects the host it came through.
- **HOSTS**: every authority: up, down or joining, a ★ for the leader, OS, CPUs, load, guest slots used and maximum, working threads, uptime. Then each [Proxmox node](../rox/proxmox.md#in-the-pack-and-the-monitor) the pack reaches, marked ⬢: its CPUs, CPU use and load, memory, guests running out of all and how many threads use them, the authorities it's reached through and its uptime, or `unreachable` with the end of the error.
- **GUESTS**: the rox VMs (`guests`) on the selected host, or on every host while CLIENTS is focused (a Proxmox guest is listed under its node, not the authority that launched it; on a node, its containers and VMs with their VMID, the threads using rox's, and `not rox's` for the others; a guest a thread uses can be slept, downed and shelled into through the authority that runs the thread): phase, backend, CPU %, memory used and limit, the ports its host's Tailscale serves from it (`tailnet 3000:8443/app` for [`rox serve`](../rox/funnels-and-tailscale.md#rox-serve), `public 5173:443` for `rox funnel`: guest port, then HTTPS port and path), and the thread using it.

**Shell.** On a guest, `enter` runs `rox shell GUEST` (with `-S HOST` for a guest on another authority; rux's guests have no project checkout, so no directory is added). On the host this machine runs, it opens your `$SHELL`; on another host of the pack it runs `ssh <the authority URL's hostname>`, or says there's no address when the URL is only loopback. Inside Rex (`REX_BLOCK` set) the shell opens in a new pane to the right of the TUI with `rex split`, so the TUI stays live; otherwise the TUI suspends until the shell exits.

With a guest selected, `s` sleeps it and `d` downs it (after a `down NAME (thread ID)? y/n` prompt in the footer). *Sleep* stops the guest and keeps its disk, like `rox stop` and the server's idle sleep; on a stopped guest `s` wakes it (`rox start`). *Down* removes the guest, like `rox down`. A guest that a thread uses goes through the thread's own sleep, wake and destroy path, so the thread's status stays right; a spare guest with no thread goes straight to rox. Downing a guest whose thread is mid-turn says so in the prompt. The web app's monitor has the same buttons on each guest card.

The TUI identifies itself to the authority with `X-Rux-Client: tui` and `X-Rux-Device: <host name>` on its pack stream, which is how it shows up as a client.

### Settings

**SETTINGS** (`,`) renames the authority, draws a new mascot (or goes back to the T-rex) and picks
the theme, and switches the tree rendering (`focused` or `all`): `↑` `↓` to move, `enter` to change. See [settings and themes](theming.md). The web app's settings also have **App** (install it, or the iPhone steps) and **Notifications** (turn them on for this device, choose what notifies, send a test, revoke devices): see [the installed app and notifications](notifications.md).

## One API, two clients

The TUI keeps no state of its own and reads nothing from `~/.rux`: it is only a client of the authority's HTTP API, the same one the web app uses.

Agents write much of what the API returns (titles, messages, results, decisions), so the TUI cleans every string in the authority's answers and events before it draws them: terminal control sequences (CSI, OSC, DCS, APC, PM and SOS, with their terminators), C0 controls other than newline and tab, DEL and C1 controls are dropped, and the text around them shows as it is (emoji and wide characters included). The TUI's own colors and markdown styling are added afterwards. `rux agent`, `rux thread` and the other commands that print the authority's text clean it the same way.

| What | API |
| --- | --- |
| The pack, and live updates | `GET /api/pack`, SSE `GET /api/pack/stream` (`pack`, `pack.delta`, `pack.clients`, `thread.status`, `agent.status`, `thread.event`) |
| Project names | `GET /api/projects` |
| The daily view | `GET /api/days`, `GET /api/days/{date}` (a past day's recap), the `day` event; `PUT /api/prefs {"view"}`; `POST /api/lead` |
| Sleep, wake or remove a guest | `POST /api/guests/{name}/sleep`, `/wake`, `/down` (`?authority=NAME` for a guest on another member of the pack, which forwards it; `?force=1` to down a guest whose thread is mid-turn, else 409 `busy`) |
| A thread's conversation | `GET /api/threads/{id}/events/page` (a sub-agent's, read-only: `/api/threads/{id}/subagents/{sub}/events/page`) |
| Send a message, with any files attached | `POST /api/threads/{id}/messages` (`{"text", "files"}`: see [attaching files](screenshots-and-files.md#attaching-files-to-a-message)) |
| A task's agents | in the pack (`ThreadSummary.agents`) and `agent.status`; interrupt one: `POST /api/threads/{task}/agents/interrupt {"names"}`; message one: `POST /api/threads/{agent}/messages` |
| New thread, with `placement` | `POST /api/threads` |
| Start a project's manager | `POST /api/projects/{id}/manager` |
| Agent link and pull request cards | `GET /api/links?ref=…` ([agent links](agent-links.md#api)), `GET /api/github/pr?repo=OWNER/REPO&number=N` ([pull request cards](pull-requests.md#api)) |
| New project | `POST /api/projects` (`{"repo"}` or `{"dir"}`), picked with `GET /api/repos` and `GET /api/fs/dirs?path=&hidden=1` |
| Notifications (web app only; the TUI has `rux authority push`) | `GET /api/push/key`, `POST/DELETE /api/push/subscribe`, `GET /api/push/devices`, `PATCH/DELETE /api/push/devices/{id}`, `POST /api/push/test`, `POST /api/push/viewing`: see [notifications](notifications.md) |

The web app has one home, the nav view (`#/`; the old `#/pack` redirects there): its bar has the name, the live status, the layout toggle, **monitor** (`m`) and **settings** (`,`). Everything else (a thread, a manager, the monitor, settings, the new thread and new project forms) opens over it with only a `‹ esc` back row, and `esc` goes back. The nav view shows the pack as a **tree** (the selected card held in the middle, the whole width to itself; drag or scroll to look around, pinch or ctrl+scroll to zoom, `+` `-` `0` or the zoom buttons too; `→` picks the child nearest the card) or a **list** (a file explorer; projects fold), switched with the toggle or `v`; `z` (or **settings → Work → tree**) switches the [tree rendering](theming.md#tree-rendering) between `all` and `focused`, which the list follows too (the list unless you pick the tree; phones get both, the tree by touch: drag to pan, pinch to zoom, tap a card to select it and tap it again to open it); on a wide screen (1100px and up) the list docks the selection's conversation (or the monitor, for the leader) in an **agent panel** on its right: `enter` talks in it, `esc` comes back to the list, `f` or **⤢ full screen** opens it over everything. Narrow screens always get the list, where tapping a thread opens it, tapping a project folds it, and its **manager** button opens the manager. Both come from the same feed: **LEADER** (name, term, vault, authorities up/total, threads working/total), **PROJECT AGENTS** (one card per project with its manager thread, `kind: "manager"`: status, workers working/total, cost; tapping it opens the manager's conversation; a project with threads but no manager says so and opens the manager composer; threads with no project are "scratch"), and **THREADS** (the selected project's workers and hand-started threads, newest first, each with status, authority, guest and a sub-agent count that opens the sub-agent's conversation; archived ones behind the *archived* toggle). `enter` (or a double click) on a card opens it full screen: a thread, a project's manager, or the monitor for the leader. `esc` (a second one, if the composer has focus) or the `‹` in the bar goes back to the tree with the same card selected; so do settings, new thread and new project. On a phone the tree goes a level at a time: the leader and projects, then a tapped project's threads with its manager on top (`‹ projects` goes back up); tapping a thread opens it. The **monitor** (`#/monitor`, `m`) is the dashboard described under [Monitor](#monitor). It no longer reads `/api/overview`. **Settings → Display → width** picks **fitted** (the default: conversations, the composer, the daily view and the monitor keep to a readable column) or **full** (they fill the width of a wide screen, the agent panel included); it is this browser's choice (`rux.wide` in localStorage), not shared with the TUI, and phones are unchanged. `kind`, `guests` and `clients` are optional (an older authority omits them), and `pack.clients` carries the full client list. Open `/?fixture` to render `web/fixture.json` with no authority. Anything the TUI can do is a call the web app can make, and the wire types live in `internal/rux/authapi`.

## Environment

| Variable | Does |
| --- | --- |
| `RUX_AUTHORITY_URL` | attach to an already running authority at this URL instead of starting the local one |

## Monitor

MONITOR (`m` from the nav view, or the pulse icon in the web app) is a dashboard the authority
builds (`GET /api/monitor`) as one [rux ui](rich-ui.md) spec, which the web app and the TUI each
render, so both show the same thing:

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
- **Connections**: your devices (the web app and TUIs holding the pack feed), the hosts they reach (Proxmox nodes too, with a PVE badge and the authorities they're reached through; their guests and the threads using them hang off the node, and guests rox didn't make are one "other guests" box),
  and each host's guests, live links animated. Tapping a host in the web app scrolls to its card.
- **Hosts**: a card each, with CPU and memory for the last six hours and the guest slots in use,
  and what it can run (the guest types placement matches against a project's zone; `host` is marked).
  The authority samples the pack every 30 seconds and keeps a day. A Proxmox node gets a card too: Proxmox VE release, CPUs, memory and uptime, who reaches it, its CPU, memory and disk history, meters for CPU (with load), memory (with swap), the guest storage and the root disk, guests running and stopped, a table of rox's guests with the thread using each, the other guests by name, what can run there, and what the API token can't read.
- **Guests**: a table (host, phase, backend, CPU, memory, exposed ports, thread) and the running guests' CPU over
  the last two hours.
- **Tailscale**: every guest port a host serves to the tailnet ([`rox serve`](../rox/funnels-and-tailscale.md#rox-serve)) or the
  internet (`rox funnel`): host, guest, `guest:https` ports (with the path when it isn't `/`), access
  (`tailnet` or `public`) and the URL.

It refreshes every ten seconds. In the TUI, `↑↓` scroll it and `g` switches to the hosts and guests
columns, where `s`/`d` start, stop and remove a guest and `enter` opens a shell.
