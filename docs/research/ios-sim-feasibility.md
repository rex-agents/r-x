# iOS Simulator feasibility in a rox macOS guest (phase 3)

Date: 2026-11-30. Branch: `spike/ios-sim-feasibility` (from `feat/review-host`).
Context: phase 3 of [leaf-and-review-host.md](leaf-and-review-host.md#5-phased-plan), the go/no-go gate for phase 4
(`rox-simd`, see [rox-simd-spec.md](rox-simd-spec.md)). leaf's code was not read; the "leaf for comparison" step was
skipped on purpose (clean room).

Two runs went into this doc. The first was a plain macOS guest with no Xcode (§1). It checked the session, display
and Metal. The second was a rux `macos:xcode` guest (§2), built from the Xcode template, where the simulator itself
was booted, captured, streamed and driven. All commands in both runs ran inside the guest, from the rux thread's
shell, with nobody looking at the VM.

## TL;DR

- **Verdict: GO for phase 4 in Tart guests.** In a `tart run --no-graphics` macOS guest on the Apple Paravirtual
  GPU (Metal `mac2` only), an iPhone 17 simulator (iOS 27.2) boots, renders the real home screen, runs Safari with
  network access, streams at 30 and 60 fps, and takes taps and swipes. rox doesn't need to drop `--no-graphics`.
- **Key numbers** (4 vCPU / 8 GiB guest):

  | What | Result | Phase 4 bar |
  |---|---|---|
  | Cold boot of a never-booted device | **44 s** (`boot` 1 s + `bootstatus -b` 43 s, 37 s of it data migration) | < 2 min ✅ |
  | Warm boot (shutdown, boot again) | **13 s** (`boot` 0.7 s + `bootstatus` 12 s); fully painted a few seconds later | |
  | Home screen renders | yes, real wallpaper, icons and widgets, not black | ✅ |
  | `simctl io screenshot` latency (settled, 20 runs) | JPEG **median 362–374 ms** (min 345, max 1385); PNG median 425 ms | < 300 ms ❌ (still a fallback) |
  | Idle CPU, booted, settled | **~0.5–0.8 core** of 4 (mostly `diagnosticd`, `apsd`) | |
  | `idb video-stream --format mjpeg --fps 30` | **30.0 fps**, 0 dropped, 2.5–2.8 MB/s, +0.3–0.4 core over idle | ≥ 15 fps at < 1.5 cores ✅ |
  | `idb video-stream --format mjpeg --fps 60` | **59 fps**, 0 dropped, 5.6 MB/s | |
  | `idb video-stream --format h264 --fps 30` | **30 fps** (companion count), 0.4 MB/s | |
  | `simctl io recordVideo --codec=h264` | **11.4 fps** average while **pegging all 4 vCPUs** | not usable |
  | `idb ui tap` / `ui swipe` | work (HID); a tap opened Settings, a swipe scrolled it | ✅ |
  | `idb ui describe-all` | 16 elements in Settings, ~270 ms in the companion | ✅ (see caveat) |

- **Watch-outs for phase 4** (none of them blocks it):
  1. **The first minute after a cold boot saturates the guest.** Load average 182, 4% idle, 587 MB free RAM while
     iOS's first-boot daemons run. Screenshots then took a median of 1065 ms (PNG). It settled within ~4 minutes.
  2. **`bootstatus` finishing doesn't mean the screen is painted.** 3 s after a warm boot the wallpaper was black and
     the icons were grey placeholders. Wait for a settled frame, not just `bootstatus`.
  3. **idb's companion leaks streams.** Killing the `idb video-stream` client, or sending it SIGINT, doesn't stop the
     stream inside `idb_companion`. Four abandoned streams kept encoding (~0.3 core each) until the companion was
     killed. rox-simd's own streamer must stop encoding when its last viewer goes.
  4. **8 GiB is tight.** With one booted iPhone, `PhysMem` showed 130–590 MB unused and about 1 GB compressed.
     rux's `xcodeResources` asks for 6 vCPU / 12G, and this guest got 4 / 8 GiB (a smaller host, so it fell back).
  5. `simctl io screenshot` costs ~90 ms of process start (xcrun/simctl) plus ~270 ms of capture and encode at
     1206×2622. It's fine for stills, too slow for live view. Live view needs a long-lived capture (as idb does).

## 1. First run: plain macOS guest (no Xcode)

| Check | Command | Result |
|---|---|---|
| macOS | `sw_vers` | macOS **26.6.2** (25G83), arm64 |
| Resources | `sysctl -n hw.ncpu hw.memsize`, `df -h /` | 4 vCPU, 8 GiB RAM, 46 GiB disk (16 GiB free) |
| How it was started | `internal/rox/backend.go:373` (`runVM`) | `tart run --no-graphics --no-clipboard <name>`, the same for every Tart guest and template (from the code; the host's process list can't be seen from inside the guest) |
| GUI session | `launchctl print gui/501` | `type = login`, `session = Aqua`, `creator = loginwindow[161]` |
| Autologin | `defaults read /Library/Preferences/com.apple.loginwindow autoLoginUser` | `admin` (set by `rox template macos`) |
| Display | `CGGetActiveDisplayList`, `CGMainDisplayID` (Swift probe) | 1 active display, 1024×768 points |
| Metal | `MTLCreateSystemDefaultDevice()` | `Apple Paravirtual device`, `mac2` only |
| Desktop screenshot latency | 20× `screencapture -x -t jpg` | median 75 ms (min 73, max 191) |
| Xcode | `xcode-select -p` | `/Library/Developer/CommandLineTools`; no `simctl` |

## 2. Second run: `macos:xcode` guest

### 2.1 The guest

| Check | Command | Result |
|---|---|---|
| macOS | `sw_vers` | macOS **26.6.2** (25G83) |
| Xcode | `xcode-select -p`; `xcodebuild -version` | `/Applications/Xcode_27.2.app/Contents/Developer`; **Xcode 27.2** (27B52) |
| Runtimes | `xcrun simctl list runtimes` | iOS 27.2 (24B8117), iOS 27.2 iPhone19-4 variant (24B91016s), tvOS 27.2, watchOS 27.2, visionOS 27.2 |
| Devices | `xcrun simctl list devices available` | preinstalled: iPhone 18 Pro, 18 Pro Max, 17e, Air, 17, iPads, iPhone Duo, TVs, Watches, Vision Pro, all Shutdown |
| CPU / RAM | `sysctl -n machdep.cpu.brand_string hw.ncpu hw.memsize` | Apple M5 (Virtual), **4** vCPU, **8 GiB** |
| Disk | `df -h /` | 130 GiB, 12 GiB used, 52 GiB free (49 after the tests; the booted device's data dir is 2.2 GB) |
| GUI session | `launchctl print gui/$(id -u) \| head` | `type = login`, `session = Aqua`, `creator = loginwindow[193]`, 151 active services |
| Logins | `who` | `admin console`, `admin ttys000` |
| WindowServer | `pgrep -lf WindowServer` | `WindowServer -daemon` |
| Metal | Swift probe (below) | **`Apple Paravirtual device`**: `mac2` true; `apple7`, `apple8`, `apple9`, `metal3` false |
| Display | Swift probe | 1 display, 1024×768 |

```swift
let d = MTLCreateSystemDefaultDevice()
print("metal:", d?.name ?? "NONE")       // metal: Apple Paravirtual device
for (n, f) in [("apple7", MTLGPUFamily.apple7), ("apple8", .apple8), ("apple9", .apple9), ("mac2", .mac2), ("metal3", .metal3)] {
    print(n, d!.supportsFamily(f))       // false false false true false
}
```

Every `simctl io` and idb call in the guest also prints `IOServiceMatchingfailed for: AppleM2ScalerParavirtDriver`
to stderr. That's the hardware scaler, which the paravirtual GPU doesn't have. It's harmless: screenshots and streams
still come out at full size.

### 2.2 Boot

```text
$ U=FEA761A5-CDF7-4648-80D8-637F2B2BEFAE      # iPhone 17, iOS 27.2, never booted
$ time xcrun simctl boot $U                   # 0.953 s
$ time xcrun simctl bootstatus $U -b          # 43.1 s
        Migration Elapsed:00:37 seconds
[...] Status=4294967295, isTerminal=YES, Elapsed=00:43.
        Finished
```

The first `simctl io screenshot` (1.5 s, 1206×2622 PNG, 3.4 MB) showed the real home screen: wallpaper, icons, dock,
status bar. The two widgets were still blank white. Shared in the thread as `home.png`.

**Right after the cold boot** the guest was saturated for about a minute: `top` showed load average 182, 3.8% idle,
`PhysMem: 7591M used … 587M unused`, led by `diagnosticd` (35%), `amsengagementd` (24%), `nsurlsessiond`,
`addressbooksyncd`, `ReportCrash`, `healthappd`. The load average fell to ~5 within 4 minutes.

**Warm boot** (`simctl shutdown` 1.3 s, then `boot` 0.66 s, `bootstatus -b` **12.1 s**). A screenshot 3 s later showed
a black wallpaper and grey placeholder icons with the widgets drawn. About 30 s later it was complete. Both shared as
`warms.jpg` and `warm2s.jpg`.

### 2.3 Screenshot latency

20 runs each, wall time per `simctl io <udid> screenshot --type=T file` (measured with `perl -MTime::HiRes`):

| When | Format | min | median | max |
|---|---|---|---|---|
| ~1 min after cold boot (guest saturated) | PNG | 520 ms | 1065 ms | 2185 ms |
| | JPEG | 429 ms | 505 ms | 1013 ms |
| settled (~8 min after boot) | PNG (3.6 MB) | 401 ms | 425 ms | 867 ms |
| | JPEG (0.6 MB) | 345 ms | 374 ms | 1385 ms |
| settled, `simctl` called directly (no `xcrun`) | JPEG | 350 ms | 362 ms | 1385 ms |

`simctl help` alone takes 90 ms, so about a quarter of each call is process start.

### 2.4 Idle CPU (booted, settled, nothing streaming)

`top -l 11 -s 2 -n 0`, averaged over 10 samples: user 7.7%, sys 7.8%, **idle 84.5%** of 4 vCPU (≈ 0.6 core). Later
baselines measured 0.53 and 0.80 core. The top processes were the simulator's `diagnosticd` (15–28%) and `apsd`
(8–16%). Once, the guest's own Spotlight (`spotlightknowledged`, 164%) indexed for a while after brew installs and a
20 MB video file were written.

### 2.5 Safari

```text
$ time xcrun simctl launch $U com.apple.mobilesafari    # com.apple.mobilesafari: 3586   0.96 s
$ time xcrun simctl openurl $U https://example.com      # 5.2 s
```

The screenshot 8 s later showed example.com fully loaded, so the simulator's network works through the guest. Shared
as `safari.png`.

### 2.6 idb

Install took about 15 s: `brew tap facebook/fb` + `brew install facebook/fb/idb-companion pipx` (11 s; companion
1.7.8, 117 MB) + `pipx install fb-idb` (4.6 s; client 1.7.7, Python 3.15). Flags were checked with `--help` first:

- `idb video-stream [--fps FPS] [--format {h264,rbga,mjpeg,minicap}] [--compression-quality Q] [--scale-factor S] [--udid UDID] [output_file]`
  writes to stdout when there's no file. Without `--fps`, the rate is "dynamic".
- `idb_companion --udid UDID` serves gRPC on 10882; `idb connect localhost 10882`.
- `idb ui` has `describe-all, describe-point, describe, wait, quiet, scroll, set-value, drag-and-drop, tap, multi-tap, pinch, button, remote, text, key, key-sequence, swipe, rotate, shake`.

**Streaming.** Each run started a **fresh `idb_companion`** (see the leak below). It streamed for 3 s, then sampled
for 20 s while `top` sampled host CPU. "Motion" means a loop of `idb ui swipe 200 700 200 200 --duration 0.3` and
back, scrolling Settings. Frames were counted in the output (JPEG SOI markers, or H.264 slice NALs) and cross-checked
against the companion's own `Video stats` log line.

| Run | fps (client count) | Companion log | Bytes | Host CPU |
|---|---|---|---|---|
| baseline, no stream | | | | 0.53 core |
| motion only (swipe loop, no stream) | | | | 1.25 cores |
| mjpeg, `--fps 30`, static screen | **30.0** | 30.1 fps, 2.47 ms/frame encode, 0 dropped | 2.49 MB/s | 0.94 core |
| mjpeg, `--fps 30`, motion | **30.0** | 30.1 fps, 1.95 ms/frame, 0 dropped | 2.83 MB/s | 1.13 cores |
| h264, `--fps 30`, motion | 33.2 (counts slices) | **30.1 fps**, 2.38 ms/frame, 0 dropped | 0.40 MB/s | 1.10 cores |
| mjpeg, `--fps 60`, motion | **59.0** | 59.2 fps, 2.95 ms/frame, 0 dropped | 5.57 MB/s | 1.23 cores |

So a stream costs about **0.3–0.4 core** over idle on a static screen. With motion, the swipe driver (a Python
process per swipe, about 0.7 core) dominates, and the stream's own share sits inside the noise. Frames are full size
(1206×2622) and real. In the 30 fps motion run, 560 of 705 frames were distinct, and a mid-scroll frame showed
Settings scrolling with its scroll indicator (shared as `midswipes.jpg`). On a static screen, 710 frames had 2
distinct images: idb repeats the last frame to hold the requested rate. The companion also logs a few "torn" frames
(~4%) per stream.

**The leak.** In a first pass, each client was stopped with `kill`, then with `kill -INT`. The companion log kept
printing `Video stats` for every earlier stream (four at once, 29.9/59.5 fps each). `VTEncoderXPCService` and the
companion used ~0.5 core between them with no client attached, until `pkill idb_companion`. Those first-pass CPU
numbers are discarded; the table above is from the per-run fresh-companion pass.

**Input and accessibility.**

```text
$ idb ui button --udid $U HOME
$ time idb ui tap --udid $U 340 424      # 0.35 s; points (screen is 402×874 pt); Settings icon
$ idb ui describe-all --udid $U          # 16 elements: Application 'Settings', Heading 'Settings', Buttons 'General', 'Accessibility', …
$ idb ui swipe --udid $U 200 700 200 200 --duration 0.3   # Settings scrolled to Screen Time … Developer
```

Settings took 3–8 s to paint after the tap: the first screenshot 3 s later was white, the next one was drawn (shared
as `tap2s.jpg`). `describe-all` first failed with `The simulator's accessibility service named no frontmost
application`. That was with Safari in front, right after an `openurl`. On the home screen it returned only the status
bar (5 elements), and in Settings it returned all 16. The companion reported `accessibility_info succeeded in 270ms`
(`ax_element_count=5` on the home screen). **Unverified:** whether the Safari failure was timing or something about
Safari's web content. rox-simd should retry, and say so, when the frontmost app is missing.

### 2.7 `simctl io recordVideo` (fallback)

`recordVideo [--codec=h264|hevc] [--display=] [--mask=] [--force] <file or url>`. It writes `Recording started` to
stderr and stops on SIGINT. With `--codec=h264` and the swipe loop running, it **pegged the guest at 100% of 4 vCPU**.
Its file (stopped late, after 126.5 s: the first SIGINT went to the `xcrun` wrapper's job, not `simctl`) averaged
**11.4 fps** at 1206×2622 (`AVURLAsset` `nominalFrameRate`), 20 MB. There's no hardware encoder here (the paravirtual
GPU has no scaler and no media engine), so this path encodes in software at full resolution. `recordVideo -` to
stdout **wasn't tested**: the check ran without `timeout` (not on macOS by default) and wrote 0 bytes before it was
stopped. **Not usable for live view in a guest.** idb's mjpeg/h264 path reached 30 fps at ~2–3 ms/frame, so its
capture path isn't the bottleneck.

## 3. Go/no-go for phase 4

**GO.** Every phase 4 pass criterion holds except screenshot latency. That one was only a fallback bar: live view
comes from a long-lived capture (as `idb video-stream` shows: 30–60 fps, ~2–3 ms/frame encode, a few tenths of a
core). Tart guests are fine as rox-simd's home. The host-Mac fallback (rox-simd outside a guest) isn't needed.

What phase 4 should take from this:

- Use a long-lived framebuffer capture. Don't loop on `simctl io screenshot` (~360 ms each) or `recordVideo`
  (11 fps, all cores).
- Encode JPEG at a capped rate, or H.264. At 1206×2622, mjpeg at 30 fps is ~2.5–3 MB/s, H.264 ~0.4 MB/s. Scale
  down (idb's `--scale-factor` shows that's cheap) for mobile viewers.
- Stop capturing and encoding when the last viewer disconnects (the idb leak above).
- Report "booting" until a settled frame arrives, not just until `bootstatus` returns. Expect the first minute after
  a cold boot to be slow everywhere.
- Retry accessibility queries when there's no frontmost app.
- HID taps and swipes in points work through the same private frameworks idb uses, so the plan's input path holds.

## 4. rox/rux changes for Xcode guests: status on main

The first run listed five changes. As of `origin/main` at `ca4b274` (PR #27, `feat/macos-xcode-guests`):

| # | Change | Status |
|---|---|---|
| 1 | Several macOS templates in one config, each with its own host key | **Done** (`internal/rox/macos_templates.go`: `macos.templates.<name>.{base,host_key,xcode}`) |
| 2 | `rox template macos` doesn't take over `macos.image`; a `--default` flag | **Done** (`--default`, `--xcode`, `rox template ls`) |
| 3 | `macos:xcode` zone kind; rux passes `--image` and sizes; caps check | **Done** (`internal/rux/caps.go` `withXcode`, `xcode.go` `xcodeResources` 6 vCPU / 12G or 8G, `runnerPreflight` runs `xcrun simctl help`; the template check runs `xcodebuild -version` and `simctl`) |
| 4 | Clone size note per base; disk check before `tart clone` | **Half done.** The note is there (`macosCloneSize`: "far more than the 30 GB base image… Check the Mac's free disk space first"). There's no actual free-space check. |
| 5 | Pre-boot one iPhone in the template so the first boot is warm | **Open.** Now measured: 44 s cold (37 s data migration) vs 13 s warm, plus a minute of saturated CPU after a cold boot. Worth doing in `rox template macos --xcode`: `simctl boot` the default iPhone, `bootstatus -b`, wait for things to settle, `shutdown`. Unverified whether the migration state survives `tart clone`. It should, since it's on the device's disk. |

New, from this run:

6. **Memory.** 8 GiB with one booted iPhone leaves 130–590 MB free. `xcodeResources`' 12G default is right. On
   small hosts that fall back to 8G, expect swapping when Xcode builds run next to the simulator.
7. **Optional: quiet the guest.** The first minute after boot is spent in iOS daemons that a review host doesn't need
   (`diagnosticd`, `apsd`, `amsengagementd`, `healthappd`). This is a rox-simd concern (simulator preferences), not
   a template one. Unverified which of them can be turned off.

No Go code was changed in this spike: items 4–5 change the template flow, and they can't be tested against real
Tart from inside a guest (`kern.hv_support: 0`).
