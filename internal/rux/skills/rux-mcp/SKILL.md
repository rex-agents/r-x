---
name: rux-mcp
description: Connect to and use a person's rux authority (their AI coding agents, projects and open rux screens) through its MCP server over a Tailscale Funnel URL. Use when the person asks you to check on, start, message or steer their rux agents or threads, drive their rux workspace, or connect to "rux", "my authority", "my lead" or a *.ts.net/mcp URL, from Claude Code, Codex, claude.ai, Claude Desktop or any other MCP client.
---

# Use a rux authority over its MCP server

rux runs a person's coding agents: a **lead** that works across every project, a **manager** per project, and
**worker threads** (Claude Code or Codex, each in its own sandboxed guest). Its authority serves the same MCP
tools the lead and managers use, on a Tailscale Funnel URL, so you can do their job from anywhere: see what's
running, read transcripts, start and message threads, ask the person to decide, and even work their open rux
screen with your own visible cursor.

You act **on the person's behalf, on their machines**. Be the careful colleague: look before you act, and ask
before anything that costs money, sends messages as them, or removes work.

## 1. Get a token (the person does this, on the authority's machine)

The token is minted locally; it can't be minted remotely. Ask the person to run, on the machine where rux runs:

```sh
rux mcp token create claude-cloud                 # the lead's scope: every project
rux mcp token create codex-laptop --project r-x   # one project's manager scope
rux mcp token create ci --ttl 7d                  # expires sooner (default 30d, at most 90d)
```

It prints, once:

- **URL** `https://<machine>.<tailnet>.ts.net:<port>/mcp` — send `Authorization: Bearer <token>`.
- **Secret URL** `https://<machine>.<tailnet>.ts.net:<port>/mcp/<token>` — for clients that can't send headers.
  The URL itself is the credential.
- the **token**, `ruxmcp_…`.

`rux mcp token ls` lists tokens (scope, expiry, last use, calls); `rux mcp token revoke NAME` kills one at
once. If create says Funnel isn't available, the tailnet's admin has to allow Funnel for that machine (the
`funnel` node attribute in the tailnet policy, and HTTPS certificates enabled); `rux mcp token create` retries
on its own once it is.

Never put a token or a secret URL in a commit, an issue, a log, a shared file or a chat the person didn't
ask you to put it in. If one leaks, tell the person to revoke it and mint another.

## 2. Connect your client

Prefer an environment variable for the token (`RUX_MCP_TOKEN`) over pasting it into config files.

**Claude Code** (CLI, desktop, or a cloud environment):

```sh
claude mcp add --transport http rux https://HOST.ts.net:PORT/mcp --header "Authorization: Bearer $RUX_MCP_TOKEN"
```

or in a project's `.mcp.json` (Claude Code expands `${VAR}`), with `RUX_MCP_TOKEN` set as a secret of the
environment (for Claude Code on the web: the environment's variables):

```json
{ "mcpServers": { "rux": { "type": "http", "url": "https://HOST.ts.net:PORT/mcp",
  "headers": { "Authorization": "Bearer ${RUX_MCP_TOKEN}" } } } }
```

**claude.ai and Claude Desktop** (custom connectors can't send headers): Settings → Connectors → Add custom
connector, name it rux, and paste the **secret URL** (`…/mcp/ruxmcp_…`). Leave OAuth empty.

**ChatGPT** (Developer mode): Settings → Apps & Connectors → Advanced → Developer mode on, then Create a
connector named rux with the **secret URL** and authentication **none**; pick it from a chat's tools.

**Codex** (`~/.codex/config.toml`):

```toml
[mcp_servers.rux]
url = "https://HOST.ts.net:PORT/mcp"
bearer_token_env_var = "RUX_MCP_TOKEN"
```

If your Codex version doesn't take `url`, use the secret URL through a local bridge such as
`npx mcp-remote https://HOST.ts.net:PORT/mcp/$RUX_MCP_TOKEN` as a stdio server.

**Anything else**: it's Streamable HTTP MCP, JSON responses, no session state — POST JSON-RPC to the URL:

```sh
U=https://HOST.ts.net:PORT/mcp; H="Authorization: Bearer $RUX_MCP_TOKEN"
curl -s $U -H "$H" -H 'Content-Type: application/json' -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"me","version":"1"}}}'
curl -s $U -H "$H" -H 'Content-Type: application/json' -d '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
curl -s $U -H "$H" -H 'Content-Type: application/json' -d '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_threads","arguments":{}}}'
```

## 3. Use it

Your token's **scope** decides what you see: a lead token reaches every project; a project token is that
project's manager and reaches only its threads. Start every session with `list_threads` (and `get_project`
with a project token) so you know what's there before you do anything.

| Tool | What it's for |
| --- | --- |
| `list_threads` | Every thread in scope: id, title, status, project, branch, model, latest message. Managers are `kind manager`. |
| `read_thread` | A thread's transcript, condensed. Read before you summarise or message it. |
| `view_file` | A file a thread shared (screenshot, log). |
| `send_message` | Message a thread as if you were the person; queued if it's mid-turn. |
| `start_thread` | Start a worker in a project (`project` with a lead token). Write a prompt a fresh agent can act on alone. |
| `wait_agents` | Wait for threads you started to finish their turn. |
| `interrupt_thread` | Stop a thread's current turn. |
| `remove_thread` | Archive a thread and remove its guest. **Ask first.** |
| `request_decision` | Ask the person to choose (a card in their app and a notification); the answer comes back later. |
| `thread_stats` | Activity for "how's it going" answers. |
| `get_project`, `update_notes` | The project's settings and its notes for every new worker. |
| `screens`, `screen_look`, `screen_act` | The person's open rux screens (web app or terminal): read one, then click, type, press keys, select, navigate — with a visible cursor named after your token. |

Good habits:

- **Report like the lead does**: what's running, what finished, what's waiting on the person, with thread ids so
  they can open them (`rux:thread/ID` links work in their app).
- **Ask before** starting paid work at scale, sending messages that speak for the person to other people, or
  removing threads. Use `request_decision` when the person isn't in your conversation.
- **Delegate work to rux threads** instead of doing it in your own context when it's code work in their repos:
  start a worker (or tell the project's manager with `send_message`) and check back with `read_thread`.
- **Screens**: only when the person asks you to do something in their rux workspace or to show them. Call
  `screens` (it errors if none is open — ask them to open rux), `screen_look` first, act one step at a time,
  read the screen it returns, and `screen_act {"action": "release"}` when done. Never confirm destructive
  dialogs without the person's say-so.

## Troubleshooting

| Answer | Means |
| --- | --- |
| 401 `unknown or revoked token` / `expired` | Mint a new token (`rux mcp token create`). |
| 403 `browsers can't call` | The request had an `Origin` header; call it from an MCP client or curl, not a web page. |
| 404 | Wrong path: only `/mcp` and `/mcp/<token>` exist. |
| 405 on GET | Normal: there's no server-to-client stream; use POST. |
| 429 | More than 240 calls a minute on this token; wait `Retry-After` seconds. |
| Connection refused / no TLS | The authority isn't running, or Funnel isn't on: `rux mcp token ls` on that machine shows the URL or why it has none. |

Everything you call is audited on the authority (`~/.rux/mcp-audit.jsonl`: time, token, tool, arguments, address).
