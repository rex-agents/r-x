package rux

import (
	"encoding/json"
	"strings"
	"testing"
)

// goodNav is the homescreen's navigation composed from the nav blocks: a sidebar with a rail,
// pins, sections and lists, and a content pane framed by a header, tabs and a status bar.
const goodNav = `{
  "root": {"type":"SplitView","props":{"id":"team"},"children":["side","main"]},
  "side": {"type":"SplitPane","props":{"width":318,"collapsible":false},"children":["sb"]},
  "sb": {"type":"Sidebar","props":{"title":"Team","variant":"compact","search":"Search","actions":[{"icon":"pencil","label":"New thread","action":{"action":"navigate","params":{"to":"/new"}}}],"rail":{"source":"workspaces","canAdd":true}},"children":["pins","lead","projects","threads"]},
  "pins": {"type":"PinnedStrip","props":{}},
  "lead": {"type":"SidebarSection","props":{"source":"lead"}},
  "projects": {"type":"SidebarSection","props":{"title":"Projects","source":"projects","badge":"count"}},
  "threads": {"type":"SidebarSection","props":{"title":"Threads"},"children":["tl"]},
  "tl": {"type":"ThreadList","props":{"variant":"dense","nest":false,"project":{"$state":"/selection/project"}}},
  "main": {"type":"SplitPane","props":{},"children":["frame"]},
  "frame": {"type":"Stack","props":{"gap":0},"children":["hdr","tabs","bar"]},
  "hdr": {"type":"WorkspaceHeader","props":{"switcher":"projects","branch":"selected","presence":true,"you":"C","actions":[{"label":"Run","icon":"arrowRight","variant":"primary"}]}},
  "tabs": {"type":"TabStrip","props":{"tabs":[{"label":"SplitView.tsx","agent":true},{"label":"panes.tsx","dirty":true}],"value":{"$bindState":"/ui/tab"}},"children":["tree","path"]},
  "tree": {"type":"TreeList","props":{"items":[{"label":"r-x","glyph":"rx","children":[{"label":"Architecture","active":true},{"label":"tokens.ts","marker":"M"}]}],"variant":"sans"}},
  "path": {"type":"AgentPath","props":{"align":"center"}},
  "bar": {"type":"StatusBar","props":{"right":[{"kind":"text","label":"Ln 19, Col 61"}]}}
}`

const goodNavExtras = `{
  "root": {"type":"Stack","props":{},"children":["rail","opts","multi","files","rich","old","static-path","wiki"]},
  "rail": {"type":"Rail","props":{"variant":"icons","lead":true,"items":[{"label":"Files","icon":"folder","active":true},{"label":"Search","icon":"search"}]}},
  "opts": {"type":"OptionList","props":{"source":"workspaces","title":"Workspaces","hints":true,"create":"New workspace…","query":"me"}},
  "multi": {"type":"OptionList","props":{"items":[{"id":"vm-1","label":"vm-1","detail":"4 cpu"}],"multi":true,"value":["vm-1"]}},
  "files": {"type":"FileExplorer","props":{"group":"project","filter":false}},
  "rich": {"type":"ThreadList","props":{"variant":"rich","nest":true,"preview":true}},
  "old": {"type":"ThreadList","props":{"filter":"active","compact":true,"title":"Threads"}},
  "static-path": {"type":"AgentPath","props":{"path":[{"level":"lead","label":"Lead"},{"level":"manager","label":"r-x"},{"level":"thread","label":"SplitView","status":"working"}]}},
  "wiki": {"type":"WorkspaceHeader","props":{"variant":"wordmark","title":"Wiki","search":{"placeholder":"Search docs, or ask your agent","shortcut":"⌘K"}}}
}`

func navEls(t *testing.T, js string) map[string]specElement {
	t.Helper()
	var els map[string]specElement
	if err := json.Unmarshal([]byte(js), &els); err != nil {
		t.Fatal(err)
	}
	return els
}

// goodNavSlots puts a Sidebar in a content pane's header slot: a slot isn't the pane's column, so
// the sidebar-pane rule doesn't apply to it.
const goodNavSlots = `{
  "root": {"type":"SplitView","props":{"id":"s"},"children":["side","main"]},
  "side": {"type":"SplitPane","props":{"collapsible":false},"children":["sb"]},
  "sb": {"type":"Sidebar","props":{},"slots":{"header":["t"]},"children":["sec"]},
  "sec": {"type":"SidebarSection","props":{"source":"projects"},"slots":{"item":["row"]}},
  "row": {"type":"Text","props":{"text":{"$item":"label"}}},
  "t": {"type":"Text","props":{"text":"Mine"}},
  "main": {"type":"SplitPane","props":{"title":"Main"},"slots":{"header":["mini"]},"children":["x"]},
  "mini": {"type":"Sidebar","props":{}},
  "x": {"type":"Text","props":{"text":"x"}}
}`

