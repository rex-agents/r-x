package rux

import (
	"cmp"
	"fmt"
	"io"
	"log"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rox"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// Proxmox VE nodes in the pack. A node isn't an authority: authorities drive it through its API
// (rox's proxmox backends). Each authority whose rox config has a proxmox section reads the node
// every nodeEvery (its status, its guest storage, its guests), maps the guests rox made to its
// own threads, and reports the result as AuthorityInfo.Nodes, which travel to the leader in the
// quorum report. authapi.MergeNodes makes Pack.Nodes from them: one per node, with every
// authority that reaches it. A node that can't be read shows as unreachable, with the error;
// one the token can only partly read shows what it can.

const (
	nodeEvery      = 10 * time.Second
	nodeTimeout    = 5 * time.Second
	nodeBackoffMax = 2 * time.Minute
)

// nodePoller is the latest read of each node, and when to read it next.
type nodePoller struct {
	mu    sync.Mutex
	nodes map[string]*nodeReading // by node key (host and name)
	// order is the targets' order in the config, so the list is stable.
	order  []string
	logged string // the last config error logged, so it's logged once
}

type nodeReading struct {
	info     authapi.NodeInfo // without Via and thread mapping
	failures int
	next     time.Time
}

// proxmoxTargets reads the nodes rox's config points at; probeProxmox reads one. Tests set
// server.nodeTargets and server.nodeProbe instead.
func (s *server) proxmoxTargets() ([]rox.ProxmoxTarget, error) {
	if s.nodeTargets != nil {
		return s.nodeTargets()
	}
	return rox.ProxmoxTargets("")
}

func (s *server) probeProxmox(t rox.ProxmoxTarget) rox.ProxmoxNodeState {
	if s.nodeProbe != nil {
		return s.nodeProbe(t)
	}
	return rox.ProbeProxmoxNode(t, nodeTimeout)
}

func (s *server) nodeLoop() {
	every := cmp.Or(s.nodeEvery, nodeEvery)
	for {
		s.pollNodes(time.Now())
		time.Sleep(every)
	}
}

// pollNodes reads the nodes that are due: every one each round, and one that failed after a
// wait that doubles with each failure, up to nodeBackoffMax.
func (s *server) pollNodes(now time.Time) {
	targets, err := s.proxmoxTargets()
	p := &s.nodes
	if err != nil {
		p.mu.Lock()
		if msg := err.Error(); msg != p.logged {
			p.logged = msg
			log.Printf("proxmox: can't read the nodes in rox's config: %v", err)
		}
		p.mu.Unlock()
	}
	every := cmp.Or(s.nodeEvery, nodeEvery)
	keys := make([]string, len(targets))
	var due []int
	p.mu.Lock()
	if p.nodes == nil {
		p.nodes = map[string]*nodeReading{}
	}
	for i, t := range targets {
		keys[i] = t.Conn.Node + "@" + rox.ProxmoxHost(t.Conn.URL)
		if r := p.nodes[keys[i]]; r == nil || !now.Before(r.next) {
			due = append(due, i)
		}
	}
	// Forget nodes the config no longer names.
	for k := range p.nodes {
		if !slices.Contains(keys, k) {
			delete(p.nodes, k)
		}
	}
	p.order = keys
	p.mu.Unlock()

	var wg sync.WaitGroup
	for _, i := range due {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t := targets[i]
			st := s.probeProxmox(t)
			info := nodeInfoOf(t, st, time.Now())
			p.mu.Lock()
			defer p.mu.Unlock()
			r := p.nodes[keys[i]]
			if r == nil {
				r = &nodeReading{}
				p.nodes[keys[i]] = r
			}
			r.info = info
			if st.Err != nil {
				r.failures++
				wait := every << min(r.failures, 8)
				r.next = time.Now().Add(min(wait, max(nodeBackoffMax, every)))
			} else {
				r.failures, r.next = 0, time.Now().Add(every)
			}
		}()
	}
	wg.Wait()
}

