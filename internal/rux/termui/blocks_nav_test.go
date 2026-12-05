package termui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// navData is the fixture of web/src/blocks/navModel.test.ts (navThreads there), so the twins
// agree on which rows a list shows; it lists the homescreen's workspaces for the rail.
type navData struct{ fakeData }

func (navData) Projects() []Project {
	return []Project{{ID: "p-rx", Name: "r-x"}, {ID: "p-rm", Name: "rox-macos"}, {ID: "p-cm", Name: "chrisdmacrae.com"}}
}
func (navData) WorkspaceNames() ([]string, string) {
	return []string{"Messages", "Team", "Code", "Wiki"}, "Team"
}

func navFixture() navData {
	at := func(m int) string { return now.Add(-time.Duration(m) * time.Minute).Format(time.RFC3339) }
	return navData{fakeData{threads: []authapi.ThreadSummary{
		{ID: "lead", Kind: "lead", Title: "Lead", Status: "idle", Updated: at(1)},
		{ID: "mgr-rx", Kind: "manager", Project: "p-rx", Title: "r-x manager", Status: "idle", Updated: at(40)},
		{ID: "mgr-rm", Kind: "manager", Project: "p-rm", Title: "rox-macos manager", Status: "idle", Updated: at(30), Decision: &authapi.Decision{Question: "Trust it?"}},
		{ID: "split", Title: "SplitView component", Project: "p-rx", Parent: "mgr-rx", Branch: "feat/splitview", Cost: 0.31, Status: "working", Updated: at(2), Last: "Testing 66pt rows."},
		{ID: "tui", Title: "tui-next", Project: "p-rx", Parent: "mgr-rx", Branch: "tui-next", Status: "working", Updated: at(50), Step: "racing"},
		{ID: "impl-a", Title: "impl-claude", Name: "impl-claude", Project: "p-rx", Parent: "tui", Guest: "vm-4", Status: "working", Updated: at(51)},
		{ID: "impl-b", Title: "impl-codex", Name: "impl-codex", Project: "p-rx", Parent: "tui", Guest: "vm-5", Status: "working", Updated: at(52)},
		{ID: "docs", Title: "Rebuild the docs site", Project: "p-cm", Parent: "mgr-cm", Status: "failed", Guest: "vm-7", Updated: at(70)},
		{ID: "old", Title: "HIG audit", Project: "p-rx", Status: "idle", Archived: true, Updated: at(900)},
	}}}
}

