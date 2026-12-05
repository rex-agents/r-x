# rux next: component system vs. Apple's Human Interface Guidelines

Audit of the `/next` design system (`web/src/ds`, `web/src/render`, `web/src/shell`) on branch
`ui-next` at 65ff256 (SplitView included), against Apple's Human Interface Guidelines
(developer.apple.com/design/human-interface-guidelines) for iPhone, iPad and Mac. It follows
the guidelines' principles and metrics. It doesn't use Apple's assets, SF Symbols or SF fonts: the
system font stack and the project's own icon set stand in for them.

Status: **OK** meets the guideline; **partial** exists with gaps; **missing** doesn't exist.
"After" says what branch `ui-next-hig` changes (section 7).

Size classes used below. **Compact** is iPhone portrait (< 700 px). **Regular** is iPad and
Stage Manager windows (700-1279 px). **Desktop** is Mac and wide windows (≥ 1280 px). A
component takes its size class from its own container, not the viewport, because a panel can be
narrow on a wide screen.

## Headline gaps

1. **No size classes.** Nothing above the SplitView adapts by size class. The only breakpoints
   are ad-hoc `max-width: 640/720px` media queries (`ds/base.css:192`, `shell/shell.css:152`,
   `app/App.tsx:85`), and there are no tokens for margins, bars or rows per class. HIG Layout
   asks for layouts that adapt to size classes and Stage Manager resizing.
2. **No semantic color roles.** The theme has background, surface, text, muted and accent.
   There are no label hierarchy (primary to quaternary), fills, separators, grouped backgrounds,
   link or placeholder roles, and no "follow the system" appearance: `mode` is fixed light or
   dark (`ds/theme.ts:15`). HIG Color and Dark Mode both ask for semantic, appearance-adaptive
   colors. Increased contrast is handled well (`ds/theme.ts:65`).
3. **The type scale isn't Dynamic Type.** It has 5 steps in px from one base size
   (`ds/theme.ts:165`), no named text styles (Large Title, Headline, Footnote and so on), and
   ignores the browser or OS font size, because px doesn't scale with it.
4. **Missing navigation and modality patterns.** Only SplitView, a phone tab bar in the shell
   and one modal exist. There is no tab bar/sidebar adaptive container, no navigation bar with a
   large title, no search field, no toolbar, no sheet with detents, no popover presentation, no
   alert, no action sheet, no full-screen cover and no context menu in the catalog.
5. **Missing catalog components.** The catalog (`render/catalog.ts:34`) has no controls an agent
   can bind: no toggle, slider, stepper, picker, date picker, text field, segmented control,
   progress, gauge, disclosure group, page control, inset-grouped list, collection grid or menu
   button. Agents can only display data. They can't build forms or settings.
6. **Hit targets.** On fine pointers the floor is 24 px (`ds/base.css:18`). HIG macOS asks for
   at least 28×28 pt, and iOS for 44×44 pt (that part is OK, `ds/base.css:21`).
7. **Reduce motion.** Reduce motion sets `--dur: 0` (`ds/base.css:22`), but keyframe animations
   that don't use `--dur` keep moving: the SplitView push and sheet rise, panel reveals, the
   pulse dots in some places. HIG Motion asks for motion to be replaced by fades, not removed
   piecemeal.

## 1. Foundations

