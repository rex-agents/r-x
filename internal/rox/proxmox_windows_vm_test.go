package rox

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/rex-agents/r-x/internal/assets"
	"github.com/rex-agents/r-x/internal/sys"
	"github.com/rex-agents/r-x/internal/ui"
)

const testHostKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIHdpbmRvd3MtaG9zdC1rZXktZm9yLXRlc3Rz"

// fakePVE is just enough of the Proxmox VE API for a Windows guest's life, after
// https://pve.proxmox.com/pve-docs/api-viewer/. The guest agent answers from the third ping on,
// as it would once the setup script installed it.
type fakePVE struct {
	t  *testing.T
	mu sync.Mutex
	// created holds POST /nodes/pve/qemu's form, configs each VM's config changes.
	created   url.Values
	cloned    url.Values
	configs   []url.Values
	uploads   map[string][]byte
	deleted   []string
	sendkeys  int
	pings     int
	status    string
	ready     string
	failed    string
	templated bool
}

func newFakePVE(t *testing.T) (*fakePVE, *httptest.Server) {
	f := &fakePVE{t: t, uploads: map[string][]byte{}, status: "stopped", ready: "ok"}
	srv := httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakePVE) reply(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

func (f *fakePVE) fail(w http.ResponseWriter, code int, reason string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": nil, "message": reason})
}

func upid(kind string) string {
	return "UPID:pve:00001234:00005678:65000000:" + kind + ":200:rox@pve!rox:"
}

func (f *fakePVE) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "PVEAPIToken=rox@pve!rox=0b5c2d1e-aaaa-bbbb-cccc-1234567890ab" {
		f.fail(w, 401, "no ticket")
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/api2/json")
	route := r.Method + " " + p
	switch {
	case route == "GET /version":
		f.reply(w, map[string]any{"version": "8.3.0"})
	case route == "GET /cluster/nextid":
		f.reply(w, "200")
	case strings.HasPrefix(route, "GET /nodes/pve/tasks/") && strings.HasSuffix(p, "/status"):
		f.reply(w, map[string]any{"status": "stopped", "exitstatus": "OK"})
	case route == "POST /nodes/pve/storage/local/upload":
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			f.fail(w, 400, err.Error())
			return
		}
		if r.FormValue("content") != "iso" || r.FormValue("checksum-algorithm") != "sha256" {
			f.fail(w, 400, "bad upload parameters")
			return
		}
		file, header, err := r.FormFile("filename")
		if err != nil {
			f.fail(w, 400, "no file")
			return
		}
		data, _ := io.ReadAll(file)
		f.uploads[header.Filename] = data
		f.reply(w, upid("imgcopy"))
	case route == "GET /nodes/pve/qemu":
		f.reply(w, []map[string]any{{"vmid": 9000, "name": "win11-template", "template": 1}})
	case route == "POST /nodes/pve/qemu":
		_ = r.ParseForm()
		f.created = r.PostForm
		f.reply(w, upid("qmcreate"))
	case route == "POST /nodes/pve/qemu/9000/clone":
		_ = r.ParseForm()
		f.cloned = r.PostForm
		f.reply(w, upid("qmclone"))
	case route == "PUT /nodes/pve/qemu/200/config", route == "POST /nodes/pve/qemu/200/config":
		_ = r.ParseForm()
		f.configs = append(f.configs, r.PostForm)
		f.reply(w, nil)
	case route == "GET /nodes/pve/qemu/200/config":
		f.reply(w, map[string]any{"name": f.name(), "boot": "order=scsi0", "scsi0": "local-lvm:vm-200-disk-0,size=64G"})
	case route == "POST /nodes/pve/qemu/200/status/start":
		f.status = "running"
		f.reply(w, upid("qmstart"))
	case route == "GET /nodes/pve/qemu/200/status/current":
		f.reply(w, map[string]any{"status": f.status})
	case route == "PUT /nodes/pve/qemu/200/sendkey":
		_ = r.ParseForm()
		if r.PostForm.Get("key") != "ret" {
			f.fail(w, 400, "bad key")
			return
		}
		f.sendkeys++
		f.reply(w, nil)
	case route == "POST /nodes/pve/qemu/200/agent/ping":
		f.pings++
		if f.pings < 3 {
			f.fail(w, 500, "QEMU guest agent is not running")
			return
		}
		f.reply(w, map[string]any{})
	case route == "GET /nodes/pve/qemu/200/agent/file-read":
		file := r.URL.Query().Get("file")
		content := map[string]string{`C:\ProgramData\rox\ready`: f.ready, `C:\ProgramData\rox\step`: "ready",
			`C:\ProgramData\ssh\ssh_host_ed25519_key.pub`: testHostKey + " ", `C:\ProgramData\rox\failed`: f.failed}[file]
		if content == "" {
			f.fail(w, 500, "guest-file-open failed: Could not find file")
			return
		}
		if f.ready == "template" && file == `C:\ProgramData\rox\ready` {
			f.status = "stopped" // sysprep shuts down
		}
		f.reply(w, map[string]any{"content": content, "bytes-read": len(content)})
	case route == "GET /nodes/pve/qemu/200/agent/network-get-interfaces":
		f.reply(w, map[string]any{"result": []map[string]any{
			{"name": "Loopback Pseudo-Interface 1", "ip-addresses": []map[string]any{{"ip-address-type": "ipv4", "ip-address": "127.0.0.1", "prefix": 8}}},
			{"name": "Ethernet", "hardware-address": "bc:24:11:00:00:01", "ip-addresses": []map[string]any{
				{"ip-address-type": "ipv6", "ip-address": "fe80::1", "prefix": 64},
				{"ip-address-type": "ipv4", "ip-address": "169.254.10.10", "prefix": 16},
				{"ip-address-type": "ipv4", "ip-address": "192.168.1.50", "prefix": 24}}},
		}})
	case strings.HasPrefix(route, "DELETE /nodes/pve/storage/local/content/"):
		f.deleted = append(f.deleted, strings.TrimPrefix(p, "/nodes/pve/storage/local/content/"))
		f.reply(w, upid("imgdel"))
	case route == "POST /nodes/pve/qemu/200/template":
		f.templated = true
		f.reply(w, upid("qmtemplate"))
	default:
		f.t.Errorf("unexpected Proxmox call %s", route)
		f.fail(w, 501, "not in the fake")
	}
}

