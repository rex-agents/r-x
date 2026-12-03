---
sidebar:
  order: 5
---

# Commands, help and `rux thread`

## Help

Every command has its own help, and all of these print it to stdout:

```sh
rux help thread          # also: rux thread --help, rux thread -h, rux thread help
rux help thread start    # also: rux thread start --help, rux thread help start
```

A command's help has its usage, what it does, its subcommands and its flags. `rux help` lists the
commands by group:

| Group | Commands |
| --- | --- |
| Talk to agents | `rux`, `rux --simple`, `rux agent`, `rux claude`, `rux codex` |
| Threads & projects | `rux thread`, `rux project` |
| Authority & pack | `rux authority`, `rux quorum`, `rux theme` |
| Tools for agents in a thread | `rux share`, `rux screenshot`, `rux ui`, `rux diff`, `rux action`, `rux sandbox` |
| Other | `rux version`, `rux help` |

`rux help --all` also lists the commands rux uses itself (`rux runner`, `rux git-credential`,
`rux codex-bridge`, `rux headless`, `rux statusline`, `rux serve`) and the deprecated ones.

An unknown command or subcommand prints an error and the parent's help to stderr, and exits 2.
`rux PROMPT` and `rux --model ...`, which used to open the harness, are unknown commands now: use
`rux agent` or `rux claude`.

`rux action NAME --help` is still the action's own help (its arguments); `rux action --help` is the
command's.

## Deprecated: the Rex-pane commands

These still work for one more release, print a notice on stderr, and are left out of `rux help`:

| Deprecated | Use instead |
| --- | --- |
| `rux agent spawn` | `rux thread start` |
| `rux agent ls`, `rux agent wait` | `rux thread ls` |
| `rux agent read`, `rux agent focus` | `rux thread open` |
| `rux agent send`, `rux agent type` | `rux agent THREAD` |
| `rux agent stop` | `rux thread archive` |
| `rux agent pane`, `rux view` | `rux agent` |
| `rux lead`, `rux skill` | `rux claude` |

## `rux thread`

`rux thread` works with the threads of the authority on this machine, over its HTTP API (the
authority starts if it isn't running; `RUX_AUTHORITY_URL` points it at another one). From inside a
thread, agents use the rux MCP tools instead.

```sh
rux thread ls [--project PROJECT] [--all] [--json]
rux thread open THREAD[/SUB]
rux thread start [--project PROJECT] [--title T] [--model M] [--effort E] [--runtime R] [--branch B] PROMPT...
rux thread start ... --prompt-file FILE      # or - to read the prompt from stdin
rux thread archive THREAD...
rux thread usage THREAD [--json]
rux thread budget THREAD [--usd N] [--tokens N] [--task] [--json]
```

- **`ls`** prints a table: id, title, project, status, where it runs (authority/guest) and when it
  was last updated, newest first. Managers and the lead show as `[manager]` and `[lead]`; a thread
  running outside its project's [zone](projects-and-managers.md#zoning-a-project) has a `⚑`.
  `--all` includes archived threads; `--json` prints them as `GET /api/threads` returns them. Text is printed without terminal control sequences: see [the authority TUI](authority-tui.md#one-api-two-clients).
- **`open`** opens the thread's conversation, as `rux agent THREAD` does. `THREAD/SUB` opens one of
  its sub-agents.
- **`start`** starts a worker thread (`POST /api/threads`) and prints its id, so scripts can use it:
  `id=$(rux thread start "fix the flaky test")`. Flags go before the prompt; put `--` before a
  prompt that starts with a dash. `--json` prints the whole thread instead.
- **`archive`** archives threads (`POST /api/threads/ID/archive`), which removes their guests. It
  resolves every name first, so a typo archives nothing.
- **`usage`** (or `spend`) prints what the thread's model calls used, as the model proxy metered them:
  the estimated cost and the account's plan, tokens by kind and by model, today and 7 days, the
  account's quota, its budget and its task's total. See [spend and budgets](spend.md).
- **`budget`** shows the same, or sets the thread's budget: `--usd 5`, `--tokens 2M` (0 removes one).
  `--task` sets the task's limit instead, for its orchestrator and agents together. Raising a reached
  budget lets the agent's model calls through again. `rux project budget [PROJECT] --usd N` sets a
  project's default task limit.

### Naming threads and projects

`THREAD` is a thread's id, a prefix of it that only one thread has, or its title (ignoring case).
Threads that aren't archived win over archived ones; when a name matches several threads, rux lists
them and asks for an id.

`PROJECT` is a project's id, its name (ignoring case), `owner/name` or a git URL for a repo's
project, or a prefix of its id. Without `--project`, `rux thread start` uses this directory's
project: the [local-directory project](projects-and-managers.md#adding-a-project) of this checkout
if there is one, otherwise the project of its `origin` remote, which the authority makes if it
doesn't have it yet.
