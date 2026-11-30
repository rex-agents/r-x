package rux

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

func TestValidResources(t *testing.T) {
	for _, tc := range []struct {
		cpus      int
		mem, want string
		bad       bool
	}{
		{0, "", "", false},
		{4, "8G", "8G", false},
		{1, " 512m ", "512M", false},
		{2, "1t", "1T", false},
		{-1, "", "", true},
		{0, "8", "", true},
		{0, "8GB", "", true},
		{0, "G", "", true},
		{0, "0G", "", true},
		{0, "-8G", "", true},
		{0, "99999999999999999999G", "", true},
	} {
		c, m, err := validResources(tc.cpus, tc.mem)
		if (err != nil) != tc.bad || (!tc.bad && (c != tc.cpus || m != tc.want)) {
			t.Errorf("validResources(%d, %q) = %d, %q, %v", tc.cpus, tc.mem, c, m, err)
		}
	}
	if memoryBytes("8G") != 8<<30 || memoryBytes("512M") != 512<<20 || memoryBytes("x") != 0 {
		t.Error("memoryBytes")
	}
}

func TestCheckResourcesApplies(t *testing.T) {
	for _, req := range []createReq{
		{CPUs: 2, Guest: "spare"},
		{Memory: "8G", Placement: authapi.Placement{Local: true}},
		{CPUs: 2, Runtime: "railway"},
		{Memory: "lots"},
		{DefaultMemory: "lots"},
	} {
		if err := checkResources(&req, req.Placement.Local); err == nil || errorCode(err) != 400 {
			t.Errorf("%+v: %v", req, err)
		}
	}
	// A project's defaults go only where they apply, and never over the request's own.
	p := &project{CPUs: 2, Memory: "6G"}
	for _, tc := range []struct {
		req  createReq
		cpus int
		mem  string
	}{
		{createReq{}, 2, "6G"},
		{createReq{CPUs: 8}, 8, "6G"},
		{createReq{Memory: "1G"}, 2, "1G"},
		{createReq{Guest: "spare"}, 0, ""},
		{createReq{Runtime: "railway"}, 0, ""},
		{createReq{Placement: authapi.Placement{Local: true}}, 0, ""},
	} {
		projectResources(&tc.req, p)
		applyDefaults(&tc.req, tc.req.Placement.Local)
		if tc.req.CPUs != tc.cpus || tc.req.Memory != tc.mem {
			t.Errorf("%+v: got %d %q", tc.req, tc.req.CPUs, tc.req.Memory)
		}
	}
}

func TestRoxResourceArgs(t *testing.T) {
	for _, tc := range []struct {
		runtime string
		cpus    int
		mem     string
		want    string
	}{
		{"container", 0, "", "--memory 4G"}, // today's default
		{"container", 4, "8G", "--cpus 4 --memory 8G"},
		{"linux", 0, "", ""}, // rox's own defaults
		{"macos", 6, "", "--cpus 6"},
		{"fly", 0, "2G", "--memory 2G"},
	} {
		if got := strings.Join(roxResourceArgs(tc.runtime, tc.cpus, tc.mem, "4G"), " "); got != tc.want {
			t.Errorf("%s %d %q: %q, want %q", tc.runtime, tc.cpus, tc.mem, got, tc.want)
		}
	}
}

// bigHost makes the fit check see a host of this size.
func bigHost(t *testing.T, cpus int, mem uint64) {
	old := hostResources
	hostResources = func(*server) authapi.HostInfo { return authapi.HostInfo{CPUs: cpus, Mem: mem} }
	t.Cleanup(func() { hostResources = old })
}

func resourceServer(t *testing.T) (*server, string) {
	s := dirServer(t)
	log := fakeRoxOK(t, s)
	return s, log
}

