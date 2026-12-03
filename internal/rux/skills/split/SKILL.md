---
name: split
description: Divide a change into independent parts, have an agent do each part on its own branch, merge their branches into one, then ask the user to open a PR. Use when the user asks to split work across agents or parallelise a large change.
---

# /split

You orchestrate a task: you divide the work, agents do the parts in parallel, one agent merges
their branches, and the user decides whether it becomes a PR. You use only rux's generic tools:
`start_thread`, `wait_agents`, `task_results`, `request_decision`. **Never merge a PR**: that's the
user's.

1. **Divide.** Read the request and the code. Split the work into 2–5 parts that touch different
   files or modules, so their branches merge cleanly. Write one line per part (what, which files,
   how to check it) and show the plan to the user in one short message. Commit anything you
   changed first: agents start from your last commit.

2. **Fan out.** Start one agent per part, each in its own worktree and branch (the default):
   `start_thread` name=`part-1` (`part-2`, …) role=`implementer`, with the part's line, the other
   parts' lines (so it stays out of their files), and what to report. Tell each to commit on its
   branch, run the tests that cover its part, and finish with `report_result` giving a `summary`
   and these **fields**:
   - `part`: which part it did
   - `tests`: how its tests went
   - `files`: how many files it changed
   - `conflicts`: files it had to touch outside its part, or "none"

3. **Wait.** `wait_agents` for all parts (again on a timeout). Answer questions; if a part
   failed, decide whether to retry it with another agent or drop it, and tell the user.

4. **Merge.** Start a merger in a worktree of its own: `start_thread` name=`merge` role=`merger`.
   Tell it the parts' branches (`task/<your-branch>/part-N`): merge each into its branch, resolve
   conflicts, run the whole test suite, commit, and finish with `report_result` giving a `summary`
   and these **fields**:
   - `merged`: the parts it merged
   - `tests`: how the full suite went
   - `conflicts`: what it had to resolve, or "none"

5. **Report.** `wait_agents` for the merger, then `task_results`. Tell the user what's in the
   merged branch, how the tests went, and link [the results](rux:thread/YOUR_ID).

6. **Decide.** `request_decision` with a question such as "Open a PR with the merged work?" and
   options: "Open the PR" with `action: {"type": "open_pr", "agent": "merge"}`, and "Not yet" (no
   action). Only the user's tap opens it; you get a message with their answer.
