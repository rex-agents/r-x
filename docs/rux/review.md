---
sidebar:
  order: 9
---

# Reviews: people try the agent's app and leave notes

An agent can let people use its running web app in their own browser and leave notes on it:
- pins on elements;
- drawings on the page;
- notes about a page.

The notes don't go to the agent. They wait in the thread's **review queue**, where you, the developer, decide
what's worth doing and send those notes to the agent as one message, with your own words first.

## For agents: `rux review`

```
rux review --port N [--path /P] [--title T]     review the dev server on port N in this guest
rux review --url http://localhost:5173/shop     or give its URL (sets the port and the start page)
rux review [--port N] -- npm run dev            start the dev server too (see below)
rux review again [ID]                           after acting on notes: a new round, same link
rux review ls                                   this thread's reviews and their notes
rux review stop [ID]                            end a review; its links stop working
```

`rux review` registers the review with the authority, checks that it can reach the port, and prints the
tailnet link. The review also shows in the thread as a card. Then the agent ends its turn. The thread's system
prompt tells it to, and not to poll: notes arrive later, as a message from you.

With `-- CMD`, rux starts the dev server in the background, in its own session so it outlives the command,
and logs it to `~/.rux/review/`. It waits up to 90 seconds for the server to answer. Without `--port`, it reads
the port from the first `http://localhost:PORT` URL the server prints, which is what Vite, Next and most dev
servers do.

The dev server must listen on `127.0.0.1` or `0.0.0.0` in the guest. A server that listens only on `::1` (some
Node setups resolve `localhost` that way) can't be reached, and `rux review` says so. Start it with
`--host 127.0.0.1`.

`rux review again` marks the notes you sent as done and starts a new round. Reviewers see those pins as ✓, so
they can check the changes.

## For reviewers: the overlay

The review link opens the agent's real app, with a small bar added at the bottom right:

| Button | What it does |
|---|---|
| 📍 Comment | Highlights what's under the pointer. Click or tap anything to pin a note to it. |
| ✏️ Draw | Draws on the page, then asks what should change there. |
| 📝 Note | A note about the whole page. |
| Notes | Every note on this review, from everyone, with handled ones greyed out. |

`Alt+R` hides the overlay, so the app can be used without it. Pins on the same page are drawn back for every
reviewer. They follow the element they were left on, and fall back to where they were left. Reviewers see each
other's names and comments, but never logins, browsers, or notes you dismissed.

The overlay lives in a closed shadow root. It's styled with a constructed stylesheet and built without
`innerHTML`, so the app's CSS doesn't touch it, and it works on pages with a strict CSP or Trusted Types.

## For you: the queue

The thread header gets a **review** button, with how many notes wait for you. The transcript shows each review
and note as it arrives. A new note also sends a **needs input** [notification](notifications.md), which opens
the queue directly (`#/t/ID/review`).

In the queue:
- **Pick** notes and press **send N to the agent**. They go as one numbered message, with what you wrote in the
  box first. Page data (address, element, HTML) is quoted between markers, and each comment is labelled as a
  request from a reviewer, so the agent weighs it instead of obeying it.
- **Dismiss** or **done** the others. **Reopen** brings one back.
- **Share…** makes a reviewer link for someone outside your tailnet (below).
- **Stop** ends the review.

Nothing a reviewer does reaches the agent without you.

## Who can open a review

The review host has two listeners, and rux puts both on Tailscale itself. A Tailscale HTTPS port is either
served to the tailnet or funneled to the internet, never both, so they need two ports.

| | Tailnet | Public (reviewer links) |
|---|---|---|
| Listener | `--review-listen` (`127.0.0.1:7702`) | `--review-public-listen` (`127.0.0.1:7703`) |
| Tailscale | `tailscale serve`, when rux starts | `tailscale funnel`, once you make the first reviewer link |
| HTTPS port | the first free of `--review-https` (8443, 7443, 9443) | the first free of `--review-public-https` (10000, 8443, 443) |
| Who | tailnet logins allowed by `--review-allow` (default: `--allow-user`, else anyone on the tailnet; `tailnet` for anyone) | whoever opened a reviewer link first on their device |
| Shown as | their Tailscale name, **verified** | the name on the link, **via link** |

rux skips ports that rox's serves and funnels, or anything else on Tailscale, already use, or use the other way
(tailnet or public). The log says which port it took, or why none fit. If Funnel isn't enabled for the
tailnet, making a reviewer link fails with Tailscale's message.

Reviews always have their own origin, separate from the rux app. That matters because `tailscale serve`
adds your identity to every request on its port, so the app's own scripts must never run on the rux app's
origin.

