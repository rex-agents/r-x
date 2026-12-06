package transcript

import (
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/uispec"
)

// Every component draws in the terminal, within the width, with its content.
func TestUIDrawsEveryComponent(t *testing.T) {
	b, err := os.ReadFile("../uispec/testdata/every.json")
	if err != nil {
		t.Fatal(err)
	}
	flat, err := uispec.Normalize(b)
	if err != nil {
		t.Fatal(err)
	}
	r := New()
	for _, w := range []int{100, 60, 34} {
		out := r.UI(string(flat), w, true)
		for i, l := range strings.Split(out, "\n") {
			if lw := lipgloss.Width(l); lw > w {
				t.Errorf("w=%d line %d is %d wide: %q", w, i, lw, ansi.Strip(l))
			}
		}
		if w != 100 {
			continue
		}
		plain := ansi.Strip(out)
		if os.Getenv("UI_DUMP") != "" {
			os.WriteFile(os.Getenv("UI_DUMP"), []byte(out), 0o644)
		}
		for _, want := range []string{"Release check", "for Joel", "▤ Overview", "v1.4 is ready", "412", "▲ 12", "82%", "branch", "suite", "1m02s",
			"deploy staging", "build", "runs", "api", "build ─▶", "on green", "(•) Thorough", "[x] api", "prod", "anything to add?", "[ on  ]",
			"Ship it", "Hold", "main.go", "+new line", "the new settings page", "the release worker", "tagged v1.4", "◉ Notifications", "open rux on your phone", "Review queue", "rv-0123abcd"} {
			if !strings.Contains(plain, want) {
				t.Errorf("lacks %q", want)
			}
		}
		if strings.Contains(plain, "never shown") || strings.Contains(plain, "unknown component") {
			t.Error("hidden or unknown element drawn")
		}
	}
}