| Area | Today | Status | Gap, against which guideline | After |
|---|---|---|---|---|
| System colors | Theme seeds and status colors with contrast enforcement, `ds/theme.ts:108-122`; chart palette `ds/theme.ts:71` | partial | HIG Color: use semantic colors that adapt to context. Status colors exist, but there's no system palette of hues an agent can name (e.g. "teal"). | Status colors kept; semantic roles added (next row) |
| Semantic colors | `--text`, `--muted`, `--surface`, `--surface-2`, `--border`, `--accent` (`ds/theme.ts:152-160`) | partial | HIG Color "Dynamic system colors": label / secondaryLabel / tertiaryLabel / quaternaryLabel, fill tiers, separator (translucent and opaque), system and grouped backgrounds, link, placeholder. None exist, so components invent ad-hoc mixes (`color-mix` in `ds/base.css:90`, `ds/splitview.css:105`). | **Added** in `ds/theme.ts`: `--label-*`, `--fill-*`, `--separator*`, `--bg-grouped*`, `--link`, `--placeholder`, `--tint` |
| Light / dark | `mode: dark\|light`, or derived from the background (`ds/theme.ts:86`) | partial | HIG Dark Mode: respect the system appearance. There's no "system" mode, so a phone in dark mode still gets a light theme. | **Added** `mode: "system"`, which follows `prefers-color-scheme` live |
| Increased contrast | Contrast floors go to 7:1 under `prefers-contrast: more` (`ds/theme.ts:65`, `app/App.tsx:27-30`) | OK | Meets HIG Accessibility "Increase Contrast". Borders didn't strengthen. | Separators also strengthen under increased contrast |
| Typography: scale | `--step--1..3` from `size × scale^n` (`ds/theme.ts:165`) | partial | HIG Typography: named text styles (Large Title 34, Title 1 28, Title 2 22, Title 3 20, Headline 17 semibold, Body 17, Callout 16, Subheadline 15, Footnote 13, Caption 1 12, Caption 2 11 on iOS; macOS body 13). There are no named styles, and headings jump in ratios instead. | **Added** 11 text styles `--ts-*` (size, line height, weight), proportional to the theme's body size, and `.ts-*` classes |
| Typography: Dynamic Type | px sizes (`ds/theme.ts:162`); coarse pointers get a 15 px floor (`ds/base.css:34`) | missing | HIG Typography "Dynamic Type": text grows with the person's preferred size. px ignores the browser's or OS's font-size setting. | **Added**: text styles are in `rem`, so they scale with the user's font size. The theme size is a ratio of 16 px. |
| Typography: weights | Body 300-500, heading 400-850 (`ds/theme.ts:129-130`) | OK | HIG: avoid ultralight and thin. The minimum body weight is 300 (light), which is acceptable. | Unchanged |
| Fonts | Curated web fonts plus the system stack (`ds/fonts.ts`) | OK | No Apple fonts are bundled. The system stack resolves to the platform UI font. | Unchanged |
| Layout: margins | Panels use `padding` in units; no margin tokens | missing | HIG Layout: 16 pt margins on compact and 20 pt on regular, with consistent content insets. | **Added** `--margin`, `--gutter` per size class |
| Layout: safe areas | `env(safe-area-inset-*)` in the top bar, composer, sheets and tab bar (`shell/shell.css:6,62,142`; `ds/splitview.css:140`) | partial | HIG Layout "Safe areas": all edges, including the sides in landscape. Only top and bottom are used. | **Added** `--safe-top/right/bottom/left` tokens, used by the new bars and sheets |
| Layout: size classes | None (see headline 1). SplitView stacks below `stackBelow` (`ds/splitview.tsx:108`) | missing | HIG Layout and iPadOS "Multitasking": adapt to compact or regular width, including live window resizing. | **Added** `ds/sizeClass.tsx`: `useSizeClass(ref)` per container, `data-size-class` on the root and on containers, and a `SizeClassScope` override for previews |
| Layout: readable width | Chat caps bubbles at 720-780 px (`shell/shell.css:47-52`) | partial | HIG Layout "readable content guides": keep lines about 70 characters. Text blocks elsewhere run full width. | **Added** `--readable` (≈ 70ch) and `NavigationStack`'s readable column |
| Materials and vibrancy | One sidebar material, `--material` and `--material-blur` (`ds/theme.ts:173`), with a reduce-transparency fallback (`ds/splitview.css:43`) | partial | HIG Materials: ultra-thin, thin, regular, thick and chrome (bars), and vibrant labels on materials. There is only one material, used only by the sidebar. | **Added** `--material-ultrathin/thin/regular/thick/chrome` and `.material-*` with a reduce-transparency fallback, used by the tab bar, navigation bar, toolbar, sheets and popovers |
| Icons | 46 stroke icons on a 24 grid, decorative, aria-hidden (`ds/icons.tsx`) | partial | HIG Icons / SF Symbols: one weight, matched to the text, optical sizes. The set lacks common glyphs such as gear, bell, share, heart, star, bookmark, pencil, calendar, clock, lock, location, minus, ellipsis-circle, arrows and grabber. | **Added** 22 original glyphs to the project's own set (no SF Symbols copied) |
| Motion | `--dur`/`--ease` dials and `motion: none` (`ds/theme.ts:175`); `motionOK()` (`ds/motion.tsx:7`) | partial | HIG Motion: brief, purposeful motion that people can turn off. Several keyframes ignore `--dur` (`ds/splitview.css:116-117`, `shell/magic.css`). | **Added**: under reduce motion or `motion: none`, keyframe motion becomes a short fade (`ds/hig.css`), and `useReducedMotion()` |
| Accessibility: contrast | WCAG enforcement and fixes reported in ThemeStudio (`ds/theme.ts:95`, `blocks/studio.tsx:93`) | OK | Meets HIG Accessibility "Color and contrast". | Unchanged |
| Accessibility: hit targets | `--touch` is 24 px on fine pointers and 44 px on coarse (`ds/base.css:18-21`) | partial | HIG Accessibility: 44×44 pt on iOS and iPadOS, 28×28 pt on macOS. The fine-pointer floor is 24. | **Changed** the fine-pointer floor to 28 px; new `--hit` |
| Accessibility: VoiceOver | React Aria roles and labels; icon-only buttons need a label (`ds/components.tsx:77`); chart data tables (`ds/charts.tsx:49`) | OK | Meets HIG Accessibility / VoiceOver. | New components follow the same rule |
| Accessibility: keyboard and focus | `:focus-visible` ring (`ds/base.css:38`); React Aria keyboard support; skip link (`ds/base.css:42`) | OK | Meets HIG "Keyboards" / Full Keyboard Access for existing parts. There are no app keyboard shortcuts besides ⌘K. | **Added** `shortcut` on buttons and menu items, with a shown hint and handler |
| Dark Mode | Both modes, derived surfaces (`ds/theme.ts:88-92`) | partial | See light/dark: no system mode, and no elevated dark background for modals (HIG Dark Mode "base and elevated"). | **Added** system mode and `--bg-elevated` for sheets and popovers |
| Inclusion | Plain-language copy; the Hyperlegible preset (`ds/theme.ts:222`) | OK | HIG Inclusion: avoid jargon and gendered defaults. Copy is neutral. | Unchanged |
| Branding | Agent-chosen accent and fonts, clamped for contrast | OK | HIG Branding: defer to content, and use the accent for interactive elements. Accent is the tint. | `--tint` alias |

