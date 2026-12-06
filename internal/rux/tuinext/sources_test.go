package tuinext

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/authtui"
	"github.com/rex-agents/r-x/internal/rux/termui"
)

// A workspace the agent designed over its own data: the TUI reads the sources' endpoints, the
// rows repeat with their items, a search field filters them as you type, and a row's action
// calls the allowed write and reloads what it changed.
func TestTUINextDataSources(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	zone.NewGlobal()
	guide, err := os.ReadFile("../web/next/guide.json")
	if err != nil {
		t.Fatal(err)
	}
	api := &fakeAPI{paths: map[string]string{
		"/api/threads": `[{"id":"t1","title":"SplitView component","status":"working","project":"r-x","updated":"2026-12-05T11:58:00Z"},
		                  {"id":"t2","title":"Rebuild docs site","status":"failed","project":"docs"},
		                  {"id":"t3","title":"Fix docs search","status":"working","project":"docs"}]`,
	}}
	api.st = authtui.WorkspaceState{Rev: 1, Cursor: 1, Doc: json.RawMessage(`{"workspaces":[{"name":"Busy",
	  "sources":{"threads":{"get":"threads"},"busy":{"from":"threads","where":{"status":"working","*":{"contains":{"$state":"/ui/find"}}},"sort":"title"},"n":{"from":"busy","count":true}},
	  "layout":"p","panels":{"p":{"title":"Busy","spec":{"root":"s","elements":{
	    "s":{"type":"Stack","children":["h","find","list"]},
	    "h":{"type":"Heading","props":{"text":{"$template":"Working · ${/data/n}"}}},
	    "find":{"type":"TextField","props":{"label":"Find","value":{"$bindState":"/ui/find"}}},
	    "list":{"type":"Stack","repeat":{"statePath":"/data/busy","key":"id"},"children":["row"]},
	    "row":{"type":"Button","props":{"label":{"$template":"${title} · ${project}"}},"on":{"press":{"action":"api","params":{"call":"interrupt","thread":{"$item":"id"}}}}}}}}}}]}`)}
	m := New(api, Options{Guide: guide, Workspace: "Busy"})
	run(m, tea.WindowSizeMsg{Width: 120, Height: 30})
	run(m, m.fetchWorkspace()())
	drain(m, m.pollSources(nil), 0)
	out := screen(m)
	for _, want := range []string{"Working · 2", "Fix docs search · docs", "SplitView component · r-x"} {
		if !strings.Contains(out, want) {
			t.Fatalf("lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Rebuild docs site") {
		t.Fatalf("the failed thread is filtered out:\n%s", out)
	}
	if !strings.Contains(strings.Join(api.got, " "), "/api/threads") {
		t.Fatalf("reads: %v", api.got)
	}
	// Typing in the search field filters the rows at once.
	m.ctx.State.Set("/ui/find", "split")
	if out := screen(m); !strings.Contains(out, "Working · 1") || strings.Contains(out, "Fix docs search") {
		t.Fatalf("filtered:\n%s", out)
	}
	m.ctx.State.Set("/ui/find", "")
	screen(m)
	// Pressing a row interrupts that thread (POST /api/threads/<id>/interrupt), then reloads threads.
	m.ctx.Focus = ""
	for _, f := range m.ctx.Focusables() {
		if strings.HasSuffix(f, "row#0") {
			m.ctx.Focus = f
		}
	}
	if m.ctx.Focus == "" {
		t.Fatalf("no row to focus: %v", m.ctx.Focusables())
	}
	api.got = nil
	_, acts := m.ctx.Key("enter")
	drain(m, m.actions(acts), 0)
	if strings.Join(api.sent, "|") != "POST /api/threads/t3/interrupt null" {
		t.Fatalf("calls: %v", api.sent)
	}
	if m.ctx.State.Get("/calls/interrupt").(map[string]any)["status"] != "ok" || !strings.Contains(strings.Join(api.got, " "), "/api/threads") {
		t.Fatalf("after the call: %v, reads %v", m.ctx.State.Get("/calls/interrupt"), api.got)
	}
	// A write that isn't allowed doesn't go out.
	api.sent = nil
	drain(m, m.dataAction(termui.Action{Name: "api", Params: map[string]any{"call": "shutdown"}}), 0)
	if len(api.sent) != 0 {
		t.Fatalf("calls: %v", api.sent)
	}
}
