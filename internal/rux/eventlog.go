package rux

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
)

// A thread's events live in events.jsonl. Memory holds only its latest ones, the window: at
// most eventWindow events and eventWindowBytes of them (the newest is always kept). Earlier
// events are read back from the file when asked for (paging, a note about an old event, an
// old UI's answer). A sparse index of file offsets, one every evMarkEvery ids, makes that
// a short read rather than a scan of the whole file.
//
// events[i] has id evBase+i+1; ids at or below evBase are only on disk.

var (
	eventWindow      = 4000     // events per thread kept in memory
	eventWindowBytes = 16 << 20 // and their total size
)

const evMarkEvery = 64

// evMark is where event id's line starts in events.jsonl.
type evMark struct{ id, off int64 }

func (t *thread) eventsPath() string { return filepath.Join(t.dir, "events.jsonl") }

// lastIDLocked is the id of t's latest event (0: none). Hold t.mu.
func (t *thread) lastIDLocked() int64 { return t.evBase + int64(len(t.events)) }

// firstMemIDLocked is the id of the oldest event in memory. Hold t.mu.
func (t *thread) firstMemIDLocked() int64 { return t.evBase + 1 }

// memEventLocked is event id if it's in memory; nil otherwise. Hold t.mu.
func (t *thread) memEventLocked(id int64) []byte {
	if id <= t.evBase || id > t.lastIDLocked() {
		return nil
	}
	return t.events[id-t.evBase-1]
}

// eventLocked is event id, from memory or the file; nil if there's no such event. Hold t.mu.
func (t *thread) eventLocked(id int64) []byte {
	if l := t.memEventLocked(id); l != nil || id > t.evBase || id < 1 {
		return l
	}
	lines, _ := t.diskReaderLocked().read(id, id)
	if len(lines) == 0 {
		return nil
	}
	return lines[0]
}

// eventsLocked is events from..to (inclusive) that exist, oldest first, from the file for
// those no longer in memory. Hold t.mu.
func (t *thread) eventsLocked(from, to int64) [][]byte {
	from, to = max(from, 1), min(to, t.lastIDLocked())
	if from > to {
		return nil
	}
	var out [][]byte
	if from <= t.evBase {
		out, _ = t.diskReaderLocked().read(from, min(to, t.evBase))
		from = t.evBase + 1
	}
	for id := from; id <= to; id++ {
		out = append(out, t.events[id-t.evBase-1])
	}
	return out
}

// idLine is an event and its id.
type idLine struct {
	id   int64
	line []byte
}

// rangeLocked captures events from..to (inclusive) under t.mu and returns a function that
// reads them, oldest first, without it: the ones in memory are copied now, older ones are
// read from the file (which only grows) when it's called. Hold t.mu.
func (t *thread) rangeLocked(from, to int64) func() []idLine {
	each := t.rangeEachLocked(from, to)
	return func() []idLine {
		var out []idLine
		each(func(l idLine) bool {
			out = append(out, idLine{l.id, append([]byte(nil), l.line...)})
			return true
		})
		return out
	}
}

// rangeEachLocked is rangeLocked for a caller that streams them: the function it returns
// calls fn with each event until fn returns false. A line read from the file is only valid
// during the call. Hold t.mu.
func (t *thread) rangeEachLocked(from, to int64) func(fn func(idLine) bool) {
	from, to = max(from, 1), min(to, t.lastIDLocked())
	var mem []idLine
	for id := max(from, t.evBase+1); id <= to; id++ {
		mem = append(mem, idLine{id, t.events[id-t.evBase-1]})
	}
	r, diskTo := t.diskReaderLocked(), min(to, t.evBase)
	return func(fn func(idLine) bool) {
		if from <= diskTo {
			stopped := false
			r.each(from, diskTo, func(id int64, line []byte) bool {
				stopped = !fn(idLine{id, line})
				return !stopped
			})
			if stopped {
				return
			}
		}
		for _, l := range mem {
			if !fn(l) {
				return
			}
		}
	}
}

