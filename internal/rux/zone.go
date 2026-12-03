package rux

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"
)

// A project's zone limits the kinds of guest its threads run on. Each kind is a rox runtime,
// and for containers the engine that runs them:
//
//	macos, linux            Tart VMs (on a Mac); macos covers macos:xcode too
//	macos:xcode             a Tart macOS VM from a template with Xcode and the iOS Simulator
//	                        (rox template macos --xcode), so rox up macos --image TEMPLATE
//	container:apple         Apple's container CLI (rox's engine "container")
//	container:docker        Docker
//	container:podman        Podman
//	container               a container on any engine
//	proxmox, proxmox-vm     an LXC container or a Linux VM on a Proxmox VE node, over Tailscale
//	fly, railway            cloud guests, over Tailscale
//	host                    no guest: the runner as a plain process on the host (placement.local)
//
// An empty zone allows every guest kind but not host, which only a zone that lists it allows.
// New threads, the manager's start_thread, existing guests a thread is attached to, and pack
// placement are all checked against it. A thread that doesn't name a runtime gets one the zone
// allows and the authority can run (caps.go). Threads whose guest no longer fits after the zone
// changes are flagged (zoneFlag), not stopped.

// zoneEngines are rox's container engines (rox.Engines), by the name a zone gives them.
var zoneEngines = []struct{ zone, rox string }{{"apple", "container"}, {"docker", "docker"}, {"podman", "podman"}}

// guestKinds is every kind of guest, in the order a default is picked from: local containers
// first, then Tart VMs, then a Proxmox node, then the cloud.
var guestKinds = []string{"container:apple", "container:docker", "container:podman", "linux", "macos", "macos:xcode", "proxmox", "proxmox-vm", "fly", "railway"}

// allKinds adds host, which isn't a guest.
var allKinds = append(slices.Clone(guestKinds), "host")

// zoneValues is what a zone may list, for messages.
const zoneValues = "macos, macos:xcode, linux, container, container:apple, container:docker, container:podman, proxmox, proxmox-vm, fly, railway or host"

// parseZone checks and normalizes a zone: lower case, no duplicates, in allKinds' order, with
// "container" standing for every engine. Values may also be comma-separated.
func parseZone(values []string) ([]string, error) {
	seen := map[string]bool{}
	for _, v := range values {
		for _, f := range strings.Split(v, ",") {
			f = strings.ToLower(strings.TrimSpace(f))
			if f == "" {
				continue
			}
			if rt, eng, ok := strings.Cut(f, ":"); ok && rt == "container" && eng == "container" {
				f = "container:apple" // rox's own name for Apple's engine
			}
			if f != "container" && !slices.Contains(allKinds, f) {
				return nil, fmt.Errorf("unknown guest type %q: use %s", f, zoneValues)
			}
			seen[f] = true
		}
	}
	var out []string
	if seen["container"] {
		out = append(out, "container")
	}
	for _, k := range allKinds {
		if seen[k] && !(seen["container"] && strings.HasPrefix(k, "container:")) && !(seen["macos"] && k == xcodeKind) {
			out = append(out, k)
		}
	}
	return out, nil
}

// xcodeKind is a macOS guest with Xcode. A zone's macos allows it, as container allows every
// engine: it's a macOS VM like any other, only from another template.
const xcodeKind = "macos:xcode"

// zoneKinds expands a zone to the kinds it allows. Unzoned allows every guest kind, not host.
func zoneKinds(zone []string) map[string]bool {
	out := map[string]bool{}
	if len(zone) == 0 {
		for _, k := range guestKinds {
			out[k] = true
		}
		return out
	}
	for _, z := range zone {
		switch z {
		case "container":
			for _, e := range zoneEngines {
				out["container:"+e.zone] = true
			}
		case "macos":
			out["macos"], out[xcodeKind] = true, true
		default:
			out[z] = true
		}
	}
	return out
}

// intersectZones is the zone both a and b allow, where an empty one adds no limit (it's how a
// placed request without a zone arrives). ok is false when both are set and share nothing.
// a is this authority's own zone for the project, b the one a request brings: b only narrows
// a, so with a unzoned (every guest kind, not host) b can't add host.
func intersectZones(a, b []string) (zone []string, ok bool) {
	if len(a) == 0 {
		if len(b) == 0 {
			return nil, true
		}
		zone = slices.DeleteFunc(slices.Clone(b), func(k string) bool { return k == "host" })
		return zone, len(zone) > 0
	}
	if len(b) == 0 {
		return a, true
	}
	ka, kb := zoneKinds(a), zoneKinds(b)
	for _, k := range allKinds {
		if ka[k] && kb[k] {
			zone = append(zone, k)
		}
	}
	if zoneAllows(a, "container") && zoneAllows(b, "container") {
		zone = append(zone, "container") // both allow every engine, so keep rox's default
	}
	zone, _ = parseZone(zone)
	return zone, len(zone) > 0
}

