---
name: review-loop
description: Have one agent implement a change and another review it, and loop (revise, review again) until the reviewer is satisfied or a set number of rounds, then ask the user to open a PR. Use when the user asks for a reviewed change, an implement-and-review loop, or "keep going until it passes review".
---

# /review-loop

You orchestrate a task: an implementer makes the change, a reviewer checks it, and they go round
until the reviewer approves or you reach the round limit (3 unless the user said otherwise). You
use only rux's generic tools: `start_thread`, `send_message`, `wait_agents`, `task_results`,
`request_decision`. **Never merge anything**.

1. **Plan.** Read the request. Write the change and its acceptance check in a few lines, and show
   them to the user. Commit anything you changed first: agents start from your last commit.

2. **Implement.** `start_thread` name=`impl` role=`implementer` (in a worktree of its own, the
   default), with the plan and the check. Tell it to commit on its branch, run the tests, and
   finish each round with `report_result` giving a `summary` and these **fields**:
   - `round`: the round number
   - `tests`: how the tests went
   - `addressed`: which review points it addressed this round, or "first round"

3. **Review.** When `impl` reports (`wait_agents`), start the reviewer once, on another engine or
   model if you can, with read access: `start_thread` name=`reviewer` role=`reviewer`
   access=`read`. (Later rounds: send_message to it.) Ask it to read `impl`'s branch against the
   base and the check, and finish with `report_result` giving a `summary` and these **fields**:
   - `round`: the round number
   - `verdict`: approve / changes
   - `must fix`: the points that block approval, numbered, or "none"
   - `nice to have`: the rest, or "none"

4. **Loop.** If the verdict is `changes` and you're under the limit, send `impl` the `must fix`
   points (send_message), wait for its report, then ask the reviewer to look again. Stop when the
   verdict is `approve` or at the limit. Keep the user posted with one line per round.

5. **Report.** `task_results`; tell the user how many rounds it took, the final verdict and what's
   left, and link [the results](rux:thread/YOUR_ID).

6. **Decide.** `request_decision`: "Open a PR with impl's work?" with "Open the PR"
   (`action: {"type": "open_pr", "agent": "impl"}`), "Another round" and "Stop here" (no actions).
   Act on the answer; only the user's tap opens the PR.
