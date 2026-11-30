# Spike: agents in Windows guests

Date: 2026-11-30. Branch `spike/proxmox-windows`, on top of `spike/proxmox`. No Windows machine or
Proxmox node was available. Everything was built against a fake of the Proxmox API, checked with
PowerShell 7 on Linux, and cross-compiled with `GOOS=windows`. Whatever no test here ran is marked
**unverified**. [Windows on Proxmox VE](../rox/proxmox-windows.md) covers the backend itself.

## Verdict

rox can make and reach Windows guests. Running a rux thread with Claude Code in one is a prototype
that compiles and whose scripts parse, but it has never run.

The biggest blockers left, worst first:

1. **rux's guest-side plumbing is POSIX shell.** Restarting a runner after sleep, shared guests,
   sub-agents, rix's credential push and `rox shell`/`rox cp` all pipe `sh -c` scripts into the
   guest. Each needs a PowerShell path (Option A below), or Git Bash as sshd's default shell
   (Option B below).
2. **There is no Rex in a Windows guest.** rox-rex, Rex sessions, the in-guest tailnet node and
   `rox up … -- COMMAND` all depend on Rex, which rex-guest.sh only installs on Linux. rux works
   around this for the runner with a scheduled task.
3. **Credentials.** rix writes `~/.rox/agents.env` as POSIX `export` lines, which PowerShell never
   reads. The workaround is the authority's model proxy (`--model-proxy`, `--credentials=false`),
   where the runner sets the model's environment itself.
4. **Runner self-upgrade** renames over the running executable and then re-execs. Windows can't
   replace a running exe that way, so `ExecReplace` instead runs the new binary as a child.
   That's **unverified**, and a scheduled-task runner would rather exit and let the task restart it.
5. **Releases ship no Windows binaries.** `.goreleaser.yml` builds darwin and linux only, and
   selfupdate expects `.tar.gz` archives with a `rux` entry. The Windows runner exists only as a
   development build beside rux (`make install` now builds `rux-windows-amd64.exe`).
6. **NTFS ignores modes.** Secrets in files that are 0600 on Unix (`~/.rux/THREAD`,
   `~/.rox/agents.env`, `~/.codex/auth.json`) are readable by anyone the profile's ACL allows.
   Under `C:\Users\workspace` that's the user, SYSTEM and Administrators, which is acceptable for a
   single-user guest but isn't the same guarantee.

## What works, what's stubbed

| Piece | State |
| --- | --- |
| Unattended install, answer ISO, upload, guest-agent wait, host-key pinning, eject (`proxmox-windows` backend) | built and tested against the fake API; **unverified** on Proxmox |
| Clone from a sysprepped template, `rox template proxmox-windows` | built and tested against the fake API; **unverified** |
| rox's commands in the guest: every `guestRun`/`remoteCommand` argv becomes `powershell -EncodedCommand`, which runs the same under PowerShell, cmd or Git Bash as the default shell | working: runs under PowerShell 7 here; **unverified** against Windows' sshd |
| `checkGuestOS` (`$env:OS` = `Windows_NT`), `guestReachable` (`true` → `exit 0`) | working (fake) |
| Bootstrap `prepare` stage (`bootstrap.ps1`): forward-slash paths that `Guest.Base()`/`Home()` split | working: runs under PowerShell 7 |
| Bootstrap `agents` stage: Claude Code through `install.ps1`, onboarding skipped | written, parses; **unverified**. Codex is refused |
| Bootstrap `clone`, `local`, `setup` (`.rox.sh`), `bake` stages | **stubbed**: the stage fails with "no STAGE stage for Windows guests yet" |
| Git agent forwarding (`ln -sfn $SSH_AUTH_SOCK`) | **not done**. Windows forwards the agent as a named pipe. rux doesn't need it: it passes `--no-git-agent` |
| `rux` builds for Windows (`GOOS=windows go build ./...`) | working: process, lock, exec, statfs and access calls sit behind `internal/sys/proc_{unix,windows}.go` and `internal/rux/disk_{unix,windows}.go`. Unix behavior is unchanged |
| rux serves `rux-windows-amd64.exe` (`guestOS` maps `Windows_NT`/`MINGW*`) | working (unit tests) |
| rux starts a thread's runner as a scheduled task through `rox exec` | written and tested (argv quoting round-trips CommandLineToArgvW rules, the script parses); **unverified** |
| `proxmox-windows` rux runtime | offered only with `RUX_EXPERIMENTAL_WINDOWS=1` |
| Runner's flock (`LockFileEx`), process checks (`OpenProcess`), kill (`taskkill /T`) | compile; **unverified** |
| Claude Code's Bash tool | depends on Git for Windows, which the setup script installs; **unverified** that Claude Code finds it at its default path |
| rix credential push, skills/settings sync | **not done** (POSIX `sh` scripts). Use the model proxy |
| Rex, rox-rex sessions, tailnet node in the guest | **not done** |