// guestKind names the kind of a guest from rox's backend and engine ("" when rox didn't say).
func guestKind(backend, engine string) string {
	if backend != "container" {
		return backend
	}
	for _, e := range zoneEngines {
		if engine == e.rox || engine == e.zone {
			return "container:" + e.zone
		}
	}
	return "container"
}

// zoneAllows reports whether zone allows a guest of kind. A container whose engine isn't
// known is only allowed when every engine is.
func zoneAllows(zone []string, kind string) bool {
	ks := zoneKinds(zone)
	if kind == "container" {
		for _, e := range zoneEngines {
			if !ks["container:"+e.zone] {
				return false
			}
		}
		return true
	}
	return ks[kind]
}

func zoneText(zone []string) string {
	if len(zone) == 0 {
		return "unzoned (any guest type, not host)"
	}
	return "zoned to " + strings.Join(zone, ", ")
}

// hostEngine is rox's default container engine on this machine (rox.DefaultEngine), by its zone name.
func hostEngine() string {
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		return "apple"
	}
	return "docker"
}

func roxEngine(zoneName string) string {
	for _, e := range zoneEngines {
		if e.zone == zoneName {
			return e.rox
		}
	}
	return ""
}

// parseRuntime checks a request's runtime: "", a rox runtime, container:ENGINE or macos:xcode.
// It returns the runtime and the engine by its zone name, or "xcode" for macos:xcode.
func parseRuntime(want string) (rt, eng string, err error) {
	rt, eng, _ = strings.Cut(strings.ToLower(strings.TrimSpace(want)), ":")
	if rt == "" && eng == "" {
		return "", "", nil
	}
	if rt == "macos" && eng == "xcode" {
		return rt, eng, nil
	}
	if !runtimes[rt] || eng != "" && rt != "container" {
		return "", "", &reqError{400, "runtime must be " + runtimeValues}
	}
	if eng != "" {
		kind := guestKind("container", eng)
		if kind == "container" {
			return "", "", &reqError{400, fmt.Sprintf("unknown container engine %q: use apple, docker or podman", eng)}
		}
		eng = strings.TrimPrefix(kind, "container:")
	}
	return rt, eng, nil
}

// runtimeValues is what a request's runtime may be, for messages.
const runtimeValues = "container, container:apple, container:docker, container:podman, linux, macos, macos:xcode, proxmox, proxmox-vm, fly or railway"

// placement is where pickRuntime puts a new thread: on the host, or in a new guest of rox up's
// runtime, with an engine for rox up --engine ("" leaves it to rox's config). xcode is a macOS
// guest from the authority's Xcode template.
type placement struct {
	host       bool
	rt, engine string
	xcode      bool
}

// placementOf is the placement for a guest kind.
func placementOf(kind string) placement {
	r, e, _ := strings.Cut(kind, ":")
	return placement{rt: r, engine: roxEngine(e), xcode: kind == xcodeKind}
}

