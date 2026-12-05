package termui

import (
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// routeFrame draws the Messages fixture (testdata/messages.json, written from the web starter
// web/src/shell/starterMessages.ts) at a route, as plain text.
func routeFrame(t *testing.T, c *Ctx, rs *RouteState, w, h int) string {
	t.Helper()
	d := loadDoc(t, "messages.json")
	lines := c.RouteWorkspace(d.Theme, d.Workspaces[0], rs, w, h, true)
	c.SettleFocus()
	if len(lines) != h {
		t.Fatalf("%s: got %d lines, want %d", rs.Path, len(lines), h)
	}
	for i, l := range lines {
		if lw := ansi.StringWidth(l); lw != w {
			t.Fatalf("%s: line %d is %d wide, not %d: %q", rs.Path, i, lw, w, ansi.Strip(l))
		}
		lines[i] = ansi.Strip(l)
	}
	return strings.Join(lines, "\n")
}

func TestRoutesDrawTheirSurface(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	c := NewCtx(fixtureData(), nil)
	for _, tc := range []struct {
		path, pattern string
		want          []string
	}{
		{"/", "/", []string{"No conversation open"}},
		{"/t/t1", "/t/:thread", []string{"Conversation", "Fix the login bug"}},
		{"/t/t1/files", "/t/:thread/files", []string{"Files", "Editor", "Shell"}},
		{"/nowhere", "/", []string{"No conversation open"}},
	} {
		c.State.Set("/selection/thread", "t1")
		rs := &RouteState{Path: tc.path}
		out := routeFrame(t, c, rs, 140, 40)
		if rs.Resolved.Pattern != tc.pattern {
			t.Errorf("%s resolved to %s, want %s", tc.path, rs.Resolved.Pattern, tc.pattern)
		}
		for _, w := range tc.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: missing %q in\n%s", tc.path, w, out)
			}
		}
	}
}

func TestRouteOverlaysTakeTheirTerminalForms(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	c := NewCtx(fixtureData(), nil)
	c.State.Set("/selection/thread", "t1")

	// A route presented as a dialog: a centered box over the conversation, focus inside it.
	rs := &RouteState{Path: "/t/t1/info"}
	out := routeFrame(t, c, rs, 140, 40)
	routeFrame(t, c, rs, 140, 40)
	if rs.Resolved.Present != "dialog" || !strings.Contains(out, "Messages /t/t1/info · dialog") || !strings.Contains(out, "/t/t1/info · linkable") || !strings.Contains(out, "esc cancel") || !strings.Contains(out, "Conversation") {
		t.Fatalf("the info dialog over the conversation:\n%s", out)
	}
	for _, f := range c.Focusables() {
		if !strings.HasPrefix(f, OverlayPrefix+"route/") {
			t.Errorf("focus can leave the dialog: %v", c.Focusables())
			break
		}
	}

	// A menu box, and the drawer as a column beside the surface.
	rs = &RouteState{Path: "/t/t1", Open: []string{"filters", "more"}}
	out = routeFrame(t, c, rs, 140, 40)
	if !strings.Contains(out, "Files and shell") || !strings.Contains(out, "Filters") || !strings.Contains(out, "Threads to show") {
		t.Fatalf("menu and drawer:\n%s", out)
	}
	if fs := c.Focusables(); len(fs) == 0 || !strings.HasPrefix(fs[0], OverlayPrefix+"more/") {
		t.Errorf("the menu on top should hold focus: %v", fs)
	}
	// An overlay of another route isn't open here.
	rs = &RouteState{Path: "/", Open: []string{"more"}}
	routeFrame(t, c, rs, 140, 40)
	if len(rs.Open) != 0 {
		t.Errorf("the conversation's menu stayed open on /: %v", rs.Open)
	}

	// The terminal's go-to menu lists the routes the params can fill, and the overlays.
	rs = &RouteState{Path: "/t/t1", Open: []string{GoMenu}}
	out = routeFrame(t, c, rs, 140, 40)
	for _, w := range []string{"Go to", "/t/t1/files", "/new", "open Filters (drawer)"} {
		if !strings.Contains(out, w) {
			t.Errorf("go menu: missing %q in\n%s", w, out)
		}
	}
	if strings.Contains(out, "/p/") {
		t.Errorf("go menu lists a route it can't fill:\n%s", out)
	}
}

// A decision from the route's own thread opens as the workspace's dialog (the Decision card);
// set aside, it stays in its thread.
func TestRouteThreadsDecisionIsTheWorkspacesDialog(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	c := NewCtx(fixtureData(), nil)
	rs := &RouteState{Path: "/t/lead1"}
	out := routeFrame(t, c, rs, 140, 40)
	if rs.Decision == nil || rs.DecisionThread != "lead1" || !strings.Contains(out, "Which branch should I keep?") || len(c.Focusables()) != 0 {
		t.Fatalf("decision dialog:\n%s", out)
	}
	rs.Dismissed = rs.Decision.ID
	if out = routeFrame(t, c, rs, 140, 40); rs.Decision != nil || strings.Contains(out, "Which branch should I keep?") {
		t.Fatalf("set aside:\n%s", out)
	}
	rs = &RouteState{Path: "/t/t1"}
	if routeFrame(t, c, rs, 140, 40); rs.Decision != nil {
		t.Fatal("t1 has no decision")
	}
}

func TestRoutesFitSmallTerminals(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	c := NewCtx(fixtureData(), nil)
	for _, path := range []string{"/", "/t/t1", "/t/t1/files", "/t/t1/info", "/new"} {
		rs := &RouteState{Path: path, Open: []string{"filters"}}
		routeFrame(t, c, rs, 80, 24)
	}
}

func TestToastText(t *testing.T) {
	o := wsspec.Overlay{Kind: "toast", Title: "Done", Spec: wsspec.Spec{Root: "t", Elements: map[string]wsspec.Element{"t": {Type: "Text", Props: map[string]any{"text": "the tests pass"}}}}}
	if got := ToastText(o); got != "Done: the tests pass" {
		t.Fatal(got)
	}
	if _, err := os.Stat("testdata/messages.json"); err != nil {
		t.Fatal(err)
	}
}
