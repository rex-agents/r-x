# rox-simd: functional specification (clean room)

Status: spec for phase 4 of the review-host work (docs/research). Date: 2026-11-30. This file is self-contained: give
the implementer this file only.

## Rules for the implementer

- **Clean room.** Do not fetch, read or search the code of `DeepanshuMishraa/leaf`, its skills, its issues, or its
  release binaries. Do not read `docs/research/leaf-and-review-host.md`, which describes leaf's internals.
- **Allowed sources:**
  - Apple's documentation, `xcrun simctl help` and its subcommands' help;
  - headers and symbols you inspect yourself on your own Mac (`nm`, `otool`, class-dump of Xcode's frameworks);
  - Apple developer forum posts and general public articles.
- **Other projects.** If you consult facebook/idb (FBSimulatorControl, MIT) or WebDriverAgent (BSD), say so in your
  thread. Copy nothing without keeping their license notice in `THIRD_PARTY.md`.
- **Record.** Keep a short log in your thread of where each non-obvious technique came from.

This document says *what* the helper must do. How it does it is up to you.

## Purpose

`rox-simd` runs inside a macOS rox guest that has Xcode, as the logged-in user. It lets three clients use iOS
simulators on that guest:

1. **Agents**, through `rux sim …` commands: read the screen as text, tap, type, take screenshots.
2. **The review host** (`internal/review`): a live view of the screen in a web browser, with touch input, and
   annotations taken on top of it.
3. **The developer**, through the same browser view.

## Constraints

- macOS 14+ guest, with the Xcode version the image ships plus the next major version (beta). It must detect
  unsupported Xcode builds and say so; it must never crash.
- **No Screen Recording or Accessibility (TCC) permission prompts.** The guest is a VM that nobody clicks in.
- **Simulator.app must not need to be open**, and the helper must work over SSH (with the user's GUI session
  present via autologin). If a GUI session turns out to be required, say so clearly in errors and docs.
- Only public `xcrun simctl` is used for lifecycle: list, boot, shutdown, install, launch, terminate, openurl,
  screenshot. Private Apple frameworks may be used for frames, input and the accessibility tree. Every private
  class, method or symbol is looked up at run time and checked before use; a missing one turns into a
  `unsupported` error that names it, never a crash.
- Written in Swift (or Objective-C where needed), built with `xcrun swiftc` from the r-x repo by a Makefile target,
  and shipped in the Xcode guest image, not in `rux`. One binary, no other runtime dependencies.
- Listens only on `127.0.0.1` (TCP for the web) and a Unix socket at `~/.rox-simd/sock` (mode 0600) for the CLI.
  HTTP and WebSocket requests need the launch token its launcher writes to `~/.rox-simd/token` (mode 0600) at each
  start, as `Authorization: Bearer TOKEN`, a loopback `Host` and no foreign `Origin`. The review host adds the
  token server-side; the socket needs none.

## Device lifecycle

| Command / request | Behaviour |
|---|---|
| `devices` | JSON list: udid, name, runtime (e.g. `iOS 26.1`), state, screen size in pixels and scale. iPhones and iPads only. |
| `boot {udid | name}` | Boots if needed and waits until the device is fully usable, not just "Booted". Times out with a clear message (default 180 s). Idempotent. |
| `shutdown {udid}` | |
| `install {udid, path}` / `launch {udid, bundle | name}` / `terminate` / `openurl` | `launch` returns once the app is frontmost, or reports that it started in the background. |
| `apps {udid}` | Installed apps, user apps first: bundle id, name. |

## Frames

- **Stream.** On request, a stream of the device's screen at native resolution, or scaled down to a requested
  maximum width.
- **Encoding.** Phase A: JPEG (quality 0–100, default 70). Phase B: H.264 Annex B (baseline or main profile) with a
  keyframe on request.
- **Latency.** Frames are produced when the screen changes, up to a cap (default 30 fps, configurable 1–60). There
  should be no steady frame rate when the screen is still: one frame on connect, then only changes.
- **Targets on an M-series host, measured inside the VM:** less than 100 ms glass-to-browser on the tailnet at
  30 fps, and less than 25 % of one core for JPEG at 1 fps when idle.
- **Orientation and size.** A change of orientation or screen size (rotation, different device) is announced
  before the first frame of the new size.
- **Several viewers** may watch one device. Encoding is shared. A slow viewer drops frames rather than delaying the
  others: keep the newest frame only.

## Input

All coordinates are in **screen pixels of the current orientation**, the same space as frames and screenshots.

| Input | Notes |
|---|---|
| touch down / move / up | Single touch is required. Two-finger touch is phase B. Moves are coalesced to at most 1 per 8 ms. |
| tap {x, y} | down, then up after 50 ms |
| swipe {x1, y1, x2, y2, seconds} | Linear, about 60 steps per second. The same start and end point is a long press. |
| key {usage or name, modifiers} | Names: enter, escape, backspace, tab, space, arrows, home, end, pageup, pagedown, f1–f12. Modifiers: cmd, shift, ctrl, alt. |
| text {string} | Typed as key events for a US layout. Characters that can't be typed return an error naming them; nothing is typed. |
| button {home, lock, side, siri, volumeup, volumedown} | |

## Screen as text (for agents)

`snapshot {udid, interactive_only?}` returns the frontmost app's accessibility elements on screen. Each element has:

- `role`: button, textfield, checkbox, slider, link, text, heading, image, group, cell, …
- `label`, `value`, `identifier` (the developer's accessibility id), `enabled`, `selected`;
- `frame` in screen pixels;
- `depth` (nesting).

It also returns the frontmost app's bundle id and name. It must:

- **wait for the screen to settle**: no changes for 300 ms, up to 1.5 s;
- take under 1.5 s for a typical screen;
- work for any app without changes to the app.

`rux sim` (in Go, in the r-x repo, not part of this helper) assigns refs (`@e1`) and diffs. The helper only returns
elements.

## Screenshots

`screenshot {udid, format png|jpeg}` returns the current screen as a file path. It may use `simctl io screenshot`. It
must match the frame coordinate space.

## Protocols

### Unix socket (CLI, agents)

JSON lines: one request object in, one response object out. The connection may stay open for more.

```json
{"id":1,"op":"tap","udid":"…","x":600,"y":1400}
{"id":1,"ok":true}
{"id":2,"op":"snapshot","udid":"…","interactive_only":true}
{"id":2,"ok":true,"app":{"bundle":"com.apple.Preferences","name":"Settings"},"size":{"w":1206,"h":2622},"elements":[…]}
{"id":3,"op":"boot","udid":"nope"}
{"id":3,"ok":false,"error":{"code":"not_found","message":"No simulator with udid nope. `rux sim devices` lists them."}}
```

Error codes are `not_found`, `not_booted`, `booting`, `unsupported` (the message names the missing private API and
the Xcode version), `bad_request`, `timeout` and `internal`.

### WebSocket (`ws://127.0.0.1:PORT/devices/{udid}/stream?format=jpeg&max_width=1200&fps=30`)

- **Server → client, text:**
  - `{"type":"hello","w":1206,"h":2622,"scale":3,"orientation":"portrait","format":"jpeg"}`
  - `{"type":"size",…}` on a change
  - `{"type":"error",…}`
- **Server → client, binary:**
  - a frame: one byte of type (`1` = JPEG, `2` = H.264 access unit), 8 bytes of big-endian timestamp in µs, then the
    payload.
- **Client → server, text** (same ops as the socket, without `udid`):
  - `{"op":"touch","phase":"down","x":…,"y":…}`
  - `{"op":"key",…}`
  - `{"op":"keyframe"}`
- `GET /devices` and `GET /devices/{udid}/screenshot` over plain HTTP on the same port.

### Wire details (fixed by the implementation, 2026-11-30)

These are the field names and shapes the spec above left open, as `tools/rox-simd` implements them. Every response
is `{"id":…,"ok":true,…fields}` or `{"id":…,"ok":false,"error":{"code","message"}}`. Optional fields that would
be empty are left out, not sent as `null`.

| Op | Request fields | Response fields |
|---|---|---|
| `devices` | | `devices: [{udid, name, runtime ("iOS 27.2"), state (simctl's: "Booted", "Shutdown", …), w, h, scale}]`. `w`/`h` are the device type's portrait pixels. |
| `boot` | `udid` (or a device name in `udid`), or `name`; `timeout` (s, default 180) | `udid, state: "Booted", settled, elapsed_ms` |
| `shutdown` | `udid` | `udid, state: "Shutdown"` |
| `install` | `udid, path` | |
| `launch` | `udid`, `bundle` or `name` (display name, case-insensitive) | `bundle, pid, frontmost`, plus `note` when not frontmost after 10 s |
| `terminate` | `udid, bundle` | |
| `openurl` | `udid, url` | |
| `apps` | `udid` | `apps: [{bundle, name, type: "user" \| "system"}]`, user apps first |
| `touch` | `udid, phase: "down" \| "move" \| "up", x, y` | |
| `tap` | `udid, x, y` | |
| `swipe` | `udid, x1, y1, x2, y2, seconds` (default 0.3) | |
| `key` | `udid`; `usage` (HID keyboard page) or `name` (the names above, or a single character such as `"a"`); `modifiers`: a list (`["cmd","shift"]`) or a string (`"cmd+shift"`) | |
| `text` | `udid, text` (`string` is accepted too) | `typed` (characters) |
| `button` | `udid, button` (`name` is accepted too) | |
| `snapshot` | `udid, interactive_only` | `app: {bundle, name, pid}, size: {w, h}, orientation, settled, elapsed_ms, elements: [{role, label, value, identifier, enabled, selected, frame: {x, y, w, h}, depth}]`. The app element itself isn't in `elements`; its children have depth 0. |
| `screenshot` | `udid, format: "png" \| "jpeg"` | `path, format, w, h, bytes` |
| `check` | | `version, xcode, macos, developer_dir, gui_session, features: [{feature, ok, detail}]` |
| `version` | | `version` |

`orientation` is one of `portrait`, `portrait_upside_down`, `landscape_left`, `landscape_right`. Interactive roles
(for `interactive_only`) are button, textfield, checkbox, switch, slider, link, cell, tab, menuitem, stepper,
picker, segmented and key.

**WebSocket.**

- The query takes `format` (`jpeg`, `h264`), `max_width` (0 = native), `fps` (1–60, default 30) and `quality`
  (0–100, default 70).
- `hello` and `size` carry two sizes. `w`/`h` are the screen in pixels in the current orientation, which is the
  space for input coordinates. `frame_w`/`frame_h` are the encoded frames' size, after `max_width`. Both messages
  also carry `scale`, `orientation` and `format`.
- A frame's timestamp is its capture time, in µs since the Unix epoch.
- H.264 is Annex B, baseline, with SPS and PPS before every IDR. A new viewer gets an IDR. Odd frame sizes are
  trimmed to even.
- `keyframe` forces an IDR (H.264) or resends the newest frame (JPEG).
- A client message may carry an `id`. The reply is then `{"type":"result","id",…,"ok":true}`. Failures are
  `{"type":"error","code","message","id"?}`, whether or not there was an `id`.
- `GET /devices` returns the `devices` response. `GET /devices/{udid}/screenshot?format=png|jpeg` returns the
  image bytes. Its errors are the JSON error object, with HTTP 400, 401 (no or wrong token), 403 (Host or Origin), 404, 409 (`not_booted`, `booting`), 501
  (`unsupported`), 504 or 500.
- Extras: `GET /stats` lists the running encoders and `GET /check` returns the
  `check` report.

**Deviation: touch moves.** Moves are coalesced to at most one per ~17 ms, not 8 ms. SimulatorKit's own message
builder drops a drag event that comes less than 16 ms after the previous event. rox-simd keeps the newest pending
move and sends it when it can, so the last position is never lost.

## CLI (the helper binary)

```text
rox-simd serve [--listen 127.0.0.1:7790]     # socket + HTTP/WS; run by launchd as the GUI user
rox-simd check                               # probes every private API it needs; prints ok/unsupported per feature
rox-simd version
rox-simd call '{"op":…}'                      # one request over the socket (scripts, debugging)
rox-simd watch --udid U [--latency key|X,Y]   # a WebSocket client that reports fps, bytes/s and delay
```

`serve` also takes `--socket PATH`. `check` exits 0 when every feature is ok, and 2 when one is `unsupported`.

`rox-simd check` is what the image template runs, and what `rux sim doctor` shows.

## Tests and acceptance

- Unit tests for the protocol parsing and the US key map.
- Acceptance script (`scripts/simd-acceptance.sh`, run by hand on a Mac and inside a Tart Xcode VM):
  1. boot an iPhone, and wait;
  2. `snapshot` the home screen; it must list app icons as buttons;
  3. `launch` Settings, `tap` General by its frame center, and `snapshot`; "About" must be present;
  4. connect the WebSocket for 10 s while swiping, and record fps and bytes per second;
  5. `text` into Safari's address bar, then press enter;
  6. `shutdown`.
- Report: fps, latency (measured by tapping a stopwatch app and comparing timestamps), CPU, and the Xcode and macOS
  versions.

## Out of scope

Physical devices, Android, recording to files, audio, Apple Watch and Vision, and multiple simultaneous touch
pointers (phase B).
