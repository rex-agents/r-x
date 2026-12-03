---
sidebar:
  order: 12
---

# Updates

rux, rox, rix and rox-rex ship together: each [release](https://github.com/rex-agents/r-x/releases) has one
archive per platform (`r-x_VERSION_{darwin,linux}_{arm64,amd64}.tar.gz`) holding all four, plus `checksums.txt`,
and the `rex-agents/tap/r-x` Homebrew cask installs the same four. Every authority checks for a newer release
by itself and tells you in the web app and the TUIs. `rux update` installs it.

## How checks work

- **When.** An authority checks when it starts, then every 6 to 12 hours (a random time in that window, so the
  members of a pack don't all ask at once).
- **What.** It asks GitHub's API for the latest release of `rex-agents/r-x`
  (`GET https://api.github.com/repos/rex-agents/r-x/releases/latest`). That is the newest release that is neither
  a draft nor a prerelease, so `-rc` tags are never offered. It compares versions by semver.
- **Cached.** The answer and its ETag are kept in `~/.rux/release-check.json`. The next check sends
  `If-None-Match`, so an unchanged answer (`304`) doesn't count against GitHub's unauthenticated rate limit. A
  restart within the hour uses the cache and doesn't ask again.
- **Quiet.** Each check has a 10 s timeout. Offline, the last answer stands, the failure is recorded, and nothing
  is logged or shown. When rate limited, the authority waits until GitHub's reset time.
- **No nagging for development builds.** A `go build` or snapshot (any version that isn't `vX.Y.Z` or
  `vX.Y.Z-pre`) never checks or reports an update.
- **Never on startup's path.** The TUIs and the web app read the statuses the pack already carries. Only the
  authority's background loop talks to GitHub.

### Turning checks off

Either one does it:

```sh
export RUX_NO_UPDATE_CHECK=1          # in the authority's environment
```

```json
{ "update_check": false }
```

(in `~/.rux/authority.json`)

With checks off, the authority still reports its version, with `"disabled": true` and no update. `rux update`
keeps working when you run it yourself.

## How you're told

The status travels in each authority's host info (`host.update`, below). A pack member includes it in its
report to the leader, so the leader's `/api/pack`, and every client connected through any member, list every
authority's version and update.

- **Web app.** While one or more authorities in the pack have an update, an **update** chip with a count appears
  in the top bar of the pack view. It opens a panel listing each authority behind (`current → latest`), the
  exact command for its host (`brew upgrade --cask rex-agents/tap/r-x` or `rux update`, with a copy button),
  and a release-notes link. **Dismiss** hides the chip in this browser until a newer release than the dismissed
  one is out. On a phone the panel opens as a bottom sheet. The **monitor** shows every host's version on its
  card, and, when it is behind, the update and its command.
- **TUI.** `rux` shows a line under the top bar, such as
  `↑ r-x v0.10.0 is out (friday runs v0.9.0): brew upgrade --cask rex-agents/tap/r-x`. `rux agent` shows the
  same line above the conversation. In MONITOR, each host's card shows its version (`↑ v0.9.0 → v0.10.0` when
  behind), and the dashboard (`g`) has the same line as the web monitor.
- **Log.** The authority logs one line the first time it sees each new release.

## `rux update`

```sh
rux update                 # update to the latest release, after asking
rux update --check         # only say whether one is out, here and on the pack's other authorities
rux update --yes           # don't ask (needed when not run from a terminal)
rux update --version v0.9.2  # a specific release (archive installs only)
rux update --restart       # restart the local authority afterwards without asking
```

What it does depends on how this machine's binaries were installed. rux works that out from the running
binary's path, with symlinks resolved:

| Install | How it's recognised | What `rux update` does |
| --- | --- | --- |
| **Homebrew** | The binary resolves into a Homebrew prefix's `Caskroom` or `Cellar` (brew links `PREFIX/bin/rux` to `PREFIX/Caskroom/r-x/VERSION/rux`), or anywhere under a prefix only Homebrew uses (`/opt/homebrew`, `/home/linuxbrew/.linuxbrew`, or whatever `brew --prefix` says). | Runs `brew update`, then `brew upgrade --cask rex-agents/tap/r-x`, streaming their output. `--version` is refused: the tap only has its current release. |
| **Release archive** | Anything else, such as `~/.local/bin` or a plain file in `/usr/local/bin`. (`/usr/local` is Intel Homebrew's prefix, but other things use it too, so only its `Caskroom` and `Cellar` count as Homebrew.) | Downloads the archive for this OS and CPU, checks its SHA-256 against the release's `checksums.txt` (whose signature it checks first: see [signed checksums](#signed-checksums)), and replaces each binary next to `rux` (see below). |
| **Development build** | The version isn't a release (`development`, a snapshot). | Refuses, and says to install a release. |

### Replacing the binaries (archive installs)

- All four binaries are extracted to temporary files **in the same directory** and synced before any is swapped
  in. A checksum mismatch, a failed download or a binary missing from the archive leaves the old set untouched.
- Each is then swapped in with `rename(2)`, which is atomic. A process already running keeps its old file, and
  anything started afterwards gets the new one. The previous binary is kept beside it as `NAME.old` (a hard link
  made before the swap, so the binary is never missing). To roll back, `mv rux.old rux` and so on. If a swap fails
  halfway, the ones already swapped are put back.
- A binary that isn't beside `rux` is installed there too, unless another copy is on your `PATH`. That copy is
  left alone and named in the output (update it with its own `self-update`), because installing a second one would
  shadow it or be shadowed.
- If the directory isn't writable, you get the directory and what to do: run the update as a user who can
  (`sudo rux update`), or move the binaries somewhere you own.
- Each binary is a **new file** (created with `O_EXCL`), written byte for byte from the archive, so its signature
  stays valid. A file is never rewritten in place: macOS caches a binary's signature per file, and rewriting a signed
  binary can get it killed or held at launch.
- On macOS, every extended attribute is dropped from the staged binaries (`com.apple.quarantine`,
  `com.apple.provenance`), as the cask's postflight does, and `codesign --verify --strict` must pass before
  any is swapped in. One that fails leaves the old set untouched. `rox self-update` and `rix self-update` stage their
  binary the same way. If a binary hangs at launch anyway, see
  [troubleshooting installs](../getting-started/troubleshooting.md).

### Signed checksums

Each release from the first signed one on also has `checksums.txt.sig`, a [minisign](https://jedisct1.github.io/minisign/)
signature of `checksums.txt`. rux, rox, rix and rox-rex have the release public key built in, and before an update
downloads an archive they check `checksums.txt` against it, then the archive against `checksums.txt`.

- A release whose `checksums.txt.sig` is missing or doesn't verify is refused, and nothing changes. Releases from
  before signing have none: to install one of those, pass `--allow-unsigned` (`rux update --version vX.Y.Z
  --allow-unsigned`, or `rox self-update --allow-unsigned`), or set `RX_ALLOW_UNSIGNED=1`. The archive still has to
  match `checksums.txt`.
- An authority whose binary checks signatures doesn't offer a release until its `checksums.txt.sig` is uploaded.
- A build without a release key (development builds) skips the signature check and says so; the SHA-256 is still
  checked.
- The same check covers the guest runner a release build downloads from its release (see
  [serve](serve.md)).

To check a release by hand:

```sh
minisign -Vm checksums.txt -P <release public key>   # or: go run ./tools/signsum verify checksums.txt <key>
sha256sum --check --ignore-missing checksums.txt
```

The public key is `ReleaseKey` in `internal/selfupdate/releasekey.go`.

On macOS, a release built with the team ID (`MACOS_TEAM_ID`: see [how releases are signed](../getting-started/troubleshooting.md#how-releases-are-signed)) also requires each new binary's code signature to come from that Apple team
(`codesign --verify --strict -R='anchor apple generic and certificate leaf[subject.OU] = "TEAMID"'`). Without
`codesign`, or if it doesn't finish within 30 seconds, the update is refused.

### Restarting the authority

A running authority keeps running the old binary until it restarts, and keeps reporting the old version. After
updating, `rux update` offers to restart it (`rux authority stop`, then `rux authority start` from the new
binary). `--restart` does that without asking. Otherwise it prints the command. The other authorities in a pack
update on their own hosts: `rux update --check` lists the ones behind and the command each needs.

### rox and rix

`rox self-update` and `rix self-update` still exist (see [rix updates](../rix/updates-and-migration.md)) and
replace only their own binary. `rux update` keeps all four on the same release.

## API

| Endpoint | Returns |
| --- | --- |
| `GET /api/update` | This authority's status: `{"current","latest","available","method","command","url","checked","error","disabled"}`. `method` is `homebrew`, `archive` or `dev`. `command` is what to run on this host when `available`. `url` is the release notes. `checked` is when GitHub last answered (RFC 3339). |
| `POST /api/update` | Checks GitHub now (unless checks are off), then answers as `GET`. |
| `GET /api/pack` | Each authority's `host.update` is the same object. It is absent for an authority older than update checks. |
