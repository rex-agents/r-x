---
sidebar:
  order: 4.5
---

# Named model accounts

An advanced, opt-in feature: keep more than one credential for a model provider, say a personal Claude
subscription and a work one, or a client's OpenAI key, and let [rux projects](../rux/projects-and-managers.md#model-accounts)
choose which one their threads use.

The credentials you already have are the **default account**. Nothing about them changes, nothing moves on
disk, and nothing about accounts shows anywhere (rix, the rux app, the monitor) until you add a named one.

## Adding accounts

```sh
rix auth claude --account work                      # a Claude subscription token or Anthropic API key
rix auth codex --account client-x --api-key         # an OpenAI API key
rix auth codex --account client-x --auth-file ~/.codex-client-x/auth.json   # a ChatGPT login
rix secret set GEMINI_API_KEY --account research    # any API-key provider's secret
rix secret set OPENROUTER_API_KEY --account work --stdin < key.txt
```

They take the same kinds of credential as the default ones. A named Codex ChatGPT login needs its own
login file: run `CODEX_HOME=~/.codex-client-x codex login`, then point `--auth-file` at it (without
`--auth-file`, `rix auth codex --account` asks for an API key rather than reusing this machine's own login,
which is the default account's). Any secret a provider in rux's `harness.json` names as its `key` can have
accounts the same way; `ANTHROPIC_API_KEY`, `CLAUDE_CODE_OAUTH_TOKEN` and `OPENAI_API_KEY` set with
`--account` count as that account's anthropic or openai credential. A rux thread pinned to an openai account uses its API key if it has one, else its ChatGPT login, through the model proxy, which refreshes it ([Codex](../rux/credentials.md#codex)). In a pack the vault host does that refreshing, and its policy allows the login as `codex@ACCOUNT` (or `openai@ACCOUNT`).

Account names are 1–32 lowercase letters, digits and dashes, starting with a letter or digit
(`[a-z0-9][a-z0-9-]{0,31}`). `default` is reserved for the unnamed account; leave `--account` out to use it.

## Listing and removing

```sh
rix account ls            # provider, account, kind, where it came from; never values
rix account ls --json     # {"accounts": [{"provider", "name", "kind", "agent"|"secret"}]}
rix account rm anthropic work
rix auth claude --account work --off                # just the Claude credential of the account
rix secret rm GEMINI_API_KEY --account research
rix secret get --json --account research GEMINI_API_KEY   # for tools such as rux
```

`provider` is the model proxy's provider name: `anthropic` for `rix auth claude --account` and the
`ANTHROPIC_API_KEY` / `CLAUDE_CODE_OAUTH_TOKEN` secrets, `openai` for `rix auth codex --account` and
`OPENAI_API_KEY`, otherwise the secret's own name (`GEMINI_API_KEY`). `kind` is `oauth` (a Claude
subscription token), `api_key`, `chatgpt_login` (a Codex login file) or `secret`. `rix account rm PROVIDER NAME`
removes the agent credential and the provider's secrets in that account; a Codex login file rix only refers to
is left where it is. Threads pinned to a removed account fail their model requests (they never fall back to the
default) until you add it again.

`rix secret get --account NAME` returns that account's values only: a name the account lacks is
`missing`, even when the default has it.

## On disk

| Path (beside `config.json`, `~/.config/rix/`) | Holds |
| --- | --- |
| `config.json` → `"accounts": {"claude": {"work": {"token_file": PATH}}, "codex": {"client-x": {"auth_file": PATH}}}` | which file each agent account uses |
| `accounts/AGENT/NAME/claude-token`, `anthropic-api-key`, `openai-api-key` | values `rix auth --account` saved (directories 0700, files 0600) |
| `accounts/secrets.json` | named secrets' accounts, `{"GEMINI_API_KEY": {"research": "…"}}` (0600) |

Defaults stay where they were: `config.json` → `agents`, the files beside it, and `secrets.json`. Removing the
`accounts` folder and the `accounts` key goes back to defaults only.

## Guests

Model credentials normally never enter a rux thread's guest: the [model proxy](../rux/credentials.md#named-accounts)
swaps them in per request. Where rix does sign a guest's agents in itself (`rox up` without rux, or rux with
`--model-proxy=false`), choose accounts per agent:

```sh
rox up --agents claude,codex --account claude=work --account codex=client-x
rix apply NAME --account codex=client-x      # switch a running guest (codex=default goes back)
```

The guest gets that account's credential (`~/.rox/agents.env` for Claude Code, `~/.codex/auth.json` or
`codex login` for Codex). rix remembers the guest's accounts in its state (`accounts` in
`~/.local/state/rix/GUEST/state.json`), so later `rix apply` runs push the same ones. A named account that
isn't there fails the push; rix never pushes the default in its place. `rox up --host H --vault here` passes
the accounts to this machine's `rix apply`.

## In a pack

Members whose vault is the pack's vault host ask for a named account's credential as `NAME@ACCOUNT`
(`ANTHROPIC_API_KEY@work`, `GEMINI_API_KEY@research`), from the vault host's rix. Its policy must allow it:
see [quorum policy](../rux/quorum.md#policy).
