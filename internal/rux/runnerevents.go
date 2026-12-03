package rux

import (
	"bufio"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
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
}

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
	q := queuedMsg{ID: m.ID, Text: m.Text, Images: urls, Files: others}
	t.addQueuedLocked(q)
	if persist && t.dir != "" {
		if b, err := json.Marshal(q); err == nil {
			if f, err := os.OpenFile(t.queuedPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
				f.Write(append(b, '\n'))
				f.Close()
			}
		}
	}
}

func (t *thread) addQueuedLocked(q queuedMsg) {
	if t.queued == nil {
		t.queued = map[string]queuedMsg{}
	}
	if _, ok := t.queued[q.ID]; !ok {
		t.queued[q.ID] = q
	}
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
		var q queuedMsg
		if json.Unmarshal(sc.Bytes(), &q) == nil && q.ID != "" {
			t.addQueuedLocked(q)
		}
	}
}

// noteQueuedEvent learns a queued message from rux's own rux_queued event (a log from before
// queued.jsonl, or one whose file is gone).
func (t *thread) noteQueuedEvent(src string, ev json.RawMessage) {
	if src != "rux" || !strings.Contains(string(ev), `"rux_queued"`) {
		return
	}
	var q struct {
		Type, Mid, Text string
		Images          []string
		Files           []map[string]any
	}
	if json.Unmarshal(ev, &q) == nil && q.Type == "rux_queued" && q.Mid != "" {
		t.addQueuedLocked(queuedMsg{ID: q.Mid, Text: q.Text, Images: q.Images, Files: q.Files})
	}
}

// vetRunnerEventLocked is what rux stores for an event a runner sent: the source to store it
// under and the event. Hold t.mu.
func (t *thread) vetRunnerEventLocked(ev json.RawMessage) (string, json.RawMessage) {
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
		if q, ok := t.queued[u.Mid]; ok && u.Mid != "" {
			return "rux", ruxEv("rux_user", "text", q.Text, "images", q.Images, "files", q.Files, "mid", q.ID)
		}
		return "runner", ruxEv("rux_imported", "text", clipText(u.Text, 64<<10), "via", clipText(u.Via, 32))
	case "rux_checkout":
		var c struct{ Branch, Dir string }
		json.Unmarshal(ev, &c)
		if !validWorkBranch(c.Branch) && c.Branch != "HEAD" {
			c.Branch = ""
		}
		if !t.validRunnerDirLocked(c.Dir) {
			c.Dir = ""
		}
		return "runner", ruxEv("rux_checkout", "branch", c.Branch, "dir", c.Dir)
	}
	return "runner", ev
}

// vetStoredLocked re-checks a stored runner event read back from a thread's log, so one stored
// before these checks (or by an older rux) is shown as it would be stored now.
func (t *thread) vetStoredLocked(line []byte) []byte {
	var se storedEvent
	if json.Unmarshal(line, &se) != nil || se.Src != "runner" {
		return line
	}
	src, ev := t.vetRunnerEventLocked(se.Ev)
	if src == se.Src && string(ev) == string(se.Ev) {
		return line
	}
	se.Src, se.Ev = src, ev
	if b, err := json.Marshal(se); err == nil {
		return b
	}
	return line
}

var homeRootRe = regexp.MustCompile(`^/(root|home/[^/]+|Users/[^/]+)/[^/]`)

// validRunnerDirLocked reports whether dir is a place t's runner may say it works in: the dir
// rux gave it when rux chose one (a task agent's worktree, the local backend's checkout, the dir
// rox checked out), else an absolute, clean path in the guest user's home. Hold t.mu.
func (t *thread) validRunnerDirLocked(dir string) bool {
	if dir == "" || len(dir) > 1024 || strings.IndexFunc(dir, unicode.IsControl) >= 0 {
		return false
	}
	if !strings.HasPrefix(dir, "/") || path.Clean(dir) != dir {
		return false
	}
	m := &t.meta
	switch {
	case m.Worktree != "":
		return dir == path.Clean(m.Worktree)
	case m.Backend == "local":
		return dir == filepath.Join(t.dir, "work")
	case m.Checkout != "" && strings.HasPrefix(m.Checkout, "/"):
		return dir == path.Clean(m.Checkout)
	}
	return homeRootRe.MatchString(dir)
}
