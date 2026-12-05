package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// failWrites makes durable writes to paths containing match fail with err (ENOSPC, EROFS),
// from the nth such write on (1 is the next), until the returned func is called or the test
// ends.
func failWrites(t *testing.T, match string, nth int, err error) func() {
	t.Helper()
	var mu sync.Mutex
	seen, on := 0, true
	f := func(path string) error {
		if !strings.Contains(path, match) {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		seen++
		if on && seen >= nth {
			return err
		}
		return nil
	}
	diskFault.Store(&f)
	stop := func() {
		mu.Lock()
		on = false
		mu.Unlock()
		diskFault.Store(nil)
	}
	t.Cleanup(stop)
	return stop
}

func openTestThread(t *testing.T) *thread {
	t.Helper()
	th, err := openThread(filepath.Join(dataTempDir(t), "t1"), &threadMeta{ID: "t1", Status: "idle", Backend: "rox", Guest: "rv-x-0123456789ab"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { th.logf.Close() })
	return th
}

// storedIDs reads events.jsonl and returns each line's id; a line that doesn't parse fails.
func storedIDs(t *testing.T, dir string) []int64 {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, l := range bytes.Split(bytes.TrimSuffix(b, []byte("\n")), []byte("\n")) {
		var se storedEvent
		if err := json.Unmarshal(l, &se); err != nil {
			t.Fatalf("events.jsonl has a bad line %q: %v", l, err)
		}
		ids = append(ids, se.ID)
	}
	return ids
}

func eventTypes(th *thread) []string {
	th.mu.Lock()
	defer th.mu.Unlock()
	var out []string
	for _, l := range th.events {
		var se struct{ Ev struct{ Type string } }
		json.Unmarshal(l, &se)
		out = append(out, se.Ev.Type)
	}
	return out
}

func countType(th *thread, typ string) int {
	n := 0
	for _, x := range eventTypes(th) {
		if x == typ {
			n++
		}
	}
	return n
}

// Bug 3: an event whose write fails stays in memory with its id and is written, in order,
// before the next; the thread is storage degraded meanwhile, and not after.
func TestEventWriteFailureKeepsOrderAndIDs(t *testing.T) {
	th := openTestThread(t)
	for i := 0; i < 3; i++ {
		th.event(ruxEv("rux_test", "n", i))
	}
	stop := failWrites(t, "events.jsonl", 1, syscall.ENOSPC)
	th.event(ruxEv("rux_test", "n", 3))
	th.event(ruxEv("rux_test", "n", 4))
	th.mu.Lock()
	h, pending := th.healthLocked(), len(th.store.pending)
	th.mu.Unlock()
	if h == nil || !strings.Contains(h.Storage, "disk is full") {
		t.Fatalf("health %+v, want storage degraded with a full disk", h)
	}
	if pending < 2 {
		t.Fatalf("%d events waiting, want at least 2", pending)
	}
	stop()
	th.event(ruxEv("rux_test", "n", 5))
	th.mu.Lock()
	h, n := th.healthLocked(), int64(len(th.events))
	th.mu.Unlock()
	if h != nil {
		t.Fatalf("health %+v once writes work, want none", h)
	}
	ids := storedIDs(t, th.dir)
	if int64(len(ids)) != n {
		t.Fatalf("events.jsonl has %d events, memory %d", len(ids), n)
	}
	for i, id := range ids {
		if id != int64(i)+1 {
			t.Fatalf("ids on disk %v, want 1..%d in order", ids, n)
		}
	}
	if countType(th, "rux_health") != 2 { // degraded, then fine again
		t.Fatalf("events %v, want two rux_health", eventTypes(th))
	}
}

// A short write isn't left in the log for the next line to run into.
func TestAppendLineCutsShortWrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := appendLine(f, []byte(`{"a":1}`), false); err != nil {
		t.Fatal(err)
	}
	f.Write([]byte(`{"half`)) // as a write cut short would leave it
	lines, err := readLogLines(f)
	if err != nil || len(lines) != 1 {
		t.Fatalf("lines %q, %v; want the one whole line", lines, err)
	}
	if err := appendLine(f, []byte(`{"b":2}`), false); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "{\"a\":1}\n{\"b\":2}\n" {
		t.Fatalf("log %q", b)
	}
}

// Loading a log: a half-written last line is dropped and cut off, ids missing before the
// disk got them become gaps (so no id is handed out twice), and a repeated id is numbered on.
func TestLoadEventsTornLineGapsAndRepeats(t *testing.T) {
	dir := filepath.Join(dataTempDir(t), "t1")
	os.MkdirAll(dir, 0o700)
	meta, _ := json.Marshal(threadMeta{ID: "t1", Status: "idle"})
	os.WriteFile(filepath.Join(dir, "meta.json"), meta, 0o600)
	line := func(id int64) string {
		b, _ := json.Marshal(storedEvent{ID: id, TS: 1, Src: "rux", Ev: ruxEv("rux_test", "id", id)})
		return string(b) + "\n"
	}
	// 1, 2, then 4 (3 was lost), 4 again (from a restart before the fix), and half of 6.
	os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(line(1)+line(2)+line(4)+line(4)+`{"id":6,"ts":1,"src":"ru`), 0o600)
	th, err := openThread(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer th.logf.Close()
	if len(th.events) != 5 {
		t.Fatalf("%d events, want 5 (1, 2, a gap, 4, 4 renumbered 5)", len(th.events))
	}
	for i, l := range th.events {
		var se storedEvent
		json.Unmarshal(l, &se)
		if se.ID != int64(i)+1 {
			t.Fatalf("event %d has id %d", i, se.ID)
		}
	}
	if !bytes.Contains(th.events[2], []byte(`"rux_gap"`)) {
		t.Fatalf("event 3 is %s, want a gap", th.events[2])
	}
	if _, keep := slimEvent(th.events[2], ""); keep {
		t.Fatal("the web app should skip a gap")
	}
	th.event(ruxEv("rux_test"))
	ids := storedIDs(t, dir) // the torn line is gone, and the new event has a line of its own
	if got := ids[len(ids)-1]; got != 6 {
		t.Fatalf("new event has id %d, want 6; ids %v", got, ids)
	}
}

// Bug 2: meta.json that can't be saved is saved again once writes work, and the thread
// shows storage degraded until then.
func TestMetaSavedAgainWhenWritesWork(t *testing.T) {
	th := openTestThread(t)
	stop := failWrites(t, "meta.json", 1, syscall.EROFS)
	th.mu.Lock()
	th.setStatusLocked("running")
	h := th.healthLocked()
	th.mu.Unlock()
	if h == nil || !strings.Contains(h.Storage, "read-only") {
		t.Fatalf("health %+v, want storage degraded on a read-only disk", h)
	}
	b, _ := os.ReadFile(filepath.Join(th.dir, "meta.json"))
	if strings.Contains(string(b), `"running"`) {
		t.Fatal("meta.json was written despite the fault")
	}
	stop()
	th.event(ruxEv("rux_test")) // the next write that works catches meta.json up
	b, _ = os.ReadFile(filepath.Join(th.dir, "meta.json"))
	if !strings.Contains(string(b), `"running"`) {
		t.Fatalf("meta.json not saved again: %s", b)
	}
	th.mu.Lock()
	h = th.healthLocked()
	th.mu.Unlock()
	if h != nil {
		t.Fatalf("health %+v, want none", h)
	}
}

// The watchdog retries a failed meta.json save even when no events come.
func TestRetryStorageSavesMeta(t *testing.T) {
	s, th, _ := testServer(t)
	stop := failWrites(t, "meta.json", 1, syscall.ENOSPC)
	th.mu.Lock()
	th.meta.Title = "renamed"
	th.saveMeta()
	th.mu.Unlock()
	stop()
	s.retryStorage()
	b, _ := os.ReadFile(filepath.Join(th.dir, "meta.json"))
	if !strings.Contains(string(b), "renamed") {
		t.Fatalf("meta.json %s", b)
	}
}

// Bug 1: a runner that can't store a message nacks it with the error and reports it, rather
// than leaving it unanswered; once writes work it acks.
func TestRunnerNacksWhenInboxWriteFails(t *testing.T) {
	r := newTestRunner(t, "", filepath.Join(t.TempDir(), "w"))
	r.healthKick = make(chan struct{}, 1)
	stop := failWrites(t, "inbox", 1, syscall.EROFS)
	var got []wireMsg
	reply := func(m wireMsg) { got = append(got, m) }
	r.handle(wireMsg{T: "user", ID: "m1", Text: "hi"}, reply)
	if len(got) != 1 || got[0].T != "nack" || got[0].ID != "m1" || !strings.Contains(got[0].Text, "read-only") {
		t.Fatalf("replies %+v, want a nack saying the disk is read-only", got)
	}
	select {
	case <-r.healthKick:
	default:
		t.Fatal("the failed write wasn't reported at once")
	}
	if h := r.health(); !strings.Contains(h.Err, "inbox") || !strings.Contains(h.problem(), "inbox") {
		t.Fatalf("health %+v, want the inbox's failure", h)
	}
	stop()
	got = nil
	r.handle(wireMsg{T: "user", ID: "m1", Text: "hi"}, reply)
	if len(got) != 1 || got[0].T != "ack" {
		t.Fatalf("replies %+v, want an ack", got)
	}
	if h := r.health(); h.Err != "" {
		t.Fatalf("health %+v after a write worked", h)
	}
}

// The runner's own event log keeps events whose write failed and writes them in order later.
func TestRunnerEventLogFailureKeepsOrder(t *testing.T) {
	r := newTestRunner(t, "", filepath.Join(t.TempDir(), "w"))
	r.healthKick = make(chan struct{}, 1)
	r.emit(ruxEv("a"))
	stop := failWrites(t, "events.jsonl", 1, syscall.ENOSPC)
	r.emit(ruxEv("b"))
	r.emit(ruxEv("c"))
	if h := r.health(); !strings.Contains(h.Err, "event log") {
		t.Fatalf("health %+v", h)
	}
	stop()
	r.emit(ruxEv("d"))
	r.logf.Close()
	r2 := newTestRunnerAt(t, r.stateDir)
	if r2.seq != 4 {
		t.Fatalf("reloaded seq %d, want 4", r2.seq)
	}
	for i, l := range r2.lines {
		var w wireMsg
		json.Unmarshal(l, &w)
		if w.Seq != int64(i)+1 {
			t.Fatalf("line %d has seq %d", i, w.Seq)
		}
	}
}

func newTestRunnerAt(t *testing.T, stateDir string) *runner {
	t.Helper()
	r := &runner{thread: "t1", stateDir: stateDir, dir: t.TempDir()}
	r.ready, r.retry, r.inNotify, r.healthKick = make(chan struct{}), make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 1)
	if err := r.load(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.logf.Close() })
	return r
}

