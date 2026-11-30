package rox

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/rex-agents/r-x/internal/assets"
	"github.com/rex-agents/r-x/internal/sys"
	"github.com/rex-agents/r-x/internal/ui"
)

// winNode adds to fakePVE what Windows VMs use and Linux ones don't: ISO uploads and deletes,
// creating a VM from scratch, sendkey, template conversion, and a guest agent that answers only
// once the answer disc's setup script would have installed it, from Windows paths. It handles
// the VMs whose ostype is a Windows one, so the shared fake keeps the rest.
type winNode struct {
	f        *fakePVE
	uploads  map[string][]byte
	deleted  []string
	sendkeys int
	pings    map[int]int
	// ready and failed are the setup script's marker files; "" means the file is missing.
	ready, failed string
}

func addWindows(f *fakePVE) *winNode {
	w := &winNode{f: f, uploads: map[string][]byte{}, pings: map[int]int{}, ready: "ok"}
	f.Extra = w.serve
	return w
}

func (w *winNode) serve(rw http.ResponseWriter, r *http.Request, path string, params url.Values) bool {
	f := w.f
	reply := func(data any) { fmt.Fprint(rw, mustJSON(map[string]any{"data": data})) }
	fail := func(status int, message string, _ map[string]string) {
		rw.WriteHeader(status)
		fmt.Fprint(rw, mustJSON(map[string]any{"data": nil, "message": message + "\n"}))
	}
	node := "/nodes/" + f.node
	switch {
	case r.Method == http.MethodPost && path == node+"/storage/local/upload":
		if err := r.ParseMultipartForm(32 << 20); err != nil || r.FormValue("content") != "iso" || r.FormValue("checksum-algorithm") != "sha256" {
			fail(400, "Parameter verification failed.", nil)
			return true
		}
		file, header, err := r.FormFile("filename")
		if err != nil {
			fail(400, "no file", nil)
			return true
		}
		data, _ := io.ReadAll(file)
		w.uploads[header.Filename] = data
		reply(f.startTask("imgcopy", "", nil))
		return true
	case r.Method == http.MethodDelete && strings.HasPrefix(path, node+"/storage/local/content/"):
		w.deleted = append(w.deleted, strings.TrimPrefix(path, node+"/storage/local/content/"))
		reply(f.startTask("imgdel", "", nil))
		return true
	case r.Method == http.MethodPost && path == node+"/qemu":
		id, ok := f.take(params, fail)
		if !ok {
			return true
		}
		cfg := map[string]string{}
		for k := range params {
			if k != "vmid" {
				cfg[k] = params.Get(k)
			}
		}
		f.guests[id] = &fakeGuest{Kind: "qemu", VMID: id, Config: cfg, Status: "stopped", HostKey: newHostKey(f.t)}
		reply(f.startTask("qmcreate", strconv.Itoa(id), nil))
		return true
	}
	m := fakeGuestPath.FindStringSubmatch(path)
	if m == nil || m[2] != "qemu" {
		return false
	}
	id, _ := strconv.Atoi(m[3])
	g := f.guests[id]
	if g == nil || !strings.HasPrefix(g.Config["ostype"], "win") {
		return false
	}
	switch action := m[4]; {
	case action == "/sendkey" && r.Method == http.MethodPut:
		if params.Get("key") != "ret" {
			fail(400, "bad key", nil)
			return true
		}
		w.sendkeys++
		reply(nil)
	case action == "/template" && r.Method == http.MethodPost:
		if g.Status != "stopped" {
			fail(500, "you can't convert a running VM to a template", nil)
			return true
		}
		g.Template = true
		reply(f.startTask("qmtemplate", m[3], nil))
	case strings.HasPrefix(action, "/agent/"):
		w.pings[id]++
		if g.Status != "running" || w.pings[id] < 3 {
			fail(500, "QEMU guest agent is not running", nil)
			return true
		}
		switch strings.TrimPrefix(action, "/agent/") {
		case "ping":
			reply(map[string]any{})
		case "network-get-interfaces":
			reply(map[string]any{"result": []map[string]any{
				{"name": "Loopback Pseudo-Interface 1", "ip-addresses": []map[string]any{{"ip-address-type": "ipv4", "ip-address": "127.0.0.1", "prefix": 8}}},
				{"name": "Ethernet", "hardware-address": "bc:24:11:00:00:03", "ip-addresses": []map[string]any{
					{"ip-address-type": "ipv6", "ip-address": "fe80::1", "prefix": 64},
					{"ip-address-type": "ipv4", "ip-address": "169.254.10.10", "prefix": 16},
					{"ip-address-type": "ipv4", "ip-address": g.IP, "prefix": 24}}},
			}})
		case "file-read":
			file := params.Get("file")
			content := map[string]string{`C:\ProgramData\rox\ready`: w.ready, `C:\ProgramData\rox\step`: "ready",
				`C:\ProgramData\ssh\ssh_host_ed25519_key.pub`: g.HostKey + " workspace@" + g.Config["name"] + "\r\n",
				`C:\ProgramData\rox\failed`:                   w.failed}[file]
			if content == "" {
				fail(500, "guest-file-open failed: Could not find file '"+file+"'", nil)
				return true
			}
			if file == `C:\ProgramData\rox\ready` && w.ready == "template" {
				g.Status = "stopped" // sysprep /shutdown
			}
			reply(map[string]any{"content": content, "bytes-read": len(content)})
		default:
			fail(501, "agent command not implemented in the fake", nil)
		}
	default:
		return false
	}
	return true
}

func mustJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

var encodedCommand = regexp.MustCompile(`-EncodedCommand ([A-Za-z0-9+/=]+)`)

// windowsLauncher is proxmoxLauncher for Windows guests: their SSH logins answer rox's
// PowerShell probes and the prepare stage.
func windowsLauncher(t *testing.T, f *fakePVE, extra map[string]any) (*sys.Fake, *winNode) {
	t.Helper()
	node := addWindows(f)
	settings := map[string]any{"windows_iso": "local:iso/Win11_24H2_English_x64.iso", "virtio_iso": "local:iso/virtio-win.iso",
		"edition": "Windows 11 Pro"}
	for k, v := range extra {
		settings[k] = v
	}
	fake := proxmoxLauncher(t, f, settings, nil)
	linux := fake.Handle
	fake.Handle = func(c sys.Call) sys.Result {
		if c.Argv[0] == "ssh" {
			if m := encodedCommand.FindStringSubmatch(c.Line()); m != nil {
				script := decodeEncoded(t, "powershell -EncodedCommand "+m[1])
				switch {
				case script == windowsProbe:
					return sys.Result{Stdout: "Windows_NT\r\n"}
				case strings.Contains(script, "'prepare'"):
					name := regexp.MustCompile(`'prepare' '([^']+)'`).FindStringSubmatch(script)[1]
					base := "C:/Users/workspace/.rox/" + name
					return sys.Result{Stdout: base + "\r\n" + base + "/r.sock\r\n"}
				case script == "exit 0":
					return sys.Result{}
				}
				t.Errorf("unexpected PowerShell in the guest: %s", script)
				return sys.Result{Code: 1}
			}
			if strings.Contains(c.Line(), "uname") || strings.Contains(c.Line(), "bash") {
				t.Errorf("a Windows guest got a Unix command: %s", c.Line())
			}
		}
		return linux(c)
	}
	previous := windowsKeyPresses
	windowsKeyPresses.Every, windowsKeyPresses.Count = time.Millisecond, 3
	t.Cleanup(func() { windowsKeyPresses = previous })
	return fake, node
}

