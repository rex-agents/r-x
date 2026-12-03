package rux

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rox"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

func TestParseZone(t *testing.T) {
	for _, tc := range []struct {
		in   []string
		want []string
	}{
		{nil, nil},
		{[]string{" "}, nil},
		{[]string{"fly", "MacOS", "fly"}, []string{"macos", "fly"}},
		{[]string{"railway,container:docker"}, []string{"container:docker", "railway"}},
		{[]string{"container:container"}, []string{"container:apple"}},
		{[]string{"container:podman", "container", "linux"}, []string{"container", "linux"}}, // container covers every engine
	} {
		got, err := parseZone(tc.in)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("parseZone(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []string{"windows", "container:lxc", "tart", "fly:docker"} {
		if _, err := parseZone([]string{bad}); err == nil || !strings.Contains(err.Error(), "unknown guest type") || !strings.Contains(err.Error(), "container:podman") {
			t.Errorf("parseZone(%q): %v", bad, err)
		}
	}
}

// The zone's kinds must be the runtimes and engines rox really has.
func TestZoneKindsMatchRox(t *testing.T) {
	for _, b := range rox.Backends {
		if !runtimes[b] {
			t.Errorf("rox backend %s isn't a rux runtime", b)
		}
	}
	if len(runtimes) != len(rox.Backends) {
		t.Errorf("runtimes %v, rox has %v", runtimes, rox.Backends)
	}
	var engines []string
	for _, e := range zoneEngines {
		engines = append(engines, e.rox)
	}
	if !slices.Equal(engines, rox.Engines) {
		t.Errorf("zone engines %v, rox has %v", engines, rox.Engines)
	}
	for _, b := range rox.Backends {
		if b == "container" {
			continue
		}
		if !slices.Contains(guestKinds, b) {
			t.Errorf("guestKinds lacks %s", b)
		}
	}
}

func TestZoneAllows(t *testing.T) {
	if !zoneAllows(nil, "macos") || !zoneAllows(nil, "container") {
		t.Error("an empty zone allows everything")
	}
	z := []string{"container:docker", "fly"}
	for kind, want := range map[string]bool{"container:docker": true, "fly": true, "container:apple": false, "macos": false, "container": false} {
		if zoneAllows(z, kind) != want {
			t.Errorf("zone %v allows %s: want %v", z, kind, want)
		}
	}
	// A container on an engine rox didn't name is only allowed when every engine is.
	if !zoneAllows([]string{"container"}, "container") || !zoneAllows([]string{"container:apple", "container:docker", "container:podman"}, "container") {
		t.Error("all engines should allow an unknown one")
	}
	if guestKind("container", "container") != "container:apple" || guestKind("container", "podman") != "container:podman" ||
		guestKind("container", "") != "container" || guestKind("macos", "") != "macos" {
		t.Error("guestKind")
	}
}

func TestIntersectZones(t *testing.T) {
	if z, ok := intersectZones(nil, nil); !ok || z != nil {
		t.Errorf("none: %v %v", z, ok)
	}
	if z, ok := intersectZones([]string{"fly"}, nil); !ok || !slices.Equal(z, []string{"fly"}) {
		t.Errorf("one side: %v %v", z, ok)
	}
	if z, ok := intersectZones([]string{"container", "fly"}, []string{"container:docker", "macos"}); !ok || !slices.Equal(z, []string{"container:docker"}) {
		t.Errorf("overlap: %v %v", z, ok)
	}
	if z, ok := intersectZones([]string{"container", "macos"}, []string{"linux", "macos", "container"}); !ok || !slices.Equal(z, []string{"container", "macos"}) {
		t.Errorf("wildcards: %v %v", z, ok)
	}
	if _, ok := intersectZones([]string{"fly"}, []string{"railway"}); ok {
		t.Error("disjoint zones should fail")
	}
	// A request's zone only narrows this authority's: an unzoned project doesn't become host.
	if z, ok := intersectZones(nil, []string{"host"}); ok {
		t.Errorf("unzoned with a host-only request: %v", z)
	}
	if z, ok := intersectZones(nil, []string{"container", "host"}); !ok || !slices.Equal(z, []string{"container"}) {
		t.Errorf("unzoned with host and container: %v %v", z, ok)
	}
	if z, ok := intersectZones(nil, []string{"fly"}); !ok || !slices.Equal(z, []string{"fly"}) {
		t.Errorf("unzoned with fly: %v %v", z, ok)
	}
}

func TestHostIsOptIn(t *testing.T) {
	if zoneAllows(nil, "host") || zoneAllows([]string{"container", "macos"}, "host") {
		t.Error("host must be off unless a zone lists it")
	}
	if !zoneAllows([]string{"fly", "host"}, "host") {
		t.Error("a zone that lists host allows it")
	}
	if z, _ := parseZone([]string{"HOST", "linux"}); !slices.Equal(z, []string{"linux", "host"}) {
		t.Errorf("parse host: %v", z)
	}
}

func TestPickRuntime(t *testing.T) {
	host := map[string]string{"apple": "container", "docker": "docker"}[hostEngine()]
	all := slices.Clone(allKinds)
	for _, tc := range []struct {
		name       string
		zone, caps []string
		want       string
		local      bool
		out        placement
		err        string
	}{
		// Unzoned: today's behaviour, rox's own engine unless one is named, and no host.
		{"unzoned default", nil, nil, "", false, placement{rt: "container"}, ""},
		{"unzoned macos", nil, nil, "macos", false, placement{rt: "macos"}, ""},
		{"unzoned podman", nil, nil, "container:podman", false, placement{rt: "container", engine: "podman"}, ""},
		{"unzoned apple", nil, nil, "container:apple", false, placement{rt: "container", engine: "container"}, ""},
		{"unzoned host", nil, nil, "", true, placement{}, "can't run unsandboxed on the host; add host to its zone"},
		{"bad engine", nil, nil, "container:lxc", false, placement{}, "unknown container engine"},
		{"bad runtime", nil, nil, "windows", false, placement{}, "runtime must be"},
		{"engine on fly", nil, nil, "fly:docker", false, placement{}, "runtime must be"},
		// Zoned, allowed.
		{"fly", []string{"macos", "fly"}, nil, "fly", false, placement{rt: "fly"}, ""},
		{"zoned podman", []string{"container:podman"}, nil, "container:podman", false, placement{rt: "container", engine: "podman"}, ""},
		{"any engine", []string{"container"}, nil, "container", false, placement{rt: "container"}, ""},
		{"host listed", []string{"container", "host"}, nil, "", true, placement{host: true}, ""},
		{"host only", []string{"host"}, nil, "", false, placement{host: true}, ""},
		// A container on whichever engine the zone allows (and the host can run).
		{"container→podman", []string{"container:podman", "fly"}, nil, "container", false, placement{rt: "container", engine: "podman"}, ""},
		{"container→host's", []string{"container:podman", "container:" + hostEngine()}, nil, "container", false, placement{rt: "container", engine: host}, ""},
		{"container by caps", []string{"container"}, []string{"container:podman", "host"}, "container", false, placement{rt: "container", engine: "podman"}, ""},
		// Defaults: an allowed, runnable container first, then the first kind.
		{"default any", []string{"container"}, all, "", false, placement{rt: "container"}, ""},
		{"default podman", []string{"container:podman", "macos"}, nil, "", false, placement{rt: "container", engine: "podman"}, ""},
		{"default first", []string{"railway", "linux"}, nil, "", false, placement{rt: "linux"}, ""},
		{"default by caps", []string{"container:podman", "macos"}, []string{"macos", "host"}, "", false, placement{rt: "macos"}, ""},
		{"unzoned by caps", nil, []string{"container:podman", "fly", "host"}, "", false, placement{rt: "container", engine: "podman"}, ""},
		{"unzoned host engine", nil, []string{"container:" + hostEngine(), "host"}, "", false, placement{rt: "container"}, ""},
		{"unzoned linux box", nil, []string{"railway", "host"}, "", false, placement{rt: "railway"}, ""},
		// Refused by the zone.
		{"no linux", []string{"macos", "fly"}, nil, "linux", false, placement{}, "zoned to macos, fly, so its threads can't run on linux"},
		{"no containers", []string{"macos"}, nil, "container", false, placement{}, "can't run on containers"},
		{"wrong engine", []string{"container:docker"}, nil, "container:podman", false, placement{}, "can't run on container:podman"},
		{"no railway", []string{"container:docker"}, nil, "railway", false, placement{}, "zoned to container:docker"},
		{"zoned no host", []string{"container:docker"}, nil, "", true, placement{}, "can't run unsandboxed on the host"},
		// Refused by what the authority can run.
		{"can't macos", nil, []string{"container:docker", "host"}, "macos", false, placement{}, "authority mac can't run macos; it can run container:docker, host"},
		{"can't any", []string{"macos", "linux"}, []string{"container:docker", "host"}, "", false, placement{}, "can't run any of linux, macos"},
		{"can't containers", []string{"container:apple"}, []string{"fly", "host"}, "container", false, placement{}, "can't run containers on container:apple"},
	} {
		out, err := pickRuntime(tc.zone, tc.caps, tc.want, tc.local, "acme-app", "mac")
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) || errorCode(err) != 400 {
				t.Errorf("%s: err %v, want %q", tc.name, err, tc.err)
			}
			continue
		}
		if err != nil || out != tc.out {
			t.Errorf("%s: %+v %v; want %+v", tc.name, out, err, tc.out)
		}
	}
}

