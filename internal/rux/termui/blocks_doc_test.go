package termui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

func docWorkspace(t *testing.T, props string) wsspec.Doc {
	t.Helper()
	var d wsspec.Doc
	if err := json.Unmarshal([]byte(`{"workspaces":[{"id":"wiki","name":"Wiki","layout":"p",
	  "panels":{"p":{"title":"Page","spec":{"root":"d","elements":{"d":{"type":"Document","props":`+props+`}}}}}}]}`), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDocumentReadsAndEdits(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	f := newFakeIDE()
	f.bufs["t1:docs/dsl.md"] = &FileBuf{Path: "docs/dsl.md", Lines: []string{
		"# Workspaces DSL", "", "A workspace is a **surface**: a `scene` of blocks.", "", "## Surfaces",
		"| Workspace | Layers |", "|---|---|", "| Messages | list beside chat |", "",
		"- [x] status color", "- [ ] tablet layout", "> On tv, rows grow to 66pt.", "```json", `{ "name": "Messages" }`, "```",
	}}
	c := NewCtx(f, nil)
	c.State.Set("/selection/thread", "t1")
	d := docWorkspace(t, `{"path":"docs/dsl.md"}`)
	out := frame(t, c, d, 0, 100, 30)
	for _, want := range []string{"docs/dsl.md", "Workspaces DSL", "────", "A workspace is a surface: a scene of blocks.", "Surfaces",
		"Workspace  Layers", "Messages   list beside chat", "[x] status color", "[ ] tablet layout", "▌ On tv, rows grow to 66pt.", `  1 { "name": "Messages" }`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "|---|") || strings.Contains(out, "```") || strings.Contains(out, "**") {
		t.Errorf("markdown markers leaked:\n%s", out)
	}

	// i edits the file with the editor; typing and ctrl+s save; esc goes back to the page.
	c.Focus = "p/d"
	if ok, _ := c.Key("i"); !ok || !c.Captures() {
		t.Fatal("i should start editing, and editing captures keys")
	}
	c.Key("X")
	c.Key("ctrl+s")
	if len(f.saved) != 1 || !strings.HasPrefix(f.saved[0], "t1:docs/dsl.md:X# Workspaces DSL") {
		t.Fatalf("saved: %v", f.saved)
	}
	c.Key("esc")
	if c.Captures() {
		t.Fatal("esc stops editing")
	}
	if out := frame(t, c, d, 0, 100, 30); !strings.Contains(out, "X# Workspaces DSL") || !strings.Contains(out, "i edit") {
		t.Errorf("back on the page (a heading no more):\n%s", out)
	}

	// Write mode is the editor from the start; with no path it follows the explorer's file.
	w := docWorkspace(t, `{"mode":"write"}`)
	if out := frame(t, c, w, 0, 100, 20); !strings.Contains(out, "Open a file in the files") {
		t.Errorf("no file yet:\n%s", out)
	}
	c.State.Set("/ide/thread", "t1")
	c.State.Set("/ide/file", "docs/dsl.md")
	if out := frame(t, c, w, 0, 100, 20); !strings.Contains(out, "  1 X# Workspaces DSL") {
		t.Errorf("write mode shows the editor:\n%s", out)
	}
}

func TestDocumentPlainTextAndScroll(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	f := newFakeIDE()
	lines := []string{}
	for i := 0; i < 40; i++ {
		lines = append(lines, "# line "+strings.Repeat("x", i%3))
	}
	f.bufs["t1:notes.txt"] = &FileBuf{Path: "notes.txt", Lines: lines}
	c := NewCtx(f, nil)
	c.State.Set("/selection/thread", "t1")
	d := docWorkspace(t, `{"path":"notes.txt"}`)
	out := frame(t, c, d, 0, 60, 12)
	if !strings.Contains(out, "# line") {
		t.Fatalf("a .txt file shows as plain text:\n%s", out)
	}
	c.Focus = "p/d"
	c.Key("end")
	if c.Local["p/d#top"] == 0 {
		t.Errorf("end scrolls down: %v", c.Local)
	}
	c.Key("home")
	if c.Local["p/d#top"] != 0 {
		t.Errorf("home scrolls up: %v", c.Local)
	}
}
