package authtui

import (
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// A Proxmox node is a host in MONITOR's HOSTS column, via the authorities that reach it, with its
// guests (and their threads) under it rather than under the authority that launched them.
func TestMonitorShowsProxmoxNode(t *testing.T) {
	f := newFake(t)
	mb := int64(1 << 20)
	pve := func(via string, guests ...authapi.NodeGuest) authapi.NodeInfo {
		return authapi.NodeInfo{Kind: "proxmox", Name: "pve", URL: "https://pve.lan:8006", Fingerprint: "AB:CD", Status: "up", Via: []string{via},
			Version: "8.3.0", CPU: 12.5, CPUs: 16, Load: [3]float64{1.5, 1.2, 0.9}, Mem: 64 << 30, MemUsed: 24 << 30, Uptime: 273600,
			Caps: []string{"proxmox"}, Guests: guests}
	}
	f.mu.Lock()
	f.pack.Authorities[0].Guests = append(f.pack.Authorities[0].Guests, authapi.GuestInfo{Name: "g-t3", Phase: "running", Backend: "proxmox", Thread: "t3"})
	f.pack.Authorities[0].Nodes = []authapi.NodeInfo{pve("mac",
		authapi.NodeGuest{VMID: 101, Name: "g-t3", Type: "lxc", Status: "running", CPU: 50, Mem: 1024 * mb, MaxMem: 4096 * mb, Rox: true, Thread: "t3", Authority: "mac"},
		authapi.NodeGuest{VMID: 102, Name: "g-t5", Type: "qemu", Status: "stopped", Rox: true},
		authapi.NodeGuest{VMID: 200, Name: "nas", Type: "qemu", Status: "running"})}
	f.pack.Authorities[1].Nodes = []authapi.NodeInfo{pve("nuc",
		authapi.NodeGuest{VMID: 101, Name: "g-t3", Type: "lxc", Status: "running", Rox: true},
		authapi.NodeGuest{VMID: 102, Name: "g-t5", Type: "qemu", Status: "stopped", Rox: true, Thread: "t5", Authority: "nuc"},
		authapi.NodeGuest{VMID: 200, Name: "nas", Type: "qemu", Status: "running"})}
	f.mu.Unlock()
	m := boot(t, f, 160, 44)
	m.opts.Now = func() time.Time { return time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC) }
	press(m, "m", "g")
	if got := strings.Join(names(m.monitorColumn(mcHost)), ","); got != "mac ★,nuc,pve ⬢" {
		t.Fatalf("hosts %s", got)
	}
	// mac's guests leave out g-t3, which is the node's.
	if got := strings.Join(names(m.monitorColumn(mcGuest)), ","); got != "g-t1,g-t2,spare" {
		t.Fatalf("mac guests %s", got)
	}
	press(m, "down", "down")
	if got := strings.Join(names(m.monitorColumn(mcGuest)), ","); got != "g-t3,g-t5,nas" {
		t.Fatalf("pve guests %s", got)
	}
	v := plain(m.View())
	for _, want := range []string{"pve ⬢", "proxmox · 16 cpu 12% · load 1.50", "mem 24.0G/64.0G · guests 2/3 · 2 threads", "via mac, nuc · up 3d4h",
		"proxmox · #101 · running", "cpu 50% · mem 1.0G/4.0G", "rate limiter", "proxmox-vm · #102 · stopped", "docs pass", "not rox's"} {
		if !strings.Contains(v, want) {
			t.Errorf("monitor lacks %q\n%s", want, v)
		}
	}
	// o on a node guest with a thread opens it.
	press(m, "right", "o")
	if m.tab != tabThread || m.convID != "t3" {
		t.Fatalf("tab %v conv %q", m.tab, m.convID)
	}

	// Unreachable from every authority: shown with the error.
	f.mu.Lock()
	for i := range f.pack.Authorities {
		f.pack.Authorities[i].Nodes = []authapi.NodeInfo{{Kind: "proxmox", Name: "pve", URL: "https://pve.lan:8006", Status: "unreachable",
			Error: "Could not reach the Proxmox API: connection refused"}}
	}
	f.mu.Unlock()
	m = boot(t, f, 160, 44)
	press(m, "m", "g")
	n := m.monitorColumn(mcHost)[2]
	if n.status != "down" || n.body[0] != "proxmox · unreachable" || !strings.HasPrefix(n.body[1], "…") || !strings.HasSuffix(n.body[1], "connection refused") || n.body[2] != "via none · not mac, nuc" {
		t.Errorf("unreachable node %+v", n.body)
	}
}
