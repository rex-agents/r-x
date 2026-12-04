# UI kit spike: a layered library and the rux-ui/2 DSL

Branch `spike/ui-kit`. This follows [bespoke-ui.md](bespoke-ui.md) §4: no generated HTML. Screens are
small documents that pick a **template**, fill its slots with **organisms** and bind them to state.
A library of components, itself written in the DSL, expands each document down to about 25 **atoms**.
Two renderers draw those atoms: the web (`web/kit.js`, DOM APIs only) and the terminal (`uikit/text.go`).

## What's here

| Layer | Where | What |
|---|---|---|
| primitives | `uikit/tokens.go` | Colors (kept equal to `web/index.html :root` by a test), type steps, space, radius, tones, surfaces. `TokensCSS()` emits the custom properties. |
| atoms | `uikit/atoms.go` | 25 atoms, each with typed props: Box, Text, Icon, Badge, Dot, Avatar, Button, IconButton, Input, Segmented, Select, Toggle, Checkbox, ProgressBar/Ring, Chart, Table, NodeMap, Each, … Props are tokens or enums. |
| molecules | `uikit/library/molecules/*.json` | 24 components: NavRow, HeaderBar, ToolStep, MessageCard, RoundHeader, StatTile, SettingRow, TreeItem, … |
| organisms | `uikit/library/organisms/*.json` | 15 components: Sidebar, DailyList, TreeOutline, Transcript, Composer, DetailsPanel, TaskTimeline, TaskPanel, TodayHero, StatGrid, ChartPanel, SpendPanel, SettingsNav, SettingsSection, NodeCanvas. |
| templates | `uikit/library/templates/*.json` | AppShell (sidebar, header, main, footer, aside) and Page (top, nav, main). |
| screens | `uikit/screens/*.json` | today, thread, task, monitor, settings, tree, each with fixture state that mirrors the real app's demo. |
| expander | `uikit/expand.go` | Params, slots, `when`, layer checks, prop validation, node and depth limits. |
| web renderer | `web/kit.js`, `web/kit.css` | Atoms, runtime expressions, Each, actions, and a state store with a JSON merge `patch`. |
| terminal renderer | `uikit/text.go` | The same atoms as plain text. |
| preview | `uikit/cmd/kitpreview` | Writes each screen as a page, its expanded JSON and its terminal text. |

`go run ./internal/rux/uikit/cmd/kitpreview -out /tmp/kit` builds the previews.
`RUX_KIT_BASELINE=127.0.0.1:7798 go test ./internal/rux -run TestKitBaselineServe` serves the real app with the same fixtures, for comparison.

## The DSL in one screen

```json
{"v": 2, "screen": "tree", "title": "All projects", "template": "AppShell",
 "state": {"outline": [...], "map": {"nodes": [...], "edges": [...]}},
 "slots": {
   "sidebar": {"type": "Sidebar", "props": {"view": "tree"}, "children": [{"type": "TreeOutline", "props": {"nodes": {"$state": "/outline"}}}]},
   "header":  {"type": "HeaderBar", "props": {"title": "All projects", "sub": "2 projects · 3 of 5 threads working"}},
   "main":    {"type": "NodeCanvas", "props": {"nodes": {"$state": "/map/nodes"}, "edges": {"$state": "/map/edges"}}}}}
```

The rules:

- A component may use only strictly lower layers. That also rules out cycles.
- Template slots declare which layers they accept.
- Props take tokens only. `"#ff0000"`, `"13px"`, unknown props, raw HTML types and unknown expressions are all rejected, with a path to the offending node. `TestValidation` covers each case.
- A screen can define local `defs` (a molecule or organism of its own). Defs follow the same rules and can't replace a library component.
- Runtime expressions (`$state`, `$item`, `$bind*`, `$cond`, `$eq`, `$fmt`, `$concat`, `$len`, …) and actions (`{"action"}`, `{"set"}`, `{"toggle"}`, `{"go"}`) are data, never code.

| Screen | DSL | Expanded |
|---|---|---|
| today | 1.8 kB | 10.0 kB |
| tree | 1.6 kB | 5.7 kB |
| monitor | 3.0 kB | 5.8 kB |
| settings | 2.8 kB | 7.5 kB |
| thread | 3.0 kB | 12.4 kB |
| task | 3.6 kB | 13.2 kB |

The task screen goes from 3.6 kB of DSL to 13.2 kB of atoms: the library carries the design, and the
document carries the content.

## How close it gets

The side-by-side images are in [ui-kit-spike/](ui-kit-spike/): the real app on the left, the kit on the
right, at desktop (1280×800) and phone sizes. A crude pixel score (mean channel difference on a 4 px
grid, where 100 means identical) puts every pair between 93 and 99. Both apps are mostly dark background,
so the score is generous. By eye:

- **Close:** thread, task, monitor, tree and settings at desktop size, and tree, monitor and settings on phone.
  The tokens, type steps, the sidebar, the header, tool steps, the round timeline with rails and avatars, the details panel, stat tiles and the node map all line up.
- **Visible gaps:**
  - Today's dot-art globe is missing (it's an illustration, not a component).
  - Today's "today so far" list isn't defined.
  - On phone, there's no bottom tab bar and no composer drag handle.
  - On phone, the kit scrolls the task timeline to its end rather than its start.
  - Inline code is styled as a chip rather than plain mono.
  - The chart is drawn by the kit, not the app's own.
- **Terminal** ([ui-kit-spike/thread.txt](ui-kit-spike/thread.txt)): readable, with three columns, frames and steps. The header row and a few truncations are rough. It shows that the same document can drive both surfaces, but it's not yet good enough to replace the TUI.

## What the spike taught

1. **Validating the library at load time pays off.** A wrong surface or tone fails as soon as the library loads, with the component and path, not as a blank page.
2. **When a slot or param is unset, drop the node at expansion time** (`when: "slot:aside"`, and a `visible` bound to an unset param). Otherwise templates leave empty columns.
3. **Fidelity comes from the atoms' few fixed widths and the type steps.** Two new tokens closed the remaining gaps: `wide` (the big composer) and Text `nowrap`. Keep that vocabulary small and named.
4. **Responsive behavior fits in the template** (`hideOn`, a grid with `minCol`). The settings nav is one organism placed twice: a side column on desktop, and a 2-column card on phone.
5. **The fixture state is duplicated in every screen** (the sidebar). The real version should bind it from the live store, not inline it.

## Next, if we continue

- Point the kit at live state: the app's store, with SSE patches to `/state`.
- Swap a single screen in the real app (monitor is the safest) behind a flag.
- Add the missing pieces (tab bar, today-so-far list, illustration slot). Then let an agent compose a new screen from the library and see what it reaches for.
- Gate on validation in CI. Golden-test `kitpreview` output, so library edits show their effect on every screen.