func TestWindowsUpStopStartDown(t *testing.T) {
	f := newFakePVE(t)
	fake, node := windowsLauncher(t, f, nil)
	if err := upNoProject(proxmoxWindowsName); err != nil {
		t.Fatal(err)
	}
	g := onlyGuest(t)
	vm := f.guest(g.ProxmoxVMID)
	if vm == nil || vm.Status != "running" || g.Phase != "ready" || g.OS != osWindows || g.User != "workspace" {
		t.Fatalf("guest %+v, vm %+v", g, vm)
	}
	create := f.requests("POST", "/nodes/pve/qemu")
	if len(create) != 1 {
		t.Fatalf("%d creates", len(create))
	}
	id := g.Name[strings.LastIndexByte(g.Name, '-')+1:]
	answer := "local:iso/rox-answer-" + id + ".iso"
	for key, want := range map[string]string{
		"name": g.Name, "ostype": "win11", "machine": "q35", "bios": "ovmf", "cpu": "x86-64-v2-AES", "sockets": "1",
		"efidisk0": "local-lvm:1,efitype=4m,pre-enrolled-keys=1", "tpmstate0": "local-lvm:1,version=v2.0",
		"scsihw": "virtio-scsi-single", "scsi0": "local-lvm:64,iothread=1,discard=on", "net0": "virtio,bridge=vmbr0",
		"ide2": "local:iso/Win11_24H2_English_x64.iso,media=cdrom", "sata0": "local:iso/virtio-win.iso,media=cdrom",
		"sata1": answer + ",media=cdrom", "boot": "order=scsi0;ide2", "agent": "enabled=1", "cores": "4", "memory": "8192", "tags": "rox",
	} {
		if got := create[0].Params.Get(key); got != want {
			t.Errorf("create %s = %q, want %q", key, got, want)
		}
	}
	iso := node.uploads["rox-answer-"+id+".iso"]
	if !bytes.Contains(iso, []byte("<ComputerName>rv-"+id+"</ComputerName>")) || !bytes.Contains(iso, []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOrox rox-login")) {
		t.Error("expected the answer disc with the computer name and the login key")
	}
	if node.sendkeys == 0 {
		t.Error("expected Enter presses for the CD's boot prompt")
	}
	pinned, _ := os.ReadFile(g.KnownHosts())
	if string(pinned) != g.Name+" "+vm.HostKey+"\n" {
		t.Errorf("pinned %q, want the key the guest agent read", pinned)
	}
	if g.Address != vm.IP || g.GuestSocket != "C:/Users/workspace/.rox/"+g.Name+"/r.sock" || g.Home() != "C:/Users/workspace" {
		t.Errorf("address %s socket %s home %s", g.Address, g.GuestSocket, g.Home())
	}
	if vm.Config["sata0"] != "" || vm.Config["sata1"] != "" || vm.Config["ide2"] != "none,media=cdrom" {
		t.Errorf("expected the discs ejected: %v", vm.Config)
	}
	if len(node.deleted) != 1 || node.deleted[0] != answer || g.Windows.Answer != "" {
		t.Errorf("expected the answer disc, which holds the password, deleted: %v", node.deleted)
	}
	if info, err := os.Stat(windowsPasswordFile(g)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("expected a private password file: %v", err)
	}
	if len(fake.Ran("rox-setup")) != 0 {
		t.Error("the Linux setup script never runs in a Windows guest")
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
	if f.guest(vm.VMID) != nil {
		t.Error("down left the VM")
	}
}

func TestWindowsUpClonesATemplate(t *testing.T) {
	f := newFakePVE(t)
	f.addTemplate(9001, "win11-rox")
	f.guest(9001).Config["ostype"] = "win11"
	_, node := windowsLauncher(t, f, map[string]any{"windows_template": "win11-rox", "bridge": "vmbr1"})
	if err := upNoProject(proxmoxWindowsName); err != nil {
		t.Fatal(err)
	}
	g := onlyGuest(t)
	vm := f.guest(g.ProxmoxVMID)
	if len(f.requests("POST", "/nodes/pve/qemu")) != 0 || len(f.requests("POST", "/nodes/pve/qemu/9001/clone")) != 1 {
		t.Fatal("expected a clone of the template, not an install")
	}
	if vm.Config["net0"] != "virtio,bridge=vmbr1" || vm.Config["cores"] != "4" || !strings.Contains(vm.Config["scsi0"], "size=64G") {
		t.Errorf("clone config %v", vm.Config)
	}
	if node.sendkeys != 0 {
		t.Error("a clone boots from its disk, with no prompt to press a key for")
	}
	iso := node.uploads["rox-answer-"+g.Name[strings.LastIndexByte(g.Name, '-')+1:]+".iso"]
	if !bytes.Contains(iso, []byte(`<settings pass="specialize">`)) || bytes.Contains(iso, []byte(`pass="windowsPE"`)) {
		t.Error("a clone's answer disc has no windowsPE pass")
	}
	if vm.Config["sata1"] != "" || !strings.HasSuffix(vm.Config["ide2"], "-cloudinit,media=cdrom") {
		t.Errorf("expected only the answer disc ejected: %v", vm.Config)
	}
}

func TestWindowsSetupFailureIsReported(t *testing.T) {
	f := newFakePVE(t)
	_, node := windowsLauncher(t, f, nil)
	node.ready, node.failed = "", "OpenSSH Server: no network"
	err := upNoProject(proxmoxWindowsName)
	if err == nil || !strings.Contains(err.Error(), "OpenSSH Server: no network") {
		t.Fatalf("expected the setup script's failure, got %v", err)
	}
}

func TestBuildWindowsTemplate(t *testing.T) {
	f := newFakePVE(t)
	_, node := windowsLauncher(t, f, nil)
	node.ready = "template"
	conn := f.conn()
	g := NewGuest(sampleName, proxmoxWindowsName, "", "", "")
	g.ProxmoxURL, g.ProxmoxNode, g.ProxmoxFingerprint, g.ProxmoxStorage, g.Disk = conn.URL, conn.Node, conn.Fingerprint, "local-lvm", proxmoxDefaultDisk
	t.Setenv(proxmoxTokenEnv, fakePVEToken)
	applyWindows(g, testWindowsSettings())
	if err := os.MkdirAll(g.Directory(), 0o700); err != nil {
		t.Fatal(err)
	}
	id, err := BuildWindowsTemplate(g, ui.Start("test"))
	if err != nil {
		t.Fatal(err)
	}
	vm := f.guest(id)
	if vm == nil || !vm.Template || !bytes.Contains(node.uploads["rox-answer-0123456789ab.iso"], []byte("sysprep.exe")) {
		t.Errorf("expected VM %d generalized and made a template: %+v", id, vm)
	}
}

func testWindowsSettings() *WindowsGuest {
	return &WindowsGuest{ISO: "local:iso/Win11_24H2_English_x64.iso", VirtIOISO: "local:iso/virtio-win.iso",
		ISOStorage: "local", OSType: "win11", CPU: windowsDefaultCPU, TPM: true, ImageName: "Windows 11 Pro"}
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

func TestPrepareWindowsTemplateSetsTheConfig(t *testing.T) {
	f := newFakePVE(t)
	_, node := windowsLauncher(t, f, map[string]any{"windows_template": 4242.0})
	node.ready = "template"
	if err := PrepareWindowsTemplate(&TemplateOptions{Backend: proxmoxWindowsName}); err != nil {
		t.Fatal(err)
	}
	if len(f.requests("POST", "/nodes/pve/qemu")) != 1 {
		t.Fatal("expected an install from the ISOs, whatever windows_template said")
	}
	config, err := LoadConfig("")
	if err != nil {
		t.Fatal(err)
	}
	own, _ := config.Data[proxmoxWindowsName].(map[string]any)
	id, _ := intSetting(own["windows_template"])
	if vm := f.guest(id); vm == nil || !vm.Template || vm.Config["name"] != "rox-win11" {
		t.Errorf("windows_template = %v, want the new template VM", own["windows_template"])
	}
}
