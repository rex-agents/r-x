package quorum

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// shortDir is a temporary directory under /tmp: macOS's t.TempDir is too deep for a unix
// socket path (104 bytes).
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "qa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

// fakeSSHAgent speaks enough of the ssh-agent protocol: REQUEST_IDENTITIES (11) is answered
// with one identity whose comment is comment; anything else gets FAILURE (5).
func fakeSSHAgent(t *testing.T, comment string) string {
	t.Helper()
	sock := filepath.Join(shortDir(t), "agent.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	str := func(s string) []byte {
		b := binary.BigEndian.AppendUint32(nil, uint32(len(s)))
		return append(b, s...)
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				for {
					var n uint32
					if binary.Read(c, binary.BigEndian, &n) != nil || n == 0 || n > 1<<16 {
						return
					}
					body := make([]byte, n)
					if _, err := io.ReadFull(c, body); err != nil {
						return
					}
					var msg []byte
					if body[0] == 11 {
						msg = append([]byte{12}, binary.BigEndian.AppendUint32(nil, 1)...)
						msg = append(append(msg, str("fake-key-blob")...), str(comment)...)
					} else {
						msg = []byte{5}
					}
					c.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(msg))), msg...))
				}
			}()
		}
	}()
	return sock
}

// agentIdentities asks the agent at sock for its identities and returns their comments.
func agentIdentities(sock string) ([]string, error) {
	c, err := net.Dial("unix", sock)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte{0, 0, 0, 1, 11}); err != nil {
		return nil, err
	}
	var n uint32
	if err := binary.Read(c, binary.BigEndian, &n); err != nil {
		return nil, err
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(c, body); err != nil {
		return nil, err
	}
	if body[0] != 12 {
		return nil, errors.New("not an identities answer")
	}
	r := bytes.NewReader(body[1:])
	var count uint32
	binary.Read(r, binary.BigEndian, &count)
	var out []string
	read := func() string {
		var l uint32
		binary.Read(r, binary.BigEndian, &l)
		b := make([]byte, l)
		io.ReadFull(r, b)
		return string(b)
	}
	for i := uint32(0); i < count; i++ {
		read() // the key blob
		out = append(out, read())
	}
	return out, nil
}

