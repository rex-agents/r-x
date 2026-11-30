---
sidebar:
  order: 2
---

# Guests and backends

A guest is a disposable machine (container, VM, cloud machine or sandbox) that rox boots, reaches over
SSH and runs a Rex server in. The backend decides what kind of machine it is.

`rox up [container|linux|macos|fly|railway|proxmox|proxmox-vm|proxmox-windows]` chooses a backend. Without the argument, rox uses
`"backend"` from `.rox.local.json`, then from `.rox.json` on the branch; with neither it stops and
asks you to choose one. See [Project settings](project-settings.md).

| Backend | What runs | User | Needs |
| --- | --- | --- | --- |
| `container` | a container from the `rox:linux` image (Debian, sshd, Rex, git, Docker) | `workspace` | an engine: Apple `container` (default on Apple Silicon Macs), `docker` (default elsewhere), or `podman` |
| `linux` | a Linux VM cloned from a Tart template | `admin` by default | an Apple Silicon Mac, Tart, and a template from `rox template linux` |
| `macos` | a macOS VM cloned from a Tart template | `admin` by default | the same, with `rox template macos` |
| `fly` | a Fly Machine with a volume for the home directory | `workspace` | the Fly CLI, logged in |
| `railway` | a Railway sandbox | `workspace` | the Railway CLI, logged in, and `railway.project` in the config |
| `proxmox` | an unprivileged LXC container on a Proxmox VE node, from a CT template | `workspace` | a Proxmox API token, `proxmox.url`, `node` and `template` in the config, and `ssh-keyscan`. See [Proxmox VE](proxmox.md) |
| `proxmox-vm` | a Linux VM on a Proxmox VE node, cloned from a cloud-init template VM | `workspace` | the same, with `proxmox.vm_template`, and the QEMU guest agent in the template |
| `proxmox-windows` | a Windows VM on a Proxmox VE node, installed unattended from Microsoft's ISO or cloned from a sysprepped template (experimental) | `workspace` | the same token and node, the Windows and virtio-win ISOs on the node (`proxmox-windows.windows_iso`, `virtio_iso`) or `windows_template`. See [Windows on Proxmox VE](proxmox-windows.md) |

## Details that differ

- **container.** `--engine container|docker|podman` (or `container.engine` in the config) picks the
  engine; the default is `container` on Apple Silicon macOS and `docker` everywhere else. The image
  is `rox:linux`, which rox builds with your engine the first time and again when its Containerfile
  changes. Docker and Podman containers get no sudo and are reached through a published loopback
  port (`127.0.0.1:PORT`), and restart with the runtime (`--restart unless-stopped`). Apple's
  containers each run in their own VM with their own IP, give `workspace` sudo, and run Docker inside
  the guest. `--image` uses another image; rox skips the pull for `rox:` images.
- **linux / macos.** Guests are Tart clones of a prepared template. [`rox template linux|macos`](templates.md)
  prepares the template and writes `linux.image`/`macos.image`, `user`, `identity` and `host_key`
  into the config; `rox up linux` fails and names `rox template linux` when they aren't set.
  `--image NAME` launches another template. Tart runs with `--no-graphics --no-clipboard`; its log
  is `tart.log` in the guest's state folder.
- **fly.** rox creates (once) a Fly app named `rox-` plus a hash of your account (or uses `fly.app`),
  builds rox's guest image on Fly's remote builder when the Containerfile changed, and runs a
  machine (default 2 CPUs, 4G memory, region `iad`, org `personal`, 10 GB volume mounted at
  `/home/workspace`). rox reaches it through `fly proxy`. `--cpus`, `--memory` and `--image` apply.
- **railway.** Sandboxes are sized by your Railway plan, so `--cpus`, `--memory`, `--image` and the
  corresponding config keys are refused. rox builds a sandbox template on first use. A Railway
  sandbox can't be stopped and started: `rox stop`/`rox start` tell you to use `rox down`.
- **proxmox / proxmox-vm.** rox drives the node through its REST API with an API token, so it runs on
  any machine that reaches port 8006 and the guests' network. A container is created from
  `proxmox.template` (unprivileged, `nesting=1`, DHCP on `vmbr0`); a VM is a full clone of
  `proxmox.vm_template` with cloud-init setting the `workspace` user, its key and DHCP. Defaults: 2 CPUs,
  4G memory, 16 GB disk; `--cpus`, `--memory` and `--image` (a CT template volume, or a template VMID or
  name) apply. rox pins the SSH host key only when it matches what Proxmox reports (the fingerprint in
  the container's create log, or the VM's key read through the guest agent), then installs Git, curl
  and sudo and sets up `workspace` over SSH, so stock templates work. There are no project images.
  rox checks the VMID still holds a guest with the workspace's name before it stops or deletes
  anything. See [Proxmox VE](proxmox.md) for the node setup.
- **proxmox-windows.** An unattended install from an answer disc rox writes, or a clone of a template
  that `rox template proxmox-windows` builds. The answer disc's first-logon script installs the QEMU
  guest agent, OpenSSH Server and Git for Windows, and rox pins the host key the agent reads. rox's
  commands run in the guest as encoded PowerShell, whatever sshd's default shell. Projects,
  `.rox.sh`, `rox cp`, `rox shell`, Rex and rix's credential push don't work in Windows guests yet;
  see [Windows on Proxmox VE](proxmox-windows.md) and docs/research/windows-guests.md.

## Guest phases

A guest has a *phase* (`starting`, `ready`, `failed`, `removing`; shown by [`rox ls`](managing-guests.md#rox-ls)) and is `stopped`
after [`rox stop`](managing-guests.md#rox-start-stop-reconnect).
