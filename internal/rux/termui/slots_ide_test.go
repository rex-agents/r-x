package termui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

func slotDoc(t *testing.T, elements string) wsspec.Doc {
	t.Helper()
	var d wsspec.Doc
	if err := json.Unmarshal([]byte(`{"workspaces":[{"name":"W","layout":"p","panels":{"p":{"title":"P","spec":{"root":"r","elements":`+elements+`}}}}]}`), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func drawn(c *Ctx, d wsspec.Doc, w, h int) string {
	return ansi.Strip(strings.Join(c.Workspace(nil, d.Workspaces[0], w, h, true), "\n"))
}

func wants(t *testing.T, out string, ws ...string) {
	t.Helper()
	for _, w := range ws {
		if !strings.Contains(out, w) {
			t.Fatalf("lacks %q:\n%s", w, out)
		}
	}
}

// ThreadRecap: group and item templates, and its rows' item events.
func TestRecapSlotsAndEvents(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	d := slotDoc(t, `{
	  "r":{"type":"ThreadRecap","slots":{"group":["gh"],"item":["row"]},
	       "on":{"itemDoubleClick":{"action":"setState","params":{"path":"/ui/opened","value":{"$state":"/event/item/id"}}},
	             "itemHoverStart":{"action":"setState","params":{"path":"/ui/hover","value":{"$state":"/event/item/title"}}},
	             "itemContextMenu":{"action":"setState","params":{"path":"/ui/menu","value":{"$state":"/event/item/state"}}}}},
	  "gh":{"type":"Text","props":{"text":{"$template":"== ${header} (${id}) =="}}},
	  "row":{"type":"Text","props":{"text":{"$template":"ROW ${title} [${value}] ${icon}"}}}}`)
	c := NewCtx(fixtureData(), nil)
	out := drawn(c, d, 100, 30)
	wants(t, out, "== Today (today) ==", "ROW Fix the login bug [Working] bolt")
	c.Focus = "p/r"
	c.Key("down")
	if c.State.Str("/ui/hover") == "" {
		t.Fatal("itemHoverStart on the cursor's row")
	}
	c.Key("m")
	if c.State.Str("/ui/menu") == "" {
		t.Fatal("itemContextMenu on m")
	}
	_, acts := c.Key("enter")
	if len(acts) == 0 || acts[0].Name != "selectThread" || c.State.Str("/ui/opened") != acts[0].Params["threadId"] {
		t.Fatalf("enter selects and double-clicks the row: %+v opened %q", acts, c.State.Str("/ui/opened"))
	}
}

// WorkspaceHistory: toolbar, item template, and versions' item events (enter still restores).
func TestHistorySlotsAndEvents(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	d := slotDoc(t, `{
	  "r":{"type":"WorkspaceHistory","slots":{"toolbar":["tb"],"item":["v"]},
	       "on":{"itemPress":{"action":"setState","params":{"path":"/ui/v","value":{"$state":"/event/item/v"}}}}},
	  "tb":{"type":"Text","props":{"text":"MY TOOLBAR"}},
	  "v":{"type":"Text","props":{"text":{"$template":"VERSION ${v} ${label} by ${by}"}}}}`)
	c := NewCtx(fixtureData(), nil)
	out := drawn(c, d, 80, 10)
	wants(t, out, "MY TOOLBAR", "VERSION 2 A review workspace by composer", "VERSION 1 Today by you")
	c.Focus = "p/r"
	c.Key("down")
	_, acts := c.Key("enter")
	if len(acts) == 0 || acts[0].Name != "restoreVersion" || c.State.Get("/ui/v") != 1.0 {
		t.Fatalf("enter restores and presses: %+v v=%v", acts, c.State.Get("/ui/v"))
	}
}

// RunLog: header, command and step slots; an empty one's empty slot.
func TestRunLogSlots(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	d := slotDoc(t, `{
	  "r":{"type":"Stack","children":["run","none"]},
	  "run":{"type":"RunLog","props":{"command":"go test","steps":[{"text":"build","status":"done"},{"text":"unit","status":"failed","detail":"2 fail"}]},
	         "slots":{"header":["h"],"command":["cmd"],"step":["st"]}},
	  "h":{"type":"Text","props":{"text":"RUN HEADER"}},
	  "cmd":{"type":"Text","props":{"text":"CMD LINE"}},
	  "st":{"type":"Text","props":{"text":{"$template":"STEP ${text}=${status}"}}},
	  "none":{"type":"RunLog","props":{"owner":"x"},"slots":{"empty":["e"]}},
	  "e":{"type":"Text","props":{"text":"NOTHING RAN"}}}`)
	c := NewCtx(fixtureData(), nil)
	wants(t, drawn(c, d, 80, 20), "RUN HEADER", "CMD LINE", "STEP build=done", "STEP unit=failed", "NOTHING RAN")
}

// CodeEditor and Terminal: toolbar, footer, header, actions and empty.
func TestEditorTerminalSlots(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	d := slotDoc(t, `{
	  "r":{"type":"Stack","children":["ed","none","sh"]},
	  "ed":{"type":"CodeEditor","props":{"thread":"t1","path":"cmd/rux/main.go"},"slots":{"toolbar":["tb"],"footer":["ft"]}},
	  "tb":{"type":"Text","props":{"text":"EDITOR BAR"}},
	  "ft":{"type":"Text","props":{"text":"EDITOR FOOT"}},
	  "none":{"type":"CodeEditor","props":{"thread":"t1"},"slots":{"empty":["e"]}},
	  "e":{"type":"Text","props":{"text":"NO FILE"}},
	  "sh":{"type":"Terminal","props":{"target":"host"},"slots":{"actions":["a"]}},
	  "a":{"type":"Text","props":{"text":"SHELL ACTS"}}}`)
	c := NewCtx(newFakeIDE(), nil)
	out := drawn(c, d, 100, 40)
	wants(t, out, "EDITOR BAR", "package main", "EDITOR FOOT", "NO FILE", "SHELL ACTS")
}