func TestPlaceKinds(t *testing.T) {
	for _, tc := range []struct {
		zone  []string
		want  string
		local bool
		out   []string
	}{
		{nil, "", false, guestKinds},
		{nil, "", true, []string{"host"}},
		{nil, "macos", false, []string{"macos"}},
		{[]string{"container", "fly", "host"}, "", false, []string{"container:apple", "container:docker", "container:podman", "fly"}},
		{[]string{"container", "fly"}, "container", false, []string{"container:apple", "container:docker", "container:podman"}},
		{[]string{"container:docker"}, "container:docker", false, []string{"container:docker"}},
		{[]string{"host"}, "", false, []string{"host"}},
	} {
		if got := placeKinds(tc.zone, tc.want, tc.local); !slices.Equal(got, tc.out) {
			t.Errorf("placeKinds(%v, %q, %v) = %v, want %v", tc.zone, tc.want, tc.local, got, tc.out)
		}
	}
}

func TestZoneFlag(t *testing.T) {
	for _, tc := range []struct {
		m    threadMeta
		zone []string
		want string
	}{
		{threadMeta{Status: "idle", Backend: "rox", Guest: "rv-x-0123456789ab", Runtime: "linux"}, []string{"container:podman"}, "runs on linux, outside zone container:podman"},
		{threadMeta{Status: "running", Backend: "rox", Guest: "rv-x-0123456789ab", Runtime: "container", GuestEngine: "docker"}, []string{"container:podman", "macos"}, "runs on container:docker, outside zone container:podman, macos"},
		{threadMeta{Status: "idle", Backend: "rox", Guest: "rv-x-0123456789ab", Runtime: "container", GuestEngine: "podman"}, []string{"container:podman"}, ""},
		{threadMeta{Status: "idle", Backend: "rox", Guest: "rv-x-0123456789ab", Runtime: "macos"}, nil, ""},
		{threadMeta{Status: "idle", Backend: "local"}, nil, "runs on host, which an unzoned project doesn't allow (add host to its zone)"},
		{threadMeta{Status: "idle", Backend: "local"}, []string{"host"}, ""},
		{threadMeta{Status: "idle", Backend: "local"}, []string{"container"}, "runs on host, outside zone container"},
		// A container on rox's default engine, not known yet: only flagged when no container fits.
		{threadMeta{Status: "idle", Backend: "rox", Guest: "rv-x-0123456789ab", Runtime: "container"}, []string{"container:podman"}, ""},
		{threadMeta{Status: "idle", Backend: "rox", Guest: "rv-x-0123456789ab", Runtime: "container"}, []string{"macos"}, "runs on container, outside zone macos"},
		{threadMeta{Status: "idle", Backend: "rox", Guest: "rv-x-0123456789ab", Runtime: "container", GuestKind: "container:apple"}, []string{"container:podman"}, "runs on container:apple, outside zone container:podman"},
		// An existing guest of unknown kind, and removed threads, aren't flagged.
		{threadMeta{Status: "idle", Backend: "rox", Guest: "rv-x-0123456789ab", SharedGuest: true}, []string{"macos"}, ""},
		{threadMeta{Status: "destroyed", Backend: "rox", Guest: "rv-x-0123456789ab", Runtime: "linux"}, []string{"macos"}, ""},
	} {
		if got := zoneFlag(&tc.m, tc.zone); got != tc.want {
			t.Errorf("%+v in %v: %q, want %q", tc.m, tc.zone, got, tc.want)
		}
	}
}

