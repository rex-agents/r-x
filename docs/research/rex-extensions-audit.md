# Rex extensions audit: rox-rex and rux

Date: 2026-12-03, on main at 5e85a88. The fixes are on fix/rex-actions; see [After the fixes](#after-the-fixes-branch-fix-rex-actions) for the re-run.

There are two passes. **Part 1 (feasibility)** ran every action the way a user does. **Part 2** (further down) is the earlier static audit: what to keep, change, remove or add.

# Part 1: Feasibility, from running every action

## How it was run

Each tester had an isolated environment (`setup.sh`, outside the repo) with:

- its own HOME,
- a private Rex server,
- a real rux authority (`--backend local`, with a fake `claude` that answers "fake reply"),
- a project `demo` with two threads,
- both extensions installed the way the docs say (`rox rex install`, `rux rex install`).

Actions were run as Rex runs them: `rex do -s SESSION -b BLOCK --origin palette ACTION …`, from a terminal block whose directory is the `demo` checkout. Representative actions were also run from a plain shell with no session. Splits were captured with `rex capture`.

One real docker guest was launched (`rox_up backend=container`). It was ready in about 40 s; every guest action was run against it, and `rox_down` removed it. No Rex app was attached, so pickers answered `no_client`; the testers passed their arguments explicitly instead.

Testers:

- [run-rox](rux:thread/20261203-181828-92a59c): 31 rox + 22 rix actions.
- [run-rux-threads](rux:thread/20261203-181842-fa0978): pickers, threads, projects.
- [run-rux-authority](rux:thread/20261203-181854-1d5dc4): authority, theme, update.
- [codex-recheck](rux:thread/20261203-182750-871a52): re-ran a sample of each group's verdicts with Codex.

Evidence (about 220 captures) was kept in the audit guest, not in this repo.

**Cross-check:** Codex independently reproduced 15 of the testers' claims and contradicted none:

- `rux_thread_ls` returns its table through `rex do`.
- C2 (`null` from `rox_tunnel_ls`, `rox_service_status`, `rix_key_ls` and `rix_secret_ls`, with each message on stderr).
- C3 and its `process` fix.
- C6 on both rox and rux.
- C9, C11, C5 (logs), C7 (`rix_apply`) and C10.
- A second full docker lifecycle: up → shell `uname -a` → exec `{"output":"hi"}` → stop → down, with no confirmation.

It also found that `rox up` rejects a project whose origin is a local path ("Use an SSH or HTTPS Git remote"). That's expected rox behaviour, not a Rex issue.

The one claim no one could test is whether the Rex **app** ever renders an action's `result`. No app was attached here.

## Results: 95 actions (53 rox/rix, 41 rux, plus the missing `rox_add_remote_host`)

These counts are what a **palette user** sees. An action counts as "works" only if it shows its result or opens the right view.

| Outcome | rox | rix | rux | Total |
| --- | --- | --- | --- | --- |
| **Works**: visible, correct result (counting 5 that only failed for lack of a tool here: Tailscale, systemctl, an editor) | 18 | 7 | 8 | **33** |
| **Works silently**: the change happens, but the palette shows no confirmation | 2 | 8 | 11 | **21** |
| **Does nothing**: an action that exists to show something, and shows nothing | 8 | 6 | 10 | **24** |
| **Errors or wrong result** | 4 | 1 | 12 | **17** |
| **Hangs** | 0 | 0 | 0 | **0** (`foreground=true` errors after the 25 s cap) |

Seen through `rex do` instead, most of the "does nothing" actions print their output. 17 rox/rix actions print `null`, though, because their message goes to stderr.

## Why "Rux: List Threads" does nothing

The action runs and succeeds; the user just never sees its output. Step by step:

1. `rux_thread_ls` is a text-mode action (`internal/rexbridge/specs.go:17`). The bridge runs `rux thread ls` with `rex.exec` (`bridge.go:340`). It returns stdout as the action's result, `{ output = "<table>" }` (`bridge.go:452-455`).
2. rux prints the table, and its empty state, on **stdout**; stderr is empty. So the stdout/stderr bug isn't the cause here. `rex do --origin palette rux_thread_ls --json` exits 0 and prints the whole table (confirmed by Codex).
3. The app runs palette actions through `client.action`, which answers `{result, client_actions}`. Rex's API description says the client should *perform* `client_actions`. `result` is only "what the configuration file action returned"; nothing tells the app to show it, and no Rex doc says the palette displays it.
4. An action can't show text on its own: `rex.ui` has only `input` and `pick`, and `rex.ui.notify`/`rex.notify` are nil (checked by Codex).
5. The action asks no questions, so in the app it runs for about a second, its result is dropped, and nothing appears.

The same happens to every json/text action. One caveat: whether the app ever renders `result` couldn't be tested without the app. Running `rux_thread_ls` from the palette on a Mac would settle it.

**Fix:** for palette and key origins (`ctx.origin`), show the output instead of returning it. Codex verified that Rex keeps a split open after its command exits and shows the text. For list actions, a picker whose choice opens the item works better (`rux_thread_ls` → reuse `pick_agent{worker}` → open the thread). Keep returning `{output}` for `rex do` and API callers.

## Root causes, ranked by the number of actions they break

| # | Cause | Evidence | Actions hit | Fix | Effort |
| --- | --- | --- | --- | --- | --- |
| C1 | **The palette never shows json/text results.** The result goes back to the app, which drops it. | `bridge.go:446-456`; `rex api describe client.action`; `rex.ui` = `{input, pick}` | 45 (24 show nothing, 21 work silently) | When `ctx.origin` is `palette` or `key`, show the output in a split that stays open (e.g. `printf` the output, or rerun the command there), or use a picker for lists. Keep `{output}` for `rex do`. | M (once, in the generator) |
| C2 | **Text mode keeps only stdout.** rox and rix print status and empty states on stderr (`ui.writeLine`, `internal/ui/ui.go:144-150`). | `rox tunnel ls` prints `○ No tunnels` on stderr; the action returns `null` | 17 rox/rix (all `*_ls` with nothing to list, key/secret/account/sync/known-hosts setters, service status/uninstall, skill install, git-agent stop); `rox_exec` loses stderr | `run_quick` returns stdout plus stderr for text mode (`bridge.go:339-348`). Use `--json` where a command has it (`tunnel ls`, `secret ls`, `rix status`). | S |
| C3 | **The pane's directory is never found.** `pane_cwd` reads `cwd`, `working_directory` or `terminal.cwd` from `rex.session.list_blocks`, which has none of them, so commands run in the Rex server's directory and splits open in `$HOME`. | `bridge.go:328-337`; list_blocks fields: block_id, creator_name, flavor, host_id, label, placement, window_id | 11: `rox_up`, `rox_add`, `rox_cp`, `rux_thread_start`, `rux_claude`, `rux_codex`, 5× `rux_project_*`. Also the default project of `rox_shell`/`rox_open` and where `rux_open*` splits open | `rex.call("block.method", {session_id=ctx.session_id, block_id=ctx.block_id, method="process"}).foreground.cwd`. Tested by run-rox, run-rux-threads and Codex. (`com.superlogical.terminal.pwd` returned nothing.) | S |
| C4 | **Optional and variadic arguments are never asked for from the palette.** Only required ones get an input (`bridge.go:406`). | `rux_thread_budget` can show a budget but not set one; `rux_project_*` can't pick a project | 7 | Pickers for projects and threads; an input for the "set" value | S-M |
| C5 | **Flags rux parses by hand aren't declared,** so the bridge can't pass them. | `rux/rex.go:43-52`; `authority.go:141` (`-f`) | 5: `rux_authority_logs` (never follows), `rux_claude`/`rux_codex` (`lead`/`project`/`model` rejected), `rux_project_zone` (`clear`), `rux_project_skills`/`authority_skills` (`--all`/`--default`) | Declare them in the flag sets (`cli.go:421-430,488`), or allow fixed extra args in `Spec` | S |
| C6 | **The optional picker's "Default" item has an empty id,** which Rex rejects before it looks for the app. | `bridge.go:372`: `rex.ui.pick: items[1]: id is required` (confirmed by Codex) | 3: `rox_up` with no backend, `rux_authority_tree`, `rux_authority_view` | Use the sentinel id `__default` and map it back to nil (`bridge.go:372,405`) | S |
| C7 | **Splits get the login shell's PATH,** not the Rex server's. | `rix/guest.go:19-27` looks for rox on PATH | `rix_apply` fails ("Install rox…"); `rix_auth`/`rux_open_native`/`rux_claude` may report "not installed" for tools outside the login PATH | Pass `ROX_BIN=BIN.rox` (and PATH) in the block's env and in `rex.exec` (`bridge.go:340,462`) | S |
| C8 | **There's no session from a plain shell.** `new_window` without a session fails "session_id is required". | `bridge.go:464-473`, `rux.go:183-192` | Every terminal action, but only from `rex do` in a plain shell; the app always has a session | Fall back to `rex.session.new{}` | S |
| C9 | **False booleans are dropped** (`if v then`). | `bridge.go:430` | `rux_authority_start review=false github=false`, and every flag that defaults to true | Emit `--flag=false` | S |
| C10 | **Hidden command skipped before its custom action.** | `bridge.go:116`, `specs.go:33`, `rox/cli.go:564` | `rox_add_remote_host` doesn't exist | Emit custom actions for hidden commands, or attach it to `rox-rex add-host` | S |
| C11 | **Long commands in text mode hit the 25 s `rex.exec` cap.** | `bridge.go:339-342` | `rux_authority_start foreground=true` (kills the authority after 25 s) | Hide `foreground`, or run it in terminal mode | S |
| C12 | **Agent pickers miss targets.** `rux_open_manager` lists only managers that already have a thread, and says "No rux agents to open…" when projects exist. | `rexbridge/rux.go:131`, `open.go:130` | `rux_open_manager` (and the message in `rux_open_subagent`) | List projects without a manager (opening one starts it); fix the message | S |

**Fixes that repair the most actions:**

1. **C1 + C2 together** (show output in a split or picker for palette/key, with stderr included): 45 actions go from invisible to visible.
2. **C3** (pane directory through the block's `process` method): 11 actions stop failing, and splits open in the project.
3. **C5 + C6 + C9** (flag handling in the generator): about 9 more.

These six changes, all in `internal/rexbridge/bridge.go` plus a few flag declarations in rux, would bring about 90 of the 95 actions to "works".

## Feasibility per action

Verdict: **works** (no change) · **small fix** (works as designed after an S change) · **redesign** (needs a different interaction: a picker or split, not a returned value) · **remove**.

### rox (31 + `rox_add_remote_host`)

| Action | What the user sees | Cause | Fix | Verdict | Effort |
| --- | --- | --- | --- | --- | --- |
| rox_up | No backend: error `rex.ui.pick: items[1]: id is required`. With a backend, from a project pane: `✗ rox: --clone-here … run from a checkout`, or a guest with no project. With `cwd_dir`: guest ready in about 40 s | C6, C3 | Sentinel id; pane cwd | small fix | S |
| rox_add | `✗ rox: …/home is not inside a Git checkout` (works with `repo=`) | C3 | Pane cwd | small fix | S |
| rox_ls | Palette: nothing (`rex do`: correct JSON) | C1 | Guest picker → action menu (see `rox_guests` in Part 2) | redesign | M |
| rox_inspect | Palette: nothing | C1 | Show the record in a split | redesign | S |
| rox_reconnect | Split: `● ready` | – | – | works | – |
| rox_start | Split: `✓ Started` | – | – | works | – |
| rox_stop | Split: `✓ Stopped`; a dead split is left open | `on_completion=false` (`bridge.go:462`) | Close on success | works | S |
| rox_down | Split: `✓ Deleted the container ✓ Removed`, with no confirmation | – | Confirm first | works (add a confirmation) | S |
| rox_shell | Interactive guest shell; with a command, its output | – | – | works | – |
| rox_open | Split: "No hook provider opened a shell, so opening one here" + shell | – | – | works | – |
| rox_exec | Palette: nothing; stderr dropped | C1, C2 | Run it in a split from the palette | redesign | S |
| rox_forward | Split: `✓ http://localhost:3000 → port 3000 … Ctrl-C to stop` | – | – | works | – |
| rox_cp | `✗ rox: No file f.txt` for relative paths | C3 | Pane cwd | small fix | S |
| rox_funnel_add | `✗ Install Tailscale…` (test machine) | no Tailscale here | Confirm before exposing publicly | works | S |
| rox_funnel_remove | Split: `○ … has no funnel for port 3000` | – | – | works | – |
| rox_funnel_ls | `null` | C2, C1 | `--json` + show | small fix | S |
| rox_serve_add | `✗ Install Tailscale…` (test machine) | no Tailscale here | – | works | – |
| rox_serve_remove | Split: `○ … has no serve` | – | – | works | – |
| rox_serve_ls | `null` | C2, C1 | Same | small fix | S |
| rox_tunnel_add | Split: `✓ http://127.0.0.1:37603 → port 8080`; a dead split is left open | the tunnel outlives the split | json mode + open the URL (`rox_open_port`) | works | S |
| rox_tunnel_remove | Split: `✓ Removed 1 tunnel` | – | – | works | – |
| rox_tunnel_ls | `null` when empty; text when not | C2, C1 | `--json` + picker | small fix | S |
| rox_template | `backend=ls` works; the picker offers only macos/linux | `specs.go:34` | Add `ls` | works | S |
| rox_config | Editor in a split (no `vi` here) | no editor here | – | works | – |
| rox_config_tailscale | Split: `? Tailscale auth key:` | – | – | works | – |
| rox_service_install | `✗ Install systemctl…` (test machine) | no systemctl here | C2 for its success message | works | S |
| rox_service_uninstall | `null`; claims "Removed" even when it was never installed | C2 | Show the output | small fix | S |
| rox_service_status | `null` | C2, C1 | Show the output | small fix | S |
| rox_skill_install | `null` (installed silently) | C2 | Show the output, or remove (Part 2) | remove | S |
| rox_self_update | Split: "development build" message (no update) | – | Fold into `rux_update` (Part 2) | remove | S |
| rox_hooks | Palette: nothing | C1 | Show the output in a split | small fix | S |
| rox_add_remote_host | `no action named "rox_add_remote_host"` | C10 | Generate it, attached to `rox-rex add-host` | small fix | S |

### rix (22)

| Action | What the user sees | Cause | Fix | Verdict | Effort |
| --- | --- | --- | --- | --- | --- |
| rix_apply | Split: `Install rox: rix reaches guests only through rox exec ✗ Could not apply the vault` | C7 | `ROX_BIN`/PATH in the split's env | small fix | S |
| rix_auth | Split: token prompt (says Claude Code isn't installed: PATH) | C7 | Same | works | S |
| rix_config | Editor in a split (no `vi` here) | no editor here | – | works | – |
| rix_git_agent_start | Split: `✓ Git agent … holds id_test` | – | – | works | – |
| rix_git_agent_stop | `null` (stopped) | C2 | Show the output | small fix | S |
| rix_git_agent_sock | Palette: nothing (a socket path) | C1 | – | remove | S |
| rix_key_add | `null` (added) | C2 | Show the output | small fix | S |
| rix_key_ls | `null` when empty; palette: nothing | C2, C1 | Picker | small fix | S |
| rix_key_remove | `null` (removed) | C2 | Show the output | small fix | S |
| rix_known_hosts_set | `null` (set) | C2 | Show the output | small fix | S |
| rix_known_hosts_clear | `null` (cleared) | C2 | Show the output | small fix | S |
| rix_secret_set | Split: `? NAME:` → `✓ Saved` | – | – | works | – |
| rix_secret_ls | `null` when empty; palette: nothing | C2, C1 | `--json` + picker | small fix | S |
| rix_secret_rm | `null`, even for a name that doesn't exist | C2 | Show the output; confirm first | small fix | S |
| rix_secret_import | Split: `✓ Stored … ✓ Removed …/s.env` (deletes the source file by default) | – | Confirm, or keep the file by default | works (add a confirmation) | S |
| rix_account_ls | `null` | C2, C1 | Show the output | small fix | S |
| rix_account_rm | `null` | C2 | Show the output | small fix | S |
| rix_sync_set | `null` on success; a bad item shows an error | C2 | Show the output | small fix | S |
| rix_sync_show | Palette: nothing | C1 | Split | small fix | S |
| rix_status | Palette: nothing (`{"schema":1}`) | C1 | Split or picker | redesign | S |
| rix_migrate | Split: `○ Nothing to migrate` | – | One-off; remove (Part 2) | remove | S |
| rix_self_update | "development build" message | – | Fold into `rux_update` | remove | S |

### rux (41)

| Action | What the user sees | Cause | Fix | Verdict | Effort |
| --- | --- | --- | --- | --- | --- |
| rux_open | Agent picker (needs the app); `agent=lead` → a working rux view split | split opens in `$HOME` (C3) | Pane cwd | works | S |
| rux_open_view | `agent=THREAD` → a live conversation with its composer (`❯ say hi … fake reply`) | – | – | works | – |
| rux_open_native | Split: "handing … to its native harness". Here `claude` wasn't on the login PATH (C7); from a plain shell the handoff worked and handed back | C7 (test machine) | Pass the resolved harness path | works | S |
| rux_open_lead | Split with the lead's view; asks rux view or native first | – | – | works | – |
| rux_open_manager | No args: "No rux agents to open. Start a thread…" even though project `demo` exists | C12 | List projects without a manager | small fix | S |
| rux_open_thread | `agent=ID` → a live conversation split | – | – | works | – |
| rux_open_subagent | "No rux agents to open. Start a thread…" when there are threads but no sub-agents | C12 (message) | Remove; `rux_open` lists sub-agents | remove | S |
| rux_tui | Split with the authority TUI (daily view, demo, threads) | – | – | works | – |
| rux_claude | Split starts Claude Code from `$HOME`, so it's always the lead, never the pane's project manager. `lead=`/`project=`/`model=` → "no argument named" | C3, C5 | Pane cwd; declare the flags | small fix | S |
| rux_codex | Same as `rux_claude` | C3, C5 | Same | small fix | S |
| rux_thread_ls | **Palette: nothing** (`rex do`: the full table) | C1 | Thread picker that opens the chosen thread | redesign | S |
| rux_thread_start | Split: "name a project with --project … this directory isn't a project's checkout" from the demo pane; works with `project=demo` | C3 | Pane cwd; open the new thread's view | small fix | S |
| rux_thread_archive | Asks for IDs as text; archives with no confirmation and no result | C1, C4 | Thread multi-picker + confirm + show the result | small fix | S |
| rux_thread_usage | Asks for an ID; then nothing | C1, C4 | Thread picker; show the usage in a split | redesign | S |
| rux_thread_budget | Asks for an ID; then nothing; can't set a limit | C1, C4 | Picker + limit input; show the result | redesign | S |
| rux_project_ls | Palette: nothing | C1 | Project picker → its settings | redesign | S |
| rux_project_zone | Error: "name a project (rux project ls); this directory has no origin remote…" from the demo pane; `clear` rejected | C3, C4, C5 | Pane cwd; project picker; declare `--clear` | small fix | S |
| rux_project_accounts | Error: "this directory isn't one of the authority's" | C3, C4 | Same | small fix | S |
| rux_project_workspace | Error: "has no origin remote…" | C3, C4 | Same | small fix | S |
| rux_project_budget | Same error | C3, C4 | Same | small fix | S |
| rux_project_skills | Same error; `--all`/`--default` not exposed; `--choose` is interactive | C3, C4, C5 | Same; declare the flags | small fix | S |
| rux_authority_start | Starts the authority (on the default ports and backend, not the last-used flags); palette shows nothing. `review=false`/`github=false` are ignored; `foreground=true` errors after 25 s | C1, C9, C11 | Show the result; emit `=false`; hide `foreground` | small fix | S |
| rux_authority_stop | Stops it; palette shows nothing | C1 | Show the result | works (silently) | S |
| rux_authority_status | Palette: nothing when running; an error "authority: not running" when stopped | C1; exit 1 (`authority.go:290`) | Terminal mode | small fix | S |
| rux_authority_caps | Palette: nothing | C1 | Terminal mode | small fix | S |
| rux_authority_skills | Works silently; `--all`/`--choose` only as raw words | C1, C5 | Declare the flags | works (silently) | S |
| rux_authority_logs | A split prints the log once and exits; title says "Follow" | C5 (`authority.go:141`) | Pass `--follow` | small fix | S |
| rux_authority_rename | Works silently | C1 | Show the result | works (silently) | S |
| rux_authority_tree | No argument: error `rex.ui.pick: items[1]: id is required` | C6 | Sentinel id | small fix (or remove, Part 2) | S |
| rux_authority_view | Same error | C6 | Same | small fix (or remove) | S |
| rux_authority_push_devices | Palette: nothing | C1 | – | remove (Part 2) | S |
| rux_authority_push_test | Errors show ("no registered device"); success would be silent | C1 | – | works | – |
| rux_authority_push_revoke | Asks for a device as text; errors show | C1 | – | remove (Part 2) | S |
| rux_authority_push_contact | Works silently | C1 | – | remove (Part 2) | S |
| rux_theme | Palette: nothing | C1 | Fold into `theme_use` | remove | S |
| rux_theme_presets | Palette: nothing | C1 | Make it `theme_use`'s picker | remove | S |
| rux_theme_use | Free-text input, not a picker of the 6 presets; works silently | no `Choices` (`rux.go:49`) | Add the preset choices | small fix | S |
| rux_theme_set | Works silently (needs a JSON array) | C1 | – | works (silently) | – |
| rux_theme_reset | Works silently | C1 | – | works (silently) | – |
| rux_version | Palette: nothing | C1 | – | remove | S |
| rux_update | Split: the "development build" notice here; the `[Y/n]` prompt runs in the split's terminal | – | Refresh both modules after updating (Part 2, X3) | works | S |

### Can't work in Rex?

No action is infeasible in Rex. Every failure has a cause in the bridge, and a fix in it or in a rux flag declaration. The removals proposed above are for value, not feasibility (see Part 2). The picker steps (`no_client` without an app attached) are the one gap left: they need a run in the Rex app.

## After the fixes (branch fix/rex-actions)

The same run was repeated after the fixes, in a fresh environment with the new binaries: `rex do -s SESSION -b BLOCK --origin palette ACTION …` for every action, from a block in the `demo` checkout, against one real docker guest. Each split was captured. No app was attached, so confirmations and pickers answer `no_client`. Those actions were given their arguments, and the ones that ask first were also run with `--origin cli`, which doesn't ask, to check what they do.

Fourteen actions were removed (listed below) and one was added (`rox_open_port`): 95 − 14 + 1 = 82.

| Outcome | Before (95) | After (82: rox 31, rix 19, rux 32) |
| --- | --- | --- |
| Works, output visible | 33 | 82 |
| Works silently | 21 | 0 |
| Does nothing | 24 | 0 |
| Errors | 17 | 0 |
| Hangs | 0 | 0 |

"Works" includes six actions that stop with a clear message because the test machine lacks the tool they need: no `vi` (`rox_config`, `rix_config`), Tailscale (`rox_serve_add`, `rox_funnel_add`), systemd (`rox_service_install`), or a tailnet address (`rox_add_remote_host`). It also includes `rox_add`, whose test repository has no `main`. Each counted as "works (env)" before too.

What changed for the user:

- **Rux: List Threads** opens a split with the thread table. Every quick command does the same from the palette or a key. From `rex do` it still returns the output, falling back to stderr when stdout is empty, so `rox_funnel_ls` and `rix_key_ls` no longer return `null`.
- Splits start in the pane's directory (from the block's foreground process). `rox_cp f.txt` and `rox_up --clone-here` work without `cwd_dir`.
- With no session (a plain shell, or a key in a fresh app), an action opens a new session instead of failing with `session_id is required`.
- **Rox: Down**, **Rox: Funnel Add**, **Rix: Secret Rm**, **Rix: Secret Import** and **Rux: Archive a Thread** ask first.
- Thread actions (`usage`, `budget`, `archive`) pick from the threads, not the guests. Choice pickers' **Default** has an id. `rux_theme_use` offers the presets.
- Switches that default to on can be turned off (`review=false` becomes `--review=false`). `rux_claude`/`rux_codex` take `lead`, `project` and `model`. `rux_project_zone|accounts` take `clear`. `rux_authority_logs` follows. `rux_authority_start` no longer offers `--foreground`, which never returned.
- The hidden `rox add-remote-host` keeps its action, **Rox: Add a Guest to the Rex App**.
- Modules run rox, rix and rux by their `PATH` links, not the versioned Homebrew files behind them. `rux update` rewrites both modules.
- New: **Rox: Open a Guest Port in the Browser** (`rox_open_port`) tunnels a port and opens it in the app's browser. From `rex do` it returns the URL. In this run the tunnel and URL worked; opening the browser needs the app.

Removed:

- `rux_open_subagent` (`rux_open` lists sub-agents).
- `rux_authority_tree`, `rux_authority_view`, `rux_authority_push_devices|revoke|contact`.
- `rux_version`, `rux_theme`, `rux_theme_presets`.
- `rox_skill_install`, `rox_self_update`, `rix_self_update`, `rix_migrate`, `rix_git_agent_sock`.

Not checked here: the app's own rendering of a split and its pickers, and `client.url.open` (headless runs have no client to deliver it to).

# Part 2: Static audit (first pass)

Method: three read-only auditors worked in parallel: a Claude auditor for each extension and Codex as an independent second opinion over both. The lead cross-checked their disagreements against the code. All of them generated the modules from current source (`rox-rex lua`, `rux rex lua`), loaded them into a private Rex server (`rex config check`: 53 rox/rix actions, 41 rux actions), and ran json and text actions with `rex do`. Terminal actions were run with a session (`-s`). No guests were launched. Actions that need a real guest, the desktop pickers and the native handoff were checked by reading the code, not by running them. `go test ./internal/roxrex/ ./internal/rexbridge/` and `go test ./internal/rux/ -run 'Rex|Bridge'` pass.

Auditor threads: [rox-audit](rux:thread/20261203-173224-5d6769), [rux-audit](rux:thread/20261203-173231-9d8f33), [codex-critic](rux:thread/20261203-173239-3e97fd).

## Cross-cutting problems (both extensions)

Both modules are generated by `internal/rexbridge`, so these affect every action of a given mode.

| # | Problem | Evidence | Fix | Effort |
| --- | --- | --- | --- | --- |
| X1 | **Text-mode actions drop their messages.** `run_quick` returns only stdout. rox, rix and rux print status and empty-state messages to stderr through `ui`. | `internal/rexbridge/bridge.go:339-347,452-455`; `internal/ui/ui.go:144-150`. `rox tunnel ls` prints `○ No tunnels` on stderr and nothing on stdout. `rex do rox_service_status`, `rox_tunnel_ls`, `rox_serve_ls`, `rox_funnel_ls` and `rix_key_ls` returned `true` or null. (All 3 auditors and the lead reproduced this.) | Return stderr as well, or set `NO_COLOR`/a flag that sends `ui` lines to stdout. Better still, use `--json` where the command has it. | S |
| X2 | **Terminal-mode actions fail from `rex do` without a session.** The fallback calls `rex.session.new_window{layout}` with no session, and Rex answers `session_id is required`. | `bridge.go:464-473`, `rexbridge/rux.go:183-192`. `rex do rox_template backend=ls`, `rux_tui` and `rux_open_lead` failed; with `-s SESSION` they worked. | Fall back to `rex.session.new{}` (a new session) when there is no block or session. Fix the header and README text that promise "a new window". | S |
| X3 | **Modules go stale after `rux update`.** Both modules store symlink-resolved binary paths (`binaryFor` → `sys.Resolve`, `roxrex/bridge.go:25-35`; `selfExe` → `EvalSymlinks`, `rux/agents.go:1082-1090`, `rux/rex.go:65-74`). With the Homebrew cask those paths point into a version directory that an upgrade removes. `rox self-update` and `rix self-update` run `rox-rex install --refresh` (`rox/cli.go:32`, `rix/cli.go:30`), but `rux update`, the documented way to update all four, refreshes neither module. `RefreshRexBridge` has no caller (`rux/rex.go:83`). | Lead's grep. This is likely but untested here: the guest has no brew. | Store the PATH symlink (`/opt/homebrew/bin/rux`), not the resolved file. Have `rux update` call `RefreshRexBridge` and `rox-rex install --refresh` afterwards. | S |
| X4 | **Flags the mode sets still appear as arguments.** json-mode actions expose `json` (`rox_ls`, `rox_inspect`), and text-mode `rux_thread_ls` exposes `json` and returns its JSON as a string. | Generated `rox.lua` and `rux.lua` | Drop `json` from the args of json-mode actions. Make actions that have `--json` use json mode. | S |
| X5 | **Specs aren't checked for staleness.** `Missing()` only checks one way, so specs for hidden or removed commands (`add-remote-host`, `rex*`) go unnoticed. | `rexbridge/specs.go:33,46-50`, `:98-118` | Add the reverse test: every spec key must name a visible command, or be marked `Skip`. | S |

## rox extension (`rox-rex`: 31 rox + 22 rix actions)

| Action | Works? (evidence) | Verdict | Suggestion and user value | Effort |
| --- | --- | --- | --- | --- |
| `rox_add_remote_host` | **No.** Never generated: `add-remote-host` is now a hidden forwarder (`rox/cli.go:564`), and `Actions` skips hidden commands before it looks at `Custom` (`bridge.go:116`). `rex do rox_add_remote_host` → "no action named". Its body also calls `pbcopy` (macOS only). Docs, `SKILL.md:58` and the error at `roxrex/hosts.go:285` still point to it. | change | Re-attach the custom Lua to `rox-rex add-host`: add rox-rex's own commands to the bridged programs, or emit custom actions without a command. It's the only way to put a guest in the app's sidebar from the palette. | S |
| `rox_up` | Yes from a pane (argv matches `rox up [BACKEND] [-- CMD]`); fails headless (X2) | keep | The core action. Fix X2 so `rex do rox_up` works from scripts, as the README shows. | S |
| `rox_add` | Spec matches `rox add NAME [-- CMD]` (`specs.go:14`) | keep | - | - |
| `rox_ls` | Yes: `{"guests":{},"schema":1}` | change | Its main use is the picker. Drop the `json` arg (X4); return `[]` when empty. | S |
| `rox_inspect` | Yes: bad names pass the error through | change | Drop `json` (X4). | S |
| `rox_reconnect`, `rox_start`, `rox_stop` | Specs match (`specs.go:16-18`); not run (would need a guest) | keep / change | Filter the picker by phase (start: stopped; stop: running). Run `stop` in text mode, so no split is left over. | S |
| `rox_down` | Spec matches `rox down [NAME]` | change | Destructive and one palette tap away: ask for confirmation in Lua (`rex.ui.pick` yes/no) before running it. | S |
| `rox_shell` | Spec matches `shell NAME [PROJECT] [-- CMD]` | keep | The guest "attach" action. | - |
| `rox_open` | Matches; the hook selects the session, then an empty split stays open | change | Use text mode: it's quick, and the split is clutter. | S |
| `rox_exec` | Yes with `--args '{"command":[...]}'`; capped at 25 s | keep | Say in the description that `command` is an array. | S |
| `rox_forward` | Matches; runs in the foreground, so terminal mode fits | keep | Say in its title that it lasts while the split is open, unlike `tunnel add`. | S |
| `rox_cp` | Matches; relative paths resolve from the pane's cwd | keep | - | - |
| `rox_tunnel_add` | Matches; the tunnel outlives the command, so the split is pointless | change | Use json mode and offer to open `http://127.0.0.1:LOCAL` (see new action R1). | S |
| `rox_tunnel_ls`, `rox_serve_ls`, `rox_funnel_ls` | **Returns nothing** (X1) | change | Use `--json` and render a list (or the picker for R1). | S |
| `rox_tunnel_remove`, `rox_serve_add/remove`, `rox_funnel_add/remove` | Specs match (`specs.go:23-30`); not run (would need a tailnet) | change | Pick the port from the existing ones rather than typing it. `funnel_add` exposes a port publicly: say so in the title and confirm. | M |
| `rox_template` | Works with a session (`backend=ls` printed the list) | change | Add `ls` to the choices (`specs.go:34` lists only macos and linux). | S |
| `rox_config`, `rox_config_tailscale` | Terminal and editor; fine | keep | - | - |
| `rox_service_install/uninstall/status` | Status **returns nothing** (X1) | keep / change | Fix X1. These are set-once actions but harmless. | S |
| `rox_hooks` | Yes: returned the hook card | keep | A useful diagnostic. | - |
| `rox_skill_install` | Spec matches | remove | Rarely run; `rox self-update` already updates the skill. Removing it trims the palette. | S |
| `rox_self_update`, `rix_self_update` | Work, but update one binary of four | remove | `rux update` updates all four together, and is the documented path. Keep one "Update" action (`rux_update`, once X3 is fixed). | S |
| `rix_auth` | Terminal; the secret is typed in the split | keep | - | - |
| `rix_secret_set/ls/rm/import` | `ls` and `rm` lose their messages (X1) | keep | Fix X1. `rm`: confirm first. | S |
| `rix_key_add/remove/ls`, `rix_known_hosts_set/clear` | `rix_key_ls` returned `true` (X1) | keep | Fix X1. Set-once actions, but harmless. | S |
| `rix_account_ls/rm` | Text mode (X1 applies) | keep | - | S |
| `rix_sync_set/show` | Text mode | keep | - | - |
| `rix_apply`, `rix_status` | Specs match; `status` is json | keep | Useful when a guest's credentials look wrong. | - |
| `rix_git_agent_start/stop/sock` | Specs match | change / remove | `sock` is a debug leftover: remove it. `start`/`stop` are rarely needed by hand: consider removing them too. | S |
| `rix_config` | Editor; fine | keep | - | - |
| `rix_migrate` | Spec matches | remove | One-off migration from Python rox. Nobody needs it in the palette now. | S |

### Docs vs code (rox)

- `internal/rexbridge/bridge.go:302-318` (the header of the generated `rox.lua`) says `rox rex lua`/`rox rex install`; it should say `rox-rex lua`/`rox-rex install`. It also says terminal actions open "a new window" without a pane (X2).
- `docs/rox/rex-actions.md:12` and `docs/rox/rex-hook.md:42` say *every* rox and rix command becomes an action. Hidden and skipped ones don't. The page also doesn't explain the three modes, the guest picker, or that terminal actions need a session.
- `docs/rox/shell-and-files.md:11-21` and `docs/rox/index.md:75,96` present `rox add-remote-host` as a live command; it's a hidden forwarder (as `rex-hook.md:49` says). `internal/assets/skills/rox/SKILL.md:54,58` tells agents to run `rox rex install` and `rox add-remote-host`.
- `internal/roxrex/hosts.go:285` tells users to run "Rox: Add a Guest to the Rex App" from the palette; that action doesn't exist.
- README.md:108 shows `rex do rox_up …` from a plain shell, which fails (X2).

## rux extension (41 actions: 7 hand-written pickers + 34 generated)

| Action | Works? (evidence) | Verdict | Suggestion and user value | Effort |
| --- | --- | --- | --- | --- |
| `rux_open` | Yes: argv `rux agent ID [--authority] [--native [--force]]` matches `open.go:153`. A session-scoped probe opened a split. Without an agent, a headless call reports that one is needed. | change | The core action. Add a third mode, **Shell in its guest** (`rox shell GUEST`; `--list --json` already has `guest`). For a thread owned by another authority in the pack, pass that authority's URL: the JSON carries only its name, and the native handoff must run against the owning authority (`docs/rux/rex.md:96`). Likely broken for those threads; not tested. | S |
| `rux_open_view`, `rux_open_native` | Yes (the same code with the mode fixed) | keep | Worth having for key bindings. | - |
| `rux_open_lead` | Yes from a pane; fails headless (X2) | keep | The most-used target. | - |
| `rux_open_manager` | Partly: it lists only managers that already have a thread (`open.go:126-131`) | change | Also list projects with no manager thread yet (opening one starts it). Default to the manager of the pane's checkout. | S |
| `rux_open_thread` | Yes | keep | Rank active and waiting threads first. | S |
| `rux_open_subagent` | Yes | remove | `rux_open` already lists sub-agents under their thread. All 3 auditors agree. | S |
| `rux_tui` | Yes from a pane; `--simple` is handled (`cli.go:647-655`); fails headless (X2) | keep | Fix X2. | S |
| `rux_claude`, `rux_codex` | Default route works; `lead=true`/`project=`/`model=` are **rejected** ("no argument named"): those flags are parsed by hand, so the adapter never sees them (`rux/rex.go:43-52`, `cli.go:421-430`) | change | Declare `--lead`, `--project` and `--model` so they become arguments. Otherwise, from a project checkout, the action can't start the lead. | S |
| `rux_thread_ls` | Yes, text | change | Returns `--json` output as a string (X4). The pickers handle navigation; make it json mode, or remove it. | S |
| `rux_thread_start` | Yes (terminal; flags go before the prompt, as `threadcli.go:40` requires) | change | `prompt` is required, so `prompt_file=` alone fails. Open the new thread's rux view when it starts (see U6). | S |
| `rux_thread_archive` | Matches `thread archive THREAD...` | change | Removes guests from typed IDs with no confirmation. Use the thread picker (multi-select) and confirm first. | S |
| `rux_thread_usage`, `rux_thread_budget` | Match; IDs are typed by hand. Budget's title promises `--usd/--tokens/--task`, but the palette never asks for them. | change | Use the thread picker, and add an input for the limit, so the palette can set a budget, not only show one. | S |
| `rux_authority_start` | Yes in the background; with `foreground=true` it **hangs until the 25 s cap kills it** | change | Drop `foreground` from the action, or run it in a terminal split. | S |
| `rux_authority_stop` | Yes | keep | - | - |
| `rux_authority_status` | Works while the authority runs; when it's stopped, it **fails the action** (`authority: not running`) | change | Report "stopped" as a result rather than an error. | S |
| `rux_authority_logs` | **Wrong**: titled "Follow the Authority's Log", but it prints once and exits; `-f` isn't passed (`authority.go:141-146`) and can't be | change | Pass `--follow` (terminal mode is already right). | S |
| `rux_authority_caps`, `rux_authority_skills`, `rux_authority_rename` | Text mode; match | keep | Low frequency but fine. | - |
| `rux_authority_tree`, `rux_authority_view` | Text mode; match | remove | Display toggles that are easier to set in the TUI and web settings. | S |
| `rux_authority_push_devices/test/revoke/contact` | Text mode; match | remove | Four rarely used entries; the settings UI covers them. Keep at most `push_test`. | S |
| `rux_project_ls` | Yes, text | keep | - | - |
| `rux_project_zone/accounts/workspace/budget/skills` | Match; but `zone clear=true` is **rejected** (the hand-parsed flags aren't declared) | change | Declare `--clear`/`--json`. Use the project picker for `project?`. | S |
| `rux_theme`, `rux_theme_presets`, `rux_theme_use`, `rux_theme_reset`, `rux_theme_set` | Yes (`theme_presets` returned 6 presets) | change | Give `theme_use` a picker of the presets, and fold `theme_presets` into it. | S |
| `rux_version` | Yes (`{output: "rux development"}`) | remove | A one-liner; `rux_update` already shows the version it updates from. | S |
| `rux_update` | Terminal; works | change | Make it the single update action, and refresh both modules afterwards (X3). | S |

### Docs vs code (rux)

- `docs/rux/rex.md:65` lists `rux_agent`, `rux_lead` and `rux_skill_install`. None exists: `agent` is replaced by `rux_open` (`rexbridge/rux.go:11`), and `lead`/`skill` are skipped (`rux.go:62`). `rex do` answers "no action named". The page also leaves out about 20 actions that do exist.
- `docs/rux/rex.md:67` says rux can rewrite `rux.lua` when it updates. Nothing does (X3).
- `docs/rux/rex.md:52` says all seven pickers take `native` and `force`. In `_view`/`_native` the fixed mode wins, and `force` applies only to native.
- `docs/rux/rex.md:32`: the `--list` JSON fields leave out `archived`.
- `internal/rexbridge/rux.go:85`: the header example `agent=t-3f2a9c` isn't a real thread ID format. `rux.go:29` (logs "Follow") and `:22,43` (budget options) promise behaviour the actions lack.
- `internal/rux/rex.go:19`: the comment says the pickers use `rux agent --pane`; they call `rex.session.new_split` directly.

## Proposed new actions, ranked by value

| Rank | Action | What it does | User value | Effort |
| --- | --- | --- | --- | --- |
| 1 | `rux_answer` (rux) | Lists pending `request_decision` prompts and `rux ui --ask` questions across threads, and answers them with `rex.ui.pick`/`rex.ui.input`. The API exists (`POST /api/threads/{id}/decision`, `…/ui/{ui}/answer`); there's no CLI command or action yet. Decisions with side effects (`open_pr`) keep their confirmation step. | Unblocks waiting agents without leaving the terminal. Today that takes the web app or a phone. | M |
| 2 | `rox_open_port` (rox) | Picks a guest and port, runs `rox tunnel add --json` (or reuses a serve/tailnet URL), then `rex open URL` on the client. | Previewing a dev server is the most common thing people do with a guest. | S-M |
| 3 | `rux_open_review` (rux) | For the chosen thread, reads `GET /api/threads/{id}/reviews` and opens the live review link with `rex open`. | One step from a terminal to the running app and its notes. | S-M |
| 4 | Shell mode in `rux_open` / `rux_shell` (rux) | `rox shell GUEST [PROJECT]` for the chosen agent's guest, through the owning authority. | Inspect or fix a thread's environment directly. Not the same as the native harness. | S |
| 5 | `rux_attention` (rux) | One picker of agents that need you: waiting for input, budget hit, native, failed or asleep. Choosing one opens it. | A pack-wide inbox in the palette. | M |
| 6 | `rux_interrupt` / `rux_wake` (rux) | Interrupt a thread's turn or its agents, or wake a sleeping thread. The APIs exist (`/interrupt`, `/agents/interrupt`, `/wake`); there's no CLI command. | Covers the stuck-thread and asleep-guest cases without the web app. | S-M |
| 7 | `rox_guests` (rox) | One guest picker, then a second pick: Shell, Open in app, Open port, Stop, Start, Reconnect, Remove (with confirmation), Inspect. Include guests on other hosts (`rox ls --all`). | One palette entry instead of about ten that each re-pick the guest. | M |
| 8 | `rux_pack` (rux) | Read-only pack status: members, leader, vault host, degraded members (`quorum status` or the pack API). | See pack health without the TUI. | S |
| 9 | `rux_open_web` (rux) | Opens the chosen thread in the web app on the client (`rex open`). | Reach the full UI (diffs, PRs) from the palette. | S |
| 10 | `rox_logs` (rox) | A guest's provisioning and boot log. Needs a rox command first. | Debug a guest that failed to come up. | L |

## Disagreements and how they were resolved

- **`rux_open_view`/`_native`**: rux-audit suggested merging them into `rux_open`; codex-critic said keep them. **Keep**: they let a key binding skip the mode question.
- **Stale paths after an update (X3)**: only rux-audit raised this. The lead confirmed that `RefreshRexBridge` has no caller, that `rux update` runs neither refresh, and that rox-rex's module stores resolved paths too, so X3 covers both modules. It's still untested against a real cask upgrade.
- **Hand-parsed rux flags rejected** (`rux_claude lead=true`, `rux_project_zone clear=true`): found by codex-critic only. The lead confirmed it in the generated `rux.lua`: `rux_claude` has only `prompt` and `cwd_dir`.
- **Native mode for pack threads on another authority**: inferred from code and docs by rux-audit; not reproduced. Marked "likely".
