package rox

// fakePVE is an httptest stand-in for one Proxmox VE node's API: enough of /api2/json for the
// proxmox backends, with tasks that run for a poll or two, as real ones do. The Windows backend's
// tests share it.

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const fakePVEToken = "rox@pve!rox=0b5c4f2e-1111-2222-3333-444455556666"

// fakeGuest is one LXC container or QEMU VM on the fake node.
type fakeGuest struct {
	Kind     string // lxc or qemu
	VMID     int
	Config   map[string]string
	Status   string // running or stopped
	Template bool
	// HostKey is the guest's ed25519 public key, "ssh-ed25519 AAAA…".
	HostKey string
	IP      string
	// AgentUp says the QEMU guest agent answers.
	AgentUp bool
}

// fakeTask is one task; it reports running until it has been polled Polls times.
type fakeTask struct {
	UPID   string
	Exit   string
	Log    []string
	Polls  int
	polled int
}

// fakeRequest is a request the fake answered, with its parameters decoded.
type fakeRequest struct {
	Method, Path string
	Params       url.Values
}

type fakePVE struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	node   string
	guests map[int]*fakeGuest
	tasks  map[string]*fakeTask
	nextID int
	seq    int
	// Requests is every request but task polling, in order.
	Requests []fakeRequest
	// TakenOnce makes the next create fail as if another launch took its VMID first.
	TakenOnce bool
	// NoHostKeyLog leaves the host key out of a container's create log, as for a template without sshd.
	NoHostKeyLog bool
	// FailTask makes tasks of this type (such as vzcreate or qmclone) fail.
	FailTask string
	// Extra answers a backend's own requests first, such as the Windows VMs' ISO uploads, and
	// reports whether it did. It runs with mu held.
	Extra func(w http.ResponseWriter, r *http.Request, path string, params url.Values) bool
}

func newFakePVE(t *testing.T) *fakePVE {
	t.Helper()
	f := &fakePVE{t: t, node: "pve", guests: map[int]*fakeGuest{}, tasks: map[string]*fakeTask{}, nextID: 100}
	f.srv = httptest.NewUnstartedServer(http.HandlerFunc(f.serve))
	// The certificate-pinning tests make handshakes fail on purpose.
	f.srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	f.srv.StartTLS()
	t.Cleanup(f.srv.Close)
	saved := proxmoxPoll
	proxmoxPoll = time.Millisecond
	t.Cleanup(func() { proxmoxPoll = saved })
	return f
}

// conn reaches the fake with its certificate pinned, as a user would pin their node's.
func (f *fakePVE) conn() ProxmoxConn {
	sum := sha256.Sum256(f.srv.Certificate().Raw)
	return ProxmoxConn{URL: f.srv.URL, Node: f.node, Token: fakePVEToken, Fingerprint: formatFingerprint(sum[:])}
}

// addTemplate adds a template VM, as a user prepares one from a cloud image.
func (f *fakePVE) addTemplate(vmid int, name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.guests[vmid] = &fakeGuest{Kind: "qemu", VMID: vmid, Template: true, Status: "stopped",
		Config: map[string]string{"name": name, "template": "1", "boot": "order=scsi0;net0", "scsi0": "local-lvm:base-9000-disk-0,size=2G",
			"net0": "virtio=BC:24:11:00:00:01,bridge=vmbr0", "ide2": "local-lvm:vm-9000-cloudinit,media=cdrom"}}
}

func (f *fakePVE) guest(vmid int) *fakeGuest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.guests[vmid]
}

// requests are the requests whose method and path match.
func (f *fakePVE) requests(method, pathPattern string) []fakeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	re := regexp.MustCompile("^" + pathPattern + "$")
	var out []fakeRequest
	for _, r := range f.Requests {
		if r.Method == method && re.MatchString(r.Path) {
			out = append(out, r)
		}
	}
	return out
}

