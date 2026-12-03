package rux

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// smallWindow keeps n events per thread in memory for the test.
func smallWindow(t *testing.T, n int) {
	t.Helper()
	oldN, oldB := eventWindow, eventWindowBytes
	eventWindow = n
	t.Cleanup(func() { eventWindow, eventWindowBytes = oldN, oldB })
}

func TestCapEventCutsLongStrings(t *testing.T) {
	big := strings.Repeat("x", 6<<20)
	ev, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": "tu1", "content": big},
	}}})
	got := capEvent(ev, maxEventBytes)
	if len(got) > maxEventBytes {
		t.Fatalf("capped event is %d bytes", len(got))
	}
	var e struct {
		Type    string
		Message struct {
			Content []struct{ Type, Content string }
		}
	}
	if err := json.Unmarshal(got, &e); err != nil {
		t.Fatal(err)
	}
	if e.Type != "user" || len(e.Message.Content) != 1 || e.Message.Content[0].Type != "tool_result" {
		t.Fatalf("shape lost: %.200s", got)
	}
	if c := e.Message.Content[0].Content; !strings.HasPrefix(c, "xxxx") || !strings.Contains(c, "left out: events are kept under 4 MB") {
		t.Fatalf("no note in the cut string: %.100s … %s", c, c[max(0, len(c)-100):])
	}
	small := json.RawMessage(`{"type":"assistant"}`)
	if got := capEvent(small, maxEventBytes); !bytes.Equal(got, small) {
		t.Fatalf("a small event changed: %s", got)
	}
}

func TestCapEventDropsImages(t *testing.T) {
	img := strings.Repeat("QUJD", 2<<20) // 8 MiB of base64
	ev, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_result", "content": []any{
			map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": img}},
			map[string]any{"type": "text", "text": "a screenshot"},
		}},
	}}})
	got := capEvent(ev, maxEventBytes)
	if len(got) > maxEventBytes {
		t.Fatalf("capped event is %d bytes", len(got))
	}
	if bytes.Contains(got, []byte("QUJDQUJD")) || !bytes.Contains(got, []byte("an image of 8.0 MB was left out")) || !bytes.Contains(got, []byte("a screenshot")) {
		t.Fatalf("image not replaced: %.300s", got)
	}
	if imgs := eventImages(json.RawMessage(`{"ev":` + string(got) + `}`)); len(imgs) != 0 {
		t.Fatalf("still has %d images", len(imgs))
	}
}

func TestCapEventStandIn(t *testing.T) {
	// Many short strings: nothing long to cut, so the event becomes a short stand-in.
	parts := make([]string, 600000)
	for i := range parts {
		parts[i] = "abcdefgh"
	}
	ev, _ := json.Marshal(map[string]any{"type": "assistant", "session_id": "s1", "parts": parts})
	got := capEvent(ev, maxEventBytes)
	var e map[string]any
	if err := json.Unmarshal(got, &e); err != nil {
		t.Fatal(err)
	}
	if e["type"] != "assistant" || e["session_id"] != "s1" || e["parts"] != nil || e["truncated"] != float64(len(ev)) {
		t.Fatalf("stand-in: %s", got)
	}
}

func TestAppendCapsEvents(t *testing.T) {
	_, th, _ := testServer(t)
	th.event(json.RawMessage(`{"type":"rux_note","text":"` + strings.Repeat("y", 5<<20) + `"}`))
	th.mu.Lock()
	line := th.memEventLocked(th.lastIDLocked())
	th.mu.Unlock()
	if len(line) > maxStoredLine || !bytes.Contains(line, []byte("left out")) {
		t.Fatalf("stored line is %d bytes", len(line))
	}
	b, _ := os.ReadFile(th.eventsPath())
	for _, l := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		if len(l) > maxStoredLine {
			t.Fatalf("events.jsonl has a %d-byte line", len(l))
		}
	}
}

// eventIDs are the ids of a list of stored events.
func eventIDs(t *testing.T, lines []json.RawMessage) []int64 {
	t.Helper()
	var ids []int64
	for _, l := range lines {
		var se storedEvent
		if err := json.Unmarshal(l, &se); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, se.ID)
	}
	return ids
}

