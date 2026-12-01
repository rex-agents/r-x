package quorum

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/coder/websocket"
)

// The Git SSH agent relay. The vault host's rix runs one ssh-agent per member guest, holding the
// vault host's Git keys; the member serves a unix socket for the guest that relays each agent
// connection over /quorum/ssh-agent/{guest} to it, and rox forwards that socket into the guest.
// Private keys never leave the vault host; the policy (ssh-agent or ssh-agent:GUEST) gates it.
//
// The member's relays live in its authority: a relay is started for a guest (StartSSHRelay,
// from rux's rox hook when the guest is cloned or resumed), listed in ssh-relays.json so a
// restarted authority serves it again at the same path, and stopped when the guest goes down
// (StopSSHRelay, which also tells the vault host to stop its agent). Each agent connection is
// its own websocket, so a vault host that was briefly unreachable needs no reconnect: the next
// git command dials again.

func (n *Node) sshAgentStatus(cfg ClusterConfig) string {
	switch {
	case cfg.VaultHost == n.Name() || cfg.VaultHost == "":
		return "local rix"
	case !n.wantsLeaderVault():
		return "local rix (this authority's vault is local)"
	}
	return "relay via " + cfg.VaultHost + " for guests rux agent starts (threads clone over HTTPS)"
}

// validGuest is a rox guest name: it becomes part of a rix agent name on the vault host.
var validGuest = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)

func (n *Node) handleSSHAgent(w http.ResponseWriter, r *http.Request) {
	member, ok := n.authenticate(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	guest := r.PathValue("guest")
	if !validGuest.MatchString(guest) || strings.Contains(guest, "..") {
		http.Error(w, "bad guest name", http.StatusBadRequest)
		return
	}
	cfg := n.fsm.get()
	if cfg.VaultHost != n.Name() || n.cfg.SSHAgentSocket == nil {
		http.Error(w, "this authority doesn't relay an ssh-agent", http.StatusMisdirectedRequest)
		return
	}
	entry := AuditEntry{Member: member, Thread: guest, Secret: "ssh-agent:" + guest}
	if member != n.Name() && !cfg.Policy.Allows(member, "ssh-agent") && !cfg.Policy.Allows(member, "ssh-agent:"+guest) {
		entry.Result = "denied"
		n.vhost.audit(entry)
		http.Error(w, ErrVaultDenied.Error(), http.StatusForbidden)
		return
	}
	sock, err := n.cfg.SSHAgentSocket(member, guest)
	if err == nil {
		var c net.Conn
		if c, err = net.Dial("unix", sock); err == nil {
			defer c.Close()
			ws, aerr := websocket.Accept(w, r, nil)
			if aerr != nil {
				return
			}
			entry.Result = "ok"
			n.vhost.audit(entry)
			pump(websocket.NetConn(r.Context(), ws, websocket.MessageBinary), c)
			return
		}
	}
	entry.Result = "error"
	n.vhost.audit(entry)
	http.Error(w, "ssh-agent: "+err.Error(), http.StatusBadGateway)
}

// handleSSHAgentRelease stops the vault host's agent for a member's guest that went down.
func (n *Node) handleSSHAgentRelease(w http.ResponseWriter, r *http.Request) {
	member, ok := n.authenticate(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	guest := r.PathValue("guest")
	if !validGuest.MatchString(guest) || strings.Contains(guest, "..") {
		http.Error(w, "bad guest name", http.StatusBadRequest)
		return
	}
	if n.cfg.SSHAgentRelease != nil {
		n.cfg.SSHAgentRelease(member, guest)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func pump(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) { io.Copy(dst, src); dst.Close(); done <- struct{}{} }
	go cp(a, b)
	go cp(b, a)
	<-done
	a.Close()
	b.Close()
	<-done
}

// dialSSHAgent opens a websocket to the vault host's agent for guest. A refusal names the
// policy command that would allow it.
func (n *Node) dialSSHAgent(ctx context.Context, guest string) (net.Conn, error) {
	host := n.fsm.get().VaultHost
	m, ok := n.memberByName(host)
	if !ok {
		return nil, fmt.Errorf("%w: no vault host in the pack", ErrVaultUnreachable)
	}
	ws, resp, err := websocket.Dial(ctx, wsURL(m.URL)+"/quorum/ssh-agent/"+guest, &websocket.DialOptions{HTTPHeader: n.dialHeader(), HTTPClient: n.client})
	if err != nil {
		if resp != nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
			msg := strings.TrimSpace(string(body))
			switch resp.StatusCode {
			case http.StatusForbidden:
				me := n.Name()
				return nil, fmt.Errorf("%w: the vault host %s doesn't let %s use its Git keys. On the vault host, run: rux quorum policy allow %s ssh-agent (or ssh-agent:%s for this guest only)",
					ErrVaultDenied, host, me, me, guest)
			case http.StatusMisdirectedRequest:
				return nil, fmt.Errorf("the vault host %s doesn't relay Git keys: %s", host, msg)
			case http.StatusBadGateway:
				return nil, fmt.Errorf("the vault host %s couldn't start its Git agent for %s: %s", host, guest, strings.TrimPrefix(msg, "ssh-agent: "))
			}
			if msg != "" {
				return nil, fmt.Errorf("%w: %s: %s: %s", ErrVaultUnreachable, host, resp.Status, msg)
			}
		}
		return nil, fmt.Errorf("%w: %s: %v", ErrVaultUnreachable, host, err)
	}
	// The connection outlives the dial's context: it ends when either side hangs up.
	return websocket.NetConn(context.Background(), ws, websocket.MessageBinary), nil
}

// RelaySSHAgent connects conn (a guest's agent client) to the vault host's agent for guest.
func (n *Node) RelaySSHAgent(ctx context.Context, guest string, conn net.Conn) error {
	ws, err := n.dialSSHAgent(ctx, guest)
	if err != nil {
		return err
	}
	pump(ws, conn)
	return nil
}

// ListenSSHAgent serves a unix socket at path that relays each connection to the vault
// host's agent for guest. Close the returned listener to stop.
func (n *Node) ListenSSHAgent(ctx context.Context, guest, path string) (net.Listener, error) {
	os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	os.Chmod(path, 0o600)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				if err := n.RelaySSHAgent(ctx, guest, c); err != nil {
					n.logf("quorum: ssh-agent relay for %s: %v", guest, err)
					c.Close()
				}
			}()
		}
	}()
	return l, nil
}