// onDiskLocked is the latest id whose line is in events.jsonl, so it may leave memory: events
// still waiting for the disk (storage.go) never do. Hold t.mu.
func (t *thread) onDiskLocked() int64 {
	if t.logf == nil {
		return 0 // a thread without a log file (tests) keeps everything in memory
	}
	return t.lastIDLocked() - int64(len(t.store.pending))
}

// keepEventLocked adds the event with the next id to memory, and lets the oldest go once the
// window is full. off is where its line starts in events.jsonl (-1: not known). Hold t.mu.
func (t *thread) keepEventLocked(line []byte, off int64) {
	id := t.lastIDLocked() + 1
	if off >= 0 && (id-1)%evMarkEvery == 0 {
		t.evMarks = append(t.evMarks, evMark{id, off})
	}
	t.events = append(t.events, line)
	t.evBytes += int64(len(line))
	t.trimEventsLocked()
}

// trimEventsLocked drops the oldest events from memory while the window is over its limits,
// keeping the newest and anything not yet written. Hold t.mu.
func (t *thread) trimEventsLocked() {
	keepFrom := t.onDiskLocked() // ids above this aren't in the file yet
	n := 0
	for len(t.events)-n > 1 && (len(t.events)-n > eventWindow || t.evBytes > int64(eventWindowBytes)) &&
		t.evBase+int64(n)+1 <= keepFrom {
		t.evBytes -= int64(len(t.events[n]))
		t.events[n] = nil
		n++
	}
	if n == 0 {
		return
	}
	t.events = t.events[n:]
	t.evBase += int64(n)
}

// diskReaderLocked captures what a read of events.jsonl needs, so the read itself can happen
// without t.mu. Hold t.mu.
func (t *thread) diskReaderLocked() eventReader {
	return eventReader{path: t.eventsPath(), marks: t.evMarks, limit: t.evBase, dirs: t.runnerDirsLocked()}
}

// eventReader reads events back from a thread's events.jsonl.
type eventReader struct {
	path  string
	marks []evMark   // ascending ids
	limit int64      // no id above this is read (they're in memory, and maybe not in the file)
	dirs  runnerDirs // for checking a runner's rux_checkout, as loading does
}

// scan calls fn with every event the reader may read (those no longer in memory), oldest
// first, until fn returns false.
func (r eventReader) scan(fn func(line []byte) bool) {
	r.each(1, r.limit, func(_ int64, line []byte) bool { return fn(line) })
}

// read returns the events from..to (inclusive, clipped to the reader's limit), oldest first,
// each capped like a stored event.
func (r eventReader) read(from, to int64) ([][]byte, error) {
	var out [][]byte
	err := r.each(from, min(to, r.limit), func(_ int64, line []byte) bool {
		out = append(out, append([]byte(nil), line...))
		return true
	})
	return out, err
}

