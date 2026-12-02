package rox

import (
	"crypto/sha256"
	"strings"
	"testing"
	"time"
)

func TestProxmoxTargetsFromConfig(t *testing.T) {
	f := newFakePVE(t)
	proxmoxLauncher(t, f, nil, nil)
	ts, err := ProxmoxTargets("")
	if err != nil {
		t.Fatal(err)
	}
	// proxmox and proxmox-vm share the node, so it's one target that runs both.
	if len(ts) != 1 || ts[0].Conn.Node != "pve" || ts[0].Storage != "local-lvm" || strings.Join(ts[0].Backends, ",") != "proxmox,proxmox-vm" {
		t.Fatalf("targets %+v", ts)
	}
	// A proxmox-vm section pointing elsewhere is a second node; without vm_template it runs nothing.
	if err := UpdateConfig(ConfigLocation(""), func(data map[string]any) error {
		delete(data["proxmox"].(map[string]any), "vm_template")
		data["proxmox-vm"] = map[string]any{"url": "https://pve2.example.net", "node": "pve2", "vm_template": 9000.0}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ts, err = ProxmoxTargets("")
	if err != nil || len(ts) != 2 || strings.Join(ts[0].Backends, ",") != "proxmox" || ts[1].Conn.Node != "pve2" ||
		strings.Join(ts[1].Backends, ",") != "proxmox-vm" || ProxmoxHost(ts[1].Conn.URL) != "pve2.example.net:8006" {
		t.Fatalf("targets %+v %v", ts, err)
	}
	isolate(t)
	if ts, err := ProxmoxTargets(""); err != nil || ts != nil {
		t.Errorf("no proxmox section: %v %v", ts, err)
	}
}

func TestProbeProxmoxNode(t *testing.T) {
	f := newFakePVE(t)
	f.addTemplate(9000, "debian-12-cloud")
	f.guests[101] = &fakeGuest{Kind: "lxc", VMID: 101, Status: "running", Config: map[string]string{"hostname": "rux-abc", "tags": "rox"}}
	f.guests[102] = &fakeGuest{Kind: "qemu", VMID: 102, Status: "stopped", Config: map[string]string{"name": "rux-def", "tags": "dev;rox"}}
	f.guests[200] = &fakeGuest{Kind: "qemu", VMID: 200, Status: "running", Config: map[string]string{"name": "homeassistant"}}
	target := ProxmoxTarget{Conn: f.conn(), Storage: "local-lvm", Backends: []string{"proxmox"}}
	st := ProbeProxmoxNode(target, 5*time.Second)
	if st.Err != nil || len(st.Missing) != 0 {
		t.Fatalf("err %v missing %v", st.Err, st.Missing)
	}
	sum := sha256.Sum256(f.srv.Certificate().Raw)
	if st.Fingerprint != formatFingerprint(sum[:]) || st.Version != "8.3.0" {
		t.Errorf("fingerprint %q version %q", st.Fingerprint, st.Version)
	}
	s := st.Status
	if s == nil || s.CPU != 0.125 || s.CPUs != 16 || s.Cores != 8 || s.Load != [3]float64{1.5, 1.2, 0.9} || s.Mem != 64<<30 || s.MemUsed != 24<<30 ||
		s.Swap != 8<<30 || s.SwapUsed != 1<<30 || s.RootFS != 100<<30 || s.RootFSUsed != 30<<30 || s.Uptime != 273600 || !strings.HasPrefix(s.Kernel, "Linux 6.8") {
		t.Errorf("status %+v", s)
	}
	if g := st.Storage; g == nil || g.Name != "local-lvm" || g.Type != "lvmthin" || g.Total != 900<<30 || g.Used != 300<<30 || g.Avail != 600<<30 || !g.Active {
		t.Errorf("storage %+v", g)
	}
	// The template is left out; the container's string vmid reads as a number; tags split.
	if len(st.Guests) != 3 {
		t.Fatalf("guests %+v", st.Guests)
	}
	a, b, c := st.Guests[0], st.Guests[1], st.Guests[2]
	if a.VMID != 101 || a.Type != "lxc" || a.Name != "rux-abc" || a.Status != "running" || !a.Rox || a.CPU != 0.25 || a.CPUs != 2 || a.Mem != 1<<30 || a.MaxMem != 4<<30 || a.Uptime != 3600 {
		t.Errorf("container %+v", a)
	}
	if b.VMID != 102 || b.Type != "qemu" || !b.Rox || strings.Join(b.Tags, ",") != "dev,rox" || b.Status != "stopped" {
		t.Errorf("rox VM %+v", b)
	}
	if c.VMID != 200 || c.Rox || c.Name != "homeassistant" {
		t.Errorf("other VM %+v", c)
	}
}

// Without Sys.Audit the node's status is refused, and the rest is still read; without
// Datastore.Audit the storage is.
func TestProbeProxmoxNodeDegradesWithoutPrivileges(t *testing.T) {
	f := newFakePVE(t)
	f.guests[101] = &fakeGuest{Kind: "lxc", VMID: 101, Status: "running", Config: map[string]string{"hostname": "rux-abc", "tags": "rox"}}
	f.Forbid = map[string]string{"/nodes/pve/status": "Sys.Audit", "/nodes/pve/storage/local-lvm/status": "Datastore.Audit"}
	st := ProbeProxmoxNode(ProxmoxTarget{Conn: f.conn(), Storage: "local-lvm"}, 5*time.Second)
	if st.Err != nil || st.Status != nil || st.Storage != nil || len(st.Guests) != 1 {
		t.Fatalf("state %+v", st)
	}
	if st.Version != "8.3.0" { // from /version, which any token reads
		t.Errorf("version %q", st.Version)
	}
	want := []string{"node status (Sys.Audit on /nodes/pve)", "storage local-lvm (Datastore.Audit on /storage/local-lvm)"}
	if strings.Join(st.Missing, "|") != strings.Join(want, "|") {
		t.Errorf("missing %q", st.Missing)
	}
}

func TestProbeProxmoxNodeUnreachableOrRefused(t *testing.T) {
	f := newFakePVE(t)
	// A refused token.
	conn := f.conn()
	conn.Token = "rox@pve!rox=00000000-dead-beef-0000-000000000000"
	st := ProbeProxmoxNode(ProxmoxTarget{Conn: conn}, 5*time.Second)
	if st.Err == nil || !strings.Contains(st.Err.Error(), "token was refused") || strings.Contains(st.Err.Error(), "dead-beef") {
		t.Errorf("refused token: %v", st.Err)
	}
	// A certificate that doesn't match the pinned one.
	conn = f.conn()
	conn.Fingerprint = strings.Repeat("AB:", 31) + "AB"
	if st := ProbeProxmoxNode(ProxmoxTarget{Conn: conn}, 5*time.Second); st.Err == nil || !strings.Contains(st.Err.Error(), "not the pinned one") {
		t.Errorf("wrong fingerprint: %v", st.Err)
	}
	// Nothing listening.
	conn = f.conn()
	f.srv.Close()
	start := time.Now()
	if st := ProbeProxmoxNode(ProxmoxTarget{Conn: conn}, 2*time.Second); st.Err == nil || !strings.Contains(st.Err.Error(), "Could not reach") {
		t.Errorf("closed: %v", st.Err)
	}
	if time.Since(start) > 3*time.Second {
		t.Error("the probe ignored its timeout")
	}
}
