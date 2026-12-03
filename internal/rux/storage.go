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

// writeEventLocked writes an event's line to events.jsonl after any still waiting. A failed
// write keeps them all for the next try. Hold t.mu.
func (t *thread) writeEventLocked(line []byte) {
	if t.logf == nil {
		return // a thread with no directory (tests)
	}
	t.store.pending = append(t.store.pending, line)
	t.flushEventsLocked()
}

// flushEventsLocked writes the events waiting for the disk. Hold t.mu.
func (t *thread) flushEventsLocked() {
	if t.logf == nil {
		return
	}
	for len(t.store.pending) > 0 {
		if err := appendLine(t.logf, t.store.pending[0], false); err != nil {
			t.noteStorage("events.jsonl", err)
			return
		}
		t.store.pending[0] = nil
		t.store.pending = t.store.pending[1:]
	}
	if len(t.store.pending) == 0 {
		t.store.pending = nil
	}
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
	// What changed, leaving out the free space, which moves with every report.
	r := t.store.runner
	key := fmt.Sprintf("%q %v %q %v %d", t.store.err, r.ReadOnly, r.Err, r.Total > 0 && r.Free < guestLowFree, t.store.undelivered)
	if key == t.store.reported {
		return
	}
	if t.store.reported == "" && h == nil {
		t.store.reported = key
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

// placeEventLocked keeps a loaded event's id equal to its place in t.events (events[i] has id
// i+1). Writes lost to a full disk leave holes: the ids missing before this one become
// rux_gap placeholders, which the apps skip, so ids already seen are never handed out again.
// An id that repeats an earlier one (from before writes were checked) is numbered on from the
// last. It returns the line to keep. Hold t.mu, or own t.
func (t *thread) placeEventLocked(line []byte, se *storedEvent) []byte {
	next := int64(len(t.events)) + 1
	if se.ID <= 0 || se.ID == next {
		return line
	}
	if se.ID > next {
		for id := next; id < se.ID; id++ {
			t.events = append(t.events, gapLine(id))
		}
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
