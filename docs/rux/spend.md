---
sidebar:
  order: 3
---

# Spend and budgets

rux measures what every thread's model calls use, whatever runs them (Claude Code, Codex with an API
key or a ChatGPT sign-in, the rux harness on any provider), estimates what that costs, and enforces
the budgets you give a task's agents and the task itself.

## How it's measured

Guests never hold model keys: every model request a thread makes goes through its authority's
[model proxy](credentials.md) (`/proxy/PROVIDER/...`), which swaps in the real credential. The proxy
also reads the token usage the provider reports in each response, as the response passes through,
without buffering it:

| API | Where the usage is |
| --- | --- |
| Anthropic Messages (Claude Code, the harness on `anthropic/…`) | `usage` on the message: input, output, cache-write and cache-read tokens. Streamed, `message_start` has the input side and the last `message_delta` the output. |
| OpenAI Chat Completions and OpenAI-compatible providers (Gemini, OpenRouter, DeepSeek, Groq, Ollama, …) | `usage`: `prompt_tokens` (cached ones in `prompt_tokens_details`), `completion_tokens` (reasoning in `completion_tokens_details`). Streamed, the last chunk has it when the client asks for it (`stream_options.include_usage`; the rux harness does). |
| OpenAI Responses (Codex with an API key, and the ChatGPT backend Codex uses when signed in with ChatGPT) | `usage`: `input_tokens` (cached in `input_tokens_details`), `output_tokens` (reasoning in `output_tokens_details`). Streamed, on `response.completed`. |

The tokens go to the thread that made the request (its token says which), by provider and model, with
the account it's pinned to and the plan of the credential used. Each thread keeps counters in its
directory (`usage.json`): totals by kind (input, output, cache read, cache write, reasoning where
reported), a per-model breakdown, and hourly buckets for the last 8 days (for *today* and *7 days*).
There's no per-request log. The counters survive restarts.

A thread whose model calls don't go through the proxy (an authority started without it) isn't
metered; for those rux shows what the engine itself reports, which only Claude Code does.

## Estimates and billing

The cost is **tokens × list price**, from a versioned price table built into rux (`spend.TableVersion`,
in `internal/rux/spend/prices.go`): Claude, OpenAI and Gemini models, and a few common others.
Cache reads and writes are priced separately where the provider prices them (Anthropic's cache reads
are a tenth of input and 5-minute writes 1.25 times input; OpenAI and Gemini bill cached input at
their cached price). Long-context surcharges, batch and priority tiers aren't modelled. A model the
table doesn't know counts **tokens only**: its tokens show, and the cost says how many went unpriced.

Everywhere it shows, the figure is labelled **est.**, and says how the account pays:

- **API key**: *est., billed*. The estimate is what the provider bills, at list prices.
- **Claude subscription** (an OAuth token) or **ChatGPT sign-in** (Codex): *est., covered by plan*.
  You don't pay per token; the estimate is what the same use would cost on the API, useful for
  comparing agents and for budgets.
- **No key** (a local server): tokens only, unless you price the model.

When a provider sends rate-limit or quota headers, the account's latest windows show beside its spend:
Anthropic's `anthropic-ratelimit-*` (requests and tokens remaining, with an API key; the 5-hour and
7-day utilization on a subscription), OpenAI's `x-ratelimit-*`, and the ChatGPT backend's
`x-codex-primary-*` / `x-codex-secondary-*` (the 5-hour and weekly windows Codex shows).

**Claude Code's own cost.** Claude Code reports a cost in its result events (an API-price estimate
too, even on a subscription). rux uses the proxy's figure for every engine, so they compare, and
shows Claude Code's beside it (*engine says* in the agent panel, `engine_usd` in the API). They
usually differ a little: the proxy counts every request Claude Code makes (its small background
calls too), and the two price tables can disagree on a model.

### Prices and overrides

Override or add prices in `~/.rux/harness.json` (the authority's, the one the [model proxy](models.md)
reads), in US dollars per million tokens, keyed by model name or a prefix of it (the longest match
wins; provider prefixes such as `anthropic/` and date suffixes are ignored):

```json
{
  "prices": {
    "claude-fable": {"input": 20, "output": 100, "cache_read": 2, "cache_write": 25},
    "qwen3-coder": {"input": 0, "output": 0},
    "gpt-5.1-codex": {"input": 1.25, "output": 10, "cache_read": 0.125}
  }
}
```

