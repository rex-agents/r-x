---
sidebar:
  order: 4
---

# rux claude and rux codex

`rux claude` runs Claude Code, and `rux codex` runs Codex, in your terminal on this machine, as your
authority's agent: its **lead**, or the **manager** of the project you're in. Use them for your Claude or
ChatGPT subscription and the CLI's own UI, with the same name, instructions and tools the lead and the
managers have in the rux app. Neither needs Rex.

```
rux claude [PROMPT] [--model M] [--project ID | --lead]
rux codex  [PROMPT] [--model M] [--project ID | --lead]
```

## Lead or manager

`rux claude` and `rux codex` start the local authority if it isn't running, then pick who to be from the
current directory:

- **A project's manager** when the directory is inside a project's [local directory](projects-and-managers.md#adding-a-project),
  or its checkout's `origin` remote is a project's repo. `--project ID` (an id or a name from
  `rux project ls`) picks one by hand.
- **The lead** anywhere else, or with `--lead`.

It's a separate session from the lead or manager thread in the app: it shares their identity and tools, not
their conversation. It gets:

- the authority's name (its host's, see [serve](serve.md#your-authoritys-name)), as the session name and in the system prompt;
- the lead's or the manager's instructions, the same ones their threads get (built by `agentPrompt` in
  `agentprompt.go`), with the parts that only hold in a guest replaced: it runs in your directory, not a
  sandbox; it can't `rux share` or `rux ui` into a thread; and it isn't woken by `[rux]` messages, so it
  checks `list_threads` and `read_thread` instead;
- the project's notes, for a manager;
- the rux MCP tools (server name `rux`): `start_thread`, `list_threads`, `read_thread`, `send_message`,
  `interrupt_thread`, `remove_thread`, `thread_stats`, `get_project`, `update_notes` and `view_file`, scoped
  like the thread's: the lead reaches every thread, a manager its project's workers; and `screen_look`,
  `screen_act` and `screens`, for your open rux screens ([agents on your screen](screen-driving.md)).

Workers a local session starts are ordinary threads in guests; they push branches, and only you merge. The
agent itself runs on your machine with the CLI's normal permissions.

## Claude Code

`rux claude` runs `claude` with:

- `--append-system-prompt` with the instructions above, and `-n NAME` (`NAME · PROJECT` for a manager);
- `--mcp-config FILE`: a temporary file, readable only by you, with the MCP server's URL and token (the
  token never goes on the command line), removed when Claude Code exits;
- `--allowedTools mcp__rux__start_thread,…`, so the rux tools run without asking;
- a status line, `rux statusline`, and `--model M` when given.

### The status line

`rux statusline [--lead | --project ID --label NAME]` is what Claude Code runs for its status line. It reads
and ignores Claude Code's JSON on stdin, asks the authority for `GET /api/threads` (giving up after 800 ms,
since it runs often), and shows the authority's name, the scope (`lead` or the project) and that scope's
threads:

```
◆ jarvis · web  5 threads · 1 working · 1 waiting for you · 1 starting · 1 done · 1 failed
```

Working is `running`; waiting for you is `idle` (it finished its turn); starting is `provisioning`,
`starting` or `waking`; done is `asleep` (its guest stopped); failed is `failed` or `lost`. Archived and
removed threads aren't counted, nor is the lead's own thread; a manager counts its project's workers. When the
authority doesn't answer, it shows a dim `authority offline`.

## Codex

`rux codex` runs `codex` with `-c` overrides:

| Override | Value |
| --- | --- |
| `mcp_servers.rux.url` | the authority's local MCP URL |
| `mcp_servers.rux.bearer_token_env_var` | `RUX_MCP_TOKEN`, set in Codex's environment only |
| `mcp_servers.rux.enabled_tools` | the rux tools |
| `mcp_servers.rux.default_tools_approval_mode` | `approve` |
| `developer_instructions` | the instructions above, on top of Codex's own |

and `--model M` when given. It needs a Codex CLI that speaks streamable HTTP MCP servers and has
`developer_instructions` (checked with codex-cli 0.173). The rux tools are approved, as `rux claude` allows
them with `--allowedTools`: Codex doesn't ask before calling them, and with `approval_policy = "never"` a call
that needed approval would fail. Everything else follows your Codex sandbox and approval settings. Codex
finds MCP tools through its `tool_search` tool rather than listing them all up front, so the model searches
before its first rux call. Codex has no status line hook.

If `claude` or `codex` isn't installed, the command says how to install it.

## How the session gets its tools

Threads reach the authority's MCP server with their thread's token. A local session has no thread, so
`rux claude` and `rux codex` ask the authority, over its unix socket, for a **local session**
(`POST /api/local/sessions`), use its token with `POST /api/local/mcp`, and end it on exit
(`DELETE /api/local/sessions`). All three only answer this machine, like adding a local-directory project:
see [local sessions](serve.md#local-sessions).

## rux lead

`rux lead` is a deprecated alias of `rux claude`: it prints a notice and does the same. The Rex-pane commands
for orchestrating sub-agents from your own Claude Code or Codex session are on [rux agent](rux-agent.md).
