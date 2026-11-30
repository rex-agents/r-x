# r-x landing page brief

Audited against `main` at `ca4b274`, which is tag **v0.6.0** (no commits after it). "Shipped" here means on `main` and in that release. "Branch" means only on a remote branch. "Planned" means research or design docs only. Don't present anything below "shipped" as available.

## Positioning

**One line:** Run a team of coding agents in disposable sandboxes, with your keys kept on your own machine, and steer them from your phone.

**Elevator pitch:** If you run Claude Code or Codex seriously, you hit the same walls. An agent with shell access on your laptop is a risk. Agents in parallel trip over each other in one checkout. And you can't check on them once you leave the desk. r-x gives each agent its own throwaway guest: a container, a Tart VM (Linux or macOS, including Xcode), or a Fly.io/Railway machine. A lead agent plans and hands work to workers. Each worker pushes its own `rux/NAME` branch, and only you merge. Model keys, the GitHub token and SSH keys never enter the guest. Agents get a per-thread token and a proxy instead. It's three static Go binaries (`rox`, `rix`, `rux`) and one `brew install`. You drive it from a terminal UI or from an installable phone app over Tailscale.

## Audiences and pains (suggested priority)

| # | Audience | Pain | What r-x answers |
| --- | --- | --- | --- |
| 1 | Solo devs and indie builders already paying for Claude Code / Codex | Babysitting one agent at a time. `--dangerously-skip-permissions` on their own laptop. Losing track when away from the desk | Parallel sandboxed threads, a phone PWA with push, a daily view of what ran |
| 2 | Security-minded engineers and small-team leads | Agents holding real API keys, SSH keys and tokens | Model proxy, on-demand Git credentials, SSH agent forwarding, documented trust boundaries |
| 3 | Apple-platform developers | Agents can't build, sign or ship iOS/Mac apps from a Linux container | macOS/Xcode Tart guests, host "actions" (TestFlight) run in a macOS sandbox with your approval |
| 4 | People with several machines (Mac mini, cloud box) | Compute in one place, agents in another | Remote hosts, a "pack" of authorities with a leader and a vault host |

## Value props (each backed by shipped code)

1. **Every agent gets its own disposable machine.** Each thread and sub-agent runs in its own rox guest on Apple container, Docker, Podman, Tart (Linux/macOS VMs), Fly.io or Railway. Guests sleep when idle and wake on the next message. If a guest disappears, the thread re-provisions from a recap. Evidence: `internal/rox/backend.go`, `internal/rux/zone.go` (`guestKinds`), `internal/rux/sleep.go`, `internal/rux/lost.go`, `docs/rox/guests-and-backends.md`.
2. **Your keys never enter the sandbox.** Agents call models through the authority's proxy using a per-thread token. The real key comes from rix and is held in memory for 10 minutes. Git uses HTTPS with a credential helper fetched on demand. Guests get no SSH keys and no named secrets. Evidence: `docs/architecture.md` sections 2–3, `docs/rix/security-model.md`, `internal/rux/authority_proxy.go`, `docs/architecture/3-thread-secrets.svg`.
3. **A lead, managers and workers, not one chat.** A daily lead agent works across projects. Each project gets a manager that starts worker threads, and agent links take you from parent to child. Workers push branches and you merge. Evidence: `docs/rux/lead-and-sub-agents.md`, `docs/rux/projects-and-managers.md`, `docs/rux/agent-links.md`, `docs/rux/daily-view.md`, `internal/rux/manager.go`.
4. **Drive it from your phone.** The authority serves an installable PWA over `tailscale serve`, locked to your Tailscale login. It has Web Push when an agent needs you, a Markdown composer, rich UI (charts, tables, diffs), and screenshots from agents. Read-only sharing lets friends watch and leave feedback. The terminal UI and the web app share one API and stay in sync. Evidence: `docs/rux/notifications.md`, `docs/rux/rich-ui.md`, `docs/rux/screenshots-and-files.md`, `docs/rux/sharing.md`, `internal/rux/web/`, `internal/rux/authtui/`.
5. **Agents can use your Mac, safely.** "Actions" are jobs on the host that agents trigger, such as building an iOS app and uploading it to TestFlight, or publishing to itch.io. They need your approval by default, receive only the secrets they list, scrub those secrets from output, and run guest code under `rux sandbox` (macOS `sandbox-exec`: no network, home folder locked). Evidence: `docs/rux/actions.md`, `examples/rux-actions/{testflight,itch-publish}`, `internal/rux/sandbox.go`.

