# Agentic OS homescreen: design-library inventory

This inventory covers the 24 artboards in this folder and compares them with the code on branch
`ui-next-homescreen`. It drives one piece of work: turning the canvas into a **design library**.
The library is the visual language plus catalog blocks, from which workspaces can be composed by
the composer agent or by hand, on the web (`web/`, `/next`) and in the terminal
(`internal/rux/termui`, `termui/kit`). The server checks the blocks (`internal/rux/next_validate*.go`).

The workspace artboards (Messages, Team, Code, Wiki, Notebook, TV, FireTV, Workspace…) are
**examples of compositions**, not screens to copy. Every component below is generalised: it has
props and variants, and each example artboard is one setting of them.

Status vocabulary, used against today's code:

| Status | Meaning |
|---|---|
| `matches` | Exists and matches the artboards |
| `restyle` | Exists, but the look is off (what is off is listed) |
| `partial` | Some of it exists (what is missing is listed) |
| `missing` | Nothing exists yet |
| `+cat` | Exists in `ds/` or `shell/` but is **not a catalog block**, so the composer can't place it |

## 0. The artboards

| Artboard | Kind | What it is |
|---|---|---|
| `Main.dc.html` · `Light.dc.html` · `Autocomplete.dc.html` | system | The void (home), in dark, light, and with the `@` picker open. One component, three states. |
| `AgentKit.dc.html` | kit | The lead's presence kit: dot states, cursor, presence stack, chips, bubbles, notification, status pill |
| `Lead.dc.html` · `LeadOpen.dc.html` | system | The hot corner, toast, popup, ⌘K palette and the TV lead bar. LeadOpen only imports Lead with the popup open. |
| `Workspace.dc.html` | example | "Release Room": an agent-written document with the lead side panel |
| `Messages.dc.html` (daylight) | example | iMessage-style threads: sidebar, pins, conversation |
| `MessagesNew.dc.html` | example | Messages with the `/new` route as a sheet and a popover picker |
| `MessagesPhone.dc.html` | example | Messages at 390px: a stacked list and the floating lead button |
| `Team.dc.html` (dusk) | example | Slack-style: workspace rail, dark sidebar, channel feed, thread inspector |
| `Code.dc.html` (graphite) | example | IDE: tree, tabs, editor with agent presence, terminal, threads and ask |
| `Wiki.dc.html` (paper) | example | Pages by project, serif article, contents, suggested edit |
| `Notebook.dc.html` (ink) | example | Ribbon, notes tree, serif writing editor, local graph, backlinks |
| `TV.dc.html` (cinema) | example | tvOS: a hero that follows focus, thread shelf, project pills |
| `FireTV.dc.html` (ember) | example | Fire TV: nav bar, brief banner, project tiles, thread row |
| `Surfaces.dc.html` | spec | Layers: backdrop / scene / panels / overlays / system |
| `Signals.dc.html` | spec | Hierarchy marks, statuses, Decision, signal tokens |
| `Routes.dc.html` | spec | Route trees, overlay kinds and how they adapt |
| `TUIChat.dc.html` · `TUICompact.dc.html` | example | The terminal lead chat, wide and at 80×24 |
| `TUIVoid.dc.html` · `TUIVoidCompact.dc.html` | system | The terminal void, at 160×40 and 80×24 |
| `TUIKit.dc.html` | kit | 27 terminal components |

The canvas's green "hierarchy" note is the rule everything follows:
- **The agent ladder:** ● lead (filled mint, terminal ◉) › ▢ manager (outlined tile per project, ◆) › · thread (status dot, ●) › ◦ sub-agent (hollow).
- **Six statuses:** provisioning, working, idle, waiting for you, failed, done.
- **Anything waiting is a Decision** with options numbered 1–9 and 0 to decline, and nothing merges from it.
- **Workspaces are route trees.** Each route is a surface with its own overlays.
- **Only the lead is global:** the hot corner, ⌘K, versions and undo.

---

## 1. Visual language

### 1.1 Type

| Role | Family | Where |
|---|---|---|
| UI sans | **Geist** 400/500/600 on the system boards (void, lead, kit, Surfaces/Signals/Routes); **Inter** 400–800 on every workspace example; **Plus Jakarta Sans** 500–800 on FireTV | everything an agent or person *says*, plus UI |
| Mono | **Geist Mono** 400/500 (JetBrains Mono in the terminal artboards) | labels, paths, branches, glyph tiles, key caps, sources, cost/model meta, route tags |
| Display serif | **Newsreader** 500/600 (Wiki), **Source Serif 4** 400–700 (Notebook) | article titles and headings, and the article *body* in Notebook |

AgentKit states the rule: **sans where agents speak, mono for labels, paths and sources.**

Type scale. Every board reuses these steps; desktop sizes are in px.

| Step | Size / weight / tracking | Examples |
|---|---|---|
| Display | 44–48 / 600–700 / −0.015 to −0.02em, lh 1.05 | AgentKit h1, Wiki h1 (Newsreader 48), Notebook h1 (Serif 44) |
| Title 1 | 30–36 / 700 / −0.02em | Messages page title 30 (32 on phone), Workspace doc h1 36 |
| Title 2 | 24–28 / 600–700 | sheet title 24, Wiki h2 28, Notebook h2 26 |
| Title 3 | 17–22 / 600–700 | channel name 17, Team sidebar title 18, notification headline 18–20, wordmark 22 |
| Body L | 16–19 / 400, lh 1.6–1.7 | bubble 16, doc body 16, Wiki lead paragraph 18, Notebook serif body 19 |
| Body | 15 / 400–600, lh 1.45–1.55 | rows, Team message, suggestion pill, palette row, toast |
| Callout | 14 / 400–600 | preview (2-line clamp), status-pill title, TOC link |
| Footnote | 13 | time, bylines, breadcrumbs, muted meta |
| Eyebrow | 11–12 / 500–600 / **uppercase, +0.04 to 0.06em**, muted | "EXPLORER", "WORKSPACES", "ON THIS PAGE", section headers |
| Mono meta | 11–12.5 mono | project lines `r-x · feat/splitview · $0.31`, chips, key caps, tree rows (12.5), status bar (11.5) |
| Code | 13.5 mono on a 22 line | editor; terminal artboards use 13/19 |
| TV (1920 canvas) | hero 76–84/800 (−0.025 to −0.03em); 28 body; tab 25–26/600–700; card title 30/700–800; eyebrow 22–24 | TV, FireTV |

`theme.ts` already has the Apple text styles (`--ts-*`) and a type dial (size, scale,
lineHeight, weights, tracking). Missing: an **uppercase eyebrow style token** (case plus tracking
on the eyebrow only, not on headings) and a **reading role** (see 1.8).

### 1.2 Spacing and density

The rhythm is 2/6/8/10/12/14/18/22/24/34/44px.

- **Rows:**
  - 34–36px rows in sidebars and tree rows on desktop (Team, Wiki nav); 28px in the Code tree; 30px in the Notebook tree.
  - 44px hit targets on Messages and anything touchable.
  - Rich thread rows: padding 10, gap 12, 2px between rows.
- **Pane padding:**
  - Sidebar padding 14.
  - Main column max 880 (Messages) with padding 22/24.
  - Reading column **700–720** (Wiki, Notebook, Workspace doc), with padding 40–48 at the sides and 64–130 at the bottom.
  - Void main: top padding 18vh, max width 680; suggestions max width 580.
- **System doc boards:** page padding 52–56 / 64, section gap 34–36, grid gaps 10–12.
- **Terminal:** one blank line between messages and sections, a 9–10 column chat gutter, single-row list items, two-row kanban cards.

The theme's `density` (compact/cozy/comfortable → `--u` 3/4/5, `--control` 30/36/42) covers this
well enough. What it lacks is a **reading measure** token.

### 1.3 Radii

Radii are set per component, not as one theme dial:

| Radius | Used for |
|---|---|
| **999 / half-height (pill)** | status pill, suggestion pills (21), prompt bar (28), composer (21–24), ask pill (20), decision options (17–20), TV tabs/buttons (32–38), search-or-ask pill |
| 18–22 | sheet (20), popovers and the lead popup (20), toast (18), bubbles (**20 with a 6px tail corner**: agent `20 20 20 6` / `6 18 18 18`, yours `20 20 6 20`), attachment card (18), TV thread card (22), FireTV hero (24) |
| 12–16 | cards and tables (14 on Wiki), decision card (14–16), palette rows (12), workspace rail tiles (12), FireTV tiles (16) |
| 8–10 | Team rows (8), buttons (8), thread cards on Code (10), popover items (9), segmented (10/8) |
| 6–7 | chips, key caps, code-page tree rows |
| ~0.3 × size | glyph tiles (16→5, 28→8, 42→13, 58→18) |

What `theme.ts` can't express: one `shape.radius` times 0.6/1.5 gives three radii. The artboards
keep **pills fully round** and **bubbles tailed** in every theme, from graphite (6) to cinema (16).
**Proposal:** add `--radius-pill: 999px` and `--radius-bubble` / `--radius-bubble-tail` (derived as
radius×1.4 and 6px), plus a `shape.controls: "pill" | "rounded"` dial for buttons, composers and
options.

### 1.4 Surfaces and materials

Workspaces are **flat**: solid fills separated by 1px borders, with no blur inside panes. Blur and
translucency belong to **floating things** (the system layer and overlays):

