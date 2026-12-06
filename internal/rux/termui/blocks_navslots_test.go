package termui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// The nav group's slots in the terminal: a Sidebar with a hand-built header, rail and footer,
// SidebarSection rows from an item template, a SplitPane's title, actions and footer, tabs,
// crumbs, options, tree rows, status items and thread rows from their templates; and the
// per-row events with /event/item the row.
const navSlotsDoc = `{"workspaces":[{"name":"W","layout":"p","panels":{"p":{"title":"P","spec":{"root":"split","elements":{
  "split":{"type":"SplitView","props":{"id":"s"},"children":["side","main"]},
  "side":{"type":"SplitPane","props":{"width":320,"collapsible":false},"children":["sb"]},
  "sb":{"type":"Sidebar","props":{"title":"Team","search":"Search"},"children":["sec","tl"],
        "slots":{"header":["hdr"],"rail":["railx"],"footer":["foot"]}},
  "hdr":{"type":"Text","props":{"text":"MY HEADER"}},
  "railx":{"type":"Text","props":{"text":"MY RAIL"}},
  "foot":{"type":"Text","props":{"text":"MY FOOTER"}},
  "sec":{"type":"SidebarSection","props":{"title":"Projects","source":"projects"},"slots":{"title":["sectitle"],"item":["secrow"],"footer":["secfoot"]},
         "on":{"itemContextMenu":{"action":"setState","params":{"path":"/ui/menu","value":{"$state":"/event/item/label"}}},
               "select":{"action":"setState","params":{"path":"/ui/picked","value":{"$state":"/event/item/id"}}}}},
  "sectitle":{"type":"Text","props":{"text":"MINE"}},
  "secrow":{"type":"Text","props":{"text":{"$template":"PROJ ${label} ${badge}"}}},
  "secfoot":{"type":"Text","props":{"text":"show all"}},
  "tl":{"type":"ThreadList","props":{"nest":false},"slots":{"item":["trow"]},
        "on":{"itemDoubleClick":{"action":"navigate","params":{"to":{"$template":"/t/${/event/item/id}"}}}}},
  "trow":{"type":"Text","props":{"text":{"$template":"T ${title} [${project}]"}}},
  "main":{"type":"SplitPane","props":{"title":"Main"},"children":["stack"],"slots":{"title":["mtitle"],"actions":["mact"],"footer":["mfoot"]}},
  "mtitle":{"type":"Text","props":{"text":"PANE TITLE"}},
  "mact":{"type":"Kbd","props":{"keys":"⌘N"}},
  "mfoot":{"type":"Text","props":{"text":"PANE FOOTER"}},
  "stack":{"type":"Stack","props":{"gap":0},"children":["hd","rail","path","tabs","opts","tree","bar"]},
  "hd":{"type":"WorkspaceHeader","props":{"title":"Code","actions":[{"label":"Run"}]},"slots":{"title":["hdt"],"trailing":["hdr2"]}},
  "hdt":{"type":"Text","props":{"text":"HEAD TITLE"}},
  "hdr2":{"type":"Text","props":{"text":"HEAD TRAIL"}},
  "rail":{"type":"Rail","props":{"items":[{"label":"Alpha","glyph":"al","active":true},{"label":"Beta","glyph":"be"}]},"slots":{"item":["tile"]},
          "on":{"itemPress":{"action":"setState","params":{"path":"/ui/tile","value":{"$state":"/event/item/label"}}}}},
  "tile":{"type":"Text","props":{"text":{"$template":"<${glyph}>"}}},
  "path":{"type":"AgentPath","props":{"path":[{"level":"lead","label":"Lead"},{"level":"thread","label":"Fix","status":"working"}]},"slots":{"crumb":["crumbt"],"separator":["sep"]}},
  "crumbt":{"type":"Text","props":{"text":{"$template":"(${label})"}}},
  "sep":{"type":"Text","props":{"text":"//"}},
  "tabs":{"type":"TabStrip","props":{"tabs":[{"id":"a","label":"one"},{"id":"b","label":"two"}],"value":{"$bindState":"/ui/tab"}},"slots":{"tab":["tabt"],"trailing":["plus"]},
          "on":{"select":{"action":"setState","params":{"path":"/ui/tabpick","value":{"$state":"/event/item/label"}}}}},
  "tabt":{"type":"Text","props":{"text":{"$template":"TAB ${label}"}}},
  "plus":{"type":"Text","props":{"text":"[+]"}},
  "opts":{"type":"OptionList","props":{"items":[{"id":"x","label":"Xray"},{"id":"y","label":"Yankee"}],"query":"an","value":{"$bindState":"/ui/opt"}},
          "slots":{"option":["optt"],"footer":["optf"]},
          "on":{"select":{"action":"setState","params":{"path":"/ui/optpick","value":{"$state":"/event/item/match"}}}}},
  "optt":{"type":"Text","props":{"text":{"$template":"OPT ${before}|${match}|${after}"}}},
  "optf":{"type":"Text","props":{"text":"MAKE ONE"}},
  "tree":{"type":"TreeList","props":{"items":[{"label":"src","children":[{"label":"app.tsx","marker":"M"}]}]},"slots":{"item":["treet"]},
          "on":{"select":{"action":"setState","params":{"path":"/ui/file","value":{"$state":"/event/item/id"}}}}},
  "treet":{"type":"Text","props":{"text":{"$template":"NODE ${label} d${depth}"}}},
  "bar":{"type":"StatusBar","props":{"left":[{"kind":"text","label":"left one"}],"right":[{"kind":"text","label":"TSX"}]},"slots":{"item":["st"]}},
  "st":{"type":"Text","props":{"text":{"$template":"«${label}»"}}}
}}}}}]}`

