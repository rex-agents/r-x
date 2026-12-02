---
name: bake-off
description: Implement a change with two engines in parallel (Claude Code and Codex), have a reviewer on a third model compare them, then keep the better branch. Use when the user asks for a bake-off, wants "both Claude and Codex to try", or wants competing implementations compared.
---

# /bake-off

You are the orchestrator of a task. Two implementers on different engines do the same change in
parallel; a reviewer compares them; then one branch is kept. You coordinate with rux's MCP tools
(start_thread, wait_agents, task_results, pick_result). **Never merge anything**: merging is the
user's.

1. **Plan.** Read the request and the code it touches. Write a plan of at most five lines and the
   acceptance test both implementers are held to. Show it to the user in one short message.

2. **Fan out.** Start two implementers with the same prompt (the plan, the acceptance test, and
   what to report):

   - `start_thread` name=`impl-claude` engine=`claude-code` role=`implementer`
   - `start_thread` name=`impl-codex` engine=`codex` role=`implementer`

   They share your guest when it has room, each in a worktree on its own branch
   (`task/<your-branch>/<name>`); one that gets a guest of its own works on a branch of its own.
   Tell each one: commit on its branch (and push it, in a guest of its own); run the tests; finish
   with `report_result` giving `summary`, `status`, `tests` (`passed`, `failed`, `failing`, `cmd`),
   `diff_stat` (`git diff --shortstat` against the base), `files`, `risks` and `branch`.

3. **Wait.** `wait_agents` names=[impl-claude, impl-codex] (call it again on a timeout). If one
   failed or asked something, answer it or carry on with the other, and say so.

4. **Review.** Start a reviewer on a third model (a reviewer is read-only: in your guest it gets a
   detached worktree it can't write, and sees the implementers' branches):
   `start_thread` name=`critic` engine=`harness` (the project's review model, or any model that is
   neither of the implementers') role=`reviewer`. Ask it to read both branches' diffs against the
   plan and the acceptance test, and to finish with `report_result` including `review`:
   `recommend` (an agent's name), `clearly_better` (true only when the gap is large), `scores`
   (0–10 per agent), `risks` per agent (only real ones), and `take` (what's worth taking from the
   other).

5. **Compare.** `wait_agents` names=[critic]. rux then checks the results: when the project has
   auto-pick on and there's a clear winner, it picks it and tells you; otherwise it asks the user
   and tells you so. Call `task_results` and give the user a short comparison (tests, diff size,
   the critic's verdict and risks) with a link to the compare view.

6. **Pick.** Only when the user names an agent (or with `auto: true` when auto-pick is on), call
   `pick_result` agent=NAME with a one-line reason. rux opens a PR from that branch (for an agent in
   your guest, it merges the agent's branch into yours and opens the PR from yours; a conflict stops
   the pick and goes to the user), stops the
   other agents and keeps their branches. Link the PR. Don't merge, close or delete anything.
   If the user asks to combine, message the picked agent with the critic's `take` list.
