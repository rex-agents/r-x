package rox

// Reading a Proxmox VE node's state for rux's pack view and monitor: the node's CPU, memory, disks
// and uptime, the storage guests go on, and its guests. rux polls it from every authority whose
// rox config has a proxmox section (internal/rux/nodes.go); this file only reads.

import (
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ProxmoxTarget is a Proxmox node this machine's rox config points at.
type ProxmoxTarget struct {
	Conn ProxmoxConn
	// Storage is where guests' disks go (proxmox.storage).
	Storage string
	// Backends are the rox backends configured to run guests there, with their template set:
	// proxmox, proxmox-vm (and the Windows VM backend's name, if configured).
	Backends []string
}

// ProxmoxTargets reads the Proxmox nodes the rox config (configPath, or the default) points at:
// one per distinct URL and node, which the proxmox and proxmox-vm sections usually share. It
// returns none, and no error, when the config has no proxmox section.
func ProxmoxTargets(configPath string) ([]ProxmoxTarget, error) {
	config, err := LoadConfig(configPath)
	if err != nil {
		return nil, err
	}
	if _, ok := config.Data["proxmox"]; !ok {
		return nil, nil
	}
	names := make([]string, 0, len(proxmoxBackends))
	for name := range proxmoxBackends {
		names = append(names, name)
	}
	sort.Strings(names)
	var out []ProxmoxTarget
	var firstErr error
	for _, backend := range names {
		section, err := proxmoxSection(config, backend)
		if err != nil {
			firstErr = cmpErr(firstErr, err)
			continue
		}
		p, err := proxmoxSettings(section, config.Path)
		if err != nil {
			firstErr = cmpErr(firstErr, err)
			continue
		}
		ready := backend == "proxmox" && p.Template != "" || backend != "proxmox" && p.VMTemplate != ""
		if backend != "proxmox" && backend != "proxmox-vm" {
			_, has := config.Data[backend]
			ready = has
		}
		i := -1
		for j := range out {
			if sameProxmoxNode(out[j].Conn, p.ProxmoxConn) {
				i = j
			}
		}
		if i < 0 {
			out = append(out, ProxmoxTarget{Conn: p.ProxmoxConn, Storage: p.Storage})
			i = len(out) - 1
		}
		if ready {
			out[i].Backends = append(out[i].Backends, backend)
		}
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

func sameProxmoxNode(a, b ProxmoxConn) bool {
	return a.Node == b.Node && ProxmoxHost(a.URL) == ProxmoxHost(b.URL)
}

// ProxmoxHost is the host:port of a node's API URL, lowercased, with Proxmox's default port 8006
// when the URL has none; "" for a URL that doesn't parse.
func ProxmoxHost(raw string) string {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil || u.Host == "" {
		return ""
	}
	host := strings.ToLower(u.Host)
	if u.Port() == "" {
		host += ":8006"
	}
	return host
}

// ProxmoxNodeState is what one read of a node found. A field the token can't read is left
// zero, and Missing says what and which privilege it needs; Err is set only when the node
// couldn't be read at all (unreachable, the token refused, a TLS mismatch).
type ProxmoxNodeState struct {
	// Fingerprint is the SHA-256 of the certificate the node presented, AB:CD:…, whether or not
	// the config pins it: the node's identity, the same from every machine that reaches it.
	Fingerprint string
	Version     string // Proxmox VE release, such as 8.3.0
	Status      *ProxmoxNodeStatus
	Storage     *ProxmoxStorageStatus
	Guests      []ProxmoxGuestStat
	// Missing lists what the token couldn't read, as "node status (Sys.Audit on /nodes/pve)".
	Missing []string
	Err     error
}

// ProxmoxNodeStatus is GET /nodes/NODE/status.
type ProxmoxNodeStatus struct {
	CPU        float64 // the whole node's CPU use, 0 to 1
	CPUs       int     // logical CPUs
	Cores      int     // physical cores per socket × sockets
	Model      string
	Load       [3]float64
	Mem        uint64
	MemUsed    uint64
	Swap       uint64
	SwapUsed   uint64
	RootFS     uint64
	RootFSUsed uint64
	Uptime     int64  // seconds
	PVEVersion string // pve-manager/8.3.0/…
	Kernel     string
}

// ProxmoxStorageStatus is GET /nodes/NODE/storage/STORAGE/status.
type ProxmoxStorageStatus struct {
	Name   string
	Type   string // lvmthin, zfspool, dir, …
	Total  uint64
	Used   uint64
	Avail  uint64
	Active bool
}

// ProxmoxGuestStat is one container or VM in /nodes/NODE/lxc or /qemu. Templates are left out.
type ProxmoxGuestStat struct {
	VMID    int
	Name    string
	Type    string // lxc or qemu
	Status  string // running, stopped, paused
	CPU     float64
	CPUs    int
	Mem     int64
	MaxMem  int64
	Disk    int64
	MaxDisk int64
	Uptime  int64
	Tags    []string
	// Rox says rox made it: it has rox's tag.
	Rox bool
}

// ProbeProxmoxNode reads the node's status, its guest storage's and its guests, each request
// within timeout. It never fails outright: what went wrong is in the state's Err or Missing.
func ProbeProxmoxNode(t ProxmoxTarget, timeout time.Duration) (st ProxmoxNodeState) {
	c, err := newProxmoxClient(t.Conn)
	if err != nil {
		st.Err = err
		return st
	}
	c.http.Timeout = timeout
	var peer struct {
		sync.Mutex
		fp string
	}
	// Note the certificate the node presents, pinned or not: it identifies the node to rux.
	if tr, ok := c.http.Transport.(*http.Transport); ok && tr.TLSClientConfig != nil {
		cfg := tr.TLSClientConfig
		cfg.VerifyConnection = func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) > 0 {
				sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
				peer.Lock()
				peer.fp = formatFingerprint(sum[:])
				peer.Unlock()
			}
			return nil
		}
	}
	defer c.http.CloseIdleConnections() // a probe's client isn't reused
	fingerprint := func() string { peer.Lock(); defer peer.Unlock(); return peer.fp }
	defer func() { st.Fingerprint = fingerprint() }()
	node := url.PathEscape(c.node)

	// The node's status needs Sys.Audit on /nodes/NODE; /version any valid token may read, so it
	// tells an unreachable node or a refused token from a missing privilege.
	var raw nodeStatusJSON
	err = c.get("/nodes/"+node+"/status", nil, &raw)
	switch {
	case err == nil:
		s := raw.status()
		st.Status = &s
		st.Version = pveVersion(s.PVEVersion)
	case proxmoxForbidden(err):
		st.Missing = append(st.Missing, "node status (Sys.Audit on /nodes/"+c.node+")")
	default:
		st.Err = err
		return st
	}
	if st.Version == "" {
		if v, err := c.version(); err == nil {
			st.Version = v
		}
	}
	if t.Storage != "" {
		var s storageStatusJSON
		err := c.get("/nodes/"+node+"/storage/"+url.PathEscape(t.Storage)+"/status", nil, &s)
		switch {
		case err == nil:
			st.Storage = &ProxmoxStorageStatus{Name: t.Storage, Type: s.Type, Total: uint64(s.Total), Used: uint64(s.Used), Avail: uint64(s.Avail), Active: s.Active == 1}
		case proxmoxForbidden(err):
			st.Missing = append(st.Missing, "storage "+t.Storage+" (Datastore.Audit on /storage/"+t.Storage+")")
		default:
			st.Missing = append(st.Missing, "storage "+t.Storage+": "+err.Error())
		}
	}
	// The guest lists only hold the guests the token has VM.Audit on; Proxmox leaves the rest out.
	for _, kind := range []string{"lxc", "qemu"} {
		var list []guestJSON
		err := c.get("/nodes/"+node+"/"+kind, nil, &list)
		if err != nil {
			if proxmoxForbidden(err) {
				st.Missing = append(st.Missing, kind+" guests (VM.Audit)")
			} else {
				st.Missing = append(st.Missing, kind+" guests: "+err.Error())
			}
			continue
		}
		for _, g := range list {
			if g.Template == 1 {
				continue
			}
			st.Guests = append(st.Guests, g.stat(kind))
		}
	}
	sort.Slice(st.Guests, func(i, j int) bool { return st.Guests[i].VMID < st.Guests[j].VMID })
	return st
}

// proxmoxForbidden reports whether the API refused a request for a missing privilege. Proxmox
// answers that with 403 "Permission check failed (/nodes/pve, Sys.Audit)".
func proxmoxForbidden(err error) bool {
	var pe *ProxmoxError
	return errors.As(err, &pe) && pe.Status == 403
}

// pveVersion is the release in pveversion's "pve-manager/8.3.0/c1689ccb1065a83b".
func pveVersion(s string) string {
	parts := strings.Split(s, "/")
	if len(parts) >= 2 {
		return parts[1]
	}
	return ""
}

// flexNum reads a number Proxmox sends as a number or a string (it varies by endpoint and release).
type flexNum float64

func (n *flexNum) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*n = 0
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fmt.Errorf("expected a number, not %s", b)
	}
	*n = flexNum(f)
	return nil
}

