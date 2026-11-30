package rox

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/sys"
)

func TestProxmoxClientSignsInAndPinsTheCertificate(t *testing.T) {
	f := newFakePVE(t)
	c, err := newProxmoxClient(f.conn())
	if err != nil {
		t.Fatal(err)
	}
	if v, err := c.version(); err != nil || v != "8.3.0" {
		t.Fatalf("version %q, %v", v, err)
	}
	if c.base != f.srv.URL+"/api2/json" {
		t.Errorf("base %s", c.base)
	}

	wrong := f.conn()
	wrong.Fingerprint = strings.Repeat("AB:", 31) + "AB"
	c, _ = newProxmoxClient(wrong)
	if _, err := c.version(); err == nil || !strings.Contains(err.Error(), "not the pinned one") {
		t.Errorf("a wrong fingerprint got %v", err)
	}

	// Without a pin, the fake's self-signed certificate fails unless insecure is set.
	unpinned := f.conn()
	unpinned.Fingerprint = ""
	c, _ = newProxmoxClient(unpinned)
	if _, err := c.version(); err == nil {
		t.Error("an unverified certificate was accepted")
	}
	unpinned.Insecure = true
	c, _ = newProxmoxClient(unpinned)
	if _, err := c.version(); err != nil {
		t.Errorf("insecure: %v", err)
	}

	refused := f.conn()
	refused.Token = "rox@pve!rox=00000000-0000-0000-0000-000000000000"
	c, _ = newProxmoxClient(refused)
	_, err = c.version()
	var pe *ProxmoxError
	if !errors.As(err, &pe) || pe.Status != 401 || strings.Contains(err.Error(), "00000000") {
		t.Errorf("a refused token got %v", err)
	}
}

func TestProxmoxClientNeverEchoesAMalformedToken(t *testing.T) {
	conn := ProxmoxConn{URL: "https://pve:8006", Node: "pve", Token: "rox@pve!rox secret-value"}
	_, err := newProxmoxClient(conn)
	if err == nil || strings.Contains(err.Error(), "secret-value") {
		t.Errorf("got %v", err)
	}
	conn.Token, conn.URL = fakePVEToken, "http://pve:8006"
	if _, err := newProxmoxClient(conn); err == nil {
		t.Error("an http:// URL was accepted")
	}
	conn.URL = "https://pve.example.net"
	c, err := newProxmoxClient(conn)
	if err != nil || c.base != "https://pve.example.net:8006/api2/json" {
		t.Errorf("default port: %v %+v", err, c)
	}
}

func TestProxmoxTaskFailureShowsItsLog(t *testing.T) {
	f := newFakePVE(t)
	f.FailTask = "vzcreate"
	c, _ := newProxmoxClient(f.conn())
	_, err := c.task("POST", c.nodePath()+"/lxc", proxmoxParams{"vmid": 100, "ostemplate": "local:vztmpl/x.tar.zst",
		"hostname": "h", "ssh-public-keys": "k", "rootfs": "local-lvm:8", "net0": "name=eth0,bridge=vmbr0"}, time.Minute)
	if err == nil || !strings.Contains(err.Error(), "vzcreate 100") || !strings.Contains(err.Error(), "TASK ERROR") {
		t.Errorf("got %v", err)
	}
	// A missing guest reads as missing, whichever way Proxmox says so.
	_, err = c.guestStatus("lxc", 4242)
	if !proxmoxMissing(err) {
		t.Errorf("missing guest: %v", err)
	}
	// Parameter problems are listed.
	_, err = c.task("POST", c.nodePath()+"/lxc", proxmoxParams{"vmid": 101}, time.Minute)
	if err == nil || !strings.Contains(err.Error(), "ostemplate: property is missing") {
		t.Errorf("got %v", err)
	}
}

func TestProxmoxCreateRetriesATakenVMID(t *testing.T) {
	f := newFakePVE(t)
	f.TakenOnce = true
	c, _ := newProxmoxClient(f.conn())
	var tried []int
	id, err := c.createWithID(func(id int) { tried = append(tried, id) }, func(id int) error {
		_, err := c.task("POST", c.nodePath()+"/lxc", proxmoxParams{"vmid": id, "ostemplate": "local:vztmpl/x.tar.zst",
			"hostname": "h", "ssh-public-keys": "k", "rootfs": "local-lvm:8", "net0": "name=eth0,bridge=vmbr0"}, time.Minute)
		return err
	})
	if err != nil || id != 101 || len(tried) != 2 {
		t.Errorf("id %d, tried %v, %v", id, tried, err)
	}
}

