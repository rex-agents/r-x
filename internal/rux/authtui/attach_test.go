package authtui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// In a thread's conversation, /attach adds a file to the next message, a pasted path (a file
// dropped on the terminal) does too, and enter sends them with the text.
func TestChatAttachesFiles(t *testing.T) {
	f := newFake(t)
	m := bootChat(t, f, Target{Thread: "t1"})
	dir := t.TempDir()
	notes, log := filepath.Join(dir, "notes.txt"), filepath.Join(dir, "my app.log")
	os.WriteFile(notes, []byte("hello"), 0o644)
	os.WriteFile(log, []byte("boom"), 0o644)
	if v := chatView(m); !strings.Contains(v, "/attach ·") {
		t.Errorf("no /attach hint:\n%s", v)
	}
	chatType(m, "/attach "+notes)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(strings.ReplaceAll(log, " ", `\ `)), Paste: true})
	drive(m, cmd)
	if m.chat.Value() != "" {
		t.Fatalf("the pasted path went into the text: %q", m.chat.Value())
	}
	v := chatView(m)
	for _, want := range []string{"▤ 1 notes.txt · 5 B", "▤ 2 my app.log · 4 B"} {
		if !strings.Contains(v, want) {
			t.Errorf("composer lacks %q\n%s", want, v)
		}
	}
	chatType(m, "see these")
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) != 1 || f.sent[0] != "t1:see these" {
		t.Fatalf("sent %v", f.sent)
	}
	// "id:name:mime:data"; the mime is the system's guess from the extension, the authority decides.
	if len(f.sentFiles) != 2 || !strings.HasPrefix(f.sentFiles[0], "t1:notes.txt:") || !strings.HasSuffix(f.sentFiles[0], ":hello") ||
		!strings.HasPrefix(f.sentFiles[1], "t1:my app.log:") || !strings.HasSuffix(f.sentFiles[1], ":boom") {
		t.Errorf("files %q", f.sentFiles)
	}
	if len(m.chat.Attached()) != 0 {
		t.Error("the attachments stayed after sending")
	}
}
