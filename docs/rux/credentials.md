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

**Model requests only.** The proxy forwards model use, not the rest of a provider's API: paths under
`/v1/files`, `/v1/uploads`, `/v1/batches`, `/v1/messages/batches`, `/v1/fine_tuning`, `/v1/organization(s)`,
`/v1/admin`, `/v1/api_keys`, `/v1/assistants`, `/v1/threads`, `/v1/vector_stores`, `/v1/containers`, `/v1/skills` and
`/v1/evals` are refused (403) for every provider. For the built-in `anthropic` and `openai`, the paths Claude
Code and Codex use (`/v1/messages`, `/v1/messages/count_tokens`, `/v1/models`; `/v1/responses`, `/v1/chat/completions`,
`/v1/embeddings`, `/v1/models`) are known; another path is still forwarded and logged once, so the list can follow
the clients. Other providers (OpenAI- or Anthropic-compatible servers) get every path but the refused ones.

**No credential, no request.** When the vault source has no credential for a provider that needs one, the
proxy doesn't forward the request. It answers with an error in the provider's JSON shape, which Claude Code
and Codex show in the thread, naming what to store. Examples: `rux has no openai credential for this thread:
rix has no OpenAI API key or Codex ChatGPT sign-in. Store a key with: rix secret set OPENAI_API_KEY (or rix
auth codex --api-key), or sign in with: codex login, then: rix auth codex`. A missing or denied credential is a 403,
so clients give up after a few retries. An unreachable vault host is a 503, which they retry.

### Codex

Codex ignores `OPENAI_BASE_URL`, and it ignores `OPENAI_API_KEY` too unless it was signed in with one, so
the variables above aren't enough: on its own, Codex calls `api.openai.com` with whatever sign-in the
guest has, which is none. That gives `401 Unauthorized: Missing bearer or basic authentication`. The thread's
`rux codex-bridge` therefore gets the authority's URL (`--model-proxy`) and runs every `codex exec` and
`codex exec resume` with a model provider of its own:

```
-c 'model_providers.rux={name="OpenAI", base_url="http://AUTHORITY:7701/proxy/openai/v1", env_key="OPENAI_API_KEY", wire_api="responses"}'
-c 'model_provider="rux"'
```

Codex then sends `POST /proxy/openai/v1/responses` with the thread token as `Authorization: Bearer`. The
provider is named `OpenAI` because Codex shapes requests by provider name, and only that name keeps the
reasoning it replays between turns. A configured provider uses plain HTTP rather than the Responses
WebSocket. The proxy forwards with whichever OpenAI credential the thread's vault has, in this order:

1. **An OpenAI API key**: `rix secret set OPENAI_API_KEY`, then `rix auth codex --api-key`, then the
   authority's environment. The request goes to `api.openai.com/v1/responses` with `Authorization: Bearer KEY`.
2. **A Codex ChatGPT sign-in**: the `~/.codex/auth.json` that `rix auth codex` recorded after `codex login`.
   The request goes where Codex itself sends it when signed in with ChatGPT,
   `https://chatgpt.com/backend-api/codex/responses`, with the access token as `Authorization: Bearer` and the
   `chatgpt-account-id` header. Only Codex threads get it. A Claude Code or harness thread asking `/proxy/openai`
   with only a ChatGPT sign-in available gets a 403 saying to store an API key.

An API key always wins. To use the ChatGPT sign-in, store no OpenAI API key.

**Refreshing the sign-in.** The authority refreshes it, the guest never does. When the access token is within an
hour of its expiry (or, with no expiry in it, 8 days after `last_refresh`, Codex's own rule), the authority
trades the refresh token at `https://auth.openai.com/oauth/token`, as Codex does, and writes the new tokens back to
the file. It writes under Codex's own lock (`auth.json.lock`), only if the file still holds the refresh token it
started from, and through a temporary file. A cached token is dropped 5 minutes before it expires, and at once
if the backend answers 401. All of this is from codex-cli 0.172's source (`codex-rs/login/src/auth/manager.rs`,
`codex-rs/model-provider-info/src/lib.rs`).

