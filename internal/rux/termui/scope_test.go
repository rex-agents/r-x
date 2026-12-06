package termui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// A workspace designed over its own data: rows repeat over /data, read their item, format with
// $computed, nest a second repeat over a group's items, and fire actions with the item's values.
func TestRepeatOverData(t *testing.T) {
	d := wsspec.Doc{}
	if err := json.Unmarshal([]byte(`{"workspaces":[{"name":"W","sources":{"busy":{"get":"threads"}},"layout":"p","panels":{"p":{"title":"P","spec":{"root":"s","elements":{
	  "s":{"type":"Stack","children":["h","list","groups","none"]},
	  "h":{"type":"Heading","props":{"text":{"$template":"Busy · ${/data/n}"}}},
	  "list":{"type":"Stack","repeat":{"statePath":"/data/busy","key":"id"},"children":["row"]},
	  "row":{"type":"Button","props":{"label":{"$template":"${title} (${project}) #${id}"}},
	         "on":{"press":{"action":"api","params":{"call":"interrupt","thread":{"$item":"id"},"at":{"$index":true}}}}},
	  "groups":{"type":"Stack","repeat":{"statePath":"/data/byProject"},"children":["g"]},
	  "g":{"type":"Stack","children":["gh","gitems"]},
	  "gh":{"type":"Text","props":{"text":{"$template":"${key}: ${count}"}}},
	  "gitems":{"type":"Stack","repeat":{"statePath":{"$item":"items"}},"children":["gi"]},
	  "gi":{"type":"Text","props":{"text":{"$computed":"upper","args":{"value":{"$item":"title"}}}},"visible":{"$item":"status","neq":"done"}},
	  "none":{"type":"Text","props":{"text":"nothing"},"visible":{"$state":"/data/n","eq":0}}}}}}}]}`), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Workspaces[0].Sources) != 1 || d.Workspaces[0].Sources["busy"].Get != "threads" {
		t.Fatalf("sources decode: %+v", d.Workspaces[0].Sources)
	}
	c := NewCtx(fixtureData(), nil)
	var busy, groups any
	json.Unmarshal([]byte(`[{"id":"t1","title":"Alpha","project":"r-x"},{"id":"t2","title":"Beta","project":"docs"}]`), &busy)
	json.Unmarshal([]byte(`[{"key":"r-x","count":1,"items":[{"title":"one","status":"working"},{"title":"gone","status":"done"}]},{"key":"docs","count":2,"items":[{"title":"two","status":"idle"}]}]`), &groups)
	c.State.Set("/data/busy", busy)
	c.State.Set("/data/byProject", groups)
	c.State.Set("/data/n", 2.0)
	out := frame(t, c, d, 0, 70, 20)
	for _, want := range []string{"Busy · 2", "Alpha (r-x) #t1", "Beta (docs) #t2", "r-x: 1", "ONE", "docs: 2", "TWO"} {
		if !strings.Contains(out, want) {
			t.Fatalf("lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "GONE") || strings.Contains(out, "nothing") {
		t.Fatalf("visible conditions read the item and state:\n%s", out)
	}
	// Each copy is its own focusable element; pressing the second fires with its item.
	c.MoveFocus(1)
	if !strings.HasSuffix(c.Focus, "row#1") {
		t.Fatalf("focus %q, focusables %v", c.Focus, c.Focusables())
	}
	_, acts := c.Key("enter")
	if len(acts) != 1 || acts[0].Name != "api" || acts[0].Params["thread"] != "t2" || acts[0].Params["at"] != 1.0 || acts[0].Params["call"] != "interrupt" {
		t.Fatalf("press: %+v", acts)
	}
	// Fewer rows: the copies go.
	c.State.Set("/data/busy", []any{})
	c.State.Set("/data/n", 0.0)
	out = frame(t, c, d, 0, 70, 20)
	if strings.Contains(out, "Alpha") || !strings.Contains(out, "nothing") {
		t.Fatalf("empty:\n%s", out)
	}
}

func TestComputedUsesTheDataClock(t *testing.T) {
	c := NewCtx(fixtureData(), nil)
	now := c.Data.Now()
	got := c.resolve(map[string]any{"$computed": "ago", "args": map[string]any{"value": now.Add(-5 * time.Minute).Format(time.RFC3339)}}, nil)
	if got != "5m ago" {
		t.Fatalf("ago: %v", got)
	}
	if c.resolve(map[string]any{"$computed": "nope"}, nil) != nil {
		t.Fatal("an unknown function is nil")
	}
	if c.resolve(map[string]any{"$item": "x"}, nil) != nil {
		t.Fatal("$item outside a repeat is nil")
	}
}
