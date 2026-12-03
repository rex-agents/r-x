package rux

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Events read back from events.jsonl, once they've left the window, are the ones loading keeps:
// numbered past a lost write's gap and a repeated id, with a runner's rux_ events checked.
func TestDiskEventsReadAsLoaded(t *testing.T) {
	dir := filepath.Join(dataTempDir(t), "t1")
	os.MkdirAll(dir, 0o700)
	meta, _ := json.Marshal(threadMeta{ID: "t1", Status: "idle"})
	os.WriteFile(filepath.Join(dir, "meta.json"), meta, 0o600)
	var log bytes.Buffer
	put := func(id int64, src string, ev json.RawMessage) {
		b, _ := json.Marshal(storedEvent{ID: id, TS: 1, Src: src, Ev: ev})
		log.Write(append(b, '\n'))
	}
	put(1, "rux", ruxEv("rux_test", "n", 1))
	put(2, "runner", ruxEv("rux_user", "mid", "m-old", "text", "typed long ago")) // from before provenance checks
	put(3, "runner", ruxEv("rux_bogus", "x", 1))
	put(5, "rux", ruxEv("rux_test", "n", 5)) // 4 was lost
	put(5, "rux", ruxEv("rux_test", "n", 6)) // a repeated id
	for id := int64(7); id <= 150; id++ {
		put(id, "rux", ruxEv("rux_test", "n", id))
	}
	log.WriteString(`{"id":151,"ts":1,"src":"ru`) // half a write
	os.WriteFile(filepath.Join(dir, "events.jsonl"), log.Bytes(), 0o600)

	load := func() *thread {
		th, err := openThread(dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { th.logf.Close() })
		return th
	}
	whole := load() // everything in memory
	smallWindow(t, 3)
	small := load()
	if whole.lastIDLocked() != 150 || small.lastIDLocked() != 150 {
		t.Fatalf("last ids %d and %d, want 150", whole.lastIDLocked(), small.lastIDLocked())
	}
	if small.evBase < 140 {
		t.Fatalf("window base %d: the small window kept too much", small.evBase)
	}
	mem := map[int64][]byte{}
	for i, l := range whole.events {
		mem[int64(i)+1] = l
	}
	got := map[int64]bool{}
	small.rangeEachLocked(1, 150)(func(l idLine) bool {
		got[l.id] = true
		id, _ := lineID(l.line)
		if id != l.id {
			t.Errorf("event %d read back with id %d: %s", l.id, id, l.line)
		}
		if !bytes.Equal(l.line, mem[l.id]) {
			t.Errorf("event %d read back as %s, loaded as %s", l.id, l.line, mem[l.id])
		}
		return true
	})
	for id := int64(1); id <= 150; id++ {
		if !got[id] && id != 4 { // the gap is only a placeholder in memory
			t.Errorf("event %d missing from the read back", id)
		}
	}
	if l := small.eventLocked(2); !bytes.Contains(l, []byte(`"rux_imported"`)) || !bytes.Contains(l, []byte(`"src":"runner"`)) {
		t.Errorf("an old runner rux_user read back as %s, want it shown as the guest's text", l)
	}
	if l := small.eventLocked(3); !bytes.Contains(l, []byte(`"rux_runner_event"`)) {
		t.Errorf("an unknown runner rux_ event read back as %s", l)
	}
}

// Events that couldn't be written stay in memory, whatever the window, and the index marks
// recorded once they're written find them.
func TestPendingEventsStayInTheWindow(t *testing.T) {
	smallWindow(t, 2)
	th := openTestThread(t)
	for i := 1; i <= 60; i++ {
		th.event(ruxEv("rux_test", "n", i))
	}
	stop := failWrites(t, "events.jsonl", 1, syscall.ENOSPC)
	for i := 61; i <= 75; i++ { // id 65 carries an index mark
		th.event(ruxEv("rux_test", "n", i))
	}
	th.mu.Lock()
	pending, inMem := len(th.store.pending), th.lastIDLocked()-th.evBase
	th.mu.Unlock()
	if pending < 15 || inMem < int64(pending) {
		t.Fatalf("%d events waiting, %d in memory: waiting events left memory", pending, inMem)
	}
	stop()
	for i := 76; i <= 200; i++ {
		th.event(ruxEv("rux_test", "n", i))
	}
	th.mu.Lock()
	defer th.mu.Unlock()
	if len(th.store.pending) != 0 || len(th.events) > 2 {
		t.Fatalf("%d waiting, %d in memory once writes work", len(th.store.pending), len(th.events))
	}
	ids := storedIDs(t, th.dir)
	if int64(len(ids)) != th.lastIDLocked() {
		t.Fatalf("events.jsonl has %d events, last id %d", len(ids), th.lastIDLocked())
	}
	for _, id := range []int64{1, 64, 65, 66, 75, 129, 130, 150} {
		l := th.eventLocked(id)
		var se storedEvent
		if json.Unmarshal(l, &se) != nil || se.ID != id {
			t.Errorf("event %d read back as %s", id, l)
		}
	}
	n := int64(0)
	th.rangeEachLocked(1, th.lastIDLocked())(func(l idLine) bool {
		n++
		if id, _ := lineID(l.line); id != l.id || l.id != n {
			t.Errorf("read back %d as id %d (line id %d)", n, l.id, id)
			return false
		}
		return true
	})
	if n != th.lastIDLocked() {
		t.Errorf("read back %d events, want %d", n, th.lastIDLocked())
	}
}
