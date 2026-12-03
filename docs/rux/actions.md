---
sidebar:
  order: 11
---

# Actions

Actions are jobs that run on the rux host and that agents in [`rux serve`](serve.md) guests can trigger: CI/CD on your own machine that your agents drive.

## Actions

Actions are jobs that run on the rux host (your Mac) and that agents in guests can trigger: building a Mac app, publishing to itch.io, anything that needs the Mac's tooling or secrets the guests mustn't see. Think of it as CI/CD on your own machine that your agents drive.

An action is a folder `~/.rux/actions/NAME/` with a `tool.json` and a script. `examples/rux-actions/` in this repo has examples (`cp -R examples/rux-actions/itch-publish ~/.rux/actions/`).

```json
{
  "description": "what it does, for the agent",
  "args": [{"name": "source", "type": "file", "description": "..."}],
  "settings": [{"name": "target", "description": "set per project in the app"}],
  "secrets": ["BUTLER_API_KEY"],
  "approval": "ask",
  "timeout": "30m",
  "run": "./run.sh"
}
```

- Actions are off until you turn them on in a project's settings (⋯ → settings → actions), where you also fill in their settings.
- In a guest, `rux action` lists the enabled actions and `rux action NAME --source . ...` runs one. `file` arguments (a file or folder) are uploaded to the host. For a git checkout, only the files git keeps are sent. An upload may be up to `max_upload_mb` (default 2048) compressed, and up to `max_unpacked_mb` (default 4× `max_upload_mb`) and 200,000 entries unpacked. Symlinks in it must be relative and resolve inside the uploaded file or folder (app bundles' `Versions/Current -> A` links do); files are never written through a symlink.
- `approval`: `ask` (the default) shows a card in the thread with Run it, Always allow here, and Deny. `every-run` always asks, and `none` never asks.
- Secrets come from rix: `rix secret set NAME` stores one, and `rix secret import ~/.rux/secrets.env` moves an old secrets file in (and deletes it). Only the secrets an action lists are fetched and passed to it, and their values are scrubbed from its output, as they are and base64-, hex- and URL-encoded, also when one is split across two lines. Commands run through `rux sandbox` don't get them: rux lists their names in `$RUX_SECRET_NAMES` and `rux sandbox` drops those from the sandboxed command's environment. List a secret the sandboxed build really needs in `"sandbox_secrets": ["NAME"]` (by name, without `@ACCOUNT`) to keep it there. A listed `NAME@ACCOUNT` (`"secrets": ["BUTLER_API_KEY@work"]`) is a [named account](../rix/accounts.md)'s secret (`rix secret set NAME --account ACCOUNT`), passed as `$NAME`; it never falls back to the default's. Secrets come from the thread's [vault source](credentials.md#vault-sources): in a [pack](quorum.md) that is usually the vault host's rix, whose policy must allow each name (`rux quorum policy allow MEMBER BUTLER_API_KEY`); a refusal fails the run with that command, and this host's rix is never used instead.
- The script runs in the action's folder with `RUX_ARG_<NAME>`, `RUX_SETTING_<NAME>`, `RUX_GIT_BRANCH`, `RUX_GIT_COMMIT`, `RUX_PROJECT`, `RUX_REPO` and `RUX_BIN` (the rux binary), plus these paths:
  - `RUX_OUT`: files written here are shared into the thread.
  - `RUX_RESULT`: a short summary written here goes back to the agent.
  - `RUX_STATE`: a folder that persists between runs.
- Output streams into the thread. A run that's waiting for approval or takes longer than `--wait` (seconds; default 90) reports back to the agent as a `[rux]` message when it ends.
- A finished run's status stays available for 6 hours, for the latest 200 finished runs, and until the authority restarts.
- Actions run as you. Anything that runs code from a guest, like a build, must go through `rux sandbox DIR -- CMD`. That's a macOS sandbox with no network, no Apple Events or system services, nothing in your home folder readable or writable except DIR, and none of the action's secrets unless `sandbox_secrets` keeps them.

What `rux sandbox` keeps out, even when DIR or a `--read` path would cover it: `~/.rux`, `~/.ssh`, `~/Library/Keychains`, `~/.config/gh`, `~/.aws`, `~/.netrc`, `~/.git-credentials`, `~/.gnupg`, `~/.docker` and `~/.kube`, and the ssh-agent socket (`$SSH_AUTH_SOCK`). DIR can't be your home folder or contain any of those. Unix sockets are refused except syslog's and mDNSResponder's (DNS lookups), and those the sandboxed processes make inside DIR. `rux sandbox DIR --net -- CMD` also allows outgoing TCP and UDP, with the same limits otherwise: the actions use it only to fetch Swift packages, whose manifests and plugins run then. HOME is DIR in the sandbox, so packages that need your Git credentials or SSH keys (private packages) can't be fetched this way.

## itch-publish

`itch-publish` builds the game on the Mac with the project's build command (default `make dist`, sandboxed) and pushes the output (default `build/itch`) with butler. Each branch goes to its own channel (`mac-BRANCH`), and the main branch goes to `mac`. It can also push a finished build with `--build`. Set `target` (`user/game`) in the project's settings, and store `BUTLER_API_KEY` with `rix secret set BUTLER_API_KEY`; `butler login` saves one in `~/Library/Application Support/itch/butler_creds`.

## testflight

`testflight` builds an iOS app on the Mac and uploads it to TestFlight. Set `project` (the `.xcodeproj` or `.xcworkspace`, from the repo root) and `scheme` in the project's settings; the team comes from the project's `DEVELOPMENT_TEAM` unless you set `team_id`. Store an App Store Connect API key (Users and Access → Integrations, Admin or App Manager role) with `rix secret set ASC_KEY_ID`, `rix secret set ASC_ISSUER_ID` and `rix secret set ASC_KEY_P8 --stdin < AuthKey_ID.p8`.

The checkout came from a guest, so its code (package manifests, build plugins, macros, build scripts) only runs sandboxed:

1. The Swift packages are fetched into the checkout in `rux sandbox --net`: network, but nothing in your home folder (HOME is the checkout), since manifests and plugins run then. Their caches stay in `.rux-build` in the checkout. Private packages that need your Git credentials can't be fetched.
2. In `rux sandbox`, the targets' build settings are read and the scheme is archived unsigned. Xcode's caches go in the checkout (`CFFIXED_USER_HOME`), and SwiftPM's and the compiler's own sandboxes are off, since they can't nest in rux's.
3. Each bundle is signed ad hoc with its target's `CODE_SIGN_ENTITLEMENTS` (which must be in the repo), so the export keeps them.
4. `xcodebuild -exportArchive` signs with automatic signing (it makes the distribution certificate and profiles the first time) and uploads. Xcode picks the next build number.

App Store Connect processes a build for 5–15 minutes before testers get it. An app record for the bundle id must already exist.

## ios-sim

> **Status:** built-in, and tested with fake Xcode tools and a fake `rox-simd`. It hasn't run against real Xcode and the real `rox-simd` on a Mac yet.

`ios-sim` gets an agent's iOS app running in **your Mac's iOS Simulator**, opened as a [simulator review](review.md#ios-simulator-reviews) that people use and annotate in their browser. The thread stays in its guest, which can be a Linux container. It doesn't need a `macos:xcode` guest, and it doesn't need the `host` zone.

It's built into rux, so there's no folder to copy. It shows in every project's settings (⋯ → settings → actions) with a warning, and it's off until you turn it on there. It asks before each run unless you check *run without asking*.

**Setup:** Xcode with an iOS simulator runtime on the Mac (`xcode-select -p` must point at Xcode, not the Command Line Tools), and the user rux runs as signed in to the Mac's desktop, since the simulator needs a GUI session. The first run builds `rox-simd`, the simulator helper, from the sources that ship with rux, puts it in `~/.local/bin`, and loads it as the LaunchAgent `io.rox.simd`. That's the same helper the `macos:xcode` image runs. Nothing asks for permissions (no TCC prompts). Optionally, set `project` and `scheme` in the action's settings; otherwise it uses the only `.xcodeproj`/`.xcworkspace` near the top of the repo, and that project's first shared scheme.

**In a guest:**

```sh
rux action ios-sim --source .                          # build, run, start (or update) the review
rux action ios-sim --source . --device "iPhone 16"     # another model (replaces the thread's device)
rux action ios-sim --stop                              # end the review and delete the device
```

**What runs where:**

1. The checkout is uploaded to the Mac. Swift packages are fetched in `rux sandbox --net`, as in `testflight`: network, but nothing in your home folder.
2. **Sandboxed** (`rux sandbox`: no network, nothing in your home folder except the checkout): `xcodebuild build -sdk iphonesimulator`, unsigned. It uses the same environment as `testflight`: Xcode's caches in the checkout (`CFFIXED_USER_HOME`), and SwiftPM's and the compiler's own sandboxes off.
3. The bundle id comes from the built app's `Info.plist`. The thread gets its own simulator device, `rux-THREAD`: the newest iPhone on the newest iOS runtime unless you pass `--device`. Later runs reuse it (it's recorded in the action's state folder). It's booted, and the app is installed and launched.
4. The run calls back to the authority to start the review, and the agent gets the link. Running `rux action ios-sim --source .` again after changes reinstalls the app on the same device under the same review. Then `rux review again` starts a new round.

**Security:** the build is sandboxed, but **the app it builds isn't**. An iOS simulator app is a Mac process running as your user, and the simulator doesn't confine it the way a device does. It can read your files and use the network. Only enable `ios-sim` for code you trust, as the warning in settings says. The review itself is the same as any simulator review: the same auth, links and queue, and reviewers can only touch, type and press Home.

How the callback is limited: each run gets its own token, which exists only in the run's environment on the Mac. Nothing the run starts gets it, neither the sandboxed build nor the simulator. The route (`POST /tools/runs/RUN/host-sim` on the runner listener) answers only on loopback, only for an `ios-sim` run, and only while the run lasts. It can only start or stop a review for that run's own thread. Such a review shows only the Mac's own `rox-simd` (`127.0.0.1:7790`), and only the thread's device. A guest can't make one: `rux review` from a guest always reviews its own guest.

**Cleanup:** the device is deleted (`simctl delete`) when the review stops (`rux review stop`, `rux action ios-sim --stop`, or stopping it in the app), and when the thread is archived or its guest destroyed. The uploaded checkout and its build products are removed when the run ends, so each run builds from scratch.
