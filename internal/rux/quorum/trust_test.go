package quorum

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-msgpack/v2/codec"
	"github.com/hashicorp/raft"
)

// memberPost sends a request to another member's quorum endpoint as tn.
func memberPost(t *testing.T, tn *tnode, base, path, body string) int {
	t.Helper()
	req, _ := http.NewRequest("POST", base+path, strings.NewReader(body))
	for k, v := range tn.n.dialHeader() {
		req.Header[k] = v
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// Leadership moves only by the operator's promote on the leader (or on the member itself when
// there's no leader): a member's request to the leader doesn't move it.
func TestMembersCantTakeLeadership(t *testing.T) {
	nodes := createPack(t, "a", "b", "c")
	a, b, c := nodes[0], nodes[1], nodes[2]
	waitFor(t, "three voters", 10*time.Second, func() bool { return len(a.n.Status().Voters) == 3 })
	for _, path := range []string{"/quorum/stepdown", "/quorum/transfer"} {
		if code := memberPost(t, b, a.srv.URL, path, `{"to":"b"}`); code/100 == 2 {
			t.Errorf("%s: %d", path, code)
		}
	}
	// promote is only the leader's request to a member: not a member's to the leader, or to another member
	if code := memberPost(t, b, a.srv.URL, "/quorum/promote", ``); code != http.StatusForbidden {
		t.Errorf("promote on the leader from a member: %d", code)
	}
	if code := memberPost(t, b, c.srv.URL, "/quorum/promote", ``); code != http.StatusForbidden {
		t.Errorf("promote on a member from a member: %d", code)
	}
	if err := b.n.Promote(context.Background(), "b"); err == nil || !strings.Contains(err.Error(), "on a") {
		t.Errorf("promote on a member while the leader is up: %v", err)
	}
	if err := c.n.Promote(context.Background(), "b"); err == nil {
		t.Error("promote of another member from a member")
	}
	time.Sleep(500 * time.Millisecond)
	if !a.n.IsLeader() {
		t.Fatal("a member moved leadership")
	}
	// the operator on the leader hands it over
	if err := a.n.Promote(context.Background(), "c"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "c leads", 15*time.Second, func() bool { return c.n.IsLeader() })
}

// A leader's writes to the replicated policy don't change what the vault host serves,
// and it can't rewrite a member's credential or claim to be the vault host itself.
func TestVaultHostOwnsThePolicy(t *testing.T) {
	nodes := createPack(t, "a", "b")
	a, b := nodes[0], nodes[1]
	a.vault.mu.Lock()
	a.vault.vals["MY_TOKEN"] = "x"
	a.vault.mu.Unlock()
	ctx := context.Background()
	if err := a.n.Promote(ctx, "b"); err != nil { // b leads, a stays the vault host
		t.Fatal(err)
	}
	waitFor(t, "b leads", 15*time.Second, func() bool { return b.n.IsLeader() && !a.n.IsLeader() })
	everything := Policy{Members: map[string]MemberPolicy{"a": {Allow: []string{"*"}}, "b": {Allow: []string{"*"}}}}
	if err := b.n.applyLocal(command{Op: cmdPolicy, Policy: &everything}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the copy replicated", 10*time.Second, func() bool { return a.n.Config().Policy.Allows("b", "MY_TOKEN") })
	b.n.Vault().Invalidate()
	if _, err := b.n.Vault().Get(ctx, "t", "MY_TOKEN"); !errors.Is(err, ErrVaultDenied) {
		t.Fatalf("the vault host followed the replicated policy: %v", err)
	}
	if _, err := b.n.Vault().Get(ctx, "t", "github"); err != nil {
		t.Fatalf("the defaults still apply: %v", err)
	}
	if got := a.n.Policy(); got.Allows("b", "MY_TOKEN") {
		t.Fatalf("the vault host shows the replicated policy as its own: %+v", got)
	}
	// a member's address and credential can't be rewritten
	if err := b.n.applyLocal(command{Op: cmdAddMember, Member: &Member{Name: "a", URL: "http://elsewhere", TokenHash: hashToken("x")}}); err == nil {
		t.Fatal("overwrote a member")
	}
	// re-adding the vault host's own name with another credential doesn't let anyone in as it
	if err := b.n.applyLocal(command{Op: cmdRemoveMember, Name: "a"}); err != nil {
		t.Fatal(err)
	}
	if err := b.n.applyLocal(command{Op: cmdAddMember, Member: &Member{Name: "a", URL: a.srv.URL, TokenHash: hashToken("other")}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the other entry replicated", 10*time.Second, func() bool { return a.n.Config().Members["a"].TokenHash == hashToken("other") })
	req, _ := http.NewRequest("POST", a.srv.URL+"/quorum/vault", strings.NewReader(`{"name":"MY_TOKEN"}`))
	req.Header.Set("Authorization", "Bearer a:other")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("the vault host's own name with a wrong credential: %d", resp.StatusCode)
	}
}

// A member that joins again under a name (a new credential) starts from the defaults, not the
// entry the vault host gave the old credential.
func TestPolicyEntryFollowsCredential(t *testing.T) {
	nodes := createPack(t, "a", "b")
	a, b := nodes[0], nodes[1]
	a.vault.mu.Lock()
	a.vault.vals["MY_TOKEN"] = "x"
	a.vault.mu.Unlock()
	ctx := context.Background()
	if err := a.n.Allow(ctx, "b", "MY_TOKEN"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := a.n.vpol.allows(ctx, "b", "MY_TOKEN"); !ok {
		t.Fatal("allowed")
	}
	m := a.n.Config().Members["b"]
	if err := a.n.applyLocal(command{Op: cmdRemoveMember, Name: "b"}); err != nil {
		t.Fatal(err)
	}
	m.TokenHash = hashToken("new")
	if err := a.n.applyLocal(command{Op: cmdAddMember, Member: &m}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := a.n.vpol.allows(ctx, "b", "MY_TOKEN"); ok {
		t.Fatal("a new credential kept the old one's allowance")
	}
	if ok, _ := a.n.vpol.allows(ctx, "b", "github"); !ok {
		t.Fatal("a new credential gets the defaults")
	}
	_ = b
}

// The vault host hands its policy to the member it moves the role to. A move it didn't make
// leaves the new one refusing until it hands over.
func TestVaultHostHandover(t *testing.T) {
	nodes := createPack(t, "a", "b", "c")
	a, b, c := nodes[0], nodes[1], nodes[2]
	for _, n := range nodes {
		n.vault.mu.Lock()
		n.vault.vals["MY_TOKEN"] = "x-" + n.name
		n.vault.mu.Unlock()
	}
	ctx := context.Background()
	if err := a.n.Allow(ctx, "c", "MY_TOKEN"); err != nil {
		t.Fatal(err)
	}
	if err := a.n.SetVaultHost(ctx, "b"); err != nil { // on the vault host, which leads too
		t.Fatal(err)
	}
	waitFor(t, "b and c see b as the vault host", 10*time.Second, func() bool { return b.n.Config().VaultHost == "b" && c.n.Config().VaultHost == "b" })
	c.n.Vault().Invalidate()
	s, err := c.n.Vault().Get(ctx, "t", "MY_TOKEN")
	if err != nil || s.Value != "x-b" {
		t.Fatalf("the policy carried over: %+v %v", s, err)
	}
	// The leader (a) moves the role from b to c without b handing it over: c doesn't serve
	// until b does.
	if err := a.n.SetVaultHost(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "everyone sees c as the vault host", 10*time.Second, func() bool {
		return a.n.Config().VaultHost == "c" && b.n.Config().VaultHost == "c" && c.n.Config().VaultHost == "c"
	})
	a.n.Vault().Invalidate()
	if _, err := a.n.Vault().Get(ctx, "t", "github"); !errors.Is(err, ErrVaultDenied) || !strings.Contains(err.Error(), "rux quorum vault-host c") {
		t.Fatalf("before b hands over: %v", err)
	}
	if err := b.n.SetVaultHost(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "c takes the role up", 10*time.Second, func() bool {
		a.n.Vault().Invalidate()
		_, err := a.n.Vault().Get(ctx, "t", "github")
		return err == nil
	})
}

// raft requests on a member's connection must name that member at its address.
func TestRaftRequestsBoundToMember(t *testing.T) {
	enc := func(typ byte, v any, extra []byte) []byte {
		var buf bytes.Buffer
		buf.WriteByte(typ)
		if err := codec.NewEncoder(&buf, &codec.MsgpackHandle{}).Encode(v); err != nil {
			t.Fatal(err)
		}
		return append(buf.Bytes(), extra...)
	}
	hdr := func(id string) raft.RPCHeader {
		return raft.RPCHeader{ProtocolVersion: raft.ProtocolVersionMax, ID: []byte(id), Addr: []byte("http://" + id)}
	}
	check := func(typ byte, h raft.RPCHeader) error {
		if string(h.ID) != "b" || string(h.Addr) != "http://b" {
			return errRPCIdentity
		}
		return nil
	}
	read := func(in []byte) ([]byte, error) {
		a, z := net.Pipe()
		go func() { z.Write(in); z.Close() }()
		return io.ReadAll(newRPCConn(a, check))
	}
	good := append(enc(rpcAppendEntries, &raft.AppendEntriesRequest{RPCHeader: hdr("b"), Term: 3,
		Entries: []*raft.Log{{Index: 1, Term: 3, Data: []byte("hello"), AppendedAt: time.Now()}}}, nil),
		enc(rpcInstallSnapshot, &raft.InstallSnapshotRequest{RPCHeader: hdr("b"), Term: 3, Size: 5}, []byte("snap!"))...)
	good = append(good, enc(rpcRequestVote, &raft.RequestVoteRequest{RPCHeader: hdr("b"), Term: 4}, nil)...)
	out, err := read(good)
	if err != nil || !bytes.Equal(out, good) {
		t.Fatalf("requests from the member pass unchanged: err %v, %d of %d bytes", err, len(out), len(good))
	}
	first := enc(rpcRequestVote, &raft.RequestVoteRequest{RPCHeader: hdr("b"), Term: 4}, nil)
	bad := enc(rpcRequestVote, &raft.RequestVoteRequest{RPCHeader: hdr("c"), Term: 9}, nil)
	if out, err := read(append(append([]byte(nil), first...), bad...)); !errors.Is(err, errRPCIdentity) || !bytes.Equal(out, first) {
		t.Fatalf("a request naming another server: %v (%d bytes passed, want %d)", err, len(out), len(first))
	}
}

// A vault host upgraded from a rux that kept the policy only in the replicated config starts
// from that copy, once, and keeps it in its own file from then on.
func TestVaultHostStartsFromThePacksPolicyOnce(t *testing.T) {
	nodes := createPack(t, "a", "b")
	a, b := nodes[0], nodes[1]
	a.vault.mu.Lock()
	a.vault.vals["MY_TOKEN"] = "x"
	a.vault.mu.Unlock()
	ctx := context.Background()
	// The policy as an earlier rux left it: in the replicated config only.
	p := a.n.Config().Policy
	if p.Members == nil {
		p.Members = map[string]MemberPolicy{}
	}
	p.Members["b"] = MemberPolicy{Allow: append(append([]string(nil), DefaultAllow...), "MY_TOKEN")}
	if err := a.n.applyLocal(command{Op: cmdPolicy, Policy: &p}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "b sees the policy", 10*time.Second, func() bool { return b.n.Config().Policy.Allows("b", "MY_TOKEN") })
	a.stop()
	if err := os.Remove(vaultPolicyPath(a.dir)); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	a2 := restart(t, a)
	waitFor(t, "a back", 15*time.Second, func() bool { return a2.n.InPack() })
	b.n.Vault().Invalidate()
	var got Secret
	waitFor(t, "b reads MY_TOKEN from the upgraded vault host", 15*time.Second, func() bool {
		s, err := b.n.Vault().Get(ctx, "t", "MY_TOKEN")
		got = s
		return err == nil
	})
	if got.Value != "x" {
		t.Fatalf("got %q", got.Value)
	}
	if _, err := os.Stat(vaultPolicyPath(a2.dir)); err != nil {
		t.Fatalf("the vault host didn't keep the policy in its own file: %v", err)
	}
	if !a2.n.Policy().Allows("b", "MY_TOKEN") {
		t.Fatalf("the vault host's own policy lost b's entry: %+v", a2.n.Policy())
	}
}
