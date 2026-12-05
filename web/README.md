# rux next

A ground-up web app for rux: a themeable design system on React Aria Components, every block
registered in a [json-render](https://github.com/vercel-labs/json-render) catalog, and
[dockview](https://dockview.dev) tiling (split, tabs, float, pop out, maximize, saved layouts).

The first run is the void (the homescreen) with nothing in it yet: describe the setup you want and
an agent CLI installed on the host (Claude Code or Codex, picked for you) writes a theme plus
workspaces of panels from the catalog, or start from one of the ready-made setups further down the
ideas. The app validates and repairs the result, so a bad answer never breaks the screen. Change
anything later with ⌘K; its "Start over" brings the void back.

Served by `rux serve` at `/next/` (`/` redirects there). The build (`make web`, or `npm run build`
here) lands in `internal/rux/web/next`, which Go embeds; it isn't committed, and a rux built
without it says so at `/next/`.

## Layout

- `src/ds/`: the design system: tokens and theme engine (`theme.ts`, with WCAG contrast
  enforcement), color math, fonts, components (React Aria), styles.
- `src/render/`: the json-render catalog (what the agent may use) and registry (how it renders).
- `src/blocks/`: live rux blocks: threads, chat, fleet, host, spend, theme studio.
- `src/shell/`: workspaces (dockview), onboarding, command bar, the compose prompt and validation.
- `src/app/`: API client, app state (localStorage), the shared agent run.

## Library conventions

The homescreen canvas is becoming a design library: catalog blocks plus one visual language, from
which workspaces are composed on the web and in the terminal
(`docs/design/agentic-os-homescreen/INVENTORY.md`). Each catalog group has its own files, so work on
different groups never touches the same file.

**Where a new block goes** (group `X` = Nav, Conversation, Data, System, …):

| Piece | File |
| --- | --- |
| The component (presentational; data hooks in a live block) | `src/ds/<thing>.tsx` + `.css`, or `src/blocks/<thing>.tsx` for a live block |
| Its catalog entry `{ group, props, description }` (`BlockDef`) | `src/render/catalogX.ts` (`X_BLOCKS`) |
| How it renders | `src/render/registryX.tsx` (`X_COMPONENTS`; typecheck fails if one is missing) |
| What its schema can't check | `internal/rux/next_validate_x.go`, registered from `init()` with `registerBlockCheck("x", func(s blockScope) []string {…})` (`s.Where`, `s.Root`, `s.Elements`, `s.Device`) |
| Its terminal twin | `internal/rux/termui/blocks_x.go`: `register("Name", block{render: …})` in `init()`, drawing with `termui/kit` where a kit twin exists |

`catalog.ts`, `registry.tsx` and `next_validate.go` only spread or run the groups: don't add blocks
to them. `guide.json` and `internal/rux/web/next` are build outputs and aren't committed: `make web`
(also run by make install, test and vet, CI and goreleaser) builds them.

**Tokens.** Style only from theme tokens (`src/ds/theme.ts`, `signalTokens.ts`,
`libraryTokens.ts`, which documents each one); never hard-code a color. Besides the base roles
(`--bg`, `--surface`, `--text`, `--muted`, `--accent`, `--border`, …) and the signals (`--agent`,
`--agent-ink`, `--agent-ring`, `--agent-line`, `--needs`, `--you`, …) there are: regions
(`--sidebar-*`, `--rail-*`, `--chrome-*`), selection (`--sel-bg/-text/-muted/-border`), focus
(`--focus-ring`, `--focus-border`, `--tv-focus-*`), code (`--syn-*`), `--link`/`--link-line`,
reading (`--font-reading`, `--measure`), radii (`--radius-pill`, `--radius-bubble(-tail)`,
`--radius-control`), `--scrim(-blur)`, `--material-popover(-blur)`, `--shadow-rest/-popover/-sheet`,
`--ring-lead`, `--tint-1…4`, `--needs-ink`, `--danger-ink`, `--eyebrow-*` and `--ambience-*`. A
part of a workspace in a region's tones is `<Region region="sidebar">` (or `data-region`): the
base roles inside it become the region's, so blocks in it need no changes. Every preset in
`src/ds/presets.ts` must pass `presets.test.ts` with no fixes.

**Atoms** (`src/ds/atoms.tsx`): `GlyphTile`, `CountBadge`, `Chip`, `KeyHints`, `Surface`,
`SectionHeader`, `Region`; `Button` (`src/ds/components.tsx`) has `variant` inverted|needs and
`shape` pill|round|control. Loops come from `src/ds/motion.css` (`.m-glow`, `.m-ping`, `.m-spin`,
`.m-spin-slow`, `.m-blink`, `.m-drift`, `.m-breathe`, `.m-toast-in`), which stop under reduced
motion. Project counts come from `useProjectRollup()` (`src/app/rollup.ts`; the terminal's is
`termui.ProjectRollups`). A decision is always `Decision`/`DecisionCard` (`src/ds/signals.tsx`)
with a `variant` and an optional `body`.

**Chrome.** A workspace's `chrome` is `"app"` (default: the app's top bar above it) or `"none"`:
it fills the screen and draws its own `WorkspaceHeader`, `Rail` (`source: "workspaces"` is how
people switch then) and `StatusBar`; a one-panel design is drawn without dockview's tab strip.
Only the lead stays global: ⌘K, the hot corner (the void, versions, undo), ⌃⌥←/→ and ⌘⇧H. The
composer sets `"none"` when a workspace places a `WorkspaceHeader` or a `Rail`.

**Examples.** `src/shell/starterHomescreen.ts` and `starterMessages.ts` compose INVENTORY §3's
examples from catalog blocks only; they are the reference compositions. After changing one, run
`npm run examples` (it writes `internal/rux/termui/testdata/homescreen.json`, whose terminal
designs are golden-tested in Go) and reshoot them with `scripts/shot.mjs --workspace NAME`.

**Ownership.** Each parallel stream owns the files listed for it in INVENTORY.md §4. Don't edit
another stream's files; import what they export, and ask for a change instead of making it.

## Develop

```sh
cd web && npm ci
npm run dev        # http://localhost:5173/next/, API proxied to a running rux serve on :7700
npm run build      # writes ../internal/rux/web/next (not committed; make install/test build it); or `make web`
npm test           # unit tests (src/**/*.test.ts, node:test via esbuild)
```

Previews without a real rux: `node scripts/mock-api.mjs` is a stand-in authority with fixture data
(`RUX_API=http://127.0.0.1:7790 npm run dev` proxies to it), and `node scripts/shot.mjs` takes
paired artboard-vs-app screenshots for design fidelity; see [scripts/README-preview.md](scripts/README-preview.md).

`npm run build` also writes `guide.json`: the agent's guide, the block names and every block's props
as JSON Schema, which `rux workspace` uses to check what the lead writes.

## SplitView

`SplitView` (src/ds/splitview.tsx) is an Apple-style split view: 2-3 `SplitPane` children (sidebar,
content, inspector), each with an optional header (title, actions and menus, a collapse toggle,
segmented tabs). Side panes resize by drag, double-click (reset) or arrow keys on the divider, and
collapse; below `stackBelow` px it becomes a navigation stack with the inspector as a sheet. Sizes
and collapsed panes save in the workspace (`splits`, per workspace, panel and SplitView id), so they
sync across devices and undo like any layout change.

Links: `?starter=command-center|focus|ops|homescreen` loads a starter and `?thread=<id>` selects a thread.
Dev only: `#dev-setup` loads `public/dev-setup.txt` (raw agent output) through the real parser, and
`#nolive` skips the live event stream (for headless screenshots).

## HIG layer

`src/ds/hig.tsx` (+ `hig.css`) adds components after Apple's Human Interface Guidelines, all in the
catalog (`src/render/catalogHig.ts`) with typed schemas the server checks: TabView,
NavigationStack, Toolbar, SearchField, Sheet, Alert, ConfirmationDialog, ContextMenu,
ListSection/ListRow, Collection, SegmentedControl, Toggle, Slider, Stepper, Picker, DatePicker,
TextField, Progress, Gauge, Label, MenuButton, DisclosureGroup and PageView. They adapt by size
class (`src/ds/sizeClass.tsx`): compact, regular, desktop and tv, from the device detector
(`src/app/device.ts`), and compact again when their container is phone-narrow. Theme tokens add
semantic color roles (`--label-*`, `--fill-*`, `--separator`, `--bg-grouped*`, `--bg-elevated`),
rem text styles (`--ts-*`, `.ts-*`), materials (`.material-*`) and a system appearance mode.
The audit is `docs/research/next-ui-hig-audit.md`; the Gallery workspace shows everything with a
size-class switcher. Links: `&appearance=light|dark|system`, `&device=phone|tablet|desktop|tv`.

## TV components

`src/ds/tv.tsx` (+ `tv.css`, pure logic in `tvModel.ts`) is a 10-foot, remote-driven set after the
tvOS HIG (`docs/research/tvos-hig.md`), catalog group `tv` (`src/render/catalogTv.ts`): TVScreen,
TVTabBar, TVSection, TVShelf, TVCard, TVStatTile, TVChart, TVList, TVButtonRow, TVAlert and TVHero.
They belong only in a workspace's `adapt.tv` design (the composer drops them elsewhere, and the
server refuses them, `internal/rux/next_validate_tv.go`).

