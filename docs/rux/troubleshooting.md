---
sidebar:
  order: 14
---

# Troubleshooting

Common rux problems and what to do about them.

## Troubleshooting

- **rox isn't installed, or `rox up` fails**: the sub-agent is `failed` with rox's last line. Fix the cause and start a new agent.
  A guest rox had already named is kept; `stop_agent` or `rox down NAME` removes it.
- **A model needs a key**: rux names the secret, such as `rix secret set OPENAI_API_KEY`.
- **Codex in a guest isn't signed in**: `rix auth codex`, then `rix apply GUEST`. For Claude Code, `rix auth claude`.
- **"GUEST has no claude" (or codex)** in an existing guest: `rox add GUEST --agents claude` (or `codex`).
- **Panes don't open**: `/pane`, `/shell` and `rux agent` need a Rex terminal. `/pane` also needs the control
  socket; if rux printed "no control socket", `~/.rux/run` isn't writable.
- **A sub-agent ignores messages**: if it's `stopped` or `failed` that's final, and `message_agent` says so. Start a new one.
- **A guest is left over** (after a crash, or `n` on quit): `rox ls`, then `rox down NAME`.
- **`rux agent wait` returns at once**: nothing was working.
- **"couldn't start the runner in GUEST: …"**: `rox up` finished, but `rox exec GUEST` couldn't start the runner, so the
  thread failed at once with rox's message. rux starts the runner over `rox exec` (SSH), not as `rox up`'s command, so
  guests don't need Rex. A macOS template made without `--with-rex` is fine.
- **A thread's guest can't reach the server** ("the guest's runner hasn't connected after 2 minutes"): the runner did
  start. The error says what the guest shows: no runner log (the runner never started), the runner never downloaded
  from this host (with the log's last line, often a `curl` error), or the log's last line. It also says which address
  the guest dialled and what its own address is. The log is `~/.rux/runner.log` in the guest
  (`~/.rux/runner-THREAD.log` in a shared guest). From the guest (`rox shell GUEST`), try
  `curl -so /dev/null -w "%{http_code}\n" "http://GATEWAY:7701/dl/rux-runner?os=$(uname -s)&arch=$(uname -m)"`, with the gateway from `ip route` (Linux) or `route -n get default`
  (macOS). A 403 means the listener refused the guest's address: add its subnet with `--guest-cidrs`. See
  [how guests reach rux](serve.md#one-time-host-setup) for `--advertise` and `--guest-cidrs`.

See also [rox](../rox/index.md) and [rix](../rix/index.md) for their own troubleshooting.
