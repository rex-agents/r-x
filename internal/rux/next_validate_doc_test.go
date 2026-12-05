package rux

import (
	"encoding/json"
	"strings"
	"testing"
)

// A Wiki: a FileExplorer sidebar beside a Document page.
const goodDoc = `{
  "split": {"type":"SplitView","props":{"id":"wiki","label":"Wiki"},"children":["side","main"]},
  "side": {"type":"SplitPane","props":{"title":"Pages","width":260},"children":["files"]},
  "files": {"type":"FileExplorer","props":{}},
  "main": {"type":"SplitPane","props":{},"children":["doc"]},
  "doc": {"type":"Document","props":{"mode":"read","path":"docs/workspaces.md","outline":true}}
}`

func TestNextValidateAcceptsDocument(t *testing.T) {
	g := realGuide(t)
	if g.Schemas["Document"] == nil {
		t.Fatal("guide.json has no Document schema: rebuild the web app (make web)")
	}
	for name, els := range map[string]string{
		"wiki":  goodDoc,
		"write": `{"doc":{"type":"Document","props":{"mode":"write"}}}`,
		"bound": `{"doc":{"type":"Document","props":{"path":{"$state":"/ide/file"}}}}`,
	} {
		root := "split"
		if name != "wiki" {
			root = "doc"
		}
		_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace(root, els)}, g)
		if err != nil || len(probs) > 0 {
			t.Errorf("%s: a good Document was refused: %v\n%s", name, err, strings.Join(probs, "\n"))
		}
	}
	bad := `{
	  "root": {"type":"Stack","props":{},"children":["a","b","c","d"]},
	  "a": {"type":"Document","props":{"mode":"edit"}},
	  "b": {"type":"Document","props":{"path":"../../etc/passwd"}},
	  "c": {"type":"Document","props":{"outline":"yes"}},
	  "d": {"type":"Document","props":{},"children":["t"]},
	  "t": {"type":"Text","props":{"text":"stale"}}
	}`
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("root", bad)}, g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{`"a"`, `path "../../etc/passwd"`, `"c"`, `Document "d" takes no children`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %s in:\n%s", want, all)
		}
	}
}

func TestDocPathStaysInTheWorkspace(t *testing.T) {
	for _, p := range []string{"docs/a.md", "a.md", ".notes/x.md", "a..b.md"} {
		if !docPathOK(p) {
			t.Errorf("%q refused", p)
		}
	}
	for _, p := range []string{"", "/etc/passwd", "../x.md", "docs/../../x", `a\b.md`} {
		if docPathOK(p) {
			t.Errorf("%q allowed", p)
		}
	}
	probs := checkDocBlocks("w", map[string]specElement{"d": {Type: "Document", Props: json.RawMessage(`{"path":"/abs.md"}`), Children: []string{"x"}}})
	if len(probs) != 2 {
		t.Errorf("want a children and a path problem: %v", probs)
	}
}

// The library's documents and code: a Wiki with its outline and a suggested edit, a Notebook
// writer with properties and ghost text, and a Code IDE with presence, a terminal and a run log.
const goodLibraryDocs = `{
  "split": {"type":"SplitView","props":{"id":"wiki","label":"Wiki"},"children":["main","side"]},
  "main": {"type":"SplitPane","props":{},"children":["doc"]},
  "doc": {"type":"Document","props":{"path":"docs/workspaces.md","header":"auto","byline":{"maintainer":"r-x","edited":"splitview","reviewed":true},"highlight":["On tv"]}},
  "side": {"type":"SplitPane","props":{"title":"Page"},"children":["col"]},
  "col": {"type":"Stack","props":{"gap":4},"children":["outline","props","edit","note","code","term","run"]},
  "outline": {"type":"Outline","props":{"position":"side"}},
  "props": {"type":"PropertiesCard","props":{"fields":["project","tags"],"items":[{"label":"tags","value":["design"],"kind":"tags"}]}},
  "edit": {"type":"SuggestedEdit","props":{"path":"docs/workspaces.md","section":"Breakpoints","before":"rows keep","after":"rows grow","from":"r-x","by":"splitview"}},
  "note": {"type":"Document","props":{"mode":"write","path":"notes/a.md","ghost":"stays put","properties":true}},
  "code": {"type":"CodeEditor","props":{"path":"packages/hig/SplitView.tsx","presence":{"agent":"splitview","lines":[14,19],"cursor":{"line":19}}}},
  "term": {"type":"Terminal","props":{"target":"thread","thread":"t-1","title":"Shell"}},
  "run": {"type":"RunLog","props":{"command":"pnpm test","steps":[{"text":"a","status":"done","detail":"phone"},{"text":"b","status":"running"}]}}
}`

func TestNextValidateLibraryDocs(t *testing.T) {
	g := realGuide(t)
	for _, b := range []string{"Outline", "PropertiesCard", "SuggestedEdit", "RunLog"} {
		if g.Schemas[b] == nil {
			t.Fatalf("guide.json has no %s schema: rebuild the web app (make web)", b)
		}
	}
	if _, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("split", goodLibraryDocs)}, g); err != nil || len(probs) > 0 {
		t.Fatalf("good library docs refused: %v\n%s", err, strings.Join(probs, "\n"))
	}
	// Old workspaces stay valid: a bare CodeEditor and Terminal, a Document with only mode.
	old := `{"root":{"type":"Stack","props":{},"children":["c","t","d"]},"c":{"type":"CodeEditor","props":{}},"t":{"type":"Terminal","props":{"target":"host"}},"d":{"type":"Document","props":{"mode":"read"}}}`
	if _, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("root", old)}, g); err != nil || len(probs) > 0 {
		t.Fatalf("old blocks refused: %v\n%s", err, strings.Join(probs, "\n"))
	}
	bad := `{
	  "root": {"type":"Stack","props":{},"children":["o","e1","e2","e3","c1","c2","t1","r1","r2","d1","p1"]},
	  "o": {"type":"Outline","props":{},"children":["x"]},
	  "x": {"type":"Text","props":{"text":"stale"}},
	  "e1": {"type":"SuggestedEdit","props":{"path":"a.md","before":"same","after":"same"}},
	  "e2": {"type":"SuggestedEdit","props":{"path":"../a.md","before":"x","after":"y"}},
	  "e3": {"type":"SuggestedEdit","props":{"path":"a.md","after":"y"}},
	  "c1": {"type":"CodeEditor","props":{"presence":{"lines":[0]}}},
	  "c2": {"type":"CodeEditor","props":{"presence":{"lines":[3]}}},
	  "t1": {"type":"Terminal","props":{"target":"host","thread":"t-1"}},
	  "r1": {"type":"RunLog","props":{"steps":[{"text":"a","status":"running"},{"text":"b","status":"running"}]}},
	  "r2": {"type":"RunLog","props":{"steps":[{"text":"a","status":"ok"}]}},
	  "d1": {"type":"Document","props":{"ghost":"more","header":"big"}},
	  "p1": {"type":"PropertiesCard","props":{"items":[{"label":"tags","value":"a","kind":"pills"}]}}
	}`
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("root", bad)}, g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{
		`Outline "o" takes no children`, `SuggestedEdit "e1" changes nothing`, `SuggestedEdit "e2" path "../a.md"`, `"e3"`,
		`"c1"`, `CodeEditor "c2" presence marks lines`, `Terminal "t1" is a host shell`, `RunLog "r1" has 2 steps running`, `"r2"`,
		`Document "d1" ghost text`, `"d1"`, `"p1"`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %s in:\n%s", want, all)
		}
	}
}