| Material | Value (dark void) | Used for |
|---|---|---|
| Glass pill | `rgba(16,16,20,.72)` + `blur(16px)` (light: `rgba(255,255,255,.78)`) | status pill, prompt bar, notification |
| Popover | `rgba(14,14,17,.94)` + `blur(20px)`, border `#2A2A30` | `@` picker, lead popup, toast, palette |
| Suggestion | blur 10 | suggestion pills |
| Scrim | `rgba(4,4,6,.6)` + `blur(6px)` (Messages sheet: `rgba(8,8,12,.55)` + 6px) | palette, sheet, dialog |
| TV glass | `rgba(255,255,255,.10)` + blur 30 | TV tab pill |
| Card | solid `surface` with a 1px `border` | everything in panes |

Existing tokens: `--material-{ultrathin…chrome}` with blur values 12–30. Missing: a
**`--scrim` / `--scrim-blur`** pair, and a material the *popover* uses (≈94% opaque).

Surface **regions** are where the themes differ most, and `theme.ts` can't express them:

| Region | daylight | dusk | graphite | paper | ink |
|---|---|---|---|---|---|
| bg | #FFFFFF | #FFFFFF | #0F1012 | #FFFFFF | #18181C |
| sidebar | #F5F5F7 | **#17182B (dark, own fg/muted/line/active)** | #121316 | #F6F7F8 | #141417 |
| chrome (header, tabs, status bar) | — | — | #131417 | — | — |
| rail / ribbon | — | #0F1020 | — | — | #121215 |
| surface / surface2 | #FFF / #EDEDF0 | #F6F6F8 | #1A1B1F | #F6F7F8 / code #F8F8FA | #1F1F24 |

### 1.5 Elevation, focus and selection

**Shadows** appear only on floating things:

| Shadow | Value |
|---|---|
| Rest | `0 12px 40px rgba(0,0,0,.45)` |
| Popover | `0 20px 60px .55` |
| Palette | `0 30px 80px .6` + `0 0 0 4px rgba(62,224,160,.05)` (a faint **mint ring** marks lead-owned surfaces) |
| Sheet | `0 30px 80px .3` |
| Popover in a light theme | `0 18px 40px .22` |
| Segmented control, selected | `0 1px 3px .12` |

Overlapping avatars are separated by a `0 0 0 2px <bg>` ring.

**Focus**: three styles, and none of them is the browser outline:
- **Glow** (void/lead): border turns `#3D4366` plus `0 0 0 4px rgba(142,162,255,.10)`.
- **TV lift** (cinema): scale 1.1, translateY −8, shadow `0 34px 60px .55`, a sheen gradient, bg turns to `cardFocus`; pills turn white with dark text at scale 1.08.
- **TV ring** (ember): `0 0 0 5px #FFF` + `0 24px 50px .55`, scale 1.05–1.06, no tilt or sheen.

Today there is only `--focus-ring: 0 0 0 2px bg, 0 0 0 4px focus`, and `tvModel` only lifts.

**Selection**: two styles:
- **Accent-fill**: Messages rows fill with the accent and white text; muted text turns `rgba(255,255,255,.85)` and the tile border turns white.
- **Tint**: Team sidebar `rgba(142,162,255,.22)` and weight 600; Code `selBg rgba(142,162,255,.12)`.
- Editor tabs: a 2px accent bar on top.
- Terminal: a filled cell, `#1F2633`.

### 1.6 Color roles and signals

The canvas uses one rule everywhere: **mint is the agents** (the lead filled, helpers outlined),
**periwinkle is you**, **amber means it needs you** (the only colored border allowed), **red is
failed**, and the accent belongs to the person. Status is **never color alone**: each status has
a shape plus a word, or a glyph in the terminal.

| Token | Dark | Light | In code |
|---|---|---|---|
| agent | #3EE0A0 | #1FC488 | `--agent` matches |
| agent as text (readable mint text) | #3EE0A0 | #0B7A50 | use `--agent`; `--agent-text` is text *on* an agent fill (like `--accent-text`) |
| agentInk (text on mint) | #052B1C | #03261A | **missing** (`--home-agent-ink` only) |
| agentRing | rgba(62,224,160,.6) | rgba(16,150,100,.55) | **missing** |
| agentSoft / agentLine | .14 / .08 | .14 | `--agent-soft` only |
| agentGlow | `0 0 12px rgba(62,224,160,.6)` | `0 0 10px rgba(31,196,136,.45)` | `--agent-glow` (a radial, not a shadow) |
| needs | #F5B94A (text #F5C873, badge ink #2A1A00) | #E59B12 | `--needs`, `-soft`, `-border` match |
| failed | #FF7A7A on .16 | #E5484D | `--danger` (differs per theme) |
| you | #8EA2FF | accent | `--you` matches |

### 1.7 Iconography and glyphs

- **Icons:** outline SVG on a 24 grid, stroke 1.8–2 (up to 2.4 for send), round caps and joins. Drawn at 12 (chips), 16–18 (rows, ribbon) and 20+ (headers). The set: compose, search, plus, info, send (up arrow), folder, file, plug (service), PR/branch, check, chevron, close, grid, mic, settings, and the **void logo** (two concentric circles). `ds/icons.tsx` has the same style; add `plug`, `mic`, `void` and `pr` where missing.
- **Workspaces and projects are glyph tiles, not icons:** two mono letters in a rounded square at 16–72px, with an `agentRing` border for managers and a dashed border for "new".
- **Hierarchy marks and status shapes** (`ds/signals.tsx` `AgentMark`, `StatusShape`):
  - provisioning: dashed ring, 6s spin
  - working: masked conic arc, 1.6s, around a dot
  - idle: hollow ring
  - waiting: amber ping, 1.4s
  - failed: ✕ in a disc
  - done: ✓
- **Terminal glyphs:**
  - hierarchy: ◉ ◆ ● ◦
  - status: · ● ○ ? ✕ ✓
  - spinner: ⠋
  - boxes: rounded ╭╮╰╯ with the title set into the top edge; square ┌┬┐ for tiling
  - bars, sparklines and heat: █░ ▂…▇ · ░ ▒ ▓ █
  - controls: [x] (•) ▸▾, and `›` as the prompt

### 1.8 Motion

| Name | Timing | Used for |
|---|---|---|
| glow | opacity .8→1, 3.6s ease-in-out | lead dot, ready |
| ping | box-shadow 0→7–9px, 1.4s (amber) / 1.8s (listening) | waiting, unread badges |
| spin | 1.6s linear arc | working / thinking |
| dashed spin | 6s | provisioning / working ring |
| blink | 1.05s steps(1) | agent caret |
| breathe | 9s, scale 1→1.04 | void halo |
| orbit | 90/150/220/320s; bodies counter-rotate | void, TV backdrop (180s) |
| drift | 6–7s ±7px | agent cursors |
| toast in | 420ms `cubic-bezier(.2,.8,.2,1)`, fade 300ms | toast, notification |
| focus | 140–180ms ease | TV focus |
| waveform | 1.1s scaleY .35→1, staggered | FireTV "Listen" |
| scroll-linked | per row: scale 1−0.1d, opacity 1−0.15d, blur up to 2.5px | void suggestions |

All of it stops under `prefers-reduced-motion`. `--dur` and `--ease` exist; the named loops above
live in `presence.css`, `signals.css` and `home.css`. **Proposal:** move the loops into one
`ds/motion.css` (glow, ping, spin, blink, drift) so every block uses the same keyframes.

### 1.9 How the per-workspace themes vary

The canvas header says "one language, a token theme each".

**What changes per theme:**
- bg, surface and sidebar region tones
- fg / muted
- accent / accentFg
- fonts (sans, display, an optional serif body)
- base size and line height
- radius dial
- density
- elevation
- motion
- TV focus style
- syntax palette
- link color

**What never changes:**
- the agent mint hue family, amber needs and red failed
- the hierarchy marks and status shapes
- pills staying round and bubbles staying tailed
- mono for meta, and the eyebrow treatment
- the decision layout
- the layer model

