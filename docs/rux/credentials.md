---
sidebar:
  order: 7
---

# Credentials

rux stores no credentials. Everything it needs comes from [rix](../rix/index.md), and guests only get what they need for their own work.

## Credentials come from rix

rux stores no credentials. Everything it needs comes from rix, on the machine running rux (for `rux serve`, the Mac):

| What | From | Set it with |
| --- | --- | --- |
| Claude Code or Codex in thread guests, Claude Code or Codex in `rux agent` guests | rox's hooks into rix, because rux starts guests with `rox up --agents claude` (or `codex`) | `rix auth claude`, `rix auth codex` |
| GitHub, for the repo picker and for git in guests | `rix credential github`, through the vault source | `rix auth github` (a token), or nothing to use `gh`'s login |
| Secrets that [actions](actions.md) list | `rix secret get`, through the thread's vault source | `rix secret set NAME` (`--account ACCOUNT` for `NAME@ACCOUNT`) |
| Model API keys for the [harness](models.md) | rix secrets named for the provider | `rix secret set ANTHROPIC_API_KEY`, … |

rux's own per-thread tokens only let a guest's runner talk to its own thread.

In a [pack](quorum.md), "this host's rix" depends on the thread's [vault source](#vault-sources): `local` is the authority's own rix, `leader` the vault host's, for the GitHub token, action secrets and model keys (not for the sign-ins rix pushes into `rux agent` guests, which are this host's). The repo picker and pull request cards use the authority's default source.

## The model proxy

Thread guests never hold model keys. The [authority](serve.md) serves a reverse proxy on the guest
listener, and the thread's `claude` runs with:

| Variable | Value |
| --- | --- |
| `ANTHROPIC_BASE_URL` | `http://AUTHORITY:7701/proxy/anthropic` |
| `ANTHROPIC_AUTH_TOKEN` | the thread token |
| `OPENAI_BASE_URL` | `http://AUTHORITY:7701/proxy/openai/v1` |
| `OPENAI_API_KEY` | the thread token |

The runner removes `ANTHROPIC_API_KEY`, `CLAUDE_CODE_OAUTH_TOKEN` and the like from the environment of
the processes it starts. For each request the proxy checks that the token belongs to a live thread
(401 otherwise), takes the real key from the thread's **vault source**, replaces the client's
credentials and forwards to `api.anthropic.com` or `api.openai.com`, streaming responses. A Claude Code
subscription token (`sk-ant-oat…`) is sent as `Authorization: Bearer` with `anthropic-beta: oauth-2025-04-20`;
an API key as `x-api-key`. Cookies are dropped, and the real key is never sent to the guest.

### Other providers

