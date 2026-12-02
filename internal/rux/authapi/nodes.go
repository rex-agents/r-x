package authapi

import (
	"net/url"
	"sort"
	"strings"
)

// NodeInfo is a machine guests run on that isn't an authority itself: a Proxmox VE node that
// authorities drive through its API. Each authority reports the nodes its rox config points at
// (AuthorityInfo.Nodes, Via just itself); Pack.Nodes merges them (MergeNodes), one per node.
type NodeInfo struct {
	// Key identifies the node across authorities: "proxmox:NODE@FINGERPRINT" once the node has
	// been reached (the SHA-256 of its TLS certificate), else "proxmox:NODE@HOST:PORT".
	Key  string `json:"key"`
	Kind string `json:"kind"` // "proxmox"
	Name string `json:"name"` // the node's name, as Proxmox calls it
	URL  string `json:"url"`  // its API, https://HOST:8006
	// Fingerprint is the SHA-256 of the certificate the node presented, AB:CD:…; empty until reached.
	Fingerprint string `json:"fingerprint,omitempty"`
	// Via are the authorities that reach it; Down, those that report it unreachable.
	Via  []string `json:"via"`
	Down []string `json:"down,omitempty"`
	// Status is "up" (everything read), "partial" (the token couldn't read some of it: Missing
	// says what) or "unreachable" (Error says why).
	Status  string   `json:"status"`
	Error   string   `json:"error,omitempty"`
	Missing []string `json:"missing,omitempty"`
	Checked string   `json:"checked,omitempty"` // RFC 3339 time of the read
	Version string   `json:"version,omitempty"` // Proxmox VE release, such as 8.3.0
	// The node's own figures, from /nodes/NODE/status (zero without Sys.Audit).
	CPU        float64    `json:"cpu"`   // percent of all its CPUs, 0-100
	CPUs       int        `json:"cpus"`  // logical CPUs
	Cores      int        `json:"cores"` // physical cores
	Load       [3]float64 `json:"load"`  // 1, 5 and 15 minute load averages
	Mem        uint64     `json:"mem"`
	MemUsed    uint64     `json:"mem_used"`
	Swap       uint64     `json:"swap,omitempty"`
	SwapUsed   uint64     `json:"swap_used,omitempty"`
	RootFS     uint64     `json:"rootfs,omitempty"`
	RootFSUsed uint64     `json:"rootfs_used,omitempty"`
	Uptime     int64      `json:"uptime,omitempty"` // seconds
	// Storage is where rox puts guests' disks (proxmox.storage), and its size and use.
	Storage     string `json:"storage,omitempty"`
	StorageType string `json:"storage_type,omitempty"`
	Disk        uint64 `json:"disk,omitempty"`
	DiskUsed    uint64 `json:"disk_used,omitempty"`
	// Caps are the guest types an authority can run on it: proxmox (LXC), proxmox-vm.
	Caps   []string    `json:"caps,omitempty"`
	Guests []NodeGuest `json:"guests,omitempty"`
}

