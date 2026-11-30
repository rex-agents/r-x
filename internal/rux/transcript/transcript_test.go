package transcript

import (
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

func init() {
	zone.NewGlobal()
	lipgloss.SetColorProfile(termenv.TrueColor) // colors drawn, so a theme change shows
}

// Render keeps each entry as drawn and redraws only what changed. Whatever changes, a renderer
// that drew before draws exactly what a fresh one does.
func TestRenderRedrawsWhatChanged(t *testing.T) {
	snap := harness.Snapshot{Status: harness.Working, Detail: "Bash go test", Entries: []harness.Entry{
		{Kind: "user", From: "you", Text: "fix the login bug", At: time.Now()},
		{Kind: "text", Text: "Looking at **auth**. See [the worker](rux:thread/t2)."},
		{Kind: "tool", Tool: "Read", Label: "auth.go", Result: "package auth\nfunc a() {}"},
		{Kind: "thinking", Text: "the cookie expires"},
		{Kind: "tool", Tool: "Bash", Label: "go test", Running: true},
	}}
	r := New()
	same := func(what string, snap harness.Snapshot, w int, expanded map[int]bool) {
		t.Helper()
		got := r.Render(snap, w, false, expanded, "tool:t1:")
		fresh := New()
		fresh.Spin = r.Spin
		if want := fresh.Render(snap, w, false, expanded, "tool:t1:"); got != want {
			t.Errorf("%s: drawn\n%s\nwant\n%s", what, got, want)
		}
		if len(r.Found) != 1 || r.Found[0].Entry != 1 {
			t.Errorf("%s: links %+v", what, r.Found)
		}
	}
	same("first", snap, 80, nil)
	same("again", snap, 80, nil)
	same("narrower", snap, 50, nil)
	r.Spin, _ = r.Spin.Update(spinner.TickMsg{ID: r.Spin.ID()})
	same("a spinner frame", snap, 50, nil)
	same("a tool call opened", snap, 50, map[int]bool{2: true})

	snap.Entries = append([]harness.Entry(nil), snap.Entries...)
	snap.Entries[3].Text = "the cookie expires early"
	snap.Entries[4].Running, snap.Entries[4].Result = false, "ok"
	same("entries changed", snap, 50, nil)
	snap.Entries = append(snap.Entries, harness.Entry{Kind: "text", Text: "Fixed."})
	same("one more", snap, 50, nil)
	snap.Status = harness.Waiting
	same("the turn ended", snap, 50, nil) // the last text is a reply now, with its time
	snap.Entries = snap.Entries[:3]
	same("fewer", snap, 50, nil)

	ApplyTheme(authapi.ThemeInfo{Resolved: map[string]string{"accent": "#ff0000", "text": "#eeeeee", "muted": "#999999",
		"faint": "#555555", "line": "#333333", "ok": "#00ff00", "warn": "#ffff00", "err": "#ff0000", "accent2": "#0000ff", "raise": "#222222"}})
	defer ApplyTheme(authapi.ThemeInfo{Default: true})
	same("a new theme", snap, 50, nil)
}

func TestTruncate(t *testing.T) {
	for _, c := range []struct {
		s    string
		w    int
		want string
	}{{"hello", 10, "hello"}, {"hello world", 6, "hello…"}, {"日本語のテキスト", 7, "日本語…"}, {"ab", 1, "ab"}} {
		if got := Truncate(c.s, c.w); got != c.want {
			t.Errorf("Truncate(%q, %d) = %q, want %q", c.s, c.w, got, c.want)
		}
	}
}
