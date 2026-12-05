package wsspec

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func guide(t *testing.T) *Guide {
	t.Helper()
	b, err := os.ReadFile("../web/next/guide.json")
	if err != nil {
		t.Fatal(err)
	}
	g, err := ParseGuide(b)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func doc(t *testing.T, s string) Doc {
	t.Helper()
	var d Doc
	if err := json.Unmarshal([]byte(s), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

const two = `{"theme":{"name":"App"},"workspaces":[
 {"id":"a","name":"A","layout":"p","panels":{"p":{"title":"P","spec":{"root":"x","elements":{"x":{"type":"Text","props":{"text":"a"}}}}}}},
 {"id":"b","name":"B","layout":"p","panels":{"p":{"title":"P","spec":{"root":"x","elements":{"x":{"type":"Text","props":{"text":"b"}}}}}}}]}`

func names(d Doc) string {
	var n []string
	for _, w := range d.Workspaces {
		n = append(n, w.Name+":"+w.ID)
	}
	return strings.Join(n, ",")
}

func TestApplyComposedScopes(t *testing.T) {
	id := 0
	newID := func() string { id++; return "n" + string(rune('0'+id)) }
	cur := doc(t, two)
	ws := doc(t, `{"workspaces":[{"name":"A","layout":"q","panels":{"q":{"title":"Q","spec":{"root":"y","elements":{"y":{"type":"Chat"}}}}}},
	  {"name":"New","layout":"q","panels":{"q":{"title":"Q","spec":{"root":"y","elements":{"y":{"type":"Chat"}}}}}}]}`).Workspaces

	// workspace (default): only the one on screen changes (keeping its id); new names are added.
	out, ok := ApplyComposed(cur, Setup{Workspaces: ws, Theme: json.RawMessage(`{"name":"Mine"}`)}, "a", newID)
	if !ok || names(out) != "A:a,B:b,New:n1" || out.Workspaces[0].Panels["q"].Title != "Q" || string(out.Workspaces[0].Theme) != `{"name":"Mine"}` || string(out.Theme) != `{"name":"App"}` {
		t.Fatalf("workspace scope: %s %s %s", names(out), out.Workspaces[0].Theme, out.Theme)
	}
	// all: replaced.
	out, _ = ApplyComposed(cur, Setup{Scope: "all", Workspaces: ws[:1]}, "a", newID)
	if names(out) != "A:n2" {
		t.Fatalf("all: %s", names(out))
	}
	// bar: the app theme changes, workspaces that followed it keep the old look.
	out, _ = ApplyComposed(cur, Setup{Scope: "bar", Theme: json.RawMessage(`{"name":"Bar"}`)}, "a", newID)
	if string(out.Theme) != `{"name":"Bar"}` || string(out.Workspaces[1].Theme) != `{"name":"App"}` {
		t.Fatalf("bar: %s %s", out.Theme, out.Workspaces[1].Theme)
	}
	// A named workspace that doesn't exist yet is added under that name; the rest stay.
	out, ok = ApplyComposed(cur, Setup{Workspaces: ws[1:]}, "Review", newID)
	if !ok || names(out) != "A:a,B:b,Review:n3" {
		t.Fatalf("new named workspace: %s", names(out))
	}
}

func TestParseSetupRepairs(t *testing.T) {
	g := guide(t)
	s, probs, err := ParseSetup("Sure!\n```json\n"+`{"summary":"hi","workspaces":[{"name":"W","layout":{"split":"row","children":["a","gone"]},
	  "panels":{"a":{"title":"A","spec":{"root":"r","elements":{"r":{"type":"Stack","props":{"gap":99},"children":["t","bad"]},"t":{"type":"Text","props":{"text":"x"}},"bad":{"type":"Nope"}}}},
	   "b":{"title":"B","spec":{"root":"m","elements":{"m":{"type":"Metric","props":{}}}}}}}]}`+"\n```", g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{`"Nope" isn't a block`, "Stack.gap must be at most 12", "Metric.label is required", "its root element was removed"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	w := s.Workspaces[0]
	if w.Layout.Panel != "a" || len(w.Panels) != 1 || len(w.Panels["a"].Spec.Elements["r"].Children) != 1 {
		t.Fatalf("repaired: %+v", w)
	}
	if _, _, err := ParseSetup("no json", g); err == nil {
		t.Error("text without JSON should fail")
	}
}

func TestMergeThemeAndElementRoundTrip(t *testing.T) {
	m := MergeTheme(json.RawMessage(`{"mode":"light","colors":{"background":"#fff","accent":"#00f"},"shape":{"radius":4}}`),
		json.RawMessage(`{"colors":{"background":"#000"},"shape":{"borderWidth":2}}`))
	c := m["colors"].(map[string]any)
	if c["accent"] != nil || c["background"] != "#000" || m["mode"] != nil || m["shape"].(map[string]any)["radius"] != 4.0 {
		t.Fatalf("merge: %v", m)
	}
	var e Element
	json.Unmarshal([]byte(`{"type":"Text","props":{"text":"x"},"repeat":{"$state":"/items"}}`), &e)
	b, _ := json.Marshal(e)
	if !strings.Contains(string(b), `"repeat":{"$state":"/items"}`) {
		t.Fatalf("unknown fields should survive: %s", b)
	}
}

func TestParseSetupChrome(t *testing.T) {
	g := guide(t)
	s, probs, err := ParseSetup(`{"workspaces":[
	  {"name":"Own","layout":"p","panels":{"p":{"title":"P","spec":{"root":"h","elements":{"h":{"type":"WorkspaceHeader","props":{"title":"Own"}}}}}}},
	  {"name":"Kept","chrome":"app","layout":"p","panels":{"p":{"title":"P","spec":{"root":"h","elements":{"h":{"type":"Rail","props":{}}}}}}},
	  {"name":"Plain","layout":"p","panels":{"p":{"title":"P","spec":{"root":"c","elements":{"c":{"type":"Chat"}}}}}},
	  {"name":"Bad","chrome":"half","layout":"p","panels":{"p":{"title":"P","spec":{"root":"c","elements":{"c":{"type":"Chat"}}}}}}]}`, g)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, w := range s.Workspaces {
		got = append(got, w.Name+":"+w.Chrome)
	}
	if strings.Join(got, ",") != "Own:none,Kept:app,Plain:,Bad:" {
		t.Fatalf("chrome: %v", got)
	}
	if !strings.Contains(strings.Join(probs, "\n"), `chrome "half" isn't app or none`) {
		t.Fatalf("problems: %v", probs)
	}
}