// The server sends an unacked message again on a live connection, shows a nack's reason once,
// marks the thread after resendTries sends, and clears it on the ack.
func TestServerResendsUnackedAndMarksUndelivered(t *testing.T) {
	old := resendAfter
	resendAfter = 30 * time.Millisecond
	t.Cleanup(func() { resendAfter = old })
	_, th, srv := testServer(t)
	fr := dialRunner(t, srv, true)
	first := fr.take(t, 1)[0]
	for i := 0; i < 2; i++ {
		if err := writeJSON(context.Background(), fr.c, wireMsg{T: "nack", ID: first.ID, Text: "storing the message in the guest: the disk is read-only"}); err != nil {
			t.Fatal(err)
		}
	}
	again := fr.take(t, resendTries-1)
	for _, m := range again {
		if m.ID != first.ID {
			t.Fatalf("resent %q, want %q", m.ID, first.ID)
		}
	}
	waitOutbox(t, "the undelivered mark", func() bool {
		th.mu.Lock()
		defer th.mu.Unlock()
		h := th.healthLocked()
		return h != nil && h.Undelivered == 1
	})
	if n := countType(th, "rux_undelivered"); n != 1 {
		t.Fatalf("%d rux_undelivered events, want 1", n)
	}
	nacks := 0
	for _, l := range th.events {
		if bytes.Contains(l, []byte("couldn't take a message")) {
			nacks++
		}
	}
	if nacks != 1 {
		t.Fatalf("%d nack events, want 1 (once per reason)", nacks)
	}
	fr.ack(t, []wireMsg{first})
	waitOutbox(t, "the ack", func() bool {
		th.mu.Lock()
		defer th.mu.Unlock()
		return th.healthLocked() == nil && len(th.outbox) == 0
	})
}

