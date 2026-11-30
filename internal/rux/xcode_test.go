package rux

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

func TestXcodeZone(t *testing.T) {
	// macos covers macos:xcode, as container covers every engine.
	for _, tc := range []struct{ in, want []string }{
		{[]string{"macos:xcode"}, []string{"macos:xcode"}},
		{[]string{"MacOS:Xcode", "linux"}, []string{"linux", "macos:xcode"}},
		{[]string{"macos:xcode", "macos"}, []string{"macos"}},
	} {
		if got, err := parseZone(tc.in); err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("parseZone(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	if _, err := parseZone([]string{"linux:xcode"}); err == nil || !strings.Contains(err.Error(), "macos:xcode") {
		t.Errorf("linux:xcode: %v", err)
	}
	for _, tc := range []struct {
		zone []string
		kind string
		want bool
	}{
		{[]string{"macos"}, "macos:xcode", true},
		{[]string{"macos:xcode"}, "macos:xcode", true},
		{[]string{"macos:xcode"}, "macos", false},
		{[]string{"linux"}, "macos:xcode", false},
		{nil, "macos:xcode", true},
	} {
		if got := zoneAllows(tc.zone, tc.kind); got != tc.want {
			t.Errorf("zone %v allows %s = %v", tc.zone, tc.kind, got)
		}
	}
	for _, tc := range []struct{ a, b, want []string }{
		{[]string{"macos"}, []string{"macos:xcode", "linux"}, []string{"macos:xcode"}},
		{[]string{"macos"}, []string{"macos"}, []string{"macos"}},
	} {
		if got, ok := intersectZones(tc.a, tc.b); !ok || !slices.Equal(got, tc.want) {
			t.Errorf("intersectZones(%v, %v) = %v, %v", tc.a, tc.b, got, ok)
		}
	}
	if _, ok := intersectZones([]string{"macos:xcode"}, []string{"linux"}); ok {
		t.Error("macos:xcode and linux share nothing")
	}
}

func TestXcodePickRuntime(t *testing.T) {
	mac := []string{"linux", "macos", "host"}
	xmac := []string{"linux", "macos", "macos:xcode", "host"}
	xcode := placement{rt: "macos", xcode: true}
	for _, tc := range []struct {
		name       string
		zone, caps []string
		want       string
		out        placement
		err        string
	}{
		{"asked for", nil, xmac, "macos:xcode", xcode, ""},
		{"asked for, caps unknown", nil, nil, "macos:xcode", xcode, ""},
		{"zone macos allows it", []string{"macos"}, xmac, "macos:xcode", xcode, ""},
		{"zone xcode only, default", []string{"macos:xcode"}, xmac, "", xcode, ""},
		{"plain macos stays plain", []string{"macos"}, xmac, "", placement{rt: "macos"}, ""},
		{"unzoned default isn't xcode", nil, xmac, "", placement{rt: "linux"}, ""},
		{"xcode zone refuses plain macos", []string{"macos:xcode"}, xmac, "macos", placement{}, "zoned to macos:xcode, so its threads can't run on macos"},
		{"zone refuses xcode", []string{"linux"}, xmac, "macos:xcode", placement{}, "can't run on macos:xcode"},
		{"no Xcode template", nil, mac, "macos:xcode", placement{}, "can't run macos:xcode (it has no macOS template with Xcode; run rox template macos --xcode there)"},
		{"no Mac", []string{"macos:xcode"}, []string{"container:docker", "host"}, "", placement{}, "can't run any of macos:xcode"},
		{"xcode isn't an engine", nil, nil, "container:xcode", placement{}, "unknown container engine"},
	} {
		out, err := pickRuntime(tc.zone, tc.caps, tc.want, false, "acme-app", "mac")
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%s: err %v, want %q", tc.name, err, tc.err)
			}
			continue
		}
		if err != nil || out != tc.out {
			t.Errorf("%s: %+v %v; want %+v", tc.name, out, err, tc.out)
		}
	}
	// The pack places a macos:xcode request only on authorities that report it.
	if got := placeKinds(nil, "macos:xcode", false); !slices.Equal(got, []string{"macos:xcode"}) {
		t.Errorf("placeKinds(macos:xcode) = %v", got)
	}
	if got := placeKinds([]string{"macos"}, "macos", false); !slices.Equal(got, []string{"macos"}) {
		t.Errorf("placeKinds(macos) = %v", got)
	}
	if got := placeKinds([]string{"macos"}, "", false); !slices.Equal(got, []string{"macos", "macos:xcode"}) {
		t.Errorf("placeKinds(zone macos) = %v", got)
	}
}

