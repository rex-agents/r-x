package rux

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// What a runner may put in a thread's log. A runner sends its agent's stream (Claude Code's
// stream-json, or the codex bridge's translation of it: types without the rux_ prefix) and a
// fixed set of rux_ events about itself. Every other rux_ type is rux's own (shared files, UI
// blocks, queued messages, feedback, setup, reviews, picks...), so one from a runner is stored as
// an inert rux_runner_event that names the type and nothing else.
//
// A runner's rux_user (it handed a message to the agent) is shown from what rux queued, not from
// what the runner says: its mid is matched to the message rux queued for the thread, and the
// event is stored as rux's (src "rux") with rux's text and attachments. One whose mid rux didn't
// queue, such as a turn typed in a native session and imported on handback, is stored as
// rux_imported: the apps show it as text the guest reported, not as the user's.
var runnerRuxTypes = map[string]bool{
	"rux_user":         true, // checked against the queued messages
	"rux_delivered":    true,
	"rux_interrupt":    true,
	"rux_claude_start": true,
	"rux_stdout":       true,
	"rux_stderr":       true,
	"rux_exit":         true,
	"rux_setup":        true,
	"rux_preparing":    true,
	"rux_error":        true,
	"rux_setup_failed": true,
	"rux_ready":        true,
	"rux_checkout":     true, // its branch and dir are checked
	"rux_native":       true,
	"rux_native_held":  true,
}

// queuedMsg is a user message rux queued for a thread's runner, as the apps show it.
type queuedMsg struct {
	ID     string           `json:"id"`
	Text   string           `json:"text"`
	Images []string         `json:"images,omitempty"`
	Files  []map[string]any `json:"files,omitempty"`
	At     int64            `json:"at,omitempty"` // unix ms, when it was first queued

	matched bool   // the runner's rux_user for it has been stored
	n       uint64 // order added, for keeping the newest
}

// The queued index needs a message until the runner's rux_user for it is stored and the message
// has left the outbox (until then a reprovision can send it again). Unmatched ones are kept a
// while, in case the runner reports them late, within these bounds.
const (
	queuedKeep         = 500                // unmatched entries kept, newest first
	queuedMaxAge       = 7 * 24 * time.Hour // and for no longer than this
	queuedCompactLines = 1000               // queued.jsonl is rewritten past this many lines, if over half are stale
)

func (t *thread) queuedPath() string { return filepath.Join(t.dir, "queued.jsonl") }

// noteQueuedLocked records a user message rux queued, once per id: a message queued again
// (after a reprovision, with a recap in front) keeps the text it was first queued with.
// persist writes it to queued.jsonl. Hold t.mu.
func (t *thread) noteQueuedLocked(m wireMsg, persist bool) {
	if m.T != "user" || m.ID == "" {
		return
	}
	if _, ok := t.queued[m.ID]; ok {
		return
	}
	urls, others := attachmentRefs(m.Files)
	q := t.addQueuedLocked(queuedMsg{ID: m.ID, Text: m.Text, Images: urls, Files: others})
	if persist && t.dir != "" {
		if b, err := json.Marshal(q); err == nil {
			if f, err := os.OpenFile(t.queuedPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
				if _, err := f.Write(append(b, '\n')); err == nil {
					t.queuedLines++
				}
				f.Close()
			}
		}
	}
	if len(t.queued) > queuedKeep+queuedKeep/10 {
		t.pruneQueuedLocked(time.Now())
	}
	t.maybeCompactQueuedLocked()
}

func (t *thread) addQueuedLocked(q queuedMsg) queuedMsg {
	if t.queued == nil {
		t.queued = map[string]queuedMsg{}
	}
	if old, ok := t.queued[q.ID]; ok {
		return old
	}
	if q.At == 0 {
		q.At = time.Now().UnixMilli()
	}
	t.queuedSeq++
	q.n = t.queuedSeq
	t.queued[q.ID] = q
	return q
}

// inOutboxLocked reports whether id is still waiting for the runner's ack. Hold t.mu.
func (t *thread) inOutboxLocked(id string) bool {
	for _, it := range t.outbox {
		if it.ID == id {
			return true
		}
	}
	return false
}

// queuedMatchedLocked notes that the runner's rux_user for id has been stored; the entry goes
// once the message has also left the outbox. Hold t.mu.
func (t *thread) queuedMatchedLocked(id string) {
	q, ok := t.queued[id]
	if !ok {
		return
	}
	if !t.inOutboxLocked(id) {
		delete(t.queued, id)
		return
	}
	q.matched = true
	t.queued[id] = q
}

