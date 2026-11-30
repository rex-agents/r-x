# Review host, phase 1: implementation plan

Status: plan. Date: 2026-11-30. It follows [leaf-and-review-host.md](leaf-and-review-host.md), sections 4–6, with
these decisions:

- placement follows the thread's zone;
- tailnet **and** public reviewers;
- notes go to a developer-triaged queue in the thread;
- public reviewers use named, device-claimed links (option B).

Phase 1 is web only: no simulator, and no per-note screenshots (those are phase 2).

**Status (2026-11-30): built on `feat/review-host`.** See [docs/rux/review.md](../rux/review.md). Where the build differs from this plan:

- **Every review is hosted by the authority.** `rox tunnel` goes over SSH, so it reaches every backend, cloud guests
  included. The in-guest placement (and its `/review/check` and `/review/notes` routes) wasn't needed, and isn't built.
- **Reviews and notes are kept in `~/.rux/reviews/reviews.json`,** not folded from events. The events are still
  written, for the transcript and push.
- **The review host's paths are all under `/__review/`** (`/__review/t/ID`, `/__review/r/TOKEN`), so they never
  shadow the app's `/t/` or `/r/` routes.
- **rux puts both listeners on Tailscale itself** (`rox.ServeLocal`): serve at start, funnel at the first link.
  There's no setup step.
- **The app API uses `/reviews/{rid}/links` and `/review-notes/...`** as listed in review.md. A single
  `GET /api/threads/{id}/reviews` returns reviews, links and notes together.

## User stories

1. The agent finishes a UI change and runs `rux review -- npm run dev`. It gets back a tailnet link and ends its turn.
2. The developer opens the link on their phone, which works because they're on the tailnet. They pin two notes.
   The notes appear in the thread's **Review** section.
3. The developer taps "Share for review…", enters "Sam", and ticks "public". They get
   `https://host.tail1234.ts.net:10000/r/<token>` to send Sam.
4. Sam opens it and leaves three notes, each shown with a **link: Sam** badge. The developer gets a push.
5. The developer dismisses one note, selects four, and taps **Send to agent**, adding "do 1 and 3 first". The agent
   gets one numbered message.
6. The agent fixes, then runs `rux review again`. The reviewers' pins for sent notes show as done.

## Components and changes

### A. `rox tunnel` (rox)

- `rox tunnel add NAME PORT [--json]`: an SSH `-L` tunnel from `127.0.0.1:LOCAL` on the host to `127.0.0.1:PORT`
  in the guest. Prints `{"guest","port","local"}`. Idempotent: an existing tunnel returns its `local`.
- `rox tunnel ls [NAME] [--json]` and `rox tunnel remove NAME [PORT | --all]`.
- **Implementation.**
  - Reuse `openExposureTunnel`, `closeExposureTunnel` and `exposureTunnelUp` (`internal/rox/tailnet.go:245-280`)
    with an `Exposure` whose `HTTPS == 0`.
  - Store them in a new `Guest.Tunnels []*Exposure`.
  - Restore them in `restoreExposures` (`:329`), or in a sibling called from the same places
    (`internal/rox/lifecycle.go:875,885`). The local port may change on restore. `rox tunnel ls --json` is how rux
    re-reads it.
  - Close them in `stopAllExposures` (`:404`).
- **Tests:** follow `internal/rox/tailnet_test.go`, with the record round-trip and restore picking a new port.
- **Docs:** a section in `docs/rox/funnels-and-tailscale.md`.

### B. `internal/review` (review package; grows from the PoC)

1. **Several reviews per listener.** A `Host` holds many `Review`s. Each request is routed by the session cookie,
   which maps to a review id. `GET /r/{token}` and `GET /t/{review}` choose the review. Requests without a session
   get the 401 page.
2. **Two modes per listener:**
   - `Tailnet` trusts `Tailscale-User-Login`, which `tailscale serve` sets. It applies `--allow-user` from rux
     (`userOnly`, `internal/rux/server.go:331`), and `/t/{review}` needs no secret.
   - `Public` ignores every `Tailscale-*` header, which the funnel doesn't set but an attacker could, and accepts
     only claimed link sessions.
