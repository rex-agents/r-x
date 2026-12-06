package rux

import (
	"encoding/json"
	"strings"
	"testing"
)

func recapGuide(t *testing.T) *nextGuideFile {
	t.Helper()
	g := realGuide(t)
	if g.Schemas["ThreadRecap"] == nil {
		t.Fatal("guide.json has no ThreadRecap schema: rebuild the web app (make web)")
	}
	return g
}

// A daily brief: ThreadRecap in a SplitView sidebar beside Chat and ThreadInfo.
const goodRecap = `{
  "split": {"type":"SplitView","props":{"id":"today","label":"Daily brief"},"children":["side","main","info"]},
  "side": {"type":"SplitPane","props":{"title":"Today","width":340},"children":["recap"]},
  "recap": {"type":"ThreadRecap","props":{"days":3,"project":"r-x","showFinished":false}},
  "main": {"type":"SplitPane","props":{"title":"Conversation"},"children":["chat"]},
  "chat": {"type":"Chat","props":{}},
  "info": {"type":"SplitPane","props":{"title":"Details"},"children":["ti"]},
  "ti": {"type":"ThreadInfo","props":{}}
}`

func TestNextValidateAcceptsThreadRecap(t *testing.T) {
	g := recapGuide(t)
	for name, els := range map[string]string{
		"full":     goodRecap,
		"defaults": `{"recap":{"type":"ThreadRecap","props":{}}}`,
		"bound":    `{"recap":{"type":"ThreadRecap","props":{"project":{"$state":"/filter/project"}}}}`,
	} {
		root := "split"
		if name != "full" {
			root = "recap"
		}
		_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace(root, els)}, g)
		if err != nil || len(probs) > 0 {
			t.Errorf("%s: a good ThreadRecap was refused: %v\n%s", name, err, strings.Join(probs, "\n"))
		}
	}
}

func TestNextValidateReportsBadThreadRecap(t *testing.T) {
	g := recapGuide(t)
	bad := `{
	  "root": {"type":"Stack","props":{},"children":["a","b","c","d","e"]},
	  "a": {"type":"ThreadRecap","props":{"days":0,"showFinished":"yes"}},
	  "b": {"type":"ThreadRecap","props":{"days":30}},
	  "c": {"type":"ThreadRecap","props":{"days":1.5,"project":""}},
	  "d": {"type":"ThreadRecap","props":{"rows":[{"title":"hand-written"}]}},
	  "e": {"type":"ThreadRecap","props":{},"children":["row"]},
	  "row": {"type":"ListRow","props":{"title":"Stale"}}
	}`
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("root", bad)}, g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{
		`ThreadRecap.days must be at least 1 (got 0)`,
		`ThreadRecap.showFinished must be a boolean, not a string`,
		`ThreadRecap.days must be at most 14 (got 30)`,
		`ThreadRecap.days must be a whole number`,
		`ThreadRecap.project must have at least 1 characters`,
		`ThreadRecap has no "rows" (it takes days, project, showFinished)`,
		`ThreadRecap "e" takes no children`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
}

// The guide the composer and the lead read names ThreadRecap for daily briefs.
func TestNextGuideTeachesThreadRecap(t *testing.T) {
	g := recapGuide(t)
	if !strings.Contains(g.Guide, "- ThreadRecap { days?: integer") || !strings.Contains(g.Guide, "use the live ThreadRecap block, never hand-written ListRows") {
		t.Error("guide.json doesn't teach ThreadRecap; rebuild the web app (make web)")
	}
}
