# How rux, rox and rix fit together

r-x is three programs that each do one job:

| Program | Job | Owns |
| --- | --- | --- |
| **[rox](rox/index.md)** | Guest manager | Disposable guests (containers, VMs, cloud machines): boot, SSH, funnels, stop, start, delete. Needs no rix or Rex. |
| **[rix](rix/index.md)** | Vault | Git SSH keys (in a per-guest `ssh-agent`), Claude Code and Codex sign-in, the GitHub token, named secrets, synced agent setup. |
| **[rux](rux/index.md)** | Agents | The **authority** daemon. Its lead, project managers and threads each run in their own rox guest, and you drive them from the TUI or the phone app. Stores no credentials: it asks rix. |

**rox-rex** is an optional fourth piece: a rox hook provider that puts a Rex server in each guest ([Rex, as a hook](rox/rex-hook.md)). Nothing needs it.

The diagrams below go from the outside in. Their mermaid sources are next to the images in [`docs/architecture/`](https://github.com/rex-agents/r-x/tree/main/docs/architecture).

## 1. Who calls whom

![Components: you reach the rux authority over HTTPS or its unix socket. The authority drives rox (rox up, exec, down) and asks rix for the GitHub token and named secrets. rox calls its hook providers, rix and the optional rox-rex, at fixed points, and boots guests through a backend: container, Tart VM, Fly or Railway. rix reaches a guest only through rox exec, with secrets on stdin. In each guest a rux runner owns Claude Code or Codex and dials back to the authority with a thread token.](./architecture/1-components.svg)

- **You → authority.** The phone app (a PWA) comes in over HTTPS through `tailscale serve`. The TUI and `rux claude` use `~/.rux/authority.sock`. Both are clients of [one API](rux/authority.md#one-api-two-clients-tui-and-web-app-in-sync).
- **Authority → rox.** Every thread and sub-agent gets its own guest through `rox up`. The backend is `container`, `linux` or `macos` (Tart), `fly` or `railway` ([Guests and backends](rox/guests-and-backends.md)).
- **rox → rix and rox-rex.** rox runs `PROVIDER hook EVENT NAME` at fixed points (`pre-clone`, `post-boot`, `resume`, `down`, …). Providers reach a guest **only** through `rox exec`, and secrets travel on its stdin, never in argv, an image or an environment ([the hook contract](rox/rix-contract.md)).
- **Guest → authority.** The authority doesn't reach into a guest to run the agent. The guest's `rux runner` dials back over a WebSocket to the authority's guest listener with its thread's token. On the same listener the agent finds the MCP tools (`/mcp`: start threads, share files, run actions), the model proxy and the Git credential helper.

## 2. Trust boundaries

![Trust boundaries: your devices on the tailnet reach the host's tailscale serve, which fronts the web app on 127.0.0.1:7700 with --allow-user. The public internet reaches only a rox funnel port you opt into. Other authorities reach the quorum listener on :7710 with a per-member credential. Guests are untrusted: local ones (container, Tart VM) reach the guest listener on :7701 through the container gateway, and cloud ones (Fly, Railway) over the tailnet. The guest listener checks source IP and a per-thread token. The authority.sock unix socket and loopback are the only way to local directories and local session tokens.](./architecture/2-trust-boundaries.svg)

| Boundary | What protects it |
| --- | --- |
| **Host ↔ guest** | A guest is untrusted: treat anyone who can run commands in it as holding whatever it was given ([rix security model](rix/security-model.md)). Guests reach only the guest listener (`:7701`), from allowed source networks (`--guest-cidrs`, the tailnet for cloud guests, loopback), with a per-thread token that only works for that thread. Running directly on the host (`placement.local`) is off unless the project's [zone](rux/projects-and-managers.md#zoning-a-project) lists `host`. |
| **Local ↔ cloud guests** | Local guests (container, Tart) stay on the host's network and are started with `--no-tailscale`. Fly and Railway guests join your tailnet to reach the authority, so the tailnet is their only path home. They use the same token checks. |
| **Tailnet ↔ public** | The web app listens on loopback, and `tailscale serve` puts it on your tailnet. `--allow-user` limits it to your Tailscale login, and friends you share the machine with see only the threads you [share](rux/sharing.md). `rox serve` exposes a guest port to the tailnet. Only `rox funnel` makes one public, and rox refuses to turn a served port into a funneled one or the other way round. |
| **Loopback only** | Making projects from local directories, browsing folders, and minting local-session tokens for `rux claude` work only over `authority.sock` (0600) or a direct loopback connection, and return 403 to anything that came through `tailscale serve`. |
| **Authority ↔ authority** | The quorum listener (`:7710`) on the tailnet. Each member has its own bearer credential from a one-time join code, kept in `~/.rux/quorum.json` (0600). |
| **Member ↔ vault host** | A member gets only what the vault host's policy allows, and every request is audited. See diagram 5. |

## 3. What reaches an authority thread's guest

Threads and sub-agents the authority starts get the least: rox starts them with `--credentials=false --no-git-agent`.

![Secrets for an authority thread's guest: Claude Code or Codex uses the thread token as its API key, and its BASE_URL points at the authority's model proxy, which checks the token, takes the real key from rix (held 10 minutes in memory) and forwards to api.anthropic.com or api.openai.com. git uses HTTPS to github.com with the rux git-credential helper, which fetches the GitHub token from the authority on demand. rux action runs a job on the host, which fetches only the secrets the action lists. Never in this guest: model keys, SSH private keys or an SSH agent, named secrets, quorum credentials.](./architecture/3-thread-secrets.svg)

- **Model credentials: the model proxy.** The agent gets `ANTHROPIC_BASE_URL` / `OPENAI_BASE_URL` pointing at `http://AUTHORITY:7701/proxy/…`, with its thread token as the API key. The runner removes any real key from the agent's environment. For each request the proxy checks that the token belongs to a live thread, swaps in the real key (an API key or a Claude subscription token) and streams the answer back. Keys are cached in the authority's memory for 10 minutes and never written to disk ([credentials](rux/credentials.md#the-model-proxy)).
- **GitHub token: on demand.** Git uses `rux git-credential` for `https://github.com` only. It asks the authority, which gets the token from `rix credential github` (re-read every 5 minutes). Nothing is written to the guest's disk or Git config. The token can do anything the account can, so use a fine-grained token.
- **Git SSH keys: none.** Thread guests clone over HTTPS, and GitHub SSH URLs are turned into HTTPS ones.
- **Named secrets: never.** An [action](rux/actions.md) runs on the host, as you. The authority fetches only the secrets that action lists from `rix secret get`, scrubs their values from its output, and asks for your approval first (by default). Code from a guest that an action builds runs under `rux sandbox`.
- **What does go in:** the thread token, your Git identity, and the agent setup rix syncs (skills, instructions, MCP server definitions, settings). Remote MCP definitions can contain tokens, so sync them only to guests you trust.

## 4. What reaches a plain rox guest

`rox up --agents claude,codex` on its own (and the deprecated `rux agent spawn`) has no authority in front of it, so rix pushes the sign-in into the guest.

![Secrets for a plain rox guest: rix writes ~/.rox/agents.env (0600) with CLAUDE_CODE_OAUTH_TOKEN or ANTHROPIC_API_KEY, and ~/.codex/auth.json or a codex API-key login, both through rox exec with the secret on stdin, at post-boot and on rix apply. rix runs a per-guest ssh-agent on the host with only that guest's keys, and rox forwards its socket into the guest at pre-clone: the guest can sign with the keys but can't read them. The socket stays for the guest's life unless --no-git-agent.](./architecture/4-rox-guest-secrets.svg)

- **Model credentials: pushed.** Here the token or key **is** in the guest, in a 0600 file. Prefer an API key with a spend limit ([pushing to guests](rix/pushing-to-guests.md)).
- **Git SSH keys: agent forwarding.** rix runs one `ssh-agent -D -a SOCKET` per guest on the host, loaded with only that guest's keys. rox forwards the socket, so the guest can sign while the forward is up but never sees a private key or passphrase ([the Git agent](rix/git-agent.md)).

## 5. A pack of authorities and the vault host

![A pack: the pack leader places work with its Raft term and gets a host report from each member every 2 seconds. A member with vault: leader asks the vault host for a credential by name; the vault host answers only if its policy allows it, and the member keeps the value in memory for 10 minutes. The vault host appends every request to ~/.rux/quorum-audit.jsonl (time, member, thread, name, result, never the value). A member with vault: local uses its own rix. A member's guests get only the model proxy and their thread token, never a model key.](./architecture/5-pack.svg)

- **Leader and vault host are different roles.** Leadership moves by Raft election (3 or more members) or `rux quorum promote`. The vault host never moves on its own: `rux quorum vault-host HOST` moves it ([quorum](rux/quorum.md)).
- **Policy.** A new member may read `ANTHROPIC_API_KEY`, `CLAUDE_CODE_OAUTH_TOKEN`, `OPENAI_API_KEY`, `claude`, `codex` and `github`. Everything else (named secrets, `ssh-agent`) is denied until `rux quorum policy allow`.
- **Audit.** Each request is a line in `~/.rux/quorum-audit.jsonl` on the vault host. A cached use is reported once per thread per 10 minutes.
- **Outages.** If the vault host is unreachable, cached keys work until their 10 minutes are up, new credentialed work fails with a clear error, and `vault: local` members are unaffected.

## The security model in one list

1. **Secrets live on the host, in rix** (0600 files in 0700 folders). rux stores none.
2. **A guest is as trusted as your shell**, so give it as little as possible. Authority threads get a thread token, a proxy URL and a GitHub token on demand. They never get a model key, an SSH key or a named secret.
3. **Secrets cross into a guest only on `rox exec` stdin**, and only for plain rox guests (agent sign-in) or as synced agent setup.
4. **Private keys never leave the host.** Guests that use SSH get a forwarded agent socket.
5. **Every way in is narrow:** the web app is loopback behind `tailscale serve` with `--allow-user`, the guest listener checks source network and per-thread token, the quorum listener checks per-member credentials, and loopback-only APIs refuse proxied requests.
6. **Public exposure is opt-in and per port** (`rox funnel`).
7. **In a pack, one vault host** answers by policy, audits every request, and members keep what they get in memory only.

## Where the docs and code disagree

These were found while writing this page (code as of this commit):

- **`vault: leader` is implemented.** [Credentials](rux/credentials.md#the-model-proxy) says a `"vault": "leader"` thread gets a 502 "until then", and [serve › Not yet](rux/serve.md#not-yet) lists it as not done. But `internal/rux/authority_quorum.go` registers the `leader` source, and `vaultFor` defaults to it inside a pack.
- **The GitHub token doesn't go through the vault host.** [authority.md](rux/authority.md#credentials-the-model-proxy-and-the-vault) and [quorum.md](rux/quorum.md#the-vault-host) say members with `vault: leader` fetch the GitHub token from the vault host. The code (`internal/rux/github.go`) always runs the local `rix credential github`. Action secrets (`rixSecrets` in `internal/rux/tools.go`) are local too. Only model keys use the vault source.
- **The Git-key relay isn't wired up.** `quorum.Node` has `/quorum/ssh-agent/{guest}`, `RelaySSHAgent` and `ListenSSHAgent`, but nothing sets `SSHAgentSocket` or calls the relay. Authority threads use `--no-git-agent` anyway, so for them the relay wouldn't apply. quorum.md does say members fall back to their local rix.
- **Do sub-agents clone over SSH?** [rux index › How the pieces fit](rux/index.md#how-the-pieces-fit) says each sub-agent "clones the repo over SSH with your key from rix's Git agent". But authority threads and sub-agents are started with `--no-git-agent` (`internal/rux/server.go`) and clone over HTTPS with the GitHub token, as [credentials](rux/credentials.md#github-access) says. The SSH path applies only to the deprecated `rux agent spawn` guests.
- **"Git agent still applies".** [serve.md](rux/serve.md) and [credentials](rux/credentials.md#the-model-proxy) say `--credentials=false` guests still get the Git agent. True of the flag on its own, but rux always passes `--no-git-agent` alongside it.
- **Guests "run a Rex server".** [Guests and backends](rox/guests-and-backends.md) still opens with "runs a Rex server in", but Rex now comes only from the optional rox-rex hook.
- **Remote hosts.** [rux › Remote hosts](rux/remote-hosts.md) says "every model loop runs where rux runs", which describes the removed harness. Authority threads run their agent in the guest.