// nodeInfoOf turns one read into the wire form.
func nodeInfoOf(t rox.ProxmoxTarget, st rox.ProxmoxNodeState, now time.Time) authapi.NodeInfo {
	n := authapi.NodeInfo{Kind: "proxmox", Name: t.Conn.Node, URL: strings.TrimRight(t.Conn.URL, "/"), Fingerprint: st.Fingerprint,
		Status: "up", Checked: now.UTC().Format(time.RFC3339), Version: st.Version, Missing: st.Missing, Storage: t.Storage,
		Caps: slices.Clone(t.Backends)}
	if n.Fingerprint == "" && t.Conn.Fingerprint != "" {
		n.Fingerprint = strings.ToUpper(t.Conn.Fingerprint)
	}
	if st.Err != nil {
		n.Status, n.Error = "unreachable", st.Err.Error()
	} else if len(st.Missing) > 0 {
		n.Status = "partial"
	}
	if s := st.Status; s != nil {
		n.CPU, n.CPUs, n.Cores, n.Load = round1(s.CPU*100), s.CPUs, s.Cores, s.Load
		n.Mem, n.MemUsed, n.Swap, n.SwapUsed, n.RootFS, n.RootFSUsed, n.Uptime = s.Mem, s.MemUsed, s.Swap, s.SwapUsed, s.RootFS, s.RootFSUsed, s.Uptime
	}
	if s := st.Storage; s != nil {
		n.StorageType, n.Disk, n.DiskUsed = s.Type, s.Total, s.Used
	}
	for _, g := range st.Guests {
		n.Guests = append(n.Guests, authapi.NodeGuest{VMID: g.VMID, Name: g.Name, Type: g.Type, Status: g.Status,
			// Proxmox's cpu is a share of the guest's own CPUs; GuestInfo's is percent of one CPU.
			CPU: round1(g.CPU * float64(max(g.CPUs, 1)) * 100), CPUs: g.CPUs, Mem: g.Mem, MaxMem: g.MaxMem, Disk: g.Disk, MaxDisk: g.MaxDisk,
			Uptime: g.Uptime, Tags: g.Tags, Rox: g.Rox})
	}
	n.Key = authapi.NodeKey(n.Name, n.URL, n.Fingerprint)
	return n
}

// localNodes are the nodes this authority reaches, as last read, with the guests rox made
// mapped to this authority's threads: a Proxmox guest has the rox guest's name.
func (s *server) localNodes() []authapi.NodeInfo {
	p := &s.nodes
	p.mu.Lock()
	var out []authapi.NodeInfo
	for _, k := range p.order {
		if r := p.nodes[k]; r != nil {
			n := r.info
			n.Guests = slices.Clone(n.Guests)
			out = append(out, n)
		}
	}
	p.mu.Unlock()
	if len(out) == 0 {
		return nil
	}
	type use struct{ id, runtime string }
	byGuest := map[string]use{}
	s.mu.Lock()
	for _, t := range s.threads {
		t.mu.Lock()
		if t.meta.Guest != "" && t.meta.Status != "destroyed" {
			byGuest[t.meta.Guest] = use{t.meta.ID, t.meta.Runtime}
		}
		t.mu.Unlock()
	}
	s.mu.Unlock()
	caps := s.capKinds()
	me := s.authName()
	for i := range out {
		n := &out[i]
		n.Via = []string{me}
		if caps != nil { // what this authority can run there now (Tailscale up, ssh-keyscan, …)
			n.Caps = slices.DeleteFunc(n.Caps, func(c string) bool { return !slices.Contains(caps, c) })
		}
		for j := range n.Guests {
			g := &n.Guests[j]
			if u, ok := byGuest[g.Name]; ok && (g.Rox || strings.HasPrefix(u.runtime, "proxmox")) {
				g.Thread, g.Authority, g.Rox = u.id, me, true
			}
		}
	}
	return out
}

// writeNodes is `rux authority status`'s lines for the pack's nodes.
func writeNodes(w io.Writer, nodes []authapi.NodeInfo) {
	for _, n := range nodes {
		line := fmt.Sprintf("node:      %-14s proxmox %s via %s", n.Name, n.Status, strings.Join(cmpSlice(n.Via, n.Down), ", "))
		switch {
		case n.Status == "unreachable":
			line += ": " + n.Error
		default:
			if n.CPUs > 0 {
				line += fmt.Sprintf(" · %d CPUs %.0f%% · mem %s/%s", n.CPUs, n.CPU, humanMem(int64(n.MemUsed)), humanMem(int64(n.Mem)))
			}
			if n.Disk > 0 {
				line += fmt.Sprintf(" · %s %s free", n.Storage, gb(n.Disk-n.DiskUsed))
			}
			line += fmt.Sprintf(" · guests %d/%d running", n.Running(), len(n.Guests))
			if len(n.Missing) > 0 {
				line += " · can't read " + strings.Join(n.Missing, ", ")
			}
		}
		fmt.Fprintln(w, line)
	}
}

func cmpSlice(a, b []string) []string {
	if len(a) > 0 {
		return a
	}
	return b
}

// nodeHosted says which guests of an authority's rox guest list are on a node: those clients
// show under the node instead.
func nodeHosted(nodes []authapi.NodeInfo) map[string]bool { return authapi.NodeGuestNames(nodes) }

// sortedNodeGuests orders a node's guests: rox's with threads first, then rox's, then others.
func sortedNodeGuests(gs []authapi.NodeGuest) []authapi.NodeGuest {
	out := slices.Clone(gs)
	rank := func(g authapi.NodeGuest) int {
		switch {
		case g.Thread != "":
			return 0
		case g.Rox:
			return 1
		}
		return 2
	}
	sort.SliceStable(out, func(i, j int) bool {
		if rank(out[i]) != rank(out[j]) {
			return rank(out[i]) < rank(out[j])
		}
		return out[i].VMID < out[j].VMID
	})
	return out
}
