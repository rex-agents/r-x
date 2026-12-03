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
| `rux agent THREAD/SUB` | a sub-agent of a thread (by id, id prefix or name), read-only |
| `rux agent SUB` | a sub-agent by its id alone, read-only |

An exact thread id wins over a project of the same id; then projects, then threads by prefix or title, then
sub-agent ids. A name that matches several things lists them, so you can use an id. `rux thread open REF`
opens the same conversation (see [`rux thread`](threads-cli.md)).

`rux agent` starts the local authority first if it isn't running (`RUX_AUTHORITY_URL` attaches to another). If
the lead or the manager doesn't exist yet, the conversation opens empty, with the authority's mascot, and
your first message starts it (`POST /api/lead`, `POST /api/projects/{id}/manager`). The lead starts a fresh session every local day; earlier days' sessions stay, read-only (see [the daily view](daily-view.md)).) Either way the lead and
managers start sub-agents for the work as threads of their own, in guests the authority places (see
[projects and managers](projects-and-managers.md)).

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
parent. By default an agent works in the task's own guest, in a git worktree of its own
([shared guest and worktrees](#shared-guest-and-worktrees)); with `placement: "own"` it gets a guest of its
own. The task's own agent is the **orchestrator**; it runs on the thread's default engine,
plans, starts the agents with `start_thread`, waits for them with `wait_agents`, and reads what they report
with `report_result` (see [serve](serve.md#tasks-and-the-mcp-tools)). A thread becomes a task the moment it starts its first
agent; a project's manager or the lead starting work still starts plain workers, as before.

Each agent has:

- a **name** (`impl-claude`, `critic`; lower case, unique in the task, picked for it if the orchestrator
  doesn't), and a **role** (`implementer`, `reviewer`, …), free text shown on its card;
- the **engine, model and account** it runs: the task's unless `start_thread` sets them, so one task can
  run Claude Code, Codex and the harness side by side, each on its own [account](models.md) (the
  project's account for that provider, or the default: `start_thread` can't pick another);
- a **budget** (dollars and/or tokens, enforced; minutes and turns, shown): the model proxy meters every
  agent's calls, tells you at 80% and refuses its calls at 100% until you raise it. The task can have a
  limit of its own, for all its agents together (see [spend and budgets](spend.md));
- its **result**, once it calls `report_result`: a summary, tests passed and failed, the diff stat, risks
  and the branch.

You can talk to any agent directly: in the web app pick it in the composer's **to** list or start the
message with `@name`; in the TUI type `@name …`, or open the agent and type. Your message goes to that
agent as a normal turn, and a copy lands in the orchestrator's transcript as a note (not as a turn of its
own), so it knows what you asked for the next time it wakes. The orchestrator's own `send_message` to an
agent works as before.

Where you see a task:

- **The web app** (`#/t/TASK`): the task's total spend against its limit, the roster of agent cards (name,
  role, engine · model, account, state, current step, estimated cost and tokens, budget bar, elapsed), the combined timeline of every agent's messages, with a filter
  by agent and milestones or every step, and the composer with its **to** picker and **stop all**.
  `enter` on a card, or `open NAME ›`, drills into one agent (`#/t/TASK/a/NAME`): its transcript, a side
  panel with its engine, guest, spend and result, and a composer that messages it; `[` `]` move between
  agents and `esc` goes back to the task. On a phone the roster folds into one line per agent.
- **The authority TUI**: a task is one row of the list with its agents nested under it, and its
  conversation has the AGENTS block (see [the authority TUI](authority-tui.md)).
- **The pack**: `ThreadSummary.agents` in `/api/pack`, and an `agent.status` event on the pack's stream
  whenever an agent's state changes.

The roster only changes when an agent's status does (its state, step, spend, turns or result), at most
once a second per agent; spinner frames and streamed text never redraw it.

### Shared guest and worktrees

**Placement.** `start_thread`'s `placement` is `shared` or `own`. With neither, an agent is **shared** when
the task's guest has room, and gets its own guest otherwise:

- **shared**: the agent runs in the orchestrator's guest, in a git worktree of the task's checkout,
  `<checkout>/.rux/wt/<name>` (git's `info/exclude` keeps `.rux/` out of the task's `git status`). Nothing
  new boots, so it starts in seconds.
- **own**: a guest of its own, as before, with its own clone of the project. Use it for an agent that needs
  another runtime, authority or size, or that would get in the others' way (a long build, a server on a
  fixed port).

**Size.** rux counts what the guest's agents need: **1 GiB for the orchestrator, 2 GiB per writing agent,
1 GiB per read-only one**, against the guest's memory (the project's `memory`, or 4 GiB when rux doesn't
know it). An agent that wouldn't fit isn't refused: it falls back to its own guest, and the reply to
`start_thread` (and the note in the task's transcript) says why, e.g. "your guest has 4 GiB of memory and
its agents would need 5 GiB with this one (…); give the project more memory, or ask for fewer agents at
once". It also falls back when the task has no guest yet or its guest is asleep, lost or failed; when rux
doesn't know the task's checkout or branch; when the agent asks for another authority, runtime or size;
or when its engine's CLI isn't in the guest (a Codex agent in a guest made for Claude Code). Asking for
`placement: "shared"` explicitly refuses instead of falling back, with the same reason. A project's
manager and the lead start workers, which always get their own guest.

**Access.** `access` is `write` or `read`; by default a reviewer (a role that says reviewer, critic or
judge) is read-only and everyone else writes.

- A **writing** agent works on its own branch, `task/<task-branch>/<name>`, made from the task's branch
  where the task stands when the agent starts. It commits there; `report_result`'s `branch` is it (a report
  naming another branch is refused). A writing agent with a **guest of its own** gets a branch too:
  rux names it `rux/<task-id>/<name>`, its runner checks it out after cloning, and the agent pushes it.
  That's the branch a pick's PR comes from.
- A **read-only** agent gets a detached worktree at the task's commit, so it can read and run the code
  and see its colleagues' branches (`git diff task/…/impl-a`), and nothing it does lands on a branch. rux
  takes write permission off the worktree's files and folders, refuses its pushes with a pre-push hook,
  and drops Claude Code's editing tools (Edit, Write, MultiEdit, NotebookEdit). That's a guard, not a
  sandbox: the agent runs as the guest's user, so a shell command could chmod files back or write
  elsewhere in the guest, and Codex and the harness only get the file permissions and the push hook.
  Give an agent that must not touch anything its own guest.

**What's shared.** Agents in one guest share its **CPU, memory and disk** (rox sizes a guest once; rux
only counts), its home folder (`~/.cache`, package-manager and build caches, `~/.claude`, `~/.codex`), its
network and ports, and the task's git objects. Each has its own worktree, branch, transcript, engine,
model, account and budget. The roster's summary and each agent's side panel show the shared guest and
what its agents reserve ("shared guest · 3 agents · 6 of 8 GiB"); the monitor lists the guest once,
"shared by N agents".