// NodeGuest is a container or VM on a node.
type NodeGuest struct {
	VMID    int      `json:"vmid"`
	Name    string   `json:"name"`
	Type    string   `json:"type"`   // lxc or qemu
	Status  string   `json:"status"` // running, stopped, paused
	CPU     float64  `json:"cpu"`    // percent of one CPU, like GuestInfo.CPU
	CPUs    int      `json:"cpus,omitempty"`
	Mem     int64    `json:"mem"`
	MaxMem  int64    `json:"maxmem,omitempty"`
	Disk    int64    `json:"disk,omitempty"`
	MaxDisk int64    `json:"maxdisk,omitempty"`
	Uptime  int64    `json:"uptime,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	// Rox says rox made it (it has rox's tag). Thread is the thread using it, which runs on
	// Authority; a guest rox didn't make has neither.
	Rox       bool   `json:"rox,omitempty"`
	Thread    string `json:"thread,omitempty"`
	Authority string `json:"authority,omitempty"`
}

// Running counts the node's running guests.
func (n NodeInfo) Running() int {
	c := 0
	for _, g := range n.Guests {
		if g.Status == "running" {
			c++
		}
	}
	return c
}

// NodeGuestNames is the set of guest names on the nodes, which an authority's rox guest list
// also holds (rox ls lists Proxmox guests): clients show those under the node, not the authority.
func NodeGuestNames(nodes []NodeInfo) map[string]bool {
	out := map[string]bool{}
	for _, n := range nodes {
		for _, g := range n.Guests {
			if g.Name != "" {
				out[g.Name] = true
			}
		}
	}
	return out
}

var nodeRank = map[string]int{"up": 0, "partial": 1, "unreachable": 2}

// MergeNodes merges the nodes the authorities report into one per node. Two reports are the same
// node when they share the node name and either the API's host:port or the certificate's
// fingerprint, so authorities that reach it by different names (an IP, a DNS name) still meet.
// The freshest of the most complete reports wins; Via and Down list every authority that
// reports it, and guests take their thread from whichever authority runs it. Reports from an
// authority that isn't up are only used when no up authority reports the node.
func MergeNodes(auths []AuthorityInfo) []NodeInfo {
	type rep struct {
		from string
		up   bool
		n    NodeInfo
	}
	var reps []rep
	for _, a := range auths {
		for _, n := range a.Nodes {
			reps = append(reps, rep{a.Name, a.Status == "up", n})
		}
	}
	if len(reps) == 0 {
		return nil
	}
	// Union-find over the reports by the identities they share.
	parent := make([]int, len(reps))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	seen := map[string]int{}
	for i, r := range reps {
		ids := []string{"host:" + r.n.Name + "@" + nodeHost(r.n.URL)}
		if r.n.Fingerprint != "" {
			ids = append(ids, "fp:"+r.n.Name+"@"+strings.ToUpper(r.n.Fingerprint))
		}
		for _, id := range ids {
			if j, ok := seen[id]; ok {
				parent[find(i)] = find(j)
			} else {
				seen[id] = i
			}
		}
	}
	groups := map[int][]rep{}
	var roots []int
	for i := range reps {
		root := find(i)
		if _, ok := groups[root]; !ok {
			roots = append(roots, root)
		}
		groups[root] = append(groups[root], reps[i])
	}
	var out []NodeInfo
	for _, root := range roots {
		g := groups[root]
		anyUp := false
		for _, r := range g {
			anyUp = anyUp || r.up
		}
		var best *rep
		var via, down []string
		caps := map[string]bool{}
		threads := map[int]NodeGuest{}
		for i := range g {
			r := &g[i]
			if anyUp && !r.up {
				continue
			}
			if r.n.Status == "unreachable" || !r.up {
				down = append(down, r.from)
			} else {
				via = append(via, r.from)
				for _, c := range r.n.Caps {
					caps[c] = true
				}
			}
			for _, x := range r.n.Guests {
				if x.Thread != "" {
					threads[x.VMID] = x
				}
			}
			if best == nil || nodeRank[r.n.Status] < nodeRank[best.n.Status] ||
				nodeRank[r.n.Status] == nodeRank[best.n.Status] && r.n.Checked > best.n.Checked {
				best = r
			}
		}
		n := best.n
		n.Via, n.Down = uniqSorted(via), uniqSorted(down)
		if n.Via == nil {
			n.Via = []string{}
		}
		if !anyUp {
			n.Status = "unreachable"
			n.Error = "no authority that reaches it is up (" + strings.Join(n.Down, ", ") + ")"
		}
		n.Caps = nil
		for c := range caps {
			n.Caps = append(n.Caps, c)
		}
		sort.Strings(n.Caps)
		n.Guests = append([]NodeGuest(nil), n.Guests...)
		for i := range n.Guests {
			if t, ok := threads[n.Guests[i].VMID]; ok && n.Guests[i].Thread == "" {
				n.Guests[i].Thread, n.Guests[i].Authority, n.Guests[i].Rox = t.Thread, t.Authority, true
			}
		}
		if n.Fingerprint == "" {
			for _, r := range g {
				if r.n.Fingerprint != "" {
					n.Fingerprint = r.n.Fingerprint
				}
			}
		}
		n.Key = NodeKey(n.Name, n.URL, n.Fingerprint)
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name || out[i].Name == out[j].Name && out[i].Key < out[j].Key
	})
	return out
}

// NodeKey is a node's Key: by its certificate's fingerprint when known, else its API's host:port.
func NodeKey(name, url, fingerprint string) string {
	if fingerprint != "" {
		return "proxmox:" + name + "@" + strings.ToUpper(fingerprint)
	}
	return "proxmox:" + name + "@" + nodeHost(url)
}

// nodeHost is the host:port of an API URL, lowercased, with Proxmox's port 8006 by default.
func nodeHost(raw string) string {
	u, err := url.Parse(strings.ToLower(strings.TrimSpace(raw)))
	if err != nil || u.Host == "" {
		return strings.ToLower(raw)
	}
	if u.Port() == "" {
		return u.Host + ":8006"
	}
	return u.Host
}

func uniqSorted(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	sort.Strings(s)
	out := s[:1]
	for _, x := range s[1:] {
		if x != out[len(out)-1] {
			out = append(out, x)
		}
	}
	return out
}