func TestEventWindowPagesFromLog(t *testing.T) {
	smallWindow(t, 50)
	s, th, _ := testServer(t)
	th.mu.Lock()
	start := th.lastIDLocked()
	th.mu.Unlock()
	for i := 1; i <= 300; i++ {
		typ := "rux_note"
		if i%40 == 0 {
			typ = "rux_user"
		}
		th.event(ruxEv(typ, "text", fmt.Sprintf("event %d", i)))
	}
	th.mu.Lock()
	n, base, last := len(th.events), th.evBase, th.lastIDLocked()
	th.mu.Unlock()
	if n > 50 || base == 0 || last != start+300 {
		t.Fatalf("in memory: %d events after %d, last %d", n, base, last)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/threads/{id}/events/page", s.handleEventsPage)
	mux.HandleFunc("GET /api/threads/{id}/events", s.handleEvents)
	app := httptest.NewServer(mux)
	t.Cleanup(app.Close)

	// A page well before the window: it backs up to the turn's start (a rux_user) and ends
	// before "before".
	var page struct {
		Start  int64             `json:"start"`
		Events []json.RawMessage `json:"events"`
	}
	before := start + 100
	getJSON(t, app.URL+"/api/threads/t1/events/page?before="+fmt.Sprint(before)+"&min=20", &page)
	ids := eventIDs(t, page.Events)
	if page.Start != start+80 || len(ids) != 20 || ids[0] != start+80 || ids[len(ids)-1] != before-1 {
		t.Fatalf("page start %d, ids %v", page.Start, ids)
	}
	for i, id := range ids {
		if id != page.Start+int64(i) {
			t.Fatalf("ids not in order: %v", ids)
		}
	}
	var se storedEvent
	json.Unmarshal(page.Events[0], &se)
	if !bytes.Contains(se.Ev, []byte(`"event 80"`)) {
		t.Fatalf("event %d is %s", ids[0], se.Ev)
	}

	// The latest page comes from memory.
	getJSON(t, app.URL+"/api/threads/t1/events/page?min=10", &page)
	if ids := eventIDs(t, page.Events); ids[len(ids)-1] != last {
		t.Fatalf("latest page ends at %d", ids[len(ids)-1])
	}

	// A single old event.
	th.mu.Lock()
	old := th.eventLocked(start + 5)
	th.mu.Unlock()
	if !bytes.Contains(old, []byte(`"event 5"`)) {
		t.Fatalf("event %d: %s", start+5, old)
	}

	// The event stream replays from an old id, through the log and memory, in order.
	req, _ := http.NewRequest("GET", app.URL+"/api/threads/t1/events?after="+fmt.Sprint(start+10), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(nil, 1<<20)
	want := start + 11
	for sc.Scan() {
		l := sc.Text()
		if l == "event: caughtup" {
			break
		}
		if id, ok := strings.CutPrefix(l, "id: "); ok {
			if id != fmt.Sprint(want) {
				t.Fatalf("stream sent id %s, want %d", id, want)
			}
			want++
		}
	}
	if want != last+1 {
		t.Fatalf("stream replayed up to %d, want %d", want-1, last)
	}
}

func TestStartupKeepsOnlyTheTail(t *testing.T) {
	smallWindow(t, 40)
	dir := filepath.Join(dataTempDir(t), "t1")
	th, err := openThread(dir, &threadMeta{ID: "t1", Status: "idle"})
	if err != nil {
		t.Fatal(err)
	}
	th.mu.Lock()
	th.appendLocked("runner", 7, json.RawMessage(`{"type":"result","total_cost_usd":0.5,"usage":{"input_tokens":10}}`))
	for i := 0; i < 500; i++ {
		th.appendLocked("rux", 0, ruxEv("rux_note", "text", fmt.Sprintf("event %d", i)))
	}
	th.appendLocked("runner", 8, json.RawMessage(`{"type":"result","total_cost_usd":0.25,"usage":{"input_tokens":5}}`))
	th.mu.Unlock()
	th.logf.Close()

	again, err := openThread(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer again.logf.Close()
	again.mu.Lock()
	defer again.mu.Unlock()
	if len(again.events) > 40 || again.lastIDLocked() != 502 {
		t.Fatalf("loaded %d events in memory, last id %d", len(again.events), again.lastIDLocked())
	}
	if again.cost != 0.75 || again.rseq != 8 || again.turns != 2 || again.tokens != 15 {
		t.Fatalf("totals from the whole log: cost %v, rseq %d, turns %d, tokens %d", again.cost, again.rseq, again.turns, again.tokens)
	}
	if l := again.eventLocked(1); !bytes.Contains(l, []byte(`"total_cost_usd":0.5`)) {
		t.Fatalf("event 1: %s", l)
	}
	if got := again.eventsLocked(100, 103); len(got) != 4 || !bytes.Contains(got[0], []byte(`"event 98"`)) {
		t.Fatalf("events 100-103: %q", got)
	}
	// New events number on from the log's.
	again.appendLocked("rux", 0, ruxEv("rux_note", "text", "after"))
	var se storedEvent
	json.Unmarshal(again.memEventLocked(503), &se)
	if se.ID != 503 {
		t.Fatalf("next event has id %d", se.ID)
	}
	// The timeline digests the events no longer in memory too.
	again.digestLocked()
	if len(again.evMarks) < 500/evMarkEvery {
		t.Fatalf("only %d index marks", len(again.evMarks))
	}
	if again.digested != 503 {
		t.Fatalf("digested up to %d", again.digested)
	}
}

func TestStartupStandsInForAnOversizedLine(t *testing.T) {
	dir := filepath.Join(dataTempDir(t), "t1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "meta.json"), []byte(`{"id":"t1","status":"idle"}`), 0o600)
	var b bytes.Buffer
	b.WriteString(`{"id":1,"ts":1700000000000,"src":"rux","ev":{"type":"rux_note","text":"one"}}` + "\n")
	b.WriteString(`{"id":2,"ts":1700000001000,"src":"runner","rseq":3,"ev":{"type":"user","text":"` + strings.Repeat("z", maxStoredLine) + `"}}` + "\n")
	b.WriteString(`{"id":3,"ts":1700000002000,"src":"rux","ev":{"type":"rux_note","text":"three"}}` + "\n")
	os.WriteFile(filepath.Join(dir, "events.jsonl"), b.Bytes(), 0o600)
	th, err := openThread(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer th.logf.Close()
	if th.lastIDLocked() != 3 {
		t.Fatalf("last id %d", th.lastIDLocked())
	}
	var se storedEvent
	if err := json.Unmarshal(th.memEventLocked(2), &se); err != nil || se.ID != 2 || !bytes.Contains(se.Ev, []byte(`"rux_truncated"`)) {
		t.Fatalf("event 2: %s", th.memEventLocked(2))
	}
	if !bytes.Contains(th.memEventLocked(3), []byte(`"three"`)) {
		t.Fatalf("event 3: %s", th.memEventLocked(3))
	}
	// Read back from the file, it stands in the same way.
	r := eventReader{path: th.eventsPath(), limit: 3}
	got, _ := r.read(2, 2)
	if len(got) != 1 || !bytes.Contains(got[0], []byte(`"rux_truncated"`)) {
		t.Fatalf("read back: %q", got)
	}
}

func TestSharedFileNamesAreUnique(t *testing.T) {
	s, th, _ := testServer(t)
	src := filepath.Join(dataTempDir(t), "notes.txt")
	os.WriteFile(src, []byte("hello"), 0o600)
	// An upload under way doesn't shift the numbering onto an existing file.
	os.MkdirAll(th.assetsDir(), 0o700)
	os.WriteFile(filepath.Join(th.assetsDir(), ".upload-123"), []byte("partial"), 0o600)
	var wg sync.WaitGroup
	urls := make([]string, 12)
	errs := make([]error, 12)
	for i := range urls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			urls[i], errs[i] = s.storeAsset(th, src, "notes.txt", "", true)
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	for i, u := range urls {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if seen[u] {
			t.Fatalf("two shares got %s", u)
		}
		seen[u] = true
	}
	ents, _ := os.ReadDir(th.assetsDir())
	files := 0
	for _, e := range ents {
		if !strings.HasPrefix(e.Name(), ".") {
			files++
		}
	}
	if files != 12 {
		t.Fatalf("%d files for 12 shares", files)
	}
	// A file placed by name already there gets the next number.
	os.WriteFile(filepath.Join(th.assetsDir(), "040-x.txt"), []byte("x"), 0o600)
	u, err := s.storeAsset(th, src, "notes.txt", "", true)
	if err != nil || !strings.HasSuffix(u, "/041-notes.txt") {
		t.Fatalf("got %s, %v", u, err)
	}
}

func TestSharedFilesQuota(t *testing.T) {
	s, th, _ := testServer(t)
	s.filesPerThread, s.filesTotal = 100, 150
	src := filepath.Join(dataTempDir(t), "data.bin")
	os.WriteFile(src, bytes.Repeat([]byte("a"), 60), 0o600)
	if _, err := s.storeAsset(th, src, "a.bin", "", true); err != nil {
		t.Fatal(err)
	}
	_, err := s.storeAsset(th, src, "b.bin", "", true)
	var qe *errFilesQuota
	if !errors.As(err, &qe) || !strings.Contains(err.Error(), "this thread's shared files") || !strings.Contains(err.Error(), "--files-per-thread") {
		t.Fatalf("over the thread's quota: %v", err)
	}
	if assetErrCode(err) != http.StatusInsufficientStorage {
		t.Fatalf("status %d", assetErrCode(err))
	}
	ents, _ := os.ReadDir(th.assetsDir())
	if len(ents) != 1 {
		t.Fatalf("%d files after a refused share", len(ents))
	}

	// Another thread: within its own quota, but over the authority's.
	other, err := openThread(filepath.Join(s.dataDir, "threads", "t2"), &threadMeta{ID: "t2", Status: "idle"})
	if err != nil {
		t.Fatal(err)
	}
	s.threads["t2"] = other
	if _, err := s.storeAsset(other, src, "c.bin", "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.storeAssetBytes(other, bytes.Repeat([]byte("b"), 40), "d.bin"); !errors.As(err, &qe) || !strings.Contains(err.Error(), "the authority's shared files") {
		t.Fatalf("over the authority's quota: %v", err)
	}
	// Removed threads free theirs once the total is counted again.
	os.RemoveAll(th.dir)
	s.files.mu.Lock()
	s.files.at = time.Time{}
	s.files.mu.Unlock()
	if _, err := s.storeAssetBytes(other, bytes.Repeat([]byte("b"), 30), "d.bin"); err != nil {
		t.Fatal(err)
	}
}

func TestFinishedRunsArePruned(t *testing.T) {
	h := newToolHost(dataTempDir(t))
	now := time.Now()
	mk := func(id string, ended bool, at time.Time) {
		h.runs[id] = &toolRun{ID: id, notify: make(chan struct{}), ended: ended, endedAt: at}
	}
	mk("old", true, now.Add(-keepRunsFor-time.Minute))
	mk("running", false, time.Time{})
	for i := 0; i < maxEndedRuns+5; i++ {
		mk(fmt.Sprintf("r%03d", i), true, now.Add(-time.Duration(maxEndedRuns+5-i)*time.Second))
	}
	h.pruneRunsLocked(now)
	if h.runs["old"] != nil || h.runs["running"] == nil {
		t.Fatal("pruned the wrong runs")
	}
	if len(h.runs) != maxEndedRuns+1 {
		t.Fatalf("%d runs kept", len(h.runs))
	}
	for i := 0; i < 5; i++ {
		if h.runs[fmt.Sprintf("r%03d", i)] != nil {
			t.Fatalf("kept r%03d, one of the oldest", i)
		}
	}
}

func TestViewersStayBounded(t *testing.T) {
	var v viewers
	for i := 0; i < 3*maxViewers; i++ {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("10.0.%d.%d", i/256, i%256))
		v.note(r)
	}
	if len(v.seen) > maxViewers {
		t.Fatalf("%d viewers remembered", len(v.seen))
	}
}
