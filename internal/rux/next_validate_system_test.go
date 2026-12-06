package rux

import (
	"strings"
	"testing"
)

const goodSystem = `{
  "root": {"type":"Stack","props":{},"children":["bd","note","toast","help","ps","chip","cur","form"]},
  "bd": {"type":"Backdrop","props":{"kind":"orbit","tone":"agent","glyphs":["MS","TM","C"]}},
  "note": {"type":"Notification","props":{"title":"Changelog draft is ready for review."}},
  "toast": {"type":"Notification","props":{"variant":"toast","from":"lead","when":"just now","title":"SplitView passed at all four breakpoints.","status":"done",
    "actions":[{"label":"open","key":"o","action":{"action":"selectThread","params":{"id":"t1"}}},{"label":"dismiss"}]}},
  "help": {"type":"Help","props":{"groups":[{"title":"global","keys":[{"keys":"ctrl+k","label":"palette"}]}]}},
  "ps": {"type":"PresenceStack","props":{"state":"working","helpers":["impl-claude","critic"],"you":"C"}},
  "chip": {"type":"SourceChip","props":{"kind":"folder","label":"~/Developer/r-x","health":"ok"}},
  "cur": {"type":"AgentCursor","props":{"kind":"helper","label":"researcher"}},
  "form": {"type":"Form","props":{"title":"New thread","fields":[
    {"label":"Model","kind":"segmented","bind":"/new/model","options":[{"value":"opus"},{"value":"sonnet"},{"value":"codex"}]},
    {"label":"Guest","kind":"select","bind":"/new/guest","options":[{"value":"small","detail":"2 CPU · jarvis"},{"value":"medium"}]},
    {"label":"Race","kind":"toggle","bind":"/new/race","detail":"2 sub-agents + critic"},
    {"label":"Branch","kind":"readonly","value":"feat/tv-sidebar-rows"}],
    "submit":{"label":"Start thread"},"cancel":"Cancel"}}
}`

func TestSystemStructureChecks(t *testing.T) {
	if probs := checkSystemBlocks("W/p", signalEls(t, goodSystem)); len(probs) > 0 {
		t.Fatalf("good system blocks were refused:\n%s", strings.Join(probs, "\n"))
	}
	bad := `{
	  "bd": {"type":"Backdrop","props":{"glyphs":["ABC",""]},"children":["x"]},
	  "note": {"type":"Notification","props":{"title":"T","actions":[{"label":"a","key":"1"},{"label":"b","key":"ok"},{"label":"c","key":"o"},{"label":"d","key":"O"}]}},
	  "form": {"type":"Form","props":{"fields":[
	    {"label":"Model","kind":"segmented","options":[{"value":"opus"}]},
	    {"label":"Branch","kind":"readonly"},
	    {"label":"Race","kind":"toggle","options":[{"value":"x"}],"bind":"new/race"},
	    {"label":"A","kind":"text","bind":"/a"},{"label":"B","kind":"text","bind":"/a"}]}},
	  "empty": {"type":"Form","props":{"fields":[]}},
	  "x": {"type":"Text","props":{"text":"x"}}
	}`
	all := strings.Join(checkSystemBlocks("W/p", signalEls(t, bad)), "\n")
	for _, want := range []string{
		`Backdrop "bd" takes no children`,
		`Backdrop "bd": glyphs[0] "ABC" should be one or two letters`,
		`Backdrop "bd": glyphs[1] "" should be one or two letters`,
		`Notification "note": actions[0].key "1" is a digit`,
		`Notification "note": actions[1].key "ok" should be one character`,
		`Notification "note": two actions use the key "O"`,
		`Form "form": fields[0] ("Model") is a segmented; give it at least 2 options`,
		`Form "form": fields[1] ("Branch") is read-only; give the value it shows`,
		`Form "form": fields[2] ("Race") is a toggle; it takes no options`,
		`Form "form": fields[2] ("Race") binds "new/race"; a bind is a state path`,
		`Form "form": two fields bind "/a"`,
		`Form "empty" has no fields`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
}
