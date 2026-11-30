---
sidebar:
  order: 3
---

# Remote hosts

A thread's or sub-agent's guest doesn't have to run on the machine where you use rux.

## Other machines in your pack

Run an authority on each machine and join them into a [pack](quorum.md). The pack leader then places new
threads and sub-agents on whichever authority has room, or on the one you pin: `--on NAME` (or
`"placement": {"authority": "NAME"}`, or `start_thread` with `authority`). The agent runs in a guest on that
machine, with its runner connected to that machine's authority; you still see and drive every thread from any
authority's TUI or web app. Model keys come from the pack's vault host (or the machine's own rix with
`vault: local`); see [credentials](credentials.md).

## Rex remote hosts with `rux agent spawn`

The deprecated [`rux agent spawn`](rux-agent.md#spawn-flags) takes `--host` to start the sub-agent's guest on one
of your Rex remote hosts with rox (see [rox remote hosts](../rox/remote-hosts.md)).