func TestThreadResourcesReachRox(t *testing.T) {
	bigHost(t, 16, 64<<30)
	s, log := resourceServer(t)
	t.Cleanup(func() { settle(t, s) })
	th, err := s.createThread(createReq{Repo: "acme/app", Prompt: "big build", CPUs: 4, Memory: "8g"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "rox up", func() bool { return strings.Contains(readLog(log), "up ") })
	args := readLog(log)
	if !strings.Contains(args, "up container --no-project") || !strings.Contains(args, "--cpus 4 --memory 8G\n") {
		t.Errorf("rox up args:\n%s", args)
	}
	if strings.Contains(args, "--memory 1g") {
		t.Errorf("the authority's default memory was passed too:\n%s", args)
	}
	if m := th.view(); m.CPUs != 4 || m.Memory != "8G" {
		t.Errorf("meta: %d %q", m.CPUs, m.Memory)
	}
	// Saved with the thread.
	b, _ := json.Marshal(th.view())
	if !strings.Contains(string(b), `"cpus":4`) || !strings.Contains(string(b), `"memory":"8G"`) {
		t.Errorf("view: %s", b)
	}
	if sum := s.summaryOf(th); sum.CPUs != 4 || sum.Memory != "8G" {
		t.Errorf("summary: %+v", sum)
	}
	if !strings.Contains(th.condensed(1000), "4 CPUs, 8G memory") {
		t.Errorf("read_thread header: %q", th.condensed(200))
	}
}

func TestThreadResourcesDefault(t *testing.T) {
	s, log := resourceServer(t)
	t.Cleanup(func() { settle(t, s) })
	th, err := s.createThread(createReq{Repo: "acme/app", Prompt: "small"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "rox up", func() bool { return strings.Contains(readLog(log), "up ") })
	args := readLog(log)
	if !strings.Contains(args, "--memory 1g") || strings.Contains(args, "--cpus") {
		t.Errorf("rox up without a size should keep today's defaults:\n%s", args)
	}
	if m := th.view(); m.CPUs != 0 || m.Memory != "" {
		t.Errorf("meta: %d %q", m.CPUs, m.Memory)
	}
}

func TestThreadResourcesProjectDefaults(t *testing.T) {
	bigHost(t, 16, 64<<30)
	s, log := resourceServer(t)
	t.Cleanup(func() { settle(t, s) })
	s.mu.Lock()
	p := s.ensureProjectLocked("https://github.com/acme/app.git")
	p.CPUs, p.Memory = 2, "6G"
	s.mu.Unlock()
	th, err := s.createThread(createReq{Project: p.ID, Prompt: "uses the project's size", Memory: "3G"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "rox up", func() bool { return strings.Contains(readLog(log), "up ") })
	if args := readLog(log); !strings.Contains(args, "--cpus 2 --memory 3G\n") {
		t.Errorf("rox up args:\n%s", args)
	}
	if m := th.view(); m.CPUs != 2 || m.Memory != "3G" {
		t.Errorf("meta: %d %q", m.CPUs, m.Memory)
	}
	// An existing guest isn't sized, so the project's defaults don't get in its way.
	if _, err := s.createThread(createReq{Project: p.ID, Prompt: "x", Guest: "spare"}); err != nil {
		t.Errorf("existing guest with project defaults: %v", err)
	}
}

func TestThreadResourcesMustFit(t *testing.T) {
	bigHost(t, 2, 4<<30)
	s, log := resourceServer(t)
	t.Cleanup(func() { settle(t, s) })
	for _, req := range []createReq{{Prompt: "x", CPUs: 4}, {Prompt: "x", Memory: "8G"}} {
		_, err := s.createThread(req)
		if err == nil || errorCode(err) != 400 || !strings.Contains(err.Error(), "asked for") {
			t.Errorf("%+v: %v", req, err)
		}
	}
	if _, err := s.createThread(createReq{Prompt: "x", CPUs: 2, Memory: "4G"}); err != nil {
		t.Errorf("a guest the size of the host: %v", err)
	}
	waitFor(t, "rox up", func() bool { return strings.Contains(readLog(log), "up ") })
	if n := countCalls(log, "up"); n != 1 {
		t.Errorf("rox up ran %d times; requests that don't fit mustn't start guests", n)
	}
}

func TestStartThreadToolResources(t *testing.T) {
	bigHost(t, 16, 64<<30)
	s, log := resourceServer(t)
	t.Cleanup(func() { settle(t, s) })
	var schema map[string]any
	for _, tool := range managerTools {
		if tool.Name == "start_thread" {
			schema = tool.InputSchema["properties"].(map[string]any)
		}
	}
	if c, _ := schema["cpus"].(map[string]any); c["type"] != "integer" {
		t.Errorf("start_thread cpus schema: %v", schema["cpus"])
	}
	if m, _ := schema["memory"].(map[string]any); m["type"] != "string" {
		t.Errorf("start_thread memory schema: %v", schema["memory"])
	}
	mgr, err := s.createThread(createReq{Repo: "acme/app", Prompt: "manage", Kind: "manager"})
	if err != nil {
		t.Fatal(err)
	}
	call := func(name string, args map[string]any) (string, error) {
		raw, _ := json.Marshal(args)
		out, err := s.callManagerTool(mgr, name, raw)
		if err != nil {
			return "", err
		}
		return out[0].(map[string]any)["text"].(string), nil
	}
	if _, err := call("start_thread", map[string]any{"prompt": "x", "memory": "8 gigs"}); err == nil || !strings.Contains(err.Error(), "memory must be") {
		t.Errorf("bad memory: %v", err)
	}
	if _, err := call("start_thread", map[string]any{"prompt": "x", "cpus": -2}); err == nil || !strings.Contains(err.Error(), "cpus must be") {
		t.Errorf("bad cpus: %v", err)
	}
	if _, err := call("start_thread", map[string]any{"prompt": "x", "cpus": "four"}); err == nil {
		t.Error("cpus as a string should be refused")
	}
	if _, err := call("start_thread", map[string]any{"prompt": "heavy", "title": "heavy", "cpus": 4, "memory": "8G"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the worker's rox up", func() bool { return strings.Contains(readLog(log), "--cpus 4 --memory 8G\n") })
	text, err := call("list_threads", nil)
	if err != nil || !strings.Contains(text, `"heavy" · `) || !strings.Contains(text, "4 CPUs, 8G memory") {
		t.Errorf("list_threads: %v\n%s", err, text)
	}
}

func TestProjectResourceSettings(t *testing.T) {
	s := dirServer(t)
	s.mu.Lock()
	p := s.ensureProjectLocked("https://github.com/acme/app.git")
	s.mu.Unlock()
	patch := func(body string) int {
		r := httptest.NewRequest("PATCH", "/api/projects/"+p.ID, strings.NewReader(body))
		r.SetPathValue("id", p.ID)
		w := httptest.NewRecorder()
		s.handleProjectUpdate(w, r)
		return w.Code
	}
	if c := patch(`{"cpus": 4, "memory": "8g"}`); c != 200 {
		t.Fatalf("patch: %d", c)
	}
	if p.CPUs != 4 || p.Memory != "8G" {
		t.Errorf("saved %d %q", p.CPUs, p.Memory)
	}
	for _, bad := range []string{`{"memory": "8 GB"}`, `{"cpus": -1}`} {
		if c := patch(bad); c != 400 {
			t.Errorf("%s: %d", bad, c)
		}
	}
	if p.CPUs != 4 || p.Memory != "8G" {
		t.Errorf("a bad patch changed the defaults: %d %q", p.CPUs, p.Memory)
	}
	if c := patch(`{"cpus": 0, "memory": ""}`); c != 200 || p.CPUs != 0 || p.Memory != "" {
		t.Errorf("clearing: %d %d %q", c, p.CPUs, p.Memory)
	}
}

// settle waits for every thread's rox up to finish, so nothing writes to the temp dir after the test.
func settle(t *testing.T, s *server) {
	t.Helper()
	waitFor(t, "guests to come up", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, th := range s.threads {
			th.mu.Lock()
			st := th.meta.Status
			th.mu.Unlock()
			if st == "provisioning" {
				return false
			}
		}
		return true
	})
}

// A request's size travels with it to the authority it's placed on, the project's defaults
// too, and the pack refuses a size no authority has.
func TestThreadResourcesPlacedRemotely(t *testing.T) {
	rix := &fakeRix{vals: map[string]string{"ANTHROPIC_API_KEY": "sk-ant-api03-FAKE"}}
	a := newTestAuthority(t, "a", &hostVault{base: rix, local: newLocalVault()})
	b := newTestAuthority(t, "b", rix)
	log := fakeRoxOK(t, b.s)
	t.Cleanup(func() { settle(t, b.s); settle(t, a.s) })
	ctx := context.Background()
	if err := a.s.node.Create(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "a leads", 10*time.Second, func() bool { return a.s.node.IsLeader() })
	waitUntil(t, "invite", 10*time.Second, func() bool { _, _, err := a.s.node.Invite(); return err == nil })
	code, _, _ := a.s.node.Invite()
	if err := b.s.node.Join(ctx, a.qURL, code); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "both authorities up", 15*time.Second, func() bool {
		p := a.pack(t)
		up := 0
		for _, x := range p.Authorities {
			if x.Status == "up" && x.Host.CPUs > 0 {
				up++
			}
		}
		return up == 2
	})

	st, tb := a.createThread(t, `{"repo":"acme/app","prompt":"heavy","cpus":1,"memory":"512m","placement":{"authority":"b"}}`)
	if st != 201 || tb["authority"] != "b" || tb["cpus"] != float64(1) || tb["memory"] != "512M" {
		t.Fatalf("create on b: %d %v", st, tb)
	}
	if th := b.s.get(tb["id"].(string)); th == nil || th.view().CPUs != 1 || th.view().Memory != "512M" {
		t.Fatalf("thread on b: %+v", th)
	}
	waitFor(t, "rox up on b", func() bool { return strings.Contains(readLog(log), "--cpus 1 --memory 512M\n") })

	// A sub-agent started from a, on b, gets a's project defaults, which b doesn't have.
	st, ta := a.createThread(t, `{"repo":"acme/app","prompt":"parent","placement":{"authority":"a"}}`)
	if st != 201 {
		t.Fatalf("create on a: %d %v", st, ta)
	}
	parent := a.s.get(ta["id"].(string))
	a.s.mu.Lock()
	a.s.projects[parent.meta.Project].Memory = "768M"
	a.s.mu.Unlock()
	if _, err := a.s.callManagerTool(parent, "start_thread", json.RawMessage(`{"prompt":"child","authority":"b","cpus":1}`)); err != nil {
		t.Fatal(err)
	}
	var child *thread
	waitUntil(t, "the child on b", 5*time.Second, func() bool {
		b.s.mu.Lock()
		defer b.s.mu.Unlock()
		for _, x := range b.s.threads {
			if x.meta.Parent == parent.meta.ID {
				child = x
			}
		}
		return child != nil
	})
	if m := child.view(); m.CPUs != 1 || m.Memory != "768M" {
		t.Errorf("child's size: %d %q", m.CPUs, m.Memory)
	}
	waitFor(t, "the child's rox up", func() bool { return strings.Contains(readLog(log), "--cpus 1 --memory 768M\n") })

	// Too big for every authority, pinned or not: a clear error, and no guest.
	for _, body := range []string{`{"prompt":"x","cpus":100000,"placement":{"authority":"b"}}`, `{"prompt":"x","memory":"100000T"}`} {
		st, out := a.createThread(t, body)
		if st != 400 || !strings.Contains(out["error"].(string), "CPUs and memory") {
			t.Errorf("%s: %d %v", body, st, out)
		}
	}
	if n := countCalls(log, "up"); n != 2 {
		t.Errorf("rox up ran %d times on b, want 2", n)
	}
}

// A zone picks the runtime; the size applies to it, and the project's defaults only where a size can.
func TestZonedThreadResources(t *testing.T) {
	bigHost(t, 16, 64<<30)
	s, log := zonedServer(t, "container:podman")
	t.Cleanup(func() { settle(t, s) })
	pid := projectIDFor("https://github.com/acme/app.git")
	s.mu.Lock()
	s.projects[pid].CPUs, s.projects[pid].Memory = 2, "6G"
	s.mu.Unlock()
	th, err := s.createThread(createReq{Project: pid, Prompt: "x", Memory: "3G"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "rox up", func() bool { return strings.Contains(readLog(log), "up ") })
	if args := readLog(log); !strings.Contains(args, "up container ") || !strings.Contains(args, "--cpus 2 --memory 3G --engine podman") {
		t.Errorf("rox up: %s", args)
	}
	if m := th.view(); m.CPUs != 2 || m.Memory != "3G" || m.GuestEngine != "podman" {
		t.Errorf("meta: %+v", m)
	}
	// A host-only zone: the project's defaults don't apply, and a size of its own is refused.
	s.mu.Lock()
	s.projects[pid].Zone = []string{"host"}
	s.mu.Unlock()
	th2, err := s.createThread(createReq{Project: pid, Prompt: "on the host"})
	if err != nil || th2.meta.Backend != "local" || th2.meta.CPUs != 0 || th2.meta.Memory != "" {
		t.Fatalf("host-only zone with project defaults: %v %+v", err, th2)
	}
	settled(t, th2)
	if _, err := s.createThread(createReq{Project: pid, Prompt: "x", CPUs: 4}); err == nil || !strings.Contains(err.Error(), "unsandboxed") {
		t.Errorf("host-only zone with a size: %v", err)
	}
	// Placed defaults (from another authority) are applied the same way.
	req := createReq{Project: pid, Prompt: "placed", DefaultCPUs: 3, DefaultMemory: "5G", Zone: []string{"host"}}
	if th3, err := s.createThread(req); err != nil || th3.meta.CPUs != 0 {
		t.Errorf("placed defaults on the host: %v", err)
	} else {
		settled(t, th3)
	}
}

// A zoned project asking for more memory than the only capable authority has is refused before
// any guest starts; the authority that can't run its kind isn't considered however big it is.
func TestZonedResourcesPlacedRemotely(t *testing.T) {
	rix := &fakeRix{vals: map[string]string{"ANTHROPIC_API_KEY": "sk-ant-api03-FAKE"}}
	homeDir(t)
	a := newTestAuthority(t, "a", &hostVault{base: rix, local: newLocalVault()})
	b := newTestAuthority(t, "b", rix)
	a.s.caps.kinds = []string{"container:docker", "host"} // a can't run linux VMs
	b.s.caps.kinds = []string{"linux", "host"}            // b can
	log := fakeRoxOK(t, b.s)
	t.Cleanup(func() { settle(t, b.s); settle(t, a.s) })
	if err := a.s.node.Create(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "a leads", 10*time.Second, func() bool { return a.s.node.IsLeader() })
	waitUntil(t, "invite", 10*time.Second, func() bool { _, _, err := a.s.node.Invite(); return err == nil })
	code, _, _ := a.s.node.Invite()
	if err := b.s.node.Join(context.Background(), a.qURL, code); err != nil {
		t.Fatal(err)
	}
	var bMem uint64
	waitUntil(t, "both authorities up with their capabilities", 15*time.Second, func() bool {
		n := 0
		for _, x := range a.pack(t).Authorities {
			if x.Status == "up" && len(x.Host.Caps) > 0 && x.Host.Mem > 0 {
				n++
				if x.Name == "b" {
					bMem = x.Host.Mem
				}
			}
		}
		return n == 2
	})
	repo, _ := normalizeRepo("acme/app")
	a.s.mu.Lock()
	p := a.s.ensureProjectLocked(repo)
	p.Zone, p.CPUs = []string{"linux"}, 1
	a.s.mu.Unlock()

	// More memory than b has: refused, naming b (the only host that can run linux).
	tooBig := fmt.Sprintf("%dG", bMem>>30+64)
	st, out := a.createThread(t, `{"repo":"acme/app","prompt":"x","memory":"`+tooBig+`"}`)
	if msg, _ := out["error"].(string); st != 400 || !strings.Contains(msg, "CPUs and memory") || !strings.Contains(msg, "b has") || strings.Contains(msg, "a has") {
		t.Errorf("too big for the only capable host: %d %v", st, out)
	}
	// One that fits goes to b, on linux, with the project's CPUs and its own memory.
	st, out = a.createThread(t, `{"repo":"acme/app","prompt":"x","memory":"512M"}`)
	if st != 201 || out["authority"] != "b" || out["runtime"] != "linux" || out["cpus"] != float64(1) || out["memory"] != "512M" {
		t.Fatalf("placed: %d %v", st, out)
	}
	waitFor(t, "rox up on b", func() bool { return strings.Contains(readLog(log), "up linux") })
	if args := readLog(log); !strings.Contains(args, "--cpus 1 --memory 512M\n") || countCalls(log, "up") != 1 {
		t.Errorf("rox up on b: %s", args)
	}
}

// A thread created by project id lands on an authority without the project: the project's repo,
// branch, zone and size travel with it, and that authority adopts the repo's project, applying
// its own zone for it once it has one.
func TestProjectIDPlacedRemotely(t *testing.T) {
	rix := &fakeRix{vals: map[string]string{"ANTHROPIC_API_KEY": "sk-ant-api03-FAKE"}}
	homeDir(t)
	a := newTestAuthority(t, "a", &hostVault{base: rix, local: newLocalVault()})
	b := newTestAuthority(t, "b", rix)
	a.s.caps.kinds = []string{"container:docker", "host"} // a can't run linux VMs
	b.s.caps.kinds = []string{"linux", "host"}            // b can
	log := fakeRoxOK(t, b.s)
	t.Cleanup(func() { settle(t, b.s); settle(t, a.s) })
	if err := a.s.node.Create(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "a leads", 10*time.Second, func() bool { return a.s.node.IsLeader() })
	waitUntil(t, "invite", 10*time.Second, func() bool { _, _, err := a.s.node.Invite(); return err == nil })
	code, _, _ := a.s.node.Invite()
	if err := b.s.node.Join(context.Background(), a.qURL, code); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "both authorities up with their capabilities", 15*time.Second, func() bool {
		n := 0
		for _, x := range a.pack(t).Authorities {
			if x.Status == "up" && len(x.Host.Caps) > 0 && x.Host.Mem > 0 {
				n++
			}
		}
		return n == 2
	})
	repo, _ := normalizeRepo("acme/app")
	a.s.mu.Lock()
	p := a.s.ensureProjectLocked(repo)
	p.Branch, p.Zone, p.CPUs, p.Memory = "dev", []string{"linux"}, 1, "512M"
	pid := p.ID
	a.s.mu.Unlock()
	b.s.mu.Lock()
	hasIt := b.s.projects[pid] != nil
	b.s.mu.Unlock()
	if hasIt {
		t.Fatal("b has the project already")
	}

	st, out := a.createThread(t, `{"project":"`+pid+`","prompt":"x"}`)
	if st != 201 || out["authority"] != "b" || out["project"] != pid || out["repo"] != repo || out["branch"] != "dev" ||
		out["runtime"] != "linux" || out["cpus"] != float64(1) || out["memory"] != "512M" {
		t.Fatalf("placed by project id: %d %v", st, out)
	}
	waitFor(t, "rox up on b", func() bool { return strings.Contains(readLog(log), "up linux") })
	if args := readLog(log); !strings.Contains(args, "--cpus 1 --memory 512M\n") {
		t.Errorf("rox up on b: %s", args)
	}
	b.s.mu.Lock()
	bp := b.s.projects[pid]
	if bp == nil || bp.Repo != repo {
		t.Errorf("b's project: %+v", bp)
	} else {
		bp.Zone = []string{"container:docker"} // b's own zone for it, which shares nothing with a's
	}
	b.s.mu.Unlock()

	// b's own zone applies too.
	st, out = a.createThread(t, `{"project":"`+pid+`","prompt":"y"}`)
	if msg, _ := out["error"].(string); st == 201 || !strings.Contains(msg, "share no guest type") {
		t.Errorf("b's zone not applied: %d %v", st, out)
	}
	// A project neither has: 404, from a.
	if st, out := a.createThread(t, `{"project":"nope","prompt":"z"}`); st != 404 {
		t.Errorf("unknown project: %d %v", st, out)
	}
	if n := countCalls(log, "up"); n != 1 {
		t.Errorf("rox up ran %d times on b, want 1", n)
	}
}