// A runner's health report shows on the thread, with the restart action; the restart stops
// the guest and wakes it.
func TestRunnerHealthAndRestart(t *testing.T) {
	s, th, srv := testServer(t)
	fr := dialRunner(t, srv, true)
	health := runnerHealth{Free: 200 << 20, Total: 10 << 30, ReadOnly: true}
	if err := writeJSON(context.Background(), fr.c, wireMsg{T: "health", Info: health.info()}); err != nil {
		t.Fatal(err)
	}
	waitOutbox(t, "the guest's health", func() bool {
		th.mu.Lock()
		defer th.mu.Unlock()
		h := th.healthLocked()
		return h != nil && h.RunnerReadOnly && strings.Contains(h.Runner, "read-only") && strings.Contains(h.Runner, "free")
	})
	if sum := s.summaryOf(th); sum.Health == nil || !sum.Health.RunnerReadOnly {
		t.Fatalf("summary health %+v", sum.Health)
	}
	// A heartbeat with the same problem and a little less space adds no event.
	before := countType(th, "rux_health")
	health.Free -= 1 << 20
	writeJSON(context.Background(), fr.c, wireMsg{T: "health", Info: health.info()})
	time.Sleep(100 * time.Millisecond)
	if n := countType(th, "rux_health"); n != before {
		t.Fatalf("rux_health events %d, want %d", n, before)
	}

	s.roxBin = "/nonexistent/rox" // stop and start fail; the thread ends asleep for the next message
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/threads/{id}/restart", s.handleRestartGuest)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/threads/t1/restart", nil))
	if w.Code != 202 {
		t.Fatalf("restart: %d %s", w.Code, w.Body)
	}
	waitOutbox(t, "the restart", func() bool { return th.view().Status == "asleep" })
}

