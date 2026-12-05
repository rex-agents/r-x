package rux

import (
	"encoding/json"
	"strings"
	"testing"
)

const goodData = `{
  "root": {"type":"Stack","props":{},"children":["t1","t2","t3","k1","k2","k3","d1","d2","l1","l2","h1","h2","p1","s1","s2"]},
  "t1": {"type":"Table","props":{}},
  "t2": {"type":"Table","props":{"source":"threads","filter":"waiting","project":"p-rx","sort":"cost:desc","columns":[{"key":"title","label":"Thread"},{"key":"status","label":"State"}]}},
  "t3": {"type":"Table","props":{"source":"static","sort":"state","columns":[{"key":"name","label":"Name"},{"key":"state","label":"State","kind":"status"},{"key":"n","label":"N","kind":"number"}],
    "rows":[{"id":"a","name":"build","state":"working","n":3},{"name":"lint","state":"done","n":1,"thread":"t-9"}]}},
  "k1": {"type":"Kanban","props":{}},
  "k2": {"type":"Kanban","props":{"group":"project"}},
  "k3": {"type":"Kanban","props":{"source":"static","lanes":[{"title":"waiting","status":"waiting","cards":[{"title":"auto-update trust","sub":"rox-macos · 3d"}]}]}},
  "d1": {"type":"DiffView","props":{"patch":"diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-a\n+b\n","mode":"split"}},
  "d2": {"type":"DiffView","props":{"src":"/api/threads/t1/assets/fix.patch"}},
  "l1": {"type":"LogStream","props":{"levels":["warn","error"]}},
  "l2": {"type":"LogStream","props":{"source":"static","style":"run","lines":[{"text":"pnpm test"},{"text":"collapses","step":"ok","meta":"phone"}]}},
  "h1": {"type":"HealthPanel","props":{"stats":[{"label":"tests","value":"98.4%","tone":"agent"}]}},
  "h2": {"type":"HealthPanel","props":{"showHost":false,"showProjects":false,"stats":[{"label":"open PRs","value":"3"}]}},
  "p1": {"type":"ProcessMonitor","props":{"showAsleep":true}},
  "s1": {"type":"SourcesPanel","props":{"items":[{"name":"~/r-x","kind":"folder","state":"watching"},{"name":"linear","kind":"service","state":"sign-in"},{"name":"truenas","kind":"service","state":"unreachable"}]}},
  "s2": {"type":"SourcesPanel","props":{}}
}`

func TestDataStructureChecks(t *testing.T) {
	if probs := checkDataBlocks("W/p", signalEls(t, goodData)); len(probs) > 0 {
		t.Fatalf("good data views were refused:\n%s", strings.Join(probs, "\n"))
	}
	bad := `{
	  "kids": {"type":"Kanban","props":{},"children":["x"]},
	  "nocols": {"type":"Table","props":{"source":"static","rows":[{"a":1}]}},
	  "norows": {"type":"Table","props":{"source":"static","columns":[{"key":"a","label":"A"}]}},
	  "liverows": {"type":"Table","props":{"source":"threads","rows":[{"a":1}]}},
	  "stray": {"type":"Table","props":{"source":"static","filter":"all","columns":[{"key":"a","label":"A"},{"key":"a","label":"B"}],"rows":[{"a":1,"b":2}]}},
	  "badst": {"type":"Table","props":{"columns":[{"key":"s","label":"S","kind":"status"}],"rows":[{"s":"blocked"}]}},
	  "badcol": {"type":"Table","props":{"source":"guests","project":"p","columns":[{"key":"cost","label":"Cost"}],"sort":"nope"}},
	  "nolanes": {"type":"Kanban","props":{"source":"static"}},
	  "livelanes": {"type":"Kanban","props":{"source":"threads","lanes":[{"title":"x"}]}},
	  "stgroup": {"type":"Kanban","props":{"lanes":[{"title":"x"}],"group":"status"}},
	  "projproj": {"type":"Kanban","props":{"group":"project","project":"p-rx"}},
	  "both": {"type":"DiffView","props":{"patch":"@@ -1 +1 @@","src":"/api/threads/t/x"}},
	  "none": {"type":"DiffView","props":{}},
	  "nohunk": {"type":"DiffView","props":{"patch":"just some text"}},
	  "nolines": {"type":"LogStream","props":{"source":"static"}},
	  "livelines": {"type":"LogStream","props":{"source":"thread","lines":[{"text":"x"}]}},
	  "stthread": {"type":"LogStream","props":{"lines":[{"text":"x"}],"thread":"t1"}},
	  "steplog": {"type":"LogStream","props":{"lines":[{"text":"x","step":"ok"}]}},
	  "empty": {"type":"HealthPanel","props":{"showHost":false,"showProjects":false}},
	  "src": {"type":"SourcesPanel","props":{"items":[{"name":"~/a","kind":"folder","state":"connected"},{"name":"gh","kind":"service","state":"watching"},{"name":"~/a","kind":"folder","state":"watching"}]}},
	  "x": {"type":"Text","props":{"text":"x"}}
	}`
	all := strings.Join(checkDataBlocks("W/p", signalEls(t, bad)), "\n")
	for _, want := range []string{
		`Kanban "kids" takes no children`,
		`Table "nocols" has source "static" but no columns`,
		`Table "norows" has source "static" but no rows`,
		`Table "liverows" has rows with source "threads"`,
		`Table "stray": filter is for source "threads"`,
		`Table "stray": column "a" is given twice`,
		`Table "stray": rows[0] has "b", which no column shows`,
		`Table "badst": rows[0].s is "blocked"`,
		`Table "badcol": filter and project are for source "threads"`,
		`Table "badcol": column "cost" isn't a guests column`,
		`Table "badcol": sort "nope" names no column`,
		`Kanban "nolanes" has source "static" but no lanes`,
		`Kanban "livelanes" has lanes with source "threads"`,
		`Kanban "stgroup": group is for live threads`,
		`Kanban "projproj": group "project" draws a lane per project`,
		`DiffView "both" has both patch and src`,
		`DiffView "none" needs a patch`,
		`DiffView "nohunk": patch has no hunks`,
		`LogStream "nolines" has source "static" but no lines`,
		`LogStream "livelines" has lines with source "thread"`,
		`LogStream "stthread": thread is for source "thread"`,
		`LogStream "steplog": lines[0] has a step`,
		`HealthPanel "empty" shows only the thread counts`,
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
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("root", goodData)}, g)
	if err != nil || len(probs) > 0 {
		t.Fatalf("good data views were refused: %v\n%s", err, strings.Join(probs, "\n"))
	}
	bad := `{
	  "root": {"type":"Stack","props":{},"children":["a","b","c","d"]},
	  "a": {"type":"Table","props":{"source":"files"}},
	  "b": {"type":"Kanban","props":{"group":"owner"}},
	  "c": {"type":"SourcesPanel","props":{"items":[{"name":"gh","kind":"service","state":"broken"}]}},
	  "d": {"type":"DiffView","props":{"src":"https://example.com/x.patch"}}
	}`
	_, probs, err = mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("root", bad)}, g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{`Table.source`, `Kanban.group`, `SourcesPanel.items`, `DiffView.src`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing a problem with %s in:\n%s", want, all)
		}
	}
}
