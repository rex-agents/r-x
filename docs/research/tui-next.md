# tui-next: one workspace spec, a terminal renderer, an agentic editor

Status: plan, phase 1 in progress on branch `tui-next` (from `ui-next`).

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
| Document shape (theme, workspaces, layout, panels, adapt) | `web/src/shell/setup.ts` | Go types in `internal/rux/uispec`, checked by the server's existing `checkAgentWorkspaces` |
| Spec validation | JSON Schema from Zod | `uispec.Schema` (the validator that was `next_validate.go`, moved so the server and the TUI share it) |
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
when no text input is focused. `ctrl+e` toggles the agent panel; `ctrl+z` / `ctrl+y` undo and
redo the workspace when no text input is focused.

**Live data**: the TUI polls `GET /api/next/workspace?rev=N` (cheap: `unchanged` when nothing
moved) every 2 s and re-renders on a new revision, so a change made in `/next`, by
`rux workspace`, or by the agent shows up live. Threads and the pack refresh every few seconds;
the open Chat streams its thread's events over SSE, as today's TUI does.

## 4. The agentic editor in the terminal

`ctrl+e` opens the **agent panel**: a drawer on the right (wide) or a full-screen sheet
(compact) with the design conversation and a composer.

1. The person writes a request ("make a review workspace with my PRs and the chat").
2. The TUI builds the request exactly like `/next`: the system prompt is `guide.json`'s `guide`
   (the browser's `systemPrompt()` verbatim), and the prompt is the current setup, the workspace
   on screen and the scope rule (a Go port of `composePrompt`), plus a terminal note: "the
   person is in the terminal UI, W×H cells; phone/tablet/desktop variants apply by size".
3. It starts an async compose (`POST /api/next/compose {async: true}`, then polls
   `GET /api/next/compose/{id}`), showing "composing…" with a spinner in the conversation.
4. The answer is parsed and repaired in Go (a port of `parseSetup`: extract the JSON, drop
   unknown blocks and bad props, fix layouts), checked with the server's own validator, and on
   failure retried once with the problems, as the web does.
5. It's applied by scope (a port of the web's `applyComposed`: workspace / all / bar) and
   committed as a new version `by: "composer"`. The workspace re-renders at once, the summary
   and any repairs appear in the conversation.
6. Undo/redo/restore use `POST /api/next/workspace/move`; the panel lists the last versions.

**Coordination with PR #99** (`ui-next-hig-split`): #99 extends async compose with a
conversation id (the design-chat drawer) and adds `rux workspace get/set/patch/undo/--dry-run`
plus an agent skill. The agent panel is written against that API: when #99 lands, the panel
passes its conversation id and shows the server-side conversation instead of its local log,
and the same thread appears in the web's drawer. Until then it keeps the turns locally. Agents
editing TUI workspaces from outside (a thread, the lead) use #99's `rux workspace` subcommands;
tui-next adds nothing parallel, it just re-renders when the revision moves.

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

1. **Phase 1 (first PR, into `ui-next`)**: `uispec` (shared types and validator, moved from
   `next_validate.go`), `termui` renderer core with ~20 components and degradation, theme →
   terminal colors with 16/256/truecolor, size classes, layout tiling; rendering any `/next`
   workspace; the agent panel driving async compose with live updates and undo/redo; the
   Today default workspace (ThreadList + Chat + ThreadInfo). Behind `rux tui-next` (and
   `rux --next`). Golden tests at 80×24 and 160×48, validation tests.
2. **Phase 2**: the remaining live blocks (HostMonitor, Pulse, Usage, ActivityChart, HostCharts,
   WorkspaceHistory, NewThread, LeadChat), the other default workspaces (Projects, Monitor,
   Tree, Settings), today's TUI features that aren't blocks yet (Rex pane, decisions, agent links,
   the native hand-off) as blocks, and switching to #99's conversation API.
3. **Phase 3**: a `terminal` device in `adapt` (web + validator), terminal-specific agent hints in
   the catalog guide, theme presets in `guide.json`, `--paint` backgrounds.
4. **Phase 4**: FileExplorer / CodeEditor / Terminal in the terminal (a pty pane), drag-resizing
   splits with the mouse, saving the terminal's arrangement (sizes) per workspace.
5. **Parity**: when the default workspaces cover every fixed screen, bare `rux` opens tui-next and
   the old TUI stays behind `rux --classic` for a release before it's removed.
