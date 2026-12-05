---
sidebar:
  order: 13
---

# Settings and themes

Your authority has a name, a mascot, a theme and a tree rendering. You change them from **settings**: the
gear in the web app's nav bar (`#/settings`, or `,`) or `,` in the `rux` TUI; `esc` goes back. Every change goes through the authority, so every open screen updates
at once: the web app on your phone, the TUI on your Mac, and anything else attached.

## The theme

A theme is a **preset** plus optional **overrides** for single colors. The presets:

| Preset | Look |
| --- | --- |
| `rux` | quiet greys with a pink accent (the default) |
| `matrix` | black and phosphor green |
| `ember` | warm dark browns with orange |
| `ocean` | deep blue with cyan |
| `paper` | light: warm white with magenta |

These are the authority's themes. The workspace app at `/next/` and `rux tui-next` have their own
theme presets, and each workspace there can take one: Midnight, Parchment, Terminal, Soft,
Hyperlegible, and the homescreen canvas's workspace themes Daylight, Dusk, Graphite, Paper, Ink,
Cinema and Ember (`web/src/ds/presets.ts`; see `web/README.md`). Their `paper` and `ember` are not
these.

The colors a theme sets are its **tokens**:

| Token | Colors |
| --- | --- |
| `bg` | the page background |
| `panel` | cards, side panels and the composer |
| `raise` | menus and raised controls (and the TUI's key chips) |
| `line` | borders and rules |
| `text` | body text |
| `bright` | headings and emphasis |
| `muted` | secondary text |
| `faint` | hints and timestamps |
| `accent` | links, selection and primary actions |
| `accent2` | the second accent (the TUI's violet) |
| `ok` | working and success |
| `warn` | starting and warnings |
| `err` | failures and errors |
| `ink` | text on accent-colored backgrounds |

The web app uses every token. The TUI takes the text colors (`text`, `muted`, `faint`, the accents
and the status colors) and keeps your terminal's own background. With a light preset it keeps its
built-in greys for text, which a dark terminal can show, and takes only the accents.

In the web app, pick a preset card (hovering one previews it), or change a token with its color
picker; changes save as you pick, and a token that differs from the preset is marked `*`, with a
reset button. In the TUI, `enter` on a preset uses it, **Colors** takes `TOKEN=#hex` pairs, and
**Reset** goes back to the default.

### From the command line, and for agents

```sh
rux theme                          # the current theme, token by token
rux theme presets                  # the built-in themes
rux theme use matrix               # switch preset (drops overrides)
rux theme use ember accent=#ff5fa2 # a preset with an override
rux theme set accent=#ff8a3d ok=   # override tokens; TOKEN= drops one
rux theme reset                    # the default theme
rux theme --json                   # GET /api/theme
```

`rux theme` works on the authority's host and from inside a thread's guest, so you can ask any
agent to "make it look like a terminal from the 80s" and it can. Inside a guest, `rux theme`,
`rux authority rename` and `rux authority mascot` go through the runner listener's `/settings/…`
with the thread's own token, which reaches only these settings (see below). A mascot drawn from a
guest is a model call on the authority's account: it counts in that thread's [spend](spend.md) (and its
budget), and agents can have one drawn once every 10 minutes (the app isn't limited). Thread agents are told
about the commands and to use them only when you ask.

## Name and mascot

**Name**: rename the authority; your agents call themselves this. An authority that's in a pack keeps
its name (leave the pack, rename it, join again). **Mascot**: describe what your agent looks like and
the authority's model draws it; keep the preview, draw again, or go back to the T-rex.

The same from the command line: `rux authority rename NAME`, `rux authority mascot "DESCRIPTION"`,
`rux authority mascot --reset`.

## Tree rendering

How the WORK tree is drawn, in the web app and the TUI alike (it's one setting on the authority):

| Value | What you see |
| --- | --- |
| `all` (the default) | every branch open: the leader, every project, and every project's threads |
| `focused` | only the selected branch's children. The path from the leader to the selection stays, with the siblings at each level, so you can still move between projects; every other project is a single card with a **+N threads** badge for what it hides |

In `focused`:

- With the **leader** selected, its children (the projects) show, each shut with its badge.
- With a **project** selected, its threads show; the other projects stay shut.
- With a **thread** selected, its project's threads (its siblings) stay open. Threads are the tree's
  last level: a thread's sub-agents aren't drawn in either mode, and a sub-agent thread opened by link
  selects the thread that started it.
- Moving the selection to another project (arrows, a click, or the badge) opens it and shuts the last.
  `↓` past a project's last thread runs into the next project's, which opens.
- The **list** follows the setting too: only the selected project's threads show under its row; the
  others are folded (`▸`) and their line says `+N threads`. A project can still be folded by hand (`←`).

Change it from **settings** (the web app's **Work · tree: focused | all** control, or the TUI's
**Tree** row), with `z` on the WORK view in either client, or from a terminal (also from inside a
thread's guest):

```sh
rux authority tree           # tree: all
rux authority tree focused
rux authority tree all
```

## API

| Endpoint | Does |
| --- | --- |
| `GET /api/theme` | `authapi.ThemeInfo`: `preset`, `colors` (the overrides), `default`, `resolved` (every token's color), `tokens` and `presets` |
| `PUT /api/theme` | `authapi.ThemeUpdate` `{"preset", "colors"}`: a `preset` switches and drops overrides unless `colors` comes too; `colors` sets tokens (`#rrggbb` or `#rgb`, an empty value drops one). 400 says what's wrong. |
| `DELETE /api/theme` | back to the default theme |
| `GET /api/prefs` | `authapi.Prefs`: `{"tree": "all"\|"focused"}` |
| `PUT /api/prefs` | `authapi.PrefsUpdate` `{"tree"}`: an empty field is left as it is; another value is a 400 |

The theme is saved in `~/.rux/theme.json` (no file means the default). Each change is published on the
pack feed (`GET /api/pack/stream`) as a `theme` event with the new `ThemeInfo`, and each rename or
mascot change as a `persona` event with the new `Persona`. Clients that don't hold the feed open (the
web app with a thread or a form open) pick a change up on their next poll, within ten seconds.
The tree rendering is saved in `~/.rux/prefs.json` (no file means `all`) and goes out as a `prefs`
event with the new `Prefs`; the web app also keeps the last value locally, so its first paint is right.

Agents in threads reach `GET|PUT|DELETE /settings/theme`, `GET|PUT /settings/prefs`, `GET /settings/persona`,
`PUT /settings/persona/name` and `POST|PUT|DELETE /settings/persona/mascot` on the runner listener,
with `?thread=ID` and `Authorization: Bearer <thread token>`; anything else under `/settings` is 403.
