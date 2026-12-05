package rux

import (
	"encoding/json"
	"strings"
	"testing"
)

// Slots must be ones the block lists and name elements that exist; elements in a slot have a parent.
func TestNextWorkspaceSlots(t *testing.T) {
	g, err := loadNextGuide()
	if err != nil || len(g.Slots["Graph"]) == 0 {
		t.Fatalf("guide.json has no slots: %v", err)
	}
	good := `[{"name":"G","sources":{"threads":{"get":"threads"}},"layout":"p","panels":{"p":{"title":"Map","spec":{"root":"g","elements":{
		"g":{"type":"Graph","props":{"nodes":{"$state":"/data/threads"}},"slots":{"node":["c"]},"on":{"itemDoubleClick":{"action":"navigate","params":{"to":"/"}}}},
		"c":{"type":"Text","props":{"text":{"$item":"title"}},"on":{"hoverStart":{"action":"setState","params":{"statePath":"/ui/h","value":true}}}}}}}}}]`
	if _, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": json.RawMessage(good)}, &g); err != nil || len(probs) > 0 {
		t.Fatalf("a good slotted workspace: %v %v", err, probs)
	}
	bad := `[{"name":"G","layout":"p","panels":{"p":{"title":"Map","spec":{"root":"g","elements":{
		"g":{"type":"Graph","props":{"nodes":[]},"slots":{"node":["ghost"],"footer":["c"]}},
		"c":{"type":"Text","props":{"text":"x"},"slots":{"item":["c"]}}}}}}}]`
	_, probs, _ := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": json.RawMessage(bad)}, &g)
	all := strings.Join(probs, "\n")
	for _, want := range []string{`slot "node" names "ghost", which isn't in elements`, `(Graph) has no slot "footer" (its slots: group, node)`, `(Text) has no slot "item" (it has no slots)`, `slot "item" names itself`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
}