// Bug 2: threads whose status says a runner is there when none is are moved by what rox says
// of their guest: stopped makes them asleep, gone lost, running leaves them.
func TestWatchdogMovesStaleThreads(t *testing.T) {
	s, _, _ := testServer(t)
	s.roxBin = "/nonexistent/rox"
	mk := func(id, status, guest string) *thread {
		th, err := openThread(filepath.Join(s.dataDir, "threads", id), &threadMeta{ID: id, Token: "tok", Status: status, Backend: "rox", Guest: guest})
		if err != nil {
			t.Fatal(err)
		}
		s.threads[id] = th
		return th
	}
	stopped := mk("a", "running", "rv-a-0123456789ab")
	gone := mk("b", "idle", "rv-b-0123456789ab")
	up := mk("c", "idle", "rv-c-0123456789ab")
	s.threads["t1"].meta.Status = "asleep"
	calls := 0
	s.guestPhases = func() (map[string]string, error) {
		calls++
		return map[string]string{"rv-a-0123456789ab": "stopped", "rv-c-0123456789ab": "ready", "rv-x-0123456789ab": "stopped"}, nil
	}
	s.reconcileGuests(0)
	if st := stopped.view().Status; st != "asleep" {
		t.Fatalf("stopped guest: %s, want asleep", st)
	}
	if st := gone.view().Status; st != "lost" {
		t.Fatalf("vanished guest: %s, want lost", st)
	}
	if st := up.view().Status; st != "idle" {
		t.Fatalf("running guest: %s, want idle", st)
	}
	// A runner away for less than watchdogAfter is left to reconnect.
	up.mu.Lock()
	up.store.away = time.Now()
	up.mu.Unlock()
	s.guestPhases = func() (map[string]string, error) { return map[string]string{}, nil }
	s.reconcileGuests(watchdogAfter)
	if st := up.view().Status; st != "idle" {
		t.Fatalf("recently disconnected: %s, want idle", st)
	}
	// rox failing leaves everything as it is.
	s.guestPhases = func() (map[string]string, error) { return nil, errors.New("rox: no") }
	s.reconcileGuests(0)
	if st := up.view().Status; st != "idle" {
		t.Fatalf("rox failed: %s, want idle", st)
	}
	_ = calls
}

