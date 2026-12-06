# Agents using your screen: the web app

You can ask your agent to do something in a workspace for you ("archive the docs thread", "show
me the failing build"). The lead, and any helper it starts, sees what's on a rux screen you have
open and acts on it the way you would: it moves its cursor to a button, clicks, types into the
composer, presses keys. You watch it happen. This page is about the /next web app's side; the
broker (which screen, the queue, the tools agents call) is in [drive.md](drive.md).

## What you see

- **A cursor per agent.** Each one is the design system's agent cursor (an arrow and a name tag).
  The lead's is mint. A helper gets its own colour from its id, the same colour it has in the
  terminal UI, so one agent looks the same on every screen. Cursors glide along a slight curve,
  dip and ripple when they click, and show what they're typing in a bubble with a caret. A cursor
  fades about 8 seconds after its agent's last action, or as soon as the agent says it's done.
- **"● 2 agents are using your screen · Stop".** While any agent drives, a pill sits at the bottom
  centre. It moves to the top while an agent works near the bottom edge (a composer), so it never
  covers what's being typed. **Stop** takes the screen back: whatever the agents had queued fails
  with "the person took the screen back", and they can't use this screen for a minute. Esc does not
  stop them, since agents press Esc themselves to close things.
- **Screen readers** hear each action once, politely: "impl-claude clicked Archive".

Cursors and the pill sit above everything, dialogs included, and never take the pointer (except
the pill's Stop). They follow the look of the workspace on screen.

## What an agent sees

A Screen: the visible controls in reading order, each with a ref (`e12 button "Archive"`), their
state (value, checked, selected, expanded, disabled) and the panel they're in, plus up to about
3000 characters of the visible text (headings, messages, paragraphs). Only what you could point at
counts: controls hidden, covered by another pane, or behind a dialog (react-aria hides the rest of
the page from assistive tech while a dialog is open) aren't listed, and neither is the cursor layer.
A ref stays the same for the same element while it lives, but only refs in the latest Screen work;
an old one fails with "stale ref eN: look again".

## How acting works

Actions go through the app the way your input does, so every component responds as usual:

- **Clicks** fire real pointer and mouse events at the element's centre (pointerdown with pressure,
  mousedown, focus, pointerup, mouseup, click; right click ends with contextmenu; double click with
  dblclick). That's what react-aria's press and hover, the collections (ListBox, Tabs, Tree,
  Graph), and the gesture host (`on.doubleClick`, `contextMenu`, `hoverStart`…) listen to.
- **Typing** clicks into the field, then types a character at a time (25–60 ms each) through the
  native value setter and input events, so React-controlled fields (TextField, Composer, the
  search fields) keep their state. Contenteditable editors (the code editor) get `insertText`.
- **Keys** fire keydown, keypress and keyup on the focused element. When nothing handles a key,
  the app does what a browser would: Tab moves focus (one stop per radio group, kept inside an open
  dialog), Enter activates a button or link, Space toggles, arrows walk a radio group, PageDown and
  friends scroll. `mod` is ⌘ on a Mac and Ctrl elsewhere.
- **Select** picks a choice inside a segmented control, tab list or radio group, chooses a native
  select's option, or opens a picker and clicks the option in the menu it opens.
- **Navigate** opens a workspace by name (or Home) and a route of it through the app's own router.

With reduce motion on, cursors jump instead of gliding and nothing animates.

## Previewing it

The mock authority (`web/scripts/mock-api.mjs`) implements the drive endpoints and two test hooks:

```sh
# Two agents (the lead and impl-claude) on Messages, caught mid-action:
node scripts/shot.mjs --app "/next/?starter=homescreen&workspace=Messages" \
  --post /api/__mock/drive/demo --wait 8000 --size 1440x900 --name drive --out /tmp/shots

# One command at a time, against a page open on the mock (prints the result and its Screen):
curl -XPOST $MOCK/__mock/drive/act -d '{"action":"look"}'
curl -XPOST $MOCK/__mock/drive/act -d '{"agent":{"id":"t-1/a","name":"impl-claude","kind":"helper"},"action":"click","args":{"ref":"e11"}}'
```

The code: `web/src/app/drive.ts` (stream, state, commands), `driveSnapshot.ts` (the Screen),
`driveAct.ts` (acting), `driveCursors.ts` (cursor state), `driveModel.ts` (wire types and the pure
parts, unit-tested), `web/src/shell/AgentCursors.tsx` (the layer and the pill).