## 2. Navigation and structure

| Pattern | Today | Status | Gap | After |
|---|---|---|---|---|
| Tab bar (iPhone) | The shell's phone tab bar of panels (`app/App.tsx:118-124`, `shell/shell.css:140-151`) | partial | HIG Tab bars: 3-5 tabs, icon and label, in the bottom safe area, using the materials. The shell has one, but the catalog has nothing an agent can compose. | **Added** `TabView` (compact: bottom tab bar) |
| Sidebar (iPad/Mac) | SplitView sidebar (`ds/splitview.tsx:312`) | OK | HIG Sidebars: collapsible, resizable, vibrant. Meets it. | `TabView` turns into a sidebar on desktop |
| Tab bar to sidebar | none | missing | HIG Tab bars (iPadOS 18): a tab bar that can become a sidebar on regular widths. | **Added**: `TabView` is a bottom bar on compact, a floating top tab bar on regular, and a sidebar on desktop |
| Split views | SplitView: 2-3 panes, resize, collapse, phone stack, inspector sheet (`ds/splitview.tsx`) | OK | Meets HIG Split views. | Built on, not changed |
| Toolbars | Pane headers (`ds/splitview.tsx:260`); dockview group actions (`shell/Workspace.tsx`) | partial | HIG Toolbars: grouped items, overflow into a menu, a bottom toolbar on iPhone, and a window toolbar on Mac. | **Added** `Toolbar` (roving focus via React Aria; compact: bottom bar with overflow menu) |
| Navigation bar, large and inline title | SplitView pane title only (`ds/splitview.tsx:302`) | missing | HIG Navigation bars: large title that collapses to inline on scroll (iOS); inline title in a 52 pt toolbar (Mac). | **Added** `NavigationStack` |
| Search field | none in the design system | missing | HIG Search fields: magnifier, placeholder, clear button, Escape to clear; in the navigation bar or toolbar. | **Added** `SearchField` (React Aria) and `NavigationStack.searchable` |
| Back stack | SplitView's stacked mode has a back button (`ds/splitview.tsx:267`) | partial | HIG Navigation: a back button labelled with the previous title, plus an edge swipe. There's no stack an agent can push generically. | **Added** `NavigationStack` with `back` binding; edge swipe still missing |
| Sheets with detents | SplitView inspector sheet, fixed 72vh (`ds/splitview.css:137`); one modal (`ds/base.css:187`) | partial | HIG Sheets: medium and large detents, a grabber that resizes, a form sheet on iPad, and a dismiss gesture. | **Added** `Sheet`: detents with a draggable grabber (compact), form sheet (regular), popover (desktop) |
| Popovers | Select and menu popovers (`ds/components.tsx:148,184`) | partial | HIG Popovers: anchored, arrowed, used on regular widths, and becoming sheets on compact. | **Added** via `Sheet presentation` (automatic / popover) |
| Alerts | none | missing | HIG Alerts: title, message, 1-3 buttons with cancel and destructive roles, cancel on the leading side (Mac: trailing default button), Escape cancels. | **Added** `Alert` |
| Action sheets | none | missing | HIG Action sheets (confirmation dialogs): bottom sheet on iPhone, popover on iPad and Mac, with a separate Cancel. | **Added** `ConfirmationDialog` |
| Full-screen covers | none | missing | HIG Modality: full-screen for immersive tasks. | **Added** `Sheet presentation:"fullScreen"` |
| Context menus | dockview's own; none in the design system | missing | HIG Context menus: right-click or long-press, the same items as elsewhere, destructive last. | **Added** `ContextMenu` (right-click, long-press, Shift+F10 and the Menu key) |