// A message for a stale thread is queued (not refused), and /wake takes any thread whose
// runner is away.
func TestStaleThreadTakesMessagesAndWake(t *testing.T) {
	s, th, _ := testServer(t)
	s.roxBin = "/nonexistent/rox"
	asked := make(chan struct{}, 4)
	s.guestPhases = func() (map[string]string, error) {
		asked <- struct{}{}
		return map[string]string{"rv-x-0123456789ab": "ready"}, nil
	}
	th.mu.Lock()
	th.meta.Status = "running"
	th.mu.Unlock()
	if _, err := s.enqueueUser(th, wireMsg{T: "user", Text: "are you there?"}, false); err != nil {
		t.Fatalf("a running thread with no runner refused a message: %v", err)
	}
	if outboxLen(th) != 2 { // the prompt, and this
		t.Fatalf("outbox %d", outboxLen(th))
	}
	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("rox wasn't asked about the guest")
	}
	waitOutbox(t, "the forced wake to settle", func() bool { st := th.view().Status; return st == "asleep" || st == "waking" })

	th.mu.Lock()
	th.meta.Status = "idle"
	th.mu.Unlock()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/threads/{id}/wake", s.handleWake)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/threads/t1/wake", nil))
	if w.Code != 202 {
		t.Fatalf("wake of a disconnected idle thread: %d %s", w.Code, w.Body)
	}
	waitOutbox(t, "the wake", func() bool { return countType(th, "rux_wake") >= 1 })
}

// The host disk's levels, the refusal of new work when it's critical, and the push when it
// gets low.
func TestHostDiskThresholds(t *testing.T) {
	const gb = 1 << 30
	for _, c := range []struct {
		total, free uint64
		want        string
	}{
		{0, 0, ""}, {500 * gb, 100 * gb, ""}, {500 * gb, 20 * gb, authapi.DiskWarn}, {50 * gb, 4 * gb, authapi.DiskWarn},
		{50 * gb, gb / 2, authapi.DiskCritical}, {500 * gb, 6 * gb, authapi.DiskWarn},
	} {
		if got := authapi.DiskLevel(c.total, c.free); got != c.want {
			t.Errorf("DiskLevel(%d GB, %.1f GB) = %q, want %q", c.total/gb, float64(c.free)/gb, got, c.want)
		}
	}
	old := hostDiskSpace
	t.Cleanup(func() { hostDiskSpace = old })
	free := uint64(100 * gb)
	var mu sync.Mutex
	hostDiskSpace = func() (uint64, uint64) { mu.Lock(); defer mu.Unlock(); return 200 * gb, free }
	s, th, _ := testServer(t)
	var notes []authapi.PushNote
	s.pushes().sent = func(n authapi.PushNote) { mu.Lock(); notes = append(notes, n); mu.Unlock() }
	if err := s.diskAllowsWork(); err != nil {
		t.Fatal(err)
	}
	lvl := s.diskWatch("")
	mu.Lock()
	free = 3 * gb
	mu.Unlock()
	if lvl = s.diskWatch(lvl); lvl != authapi.DiskWarn {
		t.Fatalf("level %q", lvl)
	}
	mu.Lock()
	free = gb / 2
	mu.Unlock()
	if lvl = s.diskWatch(lvl); lvl != authapi.DiskCritical {
		t.Fatalf("level %q", lvl)
	}
	lvl = s.diskWatch(lvl) // no change: no second note
	waitOutbox(t, "the pushes", func() bool { mu.Lock(); defer mu.Unlock(); return len(notes) >= 2 })
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	if len(notes) != 2 || notes[0].Kind != authapi.PushError || !strings.Contains(notes[0].Body+notes[1].Body, "refused") {
		t.Fatalf("notes %+v", notes)
	}
	mu.Unlock()
	err := s.diskAllowsWork()
	if errorCode(err) != 507 {
		t.Fatalf("critical disk: %v (code %d), want 507", err, errorCode(err))
	}
	s.backend = "local"
	if _, err := s.createThread(createReq{Prompt: "hi"}); errorCode(err) != 507 {
		t.Fatalf("createThread on a full disk: %v, want 507", err)
	}
	// Messages to a running thread still go through.
	th.mu.Lock()
	th.meta.Status = "asleep"
	th.mu.Unlock()
	if _, err := s.enqueueUser(th, wireMsg{T: "user", Text: "still works"}, false); err != nil {
		t.Fatal(err)
	}
}