func TestXcodeZoneFlags(t *testing.T) {
	xc := threadMeta{Status: "idle", Backend: "rox", Guest: "rv-x-0123456789ab", Runtime: "macos", GuestKind: xcodeKind}
	plain := threadMeta{Status: "idle", Backend: "rox", Guest: "rv-x-0123456789ab", Runtime: "macos"}
	if f := zoneFlag(&xc, []string{"macos"}); f != "" {
		t.Errorf("xcode in zone macos: %q", f)
	}
	if f := zoneFlag(&plain, []string{"macos:xcode"}); f != "runs on macos, outside zone macos:xcode" {
		t.Errorf("plain macos in an xcode zone: %q", f)
	}
	if f := capFlag(&xc, []string{"macos", "host"}, "mac"); f != "host mac can no longer run macos:xcode" {
		t.Errorf("lost the Xcode template: %q", f)
	}
}

func stubXcodeTemplate(t *testing.T, name string, err error) *int {
	t.Helper()
	old := xcodeTemplate
	calls := 0
	xcodeTemplate = func(string) (string, error) { calls++; return name, err }
	t.Cleanup(func() { xcodeTemplate = old })
	return &calls
}

func TestWithXcode(t *testing.T) {
	stubXcodeTemplate(t, "rox-macos-xcode", nil)
	kinds, missing := withXcode([]string{"container:docker", "linux", "macos", "fly", "host"}, map[string]string{}, "rox")
	if !slices.Equal(kinds, []string{"container:docker", "linux", "macos", "macos:xcode", "fly", "host"}) || len(missing) != 0 {
		t.Errorf("with a template: %v %v", kinds, missing)
	}
	kinds, missing = withXcode([]string{"container:docker", "host"}, map[string]string{"macos": "tart isn't installed"}, "rox")
	if slices.Contains(kinds, xcodeKind) || missing[xcodeKind] != "tart isn't installed" {
		t.Errorf("no tart: %v %v", kinds, missing)
	}
	stubXcodeTemplate(t, "", errors.New("no macOS template with Xcode (run rox template macos --xcode)"))
	kinds, missing = withXcode([]string{"macos", "host"}, nil, "rox")
	if slices.Contains(kinds, xcodeKind) || !strings.Contains(missing[xcodeKind], "rox template macos --xcode") {
		t.Errorf("no template: %v %v", kinds, missing)
	}
}

func TestPickXcodeTemplate(t *testing.T) {
	var list roxTemplates
	list.Macos = append(list.Macos,
		struct {
			Name    string `json:"name"`
			Xcode   bool   `json:"xcode"`
			Default bool   `json:"default"`
		}{"rox-macos", false, true},
		struct {
			Name    string `json:"name"`
			Xcode   bool   `json:"xcode"`
			Default bool   `json:"default"`
		}{"ios", true, false})
	if name, err := pickXcodeTemplate(list); err != nil || name != "ios" {
		t.Errorf("%s %v", name, err)
	}
	list.Macos = list.Macos[:1]
	if _, err := pickXcodeTemplate(list); err == nil {
		t.Error("no xcode template should be an error")
	}
}

// The real rox template ls --json, read by rux's xcodeTemplate.
func TestXcodeTemplateReadsRox(t *testing.T) {
	dir := t.TempDir()
	bin := dir + "/rox"
	script := "#!/bin/sh\n[ \"$*\" = 'template ls --json' ] || exit 2\n" +
		`echo '{"schema":1,"macos":[{"name":"rox-macos","default":true,"xcode":false},{"name":"rox-macos-xcode","xcode":true,"default":false}]}'` + "\n"
	writeExec(t, bin, script)
	if name, err := xcodeTemplate(bin); err != nil || name != "rox-macos-xcode" {
		t.Errorf("%q %v", name, err)
	}
	writeExec(t, bin, "#!/bin/sh\necho 'unknown command' >&2; exit 1\n")
	if _, err := xcodeTemplate(bin); err == nil || !strings.Contains(err.Error(), "update rox") {
		t.Errorf("old rox: %v", err)
	}
}

