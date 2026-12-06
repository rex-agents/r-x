# Using rux

rux runs agents in disposable [rox](../rox/index.md) guests. It has four modes, and stores no credentials: it gets every one from [rix](../rix/index.md) (see [credentials](credentials.md)). `rux help` lists the commands by group, and `rux help COMMAND` (or `rux COMMAND --help`) shows one, with its flags: see [commands, help and `rux thread`](threads-cli.md).

| Mode | What it is | Pages |
| --- | --- | --- |
| **`rux`** | The terminal UI: the lead's home and your workspaces, the same ones the web app draws, designed by asking. | [the terminal UI](tui-next.md), [authorities and the pack](authority.md) |
| **`rux agent [REF]`** | A conversation with the authority's lead (outside a project), the manager of the project you're in, or the project, thread or sub-agent REF names. | [lead and sub-agents](lead-and-sub-agents.md) |
| **`rux claude`** and **`rux codex`** | Claude Code or Codex in your terminal as the authority's lead, or the manager of the project you're in, with the authority's rux tools for threads. | [rux claude and rux codex](rux-claude.md) |
| **`rux agent spawn`** | Sub-agents in Rex panes, for an orchestrating Claude Code or Codex session. | [rux agent](rux-agent.md) |
| **`rux serve`** | Claude Code (or [Codex](serve.md#codex-threads)) threads in guests, driven from a phone over Tailscale. | [serve and threads](serve.md), [projects and managers](projects-and-managers.md), [actions](actions.md) |
| **`rux thread`** | The authority's threads from a terminal: list, open, start and archive them, by id or name. | [commands, help and `rux thread`](threads-cli.md) |

The Rex-pane commands (`rux agent spawn|ls|read|send|wait|focus|stop|pane|type`, `rux lead`, `rux view`, `rux skill`) are deprecated: they still work for one release, with a notice pointing to `rux thread`, `rux claude` or `rux agent` ([the table](threads-cli.md#deprecated-the-rex-pane-commands)). `rux PROMPT` and `rux --model` no longer open the harness, which is gone: the authority's lead and managers do its job.

## How the pieces fit

- In every mode, each sub-agent works in its own rox guest, clones the repo over HTTPS with the GitHub token the authority hands out on demand (guests get no SSH keys; see [credentials](credentials.md#github-access)), and pushes its own branch `rux/NAME`. Only you merge.
- `rux agent` talks to the authority's lead, a project's manager or a thread; they run as the authority's threads, and their workers are threads too.
- `rux claude` and `rux codex` leave the lead (or a project's manager) to Claude Code or Codex on your machine, with the authority's tools: their workers are the authority's threads. `rux agent spawn` uses Rex panes instead.
- `rux serve` is a web app with a runner in each guest:

```
phone (PWA) ──HTTPS (tailscale serve)──▶ rux serve        (Mac: web app, thread store, runs `rox up`)
                                          ▲ WebSocket, dialed by the guest
                                     rux runner           (in each guest: owns `claude -p` stream-json)
```

## Pages

| Page | What it covers |
| --- | --- |
| [The terminal UI](tui-next.md) | Bare `rux`: the web app's workspaces drawn in the terminal, the void and the lead chat, the design chat, the design conversation API. |
| [Agents using your screen (web)](drive-web.md) | The lead and its helpers acting on an open web screen: their cursors, the Stop pill, what they see, how clicks and typing reach the app. |
| [Daily view](daily-view.md) | Days: the daily lead session, recaps, and `/api/days`. |
| [Commands, help and `rux thread`](threads-cli.md) | `rux help`, per-command help, deprecated commands, and listing, opening, starting and archiving threads. |
| [Lead and sub-agents](lead-and-sub-agents.md) | `rux agent`: who it talks to, the window and its keys. |
| [rux in Rex](rex.md) | `rux agent --native` and `--pane`, and `rux rex install`: any agent in a Rex pane or its own harness (Claude Code, Codex) on its session. |
| [Models](models.md) | `provider/model` names, Claude Code, Codex, built-in providers, `harness.json`. |
| [Spend and budgets](spend.md) | Per-thread metering at the model proxy, estimated cost and plans, prices and overrides, budgets and task limits. |
| [Remote hosts](remote-hosts.md) | Starting guests on Rex remote hosts. |
| [rux claude and rux codex](rux-claude.md) | Claude Code or Codex locally as the lead or a project's manager; the status line; local sessions. |
| [rux agent](rux-agent.md) | Orchestrating from your own Claude Code or Codex session; `rux skill`. |
| [Credentials](credentials.md) | What rux gets from rix, and GitHub access in guests. |
| [Screenshots and files](screenshots-and-files.md) | `rux screenshot` and `rux share` in threads. |
| [Rich UI, diffs and dashboards](rich-ui.md) | `rux ui` and `rux diff` in threads. |
| [Remote MCP](remote-mcp.md) | The rux MCP server for Claude in the cloud, claude.ai connectors and Codex elsewhere, over Tailscale Funnel: `rux mcp token`, `rux mcp skill`. |
| [Agents on your screen](screen-driving.md) | Agents use your open rux screens with their own cursors: `screen_look`, `screen_act`, `screens`, and the drive API. |
| [Reviews](review.md) | `rux review`: people use the agent's dev server and leave notes; you send the ones that matter. |
| [iOS simulators](sim.md) | `rux sim`: an agent reads the simulator's screen as text, taps and types; `rux review --sim` for people (untested with the real helper). |
| [Serve and threads](serve.md) | `rux serve`: how threads work, running it, host setup, flags. |
| [The installed app and notifications](notifications.md) | The PWA on your home screen, HTTPS through tailscale serve, Web Push: what notifies, per-device settings, pack routing. |
| [Projects and managers](projects-and-managers.md) | Projects, defaults, and the manager thread. |
| [Actions](actions.md) | Jobs on the host that agents in guests can trigger. |
| [Environment and files](environment-and-files.md) | Environment variables and files under `~/.rux`. |
| [Troubleshooting](troubleshooting.md) | Common problems and fixes. |