// newHostKey is a fresh ed25519 public key in OpenSSH form.
func newHostKey(t *testing.T) string {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var blob []byte
	put := func(b []byte) {
		blob = binary.BigEndian.AppendUint32(blob, uint32(len(b)))
		blob = append(blob, b...)
	}
	put([]byte("ssh-ed25519"))
	put(pub)
	return "ssh-ed25519 " + base64.StdEncoding.EncodeToString(blob)
}

func (f *fakePVE) startTask(kind, id string, log []string) string {
	f.seq++
	upid := fmt.Sprintf("UPID:%s:%08X:%08X:%08X:%s:%s:rox@pve!rox:", f.node, 1000+f.seq, 2000+f.seq, time.Now().Unix(), kind, id)
	exit := "OK"
	if kind == f.FailTask {
		exit = "command 'failed' failed: exit code 1"
		log = append(log, "TASK ERROR: "+exit)
	} else {
		log = append(log, "TASK OK")
	}
	f.tasks[upid] = &fakeTask{UPID: upid, Exit: exit, Log: log, Polls: 2}
	return upid
}

var fakeGuestPath = regexp.MustCompile(`^/nodes/([^/]+)/(lxc|qemu)/(\d+)(/.*)?$`)

func (f *fakePVE) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "PVEAPIToken="+fakePVEToken {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	_ = r.ParseForm()
	path := strings.TrimPrefix(r.URL.Path, "/api2/json")
	params := r.Form
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.Contains(path, "/tasks/") {
		f.Requests = append(f.Requests, fakeRequest{Method: r.Method, Path: path, Params: params})
	}
	if f.Extra != nil && f.Extra(w, r, path, params) {
		return
	}
	reply := func(data any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}
	fail := func(status int, message string, errs map[string]string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": nil, "message": message + "\n", "errors": errs})
	}
	node := "/nodes/" + f.node
	switch {
	case path == "/version":
		reply(map[string]any{"version": "8.3.0", "release": "8.3", "repoid": "fake"})
		return
	case path == "/nodes":
		reply([]map[string]any{{"node": f.node, "status": "online"}})
		return
	case path == "/cluster/nextid":
		for f.guests[f.nextID] != nil {
			f.nextID++
		}
		reply(strconv.Itoa(f.nextID))
		return
	case strings.HasPrefix(path, node+"/tasks/"):
		rest := strings.TrimPrefix(path, node+"/tasks/")
		upid, what, _ := strings.Cut(rest, "/")
		upid, _ = url.PathUnescape(upid)
		task := f.tasks[upid]
		if task == nil {
			fail(500, "no such task", nil)
			return
		}
		switch what {
		case "status":
			task.polled++
			if task.polled < task.Polls {
				reply(map[string]any{"status": "running", "upid": upid})
				return
			}
			reply(map[string]any{"status": "stopped", "exitstatus": task.Exit, "upid": upid})
		case "log":
			var lines []map[string]any
			for i, l := range task.Log {
				lines = append(lines, map[string]any{"n": i + 1, "t": l})
			}
			reply(lines)
		}
		return
	case path == node+"/lxc" && r.Method == http.MethodPost:
		f.createLXC(params, reply, fail)
		return
	case path == node+"/qemu" && r.Method == http.MethodGet:
		var list []map[string]any
		for _, g := range f.guests {
			if g.Kind == "qemu" {
				list = append(list, map[string]any{"vmid": g.VMID, "name": g.Config["name"], "status": g.Status, "template": map[bool]int{true: 1}[g.Template]})
			}
		}
		reply(list)
		return
	}
	m := fakeGuestPath.FindStringSubmatch(path)
	if m == nil || m[1] != f.node {
		fail(501, "Method '"+r.Method+" "+path+"' not implemented", nil)
		return
	}
	kind, vmid, action := m[2], m[3], m[4]
	id, _ := strconv.Atoi(vmid)
	g := f.guests[id]
	if g == nil || g.Kind != kind {
		fail(500, fmt.Sprintf("Configuration file 'nodes/%s/%s/%s.conf' does not exist", f.node, kind, vmid), nil)
		return
	}
	switch {
	case action == "/config" && r.Method == http.MethodGet:
		cfg := map[string]any{}
		for k, v := range g.Config {
			cfg[k] = v
		}
		reply(cfg)
	case action == "/config" && (r.Method == http.MethodPut || r.Method == http.MethodPost):
		for k := range params {
			if k == "delete" {
				// Proxmox removes the listed settings, such as drives, rather than setting "delete".
				for _, d := range strings.Split(params.Get(k), ",") {
					delete(g.Config, d)
				}
				continue
			}
			g.Config[k] = params.Get(k)
		}
		reply(nil)
	case action == "/status/current":
		reply(map[string]any{"status": g.Status, "vmid": g.VMID, "name": g.Config["name"] + g.Config["hostname"]})
	case action == "/status/start":
		if g.Template {
			fail(500, "you can't start a vm if it's a template", nil)
			return
		}
		g.Status = "running"
		if g.IP == "" {
			g.IP = fmt.Sprintf("10.10.0.%d", 10+g.VMID%200)
		}
		g.AgentUp = kind == "qemu" && strings.Contains(g.Config["agent"], "1")
		reply(f.startTask(map[string]string{"lxc": "vzstart", "qemu": "qmstart"}[kind], vmid, nil))
	case action == "/status/stop" || action == "/status/shutdown":
		g.Status, g.AgentUp = "stopped", false
		reply(f.startTask(map[string]string{"lxc": "vz", "qemu": "qm"}[kind]+strings.TrimPrefix(action, "/status/"), vmid, nil))
	case action == "" && r.Method == http.MethodDelete:
		if g.Status == "running" {
			fail(500, fmt.Sprintf("%s %s is running - destroy failed", map[string]string{"lxc": "CT", "qemu": "VM"}[kind], vmid), nil)
			return
		}
		delete(f.guests, id)
		reply(f.startTask(map[string]string{"lxc": "vzdestroy", "qemu": "qmdestroy"}[kind], vmid, nil))
	case kind == "lxc" && action == "/interfaces":
		ifaces := []map[string]any{{"name": "lo", "inet": "127.0.0.1/8", "hwaddr": "00:00:00:00:00:00"}}
		if g.Status == "running" {
			ifaces = append(ifaces, map[string]any{"name": "eth0", "inet": g.IP + "/24", "inet6": "fe80::1/64", "hwaddr": "BC:24:11:AA:BB:CC"})
		}
		reply(ifaces)
	case kind == "qemu" && action == "/clone" && r.Method == http.MethodPost:
		f.cloneVM(g, params, reply, fail)
	case kind == "qemu" && action == "/resize" && r.Method == http.MethodPut:
		disk := params.Get("disk")
		size := params.Get("size")
		if !strings.HasSuffix(size, "G") || g.Config[disk] == "" {
			fail(400, "Parameter verification failed.", map[string]string{"size": "bad size"})
			return
		}
		g.Config[disk] = regexp.MustCompile(`size=[^,]+`).ReplaceAllString(g.Config[disk], "size="+size)
		reply(f.startTask("resize", vmid, nil))
	case kind == "qemu" && strings.HasPrefix(action, "/agent/"):
		if g.Status != "running" || !g.AgentUp {
			fail(500, "QEMU guest agent is not running", nil)
			return
		}
		switch strings.TrimPrefix(action, "/agent/") {
		case "ping":
			reply(map[string]any{})
		case "network-get-interfaces":
			reply(map[string]any{"result": []map[string]any{
				{"name": "lo", "ip-addresses": []map[string]any{{"ip-address-type": "ipv4", "ip-address": "127.0.0.1", "prefix": 8}}},
				{"name": "docker0", "ip-addresses": []map[string]any{{"ip-address-type": "ipv4", "ip-address": "172.17.0.1", "prefix": 16}}},
				{"name": "eth0", "hardware-address": "bc:24:11:00:00:02", "ip-addresses": []map[string]any{
					{"ip-address-type": "ipv6", "ip-address": "fe80::be24:11ff:fe00:2", "prefix": 64},
					{"ip-address-type": "ipv4", "ip-address": g.IP, "prefix": 24}}},
			}})
		case "file-read":
			if params.Get("file") != "/etc/ssh/ssh_host_ed25519_key.pub" {
				fail(500, "guest-file-open failed: No such file or directory", nil)
				return
			}
			reply(map[string]any{"content": g.HostKey + " root@" + g.Config["name"] + "\n", "bytes-read": 100})
		default:
			fail(501, "agent command not implemented in the fake", nil)
		}
	default:
		fail(501, "Method '"+r.Method+" "+path+"' not implemented", nil)
	}
}

