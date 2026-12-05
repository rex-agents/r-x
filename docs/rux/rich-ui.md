---
sidebar:
  order: 9
---

# Rich UI, diffs and dashboards

In a [`rux serve`](serve.md) thread, agents can show UI instead of text: forms, tables, charts and diffs.

## Rich UI, diffs and dashboards

Agents can show UI in their thread, not just text: `rux ui spec.json` renders a
[json-render](https://json-render.dev) style spec with the app's own components:
layout, Stat tiles, Meter, Table, List, Timeline, Chart (line, area, bar, stacked bar, sparkline),
Graph, Code, Diff and Image, plus inputs (Choice, Select, TextInput, Toggle, Button).

- `rux ui --ask spec.json` asks a question. Your answer (the form values and which button) goes back
  to the agent as a message, so you can answer whenever.
- `rux diff [git diff args]` shows a diff with a file browser, unified or split view, and full
  screen. By default it shows uncommitted changes, including new files.
- `rux ui --catalog` prints the format and components; agents read it before first use.
  `rux ui --schema` prints the same spec as JSON Schema.

### One spec, two renderers

The spec and its component catalog are defined once, in `internal/rux/uispec`: the catalog (every
component and its props), validation, the expressions (`$state`, `$bindState`, `$template`,
`$cond`), `--catalog` and `--schema` all come from there. Each platform translates it its own way:

- **Web** (`web/src/blocks/threadui.tsx`, in conversations and the lead's chat): everything, interactive. An Image from another site (an `https:` src) isn't
  loaded by itself: it shows as a link that opens it, so the site doesn't see who read the block.
- **Terminal** (`transcript/ui.go`, used by `rux agent` and the terminal UI's chats): best effort with text.
  Cards are boxes, Grids and horizontal Stacks sit side by side when there's room, Tabs show every
  tab in turn, line charts become sparklines and bar charts horizontal bars, a Timeline is a text
  Gantt chart, a Graph is its columns with the edges listed, and Code and Diff are drawn with
  line numbers and colors (click a block to show it in full). Inputs show their values; a
  question says it's waiting, and you answer in the web app or by replying in words. Once
  answered it says how. Images and diffs from a shared file say to open them in the web app.

uispec's tests fail if either renderer drifts from the catalog, and `uispec/testdata/every.json`
uses every component.
- `AgentLink` is a card that opens another agent's conversation: see [agent links](agent-links.md).
- `Agents` is a live roster of agents: the lead's threads and their sub-agents (sub-agents under
  their task), each with its status and what it's doing. Props narrow it: `project` (a name or
  id), `thread` (an id: the sub-agents it started, and theirs), `status` (`active`, the default;
  `all`, `working`, `waiting`, `failed`) and `max`; `title` heads it. Pressing a row opens that
  agent's conversation: in the lead chat it drills in right there (see
  [agent links](agent-links.md#in-the-lead-chat)), elsewhere it selects the thread. The lead is
  told to answer "what's running?" or "let me talk to …" with one. The web app reads it from
  `GET /api/threads` (`web/src/blocks/agents.tsx`, rules in `agentsModel.ts`); the terminal draws
  it as rows you can `ctrl+g` to and open like cards, and without the threads (a plain
  transcript) as a line saying where to see it (`transcript/agents.go`).
- `PullRequest` is a GitHub pull request's card (state, branches, size, checks, reviews): see [pull request cards](pull-requests.md).
- `Reviews` is a thread's review queue, live: reviewers' notes on the agent's app with their screenshots, and the
  owner's actions on them (send to the agent, dismiss, share a link, stop). `thread` defaults to the thread it's in; see
  [reviews](review.md#for-you-the-queue).
- `Notifications` is the push notification setup, live on the device it's opened on (this device, every device, a test). The lead sends it when you ask about notifications: see [notifications](notifications.md#the-setup-in-chat). The terminal draws a line saying where to turn them on.
- [Managers](projects-and-managers.md) have a `thread_stats` tool and are told to answer "how's it going?" with a dashboard.