func TestNavSlotsAndItemEvents(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	var d wsspec.Doc
	if err := json.Unmarshal([]byte(navSlotsDoc), &d); err != nil {
		t.Fatal(err)
	}
	c := NewCtx(navFixture(), nil)
	out := frame(t, c, d, 0, 160, 60)
	for _, want := range []string{
		"MY HEADER", "/ Search", "MY RAIL", "MY FOOTER", "MINE", "PROJ r-x 0", "PROJ rox-macos", "show all", "T SplitView component [r-x]",
		"PANE TITLE", "[⌘N]", "PANE FOOTER", "HEAD TITLE", "HEAD TRAIL", "<al>", "<be>", "(Lead) // (Fix)",
		"TAB one", "TAB two", "[+]", "OPT Y|an|kee", "MAKE ONE", "NODE src d0", "NODE app.tsx d1", "«left one»", "«TSX»",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("lacks %q:\n%s", want, out)
		}
	}
	for _, gone := range []string{"Team", "[Run]", "[ Run ]"} {
		if strings.Contains(out, gone) {
			t.Errorf("a slot should replace %q:\n%s", gone, out)
		}
	}
	focus := func(suffix string) {
		t.Helper()
		for i := 0; i < 20 && !strings.HasSuffix(c.Focus, suffix); i++ {
			c.MoveFocus(1)
		}
		if !strings.HasSuffix(c.Focus, suffix) {
			t.Fatalf("can't focus %s: %v", suffix, c.Focusables())
		}
	}
	// SidebarSection: m is the context menu on the cursor's row, enter selects it.
	focus("/sec")
	c.Key("down")
	c.Key("m")
	c.Key("enter")
	if c.State.Str("/ui/menu") != "rox-macos" || c.State.Str("/ui/picked") != "p-rm" {
		t.Fatalf("section: menu %q picked %q", c.State.Str("/ui/menu"), c.State.Str("/ui/picked"))
	}
	// ThreadList (no variant, but slotted: rich rows): enter is a double click with the row.
	focus("/tl")
	_, acts := c.Key("enter")
	nav := false
	for _, a := range acts {
		nav = nav || (a.Name == "navigate" && a.Params["to"] == "/t/split")
	}
	if !nav {
		t.Fatalf("thread itemDoubleClick: %+v", acts)
	}
	// A Rail that binds item events takes focus; → then enter presses Beta.
	frame(t, c, d, 0, 160, 60)
	focus("/rail")
	c.Key("right")
	c.Key("enter")
	if c.State.Str("/ui/tile") != "Beta" {
		t.Fatalf("rail itemPress: %q", c.State.Str("/ui/tile"))
	}
	// TabStrip: → changes the tab and fires select with it.
	focus("/tabs")
	c.Key("right")
	if c.State.Str("/ui/tab") != "b" || c.State.Str("/ui/tabpick") != "two" {
		t.Fatalf("tabs: %q %q", c.State.Str("/ui/tab"), c.State.Str("/ui/tabpick"))
	}
	// OptionList: the query filters to Yankee; enter picks it, select sees the match part.
	focus("/opts")
	c.Key("enter")
	if c.State.Str("/ui/opt") != "y" || c.State.Str("/ui/optpick") != "an" {
		t.Fatalf("options: %q %q", c.State.Str("/ui/opt"), c.State.Str("/ui/optpick"))
	}
	// TreeList: down to the file, enter opens it and fires select with its id.
	focus("/tree")
	c.Key("down")
	c.Key("enter")
	if c.State.Str("/ui/file") != "src/app.tsx" {
		t.Fatalf("tree select: %q", c.State.Str("/ui/file"))
	}
}

// Without slots the nav blocks draw as before (the goldens in blocks_nav_test.go hold that);
// FileExplorer's slots and events, over a fake IDE.
func TestFileExplorerSlots(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	f := &fakeIDE{fakeData: fixtureData(), files: map[string]*FileTree{"t1": {Root: "/w/rx", Paths: []string{"go.mod", "src/main.go"}}}}
	var d wsspec.Doc
	if err := json.Unmarshal([]byte(`{"workspaces":[{"name":"W","layout":"p","panels":{"p":{"title":"P","spec":{"root":"fx","elements":{
	  "fx":{"type":"FileExplorer","props":{"thread":"t1"},"slots":{"title":["ft"],"item":["row"],"footer":["foot"]},
	        "on":{"select":{"action":"setState","params":{"path":"/ui/opened","value":{"$state":"/event/item/label"}}}}},
	  "ft":{"type":"Text","props":{"text":"MY FILES"}},
	  "row":{"type":"Text","props":{"text":{"$template":"F ${label}"}}},
	  "foot":{"type":"Text","props":{"text":"FILES FOOT"}}
	}}}}}]}`), &d); err != nil {
		t.Fatal(err)
	}
	c := NewCtx(f, nil)
	out := frame(t, c, d, 0, 60, 14)
	for _, want := range []string{"MY FILES", "F src", "F go.mod", "FILES FOOT"} {
		if !strings.Contains(out, want) {
			t.Fatalf("lacks %q:\n%s", want, out)
		}
	}
	for i := 0; i < 5 && !strings.HasSuffix(c.Focus, "/fx"); i++ {
		c.MoveFocus(1)
	}
	c.Key("down") // go.mod (src/ comes first)
	c.Key("enter")
	if c.State.Str("/ui/opened") != "go.mod" || c.State.Str("/ide/file") != "go.mod" {
		t.Fatalf("explorer select: %q %q", c.State.Str("/ui/opened"), c.State.Str("/ide/file"))
	}
}