## Audit: where rox and rux assume a Unix guest

Severity: **blocker** means a rux thread with Claude Code can't run at all; **major** means a feature
is broken. "Fixed" means fixed on this branch for Windows guests, behind `Guest.OS == "windows"`
or a build tag, so Linux is untouched.

### rox: launch and boot

| Where | Assumption | On Windows | Severity |
| --- | --- | --- | --- |
| `rox/backend.go` `backendFor` | every VM is Tart | no way to boot Windows | blocker, **fixed** (proxmox-windows) |
| `rox/ssh.go` `remoteCommand` | argv POSIX-quoted (`sys.Quote`) and handed to sshd's shell | cmd and PowerShell misparse `'…'` | blocker, **fixed** (encoded PowerShell) |
| `rox/ssh.go` `checkGuestOS` | `uname -s` = Linux or Darwin | no `uname` | blocker, **fixed** |
| `rox/ssh.go` `guestStage` | `bash -s -- STAGE` with bootstrap.sh on stdin | no bash | blocker, **fixed** for prepare and agents (bootstrap.ps1) |
| `rox/lifecycle.go` `bootGuest` | prepare's paths start with `/` and have no `:` | rejects `C:\…` | blocker, **fixed** (`validGuestPaths`) |
| `rox/guest.go` `Base`/`Home` | `path.Dir` on the socket path | backslashes don't split | major, **fixed** (forward slashes) |
| `rox/ssh.go` `guestReachable` | runs `true` | no such command, so the guest looks unreachable | major, **fixed** |
| `rox/backend.go`, `template.go` | host key from `cat /etc/ssh/ssh_host_ed25519_key.pub` | key lives in `C:\ProgramData\ssh` | blocker, **fixed** (guest agent `file-read`) |
| `rox/proxmox.go` `setupProxmoxGuest` | bash setup script over SSH, with apt/dnf, useradd, sudoers and sshd_config.d | none of it exists | blocker, **fixed** (the answer disc does it; the Windows backend never calls it) |
| `rox/template.go` | Tart templates: sudo, apt, systemctl, chpasswd | n/a | n/a, **fixed** (`rox template proxmox-windows`) |
| `assets/guest/bootstrap.sh` | PATH with `:`, `/usr/local/bin`, `/opt/homebrew/bin` | wrong separator and folders | major, **fixed** in bootstrap.ps1 |

### rox: projects, `.rox.sh`, files, shells

rux starts guests with `--no-project`, so this section is off its critical path, except
`--local` projects.

| Where | Assumption | On Windows | Severity |
| --- | --- | --- | --- |
| `rox/lifecycle.go` `provisionProject` | `filepath.Join(g.Home(), id)` on the launcher | separators and mixed paths | major |
| `rox/lifecycle.go`, `images.go`, `project.go` | `bash -c 'umask 077; mkdir -p "${1%/*}" && cat > "$1"'` writes files | no bash, umask or cat | major |
| `bootstrap.sh` clone | `[[ -S $SSH_AUTH_SOCK ]]`, `GIT_SSH_COMMAND='ssh -F /dev/null …'`, `printf %q` | no socket test; `/dev/null` is `NUL` | major, stubbed |
| `bootstrap.sh` local | `read -d ''`, `tar -xf`, `rm -rf` | needs bash and tar (Windows has bsdtar) | major, stubbed |
| `bootstrap.sh` setup/bake | `bash .rox.sh`, `REX_SERVER=unix://…` | `.rox.sh` assumes bash. A Windows hook would be `.rox.ps1`, or `.rox.sh` under Git Bash. Git's `core.autocrlf` may also check `.rox.sh` out with CRLF | major, stubbed |
| `rox/project.go` | `git -C`, `path.Join(workspace, ".git", "rox-local")` | path.Join is fine with forward slashes | minor |
| `rox/commands.go` `copyScript` (`rox cp`) | `bash -c`, `umask`, `chmod`, `$$`, `mv -f` | broken | major |
| `rox/commands.go` targets | `path.IsAbs` for guest targets | `C:/…` treated as relative | major |
| `rox/commands.go` `rox shell` | `env … sh -c 'cd "$1" && exec "${SHELL:-/bin/sh}" -l'` | broken. `rox shell` with no project goes through `remoteCommand`, which needs a tty variant that runs the default shell | major |
| `rox/commands.go` `rox exec` | argv through `sys.Quote` | **fixed** through `remoteCommand` | blocker, fixed |

