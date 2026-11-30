---
sidebar:
  order: 8
---

# Windows on Proxmox VE

> **Status: spike, untested on real hardware.** Everything here is built against a fake of the
> Proxmox API and Microsoft's documentation. [What's verified](#whats-verified-and-what-isnt) lists
> what has and hasn't run. Expect to adjust things on the first real install.

The `proxmox-windows` backend runs Windows 11 (or Windows 10) VMs on a Proxmox VE node. It uses the
same API token and `proxmox` config section as [`proxmox` and `proxmox-vm`](proxmox.md). A guest
starts in one of two ways:

- **Unattended install.** rox installs Windows from Microsoft's ISO, with an answer disc it writes
  itself. This takes 20–40 minutes.
- **Template clone.** rox clones a template VM that such an install generalized with sysprep. This
  takes a few minutes. `rox template proxmox-windows` builds the template.

```sh
rox template proxmox-windows      # once: install, sysprep, convert to a template, set windows_template
rox up proxmox-windows --no-project
rox shell rv-host-…               # PowerShell in the guest
```

Either way the guest ends up with:

- a local administrator `workspace`, which logs in with the guest's own SSH key
- the QEMU guest agent and the VirtIO drivers
- OpenSSH Server, with a firewall rule for port 22 and the default shell you choose
- Git for Windows, which Claude Code's Bash tool needs

rox pins the SSH host key only after it matches the key file the guest agent reads from
`C:\ProgramData\ssh`, as it does for Linux VMs.

Running [rux](../rux/index.md) threads in these guests is experimental. See
[Agents](#agents-and-rux-threads).

## Before the first launch

### 1. ISOs on the node

Upload two ISOs to an ISO storage on the node, such as `local` (Datacenter → Storage → ISO Images →
Upload):

| ISO | Where from |
| --- | --- |
| Windows 11 (or 10), x64 | [Microsoft's Windows 11 download](https://www.microsoft.com/software-download/windows11), or the [Windows 11 Enterprise evaluation](https://www.microsoft.com/evalcenter/evaluate-windows-11-enterprise) (90 days, no key) |
| virtio-win | the [Fedora virtio-win stable ISO](https://fedorapeople.org/groups/virt/virtio-win/direct-downloads/stable-virtio/virtio-win.iso). Use a recent one (0.1.240 or later): rox runs its `virtio-win-guest-tools.exe` |

rox uploads each guest's answer disc to the storage `iso_storage` names (default `local`). It
deletes the disc once the guest is set up, because the disc holds the user's password.

### 2. Token privileges

On top of what [proxmox-vm needs](proxmox.md), the API token needs these (from the API viewer's permission notes, unverified):

- `Datastore.AllocateTemplate` on the ISO storage, to upload and delete answer discs
- `Datastore.AllocateSpace` on the VM storage, for the EFI and TPM state disks
- `VM.Config.CDROM`, `VM.Config.HWType` and `VM.Console`, the last for `sendkey`
- `VM.Allocate` and `VM.Clone`, which `proxmox-vm` needs too

### 3. Config

Add a `proxmox-windows` section beside `proxmox` in the [rox config](configuration.md). The `proxmox`
section's `url`, `node`, `token_file`, `fingerprint`, `storage`, `bridge`, `vlan`, `pool`, `disk` and
`full_clone` apply here too, and this section can override any of them.

```json
{
  "proxmox": { "url": "https://pve.example.net:8006", "node": "pve", "token_file": "~/.config/rox/proxmox-token" },
  "proxmox-windows": {
    "windows_iso": "local:iso/Win11_24H2_English_x64.iso",
    "virtio_iso": "local:iso/virtio-win.iso",
    "edition": "Windows 11 Pro"
  }
}
```

| Setting | Default | What it does |
| --- | --- | --- |
| `windows_iso`, `virtio_iso` | (required to install) | ISO volumes, as `STORAGE:iso/FILE.iso` |
| `windows_template` | none | VMID or name of a generalized template VM. When set, guests clone it and skip the install. `--image` overrides it |
| `iso_storage` | `local` | storage that takes the uploaded answer discs. It must allow ISO content |
| `edition` | none | the install.wim image to install, by name, such as `Windows 11 Pro` or `Windows 11 Enterprise Evaluation`. List the names with `dism /Get-WimInfo /WimFile:D:\sources\install.wim` |
| `image_index` | `1` | the image by number instead of `edition` |
| `product_key` | none | entered during setup. See [Licensing](#licensing) |
| `ostype` | `win11` | Proxmox's OS type: `win11` or `win10` |
| `virtio_version` | `w11` | the virtio-win driver folder: `w11`, `w10`, `2k22`, `2k25` |
| `tpm` | `true` | add a TPM 2.0 state disk. Windows 11 needs one |
| `bypass_checks` | `false` | set Windows Setup's LabConfig TPM, Secure Boot and RAM bypasses, for a VM without a TPM |
| `cpu` | `x86-64-v2-AES` | the CPU type. Windows 11 24H2 needs POPCNT and SSE4.2, which `kvm64` lacks. `host` works too |
| `shell` | `powershell` | OpenSSH's default shell: `powershell` (5.1), `pwsh` (installs PowerShell 7), `cmd`, or `bash` (Git for Windows). rox's own commands work with any of them |
| `locale`, `timezone` | `en-US`, `UTC` | the install's locale and Windows time zone name |
| `openssh_msi` | a pinned Win32-OpenSSH release | fallback MSI when the `OpenSSH.Server` capability can't install, such as with no Windows Update access |
| `install_timeout` | `5400` (90 min) | seconds for the install, or for a clone's first boot |

Windows guests default to 4 CPUs, 8G of memory and a 64 GB disk. Set `cpus`, `memory` and `disk`, or
pass `--cpus` and `--memory`, to change them.

## How a launch goes

1. rox makes a login key and a random password for `workspace`. It keeps the password in the
   guest's state folder as `windows-password`, readable only by you, for the Proxmox console or RDP.
2. rox writes the answer disc and uploads it as `rox-answer-ID.iso`. The disc is an ISO 9660 image
   with Joliet names, built in Go, with no external tool. It holds:
   - `autounattend.xml`:
     - **windowsPE:** loads the VirtIO SCSI, block and network drivers from the virtio-win disc,
       wipes disk 0, lays out EFI (100 MB), MSR (16 MB) and Windows on the rest, picks the edition,
       accepts the EULA and, if set, enters the product key.
     - **specialize:** sets the computer name to `rv-` and the guest's 12-hex id, turns on long
       paths, and turns off the network discovery prompt.
     - **oobeSystem:** skips every OOBE page, creates `workspace` as an administrator, and logs it in
       once automatically to run the setup script.
   - `rox-setup.ps1`, which runs at that first logon. It logs to `C:\ProgramData\rox\setup.log`
     and records its current step in `C:\ProgramData\rox\step`. It:
     1. installs the virtio-win guest tools and the QEMU guest agent
     2. installs OpenSSH Server, as the `OpenSSH.Server` capability or else the Win32-OpenSSH MSI
     3. installs Git for Windows, and PowerShell 7 if `shell` is `pwsh`
     4. writes the login key to `C:\ProgramData\ssh\administrators_authorized_keys` and
        `~\.ssh\authorized_keys`, with ACLs set by SID so localized group names don't matter
     5. sets the default shell, opens port 22 in the firewall, and starts sshd, which makes its
        host keys
     6. turns off automatic logon, password expiry and sleep
     7. writes `C:\ProgramData\rox\ready`, or `C:\ProgramData\rox\failed` with the reason
3. **Install:** rox creates a q35 VM with these settings, then starts it:
   - firmware: OVMF (UEFI) with Microsoft's Secure Boot keys enrolled (`pre-enrolled-keys=1`) and
     a TPM 2.0
   - storage: VirtIO SCSI (`virtio-scsi-single`, IO thread, discard)
   - network: VirtIO
   - CD drives: the Windows ISO on `ide2`, virtio-win on `sata0`, the answer disc on `sata1`
   - boot order `scsi0;ide2`

   Windows' UEFI loader asks to "press any key to boot from CD or DVD", so rox presses Enter
   through the API (`sendkey`) for the first 20 seconds.

   **Clone:** rox clones the template instead, attaches the answer disc with only the specialize
   and oobeSystem passes, and grows the disk if `disk` asks for more.
4. rox waits, through the guest agent, for the ready marker, showing each step. A `failed` marker,
   or a VM that stops, ends the wait with the reason.
5. rox reads the guest's address from the agent. It skips loopback and 169.254 addresses.
6. rox pins the host key after the network's key matches the one the agent read.
7. rox ejects the discs and deletes the answer disc.

After that rox checks the guest with `$env:OS`, not `uname`, and runs the `prepare` stage from
`bootstrap.ps1`, the PowerShell counterpart of `bootstrap.sh`. Guest paths use forward slashes, as
in `C:/Users/workspace/.rox/NAME`.

## Building a template

```sh
rox template proxmox-windows [--name rox-win11]
```

This does an install with a setup script that ends differently. After setting up the guest, the
script:

1. removes the keys and host keys
2. deletes the cached answer file in `C:\Windows\Panther`, which would override the clone's disc
3. runs `sysprep /generalize /oobe /shutdown`

When the VM stops, rox ejects the discs and converts it to a template (`POST /qemu/ID/template`). It
then sets `proxmox-windows.windows_template` to the template's VMID. Each clone generalizes again
from OOBE, with its own SID, computer name and host keys.

The template keeps the guest agent, OpenSSH Server and Git for Windows, so a clone's setup script
skips their installs. To bake more into the template (Node, Visual Studio Build Tools, Windows
updates), install it in the VM before sysprep. In this spike that means editing the setup script's
`Extra` hook (`winunattend.Config.Extra`), or building the template by hand with the same final
steps. rox has no flag for it yet.

Sysprep refuses to generalize when a Store app was updated for one user but not provisioned for all.
That happens when Windows Update runs during the install. If the template build fails at sysprep,
see `C:\Windows\System32\Sysprep\Panther\setupact.log` in the VM. The usual fix is
`Remove-AppxPackage` for the package that log names.

## Licensing

rox doesn't license Windows. These are the choices:

- **Evaluation media.** Windows 11 Enterprise evaluation installs without a key and runs for 90 days.
  Leave `product_key` unset and set `edition` to `Windows 11 Enterprise Evaluation`. Evaluation
  media can't be upgraded to a full license in place.
- **Retail or volume media with your key.** Set `product_key`. Setup activates when the guest
  reaches Microsoft (retail or MAK) or your KMS host.
- **Retail media with no key.** Setup stops at the product key page, because the answer file has
  no key. Either give a key, or use Microsoft's published generic or KMS client setup key for the
  edition. That installs the edition unactivated, and activating it later is on you.

Each VM is a Windows installation that needs its own license under Microsoft's terms, including each
clone of a template. Check what your agreement covers for virtualized and short-lived machines.

## Agents and rux threads

`rox up proxmox-windows --agents claude` installs Claude Code with its native Windows installer
(`install.ps1`) and skips its onboarding. `docs/research/windows-guests.md` lists what else works,
what is stubbed, and every place rox and rux still assume a Unix guest.

Rux threads in Windows guests are off unless the authority runs with `RUX_EXPERIMENTAL_WINDOWS=1`.
With it on, `proxmox-windows` becomes a runtime, and rux starts the thread's runner like this:

1. rux builds the Windows runner, `rux-windows-amd64.exe`, as `make install` does.
2. After `rox up`, rux runs a PowerShell script through `rox exec`. The script downloads the runner
   and registers it as a scheduled task of `workspace`'s (S4U logon, restarted at boot).
   Windows' OpenSSH ends whatever an SSH session started when the session closes, so a background
   process alone wouldn't survive.

## What's verified and what isn't

Checked here, in tests:

- **autounattend.xml:** well-formed (`xmllint`, Go's XML parser); the passes, components, driver
  paths and partition layout are present; the password encoding decodes back.
- **The answer ISO:** `isoinfo`, `bsdtar` and `xorriso` read both its ISO 9660 and Joliet trees,
  and `autounattend.xml` comes back intact under its long name.
- **The PowerShell:** `rox-setup.ps1` (install and template forms), `bootstrap.ps1` and rux's runner
  script parse with PowerShell 7's parser. `bootstrap.ps1`'s `prepare` stage, and rox's
  encoded-command and stdin-script wrappers, run under PowerShell 7 on Linux. Arguments with
  quotes, spaces, `$` and `;` arrive intact.
- **A launch against a fake Proxmox API:**
  - `rox up` → stop → start → down, for an install and for a clone
  - `rox template proxmox-windows`
  - create parameters, answer disc upload and delete, sendkey, the agent wait, the setup-failure
    report, host-key pinning, and ejecting the discs
- **Builds:** `GOOS=windows` for every package, including `rux`.

Not verified, so try these first on real hardware:

- **Proxmox API details:**
  - the multipart upload: `filename` as the file part, and `checksum` with `checksum-algorithm`,
    which need PVE 7.2 or later
  - `sendkey` as PUT, and `delete=sata1,sata0` with `ide2=none,media=cdrom` to eject the discs
  - whether `pre-enrolled-keys=1` is enough for Secure Boot
- **Boot and Windows Setup:**
  - whether 20 seconds of Enter presses catch the CD's boot prompt, which may need other timing
  - drive letters: the driver paths list D: through I: on the assumption that Setup skips missing
    paths
  - whether Windows 11 24H2's new Setup honours every windowsPE setting rox uses. It is known to
    fall back to the old Setup when an answer file is present
- **The first-logon script:**
  - whether `FirstLogonCommands` finds the script with the `for %d in (D … I)` drive search
  - `virtio-win-guest-tools.exe /install /passive /norestart`
  - `Add-WindowsCapability` with and without internet. It can hang offline, which is what
    `openssh_msi` is for
  - whether sshd makes its host keys on first start
  - the Git for Windows installer flags
- **The pinned downloads:** Git 2.47.1, PowerShell 7.4.6 and Win32-OpenSSH 9.8.1 URLs. Update them
  if they've moved.
- **The template path:**
  - sysprep in the template's script
  - whether a clone reads `autounattend.xml` from the answer disc in specialize and oobeSystem.
    The implicit answer-file search covers removable media, and rox deletes the Panther copy that
    would take precedence
- **Unix-side tools:** `ssh-keyscan` and OpenSSH logins against Windows' sshd with PowerShell as
  the default shell.
- **rux threads:** the scheduled task, the runner's lock and process handling on Windows, and
  Claude Code finding Git Bash.
