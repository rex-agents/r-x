---
sidebar:
  order: 6
---

# Tailscale, serves and funnels

Put guests on your tailnet, serve a guest's port to your tailnet with `rox serve`, and publish one on
the public internet with `rox funnel` (Tailscale Funnel).

Without Tailscale, a guest is a Rex host reachable only from this machine. `rox config tailscale`
saves an auth key (create a reusable, ephemeral one tagged for guests in the Tailscale admin console)
so new guests join your tailnet as `NAME`, with the Rex server's own node. Then other devices, and
the Rex app on them, reach the guest, and guests on other hosts can be shell'd into and forwarded
from here. rox waits up to a minute for the node; a key that's invalid, not reusable or not allowed to
use the tags leaves it waiting for a browser sign-in, which rox reports as a rejected key.
`--no-tailscale` skips it for one launch. `start`, `reconnect` and the service rejoin a guest that was
on the tailnet using the config's settings.

Setting up the key is covered in [Configuration](configuration.md#rox-config). The key file must be
readable only by you (`chmod 600`).

Serves and funnels use **this machine's** Tailscale (Rex's own node can't serve or funnel, so install
Tailscale). Both go through an SSH tunnel from a local port to the guest port, so they work for every
backend. Both are saved in the guest's record and come back on their own whenever the guest does:
`rox start`, `rox reconnect`, a `rox service` restart or a reboot of this machine. rox reopens the tunnel
and tells Tailscale again about any that moved or that Tailscale lost, for example after tailscaled
was reset. They stop with `rox stop`, and `rox down` removes them.

## rox serve

```
rox serve add NAME PORT [--https 443] [--path /]
rox serve ls [NAME] [--json]
rox serve remove NAME [PORT | --all]
```

`rox serve add NAME PORT` serves a guest's port at `https://HOST.TAILNET.ts.net[:HTTPS]/PATH` with
`tailscale serve`, and prints that URL. Only devices on your tailnet can open it. `--https` chooses
the HTTPS port on this machine's tailnet name (any port, default 443), and `--path` the path (default `/`).
Several paths can share a guest port and its tunnel. `rox serve ls` lists serves and funnels together,
with an `access` column (`tailnet` or `public`). `--json` prints
`{"schema": 1, "exposures": [{"guest", "port", "https", "path", "url", "access"}]}`.
`rox serve remove NAME PORT` or `--all` takes them down. All three accept `-S, --host`.

```
rox serve add web 3000                      # https://mac.tail1234.ts.net/
rox serve add web 8080 --https 8443 --path /api
rox serve ls
```

### Serve or funnel, not both

A guest port is either served or funneled. Tailscale turns Funnel on or off for a whole HTTPS port,
not one path, so an HTTPS port of this machine is all tailnet-only or all public. rox refuses
the second one with an error that names the first and how to remove it, rather than
switching it: a typo could otherwise publish a port that was meant for the tailnet only. To move a
port from the tailnet to the internet, run `rox serve remove NAME PORT` and then `rox funnel add NAME PORT`.

rox also refuses an address that something outside rox already uses: a site Tailscale serves at
the same port and path, a raw TCP forward on the port, a tailnet-only site on a port you'd funnel
(Funnel would make it public too), and a funneled site on a port you'd serve (serving would take it
off the internet).

## rox funnel

```
rox funnel add NAME PORT [--https 443|8443|10000] [--path /]
rox funnel ls [NAME] [--json]
rox funnel remove NAME [PORT | --all]
```

`rox funnel add NAME PORT` serves a guest's port at a public `https://` URL using Tailscale Funnel.
`--https` chooses the public port (443, 8443 or 10000), and `--path` the path (default `/`). rox reports a
conflict with another guest's funnel, a serve, or something Tailscale already serves (see
[above](#serve-or-funnel-not-both)). `rox funnel ls [NAME]` lists funnels only, and `--json` prints them
the same way as `rox serve ls --json`. `rox funnel remove NAME PORT` or `--all` takes them down.
Funneling may first need enabling in the Tailscale admin console. All three accept `-S, --host`.

## rox tunnel

```
rox tunnel add NAME PORT [--json]
rox tunnel ls [NAME] [--json]
rox tunnel remove NAME [PORT | --all]
```

`rox tunnel add NAME PORT` opens a lasting SSH tunnel from `127.0.0.1:LOCAL` on this machine to the guest's
port, and prints the local address (`--json`: `{"guest", "port", "local"}`). It uses no Tailscale, so only
programs on this machine can reach it. rux's [review host](../rux/review.md) uses it to reach dev servers.
Tunnels are saved with the guest and come back on start, reconnect and with the service, like serves and
funnels. They also share their SSH tunnel and local port with any serve or funnel of the same guest port.
If the old local port is taken after a restart, the tunnel moves to a new one, and its serves and funnels
move with it. `rox tunnel ls --json` shows where it is now, and `"up"`, which says whether its SSH is running
(its control socket answers). An SSH whose connection to the guest died still counts as up until it notices.
Adding a tunnel that exists returns the same local port, after reopening its SSH if it isn't running.

`rox tunnel` works on guests of this machine only, since the local port is on the machine that runs the
guest. For a one-off tunnel in the foreground, use [`rox forward`](shell-and-files.md#rox-forward).