// each calls fn with every event from..to, oldest first, until it returns false. line is only
// valid during the call.
func (r eventReader) each(from, to int64, fn func(id int64, line []byte) bool) error {
	if from > to || to < 1 {
		return nil
	}
	f, err := os.Open(r.path)
	if err != nil {
		return err
	}
	defer f.Close()
	// The last mark at or before from.
	prev, off := int64(0), int64(0)
	if i := sort.Search(len(r.marks), func(i int) bool { return r.marks[i].id > from }); i > 0 {
		prev, off = r.marks[i-1].id-1, r.marks[i-1].off
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return err
	}
	lr := newLineReader(f)
	for {
		line, err := lr.next()
		if len(line) > 0 || err == nil { // numbered as loading numbers them
			id := diskEventID(prev, line)
			prev = id
			if id > to {
				return nil
			}
			if id >= from && !fn(id, r.asLoaded(id, line)) {
				return nil
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

// asLoaded is a line read back from events.jsonl as loading would have kept it: with the id it
// was numbered with (placeEventLocked) and a runner's rux_ event checked (vetStoredLocked).
// Messages queued long ago aren't in the queued index any more, so a runner's rux_user here,
// which only a log from before these checks has, shows as text the guest reported.
func (r eventReader) asLoaded(id int64, line []byte) []byte {
	if bytes.Contains(line, []byte(`"src":"runner"`)) && bytes.Contains(line, []byte(`"rux_`)) {
		line = vetStoredLine(line, nil, r.dirs.valid)
	}
	if got, ok := lineID(line); ok && got == id {
		return line
	}
	var se storedEvent
	if json.Unmarshal(line, &se) != nil {
		return line
	}
	se.ID = id
	if b, err := json.Marshal(se); err == nil {
		return b
	}
	return line
}

// diskEventID numbers a line read back from events.jsonl, given the id before it: the line's
// own id when it's a later one, otherwise the next. Loading numbers lines the same way as it
// reads them.
func diskEventID(prev int64, line []byte) int64 {
	if id, ok := lineID(line); ok && id > prev {
		return id
	}
	return prev + 1
}

// lineID reads a stored event's id from the start of its line without decoding the rest.
func lineID(line []byte) (int64, bool) {
	rest, ok := bytes.CutPrefix(line, []byte(`{"id":`))
	if !ok {
		return 0, false
	}
	end := bytes.IndexAny(rest, ",}")
	if end <= 0 {
		return 0, false
	}
	id, err := strconv.ParseInt(string(rest[:end]), 10, 64)
	return id, err == nil
}

// eventHead is a stored event without its payload.
type eventHead struct {
	ID   int64  `json:"id"`
	TS   int64  `json:"ts"`
	Src  string `json:"src"`
	RSeq int64  `json:"rseq,omitempty"`
}

// parseHead reads a stored event's id, time, source and runner seq, and returns its payload,
// without decoding the payload: storedEvent's fields come in this order. A line in any other
// shape is decoded whole.
func parseHead(line []byte) (eventHead, json.RawMessage, bool) {
	var h eventHead
	if i := bytes.Index(line, []byte(`,"ev":`)); i > 0 && bytes.HasSuffix(line, []byte("}")) &&
		bytes.IndexByte(line[:i], '{') == 0 && bytes.Count(line[:i], []byte("{")) == 1 {
		head := append(append(make([]byte, 0, i+1), line[:i]...), '}')
		if json.Unmarshal(head, &h) == nil {
			return h, line[i+len(`,"ev":`) : len(line)-1], true
		}
	}
	var se storedEvent
	if json.Unmarshal(line, &se) != nil {
		return h, nil, false
	}
	return eventHead{se.ID, se.TS, se.Src, se.RSeq}, se.Ev, true
}

// lineReader reads newline-separated lines of any length, capping each one: a line too long
// to keep is replaced by a stand-in event (capStoredLine).
type lineReader struct {
	r   *bufio.Reader
	buf []byte
}

func newLineReader(f io.Reader) *lineReader {
	return &lineReader{r: bufio.NewReaderSize(f, 1<<20)}
}

// next is the next line without its newline, and the bytes it took in the file. At the end
// it returns the last line (if unterminated) with io.EOF.
func (lr *lineReader) next() ([]byte, error) {
	line, _, err := lr.nextN()
	return line, err
}

func (lr *lineReader) nextN() ([]byte, int64, error) {
	lr.buf = lr.buf[:0]
	var n int64
	over := false
	for {
		chunk, err := lr.r.ReadSlice('\n')
		n += int64(len(chunk))
		if !over {
			if len(lr.buf)+len(chunk) > maxStoredLine {
				over = true // keep only the start, for its id
				lr.buf = append(lr.buf, chunk[:max(0, min(len(chunk), 256-len(lr.buf)))]...)
			} else {
				lr.buf = append(lr.buf, chunk...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		line := bytes.TrimSuffix(lr.buf, []byte("\n"))
		if over {
			line = capStoredLine(line, n)
		}
		return line, n, err
	}
}
