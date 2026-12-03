---
sidebar:
  order: 7
---

# Templates

The `linux` and `macos` backends launch Tart VMs cloned from a prepared template. `rox template`
creates one. It needs an Apple Silicon Mac with Tart (see [Install](install.md#required-programs)).

## rox template

```
rox template macos|linux [--name N] [--base IMAGE] [--distro D] [--default] [--xcode] [--rex-channel C]
                         [--base-password P] [--boot-timeout S] [--config FILE] [-S HOST]
rox template ls [--json] [--config FILE] [-S HOST]
```

Prepares a Tart template for the `macos` or `linux` backend (Apple Silicon only) and points the
[config](configuration.md) at it. It clones a base image (`ghcr.io/cirruslabs/macos-tahoe-base:latest`, or for Linux an
Ubuntu 24.04, Debian trixie or Fedora 42 image), boots it, creates a VM login key (`~/.ssh/rox_vm`),
replaces the base image's password (default `admin`) with a random one saved beside the config, installs Rex with
`--with-rex` (and Git for Linux), shuts it down, and writes `user`, `identity`, `host_key` and `image` into `macos` or `linux`
in the config. Run it again after upgrading Rex.

rox-rex installs Rex in Linux guests itself, but not in macOS guests. So a macOS template without `--with-rex`
gives guests without Rex: no Rex session, and `rox up -- COMMAND` runs over SSH instead. When rox-rex is installed,
`rox template macos` warns about this. rux doesn't need Rex in its guests.

| Flag | Meaning |
| --- | --- |
| `--name` | template name (default: the current default template, else `rox-macos`; `rox-macos-xcode` with `--xcode`; `rox-DISTRO` for Linux) |
| `--distro ubuntu\|debian\|fedora\|arch` | linux only; default ubuntu. `arch` has no published image, so pass `--base` |
| `--default` | make this the image `rox up macos`/`rox up linux` starts, even if another is set |
| `--xcode` | macos only: a template with Xcode and the iOS Simulator. The base defaults to `ghcr.io/cirruslabs/macos-tahoe-xcode:latest`, and rox checks `xcodebuild -version` and `xcrun simctl help` in it |
| `--rex-channel stable\|preview\|snapshot` | Rex channel (linux only) |
| `--base` | the Tart image to clone from |
| `--base-password` | the base image's login password |
| `--boot-timeout` | seconds per readiness check (default 600) |
| `--config FILE` | the rox config to update |
| `-S, --host` | run it on another Rex host |

`--distro` and `--rex-channel` are refused for macos, and `--xcode` for linux. A first run downloads a
large image: about 30 GB for the macOS base, far more for an Xcode one. Then launch with
[`rox up linux`](creating-guests.md#rox-up) or `rox up macos`, or `--image NAME` for a template that isn't the default.

`rox template ls` lists the templates in the config (the default first, with which have Xcode);
`--json` prints `{"schema": 1, "macos": [{"name", "base", "host_key", "xcode", "default"}], "linux": "IMAGE"}`,
which rux reads to find the Xcode template.

## Several macOS templates

A config can hold several macOS templates, such as the default one and one with Xcode. Each keeps its own
pinned host key in `macos.templates`, so preparing one doesn't touch the others:

```json
"macos": {
  "image": "rox-macos",
  "user": "admin", "identity": "~/.ssh/rox_vm",
  "host_key": "~/.ssh/rox_macos_host.pub",
  "templates": {
    "rox-macos":       {"base": "ghcr.io/cirruslabs/macos-tahoe-base:latest",  "host_key": "~/.ssh/rox_macos_host.pub"},
    "rox-macos-xcode": {"base": "ghcr.io/cirruslabs/macos-tahoe-xcode:latest", "host_key": "~/.ssh/rox_macos_xcode_host.pub", "xcode": true}
  }
}
```

- **The default.** `macos.image` is what `rox up macos` starts. The first macOS template becomes it. A later
  one with another `--name` (or `--xcode`) doesn't, unless you pass `--default`. Preparing the default again keeps it.
  `macos.host_key` follows the default, so older rox versions keep working.
- **Host keys.** `rox up macos --image NAME` pins `NAME`'s host key, and its project images (which are
  clones of it) use the same one. An image that isn't in `templates` uses `macos.host_key`.
- **Login.** `user` and `identity` are shared: every template takes the same VM login key.
- **Xcode.** A template is marked `xcode` when you pass `--xcode`, when its base's image name has `xcode`
  in it (as Cirrus Labs' `macos-*-xcode` images do), or when it was marked before. rux runs
  [`macos:xcode` threads](../rux/projects-and-managers.md#zoning-a-project) on it.
- **Older configs.** A config from before `templates` (just `image` and `host_key`) reads as one template
  with that key, and is rewritten with `templates` the next time `rox template macos` saves. Nothing to do by hand.

## iOS guests

A macOS guest with Xcode can run the iOS Simulator: Tart guests have an auto-login desktop session and a
Metal GPU, even with `--no-graphics`. To build the Xcode template, on the Mac that runs the guests:

```sh
df -h ~/.tart                                    # the Xcode image is far bigger than the 30 GB base; make room
rox template macos --xcode                       # clones ghcr.io/cirruslabs/macos-tahoe-xcode:latest into rox-macos-xcode
rox template ls                                  # rox-macos (default), rox-macos-xcode (xcode)
rox up macos --image rox-macos-xcode --no-project --cpus 6 --memory 12G
rox shell rv-…                                   # then: xcodebuild -version; xcrun simctl list runtimes
```

Pass `--base ghcr.io/cirruslabs/macos-tahoe-xcode:26.1` (any tag) to pin an Xcode version, and `--name`
to keep several. `rox up macos` still starts the default template. If the Xcode template is the only macOS
template, it becomes the default. Give the guest at least 8G of memory: the Simulator needs it. Its disk
is the template's: Cirrus Labs' Xcode images come with a large one; grow it with
`tart set rox-macos-xcode --disk-size N` before guests are cloned.

With the template in place, rux reports `macos:xcode` for that authority (`rux authority caps`), and
threads that ask for `runtime: "macos:xcode"`, or whose project is zoned to it, run in an Xcode guest.

### rox-simd, the iOS Simulator helper

`rox template macos --xcode` also builds **rox-simd** in the template: it streams the helper's sources
(`tools/rox-simd`, embedded in rox) into the guest, builds them with the guest's Xcode (`xcrun clang` and
`xcrun swiftc`, about 10 seconds), and installs:

- `~/.local/bin/rox-simd`;
- the launchd agent `~/Library/LaunchAgents/io.rox.simd.plist`, which runs `rox-simd serve` in the user's desktop
  (Aqua) session and restarts it if it exits. Its log is `~/Library/Logs/rox-simd.log`.

The template step prints `rox-simd check`, which probes each private simulator API rox-simd uses and reports
`ok` or `unsupported` per feature (frames, input, snapshot). After the reboot check, rox waits for the agent's
socket. Guests cloned from the template start rox-simd when the auto-login session starts.

rox-simd listens only on the guest: a Unix socket at `~/.rox-simd/sock` (mode 0600, JSON lines; this is what
`rux sim` uses) and HTTP/WebSocket on `127.0.0.1:7790` (the live stream for the review host). Each time the
launchd agent starts it, it first writes a new random launch token to `~/.rox-simd/token` (32 bytes as hex,
mode 0600). Every HTTP request and WebSocket must carry it as `Authorization: Bearer TOKEN`, with a `Host` of
`127.0.0.1` or `localhost` and no `Origin` but that host's own; anything else gets 401 or 403. `rox-simd serve`
won't start without a token file (`$ROX_SIMD_TOKEN_FILE` names another one). The review host reads the token
(through `rox exec` for a guest, from the file for the Mac's own helper) and adds the header itself, so
reviewers' browsers never see it. There's no test page on `/` any more. It needs the desktop session
that auto-login provides, not Simulator.app, and it asks for no Screen Recording or Accessibility permission.
Templates built before launch tokens keep an older helper that ignores the token: rebuild them with
`rox template macos --xcode`.

In a guest:

```sh
rox-simd check                                   # ok/unsupported per feature, plus the Xcode and macOS versions
rox-simd call '{"op":"devices"}'                 # one request over the socket
rox-simd call '{"op":"boot","name":"iPhone 17"}' # boots and waits until the home screen is usable
launchctl kickstart -k gui/$(id -u)/io.rox.simd  # restart the agent
```

To build it on a Mac with Xcode (for example, to try a change): `make rox-simd` (binary in
`tools/rox-simd/build/`), `make rox-simd-test` for the unit tests, and `scripts/simd-acceptance.sh` for the
end-to-end check against a real simulator. The protocol is in
[rox-simd-spec.md](../research/rox-simd-spec.md). How it reaches the simulator, and where each technique came
from, is in [rox-simd-provenance.md](../research/rox-simd-provenance.md).

Known behaviour:

- After some boots, the simulator's accessibility service names no frontmost app until its `CoreSimulatorBridge`
  restarts. rox-simd restarts it by itself (`simctl spawn … launchctl stop com.apple.CoreSimulator.bridge`, at most
  every 10 s), so `boot` can take about 30 s even when warm.
- Rotation isn't tested: there's no public way to rotate a simulator from the command line. Frames and input
  follow the screen's reported orientation.
