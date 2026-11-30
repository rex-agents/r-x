package rux

import (
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// How local guests reach the runner listener.
//
// Apple container's guests sit on its default network, whose gateway and subnet rux reads
// with `container network inspect default`. Tart's VMs (the linux and macos runtimes) sit
// on macOS's vmnet shared (NAT) network instead: a different subnet, which macOS picks when
// the first VM starts (192.168.64.0/24 normally, the next free /24 when Apple container
// already holds that one) unless com.apple.vmnet.plist pins it.
//
// So rux doesn't have to know a Tart guest's network in advance:
//   - the runner command dials the guest's own default gateway, which on a NAT network is
//     always this host, falling back to the address advertiseFor works out;
//   - the runner listener accepts peers on any of this host's vmnet bridges (bridge100 and
//     up, which only exist while VMs run), and on the vmnet subnet the plist pins, if any.
//
// --advertise and --guest-cidrs turn all of this off and are used as given.

// tartRuntime reports whether a runtime's guests are Tart VMs on vmnet's NAT network.
func tartRuntime(r string) bool { return r == "linux" || r == "macos" }

// hostAddrs lists this host's interfaces and their addresses; tests replace it.
var hostAddrs = func() (map[string][]net.Addr, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := map[string][]net.Addr{}
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 {
			continue
		}
		if addrs, err := ifc.Addrs(); err == nil {
			out[ifc.Name] = addrs
		}
	}
	return out, nil
}

const vmnetPlist = "/Library/Preferences/SystemConfiguration/com.apple.vmnet.plist"