// ---- the member's relays ----

type sshRelays struct {
	mu sync.Mutex
	m  map[string]net.Listener // guest -> its relay socket's listener
}

// WantsSSHRelay reports whether this authority's guests get Git keys from the vault host: it is
// in a pack, isn't the vault host, and its vault is the leader's.
func (n *Node) WantsSSHRelay() bool {
	if !n.InPack() {
		return false
	}
	host := n.fsm.get().VaultHost
	return host != "" && host != n.Name() && n.wantsLeaderVault()
}

func (n *Node) wantsLeaderVault() bool {
	return n.cfg.LeaderVault == nil || n.cfg.LeaderVault()
}

// SSHRelaySocket is where this authority serves guest's relay. Unix socket paths are short
// (104 bytes on macOS), so it's under /tmp, keyed by a hash of this authority's directory
// and the guest, never under a long $TMPDIR or home directory.
func (n *Node) SSHRelaySocket(guest string) string {
	sum := sha256.Sum256([]byte(n.cfg.Dir + "\x00" + guest))
	return filepath.Join(fmt.Sprintf("/tmp/rux-%d", os.Getuid()), "ga-"+hex.EncodeToString(sum[:6])+".sock")
}

func (n *Node) relaysPath() string { return filepath.Join(n.cfg.Dir, "ssh-relays.json") }

func (n *Node) savedRelays() []string {
	var guests []string
	data, err := os.ReadFile(n.relaysPath())
	if err == nil {
		json.Unmarshal(data, &guests)
	}
	return guests
}

