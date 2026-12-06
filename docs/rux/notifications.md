---
sidebar:
  order: 12
---

# The installed app and notifications

The authority's web app is a PWA: add it to your phone's home screen and it opens like an app, keeps working with the last view when the network drops, and gets Web Push notifications when an agent needs you.

## Set it up

1. **Reach the app over HTTPS.** Service workers, installing and push only work in a secure context: HTTPS, or `localhost` on the machine itself. The supported way from a phone is `tailscale serve`, which gives the authority a Let's Encrypt certificate on your tailnet:

   ```sh
   rux authority start --allow-user you@example.com
   tailscale serve --bg 7700        # https://<machine>.<tailnet>.ts.net → 127.0.0.1:7700
   ```

   Turn on HTTPS certificates for the tailnet once (admin console → DNS → HTTPS Certificates); `tailscale serve` asks you to if they're off. Nothing changes in rux: it keeps listening on `127.0.0.1:7700`, and `tailscale serve` terminates TLS. A plain `http://192.168.x.y:7700` on the LAN can't install or get notifications, and the settings page says so.
2. **Install it.**
   - **iPhone and iPad** (iOS 16.4 or later): open the `https://….ts.net` URL in Safari, tap **Share → Add to Home Screen → Add**, then open **rux** from the home screen. iOS only allows push in an app on the home screen, not in a Safari tab.
   - **Android and desktop Chrome or Edge**: Settings → **General** → **App** → **install app**, or the browser's menu (Install app / Add to Home screen).
3. **Turn on notifications.** Ask your agent: open the lead's chat (the corner, or ⌘.) and say something like "turn on notifications". The lead answers with the notification setup, a live [`rux ui`](#the-setup-in-chat) block: tap **Turn on for this device**. That tap asks for permission (iOS only asks from a tap), subscribes with the browser's push service and registers the device with the authority. Then **Send a test**.

## The setup in chat

The lead sends it with `rux ui` (the `Notifications` component of the [UI catalog](rich-ui.md); `rux ui --catalog`), so it can appear in the lead's chat or in any conversation. The spec carries nothing but the component; the app fills it in from the device it's open on and the authority's `/api/push`:

