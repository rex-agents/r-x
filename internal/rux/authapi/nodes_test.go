package authapi

import (
	"encoding/json"
	"strings"
	"testing"
)

const fp = "5A:3C:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:91"

func TestMergeNodesDedupes(t *testing.T) {
	// jarvis reaches pve by its DNS name, friday by its address; the certificate is the same.
	jarvis := AuthorityInfo{Name: "jarvis", Status: "up", Nodes: []NodeInfo{{Kind: "proxmox", Name: "pve", URL: "https://pve.lan:8006",
		Fingerprint: fp, Status: "up", Checked: "2026-12-02T10:00:05Z", CPUs: 16, Caps: []string{"proxmox"},
		Guests: []NodeGuest{{VMID: 101, Name: "rux-a", Rox: true, Thread: "t1", Authority: "jarvis"}, {VMID: 102, Name: "rux-b", Rox: true}, {VMID: 200, Name: "nas"}}}}}
	friday := AuthorityInfo{Name: "friday", Status: "up", Nodes: []NodeInfo{{Kind: "proxmox", Name: "pve", URL: "https://10.0.0.5",
		Fingerprint: strings.ToLower(fp), Status: "up", Checked: "2026-12-02T10:00:01Z", CPUs: 16, Caps: []string{"proxmox", "proxmox-vm"},
		Guests: []NodeGuest{{VMID: 101, Name: "rux-a", Rox: true}, {VMID: 102, Name: "rux-b", Rox: true, Thread: "t2", Authority: "friday"}, {VMID: 200, Name: "nas"}}}}}
	// mini has another node with the same name, elsewhere: a different node.
	mini := AuthorityInfo{Name: "mini", Status: "up", Nodes: []NodeInfo{{Kind: "proxmox", Name: "pve", URL: "https://lab.example.net", Status: "unreachable", Error: "connection refused"}}}
	ns := MergeNodes([]AuthorityInfo{jarvis, friday, mini})
	if len(ns) != 2 {
		t.Fatalf("nodes %+v", ns)
	}
	var pve, lab NodeInfo
	for _, n := range ns {
		if n.Fingerprint != "" {
			pve = n
		} else {
			lab = n
		}
	}
	if strings.Join(pve.Via, ",") != "friday,jarvis" || len(pve.Down) != 0 || pve.Status != "up" || pve.URL != "https://pve.lan:8006" ||
		strings.Join(pve.Caps, ",") != "proxmox,proxmox-vm" || pve.Key != "proxmox:pve@"+fp {
		t.Errorf("pve %+v", pve)
	}
	// Each guest takes its thread from the authority that runs it.
	if g := pve.Guests; len(g) != 3 || g[0].Thread != "t1" || g[0].Authority != "jarvis" || g[1].Thread != "t2" || g[1].Authority != "friday" || g[2].Thread != "" || g[2].Rox {
		t.Errorf("guests %+v", pve.Guests)
	}
	if lab.Status != "unreachable" || len(lab.Via) != 0 || strings.Join(lab.Down, ",") != "mini" || lab.Key != "proxmox:pve@lab.example.net:8006" {
		t.Errorf("lab %+v", lab)
	}
	// The merge doesn't write the reports' guest lists.
	if jarvis.Nodes[0].Guests[1].Thread != "" {
		t.Error("merge wrote an authority's report")
	}
}

func TestMergeNodesReachability(t *testing.T) {
	up := NodeInfo{Name: "pve", URL: "https://pve:8006", Status: "partial", Missing: []string{"node status (Sys.Audit on /nodes/pve)"}, Checked: "2026-12-02T10:00:00Z"}
	down := NodeInfo{Name: "pve", URL: "https://PVE", Status: "unreachable", Error: "timeout", Checked: "2026-12-02T10:00:09Z"}
	// The same host by URL (case and default port aside); the readable report wins over a fresher failure.
	ns := MergeNodes([]AuthorityInfo{{Name: "a", Status: "up", Nodes: []NodeInfo{up}}, {Name: "b", Status: "up", Nodes: []NodeInfo{down}}})
	if len(ns) != 1 || ns[0].Status != "partial" || strings.Join(ns[0].Via, ",") != "a" || strings.Join(ns[0].Down, ",") != "b" {
		t.Fatalf("merged %+v", ns)
	}
	// A report from an authority that's down only counts when no up authority reports the node.
	ns = MergeNodes([]AuthorityInfo{{Name: "a", Status: "down", Nodes: []NodeInfo{up}}, {Name: "b", Status: "up", Nodes: []NodeInfo{down}}})
	if len(ns) != 1 || ns[0].Status != "unreachable" || ns[0].Error != "timeout" || strings.Join(ns[0].Down, ",") != "b" {
		t.Fatalf("with a down: %+v", ns)
	}
	ns = MergeNodes([]AuthorityInfo{{Name: "a", Status: "down", Nodes: []NodeInfo{up}}})
	if len(ns) != 1 || ns[0].Status != "unreachable" || !strings.Contains(ns[0].Error, "no authority that reaches it is up (a)") || ns[0].Via == nil {
		t.Fatalf("only down: %+v", ns)
	}
	if MergeNodes([]AuthorityInfo{{Name: "a"}}) != nil {
		t.Error("nodes from nothing")
	}
}

// Nodes are optional on the wire: an older authority sends none, and an older client ignores them.
func TestNodesWireFormat(t *testing.T) {
	b, _ := json.Marshal(Pack{Authorities: []AuthorityInfo{{Name: "a"}}})
	if strings.Contains(string(b), "nodes") {
		t.Errorf("empty nodes on the wire: %s", b)
	}
	b, _ = json.Marshal(NodeInfo{Name: "pve", Via: []string{"a"}, Guests: []NodeGuest{{VMID: 101, Name: "g"}}})
	for _, k := range []string{`"key"`, `"kind"`, `"via":["a"]`, `"status"`, `"cpu"`, `"mem_used"`, `"load"`, `"vmid":101`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("%s lacks %s", b, k)
		}
	}
}
