package rux

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func ipNet(t *testing.T, cidr string) *net.IPNet {
	t.Helper()
	ip, n, err := net.ParseCIDR(cidr)
	if err != nil {
		t.Fatal(err)
	}
	n.IP = ip
	return n
}

// fakeHost makes this host's interfaces those given (name -> CIDRs with the host's address)
// and com.apple.vmnet.plist pin addr/mask, for the rest of the test.
func fakeHost(t *testing.T, ifs map[string][]string, pinAddr, pinMask string) {
	t.Helper()
	oldAddrs, oldPrefs := hostAddrs, vmnetPrefs
	t.Cleanup(func() { hostAddrs, vmnetPrefs = oldAddrs, oldPrefs })
	hostAddrs = func() (map[string][]net.Addr, error) {
		out := map[string][]net.Addr{}
		for name, cidrs := range ifs {
			for _, c := range cidrs {
				out[name] = append(out[name], ipNet(t, c))
			}
		}
		return out, nil
	}
	vmnetPrefs = func() (string, string) { return pinAddr, pinMask }
}

// friday is the host from the bug: Apple container on 192.168.64.0/24 (bridge100) and
// Tart's NAT on 192.168.65.0/24 (bridge101).
var friday = map[string][]string{
	"lo0":       {"127.0.0.1/8"},
	"en0":       {"10.0.1.20/24", "fe80::1/64"},
	"bridge0":   {"169.254.10.1/16", "192.168.2.1/24"}, // Thunderbolt bridge: other machines
	"bridge100": {"192.168.64.1/24", "fe80::2/64"},
	"bridge101": {"192.168.65.1/24"},
	"utun3":     {"100.101.102.103/32"},
}

func autoServer(t *testing.T, auto, fixed bool) *server {
	t.Helper()
	s := &server{advertise: "192.168.64.1:7701", nets: &guestNetState{auto: auto, fixedAddr: fixed},
		models: &modelCache{models: fallbackModels, at: time.Now()}}
	cidrs := defaultGuestCIDRs("192.168.64.0/24", s.nets)
	if !auto {
		cidrs = "192.168.64.0/24"
	}
	for _, c := range strings.Split(cidrs, ",") {
		_, n, _ := net.ParseCIDR(c)
		s.guestNets = append(s.guestNets, n)
	}
	return s
}

func TestVmnetBridges(t *testing.T) {
	fakeHost(t, friday, "", "")
	var got []string
	for _, n := range vmnetBridges() {
		got = append(got, n.String())
	}
	if want := "192.168.64.1/24 192.168.65.1/24"; strings.Join(got, " ") != want {
		t.Fatalf("vmnetBridges = %v, want %s", got, want)
	}
}

func TestAdvertiseForPerRuntime(t *testing.T) {
	fakeHost(t, friday, "", "")
	s := autoServer(t, true, false)
	for runtime, want := range map[string]string{
		"container": "192.168.64.1:7701",
		"macos":     "192.168.65.1:7701", // the bridge that isn't Apple container's
		"linux":     "192.168.65.1:7701",
	} {
		if got := s.advertiseFor(runtime); got != want {
			t.Errorf("advertiseFor(%s) = %s, want %s", runtime, got, want)
		}
	}

	// --advertise: every local runtime uses it.
	s = autoServer(t, true, true)
	if got := s.advertiseFor("macos"); got != "192.168.64.1:7701" {
		t.Errorf("with --advertise, advertiseFor(macos) = %s", got)
	}

	// Before the first VM there's no Tart bridge: fall back (the runner uses its gateway).
	fakeHost(t, map[string][]string{"en0": {"10.0.1.20/24"}, "bridge100": {"192.168.64.1/24"}}, "", "")
	s = autoServer(t, true, false)
	if got := s.advertiseFor("macos"); got != "192.168.64.1:7701" {
		t.Errorf("without a Tart bridge, advertiseFor(macos) = %s", got)
	}

	// A host without Apple container: Tart is on 192.168.64.0/24 itself.
	fakeHost(t, map[string][]string{"bridge100": {"192.168.64.1/24"}}, "", "")
	s = &server{advertise: "127.0.0.1:7701", nets: &guestNetState{auto: true}}
	if got := s.advertiseFor("linux"); got != "192.168.64.1:7701" {
		t.Errorf("Tart-only host: advertiseFor(linux) = %s", got)
	}

	// The plist pins vmnet's network.
	fakeHost(t, map[string][]string{}, "192.168.70.1", "255.255.255.0")
	s = autoServer(t, true, false)
	if got := s.advertiseFor("macos"); got != "192.168.70.1:7701" {
		t.Errorf("pinned: advertiseFor(macos) = %s", got)
	}
}

func TestDefaultGuestCIDRs(t *testing.T) {
	fakeHost(t, nil, "192.168.70.1", "255.255.255.0")
	g := &guestNetState{}
	if got := defaultGuestCIDRs("192.168.64.0/24", g); got != "192.168.64.0/24,192.168.70.0/24" {
		t.Errorf("defaultGuestCIDRs = %q", got)
	}
	if g.container == nil || g.container.String() != "192.168.64.0/24" {
		t.Errorf("container subnet = %v", g.container)
	}
	fakeHost(t, nil, "", "")
	if got := defaultGuestCIDRs("", &guestNetState{}); got != "" {
		t.Errorf("no container, no pin: %q", got)
	}
}