type nodeStatusJSON struct {
	CPU     flexNum   `json:"cpu"`
	LoadAvg []flexNum `json:"loadavg"`
	CPUInfo struct {
		CPUs    flexNum `json:"cpus"`
		Cores   flexNum `json:"cores"`
		Sockets flexNum `json:"sockets"`
		Model   string  `json:"model"`
	} `json:"cpuinfo"`
	Memory struct {
		Total flexNum `json:"total"`
		Used  flexNum `json:"used"`
	} `json:"memory"`
	Swap struct {
		Total flexNum `json:"total"`
		Used  flexNum `json:"used"`
	} `json:"swap"`
	RootFS struct {
		Total flexNum `json:"total"`
		Used  flexNum `json:"used"`
	} `json:"rootfs"`
	Uptime     flexNum `json:"uptime"`
	PVEVersion string  `json:"pveversion"`
	KVersion   string  `json:"kversion"`
}

func (r nodeStatusJSON) status() ProxmoxNodeStatus {
	s := ProxmoxNodeStatus{CPU: float64(r.CPU), CPUs: int(r.CPUInfo.CPUs), Cores: int(r.CPUInfo.Cores) * max(int(r.CPUInfo.Sockets), 1),
		Model: r.CPUInfo.Model, Mem: uint64(r.Memory.Total), MemUsed: uint64(r.Memory.Used), Swap: uint64(r.Swap.Total), SwapUsed: uint64(r.Swap.Used),
		RootFS: uint64(r.RootFS.Total), RootFSUsed: uint64(r.RootFS.Used), Uptime: int64(r.Uptime), PVEVersion: r.PVEVersion, Kernel: r.KVersion}
	for i := 0; i < len(r.LoadAvg) && i < 3; i++ {
		s.Load[i] = float64(r.LoadAvg[i])
	}
	return s
}

