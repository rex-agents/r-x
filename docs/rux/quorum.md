---
sidebar:
  order: 3
---

# Quorum: running a pack of authorities

A quorum (the **pack**) joins the [authorities](authority.md) on several machines. One of them is the **pack leader**: it sees every host's load and workloads and decides where new work runs. One is the **vault host**: its [rix](../rix/index.md) holds the credentials the whole pack uses.

Authorities talk over your tailnet, on the quorum listener (port 7710 by default, `/quorum/*`). The tailnet encrypts the link; every request also carries the member's own bearer credential.

## Create and join

On the machine that should lead (and host the vault):

```sh
rux quorum create
rux quorum invite
```

`invite` prints a one-time join code and the command to run on the other machine. A code works once and expires after 10 minutes.

```sh
rux quorum join HOST CODE
```

`HOST` is the leader's tailnet name or address (`:7710` is assumed). Joining hands the new authority its own credential, kept in `~/.rux/quorum.json` (mode 0600). `rux quorum leave` removes it.

`create` and `join` work with the authority stopped: they write `~/.rux/quorum.json`, and the authority picks it up on start. Everything else talks to the running authority.

If the URL other authorities should use isn't your tailnet address, pass `--url` or set `RUX_QUORUM_URL`.

## Status

`rux quorum status` shows the leader and term, the members and which of them vote, the vault host, how Git keys are served, each authority's guest slots (online or not, used/total, what it can run), and anything degraded.

## Failover

Members push a host report to the leader every 2 seconds and whenever something changes. The leader's view of them is what the TUI and web app show. If a host goes quiet it shows as stale, then unreachable.

