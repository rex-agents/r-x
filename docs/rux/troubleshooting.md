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

## A full disk

A full host disk turns guests' disks read-only and makes the authority's own writes fail. rux checks every write and
says so rather than carrying on (see [storage and delivery](serve.md#storage-and-delivery)):

- **"disk low" or "disk full" in the top bar** (a TUI banner, a push, the monitor's disk meter): the authority's disk has
  under 5 GB or 5% free, or under 1 GB. Under 1 GB, new threads and new guests are refused (HTTP 507) until there's more
  space; messages to running threads still go through. Free space: `rox ls` then `rox down NAME` for guests you no longer
  need, and old images (`container image prune`, `docker system prune`, `tart prune`).
- **"storage degraded" on a thread**: a write to its files on the authority (`~/.rux/threads/ID/`) failed. Its events
  are kept in memory and written, in order, once writes work; `meta.json` is saved again then too. Nothing to do once
  there's space: the banner goes by itself (the authority retries every 2 minutes).
- **"the guest's disk is read-only"** or **"the runner couldn't take a message"**: the guest can't store messages (the
  runner nacks them with the error, and the authority sends them again every 30 seconds). After 5 tries the thread says a
  message hasn't been delivered. Once the host has space, **restart guest** on the banner (`POST
  /api/threads/{id}/restart`) stops the guest and starts it again with its runner; queued messages go to it then.
- **A thread says running or ready but nothing happens** (its runner isn't connected): **wake** on the banner, or any
  message, asks rox about the guest and starts it again. The authority also checks at startup, and every 2 minutes for
  threads whose runner has been away that long: a stopped guest makes the thread asleep, a vanished one lost.
- **After a restart, a thread's view reloads by itself**: events the authority couldn't save before it stopped are gone,
  and it numbers new ones from where its log ends. The web app sees an id it has shown already and loads the thread again.

See also [rox](../rox/index.md) and [rix](../rix/index.md) for their own troubleshooting.
