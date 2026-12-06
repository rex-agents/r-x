# The terminal UI (`rux`)

Bare `rux` starts the local authority if it isn't running and opens the terminal UI on it. It
doesn't have fixed screens. It draws the same **workspaces** as the web app (a theme, plus
workspaces of tiled panels built from catalog blocks) using terminal components. You change it by
asking: a workspace designed in the browser shows up in the terminal, and a change made in the
terminal shows up in the browser. It's only a client of the authority's HTTP API, like the web app
and `rux agent`. What it doesn't do is listed under [Not in the terminal UI](#not-in-the-terminal-ui).

`rux tui [ARGS]` is bare `rux` with options (and what the Rex action `rux_tui` runs); `rux tui-next`
is its old name. Set `RUX_AUTHORITY_URL` to open it on an authority other than the local one.
`--paint` fills the theme's own background instead of keeping the terminal's.

This replaced the classic authority TUI (the pack's node graph, the monitor and settings screens,
`rux --simple`, `rux --classic`, `RUX_TUI`), which is gone; its screens live on as the built-in
workspaces below.

## The void and the lead chat

Bare `rux` opens on **the void**, the terminal's
home, rather than on a workspace. It's the terminal counterpart of the web home:

- **Your agent**: the lead's presence line (awake, working, waiting on you, or asleep until your
  first message), and the authority and workspace version at the top right.
- **A composer** to message your agents: type and press `enter` to send it to the lead (your
  first message starts one). Sending opens the lead chat.
- **Suggestions** under it: `↑` `↓` pick one, `enter` (with nothing typed) or `1`-`9` runs it.
  Ones about a failing or waiting thread come first.
- **`@` picks a workspace**: type `@` and part of a name for an inline list of the workspaces
  that match (`↑` `↓` move, `enter` or `tab` picks, `esc` closes). The picked workspace is the
  message's subject ("Ask Code…"); `enter` with nothing typed opens it, and `backspace` drops it.
  A name no workspace has offers **New workspace**: `enter` makes a starter workspace with that
  name and opens the design chat on it.
- **What needs you** at the bottom: decisions waiting (`ctrl+k` opens the first) and what failed.
- On a big terminal your managers (◆ and their project's tag) and working threads orbit the
  composer on two rings of dots; at 80×24 the rings go and fewer suggestions show.

**The lead chat** is the conversation with the lead: in a frame titled lead, your composer
(titled you) under it with @mentions of your projects, and on a wide terminal (150 columns and
more) your threads, a health panel (working, waiting, load, threads by project) and the sources
down the right. At 80×24 it's the conversation under a `‹ esc` back line, then your threads'
latest lines and the composer. A question the lead asks shows in the conversation: `1`-`9`
answers it (with the composer empty), `0` declines. `pgup` / `pgdn` (or the wheel) scroll.

**Drilling into agents.** When the lead sends an `Agents` roster or `AgentLink` cards (ask it
what's running, or to talk to one of its threads), their agents are rows in the conversation:
`tab` / `shift+tab` (with the composer empty) pick one, `enter` opens its conversation right in
the lead chat, titled with the path (`lead › tui-next › impl-claude`). Your messages go to that
agent, its own rosters and links drill further, and `esc` steps back out, a level at a time, to
the lead's conversation (`tuinext/drill.go`).

`esc` (with nothing typed) or `ctrl+h` goes back to the void; `ctrl+h` also comes back to it from
any workspace. `alt+1`-`9` opens a workspace, `ctrl+e` opens the design chat on the workspace on
screen, `q` (with nothing typed) quits.

`rux ws NAME` and `rux tui --file PATH` open a workspace directly.

### The terminal kit

The void and the lead chat are built from `internal/rux/termui/kit`, the terminal twins of the
workspace components (`docs/design/agentic-os-homescreen/TUIKit.dc.html`): agent chat and
composer, wizard, dashboard (stat cards, bars, sparklines), command palette, select,
multi-select, table, diff viewer, log stream, progress, kanban, the agent states legend, process
monitor, permission prompt, text input, tabs, toast, help, agent tree, form, markdown, heatmap,
sources and the status line. Each is a value with a `Render` that returns lines of exactly the
width asked for, colored by the theme's roles; the hierarchy marks (◉ lead, ◆ manager, ● thread,
◦ sub-agent), status glyphs and decisions come from `termui`'s signals (`termui/signals.go`).

## The built-in workspaces

Until you design your own, the terminal UI shows the old classic TUI's screens as workspaces (they're
ordinary workspace documents, so `/next` draws them too, and you can change them by asking):

