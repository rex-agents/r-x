package termui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

func TestZoneRectsFromAnUnscannedFrame(t *testing.T) {
	zone.NewGlobal()
	// Zones are rectangles: a block's lines sit at the same column (side() lays panels out so).
	frame := "top\n  " + strings.ReplaceAll(zone.Mark("a", "ab\ncd"), "\n", "\n  ") + "\n" + zone.Mark("b", "x")
	r := ZoneRects(frame, []string{"a", "b", "gone"})
	if r["a"] != (Rect{X: 2, Y: 1, W: 2, H: 2}) || r["b"] != (Rect{X: 0, Y: 3, W: 1, H: 1}) {
		t.Fatalf("rects: %+v", r)
	}
	if _, ok := r["gone"]; ok {
		t.Fatal("a zone not in the frame is not on screen")
	}
}

func TestSnapshotOfAFrame(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	zone.NewGlobal()
	var ws wsspec.Workspace
	json.Unmarshal([]byte(`{"name":"W","layout":{"tabs":["a","b"]},"panels":{
	  "a":{"title":"Board","spec":{"root":"s","elements":{
	    "s":{"type":"Stack","children":["tabs"]},
	    "tabs":{"type":"Tabs","props":{"tabs":["One","Two"]},"children":["seg","x"]},
	    "seg":{"type":"SegmentedControl","props":{"options":[{"label":"Day","value":"d"},{"label":"Week","value":"w"}],"value":"d"}},
	    "x":{"type":"Text","props":{"text":"two"}}}}},
	  "b":{"title":"Other","spec":{"root":"t","elements":{"t":{"type":"Text","props":{"text":"b"}}}}}}}`), &ws)
	c := NewCtx(fakeData{threads: []authapi.ThreadSummary{{ID: "t1", Title: "One"}}}, nil)
	c.Zones = true
	frame := strings.Join(c.Workspace(nil, ws, 60, 12, true), "\n")
	els := c.Snapshot(frame, func(id string) string { return ws.Panels[id].Title }, 0)
	var got []string
	for _, e := range els {
		got = append(got, e.Role+" "+e.Name+" ="+e.Value)
	}
	want := []string{"tab Board =", "tab Other =", "tablist One Two =One", "combobox Day Week =Day"} // no label: named by what it shows
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("elements:\n%s", strings.Join(got, "\n"))
	}
	if *els[0].Selected != true || *els[1].Selected != false || els[0].Rect.Y != 0 || els[1].Rect.X <= els[0].Rect.X {
		t.Errorf("the layout's tabs: %+v %+v", els[0], els[1])
	}
	if els[3].Text != "options: Day | Week" || els[3].Panel != "Board" {
		t.Errorf("segmented control: %+v", els[3])
	}

	// select: the keys from where it is to the option, by label or value.
	if k, err := c.SelectKeys(els[3].Node, "week"); err != nil || len(k) != 1 || k[0] != "right" {
		t.Errorf("select Week: %v %v", k, err)
	}
	if k, err := c.SelectKeys(els[3].Node, "d"); err != nil || len(k) != 0 {
		t.Errorf("select d (where it is): %v %v", k, err)
	}
	if k, err := c.SelectKeys(els[2].Node, "Two"); err != nil || len(k) != 1 {
		t.Errorf("select a tab: %v %v", k, err)
	}
	if _, err := c.SelectKeys(els[3].Node, "Year"); err == nil || !strings.Contains(err.Error(), "Day, Week") {
		t.Errorf("no such option: %v", err)
	}

	// A layout tab's click shows that panel.
	if ok, _ := c.Click(els[1].Zone, 0, 0); !ok || !strings.HasPrefix(c.Focus, "b/") {
		t.Errorf("tab click: focus %q", c.Focus)
	}
}

func TestRoles(t *testing.T) {
	for typ, want := range map[string]string{"Button": "button", "TextField": "textbox", "Composer": "textbox", "Toggle": "switch", "Picker": "combobox",
		"Tabs": "tablist", "ListRow": "row", "ThreadList": "list", "TreeList": "tree", "Graph": "tree", "Chat": "textbox", "Table": "grid", "Pressable": "button"} {
		if got := Role(typ); got != want {
			t.Errorf("Role(%s) = %s, want %s", typ, got, want)
		}
	}
	if rowRole("TreeList") != "treeitem" || rowRole("OptionList") != "option" || rowRole("ThreadList") != "row" {
		t.Error("row roles")
	}
}