func TestSSHAgentRelayEndToEnd(t *testing.T) {
	nodes := createPack(t, "a", "b")
	a, b := nodes[0], nodes[1]
	agent := fakeSSHAgent(t, "vault-host-key")
	var mu sync.Mutex
	var asked, released []string
	a.n.cfg.SSHAgentSocket = func(member, guest string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, member+"/"+guest)
		return agent, nil
	}
	a.n.cfg.SSHAgentRelease = func(member, guest string) {
		mu.Lock()
		defer mu.Unlock()
		released = append(released, member+"/"+guest)
	}
	ctx := context.Background()

	if a.n.WantsSSHRelay() {
		t.Error("the vault host itself uses its own rix")
	}
	if !b.n.WantsSSHRelay() {
		t.Fatal("a member on the leader vault relays")
	}
	b.n.cfg.LeaderVault = func() bool { return false }
	if b.n.WantsSSHRelay() {
		t.Error("a member whose vault is local uses its own rix")
	}
	if _, err := b.n.StartSSHRelay(ctx, "g1"); err == nil {
		t.Error("a member with a local vault started a relay")
	}
	b.n.cfg.LeaderVault = nil

	// Denied until the policy allows it, with the command that would.
	_, err := b.n.StartSSHRelay(ctx, "g1")
	if !errors.Is(err, ErrVaultDenied) || !strings.Contains(err.Error(), "rux quorum policy allow b ssh-agent") {
		t.Fatalf("relay without policy: %v", err)
	}
	if _, err := os.Stat(b.n.SSHRelaySocket("g1")); err == nil {
		t.Error("a denied relay left a socket")
	}
	audit, _ := os.ReadFile(filepath.Join(a.dir, "quorum-audit.jsonl"))
	if !strings.Contains(string(audit), `"secret":"ssh-agent:g1","result":"denied"`) {
		t.Errorf("the denial isn't audited:\n%s", audit)
	}
	if _, err := b.n.StartSSHRelay(ctx, "../x"); err == nil {
		t.Error("a bad guest name was relayed")
	}

	// Allowed for this guest only: the guest's client reaches the vault host's agent.
	if err := a.n.Allow(ctx, "b", "ssh-agent:g1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "policy", 10*time.Second, func() bool { return b.n.Config().Policy.Allows("b", "ssh-agent:g1") })
	sock, err := b.n.StartSSHRelay(ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	if len(sock) > 100 || !strings.HasPrefix(sock, "/tmp/") {
		t.Errorf("relay socket %q isn't short", sock)
	}
	if again, err := b.n.StartSSHRelay(ctx, "g1"); err != nil || again != sock {
		t.Errorf("starting a running relay: %q %v", again, err)
	}
	ids, err := agentIdentities(sock)
	if err != nil || len(ids) != 1 || ids[0] != "vault-host-key" {
		t.Fatalf("identities through the relay: %v %v", ids, err)
	}
	mu.Lock()
	if len(asked) == 0 || asked[0] != "b/g1" {
		t.Errorf("the vault host was asked for %v", asked)
	}
	mu.Unlock()
	if _, err := b.n.StartSSHRelay(ctx, "g2"); !errors.Is(err, ErrVaultDenied) {
		t.Errorf("ssh-agent:g1 allowed another guest: %v", err)
	}
	audit, _ = os.ReadFile(filepath.Join(a.dir, "quorum-audit.jsonl"))
	if !strings.Contains(string(audit), `"member":"b","thread":"g1","secret":"ssh-agent:g1","result":"ok"`) {
		t.Errorf("the relay isn't audited:\n%s", audit)
	}

	// A restarted authority serves the relays it had again, at the same path.
	saved, _ := os.ReadFile(filepath.Join(b.dir, "ssh-relays.json"))
	if string(saved) != `["g1"]` {
		t.Errorf("ssh-relays.json = %s", saved)
	}
	b.n.closeSSHRelays()
	if _, err := agentIdentities(sock); err == nil {
		t.Error("a closed relay still answers")
	}
	b.n.restoreSSHRelays()
	if ids, err := agentIdentities(sock); err != nil || len(ids) != 1 {
		t.Fatalf("identities after the restart: %v %v", ids, err)
	}
	if got, err := b.n.ResumeSSHRelay("g1"); err != nil || got != sock {
		t.Errorf("resume: %q %v", got, err)
	}
	if got, err := b.n.ResumeSSHRelay("never"); err != nil || got != "" {
		t.Errorf("resume of a guest without a relay: %q %v", got, err)
	}

	// Down: the relay stops, is forgotten, and the vault host releases its agent.
	b.n.StopSSHRelay(ctx, "g1")
	if _, err := os.Stat(sock); err == nil {
		t.Error("the stopped relay's socket is still there")
	}
	if _, err := os.Stat(filepath.Join(b.dir, "ssh-relays.json")); err == nil {
		t.Error("ssh-relays.json still lists the stopped relay")
	}
	mu.Lock()
	if len(released) != 1 || released[0] != "b/g1" {
		t.Errorf("released %v", released)
	}
	mu.Unlock()
	if got, _ := b.n.ResumeSSHRelay("g1"); got != "" {
		t.Errorf("a stopped relay resumed at %q", got)
	}

	// A vault host that can't be reached: the relay can't start, and says why.
	allowAll := func() bool { return b.n.Config().Policy.Allows("b", "ssh-agent") }
	if err := a.n.Allow(ctx, "b", "ssh-agent"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "policy", 10*time.Second, allowAll)
	a.stop()
	if _, err := b.n.StartSSHRelay(ctx, "g3"); !errors.Is(err, ErrVaultUnreachable) {
		t.Errorf("relay with the vault host down: %v", err)
	}
}

func TestSSHAgentRelayAdmin(t *testing.T) {
	nodes := createPack(t, "a", "b")
	a, b := nodes[0], nodes[1]
	agent := fakeSSHAgent(t, "k")
	a.n.cfg.SSHAgentSocket = func(member, guest string) (string, error) { return agent, nil }
	ctx := context.Background()
	if err := a.n.Allow(ctx, "b", "ssh-agent"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "policy", 10*time.Second, func() bool { return b.n.Config().Policy.Allows("b", "ssh-agent") })
	// The admin socket, at a short path (b.dir may be too deep for one on macOS).
	adminDir := shortDir(t)
	l, err := net.Listen("unix", AdminSocket(adminDir))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: b.n.AdminHandler()}
	go srv.Serve(l)
	defer srv.Close()
	admin, err := DialAdmin(adminDir)
	if err != nil {
		t.Fatal(err)
	}
	var info SSHRelayInfo
	if err := admin.Do("POST", "/admin/ssh-agent", map[string]string{"action": "check"}, &info); err != nil || !info.Relay || info.VaultHost != "a" {
		t.Fatalf("check: %+v %v", info, err)
	}
	if err := admin.Do("POST", "/admin/ssh-agent", map[string]string{"action": "start", "guest": "g1"}, &info); err != nil || info.Socket == "" {
		t.Fatalf("start: %+v %v", info, err)
	}
	if ids, err := agentIdentities(info.Socket); err != nil || len(ids) != 1 {
		t.Fatalf("identities: %v %v", ids, err)
	}
	if err := admin.Do("POST", "/admin/ssh-agent", map[string]string{"action": "stop", "guest": "g1"}, &info); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(b.n.SSHRelaySocket("g1")); err == nil {
		t.Error("stop left the socket")
	}
}