| Workspace | What's in it |
| --- | --- |
| **Today** | Your active threads beside the selected one's conversation and details |
| **Lead** | Your lead as an agent session (with inline widgets), beside the fleet |
| **Projects** | Projects; picking one filters the thread list beside it; the chat |
| **Tree** | The lead, projects, threads and sub-agents as an outline, beside the chat |
| **Monitor** | The host and its guests; tabs for live tiles, activity, host load and spend |
| **Settings** | Theme presets (`enter` applies one everywhere) and the workspace's versions (`enter` restores one) |

## Named workspaces, and apps from files

`rux ws` is the short form for named workspaces:

| Command | Does |
| --- | --- |
| `rux ws` | Lists the workspaces (`rux tui --list`) |
| `rux ws NAME` | Opens that workspace full-screen on its own, with no workspace switcher (`rux tui -w NAME`) |
| `rux ws new NAME` | Makes a starter workspace called NAME to design with `ctrl+e` |
| `rux ws new NAME DESCRIPTION` | Has the composer design it from the description; waits and prints its answer (`rux tui --new NAME ...`) |

If the authority that's running is older than this rux (it answers the design chat with a 405),
the terminal UI says so: restart it with `rux authority stop` and `rux authority start`.


- `rux ws NAME` opens one workspace on its own, as an app: no workspace tabs, and the
  design chat changes only that workspace. If no workspace has that name yet, describe it in the
  design chat (`ctrl+e`) and the composer makes it under that name. `rux ws` lists the
  names.
- `rux tui --file PATH` runs a workspace from a JSON file instead of the authority's: a whole
  document (`{workspaces: [...]}`), one workspace (`{name, layout, panels}`), one panel
  (`{title, spec}`) or one spec (`{root, elements}`). The file reloads when it changes, so you (or
  an agent) can build a terminal app by editing JSON. `rux workspace --catalog` lists the blocks.
  Live blocks still show the authority's threads; undo and the design chat are for the
  authority's workspaces only. Add `NAME` to pick one workspace of a file with several.

## Routes and overlays

A workspace can be a tree of routes, like the web's Messages starter (`/`, `/t/:thread`,
`/t/:thread/files`, `/t/:thread/info` as a dialog, `/new` as a sheet; see `web/README.md`).
`rux ws Messages /t/97/files` opens that route; the top bar shows the path. Picking a thread
goes to `/t/<id>`. Overlays take their terminal forms: a dialog is a centered box, a sheet a
full-screen box, a drawer a side column, a popover an inline list at the bottom, a menu a menu
box, and a toast a status-line message. Focus stays in the top box.

| Key | Does |
| --- | --- |
| `esc` | Close the top overlay, or a route shown as a dialog or sheet |
| `backspace` | Up a level (`/t/97/files` → `/t/97`), when you aren't typing |
| `ctrl+g` | Go to: the workspace's routes and the route's overlays |
| `1`-`9`, `0` | Answer the decision of the route's thread (shown as the workspace's own dialog; `esc` sets it aside) |

`rux tui --file internal/rux/termui/testdata/messages.json Messages /t/t1` runs the example
from a file.

## Inline widgets in conversations

In the terminal UI, an agent's reply can carry a spec, and the conversation draws it as a widget,
the way Claude Code shows a tool's output under the call. The spec can be a `rux ui` card, or a
fenced block in the reply:

    ```json-render
    {"root": "g", "elements": {"g": {"type": "Grid", "children": ["a", "b"]},
      "a": {"type": "Metric", "props": {"label": "Working", "value": 3}},
      "b": {"type": "Metric", "props": {"label": "Waiting", "value": 1}}}}
    ```

