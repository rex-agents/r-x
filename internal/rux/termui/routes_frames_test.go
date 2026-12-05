package termui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// The overlay frames at both terminal sizes (Routes, MessagesNew): the /new sheet, the info
// dialog, the conversation's menu, the filters drawer, and a toast at the bottom right.
func TestRouteFrames(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	var b strings.Builder
	for _, size := range [][2]int{{160, 40}, {80, 24}} {
		for _, rs := range []*RouteState{{Path: "/new"}, {Path: "/t/t1/info"}, {Path: "/t/t1", Open: []string{"more"}}, {Path: "/t/t1", Open: []string{"filters"}}, {Path: "/t/t1", Open: []string{"done"}}} {
			c := NewCtx(fixtureData(), nil)
			c.State.Set("/selection/thread", "t1")
			d := loadDoc(t, "messages.json")
			ws := d.Workspaces[0]
			ws.Overlays["done"] = wsspec.Overlay{Kind: "toast", Title: "splitview", Spec: wsspec.Spec{Root: "t", Elements: map[string]wsspec.Element{"t": {Type: "Text", Props: map[string]any{"text": "SplitView passed at all four breakpoints."}}}}}
			lines := c.RouteWorkspace(d.Theme, ws, rs, size[0], size[1], true)
			fmt.Fprintf(&b, "── %s %v %dx%d ──\n", rs.Path, rs.Open, size[0], size[1])
			for _, l := range lines {
				if lw := ansi.StringWidth(l); lw != size[0] {
					t.Fatalf("%s %dx%d: a line is %d wide", rs.Path, size[0], size[1], lw)
				}
				b.WriteString(strings.TrimRight(ansi.Strip(l), " ") + "\n")
			}
		}
	}
	out := b.String()
	for _, want := range []string{"Messages /new · sheet", "/new · linkable", "esc cancel", "Messages /t/t1/info · dialog", "More · menu", "Filters · drawer", "esc close", "◉ splitview · just now", "SplitView passed at all four"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	golden(t, "route-frames", out)
	if dir := os.Getenv("RUX_TERM_SHOTS"); dir != "" {
		os.WriteFile(filepath.Join(dir, "dialog-frames.txt"), []byte(out), 0o644)
	}
}

// One or the other: a route whose surface draws its thread's decision (a Decision block) doesn't
// also open it as a dialog.
func TestRouteDecisionShowsOnce(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	c := NewCtx(fixtureData(), nil)
	d := loadDoc(t, "messages.json")
	ws := d.Workspaces[0]
	r := ws.Routes["/t/:thread"]
	// The decision goes in the list's pane, above the list.
	r.Scene.Elements["dec"] = wsspec.Element{Type: "Decision", Props: map[string]any{"variant": "inline"}}
	for k, el := range r.Scene.Elements {
		if el.Type == "SplitPane" && el.Props["title"] == "Messages" {
			r.Scene.Elements["col"] = wsspec.Element{Type: "Stack", Children: append([]string{"dec"}, el.Children...)}
			el.Children = []string{"col"}
			r.Scene.Elements[k] = el
		}
	}
	ws.Routes["/t/:thread"] = r
	rs := &RouteState{Path: "/t/lead1"}
	c.State.Set("/selection/thread", "lead1")
	out := ansi.Strip(strings.Join(c.RouteWorkspace(d.Theme, ws, rs, 140, 40, true), "\n"))
	if rs.Decision != nil {
		t.Fatalf("the surface draws the decision; no dialog too:\n%s", out)
	}
	if n := strings.Count(out, "Which branch should I keep?"); n != 1 {
		t.Fatalf("the decision shows %d times:\n%s", n, out)
	}
	one := func(el wsspec.Element) wsspec.Workspace {
		return wsspec.Workspace{Panels: map[string]wsspec.Panel{"p": {Spec: wsspec.Spec{Root: "s", Elements: map[string]wsspec.Element{"s": el}}}}}
	}
	if !SurfaceShowsDecision(one(wsspec.Element{Type: "AgentSession", Props: map[string]any{"agent": "thread/t9"}}), "t9") {
		t.Error("a thread's AgentSession draws its decision")
	}
	if SurfaceShowsDecision(one(wsspec.Element{Type: "Decision", Props: map[string]any{"thread": "other"}}), "t9") {
		t.Error("another thread's Decision doesn't count")
	}
	if SurfaceShowsDecision(one(wsspec.Element{Type: "Chat", Props: map[string]any{}}), "t9") {
		t.Error("the terminal's Chat doesn't draw decisions")
	}
}