3. **Links (option B).**
   - **Token.** 128 random bits, stored as SHA-256.
   - **Opening `/r/{token}`** returns a small HTML page. Its script POSTs `/r/{token}/claim`, so link-preview bots
     that don't run JS don't claim it. The page also refuses the usual preview user agents (Slackbot, facebookexternalhit, …).
   - **Claim** creates a session: a random cookie value, stored hashed, `HttpOnly`, `Secure`, `SameSite=Lax`. It
     counts against `max_devices` (default 1), then redirects to `/`.
   - **Refusals.** A claimed-out, expired or revoked link shows "Ask <developer> for a new link".
   - **Revoking** a link ends its sessions.
4. **Notes.** The store moves out: `Host.Notes` becomes an interface (`Add`, `List(review)`, `Status(id)`), and rux
   implements it with thread events. The reviewer identity attached server-side is `{kind: "tailnet", login}` or
   `{kind: "link", link, name}`.
5. **Overlay.**
   - SPA route changes: hook `pushState`, `replaceState` and `popstate`, then re-render.
   - Pins on notes the developer marked done or sent are shown as ✓ and greyed out.
   - The reviewer's name comes from the identity, not from `localStorage`.
   - The overlay can be hidden (`Alt+R`), so the reviewer can use the app without it.
6. **Proxy.**
   - Add a CSP nonce instead of stripping CSP: parse `script-src` (or `default-src`) and add `'nonce-…'` to it. Keep
     the rest.
   - `Upstream` is per review, as a `func() (*url.URL, error)`, so a tunnel whose port moved is re-resolved and a
     sleeping guest can be woken: return `ErrWaking`, then serve "Waking the app…" with an auto-refresh.
   - Check that WebSockets (Vite and Next HMR) work through it.
   - Rewrite absolute `http://localhost:PORT` and `http://127.0.0.1:PORT` in HTML and `Location` headers to the
     review origin.
7. **Rate limits:**
   - 30 notes per minute per session, 4 MB per note;
   - 10 link opens per minute per IP on the public listener;
   - 1,000 notes per review.

### C. Authority wiring (rux)

**Listeners.** `rux serve --review-listen 127.0.0.1:7702 --review-public-listen 127.0.0.1:7703`. Both are off when
empty. The setup docs add the Tailscale commands:

- `tailscale serve --bg --https=8443 http://127.0.0.1:7702`
- `tailscale funnel --bg --https=10000 http://127.0.0.1:7703`

They are a `rux serve --review-setup` helper later, if wanted. The review origins must differ from the app's.

**Placement**, decided at registration and recorded on the review:

| `t.meta.Backend` / runtime | Upstream |
|---|---|
| `local` / host placement (zone has `host`) | `http://127.0.0.1:PORT` on this machine |
| rox, local guest (`linux`, `macos`, `container:*`) | `rox tunnel add GUEST PORT --json` → `127.0.0.1:LOCAL` (exec `rox`, like `internal/rux/agents.go:1189`) |
| rox, cloud guest (`fly`, `railway`), or `--in-guest` | The review host runs in the guest (`rux review` starts it). The authority runs `rox serve add GUEST RPORT --https 8443` and, for public links, `rox funnel add GUEST RPORT2 --https 10000`. The guest's review host checks sessions and posts notes through the guest listener (below). |

A thread on another authority in a pack is registered on the authority that runs it. Links are that authority's
URLs.

**Guest listener routes** (thread token, like `handleUIPost`, `internal/rux/ui.go:24`):

| Route | Body → reply |
|---|---|
| `POST /review?thread=ID` | `{port, path?, title?, in_guest?}` → `{review, tailnet_url, public_available}` |
| `GET /review?thread=ID` | the thread's reviews |
| `DELETE /review/{rid}?thread=ID` | stops the review, removes its tunnel and exposures, and revokes its links |
| `POST /review/{rid}/again?thread=ID` | starts a new round and notifies the reviewers' sessions |
| `POST /review/{rid}/check?thread=ID` | in-guest hosts only: `{cookie}` → `{ok, identity}` |
| `POST /review/{rid}/notes?thread=ID` | in-guest hosts only: a note → stored as from that cookie's identity |

**Events** (appended with `t.event(ruxEv(…))`, so they show in the transcript and the app):

- `rux_review`: `{review, port, title, placement, tailnet_url}`, emitted on create, update and stop.
- `rux_review_note`: `{review, note, kind, comment, url, element, strokes, viewport, reviewer{kind, login | name},
  round}`.