type storageStatusJSON struct {
	Type   string  `json:"type"`
	Total  flexNum `json:"total"`
	Used   flexNum `json:"used"`
	Avail  flexNum `json:"avail"`
	Active flexNum `json:"active"`
}

type guestJSON struct {
	VMID     flexNum `json:"vmid"`
	Name     string  `json:"name"`
	Status   string  `json:"status"`
	CPU      flexNum `json:"cpu"`
	CPUs     flexNum `json:"cpus"`
	Mem      flexNum `json:"mem"`
	MaxMem   flexNum `json:"maxmem"`
	Disk     flexNum `json:"disk"`
	MaxDisk  flexNum `json:"maxdisk"`
	Uptime   flexNum `json:"uptime"`
	Tags     string  `json:"tags"`
	Template flexNum `json:"template"`
}

func (g guestJSON) stat(kind string) ProxmoxGuestStat {
	s := ProxmoxGuestStat{VMID: int(g.VMID), Name: g.Name, Type: kind, Status: g.Status, CPU: float64(g.CPU), CPUs: int(g.CPUs),
		Mem: int64(g.Mem), MaxMem: int64(g.MaxMem), Disk: int64(g.Disk), MaxDisk: int64(g.MaxDisk), Uptime: int64(g.Uptime)}
	// Proxmox joins tags with ";" (older releases also accept "," and spaces).
	for _, tag := range strings.FieldsFunc(g.Tags, func(r rune) bool { return r == ';' || r == ',' || r == ' ' }) {
		s.Tags = append(s.Tags, tag)
		if tag == proxmoxTag {
			s.Rox = true
		}
	}
	return s
}