**Trade-off: one file, two users.** `rix auth codex` records your real `~/.codex/auth.json`, so the authority
and a `codex` you run on the same machine share it. Refresh tokens are single-use. The shared lock and the
check before writing keep the two from overwriting each other, and when the authority loses a refresh race it
rereads the file and uses what the winner saved. Codex can still lose the same race against the authority, as it
can against another `codex`, and then signs you out ("refresh token was already used"). If that bothers you, give
the authority its own login with `CODEX_HOME=~/.rux/codex codex login` and
`rix auth codex --auth-file ~/.rux/codex/auth.json`. Never copy one `auth.json` to several machines.

**OpenAI's terms.** OpenAI recommends API keys for automation. Signing in with ChatGPT for "trusted private
automation" is documented, with one `auth.json` per runner or serialized workflow, which matches the authority
being the only process that refreshes it. You may not share your account with other people. See
[Codex authentication](https://learn.chatgpt.com/docs/auth), [CI/CD auth](https://learn.chatgpt.com/docs/auth/ci-cd-auth)
and the [Terms of Use](https://openai.com/policies/terms-of-use/). Use the ChatGPT sign-in for your own threads only,
not in a pack shared with other people. For those, use an API key.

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
default's credential or to the authority's environment: when it's missing the proxy answers 403 naming provider
and account (`rux has no anthropic@work credential for this thread: … Add it with: rix auth claude --account work`).
A provider the thread pins no account for uses the default, as before. Cached keys are per account.

A named Codex account that is a ChatGPT login (`rix auth codex --account NAME --auth-file PATH`) serves its Codex
threads as the default's does (see [Codex](#codex)); an `--api-key` on the account wins. Claude Code threads
use the `anthropic` account, Codex threads `openai`, harness threads their model's provider.

### Vault sources

The `local` vault source reads this host's rix, first match wins: `rix secret get` of
`ANTHROPIC_API_KEY` or `CLAUDE_CODE_OAUTH_TOKEN` (`OPENAI_API_KEY` for OpenAI), then the credential files
`rix auth claude` / `rix auth codex` saved, then the authority's own environment. Another provider's key
is `rix secret get KEY`, then the environment. Keys are held in
memory for 10 minutes and never written to disk. The `leader` vault source asks the pack's vault host
over the quorum link, under its [policy and audit](quorum.md#policy); it is the default for threads
in a pack. When the vault source can't give a key (vault host unreachable, denied, missing), the proxy
answers 403 with the reason (503 when the vault host is unreachable); a denial names the `rux quorum policy allow MEMBER NAME` command to run on
the vault host. The `leader` source never falls back to this host's rix. For OpenAI it asks for `OPENAI_API_KEY[@ACCOUNT]`, then `codex[@ACCOUNT]`, the vault host's Codex ChatGPT sign-in, which `openai@ACCOUNT` in the policy allows. The vault host refreshes that sign-in itself and answers with the access token, its account ID and expiry only. The refresh token never leaves the vault host, so members can't spend it.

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
- Read-only agents (`access: read`, reviewers by default) can't push: `rux git-credential` answers them
  only for their clone, in a window the authority keeps itself. It opens when the runner first connects
  or first asks, and closes after 2 minutes or 3 answers (the commit identity, the clone, a retry), or
  earlier when the runner reports its checkout; then it's 403 for good. They never get one when they work
  in a worktree of their task's checkout. A reviewer in a guest of its own on a private repo can't fetch new commits after
  that.
- What guards your main branch against a guest that misbehaves is GitHub itself: turn on branch
  protection (or a ruleset) for `main` that requires a pull request, so no token a guest holds can
  push to it directly. rux's own rule that agents push branches only is a convention, not a control.
- Guests get no SSH keys: rux starts them with `rox up --no-git-agent`, and SSH remotes are rewritten
  to HTTPS.
- If the branch has a `.rox.json` or `.rox.sh`, the authority reads it with the same token: a shallow
  fetch, where git gets the token from its environment, never from its arguments or config. rox then
  fetches the branch on the authority with rix's token and copies it into the guest
  (`rox up --clone-here`), so the guest never holds the token while it's set up or while `.rox.sh` runs.
  See [the repo's .rox.json and .rox.sh](projects-and-managers.md#the-repos-roxjson-and-roxsh).

The harness and `rux agent` guests are different: they clone over SSH with your key through rix's Git agent (see [sub-agent guests](rux-agent.md#sub-agent-guests)). On a pack member whose vault is the leader's, that agent is a relay to the vault host's keys (see [quorum: Git keys](quorum.md#git-keys)).