Specs made of `/next` catalog blocks are drawn with the terminal UI's components (live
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
  uppercase headings apply; fonts and type size don't. The terminal UI guesses whether the terminal is
  light from `COLORFGBG` and assumes dark without it.
- **Blocks**: layout (Stack, Row, Grid, Card, Tabs, SplitView), content (Heading, Text, Badge,
  Metric, Callout, KeyValue, Button, Chart in braille and block characters), controls (Toggle,
  TextField, Picker, Progress, ListRow, …), live rux blocks (ThreadList, Chat, ThreadInfo, Fleet,
  Projects, ThreadTree; AgentMap shows as the same outline tree), agent sessions (AgentSession,
  LeadChat, NewThread), the monitor's blocks (HostMonitor, Pulse, Usage, ActivityChart,
  ProjectActivity, HostCharts, SubscriptionUsage), WorkspaceHistory, ThemeStudio (the presets)
  and the IDE blocks (FileExplorer, CodeEditor, Terminal; see below). Access and BlockGallery show
  as a card that says where to open them.
- **A `terminal` design**: when a workspace's `adapt` has one, the terminal UI uses it at every size
  instead of the phone, tablet or desktop design.
- **Long panels scroll**: a panel whose content is taller than it ends with a "↓ more" line;
  `pgdn` / `pgup` (or the wheel) scroll it.

## Agent sessions

An `AgentSession` panel is a whole conversation with an agent, the way Claude Code is one: a
status line (the agent, its status, its model and spend, and the tool it's running), the
transcript with tool calls and inline widgets, and a composer. `agent` picks who: `lead`,
`project/NAME` (the project's manager), `thread/ID`, or `new`, which starts a thread (in
`project`, with `prompt` before your first message) when you press `enter`. With `widgets` set,
the first message you send in a run tells the agent this terminal draws json-render specs.

When the agent asks you something (`request_decision`), the question and its options show under
the conversation: press `1`-`9` to pick one (with the composer empty), `0` to decline. Agent
links in the transcript (`rux:thread/ID`) open that thread where the selection shows. `LeadChat`
and `NewThread` are sessions for `lead` and `new`. A workspace whose only focusable block is a session (Lead)
opens with nothing focused, so `1`-`9` still switch workspaces: press `tab` (or click it) to talk.

## Signals: agents, statuses and decisions

The same signals as `/next` (`internal/rux/termui/signals.go`), in single-width glyphs: `◉` the
lead, `◆` a manager (a project), a thread's status glyph, `◦` a sub-agent. Statuses are `·`
provisioning, `●` working, `○` idle, `?` waiting for you, `✕` failed, `✓` done; never color alone,
and badges add the word. The agents' hue and the waiting hue are the theme's `colors.agent` and
`colors.needs` (mint and amber by default), separate from the accent.

Every decision is drawn one way: `? Decision · source · age`, the question, options numbered
`1`-`9` and `0 Not now`, with "opening a PR is safe · nothing merges" under it. In a session press
the number with the composer empty. A `Decision` block (live: `thread` is an id, `selected` or
`next`, the oldest waiting; or static with `question` and `options`) takes focus with `tab`, and
while it has it `1`-`9` answer instead of switching workspaces.

## Files, the editor and a shell

The IDE blocks work on a thread's workspace (the selected thread, or the one in their `thread`
prop), through the same authority API as `/next`:

- **FileExplorer**: the files as a tree, folders first. `enter` (or `→` / `←`) opens and closes a
  folder, `r` reloads, and `enter` on a file opens it in the CodeEditor beside it.
- **CodeEditor**: the file (or its own `path`) with syntax highlighting and line numbers. Arrows
  and `pgup` / `pgdn` scroll, `←` / `→` pan. `i` edits (typing, `enter` keeps the indent,
  `backspace`, `delete`, arrows), `ctrl+s` saves, `esc` stops editing. `r` reloads, unless there
  are unsaved changes.
