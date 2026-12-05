package rux

import (
	"encoding/json"
	"strings"
	"testing"
)

// signalGuide is the built guide, or a skip when it predates the signal blocks (make web).
func signalGuide(t *testing.T) *nextGuideFile {
	t.Helper()
	g := realGuide(t)
	if g.Schemas["Decision"] == nil {
		t.Skip("guide.json has no Decision schema yet: rebuild the web app (make web)")
	}
	return g
}

func signalEls(t *testing.T, js string) map[string]specElement {
	t.Helper()
	var els map[string]specElement
	if err := json.Unmarshal([]byte(js), &els); err != nil {
		t.Fatal(err)
	}
	return els
}

const goodSignals = `{
  "root": {"type":"Stack","props":{},"children":["live","next","static","badge","live-badge","mark","sub"]},
  "live": {"type":"Decision","props":{}},
  "next": {"type":"Decision","props":{"thread":"next"}},
  "static": {"type":"Decision","props":{"question":"Trust the new signing certificate?","source":"rox-macos manager","age":"3d",
    "options":[{"label":"Trust and ship build 412","detail":"opens a PR","action":{"action":"askAgent","params":{"prompt":"ship 412"}}},{"label":"Show the diff"}],
    "declineLabel":"Not now"},"on":{"decline":{"action":"setState","params":{"path":"/later","value":true}}}},
  "badge": {"type":"StatusBadge","props":{"status":"waiting"}},
  "live-badge": {"type":"StatusBadge","props":{"thread":"selected","compact":true}},
  "mark": {"type":"AgentMark","props":{"level":"manager","label":"rox-macos"}},
  "sub": {"type":"AgentMark","props":{"level":"subagent","status":"working","label":"impl-codex","detail":"racing"}}
}`

func TestSignalStructureChecks(t *testing.T) {
	if probs := checkSignalBlocks("W/p", signalEls(t, goodSignals)); len(probs) > 0 {
		t.Fatalf("good signals were refused:\n%s", strings.Join(probs, "\n"))
	}
	bad := `{
	  "both": {"type":"Decision","props":{"question":"Q?","thread":"t1","options":[{"label":"A"}]}},
	  "noopts": {"type":"Decision","props":{"question":"Q?"}},
	  "noq": {"type":"Decision","props":{"options":[{"label":"A"}]}},
	  "merge": {"type":"Decision","props":{"question":"Done?","options":[{"label":"Merge the PR"},{"label":"Wait","detail":"then merging"}]}},
	  "kids": {"type":"Decision","props":{},"children":["x"]},
	  "empty": {"type":"StatusBadge","props":{}},
	  "nomark": {"type":"AgentMark","props":{}},
	  "leadst": {"type":"AgentMark","props":{"level":"lead","status":"working"}},
	  "x": {"type":"Text","props":{"text":"x"}}
	}`
	all := strings.Join(checkSignalBlocks("W/p", signalEls(t, bad)), "\n")
	for _, want := range []string{
		`Decision "both" has both a question and a thread`,
		`Decision "noopts" has a question but no options`,
		`Decision "noq" has options but no question`,
		`Decision "merge": options[0] offers a merge; nothing merges from a decision`,
		`Decision "merge": options[1] offers a merge`,
		`Decision "kids" takes no children`,
		`StatusBadge "empty" needs a status or a thread`,
		`AgentMark "nomark" needs a level or a thread`,
		`AgentMark "leadst": status is for thread and subagent marks`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
	// Variants: a permission is static with only a tool (its question and answers have defaults);
	// tool, args and risk belong to permissions.
	good := `{
	  "perm": {"type":"Decision","props":{"variant":"permission","source":"home-lab manager","tool":"proxmox.node.reboot","args":[{"name":"node","value":"pve-2"}],"risk":"Restarts a machine."}},
	  "livePerm": {"type":"Decision","props":{"variant":"permission","thread":"t1"}},
	  "row": {"type":"Decision","props":{"variant":"row","thread":"next"}},
	  "inline": {"type":"Decision","props":{"variant":"inline","question":"Q?","options":[{"label":"A"}]}}
	}`
	if probs := checkSignalBlocks("W/p", signalEls(t, good)); len(probs) > 0 {
		t.Errorf("good variants were refused:\n%s", strings.Join(probs, "\n"))
	}
	badVariants := `{
	  "cardTool": {"type":"Decision","props":{"question":"Q?","options":[{"label":"A"}],"tool":"x.y","risk":"r"}},
	  "noTool": {"type":"Decision","props":{"variant":"permission","question":"Q?","options":[{"label":"A"}],"args":[{"name":"a","value":"b"}]}},
	  "permBoth": {"type":"Decision","props":{"variant":"permission","tool":"x.y","thread":"t1"}}
	}`
	all = strings.Join(checkSignalBlocks("W/p", signalEls(t, badVariants)), "\n")
	for _, want := range []string{
		`Decision "cardTool": tool is for variant "permission"`,
		`Decision "cardTool": risk is for variant "permission"`,
		`Decision "noTool": a permission with args or risk needs the tool`,
		`Decision "permBoth" has both a question and a thread`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
	// "Emerge" isn't a merge.
	if probs := checkSignalBlocks("W/p", signalEls(t, `{"d":{"type":"Decision","props":{"question":"Q","options":[{"label":"Let it emerge"}]}}}`)); len(probs) > 0 {
		t.Errorf("emerge: %v", probs)
	}
}

func TestNextValidateSignals(t *testing.T) {
	g := signalGuide(t)
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("root", goodSignals)}, g)
	if err != nil || len(probs) > 0 {
		t.Fatalf("good signals were refused: %v\n%s", err, strings.Join(probs, "\n"))
	}
	bad := `{
	  "root": {"type":"Stack","props":{},"children":["a","b","c"]},
	  "a": {"type":"StatusBadge","props":{"status":"blocked"}},
	  "b": {"type":"AgentMark","props":{"level":"boss"}},
	  "c": {"type":"Decision","props":{"question":"Ten?","options":[{"label":"1"},{"label":"2"},{"label":"3"},{"label":"4"},{"label":"5"},{"label":"6"},{"label":"7"},{"label":"8"},{"label":"9"},{"label":"10"}]}}
	}`
	_, probs, err = mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("root", bad)}, g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{`StatusBadge.status`, `AgentMark.level`, `Decision.options`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing a problem with %s in:\n%s", want, all)
		}
	}
}
