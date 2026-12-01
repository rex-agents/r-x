---
sidebar:
  order: 10
---

# iOS simulators: `rux sim`

> **Status:** built and tested against a fake helper (`internal/sim/simdfake`), not yet against the real
> `rox-simd` on a Mac. The helper itself (branch `feat/rox-simd`) passes its own acceptance run in a
> `macos:xcode` guest; the two haven't been run together.

In a macOS guest with Xcode (runtime `macos:xcode`), an agent drives the iOS simulators with `rux sim`. It talks
to `rox-simd`, a helper that runs in the guest as the logged-in user (see the
[spec](../research/rox-simd-spec.md)), over its Unix socket `~/.rox-simd/sock`. To let people try the app on the
simulator and leave notes, the agent runs [`rux review --sim`](review.md#ios-simulator-reviews).

**Two ways to get a simulator:**

| | a `macos:xcode` guest | the [`ios-sim` action](actions.md#ios-sim) |
|---|---|---|
| the thread runs in | a macOS VM with Xcode | any guest, even a Linux container |
| the simulator runs in | the guest, sandboxed by the VM | your Mac, as your user, outside any sandbox |
| `rux sim` (tap, snapshot, …) | yes | no: the agent rebuilds and relaunches with `rux action ios-sim --source .` |
| reviews | `rux review --sim` | started by the action |
| needs | the `macos:xcode` runtime | Xcode on the Mac, enabling the action |

The action is for when you don't want a macOS VM per thread. The build is sandboxed, but the app then runs on your
Mac, so only enable it for code you trust.

## Reading the screen and acting on it

```
$ rux sim launch Settings
launched Settings
$ rux sim snapshot
Settings (com.apple.Preferences), screen 1206x2622 px
@e1 heading "Settings" (at 48,300 1110x110)
@e2 searchfield "Search" (at 48,460 1110x110)
  @e3 cell "Wi-Fi" value="On" (at 48,640 1110x132)
  @e4 cell "General" (at 48,920 1110x132)
$ rux sim tap @e4 -s
tapped @e4 cell "General", at 603,986
since the last snapshot: 3 new, 4 gone, 0 changed
+ @e6 button "Settings" (at 24,170 300x100)
…
```

- `snapshot` lists the frontmost app's accessibility elements, indented by depth, with a ref for each one an
  agent might use: anything interactive, or anything with a label, value or id. `-i` asks the helper for
  interactive elements only. `--json` gives elements, refs and the diff as JSON.
- **Refs are stable.** An element keeps its ref while it stays on screen (same role, identifier and label;
  the nearest one if there are several), and a ref is never reused on the same device. So `tap @e4` after
  General has gone fails with "isn't on screen in the last snapshot" instead of tapping whatever replaced it.
- **Diffs.** Each snapshot is compared with the device's last one: new (`+`), gone (`-`) and changed (`~`:
  value, enabled, selected, or moved). `--diff` prints only that. `-s` on `tap`, `swipe`, `key`, `text`,
  `button`, `launch` and `openurl` snapshots afterwards and prints the diff, so one command shows what an
  action did. When the app changes, the full list is printed again.
- Refs are kept per device in `~/.rux/sim/UDID.json`.

Coordinates are **screen pixels of the current orientation**, the same as screenshots and the review page.

## Commands

| Command | |
|---|---|
| `devices [--json]` | Simulators: name, runtime, state, screen size and scale, udid. |
| `boot [DEVICE] [--timeout S]` | Boots and waits until it's usable (default 180 s; about 30 s is normal). Prints progress. |
| `shutdown [DEVICE]` | |
| `install PATH.app` | Installs an app build. |
| `launch BUNDLE\|NAME` | Brings an app to the front; says so if it stayed in the background. |
| `terminate BUNDLE` | |
| `openurl URL` | A deep link, or a page in Safari. |
| `apps [--json]` | Installed apps, the user's first. |
| `screenshot [-o FILE] [--jpeg] [-c CAPTION] [--no-share]` | The screen, shared in the thread like `rux share`. |
| `snapshot [-i] [--diff] [--json]` | The screen as text (above). |
| `tap X Y \| @REF [--long [S]]` | A tap, or a press held for S seconds (default 1). |
| `swipe X1 Y1 X2 Y2 [--seconds S]` | A straight swipe (default 0.3 s). |
| `swipe up\|down\|left\|right [@REF]` | Scrolls the screen, or inside an element: the finger moves that way. |
| `key NAME` | `enter`, `escape`, `backspace`, `tab`, `space`, arrows, `home`, `end`, `pageup`, `pagedown`, `f1`–`f12`, or one character; with modifiers as `cmd+shift+z`. |
| `text STRING` | Types it on a US layout. If any character can't be typed, nothing is. |
| `button home\|lock\|side\|siri\|volumeup\|volumedown` | |
| `doctor` | Is this a macOS guest with Xcode, is `rox-simd` installed and running, and its `rox-simd check` (or the running helper's `check`). |

`-d, --device DEVICE` picks a simulator by name or udid (also `$RUX_SIM_DEVICE`). Without it, rux uses the
booted one, and asks when none or several are booted.

## Errors

The helper's error codes become messages that say what to do:

| Code | rux sim says |
|---|---|
| `not_found` | not found: the helper's message (it names `rux sim devices` or `rux sim apps`) |
| `not_booted` | the simulator isn't booted, and the `rux sim boot` command to run |
| `booting` | still booting; `rux sim boot` waits until it's ready |
| `unsupported` | this Xcode doesn't support that in rox-simd, naming the missing API; see `rux sim doctor` |
| `bad_request` | rox-simd refused the request: why (for example the characters `text` can't type) |
| `timeout`, `internal` | timed out / rox-simd failed, with its message |

Without the helper (no socket), every command says that `rux sim` needs a `macos:xcode` guest and points at
`rux sim doctor`. If the thread has an `ios-sim` review running on the Mac, it says so instead and gives the review's link.

## Protocol notes

`rux sim` and the review host follow the spec's "Wire details" section as `rox-simd` implements it (branch
`feat/rox-simd`): `devices` with top-level `w`/`h`/`scale`; `key` by `name` (a single character counts) or
`usage`; `apps` with `type`; `hello`/`size` with `w`/`h` (screen pixels, the input space) and
`frame_w`/`frame_h` (the encoded size); WebSocket ops with an `id` answered by `{"type":"result"}` or
`{"type":"error","id"}`. Device sizes are also read as `size: {w, h}`, as the first version of the spec allowed.

## Trying it without a Mac

`internal/sim/simdfake` is a fake `rox-simd`: the socket, `GET /devices`, screenshots and the WebSocket stream,
with a home screen and a few Settings pages drawn in Go that respond to taps, typing and the home button. The
tests run `rux sim` and the review page against it. `go run ./cmd/review-poc --sim` serves the review page in
front of it on `127.0.0.1:7788`.

The helper runs as the LaunchAgent `io.rox.simd`. When `rux sim doctor` can't reach it:
`launchctl print gui/$(id -u)/io.rox.simd` shows its state, and `launchctl kickstart -k gui/$(id -u)/io.rox.simd`
restarts it. It needs the guest's GUI session (autologin).