- **This device**: whether it can get notifications and, if not, why (a plain `http://` page; an iPhone or iPad that isn't running rux from the Home Screen; a browser without Web Push), whether they're blocked, and whether it's subscribed. **Turn on for this device**, **Send a test**, **Turn off here**.
- **Devices**: every registered device with its push service, when it last got one and its last error. Mute it (the switch turns every kind off) or choose the kinds (needs you, finished, errors), **Rename**, **Test**, **Remove**.
- **Contact for push services**, while an Apple device is registered and the contact is still the default ([below](#the-vapid-key-and-devices)).

In the terminal (`rux tui-next`, `rux agent`) the block is a line saying where to do it: a browser has to ask for the permission, so open rux on your phone and ask your lead there. `rux authority push devices` lists the devices.

## What notifies

| Kind | When | Who |
| --- | --- | --- |
| **needs input** (urgent) | a question card (`rux ui --ask`), an action waiting for approval, a reviewer's note in a [review](review.md) queue, or the lead or a manager ending its turn with a question (its last message ends in `?`) | any thread for cards and approvals; the lead, managers and your own threads for questions |
| **finished** | a turn ends (claude's `result`) | the lead, a project's manager, a thread nobody else started, and any thread you've opened or messaged from the app |
| **errors** (urgent) | a thread's status becomes `failed` (rox up failing, a checkout that fails) or `lost` (its guest is gone); the agent exiting with an error, or a turn ending in an error | failures of any thread; exits and error turns of the agents in the row above |

A manager's own workers don't notify when they finish a turn: the manager is woken with their result, and you hear from the manager when its turn ends. Open a worker in the app (or message it) and its turns notify you too, for 30 days.

There are no tool permission prompts to notify about: threads run with pre-allowed tools and deny anything else.

**Content.** The title names the agent and what happened: `jarvis needs your input` (the lead is the authority's name), `r-x manager finished`, `fix the login bug failed`. The body is the agent's last message, or the question's title, as one line: code blocks and markdown dropped, links reduced to their text, anything shaped like a key or token masked (`sk-ant-…`, `ghp_…`, JWTs, long hex or base64), at most 180 characters. Each notification carries the thread as its tag, so a thread's notifications replace each other on the lock screen (with `renotify`), and the project.

**Tapping one** opens the app at that agent's conversation: `/next/?thread=THREAD` selects the thread (a manager's too) and shows its conversation, `/next/?lead=1` opens your agent's chat (the lead's notes, and the test), `/next/` the app (the host's disk running out). A review note opens its thread, whose conversation holds the review. An open app window is focused and goes there without reloading. A note from an older authority in the pack still carries a classic `#/t/…` or `#/lead` route; the service worker maps it onto these.

**Not while you're looking.** Every tab of the app tells the authority which conversations are on screen while it's visible (`POST /api/push/viewing`, one report per conversation, refreshed every 45s): its notification address (`/next/?thread=ID`, or `/next/?lead=1` with `lead` for your agent's chat) and the thread. The authority takes the project, and whether it's the lead, from the thread. A report lasts 90 seconds without a refresh, and a tab that's hidden, in the background or closed takes it back. While any tab on any of your devices has a fresh report, no device gets a notification about what it shows (every registered device is the authority's one user, so looking on the laptop quiets the phone too):

| On screen | Holds back |
| --- | --- |
| a conversation in a project: any of its threads, a task's agents, its manager | everything about that project: its threads' and workers' questions, turns and failures, the manager's, decisions and review notes |
| your agent's chat, or today's lead thread as a conversation | the lead's questions and turns |
| a thread outside any project | that thread's notes |

Anything else still notifies: another project, the lead while you're in a project, a project while you're with the lead, or anything when no tab is visible. A classic app page (`#/t/ID`, `#/p/ID`, `#/lead` routes) still counts the same way. The service worker checks again when a push arrives and skips a notification for a conversation on a focused screen (each page tells it what it shows).

**Bursts.** A thread's notes within 2 seconds collapse into one: the most important wins (input, then error, then finished). The push service also gets the thread as its `Topic`, so an undelivered notification is replaced by the next.

**Per device**, in the setup: needs input, finished and errors (all off: muted), and through the API which projects (none: all; the lead always counts). They're stored with the device's subscription.

## In a pack

A device registers with one authority, the one whose web app it uses. The authority that owns a thread decides what's worth a notification (only it sees the thread's events), sends it to its own devices, and hands the note to every other member over the quorum link (`POST /quorum/push`, member credentials). Each member sends it to its own devices, after the same checks: that device's toggles and projects, whether the thread was opened from that device's authority, and what the app tabs of that authority are showing.

So a phone that uses `jarvis`'s app gets notifications for threads on every authority, and doesn't register anywhere else. There's no subscription replication and no dependence on the leader, so a failover doesn't lose devices. If you register the same phone with two authorities, it gets each notification twice; the shared tag collapses them on the device.

## The installed app

- **Manifest** (`/manifest.json`): name `rux`, `display: standalone`, start URL and scope `/next/` (the id stays `/`, so an app installed before keeps working), background and theme colours from the current [theme](theming.md)'s `bg`, and PNG icons at 192 and 512 plus a maskable 512. iOS uses `/apple-touch-icon.png` (180). The icons are the rux prompt (`>_`, as in `icon.svg`) in the theme's accent on its background, so they follow the [theme](theming.md). An installed icon only changes when the OS refreshes it.
- **Service worker** (`/sw.js`, from `web/public/sw.js`, built into the /next app and registered by it for the whole origin): it caches the /next page and its hashed assets (and the fonts), so the app opens offline or on a bad network. The API and the event streams (`/api/…`) always go to the network and are never cached. The page is fetched fresh when the network answers within 4 seconds, otherwise from the cache; an asset (its name has its hash) comes from the cache first. `rux serve` stamps the worker with a hash of the embedded app, so each build installs a new worker with a new cache. The dev server (`npm run dev`) doesn't register it.
- **iOS:** the /next page has `apple-mobile-web-app-capable`, a `black-translucent` status bar, the title `rux` and the `apple-touch-icon`.

## The VAPID key and devices

| Path | Holds |
| --- | --- |
| `~/.rux/push/vapid.json` (0600) | the authority's VAPID key pair (ECDSA P-256), made the first time it's needed |
| `~/.rux/push/devices.json` (0600) | the devices: endpoint, keys, label, user agent, choices, last delivery; and the threads you opened |

The key is the authority's own, like its quorum credentials in `quorum.json`, not a user secret, so it stays in the data dir rather than in rix. Deleting `vapid.json` makes a new key, and every device has to turn notifications on again.

A device is dropped when its push service answers 404 or 410 (the subscription is gone), except in the first minute after it subscribes: a push service can say "gone" about a subscription made seconds ago (FCM has), so the device is kept with the error marked ("just subscribed: trying again") and the push is retried once about 10 seconds later. A second "gone" drops it. It is also dropped when every push to it has failed for 7 days (`failing_since`; a delivery in between starts the clock again). Until then the device stays, with its last error and how long it has been failing shown under it.

**The contact.** Every push is signed with a contact for whoever runs the sender (the VAPID JWT's `sub`): Apple's push service expects a `mailto:` address. It's an authority setting, `push_contact` in `~/.rux/authority.json`, set with `rux authority push contact mailto:you@example.com` (or an `https:` URL; `--reset` goes back to the default), in the notification setup's **Contact for push services**, or `PUT /api/push/contact`. A bare address gets the `mailto:`. Unset, it's `https://github.com/rex-agents/r-x`. A change applies to the next push.

**Sending.** Each notification is encrypted for its device with RFC 8291 (`aes128gcm`) and signed with an RFC 8292 VAPID JWT, using Go's standard library only (`internal/webpush`: crypto/ecdh, crypto/hkdf, AES-GCM, ECDSA). The code is small, it's tested against the RFC 8291 example vector, and it doesn't add a dependency. `Urgency` is `high` with a 24h `TTL` for needs input and errors, and `normal` with a 4h `TTL` for finished.

## API

| Request | Does |
| --- | --- |
| `GET /api/push/key` | `{"public_key"}`: the applicationServerKey |
| `POST /api/push/subscribe` | `PushSubscription.toJSON()` plus `label`, `user_agent`, `prefs`: register (or update) this device. The endpoint must be an `https` URL on port 443 of a browser push service (FCM, Mozilla autopush, Apple web push or WNS); anything else is 400 |
| `DELETE /api/push/subscribe` | `{"endpoint"}`: unregister it |
| `GET /api/push/devices[?endpoint=E]` | the devices (never their endpoints or keys); `this` marks E's |
| `PATCH /api/push/devices/{id}` | `{"label"?, "prefs"?: {"input","finished","errors","projects"}}` |
| `DELETE /api/push/devices/{id}` | revoke |
| `POST /api/push/test` | `{"id"?}`: a test notification now, to one device or all; the result per device |
| `POST /api/push/viewing` | `{"view","endpoint","route","thread","project","lead","visible"}`: a conversation a tab shows. `route` is its notification address (`/next/?thread=ID`, `/next/?lead=1`; a classic page's `#/…` route works too). `view` names the report (the /next app sends one per conversation: tab and thread), or else `endpoint` its device; a report with neither isn't kept. `project` and `lead` are optional: the authority reads them from the thread when they're missing |
| `GET /api/push/contact`, `PUT /api/push/contact` | `{"contact","default"}`; PUT `{"contact"}` sets it (`""`: the default), 400 for anything but `mailto:ADDRESS` or an `https:` URL |

The Go types are in `internal/rux/authapi/push.go`. From a terminal:

| Command | Does |
| --- | --- |
| `rux authority push devices [--json]` | the registered devices, their choices and last delivery |
| `rux authority push test [DEVICE]` | send a test notification to one device (id, id prefix or label) or all |
| `rux authority push revoke DEVICE` | stop notifying a device |
| `rux authority push contact [CONTACT\|--reset]` | show or set the contact push services see |

## Troubleshooting

- **"This page is plain http"**: open the `https://….ts.net` URL from `tailscale serve`, not the LAN address.
- **No "Turn on" button on iPhone**: open rux from the home screen icon, not from Safari.
- **Blocked**: allow notifications in the site settings (iOS: Settings → General → Notifications → rux).
- **Nothing arrives**: run `rux authority push test`; a device's last error shows the push service's answer. Apple's and Google's push services must be reachable from the authority's machine.
- **Focus modes** on iOS and Do Not Disturb hold notifications back. Needs input and errors are sent as urgent, but the OS decides.