### rox: Git agent forwarding

| Where | Assumption | On Windows | Severity |
| --- | --- | --- | --- |
| `rox/ssh.go` `gitAgentScript` | `ln -sfn "$SSH_AUTH_SOCK" "$1" && exec tail -f /dev/null` | Windows forwards the agent as a named pipe, which can't be symlinked to a fixed path | major |
| `rox/commands.go`, `rex-guest.sh` | `SSH_AUTH_SOCK=<base>/git-agent.sock` | same | major |

### Rex and rox-rex

| Where | Assumption | On Windows | Severity |
| --- | --- | --- | --- |
| `assets/guest/rex-guest.sh` | exits 3 unless `uname -s` is Linux; `curl install.sh`, `sudo`, `/usr/local/bin/rex`, `nohup rex server run --listen unix://…` | no Rex | blocker for `rox up -- COMMAND`; rux works around it |
| `roxrex/guest.go`, `relay.go` | `sh -c 'export PATH=…; exec "$@"'`, `bash -c <rex-guest.sh>`, `unix://` sockets | broken | major |
| `roxrex/hook.go` `sessionFor` | `rex new -c <posix cwd> --keep-open -- bash -lc RUNNER` starts rux's runner | the runner never starts | blocker, **worked around** (scheduled task) |
| `roxrex/tailnet.go` | tailscale runs inside the guest's Rex server | no tailnet node in the guest. Proxmox guests reach rux over the LAN or a tailnet the node joins | major |

### rix credentials

| Where | Assumption | On Windows | Severity |
| --- | --- | --- | --- |
| `rix/guest.go` | `rox exec NAME --stdin -- sh -c <rix-guest.sh> rix ACTION` | no sh | blocker unless the model proxy is used |
| `rix/push.go` | `agents.env` as `export VAR='…'` lines | only a POSIX shell sources it | blocker (same) |
| `rix-guest.sh` | `umask`, `/proc/PID/stat`, `ps -o lstart`, `kill -0`, symlink locks, `tar`, `base64 -d` | not available | major |
| `bootstrap.sh` `hook_env` | `.profile`, `.bashrc` and `.zshenv` source `~/.rox/NAME.env` | PowerShell's `$PROFILE` doesn't | major |

### rux: thread start and agent execution