// vmnetPrefs reads the vmnet shared network's address and mask from com.apple.vmnet.plist,
// or "" for each when the plist doesn't set them (the usual case); tests replace it.
var vmnetPrefs = func() (addr, mask string) {
	read := func(key string) string {
		out, err := exec.Command("plutil", "-extract", key, "raw", "-o", "-", vmnetPlist).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	return read("Shared_Net_Address"), read("Shared_Net_Mask")
}

// vmnetBridgeRe matches the bridges vmnet makes for VMs. bridge0 is the Thunderbolt
// bridge, whose peers are other machines, so it never counts.
var vmnetBridgeRe = regexp.MustCompile(`^bridge([0-9]+)$`)

// vmnetBridges is the host's address on each vmnet bridge, with the bridge's mask, sorted
// by bridge name.
func vmnetBridges() []*net.IPNet {
	ifs, err := hostAddrs()
	if err != nil {
		return nil
	}
	var names []string
	for name := range ifs {
		if m := vmnetBridgeRe.FindStringSubmatch(name); m != nil {
			if n, _ := strconv.Atoi(m[1]); n >= 100 {
				names = append(names, name)
			}
		}
	}
	sort.Strings(names)
	var out []*net.IPNet
	for _, name := range names {
		for _, a := range ifs[name] {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil || !ipn.IP.IsPrivate() {
				continue
			}
			out = append(out, &net.IPNet{IP: ipn.IP.To4(), Mask: ipn.Mask})
		}
	}
	return out
}

// vmnetPinned is the vmnet subnet com.apple.vmnet.plist pins, as the host's address with
// the network's mask, or nil.
func vmnetPinned() *net.IPNet {
	addr, mask := vmnetPrefs()
	ip := net.ParseIP(addr).To4()
	m := net.ParseIP(mask).To4()
	if ip == nil || m == nil {
		return nil
	}
	return &net.IPNet{IP: ip, Mask: net.IPMask(m)}
}

// guestNetState is what rux knows about the networks local guests are on.
type guestNetState struct {
	auto      bool       // no --guest-cidrs: accept vmnet bridges' peers too
	fixedAddr bool       // --advertise given: every local runtime dials it
	container *net.IPNet // Apple container's subnet, which isn't a Tart network

	mu      sync.Mutex
	checked time.Time
	bridges []*net.IPNet
}

// vmnetNets is the host's vmnet bridges, cached for a few seconds: the allowlist checks it
// for every refused peer, and bridges come and go with VMs.
func (g *guestNetState) vmnetNets() []*net.IPNet {
	g.mu.Lock()
	defer g.mu.Unlock()
	if time.Since(g.checked) > 5*time.Second {
		g.bridges, g.checked = vmnetBridges(), time.Now()
	}
	return g.bridges
}

// tartAddr is the host's address on the Tart network, or "": the subnet the plist pins, else
// the first vmnet bridge that isn't Apple container's network.
func (g *guestNetState) tartAddr() string {
	if p := vmnetPinned(); p != nil {
		return p.IP.String()
	}
	for _, n := range g.vmnetNets() {
		if g.container != nil && g.container.Contains(n.IP) {
			continue
		}
		return n.IP.String()
	}
	return ""
}

// allowedVmnet reports whether ip is a peer on one of this host's vmnet networks.
func (g *guestNetState) allowedVmnet(ip net.IP) bool {
	if g == nil || !g.auto || ip == nil {
		return false
	}
	for _, n := range g.vmnetNets() {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// runnerServerVar is the shell that sets $srv, the host:port a guest of runtime dials.
// Tart guests try their default gateway first (ip on Linux, route on macOS).
func (s *server) runnerServerVar(runtime string) string {
	addr := s.advertiseFor(runtime)
	set := "srv=" + shQuote(addr) + "; "
	if !tartRuntime(runtime) || s.nets == nil || s.nets.fixedAddr {
		return set
	}
	_, port, _ := net.SplitHostPort(addr)
	return set +
		`gw=$(ip -4 route show default 2>/dev/null | awk '/^default/{print $3; exit}'); ` +
		`[ -n "$gw" ] || gw=$(route -n get default 2>/dev/null | awk '/gateway:/{print $2; exit}'); ` +
		`[ -z "$gw" ] || srv="$gw:` + port + `"; `
}

// guestNetHint describes, for an error, where a guest of runtime was told to connect and
// what network it's on.
func (s *server) guestNetHint(runtime, guest string) string {
	addr := s.advertiseFor(runtime)
	told := addr
	if tartRuntime(runtime) && s.nets != nil && !s.nets.fixedAddr {
		_, port, _ := net.SplitHostPort(addr)
		told = fmt.Sprintf("its default gateway on port %s (else %s)", port, addr)
	}
	hint := "the guest was told to reach " + told
	if guest == "" || s.roxBin == "" {
		return hint
	}
	var rec struct {
		Address string `json:"address"`
	}
	if runJSON(10*time.Second, &rec, s.roxBin, "inspect", guest, "--json") != nil || rec.Address == "" {
		return hint
	}
	hint += "; its address is " + rec.Address
	if ip := net.ParseIP(rec.Address); ip != nil && !s.guestAllowed(ip) {
		hint += ", which the runner listener refuses (see --guest-cidrs)"
	}
	return hint
}

// guestRuntime is the rox backend a thread's guest runs on: the runtime it was started
// with, else (for an existing guest it shares) the backend in its kind, else container.
func guestRuntime(m *threadMeta) string {
	if m.Runtime != "" {
		return m.Runtime
	}
	if k, _, _ := strings.Cut(m.GuestKind, ":"); k != "" {
		return k
	}
	return "container"
}

// defaultGuestCIDRs is the runner listener's allowlist without --guest-cidrs: Apple
// container's subnet, and the vmnet subnet com.apple.vmnet.plist pins, if any. It notes
// the container subnet in g, so tartAddr can skip its bridge. Tart's unpinned networks are
// checked as peers connect (allowedVmnet), since their bridges only exist while VMs run.
func defaultGuestCIDRs(containerSubnet string, g *guestNetState) string {
	var out []string
	if _, n, err := net.ParseCIDR(containerSubnet); err == nil {
		g.container = n
		out = append(out, n.String())
	}
	if p := vmnetPinned(); p != nil {
		out = append(out, (&net.IPNet{IP: p.IP.Mask(p.Mask), Mask: p.Mask}).String())
	}
	return strings.Join(out, ",")
}
