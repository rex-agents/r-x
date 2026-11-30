package chatview

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/spinner"

	"github.com/rex-agents/r-x/internal/harness"
)

// longConv is a working thread with n entries: messages, markdown replies, tool calls.
func longConv(n int) Conv {
	es := make([]harness.Entry, 0, n)
	at := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	for i := 0; len(es) < n; i++ {
		es = append(es,
			harness.Entry{Kind: "user", From: "you", Text: fmt.Sprintf("step %d: fix the login bug and run the tests again, please", i), At: at},
			harness.Entry{Kind: "text", Text: fmt.Sprintf("Looking at **auth** (%d).\n\n- read `auth.go`\n- check the session handler\n\n```go\nfunc login() error { return nil }\n```", i)},
			harness.Entry{Kind: "tool", Tool: "Read", Label: fmt.Sprintf("internal/auth/auth%d.go", i), Result: "package auth\n\nimport \"errors\"\n\nfunc login() error {\n\treturn errors.New(\"nope\")\n}\n"},
			harness.Entry{Kind: "thinking", Text: "The handler drops the cookie when the session expires; that is the bug, probably."},
		)
	}
	es = es[:n]
	return Conv{Key: "t1", Snap: harness.Snapshot{Status: harness.Working, Detail: "running tests", Entries: es}}
}

func benchView(b *testing.B, n int) *View {
	v := New()
	v.SetSize(120, 40)
	v.Set(longConv(n))
	return v
}

// BenchmarkSetLong is a new event arriving in a long transcript: the host calls Set.
func BenchmarkSetLong(b *testing.B) {
	v := benchView(b, 2000)
	c := v.Conv()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.Snap.Entries = append(c.Snap.Entries[:2000:2000], harness.Entry{Kind: "text", Text: fmt.Sprintf("streaming %d", i)})
		v.Set(c)
	}
}

// BenchmarkSpinnerLong is one spinner frame of a working thread with a long transcript.
func BenchmarkSpinnerLong(b *testing.B) {
	v := benchView(b, 2000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v.Tick(spinner.TickMsg{ID: v.Tr.Spin.ID()})
	}
}

// BenchmarkViewLong is one frame drawn.
func BenchmarkViewLong(b *testing.B) {
	v := benchView(b, 2000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = v.View()
	}
}

// BenchmarkDecode400 is the hosts' decode of a thread's events (they keep the last 400), which
// they redo on every repaint.
func BenchmarkDecode400(b *testing.B) {
	var evs []json.RawMessage
	for len(evs) < 400 {
		evs = append(evs, events()...)
	}
	evs = evs[:400]
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Decode(evs)
	}
}