// pickRuntime decides where a new thread runs. zone is its project's; caps is what this
// authority can run (nil before its first check: anything). want is the request's runtime,
// "" for a default; local is whether it asked for placement.local. A choice the zone doesn't
// allow, or the authority can't run, is an error that names the zone or the capabilities.
func pickRuntime(zone, caps []string, want string, local bool, projectID, authority string) (placement, error) {
	zk := zoneKinds(zone)
	var ck map[string]bool
	if caps != nil {
		ck = map[string]bool{}
		for _, k := range caps {
			ck[k] = true
		}
	}
	can := func(k string) bool { return ck == nil || ck[k] }
	zoneErr := func(what string) error {
		return &reqError{400, fmt.Sprintf("project %s is %s, so its threads can't run on %s", projectID, zoneText(zone), what)}
	}
	capErr := func(what string) error {
		return &reqError{400, fmt.Sprintf("authority %s can't run %s; it can run %s", authority, what, capsText(caps))}
	}
	if local {
		if !zk["host"] {
			return placement{}, &reqError{400, fmt.Sprintf("project %s is %s, so its threads can't run unsandboxed on the host; add host to its zone to allow that (rux project zone %s ... host)",
				projectID, zoneText(zone), projectID)}
		}
		return placement{host: true}, nil
	}
	rt, eng, err := parseRuntime(want)
	if err != nil {
		return placement{}, err
	}
	// A container on one of engines: rox's default when the zone allows every engine and the
	// host has its default, else the host's default engine if listed, else the first.
	container := func(engines []string) placement {
		if zoneAllows(zone, "container") && can("container:"+hostEngine()) {
			return placement{rt: "container"}
		}
		if slices.Contains(engines, hostEngine()) {
			return placement{rt: "container", engine: roxEngine(hostEngine())}
		}
		return placement{rt: "container", engine: roxEngine(engines[0])}
	}
	usable := func(engines bool) (zoned, ok []string) {
		for _, k := range guestKinds {
			if engines && !strings.HasPrefix(k, "container:") {
				continue
			}
			if zk[k] {
				zoned = append(zoned, k)
				if can(k) {
					ok = append(ok, k)
				}
			}
		}
		return zoned, ok
	}
	switch {
	case rt == "":
		zoned, ok := usable(false)
		if len(zoned) == 0 {
			// The zone is host alone, so that's where its threads go.
			return placement{host: true}, nil
		}
		if len(ok) == 0 {
			return placement{}, capErr("any of " + strings.Join(zoned, ", "))
		}
		var engines []string
		for _, k := range ok {
			if e, found := strings.CutPrefix(k, "container:"); found {
				engines = append(engines, e)
			}
		}
		if len(engines) > 0 {
			return container(engines), nil
		}
		return placementOf(ok[0]), nil
	case rt == "container" && eng == "":
		zoned, ok := usable(true)
		if len(zoned) == 0 {
			return placement{}, zoneErr("containers")
		}
		if len(ok) == 0 {
			return placement{}, capErr("containers on " + strings.Join(zoned, ", "))
		}
		var engines []string
		for _, k := range ok {
			engines = append(engines, strings.TrimPrefix(k, "container:"))
		}
		return container(engines), nil
	}
	kind := rt
	if eng != "" {
		kind = rt + ":" + eng
	}
	if !zk[kind] {
		return placement{}, zoneErr(kind)
	}
	if !can(kind) {
		if kind == xcodeKind && can("macos") {
			return placement{}, capErr(kind + " (it has no macOS template with Xcode; run rox template macos --xcode there)")
		}
		return placement{}, capErr(kind)
	}
	return placementOf(kind), nil
}

// placeKinds is the kinds of guest a request could run on, for the pack to place it on an
// authority that can run one of them.
func placeKinds(zone []string, want string, local bool) []string {
	if local {
		return []string{"host"}
	}
	zk := zoneKinds(zone)
	rt, eng, err := parseRuntime(want)
	if err != nil {
		return nil // createThread reports it
	}
	var out []string
	for _, k := range allKinds {
		switch {
		case !zk[k]:
		case rt == "":
			out = append(out, k)
		case rt == "container" && eng == "" && strings.HasPrefix(k, "container:"),
			eng == "" && k == rt, eng != "" && k == rt+":"+eng:
			out = append(out, k)
		}
	}
	if rt == "" && len(out) > 1 {
		out = slices.DeleteFunc(out, func(k string) bool { return k == "host" }) // host is only a default for a host-only zone
	}
	return out
}

// projectZone is a project's zone, or nil for an unknown or unzoned project.
func (s *server) projectZone(id string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.projects[id]; p != nil {
		return slices.Clone(p.Zone)
	}
	return nil
}

// inspectGuestKind asks rox what kind an existing guest is.
var inspectGuestKind = func(roxBin, name string) (string, error) {
	var record struct {
		Backend string `json:"backend"`
		Engine  string `json:"engine"`
	}
	if err := runJSON(30*time.Second, &record, roxBin, "inspect", name, "--json"); err != nil {
		return "", err
	}
	return guestKind(record.Backend, record.Engine), nil
}

// checkGuestZone refuses an existing guest whose kind the zone doesn't allow, and returns its kind.
func (s *server) checkGuestZone(zone []string, guest, projectID string) (string, error) {
	if len(zone) == 0 {
		return "", nil // every guest kind is allowed; the kind is found when the runner starts
	}
	kind, err := inspectGuestKind(s.roxBin, guest)
	if err != nil {
		return "", &reqError{400, fmt.Sprintf("couldn't check guest %s against project %s's zone: %v", guest, projectID, err)}
	}
	if !zoneAllows(zone, kind) {
		return "", &reqError{400, fmt.Sprintf("project %s is zoned to %s, and guest %s is %s", projectID, strings.Join(zone, ", "), guest, kind)}
	}
	return kind, nil
}

