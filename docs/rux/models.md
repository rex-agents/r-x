---
sidebar:
  order: 2
---

# Models

Every agent in the `rux` [harness](lead-and-sub-agents.md) runs on a model you name as `provider/model`: Claude, any OpenAI-compatible server, or the Claude Code and Codex CLIs. This page covers choosing models, the built-in providers and the config file.

## Models: Claude Code, Codex, Claude, or anything OpenAI-compatible

Name a model as `provider/model`. The lead uses `--model`; the sub-agents use `--agent-model`
(default: the lead's), and the lead can pick one per agent. Without `--model`, rux uses
`lead_model` from `~/.rux/harness.json`, else `anthropic/claude-opus-5-5` when there's an Anthropic API key, else
`claude-code` when `claude` is installed, else `codex` when `codex` is.

Change models during a session with `/model`: it picks the selected agent's provider (showing which
have keys), then its model from the provider's own list (type to filter, or type a model it doesn't
list). The agent carries on with the conversation so far. `/agent-model` sets the model for sub-agents
started from then on. Switching waits for the agent's turn to end; `esc` interrupts it.

### Codex

`codex` (or `codex/MODEL`) runs each agent on OpenAI's Codex CLI, headless (`codex exec --json`),
so your ChatGPT sign-in works. A Codex lead or manager on your machine ([`rux codex`](rux-claude.md#codex))
runs the interactive CLI with your own sandbox and approval settings; rux's tools reach it over MCP and are
approved, so it doesn't ask before calling them.

Codex threads, sub-agents, managers and leads run in their guests without Codex's sandbox, and get the same rux
tools as Claude Code threads: whatever the authority's guest `/mcp` serves the thread (`start_thread`,
`list_threads`, `send_message`, `read_thread`, `view_file`, `update_notes`, ...), so a Codex thread can start and
manage agents. `rux codex-bridge` passes Codex `-c mcp_servers.rux.url=…/mcp`,
`bearer_token_env_var="RUX_THREAD_TOKEN"` and `default_tools_approval_mode="approve"`: the token is only in the
bridge's environment, never in Codex's arguments or on disk, and no tool call waits on an approval. Codex finds
MCP tools through its `tool_search` tool, so the model searches before its first rux call. Their guests hold no sign-in: Codex sends its model requests to the authority's
[model proxy](credentials.md#codex) with the thread token, and the proxy signs them with what `rix auth codex`
stored. An OpenAI API key wins (`rix secret set OPENAI_API_KEY` or `rix auth codex --api-key`), else your ChatGPT
sign-in (`codex login`, then `rix auth codex`), which the authority refreshes. The model picker says which one
Codex threads will use (`codex · api key`, `codex · chatgpt sign-in`, `codex · vault host` in a pack), or
`codex · not signed in` with what to store. With neither, a Codex turn fails with the proxy's message naming both.

### Claude Code

`claude-code` (or `claude-code/MODEL`, such as `claude-code/opus`) runs each agent on Claude Code
itself, headless, so your Claude subscription works. Claude Code runs its own tools and rux shows its
work in the same window. The lead's Claude Code runs on your machine: Read, Grep and Glob run freely,
the rux tools come from rux over MCP, and anything else (Bash, edits) asks you in rux first, unless your
Claude Code settings already allow it or it's a command Claude Code knows only reads. A sub-agent's
Claude Code runs in its guest with permissions skipped, since the guest is its sandbox; rox installs it
and rix signs it in with what `rix auth claude` stored.

### Examples

These names are a thread's model (the web app's model picker, `POST /api/threads` `model`): `anthropic/claude-opus-5-5`, `openai/gpt-5`, `ollama/qwen3-coder:30b`, `omlx/MODEL` (a [harness.json provider](#local-and-self-hosted-servers)), `claude-code`, `codex`. (`rux agent --model` went with the in-process harness; see [lead and sub-agents](lead-and-sub-agents.md#what-happened-to-the-in-process-harness).)

### Claude and effort

Claude goes through the Anthropic Messages API, with adaptive thinking, prompt caching, server-side
compaction for long sessions, and the server-side refusal fallback on the models that take it.
`--effort` (or `effort` in the config) sets low, medium, high (default), xhigh or max. Each agent has its own,
which `/effort` or the picker's `←` `→` change (`auto` is the engine's default). Every other provider speaks the OpenAI chat
completions API with streaming tool calls.

### OpenAI-compatible

Built in: `anthropic`, `openai`, `openrouter`, `groq`, `deepseek`, `xai`, `together`, `gemini`,
`mistral`, `ollama` and `lmstudio`. Each key is a rix secret named for the provider
(`ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `OPENROUTER_API_KEY`, …); the environment is the fallback, and
Anthropic also takes an `ant auth login` profile. rux tells you which secret to set when one is missing
(see [rix secrets](../rix/index.md)).

```
rix secret set ANTHROPIC_API_KEY     # create one at https://platform.claude.com/settings/keys
```

Add other OpenAI-compatible servers, and set defaults, in `~/.rux/harness.json` (or the file `RUX_HARNESS_CONFIG` names);
command-line flags override it. A provider's `kind` is `openai` (the default) or `anthropic`, `key` names the rix secret (then
environment variable) with its API key, and `headers` adds request headers:

```json
{
  "lead_model": "anthropic/claude-opus-5-5",
  "agent_model": "anthropic/claude-sonnet-5-5",
  "effort": "high",
  "providers": {
    "vllm": {"kind": "openai", "base_url": "http://gpu-box:8000/v1", "key": "VLLM_API_KEY"}
  }
}
```

A provider entry with the name of a built-in fills in what it leaves out from the built-in: `"ollama": {}`
is Ollama as built in. Once an entry moves a built-in's `base_url`, though, it gets no key unless it
names one: your OpenAI key isn't sent to the server you pointed `openai` at.

## Local and self-hosted servers

Threads use these through the [model proxy](credentials.md#other-providers) on their authority, so a
thread's guest needs no key and no route to the server. The proxy runs on the authority host, so
`http://localhost:…` in `base_url` is a server on **that** host (the one running `rux authority`), and
it's that host's `~/.rux/harness.json` that counts. In the web app's model picker, the provider shows up
next to Claude Code, Codex, Anthropic API and OpenAI API once it's usable: its key is in rix, or it has
no key and is in `harness.json` (Ollama and LM Studio also show when their server answers). Pick it,
then one of the models its server lists (`GET /models`). The thread runs on rux's own agent loop (engine
`harness`) with the model `NAME/MODEL`.

`kind` decides the API: `openai` for chat completions, `anthropic` for the Messages API. For `openai`,
`base_url` is the URL the API's paths hang off, usually ending in `/v1`; for `anthropic`, it's the root
(clients add `/v1/messages`; a trailing `/v1` is dropped). `auth` (`bearer` or `x-api-key`) changes how
the key is sent, if the server wants the other one.

### oMLX

[oMLX](https://github.com/jundot/omlx) serves MLX models on Apple Silicon, on port 8000, with an
OpenAI-compatible API (`/v1/chat/completions`, `/v1/models`) and an Anthropic-compatible one
(`/v1/messages`). For rux's agent loop on its OpenAI API:

```json
{
  "providers": {
    "omlx": {"kind": "openai", "base_url": "http://localhost:8000/v1", "key": "OMLX_API_KEY"}
  }
}
```

and `rix secret set OMLX_API_KEY` with the key oMLX was started with (`--api-key`). Without a key, drop
`"key"` and turn off oMLX's key check for localhost in its admin panel. Then pick **omlx** in the model
picker, or create a thread with `"provider": "omlx", "model": "MODEL"` (or `"engine": "harness",
"model": "omlx/MODEL"`).

For **Claude Code** threads on oMLX, point the `anthropic` provider at oMLX's Anthropic API. Claude Code
in the guest still talks to `/proxy/anthropic`, which now forwards to oMLX:

```json
{
  "providers": {
    "anthropic": {"kind": "anthropic", "base_url": "http://localhost:8000", "key": "OMLX_API_KEY"}
  }
}
```

Every Claude Code thread on that authority then uses oMLX, with a model oMLX serves (set the thread's
model to its name). Your Anthropic key and Claude subscription aren't sent there. Remove the entry to go
back to Anthropic. (If oMLX wants its key as `Authorization: Bearer` rather than `x-api-key`, add
`"auth": "bearer"`.)

### Ollama

Ollama is built in at `http://localhost:11434/v1`, with no key, so nothing needs configuring: once
`ollama serve` runs on the authority host, **ollama** shows in the picker, with the models you've pulled
(`ollama/qwen3-coder:30b`, …). To use one on another machine, or to list it even while it's down:

```json
{
  "providers": {
    "ollama": {"base_url": "http://gpu-box:11434/v1"}
  }
}
```

Recent Ollama releases also serve the Anthropic Messages API, so Claude Code threads can run on it with
`"anthropic": {"kind": "anthropic", "base_url": "http://localhost:11434"}`, the same way as oMLX above.

Hosted OpenAI-compatible services work the same way with a key: `rix secret set OPENROUTER_API_KEY`
makes the built-in **openrouter** usable (`openrouter/anthropic/claude-sonnet-4.5`), and a provider of
your own takes `base_url`, `key` and, if it needs them, `headers`.

## Gemini (Google)

Gemini models run on rux's own agent loop (engine `harness`) through Google's OpenAI-compatible API.
`gemini` is a built-in provider, so there's nothing to configure beyond the key:

1. Create an API key in [Google AI Studio](https://aistudio.google.com/apikey).
2. Store it on the authority host: `rix secret set GEMINI_API_KEY`.
3. In the web app's model picker, choose **gemini**, then one of the models Google lists for your key.
   Over the API, create the thread with `"provider": "gemini", "model": "MODEL"` (or
   `"engine": "harness", "model": "gemini/MODEL"`).

The thread's guest gets no Google key: it calls `/proxy/gemini` on its authority with its thread token,
and the proxy adds `GEMINI_API_KEY` and forwards to
`https://generativelanguage.googleapis.com/v1beta/openai`. Usage is billed to the key's Google Cloud
project.

Limits: the thread's effort setting isn't passed to Gemini (rux sends `reasoning_effort` only to
`openai` and `openrouter`), so Gemini uses its own default thinking level. Gemini on Vertex AI, with
Google Cloud credentials rather than an AI Studio key, isn't supported.

### Antigravity and Gemini CLI

rux doesn't run Google's agent CLIs as engines the way it runs Claude Code and Codex. Antigravity's CLI
(`agy`) has a headless mode, but Google's FAQ says wrapping it in third-party agents isn't supported on
consumer plans, and its terms treat using a Google sign-in through third-party software as grounds for
suspension. Gemini CLI no longer accepts consumer Google sign-ins. The API key path above is the
supported way to use Gemini from rux. (Checked 2026-11-30: [Antigravity FAQ](https://antigravity.google/docs/faq/),
[terms](https://antigravity.google/terms).)