The seven presets (`daylight`, `dusk`, `graphite`, `paper`, `ink`, `cinema`, `ember`) are in
`ds/presets.ts` and correctly copy the seeds. The boards also define a **void** variant per
workspace (bg #08080A/#07070A, sidebar #0D0D10): a dark mode of each theme.

### 1.10 What the token system can't express (with proposed tokens)

| Gap | Seen in | Proposal (theme.ts / presets.ts / signalTokens.ts) |
|---|---|---|
| **Tinted / dark sidebar region** with its own fg, muted, line and active colors | dusk (#17182B over white), every sidebar tint | `colors.sidebar` (and `colors.rail`) seeds → `--sidebar-bg/-text/-muted/-line/-active/-agent`, contrast-checked against the region's own bg; a `ThemedArea` region attribute `data-region="sidebar"` |
| **Chrome tone** (header, tabs, status bar) separate from surface | graphite #131417, ink ribbon #121215 | `colors.chrome` → `--chrome`, `--chrome-text` |
| **Selection style** | daylight accent-fill vs dusk/graphite tint | `selection: "fill" \| "tint"` → `--sel-bg`, `--sel-text`, `--sel-muted`, `--sel-border` |
| **Focus style** | void glow; TV lift vs ring | `focus: "ring" \| "glow"`, `tvFocus: "lift" \| "ring"` → `--focus-ring` composed, `--focus-scale`, `--focus-lift` |
| **Syntax palette** | graphite keyword #C9A3FF, string #F2C97D, tag #7FC8F8, number #F59E7A, type #8EA2FF, comment #6B6C73; paper keyword #8A3FD1 etc. | `colors.syntax{keyword,string,number,type,tag,comment}` → `--syn-*` (today `ide-editor.ts` maps keywords to `--accent` and the rest to `--series-N`) |
| **Link ≠ accent** | ink link #8CC2FF with underline `rgba(140,194,255,.4)` | `colors.link` → `--link`, `--link-line` |
| **agentInk, agentRing, agentLine** | every board | add to `signalVars` |
| **Serif reading body + measure** | Notebook body Source Serif 19/1.7; Wiki and Notebook 700–720 measure | `fonts.reading` → `--font-reading`; `type.measure` → `--measure` (default 70ch) |
| **Scrim** | palette, sheet | `--scrim`, `--scrim-blur` from elevation |
| **Pill / bubble radii** | everywhere | `--radius-pill`, `--radius-bubble(-tail)`, `shape.controls` |
| **Tile tint palette** | FireTV tiles #1D3530 / #3A2C1C / #1E2742 / #33213E | `--tint-1…4`, derived from `--series-*` mixed into the surface |
| **Ambience** (`--home-*` in `home.css`: grid, halo, ring, grain, blend, glow, pill, chip…) | void, TV backdrop | promote to theme: `ambience: "none" \| "void" \| "orbit" \| "halo"` → `--ambience-*` |
| **Eyebrow case** | everywhere | `--eyebrow-case`, `--eyebrow-tracking` (today `headingCase` uppercases *all* headings) |
| **Terminal roles** | TUIKit: purple keywords, cyan services, selection fill `#1F2633`, done bars in **agent** green | `termui/theme.go`: add `Syntax`, `Service`, `Selection` roles; `kit/style.go` `Good` → `Agent` |

---

## 2. Component inventory

Columns: **Uses** names artboards and locations; **Props** are what a composer passes; **Adapts**
covers phone, TV and terminal (T). Live data is listed in §3.

### 2.1 Primitives (atoms, shared by everything)

| # | Component | Uses | Shows / variants / states | Props | Adapts | Status |
|---|---|---|---|---|---|---|
| P1 | **GlyphTile** | void orbits and `@` list, Messages pins and rows, Team rail and channel, Code switcher and project header, Wiki nav, TV pills, FireTV tiles | Two mono letters in a radius-0.3 square at 16/20/28/32/42/58/72px. Variants: `manager` (agentRing border), `workspace`, `new` (dashed +), `tinted` (tile palette). States: active (accent), corner badge slot. | `glyph`, `size`, `variant`, `tint?`, `badge?`, `status?` (corner StatusShape) | T: `◆ rx` | `partial`: `home.css`/`homeModel.ts` (void only); manager tile in `ds/signals.tsx` AgentMark (28px only) |
| P2 | **AgentMark / StatusShape / StatusBadge** | everywhere (Signals spec) | 4 levels × 6 statuses; badge = shape + word | `level`, `status`, `label?`, `detail?`, `size` | T: ◉◆●◦ / ·●○?✕✓ | `matches` (`ds/signals.tsx`, `catalogSignals.ts`, `termui/signals.go`). TV sizes (24–26) need the arc stroke to scale. |
| P3 | **LeadDot** (presence states) | AgentKit, void, lead, every byline | ready, listening, thinking, working, needs, asleep | `state`, `size` | T: ◉ + word | `matches` (`ds/presence.tsx`) `+cat`. It's a second vocabulary next to the signals statuses: document the mapping (working↔working, needs↔waiting, asleep↔idle). |
| P4 | **Chip** (source / mention / tag / status / PR) | Messages header, Team header, Code project header, Wiki byline, Notebook properties, palette | `source` (folder/file/service icon + health dot), `mention` (@lead), `tag` (pill), `thread` (status shape + name), `pr` (#97) | `kind`, `label`, `health?`, `status?`, `href?` | T: `[› ~/path]`, `@lead` | `SourceChip`, `AgentMention` `matches` `+cat`; tag/thread/pr chips `missing` |
| P5 | **CountBadge** | Messages pins, Team project rows, lead popup "1 waiting · 1 failed" | Amber count with a ping; dot-only; mixed counts | `count`, `tone: needs\|failed`, `ping` | T: `? 2` | `partial` (`lead.css` pill only) |
| P6 | **Kbd / KeyHint row** | void footer, palette footer, `@` header, search pill ⌘K, sheet "⌘⏎" | Mono 11, radius 6, a 1px border; a row of hints | `keys[]`, `label` | T: blue keys, muted labels | `restyle` (`ds/components.tsx` `Kbd` exists; no hint-row; the void/lead copies are local CSS) |
| P7 | **Button** (pill system) | everywhere | primary-**inverted** (fg bg, dark text), accent, ghost/outlined, amber-tint (needs), round icon (send/+/close), TV 72–76px | `variant`, `shape: pill\|rounded\|round`, `size`, `icon`, `shortcut` | TV: focus style; T: `[ label ]` | `partial` (`ds/components.tsx` `Button` has no inverted, pill or round shape) |
| P8 | **Avatar / PresenceStack** | Team header, Workspace header, void header, FireTV (`--you` ring) | lead (ring + glowing dot), helpers (hollow, overlapping −6px with a bg ring), you (initial in periwinkle), project tile as a member | `lead`, `helpers[]`, `you`, `projects[]?` | T: `◉ ◦◦ C` | `matches` (`ds/presence.tsx`) `+cat`; no project-tile member |
| P9 | **Eyebrow / SectionHeader** | every list and doc | uppercase 11–12, +0.06em, optional trailing count/action | `text`, `count?`, `action?` | T: dim caps | `matches` (catalog `Eyebrow`); needs `count`/`action` |
| P10 | **Surface** (material wrapper) | floating things | `glass`, `popover`, `card`, `scrim` | `material`, `radius`, `ring: lead?` | — | `partial` (`.material-*` exist; no popover/scrim; lead mint ring is local in `lead.css`) |
| P11 | **Motion loops** | everywhere | glow, ping, spin, blink, drift, breathe | — | reduce-motion off | `partial` (split across presence/signals/home CSS) |

### 2.2 Chrome and navigation

| # | Component | Uses | Shows / variants / states | Props | Interactions | Adapts | Status |
|---|---|---|---|---|---|---|---|
| N1 | **WorkspaceHeader** (top bar) | Workspace (glyph + name … presence), Code (project switcher ▾ + mono branch + presence + Run), Wiki (serif wordmark + centred search-or-ask pill + avatar), void (logo … grid button + avatars), TV (lockup "Living Room · on jarvis"), FireTV (avatar + text nav + search + settings) | slots: `leading` (glyph/wordmark/switcher), `center` (search-or-ask / tabs), `trailing` (presence, actions). Variants: `bar`, `wordmark`, `tv-lockup`, `tv-nav` | `title`, `glyph?`, `switcher?{items}`, `branch?`, `search?{placeholder, ask}`, `presence?`, `actions[]` | switcher menu, ⌘K on search | phone: large title in the nav bar; TV: lockup; T: kit top bar | `partial` (`shell/Workspace.tsx` app bar; `ds/hig.tsx` Toolbar is generic; TV `TVScreen` title/eyebrow only) |
| N2 | **Rail** (workspace rail / tool ribbon) | Team far left (68px, 42px tiles, dashed +), Notebook ribbon (52px, 40px icons, lead button at the bottom) | items as glyph tiles or icons; active = accent border + tint; optional lead button pinned at the bottom | `items[{id,label,glyph\|icon,action,active,badge}]`, `footer: lead?`, `canAdd` | navigate / openBlock | phone: tab bar; T: numbered tabs | `missing` |
| N3 | **Sidebar** (header + sections) | Messages (large title, compose, 38px search on surface2), MessagesPhone (32px title), Team (compact 18px title + inline compose; sections "Lead · all context", "Projects", "Threads"), Wiki nav (sections per project), Code "EXPLORER" | `SidebarHeader` (`large`/`compact`, actions, search), `SidebarSection` (eyebrow + rows: glyph/status, label, trailing count or amber dot, active) | `title`, `variant`, `actions[]`, `search?`, `sections[{title, items[]}]`, `region tint` | select, search filters | phone: NavigationStack root; T: list frame | `partial` (`ds/splitview.tsx` SplitPane header; `ds/hig.tsx` ListSection "sidebar" style + SearchField; no tinted region, glyph rows or amber dot) |
| N4 | **PinnedStrip** | Messages, MessagesPhone (4-col grid under search) | 58–60px avatars: the lead (circle, glowing dot), projects (squircle glyph), amber count badge with a ping, 12px names | `items[{kind: lead\|project\|thread, id, name, glyph, badge}]` | tap = filter / open lead | same at 60px; T: one row `◉ ◆rx² ◆hl` | `missing` |
| N5 | **TabStrip** (document tabs) | Code (40px, mono 12.5, 2px accent top bar, agent dot), Notebook (42px, bg change) | open files/notes; states: selected, dirty, agent-editing dot | `tabs[{id,label,dirty,agent?}]`, `active` | select, close, ⌘S | phone: a picker; T: `kit` Tabs | `restyle` (`blocks/ide.tsx` `.ide-tab` has the top bar and dirty dot; no agent dot; Document has a path bar, not tabs) |
| N6 | **StatusBar** | Code footer (agent state, branch, folder … Ln/Col, lang, breakpoint), Notebook footer (agent, backlinks, words, saved to), terminal status line | 28px mono 11.5 bar with left and right item groups | `left[]`, `right[]` items: `{kind: agent\|branch\|path\|text\|count, …}` or `source: "editor"\|"document"` | click items | phone: hidden; T: `kit/views.go` StatusLine | `missing` web (Document shows words in its own top bar); T `partial` (kit unused) |
| N7 | **AgentPath** (breadcrumb) | Messages header (● lead › ▢ r-x › ⟳ thread), terminal status line, Wiki breadcrumb | levels with marks, chevrons | `path[{level,label,status,href}]` or `thread: selected` (derived) | each crumb navigates | T: `● lead ◆ r-x › ● splitview` | `missing` |

### 2.3 Lists and collections

| # | Component | Uses | Shows / variants / states | Props | Interactions | Adapts | Status |
|---|---|---|---|---|---|---|---|
| L1 | **ThreadList** (one block, 4 densities) | Messages sidebar `rich` (42px tile + corner status, title, time, mono project line, 2-line preview, sub-agent indent 34px), MessagesPhone `flat` (full-bleed, bottom borders, `project · preview`), Team `dense` (glyph column, 34px), Code `cards` (radius-10 cards, agentRing on active, title 13/600 + sub-line) | states: running, needs, review, failed, sub, done; selected (accent-fill or tint per theme) | `filter`, `project`, `variant: rich\|flat\|dense\|cards`, `nest: subagents`, `preview: bool` | select → `/selection/thread` or `navigate /t/:id` | phone: `flat`; TV: shelf; T: glyph list | `restyle` (`blocks/threads.tsx` `ThreadList`: a generic List + 20px AgentMark; no tile, time, mono line, preview, indent or variants). `compact` exists. |
| L2 | **TreeList** (files / notes / pages) | Code explorer (mono 12.5, 28px rows, 12px indent; `M` changed, agent-editing dot, thread spinner, project-tile group headers), Notebook notes (sans, 30px, header `~/Notes` + new note), Wiki pages (grouped by project, 34px, active bold) | rows with chevrons; markers; group headers | `source: files\|notes\|docs`, `root?`, `group: project?`, `markers: git\|agents`, `variant: mono\|sans` | open → editor/document; ←/→ fold | phone: drill-down list; T: `blocks_ide.go` tree | `restyle` (`blocks/ide.tsx` `FileExplorer` + `ide.css`: no markers, groups or sans variant; has filter and refresh bars the designs don't show) |
| L3 | **AgentTree / Roster** | Signals hierarchy, TUIKit 21, Team "Lead · all context", Workspace helpers | ◉ › ◆ › ● › ◦ with right-aligned detail | `showFinished`, `root?` | select | T: `kit` AgentTree | `matches` (`blocks/tree.tsx` ThreadTree/AgentMap; `blocks_live.go`) |
| L4 | **OptionList** (popover list rows) | void `@` picker (glyph, name with match highlight, description, ↵), MessagesNew guest picker (40px, check, mono detail), palette rows, TUIKit Select/MultiSelect | header eyebrow + key hints, rows, empty state, "new …" dashed row | `items[{id,label,detail,glyph?,status?}]`, `query`, `selected`, `multi?`, `create?` | ↑↓ ↵ ⇥ esc, hover | phone: action sheet; T: `kit` Select/MultiSelect | `partial` (`shell/Home.tsx` has the `@` one; `ds/hig.tsx` Picker menu style; `Overlays.tsx` Anchored) |
| L5 | **SuggestionList** | void | scroll-linked pills, optional `@Workspace` tail | `ideas[{text, workspace?}]` | ↑↓ 1–9 ↵ | T: `kit/void.go` | `matches` (`Home.tsx`) `+cat` (void only, fine) |
| L6 | **Table** | TUIKit 09 (threads table), process monitor 15 | caps header, rule, selected row, status column | `columns[]`, `source: threads\|guests\|static`, `rows?`, `sort` | ↑↓ s ↵ | phone: list rows | web `missing`; T `partial` (`kit/lists.go` Table, unwired) |
| L7 | **Kanban** | TUIKit 13 | columns by status (tinted title + count), 2-line cards | `group: status\|project`, `filter`, `source: threads` | ←→↑↓ ↵ m | phone: segmented columns | web `missing`; T `partial` (`kit/lists.go` Kanban, unwired) |

### 2.4 Conversation

| # | Component | Uses | Shows / variants / states | Props | Interactions | Adapts | Status |
|---|---|---|---|---|---|---|---|
| M1 | **Conversation** (one block, two densities) | Messages `bubbles` (iMessage: 28px status avatar, mono author in agentText, surface2 agent bubble with tail, **solid accent** yours, day separator "**Today** 10:43 PM"), Team `channel` (Slack: 36px level avatar, bold name + mono role + time, 15px body, source chips, @mention pill, "●●○ 3 threads" button, highlighted row), Workspace/AgentKit `byline` (dot + "Your agent · Just now" over a bordered bubble), TUIChat (gutter `22:39 C you`, tool-call lines `✓ read path 6 files`) | inline parts: **ToolLine** (✓/⟳/? + verb + path + delta), **AttachmentCard**, **InlineDecision**, **WorkingLine** (spinner + `thread.step`), helper names in mint mono, sources under messages | `agent: lead\|thread/ID\|project/NAME\|selected`, `density: bubbles\|channel\|byline`, `showTools`, `widgets` | 1–9/0 for the inline decision, links open threads | phone: bubbles; T: `kit/chat.go` | `restyle` (`blocks/threads.tsx` Chat: your bubble uses the soft accent; agent messages are unbubbled with a sparkle and "Agent"; no tail, status avatar, author, day separator or sources; the decision is pinned outside the stream (`.chat-decision`); a generic Spinner instead of `thread.step`). `LeadChat` (`blocks/history.tsx`, crown icon and hint) and `AgentSession` (`blocks/session.tsx`) share it. T: the catalog Chat/AgentSession (`blocks_content.go`, `blocks_session.go`) **don't use `kit.Chat`**. |
| M2 | **Composer** | void hero (radius 28, glass, workspace chip), Messages pill (+ attach, 42px pill, round accent send), Team boxed (48px + toolbar: attach, @, square send), Team inspector inline (44px, muted send), Code ask pill (glowing dot, "Ask r-x, or @ a thread"), lead popup compact (40px), Workspace panel (radius 24, solid) | states: empty, typing (send turns accent), chip set, sending | `variant: hero\|pill\|boxed\|inline\|compact`, `placeholder`, `target` (lead/thread/project), `attach`, `mention`, `chip?` | ↵ send, ⇧↵ newline, @ autocomplete (→ L4), ⌫ removes chip | phone: pill pinned above keyboard; T: `kit` Composer box | hero `matches` (`Home.tsx`); others `restyle` (`shell.css .chat-composer` multiline TextField + Send) |
| M3 | **ConversationHeader** | Messages (centred AgentPath + source chips `~/Developer/r-x` ●, `github · PR #97`, `feat/splitview · guest vm-3`, `opus · $0.31` + info), Team channel header (30px tile, `# r-x`, chips incl. `linear` amber, PresenceStack), Code project header (tile, name, chips with health), Team inspector header (spinner, title, mono `thread · r-x · working`, close), Workspace lead panel header (avatar, "Lead", mint "working") | variants: `centered`, `channel`, `project`, `inspector` | `subject: thread\|project\|lead (selected)`, `sources: auto\|[]`, `presence`, `actions[]` | info → overlay, close | phone: nav bar title + chips scroll; T: frame title + status line | `partial` (`threads.tsx .chat-head`: title, status badge, cost, Stop; SourceChip/PresenceStack exist but aren't used) |
| M4 | **AttachmentCard** | Messages (PR card, radius 18, max 360: icon tile, title, subtitle, footer "Stacked on #96 … Open"), Notebook PR chip | kinds: pr, file, link, run | `kind`, `title`, `subtitle`, `footer`, `href` | open | T: boxed 3-line | `restyle` (`blocks/threadui.tsx` PullRequestBlock, AgentLinkBlock) |
| M5 | **ThreadInspector** | Team right (340px): header, "Started by r-x: …", Plan, latest message, reply | sections toggle | `thread: selected\|ID`, `sections: [plan, latest, reply, details]` | reply sends | phone: sheet; T: side frame | `partial` (`threads.tsx` ThreadInfo is a key/value table + prompt) |
| M6 | **Checklist / Plan** | Team inspector Plan (done ✓ mint / active spinner bold / pending hollow), Workspace "Before we ship", Notebook tasks with "splitview is drafting" chip | rows with state, optional owner chip and inline decision | `source: plan\|markdown`, `items?[{label,state,owner?}]` | toggle (markdown) | T: `[x]` / `⠋` | `missing` (no plan data; `md.tsx` has **no task-list support**) |
| M7 | **StatusPill** (floating lead status) | void above the prompt, Workspace bottom centre, Team "Working / tvOS focus states", AgentKit | dot state + title + caption, glass | `agent: lead\|thread`, `caption?` (default the agent's step) | open lead | T: `◉ Your agent · Awake · …` | `matches` (`ds/presence.tsx` StatusPill) `+cat` |

### 2.5 Documents and code

| # | Component | Uses | Shows / variants / states | Props | Interactions | Adapts | Status |
|---|---|---|---|---|---|---|---|
| D1 | **Document** (read) | Wiki main (breadcrumb, Newsreader 48 title, "Maintained by" byline + project chip + editing thread, file/git chips, 18px lead paragraph, serif h2, bordered table r14, code block with line numbers, tile grid, **agent highlight** on changed text), Workspace (source chip path, 36 title, "Drafted by Your agent · reviewed by you", eyebrow sections, live highlight + caret + lead cursor "writing", helper cursor), TUIKit 24 (footer "maintained by ◆ r-x path") | parts: **PageHeader** (crumb, title, byline, chips), body, AgentHighlight, AgentCursor overlay | `path`, `thread`, `mode: read`, `outline`, `header: auto\|none`, `measure` | links, outline jump | phone: single column, outline in a sheet; T: `blocks_doc.go` | `restyle` (`blocks/doc.tsx`/`doc.css`: title far smaller; no byline, chips or highlight; **`md.tsx` has no tables or task lists** although `catalogDocs.ts` advertises tables; no line-numbered code) |
| D2 | **Document** (write) | Notebook (Source Serif 19/1.7 rendered editing, properties card, styled links #8CC2FF, inline `@lead` chip, checklist with thread chip, agent note callout with PR chip, **ghost-text completion** "Tab to accept · Esc") | states: editing, saved, agent suggesting | `mode: write`, `font: reading`, `assist: ghost?` | ⌘S, Tab accept, Esc dismiss | T: CodeEditor editor | `restyle` (a plain sans textarea with Preview) |
| D3 | **Outline** (On this page) | Wiki right (uppercase header, 14px links, current in full fg), Notebook | tracks the current section | `source: document`, `position: side\|sheet` | jump | phone: sheet; T: list | `restyle` (inside Document as `.doc-outline`, ≥900px only, no scroll-spy). Split it into its own block. |
| D4 | **PropertiesCard** | Notebook (project, tags as pills, agents with permissions, file chip) | key/value with chips | `source: frontmatter`, `fields?` | edit tags | T: KeyValue | `missing` (`KeyValue` exists, but not chip-aware) |
| D5 | **SuggestedEdit** | Wiki "r-x suggests an edit" (agentRing card: who/thread, reason, inline diff with struck old and agentSoft new, Write to file / Dismiss, consequence note) | a Decision variant with a diff body | `suggestion` (live from a thread decision with a diff payload) or static `path, before, after` | write / dismiss (1/0) | T: kit Diff + decision options | `missing` (compose from `ds/signals.tsx` DecisionCard + `blocks/threadui.tsx` DiffView) |
| D6 | **CodeEditor** (with agent presence) | Code main (44px gutter, 3px agent change marker + agentLine wash, blinking agent caret, cursor "splitview · editing", themed syntax) | states: agent editing, dirty, read-only | `path`, `thread`, `presence: true` | i/⌘S | T: `blocks_ide.go` | `restyle` (`blocks/ide-editor.ts`: no themeable syntax, markers or remote cursor; `AgentCursor` exists unwired) |
| D7 | **Terminal / RunLog** | Code bottom (header "Terminal · ● splitview · zsh"; body prompt, ✓ lines with muted context, spinner on running step) | `shell` (live pty) or `run` (structured steps from tool output) | `target`, `variant: shell\|run`, `thread` | ctrl+] | T: pty / kit Progress | shell `restyle` (`blocks/ide.tsx` Terminal: no owner header); run `missing` |
| D8 | **DiffView** | Wiki suggestion, TUIKit 07 (side-by-side, ]c [c) | unified / split | `thread`, `path?`, `mode` | hunk nav | phone: unified | web `partial` (`threadui.tsx` DiffView, inline in chat only, no block); T `partial` (`kit/views.go` Diff) |
| D9 | **Backlinks / LocalGraph** | Notebook right (lead dot halo, project tiles, "this note" in accent, grey notes, edges; backlink cards with agent attribution and 2-line snippet) | — | `path` | open note | T: list | `missing` (no link index; `AgentMap` is a different graph). Defer until there's data. |
| D10 | **LogStream** | TUIKit 11 (filter chips, "following ● live", time/level/source/text) | — | `source: thread\|host`, `levels` | follow, filter | phone: same | web `missing`; T `partial` (`kit/views.go` Logs) |

### 2.6 The system layer and overlays

| # | Component | Uses | Shows / variants / states | Props | Interactions | Adapts | Status |
|---|---|---|---|---|---|---|---|
| S1 | **Void** (home) | Main, Light, Autocomplete, TUIVoid(Compact) | backdrop, header, StatusPill, hero Composer + `@` OptionList, SuggestionList, needs notices, key hints | — (shell, not a block) | @, ↑↓, 1–9, ↵ | T: `kit/void.go` | `matches` (`shell/Home.tsx`, `home.css`, `homeModel.ts`; T `kit/void.go`). The `--home-*` tokens are outside the theme. |
| S2 | **LeadCorner** (hot corner, light leak, toast, popup, needs pill, host/version/undo footer) | Lead, LeadOpen, every example | — | — | 150ms dwell, ⌘K, esc | phone: 56px corner button → bottom sheet; **TV: lead bar** (420×76 "● Your agent · 1 waiting · 1 failed", opens palette at 1.5×) | `matches` (`shell/LeadCorner.tsx`, `leadModel.ts` constants match); **TV bar `missing`** (`LeadCorner.tsx:132` returns null on TV) |
| S3 | **Palette** (⌘K) | Lead open (680px over a blurred scrim; sections: Ask your agent: …, From your sources (files/folders/services + path + action), Your agent (last message), Go to (void + workspaces, "you're here", ⌘⇧H), Needs you; footer hints), TUIKit 04 | — | — | type, ↑↓, ↵ ask/open, ⌃↵ ask lead | TV: 1.5×; phone: sheet; T: `kit` Palette | `restyle`/`partial` (`shell/CommandBar.tsx` is a generic command list: no source search, lead message, needs, void entry or footer). T: `ctrl+k` opens needs, not the palette. |
| S4 | **Decision** (one block, variants) | Signals card, lead popup (amber border, "Decision · rox-macos manager · 3d", numbered pills (1 primary), mono footer "nothing merges"), Messages inline in the stream, Workspace inline **row** (amber tint, pulsing dot, "Approve"), TUIKit 16 **permission** (requester, tool, args, risk; 1 once / 2 always / 0 deny), TV "Decide now" | `card`, `inline` (in conversation), `row`, `permission`, `tv` | `thread: selected\|next\|ID` or static `question, options` | 1–9, 0 | phone: sheet; T: `signals.go` | card `matches` (`ds/signals.tsx`, `blocks/signals.tsx`, `termui/signals.go`); row/permission/tv `missing`; terminal spacing and selected option 1 slightly off |
| S5 | **Notification / Toast** | AgentKit and Workspace large notification (glass, byline, 18–20px headline), corner toast (Lead), Routes toast (status dot), TUIKit 19 (box with action keys m/o/esc, 6s) | `toast`, `notification` (large), with actions | `from`, `title`, `body?`, `status?`, `actions[]`, `ttl` | click opens, action keys | phone: top banner; T: box at bottom right | corner toast `matches`; `AgentNote` compact only; route toast `restyle` (`Overlays.tsx`/`shell.css`: icon + title banner); T `partial` (`m.flash` one-liner; `kit` Toast unwired) |
| S6 | **Overlay frames**: Dialog, Sheet, Popover, Drawer, Menu | MessagesNew (580px sheet, radius 20, top 10vh, blurred scrim, mono route tag "Messages /new · sheet", round close, title + subtitle, footer "/new · linkable" + Cancel + "Start thread ⌘⏎"), popover (radius 14, items 9), Routes grid (`#22222A` surface, `#3A3A42` border) | per Routes: phone sheet/action-sheet; T: box/full/inline/side | `title`, `subtitle`, `routeTag`, `footer{hint, secondary, primary{label, shortcut}}` | esc, ⌘⏎ | as listed | `restyle` (`shell/Overlays.tsx`, `ds/hig.tsx` Sheet: no blurred scrim, radius 20, footer bar, subtitle or route tag; behaviour `matches`) |
| S7 | **Form** (labelled rows) | MessagesNew NewThread (110px label column: Project picker with tile + "· manager will own it", textarea, Model segmented opus/sonnet/codex, Guest dropdown → OptionList, Race checkbox "2 sub-agents + critic", Branch read-only mono), TUIKit 23 (connect service), 02 Wizard | `rows`, `wizard` | `fields[{label, kind, bind, options}]`, `actions` | ⇥, ⌘⏎ | phone: stacked labels; T: `kit` Form/Wizard | `partial` (`threads.tsx` NewThread: project + prompt only; HIG controls exist; no form-row layout); T unwired |
| S8 | **Backdrop** (route layer) | void orbits/halo/grid/grain, TV (1300px halo following focus status, 900px orbit ring with an agent dot, 540px dashed ring, bottom fade), FireTV hero orbit art | `orbit`, `halo`, `grid`, `fade`, `none`; tone `agent\|needs\|calm\|focus` | `kind`, `tone`, `follow: focus?` | — | reduce motion: static; T: void rings only | `missing` as a block (`RouteView.tsx` has `.route-backdrop`; the art lives in `home.css`; `--backdrop-orbit` is only a token) |
| S9 | **Help overlay** | TUIKit 20 (keys box, 4 groups in 2 columns); footers say "? keys" | — | `groups?` (default from the active blocks) | `?` | web: dialog | `missing` (T `kit` Help exists, no `?` key) |

### 2.7 Metrics and health

| # | Component | Uses | Status |
|---|---|---|---|
| K1 | **StatTile / Metric** (caps label, toned value, sub-line, sparkline) | TUIKit 03, TUIChat health, TV stat tiles | `matches` (catalog Metric, Pulse, TVStatTile); T `kit` Dashboard unused by blocks (style differs) |
| K2 | **Bars / Meter / Sparkline / Heatmap** | TUIKit 03/12/25, TUIChat health (per-project bars, cpu sparkline, tokens %) | `matches` web (`ds/charts.tsx`, Chart, ActivityChart, ProjectActivity); T `restyle` (`blocks_insights.go` doesn't use `kit` Bars/Heatmap/Progress) |
| K3 | **HealthPanel** (tests, PRs, needs you, cpu, mem, tokens %, by project) | TUIChat right column | `partial` (Pulse/Fleet/Usage cover pieces; T `kit/lead.go` has it for the lead chat only) |
| K4 | **ProcessMonitor** (PID/agent/project/state/cpu/mem/tok/s/tool) | TUIKit 15 | `partial` (HostMonitor has guests, not per-agent procs; T `kit` Top unwired) |
| K5 | **SourcesPanel** (folders ▸ / services › with watching/connected/sign-in/unreachable) | TUIChat, TUIKit 26, palette "From your sources", chip health everywhere | web `missing`; T `matches` in the lead chat only; **no data source for health** |

### 2.8 TV (10-foot)

| # | Component | Uses | Status |
|---|---|---|---|
| T1 | **TVScreen + focus engine**, `focusStyle: lift \| ring` | TV (lift 1.1 + −8px + sheen), FireTV (5px white ring, 1.05) | movement `matches` (`ds/tv.tsx`, `tvModel.ts`); **ring style `missing`**; lift values differ (no translate) |
| T2 | **TVTabBar**, `style: glass \| bar` | TV glass pill (64px tabs), FireTV nav bar (avatar with `--you` ring, text tabs with an accent current-dot, search, settings) | glass `matches` (68px in code); bar `missing` |
| T3 | **TVHero**, `variant: focus \| banner` | TV (follows focus: glyph tile, mono eyebrow, 84px title, status shape + word + line, description, status-dependent primary "Open thread / Decide now / Open project" + "Ask your agent", halo tinted by status), FireTV banner (accent eyebrow "From your lead agent · on jarvis", "Tonight's brief", Listen with waveform, Review the 2, pager dots, orbit art) | `partial` (`ds/tv.tsx` TVHero is a static eyebrow/title/summary card) |
| T4 | **TVCard `style: agent`** | TV 420×236 (glyph + mono project · status shape; title 30/700; activity line; 5px edge progress), FireTV 400×225 | `restyle` (`TVCard`: icon on a tone gradient; status is tone color + text, which breaks "never color alone") |
| T5 | **ProjectPill / ProjectTile** (`TVCard style: project-pill \| project-tile`, + create tile) | TV pills (72px, 44px tile, needs dot cut-out), FireTV tiles 300×168 (tint palette, 72px glyph, corner status, "New project") | `missing` (no `source: projects` shelf) |
| T6 | **Section caption** (follows focus) | FireTV "Your projects — Each tile is a project agent" | `partial` (`TVShelf`/`TVSection` take `title` only) |
| T7 | **VoiceHint** | TV/FireTV bottom right ("Hold to talk to your agent") | `missing` (no voice input) |

### 2.9 Terminal-only notes

`termui/kit` already renders every TUIKit card with goldens that match. The gap is **wiring**:
only `tuinext/void.go` uses the kit. Catalog blocks draw through `register(...)` in
`termui/blocks_*.go`, in a separate, simpler style. The kit components with no catalog block on
web *or* terminal are: Table, Kanban, Diff, Logs, Wizard, Form, Permission, MultiSelect,
Toast-box, Help, Palette, ProcessMonitor, StatusLine and Sources.

The kit pieces to adopt in existing blocks:
- Chat/AgentSession → `kit.Chat`
- Markdown → `kit` Markdown footer
- Progress → multi-row
- Tabs → one style
- Split panes → square shared borders, `ctrl+w`

Every web catalog block has a terminal renderer, some degraded: for example TVHero → Heading,
Collection → Grid, Sheet → Stack.

---

## 3. Example compositions

How to read the trees: `Block(props)` is a library component. `←` names the live data that feeds
it. **∅** means no data source exists today.

Live sources today:
- `Thread` (`web/src/app/api.ts`): id, title, status, project, parent, guest, repo, branch, cost, updated, prompt, depth, step.
- Projects.
- Guests and host overview.
- Conversations.
- The thread decision API.
- Thread-workspace files.
- Workspace versions and undo.
- Recap.
- Turns and spend charts.

### 3.1 The void (Main / Light / Autocomplete; TUIVoid)
```
Void (shell)                                   theme: void dark | light
├ Backdrop(orbit, tone agent)                  ← workspaces (glyphs), working threads as dots
├ WorkspaceHeader(void: logo · grid · PresenceStack)  ← lead state, account
├ StatusPill(lead)                             ← lead state + "watching 3 folders, 4 services" (folders/services count ∅)
├ Composer(hero, chip) + OptionList(@ workspaces)     ← workspaces
├ SuggestionList                               ← homeModel ideas (threads waiting/failed first)
├ Notices: Decision(row) ×n, failed            ← threads waiting/failed
└ KeyHint row
LeadCorner (global)
```
Already built in this shape. Remaining work: promote `--home-*` to the theme and reuse Backdrop
for TV.

### 3.2 Workspace "Release Room"
```
Workspace(theme void)
├ WorkspaceHeader(bar: GlyphTile "RR" + name · PresenceStack(lead, helpers, you))
│                                              ← workspace def; helpers = lead's live sub-agents
├ SplitView
│ ├ content (measure 720)
│ │ ├ Notification(large, top-right)            ← lead's latest event (∅ structured events; use last lead message)
│ │ ├ Document(read, header: chips + byline)    ← file via files API; byline/authorship ∅; live-edit ranges & cursors ∅
│ │ │   └ Checklist(markdown) + Decision(row)   ← markdown tasks; decision ← waiting thread
│ │ └ StatusPill(lead, floating bottom)          ← lead state + step
│ └ inspector: ConversationHeader(inspector, lead) + Conversation(lead, byline) + Composer(panel)
│                                              ← lead thread; per-message sources ∅
LeadCorner
```

### 3.3 Messages (daylight), MessagesNew, MessagesPhone
```
Workspace(theme daylight, selection: fill) — routes /, /t/:thread, /t/:thread/files, /t/:thread/info (dialog), /new (sheet)
└ SplitView
  ├ sidebar (region: sidebar #F5F5F7)
  │ ├ Sidebar header(large "Messages", actions [compose → /new, filters], search)
  │ ├ PinnedStrip([lead, …projects])           ← projects; badge = count of waiting threads per project (derivable)
  │ └ ThreadList(rich, nest subagents)          ← threads; preview (last message) ∅ on Thread; unread ∅
  └ content
    ├ ConversationHeader(centered: AgentPath + chips + info → /t/:thread/info)
    │                                           ← thread project/branch/guest/cost; model ∅; connector health ∅
    └ Conversation(selected, bubbles)            ← conversation; AttachmentCard ← PR/link tool results; Decision(inline) ← decision; WorkingLine ← thread.step
      └ Composer(pill, attach)
/new → Sheet(title "New thread", routeTag, footer ⌘⏎) > Form(rows):
        Project picker ← projects · prompt · Model SegmentedControl (createThread accepts model) ·
        Guest OptionList (popover) ∅ guest sizes · Race toggle ∅ API · Branch preview ∅
```
**MessagesPhone** is the same spec at the compact size class:
- The SplitView stacks (`stackBelow`).
- Sidebar header (large 32).
- PinnedStrip (60px).
- ThreadList(`flat`).
- LeadCorner in phone mode (the floating button).

This needs **no separate design**, only the `flat` variant being picked automatically when compact.

### 3.4 Team (dusk)
```
Workspace(theme dusk + sidebar region dark #17182B, rail #0F1020; selection: tint)
├ Rail(items = workspaces as GlyphTiles, canAdd)  ← workspaces
├ SplitView
│ ├ sidebar (region dark)
│ │ ├ Sidebar header(compact "Team", compose)
│ │ ├ SidebarSection: Lead row "Lead · all context"            ← lead
│ │ ├ SidebarSection "Projects": GlyphTile + name + CountBadge  ← projects + waiting rollup
│ │ └ ThreadList(dense)                                          ← threads
│ ├ content
│ │ ├ ConversationHeader(channel: tile, "# r-x", chips, PresenceStack) ← project; sources/health ∅
│ │ ├ Conversation(project/r-x, channel)  ← ∅ there is no project-level channel; closest is the
│ │ │     project manager's session (agent: "project/NAME"), which AgentSession already supports
│ │ └ Composer(boxed, attach, @mention)
│ └ inspector: ThreadInspector(selected: header, started-by, Checklist(plan), latest, Composer(inline))
│                                              ← thread, prompt, parent, conversation; plan ∅ (only thread.step)
LeadCorner
```

### 3.5 Code (graphite)
```
Workspace(theme graphite + chrome #131417, syntax palette)
├ WorkspaceHeader(bar: project switcher · branch · PresenceStack · Button "Run")  ← projects, thread branch, lead+threads
├ layout row [18 | 56 | 26]
│ ├ TreeList(files, markers: git+agents, group: project)   ← thread files; git status ∅; agent-editing ∅
│ ├ column
│ │ ├ TabStrip + CodeEditor(presence)                       ← files; edited lines & agent cursor ∅ (derivable from thread diff)
│ │ └ Terminal(shell | run, owner header)                   ← pty; run steps ← tool output (not wired)
│ └ column
│   ├ ConversationHeader(project: tile, name, chips)        ← project; source health ∅
│   ├ ThreadList(cards, project)                            ← threads
│   ├ Conversation(selected, byline) — last message only     ← conversation
│   └ Composer(pill "Ask r-x, or @ a thread")               ← project manager / lead
└ StatusBar(agent · branch · folder … Ln/Col · lang · breakpoint)  ← threads, editor, size class
LeadCorner(toast "SplitView passed at all four breakpoints.")
```

### 3.6 Wiki (paper)
```
Workspace(theme paper, fonts.display Newsreader, measure 720)
├ WorkspaceHeader(wordmark "Wiki", search-or-ask pill ⌘K, avatar)
└ SplitView
  ├ sidebar: TreeList(docs, group: project, sans)   ← ∅ cross-project docs index (today: one thread's files)
  ├ content: Document(read, header: crumb + byline + chips)
  │          ├ SuggestedEdit                          ← ∅ (would be a thread decision carrying a diff)
  │          └ (tables, code with line numbers)       ← md.tsx gaps
  └ inspector: Outline + AskCard(Composer compact scoped to page)  ← docModel outline; lead
```

### 3.7 Notebook (ink)
```
Workspace(theme ink + ribbon region, fonts.reading Source Serif, link color)
├ Rail(ribbon: Files, Search, Graph, Daily · lead button)
└ SplitView
  ├ sidebar: TreeList(notes, sans, root ~/Notes)     ← ∅ host folders (FileExplorer reads a thread workspace only)
  ├ content: TabStrip + Document(write, reading font, assist: ghost)
  │          ├ PropertiesCard                         ← frontmatter
  │          ├ Checklist + Chip(thread status)        ← threads
  │          └ AgentNote callout + Chip(pr)           ← ∅ annotation store; ghost text ∅ completion stream
  ├ inspector (tabs): LocalGraph · Backlinks          ← ∅ link index
  └ StatusBar(agent · backlinks · words · saved to)   ← docModel words
```

### 3.8 TV — Living Room (cinema)
```
TVScreen(focusStyle lift)
├ Backdrop(orbit + halo, follow: focus status) + fade
├ header: lockup("Living Room · on jarvis") · TVTabBar(glass) · LeadCorner TV bar  ← host name; lead + waiting/failed
├ TVHero(focus)                                   ← focused thread/project: title, status, project live; activity line ≈ step; description ∅
├ TVShelf(threads, card: agent)                    ← threads; progress ∅
├ TVShelf(projects, card: project-pill)            ← projects + waiting rollup (needs source: projects)
└ VoiceHint                                        ← ∅ voice
```

### 3.9 TV — Den (FireTV, ember)
```
TVScreen(focusStyle ring)
├ header: TVTabBar(bar: avatar you, Home/Threads/Library, search, settings) · Lead TV bar
├ TVHero(banner: eyebrow, "Tonight's brief", Listen + Review, pager, orbit art)
│                                   ← brief text ≈ recapModel; counts ← threads; TTS ∅; several briefs ∅
├ TVSection(title + caption follow-focus) > TVShelf(projects, card: project-tile, tint palette, create)
├ TVSection(caption) > TVShelf(threads, card: agent compact)   ← threads
└ VoiceHint
```

### 3.10 Terminal lead chat (TUIChat / TUICompact)
```
kit.Lead (tuinext/void.go)                       — built
├ top bar: rux · workspace tabs · lead presence · host vN
├ Conversation(lead) with ToolLines, chips, Decision(inline, one row wide)
├ Composer("you")
└ wide ≥150 cols: ThreadList(dense) · HealthPanel · SourcesPanel   (compact: 2 inline thread lines, no side column)
```
Already composed in the kit. The library work is to let a **workspace** do the same with
catalog blocks: Conversation → `kit.Chat`, plus HealthPanel and SourcesPanel blocks.

### 3.11 Data with no source today

These are blocked on server or API work, not UI. Build each component with a static or empty
state for its part.

| Data | Components that need it | Note |
|---|---|---|
| Thread preview (last message), unread, model | ThreadList rich/flat, ConversationHeader | add to the threads API |
| Project rollup (waiting/working counts per project) | PinnedStrip, SidebarSection badges, TV pills and tiles | derivable client-side from threads; put in one hook |
| Source / connector health (folders, services) | SourceChip health, SourcesPanel, palette "From your sources", StatusPill caption | lead's watched folders and connectors |
| Plan steps | Checklist(plan), ThreadInspector | only `thread.step` today |
| Project channel feed | Team Conversation(channel) | use the manager's session meanwhile |
| Agent edit presence (ranges, cursors, who wrote what), git status per file | CodeEditor presence, TreeList markers, Document highlight and cursors, TabStrip agent dot | partly derivable from the thread diff |
| Cross-project docs index, host notes folders, link graph and backlinks | Wiki TreeList, Notebook tree, Backlinks/LocalGraph | files API is per thread workspace |
| Document annotations and edit suggestions, inline completions | SuggestedEdit, AgentNote callout, ghost text | would ride on decisions |
| Guest sizes, race option, branch preview | NewThread Form | `createThread` takes `model` only |
| Lead brief (several), TTS, voice | FireTV banner, VoiceHint | recap model is the closest |

---

## 4. Work breakdown

The pattern for each catalog group:
- ds component(s)
- `web/src/render/catalog<Group>.ts`
- the registry entries
- `internal/rux/next_validate_<group>.go`
- `internal/rux/termui/blocks_<group>.go`, which should call `termui/kit` renderers where a twin exists

Today `catalog.ts`, `registry.tsx` and `next_validate.go` are shared choke points, and
`blocks/threads.tsx` mixes the list, the chat and the forms. Step 0 removes those overlaps.

### Step 0 — primitives first (small; one agent, must land before the rest)

1. **Tokens** (`ds/theme.ts`, `ds/signalTokens.ts`, `ds/presets.ts`, `presets.test.ts`). Add these from §1.10:
   - region tokens (`colors.sidebar`, `colors.chrome`, `colors.rail` → `--sidebar-*`, `--chrome*`)
   - `selection`
   - `focus` / `tvFocus`
   - `colors.syntax` → `--syn-*`
   - `colors.link` → `--link-line`
   - `--agent-ink`, `--agent-ring`, `--agent-line`
   - `fonts.reading`, `type.measure`
   - `--scrim(-blur)`, `--radius-pill`, `--radius-bubble(-tail)`, `--tint-1…4`
   - `--eyebrow-*`
   - the `--home-*` ambience tokens

   Then fill the seven presets, including dusk's dark sidebar. `workspaceTheme.tsx` `ThemedArea` gets `data-region`.
2. **Atoms** (new `web/src/ds/atoms.tsx` + `atoms.css`, new `web/src/ds/motion.css`):
   - GlyphTile, CountBadge, Chip (tag/thread/pr, wrapping the existing SourceChip/AgentMention), KeyHint row, Surface (glass/popover/scrim)
   - the `Button` shape/variant additions in `ds/components.tsx`
   - the shared keyframes (glow, ping, spin, blink, drift)
3. **Seams**:
   - Split `blocks/threads.tsx` into `blocks/threadList.tsx` (ThreadList, sortByActivity, useSelectedThread), `blocks/conversation.tsx` (Chat, ThreadInfo) and `blocks/newThread.tsx`, re-exported from `threads.tsx`.
   - Make `catalog.ts` and `registry.tsx` spread per-group files (`catalogNav.ts`, `catalogConversation.ts`, `catalogData.ts`, `catalogSystem.ts` + `registry<Group>.tsx`), each empty at first.
   - Give `next_validate.go` a hook list so each `next_validate_<group>.go` registers itself.
   - Add a `useProjectRollup()` hook (`web/src/app/rollup.ts`) and its Go twin (`termui/rollup.go`).
4. **Terminal roles**: `termui/theme.go` gains Syntax, Service and Selection roles; `kit/style.go` makes `Good` use Agent.

Guide: about 1 day. After this, the streams below touch disjoint files. `guide.json` and
`internal/rux/web/next` are build outputs: regenerate them once after merging, never in a stream.

### The streams (parallel)

| Stream | Builds (inventory ids) | Owns these files | Depends on |
|---|---|---|---|
| **A. Conversation** | M1 Conversation (bubbles/channel/byline, ToolLine, WorkingLine, inline Decision, sources), M2 Composer variants, M3 ConversationHeader, M4 AttachmentCard, M5 ThreadInspector, M6 Checklist, M7 StatusPill as a block. Restyle LeadChat and AgentSession onto it. | `blocks/conversation.tsx` + new `conversation.css` (move the chat rules out of `shell/shell.css`), `blocks/threadui.tsx/.css`, `blocks/history.tsx` (LeadChat only), `blocks/session.tsx`, `catalogConversation.ts`, `registryConversation.tsx`, `next_validate_conversation.go`, `termui/blocks_content.go` (Chat), `termui/blocks_session.go` → `kit/chat.go` | Step 0 atoms; S4 Decision `inline` variant is **owned by D**: A renders `<DecisionCard variant="inline">` once D lands (until then, `card`) |
| **B. Navigation and lists** | N1 WorkspaceHeader, N2 Rail, N3 Sidebar/Section, N4 PinnedStrip, N5 TabStrip, N6 StatusBar, N7 AgentPath, L1 ThreadList variants, L2 TreeList (FileExplorer markers, groups, sans; notes/docs sources stubbed), L4 OptionList | `blocks/threadList.tsx`, new `blocks/nav.tsx` + `nav.css`, `blocks/ide.tsx` **FileExplorer and tab strip only** (moved to `blocks/files.tsx`), `ds/splitview.tsx/.css` (header slots), `catalogNav.ts`, `registryNav.tsx`, `next_validate_nav.go`, `termui/blocks_live.go` (ThreadList), new `termui/blocks_nav.go` (kit Tabs, StatusLine) | Step 0 tokens (sidebar region, selection), rollup hook |
| **C. Documents and code** | D1/D2 Document read/write (PageHeader, byline, highlight, reading font, ghost-text stub), D3 Outline block, D4 PropertiesCard, D5 SuggestedEdit, D6 CodeEditor presence + `--syn-*`, D7 Terminal owner header + RunLog; `md.tsx` tables + task lists + numbered code | `blocks/doc.tsx/.css`, `docModel.ts`, `blocks/md.tsx`, `blocks/ide.tsx` (CodeEditor, Terminal), `ide-editor.ts`, `ide-term.ts`, `ide.css`, `catalogDocs.ts`, `next_validate_doc.go`, `termui/blocks_doc.go`, `termui/blocks_ide.go` (editor/terminal; kit Markdown footer) | Step 0 tokens (syntax, reading, measure, link); D5 uses D's Decision variant API (`body` slot) |
| **D. System layer and overlays** | S3 Palette (sections, sources, needs, void, footer), S4 Decision variants (inline/row/permission/tv), S5 Notification/Toast with status and actions, S6 overlay frames (scrim, radius, route tag, footer bar), S7 Form rows + NewThread form, S8 Backdrop block, S9 Help; presence blocks in the catalog (PresenceStack, SourceChip, AgentCursor) | `shell/CommandBar.tsx`, `shell/Overlays.tsx`, `shell/routes.css`, `shell/LeadCorner.tsx` + `lead.css` (non-TV), `shell/Home.tsx`/`home.css` (move art into Backdrop), `ds/signals.tsx/.css`, `ds/presence.tsx/.css`, `blocks/signals.tsx`, `blocks/newThread.tsx`, `ds/hig.tsx` Sheet, `catalogSignals.ts`, `catalogSystem.ts`, `registrySystem.tsx`, `next_validate_signals.go`, `next_validate_system.go`, `termui/signals.go`, `termui/routes.go`, `cmd/.../tuinext` palette/help/toast wiring (`ctrl+k`, `?`) | Step 0 atoms and scrim; publishes the Decision `variant` API early (day 1) for A and C |
| **E. TV** | T1 focusStyle ring + lift values, T2 TVTabBar bar, T3 TVHero focus/banner, T4 TVCard agent, T5 project pill/tile + create + `source: projects`, T6 captions, T7 VoiceHint, S2 Lead TV bar (`LeadTVBar` in `ds/tv.tsx`; a one-line render switch in `LeadCorner.tsx`, coordinated with D) | `ds/tv.tsx`, `ds/tv.css`, `ds/tvModel.ts`, `blocks/tv.tsx`, `catalogTv.ts`, `next_validate_tv.go`, `termui/blocks_tv.go` | Step 0 (tvFocus, tints, rollup hook); Backdrop from D (falls back to the static `.route-backdrop` until then) |
| **F. Data views** (web + terminal twins of the kit) | L6 Table, L7 Kanban, D8 DiffView block, D10 LogStream, K3 HealthPanel, K4 ProcessMonitor, K5 SourcesPanel (static or empty until there's data); terminal: Progress multi-row, Heatmap and Bars via kit in `blocks_insights.go` | new `blocks/data.tsx` + `data.css`, `catalogData.ts`, `registryData.tsx`, `next_validate_data.go`, new `termui/blocks_data.go`, `termui/blocks_insights.go`, `blocks/insights.tsx` (styling only) | Step 0 seams; DiffView extracted from `threadui.tsx` by **A** (A exports it; F wraps it as a block) |

The six streams are similar in size: A, B and C are the larger ones; D is broad but shallow; E and
F are self-contained.

### Cross-stream dependencies and order

- **Step 0 must land first**: tokens, atoms, file seams, catalog/registry/validator hooks and the rollup hook. Everything else imports from it.
- **D publishes the `DecisionCard` variant/slot API on day one** (types only), so that A's inline decision and C's SuggestedEdit can build against it.
- **A owns `threadui.tsx`**; F only imports `DiffView` from it.
- **LeadCorner.tsx**: D owns it; E adds only the TV branch.
- **`blocks/ide.tsx`** is split in Step 0, or by B as its first commit: B takes FileExplorer and tabs into `blocks/files.tsx`, and C keeps CodeEditor and Terminal.

### Final step — prove the library (after the streams)

Rewrite `shell/starterHomescreen.ts` and `starterMessages.ts` so each example in §3 is composed
**only from catalog blocks** with its preset. Also add a Release Room (Workspace) and a terminal
`adapt.terminal` for each. Then do two checks:
- Screenshot each workspace against its artboard at 1440×900 (and 1920×1080 on TV with `&device=tv`, and 390 on phone where headless allows).
- Run `rux tui-next --file` at 160×40 and 80×24, compared with the TUIKit goldens.

Anything that can't be composed from blocks is a gap that goes back into this inventory.

### Gaps after the library build

Done: every example in §3 is composed only from catalog blocks with its preset
(`web/src/shell/starterHomescreen.ts`, `starterMessages.ts`; Release Room uses a new `void` preset).
The six that draw their own header, rail or large-title sidebar have `chrome: "none"`. Each has an
`adapt.terminal`, golden-tested at 160×40 and 80×24 (`termui/testdata/golden/homescreen-*`). The
artboard-vs-app pairs read as the same designs. What is still missing:

| Where | Gap | Kind |
|---|---|---|
| Release Room | Agent cursors and the live "writing" highlight can't be anchored to a passage of a Document (no edit ranges; `AgentCursor` is free-standing) | ∅ data + layout |
| Release Room | Notification and StatusPill sit in the flow of the column; a scene has no floating placement (top-right, bottom-centre) on desktop | layout |
| Release Room | Markdown `##` sections render as display headings; the artboard's uppercase section eyebrows have no Markdown form | library |
| Release Room | "Approve the signing certificate" is a static `Decision(row)`: no document-level decision source | ∅ data |
| Messages | `/new` opens over `/`, not over the open thread: a route's `over` is fixed | routes |
| Messages | Guest sizes, the race option and the branch preview in NewThread are not backed by the API | ∅ API |
| Team | No project channel feed: the channel is the project manager's session. Source chips show the derived folder and branch only; services and their health have no source | ∅ data |
| Team | The Projects section highlights `/selection/project` only, not the selected thread's project, so r-x isn't marked as on the artboard | library |
| Code | TreeList doesn't reveal the open file; CodeEditor opens one tab (no prop for a set of open files); no git `M` markers | library + ∅ git status |
| Code | Editor presence and RunLog steps are given in the example: live presence appears only while the file's thread works; structured run steps aren't read from tool output | ∅ data |
| Code, Messages | The lead's toast ("SplitView passed…") is the system layer's, not a composable block | by design |
| Code, Wiki, Notebook, Release Room | Their files (TreeList, Document, CodeEditor) come from the selected thread's workspace: with no thread selected they show "Select a thread…" (the pairs pass `?thread=t-splitview`) | ∅ data |
| Wiki | No cross-project docs index: `TreeList(docs)` shows one thread's workspace (folders, not pages by project) | ∅ data |
| Wiki | SuggestedEdit is static; it would ride on a thread decision carrying a diff | ∅ data |
| Wiki | `WorkspaceHeader`'s `you` avatar shows only with `presence` | library |
| Notebook | The notes tree is hand-written (`TreeList` items): no host notes folders | ∅ data |
| Notebook | Local graph and Backlinks have no link index; an Outline stands in | ∅ data |
| Notebook | TabStrip is static (not tied to the Document's file); the checklist's "splitview is drafting" thread chip and the ghost completion have no source | library + ∅ data |
| TV / Den | Card progress edges, voice, TTS ("Listen") and several briefs have no source; the hero's description is the project's notes | ∅ data |
| Terminal | tui-next keeps its own top bar for every workspace (`chrome` isn't mirrored: its tabs are the workspace switcher there) | not done |
| Terminal | Conversation draws with `kit.Chat` only when the host serves a transcript; the goldens' fixture has none, so they show the plain chat | fixture |
| Terminal | SourcesPanel has no data source (it needs given items); 3-panel designs fall back to tabs at 80×24, by design | ∅ data |