func TestDetectCaps(t *testing.T) {
	oldProbe, oldLook, oldOS, oldArch := capProbe, capLookPath, capGOOS, capGOARCH
	t.Cleanup(func() { capProbe, capLookPath, capGOOS, capGOARCH = oldProbe, oldLook, oldOS, oldArch })
	oldProxmox := capProxmox
	t.Cleanup(func() { capProxmox = oldProxmox })
	proxmoxDown := ""
	capProxmox = func(backend string) error {
		if proxmoxDown != "" {
			return errors.New(proxmoxDown)
		}
		return nil
	}
	t.Setenv("FLY_API_TOKEN", "")
	t.Setenv("RAILWAY_TOKEN", "")
	t.Setenv("RAILWAY_API_TOKEN", "")
	installed := map[string]bool{}
	failing := map[string]bool{}
	capLookPath = func(name string) (string, error) {
		if installed[name] {
			return "/bin/" + name, nil
		}
		return "", errors.New("not found")
	}
	capProbe = func(_ time.Duration, name string, args ...string) error {
		if failing[strings.TrimPrefix(name, "/bin/")] {
			return errors.New("exit 1")
		}
		return nil
	}

	// An Apple Silicon Mac with everything.
	capGOOS, capGOARCH = "darwin", "arm64"
	for _, n := range []string{"tart", "container", "docker", "podman", "fly", "railway", "ssh-keyscan"} {
		installed[n] = true
	}
	// macos:xcode depends on rox's templates, which withXcode checks after detectCaps.
	noXcode := slices.DeleteFunc(slices.Clone(allKinds), func(k string) bool { return k == xcodeKind })
	if kinds, missing := detectCaps(true); !slices.Equal(kinds, noXcode) || len(missing) != 0 {
		t.Errorf("full Mac: %v %v", kinds, missing)
	}
	// Podman installed but stopped, Railway signed out, no Tailscale for Fly.
	failing["podman"], failing["railway"] = true, true
	kinds, missing := detectCaps(false)
	if !slices.Equal(kinds, []string{"container:apple", "container:docker", "linux", "macos", "host"}) {
		t.Errorf("partial Mac: %v", kinds)
	}
	if !strings.Contains(missing["container:podman"], "isn't running") || !strings.Contains(missing["fly"], "Tailscale") || !strings.Contains(missing["proxmox"], "Tailscale") {
		t.Errorf("reasons: %v", missing)
	}
	failing = map[string]bool{"railway": true}
	if _, missing := detectCaps(true); !strings.Contains(missing["railway"], "railway login") {
		t.Errorf("railway signed out: %v", missing)
	}
	// A Proxmox node that refuses the token.
	proxmoxDown = "the API token was refused"
	if kinds, missing := detectCaps(true); slices.Contains(kinds, "proxmox-vm") || !strings.Contains(missing["proxmox-vm"], "token was refused") {
		t.Errorf("proxmox down: %v %v", kinds, missing)
	}
	// A Linux box with Docker only.
	capGOOS, capGOARCH = "linux", "amd64"
	installed = map[string]bool{"docker": true, "tart": true}
	kinds, missing = detectCaps(true)
	if !slices.Equal(kinds, []string{"container:docker", "host"}) || !strings.Contains(missing["macos"], "Apple Silicon") {
		t.Errorf("linux box: %v %v", kinds, missing)
	}
}