func (f *fakePVE) name() string {
	if f.created != nil {
		return f.created.Get("name")
	}
	return ""
}

// windowsGuest is a proxmox-windows guest record pointing at the fake node, with a fake
// ssh-keygen and ssh-keyscan.
func windowsGuest(t *testing.T, srv *httptest.Server, w *WindowsGuest) (*Guest, *sys.Fake) {
	t.Helper()
	isolate(t)
	t.Setenv(proxmoxTokenEnv, "rox@pve!rox=0b5c2d1e-aaaa-bbbb-cccc-1234567890ab")
	g := NewGuest(sampleName, proxmoxWindowsName, w.ISO, "", "")
	g.ProxmoxURL, g.ProxmoxNode, g.ProxmoxInsecure, g.ProxmoxStorage, g.Disk = srv.URL, "pve", true, "local-lvm", proxmoxDefaultDisk
	applyWindows(g, w)
	if err := os.MkdirAll(g.Directory(), 0o700); err != nil {
		t.Fatal(err)
	}
	g.Identity = filepath.Join(g.Directory(), "login")
	fake := sys.NewFake()
	fake.Handle = func(c sys.Call) sys.Result {
		switch c.Argv[0] {
		case "ssh-keygen":
			_ = os.WriteFile(g.Identity+".pub", []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGxvZ2lu rox-login\n"), 0o600)
		case "ssh-keyscan":
			return sys.Result{Stdout: "192.168.1.50 " + testHostKey + "\n"}
		}
		return sys.Result{}
	}
	t.Cleanup(fake.Install())
	previous := windowsKeyPresses
	windowsKeyPresses.Every, windowsKeyPresses.Count = time.Millisecond, 3
	t.Cleanup(func() { windowsKeyPresses = previous })
	return g, fake
}

func testWindowsSettings() *WindowsGuest {
	return &WindowsGuest{ISO: "local:iso/Win11_24H2_English_x64.iso", VirtIOISO: "local:iso/virtio-win.iso",
		ISOStorage: "local", OSType: "win11", CPU: windowsDefaultCPU, TPM: true, ImageName: "Windows 11 Pro"}
}

func TestWindowsInstallLaunch(t *testing.T) {
	f, srv := newFakePVE(t)
	g, _ := windowsGuest(t, srv, testWindowsSettings())
	host, port, err := proxmoxWindows{}.Launch(g, 30*time.Second, ui.Start("test"))
	if err != nil {
		t.Fatal(err)
	}
	if host != "192.168.1.50" || port != 22 {
		t.Errorf("address = %s:%d, want the Ethernet IPv4 that isn't link-local", host, port)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	want := map[string]string{
		"vmid": "200", "name": sampleName, "ostype": "win11", "machine": "q35", "bios": "ovmf", "cpu": "x86-64-v2-AES",
		"efidisk0": "local-lvm:1,efitype=4m,pre-enrolled-keys=1", "tpmstate0": "local-lvm:1,version=v2.0",
		"scsihw": "virtio-scsi-single", "scsi0": "local-lvm:64,iothread=1,discard=on", "net0": "virtio,bridge=vmbr0",
		"ide2": "local:iso/Win11_24H2_English_x64.iso,media=cdrom", "sata0": "local:iso/virtio-win.iso,media=cdrom",
		"sata1": "local:iso/rox-answer-0123456789ab.iso,media=cdrom", "boot": "order=scsi0;ide2",
		"agent": "enabled=1", "cores": "4", "memory": "8192", "tags": "rox",
	}
	for k, v := range want {
		if got := f.created.Get(k); got != v {
			t.Errorf("create %s = %q, want %q", k, got, v)
		}
	}
	iso := f.uploads["rox-answer-0123456789ab.iso"]
	if len(iso) == 0 || !bytes.Contains(iso, []byte("<ComputerName>rv-0123456789ab</ComputerName>")) ||
		!bytes.Contains(iso, []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGxvZ2lu rox-login")) {
		t.Error("expected the answer disc with the computer name and the login key")
	}
	if f.sendkeys == 0 {
		t.Error("expected Enter presses for the CD's boot prompt")
	}
	known, _ := os.ReadFile(g.KnownHosts())
	if string(known) != sampleName+" "+testHostKey+"\n" {
		t.Errorf("known_hosts = %q", known)
	}
	last := f.configs[len(f.configs)-1]
	if last.Get("delete") != "sata1,sata0" || last.Get("ide2") != "none,media=cdrom" {
		t.Errorf("expected the discs ejected, got %v", last)
	}
	if len(f.deleted) != 1 || f.deleted[0] != "local:iso/rox-answer-0123456789ab.iso" || g.Windows.Answer != "" {
		t.Errorf("expected the answer disc deleted, got %v", f.deleted)
	}
	info, err := os.Stat(windowsPasswordFile(g))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("expected a private password file: %v", err)
	}
	if g.OS != osWindows || g.User != "workspace" {
		t.Errorf("record OS %q user %q", g.OS, g.User)
	}
}

func TestWindowsCloneLaunch(t *testing.T) {
	f, srv := newFakePVE(t)
	w := testWindowsSettings()
	w.Template = "win11-template"
	g, _ := windowsGuest(t, srv, w)
	g.ProxmoxFullClone, g.ProxmoxBridge = true, "vmbr1"
	if _, _, err := (proxmoxWindows{}).Launch(g, 30*time.Second, ui.Start("test")); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.created != nil || f.cloned.Get("newid") != "200" || f.cloned.Get("full") != "1" || f.cloned.Get("storage") != "local-lvm" {
		t.Errorf("expected a full clone of template 9000, got create %v clone %v", f.created, f.cloned)
	}
	first := f.configs[0]
	if first.Get("sata1") != "local:iso/rox-answer-0123456789ab.iso,media=cdrom" || first.Get("net0") != "virtio,bridge=vmbr1" || first.Get("name") != "" {
		t.Errorf("clone config = %v", first)
	}
	if f.sendkeys != 0 {
		t.Error("a clone boots from its disk, with no prompt to press a key for")
	}
	if !bytes.Contains(f.uploads["rox-answer-0123456789ab.iso"], []byte(`<settings pass="specialize">`)) ||
		bytes.Contains(f.uploads["rox-answer-0123456789ab.iso"], []byte(`pass="windowsPE"`)) {
		t.Error("a clone's answer disc has no windowsPE pass")
	}
	last := f.configs[len(f.configs)-1]
	if last.Get("ide2") != "" {
		t.Error("a clone has no install disc to eject")
	}
}

func TestWindowsSetupFailure(t *testing.T) {
	f, srv := newFakePVE(t)
	g, _ := windowsGuest(t, srv, testWindowsSettings())
	f.failed, f.ready = "OpenSSH Server: no network", ""
	_, _, err := proxmoxWindows{}.Launch(g, 30*time.Second, ui.Start("test"))
	if err == nil || !strings.Contains(err.Error(), "OpenSSH Server: no network") {
		t.Fatalf("expected the setup script's failure, got %v", err)
	}
}

func TestBuildWindowsTemplate(t *testing.T) {
	f, srv := newFakePVE(t)
	g, _ := windowsGuest(t, srv, testWindowsSettings())
	f.ready = "template"
	id, err := BuildWindowsTemplate(g, ui.Start("test"))
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if id != 200 || !f.templated || !bytes.Contains(f.uploads["rox-answer-0123456789ab.iso"], []byte("sysprep.exe")) {
		t.Errorf("expected VM 200 generalized and made a template, got %d templated=%v", id, f.templated)
	}
}

func TestWindowsSettings(t *testing.T) {
	isolate(t)
	base := func(extra map[string]any) *ProxmoxSettings {
		raw := map[string]any{"windows_iso": "local:iso/win.iso", "virtio_iso": "local:iso/virtio-win.iso"}
		for k, v := range extra {
			raw[k] = v
		}
		return &ProxmoxSettings{Raw: raw}
	}
	w, err := windowsSettings(base(nil), "", "rox.json")
	if err != nil {
		t.Fatal(err)
	}
	if w.OSType != "win11" || !w.TPM || w.ISOStorage != "local" || w.CPU != windowsDefaultCPU || w.Template != "" {
		t.Errorf("defaults = %+v", w)
	}
	if w, err := windowsSettings(&ProxmoxSettings{Raw: map[string]any{"windows_template": float64(9000)}}, "", "x"); err != nil || w.Template != "9000" {
		t.Errorf("a template VMID needs no ISOs: %v %+v", err, w)
	}
	if w, err := windowsSettings(&ProxmoxSettings{Raw: map[string]any{}}, "win-tmpl", "x"); err != nil || w.Template != "win-tmpl" {
		t.Errorf("--image names the template: %v", err)
	}
	for name, extra := range map[string]map[string]any{
		"no iso":      {"windows_iso": nil},
		"bad volume":  {"virtio_iso": "/var/lib/vz/template/iso/virtio-win.iso"},
		"ostype":      {"ostype": "l26"},
		"shell":       {"shell": "fish"},
		"product key": {"product_key": "abc"},
		"tpm":         {"tpm": "yes"},
		"index":       {"image_index": 0.0},
	} {
		if _, err := windowsSettings(base(extra), "", "rox.json"); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestWindowsGuestRecord(t *testing.T) {
	isolate(t)
	g := NewGuest(sampleName, proxmoxWindowsName, "local:iso/win.iso", "", "")
	applyWindows(g, testWindowsSettings())
	g.GuestSocket = "C:/Users/workspace/.rox/" + sampleName + "/r.sock"
	if err := os.MkdirAll(g.Directory(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := g.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadGuest(sampleName)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.OS != osWindows || loaded.Windows == nil || loaded.Windows.VirtIOISO != "local:iso/virtio-win.iso" {
		t.Errorf("record lost its Windows settings: %+v", loaded)
	}
	if loaded.Home() != "C:/Users/workspace" || loaded.Base() != "C:/Users/workspace/.rox/"+sampleName {
		t.Errorf("home %q base %q", loaded.Home(), loaded.Base())
	}
	if backendFor(loaded).Kind() != "VM" {
		t.Error("expected the proxmox-windows backend")
	}
	if !validGuestPaths(loaded, []string{"C:/Users/workspace/.rox/x", "C:/Users/workspace/.rox/x/r.sock"}) ||
		validGuestPaths(loaded, []string{"/home/workspace/.rox/x", "/home/workspace/.rox/x/r.sock"}) ||
		validGuestPaths(NewGuest("", "linux", "", "", ""), []string{"C:/x", "C:/x/r.sock"}) {
		t.Error("each OS takes only its own paths")
	}
}

func decodeEncoded(t *testing.T, command string) string {
	t.Helper()
	fields := strings.Fields(command)
	if fields[0] != "powershell" || fields[len(fields)-2] != "-EncodedCommand" {
		t.Fatalf("not an encoded PowerShell command: %s", command)
	}
	raw, err := base64.StdEncoding.DecodeString(fields[len(fields)-1])
	if err != nil {
		t.Fatal(err)
	}
	u := make([]uint16, len(raw)/2)
	for i := range u {
		u[i] = uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
	}
	return string(utf16.Decode(u))
}

func TestWindowsRemoteCommand(t *testing.T) {
	g := NewGuest(sampleName, proxmoxWindowsName, "", "workspace", "")
	g.OS, g.Address, g.Identity = osWindows, "192.168.1.50", "/k"
	argv := remoteCommand(g, []string{"git", "-C", "C:/Users/workspace/it's here", "status"}, "", false)
	command := argv[len(argv)-1]
	if strings.ContainsAny(command, `'"$;&|<>`) {
		t.Errorf("the command must survive any default shell: %s", command)
	}
	if got := decodeEncoded(t, command); !strings.Contains(got, `& 'git' '-C' 'C:/Users/workspace/it''s here' 'status'; exit $LASTEXITCODE`) {
		t.Errorf("script = %s", got)
	}
	if got := decodeEncoded(t, windowsCommand([]string{"true"})); got != "exit 0" {
		t.Errorf("the reachability probe = %s", got)
	}
	linux := NewGuest(sampleName, "linux", "", "admin", "")
	if got := remoteCommand(linux, []string{"uname", "-s"}, "", false); got[len(got)-1] != "uname -s" {
		t.Errorf("Linux guests keep POSIX quoting: %v", got)
	}
}

// pwshCommand runs an encoded command line with pwsh, which takes Windows PowerShell's flags.
func pwshCommand(t *testing.T, command, input string, env ...string) (string, error) {
	t.Helper()
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("pwsh is not installed")
	}
	fields := strings.Fields(command)
	cmd := exec.Command(pwsh, fields[1:]...)
	cmd.Stdin = strings.NewReader(input)
	cmd.Env = append(os.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return string(out), fmt.Errorf("%v: %s", err, stderr.String())
	}
	return string(out), nil
}

func TestWindowsCommandRunsInPowerShell(t *testing.T) {
	printf, err := exec.LookPath("printf")
	if err != nil {
		t.Skip("no printf")
	}
	out, err := pwshCommand(t, windowsCommand([]string{printf, "[%s]", "it's", "a b", "$HOME", "x;y"}), "")
	if err != nil {
		t.Fatal(err)
	}
	if out != "[it's][a b][$HOME][x;y]" {
		t.Errorf("arguments reached the program as %q", out)
	}
	if _, err := pwshCommand(t, windowsCommand([]string{"false"}), ""); err == nil {
		t.Error("expected the program's exit status")
	}
}

func TestWindowsBootstrapPrepare(t *testing.T) {
	home := t.TempDir()
	command, input := windowsStage("prepare", []string{sampleName})
	if input != assets.BootstrapWindows() {
		t.Fatal("expected bootstrap.ps1 on stdin")
	}
	out, err := pwshCommand(t, command, input, "HOME="+home)
	if err != nil {
		t.Fatal(err)
	}
	lines := sys.Lines(out)
	want := filepath.ToSlash(filepath.Join(home, ".rox", sampleName))
	if len(lines) != 2 || lines[0] != want || lines[1] != want+"/r.sock" {
		t.Errorf("prepare printed %q, want %s and its r.sock", lines, want)
	}
	if info, err := os.Stat(filepath.Join(home, ".rox", sampleName)); err != nil || !info.IsDir() {
		t.Error("prepare should make the state folder")
	}
	if _, err := pwshCommand(t, windowsStdinScript("nope"), input, "HOME="+home); err == nil {
		t.Error("an unknown stage should fail")
	}
}
