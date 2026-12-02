---
sidebar:
  order: 1
---

# Lead and sub-agents

`rux agent` is a conversation, in your terminal, with one of your [authority](authority.md)'s agents: its
**lead**, a project's **manager**, a thread, or a thread's sub-agent. The agents themselves run on the
authority, as threads; `rux agent` is a client of the authority's API, like the [authority TUI](authority-tui.md)
and the web app, and draws the conversation the way the authority TUI does.

## Who you talk to

| Command | Talks to |
| --- | --- |
| `rux agent` outside a project's checkout | the authority's lead: the agent above every project, which talks to their managers and starts work where it's needed |
| `rux agent` in a project's checkout | that project's manager (the checkout is the project's local directory, or its `origin` is the project's repo) |
| `rux agent lead` | the lead, from anywhere |
| `rux agent PROJECT` | the project's manager: a project id, name, repo or unique id prefix |
| `rux agent THREAD` | a thread: its id, a unique id prefix, or its title |
| `rux agent TASK/NAME` | one of a [task](#tasks-and-their-agents)'s agents, by name (it's a thread of its own, so you can talk to it) |
| `rux agent THREAD/SUB` | a sub-agent of a thread (by id, id prefix or name), read-only |
| `rux agent SUB` | a sub-agent by its id alone, read-only |

An exact thread id wins over a project of the same id; then projects, then threads by prefix or title, then
sub-agent ids. A name that matches several things lists them, so you can use an id. `rux thread open REF`
opens the same conversation (see [`rux thread`](threads-cli.md)).

`rux agent` starts the local authority first if it isn't running (`RUX_AUTHORITY_URL` attaches to another). If
the lead or the manager doesn't exist yet, the conversation opens empty, with the authority's mascot, and
your first message starts it (`POST /api/lead`, `POST /api/projects/{id}/manager`). The lead starts a fresh session every local day; earlier days' sessions stay, read-only (see [the daily view](daily-view.md)).) Either way the lead and
managers start sub-agents for the work as threads of their own, in guests the authority places (see
[projects and managers](projects-and-managers.md)).

## The window

```
 ● mac · running · 3 turns · 41s

  ❯ fix the flaky auth tests and update the docs

  I'll split this between two workers.

  ● start_thread fix-auth-tests
    └ started t-8f2c1a on mac

  ◂ docs  Updated docs/auth.md; pushed rux/docs.

  ⠙ Bash go test ./...  esc to interrupt

╭─ api manager ─────────────────────────────────────────────────── mac · g-api ─╮
│ Tell the manager what to do                                                   │
╰─────────────────────────────── claude code · opus · effort high · enter send ↑ ─╯
```

- **The header line** is the thread's status, the authority it runs on, and its turns and time.
- **The transcript**: markdown text, tool calls with their results under `└` (click one, or `ctrl+e` for all),
  messages from other agents as `◂ name`, rux ui cards (answered in the web app, or by replying), notes and
  errors, and a spinner while it works.
- **Sub-agents** an engine starts inside its own turn (Claude Code's Task tool, say) show in the transcript,
  folded under the step that started them; `rux agent THREAD/SUB` opens one, read-only.
- **The prompt**, in the composer every chat in rux uses (the web app's composer card, in text): who it's for and where the agent runs on the top border, and on the bottom one its harness · model · effort and the send key. A read-only conversation (a sub-agent, an earlier day's lead) keeps the box, locked, saying why.
- An empty lead or manager shows the welcome: the authority's mascot, its name and what talking here does.

### Keys

| Key | Does |
| --- | --- |
| `enter` | send (`shift+enter` for a new line in terminals that report it, such as kitty, Ghostty, WezTerm, foot and iTerm2; `alt+enter` or `ctrl+j` everywhere) |
| `esc` | interrupt the working agent (`POST /api/threads/{id}/interrupt`) |
| `ctrl+o` (or `ctrl+k`) | commands: go to an agent, interrupt, open every tool call, shortcuts, quit; type to search |
| `?` | shortcuts (on an empty prompt) |
| `ctrl+e` | open every tool call |
| `↑` `↓` (on a one-line prompt), `pgup` / `pgdn` (or `ctrl+u` / `ctrl+f`), `home` / `end`, mouse wheel | scroll |
| `ctrl+c` | clear the prompt; on an empty prompt, take off the attached files, then quit |
| `ctrl+d` | quit |

Commands typed in the prompt: `/quit` (`/exit`, `/q`), `/interrupt` (`/stop`), `/expand`, `/help`, and `/attach PATH…` and `/detach [N]` for [files to go with the message](screenshots-and-files.md#attaching-files-to-a-message). Pasting or dropping a file's path attaches it too.

Quitting leaves everything running: the threads are the authority's, and `rux agent` (or the authority TUI,
or the web app) picks them up again.

## The same view in the authority TUI

The authority TUI's conversation (bare `rux`: `enter` on a thread, a manager or the lead, docked beside the
list on a wide terminal or full screen) is the same view, from the same package (`internal/rux/chatview`),
fed by the same events. There, `tab` goes back to the nav view. A task's conversation adds the AGENTS block
above the transcript (see [the authority TUI](authority-tui.md)); `rux agent` on a task shows the orchestrator's
conversation without it.
`rux --simple` is the authority TUI without any conversation: `enter` opens the agent with `rux agent` in a Rex pane or a new terminal window ([rux --simple](authority-tui.md#rux---simple)). `rux agent REF --native` opens the agent in its own harness, and `--pane` in a Rex pane ([rux in Rex](rex.md)).

## Tasks and their agents

A **task** is a thread that runs other agents: each **agent** is a thread of its own, with the task as its
parent, on its own guest. The task's own agent is the **orchestrator**; it runs on the thread's default engine,
plans, starts the agents with `start_thread`, waits for them with `wait_agents`, and reads what they report
with `report_result` (see [serve](serve.md#tasks-and-the-mcp-tools)). A thread becomes a task the moment it starts its first
agent; a project's manager or the lead starting work still starts plain workers, as before.

Each agent has:

- a **name** (`impl-claude`, `critic`; lower case, unique in the task, picked for it if the orchestrator
  doesn't), and a **role** (`implementer`, `reviewer`, …), free text shown on its card;
- the **engine, model and account** it runs: the task's unless `start_thread` sets them, so one task can
  run Claude Code, Codex and the harness side by side, each on its own [account](models.md);
- a **budget** (dollars, tokens, minutes, turns). Phase 1 stores and shows it; nothing enforces it yet;
- its **result**, once it calls `report_result`: a summary, tests passed and failed, the diff stat, risks
  and the branch.

You can talk to any agent directly: in the web app pick it in the composer's **to** list or start the
message with `@name`; in the TUI type `@name …`, or open the agent and type. Your message goes to that
agent as a normal turn, and a copy lands in the orchestrator's transcript as a note (not as a turn of its
own), so it knows what you asked for the next time it wakes. The orchestrator's own `send_message` to an
agent works as before.

Where you see a task:

- **The web app** (`#/t/TASK`): the roster of agent cards (name, role, engine · model, account, state,
  current step, cost and tokens, elapsed), the combined timeline of every agent's messages, with a filter
  by agent and milestones or every step, and the composer with its **to** picker and **stop all**.
  `enter` on a card, or `open NAME ›`, drills into one agent (`#/t/TASK/a/NAME`): its transcript, a side
  panel with its engine, guest, spend and result, and a composer that messages it; `[` `]` move between
  agents and `esc` goes back to the task. On a phone the roster folds into one line per agent.
- **The authority TUI**: a task is one row of the list with its agents nested under it, and its
  conversation has the AGENTS block (see [the authority TUI](authority-tui.md)).
- **The pack**: `ThreadSummary.agents` in `/api/pack`, and an `agent.status` event on the pack's stream
  whenever an agent's state changes.

The roster only changes when an agent's status does (its state, step, spend, turns or result), at most
once a second per agent; spinner frames and streamed text never redraw it.

## What happened to the in-process harness

`rux agent` used to run its own lead and sub-agents in this terminal, with model loops on this machine, a
model picker (`ctrl+l`), `rux view` and a control socket. That harness is gone: the authority's lead and
managers do its job, and their workers are ordinary threads you can see from anywhere. `rux PROMPT` and
`rux --model ...` are unknown commands now, `rux agent` refuses its old flags and prompt words, and `rux view` is a deprecated alias of
`rux agent`. `rux headless`, the harness's agent loop run inside a thread's guest (the `harness` engine, see
[serve](serve.md)), stays.
