package rux

import (
	"encoding/json"
	"strings"
	"testing"
)

// An agent's workspace with sources: good ones pass and are kept; mistakes are named.
func TestNextWorkspaceSources(t *testing.T) {
	g, err := loadNextGuide()
	if err != nil || g.Data == nil {
		t.Fatalf("guide.json has no data catalog: %v", err)
	}
	good := `[{"name":"Busy","sources":{"threads":{"get":"threads"},"busy":{"from":"threads","where":{"status":["working"]},"sort":"updated:desc","limit":5}},
		"layout":"p","panels":{"p":{"title":"Busy","spec":{"root":"l","elements":{
		"l":{"type":"Stack","props":{},"repeat":{"statePath":"/data/busy","key":"id"},"children":["r"]},
		"r":{"type":"Text","props":{"text":{"$item":"title"}},"on":{"press":{"action":"api","params":{"call":"interrupt","thread":{"$item":"id"}}}}}}}}}}]`
	next, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": json.RawMessage(good)}, &g)
	if err != nil || len(probs) > 0 {
		t.Fatalf("a good workspace: %v %v", err, probs)
	}
	if !strings.Contains(string(next.Workspaces[0].Sources), `"busy"`) {
		t.Fatalf("sources kept: %s", next.Workspaces[0].Sources)
	}

	bad := `[{"name":"Busy","sources":{"a":{"get":"nope"},"b":{"from":"zz"},"c":{"get":"thread"},"d":{"get":"threads","limit":"5","color":"red"}},
		"layout":"p","panels":{"p":{"title":"Busy","spec":{"root":"t","elements":{
		"t":{"type":"Text","props":{"text":{"$state":"/data/ghost/0/title"}},"on":{"press":{"action":"api","params":{"call":"shutdown"}}}}}}}}}]`
	_, probs, err = mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": json.RawMessage(bad)}, &g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{
		`source a reads "nope", which isn't a read`,
		`source b is from "zz"`,
		`source c: the read thread needs params.thread`,
		`source d: limit is a number, not a string`,
		`source d: "color" isn't a source field`,
		`reads /data/ghost, but the workspace has no source "ghost"`,
		`api call "shutdown" isn't a write rux allows`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
}

// An agent that still writes a block that's a preset now (Fleet) gets its sources and plain blocks.
func TestNextWorkspaceExpandsLegacyBlocks(t *testing.T) {
	g, err := loadNextGuide()
	if err != nil || len(g.Legacy) == 0 {
		t.Fatalf("guide.json has no legacy presets: %v", err)
	}
	in := `[{"name":"Ops","layout":"p","panels":{"p":{"title":"Fleet","spec":{"root":"f","elements":{"f":{"type":"Fleet","props":{}}}}}}}]`
	next, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": json.RawMessage(in)}, &g)
	if err != nil || len(probs) > 0 {
		t.Fatalf("%v %v", err, probs)
	}
	w := next.Workspaces[0]
	if !strings.Contains(string(w.Sources), `"f_threads"`) || strings.Contains(string(w.Panels["p"]), `"type":"Fleet"`) || !strings.Contains(string(w.Panels["p"]), `"/data/f_working"`) {
		t.Fatalf("expanded: sources %s panel %s", w.Sources, w.Panels["p"])
	}
}