func TestXcodeResources(t *testing.T) {
	big := authapi.HostInfo{CPUs: 12, Mem: 32 << 30}
	small := authapi.HostInfo{CPUs: 4, Mem: 8 << 30}
	for _, tc := range []struct {
		cpus   int
		memory string
		host   authapi.HostInfo
		wantC  int
		wantM  string
	}{
		{0, "", big, 6, "12G"},
		{0, "", authapi.HostInfo{}, 6, "12G"}, // size unknown
		{0, "", small, 0, ""},                 // Tart's defaults: the host has no room for more
		{0, "", authapi.HostInfo{CPUs: 8, Mem: 12 << 30}, 6, "8G"},
		{8, "16G", big, 8, "16G"}, // the thread's or project's own size wins
	} {
		if c, m := xcodeResources(tc.cpus, tc.memory, tc.host); c != tc.wantC || m != tc.wantM {
			t.Errorf("xcodeResources(%d, %q, %+v) = %d, %q; want %d, %q", tc.cpus, tc.memory, tc.host, c, m, tc.wantC, tc.wantM)
		}
	}
}

// A macos:xcode thread runs rox up macos --image TEMPLATE with the Xcode size, and checks simctl
// before the runner.
func TestXcodeThreadRoxUp(t *testing.T) {
	s, log := zonedServer(t, "macos:xcode")
	pid := projectIDFor("https://github.com/acme/app.git")
	s.caps.kinds = []string{"linux", "macos", "macos:xcode", "host"}
	stubXcodeTemplate(t, "rox-macos-xcode", nil)
	old := hostResources
	hostResources = func(*server) authapi.HostInfo { return authapi.HostInfo{CPUs: 10, Mem: 64 << 30} }
	t.Cleanup(func() { hostResources = old })

	th, err := s.createThread(createReq{Project: pid, Prompt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "rox up and the runner", func() bool { return strings.Contains(readLog(log), "|exec ") })
	up, start, _ := strings.Cut(readLog(log), "\n")
	for _, want := range []string{"up macos ", "--image rox-macos-xcode", "--cpus 6", "--memory 12G"} {
		if !strings.Contains(up, want) {
			t.Errorf("rox up lacks %q: %s", want, up)
		}
	}
	if strings.Contains(up, "simctl") || strings.Contains(up, " -- ") {
		t.Errorf("rox up carries the runner or its check: %s", up)
	}
	// The check runs in the foreground of rox exec's script, before nohup starts the runner.
	check, runner, ok := strings.Cut(start, "nohup")
	if !ok || !strings.Contains(check, "xcrun simctl help") || !strings.Contains(check, xcodeCheckFailed) || strings.Contains(runner, "simctl") {
		t.Errorf("runner start: %s", start)
	}
	m := th.view()
	if m.Runtime != "macos" || m.GuestKind != xcodeKind || m.GuestImage != "rox-macos-xcode" || m.CPUs != 6 || m.Memory != "12G" {
		t.Errorf("meta: %+v", m)
	}

	// The thread's own size wins; plain macos gets neither the image nor the check.
	s.projects[pid].Zone = []string{"macos"}
	th2, err := s.createThread(createReq{Project: pid, Prompt: "y", Runtime: "macos:xcode", Memory: "16G"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "second rox up", func() bool { return th2.view().GuestImage != "" })
	if m := th2.view(); m.Memory != "16G" || m.CPUs != 6 {
		t.Errorf("own size: %+v", m)
	}
	if _, err := s.createThread(createReq{Project: pid, Prompt: "z", Runtime: "macos"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "third rox up", func() bool { return strings.Count(readLog(log), "up macos ") == 3 })
	waitFor(t, "third runner", func() bool { return strings.Count(readLog(log), "|exec ") == 3 })
	var last string
	for _, l := range strings.Split(strings.TrimSpace(readLog(log)), "\n") {
		if strings.Contains(l, "|up macos ") {
			last = l
		}
	}
	if strings.Contains(last, "--image") || strings.Contains(last, "--memory") {
		t.Errorf("plain macos: %s", last)
	}
	if n := strings.Count(readLog(log), "if ! xcrun simctl help"); n != 2 {
		t.Errorf("simctl checked in %d runner starts, want the 2 Xcode ones: %s", n, readLog(log))
	}
}

// No Xcode template when the guest starts: the thread fails with a clear error, not a plain macOS guest.
func TestXcodeThreadWithoutTemplate(t *testing.T) {
	s, log := zonedServer(t)
	pid := projectIDFor("https://github.com/acme/app.git")
	stubXcodeTemplate(t, "", errors.New("no macOS template with Xcode (run rox template macos --xcode)"))
	th, err := s.createThread(createReq{Project: pid, Prompt: "x", Runtime: "macos:xcode"}) // caps unknown: allowed
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "failed", func() bool { return th.view().Status == "failed" })
	if strings.Contains(readLog(log), "up ") {
		t.Errorf("rox up ran: %s", readLog(log))
	}
	if !strings.Contains(eventsText(th), "needs a macOS guest with Xcode, and no macOS template with Xcode") {
		t.Errorf("events: %s", eventsText(th))
	}
}

// The guest's simctl check fails: the error says so.
func TestXcodeSimctlCheckFails(t *testing.T) {
	s, _ := zonedServer(t, "macos:xcode")
	// rox up succeeds; rox exec runs the check in the foreground, so its failure is exec's.
	writeExec(t, s.roxBin, "#!/bin/sh\ncase \"$1\" in\nup) echo \"Started "+fakeGuest+"\"; exit 0 ;;\n"+
		"exec) case \"$*\" in *nohup*) echo \""+xcodeCheckFailed+": xcrun simctl help failed\" >&2; exit 1 ;; esac ;;\nesac\nexit 0\n")
	pid := projectIDFor("https://github.com/acme/app.git")
	stubXcodeTemplate(t, "rox-macos-xcode", nil)
	th, err := s.createThread(createReq{Project: pid, Prompt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "failed", func() bool { return th.view().Status == "failed" })
	if text := eventsText(th); !strings.Contains(text, "couldn't start the runner in "+fakeGuest+": "+xcodeCheckFailed+" from template rox-macos-xcode") ||
		!strings.Contains(text, "Rebuild it with rox template macos --xcode --name rox-macos-xcode") || strings.Contains(text, "hasn't connected") {
		t.Errorf("events: %s", text)
	}
}

func writeExec(t *testing.T, path, script string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// eventsText is a thread's events so far, as one string.
func eventsText(th *thread) string {
	th.mu.Lock()
	defer th.mu.Unlock()
	var b strings.Builder
	for _, e := range th.events {
		b.Write(e)
		b.WriteByte('\n')
	}
	return b.String()
}

// The simctl check leads runnerScript, before nohup, so a failure is rox exec's status and
// output (provisionRox and wakeThread both see it). A shared guest isn't checked.
func TestXcodeCheckRunsBeforeTheRunner(t *testing.T) {
	s := dirServer(t)
	m := threadMeta{ID: "t1", Token: "tok", GuestKind: xcodeKind}
	script := s.runnerScript(&m, "macos", runnerLog(&m))
	check, runner, ok := strings.Cut(script, "nohup ")
	if !ok || !strings.HasPrefix(check, "if ! xcrun simctl help") || !strings.Contains(check, "exit 1") || strings.Contains(runner, "simctl") {
		t.Errorf("script: %s", script)
	}
	if strings.Contains(s.runnerCommand(&m, "macos"), "simctl") {
		t.Error("the runner command itself still checks simctl, in the background where nobody reads it")
	}
	m.SharedGuest = true
	if script := s.runnerScript(&m, "macos", runnerLog(&m)); strings.Contains(script, "simctl") {
		t.Errorf("shared guest checked: %s", script)
	}
	m.SharedGuest, m.GuestKind = false, "macos"
	if script := s.runnerScript(&m, "macos", runnerLog(&m)); strings.Contains(script, "simctl") {
		t.Errorf("plain macos checked: %s", script)
	}
}