- **Terminal**: a real shell in the thread's guest (`target: "host"`: on the host), sized to
  the panel. Every key goes to the shell, `ctrl+c`, `tab` and `esc` included: **`ctrl+]`** leaves
  it. After the shell exits, `enter` starts a new one.

## The mouse

Click a row, a tab, a button or a workspace in the top bar to focus and press it; click a chat
to type in it. The wheel scrolls lists, chats and long panels. Drag the edge between two panels
to resize them: the new sizes are saved into the workspace (a new version, so `ctrl+z` puts
them back), and `/next` uses them too.

Changes made anywhere show up within two seconds: in `/next`, by the composer, or by the lead
with `rux workspace`.

## Keys

| Key | Does |
| --- | --- |
| `tab` / `shift+tab` | Move focus between lists, buttons, tabs and chats (the focused panel's frame is in the accent colour) |
| `↑` `↓` / `j` `k`, `enter` | Move in a list; `enter` selects a thread (Chat and ThreadInfo follow it) or presses a button |
| `←` `→` / `h` `l` | Switch tabs, segmented controls and pickers |
| `[` / `]` | Switch the tab group the focus is in (on a compact terminal: the panels) |
| `pgdn` / `pgup` | Scroll a long panel (in a list: move by ten) |
| `1`-`9`, `0` | In an agent session with a question waiting: answer it, or decline |
| `1`-`9` (`alt+1`-`9` while typing) | Switch workspaces |
| `esc` | Back out: let go of a chat or session (keys are commands again; `tab` or a click comes back), pop a stacked split view, close the design chat |
| `ctrl+e` | Open or close the design chat |
| `ctrl+h` | Back to the void (from a workspace, or the lead chat) |
| `ctrl+z` / `ctrl+y` (or `u` / `U`) | Undo / redo the workspace (a version on the server; the browser follows) |
| `ctrl+r` | Refresh now |
| `ctrl+x` | While agents are using your screen: take it back |
| `q`, `ctrl+c` | Quit (`q` only when you aren't typing; in a Terminal, `ctrl+]` first) |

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

## Workspaces being built, and loading skeletons

When you ask an agent for a new workspace, the web app goes to it straight away and shows a loading
skeleton of a whole workspace (a header, a sidebar of rows, content and a status bar) with who's
building it and for how long. When the workspace arrives, the skeleton gives way to it. **Back**
returns to the workspace you were on. A build that ends without a workspace returns you there too.

- **The lead** runs `rux workspace building "NAME"` before it builds (its prompt says to). The
  authority lists the build in every `GET /api/next/workspace` answer as `building: [{name, by,
  who, since}]`, including the unchanged ones. A commit that has a workspace by that name ends it,
  and so does `rux workspace building "NAME" --done`, or 15 minutes passing. The list is in memory
  only.
- **The composer**, asked for a workspace by a name that doesn't exist yet (`rux ws new NAME`,
  `rux workspace design … -w NAME`), lists the build itself until it answers.
- **The web app's composer** (the command bar's Ask, the Rail's + tile) treats a request for a new
  workspace ("make me a new workspace", "add a workspace called Review") as a build. That screen
  goes to it, and it posts `POST /api/next/workspace/building {name, done?}` so other screens list
  it too. The new workspace opens when the composer answers, whatever name it got.
- **Which screens go to a build:** the screen you're using (it has focus, or you messaged the lead
  from it in the last ten minutes). A TV never jumps. Every screen shows builds as working tiles
  in a Rail of workspaces, which open the skeleton (`web/src/shell/building.ts`).

Every navigation block also shows a loading skeleton until its data first arrives: the Rail's
tiles, a SidebarSection's rows, the PinnedStrip's avatars, the WorkspaceHeader's project switcher,
branch and presence, the StatusBar's live items, the AgentPath, an OptionList's rows, and the
ThreadList, TreeList and FileExplorer (`web/src/ds/skeleton.tsx`). The skeletons are drawn from
the region's own text colour, so they suit a dark sidebar as well as a light page, and they hold
still when motion is reduced. With the mock authority, `node scripts/shot.mjs --slow 60000 …`
holds the threads back so you can see them, and `POST /api/__mock/building?name=NAME` stands in
for the lead.