// queuedAckedLocked drops id's entry when the runner acks it after its rux_user was stored.
// Hold t.mu.
func (t *thread) queuedAckedLocked(id string) {
	if q, ok := t.queued[id]; ok && q.matched && !t.inOutboxLocked(id) {
		delete(t.queued, id)
	}
}

// pruneQueuedLocked drops matched entries, and unmatched ones past queuedMaxAge or beyond the
// newest queuedKeep. A message still in the outbox is always kept. Hold t.mu.
func (t *thread) pruneQueuedLocked(now time.Time) {
	out := map[string]bool{}
	for _, it := range t.outbox {
		out[it.ID] = true
	}
	cutoff := now.Add(-queuedMaxAge).UnixMilli()
	var rest []queuedMsg
	for id, q := range t.queued {
		switch {
		case out[id]:
		case q.matched || q.At < cutoff:
			delete(t.queued, id)
		default:
			rest = append(rest, q)
		}
	}
	if len(rest) > queuedKeep {
		sort.Slice(rest, func(i, j int) bool { return rest[i].n > rest[j].n })
		for _, q := range rest[queuedKeep:] {
			delete(t.queued, q.ID)
		}
	}
}

// maybeCompactQueuedLocked rewrites queued.jsonl once it holds many more lines than entries.
// Hold t.mu.
func (t *thread) maybeCompactQueuedLocked() {
	if t.queuedLines > queuedCompactLines && t.queuedLines > 2*len(t.queued) {
		t.compactQueuedLocked()
	}
}

// compactQueuedLocked rewrites queued.jsonl with just the entries kept, through a temp file and
// a rename. Hold t.mu.
func (t *thread) compactQueuedLocked() {
	if t.dir == "" {
		return
	}
	qs := make([]queuedMsg, 0, len(t.queued))
	for _, q := range t.queued {
		qs = append(qs, q)
	}
	sort.Slice(qs, func(i, j int) bool { return qs[i].n < qs[j].n })
	tmp := t.queuedPath() + ".tmp"
	w, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	for _, q := range qs {
		b, _ := json.Marshal(q)
		w.Write(append(b, '\n'))
	}
	if w.Sync() == nil && w.Close() == nil && os.Rename(tmp, t.queuedPath()) == nil {
		t.queuedLines = len(qs)
		return
	}
	w.Close()
	os.Remove(tmp)
}

// loadQueued reads queued.jsonl back. The first prompt (id "prompt") is the thread's own.
func (t *thread) loadQueued() {
	if t.meta.Prompt != "" {
		t.addQueuedLocked(queuedMsg{ID: "prompt", Text: t.meta.Prompt})
	}
	f, err := os.Open(t.queuedPath())
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), wsReadLimit)
	for sc.Scan() {
		t.queuedLines++
		var q queuedMsg
		if json.Unmarshal(sc.Bytes(), &q) == nil && q.ID != "" {
			t.addQueuedLocked(q)
		}
	}
}

// finishLoadQueuedLocked bounds the index once the log and outbox are read, and compacts
// queued.jsonl if it holds lines for entries no longer kept. Hold t.mu.
func (t *thread) finishLoadQueuedLocked() {
	t.pruneQueuedLocked(time.Now())
	if t.queuedLines > len(t.queued) {
		t.compactQueuedLocked()
	}
}

// noteQueuedEvent learns from an event as the log is read back: a queued message from rux's
// own rux_queued event (a log from before queued.jsonl, or one whose file is gone), and which
// queued messages the runner has reported (a rux_user stored as rux's).
func (t *thread) noteQueuedEvent(src string, ts int64, ev json.RawMessage) {
	if src != "rux" || !bytes.Contains(ev, []byte(`"rux_`)) {
		return
	}
	var q struct {
		Type, Mid, Text string
		Images          []string
		Files           []map[string]any
	}
	if json.Unmarshal(ev, &q) != nil || q.Mid == "" {
		return
	}
	switch q.Type {
	case "rux_queued":
		t.addQueuedLocked(queuedMsg{ID: q.Mid, Text: q.Text, Images: q.Images, Files: q.Files, At: ts})
	case "rux_user":
		if e, ok := t.queued[q.Mid]; ok {
			e.matched = true // finishLoadQueuedLocked drops it unless it's still in the outbox
			t.queued[q.Mid] = e
		}
	}
}

// vetRunnerEventLocked is what rux stores for an event a runner sent: the source to store it
// under and the event. Hold t.mu.
func (t *thread) vetRunnerEventLocked(ev json.RawMessage) (string, json.RawMessage) {
	return vetRunnerEvent(ev, t.queuedLookupLocked, t.validRunnerDirLocked)
}

func (t *thread) queuedLookupLocked(mid string) (queuedMsg, bool) {
	q, ok := t.queued[mid]
	return q, ok
}

