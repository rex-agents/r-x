package wsdata

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func loadPresets(t *testing.T) []Preset {
	t.Helper()
	b, err := os.ReadFile("../web/next/guide.json")
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Legacy []Preset `json:"legacy"`
	}
	if err := json.Unmarshal(b, &g); err != nil || len(g.Legacy) == 0 {
		t.Fatalf("guide.json has no legacy presets (cd web && npm run guide): %v", err)
	}
	return g.Legacy
}

// The Go expansion matches the web app's (testdata/legacy-expanded.json is what
// web/src/data/presets.ts expandLegacy makes of testdata/legacy-input.json).
func TestExpandLegacyMatchesTheWeb(t *testing.T) {
	ps := loadPresets(t)
	var in, want map[string]any
	b, _ := os.ReadFile("testdata/legacy-input.json")
	json.Unmarshal(b, &in)
	b, _ = os.ReadFile("testdata/legacy-expanded.json")
	json.Unmarshal(b, &want)
	if !ExpandLegacy(in, ps) {
		t.Fatal("nothing expanded")
	}
	// Round-trip so number types match.
	b, _ = json.Marshal(in)
	var got map[string]any
	json.Unmarshal(b, &got)
	if !reflect.DeepEqual(got, want) {
		g, _ := json.MarshalIndent(got, "", " ")
		w, _ := json.MarshalIndent(want, "", " ")
		t.Fatalf("got\n%s\nwant\n%s", g, w)
	}
	// The untouched Table stays; a second pass changes nothing.
	if ExpandLegacy(got, ps) {
		t.Fatal("expanding twice changed it again")
	}
	if !HasExpression(map[string]any{"a": []any{map[string]any{"data": map[string]any{"$item": "x"}}}}) || HasExpression(map[string]any{"a": []any{1, "$x"}}) {
		t.Fatal("HasExpression")
	}
}
