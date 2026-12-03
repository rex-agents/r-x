---
sidebar:
  order: 14
---

# Rex actions

Most rox and rix commands are Rex actions, so you can run them from the Rex app's palette, a key
binding or `rex do`. This is part of [rox-rex](rex-hook.md); rox doesn't need it.

`rox-rex install` writes `~/.config/rex/rox.lua` (or beside `$REX_CONFIG`) and adds a
`require("rox")` line to Rex's `init.lua`, then reloads Rex (`--no-reload` skips that). Each command
becomes an action named `PROGRAM_COMMAND`, for example `rox_up`, `rox_ls`, `rox_funnel_add`,
`rix_status`. Updates of rox, rix and rox-rex (and `rux update`) rewrite installed actions. The
actions run rox and rix by the path `PATH` gives them, so Homebrew's links keep working after an
upgrade.

## What you see

- **From the palette or a key**, every action runs in a split beside the current pane, in that
  pane's directory, and the split stays open so you can read the output. With no pane (an action
  bound in a fresh app), it opens a new session.
- **From `rex do`**, quick commands (`rox ls`, `rix status`, …) return their output instead: JSON
  ones as data, the rest as text, or the error output when the command printed nothing else.
  Interactive ones (`rox up`, `rox shell`, …) open a split as from the palette.
- Arguments the action needs are asked for: guests from a picker, choices from a list (with
  **Default**, which leaves the choice to the command), the rest as text. Switches that are on by
  default can be turned off (`rex do rox_… flag=false`).
- Actions that delete or expose something ask first: **Rox: Down** (deletes the guest and its
  workspace), **Rox: Funnel Add** (puts a port on the public internet), **Rix: Secret Rm** and
  **Rix: Secret Import**. `rex do` doesn't ask.

Two actions combine commands:

- **Rox: Add a Guest to the Rex App** (`rox_add_remote_host`) copies the guest's address and opens
  **Add Remote Host** in the app.
- **Rox: Open a Guest Port in the Browser** (`rox_open_port`) tunnels a guest's port to this
  machine (`rox tunnel add NAME PORT`) and opens it in the browser. From `rex do` it returns the URL.

Commands that make no sense from the app aren't actions: `rox self-update`, `rox skill install`,
`rix self-update`, `rix migrate` and `rix git-agent sock` (run them in a terminal).

## rox-rex install

```
rox-rex install [--no-reload]
rox-rex uninstall
rox-rex lua
```

- `install` sets the actions up (as above).
- `lua` prints the module.
- `uninstall` removes it.

`rox rex install|uninstall|lua` still works as a hidden command that forwards to `rox-rex`.
