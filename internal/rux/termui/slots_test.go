package termui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// Slots in the terminal: a Graph draws each node from its node template, a List each row from its
// item template, a SectionHeader its actions; gestures and per-row events fire with /event/item.
func TestSlotsAndGestures(t *testing.T) {
	d := wsspec.Doc{}
	if err := json.Unmarshal([]byte(`{"workspaces":[{"name":"W","layout":"p","panels":{"p":{"title":"P","spec":{"root":"s","elements":{
	  "s":{"type":"Stack","children":["hdr","g","l","t"]},
	  "hdr":{"type":"SectionHeader","props":{"text":"Agents"},"slots":{"actions":["more"]}},
	  "more":{"type":"Kbd","props":{"keys":"⌘K"}},
	  "g":{"type":"Graph","props":{"nodes":{"$state":"/data/rows"}},"slots":{"node":["card"]},
	       "on":{"itemDoubleClick":{"action":"navigate","params":{"to":{"$template":"/t/${/event/item/id}"}}}}},
	  "card":{"type":"Box","props":{"direction":"row","gap":1},"children":["mark","name"]},
	  "mark":{"type":"StatusShape","props":{"status":{"$item":"status"}}},
	  "name":{"type":"Text","props":{"text":{"$template":"NODE ${title}"}}},
	  "l":{"type":"List","props":{"rows":{"$state":"/data/rows"},"label":"Rows","value":{"$bindState":"/ui/pick"}},"slots":{"item":["row"]},
	       "on":{"action":{"action":"setState","params":{"path":"/ui/acted","value":{"$state":"/event/item/title"}}}}},
	  "row":{"type":"Text","props":{"text":{"$template":"ROW ${title} · ${status}"}}},
	  "t":{"type":"Text","props":{"text":"hover me"},"on":{"hoverStart":{"action":"setState","params":{"path":"/ui/hovered","value":true}}}}
	}}}}}]}`), &d); err != nil {
		t.Fatal(err)
	}
	c := NewCtx(fixtureData(), nil)
	var rows any
	json.Unmarshal([]byte(`[{"id":"a","title":"Alpha","status":"working"},{"id":"b","title":"Beta","status":"idle","parent":"a"}]`), &rows)
	c.State.Set("/data/rows", rows)
	out := frame(t, c, d, 0, 80, 30)
	for _, want := range []string{"AGENTS", "[⌘K]", "NODE Alpha", "NODE Beta", "ROW Alpha · working", "ROW Beta · idle", "hover me"} {
		if !strings.Contains(out, want) {
			t.Fatalf("lacks %q:\n%s", want, out)
		}
	}
	focus := func(suffix string) {
		t.Helper()
		for i := 0; i < 10 && !strings.HasSuffix(c.Focus, suffix); i++ {
			c.MoveFocus(1)
		}
		if !strings.HasSuffix(c.Focus, suffix) {
			t.Fatalf("can't focus %s: %v", suffix, c.Focusables())
		}
	}
	// The graph's enter on a node is a double click: /event/item is the node's row.
	focus("/g")
	_, acts := c.Key("enter")
	nav := false
	for _, a := range acts {
		nav = nav || (a.Name == "navigate" && a.Params["to"] == "/t/a")
	}
	if !nav {
		t.Fatalf("itemDoubleClick: %+v", acts)
	}
	// The list: down, enter selects the row and fires action with it.
	focus("/l")
	c.Key("down")
	c.Key("enter")
	if c.State.Str("/ui/pick") != "b" || c.State.Str("/ui/acted") != "Beta" {
		t.Fatalf("list: pick %q acted %q", c.State.Str("/ui/pick"), c.State.Str("/ui/acted"))
	}
	// A plain Text with a hover binding takes focus, and focus is its hover.
	prev := c.Focus
	focus("/t")
	c.FocusEvents(prev)
	if c.State.Get("/ui/hovered") != true {
		t.Fatal("hoverStart on focus")
	}
}
