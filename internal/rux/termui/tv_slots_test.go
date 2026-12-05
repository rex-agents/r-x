package termui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// The TV blocks' slots in the terminal: headers, card regions, a shelf's and a list's item
// templates (with the web's $item), a focus hero's feature, a TVButton; shelves and lists fire
// the per-row events from their keys.
func TestTVSlotsAndItemEvents(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	var d wsspec.Doc
	if err := json.Unmarshal([]byte(`{"workspaces":[{"id":"lr","name":"Living Room","layout":"p","panels":{"p":{"title":"TV","spec":{"root":"s","elements":{
	  "s":{"type":"TVScreen","props":{"label":"Living Room","title":"Living Room"},"slots":{"header":["sh"],"headerEnd":["se"]},"children":["home"]},
	  "sh":{"type":"Text","props":{"text":"MY ROOM"}},
	  "se":{"type":"Text","props":{"text":"9:41"}},
	  "home":{"type":"TVSection","props":{"title":"Home","caption":"tonight"},"slots":{"header":["hh"]},"children":["hero","agents","projects","list","card","stat","chart","btns","alert"]},
	  "hh":{"type":"Text","props":{"text":{"$template":"HEAD ${title} / ${caption}"}}},
	  "hero":{"type":"TVHero","props":{"variant":"focus"},"slots":{"feature":["feat"]}},
	  "feat":{"type":"Text","props":{"text":{"$template":"FEAT ${title} · ${action} · ${threadId}"}}},
	  "agents":{"type":"TVShelf","props":{"title":"Agents","source":"threads"},"slots":{"item":["ac"]},
	    "on":{"itemDoubleClick":{"action":"setState","params":{"path":"/ui/opened","value":{"$state":"/event/item/threadId"}}},
	          "select":{"action":"setState","params":{"path":"/ui/selected","value":{"$state":"/event/item/title"}}},
	          "itemHoverStart":{"action":"setState","params":{"path":"/ui/hover","value":{"$state":"/event/item/id"}}}}},
	  "ac":{"type":"Text","props":{"text":{"$template":"CARD ${title} · ${statusWord} · ${glyph}"}}},
	  "projects":{"type":"TVShelf","props":{"title":"Projects","source":"projects","create":true},"slots":{"item":["pc"],"create":["mk"]}},
	  "pc":{"type":"Text","props":{"text":{"$template":"PROJ ${title}: ${line}"}}},
	  "mk":{"type":"Text","props":{"text":"MAKE ONE"}},
	  "list":{"type":"TVList","props":{"title":"Rooms","items":[{"id":"a","title":"Kitchen","value":"2"},{"id":"b","title":"Den","value":"5","action":{"action":"setState","params":{"path":"/ui/den","value":true}}}]},
	    "slots":{"item":["lr"],"header":["lh"]},
	    "on":{"itemContextMenu":{"action":"setState","params":{"path":"/ui/menu","value":{"$state":"/event/item/title"}}}}},
	  "lh":{"type":"Text","props":{"text":"ROOMS HEAD"}},
	  "lr":{"type":"Text","props":{"text":{"$template":"ROW ${title}=${value}"}}},
	  "card":{"type":"TVCard","props":{"title":"SplitView","style":"agent","status":"working","line":"Making rows"},"slots":{"art":["ca"],"body":["cb"],"footer":["cf"]}},
	  "ca":{"type":"Text","props":{"text":"ART"}},
	  "cb":{"type":"Text","props":{"text":"BODY"}},
	  "cf":{"type":"Text","props":{"text":"FOOT"}},
	  "stat":{"type":"TVStatTile","props":{"label":"Working","value":3,"delta":"+1"},"slots":{"value":["sv"]}},
	  "sv":{"type":"Text","props":{"text":"THREE"}},
	  "chart":{"type":"TVChart","props":{"title":"Turns","data":[1,2,3]},"slots":{"header":["ch"]}},
	  "ch":{"type":"Text","props":{"text":"CHART HEAD"}},
	  "btns":{"type":"TVButtonRow","props":{"label":"Go"},"children":["b1"]},
	  "b1":{"type":"TVButton","props":{"label":"Listen","action":{"action":"setState","params":{"path":"/ui/listen","value":true}}},"slots":{"content":["bc"]}},
	  "bc":{"type":"Text","props":{"text":"PLAY"}},
	  "alert":{"type":"TVAlert","props":{"title":"Stop?","message":"old","triggerLabel":"Stop","actions":[{"label":"OK"}]},"slots":{"body":["ab"],"trigger":["at"]}},
	  "ab":{"type":"Text","props":{"text":"ALERT BODY"}},
	  "at":{"type":"Text","props":{"text":"HALT"}}
	}}}}}]}`), &d); err != nil {
		t.Fatal(err)
	}
	c := NewCtx(fixtureData(), nil)
	out := frame(t, c, d, 0, 100, 80)
	for _, want := range []string{
		"MY ROOM", "9:41", "HEAD Home / tonight",
		"FEAT Fix the login bug · Open thread · t1",
		"CARD Fix the login bug · Working · rx", "CARD Write the release notes · Waiting for you · rx",
		"PROJ r-x:", "MAKE ONE",
		"ROOMS HEAD", "ROW Kitchen=2", "ROW Den=5",
		"ART", "BODY", "FOOT", "THREE +1", "CHART HEAD", "[ PLAY ]", "ALERT BODY", "[ HALT ]",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	for _, gone := range []string{"Living Room", "Making rows", "old", "Rooms\n"} {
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
	// The thread shelf: down is hover on the next card, enter opens it (itemDoubleClick) and selects it.
	focus("/agents")
	c.Key("down")
	if c.State.Str("/ui/hover") != "t2" {
		t.Fatalf("hover: %q", c.State.Str("/ui/hover"))
	}
	_, acts := c.Key("enter")
	sel := false
	for _, a := range acts {
		sel = sel || (a.Name == "selectThread" && a.Params["threadId"] == "t2")
	}
	if !sel || c.State.Str("/ui/opened") != "t2" || c.State.Str("/ui/selected") != "Write the release notes" {
		t.Fatalf("enter: %+v opened %q selected %q", acts, c.State.Str("/ui/opened"), c.State.Str("/ui/selected"))
	}
	// The list: m is the context menu on the row; enter runs the row's own action.
	focus("/list")
	c.Key("down")
	c.Key("m")
	if c.State.Str("/ui/menu") != "Den" {
		t.Fatalf("context menu: %q", c.State.Str("/ui/menu"))
	}
	c.Key("enter")
	if c.State.Get("/ui/den") != true {
		t.Fatal("the row's action")
	}
	// A TVButton presses with enter.
	focus("/b1")
	c.Key("enter")
	if c.State.Get("/ui/listen") != true {
		t.Fatal("TVButton press")
	}
}