// vetRunnerEvent is vetRunnerEventLocked's rule, given the queued message under a mid (none:
// nil) and whether a dir is one the runner may say it works in.
func vetRunnerEvent(ev json.RawMessage, queued func(mid string) (queuedMsg, bool), validDir func(string) bool) (string, json.RawMessage) {
	var e struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(ev, &e) != nil {
		return "runner", ruxEv("rux_runner_event", "orig", "")
	}
	if !strings.HasPrefix(e.Type, "rux_") {
		return "runner", ev // the agent's own stream
	}
	if !runnerRuxTypes[e.Type] {
		return "runner", ruxEv("rux_runner_event", "orig", clipText(e.Type, 64))
	}
	switch e.Type {
	case "rux_user":
		var u struct {
			Mid, Text, Via string
		}
		json.Unmarshal(ev, &u)
		if q, ok := lookupQueued(queued, u.Mid); ok {
			return "rux", ruxEv("rux_user", "text", q.Text, "images", q.Images, "files", q.Files, "mid", q.ID)
		}
		return "runner", ruxEv("rux_imported", "text", clipText(u.Text, 64<<10), "via", clipText(u.Via, 32))
	case "rux_checkout":
		var c struct{ Branch, Dir string }
		json.Unmarshal(ev, &c)
		if !validWorkBranch(c.Branch) && c.Branch != "HEAD" {
			c.Branch = ""
		}
		if !validDir(c.Dir) {
			c.Dir = ""
		}
		return "runner", ruxEv("rux_checkout", "branch", c.Branch, "dir", c.Dir)
	}
	return "runner", ev
}

// vetStoredLocked re-checks a stored runner event read back from a thread's log, so one stored
// before these checks (or by an older rux) is shown as it would be stored now.
func (t *thread) vetStoredLocked(line []byte) []byte {
	return vetStoredLine(line, t.queuedLookupLocked, t.validRunnerDirLocked)
}

// vetStoredLine is vetStoredLocked's rule, with vetRunnerEvent's arguments.
func vetStoredLine(line []byte, queued func(mid string) (queuedMsg, bool), validDir func(string) bool) []byte {
	var se storedEvent
	if json.Unmarshal(line, &se) != nil || se.Src != "runner" {
		return line
	}
	var src string
	var ev json.RawMessage
	var im struct{ Type, Text, Via string }
	if json.Unmarshal(se.Ev, &im) == nil && im.Type == "rux_imported" {
		// rux stores an unmatched rux_user this way; a runner can't send one (it's made inert
		// on the way in), so keep it, with the same limits.
		src, ev = "runner", ruxEv("rux_imported", "text", clipText(im.Text, 64<<10), "via", clipText(im.Via, 32))
	} else {
		src, ev = vetRunnerEvent(se.Ev, queued, validDir)
	}
	if src == se.Src && string(ev) == string(se.Ev) {
		return line
	}
	se.Src, se.Ev = src, ev
	if b, err := json.Marshal(se); err == nil {
		return b
	}
	return line
}

func lookupQueued(queued func(string) (queuedMsg, bool), mid string) (queuedMsg, bool) {
	if queued == nil || mid == "" {
		return queuedMsg{}, false
	}
	return queued(mid)
}

var homeRootRe = regexp.MustCompile(`^/(root|home/[^/]+|Users/[^/]+)/[^/]`)

// validRunnerDirLocked reports whether dir is a place t's runner may say it works in: the dir
// rux gave it when rux chose one (a task agent's worktree, the local backend's checkout, the dir
// rox checked out), else an absolute, clean path in the guest user's home. Hold t.mu.
func (t *thread) validRunnerDirLocked(dir string) bool {
	return t.runnerDirsLocked().valid(dir)
}

// runnerDirs is what validRunnerDirLocked needs of a thread, copied so it can be used without
// t.mu.
type runnerDirs struct{ worktree, backend, checkout, work string }

// runnerDirsLocked captures t's runner dirs. Hold t.mu.
func (t *thread) runnerDirsLocked() runnerDirs {
	return runnerDirs{t.meta.Worktree, t.meta.Backend, t.meta.Checkout, filepath.Join(t.dir, "work")}
}

func (d runnerDirs) valid(dir string) bool {
	if dir == "" || len(dir) > 1024 || strings.IndexFunc(dir, unicode.IsControl) >= 0 {
		return false
	}
	if !strings.HasPrefix(dir, "/") || path.Clean(dir) != dir {
		return false
	}
	switch {
	case d.worktree != "":
		return dir == path.Clean(d.worktree)
	case d.backend == "local":
		return dir == d.work
	case d.checkout != "" && strings.HasPrefix(d.checkout, "/"):
		return dir == path.Clean(d.checkout)
	}
	return homeRootRe.MatchString(dir)
}
