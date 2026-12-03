---
sidebar:
  order: 3
---

# Agent setup sync

Besides [credentials](credentials.md), rix can copy parts of this machine's own Claude Code and Codex setup into
guests: skills, instructions, remote MCP servers and settings.

```sh
rix sync show                          # what each agent's guests would get now
rix sync set claude skills,instructions
rix sync set codex skills,instructions,mcp,settings
rix sync set claude none               # nothing
rix sync set claude skills --mcp linear,sentry   # only these remote MCP servers
```

The default, with no `sync` setting, is **skills and instructions**. `rix sync set` rewrites all four switches,
so list everything you want. Items:

| Item | Copies | From (this machine) | To (guest `~`) |
| --- | --- | --- | --- |
| `skills` | each skill folder holding a `SKILL.md`, under the [skill sync rules](#skill-sync-hardening) (not `.git`; no links out of the folder; no credential-looking files; 10 MB at most). A skill named `rox` is skipped | Claude: `~/.claude/skills`; Codex: `~/.codex/skills` and `~/.agents/skills` | `.claude/skills`, `.codex/skills`, `.agents/skills` |
| `instructions` | `CLAUDE.md` / `AGENTS.md` | `~/.claude/CLAUDE.md`, `~/.codex/AGENTS.md` | same paths |
| `mcp` | remote MCP servers only (Claude: `type` `http`/`sse` with a `url`; Codex: a `url` and no `command`) | `mcpServers` in `~/.claude.json`; `mcp_servers` in `~/.codex/config.toml` | `.claude.json`, `.codex/config.toml` |
| `settings` | settings, minus host-bound keys | `~/.claude/settings.json`; `~/.codex/config.toml` | `.claude/settings.json`, `.codex/config.toml` |

`CLAUDE_CONFIG_DIR` and `CODEX_HOME` relocate the source folders. A skill reaches the agent whose folder it's in: one in
`~/.claude/skills` reaches Claude Code only, one in `~/.codex/skills` or `~/.agents/skills` Codex only (put it in both, or
link it, for both). rux's harness loads no skills yet. `--mcp NAMES` (a comma list) replaces `mcp`
and copies only those servers; a named server that is missing or runs a local program is skipped with a warning
(install such servers in the guest image).

## Which skills: per guest

By default a guest gets every skill. A launch can narrow that, and rix remembers the choice for the guest's later
syncs (`rix apply`):

```sh
rox up --skills go-testing,release-notes     # only these skills (by folder name)
rox up --skills none                         # no skills
rix apply NAME --skills go-testing           # change a running guest's choice, and sync
rix apply NAME --setup-only                  # sync agent setup only: no credentials, no Git identity
rix sync show --json                         # every skill here, with what of it is left out
```

`--skills-from DIR` (on `rox up` and `rix apply`) reads skills from `DIR`, laid out like a home
(`DIR/.claude/skills`, …), instead of this machine's folders: rux uses it to hand a guest in a pack the vault
host's skills. [rux](../rux/projects-and-managers.md#skills) chooses the list per project.

## Skill sync hardening

Every skill is read under the same rules, for a sync, for `rix sync show` and for rux's skills list:

- **Links.** A link inside a skill is copied only when it points at a file inside the skill's own folder. A link that
  leaves the folder, or points at a folder, is left out and reported. (The skill folder itself may be a link, as
  skill managers install them: its target is the folder.)
- **Files that look like credentials are never copied**, and each is reported ("secret found"), while the rest of
  the skill is: by name, `.env` and `.env.*` (not `.env.example`, `.sample`, `.template`, `.dist`), `*.pem`, `*.key`,
  `*.p12`, `*.pfx`, `*.keystore`, `*.jks`, `*.ppk`, `*.asc`, `*.gpg`, SSH keys (`id_rsa`, `id_ed25519`, …),
  `credentials*`, `.netrc`, `.pgpass`, `.npmrc`, `.pypirc`, `.git-credentials`, `secret(s)`, `token`; by content
  (the first MB of each file), private key blocks, AWS access keys and `AWS_SECRET_ACCESS_KEY` values, and
  Anthropic, OpenAI and GitHub tokens. Placeholders such as `…EXAMPLE` or `sk-...` don't count.
- **Size.** A skill over 10 MB or 2,000 files isn't copied at all.
- `.git` folders, sockets and devices are skipped.

## What stays behind

Settings that name programs or paths on this machine or hold its secrets are not copied: Claude's `hooks`,
`statusLine`, `apiKeyHelper`, `awsAuthRefresh`, `awsCredentialExport`, `otelHeadersHelper`, `env`,
`enabledPlugins`, `extraKnownMarketplaces`; Codex's `notify`, `projects`, `mcp_servers`, `hooks`, `plugins`,
`marketplaces`, `desktop`. When it adds MCP servers, rix sets `hasCompletedOnboarding` in the guest's
`~/.claude.json` if it isn't set.

In the [config](configuration.md), `agents.AGENT.sync` is an object: `{"skills": true, "instructions": true,
"settings": false, "mcp": false}`, where `mcp` is `true` (all remote servers), `false`, or a list of names.

## How a sync lands in the guest

rix builds one tar archive and pipes it to `rix-guest.sh` through `rox exec`. It is merged, not overwritten:
keys and MCP servers rix put in `~/.claude.json` and `~/.codex/config.toml` last time are removed first and the
current ones added, so settings you made in the guest stay. A record, `~/.rox/synced.json` in the guest, lists
what rix synced, so what you stopped syncing is removed next time. On the guest:

- One sync at a time: `~/.rox/sync-lock` is a symlink holding `PID:START` of its owner. A lock is taken over only
  if its owner is gone, never for its age. A second sync fails with "Another sync is running". If
  `~/.rox/sync-lock` is a folder, rix refuses and leaves it. If a stuck `~/.rox/sync-reap` blocks things, remove it.
- The archive is unpacked into `~/.rox/sync-work/stage` and checked (paths must be relative, inside
  `.claude`, `.codex` or `.agents`, without `..`; the archive must end with its completeness marker) before
  anything changes.
- Each path is then swapped in, with the old one kept in `~/.rox/sync-work/undo`, and a journal written first.
  Any failure, or a later sync after a crash, restores the originals. If it can't, the backups stay in
  `~/.rox/sync-work` and the error says so; the next sync tries again.
- Stale paths from the previous sync are removed only after the new setup is in place.

Syncs run on launch (see [the rox contract](rox-contract.md)) and from [`rix apply`](pushing-to-guests.md).
