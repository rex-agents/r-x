# Preview harness: artboard vs. app screenshots

Prove a UI change matches the design canvas (`docs/design/agentic-os-homescreen/*.dc.html`)
without touching a real rux. Everything runs against **`scripts/mock-api.mjs`**, a stand-in
authority with fixed, artboard-shaped data (lead, 3 projects with managers, ~12 threads in every
status, a task with sub-agents impl-claude/impl-codex/critic, two decisions, spend, metrics, files).
Never point these tools at `:7700`.

```sh
cd web && npm ci
node scripts/shot.mjs --artboard Messages \
  --app "/next/?starter=homescreen#/messages/t/t-splitview" --out /tmp/shots
# → /tmp/shots/Messages-artboard.png, Messages-app.png, Messages-pair.png, Messages-app.console.txt
```

Look at `<name>-pair.png` (artboard left, app right) and check `<name>-app.console.txt`;
console errors are also printed (`--strict` makes them fail the run).

## Recipes

| View | Command |
| --- | --- |
| Home, first run (no workspaces) | `--artboard Main --app "/next/?appearance=dark" --doc empty --name Main-firstrun` |
| Home with workspaces | `--artboard Main --app "/next/?starter=homescreen&home=1&appearance=dark"` |
| Messages, thread open | `--artboard Messages --app "/next/?starter=homescreen#/messages/t/t-splitview"` |
| Messages on a phone | `--artboard MessagesPhone --device phone --app "/next/?starter=homescreen#/messages/t/t-splitview"` |
| Lead hot corner open | `--artboard LeadOpen --app "/next/?starter=homescreen&workspace=Code" --lead --name Lead` |
| Any workspace | `--workspace Team --app "/next/#nolive"` (Release Room, Messages, Code, Wiki, Notebook, Living Room, Den) |
| Your own document | `--doc my-doc.json --workspace Team --app "/next/?thread=t-tuinext"` (the file may carry `"files"`) |
| TV | `--artboard TV --device tv --app "/next/?starter=homescreen&workspace=Living%20Room"` |
| Notification setup in chat | with `--serve`, `curl -XPOST $MOCK/api/lead -d '{"text":"turn on notifications"}'` (or `/api/threads/<id>/messages`): any message about notifications gets the `Notifications` block; then `--origin … --lead --click .lead-convo` |
| Agents driving the screen | `--app "/next/?starter=homescreen&workspace=Messages" --post /api/__mock/drive/demo --wait 8000 --size 1440x900`: two agents' cursors mid-action (docs/rux/drive-web.md); `curl -XPOST $MOCK/__mock/drive/act -d '{"action":"look"}'` runs one command |
| Terminal artboards | `--artboard TUIChat --artboard-only`, then pair a frame with `term-shot.mjs` (below) |

App URL knobs (from `src/main.tsx`): `?starter=<id>`, `&workspace=<name>` (applied once the
mock's document has loaded, so it works with any `--doc`), `&thread=<id>`,
`&appearance=light|dark`, `&device=phone|tablet|desktop|tv`, `&home=1`; a hash route such as
`#/messages/t/<thread id>` opens a route of a routed workspace. `#nolive` skips the event stream.

## Options

`--size WxH` (default: the artboard's canvas size), `--device phone|tv`, `--appearance light|dark`,
`--doc empty|starter:<id>|FILE` (the mock's starting workspace document; default
`starter:homescreen`; a FILE may carry fixture files as its top-level `"files"`), `--files FILE`
(seed the mock's files: `{"<thread id | project id | rx | cm | rm>": {"<path>": "<text>"}}`, added
to that project's tree, which FileExplorer, Document and CodeEditor read), `--workspace NAME`
(adds `&workspace=`), `--lead` (sends ⌘. to open the lead), `--key COMBO` / `--click SELECTOR`
(sent into the app 2.5 s after load, repeatable), `--wait MS` (default 6000), `--name`,
`--artboard-only`, `--app-only`, `--strict`. `node scripts/shot.mjs --help` lists them.

Each run starts its own mock and vite on free ports (a few seconds) and a fresh Chrome profile.
To shoot many views quickly, `node scripts/shot.mjs --serve` keeps the servers up and
`--origin http://127.0.0.1:PORT` reuses them (state then carries over between shots).

## Fixture ids

Threads: `lead-today`, `mgr-rx`, `mgr-rm` (decision: trust the signing certificate),
`mgr-cm`, `t-splitview` (working, PR #97, decision: open a stacked PR), `t-tuinext` (task) with
`t-impl-claude`, `t-impl-codex`, `t-critic` (provisioning), `t-docs` (failed), `t-green` (idle),
`t-notary`, `t-hig` (done, archived). Projects: `p-rx` r-x, `p-rm` rox-macos,
`p-cm` chrisdmacrae.com. Times are relative to when the mock started.

## Terminal frames

`node scripts/term-shot.mjs IN.ansi OUT.png COLS ROWS [ARTBOARD.png[@Y0:H[:W]]]` renders an ANSI
frame (a terminal UI frame: a golden from `internal/rux/*/testdata/golden` (plain text) or an ANSI capture) as a PNG, and with
an artboard shot beside it, as a pair. `@Y0:H` crops the artboard (one card of TUIKit), `:W` scales it.

```sh
node scripts/shot.mjs --artboard TUIChat --artboard-only --out /tmp/shots
node scripts/term-shot.mjs ../internal/rux/tuinext/testdata/golden/palette-160x40.txt /tmp/shots/palette-term.png 160 40 /tmp/shots/TUIChat-artboard.png
```

## Running the app by hand

```sh
node scripts/mock-api.mjs --doc starter:homescreen      # :7790
RUX_API=http://127.0.0.1:7790 npm run dev                # open http://localhost:5173/next/
```

Sending messages, answering decisions, workspace commits, undo/redo and the history work in
memory; the design composer answers with the homescreen starter; the terminal is a stub.

## Limits

- Headless Chrome on macOS won't make a window under ~500 px wide, so every page is shot inside
  an iframe of exactly the target size (`/__shot/frame.html`); phone sizes come out exact.
- The app shot waits real time (its event streams stall Chrome's virtual time); the artboard
  shot uses virtual time.
- Artboards load Google Fonts, so they need the network for the right type.