**Sleep.** A shared agent sleeps and wakes with the task's guest: the guest doesn't go to sleep while any
of its agents works, and a message to a sleeping shared agent wakes the guest.

**Cleanup.** When a shared agent is removed, rux commits a writer's uncommitted work to its branch
("rux: NAME's uncommitted work when it was removed"), removes its worktree and keeps the branch. When the
task is archived or its guest removed, its shared agents end too and their worktrees go with the guest:
push or pick what you want to keep first.

**Picking a shared agent** builds the task's own branch, **`rux/task-<task-id>`**, from the base the
task pinned when it started plus the agent's commit (a fast-forward when it can, a merge commit
otherwise), in a worktree of its own (`<checkout>/.rux/pick`, made fresh and removed after). The task's
checkout, its branch and the agents' branches aren't touched. rux pushes that branch alone and opens the
PR from it ([picks and refs](#picks-and-refs)). A **conflict stops the pick**: rux aborts the merge,
checks the abort left nothing behind (and says so if it didn't), and tells you which files conflict;
nothing is pushed, and the task stays **needs your pick**. Auto-pick never picks through a conflict.
Uncommitted changes in the agent's worktree stop it too: ask the agent to commit them, then pick again.
The compare view's **diff** for a shared agent is in the app (its branch against the task's base, plus
its uncommitted files), since its branch may not be on GitHub yet.

### Results, compare and pick

When two or more agents have reported a result, the task's page shows the **compare view**
(`#/t/TASK/results`; the **timeline | results** switch flips between it and the timeline at any time):

- the **reviewer's verdict** on top: an agent whose role says it reviews (reviewer, critic, judge) or whose
  `report_result` has a `review` (which agent it recommends and whether it's clearly better, a 0–10 score
  and risks per agent, and what to take from the others), with a score bar per agent;
- **one column per agent**: its status; its tests (passed of total, with the failing tests' names); its
  diff (lines added and deleted, files, and the files themselves) with a link to its branch's diff on
  GitHub; the reviewer's score and risks for it, and its own; time, cost and tokens; its summary; and
  **Pick & open PR** (just **Pick** when the project isn't on GitHub or the agent has no branch), its
  transcript and its diff. The best tests, smallest diff and top score are marked;
- a **Combine** column when a reviewer listed what to take from the others: one button asks the picked
  (or recommended) agent to fold it in;
- where the pick stands: **needs your pick** (and why auto-pick didn't), or what was picked, its PR, and
  which agents it stopped.

On a phone the columns stack as cards. In the TUI, `r` on the task's AGENTS block shows the same as a
compact table (tests, diff, the reviewer's score and ⚠ risks, cost, time; ★ recommended, ◆ picked), with
the reviewer's verdict and the pick under it; `↑↓` choose an agent, `p` picks it, `enter` opens it, and `r`
or `esc` go back to the agents.

**Picking** keeps one agent's work. rux opens a PR into the base the task pinned (the project's
branch, or the repo's default when none is set; an open PR there already is reused), interrupts the
other agents' turns, and records the pick on the task, with the commit it picked. It **never merges a
PR or deletes a branch**: the other agents' branches and guests stay, and merging the PR is yours.

#### Who can pick

Only you pick. A pick needs one of two things, each through the app's authenticated API on the
authority's own listener (`POST /api/threads/{id}/pick`, which friends a thread is shared with and the
guests can't reach):

- **your own pick**: **Pick & open PR** in the compare view, `p` in the TUI's compare table, or the API
  with `{"agent": NAME}`. The app sends the commit it showed you, and the pick is refused if the agent's
  work changed since;
- **your confirmation of a pick the orchestrator asked for**: the orchestrator's `pick_result` doesn't
  pick. It puts a **confirm card** in the compare view ("pick impl-claude? commit abc1234 · opens a PR into
  main from rux/T/impl-claude"), sends you a notification, and returns. Tapping **Confirm pick** makes the
  pick, as you (`by: user`, `asked: orchestrator`); **Decline** drops it. Either way the orchestrator is
  told.

A confirm card is **bound** to the agent, its commit, the PR's head and base and whether it opens a PR,
and it's **used once**: confirming, declining or a refused confirmation uses it up, a new ask replaces
it, and it expires after a day. If the agent's commit (or where the PR would go) changed between the ask
and your tap, the pick is refused and nothing happens: look again and pick. Nothing written in the
thread counts as consent: not a message that names an agent ("don't pick impl-codex" included), not
the orchestrator's word, and not events a runner sends, whatever they look like.

#### Picks and refs

- **Pinned at the start.** When a task starts its first agent, rux pins the GitHub repo, the base branch
  and the base's commit (read in the task's checkout). Every pick of the task goes to that repo and
  base, even if the project's settings change later.
- **The agent's branch is rux's.** A pick's PR comes from the branch rux made for the agent
  (`task/<task-branch>/<name>` for a shared agent, `rux/<task-id>/<name>` for one with its own guest).
  The `branch` in its report is display only, and must be that branch.
- **One branch pushed, to one place.** For a shared agent, rux pushes only `rux/task-<task-id>`, to
  `https://github.com/<owner>/<name>.git` of the pinned repo (never the checkout's remote), with an
  explicit refspec (`<commit>:refs/heads/rux/task-<task-id>`) and a lease on the commit it pushed before,
  so a branch someone else moved is left alone. It refuses in code to push anything else, and refuses
  the base, `main`, `master`, the repo's default branch, the task's own branch and any agent's branch as
  a push or as a PR's head.
- **One pick at a time.** A task's picks are serialized (and a pick under way is saved with the task,
  so one cut short shows and the next starts over from the base). The same commit picked twice is the
  same pick.
- **Picking again** builds `rux/task-<task-id>` afresh from the pinned base plus the new agent's commit
  (the earlier pick's work isn't on it any more). The PR from it is updated, with a note. When the head
  changes (an agent with its own guest), rux opens the new PR and closes the earlier one with a note.
  Neither is ever merged.

#### Auto-pick

**Auto-pick** is a per-project setting, **off by default** (project settings → results,
`rux project autopick on|off [--max-lines N]`, or `auto_pick` / `auto_pick_max_lines` /
`auto_pick_reviewer` on `PATCH /api/projects/{id}`). It picks only on **evidence rux works out
itself**. What the agents report about themselves is advisory:

- **the diff's size** comes from git: the agent's commit against the pinned base (`git diff --shortstat`
  in the task's checkout for a shared agent, GitHub's compare for one with its own guest), never the
  report's `diff_stat`;
- **the tests** count only when rux runs them: every candidate is in the task's guest and reported the
  same plain test command (`report_result`'s `tests.cmd`: words only, no shell syntax), and rux runs it
  in a fresh worktree of each agent's commit (`<checkout>/.rux/verify/<name>`, removed after), with a
  10-minute timeout. The exit status is the result;
- **a reviewer's verdict** is advisory unless you let it decide (**let a reviewer's "clearly better"
  decide**, `auto_pick_reviewer`).

When the orchestrator's `wait_agents` sees the fan-out finish (two or more results, nobody still
working, nothing picked), rux works that out and looks at the results once:

- auto-pick on and a **clear winner on that evidence**: rux picks it (`by: auto`). A winner is clear when
  rux's test run passes for exactly that agent and fails for every other (or, if you allowed it, a
  reviewer rates it clearly better), no reviewer recommends another or flagged a risk for it, its diff
  from git is at most the limit (400 lines added + deleted by default), and it didn't report a failure;
- auto-pick on, and the agents' own reports make a winner (their tests, or the reviewer) while rux's
  evidence doesn't: rux asks you to **confirm** that pick (a confirm card, `asked: auto`);
- otherwise rux asks you: the task shows **needs your pick**, with the winner the reports suggest, if any.

Either way you get a notification that opens the compare view ("auto-picked impl-claude: rux's test run
passes; impl-codex's fail · PR 12", "confirm the pick: …" or "needs your pick: …"), and the orchestrator's
`wait_agents` reply says what happened. The orchestrator's `pick_result` with `auto: true` picks only by
the same rules (refused when the setting is off; a confirm card when rux's evidence makes no clear
winner). Without `auto` it always asks you with a confirm card.

The compare view marks what's whose: the diff is rux's (from git) once it's worked out, the reported one
until then (marked "reported"); the tests are the agent's report, marked "reported", plus "rux ran them:
pass/fail" when rux did.

### /bake-off

rux ships a **`/bake-off`** skill: start a task with `/bake-off <the change>` and its orchestrator plans,
starts `impl-claude` (Claude Code) and `impl-codex` (Codex) on the same prompt, waits for both, starts a
`critic` on a third model to compare them, waits again, sums up the comparison with a link to the compare
view, and picks only as above. Until per-project skills sync built-in skills into guests, rux expands
`/bake-off` itself in the first message of a task (or a later message to it), whatever its engine;
`rux skill show bake-off` prints it and `rux skill install` installs it next to the rux skill for local
Claude Code and Codex sessions.

## What happened to the in-process harness

`rux agent` used to run its own lead and sub-agents in this terminal, with model loops on this machine, a
model picker (`ctrl+l`), `rux view` and a control socket. That harness is gone: the authority's lead and
managers do its job, and their workers are ordinary threads you can see from anywhere. `rux PROMPT` and
`rux --model ...` are unknown commands now, `rux agent` refuses its old flags and prompt words, and `rux view` is a deprecated alias of
`rux agent`. `rux headless`, the harness's agent loop run inside a thread's guest (the `harness` engine, see
[serve](serve.md)), stays.