| Members | Leader election |
| --- | --- |
| 1 | Just the leader. |
| 2 | **No automatic failover.** Two members can't tell a dead peer from a broken link, so neither takes over alone. Run `rux quorum promote HOST` on the leader, or on `HOST` when the leader is down. |
| 3 or more | Every member votes ([Raft](https://raft.github.io/)). When the leader goes away the others elect a new one within a few seconds. `rux quorum promote HOST` on the leader hands leadership over. |

Leadership moves only by an operator's `rux quorum promote`: on the leader, or on the member to promote when the pack has no leader. Run on a member while the leader is up, it says to run it on the leader. A member can't ask the leader to step down or hand over, and every Raft request on a member's connection must name that member, at its address, as its sender.

The small replicated config — members, succession, vault host, a copy of the vault policy, project defaults — lives in a Raft log under `~/.rux/raft`, so every member has it. A member's address and credential don't change while it's in the pack: to change them, it leaves and joins again.

A thread that asks for a [guest size](serve.md#guest-size) (`cpus`, `memory`) is only placed on an authority whose host is at least that big.

While there is no leader, work that is already running keeps running. New placements wait on the requesting authority and retry with backoff (up to 30 seconds), so a failover only delays them.

Every placement carries the leader's term. An authority refuses a placement from a term older than the newest it has seen, so a leader that was cut off and comes back can't start work. It also checks each placement it's brought with the current leader before running it: the leader made it, for this authority, at the request of the member that brings it, and answers for it once. A term Raft hasn't reached is refused too.

A thread placed from another authority runs as a sandboxed thread of its own on the one that runs it. The request names the repo, not one of that authority's projects, so it can't reach a project that is a local directory there. It can't run in an existing guest there (start a thread in an existing guest on the authority that has it), and its parent, if any, is on the authority that placed it. It uses the vault host's vault, or that authority's default. It runs unsandboxed on the host only if that authority's own [zone](projects-and-managers.md#zoning-a-project) for the repo's project allows `host`: a zone that comes with the request only narrows that authority's, so an unzoned project never runs on the host.

Pinning (`--on NAME`) always goes to that authority. Otherwise the leader picks, among the members that are online, the authority with the most free guest slots, then the lowest load, then the one that asked.

An authority has one guest slot per CPU and per 4 GiB of memory, whichever is fewer (at least one). Slots count what is running on the host, not the threads that name a guest. A slot stands for 4 GiB: a guest uses one, or one per 4 GiB of its memory if its thread asked for more (a 12G Xcode guest uses three), when `rox ls` lists it as running, or while its thread is starting or waking it (before `rox ls` lists it). A stopped guest uses none, so an idle or asleep thread whose guest is stopped, removed, or never came back holds no slot, and waking it takes its slot back. A guest a task's agents share counts once. Running rox guests no thread uses (spares, sub-agents' guests, guests made with `rox` directly) use a slot each: they take the host's room. Guests on another machine (Fly, Railway, a Proxmox node) use none of this host's slots. The count uses rux's cached `rox ls` (refreshed every few seconds), so a report never waits on rox; until `rox ls` has answered once, every thread with a guest counts unless it's asleep or gone. Removing a thread whose guest is already gone completes the removal. A new thread goes only to an authority with as many free slots as its guest's memory needs, or to one with nothing running if its memory fits there. An authority that would run the guest on another machine (it can only run Fly, Railway or Proxmox guests of the kinds the thread may use) isn't limited by its own slots or size.

A member is online while its reports reach the leader (every 2 seconds); after a few missed ones it's stale, then unreachable, and the leader leaves it out of placement. When a placement fails, the error says why for each authority: its used and total slots (and the slots the guest needs), what it can run, or its size; and which members weren't considered because they aren't online, with how long since their last report and, if the leader refused a report, why. With no member online the error is "no authority in the pack is online", not a missing slot. `rux quorum status` lists every authority's status, slots used/total and what it can run, as the leader sees them.

## The vault host

The vault host is a separate role. It starts as the pack's creator and **never moves on its own**, even when leadership does. Move it with `rux quorum vault-host HOST` on the vault host (`HOST` must be a member): the vault host hands its policy over to the new one. When the vault host is gone for good, run it on the leader instead, naming a member that has its own rix (`rix auth claude`, `rix secret set ...`): the new vault host can't reach the old one, so it starts from the pack's copy of the policy. The old host's secrets don't carry over.

If the leader moves the role while the old vault host is still up, the new one doesn't answer until the old one hands its policy over: run `rux quorum vault-host HOST` on the old vault host. Until then requests are refused with that command.

A restarted authority, leader or not, rejoins with its membership: it keeps its credential and the member list in `~/.rux/quorum.json` and its Raft log in `~/.rux/raft`, and follows whoever leads by then.

Members with `vault: leader` ask the vault host for every credential rux uses:

| What | Policy name | Used for |
| --- | --- | --- |
| Model keys | `ANTHROPIC_API_KEY`, `CLAUDE_CODE_OAUTH_TOKEN`, `OPENAI_API_KEY`, a provider's `key` | the [model proxy](authority.md#credentials-the-model-proxy-and-the-vault) |
| The GitHub token | `github` | threads' `rux git-credential` (the thread's vault), reading a branch's `.rox.json`, the repo picker and [pull request cards](pull-requests.md) (the authority's default vault) |
| [Action](actions.md) secrets | the secret's name, `NAME@ACCOUNT` for a named account's | the actions a thread runs |
| Git SSH keys | `ssh-agent`, or `ssh-agent:GUEST` | `rux agent` guests (see [Git keys](#git-keys)) |

A member keeps what it fetched in memory only, for 10 minutes, and drops it all when the replicated config changes (a policy change takes effect at once). Nothing is written to disk. Members with `vault: local` use their own rix and never ask; a thread can choose either source.

**No fallback.** When a thread's vault is `leader`, a credential the vault host can't give is an error, never the member's own instead:

- **Denied:** the error names the secret and the command to run on the vault host, such as `the vault host a doesn't let laptop read github. On the vault host, run: rux quorum policy allow laptop github`. A guest's git sees it from the credential helper; an action run fails with it; the model proxy answers 403 with it (503 when the vault host is unreachable).
- **Unreachable:** `github comes from the vault host, which isn't reachable, and this authority's vault is the leader's, so its own rix isn't used instead`. Credentials fetched in the last 10 minutes keep working.
- **Missing:** the error says what to run on the vault host (`rix auth github`, `rix secret set NAME`, `rix secret set NAME --account ACCOUNT`).

### Policy

A member can read only what the vault host's policy allows. A **new member starts with the model providers' credentials and GitHub**: `ANTHROPIC_API_KEY`, `CLAUDE_CODE_OAUTH_TOKEN`, `OPENAI_API_KEY`, `claude`, `codex` and `github`. Every other secret (a `rix secret set NAME`, `ssh-agent`) is denied until you allow it, and `rux quorum policy deny` takes any of the defaults away:

```sh
rux quorum policy                                  # show
rux quorum policy allow laptop ANTHROPIC_API_KEY github
rux quorum policy deny laptop github
```

Edit the policy on the vault host. The vault host answers from its own policy, kept in `~/.rux/quorum-vault-policy.json` (mode 0600), which only `rux quorum policy` on the vault host changes. The replicated config carries a copy, which `rux quorum policy` shows on the other members and which a new vault host starts from when the old one is gone. Whatever else is written there doesn't change what the vault host serves. An entry belongs to the member's credential: a member that leaves and joins again under the same name starts from the defaults, like any new member.

**Upgrading from an earlier rux** (one that kept the policy only in the replicated config): nothing to do. The first time the vault host starts without `~/.rux/quorum-vault-policy.json`, it takes the pack's copy of the policy as its own, once, and logs `this authority is the vault host and had no policy file; it starts from the pack's copy of the policy (N member entries)`. Members keep what they were allowed. From then on the vault host answers from its file only. Other members never create one.

Names are `github`, `claude`, `codex`, the credential names `ANTHROPIC_API_KEY`, `CLAUDE_CODE_OAUTH_TOKEN` and `OPENAI_API_KEY`, any secret from `rix secret set NAME` (and `NAME@ACCOUNT` from `rix secret set NAME --account ACCOUNT`), and `ssh-agent` for the Git key relay (`ssh-agent:GUEST` for one guest). `*` allows everything.

**Named model accounts.** A thread pinned to a [named account](../rix/accounts.md) asks the vault host for
`NAME@ACCOUNT` (`ANTHROPIC_API_KEY@work`, `CLAUDE_CODE_OAUTH_TOKEN@work`, `OPENAI_API_KEY@client-x`,
`GEMINI_API_KEY@research`), answered from that account in the vault host's rix and never from the default.
The names above keep meaning the default account, and new members get only those: allow an account explicitly.
`PROVIDER@ACCOUNT` allows a model provider's credentials in that account (`anthropic@work` covers
`ANTHROPIC_API_KEY@work`, `CLAUDE_CODE_OAUTH_TOKEN@work` and `claude@work`; `openai@client-x` covers
`OPENAI_API_KEY@client-x` and `codex@client-x`); any other secret's account is allowed by its full name:

```sh
rux quorum policy allow laptop anthropic@work GEMINI_API_KEY@research
```

The audit log records the full name, so it shows which account each thread used. The project's account choice
travels with a thread placed on another authority, so it runs with the accounts its project chose where it was started.

### Audit

Every request to the vault host is appended to `~/.rux/quorum-audit.jsonl`: time, member, thread, secret name and result (`ok`, `denied`, `missing`, `error`). Secret values are never logged.

### Skills

Threads on the leader vault get the **vault host's** skills (its `~/.claude/skills`, `~/.codex/skills`, `~/.agents/skills`), not
the member's: the member lists them with `GET /quorum/skills` and fetches the ones the project chose with
`POST /quorum/skills/archive`. The vault host builds the archive under the same [hardening rules](../rix/agent-setup-sync.md#skill-sync-hardening)
as any sync, so files that look like credentials never leave it. Any member may ask (skills aren't secrets, and
no policy entry is needed); each archive is audited as the secret name `skills`. See [skills](projects-and-managers.md#skills).

### Git keys

On a member whose vault is the leader's, guests that get a Git agent use the vault host's Git keys, and private keys never leave the vault host. That's the guests [`rux agent`](rux-agent.md) starts, which clone over SSH. Thread and sub-agent guests don't use Git keys at all: they clone over HTTPS with the GitHub token (see [credentials](credentials.md#github-access)) and launch with `--no-git-agent`.

How it works:

1. `rux agent` runs rox with rux's hook in rix's place (`ROX_HOOKS`; rux hands every event that isn't about Git keys to rix unchanged).
2. At pre-clone the hook asks the member's authority to start a relay for the guest. The authority first asks the vault host for the guest's agent over `/quorum/ssh-agent/GUEST`. The vault host checks the policy (`ssh-agent` or `ssh-agent:GUEST`), audits the request, and has its rix start an agent with its Git keys (`rix git-agent start GUEST@MEMBER --json`). A refusal fails the launch with the command that allows it. rux doesn't fall back to the member's keys.
3. The authority serves a unix socket (`/tmp/rux-UID/ga-HASH.sock`, kept short for macOS) and rox forwards it into the guest as its Git agent. Each agent connection the guest makes is its own WebSocket to the vault host, so after a network blip the next git command just works.
4. The authority lists its relays in `~/.rux/ssh-relays.json` and serves them again, at the same paths, when it restarts. A resume through rux (`rux agent`'s `rox shell`) serves the relay again too.
5. When the guest goes down (`rux agent stop`), the relay stops and the vault host stops its agent (`rix git-agent stop GUEST@MEMBER --forget`).

A member names its own guests, so `ssh-agent:GUEST` limits which guest names a member's relay serves rather than walling one guest off from the rest of that member: allow it only to members you'd trust with `ssh-agent`.

Keys with a passphrase the vault host's rix can't unlock without a terminal fail with rix's message: run `rix git-agent start GUEST@MEMBER` in a terminal on the vault host. `rux quorum status` shows on the `git keys` line whether this authority relays. A guest started or resumed by plain `rox`, outside rux, uses its local rix as before.

## What the pack view carries

Each member pushes a host report to the leader every 2 seconds (and when something changes), and the
leader's pack view (`GET /api/pack`, [the fields](authority.md#one-api-two-clients-tui-and-web-app-in-sync))
is built from them. A report carries the member's host (OS, CPUs, memory and memory used, the disk guests
live on and its free space, load, guest slots, what it can run, its r-x version), its threads and
sub-agents, its rox guests, the UIs connected through it, and the **Proxmox nodes** it reaches (`nodes`,
one entry per node its rox config points at, as it last read it: see [Proxmox VE](../rox/proxmox.md#in-the-pack-and-the-monitor)).
The quorum carries these opaquely; the leader's view keeps each member's `nodes` under it and adds a
top-level `nodes` that merges them, one per node, with `via` listing every member that reaches it, so
several members pointing at the same node or cluster show it once. Members get the leader's view back
as the answer to their report, so every client sees the same thing whichever authority it talks to.
An older member that sends no `nodes` simply contributes none.

## Threads on other authorities

Any authority's web app, TUI and API read the threads that run on another authority of the pack, over the quorum link (`/quorum/proxy/`): the thread, its events and pages, assets and images, its sub-agents' events, and a task's agents, diffs, results, usage and timeline. What another authority answers is served as data, or sandboxed like the owning authority's own assets (and as a download unless it's an image, audio or video), without cookies.

**Acting on a thread is done on the authority that runs it, or on the pack leader.**

- **On the pack leader**, the web app, TUI and API act on any member's thread as on their own: messages, interrupts, wake, sleep, restarting the guest, budgets, decisions and answers to a thread's questions, settings, archive and unarchive, and removing the guest. The leader sends each to the member that runs the thread (`/quorum/act/`), which carries it out. A project's manager or the lead on the leader reaches threads in its scope on other members with its tools (`send_message`, `interrupt_thread`, `remove_thread`, `read_thread`, `view_file`) the same way, over `/quorum/mcp`.
- **On another member**, a thread on a third authority is read-only. Actions are refused with a message naming the owner and the leader: "Open rux on b, or on the pack leader a, to do that". The web app says so up front. On such a thread its message box is locked ("read-only · act on b or a"), and its menu and details card offer no actions. The TUI's composer is locked with the same hint. A manager's tool call gets an error that names both authorities.
- **Only on the owner:** sharing a thread with a person, friends' feedback, reviews, native sessions, guest actions and deleting an archived thread for good.

The member that runs the thread accepts an action from the leader only if all of these hold:

- it's authenticated with the leader's own member credential on the quorum listener;
- it carries the term the leader leads in (`X-Rux-Leader-Term`), and in the member's own raft that member is the leader in exactly that term. A term the pack has moved past is refused, so an authority that used to lead can't act. Before it forwards anything, the leader also confirms with a quorum of the pack that it still leads;
- it's one of the actions above, on a thread that runs on the member.

Each action, carried out or refused, is appended to `~/.rux/quorum-leader-acts.jsonl` on the member that runs the thread, and logged there. An entry records the time, the leader, the term, the thread, the action (`POST /api/threads/ID/archive`, or `mcp remove_thread` with the manager or lead it was for), the status, and any error.

A tool call on another authority gives up after 15 seconds. The error names the authority and its quorum address, so one that's down or unreachable doesn't leave a manager waiting.

A sub-agent's wake-ups reach its parent on another authority only if that parent started it there. A parent's tools reach only the sub-agents it started, wherever the parent runs.

## Trust between members

Every member holds its own credential, and a member that runs modified code still can't read more than the vault host's policy allows it. It can't move leadership by asking, put words in another authority's threads, run work on another authority beyond a sandboxed thread of its own, or wake a thread that didn't start one of its sub-agents.

The pack leader acts on members' threads for its user (see above). That doesn't add an authority you have to trust. The leader already decides membership, confirms every placement and can move the vault host, and leadership moves only when the operator runs `rux quorum promote`. A member takes these actions only from the leader its own raft follows, in that leader's current term, and only with the leader's own credential. So another member's credential, a guest's thread token, or a request relayed by a member can't get an action through. Neither can an authority that has stopped leading. The list of actions is fixed on the member, and every one is audited there.

Raft itself trusts its voters to follow the protocol, so a member that runs modified code can disrupt elections. The leader decides membership: a leader that isn't yours could add members, which get the default allowance, or move the vault host, whose new host then takes the policy only from the old one (or from the pack's copy when the old one can't be reached). Leave such an authority out of the pack.

## Degraded states

| You see | What it means | What still works |
| --- | --- | --- |
| **no leader** | A failover is in progress, or a two-member pack lost its leader. | Running threads continue. New work queues, then fails after 30 seconds. In a two-member pack, run `rux quorum promote HOST` on `HOST`. |
| **vault unreachable** | The vault host is down or cut off. | Credentials already fetched work until their 10 minute TTL. Git over the relay stops. New credentialed work fails with a clear error. Members with `vault: local` aren't affected. |
| **stale / unreachable** (an authority) | The leader hasn't heard from it in several report intervals. | Its work keeps running if the host is fine. The leader stops placing work there. |
| **degraded pack view** | A member can't reach the leader, and shows only itself. | Local threads. |
| **authority isn't running** | You ran `rux quorum` without the daemon. | `create`, `join` and `status` still work. |
