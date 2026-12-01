package rux

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/rex-agents/r-x/internal/contract"
	"github.com/rex-agents/r-x/internal/rix"
	"github.com/rex-agents/r-x/internal/rox"
	"github.com/rex-agents/r-x/internal/rux/quorum"
)

// Git keys over the pack link. On a pack member whose vault is the leader's, a guest rux starts
// with a Git agent (rux agent's guests: they clone over SSH) gets the vault host's keys, not this
// host's: rux puts itself in rix's place among rox's hook providers (ROX_HOOKS), and answers
// rox's Git events with a socket this authority serves, which relays each agent connection to
// the vault host (quorum's /quorum/ssh-agent/GUEST). The other events go to rix unchanged.
//
// Lifecycle: pre-clone starts the guest's relay (asking the vault host first, so a policy
// refusal fails the launch with the command that allows it); resume serves it again; down stops
// it and releases the vault host's agent. The authority lists its relays in ~/.rux/ssh-relays.json
// and serves them again at the same paths when it restarts, so the guest's forwarded socket
// keeps working. When the relay doesn't apply (no pack, the vault host itself, a local vault, or
// no authority running) rux's hook is just rix's.
//
// Thread guests clone over HTTPS with the GitHub token and launch with --no-git-agent, so none
// of this touches them.

// gitRelayHooks is the ROX_HOOKS value that makes rox call rux's hook in rix's place, or "" when
// this authority's guests use their local rix for Git keys.
func gitRelayHooks() string {
	self := selfExe()
	providers, _ := rox.HookProviders()
	hasRix := false
	var names []string
	for _, p := range providers {
		if p.Path == self {
			return os.Getenv("ROX_HOOKS") // already set up, by a parent rux
		}
		if p.Name == "rix" {
			hasRix = true
			names = append(names, self)
		} else {
			names = append(names, p.Path)
		}
	}
	if !hasRix {
		return "" // rix isn't one of rox's providers here, so there's no Git agent to replace
	}
	if info, err := relayAdmin("check", ""); err != nil || !info.Relay {
		return ""
	}
	return strings.Join(names, ",")
}

// useGitRelay sets ROX_HOOKS for this process and the rox commands it runs, when the relay applies.
func useGitRelay() {
	if hooks := gitRelayHooks(); hooks != "" {
		os.Setenv("ROX_HOOKS", hooks)
	}
}

// relayAdmin asks the running authority, through its admin socket, about a guest's relay.
func relayAdmin(action, guest string) (quorum.SSHRelayInfo, error) {
	var info quorum.SSHRelayInfo
	admin, err := quorum.DialAdmin(authorityHome())
	if err != nil {
		return info, err
	}
	err = admin.Do("POST", "/admin/ssh-agent", map[string]string{"action": action, "guest": guest}, &info)
	return info, err
}

// runGitHook is `rux hook EVENT NAME`, which rox calls in rix's place.
func runGitHook(args []string) {
	if len(args) != 2 {
		usageExit("usage: rux hook EVENT NAME (rox calls it, with the guest record on stdin)")
	}
	in := bufio.NewReader(os.Stdin)
	line, _ := in.ReadString('\n')
	deps := gitHookDeps{relay: relayAdmin, settings: rix.GitLaunchSettings, delegate: rixHook}
	if err := gitHook(args[0], args[1], line, in, os.Stdout, deps); err != nil {
		fmt.Fprintln(os.Stderr, "✗ rux: "+err.Error())
		os.Exit(1)
	}
}

// rixHook runs rix's own hook for an event.
func rixHook(event, name string, stdin io.Reader, stdout io.Writer) error {
	bin, err := rixBin()
	if err != nil {
		return err
	}
	cmd := exec.Command(bin, "hook", event, name)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, os.Stderr
	return cmd.Run()
}

