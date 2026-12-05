# tui-next: one workspace spec, a terminal renderer, an agentic editor

Status: phase 1 done on branch `tui-next` (from `ui-next`); see §6 for what follows.

Today's TUI (`internal/rux/authtui`, Bubble Tea + lipgloss + bubblezone, ~14k lines) is
hand-built: the days list, columns, the chat, the Rex pane, the monitor and settings are each
fixed Go code. The `/next` web UI is the opposite: a **workspace document** (theme, workspaces,
a layout tree of panels, each panel a json-render spec of catalog blocks) stored server-side
with an append-only history, composed by an agent, and validated against a catalog.

tui-next makes the terminal a second renderer of the same document. A workspace designed in
`/next` shows up in the terminal, an agent can redesign the terminal workspace from inside the
TUI, and today's fixed screens come back as default workspaces built from terminal components.

## 1. Sharing the JSON-render layer and the catalog

**Decision: the web catalog stays the single source of truth; Go reads the schemas generated
from it (`guide.json`). Go does not get its own copy of the schemas.**

What's shared:

| Piece | Source of truth | How Go gets it |
| --- | --- | --- |
| Block names, props (JSON Schema), icon names | `web/src/render/catalog.ts` (Zod) | `guide.json`, emitted by `web/scripts/emit-guide.mjs`, embedded in the binary (`internal/rux/web/next/guide.json`) |
| The compose system prompt | `web/src/shell/compose.ts` `systemPrompt()` | `guide.json` `guide` (the exact text the browser sends) |
| Document shape (theme, workspaces, layout, panels, adapt) | `web/src/shell/setup.ts` | Go types in `internal/rux/wsspec`, checked by the server's existing `checkAgentWorkspaces` |
| Spec validation | JSON Schema from Zod | `wsspec.Schema` (the validator that was in `next_validate.go`, moved so the server and the TUI share it). The older `internal/rux/uispec` is the separate `rux ui` chat-card spec; tui-next reuses its expression evaluator ($state, $cond, …) |
| Terminal rendering | new | `internal/rux/termui`, keyed by the same block names |

Why not one Go source of truth that generates the Zod catalog:

- json-render on the web needs Zod schemas at runtime, with descriptions that also drive the
  system prompt. Generating them from Go adds a codegen step to the web build and moves the
  design system's authors out of the language they work in.
- The server already trusts `guide.json` to validate what agents write (`rux workspace`), so the
  terminal validating against the same file means the three checkers (browser, server, TUI)
  cannot drift. A block added in `catalog.ts` is known to the server and the TUI after the next
  `make web`.
- `guide.json` is versioned with the binary, so the TUI and the authority it ships with agree.

What Go adds on top of the catalog is only the **terminal registry**: block name → terminal
component, plus per-block degradation rules. A test (`TestEveryCatalogBlockHasATerminalForm`)
fails when `catalog.ts` gains a block that the terminal neither renders nor explicitly degrades,
so the two renderers can't silently diverge.

Small gaps: the theme presets (`THEME_PRESETS` in `ds/theme.ts`) aren't in `guide.json` yet, so
phase 1 carries a Go copy for `applyThemePreset`. Follow-up: emit them into `guide.json` (a web
build change) and delete the copy.

## 2. Terminal components mapped to catalog blocks

Every block renders into a box of `w` columns and, for blocks that fill their panel, `h` rows.
Content blocks report their natural height; fill blocks take what's left (§3).

