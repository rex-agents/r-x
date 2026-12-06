package rux

import (
	"encoding/json"
	"strings"
	"testing"
)

const goodData = `{
  "root": {"type":"Stack","props":{},"children":["t1","t3","k1","k3","d1","d2","l1","l2","s1","s2"]},
  "t1": {"type":"Table","props":{"rows":{"$state":"/data/jobs"},"sort":"cost:desc","columns":[{"key":"title","label":"Thread"},{"key":"status","label":"State","kind":"status"},{"key":"cost","label":"Cost","kind":"money"}]}},
  "t3": {"type":"Table","props":{"sort":"state","columns":[{"key":"name","label":"Name"},{"key":"state","label":"State","kind":"status"},{"key":"n","label":"N","kind":"number"}],
    "rows":[{"id":"a","name":"build","state":"working","n":3},{"name":"lint","state":"done","n":1,"thread":"t-9"}]}},
  "k1": {"type":"Kanban","props":{"groups":{"$state":"/data/byStatus"},"laneOrder":["running","idle"],"cardSubtitle":"project"}},
  "k3": {"type":"Kanban","props":{"lanes":[{"title":"waiting","status":"waiting","cards":[{"title":"auto-update trust","sub":"rox-macos · 3d"}]}]}},
  "d1": {"type":"DiffView","props":{"patch":"diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-a\n+b\n","mode":"split"}},
  "d2": {"type":"DiffView","props":{"src":"/api/threads/t1/assets/fix.patch"}},
  "l1": {"type":"LogStream","props":{"levels":["warn","error"]}},
  "l2": {"type":"LogStream","props":{"source":"static","style":"run","lines":[{"text":"pnpm test"},{"text":"collapses","step":"ok","meta":"phone"}]}},
  "s1": {"type":"SourcesPanel","props":{"items":[{"name":"~/r-x","kind":"folder","state":"watching"},{"name":"linear","kind":"service","state":"sign-in"},{"name":"truenas","kind":"service","state":"unreachable"}]}},
  "s2": {"type":"SourcesPanel","props":{}}
}`

// The sources goodData's bindings read.
const goodDataSources = `{"jobs":{"get":"threads"},"byStatus":{"from":"jobs","groupBy":"status"}}`

func TestDataStructureChecks(t *testing.T) {
	if probs := checkDataBlocks("W/p", signalEls(t, goodData)); len(probs) > 0 {
		t.Fatalf("good data views were refused:\n%s", strings.Join(probs, "\n"))
	}
	bad := `{
	  "kids": {"type":"Kanban","props":{"lanes":[{"title":"x"}]},"children":["x"]},
	  "norows": {"type":"Table","props":{"columns":[{"key":"a","label":"A"}]}},
	  "stray": {"type":"Table","props":{"columns":[{"key":"a","label":"A"},{"key":"a","label":"B"}],"rows":[{"a":1,"b":2}],"sort":"nope"}},
	  "both": {"type":"Kanban","props":{"lanes":[{"title":"x"}],"groups":{"$state":"/data/g"}}},
	  "neither": {"type":"Kanban","props":{}},
	  "laneord": {"type":"Kanban","props":{"lanes":[{"title":"x"}],"laneOrder":["x"]}},
	  "dboth": {"type":"DiffView","props":{"patch":"@@ -1 +1 @@","src":"/api/threads/t/x"}},
	  "none": {"type":"DiffView","props":{}},
	  "nohunk": {"type":"DiffView","props":{"patch":"just some text"}},
	  "nolines": {"type":"LogStream","props":{"source":"static"}},
	  "livelines": {"type":"LogStream","props":{"source":"thread","lines":[{"text":"x"}]}},
	  "stthread": {"type":"LogStream","props":{"lines":[{"text":"x"}],"thread":"t1"}},
	  "steplog": {"type":"LogStream","props":{"lines":[{"text":"x","step":"ok"}]}},
	  "src": {"type":"SourcesPanel","props":{"items":[{"name":"~/a","kind":"folder","state":"connected"},{"name":"gh","kind":"service","state":"watching"},{"name":"~/a","kind":"folder","state":"watching"}]}},
	  "x": {"type":"Text","props":{"text":"x"}}
	}`
	all := strings.Join(checkDataBlocks("W/p", signalEls(t, bad)), "\n")
	for _, want := range []string{
		`Kanban "kids" takes no children`,
		`Table "norows" needs rows`,
		`Table "stray": column "a" is given twice`,
		`Table "stray": rows[0] has "b", which no column shows`,
		`Table "stray": sort "nope" names no column`,
		`Kanban "both" has both groups and lanes`,
		`Kanban "neither" needs groups`,
		`Kanban "laneord": laneOrder reads groups`,
		`DiffView "dboth" has both patch and src`,
		`DiffView "none" needs a patch`,
		`DiffView "nohunk": patch has no hunks`,
		`LogStream "nolines" has source "static" but no lines`,
		`LogStream "livelines" has lines with source "thread"`,
		`LogStream "stthread": thread is for source "thread"`,
		`LogStream "steplog": lines[0] has a step`,
		`SourcesPanel "src": items[0] "~/a" is a folder`,
		`SourcesPanel "src": items[1] "gh" is a service`,
		`SourcesPanel "src": items[2] "~/a" is listed twice`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
}

func TestNextValidateData(t *testing.T) {
	g := realGuide(t)
	if g.Schemas["Table"] == nil {
		t.Skip("guide.json has no Table schema yet: rebuild the web app (make web)")
	}
	var ws []map[string]any
	json.Unmarshal(higWorkspace("root", goodData), &ws)
	var srcs any
	json.Unmarshal([]byte(goodDataSources), &srcs)
	ws[0]["sources"] = srcs
	good, _ := json.Marshal(ws)
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": good}, g)
	if err != nil || len(probs) > 0 {
		t.Fatalf("good data views were refused: %v\n%s", err, strings.Join(probs, "\n"))
	}
	bad := `{
	  "root": {"type":"Stack","props":{},"children":["a","b","c","d"]},
	  "a": {"type":"Table","props":{"rows":[{"a":1}],"columns":[{"key":"a","label":"A","kind":"files"}]}},
	  "b": {"type":"Kanban","props":{"lanes":[{"title":"x","status":"owner"}]}},
	  "c": {"type":"SourcesPanel","props":{"items":[{"name":"gh","kind":"service","state":"broken"}]}},
	  "d": {"type":"DiffView","props":{"src":"https://example.com/x.patch"}}
	}`
	_, probs, err = mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("root", bad)}, g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{`Table.columns`, `Kanban.lanes`, `SourcesPanel.items`, `DiffView.src`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing a problem with %s in:\n%s", want, all)
		}
	}
}
