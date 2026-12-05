# rux "next": design system brief

**For:** a designer (and Claude Design) picking up the next version of rux's interface.
**Status:** this describes branch `ui-next-all` (PR #103 into `ui-next`). None of it is released yet. The released app is still the classic web UI and the classic TUI.
**Images:** `docs/design/next-system-brief/`. Every screenshot was taken fresh from this branch's build (5 December 2026), against a demo authority seeded with 11 threads across 4 projects.

---

## 1. What rux is, and who uses it

rux runs **AI coding agents in sandboxed guests**. A guest is a container or VM on the person's own machines or in the cloud. Each agent works in its own guest on a git branch, and rux keeps track of all of them.

The people using it are developers who run several agents at once. They spend more time steering and reviewing agents than typing code.

| Thing | What it is |
| --- | --- |
| **Authority** | The rux server a person owns (it has a name, such as "jarvis", and a mascot). Everything below belongs to it. |
| **Thread** | One agent conversation, running in a guest. It has a status (provisioning, working, idle, waiting for you, failed, done), a model, a project, a branch and a spend. |
| **Lead** | The person's own top-level agent ("today's lead"). It answers "what needs me?" and can start other agents. It can also edit the interface on request. |
| **Project** | A repo. Each project can have a **manager**, an agent that looks after that project's threads. |
| **Task / sub-agents** | A thread can start sub-agents, for example "impl-claude", "impl-codex" and a "critic" racing on one fix. Their roles are only labels. A task is the parent and its agents. |
| **Decision** | An agent asks the person something with fixed options ("Open a PR for feat/rate-limit?"), and the person answers inline. |
| **Pack** | The person's other authorities and nodes (other machines). |

**A typical day.**
- **Phone, morning.** Open the PWA and look at Today/Brief: what's waiting, what failed. Answer a decision with one tap.
- **Desktop.** A dense workspace: thread list, the conversation, the inspector, the agent tree, a dashboard. Maybe an IDE workspace to read a branch.
- **Terminal.** The same workspaces in `rux tui-next`, or one workspace on its own with `rux ws NAME`, sitting in a tmux pane beside the editor.
- **TV / wall display.** A glanceable dashboard driven by a remote: who's working, who's waiting, spend and load.

## 2. The core idea

**The interface is a document, and agents can design it.**

- Everything on screen is a **workspace document**: a theme plus a list of named workspaces. Each workspace has a layout of panels, and each panel holds a small component tree (a "spec").
- **There is one spec format and two renderers.**
  - The web app (`/next`, React) draws the document.
  - The terminal (`rux tui-next`, Go) draws the *same* document with terminal components.
  - Both check specs against the same catalog (`web/src/render/catalog*.ts`, emitted as `guide.json`), so they can't drift apart.
- **People and agents both edit it.**
  - People can drag, split, float and pop out panels, use the Theme studio, or type into the command bar ("Ask the agent or search…").
  - On the web, the command bar hands the request to the **composer** agent. In the terminal, `ctrl+e` opens the design chat for the same conversation.
  - From the CLI: `rux workspace design "PROMPT"`, `rux ws new NAME "DESCRIPTION"`.
  - The lead can change the workspace too.
  - The composer returns a new document, which is repaired, validated and applied live on every screen.
- **Every change is a version.**
  - Each version records who made it (you, composer, lead, starter).
  - Undo and redo are in the top bar, and `ctrl+z` / `ctrl+y` in the terminal.
  - The Versions panel scrubs through time and can restore any version ("nothing is ever lost").

## 3. The structure

### Layers

| Layer | What it is | Where it lives |
| --- | --- | --- |
| **Tokens** | Colour roles, type scale, spacing unit, radius, border, elevation, materials, motion. They are derived from a small **ThemeSpec** of seeds and dials. | `web/src/ds/theme.ts` (`resolveTheme`), `base.css`, `hig.css`, `tv.css` |
| **Primitives / atoms** | Button, Badge, Text, Heading, Metric, Toggle, TextField, ListRow, Label… | `web/src/ds/*`, the catalog's content and HIG controls |
| **Components** | Composite controls: SegmentedControl, Picker, Sheet, Alert, NavigationStack, SplitView, Chart… | `catalog.ts`, `catalogHig.ts` |
| **Blocks** | **Live** components bound to rux data: ThreadList, Chat, AgentSession, ThreadRecap, Fleet, Pulse, HostMonitor, the TV set… | `web/src/blocks/*`, terminal: `internal/rux/termui/blocks_*.go` |
| **Panels** | A titled, iconed container holding one spec (`{title, icon, spec}`). | the workspace document |
| **Workspaces** | Named arrangements of panels: a layout tree of `"panelId"`, `{tabs:[…]}` or `{split:"row"\|"column", sizes:[…], children:[…]}`. | the workspace document |
| **Templates / starters** | Whole documents to start from: Command center, Focus, Fleet ops, and the terminal defaults. | `web/src/shell/setup.ts` (STARTERS), `internal/rux/termui/defaults.go` |

### Device classes and `adapt`

A workspace can carry a different design per kind of screen: `adapt.phone | tablet | desktop | tv | terminal`. Each variant can replace the layout, add or replace panels, and tweak the theme.

| Device | How it's detected | What happens without an adapt variant |
| --- | --- | --- |
| **phone** | Viewport ≤ 720 px | The workspace switcher becomes a dropdown. Panels become a tab bar in layout order, so the first panel matters most. A SplitView collapses to a push/pop stack. Modals become bottom sheets (≤ 640 px). |
| **tablet** | A coarse pointer without hover (an iPad even in landscape), or touch at ≤ 1180 px | Two columns work best. 44 px touch targets. |
| **desktop** | Anything else | Dense tiling: a dockview-style panel layout you can drag, split, float and pop out. |
| **tv** | A TV browser user agent, or ≥ 1600 px with a coarse pointer and no hover | +type (20 px base), comfortable density, overscan-safe margins (60 pt top and bottom, 80 pt at the sides). A workspace with an `adapt.tv` that is one TVScreen panel fills the screen with no app chrome. |
| **terminal** | `rux tui-next` | Size classes by columns: **compact** (< 100 columns or < 24 rows) uses the phone design, **medium** (100–159) the tablet design, **wide** (≥ 160) the desktop design. `adapt.terminal` wins at every size. A split narrower than 28 columns or shorter than 7 rows becomes tabs. |

The web app has a device preview in the command bar (kept per browser in `rux-next:device`), so you can look at the phone or TV design on a desktop. The web's HIG size classes are compact, regular, desktop and tv (`web/src/ds/sizeModel.ts`).

### Themes and scopes

- The document has an app theme. Each workspace may have its own theme ("this workspace is warm paper"), and each adapt variant can tweak that. They layer in that order (`mergeTheme`).
- A design request has a **scope**:
  - `workspace` (the default): change only the workspace you're looking at;
  - `all`: the whole app, only when asked explicitly;
  - `bar`: only the top bar and chrome.
- The Theme studio's "Applies to" picker exposes the same choice.

### Named workspaces

Workspaces have names: Today, Lead, Monitor, Brief, TV… In the terminal, a workspace can run on its own:

- `rux ws` lists them;
- `rux ws NAME` opens one full-screen with no workspace switcher, and the design chat changes only that workspace;
- `rux ws new NAME "a review dashboard"` creates one, either from a starter or designed by the composer.

The limit is **12 workspaces** per document.

## 4. Component inventory

The catalog has **78 blocks**. Every block has a web form *and* a terminal form, and a test fails if a block lacks one. Tones everywhere are `default | muted | accent | success | warning | danger | info`. Icons come from a fixed set (plus, close, send, sparkle, layout, palette, threads, chat, server, …).

### 4.1 Layout

| Block | For | Key props / states | Adapts | Terminal form |
| --- | --- | --- | --- | --- |
| Stack, Row, Grid | Arranging children | `gap`, `padding`, `align`, `scroll`; Row `justify`, `wrap`; Grid `minWidth` (auto-fit columns) | Grid reflows by min width | Vertical/horizontal flow; Grid packs cells by width |
| Card | A grouped surface | `variant: raised \| flat \| outline \| accent`, `title`, `padding` | — | A box (rounded if radius > 0) |
| Tabs | In-panel tabs | `labels` | — | A tab strip; `[` `]` switch |
| Divider | A rule | — | — | A line of `─` |
| **SplitView / SplitPane** | Browse → read → inspect, the native pattern | SplitView `contentMinWidth`, `stackBelow`. SplitPane `role: sidebar \| content \| inspector`, `title`, `actions`, `tabs`, `collapsible`/`collapsed`, `width`/`minWidth`/`maxWidth` | Collapses to a push/pop stack when narrow (a phone, or compact terminal) | Columns with `│` dividers; a stack with "‹ esc" back when compact |
| TabView, NavigationStack, Toolbar, PageView | HIG containers | TabView `style: automatic \| tabBar \| sidebar`. NavigationStack `title`, `titleDisplay: large \| inline`, `backLabel`, `actions`, `searchPlaceholder`. Toolbar `placement`. PageView `showControl` | A tab bar at the bottom on phones, a sidebar on wide screens | A tab strip, a title line, `‹` back |
| ListSection, ListRow, Collection, DisclosureGroup | Lists in the iOS style | ListSection `style: insetGrouped \| plain \| sidebar`. ListRow `title`, `subtitle`, `icon`, `iconTone`, `value`, `accessory: disclosure \| checkmark \| badge`, `selected`, `swipeActions`. Collection `selectionMode`, `minItemWidth` | Rows are at least 44 px with touch | One row per item, `▸` cursor, `›` disclosure |

### 4.2 Content and HIG controls

| Block | Key props | Terminal form |
| --- | --- | --- |
| Heading (`level` 1–4), Eyebrow, Text (`tone`, `size: sm \| md \| lg`, inline markdown), Label (`style: titleAndIcon \| titleOnly \| iconOnly`) | | Bold, uppercase eyebrow, wrapped text |
| Badge (`tone`, `dot`), Metric (`label`, `value`, `delta`, `tone`), KeyValue (`items`), Callout (`title`, `text`, `tone`) | | A coloured `●` badge; a big value with a muted label |
| Button | `variant: default \| primary \| tinted \| ghost \| danger`, `icon`, `size`, `role: destructive \| cancel`, `shortcut` | `[ Label ]`, with the accent fill when focused |
| Toggle (`style: switch \| checkbox`), Slider, Stepper, Picker (`style: menu \| inline \| wheel`), DatePicker, SegmentedControl, TextField (`multiline`, `secure`), SearchField, MenuButton, ContextMenu | Values bind to state with `$bindState` | `[x]`, a `◀ value ▶` cycle on left/right, an editable line |
| Sheet (`presentation: sheet \| formSheet \| popover \| fullScreen`, `detents`), Alert, ConfirmationDialog | A trigger button plus `title`, `message`, `actions` | A centred overlay; full screen when compact |
| Progress (`style: linear \| circular \| activity`), Gauge (`style: circular \| linear`, `tone`, min/max labels) | | A block bar `█████░░░`, a spinner |

### 4.3 Live blocks (bound to rux data)

| Block | For | Key props / states | Adapts | Terminal form |
| --- | --- | --- | --- | --- |
| **ThreadRecap** | The daily brief: "Needs you" (decisions, failures) and "Today" (working, done), grouped by day | `days`, `project`, `showFinished`. Rows set `/selection/thread` | An inset-grouped list; full width on a phone | Sections with `?` decision, `✕` failed, `●` working and `✓` done glyphs, right-aligned status |
| **ThreadList** | Pick a thread | `filter: active \| all \| working \| waiting`, `project`, `compact`, `title`. Shows a status dot, title, project, age and a "sub" badge for sub-agents | A compact list on phones | Two-line rows with a coloured status dot and age |
| **Chat** | A thread's conversation | `threadId` (or follows the selection), `showTools`. User bubbles, agent text, tool calls, turn footers ("90s · $1.12"), composer | The composer docks at the bottom; safe areas on phones | A transcript with timestamps and a boxed composer ("you … enter send") |
| **AgentSession** | A Claude Code-style session with any agent, with a status line and inline widgets | `agent: lead \| project/NAME \| thread/ID \| new`, `prompt`, `model`, `project`, `widgets`. States: not started, working (shows the current tool), idle, waiting on a decision | — | Status line, transcript, composer. A decision shows inline: `1`–`9` answer, `0` declines |
| LeadChat, NewThread | Talk to the lead; start a thread | NewThread `project` | — | Sessions (AgentSession under the hood) |
| **ThreadInfo** | The inspector | `threadId`. Status, project, repo, branch, guest, model, spend, started, last activity | Inspector pane | A key/value table |
| **Fleet** | Guests, hosts and where agents run | `title` | — | A list |
| Projects | Pick a project; filters the threads | — | — | A selectable list |
| **AgentMap / ThreadTree** | lead → projects → threads → sub-agents | `showFinished` | — | A tree outline (`├─ └─`, `◉` lead, `●` thread, `◦` sub-agent) |
| Monitor: **Pulse** (live tiles), **HostMonitor** (`showGuests`), Usage, ActivityChart (`range: 14d \| 24h`, `kind: bar \| area \| heat`), ProjectActivity, HostCharts (`host`), SubscriptionUsage, WorkspaceHistory | Health and spend | Fetched only while on screen | — | Metric tiles, braille line charts, block bars, heat strips |
| IDE: **FileExplorer** (`thread`), **CodeEditor** (`thread`, `path`), **Terminal** (`target: thread \| host`) | A thread's files and shell | Editor: view/edit/save. Terminal: a real pty | — | Tree; syntax-highlighted editor (`i` edits, `ctrl+s` saves); a live shell (`ctrl+]` leaves) |
| ThemeStudio, BlockGallery, Access, AskUI | Settings and tooling | — | — | ThemeStudio: a preset list. Access and BlockGallery: a card pointing to the web app |

### 4.4 The TV set (only inside `adapt.tv`)

| Block | Key props |
| --- | --- |
| TVScreen | `title`, `eyebrow`. The root; fills the TV with no chrome |
| TVTabBar | `tabs` (2–5). Top, centred, in a pill |
| TVSection | `title`, `columns` |
| TVShelf | `source: threads`, `filter`, `project`, `limit`, `cardSize: small \| medium \| large`, `empty`. A horizontal row of cards that scrolls by focus |
| TVCard | `title`, `subtitle`, `icon`, `tone`, `badge`, `status`, `progress`, `size`, `style: lockup \| tile`, `autofocus`, `action` |
| TVStatTile | `label`, `value` or `live: working \| waiting \| threads \| guests \| load`, `unit`, `delta`, `tone`, `icon`, `trend` |
| TVChart | `kind: bar \| line \| area`, `source: turns14d \| turns24h \| load`, `summary` (read aloud) |
| TVList, TVButtonRow, TVAlert, TVHero | List rows; 2–4 big buttons; a modal with actions; a feature banner |

**Focus effect:** the focused card lifts (`scale`), gains a shadow, a sheen and a slight parallax tilt, and its caption moves down with the art. Under reduce motion it's a plain highlight. The terminal draws TV blocks as their plain equivalents (tiles, lists), but they aren't meant for it.

### 4.5 Charts

`Chart {kind: line | area | bar | rank | heat, title, subtitle, labels, series, unit, height}`.

- **Colours.** Series colours are the validated categorical palette, stepped per mode: `--series-1…8`, `SERIES_LIGHT` / `SERIES_DARK` in `theme.ts`. Three light hues sit under 3:1, so charts always carry labels or a table.
- **Code.** `web/src/ds/charts.tsx`.
- **Terminal.** Braille line and area, block bars, ranked bars, a heat strip.

## 5. Interaction patterns

- **Selection.** `/selection/thread` is shared state. ThreadList, ThreadRecap, the tree and the TV shelves write it; Chat and ThreadInfo follow it when they have no `threadId`. Selection is app-wide: pick a thread in Today, switch to Brief, and the same thread is open. (The terminal captures show this.)
- **Focus and keyboard (web).**
  - Built on React Aria: `:focus-visible` rings (`--focus-ring`, the accent), arrow keys inside lists and tabs.
  - `⌘K` opens the command bar.
  - Undo and redo are in the top bar.
- **TV focus and the remote.**
  - A spatial focus engine (`web/src/ds/tvModel.ts`): arrows move to the nearest focusable in that direction, and each shelf remembers its last focused card.
  - Select activates; Back/Menu returns to the tab bar (Escape, Backspace, BrowserBack, webOS 461, Tizen 10009).
  - No text entry and no dense controls on TV.
- **Sheets, drawers and popovers.**
  - The Sheet's `presentation` picks the style: sheet, formSheet, popover or fullScreen.
  - Under 640 px every modal is a bottom sheet that respects the safe area.
  - In the terminal, overlays are centred boxes, or full screen when compact. The design chat is a drawer on the right (a sheet when compact).
- **The design chat loop.**
  1. The person asks: the web command bar, `ctrl+e` in the terminal, or `rux ws new`.
  2. The answer is 202 straight away and the request shows "composing…".
  3. The composer answers. The server repairs and validates (one retry with the problems), then commits the version by "composer".
  4. Every client updates live, and the change can be undone. Follow-ups stay in the same conversation (`/new` starts a fresh one).
- **Agent questions inline.** A decision appears where the agent is: as a card in the conversation, a "Needs you · Decision" row in ThreadRecap, and a numbered prompt in a terminal AgentSession (`1`–`9`, `0` declines). Options can carry safe actions such as "open a PR"; they never merge.
- **Live updates.** Thread statuses, transcripts and costs stream in. Monitor blocks poll only while visible. Number changes roll (the Ticker) unless motion is off. The terminal checks the workspace revision every 2 s, so a change made on the web shows up there too.
- **Mouse and keys in the terminal.**

  | Input | Action |
  | --- | --- |
  | `tab` | Move focus |
  | `[` `]` | Switch tab groups |
  | `1`–`9`, `alt+1`–`9` | Switch workspace (alt works even when a composer has focus) |
  | `esc` | Back, or leave a text box |
  | `pgup` / `pgdn` | Scroll |
  | `ctrl+e` | Design chat |
  | `ctrl+z` / `ctrl+y` | Undo / redo |
  | `q` | Quit |

  The mouse clicks rows, tabs, buttons and workspaces, the wheel scrolls, and dragging the edge between two panels resizes them (saved into the layout as a new version).

## 6. The design language today

**Source of truth: `web/src/ds/theme.ts`.** A ThemeSpec (name, mode, colors, fonts, type, shape, density, elevation, motion) goes through `resolveTheme()`, which outputs CSS variables. Each dial is clamped. Colours are pushed until they meet WCAG contrast, and each fix is reported ("accent was 2.1:1; raised to 3.0:1"). Use these variable names; they are the tokens.

| Group | Tokens | Notes |
| --- | --- | --- |
| Surfaces | `--bg`, `--surface`, `--surface-2`, `--bg-grouped`, `--bg-grouped-cell`, `--bg-elevated` | `surface` and `surface-2` are derived from `bg` by OKLCH lightness steps |
| Text | `--text`, `--muted`, `--label`, `--label-secondary`, `--label-tertiary`, `--label-quaternary`, `--placeholder` | Text and muted ≥ 4.5:1 (7:1 with "more contrast") |
| Accent | `--accent`, `--accent-text`, `--accent-soft`, `--accent-softer`, `--tint`, `--link`, `--focus` | Accent ≥ 3:1 against bg and surface |
| Status | `--success`, `--warning`, `--danger`, `--info` (+ `-soft`), `--destructive` | Each ≥ 4.5:1 |
| Lines and fills | `--border`, `--border-strong`, `--separator`, `--separator-opaque`, `--fill` … `--fill-quaternary`, `--hover`, `--press` | |
| Type | `--font-sans`, `--font-display`, `--font-mono`, `--text-size` (13–20, default 15), `--line`, `--weight`, `--weight-heading`, `--tracking`, `--heading-case`, `--step--1` … `--step-3` | Apple-style text styles `--ts-large-title` … `--ts-caption-2` (+ `-line`, `-weight`), in rem so they follow the person's own font size |
| Space and shape | `--u` (3/4/5 px by density), `--control` (30/36/42 px), `--gap` (between panels), `--radius` (0–24, default 8), `--radius-sm`, `--radius-lg`, `--bw` (border, 0–3, default 1) | `hig.css`: `--margin`, `--gutter`, `--bar`, `--row` per size class |
| Elevation and materials | `--shadow-1`, `--shadow-2`, `--material-{ultrathin,thin,regular,thick,chrome}` (+ `-blur`) | `elevation: 0` gives flat, solid materials |
| Motion | `--dur` (0 / 140 / 220 ms), `--ease` | `motion.tsx`: Ticker, view transitions for agent redesigns and theme swaps |
| Charts | `--series-1` … `--series-8` | |

- **Defaults.** Dark: bg `#0f1115`, accent `#7aa2ff`, text `#e8eaf0`. Light: bg `#fafaf9`, accent `#2f5bd3`, text `#16181d`.
- **Fonts.** Only the offered set in `web/src/ds/fonts.ts` (Inter, JetBrains Mono, Source Serif 4, Fraunces, IBM Plex Mono, Space Mono, Manrope, Bricolage Grotesque, Geist Mono, Atkinson Hyperlegible Next, …).
- **Presets** (`THEME_PRESETS`, also shipped in `guide.json`):
  - **Midnight**: the dark default, Inter;
  - **Paper**: warm light, serif, comfortable;
  - **Terminal**: green on black, mono, radius 0, no motion;
  - **Soft**: light, radius 18, borderless, lively;
  - **Hyperlegible**: black and white with yellow, Atkinson, size 18, 2 px borders.

**House rules already in place:**
- **Flat 1 px dividers.** Cards are flat with 1 px lines, never coloured borders. Status shows as a dot or a badge.
- **Hit targets.** Hit targets are a floor no theme can lower (`base.css`): 28 px with a fine pointer, 44 px with touch (`--touch`), 66 px rows on TV (`--hit`).
- **Light and dark.** `mode: dark | light | system`. A background seed decides the mode.
- **High contrast.** `prefers-contrast: more` raises the floors to 7:1, and solid materials replace translucent ones.
- **Reduce motion.** `prefers-reduced-motion` sets `--dur` to 0, turns off pulses and tilt, and makes TV focus a plain highlight. `prefers-reduced-transparency` gives solid materials.
- **Per device.** TV gets size 20, line height 1.45 and comfortable density by default (`DEVICE_THEME`).

**Terminal colour mapping** (`internal/rux/termui/theme.go`):
- **Depths.** Each role is a full-depth colour: the theme's hex in truecolor, the nearest xterm-256 colour, or an ANSI-16 colour **picked by hue**, not distance, so a blue accent stays blue.
- **Background.** The terminal keeps its own background. When the theme's mode doesn't match the terminal (a light theme in a dark terminal), body text uses the terminal's own foreground and hues are lifted to 3:1. `--paint` fills the theme's own background instead.
- **Shape.** Radius > 0 gives rounded boxes. Border width 0 gives no boxes; 2+ gives thick ones. `headingCase: uppercase` applies. Density changes padding. Fonts and type sizes don't apply.

## 7. Built-in workspaces and starters

The screenshots use one document holding:
- the six **terminal defaults** (`termui/defaults.go`): Today, Lead, Projects, Tree, Monitor, Settings;
- four workspaces from the web's **Command center** starter: Command center, Brief (the starter's daily-brief "Today", renamed to keep names unique), TV and Gallery.

