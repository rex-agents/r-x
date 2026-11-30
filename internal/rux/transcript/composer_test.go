package transcript

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestComposer(t *testing.T) {
	c := Composer{Width: 80, Border: StFaint, For: "api manager", Where: "mac · g-1", Placeholder: "Tell the manager what to do",
		Harness: "claude code", Model: "opus", Effort: "high", Attach: true}
	out := ansi.Strip(c.View())
	lines := strings.Split(out, "\n")
	if len(lines) != 3 {
		t.Fatalf("%d lines:\n%s", len(lines), out)
	}
	for i, l := range lines {
		if w := lipgloss.Width(l); w != 80 {
			t.Errorf("line %d is %d wide, want 80: %q", i, w, l)
		}
	}
	for _, want := range []string{"╭─ api manager ─", "─ mac · g-1 ─╮", "│ Tell the manager what to do", "/attach · claude code · opus · effort high · enter send ↑ ─╯"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q\n%s", want, out)
		}
	}

	// Narrow: the hint drops the effort, then the harness, and keeps the send key.
	c.Width = 40
	narrow := ansi.Strip(c.View())
	if !strings.Contains(narrow, "enter send ↑ ─╯") || strings.Contains(narrow, "effort") {
		t.Errorf("narrow hint:\n%s", narrow)
	}
	for _, l := range strings.Split(narrow, "\n") {
		if lipgloss.Width(l) != 40 {
			t.Errorf("narrow line is %d wide: %q", lipgloss.Width(l), l)
		}
	}

	// Read-only: the reason in place of the input, and no send.
	c.Width, c.Disabled = 80, "a sub-agent's conversation"
	ro := ansi.Strip(c.View())
	if !strings.Contains(ro, "│ read only · a sub-agent's conversation") || !strings.Contains(ro, "read only ─╯") || strings.Contains(ro, "send") {
		t.Errorf("read-only:\n%s", ro)
	}

	// No pickers: just the send key.
	plain := ansi.Strip(Composer{Width: 50, Border: StFaint, Send: "enter run ↑"}.View())
	if !strings.Contains(plain, "─ enter run ↑ ─╯") {
		t.Errorf("no pickers:\n%s", plain)
	}
}

func TestComposerHarness(t *testing.T) {
	for _, c := range []struct{ engine, model, want string }{
		{"", "", "claude code"}, {"", "opus", "claude code"}, {"", "codex/gpt-5", "codex"},
		{"harness", "anthropic/claude-opus-5-5", "anthropic"}, {"harness", "", "rux harness"},
	} {
		if got := ComposerHarness(c.engine, c.model); got != c.want {
			t.Errorf("%q %q: %q, want %q", c.engine, c.model, got, c.want)
		}
	}
}
