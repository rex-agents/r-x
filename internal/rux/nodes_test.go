package rux

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rox"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

const testFP = "5A:3C:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:91"

// fakeNode makes s read one Proxmox node at url, answering with state (which may change).
func fakeNode(s *server, url string, state func() rox.ProxmoxNodeState) *atomic.Int32 {
	var probes atomic.Int32
	s.nodeTargets = func() ([]rox.ProxmoxTarget, error) {
		return []rox.ProxmoxTarget{{Conn: rox.ProxmoxConn{URL: url, Node: "pve"}, Storage: "local-lvm", Backends: []string{"proxmox", "proxmox-vm"}}}, nil
	}
	s.nodeProbe = func(rox.ProxmoxTarget) rox.ProxmoxNodeState { probes.Add(1); return state() }
	return &probes
}

func healthyNode() rox.ProxmoxNodeState {
	return rox.ProxmoxNodeState{Fingerprint: testFP, Version: "8.3.0",
		Status: &rox.ProxmoxNodeStatus{CPU: 0.125, CPUs: 16, Cores: 8, Load: [3]float64{1.5, 1.2, 0.9}, Mem: 64 << 30, MemUsed: 24 << 30,
			RootFS: 100 << 30, RootFSUsed: 30 << 30, Uptime: 273600},
		Storage: &rox.ProxmoxStorageStatus{Name: "local-lvm", Type: "lvmthin", Total: 900 << 30, Used: 300 << 30, Avail: 600 << 30, Active: true},
		Guests: []rox.ProxmoxGuestStat{
			{VMID: 101, Name: "g-a", Type: "lxc", Status: "running", CPU: 0.25, CPUs: 2, Mem: 1 << 30, MaxMem: 4 << 30, Rox: true, Tags: []string{"rox"}},
			{VMID: 102, Name: "g-b", Type: "qemu", Status: "stopped", CPUs: 4, MaxMem: 8 << 30, Rox: true, Tags: []string{"rox"}},
			{VMID: 200, Name: "nas", Type: "qemu", Status: "running", CPU: 0.1, CPUs: 2, Mem: 2 << 30}},
	}
}

func TestNodesOnOneAuthority(t *testing.T) {
	a := newTestAuthority(t, "jarvis", nil)
	var state atomic.Value
	state.Store(healthyNode())
	probes := fakeNode(a.s, "https://pve.lan:8006", func() rox.ProxmoxNodeState { return state.Load().(rox.ProxmoxNodeState) })
	a.s.caps.mu.Lock()
	a.s.caps.kinds = []string{"host", "proxmox"} // proxmox-vm isn't ready here
	a.s.caps.mu.Unlock()
	addThread(t, a, threadMeta{ID: "t1", Project: "web", Status: "idle", Backend: "rox", Runtime: "proxmox", Guest: "g-a", Updated: time.Now(), Created: time.Now()})
	a.s.pollNodes(time.Now())

	p := a.pack(t)
	if len(p.Authorities[0].Nodes) != 1 || len(p.Nodes) != 1 {
		t.Fatalf("nodes %+v / %+v", p.Authorities[0].Nodes, p.Nodes)
	}
	n := p.Nodes[0]
	if n.Name != "pve" || n.Kind != "proxmox" || n.Status != "up" || strings.Join(n.Via, ",") != "jarvis" || n.Key != "proxmox:pve@"+testFP ||
		n.CPU != 12.5 || n.CPUs != 16 || n.Mem != 64<<30 || n.MemUsed != 24<<30 || n.Disk != 900<<30 || n.DiskUsed != 300<<30 ||
		n.StorageType != "lvmthin" || n.Uptime != 273600 || n.Version != "8.3.0" || n.Load[0] != 1.5 || strings.Join(n.Caps, ",") != "proxmox" {
		t.Errorf("node %+v", n)
	}
	// g-a is t1's guest; g-b is rox's with no thread; nas isn't rox's. CPU is percent of one CPU.
	g := n.Guests
	if len(g) != 3 || g[0].Thread != "t1" || g[0].Authority != "jarvis" || g[0].CPU != 50 || g[1].Thread != "" || !g[1].Rox || g[2].Rox || g[2].Thread != "" {
		t.Errorf("guests %+v", g)
	}

	// The token loses Sys.Audit: what it can still read shows, flagged partial.
	st := healthyNode()
	st.Status, st.Missing = nil, []string{"node status (Sys.Audit on /nodes/pve)"}
	state.Store(st)
	a.s.pollNodes(time.Now().Add(time.Minute))
	n = a.pack(t).Nodes[0]
	if n.Status != "partial" || n.CPUs != 0 || len(n.Guests) != 3 || n.Disk != 900<<30 || len(n.Missing) != 1 {
		t.Errorf("partial node %+v", n)
	}

	// Unreachable: shown with the error, and read again only after a growing wait.
	state.Store(rox.ProxmoxNodeState{Err: errors.New("Could not reach the Proxmox API: connection refused")})
	now := time.Now().Add(2 * time.Minute)
	a.s.pollNodes(now)
	n = a.pack(t).Nodes[0]
	if n.Status != "unreachable" || !strings.Contains(n.Error, "connection refused") || len(n.Guests) != 0 {
		t.Errorf("unreachable node %+v", n)
	}
	before := probes.Load()
	a.s.pollNodes(time.Now().Add(nodeEvery + time.Second)) // the backoff is 2×, so not yet
	if probes.Load() != before {
		t.Error("an unreachable node was read again before its backoff")
	}
	a.s.pollNodes(time.Now().Add(3 * nodeEvery))
	if probes.Load() != before+1 {
		t.Error("an unreachable node wasn't read again after its backoff")
	}

	// `rux authority status` lists it.
	state.Store(healthyNode())
	a.s.pollNodes(time.Now().Add(time.Hour))
	var out bytes.Buffer
	writeNodes(&out, a.pack(t).Nodes)
	if s := out.String(); !strings.Contains(s, "node:      pve") || !strings.Contains(s, "proxmox up via jarvis") || !strings.Contains(s, "guests 2/3 running") || !strings.Contains(s, "16 CPUs") {
		t.Errorf("status lines %q", s)
	}

	// The config no longer names it: it's dropped.
	a.s.nodeTargets = func() ([]rox.ProxmoxTarget, error) { return nil, nil }
	a.s.pollNodes(time.Now().Add(2 * time.Hour))
	if p := a.pack(t); len(p.Nodes) != 0 || len(p.Authorities[0].Nodes) != 0 {
		t.Errorf("a node the config dropped is still shown: %+v", p.Nodes)
	}
}