The other starters are **Focus** (one big chat) and **Fleet ops**.

### Today: list → conversation → inspector
![Today, desktop dark](next-system-brief/web-today-1440-dark.png)
![Today, desktop light](next-system-brief/web-today-1440-light.png)
Phone (390, dark and light):

<img src="next-system-brief/web-today-390-dark.png" width="240"> <img src="next-system-brief/web-today-390-light.png" width="240">

Terminal 160×40 and 80×24 (compact: the phone design, a stack with "‹ esc" back):
![Today, terminal 160x40](next-system-brief/term-today-160x40.png)
![Today, terminal 80x24](next-system-brief/term-today-80x24.png)

### Brief: the daily brief (ThreadRecap)
![Brief, desktop light](next-system-brief/web-brief-1440-light.png)
![Brief, desktop dark](next-system-brief/web-brief-1440-dark.png)

<img src="next-system-brief/web-brief-390-light.png" width="240"> <img src="next-system-brief/web-brief-390-dark.png" width="240">

![Brief, terminal 160x40](next-system-brief/term-brief-160x40.png)
![Brief, terminal 80x24](next-system-brief/term-brief-80x24.png)

### Lead: the lead's session plus Fleet
![Lead, desktop](next-system-brief/web-lead-1440-dark.png)
<img src="next-system-brief/web-lead-390-dark.png" width="240">

