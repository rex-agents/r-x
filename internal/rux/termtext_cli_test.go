package rux

import (
	"strings"
	"testing"
)

// The CLI prints the authority's text without terminal control sequences.
func TestCLIOutputCleansControlSequences(t *testing.T) {
	f := newFakeAuthority(t)
	f.mu.Lock()
	f.threads[0].Title = "Fix \x1b]0;t\x07the \x1b]52;c;aGVsbG8=\x07login \x1b[2Jbug 🚀\u009b31m"
	f.threads[1].Status = "idle\x1b]8;;https://example.com\x1b\\\u0085"
	f.mu.Unlock()
	stdout, stderr, code := runMain(t, "thread", "ls")
	if code != 0 {
		t.Fatalf("rux thread ls: exit %d, %s", code, stderr)
	}
	for _, c := range []string{"\x1b", "\x07", "\u009b", "\u0085"} {
		if strings.Contains(stdout, c) {
			t.Errorf("rux thread ls output holds %q:\n%q", c, stdout)
		}
	}
	if !strings.Contains(stdout, "Fix the login bug 🚀") {
		t.Errorf("rux thread ls lacks the cleaned title:\n%s", stdout)
	}

	for _, c := range []struct{ in, want string }{
		{"日本語 \x1b]52;c;aGk=\x07title ✨", "日本語 title ✨"},
		{"a\x1b[31mb\x1b[0m\u009d0;x\u009cc", "abc"},
	} {
		if got := trunc(c.in, 60); got != c.want {
			t.Errorf("trunc(%q) = %q, want %q", c.in, got, c.want)
		}
		if got := clip(c.in, 60); got != c.want {
			t.Errorf("clip(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