func (f *fakePVE) take(params url.Values, fail func(int, string, map[string]string)) (int, bool) {
	id, err := strconv.Atoi(params.Get("vmid") + params.Get("newid"))
	if err != nil {
		fail(400, "Parameter verification failed.", map[string]string{"vmid": "missing"})
		return 0, false
	}
	if f.guests[id] != nil || f.TakenOnce {
		f.TakenOnce = false
		// Another launch got this id first.
		f.guests[id] = &fakeGuest{Kind: "lxc", VMID: id, Status: "stopped", Config: map[string]string{"hostname": "someone-else"}}
		fail(500, fmt.Sprintf("unable to create CT %d - CT %d already exists on node '%s'", id, id, f.node), nil)
		return 0, false
	}
	return id, true
}

func (f *fakePVE) createLXC(params url.Values, reply func(any), fail func(int, string, map[string]string)) {
	for _, key := range []string{"ostemplate", "hostname", "ssh-public-keys", "rootfs", "net0"} {
		if params.Get(key) == "" {
			fail(400, "Parameter verification failed.", map[string]string{key: "property is missing and it is not optional"})
			return
		}
	}
	id, ok := f.take(params, fail)
	if !ok {
		return
	}
	cfg := map[string]string{}
	for k := range params {
		if k != "vmid" && k != "ostemplate" && k != "ssh-public-keys" && k != "start" {
			cfg[k] = params.Get(k)
		}
	}
	g := &fakeGuest{Kind: "lxc", VMID: id, Config: cfg, Status: "stopped", HostKey: newHostKey(f.t)}
	f.guests[id] = g
	fp, _ := keyFingerprint(g.HostKey)
	log := []string{"  Logical volume \"vm-" + strconv.Itoa(id) + "-disk-0\" created.",
		"extracting archive '/var/lib/vz/template/cache/" + strings.TrimPrefix(params.Get("ostemplate"), "local:vztmpl/") + "'",
		"Total bytes read: 524288000 (500MiB, 100MiB/s)",
		"Detected container architecture: amd64",
		"Creating SSH host key 'ssh_host_rsa_key' - this may take some time ...",
		"done: SHA256:" + strings.Repeat("r", 43) + " root@" + params.Get("hostname")}
	if !f.NoHostKeyLog {
		log = append(log, "Creating SSH host key 'ssh_host_ed25519_key' - this may take some time ...",
			"done: "+fp+" root@"+params.Get("hostname"))
	}
	reply(f.startTask("vzcreate", strconv.Itoa(id), log))
}

func (f *fakePVE) cloneVM(src *fakeGuest, params url.Values, reply func(any), fail func(int, string, map[string]string)) {
	if !src.Template && params.Get("full") != "1" {
		fail(500, "Linked clone feature is not supported for drive 'scsi0' (not a template)", nil)
		return
	}
	id, ok := f.take(params, fail)
	if !ok {
		return
	}
	cfg := map[string]string{}
	for k, v := range src.Config {
		if k != "template" {
			cfg[k] = strings.ReplaceAll(strings.ReplaceAll(v, "base-", "vm-"), fmt.Sprintf("-%d-", src.VMID), fmt.Sprintf("-%d-", id))
		}
	}
	cfg["name"] = params.Get("name")
	cfg["description"] = params.Get("description")
	f.guests[id] = &fakeGuest{Kind: "qemu", VMID: id, Config: cfg, Status: "stopped", HostKey: newHostKey(f.t)}
	reply(f.startTask("qmclone", strconv.Itoa(src.VMID), []string{"create full clone of drive scsi0 (local-lvm:base-9000-disk-0)"}))
}
