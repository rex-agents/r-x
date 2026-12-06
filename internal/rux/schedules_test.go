package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

func TestParseCron(t *testing.T) {
	loc := time.Local
	at := func(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, loc) }
	from := at(2026, 12, 5, 10, 7) // a Saturday
	for _, c := range []struct {
		spec string
		want time.Time
	}{
		{"*/15 * * * *", at(2026, 12, 5, 10, 15)},
		{"0 9 * * mon-fri", at(2026, 12, 7, 9, 0)},
		{"@daily", at(2026, 12, 6, 0, 0)},
		{"@hourly", at(2026, 12, 5, 11, 0)},
		{"30 8 1 * *", at(2027, 1, 1, 8, 30)},
		{"0 12 * jan sun", at(2027, 1, 3, 12, 0)},
		{"0 0 13 * fri", at(2026, 12, 11, 0, 0)}, // day-of-month OR day-of-week
		{"5,10 10 * * *", at(2026, 12, 5, 10, 10)},
		{"0 0 * * 7", at(2026, 12, 6, 0, 0)}, // 7 is Sunday
	} {
		spec, err := parseCron(c.spec)
		if err != nil {
			t.Fatalf("%s: %v", c.spec, err)
		}
		if got := spec.next(from, time.Time{}); !got.Equal(c.want) {
			t.Errorf("%s: next %v, want %v", c.spec, got, c.want)
		}
	}
	every, err := parseCron("@every 2h")
	if err != nil {
		t.Fatal(err)
	}
	if got := every.next(from, from.Add(-30*time.Minute)); !got.Equal(from.Add(90 * time.Minute)) {
		t.Errorf("@every counts from the last run: %v", got)
	}
	if got := every.next(from, time.Time{}); !got.Equal(from.Add(2 * time.Hour)) {
		t.Errorf("@every with no run counts from now: %v", got)
	}
	for _, bad := range []string{"", "* * * *", "60 * * * *", "* * * * mon-", "5-1 * * * *", "@every 10s", "@sometimes", "*/0 * * * *"} {
		if _, err := parseCron(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

// scheduleServer is a server with a project and a test clock.
func scheduleServer(t *testing.T) (*server, *project) {
	t.Helper()
	s, _ := resourceServer(t)
	t.Cleanup(func() { settle(t, s) })
	s.tools.leaderVault = func() bool { return true } // no rix needed to list secret names
	s.mu.Lock()
	p := s.ensureProjectLocked("https://github.com/acme/app.git")
	s.mu.Unlock()
	now := time.Date(2026, 12, 5, 10, 7, 0, 0, time.Local)
	save := scheduleNow
	scheduleNow = func() time.Time { return now }
	t.Cleanup(func() { scheduleNow = save })
	return s, p
}

func addSchedule(t *testing.T, s *server, sc authapi.Schedule) authapi.Schedule {
	t.Helper()
	out, err := s.scheduleLocal(context.Background(), authapi.ScheduleOp{Op: "add", Schedule: &sc})
	if err != nil {
		t.Fatal(err)
	}
	return out.(authapi.Schedule)
}

func TestSchedulesStore(t *testing.T) {
	s, p := scheduleServer(t)
	ctx := context.Background()
	sc := addSchedule(t, s, authapi.Schedule{Name: "nightly", Cron: "0 2 * * *", Kind: "thread", Project: p.Name, Prompt: "  run the nightly audit  "})
	if !strings.HasPrefix(sc.ID, "sch-") || sc.Project != p.ID || sc.Prompt != "run the nightly audit" || sc.CreatedBy != "user" || sc.Authority != "mac" {
		t.Fatalf("added: %+v", sc)
	}
	if want := time.Date(2026, 12, 6, 2, 0, 0, 0, time.Local); !sc.Next.Equal(want) {
		t.Errorf("next %v, want %v", sc.Next, want)
	}

	for _, bad := range []authapi.Schedule{
		{Cron: "nope", Kind: "thread", Project: p.ID, Prompt: "x"},
		{Cron: "@daily", Kind: "thread", Project: p.ID},
		{Cron: "@daily", Kind: "thread", Project: "nosuch", Prompt: "x"},
		{Cron: "@daily", Kind: "other", Project: p.ID, Prompt: "x"},
		{Cron: "@daily", Kind: "action", Project: p.ID, Action: "publish"}, // not installed and enabled
		{Name: "NIGHTLY", Cron: "@daily", Kind: "thread", Project: p.ID, Prompt: "x"},
	} {
		if _, err := s.scheduleLocal(ctx, authapi.ScheduleOp{Op: "add", Schedule: &bad}); err == nil {
			t.Errorf("%+v should be refused", bad)
		}
	}

	op := func(o authapi.ScheduleOp) authapi.Schedule {
		t.Helper()
		out, err := s.scheduleLocal(ctx, o)
		if err != nil {
			t.Fatalf("%s: %v", o.Op, err)
		}
		return out.(authapi.Schedule)
	}
	if got := op(authapi.ScheduleOp{Op: "pause", ID: "nightly"}); !got.Paused || !got.Next.IsZero() {
		t.Errorf("paused: %+v", got)
	}
	if got := op(authapi.ScheduleOp{Op: "resume", ID: sc.ID}); got.Paused || got.Next.IsZero() {
		t.Errorf("resumed: %+v", got)
	}
	if got := op(authapi.ScheduleOp{Op: "update", ID: sc.ID, Schedule: &authapi.Schedule{Cron: "@hourly"}}); got.Cron != "@hourly" || got.Prompt != "run the nightly audit" {
		t.Errorf("update changes only what's given: %+v", got)
	}

	// It survives a restart.
	s.sched, s.schedOnce = nil, sync.Once{}
	out, _ := s.scheduleLocal(ctx, authapi.ScheduleOp{Op: "list"})
	if list := out.([]authapi.Schedule); len(list) != 1 || list[0].Cron != "@hourly" || list[0].Next.IsZero() {
		t.Fatalf("reloaded: %+v", list)
	}
	op(authapi.ScheduleOp{Op: "remove", ID: "nightly"})
	if _, err := s.scheduleLocal(ctx, authapi.ScheduleOp{Op: "run", ID: "nightly"}); errorCode(err) != 404 {
		t.Errorf("removed: %v", err)
	}
}

// A thread schedule starts a thread in its project with its prompt when it's due, and skips its
// turn while that thread is still working.
func TestScheduleStartsThreads(t *testing.T) {
	s, p := scheduleServer(t)
	sc := addSchedule(t, s, authapi.Schedule{Name: "audit", Cron: "@every 1h", Kind: "thread", Project: p.ID, Prompt: "audit the deps"})
	ctx := context.Background()

	s.fireDue(ctx)
	if n := len(s.allThreads()); n != 0 {
		t.Fatalf("not due yet, but %d threads", n)
	}
	later := sc.Next
	scheduleNow = func() time.Time { return later }
	s.fireDue(ctx)
	ths := s.allThreads()
	if len(ths) != 1 || ths[0].view().Prompt != "audit the deps" || ths[0].view().Project != p.ID || ths[0].view().Title != "audit" {
		t.Fatalf("started: %+v", ths)
	}
	got := s.schedules().items[sc.ID]
	if got.Last == nil || got.Last.State != "started" || got.Last.Thread != ths[0].meta.ID || !got.Next.Equal(later.Add(time.Hour)) {
		t.Fatalf("recorded: %+v next %v", got.Last, got.Next)
	}

	// Run now, while it's still coming up: skipped.
	ths[0].mu.Lock()
	ths[0].meta.Status = "running"
	ths[0].mu.Unlock()
	if r := s.fireSchedule(ctx, sc.ID, true); r.State != "skipped" || !r.Manual {
		t.Fatalf("busy: %+v", r)
	}
	if len(s.allThreads()) != 1 {
		t.Fatal("a busy schedule started another thread")
	}
}

// An action schedule runs the action on the host, in the project manager's thread.
func TestScheduleRunsActions(t *testing.T) {
	s, p := scheduleServer(t)
	dir := filepath.Join(s.tools.dir, "stamp")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "tool.json"), []byte(`{"description":"stamp","approval":"none","run":"echo \"stamped $RUX_ARG_LABEL\" > \"$RUX_RESULT\"",
		"args":[{"name":"label"},{"name":"src","type":"file"}]}`), 0o600)
	ctx := context.Background()
	bad := authapi.Schedule{Cron: "@daily", Kind: "action", Project: p.ID, Action: "stamp"}
	if _, err := s.scheduleLocal(ctx, authapi.ScheduleOp{Op: "add", Schedule: &bad}); err == nil {
		t.Fatal("an action the project hasn't turned on can't be scheduled")
	}
	s.mu.Lock()
	s.projects[p.ID].Tools = []string{"stamp"}
	s.mu.Unlock()
	bad.Args = map[string]string{"src": "."}
	if _, err := s.scheduleLocal(ctx, authapi.ScheduleOp{Op: "add", Schedule: &bad}); err == nil || !strings.Contains(err.Error(), "file") {
		t.Fatalf("file arguments can't be scheduled: %v", err)
	}
	sc := addSchedule(t, s, authapi.Schedule{Cron: "@daily", Kind: "action", Project: p.ID, Action: "stamp", Args: map[string]string{"label": "v1"}})

	if r := s.fireSchedule(ctx, sc.ID, true); r.State != "failed" || !strings.Contains(r.Detail, "no thread") {
		t.Fatalf("with no manager or lead: %+v", r)
	}
	mgr, err := s.createThread(createReq{Project: p.ID, Prompt: "plan", Kind: "manager"})
	if err != nil {
		t.Fatal(err)
	}
	r := s.fireSchedule(ctx, sc.ID, true)
	if r.State != "started" || r.Thread != mgr.meta.ID || r.Run == "" {
		t.Fatalf("started: %+v", r)
	}
	s.tools.mu.Lock()
	run := s.tools.runs[r.Run]
	s.tools.mu.Unlock()
	waitFor(t, "the run to end", func() bool { run.mu.Lock(); defer run.mu.Unlock(); return run.ended })
	if run.state != "done" || run.summary != "stamped v1" {
		t.Fatalf("ran: %s %q %v", run.state, run.summary, run.lines)
	}
}

