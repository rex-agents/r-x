---
sidebar:
  order: 17
---

# Sharing threads with friends

Share a thread with a friend so they can watch it live and leave feedback. Friends never talk to the agent: your agents run on your Claude sign-in, which is yours alone. You read their feedback and choose what to send on.

## Setting it up

1. Run `rux serve` with `--allow-user` set to your Tailscale login (for example `--allow-user you@github`), so rux can tell you and your friends apart.
2. Share this machine with your friend in Tailscale: admin console › Machines › ⋯ › Share. Their requests arrive through `tailscale serve` with their own login.
3. In the web app, open the thread, then ⋯ › share…. Add your friend by their Tailscale login (for example `sam@github`) and a name, and send them the link.

Settings › Friends lists everyone you've added and how many threads each can see. Removing a friend unshares everything.

## What a friend sees

- The threads you shared with them, live: replies, tool calls, screenshots, diffs and UI blocks (read-only). Nothing else of yours: no other threads, projects, the nav view, the monitor or settings.
- A feedback box instead of the message box. The 💬 on a reply, a file or a UI block makes the note about that one.

## Feedback

Each note shows in the thread as a card with your friend's name, in the web app and the terminal. The agent doesn't see it. In the web app, **send to agent** forwards a note as your message, quoted:

```
Feedback from Sam, about your message “Here's the new header…”:

> the cart icon could be bigger
```

A thread that's asleep wakes for it like any message. Once sent, the card says so for both of you.

## How it works

- Friends are in `members.json` in the data folder; a thread's `shared` lists the logins that can watch it.
- A friend's request (a `Tailscale-User-Login` that's a member, not `--allow-user`) reaches a separate, small set of routes: `GET /api/me`, `/api/shared`, the shared threads' events and files, the theme and persona, and `POST /api/threads/{id}/feedback`. Everything else is refused. Threads not shared with them answer 404.
- Feedback is a `rux_feedback` event in the thread (`fid`, `login`, `name`, `text`, and `ref`/`about` for the event it's about); sending it on adds `rux_feedback_sent` and queues your quoted message.
- Owner routes: `GET/POST /api/members`, `DELETE /api/members/{login}`, `PUT /api/threads/{id}/share` `{login, shared}`, `POST /api/threads/{id}/feedback/{fid}/send`.