type gitHookDeps struct {
	relay    func(action, guest string) (quorum.SSHRelayInfo, error)
	settings func(knownHostsOverride string) (knownHosts string, forward bool, err error)
	delegate func(event, name string, stdin io.Reader, stdout io.Writer) error
}

// gitHook answers one rox hook event. line is the guest record; rest is the rest of stdin, which
// rox keeps open during pre-fetch.
func gitHook(event, name, line string, rest io.Reader, out io.Writer, d gitHookDeps) error {
	var g contract.Guest
	if err := json.Unmarshal([]byte(line), &g); err != nil {
		return fmt.Errorf("rux hook %s couldn't read the guest record: %v", event, err)
	}
	launch := g.Launch
	if launch == nil {
		launch = &contract.Launch{}
	}
	guest := name
	if guest == "-" || guest == "" {
		guest = g.Name
	}
	pass := func() error {
		if !slices.Contains(contract.LegacyEvents, event) {
			return writeReply(out, contract.Reply{Schema: contract.Schema})
		}
		return d.delegate(event, name, io.MultiReader(strings.NewReader(line), rest), out)
	}
	info, err := d.relay("check", "")
	if err != nil || !info.Relay {
		return pass()
	}
	switch event {
	case contract.PreClone:
		if !sshURL(launch.URL) {
			return pass()
		}
		sock, err := d.relay("start", guest)
		if err == nil && sock.Socket == "" {
			err = fmt.Errorf("the authority served no relay")
		}
		if err != nil {
			// No fallback to this host's keys: the authority's vault is the vault host's.
			return fmt.Errorf("Git keys for %s come from the vault host %s, and they aren't available: %v", guest, info.VaultHost, err)
		}
		known, forward, err := d.settings(launch.GitKnownHosts)
		if err != nil {
			d.relay("stop", guest)
			return err
		}
		return writeReply(out, contract.Reply{Schema: contract.Schema, AgentSocket: sock.Socket, Forward: forward && !launch.NoGitAgent,
			KnownHosts: known, Done: []string{"Git agent relays the vault host " + info.VaultHost + "'s keys"}})
	case contract.PreFetch:
		if !sshURL(launch.URL) {
			return pass()
		}
		// The launcher's own read of the branch: a relay just for it, until rox closes stdin.
		tmp := fmt.Sprintf("fetch-%d", os.Getpid())
		reply := contract.Reply{Schema: contract.Schema}
		if sock, err := d.relay("start", tmp); err == nil && sock.Socket != "" {
			reply.AgentSocket = sock.Socket
			defer d.relay("stop", tmp)
		} else {
			reply.Warnings = []string{fmt.Sprintf("The vault host %s's Git keys aren't available (%v), so the launcher reads the branch without them", info.VaultHost, err)}
		}
		reply.KnownHosts, _, _ = d.settings(launch.GitKnownHosts)
		if err := writeReply(out, reply); err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, rest)
		return nil
	case contract.Resume:
		if sock, err := d.relay("resume", guest); err == nil && sock.Socket != "" {
			return writeReply(out, contract.Reply{Schema: contract.Schema, AgentSocket: sock.Socket, Forward: true})
		}
		return pass()
	case contract.PostProvision:
		// A guest that keeps Git keys only for the clone gives them up now, as with rix.
		if _, forward, err := d.settings(launch.GitKnownHosts); err == nil && (!forward || launch.NoGitAgent) {
			d.relay("stop", guest)
		}
		return pass()
	case contract.Down:
		d.relay("stop", guest)
		return pass()
	}
	return pass()
}

func writeReply(out io.Writer, r contract.Reply) error {
	data, _ := json.Marshal(r)
	_, err := fmt.Fprintln(out, string(data))
	return err
}

// sshURL is rix's test for a clone that needs Git keys: anything but https.
func sshURL(raw string) bool {
	if raw == "" {
		return true
	}
	u, err := url.Parse(raw)
	return !(err == nil && u.Scheme == "https")
}