![Lead, terminal 160x40](next-system-brief/term-lead-160x40.png)
![Lead, terminal 80x24](next-system-brief/term-lead-80x24.png)

### Projects: pick a project, its threads filter
![Projects, desktop](next-system-brief/web-projects-1440-dark.png)
![Projects, terminal 160x40](next-system-brief/term-projects-160x40.png)
![Projects, terminal 80x24](next-system-brief/term-projects-80x24.png)

### Tree: the agent tree
![Tree, desktop](next-system-brief/web-tree-1440-dark.png)
![Tree, terminal 160x40](next-system-brief/term-tree-160x40.png)
![Tree, terminal 80x24](next-system-brief/term-tree-80x24.png)

### Monitor: host, Pulse, Activity, Load, Spend
![Monitor, desktop](next-system-brief/web-monitor-1440-dark.png)
<img src="next-system-brief/web-monitor-390-dark.png" width="240">

![Monitor, terminal 160x40](next-system-brief/term-monitor-160x40.png)
![Monitor, terminal 80x24](next-system-brief/term-monitor-80x24.png)

### Settings: Theme studio and Versions
![Settings, desktop dark](next-system-brief/web-settings-1440-dark.png)
![Settings, desktop light](next-system-brief/web-settings-1440-light.png)
![Settings, terminal 160x40](next-system-brief/term-settings-160x40.png)
![Settings, terminal 80x24](next-system-brief/term-settings-80x24.png)

