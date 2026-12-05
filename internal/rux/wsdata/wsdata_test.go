package wsdata

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The cases web/src/data/eval.test.ts runs too: the web app and the terminal must agree.
type cases struct {
	Now     time.Time      `json:"now"`
	State   map[string]any `json:"state"`
	Rows    []any          `json:"rows"`
	Sources []struct {
		Name       string          `json:"name"`
		Input      json.RawMessage `json:"input"`
		Def        Source          `json:"def"`
		Want       any             `json:"want"`
		WantFirst  string          `json:"wantFirst"`
		WantGroups [][]any         `json:"wantGroups"`
		WantRaw    json.RawMessage `json:"wantRaw"`
	} `json:"sources"`
	URLs []struct {
		Def  Source  `json:"def"`
		Want *string `json:"want"`
	} `json:"urls"`
	Polls []struct {
		Def  Source  `json:"def"`
		Want float64 `json:"want"`
	} `json:"polls"`
	Order []struct {
		Defs map[string]Source `json:"defs"`
		Want []string          `json:"want"`
	} `json:"order"`
	Functions []struct {
		Fn   string         `json:"fn"`
		Args map[string]any `json:"args"`
		Want any            `json:"want"`
	} `json:"functions"`
	Writes []struct {
		Params    map[string]any `json:"params"`
		Want      map[string]any `json:"want"`
		WantError string         `json:"wantError"`
	} `json:"writes"`
}

func load(t *testing.T) (cases, *Manifest) {
	t.Helper()
	var c cases
	b, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	g, err := os.ReadFile("../web/next/guide.json")
	if err != nil {
		t.Fatal(err)
	}
	var guide struct {
		Data *Manifest `json:"data"`
	}
	if err := json.Unmarshal(g, &guide); err != nil || guide.Data == nil {
		t.Fatalf("guide.json has no data (cd web && npm run guide): %v", err)
	}
	return c, guide.Data
}

func ids(t *testing.T, v any) []string {
	t.Helper()
	l, ok := v.([]any)
	if !ok {
		t.Fatalf("not a list: %#v", v)
	}
	out := []string{}
	for _, r := range l {
		out = append(out, r.(map[string]any)["id"].(string))
	}
	return out
}

func TestSharedCases(t *testing.T) {
	c, m := load(t)
	get := func(p string) any { return Pointer(c.State, p) }
	for _, s := range c.Sources {
		in := any(c.Rows)
		if s.Input != nil {
			json.Unmarshal(s.Input, &in)
		}
		got := Apply(in, s.Def, get)
		switch {
		case s.Want == "$rows":
			if !reflect.DeepEqual(got, any(c.Rows)) {
				t.Errorf("%s: %v", s.Name, got)
			}
		case s.Want != nil:
			var want []string
			for _, x := range s.Want.([]any) {
				want = append(want, x.(string))
			}
			if g := ids(t, got); !reflect.DeepEqual(g, want) {
				t.Errorf("%s: got %v, want %v", s.Name, g, want)
			}
		case s.WantFirst != "":
			if id, _ := got.(map[string]any)["id"].(string); id != s.WantFirst {
				t.Errorf("%s: got %v", s.Name, got)
			}
		case s.WantGroups != nil:
			var g [][]any
			for _, x := range got.([]any) {
				gm := x.(map[string]any)
				var items []any
				for _, id := range ids(t, gm["items"]) {
					items = append(items, id)
				}
				g = append(g, []any{gm["key"], gm["count"], items})
			}
			gb, _ := json.Marshal(g)
			wb, _ := json.Marshal(s.WantGroups)
			if string(gb) != string(wb) {
				t.Errorf("%s: got %s, want %s", s.Name, gb, wb)
			}
		default:
			gb, _ := json.Marshal(got)
			var w any
			json.Unmarshal(s.WantRaw, &w)
			if wb, _ := json.Marshal(w); string(gb) != string(wb) {
				t.Errorf("%s: got %s, want %s", s.Name, gb, s.WantRaw)
			}
		}
	}
	for _, u := range c.URLs {
		got, ok := m.ReadURL(u.Def, get)
		if u.Want == nil {
			if ok {
				t.Errorf("%+v: got %q, want waiting", u.Def, got)
			}
		} else if !ok || got != *u.Want {
			t.Errorf("%+v: got %q %v, want %q", u.Def, got, ok, *u.Want)
		}
	}
	for _, p := range c.Polls {
		if got := m.PollSeconds(p.Def); got != p.Want {
			t.Errorf("poll %+v: got %v, want %v", p.Def, got, p.Want)
		}
	}
	for _, o := range c.Order {
		got := Order(o.Defs)
		if !reflect.DeepEqual(got, o.Want) && !(len(got) == 0 && len(o.Want) == 0) {
			t.Errorf("order %v: got %v, want %v", o.Defs, got, o.Want)
		}
	}
	fns := Functions(func() time.Time { return c.Now })
	for _, f := range c.Functions {
		got := fns[f.Fn](f.Args)
		gb, _ := json.Marshal(got)
		wb, _ := json.Marshal(f.Want)
		if string(gb) != string(wb) {
			t.Errorf("%s %v: got %s, want %s", f.Fn, f.Args, gb, wb)
		}
	}
	for _, w := range c.Writes {
		r, err := m.WriteRequest(w.Params)
		if w.WantError != "" {
			if err == nil || err.Error() != w.WantError {
				t.Errorf("%v: got %v, want error %q", w.Params, err, w.WantError)
			}
			continue
		}
		if err != nil {
			t.Errorf("%v: %v", w.Params, err)
			continue
		}
		got := map[string]any{"method": r.Method, "url": r.URL}
		if r.Body != nil {
			got["body"] = r.Body
		}
		gb, _ := json.Marshal(got)
		wb, _ := json.Marshal(w.Want)
		if string(gb) != string(wb) {
			t.Errorf("%v: got %s, want %s", w.Params, gb, wb)
		}
	}
	// Every function the catalog names exists here.
	for _, n := range m.Functions {
		if fns[n] == nil {
			t.Errorf("function %s is in the catalog but not in Functions", n)
		}
	}
}