## 3. Components

| Component | Today | Status | Gap | After |
|---|---|---|---|---|
| Buttons: styles | default, primary, ghost, danger (`ds/components.tsx:74`, `ds/base.css:80-101`) | partial | HIG Buttons: bordered prominent, bordered, tinted, borderless, and the destructive and cancel roles. Tinted and roles are missing. | **Added** variant `tinted`, `role: destructive\|cancel` |
| Buttons: sizes | sm, md | partial | HIG: small, regular and large control sizes. | **Added** `lg`; catalog Button gets `size`, `role`, `shortcut` |
| Lists: inset-grouped | `List` is a plain GridList (`ds/components.tsx:226`) | partial | HIG Lists and tables: plain, inset-grouped, sidebar styles, section headers and footers, detail value, accessories. | **Added** `ListSection` / `ListRow` |
| Lists: swipe actions | none | missing | HIG: leading and trailing swipe actions, with a keyboard and pointer alternative. | **Added** `ListRow.swipeActions` (touch drag; also a context menu and hover buttons) |
| Lists: disclosure | ThreadTree / FileExplorer have their own (`blocks/tree.tsx`, `blocks/ide.tsx`) | partial | Disclosure indicator (chevron) on navigating rows. | **Added** `accessory: "disclosure"` |
| Collections and grids | `Grid` (layout only, `ds/components.tsx:42`) | partial | HIG Collections: selectable tiles with keyboard grid navigation. | **Added** `Collection` (GridList grid layout) |
| Segmented controls | Inside the SplitView header only (`ds/splitview.css:94`) | partial | HIG Segmented controls: 2-5 segments as a standalone control. | **Added** `SegmentedControl` (reuses `.ds-segmented`) |
| Toggles | `Switch` (`ds/components.tsx:113`), not in the catalog | partial | HIG Toggles: 51×31 pt switch on iOS; checkbox style on Mac. | **Added** catalog `Toggle` with `style: switch\|checkbox`; automatic is a checkbox on desktop |
| Sliders | `Slider` (`ds/components.tsx:121`), not in the catalog | partial | HIG Sliders: min and max icons, value. | **Added** catalog `Slider` |
| Steppers | none | missing | HIG Steppers: −/+ with value, with keyboard arrows. | **Added** `Stepper` (React Aria NumberField) |
| Pickers: menu | `Select` (`ds/components.tsx:138`), not in the catalog | partial | HIG Pickers: menu, inline (segmented or radio), and wheel styles. | **Added** catalog `Picker` with `style: menu\|inline\|wheel` |
| Pickers: date and time | none | missing | HIG Date pickers: compact field, graphical calendar, wheels. | **Added** `DatePicker` (React Aria; compact field with calendar popover, or inline graphical) |
| Text fields and editors | `TextField` (`ds/components.tsx:95`), not in the catalog | partial | HIG Text fields: label, placeholder, clear, secure entry, editor. | **Added** catalog `TextField` (`secure`, `multiline`) |
| Progress: linear and circular | Meter (`ds/components.tsx:212`), Spinner (`ds/components.tsx:250`) | partial | HIG Progress indicators: determinate and indeterminate bars, circular determinate, activity spinner. Spinner isn't in the catalog. | **Added** `Progress` (`style: linear\|circular\|activity`, indeterminate when no value) |
| Gauges | SubscriptionUsage rings (block-specific) | partial | HIG Gauges: circular and linear, with min/max labels and the value. | **Added** `Gauge` |
| Badges | `Badge` (`ds/components.tsx:198`) | OK | HIG: badges for counts. A count badge on tabs and rows was missing. | **Added** `badge` on `TabView` tabs and `ListRow` |
| Labels | Text plus icon ad hoc | partial | HIG Labels: icon and title pair. | **Added** `Label` |
| Menus and pull-down buttons | `MenuButton` (icon only, `ds/components.tsx:178`); SplitPane menus | partial | HIG Pull-down buttons: a titled button that opens a menu, with sections and shortcuts. | **Added** catalog `MenuButton` (title or icon, separators, shortcuts, destructive tone) |
| Disclosure groups | none | missing | HIG Disclosure controls. | **Added** `DisclosureGroup` (React Aria Disclosure) |
| Page controls | none | missing | HIG Page controls: dots, 1 per page, under 10 pages; arrow keys. | **Added** `PageView` (scroll-snap pager with a page control) |
| Charts | Line, area, bar, rank, heat with a data table, keyboard read-out and legend (`ds/charts.tsx`) | OK | HIG Charts / Swift Charts conventions: labelled axes, accessible values, audio graphs (missing). | Unchanged; audio graphs ranked below |