func TestCapsReportedAndServed(t *testing.T) {
	s, _ := zonedServer(t)
	old := detectCapsFn
	detectCapsFn = func(bool) ([]string, map[string]string) {
		return []string{"container:podman", "host"}, map[string]string{"macos": "tart isn't installed"}
	}
	t.Cleanup(func() { detectCapsFn = old })
	if s.capKinds() != nil || s.capsInfo().Checked != "" {
		t.Error("caps before the first check")
	}
	w := httptest.NewRecorder()
	s.handleCapabilitiesRefresh(w, httptest.NewRequest("POST", "/api/capabilities", nil))
	var c authapi.Capabilities
	json.Unmarshal(w.Body.Bytes(), &c)
	if !slices.Equal(c.Kinds, []string{"container:podman", "host"}) || c.Missing["macos"] == "" || c.Checked == "" || c.Authority != "mac" {
		t.Errorf("capabilities: %s", w.Body)
	}
	if h := s.localHost(); !slices.Equal(h.Caps, c.Kinds) {
		t.Errorf("host info caps: %v", h.Caps)
	}
	if rep := s.quorumReport(t.Context()); !slices.Equal(rep.Host.Caps, c.Kinds) {
		t.Errorf("pack report caps: %v", rep.Host.Caps)
	}
}