// projectZoneFor checks a zone for project p: its values, and that a local-directory project
// keeps a runtime that can take a copy of the checkout.
func projectZoneFor(p *project, values []string) ([]string, error) {
	zone, err := parseZone(values)
	if err != nil {
		return nil, err
	}
	if p.Dir != "" && len(zone) > 0 && !slices.ContainsFunc(zone, func(k string) bool { return !remoteRuntime(k) && k != "host" }) {
		return nil, fmt.Errorf("project %s is a local directory, which only container, linux and macos guests can take a copy of; zone it to one of those too", p.ID)
	}
	return zone, nil
}

// threadKind is the kind of guest a thread runs on, as far as its record knows: "host" for a
// runner on the host, "" when it doesn't know yet.
func threadKind(m *threadMeta) string {
	switch {
	case m.Backend == "local":
		return "host"
	case m.GuestKind != "":
		return m.GuestKind
	case m.SharedGuest:
		return ""
	case m.Runtime == "container":
		if m.GuestEngine != "" {
			return guestKind("container", m.GuestEngine)
		}
		return "container" // rox's default engine; the kind is filled in once rox says
	}
	return m.Runtime
}

// zoneFlag says why a live thread runs outside its project's zone, or "" if it doesn't (or
// isn't known not to). A container on an engine not known yet is only flagged when the zone
// allows no container at all.
func zoneFlag(m *threadMeta, zone []string) string {
	switch m.Status {
	case "destroyed", "destroying", "lost":
		return ""
	}
	if m.Backend != "local" && m.Guest == "" {
		return "" // no guest (yet, or it never came up)
	}
	kind := threadKind(m)
	if kind == "" {
		return ""
	}
	if kind == "container" {
		if slices.ContainsFunc(zone, func(k string) bool { return strings.HasPrefix(k, "container") }) || len(zone) == 0 {
			return ""
		}
	} else if zoneAllows(zone, kind) {
		return ""
	}
	if len(zone) == 0 {
		return "runs on " + kind + ", which an unzoned project doesn't allow (add host to its zone)"
	}
	return "runs on " + kind + ", outside zone " + strings.Join(zone, ", ")
}

// zoneFlagOf is zoneFlag with the thread's project's zone; it takes s.mu, so no thread lock may be held.
func (s *server) zoneFlagOf(m *threadMeta) string {
	return s.threadFlag(m, s.projectZone(m.Project))
}

// threadFlag is why a live thread needs attention: outside its project's zone, or on a kind of
// guest this authority can no longer run (Docker stopped, say). Both are worked out each time,
// so a flag clears when the zone or the capability comes back; neither stops the thread.
func (s *server) threadFlag(m *threadMeta, zone []string) string {
	if s.backend == "local" {
		return "" // a test authority that runs every thread on the host
	}
	if f := zoneFlag(m, zone); f != "" {
		return f
	}
	return capFlag(m, s.capKinds(), s.authName())
}

// capFlag says when a live thread's guest is of a kind its authority's latest check found it
// can't run. Nothing is flagged before the first check, or when the guest's kind isn't known.
func capFlag(m *threadMeta, caps []string, authority string) string {
	if caps == nil {
		return ""
	}
	switch m.Status {
	case "destroyed", "destroying", "lost":
		return ""
	}
	if m.Backend != "local" && m.Guest == "" {
		return ""
	}
	kind := threadKind(m)
	if kind == "" || kind == "container" || slices.Contains(caps, kind) {
		return ""
	}
	return "host " + authority + " can no longer run " + kind
}

// learnGuestKind asks rox what kind of guest a thread got, when its record doesn't say, so
// zone flags are exact. It runs after the guest is up.
func (s *server) learnGuestKind(t *thread) {
	t.mu.Lock()
	m := t.meta
	t.mu.Unlock()
	if m.Guest == "" || m.Backend == "local" || m.GuestKind != "" {
		return
	}
	if m.Runtime != "container" || m.GuestEngine != "" {
		t.mu.Lock()
		t.meta.GuestKind = cmpOr(guestKind(m.Runtime, m.GuestEngine), m.Runtime) // rux chose it, so no need to ask
		t.saveMeta()
		t.mu.Unlock()
		return
	}
	kind, err := inspectGuestKind(s.roxBin, m.Guest)
	if err != nil || kind == "" {
		return
	}
	t.mu.Lock()
	t.meta.GuestKind = kind
	t.saveMeta()
	t.mu.Unlock()
}

// zoneRuntimeUnchecked is a request's runtime for an authority that runs threads on the host
// (--backend local), where neither the zone nor capabilities apply.
func zoneRuntimeUnchecked(want string) (rt, engine string, err error) {
	rt, eng, err := parseRuntime(want)
	return cmpOr(rt, "container"), roxEngine(eng), err
}
