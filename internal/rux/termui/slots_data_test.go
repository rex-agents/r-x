package termui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// The data views' slots in the terminal (blocks_data.go, the Chart in blocks_content.go): titles
// and actions, empty states, per-row templates ($item the row), and the rows' item events.
// A bare termui test has no kit, so the kit-drawn defaults are its plain fallback; the slots are
// drawn the same either way (the kit package's slots_data_test.go checks them with the kit).
func TestDataSlots(t *testing.T) {
	d := wsspec.Doc{}
	if err := json.Unmarshal([]byte(`{"workspaces":[{"name":"W","layout":"p","panels":{"p":{"title":"P","spec":{"root":"s","elements":{
	  "s":{"type":"Stack","children":["tb","kb","dv","lg","lg0","src","src0","ch","ch0"]},
	  "tb":{"type":"Table","props":{"rows":{"$state":"/data/rows"},"columns":[{"key":"title","label":"Title"}],"selectPath":"/ui/row"},
	        "slots":{"header":["tbH"],"actions":["tbA"]},
	        "on":{"itemDoubleClick":{"action":"setState","params":{"path":"/ui/opened","value":{"$state":"/event/item/id"}}},
	              "itemContextMenu":{"action":"setState","params":{"path":"/ui/menu","value":{"$state":"/event/item/title"}}},
	              "itemHoverStart":{"action":"setState","params":{"path":"/ui/hover","value":{"$state":"/event/item/id"}}},
	              "select":{"action":"setState","params":{"path":"/ui/selected","value":{"$state":"/event/item/title"}}}}},
	  "tbH":{"type":"Text","props":{"text":"TABLE HEAD"}},
	  "tbA":{"type":"Kbd","props":{"keys":"⌘T"}},
	  "kb":{"type":"Kanban","props":{"groups":[{"key":"running","items":[{"id":"a","title":"Alpha"}]},{"key":"idle","items":[{"id":"b","title":"Beta"},{"id":"c","title":"Gamma"}]}],"selectPath":"/ui/card"},
	        "slots":{"lane":["laneT"],"card":["cardT"]},
	        "on":{"itemPress":{"action":"setState","params":{"path":"/ui/pressed","value":{"$state":"/event/item/title"}}}}},
	  "laneT":{"type":"Text","props":{"text":{"$template":"LANE ${key} ${count} ${status}"}}},
	  "cardT":{"type":"Text","props":{"text":{"$template":"CARD ${title}"}}},
	  "dv":{"type":"DiffView","props":{"patch":{"$state":"/data/patch"}},"slots":{"file":["fileT"],"fileHeader":["fileH"],"footer":["dvF"]},
	        "on":{"select":{"action":"setState","params":{"path":"/ui/file","value":{"$state":"/event/item/name"}}}}},
	  "fileT":{"type":"Text","props":{"text":{"$template":"FILE ${name} +${add}"}}},
	  "fileH":{"type":"Text","props":{"text":{"$template":"SHOWING ${name}"}}},
	  "dvF":{"type":"Text","props":{"text":"DIFF FOOT"}},
	  "lg":{"type":"LogStream","props":{"source":"static","lines":[{"time":"09:00","text":"built","step":"ok"},{"time":"09:01","level":"warn","text":"slow"}]},
	        "slots":{"toolbar":["lgT"],"line":["lineT"]}},
	  "lgT":{"type":"Text","props":{"text":"LOG TOOLBAR"}},
	  "lineT":{"type":"Text","props":{"text":{"$template":"LINE ${level} ${text}"}}},
	  "lg0":{"type":"LogStream","props":{"source":"static","lines":[]},"slots":{"empty":["lgE"]}},
	  "lgE":{"type":"Text","props":{"text":"QUIET LOG"}},
	  "src":{"type":"SourcesPanel","props":{"items":[{"name":"github","kind":"service","state":"connected"},{"name":"~/r-x","kind":"folder","state":"watching"}]},
	         "slots":{"item":["srcT"]}},
	  "srcT":{"type":"Text","props":{"text":{"$template":"SRC ${kind} ${name}"}}},
	  "src0":{"type":"SourcesPanel","props":{},"slots":{"empty":["srcE"]}},
	  "srcE":{"type":"Text","props":{"text":"NO SOURCES"}},
	  "ch":{"type":"Chart","props":{"labels":["a","b","c"],"series":[{"name":"n","data":[1,2,3]}]},"slots":{"header":["chH"],"actions":["chA"],"footer":["chF"]}},
	  "chH":{"type":"Text","props":{"text":"CHART HEAD"}},
	  "chA":{"type":"Kbd","props":{"keys":"⌘C"}},
	  "chF":{"type":"Text","props":{"text":"CHART FOOT"}},
	  "ch0":{"type":"Chart","props":{},"slots":{"empty":["chE"]}},
	  "chE":{"type":"Text","props":{"text":"NO CHART DATA"}}
	}}}}}]}`), &d); err != nil {
		t.Fatal(err)
	}
	c := NewCtx(fixtureData(), nil)
	var rows any
	json.Unmarshal([]byte(`[{"id":"r1","title":"First"},{"id":"r2","title":"Second"}]`), &rows)
	c.State.Set("/data/rows", rows)
	c.State.Set("/data/patch", "diff --git a/one.go b/one.go\n--- a/one.go\n+++ b/one.go\n@@ -1,1 +1,2 @@\n a\n+b\ndiff --git a/two.go b/two.go\n--- a/two.go\n+++ b/two.go\n@@ -1,1 +1,1 @@\n-x\n+y\n")
	out := frame(t, c, d, 0, 100, 160)
	for _, want := range []string{
		"TABLE HEAD", "[⌘T]",
		"LANE running 1 working", "LANE idle 2 idle", "CARD Alpha", "CARD Gamma",
		"FILE one.go +1", "FILE two.go +1", "SHOWING one.go", "DIFF FOOT",
		"LOG TOOLBAR", "LINE info built", "LINE warn slow", "QUIET LOG",
		"SRC folder ~/r-x", "SRC service github", "NO SOURCES",
		"CHART HEAD", "[⌘C]", "CHART FOOT", "NO CHART DATA",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("lacks %q:\n%s", want, out)
		}
	}
	// Folders come first, as the default draws them.
	if strings.Index(out, "SRC folder") > strings.Index(out, "SRC service") {
		t.Fatalf("sources out of order:\n%s", out)
	}
	focus := func(suffix string) {
		t.Helper()
		for i := 0; i < 20 && !strings.HasSuffix(c.Focus, suffix); i++ {
			c.MoveFocus(1)
		}
		if !strings.HasSuffix(c.Focus, suffix) {
			t.Fatalf("can't focus %s: %v", suffix, c.Focusables())
		}
	}
	run := func(k string) {
		t.Helper()
		_, acts := c.Key(k)
		for _, a := range acts {
			if a.Name == "setState" {
				c.State.Set(a.Params["path"].(string), a.Params["value"])
			}
		}
	}
	// Table: the cursor is the pointer; enter selects and is the row's double click; m its menu.
	focus("/tb")
	run("down")
	if c.State.Str("/ui/hover") != "r2" {
		t.Fatalf("itemHoverStart: %v", c.State.Get("/ui/hover"))
	}
	run("enter")
	if c.State.Str("/ui/row") != "r2" || c.State.Str("/ui/opened") != "r2" || c.State.Str("/ui/selected") != "Second" {
		t.Fatalf("table enter: row %v opened %v selected %v", c.State.Get("/ui/row"), c.State.Get("/ui/opened"), c.State.Get("/ui/selected"))
	}
	run("m")
	if c.State.Str("/ui/menu") != "Second" {
		t.Fatalf("itemContextMenu: %v", c.State.Get("/ui/menu"))
	}
	// Kanban: right to the idle lane, down to Gamma, enter presses it.
	focus("/kb")
	run("right")
	run("down")
	run("enter")
	if c.State.Str("/ui/pressed") != "Gamma" || c.State.Str("/ui/card") != "c" {
		t.Fatalf("kanban: pressed %v card %v", c.State.Get("/ui/pressed"), c.State.Get("/ui/card"))
	}
	// DiffView: f goes to the next file, which is its select.
	focus("/dv")
	run("f")
	if c.State.Str("/ui/file") != "two.go" {
		t.Fatalf("diff file select: %v", c.State.Get("/ui/file"))
	}
	if out := frame(t, c, d, 0, 100, 160); !strings.Contains(out, "SHOWING two.go") {
		t.Fatalf("fileHeader follows the file:\n%s", out)
	}
}

// With no slots the data views draw as before: their titles and empty words.
func TestDataSlotsDefaults(t *testing.T) {
	d := wsspec.Doc{}
	if err := json.Unmarshal([]byte(`{"workspaces":[{"name":"W","layout":"p","panels":{"p":{"title":"P","spec":{"root":"s","elements":{
	  "s":{"type":"Stack","children":["tb","lg0","src0","ch0"]},
	  "tb":{"type":"Table","props":{"title":"Jobs","rows":[]}},
	  "lg0":{"type":"LogStream","props":{"source":"static","lines":[]}},
	  "src0":{"type":"SourcesPanel","props":{}},
	  "ch0":{"type":"Chart","props":{"title":"Load"}}
	}}}}}]}`), &d); err != nil {
		t.Fatal(err)
	}
	out := frame(t, NewCtx(fixtureData(), nil), d, 0, 100, 40)
	for _, want := range []string{"JOBS", "No sources yet.", "Load", "no data"} {
		if !strings.Contains(out, want) {
			t.Fatalf("lacks %q:\n%s", want, out)
		}
	}
}
