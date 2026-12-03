package rux

import (
	"encoding/json"
	"fmt"
	"github.com/rex-agents/r-x/internal/rux/authapi"
	"log"
	"path/filepath"
	"time"
)

// A thread's storage health. Every write to its files is checked (durable.go). When one fails
// the thread is "storage degraded": its summary says so (Health.Storage) and the apps show a
// banner. Events that couldn't be written stay in memory, in order, and are written before the
// next one; meta.json is saved again once writes work. The first write that works clears it.

type threadStore struct {
	err         string   // the latest failed write, "" when writes work
	metaDirty   bool     // meta.json is behind: saving it failed
	pending     [][]byte // events in memory that events.jsonl doesn't have yet, oldest first
	reported    string   // the health last put in the log as rux_health
	inHealth    bool     // appending rux_health now
	runner      runnerHealth
	undelivered int            // queued messages the runner hasn't acked after resendTries sends
	tries       map[string]int // sends of each queued message not acked yet (delivery.go)
	nack        string         // why the runner last refused a message
	away        time.Time      // when its runner disconnected; zero: not since this server started
}

// noteStorage records how a write to one of t's files went. It doesn't take t.mu; callers
// hold it where the thread is shared.
func (t *thread) noteStorage(what string, err error) {
	if err != nil {
		msg := "saving " + what + ": " + diskErrText(err)
		if t.store.err != msg {
			log.Printf("thread %s: %s", t.meta.ID, msg)
		}
		t.store.err = msg
		return
	}
	if t.store.err == "" {
		return
	}
	if t.store.metaDirty && what != "meta.json" {
		t.saveMeta() // writes work again: catch meta.json up
	}
	if !t.store.metaDirty && len(t.store.pending) == 0 {
		log.Printf("thread %s: writes work again", t.meta.ID)
		t.store.err = ""
	}
}

// writeEventLocked keeps an event's line in memory (the window, eventlog.go) and writes it to
// events.jsonl after any still waiting. A failed write keeps them all, in memory too, for the
// next try. Hold t.mu.
func (t *thread) writeEventLocked(line []byte) {
	if t.logf != nil { // a thread with no directory (tests) only keeps it
		t.store.pending = append(t.store.pending, line) // first, so the window keeps it until it's written
	}
	t.keepEventLocked(line, -1) // its index mark is recorded when it's written
	t.flushEventsLocked()
}

// flushEventsLocked writes the events waiting for the disk, recording an index mark where a
// line is actually written, and lets written ones leave the window. Hold t.mu.
func (t *thread) flushEventsLocked() {
	if t.logf == nil {
		return
	}
	for len(t.store.pending) > 0 {
		id := t.lastIDLocked() - int64(len(t.store.pending)) + 1
		line := t.store.pending[0]
		if err := appendLine(t.logf, line, false); err != nil {
			if st, serr := t.logf.Stat(); serr != nil || st.Size() != t.logSize {
				t.logSize = -1 // a partial line may be left: offsets after this aren't known
			}
			t.noteStorage("events.jsonl", err)
			return
		}
		if t.logSize >= 0 {
			if (id-1)%evMarkEvery == 0 {
				t.evMarks = append(t.evMarks, evMark{id, t.logSize})
			}
			t.logSize += int64(len(line)) + 1
		}
		t.store.pending[0] = nil
		t.store.pending = t.store.pending[1:]
	}
	if len(t.store.pending) == 0 {
		t.store.pending = nil
	}
	t.trimEventsLocked()
	t.noteStorage("events.jsonl", nil)
}

// retryStorageLocked tries the writes that failed again: the events waiting and meta.json.
// Hold t.mu.
func (t *thread) retryStorageLocked() {
	if t.store.err == "" {
		return
	}
	t.flushEventsLocked()
	if t.store.metaDirty {
		t.saveMeta()
	}
	t.healthEventLocked()
}

// healthLocked is t's health for its summary; nil when all is well. Hold t.mu.
func (t *thread) healthLocked() *authapi.ThreadHealth {
	h := authapi.ThreadHealth{Storage: t.store.err, Undelivered: t.store.undelivered}
	if r := t.store.runner; r.problem() != "" {
		h.Runner, h.RunnerFree, h.RunnerReadOnly = r.problem(), r.Free, r.ReadOnly
	}
	if h == (authapi.ThreadHealth{}) {
		return nil
	}
	return &h
}

// healthEventLocked puts a rux_health event in the log when t's health changed since the last
// one, so the apps refresh it. Hold t.mu.
func (t *thread) healthEventLocked() {
	if t.store.inHealth {
		return
	}
	h := t.healthLocked()
	// What changed, leaving out the free space, which moves with every report. "" is healthy.
	key := ""
	if h != nil {
		r := t.store.runner
		key = fmt.Sprintf("%q %v %q %v %d", t.store.err, r.ReadOnly, r.Err, r.Total > 0 && r.Free < guestLowFree, t.store.undelivered)
	}
	if key == t.store.reported {
		return
	}
	t.store.reported = key
	t.store.inHealth = true
	t.appendLocked("rux", 0, ruxEv("rux_health", "health", h))
	t.store.inHealth = false
	if t.onStatus != nil {
		t.onStatus() // the summaries carry it
	}
}

// usagePath is where a thread's metered use is kept.
func (t *thread) usagePath() string { return filepath.Join(t.dir, "usage.json") }

// placeEventLocked keeps a loaded event's id equal to its place in the thread's events (the
// next id is lastIDLocked()+1). Writes lost to a full disk leave holes: the ids missing before
// this one become rux_gap placeholders, which the apps skip, so ids already seen are never
// handed out again. An id that repeats an earlier one (from before writes were checked) is
// numbered on from the last. It's the rule diskEventID reads events.jsonl back by. off is where
// the line starts in events.jsonl (-1: not known). It returns the line to keep. Hold t.mu, or
// own t.
func (t *thread) placeEventLocked(line []byte, id, off int64) []byte {
	next := t.lastIDLocked() + 1
	if id <= 0 || id == next {
		return line
	}
	if id > next {
		for g := next; g < id; g++ {
			t.keepEventLocked(gapLine(g), off) // a mark here finds the next line on disk, whose id is later
		}
		return line
	}
	var se storedEvent
	if json.Unmarshal(line, &se) != nil {
		return line
	}
	se.ID = next
	b, err := json.Marshal(se)
	if err != nil {
		return line
	}
	return b
}

// gapLine stands in for an event lost before it reached the disk.
func gapLine(id int64) []byte {
	b, _ := json.Marshal(storedEvent{ID: id, Src: "rux", Ev: ruxEv("rux_gap")})
	return b
}
