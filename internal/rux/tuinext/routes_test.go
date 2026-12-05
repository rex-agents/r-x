package tuinext

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/termui"
)

// rux ws Messages /t/t1/files: the Messages fixture (the web starter) opened at a route.
func TestTUINextOpensARouteAndMovesAbout(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	zone.NewGlobal()
	m := New(&fakeAPI{}, Options{File: "../termui/testdata/messages.json", Workspace: "Messages", Route: "/t/t1/files"})
	run(m, tea.WindowSizeMsg{Width: 140, Height: 40})
	run(m, m.fetchDoc()())
	out := screen(m)
	if !strings.Contains(out, "Messages /t/t1/files") || !strings.Contains(out, "Editor") || !strings.Contains(out, "⌫ back") {
		t.Fatalf("the files route:\n%s", out)
	}
	// backspace goes up to the conversation; the route's :thread is the selection.
	run(m, tea.KeyMsg{Type: tea.KeyBackspace})
	if out = screen(m); !strings.Contains(out, "Messages /t/t1 ") || m.ctx.State.Str("/selection/thread") != "t1" {
		t.Fatalf("back to /t/t1:\n%s", out)
	}
	// An action opens an overlay; esc closes it.
	m.actions([]termui.Action{{Name: "openOverlay", Params: map[string]any{"id": "more"}}})
	if out = screen(m); !strings.Contains(out, "Files and shell") || !strings.Contains(out, "esc close") {
		t.Fatalf("the menu:\n%s", out)
	}
	run(m, key("esc"))
	if out = screen(m); strings.Contains(out, "Files and shell") {
		t.Fatalf("esc should close the menu:\n%s", out)
	}
	// navigate fills :thread from the route; ".." closes a presented route.
	m.actions([]termui.Action{{Name: "navigate", Params: map[string]any{"to": "/t/:thread/info"}}})
	if out = screen(m); !strings.Contains(out, "Messages /t/t1/info · dialog") {
		t.Fatalf("the info dialog:\n%s", out)
	}
	m.actions([]termui.Action{{Name: "navigate", Params: map[string]any{"to": ".."}}})
	if out = screen(m); strings.Contains(out, "· linkable") || !strings.Contains(out, "Messages /t/t1 ") {
		t.Fatalf("closed the dialog:\n%s", out)
	}
	// ctrl+g lists where to go.
	run(m, tea.KeyMsg{Type: tea.KeyCtrlG})
	if out = screen(m); !strings.Contains(out, "Go to") || !strings.Contains(out, "/new") {
		t.Fatalf("go menu:\n%s", out)
	}
	// Picking another thread moves the route.
	run(m, key("esc"))
	m.ctx.State.Set("/selection/thread", "t2")
	if out = screen(m); !strings.Contains(out, "Messages /t/t2 ") {
		t.Fatalf("selection → route:\n%s", out)
	}
}
