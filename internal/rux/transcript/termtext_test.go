package transcript

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// Markdown cleans its text of terminal control sequences and still styles it.
func TestMarkdownCleansControlSequences(t *testing.T) {
	r := New()
	in := "**bold** \x1b]52;c;aGVsbG8=\x07copied \x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\ \x1b]2;title\x1b\\\x1b[2J日本語 🚀 \u009b31m\u0085end"
	out := r.Markdown(in, 60)
	for _, c := range []string{"\x1b]", "\x07", "\x1b[2J", "\u009b", "\u0085"} {
		if strings.Contains(out, c) {
			t.Errorf("Markdown output holds %q: %q", c, out)
		}
	}
	if got := strings.TrimSpace(ansi.Strip(out)); got != "bold copied link 日本語 🚀 end" {
		t.Errorf("Markdown text = %q", got)
	}
	if !strings.Contains(out, "\x1b[") {
		t.Errorf("Markdown lost its styling: %q", out)
	}
}
