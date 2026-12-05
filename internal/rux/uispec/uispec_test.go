package uispec

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestEverySampleNormalizes(t *testing.T) {
	b, err := os.ReadFile("testdata/every.json")
	if err != nil {
		t.Fatal(err)
	}
	flat, err := Normalize(b)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse(flat)
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for _, e := range d.Elements {
		used[e.Type] = true
	}
	for _, c := range Catalog {
		if !used[c.Name] {
			t.Errorf("testdata/every.json doesn't use %s", c.Name)
		}
	}
}

func TestExpressions(t *testing.T) {
	d, err := Parse([]byte(`{"root":"a","state":{"n":{"x":3},"l":[1,2],"on":true,"who":"Joel"},"elements":{"a":{"type":"Text"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		in   string
		want any
	}{
		{`{"$state":"/n/x"}`, 3.0},
		{`{"$bindState":"/l/1"}`, 2.0},
		{`{"$template":"hi ${/who}, ${/n/x}"}`, "hi Joel, 3"},
		{`{"$cond":{"$state":"/on"},"$then":"yes","$else":"no"}`, "yes"},
		{`{"$cond":{"not":{"$state":"/on"}},"$then":"yes","$else":"no"}`, "no"},
		{`{"$cond":{"$state":"/n/x","eq":3},"$then":1,"$else":2}`, 1.0},
		{`{"$cond":[{"$state":"/on"},{"$state":"/missing"}],"$then":1,"$else":2}`, 2.0},
	} {
		var v any
		json.Unmarshal([]byte(c.in), &v)
		if got := d.Resolve(v); got != c.want {
			t.Errorf("%s = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestJSONSchemaCoversTheCatalog(t *testing.T) {
	var s map[string]any
	if err := json.Unmarshal(JSONSchema(), &s); err != nil {
		t.Fatal(err)
	}
	els := s["$defs"].(map[string]any)["element"].(map[string]any)["oneOf"].([]any)
	if len(els) != len(Catalog) {
		t.Fatalf("%d element schemas for %d components", len(els), len(Catalog))
	}
}

// The web app and the terminal each render every component in the catalog, and the web app
// nothing else. The web app's renderer is web/src/blocks/threadui.tsx: its NAMES (json-render's
// catalog for it) and a registry entry ("Name: ...") for each, in it or a threadui*.tsx beside it.
func TestRenderersMatchTheCatalog(t *testing.T) {
	const blocks = "../../../web/src/blocks"
	files, err := filepath.Glob(filepath.Join(blocks, "threadui*.tsx"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no web renderer in %s (%v)", blocks, err)
	}
	src := ""
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src += string(b) + "\n"
	}
	names := map[string]bool{}
	if m := regexp.MustCompile(`(?s)const NAMES = \[(.*?)\]`).FindStringSubmatch(src); m != nil {
		for _, n := range regexp.MustCompile(`"([A-Z][A-Za-z]*)"`).FindAllStringSubmatch(m[1], -1) {
			names[n[1]] = true
		}
	}
	if len(names) == 0 {
		t.Fatal("no NAMES list in web/src/blocks/threadui.tsx")
	}
	registered := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^\s+([A-Z][A-Za-z]*):`).FindAllStringSubmatch(src, -1) {
		registered[m[1]] = true
	}
	term, err := os.ReadFile("../transcript/ui.go")
	if err != nil {
		t.Fatal(err)
	}
	tui := map[string]bool{}
	for _, m := range regexp.MustCompile(`case "([A-Z][A-Za-z]*)"`).FindAllStringSubmatch(string(term), -1) {
		tui[m[1]] = true
	}
	for _, c := range Catalog {
		if !names[c.Name] || !registered[c.Name] {
			t.Errorf("web/src/blocks/threadui.tsx doesn't render %s (in NAMES: %v, in the registry: %v)", c.Name, names[c.Name], registered[c.Name])
		}
		if !tui[c.Name] {
			t.Errorf("transcript/ui.go doesn't render %s", c.Name)
		}
	}
	for name := range names {
		if !Known(name) {
			t.Errorf("web/src/blocks/threadui.tsx renders %s, which isn't in the catalog", name)
		}
	}
}

func TestPullRequestProps(t *testing.T) {
	for _, c := range []struct {
		spec string
		err  string // "" when it's fine
	}{
		{`{"type":"PullRequest","props":{"repo":"o/r","number":38}}`, ""},
		{`{"type":"PullRequest","repo":"o/r","number":38}`, ""},
		{`{"type":"PullRequest","props":{"repo":"o/r","number":"7"}}`, ""},
		{`{"type":"PullRequest","props":{"url":"https://github.com/o/r/pull/38"}}`, ""},
		{`{"type":"PullRequest","props":{"repo":{"$state":"/r"},"number":{"$state":"/n"}}}`, ""},
		{`{"type":"PullRequest","props":{"repo":"o/r"}}`, "number"},
		{`{"type":"PullRequest","props":{"repo":"o/r","number":0}}`, "number"},
		{`{"type":"PullRequest","props":{"number":3}}`, "needs"},
		{`{"type":"PullRequest"}`, "needs"},
		{`{"type":"PullRequest","props":{"repo":"o r","number":3}}`, "owner/name"},
		{`{"type":"PullRequest","props":{"url":"https://github.com/o/r/issues/38"}}`, "isn't a GitHub pull request"},
	} {
		_, err := Normalize([]byte(c.spec))
		switch {
		case c.err == "" && err != nil:
			t.Errorf("%s: %v", c.spec, err)
		case c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)):
			t.Errorf("%s: error %v, want one about %q", c.spec, err, c.err)
		}
	}
	flat, err := Normalize([]byte(`{"type":"PullRequest","repo":"o/r","number":38}`))
	if err != nil {
		t.Fatal(err)
	}
	d, _ := Parse(flat)
	if p := d.Elements[d.Root].Props; p["repo"] != "o/r" || p["number"] != 38.0 {
		t.Errorf("props written beside the type = %v", p)
	}
}
