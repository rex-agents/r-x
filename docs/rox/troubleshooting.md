---
sidebar:
  order: 17
---

# Troubleshooting

Common rox errors and what to do about them. Run any command with `-v` to see what rox runs.
If `rox` itself hangs at launch on macOS, printing nothing even for `rox --version`, see
[troubleshooting installs](../getting-started/troubleshooting.md).

### Backend and engine

- **`docker isn't running. Start it and try again`** — start the engine (for Podman on macOS,
  `podman machine start`). For Apple's `container`, rox starts its services itself; if that fails,
  run `container system start`.
- **`Install Apple's container tool … or choose --engine docker`** — `--engine container` is the default
  on Apple Silicon and needs the `container` CLI.
- **`Choose a backend with rox up container, linux, macos, fly or railway, or set "backend" in .rox.json`** —
  pass a backend or set `backend`.
- **`Configure user, identity and host_key for linux in …, or run rox template linux`** — prepare a
  [template](templates.md) first (Apple Silicon Mac with Tart).
- **`Railway sandboxes can't be stopped and started again`** — use `rox down`.

### Launching

- **`… is not inside a Git checkout. Run from a checkout, or pass --repo`** — or use `--no-project`.
- **`Could not read BRANCH here, so .rox.sh runs at boot and .rox.json is ignored`** — rox couldn't
  fetch the branch (network, or no key). The launch continues without images; check your SSH access
  or install rix.
- **`Couldn't find … default branch … Pass --branch`** — name the branch.
- **`--rebuild needs a project image`** — the launch has no image (see [Images and caching](images-and-caching.md)).
- **`Building rox:NAME failed while running .rox.sh. Launch with --no-prebuild`** — the setup script
  fails in the build; `--no-prebuild` runs it in the guest where you can look.
- **A guest is `failed`** — `rox down NAME` and launch again. The state folder keeps logs until then.

### Running guests

- **`NAME is stopped. Start it with rox start NAME`** — `rox stop` was used; `shell`, `cp`, `forward`
  need a running guest.
- **A guest's connections are gone after sleep or restart** — `rox reconnect NAME`, or `rox service install`
  (see [Keeping guests running](service.md)).
- **`The container for NAME no longer exists`** — it was deleted outside rox; `rox down NAME` cleans up.
- **`rox cp copies into guests on this machine`** — run it on the guest's host.

### Tailscale

- **`Tailscale still wants a browser sign-in, so the auth key was rejected`** — create a reusable key
  allowed to use the configured tags (`rox config tailscale`).
- **`… holds a Tailscale auth key, so only you may read it`** — `chmod 600` the key file.

### Hooks and anything else

- **A hook warning** — `rox hooks` lists the providers; run with `--verbose` for details. Without
  rix, guests clone without your Git keys and agents aren't signed in. See
  [The hook contract](rix-contract.md).
- **`Installing Rex in NAME failed`** or **`Rex isn't installed in the guest`** — rox-rex installs Rex on first boot of a
  Linux guest; a macOS guest needs a template made with `rox template macos --with-rex`. rox works without Rex.
- **`rox open` or `--open-shell` opens a plain shell** — no provider opened one: install rox-rex, and open the Rex app on this
  machine or run in a Rex terminal. See [Rex, as a hook](rex-hook.md).
- **`Could not reach HOST over SSH`** — `-S HOST` is an SSH destination (`ssh HOST rox ls` must work without a prompt) with rox
  on its PATH; for Rex hosts set `"host_transport": "rox-rex"`.
- **`The command after -- exited with status N`**: without a Rex session, rox runs the command over SSH in the
  foreground, like `rox exec`, and `rox up` exits with its status. Status 255 can also mean SSH lost the guest. For a
  Rex session instead, macOS guests need a template made with `rox template macos --with-rex`.
- **Anything else** — `rox -v COMMAND` streams the output of every tool rox runs.
