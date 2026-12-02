package chatview

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestSplitPaths(t *testing.T) {
	for in, want := range map[string]string{
		`/a/b.txt`:                      `/a/b.txt`,
		`/a/my\ file.txt /c/d`:          `/a/my file.txt|/c/d`,
		`'/a/it''s.txt' "/x y/z"`:       `/a/its.txt|/x y/z`,
		"/a/one\n/a/two\n":              `/a/one|/a/two`,
		`file:///tmp/a%20b.pdf`:         `file:///tmp/a%20b.pdf`,
		`  `:                            ``,
		`"/q/\"quoted\".txt"`:           `/q/"quoted".txt`,
		`/back\\slash`:                  `/back\slash`,
		`plain words, not paths at all`: `plain|words,|not|paths|at|all`,
	} {
		if got := strings.Join(splitPaths(in), "|"); got != want {
			t.Errorf("splitPaths(%q) = %q, want %q", in, got, want)
		}
	}
	if filePath("file:///tmp/a%20b.pdf") != "/tmp/a b.pdf" {
		t.Error("file URL")
	}
}

func TestAttachDetach(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.csv"), filepath.Join(dir, "b b.zip")
	os.WriteFile(a, []byte("x,y\n"), 0o644)
	os.WriteFile(b, make([]byte, 3000), 0o644)
	if pastedFiles(a+" "+strings.ReplaceAll(b, " ", `\ `)) == nil || pastedFiles("hello "+a) != nil || pastedFiles(dir) != nil || pastedFiles("a.csv") != nil {
		t.Error("pastedFiles: only absolute paths of files that exist, all of them")
	}
	v := New()
	v.SetSize(80, 24)
	v.Set(Conv{Key: "t1"})
	v.attach([]string{a})
	if len(v.Attached()) != 0 || !strings.Contains(v.Flash, "send a first message") {
		t.Fatalf("attached where the conversation takes none: %q", v.Flash)
	}
	v.Set(Conv{Key: "t1", Attach: true})
	for _, c := range []string{"/attach " + a + " '" + b + "'", "/attach /no/such/file"} {
		v.Key(key(c))
		v.Key(key("enter"))
	}
	if len(v.Attached()) != 2 || !strings.Contains(v.Flash, "Can't attach /no/such/file: no such file") {
		t.Fatalf("attached %v, flash %q", v.Attached(), v.Flash)
	}
	if out := render(v); !strings.Contains(out, "▤ 1 a.csv · 4 B") || !strings.Contains(out, "▤ 2 b b.zip · 2 KB") {
		t.Errorf("composer:\n%s", out)
	}
	v.Key(key("/detach 1"))
	v.Key(key("enter"))
	if len(v.Attached()) != 1 || v.Attached()[0].Path != b {
		t.Fatalf("after /detach 1: %v", v.Attached())
	}
	// enter with no text sends the files alone.
	if _, act := v.Key(key("enter")); act.Kind != Send || act.Text != "" || len(act.Files) != 1 || act.Files[0] != b {
		t.Fatalf("send: %+v", act)
	}
	// A paste that isn't all files is text.
	v.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("see " + a), Paste: true})
	if v.Value() != "see "+a || len(v.Attached()) != 0 {
		t.Errorf("value %q, attached %v", v.Value(), v.Attached())
	}
	// Another conversation doesn't get them.
	v.SetValue("")
	v.attach([]string{a})
	v.Set(Conv{Key: "t2", Attach: true})
	if len(v.Attached()) != 0 {
		t.Error("attachments followed to another conversation")
	}
}

// A message's attachments show under it in the transcript, queued or delivered.
func TestDecodeAttachments(t *testing.T) {
	evs := []json.RawMessage{
		json.RawMessage(`{"type":"rux_queued","mid":"m1","text":"q","images":["/api/threads/t1/assets/000-shot.png"],"files":[{"name":"r.pdf","mime":"application/pdf","size":2048,"url":"/u"}]}`),
		json.RawMessage(`{"type":"rux_user","mid":"m2","text":"look","images":["/api/threads/t1/assets/003-my%20shot.png"],"files":[{"name":"a.log","size":12,"url":"/v"}]}`),
	}
	d := Decode(evs)
	if len(d.Entries) != 2 || d.Entries[0].Files != "shot.png\nr.pdf · 2 KB" || d.Entries[1].Files != "my shot.png\na.log · 12 B" {
		t.Fatalf("entries %+v", d.Entries)
	}
	v := New()
	v.SetSize(80, 24)
	v.Set(Conv{Key: "t1", Snap: d.Snapshot("idle")})
	out := render(v)
	for _, want := range []string{"❯ q", "▤ shot.png", "▤ r.pdf · 2 KB", "sent · waiting for the agent", "❯ look", "▤ my shot.png", "▤ a.log · 12 B"} {
		if !strings.Contains(out, want) {
			t.Errorf("transcript lacks %q\n%s", want, out)
		}
	}
}