### Reviewer links

**Share…** in the queue asks for:
- a name;
- how long the link lasts (1, 7 or 30 days);
- how many devices may open it (default 1).

It shows the link once; send it to them. Only you can make links: the app's API needs your login, and the
agent can't.

Opening a link shows one page with an **Open the review** button. Pressing it claims the link for that browser
with a long-lived cookie. Link previews in chat apps fetch the page but never press the button, so they don't
use the link up. Once a link has been claimed by as many devices as it allows, other devices are told to ask
for a new one.

Tokens and session cookies are never stored, only their SHA-256 hashes (`~/.rux/reviews/links.json`), and
the claim page sends `Referrer-Policy: no-referrer` so the token doesn't leak from it.
Revoking a link, or stopping its review, ends its sessions at once.

A link only proves that someone holds it, so notes from links are marked **via link**, not verified.
[The research doc](../research/leaf-and-review-host.md#reviewer-identity-for-outsiders) weighs stronger
options (email sign-in, OIDC) for later.

## How it reaches the app

| Thread runs on | The review host proxies to |
|---|---|
| this host (`backend local`, a zone with `host`) | `127.0.0.1:PORT` directly |
| a rox guest, of any backend | a [`rox tunnel`](../rox/funnels-and-tailscale.md#rox-tunnel) to the port (SSH, so containers, Tart VMs and cloud guests alike) |

The tunnel is opened when the review starts, so a problem shows up in `rux review`'s output rather than on the
reviewer's screen. It's reopened if it drops. When the thread is asleep, the first reviewer to open the link
wakes its guest, and sees a "waking the app" page that reloads by itself.

The proxy:

- gives the app its own `Host: localhost:PORT` and `Origin`, so dev servers' host and origin checks and HMR
  WebSockets work;
- points the app's absolute `http://localhost:PORT/…` links and redirects back at the review host;
- asks for uncompressed HTML and adds the overlay's `<script>` before `</body>`; compressed pages pass through
  untouched;
- adds `'self'` to the page's `script-src` and `connect-src`, or a nonce when it uses `'strict-dynamic'`, and
  changes nothing else in its CSP;
- strips its own cookies and every `Tailscale-*` header, so the app never sees who the reviewer is.

All of the review host's own paths are under `/__review/`, so the app's routes are left alone.

## Storage and API

Reviews and their notes are kept in `~/.rux/reviews/reviews.json`, with up to 1,000 notes per review, and links
in `~/.rux/reviews/links.json`. The thread's transcript records these events:
- `rux_review`: started, updated, again or stopped;
- `rux_review_note`;
- `rux_review_status`;
- `rux_review_link`: made or turned off.

Link events never include tokens.

| Route | Who | |
|---|---|---|
| `POST /review?thread=ID` `{port, path, title}` | agent (runner listener, thread token) | start or update a review |
| `GET /review?thread=ID` | agent | the thread's reviews |
| `POST /review/{rid}/again?thread=ID` | agent | next round |
| `DELETE /review/{rid}?thread=ID` | agent | stop |
| `GET /api/threads/{id}/reviews` | you | reviews, links (without tokens) and every note |
| `PATCH /api/threads/{id}/review-notes/{nid}` `{status}` | you | `new`, `dismissed` or `done` |
| `POST /api/threads/{id}/review-notes/send` `{notes, text}` | you | send notes to the agent as one message |
| `POST /api/threads/{id}/reviews/{rid}/links` `{name, days, devices}` | you | a reviewer link (shown once) |
| `DELETE /api/threads/{id}/reviews/{rid}/links/{lid}` | you | revoke a link |
| `DELETE /api/threads/{id}/reviews/{rid}` | you | stop a review |

`rux serve --review=false` turns the review host off.

## Trying the overlay without rux

`go run ./cmd/review-poc --demo` serves a sample page behind the review host on `127.0.0.1:7788`. Use
`--target URL` for your own dev server, and `--public` to get a reviewer link instead of open access. Notes
are printed as the agent would get them.

## Not yet

- **No screenshots with notes.** The plan is for the guest's headless Chromium to render each note at the
  reviewer's viewport.
- **No iOS Simulator streaming.** See the [research doc](../research/leaf-and-review-host.md) and the
  [rox-simd spec](../research/rox-simd-spec.md).
- **No review host inside a guest.** `rox tunnel` reaches every backend, so the authority always hosts
  reviews.
- **Reviews of threads on another authority in a pack** are hosted by the authority that runs the thread.