func TestGuestAllowedTartPeers(t *testing.T) {
	fakeHost(t, friday, "", "")
	s := autoServer(t, true, false)
	for ip, want := range map[string]bool{
		"127.0.0.1":     true,
		"192.168.64.5":  true,  // Apple container
		"192.168.65.12": true,  // the Tart guest from the bug
		"192.168.2.7":   false, // Thunderbolt bridge peer
		"10.0.1.30":     false, // LAN
		"8.8.8.8":       false,
	} {
		if got := s.guestAllowed(net.ParseIP(ip)); got != want {
			t.Errorf("guestAllowed(%s) = %v, want %v", ip, got, want)
		}
	}
	// --guest-cidrs replaces the defaults, vmnet bridges included.
	s = autoServer(t, false, false)
	if s.guestAllowed(net.ParseIP("192.168.65.12")) {
		t.Error("with --guest-cidrs, a vmnet peer outside it was allowed")
	}
	if (&server{}).guestAllowed(net.ParseIP("192.168.65.12")) {
		t.Error("a server without nets allowed a vmnet peer")
	}
}

// runSrv runs the runner command's $srv setup in bash with only the given fake commands
// (and awk) on PATH, and returns $srv.
func runSrv(t *testing.T, setup string, fakes map[string]string) string {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	awk, err := exec.LookPath("awk")
	if err != nil {
		t.Skip("no awk")
	}
	dir := t.TempDir()
	if err := os.Symlink(awk, filepath.Join(dir, "awk")); err != nil {
		t.Fatal(err)
	}
	for name, out := range fakes {
		script := "#!" + bash + "\nprintf '%s\\n' " + shQuote(out) + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(bash, "-c", "set -e; "+setup+`printf %s "$srv"`)
	cmd.Env = []string{"PATH=" + dir}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return string(out)
}

func TestRunnerCommandDialsGateway(t *testing.T) {
	fakeHost(t, map[string][]string{}, "", "")
	s := autoServer(t, true, false)
	m := &threadMeta{ID: "t1", Token: "tok", Model: "claude-opus-5-5"}

	cmd := s.runnerCommand(m, "macos")
	for _, want := range []string{`curl -fsSL "http://$srv/dl/rux-runner`, `--server "ws://$srv/runner"`, "route -n get default", "ip -4 route show default"} {
		if !strings.Contains(cmd, want) {
			t.Errorf("macos runner command lacks %q:\n%s", want, cmd)
		}
	}
	if c := s.runnerCommand(m, "container"); strings.Contains(c, "route") || !strings.Contains(c, "srv='192.168.64.1:7701'; ") {
		t.Errorf("container runner command should use the fixed address:\n%s", c)
	}
	if c := autoServer(t, true, true).runnerCommand(m, "linux"); strings.Contains(c, "route") {
		t.Errorf("with --advertise the runner shouldn't look up its gateway:\n%s", c)
	}

	setup := s.runnerServerVar("macos")
	linuxIP := "default via 192.168.65.1 dev enp0s1 proto dhcp src 192.168.65.12 metric 100"
	macRoute := "   route to: default\ndestination: default\n       mask: default\n    gateway: 192.168.65.1\n  interface: en0"
	for name, c := range map[string]struct {
		fakes map[string]string
		want  string
	}{
		"linux guest": {map[string]string{"ip": linuxIP}, "192.168.65.1:7701"},
		"macos guest": {map[string]string{"route": macRoute}, "192.168.65.1:7701"},
		"no route":    {map[string]string{"ip": "", "route": ""}, "192.168.64.1:7701"},
		"no tools":    {nil, "192.168.64.1:7701"},
	} {
		if got := runSrv(t, setup, c.fakes); got != c.want {
			t.Errorf("%s: srv = %q, want %q", name, got, c.want)
		}
	}
}

func TestGuestNetHint(t *testing.T) {
	fakeHost(t, friday, "", "")
	dir := t.TempDir()
	rox := filepath.Join(dir, "rox")
	os.WriteFile(rox, []byte("#!/bin/sh\necho '{\"address\":\"192.168.65.12\"}'\n"), 0o755)

	s := autoServer(t, true, false)
	s.roxBin = rox
	if got := s.guestNetHint("macos", "rv-g"); got != "the guest was told to reach its default gateway on port 7701 (else 192.168.65.1:7701); its address is 192.168.65.12" {
		t.Errorf("hint = %q", got)
	}
	s = autoServer(t, false, true)
	s.roxBin = rox
	if got := s.guestNetHint("macos", "rv-g"); !strings.Contains(got, "reach 192.168.64.1:7701; its address is 192.168.65.12, which the runner listener refuses") {
		t.Errorf("hint = %q", got)
	}
}

func TestGuestRuntime(t *testing.T) {
	for _, c := range []struct{ runtime, kind, want string }{
		{"linux", "", "linux"},
		{"", "macos", "macos"},
		{"", "container:docker", "container"},
		{"", "", "container"},
		{"fly", "x", "fly"},
	} {
		m := threadMeta{Runtime: c.runtime, GuestKind: c.kind}
		if got := guestRuntime(&m); got != c.want {
			t.Errorf("guestRuntime(%q, %q) = %s, want %s", c.runtime, c.kind, got, c.want)
		}
	}
}
