---
sidebar:
  order: 9
---

# Agents on your screen

You can ask an agent to use your rux screens for you: "archive everything older than a week in my inbox",
"open the review workspace and show me the failing one", "fill in the deploy form I generated". The lead (and
any thread it hands the job to) sees what's on an open rux screen, the web app on any device or the
[terminal UI](tui-next.md), and acts on it: it clicks, types, presses keys, scrolls and navigates while you
watch. Each agent has its own cursor, an arrow with its name, moving over the real UI; several agents can
use one screen at once, taking turns step by step.

## What you see, and taking the screen back

- **A cursor per agent.** The lead's is the lead's colour; every other agent gets a colour from its id, the
  same on every screen. It shows a bubble while the agent types and fades a few seconds after its last step.
  In the terminal, the agent's name tag is drawn over the element it's acting on.
- **A pill while agents are driving**: "● 2 agents are using your screen · Stop" in the web app, a footer line
  "● 2 agents driving · ctrl+x stops" in the terminal. **Stop** takes the screen back: what the agents asked
  for and hasn't happened yet is dropped, and for a minute that screen refuses them ("the person took the
  screen back"). Esc doesn't stop them: agents press Esc themselves.
- **Agents only use a screen you have open.** With none open, they're told to ask you to open rux.

Agents are told to look before they act, take one step at a time and check its result, prefer their API
tools for data work, and never confirm anything destructive or anything that speaks for you (archiving,
deleting, sending a message on your behalf) unless you asked for exactly that.

## The tools

Every agent of the authority has three MCP tools, next to `start_thread` and the rest: the lead, managers,
workers, a task's agents, and [`rux claude` and `rux codex`](rux-claude.md) sessions.

| Tool | Arguments | Returns |
| --- | --- | --- |
| `screen_look` | `screen?` | the screen as text (below) |
| `screen_act` | `action`, and per action: `ref`, `text`, `submit`, `clear`, `key`, `dy`, `value`, `workspace`, `route`; `screen?` | `done` and the screen after the step, or the error |
| `screens` | | the open screens, one per line |

Actions: `click`, `double_click`, `right_click`, `hover` (`ref`); `type` (`text`, optional `ref`, `submit`
presses Enter, `clear` empties the field first); `press` (`key`: `Enter`, `Escape`, `Tab`, `shift+Tab`,
`ArrowDown`, `PageDown`, `mod+k` where mod is ⌘ on a Mac and ctrl elsewhere, a character); `scroll` (`dy`,
positive is down: pixels on the web, lines in the terminal; optional `ref`); `select` (`ref`, `value`: an
option's label or value); `navigate` (`workspace` by name and/or `route`, such as `/t/THREAD`); `release`
(the agent is done; its cursor fades).

A screen as the agent reads it:

```
screen: web desktop · workspace Messages · route /t/97 · title "Inbox" · client c-7f3a
focused: e1
e1 textbox "Search" = "rux"
e2 button "Archive" [disabled] in Threads
e3 switch "Mute" [unchecked]

text:
# Messages
hello from the thread
```

Each control is a ref (`e2`), its role, its name, then its value, its state (`checked`, `selected`,
`expanded`/`collapsed`, `disabled`), the panel it's in and a line of its text. Refs belong to that screen and
last until its next look or step; a step on an older ref fails with `stale ref eN: look again`. A screen
lists at most 300 controls, visible ones in reading order, and up to about 3000 characters of its text
(`(truncated: …)` when there's more).

**Which screen.** `screen` names one by its client id or its device (`desktop`, `phone`, `tablet`, `tv`,
`terminal`, or `web` for any web app). Without it, an agent gets the screen it used last if that's still
open, else the visible screen that most recently opened or changed (the web app before the terminal on a
tie), else any open one. `screens` lists them, the default first:

```
- c-7f3a · web desktop · workspace Messages · route /t/97 · visible · seen 4s ago · in use by lead, impl-claude · the default
- tui-91 · terminal · workspace Home · route / · visible · seen 12s ago
```

**Several agents.** A screen runs one step at a time, in the order agents asked (first come, first served
across agents), so cursors take turns and it looks concurrent. The lead does several things at once by
starting helpers with `start_thread` whose prompt says which screen (its client id) and what to do there; each
helper is its own cursor. An agent's name is its name in a task (`impl-claude`), else its thread's title (up to
24 characters); the lead's thread (and a local lead session) is the lead.

**Timeouts.** A step has 30 seconds (a look 10; typing longer, by the text's length). A step the screen hasn't
finished by then is cancelled, and the agent is told to look again.

## The wire (for screen clients)

The authority brokers: it picks the screen and queues steps; the screen takes its own snapshot, keeps the
refs, and acts. Every route is the web app's (the owner's session, like every `/api/next` route).

| Route | What |
| --- | --- |
| `GET /api/next/drive/stream?client=CID&device=DEV` | Server-Sent Events. CID is random per page load or TUI run; DEV is `phone`, `tablet`, `desktop`, `tv` or `terminal`. Events: `hello` `{"client"}` on connect; `drive`, a command; `cancel` `{"id"}` when the authority gives up on one (a timeout, the agent gave up, or Stop); a `: ping` comment every 15s. The screen is open while its stream is. |
| `POST /api/next/drive/state` | `{"client", "workspace", "route", "visible", "title"}`: what it shows; on connect, on any change, on visibility change and every 30s. |
| `POST /api/next/drive/result` | `{"id", "ok", "error"?, "screen"?}`: the answer to a command (404 once it was cancelled). Every action but `release` answers with the screen after it. |
| `POST /api/next/drive/stop` | `{"client"}`: the person took the screen back. |
| `GET /api/next/drive` | the open screens: `[{client, device, workspace, route, visible, title, lastSeen, driving: [agent names]}]`, the default first. |

A command: `{"id": "d-…", "agent": {"id": "THREAD" or "TASK/NAME", "name", "kind": "lead"|"helper"}, "action",
"args": {…}, "timeoutMs"}`. A screen: `{"client", "device", "workspace", "route", "title", "size": {"w", "h"},
"focused"?, "elements": [{"ref", "role", "name", "value"?, "checked"?, "selected"?, "expanded"?, "disabled"?,
"panel"?, "text"?}], "text"?, "truncated"?}`.

A screen closing fails what it was asked ("the screen closed before it answered"). A screen sends results only
for the command it was last sent: the authority sends the next one when it answers.

`internal/rux/drivetest` is a fake screen for tests: it opens the stream, answers commands with a handler and
posts the results (`drivetest.Connect(ctx, url, "c1", "desktop", drivetest.Static(...))`).

## Limits

- The screen must be connected to the authority the agent runs on. In a [pack](authority.md), a thread
  placed on another authority doesn't see screens connected to the leader.
- What an agent can reach is what the screen shows: a control off screen needs a scroll first.

The web app's side (how it reads the page, acts and draws the cursors): [drive-web](drive-web.md).
