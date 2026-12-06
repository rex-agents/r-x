---
sidebar:
  order: 6
---

# rux agent

`rux agent spawn`, `ls`, `read`, `send`, `wait`, `focus` and `stop` let your own Claude Code or Codex session orchestrate sub-agents in Rex panes. They have no daemon: state is one JSON file per agent. They are deprecated (see [the table](threads-cli.md#deprecated-the-rex-pane-commands)). Any other argument, or none, is a conversation with an authority thread: `rux agent` alone talks to the authority's lead, or to the manager of the project you're in, and `rux agent PROJECT|THREAD|THREAD/SUB` to that one (see [lead and sub-agents](lead-and-sub-agents.md)). The conversation opens in the [terminal UI](tui-next.md)'s lead chat, drilled into that agent (`esc` steps back to the lead). A sub-agent, or a manager whose first message hasn't started it yet, opens in the classic chat instead. Bare `rux` is the terminal UI on its home.

## Orchestrating from Claude Code or Codex (`rux agent`)

In a Rex terminal, your own Claude Code or Codex session can be the orchestrator, and rux gives it sub-agents in Rex
panes. Install the skill
once, then ask your agent to fan work out.

```sh
rux skill install          # into ~/.claude/skills/rux and ~/.codex/skills/rux
rux skill show             # print the skill
```

`install` takes `--agent claude|codex` (repeatable; default: each one with a `~/.claude` or `~/.codex`), `--dir SKILLS_DIR`
and `--force` (replace a `rux` folder that isn't this skill). The skill teaches the agent these commands. There's no
daemon: state is one JSON file per agent in `~/.rux/agents/<rex session>/`. Every command takes `--session S`
(default `$REX_SESSION`).

**Without Rex** (`REX_SESSION` unset, no `--session`), `rux agent spawn` runs the sub-agent headless: no pane, the agent
CLI runs non-interactively in the guest, and its output goes to a log next to its state file. `rux agent read ID`
prints the log, `wait` and `stop` work as usual, and `send` and `focus` need a pane. Nothing here calls `rex` then.

### Commands

| Command | Does |
| --- | --- |
| `rux agent spawn --name NAME [flags] PROMPT` | start a sub-agent in a new pane (give the prompt as words, or with `--prompt-file FILE`, `-` for stdin) |
| `rux agent ls [--json] [--watch]` | ID, agent, state, host, guest, age, push branch and activity; `--watch` refreshes every 2 seconds |
| `rux agent wait [ID...] [--any] [--timeout D] [-n LINES]` | wait until they stop working (default: every running agent; `--timeout` 10m, then run it again), then print the table and the end of each screen |
| `rux agent read ID [-n 80]` | the end of the agent's screen |
| `rux agent send ID [TEXT] [--key KEY] [--no-submit]` | type TEXT and press Enter (`-` reads stdin; several lines go in as one paste); `--key` presses a key instead: enter, escape, up, down, tab, ctrl+c, 1… |
| `rux agent focus ID` | focus its pane |
| `rux agent stop ID [--keep-guest]` | close its pane and remove its guest |

### Spawn flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `--name` | required | the pane's label and the ID (a taken ID gets `-2`, …) |
| `--agent claude\|codex` | `claude` | the CLI in the guest |
| `--repo` | this checkout's origin | `owner/name`, an https URL, or `none` for an empty guest |
| `--branch` | the repo's default | the branch to start from |
| `--push` | `rux/ID` | the branch the agent pushes to |
| `--guest-type` | `container` | `container`, `linux`, `macos`, `proxmox`, `proxmox-vm`, `fly` or `railway` |
| `--guest NAME` | | work in an existing guest, in its own checkout; `stop` leaves the guest running |
| `--host` | this machine | a Rex host to run the guest on (see [remote hosts](remote-hosts.md)) |
| `--memory` | 4G for containers | guest memory, such as `8G` |
| `--cpus` | rox's | guest CPUs, a positive whole number |
| `--model` | the CLI's | the CLI's model |
| `--permission-mode` | skipped | `claude --permission-mode`, instead of skipping permission prompts |
| `--beside` | `$REX_BLOCK` | the pane to open beside |

### How it behaves

- `spawn` splits a pane beside yours (then stacks under the newest agent). It runs `rox up` (on `--host` if
  given), then `rox shell` into the guest, and types in `claude --dangerously-skip-permissions` (or `codex
  --dangerously-bypass-approvals-and-sandbox`) with the task. It answers the CLI's first-run folder-trust
  and permissions dialogs, since the guest is a fresh sandbox.
- Agents clone the current checkout's `origin` by default and push `rux/<id>`; nobody merges but you.
- rux drives panes only through Rex (send, capture, program status) and never parses the agent's output.
- The state is `provisioning`, `connecting`, `failed`, `stopped` or `exited` (its pane closed) until the agent runs. Then it's
  what the CLI reports to Rex: `working`, `idle`, `blocked:KIND` (it needs you), `done` or `error`, or `quiet` when the pane
  reports nothing and its screen has stopped changing.
- `wait` counts `idle`, `done`, `blocked` and `error` as stopped working, but gives an agent 20 seconds after it starts or
  gets a `send` to take its prompt. It returns at once when nothing is working.
- `stop` marks the agent stopped first, so a pane that's still setting up can't move it on. If `rox up` is still running, the
  pane lets it finish, learns the guest's name and removes the guest itself (`stop` waits up to ten minutes, then leaves
  it to the pane). If removal fails, run `stop` again. `--keep-guest`, or an existing guest, keeps the guest.

## Sub-agent guests

These apply to guests started by `rux agent spawn`:

- GitHub repos are cloned over SSH, with your key from rix's Git agent, so private repos work and agents can push. On a [pack](quorum.md) member whose vault is the leader's, the agent relays the vault host's keys instead (see [Git keys](quorum.md#git-keys)).
- Without a branch, rox uses the repo's default branch.
- New container guests get 4 GB of memory (`rux agent spawn --memory` changes it): an agent and a project's installs need more than Apple container's 1 GB default.

See [rox](../rox/index.md) for guest types and [rix](../rix/index.md) for the Git agent.
