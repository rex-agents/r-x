---
sidebar:
  order: 5
---

# rux in Rex

Open any rux agent in a Rex pane: the authority's **lead**, a project's **manager**, a **worker thread** or a **sub-agent**. There are two ways to open one:

- **rux view**: the agent's conversation as rux shows it, live. You can read it and send messages, the same as a conversation in the [authority TUI](authority-tui.md).
- **Native harness**: the agent's own harness, Claude Code or Codex, running interactively on the agent's real session in its guest (or on its host, for a host thread). You drive it as you would in a terminal. rux pauses its own runner for that session meanwhile, and takes the session back when you exit.

```
rux rex install                  # once: the Rex actions, in Rex's palette under Rux
rux agent --list                 # the agents
rux agent lead                   # the lead's conversation, here
rux agent web --native           # the web project's manager, in Claude Code, on its session
rux agent 20261129-0051 --pane   # a thread's conversation, in a new Rex pane beside this one
```

## rux agent's flags

[`rux agent REF`](lead-and-sub-agents.md) is the rux view: the lead, a project's manager, a thread or `THREAD/SUB`, by the same refs. Its flags open the agent other ways:

| Flag | Does |
| --- | --- |
| (none) | The rux view in this terminal. |
| `--native` | The native harness, attached to the agent's session (below). It exits when the harness does, and the session goes back to rux. A sub-agent opens its own session; a lead or manager needs a thread first (one message starts it). |
| `--force` | With `--native`: interrupt a turn in progress. Without it, an agent in the middle of a turn says so and stays with rux. |
| `--pane` | Open it (or `--native`) in a new Rex pane: a split beside this one (`--split right`, `left`, `above` or `below`), or a new tab outside Rex. Prints the new pane's block ID. |
| `--authority URL` | The authority to ask (default: `RUX_AUTHORITY_URL`, else the local one). Panes and windows get it passed on, since they don't inherit your environment. |
| `--list [--json] [--archived]` | The agents, in order: the lead, then each project's manager, threads and, under each thread, its sub-agents. The JSON is what the Rex pickers read: `{"agents": [{"id", "kind", "title", "project", "status", "authority", "guest", "host", "parent"}]}`, where `kind` is `lead`, `manager`, `worker` or `subagent`. |

These were `rux open` on the `feat/rux-rex` branch, which never shipped; `rux agent` is the one command for talking to an agent. `rux tui [--simple]` is a hidden alias of bare `rux` (and `rux --simple`), there so a Rex action can run it.

## Rex actions

`rux rex install` writes `rux.lua` beside Rex's `init.lua`, adds `require("rux")` to `init.lua` once, and reloads Rex. `rux rex uninstall` removes both, and `rux rex lua` prints the module. It's the same mechanism as [`rox-rex install`](../rox/rex-actions.md), and the two modules coexist.