// The TUIs' lines for a low disk and a thread's health.
func TestDiskAndHealthNotices(t *testing.T) {
	p := authapi.Pack{Authorities: []authapi.AuthorityInfo{
		{Name: "a", Status: "up", Host: authapi.HostInfo{Disk: 500 << 30, DiskFree: 200 << 30}},
		{Name: "b", Status: "up", Host: authapi.HostInfo{Disk: 500 << 30, DiskFree: 512 << 20}},
	}}
	if n := authapi.DiskNotice(p); !strings.Contains(n, "b's disk is full") || !strings.Contains(n, "refused") {
		t.Fatalf("notice %q", n)
	}
	p.Authorities[1].Host.DiskFree = 200 << 30
	if n := authapi.DiskNotice(p); n != "" {
		t.Fatalf("notice %q with space", n)
	}
	ts := &authapi.ThreadSummary{Title: "fix it", Health: &authapi.ThreadHealth{Storage: "saving meta.json: the disk is full", Undelivered: 2}}
	if n := authapi.HealthNotice(ts); !strings.Contains(n, "fix it: storage degraded") || !strings.Contains(n, "2 messages") {
		t.Fatalf("health notice %q", n)
	}
	if authapi.HealthNotice(&authapi.ThreadSummary{}) != "" {
		t.Fatal("a healthy thread has no notice")
	}
}

// A thread whose runner never connected (the guest couldn't download it) stays starting; once the
// connect wait is over, restart takes it out of there instead of refusing it as "starting".
func TestRestartAThreadStuckStarting(t *testing.T) {
	s, th, _ := testServer(t)
	s.roxBin = "/nonexistent/rox"
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/threads/{id}/restart", s.handleRestartGuest)
	restart := func() int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/threads/t1/restart", nil))
		return w.Code
	}
	th.mu.Lock()
	th.meta.Connected = false
	th.setStatusLocked("starting")
	th.mu.Unlock()
	old := connectWait.Load()
	t.Cleanup(func() { connectWait.Store(old) })
	connectWait.Store(int64(time.Hour))
	if code := restart(); code != 409 {
		t.Fatalf("restart while the runner may still connect: %d", code)
	}
	// Went to starting before this authority started (the time isn't stored): the authority's own
	// uptime counts.
	th.mu.Lock()
	th.startingAt = time.Time{}
	th.mu.Unlock()
	s.started = time.Now().Add(-2 * time.Hour)
	if code := restart(); code != 202 {
		t.Fatalf("restart a stuck thread: %d", code)
	}
	waitOutbox(t, "the restart", func() bool { return th.view().Status == "asleep" })
}