### Command center: the web starter's main workspace
![Command center, desktop dark](next-system-brief/web-command-center-1440-dark.png)
![Command center, desktop light](next-system-brief/web-command-center-1440-light.png)
![Command center, terminal 160x40](next-system-brief/term-command-center-160x40.png)
![Command center, terminal 80x24](next-system-brief/term-command-center-80x24.png)

### TV dashboard (1920×1080)
The TV workspace's `adapt.tv` is a TVScreen, so it fills the TV with no chrome:
![TV dashboard](next-system-brief/tv-dashboard-1920.png)

The same TV workspace on a desktop (its base layout), and in the terminal:
![TV workspace, desktop](next-system-brief/web-tv-1440-dark.png)
![TV workspace, terminal 160x40](next-system-brief/term-tv-160x40.png)
![TV workspace, terminal 80x24](next-system-brief/term-tv-80x24.png)

Workspaces *without* a TV design on a TV look like this: the desktop layout with TV type and margins. This is a gap (§9).
![Today on a TV](next-system-brief/tv-today-1920.png)
![Brief on a TV](next-system-brief/tv-brief-1920.png)

### Gallery: every block, live
The Gallery has its own size-class preview (Auto, Compact, Regular, Desktop, TV), so a designer can check one block at every size in the current theme.
![Gallery, desktop](next-system-brief/web-gallery-1440-dark.png)
<img src="next-system-brief/web-gallery-390-dark.png" width="240">

