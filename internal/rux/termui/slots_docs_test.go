package termui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// The documents blocks' and the Decision's slots in the terminal: a Document's header and
// footer read the page as $item, an Outline draws each heading from its item template and fires
// the item events, a PropertiesCard its rows, and a SuggestedEdit and a Decision their parts
// and options; choosing an option by key is its select and itemPress.
func TestDocsAndDecisionSlots(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	d := libDoc(t, `{"workspaces":[{"id":"wiki","name":"Wiki",
	  "layout":{"split":"row","sizes":[60,40],"children":["page",{"split":"column","sizes":[30,70],"children":["outline","side"]}]},
	  "panels":{
	    "page":{"title":"Page","spec":{"root":"d","elements":{
	      "d":{"type":"Document","props":{"path":"docs/workspaces.md"},"slots":{"header":["hd"],"footer":["ft"]}},
	      "hd":{"type":"Text","props":{"text":{"$template":"PAGE ${title} @ ${path} by ${maintainer}"}}},
	      "ft":{"type":"Text","props":{"text":{"$template":"FOOT ${status} ${words}w"}}}}}},
	    "outline":{"title":"Outline","spec":{"root":"o","elements":{
	      "o":{"type":"Outline","slots":{"title":["ot"],"item":["oi"]},
	        "on":{"itemPress":{"action":"setState","params":{"path":"/ui/head","value":{"$state":"/event/item/text"}}},
	              "itemHoverStart":{"action":"setState","params":{"path":"/ui/hover","value":{"$state":"/event/item/index"}}}}},
	      "ot":{"type":"Text","props":{"text":"CONTENTS"}},
	      "oi":{"type":"Text","props":{"text":{"$template":"H${level} ${text}"}}}}}},
	    "side":{"title":"Side","spec":{"root":"s","elements":{
	      "s":{"type":"Stack","props":{"gap":1},"children":["p","e","q"]},
	      "p":{"type":"PropertiesCard","props":{"fields":["project","tags"]},"slots":{"item":["pi"]}},
	      "pi":{"type":"Text","props":{"text":{"$template":"PROP ${label}=${kind}"}}},
	      "e":{"type":"SuggestedEdit","props":{"path":"docs/workspaces.md","before":"On tv, rows keep the desktop height.","after":"On tv, rows grow to 66pt."},
	        "slots":{"body":["eb"],"option":["eo"]},
	        "on":{"itemPress":{"action":"setState","params":{"path":"/ui/edit","value":{"$state":"/event/item/label"}}}}},
	      "eb":{"type":"Text","props":{"text":"MY DIFF"}},
	      "eo":{"type":"Text","props":{"text":{"$template":"EDIT [${key}] ${label}"}}},
	      "q":{"type":"Decision","props":{"question":"Ship it?","options":[{"label":"Ship"},{"label":"Wait","detail":"a day"}]},
	        "slots":{"header":["qh"],"option":["qo"],"footer":["qf"],"answered":["qa"]},
	        "on":{"select":{"action":"setState","params":{"path":"/ui/pick","value":{"$state":"/event/item/label"}}}}},
	      "qh":{"type":"Text","props":{"text":"ASKING"}},
	      "qo":{"type":"Text","props":{"text":{"$template":"OPT ${key}:${label}"}}},
	      "qf":{"type":"Text","props":{"text":"NO MERGES"}},
	      "qa":{"type":"Text","props":{"text":{"$template":"DONE ${text}"}}}}}}}}]}`)
	c := NewCtx(libIDE(), nil)
	c.State.Set("/selection/thread", "t1")
	frame(t, c, d, 0, 180, 50) // the Outline reads the Document's headings from the last frame
	out := frame(t, c, d, 0, 180, 50)
	for _, want := range []string{
		"PAGE Workspaces DSL @ docs/workspaces.md by r-x", "FOOT Saved", "CONTENTS", "› H2 Surfaces", "H2 Breakpoints",
		"PROP project=project", "PROP tags=tags", "MY DIFF", "EDIT [1] Write to file", "EDIT [0] Dismiss",
		"ASKING", "OPT 1:Ship", "OPT 2:Wait", "OPT 0:Not now", "NO MERGES",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if strings.Count(out, "Decision ·") != 1 || strings.Count(out, "nothing merges") != 1 || strings.Count(out, "Workspaces DSL") != 1 {
		t.Errorf("the Decision's defaults (only the SuggestedEdit's stay), or the title drawn twice:\n%s", out)
	}
	for _, gone := range []string{"ON THIS PAGE", "− On tv"} {
		if strings.Contains(out, gone) {
			t.Errorf("default %q drawn under a slot:\n%s", gone, out)
		}
	}

	// The Outline binds item events, so it takes focus: down is a hover, enter presses the heading.
	c.Focus = "outline/o"
	c.Key("down")
	if v, _ := c.State.Get("/ui/hover").(float64); v != 1 {
		t.Fatalf("hover: %v", c.State.Get("/ui/hover"))
	}
	c.Key("enter")
	if c.State.Str("/ui/head") != "Example" {
		t.Fatalf("itemPress: %q", c.State.Str("/ui/head"))
	}

	// A Decision's number key is the option's select; its answer draws in the answered slot.
	c.Focus = "side/q"
	c.Key("2")
	if c.State.Str("/ui/pick") != "Wait" {
		t.Fatalf("select: %q", c.State.Str("/ui/pick"))
	}
	if out := frame(t, c, d, 0, 180, 50); !strings.Contains(out, "DONE answered: Wait") {
		t.Errorf("answered slot:\n%s", out)
	}
	// The SuggestedEdit's 0 is the decline row's itemPress.
	c.Focus = "side/e"
	c.Key("0")
	if c.State.Str("/ui/edit") != "Dismiss" {
		t.Fatalf("SuggestedEdit itemPress: %q", c.State.Str("/ui/edit"))
	}
}

// A live Decision with nothing waiting draws its empty slot.
func TestDecisionEmptySlot(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	d := libDoc(t, `{"workspaces":[{"id":"w","name":"W","layout":"p","panels":{"p":{"title":"P","spec":{"root":"q","elements":{
	  "q":{"type":"Decision","props":{"thread":"no-such-thread"},"slots":{"empty":["e"]}},
	  "e":{"type":"Text","props":{"text":"ALL CLEAR"}}}}}}}]}`)
	c := NewCtx(libIDE(), nil)
	if out := frame(t, c, d, 0, 80, 10); !strings.Contains(out, "ALL CLEAR") {
		t.Errorf("empty slot:\n%s", out)
	}
}
