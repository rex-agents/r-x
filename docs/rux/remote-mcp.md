---
sidebar:
  order: 10
---

# Remote MCP: your agents from Claude in the cloud, claude.ai or Codex

The rux MCP server is what the lead and managers use to run your threads: `list_threads`, `read_thread`,
`send_message`, `start_thread`, `request_decision`, the [screen tools](screen-driving.md) and the rest.
Remote MCP puts it on the internet with Tailscale Funnel so an agent that doesn't run on your machine can
use it too: Claude Code in the cloud, a claude.ai or Claude Desktop connector, Codex or Claude Code on
another computer.

```sh
rux mcp token create claude-cloud        # on the authority's machine; prints the URL and the token, once
rux mcp skill --install                  # teach Claude Code and Codex how to use it (or: rux mcp skill)
```

## Tokens

- **Minted only on this machine.** `rux mcp token create` talks to the authority over its unix socket;
  `/api/mcp/tokens` refuses anything through `tailscale serve`, another proxy or the tailnet (the same
  local-only check as [local sessions](serve.md#local-sessions)).
- **Scoped.** A token is the lead's (every project) unless `--project P` makes it that project's manager (its
  threads only). It's a stand-in lead or manager: it never runs, and nothing wakes it when threads finish.
- **Short-lived.** 30 days by default, `--ttl 7d`, at most 90 days.
- **Kept as a hash.** `~/.rux/mcp-tokens.json` (0600) has the SHA-256, never the token, which is shown once.
- **Listed and revoked.** `rux mcp token ls` shows each token's scope, expiry, last use, address and calls;
  `rux mcp token revoke NAME` refuses it at once.
- **Rate limited.** 240 requests a minute per token (429 with `Retry-After` past that).
- **Audited.** Every tool call is a line in `~/.rux/mcp-audit.jsonl`: time, token, tool, address, arguments
  (clipped to 2,000 characters).

## The endpoint

Its own listener (`--mcp-public-listen`, default `127.0.0.1:7704`), which rux funnels the first time a token
exists (and at start while a live one does), on the first free Funnel port of `--mcp-public-https`
(default `8443,443,10000`). Only the MCP endpoint is served there:

- `POST /mcp` with `Authorization: Bearer ruxmcp_…` — for clients that send headers (Claude Code, Codex, curl).
- `POST /mcp/ruxmcp_…` — the same, with the token as a secret path, for clients that can't send headers
  (claude.ai's custom connectors). That URL is the credential: treat it like a password.
- Streamable HTTP MCP with JSON responses and no session state: `GET` answers 405 (no server stream),
  `DELETE` 204. Requests with an `Origin` header are refused (403), so a web page can't call it.
- Anything else is 404; a missing, unknown, revoked or expired token is 401.

Funnel needs the tailnet's policy to allow it for the machine (the `funnel` node attribute) and HTTPS
certificates on. When it isn't available, `create` still mints the token and says why there's no URL;
`rux mcp token ls` shows the URL once Funnel works (rux tries again at its next start).

## Clients

| Client | Setup |
| --- | --- |
| Claude Code | `claude mcp add --transport http rux URL --header "Authorization: Bearer TOKEN"`, or a `.mcp.json` with `"headers": {"Authorization": "Bearer ${RUX_MCP_TOKEN}"}` and the token in the environment's secrets |
| claude.ai, Claude Desktop | Settings → Connectors → Add custom connector → the secret URL |
| ChatGPT | Settings → Apps & Connectors → Advanced → Developer mode, then Create a connector with the secret URL and authentication none |
| Codex | `~/.codex/config.toml`: `[mcp_servers.rux]` with `url = "URL"` and `bearer_token_env_var = "RUX_MCP_TOKEN"` |
| Anything else | POST JSON-RPC (`initialize`, `tools/list`, `tools/call`) to the URL |

Clients don't need the skill to behave: when one connects, the MCP handshake's `instructions` carry its
scope (the lead, or which project's manager), the name its actions show under, and the skill's guidance on
the tools and how to behave (the skill without its setup sections). The skill (`rux mcp skill`, installed by `--install` into `~/.claude/skills/rux-mcp` and
`~/.codex/skills/rux-mcp`) tells an agent all of this, the tools, and how to behave: look before acting, ask
before removing threads or speaking for you, and use your screen only when you ask.

## Limits

- Each authority runs its own remote MCP, with its own tokens: a lead token reaches what that authority's lead
  reaches, and only the screens connected to that authority.
- A token is a full lead or manager: whoever holds it can start threads (which cost money) and drive your open
  screens. Mint narrow (`--project`), short (`--ttl`), and revoke what you don't use.
