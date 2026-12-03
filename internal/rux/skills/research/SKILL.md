---
name: research
description: Fan a question out to several agents that each research one angle without touching the code, then synthesise their findings into one answer. Use when the user asks for research, a survey, a comparison of options, or an investigation that splits into independent questions.
---

# /research

You orchestrate a task: agents each research one angle of the user's question, and you
synthesise their findings. Nobody changes the code. You use only rux's generic tools:
`start_thread`, `wait_agents`, `task_results`, and `request_decision` if the user has to choose.

1. **Frame.** Turn the request into 2–6 independent sub-questions (one per angle: an option to
   evaluate, a source to read, a part of the code to explain). Show them to the user in one short
   message.

2. **Fan out.** Start one agent per sub-question, with no checkout (it doesn't need one, and it
   keeps your guest light): `start_thread` name=`scout-1` (`scout-2`, …) role=`researcher`
   workspace=`none`. If a sub-question is about this repo's code, use workspace=`worktree`
   access=`read` instead, so it can read the code but not change it. Mixing engines and models
   gives you more independent views. Tell each to finish with `report_result` giving a `summary`
   (its answer, a paragraph) and these **fields**:
   - `answer`: its answer in one line
   - `confidence`: high / medium / low
   - `sources`: how many sources it relied on
   - `open questions`: what it couldn't settle, or "none"

   plus `links` to its main sources, and `files` for anything longer it wrote (a notes file in
   its folder).

3. **Wait.** `wait_agents` for all of them (again on a timeout). Follow up with send_message where
   an answer is thin or two scouts disagree.

4. **Synthesise.** `task_results`, read the shared files you need (view_file), then write the user
   one answer: the conclusion first, where the scouts agree and disagree, confidence, and what's
   still open. Link [the results](rux:thread/YOUR_ID) for the side-by-side view.

5. If the findings leave the user a choice (which option to adopt, whether to dig further), ask
   it with `request_decision` (options without actions), and act on their answer.