- `rux_review_note_status`: `{note, status: sent|dismissed|done, by}`.
- `rux_review_link`: `{review, link, name, public, expires, max_devices}`, emitted on create, claim and revoke.
  The token is never stored in events.

The queue is a fold over these events, so it survives restarts with no new store.

**App API** (user only):

| Route | |
|---|---|
| `GET /api/threads/{id}/reviews` | reviews, links (no tokens) and queue counts |
| `GET /api/threads/{id}/review-notes?status=new` | the queue |
| `PATCH /api/threads/{id}/review-notes/{nid}` | `{status}` |
| `POST /api/threads/{id}/review-notes/send` | `{notes: [ids], text?}`. Builds one numbered message from `Feedback.Message` per note (page data quoted), sends it with `enqueueUser(t, wireMsg{T:"user", Text}, false)` (`internal/rux/outbox.go:163`), and marks the notes `sent`. |
| `POST /api/threads/{id}/reviews/{rid}/links` | `{name, public, expires, max_devices}` → `{url}`, shown once. Creating it in the app is the owner's approval, so the agent can't create links. |
| `DELETE /api/threads/{id}/reviews/{rid}/links/{lid}` | revoke |

**Push.** A new note sends "Sam left 3 notes on <thread>", debounced for 2 minutes per review. It uses the existing
web-push path (`docs/rux/notifications.md`).

### D. App UI

- A **Review** section on the thread, collapsed when empty. It shows:
  - each review's links: Open (tailnet), Share for review…;
  - the queue: cards with the comment, the page path, the element or "drawing", the reviewer badge (**verified** or
    **link: Sam**) and the round.
- Actions: select notes, then **Send to agent** (opens a composer prefilled with the numbered message), Dismiss, Mark
  done.
- Share sheet: name, public toggle (with a warning that the link is open to the internet), expiry (1 day, 7 days or
  30 days), devices (1–5). It shows the URL once, with a copy button.
- A transcript card for `rux_review`, with the link, and a compact row for `rux_review_note_status` events.

### E. `rux review` CLI, skill, docs

- **Guest side.**
  - `rux review [--port N | --url URL | -- CMD…] [--path /] [--title T] [--in-guest]`. With `-- CMD`, it starts
    the dev server detached, logs to `~/.rux/review/<rid>.log`, waits up to 60 s for an HTTP answer on the port, and
    finds the port from the command's listening sockets if `--port` is not given.
  - `rux review ls | stop [RID] | again [RID]`.
- **Skill text**, added to the agent brief: "When a UI change is ready for a person to look at, run `rux review …`,
  post the link, and end your turn. Notes arrive later as a message from the developer. Don't poll."
- **Authority side:** `rux review links THREAD`, `rux review queue THREAD [--send 1,3 | --dismiss 2]`.
- **Docs:**
  - new `docs/rux/review.md`;
  - updates to `docs/rux/serve.md` (flags), `docs/rox/funnels-and-tailscale.md` (`rox tunnel`) and
    `docs/rux/notifications.md`.

## Work breakdown

| PR | Scope | Depends on | Size |
|---|---|---|---|
| 1 | A: `rox tunnel` | — | S |
| 2 | B: review package (routing, modes, links, store interface, overlay, CSP nonce, rate limits), all tested with `httptest` | — | M |
| 3 | C: authority listeners, placement, guest and app routes, events, send, push | 1, 2 | M |
| 4 | E: `rux review` CLI and skill, plus in-guest mode | 2, 3 | S–M |
| 5 | D: app UI | 3 (API frozen first) | M |
| 6 | Docs, and an end-to-end test (`internal/rux/authority_e2e_test.go` style) | all | S |

PRs 1 and 2 can be built in parallel by separate workers. PR 5 can start against a stubbed API once PR 3's routes
are fixed.

## Open items

- Who runs the authority-side `tailscale serve` and `funnel` for the review ports: setup docs only (phase 1), or
  rux itself?
- Funnel allows only ports 443, 8443 and 10000, and one of them may already be used by `rox funnel` exposures on the
  same machine. `rux serve` should check `tailscale serve status` at start and say which port is free.
- In-guest placement needs the guest's own review ports for serve and funnel. Pick them from a fixed range (7710–7719)
  in the guest.