## Designs for the terminal, theme presets and agent sessions

- A workspace's `adapt` takes a `terminal` design next to `phone`, `tablet`, `desktop` and `tv`:
  it's the design for the terminal UI (`rux`), and the web app ignores it. The composer is told to keep it
  to text-friendly blocks (ThreadList, Chat, ThreadInfo, Metric, KeyValue, Chart, Text), to avoid
  the IDE blocks and ThemeStudio, and to keep panels at least 28 columns wide.
- `guide.json` (what `rux workspace --catalog` reads) carries the theme presets as `presets`
  (name → theme spec), so clients that can't load the web app offer the same presets.
- The `AgentSession` block is a whole agent session in one panel. Props: `agent` (`lead`,
  `project/NAME` for that project's manager, `thread/ID`, or `new`), and for `new` an optional
  `prompt` (prefilled first message), `model` and `project`; `widgets` (`true`, or a short list of
  blocks) tells the agent, with the first message, that it may answer with json-render widgets.
  On the web, `new` shows a composer whose first message starts the thread.

## Agents using your screen

The lead, and the helpers it hands work to, can use the terminal UI for you: they see what's on
screen and click, type, press keys, scroll, pick options and open workspaces, one step at a time,
through the same path as your own keys (the authority's broker is described with the
`screen_look` and `screen_act` tools). While the terminal UI runs, it is an open screen of the
"terminal" kind: it follows `GET /api/next/drive/stream`, posts what it shows to
`/api/next/drive/state` (on connect, when the workspace or route changes, and every 30 seconds)
and answers each command with the screen after it (`/api/next/drive/result`).

What an agent reads: each focusable block (a Button is a button, a TextField a textbox with its
value, a Toggle a switch, a Picker or SegmentedControl a combobox with its options, Tabs a tablist,
a chat a textbox), each row of a list block (ThreadList, Table, List, TreeList…) as a row, option
or treeitem named by its text, each tab of a tab group, in reading order, plus the screen's text.
How it acts: a click does what a mouse click does there (a row picks it, a tab shows it, a button
presses, a field or chat takes focus); a double click is the doubleClick gesture; a right click the
contextMenu gesture (m); hover moves focus; typing sends each character as a key and enter to
submit; key names are the web's ("ArrowDown", "shift+Tab", "mod+k", mod being ctrl); select moves
to the option, or picks a list's row by name; navigate opens a workspace by name and a route of it.

Each agent shows as a cursor: its name tag (`▶ impl-claude`, with ✎ while it types) by the element
it works on, in the lead's mint or a colour from the agent's id, for 3 seconds after each action.
The status line says `● 2 agents driving · ctrl+x stops`; ctrl+x takes the screen back (agents
can't use it for a minute).

## One API, two clients

The terminal UI keeps no state of its own and reads nothing from `~/.rux`: it is only a client of
the authority's HTTP API, the same one the web app uses (the wire types are in
`internal/rux/authapi`).

Agents write much of what the API returns (titles, messages, results, decisions), so the terminal
UI cleans every string in the authority's answers and events before it draws them: terminal
control sequences (CSI, OSC, DCS, APC, PM and SOS, with their terminators), C0 controls other than
newline and tab, DEL and C1 controls are dropped, and the text around them shows as it is (emoji
and wide characters included). Its own colors and markdown styling are added afterwards.
`rux agent`, `rux thread` and the other commands that print the authority's text clean it the
same way.

## Not in the terminal UI

The classic TUI had a few screens the workspaces don't have yet. Where there's another way, it's
listed:

- Making a project: `rux thread start` in a checkout makes its project, or ask the lead.
- Thread actions (archive, delete, rename, a guest's shell): `rux thread archive`, or a
  workspace's Terminal block for a shell.
- Picking where a new thread runs (placement, size, vault): `rux thread start --runtime` picks the
  guest type.
- The daily recaps.
- The pack's other authorities and nodes: `rux authority tree`, `rux quorum status`.