func TestProblemsAndRepair(t *testing.T) {
	_, m := load(t)
	two := 2000
	src := map[string]Source{
		"a":     {Get: "threads"},
		"b":     {From: "a"},
		"loop1": {From: "loop2"}, "loop2": {From: "loop1"},
		"bad":  {Get: "nope"},
		"both": {Get: "threads", From: "a"},
		"one":  {Get: "thread"},
		"big":  {Get: "threads", Limit: &two, Poll: 0.1},
		"9x":   {Get: "threads"},
	}
	probs := strings.Join(m.Problems(src, "Team"), "\n")
	for _, want := range []string{
		`source bad reads "nope", which isn't a read`,
		"source both: give exactly one of get and from",
		"source one: the read thread needs params.thread",
		"source big: poll is seconds, 1-3600",
		"source big: limit is 0-1000",
		`source name "9x"`,
		`source loop1 is from "loop2"`,
	} {
		if !strings.Contains(probs, want) {
			t.Errorf("problems lack %q:\n%s", want, probs)
		}
	}
	if strings.Contains(probs, "source a") || strings.Contains(probs, "source b ") {
		t.Errorf("a and b are fine:\n%s", probs)
	}
	var fixed []string
	out := m.Repair(map[string]Source{"a": {Get: "threads"}, "b": {From: "a"}, "c": {From: "zz"}, "d": {Get: "nope"}}, "Team", &fixed)
	if len(out) != 2 || out["a"].Get != "threads" || out["b"].From != "a" || len(fixed) != 2 {
		t.Fatalf("repair: %v %v", out, fixed)
	}
	if m.Repair(nil, "Team", &fixed) != nil {
		t.Fatal("no sources: nil")
	}
}

func TestCheckRefs(t *testing.T) {
	_, m := load(t)
	var spec any
	json.Unmarshal([]byte(`{"root":"l","elements":{
		"l":{"type":"Stack","props":{"gap":{"$state":"/data/gap"}},"repeat":{"statePath":"/data/busy"},"children":["r"]},
		"r":{"type":"Text","props":{"text":{"$template":"${title} ${/sources/other/status}"}},
		     "on":{"press":[{"action":"api","params":{"call":"interrupt"}},{"action":"api","params":{"call":"dropTables"}}]}}}}`), &spec)
	got := m.CheckRefs("Team", spec, map[string]Source{"busy": {Get: "threads"}})
	want := []string{
		`Team: api call "dropTables" isn't a write rux allows`,
		`Team: reads /data/gap, but the workspace has no source "gap" (add it to "sources")`,
		`Team: reads /sources/other, but the workspace has no source "other" (add it to "sources")`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}
