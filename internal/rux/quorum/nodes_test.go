package quorum

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// A member's nodes and host figures survive the report to the leader, the leader's snapshot
// (on the wire to members), and the adapter, which merges the nodes into Pack.Nodes.
func TestReportCarriesNodes(t *testing.T) {
	node := func(via, url string, guests ...authapi.NodeGuest) json.RawMessage {
		b, _ := json.Marshal(authapi.NodeInfo{Kind: "proxmox", Name: "pve", URL: url, Fingerprint: "AB:CD", Status: "up", Via: []string{via}, CPUs: 16, Guests: guests})
		return b
	}
	repA := Report{Authority: "a", Host: HostInfo{OS: "linux", Mem: 32 << 30, MemUsed: 8 << 30, Disk: 500 << 30, DiskFree: 100 << 30},
		Nodes: []json.RawMessage{node("a", "https://pve.lan", authapi.NodeGuest{VMID: 101, Name: "g-a", Rox: true, Thread: "ta", Authority: "a"})}}
	repB := Report{Authority: "b", Nodes: []json.RawMessage{node("b", "https://10.0.0.5:8006", authapi.NodeGuest{VMID: 101, Name: "g-a", Rox: true})}}
	// Over the wire, as the member posts it.
	var gotA, gotB Report
	for _, x := range []struct {
		in  Report
		out *Report
	}{{repA, &gotA}, {repB, &gotB}} {
		b, _ := json.Marshal(x.in)
		if err := json.Unmarshal(b, x.out); err != nil {
			t.Fatal(err)
		}
	}
	n := &Node{cfg: Config{ReportInterval: 1e9}}
	h := newPackHub(n)
	h.reports["a"], h.reports["b"] = &entry{rep: gotA}, &entry{rep: gotB}
	snap := PackSnapshot{Authorities: []AuthorityInfo{h.infoLocked("a", ""), h.infoLocked("b", "")}}
	// The leader's snapshot goes to members as JSON too.
	b, _ := json.Marshal(cloneSnapshot(snap))
	var wire PackSnapshot
	if err := json.Unmarshal(b, &wire); err != nil {
		t.Fatal(err)
	}
	for i := range wire.Authorities {
		wire.Authorities[i].Status = "online"
	}
	p := toAPIPack(wire)
	if a := p.Authorities[0]; len(a.Nodes) != 1 || a.Host.MemUsed != 8<<30 || a.Host.Disk != 500<<30 || a.Host.DiskFree != 100<<30 {
		t.Errorf("authority a %+v", a)
	}
	if len(p.Nodes) != 1 || strings.Join(p.Nodes[0].Via, ",") != "a,b" || p.Nodes[0].Guests[0].Thread != "ta" {
		t.Fatalf("pack nodes %+v", p.Nodes)
	}
	// A delta's authority carries its nodes too.
	if d := toAPIAuthority(wire.Authorities[1], false); len(d.Nodes) != 1 || d.Nodes[0].URL != "https://10.0.0.5:8006" {
		t.Errorf("delta %+v", d)
	}
}
