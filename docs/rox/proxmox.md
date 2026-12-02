---
sidebar:
  order: 7
---

# Proxmox VE

The `proxmox` and `proxmox-vm` backends run guests on a [Proxmox VE](https://www.proxmox.com/en/proxmox-virtual-environment)
node. rox drives the node through its REST API (`https://HOST:8006/api2/json`) with an API token, so
it doesn't need `pct` or `qm`, or to run on the node. Any machine that reaches the node's port 8006
and the guests' network over SSH can launch them.

| Backend | What runs | Starts from |
| --- | --- | --- |
| `proxmox` | an unprivileged LXC container | a CT template (`vztmpl`), such as Debian 12 standard |
| `proxmox-vm` | a Linux VM (QEMU) | a full clone of a template VM with cloud-init and the QEMU guest agent |

```sh
rox up proxmox            # an LXC container
rox up proxmox-vm         # a Linux VM
rox up proxmox-vm --cpus 8 --memory 16G --image 9001   # another template VM, bigger
```

Both get the `workspace` user, with sudo and your guest's login key, so everything after boot works as
on other backends: projects, agents, hooks, funnels, `rox stop`/`start`/`down`. `rox stop` shuts the
guest down (forcing it off after 60 s); `rox down` stops it and deletes it with its disks.

## How a launch goes

1. rox asks the node for a free VMID (`/cluster/nextid`) and creates the guest, asking again if
   another launch took that VMID first. The guest's name, description and `rox` tag say which
   workspace it is.
   - **Container:** `POST /nodes/NODE/lxc` with the template, `unprivileged=1`, `features=nesting=1`,
     DHCP on the bridge, and a new per-guest login key as root's `ssh-public-keys`.
   - **VM:** a full clone of the template (`/qemu/ID/clone`), then cloud-init: `ciuser=workspace`, the
     login key in `sshkeys`, `ipconfig0=ip=dhcp`, CPUs, memory, `agent=1`; the boot disk is grown to
     `disk` GB if it's smaller.
2. rox starts it and finds its IPv4 address: from `/lxc/ID/interfaces` for a container, from the
   guest agent's `network-get-interfaces` for a VM (skipping loopback, Docker and Tailscale).
3. rox pins its SSH host key, but only if the key the network offers matches what Proxmox itself
   reports. For a container that's the ed25519 fingerprint Proxmox prints in the create task's log
   when it makes the container's host keys; for a VM, the key file read through the guest agent
   (`agent/file-read`). A key that doesn't match is never pinned, and the launch fails.
4. Over SSH (as root in a container, as `workspace` with sudo in a VM) rox installs Git, curl, sudo
   and the rest of what its bootstrap needs, creates `workspace` if needed, gives it the login key
   and passwordless sudo, turns on lingering, and allows only key logins. In a container it then takes
   the login key off root.

Guests reach [rux](../rux/index.md) and your other devices over the tailnet, as Fly and Railway
guests do: set up [Tailscale](funnels-and-tailscale.md) with `rox config tailscale` and the `rox-rex`
hook. There are no project images on Proxmox, so `.rox.sh` runs at each launch.

## Configuration

In the [rox config](configuration.md) on the machine that launches guests:

```json
{
  "proxmox": {
    "url": "https://pve.example.net:8006",
    "node": "pve",
    "token_file": "~/.config/rox/proxmox-token",
    "fingerprint": "5A:3C:…:91",
    "storage": "local-lvm",
    "bridge": "vmbr0",
    "template": "local:vztmpl/debian-12-standard_12.7-1_amd64.tar.zst",
    "vm_template": 9000
  },
  "proxmox-vm": {"cpus": 4, "memory": "8G", "disk": 32}
}
```

| Setting | Meaning |
| --- | --- |
| `url`, `node` | required: the node's API and its name (`pvesh get /nodes`, or the tree in the web UI) |
| `token_file` | a file holding the token as `USER@REALM!TOKENID=SECRET`, `chmod 600`. `ROX_PROXMOX_TOKEN` in the environment overrides it |
| `fingerprint` | the SHA-256 fingerprint of the node's TLS certificate, which Proxmox signs itself. Without it the system's CAs must trust the certificate, or set `insecure: true` (not recommended) |
| `template` | the CT template volume for `proxmox`; `--image` overrides it |
| `vm_template` | the template VM's VMID (or name) for `proxmox-vm`; `--image` overrides it |
| `storage` | where container root disks and full clones go (default `local-lvm`) |
| `bridge`, `vlan` | the network bridge (default `vmbr0`) and VLAN tag. A VM keeps its template's network unless you set `bridge` |
| `pool` | a resource pool to put guests in |
| `cpus`, `memory`, `disk` | defaults: 2 CPUs, `4G`, 16 GB. `--cpus` and `--memory` and a branch's `.rox.json` (`"proxmox": {"cpus": 4}`) override `cpus` and `memory` |
| `full_clone` | `false` makes linked clones of the template VM, which are quicker but keep depending on it |
| `nesting` | `false` leaves `features=nesting=1` off containers, for a token that may not set it |
| `trust_scanned_host_key` | `true` lets a container launch when its create log shows no host key (a template without openssh-server), trusting the key the network offers. Off by default |

`proxmox-vm` reads the `proxmox` section, then its own, which wins. A branch's `.rox.json` can't set
any of these but `cpus` and `memory`. The token is sent only in the `Authorization` header: it never
appears in rox's output, its logs or the guest records, which keep the token file's path.

Find the fingerprint in the web UI under the node's **System → Certificates**, with `pvenode cert info`
on the node, or from anywhere with:

```sh
openssl s_client -connect pve.example.net:8006 </dev/null 2>/dev/null | openssl x509 -noout -fingerprint -sha256
```

## Setting up the node

### An API user, role and token

On the node, as root:

```sh
pveum user add rox@pve --comment "rox guests"
# Proxmox VE 8:
pveum role add RoxGuests -privs "VM.Allocate VM.Clone VM.Audit VM.PowerMgmt VM.Monitor \
  VM.Config.CPU VM.Config.Memory VM.Config.Disk VM.Config.Network VM.Config.Options VM.Config.Cloudinit \
  Datastore.AllocateSpace Datastore.Audit SDN.Use Sys.Audit Pool.Audit"
pveum acl modify / -user rox@pve -role RoxGuests
pveum user token add rox@pve rox --privsep 0      # prints the secret once
```

On Proxmox VE 9, which splits the guest agent's privileges, replace `VM.Monitor` with
`VM.GuestAgent.Audit VM.GuestAgent.FileRead`. To confine rox, grant the role on `/vms` (or a pool,
`/pool/rox`), the storages it uses (`/storage/local-lvm`, and `/storage/local` for templates), the
bridge (`/sdn/zones/localnetwork/vmbr0`) and `/nodes/pve` instead of `/`.

Save the token where rox reads it:

```sh
printf '%s\n' 'rox@pve!rox=0b5c…' > ~/.config/rox/proxmox-token && chmod 600 ~/.config/rox/proxmox-token
```

### A CT template, for `proxmox`

```sh
pveam update
pveam available --section system | grep -E 'debian|ubuntu'
pveam download local debian-12-standard_12.7-1_amd64.tar.zst
```

The template needs openssh-server (Debian's and Ubuntu's standard templates have it), so Proxmox
makes the host keys whose fingerprint rox checks. rox installs the rest. The bridge's network needs DHCP.

### A template VM, for `proxmox-vm`

Use a distribution's cloud image with the QEMU guest agent added: rox reads the VM's address and host
key through it. Debian's and Ubuntu's cloud images don't include it, so add it with `virt-customize`
(from `libguestfs-tools`):

```sh
wget https://cloud.debian.org/images/cloud/bookworm/latest/debian-12-genericcloud-amd64.qcow2
virt-customize -a debian-12-genericcloud-amd64.qcow2 --install qemu-guest-agent
qm create 9000 --name debian-12-cloud --memory 2048 --cores 2 --net0 virtio,bridge=vmbr0 \
  --scsihw virtio-scsi-pci --scsi0 local-lvm:0,import-from=$PWD/debian-12-genericcloud-amd64.qcow2 \
  --ide2 local-lvm:cloudinit --boot order=scsi0 --serial0 socket --vga serial0 --agent enabled=1
qm template 9000
```

Don't boot the template itself before `qm template`: cloud-init would make it its own host keys and
user. rox grows the clone's disk to `disk` GB; cloud images grow their filesystem to fit at boot.

## In the pack and the monitor

The node isn't a rux [authority](../rux/authority.md), but rux shows it as a host of its own. Every
authority whose rox config has a `proxmox` section reads the node through the API every 10 seconds,
with the same URL, token and fingerprint rox uses (5 s timeout per request; while it fails, it waits
twice as long each time, up to 2 minutes):

| Read | What it gives | Privilege |
| --- | --- | --- |
| `GET /nodes/NODE/status` | CPU use, CPUs and cores, load average, memory, swap, root disk, uptime, the PVE release | `Sys.Audit` on `/nodes/NODE` |
| `GET /nodes/NODE/storage/STORAGE/status` | the size and use of `storage`, where guests' disks go | `Datastore.Audit` on `/storage/STORAGE` |
| `GET /nodes/NODE/lxc`, `/qemu` | each container and VM: VMID, name, status, CPU, memory, disk, uptime, tags (templates left out) | `VM.Audit` on each guest; Proxmox silently leaves out the ones the token can't audit |
| `GET /version` | the release, when the node status can't be read | none |

The role above already has these. For a token that only watches (or to check what a narrower role
shows), Proxmox's built-in `PVEAuditor` role is enough: `pveum acl modify / -token 'rox@pve!rox' -role PVEAuditor`.
A missing privilege doesn't hide the node: the monitor shows what the token can read and says what it
can't ("the API token can't read node status (Sys.Audit on /nodes/pve)"). A node that can't be reached,
refuses the token or presents another certificate shows as **unreachable**, with the error.

What you see:

- **Monitor, Connections**: the node as a host with a PVE badge and "proxmox · via jarvis, friday",
  with rox's guests under it, each with the thread using it (rather than under the authority that
  launched it), and the guests rox didn't make as one "N other guests" box. In the web app, tapping
  the node scrolls to its card.