| Catalog block | Terminal component | Notes / degradation |
| --- | --- | --- |
| Stack | vertical stack | `gap` → blank rows (÷4, min 0), `padding` → columns/rows (÷2); `scroll` → viewport with a scrollbar when content overflows |
| Row | horizontal row | children side by side with `gap` columns; wraps to a stack when they don't fit (`wrap` or compact) |
| Grid | auto-fit grid | `minWidth` px ÷ 8 → cells; columns = w ÷ min |
| Card | rounded box | `variant` → border style (outline/raised: rounded, flat: none, accent: accent border); `title` in the top border |
| Tabs | tab strip + one child | `[`/`]` or ←/→ when focused; the active tab is state, kept per element |
| Divider | `─` rule | |
| SplitView / SplitPane | side-by-side panes with headers | widths px ÷ 8 → columns, clamped; compact terminals stack: sidebar list, enter pushes content, esc pops (the web's navigation stack); inspector hides below 120 cols; pane `tabs` as a segmented strip; pane `actions` as `[label]` buttons, menus as a popup list |
| Heading | bold text, level 1-2 accent + underline rule | |
| Text | wrapped text | `tone` → color; `**bold**`, `` `code` `` and links rendered inline |
| Eyebrow | small caps muted | uppercase, muted |
| Badge | `● text` / `[text]` | tone color; `dot` adds the dot |
| Metric | big value + label (+ delta) | value bold in tone color |
| Callout | left-barred box | tone color bar `▌`, title bold |
| KeyValue | aligned two-column list | labels muted, right-padded |
| Button | `[ label ]` | focusable, enter/space or click fires `on.press`; primary = accent fill, danger = red |
| Chart | braille line/area, block bars, ranked bars, heat strip | `▁▂▃▄▅▆▇█` for bar/heat, braille (2×4 dots per cell) for line/area, up to 8 series in tone colors with a legend |
| ThreadList | live thread list | `filter`, `project`, `compact`; ↑/↓/j/k, enter selects → `/selection/thread` |
| Chat | live conversation + composer | reuses `chatview` (the TUI's own transcript and composer), follows `/selection/thread` |
| ThreadInfo | key/value of the selected thread | |
| Fleet | counts row + live list | |
| Projects | project list with thread counts | |
| HostMonitor | host load gauges + guest table | gauges as `█░` bars |
| Pulse | metric tiles with sparklines | braille sparklines |
| Usage, SubscriptionUsage | metrics / ring → gauge bars | rings become horizontal gauges |
| ActivityChart, ProjectActivity, HostCharts | Chart with live data | |
| ThreadTree, AgentMap | indented tree (`├─ └─`) | AgentMap's pannable canvas degrades to the same outline tree, working agents marked |
| LeadChat | Chat on the lead | |
| WorkspaceHistory | timeline list with undo/redo/restore | |
| NewThread | a small form (project, prompt) | |
| AskUI | a one-line prompt that opens the agent panel | |
| FileExplorer, CodeEditor, Terminal, Access | **degraded** card | "Open in /next or `rux agent`": a terminal inside a terminal pane is phase 4 |
| ThemeStudio, BlockGallery | **degraded** card | ThemeStudio → the theme's tokens as swatches; gallery → list of blocks |
| unknown block | muted `‹Type›` placeholder | never a crash; the validator reports it to agents |

Phase 1 implements the layout and content blocks, Chart, ThreadList, Chat, ThreadInfo, Fleet and
Projects, the tree degradation, and the degraded card for the rest.

### Themes and tokens

The document's theme (app theme, merged with the workspace theme and the device variant's, in
the web's `mergeTheme` order) maps to terminal **roles**: `text`, `muted`, `accent`,
`accentText`, `surface`, `border`, `success`, `warning`, `danger`, `info`.

- Colors are `lipgloss.CompleteColor`: truecolor = the theme's hex; 256 = nearest xterm-256;
  16 = a *semantic* ANSI color (accent → the nearest of blue/magenta/cyan/green by hue, danger →
  red, ...) rather than whatever ANSI color is nearest in RGB, which is usually grey.
- The terminal keeps its own background unless the theme's mode matches the terminal's: a light
  theme on a dark terminal keeps its hues (accent, tones) but lifts them to 3:1 contrast against
  the terminal's background, and leaves body text in the terminal's default foreground. Painting
  a full background under a dark terminal is a later opt-in (`--paint`).
- `density` (compact/cozy/comfortable) scales gaps and padding; `shape.radius` 0 → square
  borders, >0 → rounded; `shape.borderWidth` 0 → no panel borders, ≥2 → thick borders.
  `type.headingCase: uppercase` uppercases headings. Fonts and type size don't apply.

### Size classes

The terminal maps its size onto the document's existing devices, so `adapt` designs made for
the web apply here too:

| Terminal | Device variant used | Behaviour |
| --- | --- | --- |
| < 100 columns or < 24 rows | `phone` | compact: the layout's panels become tabs (like the phone tab bar), SplitViews stack, Rows wrap |
| 100-159 columns | `tablet` | two columns at most; splits nested deeper become tabs |
| ≥ 160 columns | `desktop` | the full layout tree |

A dedicated `terminal` device in `adapt` would let agents design for the terminal specifically,
but the web's Zod schema would strip an unknown device the next time the browser commits, so it
needs a (small) web change first: phase 3.

## 3. Rendering, events, state and binding

**Core (`internal/rux/termui`)**

```go
type Element struct { Type string; Props map[string]any; Children []string; Visible any; On map[string]Binding }
type Spec    struct { Root string; Elements map[string]Element }
type Component interface {
    Render(c *Ctx, el *Node, w, h int) Block      // lines, width, natural height
}
```

- `Render` walks the spec from the root. Each element gets its props with expressions resolved
  (`{"$state": "/p"}`, `{"$bindState": "/p"}`, `{"$cond": …}` → value) and its schema-validated
  props; invalid props are dropped, as the web's `repairSpec` does, and the problems are kept for
  the status line and for agents.
- Heights: content blocks are natural height; blocks marked *fill* (ThreadList, Chat, SplitView,
  Chart without a height, trees) share the remaining rows of their parent equally. A Stack whose
  content still overflows gets a viewport (`scroll`, or always at the panel root).
- Hit regions: every focusable element registers a zone (bubblezone, as the current TUI does)
  for mouse clicks, keyed `panel/element`.

**Layout**: the workspace's layout tree (`"panel" | {tabs} | {split, sizes, children}`) tiles
the screen: `sizes` are percentages of the columns or rows. Each panel is a titled frame (title
and icon glyph) around its spec. In compact size, the top level becomes a tab bar.

**State**: one state tree per workspace, JSON-pointer paths, the same paths as the web
(`/selection/thread`, `/ui/...`). Writes come from `$bindState` inputs, from the built-in
`setState`/`pushState`/`removeState` actions, and from live blocks (ThreadList writes
`/selection/thread`). Every write re-renders; Chat follows the selection.

**Actions** (`on.press` etc.): the catalog's `ACTION_NAMES`: `selectThread`, `openBlock` (adds a
panel to the workspace and commits it), `applyThemePreset` (commits a theme), `askAgent` (opens
the agent panel with the prompt and sends it), and the three state actions.

**Focus and keys** (the current TUI's conventions): `tab`/`shift+tab` moves between focusable
elements across panels in layout order (the focused panel's frame is accent); arrows and
`hjkl` inside lists, trees and tabs; `enter` activates; `esc` backs out (pops a stacked
SplitView, closes the agent panel, leaves the composer); `1`-`9` jump to workspaces; `q` quits
when no text input is focused. `ctrl+e` toggles the design chat, `ctrl+r` refreshes; `ctrl+z` / `ctrl+y` undo and
redo the workspace when no text input is focused.

**Live data**: the TUI polls `GET /api/next/workspace?rev=N` (cheap: `unchanged` when nothing
moved) every 2 s and re-renders on a new revision, so a change made in `/next`, by
`rux workspace`, or by the agent shows up live. Threads and the pack refresh every few seconds;
the open Chat streams its thread's events over SSE, as today's TUI does.

## 4. The agentic editor in the terminal

`ctrl+e` opens the **design chat**: a drawer on the right (wide) or a full-screen sheet
(compact) with the conversation and a composer box.

The composer runs **on the authority**, behind a client-neutral **design conversation API**
(`internal/rux/next_design.go`). The TUI is a thin client of it, and the web app (and agents)
can use the same API later. Before this, compose was a browser-side loop: the browser wrote
the prompt, called `POST /api/next/compose`, repaired the answer and committed it. The server
now does every step, so every client gets the same checks and the same history.

```
POST /api/next/design {prompt, conversation?, workspace?, client?: {kind, cols, rows, device}, agent?, model?}
  → 202 {conversation}
GET  /api/next/design/{id}  → {id, title, status: composing|idle, phase, turns: [{role, text, problems, version, scope, error}]}
GET  /api/next/design       → the conversations, newest first
```

1. The person writes a request ("make a review workspace with my threads and the chat").
2. The server appends it to the conversation and starts the compose agent in the background
   (the existing `runComposeAgent`: `claude -p` or `codex exec` with no tools). The system prompt
   is `guide.json`'s `guide` (the browser's `systemPrompt()` verbatim). The request is the current
   setup, the workspace on screen and the scope rule (`wsspec.ComposePrompt`, a Go port of
   `composePrompt`), plus a note about where the person is ("the terminal UI, 80×24, the phone
   design applies; FileExplorer … show only as a card") and the conversation's last 6 turns.
3. The answer is parsed and repaired (`wsspec.ParseSetup`, a port of `parseSetup`: extract the
   JSON, drop unknown blocks and props the schemas reject, fix layouts). If it's unusable, the
   server retries once with the problems, as the web does.
4. It's applied by scope (`wsspec.ApplyComposed`, a port of the web's `applyComposed`:
   workspace / all / bar) onto the version in use at that moment, and committed as a new version
   `by: "composer"` (`who` is "terminal design chat"). The agent's turn records the summary, the
   repairs and the version.
5. The TUI polls the conversation and the workspace revision. The new version renders at once,
   and the summary and repairs appear in the chat. `ctrl+z` / `ctrl+y` (or `/undo`, `/redo`) use
   `POST /api/next/workspace/move`.

Conversations persist under the authority's data directory (`next/design/ID.json`, newest 50,
100 turns each). One request runs at a time per conversation (409 while composing).

**`rux workspace` additions** (for agents editing workspaces outside the UI):
`rux workspace design PROMPT [-w WORKSPACE] [--no-wait]` asks the composer through the same
conversation API and prints its answer. `rux workspace set FILE --dry-run` runs the server's
checks without applying them. Like `set`, only the lead may use them.

**History**: an earlier draft of this plan built on a design-chat drawer and conversation API from
PR #99. That work was withdrawn, so tui-next builds the conversation API itself, server-side
and client-neutral. The web's drawer can adopt it without changing the server.

## 5. Default workspaces (today's TUI, rebuilt)

Built-in documents in Go (`termui/defaults.go`) that the TUI uses when the authority has no
workspace yet, and that `rux tui-next --starter NAME` can commit:

| Workspace | Panels (blocks) | Replaces |
| --- | --- | --- |
| **Today** | SplitView: sidebar ThreadList (active, compact), content Chat, inspector ThreadInfo | the days list + thread chat (phase 1) |
| Projects | Projects + ThreadList (project filter) + Chat | the columns view |
| Monitor | Pulse, HostMonitor, HostCharts, Usage | the pack/monitor view |
| Tree | ThreadTree + Chat | the tree view |
| Settings | theme tokens, WorkspaceHistory, AskUI | settings |

The Today workspace is shaped so it also renders in `/next` (it's a valid catalog document), so
"design in the terminal, see it on the phone" works in both directions.

## 6. Phases

1. **Phase 1 (first PR, into `ui-next`)**: `wsspec` (shared types and validator, moved from
   `next_validate.go`), `termui` renderer core with ~20 components and degradation, theme →
   terminal colors with 16/256/truecolor, size classes, layout tiling; rendering any `/next`
   workspace; the server-side design conversation API, `rux workspace design` and
   `set --dry-run`; the design chat driving it with live updates and undo/redo; the Today and
   Tree default workspaces (ThreadList + Chat + ThreadInfo, ThreadTree + Chat). Behind `rux tui-next` (and
   `rux --next`). Golden tests at 80×24 and 160×48, validation tests.
2. **Phase 2**: the `AgentSession` block for Claude-Code-like agent TUIs (§7), the remaining live blocks (HostMonitor, Pulse, Usage, ActivityChart, HostCharts,
   WorkspaceHistory, NewThread, LeadChat), the other default workspaces (Projects, Monitor,
   Tree, Settings), today's TUI features that aren't blocks yet (Rex pane, decisions, agent links,
   the native hand-off) as blocks, and the web drawer adopting the design conversation API.
3. **Phase 3**: a `terminal` device in `adapt` (web + validator), terminal-specific agent hints in
   the catalog guide, theme presets in `guide.json`, `--paint` backgrounds. Mouse: clicking
   rows, tabs and buttons (zones are in place for the chat already); scrolling long Stacks.
4. **Phase 4**: FileExplorer / CodeEditor / Terminal in the terminal (a pty pane), drag-resizing
   splits with the mouse, saving the terminal's arrangement (sizes) per workspace.
5. **Parity**: when the default workspaces cover every fixed screen, bare `rux` opens tui-next and
   the old TUI stays behind `rux --classic` for a release before it's removed.

Status (2026-12-05, branch `tui-next`):

- Phases 1–3 are done. In phase 2, decisions and agent links became part of `AgentSession`, not
  separate blocks. The Rex pane and the native hand-off are not done: they drive the terminal
  around the TUI, not a panel, and stay in the classic TUI.
- In phase 4, drag-resizing and saving the sizes are done. They're written into the workspace's
  layout (or its device variant), not the browser-only `splits`. The IDE panes are done too: FileExplorer, an editable CodeEditor (chroma) and a Terminal over
  `/api/next/term` drawn with `hinshun/vt10x`. `charmbracelet/x/vt` is deprecated and its
  `x/ansi` conflicts with lipgloss's.
- Parity has the switch but not the default. `RUX_TUI=next` makes bare `rux` open tui-next, and
  `rux --classic` always opens the classic TUI. Bare `rux` stays classic until the gaps listed in
  docs/rux/tui-next.md ("Not yet") are closed: project creation, thread actions, placement for new
  threads, daily recaps, persona settings, sub-agent conversations, pack nodes.

## 7. Agentic TUIs and named workspaces

Two goals were added after the first plan: building full agentic TUIs like Claude Code from
these components, with inline widgets for json-render answers; and named workspaces that open
from the CLI on their own, not only as tabs of one TUI.

**Named workspaces (phase 1, done).**
- `rux tui-next NAME` opens one workspace as an app of its own. There are no workspace tabs, and
  the design chat is scoped to that workspace. A name that doesn't exist yet is created by the
  composer: the server tells it to, and `wsspec.ApplyComposed` adds it under that name instead of
  changing another workspace.
- `rux tui-next --file PATH` runs a document, workspace, panel or bare spec from a file and
  reloads it when the file changes, so an agent can build a terminal app by writing JSON (and
  check it with `rux workspace set --dry-run`).
- `--list` lists the names.

Later:
- project-scoped workspaces (`rux tui-next NAME` inside a project directory prefers that
  project's);
- `rux tui-next new NAME "PROMPT"` to compose one from the shell;
- `rux workspace` subcommands that address one workspace by name.

**Inline widgets (phase 1, done).** The conversation renderer (`transcript`) has one hook,
`transcript.InlineSpec`, that tui-next sets to `termui.Ctx.Inline`. A spec made of `/next`
catalog blocks then draws inline at the conversation's width and its natural height (blocks that
fill a panel get 12 rows). This works for a `rux ui` card and for a fenced ```` ```json-render ````
block in an agent's reply. Specs that `rux ui` can draw on its own stay with it
(`termui.TakesInline`). The classic TUI doesn't set the hook, so it's unchanged.

**Agentic TUIs (phase 2).** A Claude-Code-like app is a workspace whose main panel is an
**`AgentSession`** block. It is a new catalog block (web and terminal), a superset of Chat:
- `agent`: `lead` | `project/NAME` | `thread/ID` | `new` (with `prompt`, `model`, `project`), so a
  workspace can start its own agent;
- the transcript with tool calls, thinking and inline widgets;
- a composer with slash commands (`/model`, `/stop`, `/attach`, the host's commands);
- a status line (model, spend, context, working state) and a todo/plan strip;
- `request_decision` and permission prompts drawn as inline widgets with buttons, answered with
  the keyboard;
- `widgets`: the catalog blocks the agent may answer with. They're written into the agent's
  brief, so its replies can carry json-render widgets that draw inline, and `on.press` actions
  in a widget send their result back to the agent as a message.

With it, `rux tui-next --file my-agent.json` (or a named workspace) is a custom agent TUI: a
session in the middle, with whatever side panels the person wants (files, the thread list, a
fleet chart). The composer can design one by request ("a Claude Code style session for the
r-x project with a todo panel"). Most of the building blocks exist already: chatview's
transcript and composer (Chat), the inline hook, and the thread APIs. The new parts are
starting an agent from a block, decisions as widgets, and the `widgets` brief.
