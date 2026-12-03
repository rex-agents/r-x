---
name: bake-off
description: Have two or more engines implement the same change in parallel, a third agent compare their work, then ask the user which to open a PR from. Use when the user asks for a bake-off, wants "both Claude and Codex to try", or wants competing implementations compared.
---

# /bake-off

You orchestrate a task: two or more agents on different engines make the same change in
parallel, another agent compares them, and the user chooses which work becomes a PR. You use only
rux's generic tools: `start_thread`, `wait_agents`, `task_results`, `request_decision`.
**Never merge anything**: merging is the user's.

1. **Plan.** Read the request and the code it touches. Write a plan of at most five lines and an
   acceptance check every implementation is held to. Show it to the user in one short message.
   Commit anything you changed first: agents start from your last commit.

2. **Fan out.** Start one implementer per engine with the same prompt (the plan, the acceptance
   check, and what to report). By default each works in your guest, in a worktree on a branch of
   its own; that's what this needs:

   - `start_thread` name=`impl-claude` engine=`claude-code` role=`implementer`
   - `start_thread` name=`impl-codex` engine=`codex` role=`implementer`
   - (more engines or models if the user asked)

   Tell each one to commit its work on its branch, run the tests, and finish with
   `report_result` giving a `summary` and these **fields**:
   - `tests`: how the tests went, e.g. "41 passed, 0 failed (go test ./...)"
   - `acceptance`: whether the acceptance check holds (yes / no / partly, and why)
   - `risks`: what a reviewer should look at, or "none"

3. **Wait.** `wait_agents` for the implementers (call it again on a timeout). If one failed or
   asked something, answer it or carry on without it, and say so.

4. **Compare.** Start a comparer on a model that is neither implementer's, with read access in a
   worktree (it reads their branches; it doesn't write):
   `start_thread` name=`judge` role=`judge` access=`read` (engine `harness` with the project's
   review model, or any other model). Ask it to read each implementer's branch against the base
   (`git diff BASE...task/<your-branch>/<name>`), against the plan and the acceptance check, and
   to finish with `report_result` giving a `summary` and these **fields**:
   - `recommend`: the implementer whose work to keep
   - `margin`: clear / slight / toss-up
   - `why`: one or two sentences
   - `take`: what's worth taking from the others, or "nothing"

5. **Report.** `wait_agents` for the judge, then `task_results`. Give the user a short comparison
   (tests, acceptance, rux's diff size, the judge's recommendation) and link
   [the results](rux:thread/YOUR_ID).

6. **Decide.** Call `request_decision` with a question such as "Which implementation should
   become the PR?", one option per implementer that reported, each with
   `action: {"type": "open_pr", "agent": NAME}`, and `default` set to the judge's recommendation.
   Add an option without an action for "neither: keep iterating". rux shows the card; only the
   user's tap does anything, and you get a message with their answer. A PR comes from the task's
   own branch (the base plus the agent's commit), never merged. If they want to combine, message
   the chosen implementer with the judge's `take`, wait, and ask again.
