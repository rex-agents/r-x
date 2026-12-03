package quorum

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/raft"
)

type fakeVault struct {
	mu    sync.Mutex
	vals  map[string]string
	calls atomic.Int32
}

func (f *fakeVault) Get(ctx context.Context, name string) (Secret, error) {
	f.calls.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if v, ok := f.vals[name]; ok {
		return Secret{Name: name, Value: v}, nil
	}
	return Secret{}, ErrSecretMissing
}

type tnode struct {
	name     string
	n        *Node
	srv      *httptest.Server
	dir      string
	vault    *fakeVault
	executed chan Placement
	mu       sync.Mutex // guards slots and load, which the test changes while reports read them
	slots    int
	load     float64
}

func newTNode(t *testing.T, name string) *tnode {
	t.Helper()
	tn := &tnode{name: name, dir: t.TempDir(), slots: 4, executed: make(chan Placement, 16),
		vault: &fakeVault{vals: map[string]string{"ANTHROPIC_API_KEY": "sk-test", "github": "ghp"}}}
	tn.srv = httptest.NewUnstartedServer(nil)
	url := "http://" + tn.srv.Listener.Addr().String()
	n, err := New(Config{
		Dir: tn.dir, Name: name, AdvertiseURL: url, ReportInterval: 100 * time.Millisecond,
		PlaceTimeout: 10 * time.Second, Vault: tn.vault,
		LocalReport: func(ctx context.Context) Report {
			return Report{Host: HostInfo{OS: "linux", CPUs: 4, GuestsMax: tn.getSlots(), Load: tn.getLoad()}}
		},
		Execute: func(ctx context.Context, p Placement) (json.RawMessage, error) {
			tn.executed <- p
			return json.RawMessage(`"started"`), nil
		},
		Raft: func(c *raft.Config) {
			c.HeartbeatTimeout = 150 * time.Millisecond
			c.ElectionTimeout = 150 * time.Millisecond
			c.LeaderLeaseTimeout = 100 * time.Millisecond
			c.CommitTimeout = 20 * time.Millisecond
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	tn.n = n
	tn.srv.Config.Handler = n.Handler()
	tn.srv.Start()
	if err := n.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tn.stop)
	return tn
}

func (tn *tnode) stop() {
	tn.n.Close()
	tn.srv.CloseClientConnections()
	tn.srv.Close()
}

func waitFor(t *testing.T, what string, d time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func join(t *testing.T, leader, m *tnode) {
	t.Helper()
	code, _, err := leader.n.Invite()
	if err != nil {
		t.Fatal(err)
	}
	if err := m.n.Join(context.Background(), leader.srv.URL, code); err != nil {
		t.Fatal(err)
	}
}

func createPack(t *testing.T, names ...string) []*tnode {
	t.Helper()
	var nodes []*tnode
	for _, name := range names {
		nodes = append(nodes, newTNode(t, name))
	}
	if err := nodes[0].n.Create(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first leader", 10*time.Second, func() bool { return nodes[0].n.IsLeader() })
	for _, m := range nodes[1:] {
		waitFor(t, "invite", 10*time.Second, func() bool { _, _, err := nodes[0].n.Invite(); return err == nil })
		join(t, nodes[0], m)
	}
	for _, m := range nodes {
		waitFor(t, m.name+" sees all members", 10*time.Second, func() bool { return len(m.n.Config().Members) == len(nodes) })
	}
	return nodes
}

func leaderOf(nodes []*tnode) *tnode {
	for _, n := range nodes {
		if n.n.IsLeader() {
			return n
		}
	}
	return nil
}

func TestThreeNodeElectionAndFailover(t *testing.T) {
	nodes := createPack(t, "a", "b", "c")
	waitFor(t, "three voters", 10*time.Second, func() bool { return len(nodes[0].n.Status().Voters) == 3 })
	if !nodes[0].n.Status().AutoFailover {
		t.Fatal("three members should fail over automatically")
	}
	first := leaderOf(nodes)
	if first == nil || first.name != "a" {
		t.Fatalf("leader = %v", first)
	}
	term := first.n.Term()
	// the leader's pack view lists everyone, online, with their host reports
	waitFor(t, "all online", 10*time.Second, func() bool {
		s := first.n.Pack().Snapshot()
		if len(s.Authorities) != 3 {
			return false
		}
		for _, a := range s.Authorities {
			if a.Status != "online" || a.Host.CPUs != 4 {
				return false
			}
		}
		return true
	})
	// a member's view comes from the leader
	waitFor(t, "member view", 10*time.Second, func() bool {
		s := nodes[2].n.Pack().Snapshot()
		return !s.Degraded && s.Leader == "a" && len(s.Authorities) == 3
	})

	first.stop()
	rest := nodes[1:]
	waitFor(t, "new leader", 15*time.Second, func() bool { return leaderOf(rest) != nil })
	second := leaderOf(rest)
	if second.n.Term() <= term {
		t.Fatalf("term did not advance: %d -> %d", term, second.n.Term())
	}
	// the config survived on the new leader, and placement works on the two left
	if len(second.n.Config().Members) != 3 || second.n.Config().VaultHost != "a" {
		t.Fatalf("config lost: %+v", second.n.Config())
	}
	waitFor(t, "survivors online", 10*time.Second, func() bool {
		s := second.n.Pack().Snapshot()
		on := 0
		for _, a := range s.Authorities {
			if a.Status == "online" {
				on++
			}
		}
		return on == 2
	})
	p, err := rest[0].n.Place(context.Background(), PlaceRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if p.Term != second.n.Term() {
		t.Fatalf("placement term %d, leader term %d", p.Term, second.n.Term())
	}
}

func TestPlaceQueuesDuringFailover(t *testing.T) {
	nodes := createPack(t, "a", "b", "c")
	waitFor(t, "three voters", 10*time.Second, func() bool { return len(nodes[0].n.Status().Voters) == 3 })
	nodes[0].stop()
	var p Placement
	var err error
	done := make(chan struct{})
	go func() {
		p, err = nodes[1].n.Place(context.Background(), PlaceRequest{})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("placement never completed")
	}
	if err != nil {
		t.Fatal(err)
	}
	if p.Authority == "a" {
		t.Fatalf("placed on the dead leader")
	}
}

func TestFencing(t *testing.T) {
	nodes := createPack(t, "a", "b")
	a, b := nodes[0], nodes[1]
	p, err := a.n.Place(context.Background(), PlaceRequest{Pinned: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.n.Execute(context.Background(), p, json.RawMessage(`{"x":1}`)); err != nil {
		// executes on b through /quorum/execute
		t.Fatal(err)
	}
	select {
	case got := <-b.executed:
		if got.Term != p.Term || string(got.Payload) != `{"x":1}` || !got.Remote {
			t.Fatalf("executed %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("not executed on b")
	}
	// a placement runs once
	if _, err := a.n.Execute(context.Background(), p, nil); !errors.Is(err, ErrNotPlaced) {
		t.Fatalf("again: %v", err)
	}
	// a placement from an older term is refused, locally and remotely
	stale := p
	stale.Term = p.Term - 1
	if _, err := b.n.AcceptPlacement(context.Background(), stale); !errors.Is(err, ErrStaleTerm) {
		t.Fatalf("local: %v", err)
	}
	p2, err := a.n.Place(context.Background(), PlaceRequest{Pinned: "b"})
	if err != nil {
		t.Fatal(err)
	}
	stale2 := p2
	stale2.Term = p2.Term - 1
	if _, err := a.n.Execute(context.Background(), stale2, nil); !errors.Is(err, ErrNotPlaced) {
		t.Fatalf("remote: %v", err)
	}
	if len(b.executed) != 0 {
		t.Fatal("stale placement ran")
	}
	// a term ahead of raft's is refused, so it can't move the fence past real placements
	termWait = 100 * time.Millisecond
	t.Cleanup(func() { termWait = 2 * time.Second })
	ahead := p
	ahead.Term = p.Term + 1000
	if _, err := b.n.AcceptPlacement(context.Background(), ahead); !errors.Is(err, ErrStaleTerm) {
		t.Fatalf("a term ahead: %v", err)
	}
	if _, err := b.n.AcceptPlacement(context.Background(), p); err != nil {
		t.Fatalf("after a term ahead was refused: %v", err)
	}
}

// Only a placement the leader made for this authority, brought by the member that asked for
// it, runs: not one a member makes up, and not one placed for another authority.
func TestExecuteNeedsLeaderPlacement(t *testing.T) {
	nodes := createPack(t, "a", "b", "c")
	a, b, c := nodes[0], nodes[1], nodes[2]
	ctx := context.Background()
	made := Placement{ID: "made-up", Authority: "c", URL: c.srv.URL, Term: c.n.Term(), Requester: "b"}
	if _, err := b.n.Execute(ctx, made, json.RawMessage(`{}`)); !errors.Is(err, ErrNotPlaced) {
		t.Fatalf("made up: %v", err)
	}
	p, err := b.n.Place(ctx, PlaceRequest{Pinned: "c"})
	if err != nil {
		t.Fatal(err)
	}
	// someone else's placement
	if _, err := a.n.Execute(ctx, p, json.RawMessage(`{}`)); !errors.Is(err, ErrNotPlaced) {
		t.Fatalf("brought by another member: %v", err)
	}
	// sent to the wrong authority
	wrong := p
	wrong.URL = a.srv.URL
	if _, err := b.n.Execute(ctx, wrong, json.RawMessage(`{}`)); !errors.Is(err, ErrNotPlaced) {
		t.Fatalf("to another authority: %v", err)
	}
	if len(c.executed) != 0 || len(a.executed) != 0 {
		t.Fatal("an unverified placement ran")
	}
	if _, err := b.n.Execute(ctx, p, json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	if len(c.executed) != 1 {
		t.Fatal("the leader's placement didn't run")
	}
}

func TestTwoNodeManualPromote(t *testing.T) {
	nodes := createPack(t, "a", "b")
	a, b := nodes[0], nodes[1]
	if got := a.n.Status(); got.AutoFailover || len(got.Voters) != 1 {
		t.Fatalf("two members must have one voter and no failover: %+v", got)
	}
	term := a.n.Term()
	a.stop()
	time.Sleep(time.Second)
	if b.n.IsLeader() {
		t.Fatal("two members must not fail over by themselves")
	}
	if _, err := b.n.Place(shortCtx(t), PlaceRequest{}); err == nil {
		t.Fatal("placement without a leader should fail after queueing")
	}
	if err := b.n.Promote(context.Background(), "b"); err != nil {
		t.Fatal(err)
	}
	if !b.n.IsLeader() || b.n.Term() <= term {
		t.Fatalf("promote: leader=%v term=%d (was %d)", b.n.IsLeader(), b.n.Term(), term)
	}
	if len(b.n.Config().Members) != 2 {
		t.Fatalf("config lost: %+v", b.n.Config())
	}
	waitFor(t, "self online", 5*time.Second, func() bool {
		_, err := b.n.Place(context.Background(), PlaceRequest{})
		return err == nil
	})
}

func shortCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	t.Cleanup(cancel)
	return ctx
}

func TestPromoteLiveLeaderTwoNodes(t *testing.T) {
	nodes := createPack(t, "a", "b")
	a, b := nodes[0], nodes[1]
	term := a.n.Term()
	if err := a.n.Promote(context.Background(), "b"); err != nil { // asks b to take over
		t.Fatal(err)
	}
	waitFor(t, "b leads", 15*time.Second, func() bool { return b.n.IsLeader() })
	waitFor(t, "a follows", 15*time.Second, func() bool { return !a.n.IsLeader() })
	if b.n.Term() <= term {
		t.Fatal("term did not advance")
	}
}

func TestScheduler(t *testing.T) {
	c := func(name string, used, max int, load float64) candidate {
		return candidate{Name: name, Host: HostInfo{GuestsUsed: used, GuestsMax: max, Load: load}}
	}
	cands := []candidate{c("a", 2, 4, 0.1), c("b", 1, 4, 0.9), c("c", 1, 4, 0.2), c("d", 4, 4, 0)}
	cases := []struct {
		req  PlaceRequest
		want string
	}{
		{PlaceRequest{}, "c"},                            // 3 free slots, lower load than b
		{PlaceRequest{Pinned: "d"}, "d"},                 // pinned wins, even when full
		{PlaceRequest{Requester: "b"}, "c"},              // load beats locality
		{PlaceRequest{Pinned: "a", Requester: "b"}, "a"}, // pinned beats everything
	}
	for _, tc := range cases {
		got, err := schedule(cands, tc.req)
		if err != nil || got.Name != tc.want {
			t.Errorf("%+v: got %v, %v want %s", tc.req, got.Name, err, tc.want)
		}
	}
	tie := []candidate{c("a", 1, 4, 0.5), c("b", 1, 4, 0.5), c("c", 1, 4, 0.5)}
	if got, _ := schedule(tie, PlaceRequest{Requester: "b"}); got.Name != "b" {
		t.Errorf("tie should go to the requester, got %s", got.Name)
	}
	if got, _ := schedule(tie, PlaceRequest{}); got.Name != "a" {
		t.Errorf("tie without requester should be stable, got %s", got.Name)
	}
	if _, err := schedule([]candidate{c("a", 4, 4, 0)}, PlaceRequest{}); !errors.Is(err, ErrNoCapacity) {
		t.Errorf("full pack: %v", err)
	}
	if _, err := schedule(cands, PlaceRequest{Pinned: "zzz"}); !errors.Is(err, ErrUnknownAuthority) {
		t.Errorf("unknown pin: %v", err)
	}
}

// A thread only goes to an authority that can run a kind of guest it may use: the most free
// of those, never a freer one that can't. One that hasn't reported is assumed able to.
func TestSchedulerCaps(t *testing.T) {
	c := func(name string, used int, caps ...string) candidate {
		return candidate{Name: name, Host: HostInfo{GuestsUsed: used, GuestsMax: 4, Caps: caps}}
	}
	cands := []candidate{c("linux", 0, "container:docker", "host"), c("mac1", 3, "macos", "linux", "container:apple", "host"), c("mac2", 1, "macos", "container:apple", "host")}
	if got, err := schedule(cands, PlaceRequest{Kinds: []string{"macos"}}); err != nil || got.Name != "mac2" {
		t.Errorf("macos: %v %v", got.Name, err)
	}
	if got, _ := schedule(cands, PlaceRequest{Kinds: []string{"linux", "container:podman"}}); got.Name != "mac1" {
		t.Errorf("linux: %v", got.Name)
	}
	if got, _ := schedule(cands, PlaceRequest{}); got.Name != "linux" {
		t.Errorf("no kinds: %v", got.Name)
	}
	_, err := schedule(cands, PlaceRequest{Kinds: []string{"macos"}, Pinned: "linux"})
	if !errors.Is(err, ErrIncapable) || !strings.Contains(err.Error(), "linux can run container:docker, host") {
		t.Errorf("pinned to an incapable host: %v", err)
	}
	if _, err := schedule(cands, PlaceRequest{Kinds: []string{"fly"}}); !errors.Is(err, ErrIncapable) || errorCode(err) != "incapable" {
		t.Errorf("nobody runs fly: %v", err)
	}
	// An authority that hasn't reported: fine for an unzoned project, skipped for a zoned one.
	withOld := append(cands, c("old", 0))
	if got, err := schedule(withOld, PlaceRequest{Kinds: []string{"fly"}}); err != nil || got.Name != "old" {
		t.Errorf("unreported caps, unzoned: %v %v", got.Name, err)
	}
	if _, err := schedule(withOld, PlaceRequest{Kinds: []string{"fly"}, Zoned: true}); !errors.Is(err, ErrIncapable) {
		t.Errorf("unreported caps, zoned: %v", err)
	}
	if got, _ := schedule(withOld, PlaceRequest{Kinds: []string{"container:docker"}, Zoned: true}); got.Name != "linux" {
		t.Errorf("zoned skips the freer unreported one: %v", got.Name)
	}
	_, err = schedule(withOld, PlaceRequest{Kinds: []string{"container:docker"}, Zoned: true, Pinned: "old"})
	if !errors.Is(err, ErrIncapable) || !strings.Contains(err.Error(), "old hasn't reported what it can run yet") {
		t.Errorf("zoned pin to an unreported authority: %v", err)
	}
	if got, err := schedule(withOld, PlaceRequest{Kinds: []string{"container:docker"}, Pinned: "old"}); err != nil || got.Name != "old" {
		t.Errorf("unzoned pin to an unreported authority: %v %v", got.Name, err)
	}
	if _, err := schedule([]candidate{c("mac", 4, "macos"), c("linux", 0, "host")}, PlaceRequest{Kinds: []string{"macos"}}); !errors.Is(err, ErrNoCapacity) {
		t.Errorf("full Mac: %v", err)
	}
}

func TestPlacementUsesReports(t *testing.T) {
	nodes := createPack(t, "a", "b")
	a, b := nodes[0], nodes[1]
	a.setSlots(2)
	b.setSlots(6)
	waitFor(t, "b has more room", 10*time.Second, func() bool {
		p, err := a.n.Place(context.Background(), PlaceRequest{Requester: "a"})
		return err == nil && p.Authority == "b"
	})
	p, err := b.n.Place(context.Background(), PlaceRequest{Pinned: "a"})
	if err != nil || p.Authority != "a" {
		t.Fatalf("pinned: %+v %v", p, err)
	}
	if _, err := b.n.Place(context.Background(), PlaceRequest{Pinned: "nope"}); !errors.Is(err, ErrUnknownAuthority) {
		t.Fatalf("unknown pin: %v", err)
	}
}

func TestInviteIsOneTime(t *testing.T) {
	nodes := createPack(t, "a")
	b := newTNode(t, "b")
	c := newTNode(t, "c")
	code, exp, err := nodes[0].n.Invite()
	if err != nil || time.Until(exp) < 9*time.Minute {
		t.Fatalf("invite: %v %v", exp, err)
	}
	if err := b.n.Join(context.Background(), nodes[0].srv.URL, "wrong"); !errors.Is(err, ErrBadCode) {
		t.Fatalf("wrong code: %v", err)
	}
	if err := b.n.Join(context.Background(), nodes[0].srv.URL, code); err != nil {
		t.Fatal(err)
	}
	if err := c.n.Join(context.Background(), nodes[0].srv.URL, code); !errors.Is(err, ErrBadCode) {
		t.Fatalf("reused code: %v", err)
	}
	info, err := os.Stat(statePath(b.dir))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("quorum.json: %v %v", info, err)
	}
	waitFor(t, "b sees the leader", 10*time.Second, func() bool { l, _ := b.n.Leader(); return l != "" })
	// a member can't hand out codes
	if _, _, err := b.n.Invite(); !errors.Is(err, ErrNotLeader) {
		t.Fatalf("member invite: %v", err)
	}
}

func TestLeave(t *testing.T) {
	nodes := createPack(t, "a", "b")
	if err := nodes[1].n.Leave(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a forgets b", 10*time.Second, func() bool { return len(nodes[0].n.Config().Members) == 1 })
	if nodes[1].n.InPack() {
		t.Fatal("b should be out of the pack")
	}
	if _, err := os.Stat(statePath(nodes[1].dir)); !os.IsNotExist(err) {
		t.Fatal("quorum.json should be gone")
	}
	if err := nodes[0].n.Leave(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestVaultPolicyAuditAndCache(t *testing.T) {
	nodes := createPack(t, "a", "b")
	a, b := nodes[0], nodes[1]
	ctx := context.Background()
	// Start from a member the operator has denied everything (a new member gets DefaultAllow).
	if err := a.n.Deny(ctx, "b", DefaultAllow...); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "deny replicated", 10*time.Second, func() bool { return !b.n.Config().Policy.Allows("b", "ANTHROPIC_API_KEY") })
	if _, err := b.n.Vault().Get(ctx, "t1", "ANTHROPIC_API_KEY"); !errors.Is(err, ErrVaultDenied) {
		t.Fatalf("no policy should deny: %v", err)
	}
	if b.n.Vault().OK() == false {
		t.Fatal("a denial is an answer: the vault is reachable")
	}
	// policy is edited on the vault host only
	if err := b.n.Allow(ctx, "b", "ANTHROPIC_API_KEY"); err == nil {
		t.Fatal("a member must not edit the policy")
	}
	if err := a.n.Allow(ctx, "b", "ANTHROPIC_API_KEY"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "policy replicated", 10*time.Second, func() bool { return b.n.Config().Policy.Allows("b", "ANTHROPIC_API_KEY") })
	s, err := b.n.Vault().Get(ctx, "t1", "ANTHROPIC_API_KEY")
	if err != nil || s.Value != "sk-test" {
		t.Fatalf("allowed: %+v %v", s, err)
	}
	if _, err := b.n.Vault().Get(ctx, "t1", "github"); !errors.Is(err, ErrVaultDenied) {
		t.Fatalf("github isn't allowed: %v", err)
	}
	// TTL cache: the second Get doesn't reach the vault host
	before := a.vault.calls.Load()
	if _, err := b.n.Vault().Get(ctx, "t2", "ANTHROPIC_API_KEY"); err != nil {
		t.Fatal(err)
	}
	if a.vault.calls.Load() != before {
		t.Fatal("cached secret should not ask the vault host")
	}
	// past the TTL it asks again
	now := time.Now().Add(11 * time.Minute)
	b.n.Vault().now = func() time.Time { return now }
	if _, err := b.n.Vault().Get(ctx, "t3", "ANTHROPIC_API_KEY"); err != nil {
		t.Fatal(err)
	}
	if a.vault.calls.Load() != before+1 {
		t.Fatalf("expired secret should be fetched again (%d -> %d)", before, a.vault.calls.Load())
	}
	// deny takes it away again
	if err := a.n.Deny(ctx, "b", "ANTHROPIC_API_KEY"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "deny replicated", 10*time.Second, func() bool { return !a.n.Config().Policy.Allows("b", "ANTHROPIC_API_KEY") })
	b.n.Vault().Invalidate()
	if _, err := b.n.Vault().Get(ctx, "t4", "ANTHROPIC_API_KEY"); !errors.Is(err, ErrVaultDenied) {
		t.Fatalf("after deny: %v", err)
	}
	// missing secret
	if err := a.n.Allow(ctx, "b", "NOPE"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "replicated", 10*time.Second, func() bool { return b.n.Config().Policy.Allows("b", "NOPE") })
	if _, err := b.n.Vault().Get(ctx, "t5", "NOPE"); !errors.Is(err, ErrSecretMissing) {
		t.Fatalf("missing: %v", err)
	}
	// the audit log has every request, with member, thread, secret and time, and no values
	// (A cached use is reported to the vault host in the background, so wait for it.)
	var data []byte

	waitFor(t, "the audit notice for the cached use", 5*time.Second, func() bool {
		data, err = os.ReadFile(filepath.Join(a.dir, "quorum-audit.jsonl"))
		return err == nil && strings.Count(string(data), "\n") >= 7
	})
	if strings.Contains(string(data), "sk-test") {
		t.Fatal("audit log holds a secret")
	}
	var entries []AuditEntry
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var e AuditEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, e)
	}
	if len(entries) != 7 { // six requests and one cached use, which the host hears of
		t.Fatalf("%d audit entries: %s", len(entries), data)
	}
	if e := entries[0]; e.Member != "b" || e.Thread != "t1" || e.Secret != "ANTHROPIC_API_KEY" || e.Result != "denied" || e.Time.IsZero() {
		t.Fatalf("first entry: %+v", e)
	}
	if info, _ := os.Stat(filepath.Join(a.dir, "quorum-audit.jsonl")); info.Mode().Perm() != 0o600 {
		t.Fatal("audit log should be 0600")
	}
}

func TestVaultUnreachable(t *testing.T) {
	nodes := createPack(t, "a", "b")
	a, b := nodes[0], nodes[1]
	ctx := context.Background()
	if err := a.n.Allow(ctx, "b", "ANTHROPIC_API_KEY", "github"); err != nil {
		t.Fatal(err)
	}
	// Both are defaults, so wait for b to have applied its own membership (which writes its policy),
	// not just for Allows: that's true at once, and a later apply that adds b's policy drops the cache.
	waitFor(t, "policy replicated", 10*time.Second, func() bool {
		_, ok := b.n.Config().Policy.Members["b"]
		return ok && b.n.Config().Policy.Allows("b", "github")
	})
	if _, err := b.n.Vault().Get(ctx, "t", "ANTHROPIC_API_KEY"); err != nil {
		t.Fatal(err)
	}
	a.stop()
	// the cached key keeps working, a new one fails distinctly
	if _, err := b.n.Vault().Get(ctx, "t", "ANTHROPIC_API_KEY"); err != nil {
		t.Fatalf("cached key: %v", err)
	}
	if _, err := b.n.Vault().Get(ctx, "t", "github"); !errors.Is(err, ErrVaultUnreachable) {
		t.Fatalf("uncached: %v", err)
	}
	if b.n.Vault().OK() {
		t.Fatal("vault should be reported unreachable")
	}
	if got := b.n.Status().Degraded; !strings.Contains(got, "vault unreachable") && !strings.Contains(got, "no leader") {
		t.Fatalf("status degraded = %q", got)
	}
}

func TestVaultHostItselfIsAudited(t *testing.T) {
	nodes := createPack(t, "a")
	s, err := nodes[0].n.Vault().Get(context.Background(), "t", "github")
	if err != nil || s.Value != "ghp" {
		t.Fatalf("%+v %v", s, err)
	}
	data, _ := os.ReadFile(filepath.Join(nodes[0].dir, "quorum-audit.jsonl"))
	if !strings.Contains(string(data), `"member":"a"`) {
		t.Fatalf("audit: %s", data)
	}
}

func TestStateSurvivesRestart(t *testing.T) {
	nodes := createPack(t, "a", "b")
	b := nodes[1]
	b.stop()
	b2, err := New(Config{Dir: b.dir, Name: "b", AdvertiseURL: b.n.cfg.AdvertiseURL, Raft: b.n.cfg.Raft, ReportInterval: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if !b2.InPack() || b2.Name() != "b" {
		t.Fatal("state lost")
	}
}

func TestPackAdapter(t *testing.T) {
	nodes := createPack(t, "a", "b")
	ad := NewPackAdapter(nodes[0].n)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ev, _ := ad.Subscribe(ctx)
	nodes[1].setLoad(3)
	nodes[1].n.NotifyChange()
	waitFor(t, "b up", 10*time.Second, func() bool {
		p, _ := ad.Pack(ctx)
		return len(p.Authorities) == 2 && p.Authorities[1].Status == "up" && p.Leader == "a" && p.VaultHost == "a"
	})
	select {
	case e := <-ev:
		if e.Type != "pack" && e.Type != "pack.delta" {
			t.Fatalf("event %q", e.Type)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
	if _, err := ad.Threads(ctx, ""); err != nil {
		t.Fatal(err)
	}
}

// restart brings a stopped node back from its data directory, on the same address.
func restart(t *testing.T, old *tnode) *tnode {
	t.Helper()
	addr := old.srv.Listener.Addr().String()
	tn := &tnode{name: old.name, dir: old.dir, slots: old.getSlots(), executed: make(chan Placement, 16), vault: old.vault}
	tn.srv = httptest.NewUnstartedServer(nil)
	tn.srv.Listener.Close()
	var l net.Listener
	var err error
	waitFor(t, "the old port to free up", 5*time.Second, func() bool { l, err = net.Listen("tcp", addr); return err == nil })
	tn.srv.Listener = l
	n, err := New(Config{
		Dir: tn.dir, Name: tn.name, AdvertiseURL: "http://" + addr, ReportInterval: 100 * time.Millisecond,
		PlaceTimeout: 10 * time.Second, Vault: tn.vault,
		LocalReport: func(ctx context.Context) Report {
			return Report{Host: HostInfo{OS: "linux", CPUs: 4, GuestsMax: tn.getSlots()}}
		},
		Execute: func(ctx context.Context, p Placement) (json.RawMessage, error) {
			return json.RawMessage(`"started"`), nil
		},
		Raft: func(c *raft.Config) {
			c.HeartbeatTimeout = 150 * time.Millisecond
			c.ElectionTimeout = 150 * time.Millisecond
			c.LeaderLeaseTimeout = 100 * time.Millisecond
			c.CommitTimeout = 20 * time.Millisecond
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	tn.n = n
	tn.srv.Config.Handler = n.Handler()
	tn.srv.Start()
	if err := n.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tn.stop)
	return tn
}

// A leader that restarts rejoins the pack with its membership, as a voter.
func TestLeaderRestartKeepsMembership(t *testing.T) {
	nodes := createPack(t, "a", "b", "c")
	a := nodes[0]
	waitFor(t, "three voters", 10*time.Second, func() bool { return len(a.n.Status().Voters) == 3 })
	a.stop()
	rest := nodes[1:]
	waitFor(t, "a new leader", 15*time.Second, func() bool { return leaderOf(rest) != nil })
	newLeader := leaderOf(rest)

	a2 := restart(t, a)
	waitFor(t, "the old leader to know the pack again", 15*time.Second, func() bool {
		st := a2.n.Status()
		return st.InPack && st.Leader == newLeader.name && len(st.Members) == 3 && st.VaultHost == "a"
	})
	if a2.n.IsLeader() {
		t.Error("the restarted authority should follow the new leader")
	}
	voters := a2.n.Status().Voters
	if len(voters) != 3 {
		t.Errorf("voters = %v, want all three", voters)
	}
	// The other members can still reach it: the vault answers, and it's seen online.
	if _, err := rest[0].n.Vault().Get(context.Background(), "t1", "ANTHROPIC_API_KEY"); err != nil && !errors.Is(err, ErrVaultDenied) {
		t.Errorf("the vault on the restarted host: %v", err)
	}
	waitFor(t, "a online in the leader's view", 10*time.Second, func() bool {
		for _, x := range newLeader.n.Pack().Snapshot().Authorities {
			if x.Name == "a" && x.Status == "online" {
				return true
			}
		}
		return false
	})
}

// A new member can use the model providers' credentials and GitHub; other secrets are denied.
func TestDefaultPolicyForNewMembers(t *testing.T) {
	nodes := createPack(t, "a", "b")
	a, b := nodes[0], nodes[1]
	a.vault.mu.Lock()
	a.vault.vals["MY_TOKEN"] = "x"
	a.vault.mu.Unlock()
	ctx := context.Background()
	waitFor(t, "policy replicated", 10*time.Second, func() bool { return b.n.Config().Policy.Allows("b", "ANTHROPIC_API_KEY") })
	for _, name := range []string{"ANTHROPIC_API_KEY", "github"} {
		if _, err := b.n.Vault().Get(ctx, "t1", name); err != nil {
			t.Errorf("%s should be allowed by default: %v", name, err)
		}
	}
	if _, err := b.n.Vault().Get(ctx, "t1", "MY_TOKEN"); !errors.Is(err, ErrVaultDenied) {
		t.Errorf("a named secret is denied by default: %v", err)
	}
	if err := a.n.Allow(ctx, "b", "MY_TOKEN"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "allow replicated", 10*time.Second, func() bool { return b.n.Config().Policy.Allows("b", "MY_TOKEN") })
	if !b.n.Config().Policy.Allows("b", "github") {
		t.Error("allowing one secret must keep the defaults")
	}
}

// With the vault host gone for good, the leader moves the role to a member that has its own rix.
func TestVaultHostEscape(t *testing.T) {
	nodes := createPack(t, "a", "b", "c")
	waitFor(t, "three voters", 10*time.Second, func() bool { return len(nodes[0].n.Status().Voters) == 3 })
	nodes[0].stop() // the vault host
	rest := nodes[1:]
	waitFor(t, "a new leader", 15*time.Second, func() bool { return leaderOf(rest) != nil })
	leader := leaderOf(rest)
	var follower *tnode
	for _, x := range rest {
		if x != leader {
			follower = x
		}
	}
	ctx := context.Background()
	if _, err := follower.n.Vault().Get(ctx, "t1", "ANTHROPIC_API_KEY"); !errors.Is(err, ErrVaultUnreachable) {
		t.Fatalf("with the vault host gone: %v", err)
	}
	if err := follower.n.SetVaultHost(ctx, follower.name); err == nil {
		t.Fatal("a member that is neither the leader nor the vault host must not take the role")
	}
	if err := leader.n.SetVaultHost(ctx, "nobody"); !errors.Is(err, ErrUnknownAuthority) {
		t.Fatalf("an unknown authority: %v", err)
	}
	if err := leader.n.SetVaultHost(ctx, follower.name); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the move replicated", 10*time.Second, func() bool {
		return leader.n.Config().VaultHost == follower.name && follower.n.Config().VaultHost == follower.name
	})
	leader.n.Vault().Invalidate()
	if s, err := leader.n.Vault().Get(ctx, "t2", "ANTHROPIC_API_KEY"); err != nil || s.Value != "sk-test" {
		t.Fatalf("the new vault host serves the key: %+v %v", s, err)
	}
}

func (tn *tnode) getSlots() int     { tn.mu.Lock(); defer tn.mu.Unlock(); return tn.slots }
func (tn *tnode) getLoad() float64  { tn.mu.Lock(); defer tn.mu.Unlock(); return tn.load }
func (tn *tnode) setSlots(n int)    { tn.mu.Lock(); tn.slots = n; tn.mu.Unlock() }
func (tn *tnode) setLoad(l float64) { tn.mu.Lock(); tn.load = l; tn.mu.Unlock() }

func TestSchedulerFitsResources(t *testing.T) {
	c := func(name string, cpus int, memG uint64, used int) candidate {
		return candidate{Name: name, Host: HostInfo{CPUs: cpus, Mem: memG << 30, GuestsUsed: used, GuestsMax: 8}}
	}
	cands := []candidate{c("small", 4, 8, 0), c("big", 16, 64, 4), c("unknown", 0, 0, 7)}
	cases := []struct {
		req  PlaceRequest
		want string
	}{
		{PlaceRequest{}, "small"},                              // most free slots
		{PlaceRequest{CPUs: 8}, "big"},                         // small has too few CPUs
		{PlaceRequest{Mem: 16 << 30}, "big"},                   // or too little memory
		{PlaceRequest{CPUs: 4, Mem: 8 << 30}, "small"},         // exactly fits
		{PlaceRequest{Pinned: "big", CPUs: 16}, "big"},         // pinned and big enough
		{PlaceRequest{Pinned: "unknown", CPUs: 64}, "unknown"}, // a host that doesn't report its size fits
	}
	for _, tc := range cases {
		got, err := schedule(cands, tc.req)
		if err != nil || got.Name != tc.want {
			t.Errorf("%+v: got %v, %v want %s", tc.req, got.Name, err, tc.want)
		}
	}
	sized := cands[:2]
	if _, err := schedule(sized, PlaceRequest{CPUs: 32}); !errors.Is(err, ErrTooSmall) {
		t.Errorf("nothing big enough: %v", err)
	}
	_, err := schedule(sized, PlaceRequest{Pinned: "small", Mem: 16 << 30})
	if !errors.Is(err, ErrTooSmall) || !strings.Contains(err.Error(), "small has 4 CPUs and 8.0G") {
		t.Errorf("pinned to a host too small: %v", err)
	}
	full := []candidate{c("small", 4, 8, 8), c("big", 16, 64, 8)}
	if _, err := schedule(full, PlaceRequest{CPUs: 8}); !errors.Is(err, ErrNoCapacity) {
		t.Errorf("big enough but full: %v", err)
	}
}

// Zone (capabilities) and size filter together: only hosts that can run the kind and are big
// enough. Zoned requests skip hosts that haven't reported capabilities, however big; a host that
// doesn't report its size is big enough.
func TestSchedulerZoneAndSize(t *testing.T) {
	c := func(name string, cpus int, memG uint64, caps ...string) candidate {
		return candidate{Name: name, Host: HostInfo{CPUs: cpus, Mem: memG << 30, GuestsMax: 8, Caps: caps}}
	}
	cands := []candidate{
		c("linuxbox", 4, 8, "linux", "host"),
		c("bigmac", 32, 128, "macos", "container:apple", "host"),
		{Name: "silent", Host: HostInfo{CPUs: 64, Mem: 256 << 30, GuestsMax: 8}}, // no caps reported
		c("nosize", 0, 0, "linux"),                                               // capabilities, but no size
	}
	linux := PlaceRequest{Kinds: []string{"linux"}, Zoned: true}
	big := linux
	big.Mem = 16 << 30
	// The only capable host that reports a size is too small; the one that doesn't counts as big enough.
	if got, err := schedule(cands, big); err != nil || got.Name != "nosize" {
		t.Errorf("zoned + 16G: %v %v, want nosize", got.Name, err)
	}
	// Without it, nothing capable fits: too small, naming the capable host, not the big Mac or the silent one.
	_, err := schedule(cands[:3], big)
	if !errors.Is(err, ErrTooSmall) || !strings.Contains(err.Error(), "linuxbox has 4 CPUs and 8.0G") ||
		strings.Contains(err.Error(), "bigmac") || strings.Contains(err.Error(), "silent") {
		t.Errorf("zoned + too big: %v", err)
	}
	// Small enough: the capable host.
	small := linux
	small.CPUs, small.Mem = 2, 4<<30
	if got, err := schedule(cands[:3], small); err != nil || got.Name != "linuxbox" {
		t.Errorf("zoned + fits: %v %v", got.Name, err)
	}
	// Pinned: capability is checked before size.
	if _, err := schedule(cands, PlaceRequest{Pinned: "bigmac", Kinds: []string{"linux"}, Zoned: true, CPUs: 1}); !errors.Is(err, ErrIncapable) {
		t.Errorf("pinned incapable: %v", err)
	}
	if _, err := schedule(cands, PlaceRequest{Pinned: "linuxbox", Kinds: []string{"linux"}, Zoned: true, CPUs: 8}); !errors.Is(err, ErrTooSmall) {
		t.Errorf("pinned capable but small: %v", err)
	}
	if _, err := schedule(cands, PlaceRequest{Pinned: "silent", Kinds: []string{"linux"}, Zoned: true, CPUs: 1}); !errors.Is(err, ErrIncapable) {
		t.Errorf("pinned silent host for a zoned project: %v", err)
	}
	// Unzoned: the silent host is assumed able, and it's the only one big enough.
	if got, err := schedule(cands[:3], PlaceRequest{Kinds: []string{"linux"}, CPUs: 48}); err != nil || got.Name != "silent" {
		t.Errorf("unzoned + 48 CPUs: %v %v", got.Name, err)
	}
}

// A guest bigger than the default needs a free slot per 4 GiB it asks for (a 12G Xcode guest,
// three), so a host isn't given more guest memory than its slots stand for. An idle host takes
// anything that fits, however few slots it has.
func TestSchedulerSlotsByMemory(t *testing.T) {
	c := func(name string, max, used int) candidate {
		return candidate{Name: name, Host: HostInfo{CPUs: 8, Mem: 32 << 30, GuestsMax: max, GuestsUsed: used}}
	}
	if got, err := schedule([]candidate{c("a", 8, 6), c("b", 8, 4)}, PlaceRequest{Mem: 12 << 30}); err != nil || got.Name != "b" {
		t.Errorf("12G with 2 and 4 slots free: %v, %v; want b", got.Name, err)
	}
	if _, err := schedule([]candidate{c("a", 8, 6)}, PlaceRequest{Mem: 12 << 30}); !errors.Is(err, ErrNoCapacity) {
		t.Errorf("12G with 2 slots free: %v, want no capacity", err)
	}
	if got, err := schedule([]candidate{c("a", 8, 6)}, PlaceRequest{}); err != nil || got.Name != "a" {
		t.Errorf("default size with 2 slots free: %v, %v", got.Name, err)
	}
	if got, err := schedule([]candidate{c("cpu-bound", 2, 0)}, PlaceRequest{Mem: 12 << 30}); err != nil || got.Name != "cpu-bound" {
		t.Errorf("idle host with 2 slots and room for 12G: %v, %v", got.Name, err)
	}
}
