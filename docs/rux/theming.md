---
sidebar:
  order: 13
---

# Settings and themes

Your authority has a theme (its name is its host's). You change it from a terminal (`rux theme`)
or by asking the lead. Every change goes through the authority, so every open screen updates at
once: the web app on your phone, `rux agent` on your Mac, and anything else attached.

## The theme

A theme is a **preset** plus optional **overrides** for single colors. The presets:

| Preset | Look |
| --- | --- |
| `rux` | quiet greys with a pink accent (the default) |
| `matrix` | black and phosphor green |
| `ember` | warm dark browns with orange |
| `ocean` | deep blue with cyan |
| `paper` | light: warm white with magenta |

These are the authority's themes. The web app and the terminal UI (`rux`) have their own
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
`rux authority tree` and `rux authority view` go through the runner listener's `/settings/…`
with the thread's own token, which reaches only these settings (see below). Thread agents are told
about the commands and to use them only when you ask.

The authority's name isn't a setting: it's the name of the machine it runs on, and follows it when
the machine is renamed (see [serve](serve.md#your-authoritys-name)). The installed app's icons are the
rux prompt (`>_`) in the theme's accent on its background.

## Tree rendering

`rux authority tree all|focused` (`GET`/`PUT /api/prefs` `{"tree"}`) picked how the classic TUI and
the old web app drew their WORK tree. Both are gone, and no screen reads the setting now.

## API

| Endpoint | Does |
| --- | --- |
| `GET /api/theme` | `authapi.ThemeInfo`: `preset`, `colors` (the overrides), `default`, `resolved` (every token's color), `tokens` and `presets` |
| `PUT /api/theme` | `authapi.ThemeUpdate` `{"preset", "colors"}`: a `preset` switches and drops overrides unless `colors` comes too; `colors` sets tokens (`#rrggbb` or `#rgb`, an empty value drops one). 400 says what's wrong. |
| `DELETE /api/theme` | back to the default theme |
| `GET /api/prefs` | `authapi.Prefs`: `{"tree": "all"\|"focused"}` |
| `PUT /api/prefs` | `authapi.PrefsUpdate` `{"tree"}`: an empty field is left as it is; another value is a 400 |

The theme is saved in `~/.rux/theme.json` (no file means the default). Each change is published on the
pack feed (`GET /api/pack/stream`) as a `theme` event with the new `ThemeInfo`. Clients that don't hold the feed open (the
web app with a thread or a form open) pick a change up on their next poll, within ten seconds.
The tree rendering is saved in `~/.rux/prefs.json` (no file means `all`) and goes out as a `prefs`
event with the new `Prefs`.

Agents in threads reach `GET|PUT|DELETE /settings/theme`, `GET|PUT /settings/prefs`, and `GET /settings/persona` (the
authority's name, read only) on the runner listener,
with `?thread=ID` and `Authorization: Bearer <thread token>`; anything else under `/settings` is 403.