## Feature inventory

| Feature | Plain words | Status | Evidence |
| --- | --- | --- | --- |
| rox guests: Apple container, Docker, Podman | Throwaway Linux containers with the repo cloned in | shipped | `internal/rox/backend.go` |
| rox guests: Tart `linux` / `macos` VMs, several templates | Full VMs on Apple Silicon | shipped | `internal/rox/macos_templates.go`, `docs/rox/templates.md` |
| `macos:xcode` guests | macOS VM with Xcode for the iOS Simulator | shipped (#27) | `internal/rux/xcode.go`, `docs/rox/templates.md#ios-guests` |
| Fly.io / Railway guests | Cloud guests that join your tailnet | shipped | `internal/rux/runtimes.go` |
| Remote hosts | Start guests on another machine | shipped | `docs/rox/remote-hosts.md`, `docs/rux/remote-hosts.md` |
| `rox funnel` / `rox serve` | Expose a guest port publicly (opt-in) or on the tailnet only | shipped | `docs/rox/funnels-and-tailscale.md` |
| rix vault | Keys, Claude/Codex sign-in, GitHub token, named secrets, 0600 on host | shipped | `docs/rix/index.md` |
| Per-guest SSH agent | Guest signs with your key but can't read it | shipped | `docs/rix/git-agent.md` |
| Agent setup sync | Skills, instructions, MCP servers, settings copied into guests | shipped | `docs/rix/agent-setup-sync.md` |
| Model proxy | Agents never hold a model key | shipped | `docs/rux/credentials.md#the-model-proxy` |
| Models | Claude Code, Codex, Anthropic API, any OpenAI-compatible model | shipped | `docs/rux/models.md`, `internal/harness/` |
| Authority TUI (`rux`) | Terminal graph of lead → projects → threads, monitor, settings | shipped | `docs/rux/authority-tui.md` |
| `rux claude` / `rux codex` | Your local Claude Code/Codex as lead or manager, with rux tools | shipped | `docs/rux/rux-claude.md` |
| Web app / PWA + Web Push | Phone app over Tailscale with notifications | shipped | `docs/rux/notifications.md`, `internal/webpush/` |
| Daily view and recaps | Each day starts a fresh lead and earlier days collapse | shipped | `docs/rux/daily-view.md` |
| Sharing | Friends watch a thread and send you feedback | shipped | `docs/rux/sharing.md` |
| Rich UI, diffs, screenshots | Agents show charts, tables, diffs and images | shipped | `docs/rux/rich-ui.md` |
| Actions + `rux sandbox` | Approved host jobs (TestFlight, itch.io) | shipped | `docs/rux/actions.md` |
| Project zoning and capabilities | Limit which guest types a project may use | shipped | `docs/rux/projects-and-managers.md#zoning-a-project` |
| Quorum / pack | Several machines, a Raft leader, one audited vault host | shipped (partial, see `docs/architecture.md` "Not built yet") | `docs/rux/quorum.md` |
| Themes, mascot, named authority | Personality and branding per install | shipped | `docs/rux/theming.md` |
| Rex integration (rox-rex) | Every rox/rix command as a Rex action, Rex in guests | shipped, optional | `docs/rox/rex-hook.md` |
| Self-update | Binaries update themselves | shipped | `internal/selfupdate/` |
| Full-width web layout | Wide-screen setting | branch `feat/full-width` | `git log main..origin/feat/full-width` |
| Review host + `rux review`, `rox tunnel` | Reviewers try an agent's running app via a link and feedback goes into a queue | branch `feat/review-host`, `feat/review-host-phase2` | those branches |
| iOS Simulator review | Simulator in macOS guests for review | branch (feasibility doc) `spike/ios-sim-feasibility` | that branch |
| Proxmox LXC / VM backends | Self-hosted Proxmox guests | branch `spike/proxmox` | that branch |
| Windows guests on Proxmox | Windows agents | branch `spike/proxmox-windows`, gated by `RUX_EXPERIMENTAL_WINDOWS=1` | that branch |
| Docker Sandboxes (`sbx`) backend | microVM backend | planned (research, "feasible with caveats", unverified) | `docs/research/docker-sandboxes.md` |
| `rux pr` (threads open PRs) | Agents open GitHub PRs | reverted on main (`d8d919d`); don't mention | git log |

## Differentiators (checked)

- **A sandboxed guest per agent.** True for every thread and sub-agent. The exception is the `host` placement (runner as a plain process), which is off unless a project's zone lists it. Wording: Apple container and Tart are VM-isolated, but Docker/Podman on Linux are ordinary containers. Say "sandbox" or "guest", not "VM", for all backends.
- **Many backends.** Six on main (container ×3 engines, Tart Linux, Tart macOS/Xcode, Fly, Railway). Proxmox and Windows are branches only.
- **Phone-first app.** True: PWA, push, pinned phone composer, offline last view. Note that it needs Tailscale; there is no hosted relay.
- **Lead, manager and worker threads.** True, with a daily lead and agent links.
- **Actions on the Mac.** True, and unusual. TestFlight from a phone-driven agent is a strong demo.
- **Security model.** True and well documented, with 5 diagrams. Be precise: the GitHub token *does* reach the guest on demand ("can do anything the account can", so advise fine-grained tokens), and plain `rox up` guests (no authority) *do* get the model credential in a 0600 file.
- **Agent-neutral.** Claude Code, Codex, Anthropic API, OpenAI-compatible.
- **No cloud service and no account.** Everything runs on your machines. rux stores no credentials.

## Proof points and visuals

**Already exist:**
- `docs/architecture/1-components.svg` … `5-pack.svg`: good for a "How it works" and a "Security" section. The mermaid sources sit beside them.
- `docs/design/daily-view/1-4*.png`: polished web-app images (daily view, thread). They came in as *mockups* (`cd4c047`), so confirm they match the shipped UI before using them as screenshots. They show real repo and customer names (`up360inc/inreachxr`, `chrisdmacrae/*`), so blur or restage them.
- `docs/design/daily-view/tui-dump.txt`, `tui-composers.txt`: TUI text dumps that could become styled terminal blocks.
- The `rox up` output transcript in `README.md`: a ready-made hero terminal snippet.
- `internal/rux/web/mascot.png`, `icon.svg`, `site/public/favicon.svg`.

**To make:**
1. A 30–45 s screen recording: a phone sends a message, the lead starts 3 workers, the guests appear in the monitor, a push arrives, and you review a diff.
2. Real phone screenshots of the PWA (thread, push notification, rich UI chart, share sheet).
3. A TUI screenshot (authority graph and monitor).
4. A redrawn simplified "keys stay home" diagram from `3-thread-secrets.svg` for non-experts.
5. A TestFlight action demo clip (agent → approval → upload).

## Page structure

1. **Hero:** headline, subhead, `brew install rex-agents/tap/r-x` copy box, "Quick start" and "GitHub" buttons, phone + TUI visual.
2. **The problem:** three short pains (unsafe local agent, one-at-a-time, chained to the desk).
3. **How it works:** rox / rix / rux in three cards with diagram 1.
4. **Value props 1–5:** each with a visual and a "read the docs" link.
5. **Security:** the "security model in one list" from `docs/architecture.md`, plus diagram 2 or 3.
6. **Runs where you do:** backend logos (Apple container, Docker, Podman, Tart, Fly.io, Railway) and model logos (Claude Code, Codex, OpenAI-compatible).
7. **Quick start:** the 4 steps from `docs/getting-started/quick-start.md`.
8. **Footer CTA:** install, docs, GitHub, releases.

The current site (`site/`, Starlight, deployed by `.github/workflows/docs.yml` to `rex-agents.github.io/r-x`) already has a splash landing page (`site/src/landing/index.mdx`): a tagline, three cards and an install box. The new page can replace or extend it there.

**Headlines:**
1. Your agents, each in its own sandbox. Your keys, at home.
2. A team of coding agents you can run from your phone.
3. Parallel agents. Disposable machines. Nothing to leak.

**Subheads:**
1. r-x gives Claude Code and Codex a throwaway container or VM per task, a lead agent to split the work, and an app on your phone to steer it.
2. Each agent pushes its own branch from its own guest. Model keys, SSH keys and secrets never leave your Mac.
3. Three small Go binaries. One `brew install`. Containers, Tart VMs, Fly.io or Railway.

**Tone:** plain, concrete and terse, like the docs: short declarative sentences, real commands, no hype words ("revolutionary", "autonomous AI workforce"). Developer-to-developer. Show output, not adjectives. A bit of personality is fine (the T-rex mascot and named authority).

**Install CTA (as it really works):**
```sh
brew install rex-agents/tap/r-x
rix auth claude
cd your-repo && rux agent
```
The fallback is release archives on GitHub (macOS/Linux, arm64/amd64). Prerequisites are a container engine (or Tart), plus Tailscale for the phone app.

## Gaps between shipped and marketable

- **No LICENSE file** in the repo. The licence or open-source status is undefined, which blocks any "open source" claim.
- **Binaries aren't notarized.** The Homebrew cask strips quarantine in a post hook (`.goreleaser.yaml`). Fine for the tap, but a trust question for a public audience.
- **Linux install via the Homebrew cask is unverified.** Linux users may need the archives.
- **Docs disagree about whether Rex is required.** `docs/getting-started/installation.md` lists `rex` as "Always" needed, while `docs/rox/install.md`, the README and `4ca28bf` say rox and rux run without Rex. Fix this before launch; the page should say "Rex optional".
- **The phone app needs Tailscale** with HTTPS via `tailscale serve`. That's a setup step, so say it upfront.
- **Pack/quorum is partial:** GitHub tokens and action secrets don't go through the vault host yet (`docs/architecture.md` "Not built yet"). Present it as "multi-machine (early)" or leave it off.
- **Screenshots are design mockups with real names in them.** Real captures are needed.
- **Strong demos sit on branches:** review host (reviewers try the running app), Proxmox, Windows. Keep them for "coming soon" only if you choose to.
- **Naming is internal-facing:** "authority", "pack", "quorum", "guest", "thread", plus four binary names and "Rex". A landing page needs one product name and fewer nouns.

## Open questions for you

1. **Licence:** open source (which licence?), source-available, or closed? There's no LICENSE today.
2. **Pricing:** free, or a paid tier or hosted plan later? Is anything to mention now?
3. **Brand:** is the product "r-x", "rux", or "Rex"? How does r-x relate to Rex (the terminal app), and should Rex appear at all? Do the rox/rix/rux names stay on the page or only in the docs?
4. **Domain:** stay on `rex-agents.github.io/r-x` or use a custom domain?
5. **Audience priority:** solo devs, security-minded teams, or iOS/Apple developers first? This decides the hero.
6. **What's OK to mention:** branch work (review host, Proxmox, Windows) as "coming soon"? The pack/quorum? Third-party logos (Anthropic, OpenAI, Docker, Fly, Railway, Tailscale)?
7. **Screenshots:** OK to restage with demo repos? Who records the demo video?
8. **Platforms:** officially macOS-first (Apple container, Tart, `sandbox-exec`), with Linux "supported for containers"?
9. **Notarization:** sign and notarize before a public launch?