// zonedServer is a server with a fake rox and a project for acme/app.
func zonedServer(t *testing.T, zone ...string) (*server, string) {
	t.Helper()
	homeDir(t)
	s := dirServer(t)
	log := fakeRoxCwd(t)
	s.roxBin = filepath.Join(filepath.Dir(log), "rox")
	s.proxy = newModelProxy(s)
	repo, _ := normalizeRepo("acme/app")
	p := s.ensureProjectLocked(repo)
	p.Zone = zone
	return s, log
}

func TestZonedThreads(t *testing.T) {
	s, log := zonedServer(t, "container:podman", "fly")
	pid := projectIDFor("https://github.com/acme/app.git")

	// The default is an allowed container, on the engine the zone names.
	th, err := s.createThread(createReq{Project: pid, Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "rox up", func() bool { return strings.Contains(readLog(log), "up ") })
	if args := readLog(log); !strings.Contains(args, "up container ") || !strings.Contains(args, "--engine podman") {
		t.Errorf("rox up: %s", args)
	}
	if th.meta.Runtime != "container" || th.meta.GuestEngine != "podman" {
		t.Errorf("meta: runtime %q engine %q", th.meta.Runtime, th.meta.GuestEngine)
	}

	// Refused: a runtime, an engine, and running on the host, all outside the zone. A request by
	// repo alone lands in the same project, so it keeps to the zone too.
	for name, req := range map[string]createReq{
		"macos":   {Project: pid, Runtime: "macos"},
		"docker":  {Project: pid, Runtime: "container:docker"},
		"by repo": {Repo: "acme/app", Runtime: "linux"},
		"host":    {Project: pid, Placement: authapi.Placement{Local: true}},
		"placed":  {Project: pid, Zone: []string{"railway"}}, // a placing authority's zone that shares nothing
	} {
		req.Prompt = "x"
		_, err := s.createThread(req)
		if err == nil || errorCode(err) != 400 || !strings.Contains(err.Error(), "zoned to") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := len(s.threads); n != 1 {
		t.Errorf("refused requests left %d threads", n-1)
	}

	// Unzoned projects behave as before: a container on rox's default engine.
	s.mu.Lock()
	s.projects[pid].Zone = nil
	s.mu.Unlock()
	th2, err := s.createThread(createReq{Project: pid, Prompt: "again"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "second rox up", func() bool { return strings.Count(readLog(log), "up container") == 2 })
	last := strings.Split(strings.TrimSpace(readLog(log)), "\n")[1]
	if strings.Contains(last, "--engine") || th2.meta.GuestEngine != "" {
		t.Errorf("unzoned rox up names an engine: %s", last)
	}
	// ...except that an unzoned project no longer runs threads on the host.
	if _, err := s.createThread(createReq{Project: pid, Prompt: "x", Placement: authapi.Placement{Local: true}}); err == nil ||
		!strings.Contains(err.Error(), "unzoned (any guest type, not host), so its threads can't run unsandboxed on the host") {
		t.Errorf("unzoned host: %v", err)
	}
}

// What the authority can run picks the default within the zone, and refuses what it can't.
func TestZonedThreadsFollowCaps(t *testing.T) {
	s, log := zonedServer(t, "container", "macos")
	pid := projectIDFor("https://github.com/acme/app.git")
	s.caps.kinds = []string{"container:podman", "host"}
	th, err := s.createThread(createReq{Project: pid, Prompt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "rox up", func() bool { return strings.Contains(readLog(log), "up ") })
	if !strings.Contains(readLog(log), "up container ") || !strings.Contains(readLog(log), "--engine podman") || th.meta.GuestEngine != "podman" {
		t.Errorf("rox up: %s", readLog(log))
	}
	// rux chose the engine, so it knows the kind without asking rox.
	waitFor(t, "guest kind", func() bool { return th.view().GuestKind == "container:podman" })
	if _, err := s.createThread(createReq{Project: pid, Prompt: "x", Runtime: "macos"}); err == nil || !strings.Contains(err.Error(), "authority mac can't run macos; it can run container:podman, host") {
		t.Errorf("incapable runtime: %v", err)
	}
}

// A zone with host lets threads run on the host; a host-only zone puts them there by default.
func TestZoneWithHost(t *testing.T) {
	s, _ := zonedServer(t, "container:podman", "host")
	s.backend = "rox"
	pid := projectIDFor("https://github.com/acme/app.git")
	th, err := s.createThread(createReq{Project: pid, Prompt: "x", Placement: authapi.Placement{Local: true}})
	if err != nil || th.meta.Backend != "local" || th.meta.Runtime != "" {
		t.Fatalf("host thread: %+v %v", th, err)
	}
	settled(t, th)
	s.mu.Lock()
	s.projects[pid].Zone = []string{"host"}
	s.mu.Unlock()
	th2, err := s.createThread(createReq{Project: pid, Prompt: "x"})
	if err != nil || th2.meta.Backend != "local" {
		t.Fatalf("host-only default: %v", err)
	}
	settled(t, th2)
}

// Changing a zone flags the threads it leaves outside, in the API and the pack, without stopping them.
func TestZoneChangeFlagsThreads(t *testing.T) {
	s, log := zonedServer(t)
	pid := projectIDFor("https://github.com/acme/app.git")
	th, err := s.createThread(createReq{Project: pid, Prompt: "build", Runtime: "linux"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "rox up", func() bool { return strings.Contains(readLog(log), "up linux") })
	// Only a thread with a guest is flagged, and rux records the guest rox up printed once rox
	// up returns, a moment after the fake rox logs its call.
	waitFor(t, "guest recorded", func() bool { return th.view().Guest != "" })
	if f := s.viewOf(th).ZoneFlag; f != "" {
		t.Errorf("unzoned flag: %q", f)
	}
	r := httptest.NewRequest("PATCH", "/api/projects/"+pid, strings.NewReader(`{"zone":["container:podman"]}`))
	r.SetPathValue("id", pid)
	w := httptest.NewRecorder()
	s.handleProjectUpdate(w, r)
	var v projectView
	json.Unmarshal(w.Body.Bytes(), &v)
	want := "runs on linux, outside zone container:podman"
	if len(v.Flagged) != 1 || v.Flagged[0].ID != th.view().ID || v.Flagged[0].Flag != want {
		t.Errorf("PATCH response flags: %s", w.Body)
	}
	if f := s.viewOf(th).ZoneFlag; f != want {
		t.Errorf("thread view flag: %q", f)
	}
	waitFor(t, "guest kind learned", func() bool { return th.view().GuestKind == "linux" })
	if sums := s.threadSummaries(); len(sums) != 1 || sums[0].ZoneFlag != want {
		t.Errorf("pack summary: %+v", sums)
	}
	if st := th.view().Status; st == "destroying" || st == "destroyed" {
		t.Errorf("a zone change stopped the thread: %s", st)
	}
	th.mu.Lock()
	stored := th.meta
	th.mu.Unlock()
	if b, _ := json.Marshal(stored); strings.Contains(string(b), "zone_flag") {
		t.Error("the flag was stored in the thread's record")
	}
	// Back inside the zone, the flag goes.
	s.mu.Lock()
	s.projects[pid].Zone = []string{"linux", "container:podman"}
	s.mu.Unlock()
	if f := s.viewOf(th).ZoneFlag; f != "" {
		t.Errorf("flag after widening: %q", f)
	}
}

func TestZonedExistingGuest(t *testing.T) {
	s, _ := zonedServer(t, "macos")
	pid := projectIDFor("https://github.com/acme/app.git")
	kinds := map[string]string{"rv-mac-0123456789ab": "macos", "rv-box-0123456789ab": "container:docker"}
	old := inspectGuestKind
	inspectGuestKind = func(_, name string) (string, error) {
		if k, ok := kinds[name]; ok {
			return k, nil
		}
		return "", errors.New("no such guest")
	}
	t.Cleanup(func() { inspectGuestKind = old })

	if _, err := s.createThread(createReq{Project: pid, Prompt: "x", Guest: "rv-box-0123456789ab"}); err == nil ||
		!strings.Contains(err.Error(), "zoned to macos, and guest rv-box-0123456789ab is container:docker") {
		t.Errorf("container guest in a macos zone: %v", err)
	}
	if _, err := s.createThread(createReq{Project: pid, Prompt: "x", Guest: "rv-gone-0123456789ab"}); err == nil || !strings.Contains(err.Error(), "couldn't check guest") {
		t.Errorf("missing guest: %v", err)
	}
	if th, err := s.createThread(createReq{Project: pid, Prompt: "x", Guest: "rv-mac-0123456789ab"}); err != nil {
		t.Errorf("macos guest in a macos zone: %v", err)
	} else {
		settled(t, th)
	}
}

func TestProjectZoneUpdate(t *testing.T) {
	s, _ := zonedServer(t)
	pid := projectIDFor("https://github.com/acme/app.git")
	patch := func(body string) (*httptest.ResponseRecorder, project) {
		r := httptest.NewRequest("PATCH", "/api/projects/"+pid, strings.NewReader(body))
		r.SetPathValue("id", pid)
		w := httptest.NewRecorder()
		s.handleProjectUpdate(w, r)
		var p project
		json.Unmarshal(w.Body.Bytes(), &p)
		return w, p
	}
	if w, p := patch(`{"zone":["Fly","container:docker","fly"]}`); w.Code != 200 || !slices.Equal(p.Zone, []string{"container:docker", "fly"}) {
		t.Fatalf("set: %d %s", w.Code, w.Body)
	}
	// Other settings leave it alone.
	if w, p := patch(`{"notes":"hi"}`); w.Code != 200 || !slices.Equal(p.Zone, []string{"container:docker", "fly"}) {
		t.Errorf("notes: %d %s", w.Code, w.Body)
	}
	if w, _ := patch(`{"zone":["vmware"]}`); w.Code != 400 || !strings.Contains(w.Body.String(), `unknown guest type \"vmware\"`) {
		t.Errorf("bad type: %d %s", w.Code, w.Body)
	}
	if s.projects[pid].Zone == nil {
		t.Error("a refused update changed the zone")
	}
	if w, p := patch(`{"zone":[]}`); w.Code != 200 || p.Zone != nil {
		t.Errorf("clear: %d %s", w.Code, w.Body)
	}
	// The zone is saved with the project.
	patch(`{"zone":["macos"]}`)
	if err := s.loadProjects(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.projects[pid].Zone, []string{"macos"}) {
		t.Errorf("reloaded zone: %v", s.projects[pid].Zone)
	}
	// A local-directory project needs a runtime that can take a copy of it.
	if _, err := projectZoneFor(&project{ID: "d", Dir: "/x"}, []string{"fly", "railway"}); err == nil {
		t.Error("dir project zoned to the cloud only")
	}
}

// settled waits until a thread's setup goroutine is done with its directory.
func settled(t *testing.T, th *thread) {
	t.Helper()
	waitFor(t, "thread setup", func() bool {
		st := th.view().Status
		return st != "provisioning" && st != "creating"
	})
}

func TestZoneFlagNeedsAGuest(t *testing.T) {
	if f := zoneFlag(&threadMeta{Status: "failed", Backend: "rox", Runtime: "linux"}, []string{"macos"}); f != "" {
		t.Errorf("a thread whose guest never came up: %q", f)
	}
}

func TestCapFlag(t *testing.T) {
	docker := threadMeta{Status: "idle", Backend: "rox", Guest: "rv-x-0123456789ab", Runtime: "container", GuestEngine: "docker"}
	for _, tc := range []struct {
		m    threadMeta
		caps []string
		want string
	}{
		{docker, []string{"container:podman", "host"}, "host demo can no longer run container:docker"},
		{docker, []string{"container:docker", "host"}, ""},
		{docker, nil, ""}, // not checked yet
		{threadMeta{Status: "idle", Backend: "local"}, []string{"host"}, ""},
		{threadMeta{Status: "idle", Backend: "rox", Guest: "rv-x-0123456789ab", Runtime: "container"}, []string{"host"}, ""}, // engine unknown
		{threadMeta{Status: "failed", Backend: "rox", Runtime: "macos"}, []string{"host"}, ""},                               // no guest
		{threadMeta{Status: "destroyed", Backend: "rox", Guest: "rv-x-0123456789ab", Runtime: "macos"}, []string{"host"}, ""},
	} {
		if got := capFlag(&tc.m, tc.caps, "demo"); got != tc.want {
			t.Errorf("%+v with %v: %q, want %q", tc.m, tc.caps, got, tc.want)
		}
	}
}

// When the host loses a capability, threads using it are flagged (not stopped), and the flag
// clears when it comes back. A zone flag, being the more specific, wins.
func TestCapabilityLossFlagsThreads(t *testing.T) {
	s, log := zonedServer(t)
	pid := projectIDFor("https://github.com/acme/app.git")
	s.caps.kinds = []string{"container:docker", "container:podman", "host"}
	th, err := s.createThread(createReq{Project: pid, Prompt: "x", Runtime: "container:docker"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "rox up", func() bool { return strings.Contains(readLog(log), "up container") })
	waitFor(t, "guest kind", func() bool { return th.view().GuestKind == "container:docker" })
	if f := s.viewOf(th).ZoneFlag; f != "" {
		t.Fatalf("flag before the loss: %q", f)
	}
	old := detectCapsFn
	t.Cleanup(func() { detectCapsFn = old })
	detectCapsFn = func(bool) ([]string, map[string]string) {
		return []string{"container:podman", "host"}, map[string]string{"container:docker": "docker isn't running (docker info failed)"}
	}
	s.refreshCaps()
	want := "host mac can no longer run container:docker"
	if f := s.viewOf(th).ZoneFlag; f != want {
		t.Errorf("thread flag: %q", f)
	}
	if sums := s.threadSummaries(); len(sums) != 1 || sums[0].ZoneFlag != want {
		t.Errorf("pack summary: %+v", sums)
	}
	var v projectView
	for _, p := range s.projectViews() {
		if p.ID == pid {
			v = p
		}
	}
	if len(v.Flagged) != 1 || v.Flagged[0].Flag != want {
		t.Errorf("project flags: %+v", v.Flagged)
	}
	if st := th.view().Status; st == "destroying" || st == "destroyed" {
		t.Errorf("the loss stopped the thread: %s", st)
	}
	s.mu.Lock()
	s.projects[pid].Zone = []string{"container:podman"}
	s.mu.Unlock()
	if f := s.viewOf(th).ZoneFlag; f != "runs on container:docker, outside zone container:podman" {
		t.Errorf("zone flag first: %q", f)
	}
	s.mu.Lock()
	s.projects[pid].Zone = nil
	s.mu.Unlock()
	detectCapsFn = func(bool) ([]string, map[string]string) {
		return []string{"container:docker", "container:podman", "host"}, map[string]string{}
	}
	s.refreshCaps()
	if f := s.viewOf(th).ZoneFlag; f != "" {
		t.Errorf("flag after docker came back: %q", f)
	}
}