// The lead manages schedules with its tool; other agents can't.
func TestScheduleTool(t *testing.T) {
	s, p := scheduleServer(t)
	lead, err := s.createThread(createReq{Project: p.ID, Prompt: "hi", Kind: "lead"})
	if err != nil {
		t.Fatal(err)
	}
	worker, err := s.createThread(createReq{Project: p.ID, Prompt: "work"})
	if err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]any{"op": "add", "name": "weekly", "cron": "0 9 * * mon", "kind": "thread", "project": p.ID, "prompt": "weekly report"})
	if _, err := s.callManagerTool(worker, scheduleToolName, args); err == nil {
		t.Fatal("a worker can't add schedules")
	}
	res, err := s.callManagerTool(lead, scheduleToolName, args)
	if err != nil {
		t.Fatal(err)
	}
	if text := toJSON(res); !strings.Contains(text, `weekly`) || !strings.Contains(text, `created_by\":\"lead`) {
		t.Fatalf("added: %s", text)
	}
	res, err = s.callManagerTool(lead, scheduleToolName, nil)
	if err != nil || !strings.Contains(toJSON(res), "weekly report") {
		t.Fatalf("list: %s %v", toJSON(res), err)
	}
}

// In a pack, schedules are the leader's unless another member is named: a member forwards them.
func TestSchedulesLiveOnTheLeader(t *testing.T) {
	rix := &fakeRix{vals: map[string]string{}}
	a := newTestAuthority(t, "a", &hostVault{base: rix, local: newLocalVault()})
	b := newTestAuthority(t, "b", rix)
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
	waitUntil(t, "b sees a lead", 15*time.Second, func() bool { l, _ := b.s.node.Leader(); return l == "a" })
	for _, s := range []*server{a.s, b.s} {
		s.mu.Lock()
		s.ensureProjectLocked("https://github.com/acme/app.git")
		s.mu.Unlock()
	}

	post := func(ta *testAuthority, op authapi.ScheduleOp, out any) int {
		t.Helper()
		body, _ := json.Marshal(op)
		resp, err := http.Post(ta.app.URL+"/api/schedules", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		json.NewDecoder(resp.Body).Decode(out)
		return resp.StatusCode
	}
	var sc authapi.Schedule
	if code := post(b, authapi.ScheduleOp{Op: "add", Schedule: &authapi.Schedule{Cron: "@daily", Kind: "thread", Project: "acme/app", Prompt: "daily digest"}}, &sc); code != 200 || sc.Authority != "a" || sc.CreatedBy != "user" {
		t.Fatalf("added from b: %d %+v", code, sc)
	}
	if len(a.s.schedules().items) != 1 || len(b.s.schedules().items) != 0 {
		t.Fatal("the leader keeps it")
	}
	var onB authapi.Schedule
	if code := post(a, authapi.ScheduleOp{Op: "add", Authority: "b", Schedule: &authapi.Schedule{Cron: "@hourly", Kind: "thread", Project: "acme/app", Prompt: "on b"}}, &onB); code != 200 || onB.Authority != "b" {
		t.Fatalf("added to b from a: %d %+v", code, onB)
	}
	var list []authapi.Schedule
	getJSON(t, b.app.URL+"/api/schedules", &list)
	if len(list) != 1 || list[0].Prompt != "daily digest" {
		t.Fatalf("b lists the leader's: %+v", list)
	}
	getJSON(t, a.app.URL+"/api/schedules?authority=b", &list)
	if len(list) != 1 || list[0].Prompt != "on b" {
		t.Fatalf("a lists b's: %+v", list)
	}
}

// Altering a schedule: args merge by name, drop_args and clear remove things, and giving an
// action or a prompt switches its kind. The lead's tool does the same, and removes them.
func TestScheduleEdits(t *testing.T) {
	s, p := scheduleServer(t)
	dir := filepath.Join(s.tools.dir, "stamp")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "tool.json"), []byte(`{"description":"stamp","approval":"none","run":"true","args":[{"name":"label"},{"name":"channel"}]}`), 0o600)
	s.mu.Lock()
	s.projects[p.ID].Tools = []string{"stamp"}
	s.mu.Unlock()
	ctx := context.Background()
	update := func(o authapi.ScheduleOp) (authapi.Schedule, error) {
		o.Op = "update"
		out, err := s.scheduleLocal(ctx, o)
		if err != nil {
			return authapi.Schedule{}, err
		}
		return out.(authapi.Schedule), nil
	}
	sc := addSchedule(t, s, authapi.Schedule{Name: "ship", Cron: "@daily", Kind: "action", Project: p.ID, Action: "stamp", Args: map[string]string{"label": "v1"}})

	got, err := update(authapi.ScheduleOp{ID: "ship", Schedule: &authapi.Schedule{Args: map[string]string{"channel": "beta"}}})
	if err != nil || got.Args["label"] != "v1" || got.Args["channel"] != "beta" {
		t.Fatalf("args merge: %+v %v", got.Args, err)
	}
	if got, err = update(authapi.ScheduleOp{ID: "ship", DropArgs: []string{"label"}}); err != nil || len(got.Args) != 1 || got.Args["channel"] != "beta" {
		t.Fatalf("drop_args: %+v %v", got.Args, err)
	}
	if _, err = update(authapi.ScheduleOp{ID: "ship", DropArgs: []string{"nosuch"}}); err == nil {
		t.Error("dropping an argument it doesn't have is refused")
	}
	if got, err = update(authapi.ScheduleOp{ID: "ship", Clear: []string{"args", "name"}}); err != nil || got.Args != nil || got.Name != "" {
		t.Fatalf("clear: %+v %v", got, err)
	}
	if _, err = update(authapi.ScheduleOp{ID: sc.ID, Clear: []string{"cron"}}); err == nil {
		t.Error("cron can't be cleared")
	}

	// To a thread and back: the other kind's fields go.
	if got, err = update(authapi.ScheduleOp{ID: sc.ID, Schedule: &authapi.Schedule{Kind: "thread", Prompt: "check the release", Title: "release check"}}); err != nil ||
		got.Kind != "thread" || got.Action != "" || got.Args != nil || got.Prompt != "check the release" {
		t.Fatalf("to a thread: %+v %v", got, err)
	}
	if got, err = update(authapi.ScheduleOp{ID: sc.ID, Clear: []string{"title"}}); err != nil || got.Title != "" || got.Prompt == "" {
		t.Fatalf("clear title: %+v %v", got, err)
	}
	if got, err = update(authapi.ScheduleOp{ID: sc.ID, Schedule: &authapi.Schedule{Kind: "action", Action: "stamp", Args: map[string]string{"label": "v2"}}}); err != nil ||
		got.Kind != "action" || got.Prompt != "" || got.Args["label"] != "v2" {
		t.Fatalf("back to an action: %+v %v", got, err)
	}
	if _, err = update(authapi.ScheduleOp{ID: sc.ID, Schedule: &authapi.Schedule{Cron: "bad"}}); err == nil {
		t.Error("a bad cron is refused")
	}
	if got := s.schedules().items[sc.ID]; got.Cron != "@daily" {
		t.Errorf("a refused update changes nothing: %+v", got)
	}

	// The lead alters and removes them.
	lead, err := s.createThread(createReq{Project: p.ID, Prompt: "hi", Kind: "lead"})
	if err != nil {
		t.Fatal(err)
	}
	call := func(args map[string]any) string {
		t.Helper()
		b, _ := json.Marshal(args)
		res, err := s.callManagerTool(lead, scheduleToolName, b)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return toJSON(res)
	}
	call(map[string]any{"op": "update", "id": sc.ID, "cron": "0 6 * * *", "args": map[string]string{"channel": "stable"}, "drop_args": []string{"label"}})
	if got := s.schedules().items[sc.ID]; got.Cron != "0 6 * * *" || got.Args["channel"] != "stable" || got.Args["label"] != "" || got.CreatedBy != "user" {
		t.Fatalf("lead update: %+v", got)
	}
	call(map[string]any{"op": "update", "id": sc.ID, "prompt": "now a thread"})
	if got := s.schedules().items[sc.ID]; got.Kind != "thread" || got.Action != "" {
		t.Fatalf("lead switches it with a prompt: %+v", got)
	}
	call(map[string]any{"op": "delete", "id": sc.ID})
	if len(s.schedules().items) != 0 {
		t.Fatal("lead removes it")
	}
}

func TestScheduleEditFlags(t *testing.T) {
	f, err := parseScheduleFlags([]string{"ship", "--arg", "channel=beta", "--drop-arg", "label", "--drop-arg", "--old", "--clear", "title, model", "--cron", "@hourly"})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.pos) != 1 || f.pos[0] != "ship" || f.args["channel"] != "beta" || strings.Join(*f.drop.names, ",") != "label,old" || *f.clear != "title, model" || *f.cron != "@hourly" {
		t.Fatalf("parsed: pos %v args %v drop %v clear %q", f.pos, f.args, *f.drop.names, *f.clear)
	}
}
