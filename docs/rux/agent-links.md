---
sidebar:
  order: 9
---

# Agent links

A parent agent can point you down to a child's conversation from within chat: the lead to a project's manager ("here's what the project agent said, take a look"), a manager to one of its threads (a worker: a thread of its own, never the manager's sub-agent), a task to one of its agents. The web app and the TUI draw each link as a card:

- the agent's kind (lead, manager, thread, sub-agent) with its icon; a thread a manager or the lead started is a thread (`kind: "worker"` in the API);
- the title and project;
- a live status pill (running, idle, asleep, failed…);
- the quote the parent points at, when there is one;
- the last activity, and "open ›".

Opening a card shows that agent's conversation, marks the quoted message and scrolls to it. Back (the header's `‹`, the "back to …" button, or `esc`) returns to the conversation the link was in, with that card focused. An archived target shows a muted "archived" card and a missing one "not found"; neither opens.

## Writing one

An agent writes a markdown link whose target is `rux:REF`, with the quote as the link's optional title:

```markdown
Here's what we did: [fix the login bug](rux:thread/k3f9a2 "pushed fix/login; tests pass").
```

| REF | Points at |
| --- | --- |
| `lead` | today's lead |
| `project/NAME` | a project's manager (by id, name or repo) |
| `thread/ID` | a thread (by id, id prefix or title) |
| `thread/ID/SUB` | a task's agent or a thread's sub-agent (by id, id prefix or name). Under a manager or the lead it opens the thread itself: their threads are threads |
| anything else | what [`rux agent REF`](rux-agent.md) would open |

The link reads as its text, and the cards follow the paragraph. GitHub pull request links get cards of their own: see [pull request cards](pull-requests.md). In a [rux ui](rich-ui.md) spec the same card is the `AgentLink` component: `{"type": "AgentLink", "props": {"ref": "thread/k3f9a2", "title": "…", "summary": "…"}}`.

The lead's, the managers' and the workers' system prompts tell them to link the conversations they report on. Some links come for free: a worker's "finished a turn" row in its manager's chat carries the worker's card, quoting what it said last, and so do `start_thread` and `read_thread` results, whose text also hands the agent the link to use.

## In the lead chat

In the lead's chat (the web app's lead bubble and its full screen, and `rux tui-next`'s lead
chat) a card doesn't leave the chat: pressing it drills into that agent's conversation there, on a
stack with a back control and a breadcrumb (`Your agent › tui-next › impl-claude`), live, with a
composer of its own. Its own cards and [Agents rosters](rich-ui.md) drill further; back (`esc`,
`‹` or a crumb) returns. A link to a sub-agent opens the sub-agent itself. Elsewhere (a
workspace's conversation) pressing a card selects that thread, and the workspace follows it.

## In `rux agent`

Cards are bordered blocks in the conversation. `ctrl+g` focuses the newest card and walks back through older ones, `enter` opens the focused card, and `esc` lets go of it. A click opens a card too, and `ctrl+o` lists them. In a conversation opened from a link, `esc` goes back (even while the agent works; `/stop` still interrupts).

## API

`GET /api/links?ref=REF[&ref=…]` resolves refs, in order, to `AgentLink`s (`internal/rux/authapi/links.go`): `{ref, state, kind, thread, sub, title, project, project_name, status, updated, error}`, where `state` is `ok`, `archived` or `missing`. A manager that hasn't started has no `thread`.