In the terminal (opened on its own with `rux ws Gallery`, so there's no workspace bar):
![Gallery, terminal 160x40](next-system-brief/term-gallery-160x40.png)
![Gallery, terminal 80x24](next-system-brief/term-gallery-80x24.png)

### The design chat in the terminal (`ctrl+e`)
![Design chat 160x40](next-system-brief/term-design-chat-160x40.png)
![Design chat 80x24](next-system-brief/term-design-chat-80x24.png)

## 8. Constraints a designer must respect

1. **Only tokens.** Specs are validated against the catalog schemas, so props take only enums, numbers and strings. There's no `style`, raw colours or pixel values in a spec. Visual identity comes only from the ThemeSpec's seeds and dials, which are clamped and contrast-checked. A new visual idea is a new **token or variant**, not a one-off style.
2. **Every renderer supports every block.** A new block needs a Zod schema in the catalog, a web component, *and* a terminal form, plus a line in the composer's guide. Design each component's terminal form along with it.
3. **Terminal limits.**
   - A cell grid: no images, no fonts, no sizes. Colour may be 16 colours.
   - The background is the terminal's own unless `--paint` is used.
   - 80×24 must work: panels need ≥ 28 columns, and a 160-column screen fits 2–3 panels.
   - Glyphs must be single-width (box drawing, `● ◦ ✓ ✕ ? ▸ ›`, braille for charts).
4. **TV rules.**
   - TV blocks only, and only inside `adapt.tv`.
   - 2–5 tabs, 3–5 rows per tab, big numbers, few words.
   - Everything focusable is reachable with arrows, with one obvious focus at a time.
   - No text entry, toggles, sliders, pickers, chat, editors or terminals.
   - Overscan-safe margins (60/80 pt).
5. **Accessibility.**
   - WCAG contrast floors are enforced (4.5:1 for text, 3:1 for UI, 7:1 with "more contrast").
   - Hit targets are 28 px with a fine pointer, 44 px with touch, 66 px on TV.
   - Type is in rem, so Dynamic Type-like scaling works.
   - Respect reduce motion and reduce transparency.
   - Charts carry labels or a table. Status is never colour alone: a dot plus a word, or a glyph in the terminal.
6. **Performance.**
   - Live blocks fetch only while on screen.
   - Lists can hold hundreds of threads.
   - Phones run it as a PWA.
   - Prefer CSS over JS animation. Blur materials have a flat fallback (`elevation: 0`).
7. **Agents must be able to compose it.**
   - The composer gets the catalog as text, so props must be few, named in plain words, and hard to misuse.
   - Patterns should be expressible as rules ("a SplitView with ThreadRecap | Chat | ThreadInfo").
   - Prefer live blocks to hand-written rows, which go stale.

## 9. Open design questions and known gaps

- **Remote-friendly workspace switching on TV.** A TVScreen hides the app chrome, so on a TV there's no remote-friendly way to reach another workspace. Workspaces without a TV design fall back to the desktop layout (see the shots above). What's the TV's "home"?
- **Unique workspace names.** Names are the address (`rux ws NAME`) but nothing enforces uniqueness. Two starters both ship a "Today", so the brief demo had to rename one. Should names be unique per document, and what does the UI do on a clash?
- **Top bar overflow.** With 10 workspaces, the desktop top bar scrolls horizontally (visible in every 1440 shot), and the terminal cuts it to "7 Comman…" at 80 columns. This needs an overflow pattern (a "More" menu, or grouping).
- **Parity with the classic screens.** tui-next doesn't yet do these, which the classic TUI does, so bare `rux` stays classic (`RUX_TUI=next` opts in):
  - creating projects;
  - thread actions (archive, delete, rename, a guest's shell);
  - placement and size for new threads;
  - the authority's name and mascot;
  - sub-agents' own conversations;
  - the pack's other authorities and nodes.
- **Empty and no-data states.**
  - The web Host panel is blank when no rox host reports in (Monitor shot). The terminal shows the local host.
  - Pulse tiles say "gathering…" with dashed lines until samples arrive.
  - All of these need designed empty states.
- **"Waiting for you" counts.** The live tiles (Pulse, Fleet, the TV) show 0 while a decision is pending; ThreadRecap does show it under "Needs you". These should be one definition.
- **Phone selection.** Picking a thread in a phone ThreadList highlights it but doesn't push to the conversation in the default Today (it has no phone variant). Phones need a defined list → detail flow for workspaces without SplitView.
- **Version labels.** Machine labels show in Versions ("shot" here; normally the request's text), so versions need human titles.
- **The web design chat.** The web uses the command bar plus a toast. The drawer conversation the terminal has isn't designed for the web yet (the API already supports it).
- **One "needs you" treatment.** In the demo, the pending decision shows as ThreadRecap's "Decision" row, but the thread's own Chat and ThreadInfo give no sign of it. The demo seeds the decision directly, so a live one may draw a card, but the treatment isn't consistent. A decision should look the same across Chat, ThreadRecap, the tiles, the TV and the terminal.

## 10. Glossary

| Term | Meaning |
| --- | --- |
| adapt | Per-device variants of a workspace: phone, tablet, desktop, tv, terminal |
| AgentSession | A block for a full agent conversation with a status line, inline widgets and decisions |
| authority | The person's rux server |
| block | A catalog component, either static (Button) or live (ThreadList) |
| catalog / guide.json | The list of blocks and their prop schemas; the composer's brief; shared by the web, the server and the terminal |
| composer | The agent that designs workspaces from a request |
| decision | A question with fixed options that an agent asks the person |
| design conversation | The server-side chat with the composer (`/api/next/design`) |
| device class | phone, tablet, desktop, tv or terminal |
| guest | The sandbox (container or VM) an agent runs in |
| lead | The person's own top-level agent |
| manager | A project's own agent |
| pack | The person's other authorities and nodes |
| panel | `{title, icon, spec}` inside a workspace |
| preset | A named ThemeSpec: Midnight, Paper, Terminal, Soft, Hyperlegible |
| scope | What a design change touches: workspace, all, or bar |
| selection | Shared state, mainly `/selection/thread` |
| size class (terminal) | compact < 100 columns, medium 100–159, wide ≥ 160 |
| spec | A flat json-render element map `{root, elements}`, with `$state`, `$bindState`, `$cond` and `$template` expressions |
| starter | A ready-made document to begin from |
| thread | One agent conversation |
| ThemeSpec | Seeds and dials that resolve to the tokens |
| tui-next / `rux ws` | The terminal renderer / opening one named workspace on its own |
| version | A saved state of the document; undoable and restorable |
| workspace | A named arrangement of panels |
