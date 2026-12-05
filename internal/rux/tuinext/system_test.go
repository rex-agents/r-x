package tuinext

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

var updateSystem = flag.Bool("update", false, "rewrite the golden files")

// goldenText compares got with testdata/golden/<name>.txt (go test -update rewrites it). With
// RUX_TERM_SHOTS set, it also writes the frame there (for design reviews).
func goldenText(t *testing.T, name, got string) {
	t.Helper()
	if dir := os.Getenv("RUX_TERM_SHOTS"); dir != "" {
		os.WriteFile(filepath.Join(dir, name+".txt"), []byte(got), 0o644)
	}
	path := filepath.Join("testdata", "golden", name+".txt")
	if *updateSystem {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (go test ./internal/rux/tuinext -update)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs from the golden file (-update to accept):\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

func plain(m *Model) string {
	lines := strings.Split(screen(m), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(ansi.Strip(l), " ")
	}
	return strings.Join(lines, "\n") + "\n"
}

func systemAPI() *fakeAPI {
	// Updated is now, so the goldens read "now" whatever day the tests run (fixed timestamps drift).
	justNow := time.Now().UTC().Format(time.RFC3339)
	return &fakeAPI{threads: []authapi.ThreadSummary{
		{ID: "lead1", Kind: "lead", Title: "jarvis", Status: "waiting",
			Decision: &authapi.Decision{ID: "d1", Question: "Trust the new signing certificate?", Options: []authapi.DecisionOption{{ID: "a", Label: "trust it"}}}},
		{ID: "t1", Title: "SplitView component", Project: "r-x", Status: "working", Updated: justNow},
		{ID: "t2", Title: "Rebuild docs site", Project: "rex/docs", Status: "failed", Updated: justNow},
	}}
}

// ctrl+k: the lead's palette over the void and over a workspace, at 160×40 and 80×24.
func TestPalette(t *testing.T) {
	for _, size := range [][2]int{{160, 40}, {80, 24}} {
		name := fmt.Sprintf("palette-%dx%d", size[0], size[1])
		m := home(t, systemAPI(), size[0], size[1])
		run(m, tea.KeyMsg{Type: tea.KeyCtrlK})
		out := plain(m)
		for _, want := range []string{"Ask your lead, or jump anywhere", "NEEDS YOU", "Decision: Trust the new signing certificate?", "Rebuild docs site", "GO TO", "The void", "⏎ open  ⌃⏎ ask lead"} {
			if !strings.Contains(out, want) {
				t.Fatalf("%s: the palette lacks %q:\n%s", name, want, out)
			}
		}
		if lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n"); len(lines) != size[1] {
			t.Fatalf("%s: %d lines", name, len(lines))
		}
		goldenText(t, name, out)
		// Typing filters; the first row asks the lead.
		typeText(m, "proj")
		out = plain(m)
		if !strings.Contains(out, "Ask your lead: “proj”") || !strings.Contains(out, "Projects") || strings.Contains(out, "docs · failed") {
			t.Fatalf("%s filtered:\n%s", name, out)
		}
		goldenText(t, name+"-query", out)
		// ↓ ⏎ opens the workspace.
		run(m, key("down"))
		run(m, key("enter"))
		if sysOf(m).palette || homeOf(m).show != showWorkspaces || m.workspace().Name != "Projects" {
			t.Fatalf("%s: ⏎ goes to Projects: palette %v show %d ws %q", name, sysOf(m).palette, homeOf(m).show, m.workspace().Name)
		}
	}
	// esc closes it; ⏎ on the ask row asks the lead.
	api := systemAPI()
	m := home(t, api, 120, 30)
	run(m, tea.KeyMsg{Type: tea.KeyCtrlK})
	run(m, key("esc"))
	if sysOf(m).palette {
		t.Fatal("esc closes the palette")
	}
	run(m, tea.KeyMsg{Type: tea.KeyCtrlK})
	typeText(m, "status")
	run(m, key("enter"))
	if len(api.sent) != 1 || api.sent[0] != "lead1:status" {
		t.Fatalf("⏎ asks the lead: %v", api.sent)
	}
}

// ?: the keys, over a workspace; any key closes them. Not while typing.
func TestHelp(t *testing.T) {
	for _, size := range [][2]int{{160, 40}, {80, 24}} {
		m := home(t, systemAPI(), size[0], size[1])
		homeOf(m).leave(m)
		run(m, key("?"))
		out := plain(m)
		for _, want := range []string{"╭─ keys", "ctrl+k  palette", "ctrl+h  the void", "ctrl+c  quit", "ctrl+g  go to"} {
			if !strings.Contains(out, want) {
				t.Fatalf("%dx%d: the keys lack %q:\n%s", size[0], size[1], want, out)
			}
		}
		goldenText(t, fmt.Sprintf("help-%dx%d", size[0], size[1]), out)
		run(m, key("x"))
		if sysOf(m).help {
			t.Fatal("any key closes the keys")
		}
	}
	m := home(t, systemAPI(), 80, 24)
	typeText(m, "why?")
	if sysOf(m).help || homeOf(m).value != "why?" {
		t.Fatalf("? types while the composer has text: %q", homeOf(m).value)
	}
}

// A thread that fails, finishes or asks you puts up a toast at the bottom right for 6s; o opens
// the thread, esc dismisses it.
func TestToasts(t *testing.T) {
	for _, size := range [][2]int{{160, 40}, {80, 24}} {
		api := systemAPI()
		m := home(t, api, size[0], size[1])
		homeOf(m).leave(m)
		api.threads[1].Status = "done"
		run(m, m.fetchData()())
		out := plain(m)
		for _, want := range []string{"◆ r-x · just now", "SplitView component finished.", "o open", "esc dismiss"} {
			if !strings.Contains(out, want) {
				t.Fatalf("%dx%d: the toast lacks %q:\n%s", size[0], size[1], want, out)
			}
		}
		goldenText(t, fmt.Sprintf("toast-%dx%d", size[0], size[1]), out)
		run(m, key("o"))
		if sysOf(m).toast != nil || m.ctx.State.Str("/selection/thread") != "t1" {
			t.Fatal("o opens the thread")
		}
		// Old toasts go.
		m.showToast("lead", "", "lead", "hello", "")
		sysOf(m).toast.at = time.Now().Add(-toastTTL)
		if strings.Contains(plain(m), "hello") {
			t.Fatal("a toast goes after 6s")
		}
	}
	// No toasts for what was already so at the first poll.
	m := home(t, systemAPI(), 120, 30)
	if sysOf(m).toast != nil {
		t.Fatalf("toast at start: %+v", sysOf(m).toast)
	}
}
