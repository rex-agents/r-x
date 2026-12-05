# rux tui-next (preview)

`rux tui-next` (or `rux --next`) is the next authority TUI. It doesn't have fixed screens. It
draws the same **workspaces** as the `/next` web app (a theme, plus workspaces of tiled panels
built from catalog blocks) using terminal components. You change it by asking: a workspace
designed in `/next` shows up in the terminal, and a change made in the terminal shows up in the
browser. It's a preview: bare `rux` stays the classic TUI until tui-next covers every screen.

Set `RUX_AUTHORITY_URL` to open it on an authority other than the local one.

## Named workspaces, and apps from files

- `rux tui-next NAME` opens one workspace on its own, as an app: no workspace tabs, and the
  design chat changes only that workspace. If no workspace has that name yet, describe it in the
  design chat (`ctrl+e`) and the composer makes it under that name. `rux tui-next --list` lists the
  names.
- `rux tui-next --file PATH` runs a workspace from a JSON file instead of the authority's: a whole
  document (`{workspaces: [...]}`), one workspace (`{name, layout, panels}`), one panel
  (`{title, spec}`) or one spec (`{root, elements}`). The file reloads when it changes, so you (or
  an agent) can build a terminal app by editing JSON. `rux workspace --catalog` lists the blocks.
  Live blocks still show the authority's threads; undo and the design chat are for the
  authority's workspaces only. Add `NAME` to pick one workspace of a file with several.

## Inline widgets in conversations

In tui-next, an agent's reply can carry a spec, and the conversation draws it as a widget,
the way Claude Code shows a tool's output under the call. The spec can be a `rux ui` card, or a
fenced block in the reply:

    ```json-render
    {"root": "g", "elements": {"g": {"type": "Grid", "children": ["a", "b"]},
      "a": {"type": "Metric", "props": {"label": "Working", "value": 3}},
      "b": {"type": "Metric", "props": {"label": "Waiting", "value": 1}}}}
    ```

Specs made of `/next` catalog blocks are drawn with tui-next's terminal components (live
blocks included). Specs made of `rux ui` components are drawn as before.

## What you see

- **The top bar** lists the workspaces (`1`-`9` switch between them) and the version in use.
- **Panels** are the workspace's layout tree, drawn as frames. A split whose panels would be
  narrower than 28 columns or shorter than 7 rows becomes a tab group, so the same layout reads
  at 80×24 and at 240×60.
- **Size classes** come from the terminal's size and use the workspace's per-device designs:
  under 100 columns (or 24 rows) the phone design (panels become tabs, split views stack, with
  `esc` to go back), 100-159 columns the tablet design, wider the desktop design.
- **The theme**: colors map to truecolor, the nearest 256-colour, or a basic ANSI colour of the same
  hue. The terminal keeps its own background, and a light theme in a dark terminal keeps its hues,
  lifted to a readable contrast. Density, radius (square or rounded borders), border width and
  uppercase headings apply; fonts and type size don't. tui-next guesses whether the terminal is
  light from `COLORFGBG` and assumes dark without it.
- **Blocks**: layout (Stack, Row, Grid, Card, Tabs, SplitView), content (Heading, Text, Badge,
  Metric, Callout, KeyValue, Button, Chart in braille and block characters), controls (Toggle,
  TextField, Picker, Progress, ListRow, …) and live rux blocks (ThreadList, Chat, ThreadInfo, Fleet,
  Projects, ThreadTree; AgentMap shows as the same outline tree). Blocks without a terminal form
  yet (the IDE blocks, HostMonitor, the chart blocks with live data, ThemeStudio, …) show as a
  card that says where to open them.

Changes made anywhere show up within two seconds: in `/next`, by the composer, or by the lead
with `rux workspace`.

## Keys

| Key | Does |
| --- | --- |
| `tab` / `shift+tab` | Move focus between lists, buttons, tabs and chats (the focused panel's frame is in the accent colour) |
| `↑` `↓` / `j` `k`, `enter` | Move in a list; `enter` selects a thread (Chat and ThreadInfo follow it) or presses a button |
| `←` `→` / `h` `l` | Switch tabs, segmented controls and pickers |
| `[` / `]` | Switch the tab group the focus is in (on a compact terminal: the panels) |
| `1`-`9` | Switch workspaces |
| `esc` | Back out: leave a chat's composer, pop a stacked split view, close the design chat |
| `ctrl+e` | Open or close the design chat |
| `ctrl+z` / `ctrl+y` (or `u` / `U`) | Undo / redo the workspace (a version on the server; the browser follows) |
| `ctrl+r` | Refresh now |
| `q`, `ctrl+c` | Quit (`q` only when you aren't typing) |

## The design chat

`ctrl+e` opens a conversation with the composer: the same agent that designs `/next` (the
authority's `claude` or `codex`, given the catalog's own brief). Describe a change ("a review
workspace with my threads and the chat", "calmer, with a green accent"), and press `enter`. The
composer's answer is checked against the catalog. Unknown blocks and bad props are dropped,
and the repairs are listed under its answer. The change is then applied to the workspace on
screen (or to every workspace, or only the top bar, when you ask for that) and saved as a new
version. Follow-ups in the same conversation build on what came before. `/undo` and `/redo` move
through the versions, and `/new` starts a fresh conversation.

The composer is told it's designing for a terminal of your size, so it prefers blocks that work
there.

## For agents and other clients: the design conversation API

The design chat runs on the authority, not in the TUI, so any client can use it:

- `POST /api/next/design {prompt, conversation?, workspace?, client?: {kind: "terminal"|"web", cols?, rows?, device?}, agent?, model?}`
  answers `202 {conversation}` at once.
- `GET /api/next/design/{id}` returns `{id, title, status: "composing"|"idle", phase, turns: [{role, text, problems, version, scope, error}]}`.
  Poll it until `status` is `idle`.
- `GET /api/next/design` lists the conversations, newest first.

The lead can use it too, from its guest: `rux workspace design "PROMPT" [-w WORKSPACE]` waits for
the composer and prints its answer. `rux workspace set FILE --dry-run` checks a setup without
applying it.

The web app's composer (the command bar's Ask, AskUI, the setup screen) uses this API too, with
`client: {kind: "web", device}`: follow-ups stay in the same conversation, and **New conversation**
(in the result toast and the command bar) starts a fresh one.

## Designs for the terminal, theme presets and agent sessions

- A workspace's `adapt` takes a `terminal` design next to `phone`, `tablet`, `desktop` and `tv`:
  it's the design for `rux tui-next`, and the web app ignores it. The composer is told to keep it
  to text-friendly blocks (ThreadList, Chat, ThreadInfo, Metric, KeyValue, Chart, Text), to avoid
  the IDE blocks and ThemeStudio, and to keep panels at least 28 columns wide.
- `guide.json` (what `rux workspace --catalog` reads) carries the theme presets as `presets`
  (name → theme spec), so clients that can't load the web app offer the same presets.
- The `AgentSession` block is a whole agent session in one panel. Props: `agent` (`lead`,
  `project/NAME` for that project's manager, `thread/ID`, or `new`), and for `new` an optional
  `prompt` (prefilled first message), `model` and `project`; `widgets` (`true`, or a short list of
  blocks) tells the agent, with the first message, that it may answer with json-render widgets.
  On the web, `new` shows a composer whose first message starts the thread.