func TestURLEncodeAllMatchesWhatProxmoxDecodes(t *testing.T) {
	key := "ssh-ed25519 AAAAC3Nza+C1/lZDI1NTE5= rox@host"
	enc := urlencodeAll(key)
	if strings.ContainsAny(enc, " +/=@") {
		t.Errorf("left characters unescaped: %s", enc)
	}
	if back, err := url.PathUnescape(enc); err != nil || back != key {
		t.Errorf("round trip %q, %v", back, err)
	}
}

func TestLXCHostKeyFingerprintFromTheCreateLog(t *testing.T) {
	fp := "SHA256:" + strings.Repeat("A", 43)
	log := []string{"Creating SSH host key 'ssh_host_rsa_key' - this may take some time ...", "done: SHA256:" + strings.Repeat("r", 43) + " root@x",
		"Creating SSH host key 'ssh_host_ed25519_key' - this may take some time ...", "done: " + fp + " root@x"}
	if got := lxcHostKeyFingerprint(log); got != fp {
		t.Errorf("got %q", got)
	}
	if got := lxcHostKeyFingerprint(log[:2]); got != "" {
		t.Errorf("took another key type's fingerprint: %q", got)
	}
}

func TestBootDiskAndSize(t *testing.T) {
	cfg := map[string]any{"boot": "order=ide2;scsi0;net0", "ide2": "local:iso/x.iso,media=cdrom", "scsi0": "local-lvm:vm-1-disk-0,size=2252M"}
	if d, s := bootDisk(cfg); d != "scsi0" || s != 2 {
		t.Errorf("%s %d", d, s)
	}
	if d, s := bootDisk(map[string]any{"bootdisk": "virtio0", "virtio0": "x:y,size=1T"}); d != "virtio0" || s != 1024 {
		t.Errorf("%s %d", d, s)
	}
}

func TestPickIPv4SkipsLoopbackAndBridges(t *testing.T) {
	got, ok := pickIPv4(map[string][]string{"lo": {"127.0.0.1/8"}, "docker0": {"172.17.0.1"}, "eth0": {"fe80::1", "169.254.1.1", "192.168.5.20/24"}})
	if !ok || got != "192.168.5.20" {
		t.Errorf("got %q", got)
	}
}

