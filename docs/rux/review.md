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
rux review --sim [DEVICE] [--title T]           review an iOS simulator in this guest (below)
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
`--host 127.0.0.1`. One that listens only on `127.0.0.1` is fine: the authority's tunnel ends on the guest's
loopback. `rux review` makes no link until the authority has reached the port itself (see
[How it reaches the app](#how-it-reaches-the-app)).

`rux review again` marks the notes you sent as done and starts a new round, on the same link. See
[Rounds](#rounds).

## iOS simulator reviews

> **Status:** tested against a fake `rox-simd` (`internal/sim/simdfake`) and in headless Chromium, not yet with
> the real helper on a Mac.

In a macOS guest with Xcode (runtime `macos:xcode`), `rux review --sim [DEVICE]` reviews an iOS simulator instead
of a web page. DEVICE is a name or udid; the default is the booted simulator. Everything else is the same as a web
review: the link, [reviewer links](#reviewer-links), the queue, [rounds](#rounds), and `rux review again`, `ls` and
`stop`. [`rux sim`](sim.md) covers the agent's own simulator commands.

The link opens a **device page** instead of the app:

- the simulator's screen, live, from `rox-simd`'s JPEG stream. The newest frame wins, so a slow connection skips
  frames rather than falling behind. Rotations resize the view;
- **👆 Use**: click or touch to tap, drag to swipe, the wheel to scroll, and type on the keyboard (⌨︎ brings up a
  phone's keyboard). Keys go at least 25 ms apart and touch moves 17 ms apart, which is what iOS takes;
- **⌂ Home** presses the home button;
- **📍 Comment**, **✏️ Draw** and **📝 Note** leave notes, as on the web overlay. The view pauses on the frame
  being marked until the note is saved or cancelled;
- **Notes** lists every note on the review.

Reviewers can touch, type and press buttons, and nothing else. The review host rebuilds each message from the page
with only the fields its op takes, and refuses `boot`, `install`, `launch`, `openurl`, `snapshot` and the rest.
They can still do anything a person holding the phone could, such as open Settings.

**A note's screenshot is the frame the reviewer marked.** When a note starts, the page asks the review host to
hold the frame on screen. The host keeps its own copy, since every frame passes through it, so the browser sends
no picture. The pin, the drawing and the accessibility element under a pin are drawn on it in red. No browser is
needed on the authority. A note saved without a held frame gets a screenshot taken just afterwards, and its
message says so.

For each note the agent gets the device, the frontmost app, the point in screen pixels (and the `rux sim tap X Y`
that reaches it), the element under a pin (role, label, value, id and frame, from the helper's accessibility
snapshot) and the screenshot.

The authority reaches `rox-simd`'s port (7790) in the guest the same way as a dev server, through a
[`rox tunnel`](../rox/funnels-and-tailscale.md#rox-tunnel). `rux review --sim` fails early when the helper or the
simulator isn't there, or the simulator isn't booted.

**Without a macOS guest:** an agent in any guest, even a Linux container, can run its app in *your Mac's* simulator
with the built-in [`ios-sim` action](actions.md#ios-sim): `rux action ios-sim --source .` builds it on the Mac (sandboxed),
runs it in a simulator device of the thread's own, and opens the same kind of review. The thread stays in its guest;
only the review's upstream is the Mac's own `rox-simd`, limited to that device. The app runs outside any sandbox,
so the action is off until you enable it. Stopping the review, or archiving the thread, deletes the device.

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

With each note the overlay records the page's address, the viewport, the scroll position, and the element
under a pin (selector, tag, text and a snippet of HTML). On a React development build it also records the
components around the element, innermost first, and where its JSX is, e.g. `<ProductCard> in <ProductGrid>,
source src/ProductCard.jsx:22:7`. It reads these from React's fiber on the DOM node; `_debugSource` exists in
React 18 and earlier. Production builds and other frameworks give no component info, and nothing is shown.

The overlay lives in a closed shadow root. It's styled with a constructed stylesheet and built without
`innerHTML`, so the app's CSS doesn't touch it, and it works on pages with a strict CSP or Trusted Types.

## For you: the queue

The queue is a **Reviews** card in the thread's conversation, in the web app and in the lead's chat. rux posts it
there itself:
- when a review starts, so its link, **Share…** and **Stop** are at hand at once;
- when a note arrives and no other note of that review was waiting, so the queue shows up where the conversation
  is now. Later notes join that card, which stays live, instead of adding a card per note.

The authority posts it rather than the agent because the agent isn't running when notes arrive: it ends its turn
after `rux review` and must not poll. The agent can show it again with `rux ui` (`{"type": "Reviews"}`, its own
thread only), and the lead and managers can show any thread's (`{"type": "Reviews", "props": {"thread": "ID"}}`),
for example when you ask the lead what's waiting. `"review": "rv-…"` narrows a card to one review.

A new note also sends a **needs input** [notification](notifications.md). It should open the thread's
conversation, where the latest Reviews card is; the classic app's `#/t/ID/review` route goes away with it.

In the card:
- **Pick** notes and press **Send N to the agent**. They go as one numbered message, with what you wrote in the
  box first. Page data (address, element, HTML) is quoted between markers, and each comment is labelled as a
  request from a reviewer, so the agent weighs it instead of obeying it.
- **Dismiss** or **Done** the others. **Show handled** lists them; **Reopen** brings one back.
- **Share…** makes a reviewer link for someone outside your tailnet (below); **×** on a link turns it off.
- **Stop** ends the review, after a second press.

Nothing a reviewer does reaches the agent without you. Every action is your own call to the app's API, never an
answer to the agent, and the card only shows to the authority's owner: friends watching the thread see that
there's a queue, not its notes.

Each note shows its screenshot (tap it for full size) and, from React apps, its components and source.
Notes are grouped by round, newest first. The card refreshes every few seconds while it's on screen.

In the terminal (`rux`, `rux tui-next`) the card is a short summary that says to open the conversation in the web
app: the screenshots and the picking are the web app's.

## Screenshots

When a reviewer saves a note, the authority renders a screenshot of the page as they saw it:
- the same address;
- their viewport size, pixel ratio (up to 2x) and user agent, so phone layouts stay phone layouts;
- scrolled to where they were. For a pin, the scroll keeps the element where it was on their screen, even if
  the layout has moved since;
- their pin, the element's outline, or their drawing, marked in red.

The screenshot appears on the note a second or two later. When you send the note, its screenshot goes with
the message as an image, up to 10 per message, and the text names it ("Screenshot: image 1 of this
message").

**Who can see it.** Only you, until you send the note. Screenshots are made with the reviewer's cookies, so
they can show what's behind their login. They're kept apart from the thread's shared files. Sending a note puts a copy of its screenshot in
the conversation.

**Where it renders.** On the authority, with headless Chromium or Chrome (`--review-browser`, default: the
first one found). The authority hosts every review and already reaches each app through its tunnel, so one
browser covers every backend: Linux and macOS guests, containers and cloud guests, including guests without
a browser. The note and the thread's files are also on the authority, so nothing goes back and forth with
the guest.

**How.** The browser opens the page through a private review listener on `127.0.0.1`, with a one-time URL.
That listener proxies to the same app and injects a small marker script instead of the overlay. It drives
the browser over the DevTools protocol, waits for the marker (up to 3 seconds for a single-page app's
element to appear), and captures the viewport. Two render at a time, each with a fresh profile that is then
deleted. The Chromium sandbox stays on unless rux runs as root on Linux. The page is the agent's app, so the browser
reaches nothing on the authority's machine but that listener: all its traffic, loopback's included, goes
through a small proxy of rux's that connects only to the listener or to public addresses (not loopback,
private, link-local or tailnet ones), resolving names itself. QUIC and non-proxied WebRTC are off.

**It's a fresh load of the page.** The browser sends the reviewer's cookies for the app, so a logged-in page
or a cart looks as it did for them. It doesn't have their `localStorage`, open menus or form input, so a note
on a state the address doesn't capture shows the page without that state. The cookies are kept in memory for
the render only.

**No browser, no screenshot.** Without Chromium or Chrome on the authority, notes are saved as before, and the
queue says why there are no screenshots. A render that fails (a crash, or no answer within 45 seconds)
leaves the note with its reason in place of the picture. Reviewers never see screenshots or their
addresses.

## Rounds

A review starts in round 1. When the agent has acted on the notes you sent, it runs `rux review again`:
- notes you sent become **done**;
- a new round starts, on the same link;
- new notes belong to the new round.

Reviewers see:
- a banner the first time they open the review in the new round;
- grey pins with a check for done notes, and grey `…` pins for notes still with the agent;
- the **Notes** list grouped by round, the current one marked "now".

Notes from earlier rounds that you haven't triaged stay in the queue under their round.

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

On the tailnet listener, opening a review's link (`/__review/t/ID`) sets a cookie that names the review and
your tailnet login, signed with the review host's key (`~/.rux/reviews/cookie.key`, made on first use). It
lasts 30 days and only works for that login; open the link again for a new one. New reviews' ids carry 128
random bits (earlier reviews keep theirs). The link's `next=` only takes a path on the review host (no scheme, host, whitespace, control
characters or backslashes); anything else goes to `/`.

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
| any guest, through the [`ios-sim` action](actions.md#ios-sim) | this Mac's own `rox-simd` (`127.0.0.1:7790`), only the thread's simulator device |

Before it prints a link, `rux review` has the authority send a request to the port the way reviewers will
reach it: through the tunnel for a guest, straight to `127.0.0.1:PORT` for a thread on the host. If nothing
answers, no link is made and the agent reads why, for example:

```
rux review: can't reach port 7820 in guest rv-app-1a2b3c4d5e6f: nothing answers there (is the dev server
running, and listening on 127.0.0.1 or 0.0.0.0?). The review host on the authority must reach it before
reviewers can; no link was made
```

**Checking the tunnel.** An open local port doesn't prove a tunnel works. An SSH forward accepts connections
whether or not anything is still at the other end, and the port a dead tunnel left behind can be taken by
another program. So:

- The first time after rux starts, and after a proxied request fails, the review host asks
  `rox tunnel add` for the tunnel. That command is idempotent: rox checks its SSH and reopens it, on a new
  local port if the old one is taken. Then the review host sends a request through the tunnel.
- Every 30 seconds it reads rox's record of the tunnel (`rox tunnel ls --json`, which runs no SSH). If the
  tunnel moved or its SSH is gone (`"up": false`), it checks again as above.
- If a request through the tunnel connects but gets no answer, the tunnel may be dead. The review host
  removes it and opens a new one, at most once every 10 seconds, and **never while requests are running
  through it**: the app may just be busy with them, as a single-threaded dev server in a long request is.
  Tearing the tunnel down would cut those requests off.
- If the request is refused or closed at once, the tunnel works and nothing listens behind it, so it's left
  alone and the error says so.

When the thread is asleep, the first reviewer to open the link wakes its guest and sees a "waking the app"
page that reloads by itself.

**Long requests and streams pass through.** The proxy gives up connecting after 10 seconds, and waits up to
5 minutes for the app's response headers, so a 45-second POST or a slow first compile is fine. After the
headers nothing is timed, so server-sent events and other streams last as long as the app keeps them open,
and each event is passed on as it's sent. (HTML pages are the exception: they're read whole, up to their
size limit, to add the overlay.)

**When the app can't be reached**, the reviewer sees a page that reloads every few seconds and says why,
for example "can't reach port 7820 in guest rv-app-1a2b3c4d5e6f: nothing answers there". A request that
reaches the 5-minute limit says that instead: "the app on port 7820 in guest … sent no response within
5m0s, the review host's limit for one request".

The proxy:

- gives the app its own `Host: localhost:PORT`, and its own `Origin` on requests from the review host's own
  pages (same host and port), so dev servers' host and origin checks and HMR
  WebSockets work;
- refuses (403) a request from any other page that changes something (anything but GET, HEAD and OPTIONS)
  or opens a WebSocket: its `Sec-Fetch-Site` isn't `same-origin`, or its `Origin` isn't the review host's
  own, a page on another port of the same name included. Other requests keep their `Origin` as it is, for
  the app to judge;
- points the app's absolute `http://localhost:PORT/…` links and redirects back at the review host;
- asks for uncompressed HTML and adds the overlay's `<script>` before `</body>`; compressed pages pass through
  untouched;
- adds `'self'` to the page's `script-src` and `connect-src`, or a nonce when it uses `'strict-dynamic'`, and
  changes nothing else in its CSP;
- strips its own cookies and every `Tailscale-*` header, so the app never sees who the reviewer is;
- keeps each review's cookies to itself. Browsers keep cookies per hostname, not per port, so the review
  host's name also carries cookies of other reviews and of anything else served on it. The cookies an app
  sets are stored under a prefix of its review's own (`rv_<16 hex>_NAME`), and the app is sent only those,
  under their own names; every other cookie stays out. A small script at the top of each page does the same
  for `document.cookie`, so cookies set from JavaScript work too (the newer `cookieStore` API isn't covered);
- drops the app's `Clear-Site-Data` and `Service-Worker-Allowed` headers, and refuses (403) to serve a
  service worker script (a request with `Service-Worker: script`): all reviews on a listener share its
  origin, so a worker would reach past its own review.

**Reviews on one listener share browser storage.** They're all on the same origin, so apart from cookies
(above) an app's `localStorage`, `IndexedDB` and caches are visible to the other apps reviewed on that
listener in the same browser, and its scripts run on the same origin as theirs. Review apps you trust
with each other on one authority, or use a separate browser profile.

All of the review host's own paths are under `/__review/`, so the app's routes are left alone.

## Storage and API

Reviews and their notes are kept in `~/.rux/reviews/reviews.json`, with up to 1,000 notes per review, and links
in `~/.rux/reviews/links.json`, with the cookie signing key beside them in `cookie.key`. Screenshots are in the thread's own folder, in `review-shots`, and are deleted
with the thread. The thread's transcript records these events:
- `rux_review`: started, updated, again or stopped;
- `rux_review_note`;
- `rux_review_shot`: a note's screenshot is ready (without its address), or why there isn't one;
- `rux_review_status`;
- `rux_review_link`: made or turned off.
- `rux_ui` with a `Reviews` element: the queue's card (above), when a review starts and when its first note waits.

Link events never include tokens.

| Route | Who | |
|---|---|---|
| `POST /review?thread=ID` `{port, path, title}` | agent (runner listener, thread token) | start or update a review |
| `POST /review?thread=ID` `{kind: "sim", device, device_name, port, title}` | agent | start or update a simulator review (`port` is rox-simd's, default 7790) |
| `POST /tools/runs/RUN/host-sim` `{action, device, device_name}` | an `ios-sim` run, on loopback with its run token | start or update the review of its thread's simulator device on this Mac, or stop it (deleting the device) |
| `GET /review?thread=ID` | agent | the thread's reviews |
| `POST /review/{rid}/again?thread=ID` | agent | next round |
| `DELETE /review/{rid}?thread=ID` | agent | stop |
| `GET /api/threads/{id}/reviews` | you | reviews, links (without tokens) and every note |
| `PATCH /api/threads/{id}/review-notes/{nid}` `{status}` | you | `new`, `dismissed` or `done` |
| `POST /api/threads/{id}/review-notes/send` `{notes, text}` | you | send notes to the agent as one message |
| `GET /api/threads/{id}/review-notes/{nid}/shot` | you | a note's screenshot |
| `POST /api/threads/{id}/reviews/{rid}/links` `{name, days, devices}` | you | a reviewer link (shown once) |
| `DELETE /api/threads/{id}/reviews/{rid}/links/{lid}` | you | revoke a link |
| `DELETE /api/threads/{id}/reviews/{rid}` | you | stop a review |

`rux serve --review=false` turns the review host off.

## Trying the overlay without rux

`go run ./cmd/review-poc --demo` serves a sample page behind the review host on `127.0.0.1:7788` (`--sim`: a fake iOS simulator instead). Use
`--target URL` for your own dev server, and `--public` to get a reviewer link instead of open access, and `--shots DIR` to save each note's screenshot.
The demo page carries a stand-in React fiber, so pins on its cards show component info. Notes
are printed as the agent would get them.

## Not yet

- **Stronger reviewer identity.** Link reviewers are only known by the link they hold. Email sign-in or
  OIDC (options C and D in the [research doc](../research/leaf-and-review-host.md#reviewer-identity-for-outsiders))
  can come later, if notes need proof of who left them.
- **Component info beyond React 18 dev builds.** React 19 dropped `_debugSource`. Vue, Svelte and the
  rest aren't read.
- **iOS simulator reviews are untested with the real helper.** They stream JPEG only (H.264 is the helper's
  phase B) and take one touch at a time. See the [rox-simd spec](../research/rox-simd-spec.md).
- **No review host inside a guest.** `rox tunnel` reaches every backend, so the authority always hosts
  reviews.
- **Reviews of threads on another authority in a pack** are hosted by the authority that runs the thread.