- **Canvas.** A TVScreen lays out a 1920×1080-unit canvas (`--u` = 1/1920 of its width, from
  container query units) with overscan insets of 60 (top and bottom) and 80 (sides), the tvOS type
  scale and grid. It looks the same on any TV browser and as a scaled preview in the gallery.
- **Focus engine.** Arrow keys and remote D-pad keys move focus geometrically to the nearest
  focusable in that direction (`findNext`), preferring items in line. Enter/Select activates.
  Escape/Backspace/TV Back is Menu/Back: it cancels an alert, or returns focus to the selected tab.
  Shelves remember their last focused card. Initial focus is the first content item (or one marked
  `autofocus`), and focus that falls to the page comes back.
- **Focus effect.** Two looks, from the theme's `tvFocus` (or TVScreen `focusStyle`): **lift**
  (tvOS, cinema) cards rise 1.1× and 8 units with a deep shadow and tilt with a sheen that follows
  the pointer or the direction focus came from, buttons are pills; **ring** (Fire TV, ember) a
  solid ring and a 1.06× grow, no tilt or sheen, buttons are rounded with the primary in the accent.
  Under reduce motion they show a highlight instead.
- **Agents on a TV** (the homescreen canvas's TV and FireTV boards): TVCard styles `agent` (a
  thread: glyph tile, mono project, status shape, title, activity line, progress edge),
  `project-pill`, `project-tile` (tinted, `--tint-1…4`) and `create`; TVShelf `source: "projects"`
  (from `useProjectRollup()`) and `cardStyle`; captions beside section titles that follow focus;
  TVHero `variant: "focus"` (shows the focused agent card, with "Open thread" / "Decide now" /
  "Open project" and "Ask your agent") or a `banner` (orbit art, pager, `source: "brief"`);
  TVTabBar `variant: "bar"` (avatar, text tabs, settings); TVScreen `backdrop: "orbit"` (a halo in
  the focused item's tone); TVVoiceHint. The pure rules are in `tvModel.ts`.
- **The lead on a TV.** `LeadTVBar` ("● Your agent · 1 waiting · 1 failed", a way back to the void)
  is drawn by `shell/LeadCorner.tsx` on TVs and sits in the TV screen's header slot, so the remote
  reaches it; it opens the palette.
- **Full screen.** On a TV, a workspace whose TV design is one TVScreen panel fills the screen with
  no app chrome. The command-center starter's **TV** workspace is a sample fleet dashboard. Link:
  `?starter=command-center&workspace=TV&device=tv`.

## Workspace themes and the homescreen starter

The homescreen canvas (`docs/design/agentic-os-homescreen`, "Workspaces: one language, a token
theme each") gives every workspace the same agents and blocks and its own token theme. Its seven
themes are presets in `src/ds/presets.ts`, spread into `THEME_PRESETS`, so they're in ⌘K, the
theme studio, `applyThemePreset`, `guide.json` and the terminal UI's Settings (whose built-in copy is
`termui.Presets`):

| Preset | Artboard | Look |
| --- | --- | --- |
| `daylight` | Messages | white, grey sidebar, blue accent; Inter |
| `dusk` | Team | white, soft grey panels, indigo accent |
| `graphite` | Code | near-black, periwinkle accent, mint agent green; compact |
| `paper` | Wiki | white pages, Newsreader titles, a reading measure |
| `ink` | Notebook | dark writing room, Source Serif titles, sky-blue links |
| `cinema` | Living Room (tvOS) | deep blue-black, glass cards, lively motion |
| `ember` | Den (Fire TV style) | warm plum-black, peach accent, Plus Jakarta Sans |

Each is copied from its artboard's token table and passes the contrast floors as drawn
(`presets.test.ts`); three seeds were nudged a hair to get there (noted in the file). The warm
editorial theme that used to be `paper` is now `parchment`.

`?starter=homescreen` loads the canvas's workspaces from catalog blocks, each with its preset as
its own theme: Messages (a SplitView of threads, chat and details), Team (channels, the lead's
channel and the open thread), Code (explorer, editor over a terminal, threads and chat), Wiki and
Notebook (a FileExplorer beside a **Document**), and Living Room and Den, which are full-screen
TVScreens on a TV (`&device=tv`) and live panels elsewhere.

**Document** (`src/blocks/doc.tsx`, catalog `src/render/catalogDocs.ts`) is a markdown or text file
in a thread's workspace: `mode: "read"` renders it as a page with an On this page outline, `mode:
"write"` is a plain writing editor with a word count, Save (⌘S) and Preview. Without `path` it shows
the file opened in a FileExplorer. The server checks it in `internal/rux/next_validate_doc.go`; in
the terminal it draws the page and edits with the CodeEditor's editor (`termui/blocks_doc.go`).

## Signals

`src/ds/signals.tsx` (+ `signals.css`, pure rules in `signalsModel.ts`) draws agents, statuses and
decisions one way everywhere (the design canvas's Signals artboard,
`docs/design/agentic-os-homescreen/Signals.dc.html`):

- `AgentMark level` (`lead` filled mint dot, `manager` outlined tile with the project's monogram,
  `thread` its status shape, `subagent` hollow), optionally with `label`, `status` and `detail`.
- `StatusBadge status`: `provisioning`, `working`, `idle`, `waiting` (for you), `failed`, `done`.
  Never color alone: each has its own shape, and the word is always there (`compact` keeps it for
  screen readers). `threadStatus(t)` maps the API's `status`, `needs_input` and `decision` to one.
- `Decision decision onAnswer`: "Decision · source · age", the question, options numbered 1-9,
  0 declines; number keys answer while focus is inside it (`globalKeys` for anywhere). Options may
  open a PR; nothing ever merges from a decision. `ThreadDecision` (`src/blocks/signals.tsx`)
  answers a thread's decision through `POST /api/threads/{id}/decision`; Chat shows it above the
  composer.

They're catalog blocks too (`src/render/catalogSignals.ts`: AgentMark, StatusBadge, Decision; a
Decision is live, `thread: "selected" | "next" | ID`, or static with `question` and `options`), and
the server checks them (`internal/rux/next_validate_signals.go`). Theme tokens: `--agent`
(+ `-text`, `-soft`, `-glow`), the agents' hue, separate from `--accent`; `--needs` (+ `-soft`,
`-border`, the one colored border allowed, on waiting cards); `--material-leak`,
`--backdrop-orbit` and `--you`. `colors.agent`, `colors.needs` and `colors.you` seed them, with the
same contrast enforcement as the other roles (`src/ds/signalTokens.ts`).

## Routes and overlays

A workspace can be a tree of routes (the workspace document v2, `src/shell/routes.ts`; the
Surfaces and Routes artboards in `docs/design/agentic-os-homescreen`). Its `layout` and `panels`
stay the `/` route, so v1 workspaces are unchanged; `routes` adds more (`/t/:thread`,
`/t/:thread/files`, `/new`), each a `scene` spec or a `layout` of panels, with its own `backdrop`,
`theme` and `overlays`, inheriting the rest from its parent. A route with `present: "dialog" |
"sheet" | "drawer" | "popover"` opens over the route under it (`over`, default its parent) and
still has an address. `overlays` (workspace-wide or per route) are catalog-block specs of kind
dialog, sheet, popover, drawer, toast or menu, opened with `openOverlay`; `navigate` goes to a
route (`:params` fill from the current one, `..` goes back). Route params mirror state:
`/route/params/*`, and `:thread` is `/selection/thread` both ways (picking a thread goes to
`/t/<id>`).

- `src/shell/router.ts` keeps each workspace's route and the open overlays, and the address:
  `#/<workspace>/<path>`, e.g. `#/messages/t/97/files` (back and forward work).
- `RouteView.tsx` draws a route as layers: backdrop, surface (scene or dockview panels), then
  `Overlays.tsx`. Phones stack routes (a Back bar below `/`), and overlays adapt: a dialog is a
  centered card, sheets and popovers rise from the bottom, a drawer is a full-height sheet, a
  toast a top banner, a menu an action sheet.
- Decisions: one from the thread a route is about opens as the workspace's own dialog (the
  Decision card); others go to the lead's system layer (`presentDecision` / `setSystemLayer` in
  `router.ts`, wired to `openLead`).
- The server checks routes (`internal/rux/next_validate_routes.go`), including `navigate` and
  `openOverlay` targets. The **Messages** starter (`src/shell/starterMessages.ts`,
  `?starter=messages`) is the example.