func TestListRowsMatchTheWeb(t *testing.T) {
	c := NewCtx(navFixture(), nil)
	var got []string
	for _, r := range c.listRows(map[string]any{"variant": "rich"}) {
		got = append(got, strings.Repeat("  ", r.depth)+r.id+" | "+r.meta)
	}
	want := []string{
		"split | r-x · feat/splitview · $0.31", "mgr-rm | rox-macos", "tui | r-x · task · 2 sub-agents",
		"  impl-a | sub-agent · guest vm-4", "  impl-b | sub-agent · guest vm-5", "docs | chrisdmacrae.com · guest vm-7",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if ids := rowIDs(c.listRows(map[string]any{"variant": "flat"})); ids != "split mgr-rm tui docs" {
		t.Errorf("flat leaves sub-agents out: %s", ids)
	}
	c.State.Set("/nav/query", "codex")
	if ids := rowIDs(c.listRows(map[string]any{"variant": "rich"})); ids != "tui impl-b" {
		t.Errorf("a sub-agent match keeps its task: %s", ids)
	}
	if glyphOf("rox-macos") != "rm" || glyphOf("r-x") != "rx" || workspaceGlyph("Messages") != "MS" || workspaceGlyph("Living Room") != "LR" {
		t.Error("glyphs differ from the web's")
	}
}

func rowIDs(rs []listRow) string {
	var ids []string
	for _, r := range rs {
		ids = append(ids, r.id)
	}
	return strings.Join(ids, " ")
}

// navDoc is Team and Code composed from the nav blocks (the homescreen's sidebars and frames).
const navDoc = `{"workspaces":[
 {"name":"Team","layout":"p","panels":{"p":{"title":"Team","spec":{"root":"split","elements":{
  "split":{"type":"SplitView","props":{"id":"team"},"children":["side","main"]},
  "side":{"type":"SplitPane","props":{"width":318,"collapsible":false},"children":["sb"]},
  "sb":{"type":"Sidebar","props":{"title":"Team","variant":"compact","search":"Search","rail":{"source":"workspaces"}},"children":["pins","lead","projects","threads"]},
  "pins":{"type":"PinnedStrip","props":{}},
  "lead":{"type":"SidebarSection","props":{"source":"lead"}},
  "projects":{"type":"SidebarSection","props":{"title":"Projects","source":"projects"}},
  "threads":{"type":"SidebarSection","props":{"title":"Threads"},"children":["tl"]},
  "tl":{"type":"ThreadList","props":{"variant":"dense","nest":false}},
  "main":{"type":"SplitPane","props":{},"children":["frame"]},
  "frame":{"type":"Stack","props":{"gap":0},"children":["path","rich"]},
  "path":{"type":"AgentPath","props":{}},
  "rich":{"type":"ThreadList","props":{"variant":"rich"}}}}}}},
 {"name":"Code","layout":"p","panels":{"p":{"title":"Code","spec":{"root":"frame","elements":{
  "frame":{"type":"Stack","props":{"gap":0},"children":["hdr","split","bar"]},
  "hdr":{"type":"WorkspaceHeader","props":{"switcher":"projects","branch":"selected","presence":true,"you":"C","actions":[{"label":"Run"}]}},
  "split":{"type":"SplitView","props":{"id":"code"},"children":["files","mid","cards"]},
  "files":{"type":"SplitPane","props":{"width":230},"children":["tree"]},
  "tree":{"type":"TreeList","props":{"title":"Explorer","items":[{"label":"r-x","glyph":"rx","children":[{"label":"packages","children":[{"label":"SplitView.tsx","status":"working","active":true},{"label":"panes.tsx","marker":"M"}]},{"label":"README.md"}]}]}},
  "mid":{"type":"SplitPane","props":{},"children":["tabs"]},
  "tabs":{"type":"TabStrip","props":{"tabs":[{"label":"SplitView.tsx","agent":true},{"label":"panes.tsx","dirty":true},{"label":"code.workspace"}]},"children":["opts","t2","t3"]},
  "opts":{"type":"OptionList","props":{"title":"Open which workspace?","hints":true,"items":[{"id":"ms","label":"Messages","detail":"threads and projects"},{"id":"cd","label":"Code","detail":"r-x in an editor"},{"id":"wk","label":"Wiki","detail":"docs folders"}],"value":"cd","create":"New workspace"}},
  "t2":{"type":"Text","props":{"text":"panes"}},
  "t3":{"type":"Text","props":{"text":"workspace"}},
  "cards":{"type":"SplitPane","props":{"width":300},"children":["cl"]},
  "cl":{"type":"ThreadList","props":{"variant":"cards","project":"p-rx","nest":false}},
  "bar":{"type":"StatusBar","props":{"right":[{"kind":"text","label":"Ln 19, Col 61"},{"kind":"text","label":"TSX"}]}}}}}}}
]}`

func TestNavBlocksGolden(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	var d wsspec.Doc
	if err := json.Unmarshal([]byte(navDoc), &d); err != nil {
		t.Fatal(err)
	}
	for _, sz := range []struct {
		name string
		w, h int
	}{{"160x40", 160, 40}, {"80x24", 80, 24}} {
		c := NewCtx(navFixture(), nil)
		c.State.Set("/selection/thread", "impl-a")
		team := frame(t, c, d, 0, sz.w, sz.h)
		code := frame(t, c, d, 1, sz.w, sz.h)
		golden(t, "nav-team-"+sz.name, team)
		golden(t, "nav-code-"+sz.name, code)
		if sz.w == 160 {
			for _, want := range []string{"1 MS Messages", "2 TM Team", "◉ Lead", "all context", "PROJECTS", "◆ rx r-x", "THREADS",
				"◉ lead ◆ r-x › ● tui-next › ◦ impl-claude", "r-x · task · 2 sub-agents", "sub-agent · guest vm-4"} {
				if !strings.Contains(team, want) {
					t.Errorf("team %s: missing %q", sz.name, want)
				}
			}
			for _, want := range []string{"◆ rx r-x ▾", "tui-next", "[ Run ]", "EXPLORER", "SplitView.tsx", "M", "1 SplitView.tsx", "› Code", "+ New workspace", "Ln 19, Col 61", "╭"} {
				if !strings.Contains(code, want) {
					t.Errorf("code %s: missing %q", sz.name, want)
				}
			}
		}
	}
}

func TestNavBlockKeys(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	var d wsspec.Doc
	json.Unmarshal([]byte(navDoc), &d)
	c := NewCtx(navFixture(), nil)
	frame(t, c, d, 1, 160, 40)
	// The TabStrip switches tabs with ←/→ and shows that tab's child.
	c.Focus = "p/tabs"
	if ok, _ := c.Key("right"); !ok {
		t.Fatal("right should switch tabs")
	}
	if out := frame(t, c, d, 1, 160, 40); !strings.Contains(out, "panes") || strings.Contains(out, "Open which workspace?") {
		t.Fatalf("tab 2:\n%s", out)
	}
	c.Key("left")
	frame(t, c, d, 1, 160, 40)
	// The OptionList moves and picks; the create row fires create.
	c.Focus = "p/opts"
	c.Key("down")
	if ok, _ := c.Key("enter"); !ok {
		t.Fatal("enter should pick")
	}
	// The project section toggles /selection/project.
	frame(t, c, d, 0, 160, 40)
	c.Focus = "p/projects"
	c.Key("enter")
	if c.State.Str("/selection/project") != "p-rx" {
		t.Fatalf("project: %q", c.State.Str("/selection/project"))
	}
	// The tree folds with ←/→ and enter.
	frame(t, c, d, 1, 160, 40)
	c.Focus = "p/tree"
	c.Key("down") // packages
	c.Key("left")
	if out := frame(t, c, d, 1, 160, 40); strings.Contains(out, "panes.tsx  ") && strings.Contains(out, "▸ packages") == false {
		t.Fatalf("folded:\n%s", out)
	}
}