The proxy serves every provider the authority knows at `/proxy/NAME`: the built-ins (`openrouter`, `groq`,
`ollama`, `lmstudio`, …) and those in its `~/.rux/harness.json` (see [models](models.md#local-and-self-hosted-servers)).
A NAME it doesn't know is a 404, and a request only ever goes to that provider's `base_url`, under its path
(`..` segments are refused), so the thread token can't be used to reach arbitrary URLs.

| Provider kind | Guest's base URL | Forwarded to | Key sent as |
| --- | --- | --- | --- |
| `anthropic` | `http://AUTHORITY:7701/proxy/NAME` (clients add `/v1/messages`) | the `base_url`, the API's root (a trailing `/v1` is dropped) | `x-api-key` |
| `openai` | `http://AUTHORITY:7701/proxy/NAME/v1` | the `base_url` (`…/v1`, or whatever path it has) | `Authorization: Bearer` |

`"auth": "bearer"` or `"auth": "x-api-key"` on a provider changes how its key is sent. The key is the rix
secret the provider's `key` names, read through the thread's vault source like the others; a provider
with no `key` (a local Ollama or oMLX) gets no credential at all. The provider's `headers` are added.

`base_url` overrides of `anthropic` and `openai` count too: with `"anthropic": {"base_url": "http://localhost:8000"}`,
Claude Code threads (`ANTHROPIC_BASE_URL` is still `/proxy/anthropic`) talk to that server, and the model
picker lists that server's models. A moved built-in doesn't send your Anthropic or OpenAI key or Claude
subscription to the new server: it sends only the `key` its harness.json entry names, or nothing. While
`anthropic` and `openai` stay on their own hosts they keep the lookup below.

**Which harness.json.** The proxying authority's own: the one whose guest listener the thread talks to,
which is the authority running the thread. In a pack, put the provider in that host's `harness.json`.
`base_url`s resolve on that host, so `http://localhost:11434` is the Ollama running next to that authority,
not on your laptop or in the guest. The key still comes from the thread's vault source, so with the
`leader` source the vault host's policy must allow the secret (`rux quorum policy allow MEMBER OPENROUTER_API_KEY`).

**Streaming.** Responses are passed through as they arrive (server-sent events are flushed event by
event). The proxy sets no overall deadline: a long answer streams for as long as it takes, and ends when
the guest hangs up. It waits up to 30 minutes for a response to start, which covers a long prompt
prefill on a local model.

**Trade-off.** Every built-in is reachable by a thread token, keyless ones included: a thread can send
requests to whatever listens on `localhost:11434` (Ollama) and `localhost:1234` (LM Studio) on the
authority host, and to any `base_url` in its `harness.json`, at any path under it. Don't point a provider
at a service you wouldn't let your threads use.

### Named accounts

With [named model accounts](../rix/accounts.md) in rix, a [project](projects-and-managers.md#model-accounts)
can choose one per provider (`{"anthropic": "work", "gemini": "research"}`). Each thread pins its project's
choice when it starts (`accounts` on the thread), and the proxy resolves every request **thread → account →
credential**: the `local` source reads that account's `ANTHROPIC_API_KEY` / `CLAUDE_CODE_OAUTH_TOKEN` secrets,
then its `rix auth claude --account` file (`OPENAI_API_KEY`, then `rix auth codex --account --api-key`, for
openai; `rix secret get --account NAME KEY` for any other provider). A named account never falls back to the
default's credential or to the authority's environment: when it's missing the proxy answers 502 naming provider
and account (`rux has no anthropic@work credential for this thread: … Add it with: rix auth claude --account work`).
A provider the thread pins no account for uses the default, as before. Cached keys are per account.

A named Codex account that is a ChatGPT login (`--auth-file`) can't be used through the proxy, which needs an
API key, the same as the default today; give the account `--api-key` for proxied threads. Claude Code threads
use the `anthropic` account, Codex threads `openai`, harness threads their model's provider.

### Vault sources

The `local` vault source reads this host's rix, first match wins: `rix secret get` of
`ANTHROPIC_API_KEY` or `CLAUDE_CODE_OAUTH_TOKEN` (`OPENAI_API_KEY` for OpenAI), then the credential files
`rix auth claude` / `rix auth codex` saved, then the authority's own environment. Another provider's key
is `rix secret get KEY`, then the environment. Keys are held in
memory for 10 minutes and never written to disk. The `leader` vault source asks the pack's vault host
over the quorum link, under its [policy and audit](quorum.md#policy); it is the default for threads
in a pack. When the vault source can't give a key (vault host unreachable, denied, missing), the proxy
answers 502 with the reason; a denial names the `rux quorum policy allow MEMBER NAME` command to run on
the vault host. The `leader` source never falls back to this host's rix.

The thread's vault source gives its GitHub token (for its guest's `rux git-credential` and the
authority's read of its branch) and its actions' secrets the same way: `local` reads `rix credential github`
and `rix secret get` on this host, unchanged; `leader` asks the vault host for `github` and for each
secret by name (`NAME@ACCOUNT` for a named account's), each policed and audited there. The repo picker and
pull request cards, which belong to no thread, use the authority's default source. Turn the proxy off with `--model-proxy=false`. Without the proxy, rix signs the guest's agent in itself, and rux passes the thread's anthropic and openai accounts to `rox up --account claude=NAME --account codex=NAME`.

Thread and sub-agent guests are launched with `rox up --credentials=false --no-git-agent`.
`--credentials=false` sets `launch.credentials: false` in the hook payload ([contract](../rox/rix-contract.md)),
so rix pushes no Claude Code or Codex sign-in into them; it still syncs agent setup. `--no-git-agent`
means they get no Git SSH agent either (see [GitHub access](#github-access)). Guests from the deprecated
`rux agent spawn` aren't launched that way and still get their sign-in and Git agent from rix.

## GitHub access

This is for [`rux serve`](serve.md) threads:

- The repo picker lists what the account can see (`GET /user/repos` with rix's token).
- The runner clones the repo inside the guest. Git there, for the clone and for anything Claude runs,
  uses `rux git-credential`, which fetches the token from `rux serve` when git needs it. `rux serve`
  gets it from the thread's [vault source](#vault-sources): this host's rix (asked at most every five
  minutes), or in a pack the vault host's (held for 10 minutes). The token isn't written to the guest's disk or git
  config. Commits use your host `git config --global` name and email when both are set, else your GitHub name and noreply address. Guests started by `rox up` get the same identity from rix as their global Git config.
- That token can reach everything the account can, so treat a guest like your own shell, or give rix
  a fine-grained token limited to the repositories agents work on. `rux serve --github=false` turns
  GitHub access off.
- Guests get no SSH keys: rux starts them with `rox up --no-git-agent`, and SSH remotes are rewritten
  to HTTPS.
- If the branch has a `.rox.json` or `.rox.sh`, the authority reads it with the same token: a shallow
  fetch, where git gets the token from its environment, never from its arguments or config. rox then
  fetches the branch on the authority with rix's token and copies it into the guest
  (`rox up --clone-here`), so the guest never holds the token while it's set up or while `.rox.sh` runs.
  See [the repo's .rox.json and .rox.sh](projects-and-managers.md#the-repos-roxjson-and-roxsh).

The harness and `rux agent` guests are different: they clone over SSH with your key through rix's Git agent (see [sub-agent guests](rux-agent.md#sub-agent-guests)). On a pack member whose vault is the leader's, that agent is a relay to the vault host's keys (see [quorum: Git keys](quorum.md#git-keys)).
