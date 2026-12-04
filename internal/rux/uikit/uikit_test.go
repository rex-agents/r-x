package uikit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The primitives are the web app's own tokens: a theme set with `rux theme` restyles both.
func TestTokensMatchWebApp(t *testing.T) {
	b, err := os.ReadFile("../web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	root := regexp.MustCompile(`(?s):root \{(.*?)\}`).FindSubmatch(b)
	if root == nil {
		t.Fatal("no :root in index.html")
	}
	got := map[string]string{}
	for _, m := range regexp.MustCompile(`--([a-z0-9-]+):\s*([^;]+);`).FindAllSubmatch(root[1], -1) {
		got[string(m[1])] = strings.TrimSpace(string(m[2]))
	}
	for _, c := range Colors {
		if got[c.Name] != c.Value {
			t.Errorf("--%s: index.html has %q, uikit has %q", c.Name, got[c.Name], c.Value)
		}
		delete(got, c.Name)
	}
	delete(got, "sans")
	delete(got, "mono")
	for k := range got {
		t.Errorf("index.html's --%s isn't a uikit primitive", k)
	}
}

func TestLibraryLoads(t *testing.T) {
	counts := map[string]int{}
	for _, c := range Default.Components() {
		counts[c.Layer]++
	}
	if counts["molecule"] == 0 || counts["organism"] == 0 || counts["template"] == 0 {
		t.Fatalf("layers: %v", counts)
	}
	t.Logf("%d atoms, %v", len(Atoms), counts)
}

// Every screen under screens/ expands, and expands to atoms only.
func TestScreensExpand(t *testing.T) {
	files, _ := filepath.Glob("screens/*.json")
	if len(files) == 0 {
		t.Fatal("no screens")
	}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		d, err := Parse(b)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		e, err := Default.Expand(d)
		if err != nil {
			t.Fatalf("%s:\n%v", f, err)
		}
		n := 0
		walkNodes(e.Root, func(x *Node, at string) {
			n++
			if FindAtom(x.Type) == nil {
				t.Errorf("%s: %s: %s isn't an atom after expansion", f, at, x.Type)
			}
		})
		t.Logf("%s: %d atoms", filepath.Base(f), n)
	}
}

func expandErr(t *testing.T, doc string) string {
	t.Helper()
	d, err := Parse([]byte(doc))
	if err != nil {
		return err.Error()
	}
	_, err = Default.Expand(d)
	if err == nil {
		return ""
	}
	return err.Error()
}

// The validator keeps documents inside the design system, and says how to fix what isn't.
func TestValidation(t *testing.T) {
	ok := `{"v":2,"template":"Page","slots":{"top":{"type":"TopBar","props":{"title":"x"}},"main":{"type":"StatGrid","props":{"tiles":[]}}}}`
	if e := expandErr(t, ok); e != "" {
		t.Fatalf("valid doc: %s", e)
	}
	for name, c := range map[string]struct{ doc, want string }{
		"not a template":   {`{"v":2,"template":"Card"}`, `"Card" isn't a template`},
		"atom in a slot":   {strings.Replace(ok, `{"type":"StatGrid","props":{"tiles":[]}}`, `{"type":"Button","props":{"label":"x"}}`, 1), "Button is a atom; this slot takes organism or molecule"},
		"raw color":        {strings.Replace(ok, `"title":"x"`, `"title":"x"},"children":[{"type":"Text","props":{"text":"x","tone":"#ff0000"}}],"x":{"a":1`, 1), `"#ff0000" isn't a tone`},
		"pixel spacing":    {strings.Replace(ok, `"title":"x"`, `"title":"x"},"children":[{"type":"Box","props":{"gap":13}}],"x":{"a":1`, 1), "space is a step 0-6"},
		"unknown prop":     {strings.Replace(ok, `"title":"x"`, `"title":"x","style":"color:red"`, 1), `TopBar has no prop "style"`},
		"missing required": {strings.Replace(ok, `"title":"x"`, `"titel":"x"`, 1), `TopBar needs "title"`},
		"unknown slot":     {strings.Replace(ok, `"top":`, `"side":{"type":"TopBar","props":{"title":"y"}},"top":`, 1), `Page has no slot "side"`},
		"unknown expr":     {strings.Replace(ok, `"title":"x"`, `"title":{"$eval":"1"}`, 1), "unknown expression $eval"},
		"html in v2":       {`{"v":2,"template":"Page","slots":{"top":{"type":"div"}}}`, `unknown type "div"`},
	} {
		got := expandErr(t, c.doc)
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want it to say %q", name, got, c.want)
		}
	}
}

// A surface may define its own molecules from atoms, inside the design system.
func TestDefs(t *testing.T) {
	doc := `{"v":2,"template":"Page",
	 "defs":{"DayStop":{"layer":"molecule","params":{"time":{"type":"text","required":true},"place":{"type":"text","required":true}},
	   "tree":{"type":"Box","props":{"dir":"row","gap":3},"children":[{"type":"Text","props":{"text":{"$param":"time"},"tone":"muted"}},{"type":"Text","props":{"text":{"$param":"place"}}}]}}},
	 "slots":{"top":{"type":"TopBar","props":{"title":"Lisbon"}},"main":[{"type":"DayStop","props":{"time":"12:30","place":"Time Out Market"}}]}}`
	d, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	e, err := Default.Expand(d)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(e.Root)
	if !strings.Contains(string(b), `"text":"Time Out Market"`) || !strings.Contains(string(b), `"from":["DayStop"]`) {
		t.Fatalf("DayStop didn't expand: %s", b)
	}
	bad := strings.Replace(doc, `"defs":{`, `"defs":{"Loop":{"layer":"molecule","tree":{"type":"DayStop","props":{"time":"1","place":"2"}}},`, 1)
	if got := expandErr(t, bad); !strings.Contains(got, "a molecule can't use DayStop (a molecule)") {
		t.Fatalf("same-layer use: %q", got)
	}
}
