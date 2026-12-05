package rux

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// splitWorkspace is a workspace whose one panel is a SplitView with the given elements.
func splitWorkspace(elements string) json.RawMessage {
	return json.RawMessage(`[{"name":"Mail","layout":"p","panels":{"p":{"title":"Browse","spec":{"root":"sv","elements":` + elements + `}}}}]`)
}

const goodSplit = `{
  "sv": {"type":"SplitView","props":{"id":"browse","label":"Threads","stackBelow":560},"children":["side","main","insp"]},
  "side": {"type":"SplitPane","props":{"title":"Threads","tabs":["List","Tree"],"width":260,"minWidth":200,
           "actions":[{"icon":"plus","label":"New thread","action":{"action":"openBlock","params":{"block":"NewThread"}}}]},
          "children":["list","tree"]},
  "list": {"type":"ThreadList","props":{"filter":"active","compact":true}},
  "tree": {"type":"ThreadTree","props":{}},
  "main": {"type":"SplitPane","props":{"title":{"$state":"/selection/thread"},
           "actions":[{"icon":"dots","label":"More","menu":[{"label":"History","icon":"history","action":{"action":"openBlock","params":{"block":"WorkspaceHistory"}}},
                                                          {"label":"Ask","action":{"action":"askAgent","params":{"prompt":"tidy up"}},"tone":"danger","separatorBefore":true}]}]},
          "children":["chat"]},
  "chat": {"type":"Chat","props":{}},
  "insp": {"type":"SplitPane","props":{"title":"Details","collapsed":true,"padding":3},"children":["info"]},
  "info": {"type":"ThreadInfo","props":{}}
}`

func realGuide(t *testing.T) *nextGuideFile {
	t.Helper()
	g, err := loadNextGuide()
	if err != nil {
		t.Fatal(err)
	}
	if g.Schemas["SplitView"] == nil || g.Schemas["SplitPane"] == nil {
		t.Fatal("guide.json has no SplitView/SplitPane schema: rebuild the web app (make web)")
	}
	return &g
}

func TestNextValidateAcceptsSplitView(t *testing.T) {
	g := realGuide(t)
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": splitWorkspace(goodSplit)}, g)
	if err != nil || len(probs) > 0 {
		t.Fatalf("a good SplitView was refused: %v\n%s", err, strings.Join(probs, "\n"))
	}
	// A two-pane split takes its roles by position.
	two := `{"sv":{"type":"SplitView","props":{},"children":["a","b"]},"a":{"type":"SplitPane","props":{"collapsible":false},"children":["l"]},"l":{"type":"ThreadList","props":{}},"b":{"type":"SplitPane","props":{},"children":["c"]},"c":{"type":"Chat","props":{}}}`
	if _, probs, _ := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": splitWorkspace(two)}, g); len(probs) > 0 {
		t.Fatalf("two panes: %v", probs)
	}
}

func TestNextValidateReportsBadSplitViewProps(t *testing.T) {
	g := realGuide(t)
	bad := `{
	  "sv": {"type":"SplitView","props":{"id":"has space","stackBelow":"wide","colour":"red"},"children":["side","main","insp","x"]},
	  "side": {"type":"SplitPane","props":{"role":"footer","tabs":["One"],"width":40,"minWidth":400,"maxWidth":300,
	           "actions":[{"icon":"rocket","label":"Go"},{"icon":"plus","label":"Both","action":{"action":"launch"},"menu":[]}]},"children":["l"]},
	  "l": {"type":"ThreadList","props":{"filter":"some"}},
	  "main": {"type":"SplitPane","props":{"role":"content","width":300,"collapsible":true,"tabs":["A","B"]},"children":["c"]},
	  "c": {"type":"Chat","props":{}},
	  "insp": {"type":"SplitPane","props":{"role":"content"},"children":[]},
	  "x": {"type":"Chat","props":{}},
	  "orphan": {"type":"SplitPane","props":{}}
	}`
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": splitWorkspace(bad)}, g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{
		`element "sv": SplitView.id "has space" doesn't match`,
		`SplitView.stackBelow must be a number, not a string`,
		`SplitView has no "colour" (it takes contentMinWidth, id, label, stackBelow)`,
		`SplitPane.role must be one of "sidebar", "content", "inspector"`,
		`SplitPane.tabs needs at least 2 items (got 1)`,
		`SplitPane.width must be at least 120 (got 40)`,
		`SplitPane.actions[0].icon: "rocket" isn't one of the`,
		`SplitPane.actions[1].action.action must be one of "selectThread"`,
		`SplitPane.actions[1].menu needs at least 1 items (got 0)`,
		`actions[0] needs exactly one of action or menu`,
		`ThreadList.filter must be one of "active", "all", "working", "waiting"`,
		`SplitView "sv" needs 2 or 3 SplitPane children`,
		`child "x" is a Chat; its children must be SplitPane elements`,
		`has two content panes ("main" and "insp")`,
		`SplitPane "main" is the content pane; collapsible, width apply to sidebar and inspector panes only`,
		`SplitPane "main" has 2 tabs but 1 children`,
		`minWidth 400 is more than maxWidth 300`,
		`SplitPane "orphan" must be a child of a SplitView`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
	if len(probs) > 21 {
		t.Errorf("problems should be capped at 20 (+1 summary): %d", len(probs))
	}
}