func TestNavStructureChecks(t *testing.T) {
	for _, good := range []string{goodNav, goodNavExtras, goodNavSlots} {
		if probs := checkNavBlocks("W/p", navEls(t, good)); len(probs) > 0 {
			t.Fatalf("good nav was refused:\n%s", strings.Join(probs, "\n"))
		}
	}
	bad := `{
	  "split": {"type":"SplitView","props":{},"children":["side","main","insp"]},
	  "side": {"type":"SplitPane","props":{"title":"Team"},"children":["sb"]},
	  "sb": {"type":"Sidebar","props":{"rail":{"source":"projects","items":[{"label":"x"}]}}},
	  "main": {"type":"SplitPane","props":{},"children":["sb2"]},
	  "sb2": {"type":"Sidebar","props":{}},
	  "insp": {"type":"SplitPane","props":{"role":"inspector"},"children":[]},
	  "hdr": {"type":"WorkspaceHeader","props":{"variant":"wordmark","switcher":"projects"},"children":["x"]},
	  "hdr2": {"type":"WorkspaceHeader","props":{"subtitle":"main","branch":"selected"}},
	  "rail": {"type":"Rail","props":{"source":"workspaces","items":[{"label":"a"}]}},
	  "sec": {"type":"SidebarSection","props":{}},
	  "pins": {"type":"PinnedStrip","props":{"items":[{"kind":"lead","name":"Lead"},{"kind":"lead","name":"Lead 2"}]}},
	  "tabs": {"type":"TabStrip","props":{"tabs":[{"label":"a"},{"label":"a"}]},"children":["x"]},
	  "path": {"type":"AgentPath","props":{"thread":"selected","path":[{"level":"lead","label":"Lead"}]}},
	  "tl": {"type":"ThreadList","props":{"compact":true,"variant":"rich"}},
	  "notes": {"type":"TreeList","props":{"source":"notes"}},
	  "tree": {"type":"TreeList","props":{"thread":"t1","items":[{"label":"a"}]}},
	  "none": {"type":"OptionList","props":{}},
	  "one": {"type":"OptionList","props":{"items":[{"id":"a","label":"A"}],"value":["a"]}},
	  "x": {"type":"Text","props":{"text":"x"}}
	}`
	all := strings.Join(checkNavBlocks("W/p", navEls(t, bad)), "\n")
	for _, want := range []string{
		`Sidebar "sb": its rail has both a source and items`,
		`Sidebar "sb": its SplitPane "side" has a title too`,
		`Sidebar "sb2" is in a SplitView's content pane`,
		`WorkspaceHeader "hdr" takes no children`,
		`WorkspaceHeader "hdr" is a wordmark with no title`,
		`WorkspaceHeader "hdr": a wordmark has no project switcher`,
		`WorkspaceHeader "hdr2" has both a subtitle and branch`,
		`Rail "rail" has both a source and items`,
		`SidebarSection "sec" is empty`,
		`PinnedStrip "pins" pins the lead 2 times`,
		`TabStrip "tabs" has 2 tabs but 1 children`,
		`TabStrip "tabs" has two tabs with the id "a"`,
		`AgentPath "path" has both a thread and a path`,
		`ThreadList "tl": compact is the older spelling of variant dense`,
		`TreeList "notes": source notes isn't connected yet`,
		`TreeList "tree" has items and a thread`,
		`OptionList "none" has nothing to pick`,
		`OptionList "one" has a list as its value but isn't multi`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
}

func TestNextValidateNav(t *testing.T) {
	g := realGuide(t)
	if g.Schemas["Sidebar"] == nil {
		t.Skip("guide.json has no nav blocks yet: rebuild the web app (make web)")
	}
	for _, good := range []string{goodNav, goodNavExtras} {
		_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("root", good)}, g)
		if err != nil || len(probs) > 0 {
			t.Fatalf("good nav was refused: %v\n%s", err, strings.Join(probs, "\n"))
		}
	}
	bad := `{
	  "root": {"type":"Stack","props":{},"children":["a","b","c","d"]},
	  "a": {"type":"ThreadList","props":{"variant":"tiles"}},
	  "b": {"type":"Rail","props":{"variant":"wide"}},
	  "c": {"type":"TreeList","props":{"items":[{"label":"x","marker":"Q"}]}},
	  "d": {"type":"Button","props":{"label":"Go","shape":"blob"}}
	}`
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("root", bad)}, g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{`ThreadList.variant`, `Rail.variant`, `TreeList.items`, `Button.shape`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing a problem with %s in:\n%s", want, all)
		}
	}
	// Old documents stay valid: a ThreadList with compact and a FileExplorer with only a thread.
	old := `{"root":{"type":"Stack","props":{},"children":["l","f","b"]},"l":{"type":"ThreadList","props":{"filter":"active","compact":true}},"f":{"type":"FileExplorer","props":{"thread":"t1"}},"b":{"type":"Button","props":{"label":"Go","variant":"primary"}}}`
	if _, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("root", old)}, g); err != nil || len(probs) > 0 {
		t.Fatalf("an old document was refused: %v\n%s", err, strings.Join(probs, "\n"))
	}
}
