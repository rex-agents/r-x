# rux next

A ground-up web app for rux: a themeable design system on React Aria Components, every block
registered in a [json-render](https://github.com/vercel-labs/json-render) catalog, and
[dockview](https://dockview.dev) tiling (split, tabs, float, pop out, maximize, saved layouts).

On first run you connect an agent CLI installed on the host (Claude Code or Codex) and describe
the setup you want. The agent writes a theme plus workspaces of panels from the catalog. The app
validates and repairs the result, so a bad answer never breaks the screen. Change anything later
with ⌘K.

Served by `rux serve` at `/next/`; the classic app at `/` is unchanged.

## Layout

- `src/ds/`: the design system: tokens and theme engine (`theme.ts`, with WCAG contrast
  enforcement), color math, fonts, components (React Aria), styles.
- `src/render/`: the json-render catalog (what the agent may use) and registry (how it renders).
- `src/blocks/`: live rux blocks: threads, chat, fleet, host, spend, theme studio.
- `src/shell/`: workspaces (dockview), onboarding, command bar, the compose prompt and validation.
- `src/app/`: API client, app state (localStorage), the shared agent run.

## Develop

```sh
cd web && npm ci
npm run dev        # http://localhost:5173/next/, API proxied to a running rux serve on :7700
npm run build      # writes ../internal/rux/web/next (commit it); or `make web` from the repo root
npm test           # unit tests (src/**/*.test.ts, node:test via esbuild)
```

`npm run build` also writes `guide.json`: the agent's guide, the block names and every block's props
as JSON Schema, which `rux workspace` uses to check what the lead writes.

## SplitView

`SplitView` (src/ds/splitview.tsx) is an Apple-style split view: 2-3 `SplitPane` children (sidebar,
content, inspector), each with an optional header (title, actions and menus, a collapse toggle,
segmented tabs). Side panes resize by drag, double-click (reset) or arrow keys on the divider, and
collapse; below `stackBelow` px it becomes a navigation stack with the inspector as a sheet. Sizes
and collapsed panes save in the workspace (`splits`, per workspace, panel and SplitView id), so they
sync across devices and undo like any layout change.

Links: `?starter=command-center|focus|ops` loads a starter and `?thread=<id>` selects a thread.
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
