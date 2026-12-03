---
sidebar:
  order: 9
---

# Rich UI, diffs and dashboards

In a [`rux serve`](serve.md) thread, agents can show UI instead of text: forms, tables, charts and diffs.

## Rich UI, diffs and dashboards

Agents can show UI in their thread, not just text: `rux ui spec.json` renders a
[json-render](https://json-render.dev) style spec with the app's own components (`web/ui.js`):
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

- **Web** (`web/ui.js`): everything, interactive. An Image from another site (an `https:` src) isn't
  loaded by itself: it shows as a link that opens it, so the site doesn't see who read the block.
- **Terminal** (`transcript/ui.go`, used by the `rux` TUI's threads): best effort with text.
  Cards are boxes, Grids and horizontal Stacks sit side by side when there's room, Tabs show every
  tab in turn, line charts become sparklines and bar charts horizontal bars, a Timeline is a text
  Gantt chart, a Graph is its columns with the edges listed, and Code and Diff are drawn with
  line numbers and colors (click a block to show it in full). Inputs show their values; a
  question says it's waiting, and you answer in the web app or by replying in words. Once
  answered it says how. Images and diffs from a shared file say to open them in the web app.

uispec's tests fail if either renderer drifts from the catalog, and `uispec/testdata/every.json`
uses every component.
- `AgentLink` is a card that opens another agent's conversation: see [agent links](agent-links.md).
- `PullRequest` is a GitHub pull request's card (state, branches, size, checks, reviews): see [pull request cards](pull-requests.md).
- [Managers](projects-and-managers.md) have a `thread_stats` tool and are told to answer "how's it going?" with a dashboard.