| Where | Assumption | On Windows | Severity |
| --- | --- | --- | --- |
| `rux/server.go` `provisionRox` | `rox up … -- bash -lc RUNNER` | no bash, no Rex session | blocker, **fixed** (`startWindowsRunner`) |
| `rux/server.go` `runnerCommand` | `curl`, `$(uname -s)`, `chmod +x`, `mv -f`, `exec`, `$HOME/.local/bin/rux-runner` without `.exe` | each step fails | blocker, **fixed** (`windowsRunnerScript`) |
| `rux/runnerbin.go` | `guestOS` maps everything but darwin to linux, names have no `.exe` | Windows got the Linux ELF | blocker, **fixed** |
| `rux/runtimes.go` `provisionShared` | `sh -lc "command -v claude"`, `nohup bash -lc … &` | dies with the SSH session | blocker for shared guests (refused for Windows) |
| `rux/sleep.go` | the same nohup relaunch, `set -a; . ~/.rox/agents.env` | waking from sleep is broken | major |
| `rux/upgrade.go` | `pkill -f`, nohup; rename over the running exe, then `syscall.Exec` | broken | major. Exec is **fixed** to compile (`sys.ExecReplace`); the rename is unverified |
| `rux/localdir.go` | `guestCheckoutDir` = `$HOME/<slug>` | not expanded | major (local projects refused for Windows) |
| `rux/runner.go` | `syscall.Flock` | compile error | blocker, **fixed** (`sys.Flock` → `LockFileEx`) |
| `rux/runner.go` `startAgent` | `exec.Command("claude", …)` | fine: `LookPath` honours `PATHEXT` | ok |
| `rux/runner.go` `setupGitEnv` | credential helper `!'<exe>' git-credential` | runs under Git for Windows' sh, but the path has backslashes | minor |
| `rux/runner.go` `binDir` | `os.Symlink` to `rux` for `rux share` and friends | symlinks need Developer Mode or admin, and the target needs `.exe` | major |
| `harness/codex.go`, `harness/exec.go`, `rux/tools.go` | `Setpgid`, `Kill(-pid)` | compile error | blocker, **fixed** (`sys.GroupAttr`, `sys.KillGroup` → `taskkill /T`) |
| `harness/tools.go` | the harness's "bash" tool runs `sh -c`; grep uses `command -v rg`, `/dev/null` | the harness engine's tools are broken (the Claude Code engine is unaffected) | major |
| `rux/disk.go` | `syscall.Statfs` | compile error | blocker, **fixed** (`GetDiskFreeSpaceEx`) |
| `rux/agents.go`, `authority.go`, `localagent.go`, `sandbox.go`, `authtui` | `Setsid`, `syscall.Exec`, `Kill` | compile errors (host-side features) | blocker for compiling, **fixed** |
| `rux/agents.go` sub-agents | `sh -lc "command -v …"`, `cd "$HOME"/…`, `base64 -d`; the typer expects a POSIX prompt | sub-agents in Windows guests are broken | major |
| `rux/share.go` | `findChromium` installs with apt and sudo | `rux screenshot` is broken | minor |
| `sys/exec.go`, `sys/files.go` | `Setsid`, `syscall.Exec`, `Stat_t`, `Flock`, `Kill` | compile errors | blocker, **fixed** |
| `selfupdate` | `.tar.gz` per GOOS, entry named `rux`, `syscall.Exec`, `syscall.Access` | no Windows release archives | major. Compiles (**fixed**); releases not done |
| `.goreleaser.yml` | `goos: [darwin, linux]` | no Windows runner in releases | blocker for released builds |

## Options for the rest

**A. PowerShell twins of each guest script.** This is what this branch started:

- `bootstrap.ps1` beside `bootstrap.sh`
- `remoteCommand` sending `-EncodedCommand`
- a Windows branch wherever rux builds a shell script

It's the most native option: no extra runtime, and Windows paths and services. The cost is two
copies of every guest-side script, and rix's sync (`rix-guest.sh`) is the largest of them.

**B. Git Bash as sshd's default shell** (`shell: bash`). The existing scripts would mostly run as
they are, because `sys.Quote` and `bash -s` work. These still need changes:

- paths (`/c/Users/…` against `C:\…`)
- `uname -s` (`MINGW64_NT-…`)
- sockets and symlinks
- `nohup` against session job objects
- `.exe` names

It's the quicker route to more features, but the abstraction leaks wherever a native program sees a
MSYS path. A mix would work: keep rox's own commands encoded (as now), and let rix and rux's scripts
run under Git Bash.

**C. Move guest-side logic into the runner.** The runner is already a Go binary that builds for
Windows, so `rux runner` subcommands could do rix's sync and rux's relaunch, and the shell scripts
would go away for every OS. This is the most work, and the cleanest result.

## Decisions for the user

- **Licensing.** Choose evaluation media (90 days, no key), your own retail, MAK or KMS keys, or
  retail media left unactivated. Each clone counts as an install. See
  [Licensing](../rox/proxmox-windows.md#licensing).
- **ISO sourcing.** rox doesn't download ISOs: you upload Microsoft's ISO and virtio-win to the node
  once. rox could fetch virtio-win itself (Proxmox's `download-url` API) if you want.
- **Default shell.** PowerShell 5.1 (the default, always there), PowerShell 7, cmd, or Git Bash.
  rox works with any of them. The choice matters for option B above and for people using
  `rox shell`.
- **Which path for the remaining scripts:** A, B or C above.
- **Releases.** Whether to add `windows/amd64` to goreleaser (a `.zip` with `rux.exe`) and teach
  selfupdate to read it.
- **Runner lifetime.** A scheduled task per thread (now), or one long-lived Windows service that
  runs every thread's runner.