func TestProxmoxSettings(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	token := filepath.Join(dir, "token")
	if err := os.WriteFile(token, []byte(fakePVEToken+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Chmod(token, 0o644)
	base := map[string]any{"url": "https://pve:8006", "node": "pve", "token_file": token}
	if _, err := proxmoxSettings(base, "config.json"); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Errorf("a readable token file got %v", err)
	}
	os.Chmod(token, 0o600)
	p, err := proxmoxSettings(base, "config.json")
	if err != nil || p.Token != fakePVEToken || p.Bridge != "vmbr0" || p.Storage != "local-lvm" || p.Disk != 16 || !p.FullClone || p.BridgeSet {
		t.Fatalf("%+v %v", p, err)
	}
	t.Setenv(proxmoxTokenEnv, "other@pam!t=deadbeef-0000")
	if p, _ := proxmoxSettings(base, "config.json"); p.Token != "other@pam!t=deadbeef-0000" {
		t.Errorf("the environment's token wasn't used")
	}
	for key, bad := range map[string]any{"disk": "big", "vlan": 5000, "insecure": "yes", "vm_template": true, "storage": "a b"} {
		s := map[string]any{key: bad}
		for k, v := range base {
			s[k] = v
		}
		if _, err := proxmoxSettings(s, "config.json"); err == nil {
			t.Errorf("%s=%v was accepted", key, bad)
		}
	}
	if _, err := proxmoxSettings(map[string]any{"node": "pve"}, "config.json"); err == nil || !strings.Contains(err.Error(), "proxmox.url") {
		t.Errorf("no url: %v", err)
	}
	// A branch may size its guest but not choose the launcher's node.
	if _, err := CheckProjectSettings(map[string]any{"proxmox": map[string]any{"cpus": 4.0}}, ".rox.json"); err != nil {
		t.Error(err)
	}
	if _, err := CheckProjectSettings(map[string]any{"proxmox-vm": map[string]any{"url": "https://evil"}}, ".rox.json"); err == nil {
		t.Error("a branch set proxmox-vm.url")
	}
}

// proxmoxLauncher is a launcher whose config points at f, with ssh, ssh-keyscan and ssh-keygen
// faked: keyscan answers with the fake guest's own host key, unless scanKey says otherwise.
func proxmoxLauncher(t *testing.T, f *fakePVE, extra map[string]any, scanKey func(g *fakeGuest) string) *sys.Fake {
	t.Helper()
	isolate(t)
	dir := t.TempDir()
	token := filepath.Join(dir, "token")
	if err := os.WriteFile(token, []byte(fakePVEToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	conn := f.conn()
	section := map[string]any{"url": conn.URL, "node": conn.Node, "token_file": token, "fingerprint": conn.Fingerprint,
		"template": "local:vztmpl/debian-12-standard_12.7-1_amd64.tar.zst", "vm_template": 9000.0}
	for k, v := range extra {
		section[k] = v
	}
	if err := UpdateConfig(ConfigLocation(""), func(data map[string]any) error {
		data["proxmox"] = section
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	fake := sys.NewFake()
	fake.Handle = func(c sys.Call) sys.Result {
		line := c.Line()
		switch c.Argv[0] {
		case "ssh-keygen":
			path := c.Argv[len(c.Argv)-1]
			_ = os.WriteFile(path, []byte("PRIVATE"), 0o600)
			_ = os.WriteFile(path+".pub", []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOrox rox-login\n"), 0o644)
		case "ssh-keyscan":
			host := c.Argv[len(c.Argv)-1]
			f.mu.Lock()
			defer f.mu.Unlock()
			for _, g := range f.guests {
				if g.IP == host && g.Status == "running" {
					key := g.HostKey
					if scanKey != nil {
						key = scanKey(g)
					}
					return sys.Result{Stdout: host + " " + key + "\n"}
				}
			}
			return sys.Result{Code: 1, Stderr: "connection refused"}
		case "ssh":
			switch {
			case strings.Contains(line, "uname -s"):
				return sys.Result{Stdout: "Linux\n"}
			case strings.Contains(line, "bash -s -- prepare"):
				name := c.Argv[len(c.Argv)-1]
				name = name[strings.LastIndex(name, " ")+1:]
				return sys.Result{Stdout: "/home/workspace/.rox/" + name + "\n/home/workspace/.rox/" + name + "/r.sock\n"}
			}
		}
		return sys.Result{}
	}
	t.Cleanup(fake.Install())
	return fake
}

func onlyGuest(t *testing.T) *Guest {
	t.Helper()
	guests := LocalGuests()
	if len(guests) != 1 {
		t.Fatalf("%d guests", len(guests))
	}
	return guests[0]
}

func upNoProject(backend string, boot ...time.Duration) error {
	o := &UpOptions{Backend: backend, BootTimeout: append(boot, 5*time.Second)[0], NoAgents: true}
	o.NoProject = true
	return Up(o)
}

func TestProxmoxLXCUpStopStartDown(t *testing.T) {
	f := newFakePVE(t)
	fake := proxmoxLauncher(t, f, map[string]any{"vlan": 30.0, "pool": "rox", "disk": 24.0}, nil)
	if err := upNoProject("proxmox"); err != nil {
		t.Fatal(err)
	}
	g := onlyGuest(t)
	ct := f.guest(g.ProxmoxVMID)
	if ct == nil || ct.Kind != "lxc" || ct.Status != "running" || g.Phase != "ready" {
		t.Fatalf("guest %+v, container %+v", g, ct)
	}
	if g.User != "workspace" || g.Address != ct.IP || g.Port != 22 || backendFor(g).Kind() != "container" {
		t.Errorf("record %+v", g)
	}
	create := f.requests("POST", "/nodes/pve/lxc")
	if len(create) != 1 {
		t.Fatalf("%d creates", len(create))
	}
	p := create[0].Params
	for key, want := range map[string]string{"ostemplate": "local:vztmpl/debian-12-standard_12.7-1_amd64.tar.zst", "hostname": g.Name,
		"unprivileged": "1", "features": "nesting=1", "rootfs": "local-lvm:24", "net0": "name=eth0,bridge=vmbr0,tag=30,ip=dhcp",
		"cores": "2", "memory": "4096", "pool": "rox", "tags": "rox", "ssh-public-keys": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOrox rox-login"} {
		if p.Get(key) != want {
			t.Errorf("%s = %q, want %q", key, p.Get(key), want)
		}
	}
	pinned, _ := os.ReadFile(g.KnownHosts())
	if string(pinned) != g.Name+" "+ct.HostKey+"\n" {
		t.Errorf("pinned %q, want the container's key %q", pinned, ct.HostKey)
	}
	// The setup script ran as root, before rox logged in as workspace.
	setup := fake.Ran("rox-setup")
	if len(setup) != 1 || !strings.Contains(setup[0].Line(), "-l root") || !strings.Contains(setup[0].Line(), "lxc") {
		t.Errorf("setup %+v", setup)
	}
	if strings.Contains(strings.Join(fake.Ran("ssh")[0].Argv, " "), fakePVEToken) {
		t.Error("the token reached a command line")
	}
	record, _ := os.ReadFile(filepath.Join(g.Directory(), "guest.json"))
	if strings.Contains(string(record), "0b5c4f2e") {
		t.Error("the token was saved in the guest record")
	}

	if err := Stop(g.Name); err != nil {
		t.Fatal(err)
	}
	if ct.Status != "stopped" || len(f.requests("POST", `/nodes/pve/lxc/\d+/status/shutdown`)) != 1 {
		t.Errorf("stop left it %s", ct.Status)
	}
	if err := Reconnect(g.Name, false); err != nil {
		t.Fatal(err)
	}
	if ct.Status != "running" {
		t.Errorf("start left it %s", ct.Status)
	}
	if err := Down(g.Name); err != nil {
		t.Fatal(err)
	}
	if f.guest(ct.VMID) != nil || IsLocal(g.Name) {
		t.Error("down left the container or its record")
	}
}

func TestProxmoxLXCRefusesAHostKeyProxmoxDidNotMake(t *testing.T) {
	f := newFakePVE(t)
	impostor := newHostKey(t)
	proxmoxLauncher(t, f, nil, func(*fakeGuest) string { return impostor })
	err := upNoProject("proxmox", 2*time.Second)
	if err == nil || !strings.Contains(err.Error(), "doesn't match the one Proxmox reports") {
		t.Fatalf("got %v", err)
	}
	if g := onlyGuest(t); g.Phase != "failed" || sys.IsFile(g.KnownHosts()) {
		t.Errorf("the impostor key was pinned: %+v", g)
	}
}

func TestProxmoxLXCWithoutAHostKeyInTheLog(t *testing.T) {
	f := newFakePVE(t)
	f.NoHostKeyLog = true
	proxmoxLauncher(t, f, nil, nil)
	if err := upNoProject("proxmox"); err == nil || !strings.Contains(err.Error(), "trust_scanned_host_key") {
		t.Fatalf("got %v", err)
	}
	f2 := newFakePVE(t)
	f2.NoHostKeyLog = true
	proxmoxLauncher(t, f2, map[string]any{"trust_scanned_host_key": true}, nil)
	if err := upNoProject("proxmox"); err != nil {
		t.Fatal(err)
	}
}

func TestProxmoxNeverTouchesAGuestThatTookOverItsVMID(t *testing.T) {
	f := newFakePVE(t)
	proxmoxLauncher(t, f, nil, nil)
	if err := upNoProject("proxmox"); err != nil {
		t.Fatal(err)
	}
	g := onlyGuest(t)
	// Someone removed the container by hand and the VMID went to another guest.
	f.mu.Lock()
	f.guests[g.ProxmoxVMID] = &fakeGuest{Kind: "lxc", VMID: g.ProxmoxVMID, Status: "running", Config: map[string]string{"hostname": "prod-db"}}
	f.mu.Unlock()
	if state, err := backendFor(g).State(g); err != nil || state != "missing" {
		t.Errorf("state %s, %v", state, err)
	}
	if err := Down(g.Name); err != nil {
		t.Fatal(err)
	}
	if other := f.guest(g.ProxmoxVMID); other == nil || other.Status != "running" {
		t.Error("rox down stopped or deleted another guest")
	}
}

func TestProxmoxVMUpStopStartDown(t *testing.T) {
	f := newFakePVE(t)
	f.addTemplate(9000, "debian-12-cloud")
	fake := proxmoxLauncher(t, f, map[string]any{"bridge": "vmbr1", "disk": 20.0}, nil)
	o := &UpOptions{Backend: "proxmox-vm", BootTimeout: 5 * time.Second, NoAgents: true, CPUs: 4, CPUsSet: true, Memory: "8G"}
	o.NoProject = true
	if err := Up(o); err != nil {
		t.Fatal(err)
	}
	g := onlyGuest(t)
	vm := f.guest(g.ProxmoxVMID)
	if vm == nil || vm.Kind != "qemu" || vm.Status != "running" || backendFor(g).Kind() != "VM" {
		t.Fatalf("guest %+v, vm %+v", g, vm)
	}
	clone := f.requests("POST", "/nodes/pve/qemu/9000/clone")
	if len(clone) != 1 || clone[0].Params.Get("full") != "1" || clone[0].Params.Get("name") != g.Name || clone[0].Params.Get("storage") != "local-lvm" {
		t.Errorf("clone %+v", clone)
	}
	cfg := vm.Config
	keys, _ := url.PathUnescape(cfg["sshkeys"])
	for key, want := range map[string]string{"ciuser": "workspace", "ipconfig0": "ip=dhcp", "cores": "4", "memory": "8192",
		"agent": "enabled=1", "net0": "virtio,bridge=vmbr1", "scsi0": "local-lvm:vm-" + strconv.Itoa(vm.VMID) + "-disk-0,size=20G"} {
		if cfg[key] != want {
			t.Errorf("%s = %q, want %q", key, cfg[key], want)
		}
	}
	if keys != "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOrox rox-login" {
		t.Errorf("sshkeys decode to %q", keys)
	}
	// The address is eth0's, not loopback's or Docker's.
	if g.Address != vm.IP {
		t.Errorf("address %s, want %s", g.Address, vm.IP)
	}
	pinned, _ := os.ReadFile(g.KnownHosts())
	if string(pinned) != g.Name+" "+vm.HostKey+"\n" {
		t.Errorf("pinned %q", pinned)
	}
	setup := fake.Ran("rox-setup")
	if len(setup) != 1 || !strings.Contains(setup[0].Line(), "-l workspace") || !strings.Contains(setup[0].Line(), "sudo -n") {
		t.Errorf("setup %+v", setup)
	}
	if err := Stop(g.Name); err != nil {
		t.Fatal(err)
	}
	if err := Reconnect(g.Name, false); err != nil {
		t.Fatal(err)
	}
	if err := Down(g.Name); err != nil {
		t.Fatal(err)
	}
	if f.guest(vm.VMID) != nil || f.guest(9000) == nil {
		t.Error("down removed the wrong VM")
	}
}

func TestProxmoxVMRefusesAHostKeyTheAgentDoesNotShow(t *testing.T) {
	f := newFakePVE(t)
	f.addTemplate(9000, "debian-12-cloud")
	impostor := newHostKey(t)
	proxmoxLauncher(t, f, nil, func(*fakeGuest) string { return impostor })
	err := upNoProject("proxmox-vm", 2*time.Second)
	if err == nil || !strings.Contains(err.Error(), "doesn't match") {
		t.Fatalf("got %v", err)
	}
}

func TestProxmoxVMTemplateByName(t *testing.T) {
	f := newFakePVE(t)
	f.addTemplate(9000, "debian-12-cloud")
	c, _ := newProxmoxClient(f.conn())
	if id, err := proxmoxTemplateID(c, "debian-12-cloud"); err != nil || id != 9000 {
		t.Errorf("%d %v", id, err)
	}
	if _, err := proxmoxTemplateID(c, "nope"); err == nil {
		t.Error("found a template that isn't there")
	}
}

func TestProxmoxReadyIsRuxsCapabilityCheck(t *testing.T) {
	f := newFakePVE(t)
	proxmoxLauncher(t, f, nil, nil)
	for _, backend := range []string{"proxmox", "proxmox-vm"} {
		if err := ProxmoxReady("", backend, 5*time.Second); err != nil {
			t.Errorf("%s: %v", backend, err)
		}
	}
	if err := ProxmoxReady("", "fly", time.Second); err == nil {
		t.Error("fly passed as a Proxmox backend")
	}
	// The node named in the config isn't one the token sees.
	if err := UpdateConfig(ConfigLocation(""), func(data map[string]any) error {
		data["proxmox"].(map[string]any)["node"] = "pve2"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := ProxmoxReady("", "proxmox", 5*time.Second); err == nil || !strings.Contains(err.Error(), "No Proxmox node named pve2") {
		t.Errorf("got %v", err)
	}
	isolate(t)
	if err := ProxmoxReady("", "proxmox", time.Second); err == nil || !strings.Contains(err.Error(), "no proxmox section") {
		t.Errorf("no config: %v", err)
	}
}