## 4. Inputs

| Input | Today | Status | Gap | After |
|---|---|---|---|---|
| Touch gestures | React Aria press (`ds/components.tsx`); SplitView divider drag (`ds/splitview.tsx:156`) | partial | HIG Gestures: swipe to go back, swipe actions, long press for context menus, pull to dismiss sheets. | **Added** swipe actions, long-press menus and sheet drag; swipe back still missing |
| Pointer hover | `[data-hovered]` states throughout (`ds/base.css:90`) | OK | HIG Pointing devices (iPad and Mac): hover highlights. Meets it. | Unchanged |
| Keyboard shortcuts | ⌘K command bar (`shell/CommandBar.tsx`) | partial | HIG Keyboards: standard shortcuts, shown in menus. | **Added** `shortcut` prop with the ⌘ glyph on Mac and Ctrl elsewhere |
| Focus rings | `--focus-ring` (`ds/base.css:19`) | OK | Meets HIG Focus and selection. | Unchanged |
| Drag and drop | dockview panels (tiling) | partial | HIG Drag and drop: reorder lists and drop between views, with a keyboard alternative. | Still missing for lists (ranked) |

## 5. Platform specifics

| Platform | Today | Status | Gap | After |
|---|---|---|---|---|
| iPhone, compact width | The shell switches to one panel plus a tab bar below 720 px (`app/App.tsx:85`) | partial | HIG iOS: bottom bars, large titles, sheets, 44 pt rows. Blocks don't know they're compact. | All new components adapt; `SizeClassScope` |
| iPad, regular width and Stage Manager | dockview tiling resizes; SplitView adapts | partial | HIG iPadOS: adapt when the window resizes; sidebars; pointer and keyboard. Only SplitView adapts. | Container-based size classes adapt live |
| Mac window chrome | dockview groups; float and pop-out windows | partial | HIG macOS: unified toolbar about 52 pt, source-list sidebar, menu bar commands, 28 pt controls, checkboxes over switches. | Desktop class: 52 px bars, 28 px floor, checkbox toggles, sidebar `TabView`; a web app can't own the menu bar (⌘K stands in) |

## 6. Ranked: still missing after this branch

1. Drag and drop to reorder `ListSection` rows and `Collection` tiles, with a keyboard alternative
   (React Aria `useDragAndDrop`).
2. Swipe from the edge to go back in `NavigationStack` and SplitView's stack.
3. Keyboard shortcuts at app level, and a discoverable list of them (a "Keyboard shortcuts"
   sheet, like iPadOS's ⌘ hold overlay).
4. Audio graphs and sonified chart summaries (HIG Charts, accessibility).
5. Wheel date pickers on compact; the date picker is a compact field with a calendar.
6. Toolbar customization (Mac) and a toolbar that collapses into one overflow menu by width.
7. Haptics (not available on the web beyond `navigator.vibrate`), and app icons and launch
   screens (not relevant to a web panel).

## 7. What changed (summary)

- Tokens: semantic color roles, system appearance, 11 rem-based text styles, size-class margin,
  bar and row tokens, safe-area tokens, 5 materials, a 28/44 px hit floor, and reduced-motion
  fades.
- Components (`web/src/ds/hig.tsx`, `ds/hig.css`), all catalog-registered with JSON Schema and
  validated by the server: TabView, NavigationStack, Toolbar, SearchField, Sheet, Alert,
  ConfirmationDialog, ContextMenu, ListSection, ListRow, Collection, SegmentedControl, Toggle,
  Slider, Stepper, Picker, DatePicker, TextField, Progress, Gauge, Label, MenuButton,
  DisclosureGroup and PageView; Button gains `tinted`, `lg`, `role` and `shortcut`.
- The gallery (`BlockGallery`) shows every component, with a size-class switcher (Automatic,
  Compact, Regular, Desktop). The command-center starter gains a full-width "Gallery" workspace.