The agent pickers read `rux agent --list --json` and open `rux agent REF [--native]` in a split beside the pane that asked (a new session when there's no pane):

| Action | Palette title | Does |
| --- | --- | --- |
| `rux_open` | Rux: Open an Agent… | Pick any agent, sub-agents included, then **rux view** or **Native harness**. |
| `rux_open_view` | Rux: Open an Agent's Conversation… | Pick an agent; open its rux view. |
| `rux_open_native` | Rux: Open an Agent in Its Own Harness… | Pick an agent; open it natively. |
| `rux_open_lead` | Rux: Open the Lead… | The lead; asks how to open it. |
| `rux_open_manager` | Rux: Open a Project's Manager… | Pick from the managers. A project's manager appears once it has a conversation; until then, open it by name (`agent=PROJECT`). |
| `rux_open_thread` | Rux: Open a Thread… | Pick from the worker threads. |

All of them take `agent`, `native`, `force`, `authority` and `cwd_dir`, so they work from `rex do` and key bindings without a picker:

```sh
rex do rux_open agent=lead native=true
rex do rux_open_view agent=20261129-005112-e14664
rex do rux_open_native agent=web force=true
```

```lua
-- init.lua
rex.bind("cmd+shift+o", "rux_open")
```

rux's other commands are actions too, generated from their definitions like rox's: `rux_tui`, `rux_claude`, `rux_codex`, `rux_update`, `rux_authority_start|stop|status|caps|logs|rename|skills|push_test`, `rux_project_ls|zone|accounts|budget|skills|workspace`, `rux_thread_ls|start|archive|usage|budget` and `rux_theme_use|set|reset`. They behave like [rox's actions](../rox/rex-actions.md#what-you-see): from the palette or a key they run in a split that stays open, so you see their output; from `rex do`, quick ones return it. Thread actions pick from the worker threads. **Rux: Archive a Thread** asks first, since archiving removes the thread's guest and files. **Rux: Authority Logs** follows the log. Switches that are on by default (`--review`, `--github`, `--model-proxy` of `rux authority start`) can be turned off with `name=false`.

Commands for agents in guests, rux's internals (`runner`, `share`, `ui`, `serve`, `agent spawn`, …) and those that make no sense from the app (`rux version`, `rux theme` and `theme presets`, `rux authority tree|view`, `rux push devices|revoke|contact`) aren't bridged. Every command `rux` routes has an entry in `rexbridge.RuxSpecs`, bridged or skipped, and a test fails when a new one doesn't.

`rux update` rewrites `rux.lua` (and rox-rex's `rox.lua`) with the new binaries. The actions run rux by the path `PATH` gives it, so Homebrew's link keeps working after an upgrade.

`rux rex install` is part of rux, not `rox-rex`, because the actions run rux and change with it. rux knows where it is installed. It can rewrite `rux.lua` when it updates. People who use rux without rox-rex's hooks still get the actions. rox-rex keeps to rox.

### From the authority TUI

On a card in WORK, `o` opens that agent's rux view in a Rex pane beside the TUI, and `O` opens it natively. A thread, a project's manager, the lead and a sub-agent all have a card. In a conversation, `ctrl+t` opens it natively. Outside Rex, `o` opens the conversation in the TUI, and `O` runs the native harness in the same terminal, with the TUI suspended until it exits.

In [`rux --simple`](authority-tui.md#rux---simple), which has no chat, `enter` opens the agent outside the TUI: in a Rex pane when the TUI runs in Rex, a new Rex tab when the actions are installed, else a new window of your terminal (iTerm, Terminal, Ghostty, WezTerm or kitty on macOS; `$TERMINAL` and the usual emulators on Linux). `N` does the same with `--native`. When nothing can open (over ssh, say), the footer shows the command to run and why.

The web app has no "open in Rex": a browser can't reach your Rex server. On the machine, use `rux agent ID --pane` with the ID from the web app's thread view.

## The native harness

| The thread's agent | Its native harness |
| --- | --- |
| Claude Code (the default) | `claude --resume SESSION`, with the thread's MCP tools (`mcp__rux`), allowed tools, model, effort and system prompt. Before the first turn, `--session-id SESSION` instead, so the native harness starts the thread's session. |
| Codex | `codex resume THREAD`, with the thread's model and effort, bypassing Codex's sandbox (the guest is the sandbox). The thread needs one turn first, which starts its Codex thread. |
| rux's own loop (`anthropic/…`, `openai/…`) | None: it has no interactive harness. The rux view still works. |

| The thread runs | `rux agent --native` runs |
| --- | --- |
| In a guest | `rox shell [-S AUTHORITY] GUEST -- RUX __attach --state STATE` |
| On its authority's host (`placement.local`) | `RUX __attach --state STATE` on that machine, or `ssh -t HOST -- …` from another one |

The harness gets the thread's environment: the authority's model proxy with the thread token (no model keys in the guest), and the Git credential helper. `rox shell NAME -- COMMAND` runs a command with a terminal from the guest's login shell (see [rox shell](../rox/shell-and-files.md)).

### One writer per session

rux's runner keeps `claude -p` (or the Codex bridge) running between turns and writes every message into the session. An interactive `claude --resume` beside it would be a second writer on the same session file. Each would miss the other's turns, and they would interleave entries. So `--native` hands the session off instead of sharing it:

1. **Ask.** `rux agent --native` calls `POST /api/threads/{id}/native` (`{"force": true}` with `--force`). The authority asks the thread's runner and waits up to 90 seconds for its answer. For a thread on another authority of the pack, run it against that authority: native sessions aren't among the actions the pack leader takes on another member's threads (see [quorum](quorum.md#threads-on-other-authorities)).
2. **Hand off.** If a turn is in progress, the runner answers `busy`, or interrupts the turn when forced. It then closes its agent's stdin, so the agent finishes and exits (it is killed after 30 seconds), and holds new messages. It writes the interactive command line to `STATE/native.json` (mode 0600, `STATE` being the runner's state directory) and answers `rux_native {state: handed_off, attach, harness, session}`. The thread's status becomes **native**.
3. **Attach.** `rux __attach --state STATE` takes `STATE/native.lock` and runs the harness in the pane's terminal. A second attach finds the lock taken and refuses.
4. **Hold.** Messages sent meanwhile, from the rux view, the web app, a manager or a sub-agent's report, are accepted and acked as usual. They wait in the runner's on-disk inbox (*message held until the native session is handed back*).
5. **Hand back.** The runner hands the session back when the lock comes free: the harness exited, or the pane closed. It also hands it back when nobody attaches within two minutes, or when `POST /api/threads/{id}/native/release` asks while nothing holds the lock. `rux agent --native` calls release as it exits, so the handback is immediate.
6. **Import.** On handback the runner reads what the harness added to Claude Code's session file (`~/.claude/projects/*/SESSION.jsonl`). It adds those turns to the thread's events: your prompts as yours, Claude Code's messages and tool results as they are. The rux view and the web app show them (*handed back to rux · N native messages above*). Then the held messages go to a fresh `claude -p --resume`, which has the native turns in its context.

A runner that restarts during a handoff (an upgrade re-execs it) reads `native.json` and keeps the handoff, so it never starts a second writer under an attached harness. While native, the thread doesn't count as idle, so the authority doesn't put its guest to sleep. Codex turns taken natively aren't imported into the rux view, but the Codex thread keeps them, and the next rux turn resumes it.

## API

| Call | Answer |
| --- | --- |
| `POST /api/threads/{id}/native` `{"force": false}` | 200 `{"state": "handed_off", "harness", "session", "attach": [...], "dir", "thread", "guest", "backend", "authority"}`; 409 `busy` (mid-turn) or no runner connected (asleep: send a message to wake it); 422 `error` (no native harness); 504 if the runner doesn't answer (an older runner upgrades when it reconnects). |
| `POST /api/threads/{id}/native/release` | 200 `released` (with `imported`); 409 `attached` while a harness still holds the session. |

Events: `rux_native` (`{id, state, ...}` for each request and handback) and `rux_native_held` (`{id}` of each held message). The wire type is `authapi.NativeHandoff`.