A price without `cache_read` or `cache_write` charges cached tokens at the input price. Overrides apply
to requests from then on; what was recorded keeps its cost.

## Budgets

**An agent's budget** is `start_thread`'s `budget`: `{"usd": 5}`, `{"tokens": 2000000}`, or both.
Dollars are the estimate, whatever the account's plan (so a subscription's use counts by what it would
cost); set tokens to budget a subscription by its tokens instead. `minutes` and `turns` are shown,
not enforced.

**A task's limit** covers its orchestrator and all its agents together. Set it on the task (the
*set limit* control in the task's header, `rux thread budget TASK --task --usd 10`, or
`task_budget` when creating the thread with `POST /api/threads`), or give the project a default for
its tasks (project settings → spend, `rux project budget PROJECT --usd 10`, or the project's
`task_budget`). A task's own limit wins over the project's. The project's default applies to
top-level threads (not managers, the lead, or agents of a task, whose spend counts toward their task).

What happens:

- **80%**: you're told (a push notification, a line in the agent's transcript and the task's timeline),
  and the orchestrator hears of it with the agent's next news.
- **100%**: the model proxy refuses the agent's further model calls (for a task's limit, every agent's
  and the orchestrator's) with `402` and a message the engine shows, such as *budget reached: $5.02 of
  $5 for agent impl-claude; ask the user to raise it*. Its turn ends there. You're notified, and the
  orchestrator is woken to say the agent stopped.
- A request already running when the budget is reached finishes, so a budget can be overshot by one
  request.

**Raising it.** In the web app: **change budget** / **raise budget** in the agent's side panel, or
**edit** / **raise** beside the task's limit; give dollars (`5`) or tokens (`2M tok`); `0` removes it.
From a terminal: `rux thread budget THREAD --usd 10`. Over the API: `POST /api/threads/{id}/budget`
`{"usd": 10}` (`"task": true` for the task's limit). Model calls go through again at once; the
orchestrator is told the agent can carry on.

In a pack, an agent on another authority is metered and held to its own budget there; the task's limit
counts it in the task's totals, but only blocks the agents on the task's own authority.

## Where you see it

- **Web app**: each agent's card has its estimate (*est.*, or *est. · plan* when a plan covers it),
  tokens, and a budget bar (amber from 80%, red at 100%); the task header has the task's total
  against its limit, with its bar; the agent's side panel breaks it down (input, output with
  reasoning, cache read and write, requests, per model, Claude Code's own figure), with the plan,
  the budget and the account's quota. On a phone each agent's line shows its budget's share.
- **Authority TUI**: the AGENTS block has a *bud* column (the share of each agent's budget) and a
  task line (*task $2.43 est. · 1.8M tok · limit $10 ██░░░░ 24%*); an agent's bar has its budget
  meter, estimate and plan, token breakdown and quota.
- **The monitor**: *Spend by account* sums the proxy's estimates per provider and account for every
  engine (Codex and the harness included), with tokens, whether it's billed or covered by a plan,
  and the account's quota.
- **MCP tools**: `list_threads` and `read_thread` add a *spend:* line (estimate, plan, tokens by
  kind, budget); `task_results` adds each agent's estimate and tokens and the task's total against
  its limit.
- **CLI**: `rux thread usage THREAD [--json]`, `rux thread budget THREAD [--usd N] [--tokens N] [--task]`,
  `rux project budget [PROJECT] [--usd N] [--tokens N]`.
- **API**: `usage` (an `authapi.Usage`) on every `AgentSummary` and `ThreadSummary`; `spend`
  (`authapi.TaskSpend`: `usd`, `tokens`, `limit`, `limit_from`, `pct`, `blocked`, `covered`) on a
  task's roster and summary; `task_budget` on a thread; `GET /api/threads/{id}/usage`.

## How accurate it is

The token counts are the provider's own, so they match its bill and dashboards, as long as the
request went through the proxy and the provider reported usage (an OpenAI-compatible server that
doesn't send usage on streams counts nothing). The dollar figure is as good as the price table:
exact at list prices for the models it knows, without long-context surcharges, batch discounts,
regional pricing or credits; check `spend.TableVersion` and override what's out of date.
