---
sidebar:
  order: 1
---

# Lead and sub-agents

`rux agent` is a conversation, in your terminal, with one of your [authority](authority.md)'s agents: its
**lead**, a project's **manager**, a thread, or a thread's sub-agent. The agents themselves run on the
authority, as threads; `rux agent` is a client of the authority's API, like the [authority TUI](authority-tui.md)
and the web app, and draws the conversation the way the authority TUI does.

## Who you talk to

| Command | Talks to |
| --- | --- |
| `rux agent` outside a project's checkout | the authority's lead: the agent above every project, which talks to their managers and starts work where it's needed |
| `rux agent` in a project's checkout | that project's manager (the checkout is the project's local directory, or its `origin` is the project's repo) |
| `rux agent lead` | the lead, from anywhere |
| `rux agent PROJECT` | the project's manager: a project id, name, repo or unique id prefix |
| `rux agent THREAD` | a thread: its id, a unique id prefix, or its title |
| `rux agent TASK/NAME` | one of a [task](#tasks-and-their-agents)'s agents, by name (it's a thread of its own, so you can talk to it) |
| `rux agent THREAD/SUB` | a sub-agent of a thread (by id, id prefix or name), read-only. For a manager or the lead, `MANAGER/NAME` (an older link) opens that thread itself |
| `rux agent SUB` | a sub-agent by its id alone, read-only |

An exact thread id wins over a project of the same id; then projects, then threads by prefix or title, then
sub-agent ids. A name that matches several things lists them, so you can use an id. `rux thread open REF`
opens the same conversation (see [`rux thread`](threads-cli.md)).

`rux agent` starts the local authority first if it isn't running (`RUX_AUTHORITY_URL` attaches to another). If
the lead or the manager doesn't exist yet, the conversation opens empty, with the authority's mascot, and
your first message starts it (`POST /api/lead`, `POST /api/projects/{id}/manager`). The lead starts a fresh session every local day; earlier days' sessions stay, read-only (see [the daily view](daily-view.md)).) Either way the lead and
managers start workers for the work: threads of their own in the project, in guests the authority places,
never their sub-agents (see [projects and managers](projects-and-managers.md)).

## The window

```
 ● mac · running · 3 turns · 41s

  ❯ fix the flaky auth tests and update the docs

  I'll split this between two workers.

  ● start_thread fix-auth-tests
    └ started t-8f2c1a on mac

  ◂ docs  Updated docs/auth.md; pushed rux/docs.

  ⠙ Bash go test ./...  esc to interrupt

╭─ api manager ─────────────────────────────────────────────────── mac · g-api ─╮
│ Tell the manager what to do                                                   │
╰─────────────────────────────── claude code · opus · effort high · enter send ↑ ─╯
```

- **The header line** is the thread's status, the authority it runs on, and its turns and time.
- **The transcript**: markdown text, tool calls with their results under `└` (click one, or `ctrl+e` for all),
  messages from other agents as `◂ name`, rux ui cards (answered in the web app, or by replying), notes and
  errors, and a spinner while it works.
- **Sub-agents** an engine starts inside its own turn (Claude Code's Task tool, say) show in the transcript,
  folded under the step that started them; `rux agent THREAD/SUB` opens one, read-only.
- **The prompt**, in the composer every chat in rux uses (the web app's composer card, in text): who it's for and where the agent runs on the top border, and on the bottom one its harness · model · effort and the send key. A read-only conversation (a sub-agent, an earlier day's lead) keeps the box, locked, saying why.
- An empty lead or manager shows the welcome: the authority's mascot, its name and what talking here does.

### Keys

| Key | Does |
| --- | --- |
| `enter` | send (`shift+enter` for a new line in terminals that report it, such as kitty, Ghostty, WezTerm, foot and iTerm2; `alt+enter` or `ctrl+j` everywhere) |
| `esc` | interrupt the working agent (`POST /api/threads/{id}/interrupt`) |
| `ctrl+o` (or `ctrl+k`) | commands: go to an agent, interrupt, open every tool call, shortcuts, quit; type to search |
| `?` | shortcuts (on an empty prompt) |
| `ctrl+e` | open every tool call |
| `↑` `↓` (on a one-line prompt), `pgup` / `pgdn` (or `ctrl+u` / `ctrl+f`), `home` / `end`, mouse wheel | scroll |
| `ctrl+c` | clear the prompt; on an empty prompt, take off the attached files, then quit |
| `ctrl+d` | quit |

Commands typed in the prompt: `/quit` (`/exit`, `/q`), `/interrupt` (`/stop`), `/expand`, `/help`, and `/attach PATH…` and `/detach [N]` for [files to go with the message](screenshots-and-files.md#attaching-files-to-a-message). Pasting or dropping a file's path attaches it too.

Quitting leaves everything running: the threads are the authority's, and `rux agent` (or the authority TUI,
or the web app) picks them up again.

## The same view in the authority TUI

The authority TUI's conversation (bare `rux`: `enter` on a thread, a manager or the lead, docked beside the
list on a wide terminal or full screen) is the same view, from the same package (`internal/rux/chatview`),
fed by the same events. There, `tab` goes back to the nav view. A task's conversation adds the AGENTS block
above the transcript (see [the authority TUI](authority-tui.md)); `rux agent` on a task shows the orchestrator's
conversation without it.
`rux --simple` is the authority TUI without any conversation: `enter` opens the agent with `rux agent` in a Rex pane or a new terminal window ([rux --simple](authority-tui.md#rux---simple)). `rux agent REF --native` opens the agent in its own harness, and `--pane` in a Rex pane ([rux in Rex](rex.md)).

## Tasks and their agents

A **task** is a thread that runs other agents: each **agent** is a thread of its own, with the task as its
parent. The task's own agent is the **orchestrator**; it runs on the thread's default engine, starts agents
with `start_thread`, waits for them with `wait_agents`, reads what they report with `report_result` and
`task_results`, and asks you with `request_decision` (see [serve](serve.md#tasks-and-the-mcp-tools)). A
thread becomes a task the moment it starts its first agent. A project's manager or the lead never has
agents: what it starts are threads of their own in the project (workers), linked as `rux:thread/ID`, which
it waits for, reads and messages by thread id; they aren't in a roster, a round or results.

**What "agent" means.** An agent is something that runs inside a thread's own work: a sub-agent the
engine spawns in its own process (Claude Code's Task tool, folded under the step that started it), or a
task's agent, which runs in the task's guest (a worktree, its checkout, an empty folder) or a guest the
task started for it, and reports into the task's results. A thread a manager or the lead starts is not
an agent of anyone: it's a thread.

rux doesn't decide what the agents are for. Implementers and a reviewer, a research fan-out, parallel
parts of one change, a review loop: the orchestrator sets that up from the prompt, often by following a
[built-in skill](#built-in-skills). rux supplies the mechanics: where each agent works, what it may
change, what it costs, what it reported, and a safe way to ask you and act on the answer.

Each agent has:

- a **name** (`impl-claude`, `scout-pg`; lower case, unique in the task, picked for it if the
  orchestrator doesn't) and a **role**: free text shown on its card. The role is a label only; nothing in
  rux behaves differently for "reviewer" or any other role;
- the **engine, model and account** it runs: the task's unless `start_thread` sets them, so one task can
  run Claude Code, Codex and the harness side by side, each on its own [account](models.md) (the
  project's account for that provider, or the default: `start_thread` can't pick another);
- a **workspace** and **access** ([below](#workspaces-and-access));
- a **budget** (dollars and/or tokens, enforced; minutes and turns, shown): the model proxy meters every
  agent's calls, tells you at 80% and refuses its calls at 100% until you raise it. The task can have a
  limit of its own, for all its agents together (see [spend and budgets](spend.md));
- its **result**, once it calls `report_result` ([results](#results)).

You can talk to any agent directly: in the web app pick it in the composer's **to** list or start the
message with `@name`; in the TUI type `@name …`, or open the agent and type. Your message goes to that
agent as a normal turn, and a copy lands in the orchestrator's transcript as a note (not as a turn of its
own), so it knows what you asked for the next time it wakes. The orchestrator's own `send_message` to an
agent works as before.

Where you see a task:

- **The web app** (`#/t/TASK`): the task's total spend against its limit, the roster of agent cards (name,
  role, engine · model, account, workspace, state or summary, the first few fields it reported, estimated
  cost and tokens, budget bar, elapsed), the conversation with each [round](#rounds) of agents inline
  where it started, and a composer that replies to the parent thread. Use `@name` for a direct message or open the agent chat. **Stop all** is in the Agents section of thread details. `enter` on
  a card, or `open NAME ›`, drills into one agent (`#/t/TASK/a/NAME`): its transcript, a side panel with its
  engine, workspace, spend and result, and a composer that messages it; `[` `]` move between agents and
  `esc` goes back to the task. On a phone the roster folds into one line per agent.
- **The authority TUI**: a task is one row of the list with its agents nested under it, and its
  conversation has the AGENTS block, with a `ROUND n` line over each round's agents (how many work or
  reported, and its cost) and each agent's result after its name (see [the authority TUI](authority-tui.md)).
- **The pack**: `ThreadSummary.agents` in `/api/pack` (each with its `round`), and an `agent.status` event
  on the pack's stream whenever an agent's state changes.

The roster only changes when an agent's status does (its state, step, spend, turns or result), at most
once a second per agent; spinner frames and streamed text never redraw it.

### Rounds

A **round** is the agents the orchestrator started together. When it starts agents again later (after
more conversation), that's the next round. The rule is deterministic and uses only the task's own log:

1. Each agent starts where the task's log has its spawn (the `rux_agent` spawn event `start_thread`
   writes). An agent with no spawn in the log starts at its creation time.
2. Starts are taken in order of time, then of event.
3. A start joins the round of the start before it when, between the two, there's no user message and
   no end of the orchestrator's turn (**one lead turn**), or when they're at most **2 minutes** apart
   with no user message and no orchestrator text between them (**a short window with no lead message**).
   Rux's wakes aren't user messages. Otherwise it opens the next round.
4. Rounds are numbered from 1.

In the web app each round is a block in the conversation at the point where its first agent started:

- a header: `Round n · started N agents · time`, with live status (who's working, who reported, who
  failed), its cost and how long it took;
- its **filter**: All, or one agent, which narrows that round's timeline (progress, messages, tool
  steps, results) and its result cards, and leaves every other round alone; and milestones or every step,
  for that round;
- its timeline;
- its **results** after the timeline: a card per agent that reported, **Compare fields** for the table on
  a wide screen, Details in a dialog, and the question asked since the round started (until the next
  one), with its answer and the task's PR from one of its agents.

A finished round that isn't the latest folds to a summary line (its agents, outcome, cost and time); tap it
to open it again, which the app remembers. A round with a question waiting stays open. `open NAME ›`
in a round still opens that agent's own chat.

The API has the same: `GET /api/threads/{id}/agents` (and the task stream's `roster`) gives `rounds`
(`n`, `start_ts`, `start_ev`, `agents`) and each agent's `round`; `GET /api/threads/{id}/timeline` gives
`rounds` and each item's `round` (0 for the orchestrator's own conversation), and `?round=N` keeps one
round's items.

### Workspaces and access

By default a task's agents **share the task's guest**: nothing new boots, so an agent starts in seconds.
`start_thread`'s `workspace` says where in it the agent works:

| workspace | where | branch |
|---|---|---|
| `worktree` (the default) | its own git worktree of the task's checkout, `<checkout>/.rux/wt/<name>` (git's `info/exclude` keeps `.rux/` out of the task's `git status`) | its own, `task/<task-branch>/<name>`, made from where the task's branch stands when it starts |
| `shared` | the task's checkout itself, as the orchestrator sees it; rux doesn't lock or re-branch it | the task's |
| `none` | an empty folder beside the checkout, `<parent>/rux-<task-id>-<name>`, for work that needs no code (research, writing) | none |
| `own-guest` | a guest of its own with its own clone, as before; for another runtime, authority or size, or work that would get in the others' way (a long build, a server on a fixed port) | its own, `rux/<task-id>/<name>`, checked out after cloning; the agent pushes it |

A project's **`agent_workspace_default`** (project settings → agents, `rux project workspace`, or
`PATCH /api/projects/{id}`) sets the mode when the orchestrator gives none: `auto` (the default: a
worktree when it can, its own guest when it can't, saying why), `worktree`, `shared` or `own-guest`. The
`placement` of earlier builds still works (`shared` is `worktree`, `own` is `own-guest`).

An agent can't share the task's guest when the task has no guest yet or it's asleep, lost or failed; when
rux doesn't know the task's checkout or branch (except for `none`); or when the agent asks for another
authority, runtime or size. With the default it then gets its own guest, and `start_thread`'s reply says
why; asking for a shared mode explicitly refuses, with the reason. A project's manager and the lead start
workers, which always get their own guest.

**Memory is advisory.** rux estimates what the guest's agents need, roughly **0.5 GiB for the
orchestrator, 1 GiB per agent writing a checkout, 0.5 GiB per agent with read access or no checkout**,
against the guest's memory (the project's `memory`, or 4 GiB when rux doesn't know it). Past it, the agent
still starts; `start_thread`'s reply, the roster's guest chip and each agent's side panel warn ("⚠ the
task's guest has 4 GiB of memory and its agents may need about 4.5 GiB…"). Give the project more memory, or
start heavy agents with `own-guest`.

**A missing agent CLI is installed.** An agent whose engine the task's guest lacks (a Codex agent in a
guest made for Claude Code) still shares it: rux installs the CLI there first, the way rox installs a
guest's agents (rox's bootstrap, `agents codex=latest`, over `rox exec`), and the reply says so. If the
install fails the agent fails with the reason; start it with `own-guest` instead.

**Access** is `write` (the default) or `read`. It's never inferred from the role. An agent with read
access gets no editing tools (Claude Code's Edit, Write, MultiEdit, NotebookEdit are dropped) and its
pushes are refused by a pre-push hook; in a `worktree` it gets a detached worktree at the task's commit
(so it can read and run the code and see its colleagues' branches, `git diff task/…/impl-a`) whose files
rux write-protects. That's a guard, not a sandbox: the agent runs as the guest's user, so a shell command
could chmod files back or write elsewhere in the guest. Give an agent that must not touch anything its own
guest.

**What's shared.** Agents in one guest share its **CPU, memory and disk** (rox sizes a guest once), its
home folder (`~/.cache`, package-manager and build caches, `~/.claude`, `~/.codex`), its network and
ports, and the task's git objects. Each has its own workspace, transcript, engine, model, account and
budget. The monitor lists the guest once, "shared by N agents".

**Sleep.** An agent in the task's guest sleeps and wakes with it: the guest doesn't go to sleep while any
of its agents works, and a message to a sleeping agent wakes the guest.

**Cleanup.** When a `worktree` agent is removed, rux commits a writer's uncommitted work to its branch
("rux: NAME's uncommitted work when it was removed"), removes its worktree and keeps the branch. `shared`
and `none` agents leave their folders alone (the checkout is the task's). When the task is archived or its
guest removed, its agents end too and their worktrees go with the guest: open a PR for what you want to
keep first.

### Results

An agent ends with **`report_result`**: a `summary` (required), and whatever else the orchestrator asked
it for:

- `fields`: name → value (text, a number or yes/no; a list of them is joined), in the order given; up to
  40, names up to 64 characters;
- `links`: `{title, url}` (http(s) or `rux:thread/…`);
- `files`: paths to regular files in its workspace, which rux shares from its guest as `rux share` would
  (a symlink is followed only while it stays inside the workspace; one outside the
  workspace, or missing, is listed with why it wasn't shared);
- `status`: free text ("done", "blocked", …);
- `branch`: display only. A PR only ever comes from the branch rux made for the agent.

Nothing in rux interprets the fields: a skill or the orchestrator's prompt says which to report (the
[built-in skills](#built-in-skills) each list theirs). Calling it again replaces the result.

Agent results appear in the parent thread as cards, after their [round](#rounds)'s timeline, with the
comparison when more than one of its agents reported. `task_results` gives the orchestrator the same data as text.

### Decisions

The orchestrator asks you with **`request_decision`**: a question and up to 8 options, each with an id, a
label, an optional detail and an optional **action**, and optionally the option it suggests. rux shows it as
a **decision card** above the results (with a **needs your answer** pill in the header, a notification, and
`1`–`8` / `x` in the TUI's results table), and returns at once; nothing happens until you answer. Actions:

- **`open_pr {agent}`**: open (or update) the task's PR with that agent's work, as below;
- **`stop_agents {names}`**: interrupt those agents' turns (their work stays);
- **`none`** (or no action): only tell the orchestrator.

You answer by tapping an option, or decline. rux runs the option's action once and tells the orchestrator
what you chose and what happened. A new question replaces one waiting.

#### Who can answer

Only you, through the app's authenticated API on the authority's own listener (`POST
/api/threads/{id}/decision` with `{id, option}` or `{id, decline: true}`), which friends a thread is shared
with and the guests can't reach. A decision is:

- **owner-only and single-use**: answering, declining or a refused action uses it up; a wrong id or an
  option it doesn't have is refused without using it; it expires after a day;
- **bound to what the card shows**: an `open_pr` option is bound to the agent, its commit, the PR's head
  and base and the repo, worked out when it's asked and shown on the card ("opens a PR into main from
  rux/T/impl-claude (impl-claude's commit abc1234); never merged"). If any of them changed by your tap,
  the action is refused, nothing is pushed, and the orchestrator is told: ask again;
- **not forgeable from the thread**: nothing written in the thread counts as an answer, not a message
  that names an option, not the orchestrator's word, and not events a runner sends, whatever they look like
  (rux only honours decision, answer and PR events it wrote itself).

#### The task's PR

- **Pinned at the start.** When a task starts its first agent, rux pins the GitHub repo, the base branch
  and the base's commit (read in the task's checkout). Every PR of the task goes to that repo and base,
  even if the project's settings change later.
- **The agent's branch is rux's.** `open_pr` uses the branch rux made for the agent (`task/<task-branch>/<name>`
  in a worktree, `rux/<task-id>/<name>` in its own guest). An agent with none (`shared`, `none`, or read
  access) can't be an `open_pr` option. The `branch` in its report is display only.
- **A worktree agent's work goes through the task's own branch**, **`rux/task-<task-id>`**: rux builds it
  from the pinned base plus the agent's commit (a fast-forward when it can, a merge commit otherwise) in a
  worktree of its own (`<checkout>/.rux/pick`, made fresh and removed after); the task's checkout and the
  agents' branches aren't touched. A **conflict stops it**: rux aborts the merge, checks nothing was left
  behind, and reports the conflicting files; nothing is pushed. Uncommitted changes in the agent's worktree
  stop it too.
- **One branch pushed, to one place.** rux pushes only `rux/task-<task-id>`, to
  `https://github.com/<owner>/<name>.git` of the pinned repo (never the checkout's remote), with an explicit
  refspec (`<commit>:refs/heads/rux/task-<task-id>`) and a lease on the commit it pushed before, so a
  branch someone else moved is left alone. It refuses the base, `main`, `master`, the repo's default
  branch, the task's own branch and any agent's branch as a push or as a PR's head.
- **One at a time.** A task's actions are serialized (and one under way is saved with the task, so one cut
  short shows and the next starts over from the base). The same commit twice is one PR.
- **Again with another agent** rebuilds `rux/task-<task-id>` from the base plus that agent's commit and
  updates the PR, with a note; when the head changes (an agent with its own guest), rux opens the new PR
  and closes the earlier one with a note. Nothing is ever merged or deleted: merging is yours.

### Built-in skills

rux ships four workflows as skills, listed **from rux** in the skills settings and by `rux skill list`.
Type `/NAME …` as a task's first message (or a later one) and rux expands the skill into it, whatever the
engine; `rux skill show NAME` prints it, and `rux skill install` installs them next to the rux skill for
local Claude Code and Codex sessions. Each says which fields its agents report:

- **`/bake-off <change>`**: two or more implementers try the same change in their own worktrees (report
  `tests`, `acceptance`, `risks`); a judge with read access compares them (`recommend`, `margin`, `why`,
  `take`); the orchestrator asks you with `open_pr` options for each implementer.
- **`/split <change>`**: the change in independent parts, one agent each (`part`, `tests`, `files`,
  `conflicts`); a merger agent combines their branches (`merged`, `tests`, `conflicts`); `open_pr` for the
  merger.
- **`/research <question>`**: scouts with workspace `none`, one per angle or candidate (`answer`,
  `confidence`, `sources`, `open questions`, plus links and files); the orchestrator sums up and asks you
  which way to go.
- **`/review-loop <change>`**: an implementer and a reviewer with read access take turns, up to 3 rounds
  (implementer: `round`, `tests`, `addressed`; reviewer: `round`, `verdict`, `must fix`, `nice to have`);
  `open_pr` for the implementer when the reviewer approves, or a question when the rounds run out.

They're starting points: the orchestrator can mix workspaces, engines and fields as the task needs.

## What happened to the in-process harness

`rux agent` used to run its own lead and sub-agents in this terminal, with model loops on this machine, a
model picker (`ctrl+l`), `rux view` and a control socket. That harness is gone: the authority's lead and
managers do its job, and their workers are ordinary threads you can see from anywhere. `rux PROMPT` and
`rux --model ...` are unknown commands now, `rux agent` refuses its old flags and prompt words, and `rux view` is a deprecated alias of
`rux agent`. `rux headless`, the harness's agent loop run inside a thread's guest (the `harness` engine, see
[serve](serve.md)), stays.


In the web composer, type `/` at the start of a message for available skills and workflows. In a task, type `@` at the start to choose an agent from its roster. Use Up and Down to move through the menu, Tab or Enter to insert a suggestion, and Escape to dismiss the menu.
