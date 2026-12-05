package termui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

func TestLongPanelsScroll(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	els := map[string]any{"s": map[string]any{"type": "Stack", "children": []string{}}}
	var kids []string
	for i := 0; i < 40; i++ {
		k := fmt.Sprintf("t%d", i)
		kids = append(kids, k)
		els[k] = map[string]any{"type": "Text", "props": map[string]any{"text": fmt.Sprintf("line %d", i)}}
	}
	els["s"].(map[string]any)["children"] = kids
	b, _ := json.Marshal(map[string]any{"workspaces": []any{map[string]any{"name": "W", "layout": "p", "panels": map[string]any{"p": map[string]any{"title": "P", "spec": map[string]any{"root": "s", "elements": els}}}}}})
	var d wsspec.Doc
	json.Unmarshal(b, &d)
	c := NewCtx(fixtureData(), nil)
	c.Focus = "p/"
	out := ansi.Strip(strings.Join(c.Workspace(nil, d.Workspaces[0], 120, 30, true), "\n"))
	if !strings.Contains(out, "line 0") || !strings.Contains(out, "more · pgdn") || strings.Contains(out, "line 39") {
		t.Fatalf("first page:\n%s", out)
	}
	panel, page := c.Page()
	if panel != "p" || page <= 0 || !c.Scroll(panel, 100) {
		t.Fatalf("page %q %d", panel, page)
	}
	out = ansi.Strip(strings.Join(c.Workspace(nil, d.Workspaces[0], 120, 30, true), "\n"))
	if !strings.Contains(out, "line 39") || strings.Contains(out, "line 0\n") || !strings.Contains(out, "↑ pgup") {
		t.Fatalf("last page:\n%s", out)
	}
}

func TestTerminalVariantWins(t *testing.T) {
	var d wsspec.Doc
	json.Unmarshal([]byte(`{"workspaces":[{"name":"W","layout":"a","panels":{
	  "a":{"title":"Web","spec":{"root":"x","elements":{"x":{"type":"Text","props":{"text":"for browsers"}}}}},
	  "b":{"title":"Term","spec":{"root":"x","elements":{"x":{"type":"Text","props":{"text":"for terminals"}}}}}},
	  "adapt":{"terminal":{"layout":"b"}}}]}`), &d)
	c := NewCtx(fixtureData(), nil)
	out := ansi.Strip(strings.Join(c.Workspace(nil, d.Workspaces[0], 160, 40, true), "\n"))
	if !strings.Contains(out, "for terminals") || c.Device() != "terminal" {
		t.Fatalf("terminal variant:\n%s", out)
	}
}

func TestPaintFillsTheBackground(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	c := NewCtx(fixtureData(), nil)
	var paper map[string]any
	json.Unmarshal([]byte(Presets["parchment"]), &paper)
	c.Theme = ResolveTheme(paper, false)
	out := c.PaintLines([]string{"hi \x1b[0mthere"}, 20)
	if !strings.HasPrefix(out[0], "\x1b[48;2;246;243;238m") || strings.Count(out[0], "48;2;246;243;238") != 2 || ansi.StringWidth(out[0]) != 20 {
		t.Fatalf("painted: %q", out[0])
	}
}

func TestThreadRecapSections(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	at := func(m int) string { return now.Add(-time.Duration(m) * time.Minute).Format(time.RFC3339) }
	d := fakeData{threads: []authapi.ThreadSummary{
		{ID: "a", Title: "Ship it", Status: "idle", Updated: at(5), Decision: &authapi.Decision{Question: "Open the PR?"}},
		{ID: "b", Title: "Refactor", Status: "working", Updated: at(1), Step: "go test ./..."},
		{ID: "c", Title: "Docs", Status: "idle", Updated: at(30)},
		{ID: "m", Title: "manager", Kind: "manager", Status: "working", Updated: at(1)},
	}}
	var doc wsspec.Doc
	json.Unmarshal([]byte(`{"workspaces":[{"name":"W","layout":"p","panels":{"p":{"title":"P","spec":{"root":"r","elements":{"r":{"type":"ThreadRecap","props":{}}}}}}}]}`), &doc)
	c := NewCtx(d, nil)
	out := ansi.Strip(strings.Join(c.Workspace(nil, doc.Workspaces[0], 120, 30, true), "\n"))
	for _, want := range []string{"NEEDS YOU", "? Ship it", "Open the PR?", "TODAY", "● Refactor", "go test ./...", "✓ Docs"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "manager") || strings.Index(out, "Refactor") > strings.Index(out, "Docs") {
		t.Errorf("managers stay out, working threads come first:\n%s", out)
	}
	c.Focus = "p/r"
	if _, acts := c.Key("enter"); len(acts) != 1 || acts[0].Params["threadId"] != "a" {
		t.Errorf("enter on the first row: %v", acts)
	}
}
