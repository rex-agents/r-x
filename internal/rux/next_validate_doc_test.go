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
