# iOS Simulator feasibility in a rox macOS guest (phase 3)

Date: 2026-11-30. Branch: `spike/ios-sim-feasibility` (from `feat/review-host`).
Context: phase 3 of [leaf-and-review-host.md](leaf-and-review-host.md#5-phased-plan), the go/no-go gate for phase 4
(`rox-simd`, see [rox-simd-spec.md](rox-simd-spec.md)). leaf's code was not read; the "leaf for comparison" step was
skipped on purpose (clean room).

## TL;DR

- **Verdict: conditional GO.** Everything the simulator depends on and that we could check works in a stock rox
  macOS guest started with `tart run --no-graphics`. There is an autologin Aqua session, WindowServer runs, a
  virtual 1024×768 display (2048×1536 backing) renders, and Metal runs on the Apple Paravirtual GPU. So the
  `--no-graphics` worry from the plan doesn't hold: **rox doesn't need to drop `--no-graphics`.**
- **Not verified:** whether the simulator itself boots, renders and streams. The guest these tests ran in has no
  Xcode (Command Line Tools only), and it can't run Tart itself (`kern.hv_support: 0`, no nested virtualization), so
  no Xcode guest could be started from here. The last check has to run on the user's Mac (steps below), and phase 4
  stays blocked until it passes.
- **Blocker found in rox:** `rox template macos --name macos-xcode --base …` works with the flags that exist today,
  but it **takes over the `macos` section of the config**. It sets `macos.image` to the new template and overwrites
  the one pinned `macos.host_key` with the Xcode VM's key, so the existing `rox-macos` template probably can't be
  launched any more. rux can't pick a template either (`rox up macos` with no `--image`). Workaround and fixes are
  below.

## 1. What this guest is

All commands ran inside the guest over the rux thread's shell.

| Check | Command | Result |
|---|---|---|
| macOS | `sw_vers` | macOS **26.6.2** (25G83), arm64 |
| Resources | `sysctl -n hw.ncpu hw.memsize`, `df -h /` | 4 vCPU, 8 GiB RAM, 46 GiB disk (16 GiB free) |
| How it was started | `internal/rox/backend.go:373` (`runVM`) | `tart run --no-graphics --no-clipboard <name>`, the same for every Tart guest and template. Read from the code; the host's process list can't be seen from inside the guest. |
| Sessions | `who` | `admin console Nov 30 04:59` and `admin ttys000` |
| GUI session | `launchctl print gui/501` | `type = login`, `session = Aqua`, `creator = loginwindow[161]`, 166 active services |
| Autologin | `defaults read /Library/Preferences/com.apple.loginwindow autoLoginUser` | `admin` (set up by `rox template macos`, see `templatePasswordScript`) |
| GUI processes | `ps aux` | WindowServer (`-daemon`), loginwindow, Dock, Finder all running |
| Display | `CGGetActiveDisplayList`, `CGMainDisplayID` (Swift probe) | 1 active display, 1024×768 points |
| Metal | `MTLCreateSystemDefaultDevice()` | **`Apple Paravirtual device`**, `supportsFamily(.mac2) = true`, `.apple7 = false` |
| Desktop renders | `screencapture -x` | 2048×1536 PNG showing the real desktop (menu bar, Terminal, Dock). Looked at and shared in the thread. |
| Desktop screenshot latency | 20× `screencapture -x -t jpg` | min 73 ms, **median 75 ms**, mean 84 ms, max 191 ms |
| Idle CPU | `top -l 2 -n 0 -s 1` | 0.7% user, 2.8% sys, 96.5% idle |
| Xcode | `xcode-select -p` | `/Library/Developer/CommandLineTools` |
| | `xcodebuild -version` | `error: tool 'xcodebuild' requires Xcode …` |
| | `xcrun simctl list runtimes` | `unable to find utility "simctl"` |
| | `ls /Applications` | `Rex.app Safari.app Utilities` |
| Nested Tart | `sysctl -n kern.hv_support`, `which tart` | `0`, `tart not found` |

The Swift probe (`swiftc -O probe.swift`, 24 s to compile):

```swift
let d = MTLCreateSystemDefaultDevice()
print("metal:", d?.name ?? "NONE")                         // metal: Apple Paravirtual device
print(d!.supportsFamily(.apple7), d!.supportsFamily(.mac2)) // false true
var n: UInt32 = 0; CGGetActiveDisplayList(0, nil, &n)       // active displays: 1
let m = CGMainDisplayID()                                   // 1024 x 768
```

What this shows: Tart's `--no-graphics` only skips the host window. The VM still gets its virtual display and
paravirtual GPU, and macOS logs `admin` in to a full Aqua session at boot. The simulator needs Metal and a
logged-in user session (CoreSimulator runs per user, under `gui/<uid>`), and both are there. That `mac2`-only
Metal family is enough for the simulator **is not verified**. Public reports of iOS simulator CI in Tart and
other Virtualization.framework VMs suggest it is. Cirrus Labs publishes the `-xcode` images for exactly that use,
but we haven't run it ourselves.

Steps 2 (simulator boot, `simctl io screenshot` latency, `simctl launch`, idb `video-stream`, `ui tap`,
`ui describe-all`) **were not run**: no Xcode. Installing Xcode in place means an Apple ID download of more than
10 GB plus the iOS runtime (8 GB or more), and only 16 GiB is free. That isn't quick, so we didn't try it.

## 2. Getting an Xcode guest with rox today

Read from `internal/rox/template.go` and `cli.go`:

- `rox template macos` already takes `--name`, `--base`, `--config` and `--base-password` (`cli.go:582-589`). So
  `rox template macos --name macos-xcode --base ghcr.io/cirruslabs/macos-tahoe-xcode:latest` is valid as written.
- The template step changes the password, writes `/etc/kcpassword` and sets `autoLoginUser`, then reboots and waits
  until `stat -f %Su /dev/console` is the user. So **autologin is already handled and checked** for every macOS
  template, the Xcode one included.
- `rox up macos --image macos-xcode` launches a guest from any prepared Tart template (`lifecycle.go:315`).

Problems:

1. **The config has one macOS template.** When it finishes, `prepareMacosTemplate` writes
   `macos.image = <name>` and `macos.host_key = <setting>` (`template.go:476`). If `macos.host_key` is already set
   (for example `~/.ssh/rox_macos_host.pub`), it is reused, and the file is **overwritten with the Xcode VM's host
   key** (`template.go:373,388`). From then on, `rox up macos --image rox-macos` should fail strict host-key
   checking, unless both Cirrus images happen to share a host key (unverified). Linux templates avoid this by putting
   one shared host key into every template (`sharedLinuxHostKey`, `linuxHostKeyScript`). macOS templates don't.
2. **rux can't choose the template.** rux runs `rox up <type> [-S host] --repo …` (`internal/rux/agents.go:426`)
   with no `--image`, so a thread gets whatever `macos.image` currently is.
3. The clone step says "about 30 GB" for any macOS base (`template.go:378`). The Xcode image is much bigger (size
   unverified; plan for 60 GB or more to download and more on disk).
4. Sizing: the default macOS guest here has 4 vCPU and 8 GiB. That's fine for one booted iPhone simulator plus an
   agent, but use `--cpus 6 --memory 12G` or more when the Mac allows.

### Steps for the user's Mac (unverified, run in this order)

Use a **separate config file**, so the existing macOS template and its host key aren't touched. With a fresh
section, the host key defaults to the per-name `~/.ssh/macos_xcode_host.pub`:

```bash
# 0. Copy the shared settings you want to keep (tailscale, git keys…) into the new config, without the macos section.
cp ~/.config/rox/config.json ~/.config/rox/xcode.json   # path: see `rox config`; then delete the "macos" key in xcode.json

# 1. Build the Xcode template (big download)
time rox template macos --config ~/.config/rox/xcode.json \
  --name macos-xcode --base ghcr.io/cirruslabs/macos-tahoe-xcode:latest

# 2. Launch a guest from it
rox up macos --config ~/.config/rox/xcode.json --no-project --cpus 6 --memory 12G
rox ssh <guest>          # or the rux thread's shell
```

Then, inside the guest, run the checks this spike couldn't:

```bash
sw_vers; xcodebuild -version; xcrun simctl list runtimes
who; launchctl print gui/$(id -u) | head -12           # expect session = Aqua
UDID=$(xcrun simctl list devices available -j | python3 -c 'import json,sys;d=json.load(sys.stdin)["devices"];print([x["udid"] for k,v in d.items() if "iOS" in k for x in v if "iPhone" in x["name"]][0])')
time xcrun simctl boot $UDID; time xcrun simctl bootstatus $UDID -b
xcrun simctl io $UDID screenshot /tmp/s.png && rux share /tmp/s.png   # look at it: real home screen, not black
for i in $(seq 20); do /usr/bin/time -p xcrun simctl io $UDID screenshot --type=jpeg /tmp/s.jpg 2>&1 | awk '/real/{print $2}'; done | sort -n
top -l 5 -s 2 -n 5 -o cpu | grep -E 'CPU usage|Simulator|launchd_sim|backboardd|SpringBoard'
xcrun simctl launch $UDID com.apple.mobilesafari; xcrun simctl openurl $UDID https://example.com
xcrun simctl io $UDID screenshot /tmp/safari.png && rux share /tmp/safari.png

# idb baseline (check every flag with --help first; they're unverified)
brew tap facebook/fb && brew install idb-companion && brew install pipx && pipx install fb-idb
idb --help; idb video-stream --help; idb ui --help
idb_companion --udid $UDID &  ; idb connect localhost 10882
timeout 20 idb video-stream --udid $UDID --format mjpeg --fps 30 > /tmp/sim.mjpeg; ls -l /tmp/sim.mjpeg  # bytes/20 s; count frames: grep -c $'\xff\xd8' (approx)
idb ui describe-all --udid $UDID | head; idb ui tap --udid $UDID 200 400
```

Also run the boot and screenshot steps **over plain SSH with nobody looking at the VM**. The session above already
shows the Aqua session exists without a host window, but the simulator should be confirmed the same way.

Pass criteria for phase 4: the device boots in under 2 min; the screenshot shows the real home screen; median
`simctl io screenshot` under 300 ms; `idb video-stream` keeps at least 15 fps at under 1.5 cores; `describe-all`
returns elements. If the screenshot is black or `bootstatus` hangs, the most likely cause is the paravirtual GPU's
Metal support (`mac2` only). Then phase 4 is a **no-go** in Tart guests, and the fallback is the host Mac
(rox-simd outside a guest, via the authority zone).

## 3. What rox must change for Xcode guests

Ordered by need. **Not** on the list: dropping `--no-graphics`, or adding autologin. Both are already fine (§1).

1. **Several macOS templates in one config.** Either a shared macOS host key installed into every template, as Linux
   does (simplest: run the same `linuxHostKeyScript` idea over `sudo`, then restart sshd), or a per-template map
   (`macos.templates.<name>.host_key`) that `rox up --image` resolves. Without this, building `macos-xcode` with
   the default config probably breaks `rox-macos`.
2. **`rox template macos` should not take over `macos.image`** when `--name` is given and an image is already
   configured. Add a `--default` flag for macOS like Linux's, so the default only moves when asked.
3. **A zone kind for rux** (`macos:xcode`, already planned for phase 4): rux passes `--image macos-xcode` (and its
   cpus and memory) to `rox up macos`. Wire it through `internal/rux/runtimes.go`/`resources.go`, and add a caps check
   (`xcrun simctl help`) in `caps.go`.
4. Clone size note per base (Xcode image much bigger than 30 GB), and a disk-space check before `tart clone`.
5. Optional: let `rox template macos` pre-create one booted-then-shutdown iPhone device, so the first `simctl boot`
   in a guest is warm (first boot of a runtime is slow; unmeasured).

No rox code was changed in this spike: items 1–3 change the config schema and template flow, and could not be
tested against real Tart from inside this guest.