func (n *Node) saveRelaysLocked() {
	guests := make([]string, 0, len(n.relays.m))
	for g := range n.relays.m {
		guests = append(guests, g)
	}
	sort.Strings(guests)
	if len(guests) == 0 {
		os.Remove(n.relaysPath())
		return
	}
	data, _ := json.Marshal(guests)
	if err := os.WriteFile(n.relaysPath(), data, 0o600); err != nil {
		n.logf("quorum: saving the ssh-agent relays: %v", err)
	}
}

// StartSSHRelay serves guest's relay socket and returns its path. It first asks the vault host
// for the guest's agent, so a policy refusal or a vault host that can't load its keys is an
// error now, not a failed git command later. Starting a relay that runs returns its path.
func (n *Node) StartSSHRelay(ctx context.Context, guest string) (string, error) {
	if !validGuest.MatchString(guest) || strings.Contains(guest, "..") {
		return "", fmt.Errorf("bad guest name %q", guest)
	}
	if !n.WantsSSHRelay() {
		return "", errors.New("this authority's Git keys come from its own rix, not the vault host")
	}
	probe, err := n.dialSSHAgent(ctx, guest)
	if err != nil {
		return "", err
	}
	probe.Close()
	return n.listenRelay(guest)
}

func (n *Node) listenRelay(guest string) (string, error) {
	n.relays.mu.Lock()
	defer n.relays.mu.Unlock()
	path := n.SSHRelaySocket(guest)
	if l := n.relays.m[guest]; l != nil {
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
		l.Close() // its socket file was removed: serve a new one
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("%s must be a directory only you can use", dir)
	}
	n.mu.RLock()
	ctx := n.ctx
	n.mu.RUnlock()
	if ctx == nil {
		ctx = context.Background()
	}
	l, err := n.ListenSSHAgent(ctx, guest, path)
	if err != nil {
		return "", err
	}
	if n.relays.m == nil {
		n.relays.m = map[string]net.Listener{}
	}
	n.relays.m[guest] = l
	n.saveRelaysLocked()
	return path, nil
}

// ResumeSSHRelay serves the relay of a guest that had one (after the authority or the guest
// restarted), returning "" for a guest that never did.
func (n *Node) ResumeSSHRelay(guest string) (string, error) {
	n.relays.mu.Lock()
	_, running := n.relays.m[guest]
	n.relays.mu.Unlock()
	known := running
	for _, g := range n.savedRelays() {
		known = known || g == guest
	}
	if !known || !n.WantsSSHRelay() {
		return "", nil
	}
	return n.listenRelay(guest)
}

// StopSSHRelay stops guest's relay, forgets it, and tells the vault host to stop its agent.
func (n *Node) StopSSHRelay(ctx context.Context, guest string) {
	n.relays.mu.Lock()
	l := n.relays.m[guest]
	delete(n.relays.m, guest)
	saved := false
	for _, g := range n.savedRelays() {
		saved = saved || g == guest
	}
	if l != nil || saved {
		n.saveRelaysLocked()
	}
	n.relays.mu.Unlock()
	if l == nil && !saved {
		return
	}
	if l != nil {
		l.Close()
	}
	os.Remove(n.SSHRelaySocket(guest))
	if m, ok := n.memberByName(n.fsm.get().VaultHost); ok && m.Name != n.Name() {
		if err := n.call(ctx, m.URL, http.MethodPost, "/quorum/ssh-agent/"+guest+"/release", nil, nil); err != nil {
			n.logf("quorum: releasing the vault host's agent for %s: %v", guest, err)
		}
	}
}

// restoreSSHRelays serves the relays ssh-relays.json lists again, after a restart.
func (n *Node) restoreSSHRelays() {
	for _, g := range n.savedRelays() {
		if _, err := n.listenRelay(g); err != nil {
			n.logf("quorum: ssh-agent relay for %s: %v", g, err)
		}
	}
}

// closeSSHRelays stops serving every relay, keeping the list for the next start.
func (n *Node) closeSSHRelays() {
	n.relays.mu.Lock()
	defer n.relays.mu.Unlock()
	for g, l := range n.relays.m {
		l.Close()
		os.Remove(n.SSHRelaySocket(g))
	}
	n.relays.m = nil
}