- **Monitor, host card**: Proxmox VE release, CPUs, memory, uptime and who reaches it; CPU, memory and
  disk for the last six hours; meters for CPU (with load), memory (with swap), the guest storage and the
  root disk; guests running and stopped; a table of rox's guests (name, LXC or VM and VMID, status, CPU,
  memory, thread and the authority it runs on); the other guests by name; and what can run there
  (`proxmox`, `proxmox-vm`: the backends configured with a template that the reaching authority can run now).
- **Monitor, Guests** lists a thread's Proxmox guest as `pve via jarvis`, with the node's CPU and memory figures.
- **The TUI**: MONITOR's HOSTS column has a card for the node (marked ⬢), and GUESTS its guests.
- **`rux authority status`** prints a `node:` line, and `GET /api/pack` has `nodes` ([fields](../rux/authority.md#proxmox-nodes)).

rox tells its guests by the `rox` tag it gives them; their Proxmox name (container hostname, VM name) is
the rox guest's name, which is how rux finds the thread using each. Several authorities can point at the
same node, by the same address or different ones (an IP and a DNS name): rux treats reads with the same
node name and either the same `host:port` or the same certificate fingerprint as one node, and lists
every authority that reaches it. The fingerprint is read from the certificate the node presents, whether
or not `fingerprint` pins it.

### Checking it against your node

1. On a machine with the `proxmox` section set up (as above), run the authority with the change and
   wait 10 seconds. `rux authority status` should print `node:      pve   proxmox up via NAME · 16 CPUs …`.
2. `curl -s --unix-socket ~/.rux/authority.sock http://authority/api/pack | jq .nodes`
   shows the node, its `fingerprint`, CPU and memory, `storage`/`disk`, and its guests with `rox` and `thread`.
   Compare with the node's **Summary** page and `pvesh get /nodes/pve/status`.
3. Start a thread on it (`rux thread start --runtime proxmox …`) and check its guest appears under the node
   with that thread, in the monitor and the TUI.
4. To see the degraded view, take `Sys.Audit` off the token's role (or grant only `PVEAuditor` on
   `/vms`) and look for the "can't read" line; stop `pveproxy` briefly, or point `url` at a wrong port,
   to see **unreachable**.

## Troubleshooting

- **`the API token was refused`**: the token is wrong or expired, or its user is disabled.
- **`Permission check failed (/vms/123, VM.Allocate)`** and the like: the role lacks that privilege
  on that path; see above.
- **`No Proxmox node named …`**: `node` must be the node's own name, which `pvesh get /nodes` shows.
- **`TLS certificate has fingerprint …, not the pinned one`**: the node's certificate changed (a
  renewal, or an ACME certificate); update `fingerprint`.