func TestNextValidateSchemaSubset(t *testing.T) {
	var s jsonSchema
	json.Unmarshal([]byte(`{"type":"object","properties":{"n":{"type":"number","minimum":1,"maximum":3},"k":{"anyOf":[{"type":"number","const":1},{"type":"number","const":2}]},
	  "xs":{"type":"array","maxItems":1,"items":{"type":"object","properties":{"a":{"type":"string","maxLength":2}},"required":["a"],"additionalProperties":false}},
	  "free":{"type":"object","additionalProperties":{}}},"required":["n"],"additionalProperties":false}`), &s)
	check := func(doc string) string {
		var v any
		json.Unmarshal([]byte(doc), &v)
		var p []string
		s.Validate(v, "B", &p)
		return strings.Join(p, "\n")
	}
	if got := check(`{"n":2,"k":2,"xs":[{"a":"ok"}],"free":{"any":1}}`); got != "" {
		t.Fatalf("valid doc: %s", got)
	}
	if got := check(`{"n":{"$state":"/count"},"k":{"$state":"/k"}}`); got != "" {
		t.Fatalf("expressions are checked at render time, not here: %s", got)
	}
	got := check(`{"n":9,"k":3,"xs":[{"a":"long"},{"b":1}]}`)
	for _, want := range []string{"B.n must be at most 3 (got 9)", "B.k must be one of 1, 2", "B.xs takes at most 1 items (got 2)", "B.xs[0].a must have at most 2 characters (got 4)", "B.xs[1].a is required", `B.xs[1] has no "b" (it takes a)`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if got := check(`{}`); !strings.Contains(got, "B.n is required") {
		t.Errorf("required: %s", got)
	}
}

func TestNextWorkspaceSplitsFollowWorkspaces(t *testing.T) {
	var cur wsDoc
	json.Unmarshal(wsDocJSON(t, "Midnight", "A", "B"), &cur)
	cur.Splits = map[string]json.RawMessage{"a": json.RawMessage(`{"p/split":{"sidebar":{"width":300}}}`), "b": json.RawMessage(`{"p/split":{"inspector":{"collapsed":true}}}`)}
	// A theme change keeps every workspace's splits.
	next, _, _ := mergeAgentDoc(cur, map[string]json.RawMessage{"theme": json.RawMessage(`{"name":"Paper"}`)}, nil)
	if len(next.Splits) != 2 {
		t.Fatalf("theme only: %v", next.Splits)
	}
	// A changed workspace keeps its splits by name under its new id; a dropped one loses them.
	in := `[{"name":"A","layout":{"split":"row","children":["p","q"]},"panels":{"p":{"title":"Chat","spec":{"root":"c","elements":{"c":{"type":"Chat","props":{}}}}},"q":{"title":"Map","spec":{"root":"m","elements":{"m":{"type":"AgentMap","props":{}}}}}}}]`
	next, probs, err := mergeAgentDoc(cur, map[string]json.RawMessage{"workspaces": json.RawMessage(in)}, &nextGuideFile{Blocks: []string{"Chat", "AgentMap"}})
	if err != nil || len(probs) > 0 {
		t.Fatal(err, probs)
	}
	id := next.Workspaces[0].ID
	if id == "a" || len(next.Splits) != 1 || !strings.Contains(string(next.Splits[id]), `"width":300`) {
		t.Fatalf("splits after change: id %s %v", id, next.Splits)
	}
}

func TestNextWorkspaceAdaptiveDesigns(t *testing.T) {
	g := realGuide(t)
	chat := `{"title":"Chat","spec":{"root":"c","elements":{"c":{"type":"Chat","props":{}}}}}`
	mapP := `{"title":"Map","spec":{"root":"m","elements":{"m":{"type":"AgentMap","props":{}}}}}`
	good := `[{"name":"Main","layout":"chat","panels":{"chat":` + chat + `},"theme":{"colors":{"accent":"#ff0000"}},
	  "adapt":{"tv":{"layout":{"split":"row","children":["map","chat"]},"panels":{"map":` + mapP + `},"theme":{"type":{"size":20}}},"phone":{"theme":{"density":"comfortable"}}}}]`
	next, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": json.RawMessage(good)}, g)
	if err != nil || len(probs) > 0 {
		t.Fatalf("a good adaptive workspace was refused: %v %v", err, probs)
	}
	if !strings.Contains(string(next.Workspaces[0].Theme), "#ff0000") || !strings.Contains(string(next.Workspaces[0].Adapt), `"tv"`) {
		t.Fatalf("workspace theme or adapt lost: %s / %s", next.Workspaces[0].Theme, next.Workspaces[0].Adapt)
	}
	bad := `[{"name":"Main","layout":"chat","panels":{"chat":` + chat + `},
	  "adapt":{"watch":{},"tv":{"layout":["nope"],"colour":1},"phone":{"layout":"ghost","panels":{"x":{"title":"X","spec":{"root":"b","elements":{"b":{"type":"Bogus","props":{}}}}}}}}}]`
	_, probs, _ = mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": json.RawMessage(bad)}, g)
	all := strings.Join(probs, "\n")
	for _, want := range []string{`"watch" isn't a device`, `Main › tv: unknown key "colour"`, `Main › tv: a layout node is`, `Main › phone: the layout names panel "ghost"`, `Main › phone/x: element "b" has unknown block type "Bogus"`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
}

func TestNextWorkspaceKeepsDeviceLayoutsAndThemeOnlyChanges(t *testing.T) {
	var cur wsDoc
	json.Unmarshal(wsDocJSON(t, "Midnight", "A"), &cur)
	cur.Layouts = map[string]json.RawMessage{"a": json.RawMessage(`{"grid":1}`), "a@tv": json.RawMessage(`{"grid":2}`)}
	// The lead restyles workspace A only: its own theme; same shape, so its arrangements stay.
	in := `[{"name":"A","layout":"p","theme":{"name":"Paper"},"panels":{"p":{"title":"Chat","spec":{"root":"c","elements":{"c":{"type":"Chat","props":{}}}}}}}]`
	next, probs, err := mergeAgentDoc(cur, map[string]json.RawMessage{"workspaces": json.RawMessage(in)}, &nextGuideFile{Blocks: []string{"Chat"}})
	if err != nil || len(probs) > 0 {
		t.Fatal(err, probs)
	}
	if next.Workspaces[0].ID != "a" || len(next.Layouts) != 2 || !strings.Contains(string(next.Workspaces[0].Theme), "Paper") || !strings.Contains(string(next.Theme), "Midnight") {
		t.Fatalf("theme-only change: %+v layouts %v app theme %s", next.Workspaces[0], next.Layouts, next.Theme)
	}
}

func TestNextWorkspaceViewing(t *testing.T) {
	dir := dataTempDir(t)
	s := &server{threads: map[string]*thread{}, dataDir: dir}
	th, err := openThread(filepath.Join(dir, "threads", "lead1"), &threadMeta{ID: "lead1", Token: "tok", Status: "idle", Kind: "lead"})
	if err != nil {
		t.Fatal(err)
	}
	s.threads["lead1"] = th
	s.workspaceStore().commit(wsDocJSON(t, "Midnight", "A", "B"), "starter", "", "Start", false)
	w := httptest.NewRecorder()
	s.handleWorkspaceViewing(w, httptest.NewRequest("POST", "/api/next/workspace/viewing", strings.NewReader(`{"name":"B","device":"tv"}`)))
	if w.Code != http.StatusNoContent {
		t.Fatalf("viewing: %d %s", w.Code, w.Body)
	}
	r := httptest.NewRequest("GET", "/workspace?thread=lead1", nil)
	r.Header.Set("Authorization", "Bearer tok")
	w = httptest.NewRecorder()
	s.handleWorkspaceGuest(w, r)
	if !strings.Contains(w.Body.String(), `"viewing":{"device":"tv"`) || !strings.Contains(w.Body.String(), `"workspace":"B"`) {
		t.Fatalf("the lead should see what's on screen: %s", w.Body)
	}
}

func TestNextValidateAgentSessionAndTerminalDesign(t *testing.T) {
	g := realGuide(t)
	sess := func(props string) string {
		return `{"title":"Agent","spec":{"root":"s","elements":{"s":{"type":"AgentSession","props":` + props + `}}}}`
	}
	good := `[{"name":"Agent","layout":"a","panels":{"a":` + sess(`{"agent":"new","prompt":"fix the tests","model":"claude-sonnet-5-5","project":"r-x","widgets":"Chart, KeyValue"}`) + `},
	  "adapt":{"terminal":{"layout":{"split":"row","sizes":[70,30],"children":["a","l"]},"panels":{"a":` + sess(`{"agent":"project/r-x","widgets":true}`) + `,
	    "l":{"title":"Threads","spec":{"root":"l","elements":{"l":{"type":"ThreadList","props":{"compact":true}}}}}}}}}]`
	if _, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": json.RawMessage(good)}, g); err != nil || len(probs) > 0 {
		t.Fatalf("a good AgentSession / terminal design was refused: %v\n%s", err, strings.Join(probs, "\n"))
	}
	for _, a := range []string{"lead", "thread/abc123"} {
		ws := `[{"name":"A","layout":"a","panels":{"a":` + sess(`{"agent":"`+a+`"}`) + `}}]`
		if _, probs, _ := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": json.RawMessage(ws)}, g); len(probs) > 0 {
			t.Errorf("agent %q refused: %v", a, probs)
		}
	}
	bad := `[{"name":"A","layout":"a","panels":{"a":` + sess(`{"agent":"someone","widgets":3}`) + `}}]`
	_, probs, _ := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": json.RawMessage(bad)}, g)
	all := strings.Join(probs, "\n")
	for _, want := range []string{`AgentSession.agent "someone" doesn't match`, `AgentSession.widgets`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
}