// Two authorities reach the same node by different names; the pack shows it once, via both, with
// each guest mapped to the thread on whichever authority runs it, on the leader and the member,
// and in the monitor as a host with its guests under it.
func TestNodesAcrossThePack(t *testing.T) {
	a, b := packOfTwo(t)
	fakeNode(a.s, "https://pve.lan:8006", healthyNode)
	fakeNode(b.s, "https://10.0.0.5", healthyNode)
	addThread(t, a, threadMeta{ID: "ta", Title: "fix the login bug", Project: "web", Status: "idle", Backend: "rox", Runtime: "proxmox", Guest: "g-a", Updated: time.Now(), Created: time.Now()})
	addThread(t, b, threadMeta{ID: "tb", Title: "docs pass", Project: "web", Status: "idle", Backend: "rox", Runtime: "proxmox-vm", Guest: "g-b", Updated: time.Now(), Created: time.Now()})
	// rox ls on a lists its Proxmox guest too; it belongs under the node.
	a.s.guestLister = func() []roxGuest {
		return []roxGuest{{Name: "g-a", Backend: "proxmox", Phase: "running"}, {Name: "box", Backend: "container", Phase: "running"}}
	}
	a.s.guestStats = func() []containerStat { return nil }
	a.s.pollNodes(time.Now())
	b.s.pollNodes(time.Now())

	for _, via := range []*testAuthority{a, b} {
		var n authapi.NodeInfo
		waitUntil(t, "one node via both on "+via.s.authName(), 15*time.Second, func() bool {
			p := via.pack(t)
			if len(p.Nodes) != 1 {
				return false
			}
			n = p.Nodes[0]
			return strings.Join(n.Via, ",") == "a,b"
		})
		if g := n.Guests; len(g) != 3 || g[0].Thread != "ta" || g[0].Authority != "a" || g[1].Thread != "tb" || g[1].Authority != "b" {
			t.Errorf("%s: guests %+v", via.s.authName(), g)
		}
		if n.Key != "proxmox:pve@"+testFP {
			t.Errorf("key %q", n.Key)
		}
	}

	// The monitor: the node is a host card and a Connections host with its guests; g-a isn't under a.
	resp, err := http.Get(a.app.URL + "/api/monitor")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	spec := string(body)
	for _, want := range []string{`"proxmox node"`, `"via a, b"`, `"proxmox · via a, b"`, `"Proxmox VE 8.3.0 · 16 CPUs · 64 GB · up 3d 4h"`,
		`"n:proxmox:pve@` + testFP + `/g-a"`, `"fix the login bug"`, `"docs pass"`, `"1 other guest"`, `"storage local-lvm (lvmthin)"`,
		`"anchor":"node:proxmox:pve@` + testFP + `"`, `"pve via a"`, `"label":"hosts up","tone":"green","value":"3/3"`} {
		if !strings.Contains(spec, want) {
			t.Errorf("monitor lacks %s", want)
		}
	}
	if strings.Contains(spec, `"g:a/g-a"`) {
		t.Error("the node's guest is also shown under the authority that launched it")
	}
	if !strings.Contains(spec, `"g:a/box"`) {
		t.Error("a's own container guest is missing")
	}
}

// packOfTwo is authorities a (leader) and b in a pack, both up.
func packOfTwo(t *testing.T) (*testAuthority, *testAuthority) {
	t.Helper()
	rix := &fakeRix{vals: map[string]string{}}
	a := newTestAuthority(t, "a", &hostVault{base: rix, local: newLocalVault()})
	b := newTestAuthority(t, "b", rix)
	if err := a.s.node.Create(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "a leads", 10*time.Second, func() bool { return a.s.node.IsLeader() })
	waitUntil(t, "invite", 10*time.Second, func() bool { _, _, err := a.s.node.Invite(); return err == nil })
	code, _, _ := a.s.node.Invite()
	if err := b.s.node.Join(context.Background(), a.qURL, code); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "b up on the leader", 15*time.Second, func() bool {
		p := a.pack(t)
		return len(p.Authorities) == 2 && p.Authorities[0].Status == "up" && p.Authorities[1].Status == "up"
	})
	return a, b
}