- **Timed out waiting for the QEMU guest agent**: the template lacks `qemu-guest-agent`, or the VM
  has `agent` off. Raise `--boot-timeout` on a slow node.
- **The SSH host key … doesn't match the one Proxmox reports**: something other than the guest
  answered at its address, such as another machine with the same DHCP lease. rox keeps the
  workspace; remove it with `rox down`.
- **Timed out waiting for an SSH login**: the launcher can't reach the guest's address on port 22.
  rox connects to the guest's bridge address directly, so the launcher needs a route to that network.

## Not verified on real hardware

These backends were built against a stand-in for the Proxmox API, following its documentation. These
details are the ones most likely to differ on a real node:

- The create task log printing `done: SHA256:… root@HOST` after `Creating SSH host key
  'ssh_host_ed25519_key'` for every template with openssh-server.
- `GET /nodes/NODE/lxc/ID/interfaces` reporting the container's DHCP address soon after start.
- A non-root token being allowed to set `features=nesting=1` on an unprivileged container (set
  `nesting: false` if the create is refused for it), and `tags` with the default tag permissions.
- `sshkeys` needing to be URL-encoded as a value (rox encodes everything but unreserved characters).
- Whether `PUT …/resize` returns a task on this release (rox handles both).
- The exact privileges each call needs, especially for the guest agent on 8.x versus 9.x.
- For the pack view: the exact JSON of `/nodes/NODE/status` (rux reads `cpu`, `cpuinfo`, `loadavg` as
  strings or numbers, `memory`, `swap`, `rootfs`, `uptime`, `pveversion`), a container's `vmid` arriving
  as a string in `/lxc`, `tags` joined with `;`, and the 403 a token without `Sys.Audit` gets.
