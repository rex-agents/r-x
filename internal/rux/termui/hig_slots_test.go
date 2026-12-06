package termui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

func higSlotDoc(t *testing.T, elements string) wsspec.Doc {
	t.Helper()
	d := wsspec.Doc{}
	if err := json.Unmarshal([]byte(`{"workspaces":[{"name":"W","layout":"p","panels":{"p":{"title":"P","spec":{"root":"s","elements":{`+elements+`}}}}}]}`), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func wantAll(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Fatalf("lacks %q:\n%s", w, out)
		}
	}
}

func focusOn(t *testing.T, c *Ctx, suffix string) {
	t.Helper()
	for i := 0; i < 30 && !strings.HasSuffix(c.Focus, suffix); i++ {
		c.MoveFocus(1)
	}
	if !strings.HasSuffix(c.Focus, suffix) {
		t.Fatalf("can't focus %s: %v", suffix, c.Focusables())
	}
}

// The HIG and layout blocks' slots: a TabView's tab template, header and footer; a Card's
// header, actions and footer; a NavigationStack's bar; a Toolbar's ends; a DisclosureGroup's
// title; a ListRow's parts; a Collection's items; a SegmentedControl's options; an Alert's
// trigger. Tabs, options and items fire select / itemPress with /event/item the row.
func TestHigSlots(t *testing.T) {
	d := higSlotDoc(t, `
	  "s":{"type":"Stack","children":["tv","card","nav","tb","dg","row","col","seg","al"]},
	  "tv":{"type":"TabView","props":{"label":"S","tabs":[{"label":"Home","icon":"house"},{"label":"Inbox","icon":"tray","badge":2}]},"children":["a","b"],
	        "slots":{"tab":["tabt"],"header":["hd"],"footer":["ft"]},
	        "on":{"select":{"action":"setState","params":{"path":"/ui/tab","value":{"$state":"/event/item/label"}}}}},
	  "tabt":{"type":"Text","props":{"text":{"$template":"<${label}·${badge}>"}}},
	  "hd":{"type":"Text","props":{"text":"TV HEADER"}},
	  "ft":{"type":"Text","props":{"text":"TV FOOTER"}},
	  "a":{"type":"Text","props":{"text":"home body"}},
	  "b":{"type":"Text","props":{"text":"inbox body"}},
	  "card":{"type":"Card","props":{"title":"C"},"children":["cb"],"slots":{"header":["ch"],"actions":["ca"],"footer":["cf"]}},
	  "ch":{"type":"Text","props":{"text":"CARD HEAD"}},
	  "ca":{"type":"Kbd","props":{"keys":"⌘E"}},
	  "cf":{"type":"Text","props":{"text":"CARD FOOT"}},
	  "cb":{"type":"Text","props":{"text":"card body"}},
	  "nav":{"type":"NavigationStack","props":{"title":"Inbox","backLabel":"Mail"},"children":["nb"],"slots":{"title":["nt"],"actions":["na"],"header":["nh"]}},
	  "nt":{"type":"Text","props":{"text":"NAV TITLE"}},
	  "na":{"type":"Kbd","props":{"keys":"⌘N"}},
	  "nh":{"type":"Text","props":{"text":"NAV HEADER"}},
	  "nb":{"type":"Text","props":{"text":"nav body"}},
	  "tb":{"type":"Toolbar","props":{"label":"T"},"slots":{"leading":["tl"],"trailing":["tt"]}},
	  "tl":{"type":"Text","props":{"text":"TB LEAD"}},
	  "tt":{"type":"Text","props":{"text":"TB TRAIL"}},
	  "dg":{"type":"DisclosureGroup","props":{"title":"More"},"children":["db"],"slots":{"title":["dt"],"trailing":["dtr"]}},
	  "dt":{"type":"Text","props":{"text":"DG TITLE"}},
	  "dtr":{"type":"Text","props":{"text":"DG TRAIL"}},
	  "db":{"type":"Text","props":{"text":"dg body"}},
	  "row":{"type":"ListRow","props":{"title":"Wi-Fi","value":"Home"},"slots":{"leading":["rl"],"trailing":["rt"],"subtitle":["rs"]}},
	  "rl":{"type":"Text","props":{"text":"RL"}},
	  "rt":{"type":"Text","props":{"text":"RT"}},
	  "rs":{"type":"Text","props":{"text":"ROW SUB"}},
	  "col":{"type":"Collection","props":{"label":"Rooms","selectionMode":"single","value":{"$bindState":"/ui/rooms"},"items":[{"id":"k","title":"Kitchen"},{"id":"g","title":"Garage"}]},
	         "slots":{"item":["ci"]},
	         "on":{"itemPress":{"action":"setState","params":{"path":"/ui/pressed","value":{"$state":"/event/item/title"}}}}},
	  "ci":{"type":"Text","props":{"text":{"$template":"TILE ${title}"}}},
	  "seg":{"type":"SegmentedControl","props":{"label":"Model","value":{"$bindState":"/ui/model"},"options":[{"id":"opus","label":"Opus"},{"id":"sonnet","label":"Sonnet"}]},
	         "slots":{"option":["so"]},
	         "on":{"select":{"action":"setState","params":{"path":"/ui/picked","value":{"$state":"/event/item/label"}}}}},
	  "so":{"type":"Text","props":{"text":{"$template":"*${label}*"}}},
	  "al":{"type":"Alert","props":{"triggerLabel":"Delete","title":"Delete it?","actions":[{"label":"OK"}]},"slots":{"trigger":["at"]}},
	  "at":{"type":"Text","props":{"text":"ALERT TRIGGER"}}
	`)
	c := NewCtx(fixtureData(), nil)
	out := frame(t, c, d, 0, 100, 90)
	wantAll(t, out, "TV HEADER", "<Home·>", "<Inbox·2>", "home body", "TV FOOTER",
		"CARD HEAD", "[⌘E]", "card body", "CARD FOOT",
		"‹ Mail NAV TITLE", "[⌘N]", "NAV HEADER", "nav body",
		"TB LEAD", "TB TRAIL", "DG TITLE", "DG TRAIL",
		"RL Wi-Fi", "RT", "ROW SUB",
		"TILE Kitchen", "TILE Garage", "*Opus*", "*Sonnet*", "[ ALERT TRIGGER ]")

	// A tab change is select, with the tab as /event/item.
	focusOn(t, c, "/tv")
	c.Key("right")
	if c.State.Str("/ui/tab") != "Inbox" {
		t.Fatalf("tab select: %q", c.State.Str("/ui/tab"))
	}
	// A Collection with a template takes focus: down, enter selects and presses the item.
	frame(t, c, d, 0, 100, 90)
	focusOn(t, c, "/col")
	c.Key("down")
	c.Key("enter")
	if c.State.Str("/ui/pressed") != "Garage" || strs(c.State.Get("/ui/rooms"))[0] != "g" {
		t.Fatalf("collection: pressed %q rooms %v", c.State.Str("/ui/pressed"), c.State.Get("/ui/rooms"))
	}
	// A segment change writes the option's id and fires select with it.
	focusOn(t, c, "/seg")
	c.Key("right")
	if c.State.Str("/ui/model") != "sonnet" || c.State.Str("/ui/picked") != "Sonnet" {
		t.Fatalf("segment: model %q picked %q", c.State.Str("/ui/model"), c.State.Str("/ui/picked"))
	}
}

// The content and system blocks' slots: Metric, Callout, KeyValue's item, Notification, Help's
// group, Form's label cells and actions, ThreadInfo's header and rows, AskUI and ThemeStudio.
func TestContentSystemSlots(t *testing.T) {
	d := higSlotDoc(t, `
	  "s":{"type":"Stack","children":["m","co","kv","no","he","fo","ti","ask","ts"]},
	  "m":{"type":"Metric","props":{"label":"Outlay","value":"$4","delta":"+1"},"slots":{"title":["mt"],"footer":["mf"]}},
	  "mt":{"type":"Text","props":{"text":"METRIC TITLE"}},
	  "mf":{"type":"Text","props":{"text":"METRIC FOOT"}},
	  "co":{"type":"Callout","props":{"title":"Tip","text":"plain text"},"slots":{"leading":["cl"],"actions":["cb"]}},
	  "cl":{"type":"Text","props":{"text":"CL"}},
	  "cb":{"type":"Button","props":{"label":"Got it"}},
	  "kv":{"type":"KeyValue","props":{"items":[{"label":"Repo","value":"r-x"},{"label":"Branch","value":"main"}]},"slots":{"item":["kvi"]}},
	  "kvi":{"type":"Text","props":{"text":{"$template":"${label}=${value}"}}},
	  "no":{"type":"Notification","props":{"title":"Draft ready.","from":"Docs"},"slots":{"header":["nh"],"accessory":["nx"]}},
	  "nh":{"type":"Text","props":{"text":"NOTE BY"}},
	  "nx":{"type":"Text","props":{"text":"NOTE X"}},
	  "he":{"type":"Help","props":{"groups":[{"title":"Lists","keys":[{"keys":"↑↓","label":"move"}]}]},"slots":{"group":["hg"]}},
	  "hg":{"type":"Text","props":{"text":{"$template":"GROUP ${title}"}}},
	  "fo":{"type":"Form","props":{"fields":[{"label":"Name","kind":"text","value":"Ada"}],"submit":{"label":"Save"}},"slots":{"item":["fi"],"actions":["fa"]}},
	  "fi":{"type":"Text","props":{"text":{"$template":"${label}!"}}},
	  "fa":{"type":"Text","props":{"text":"FORM ACTIONS"}},
	  "ti":{"type":"ThreadInfo","props":{"threadId":"t1"},"slots":{"header":["th"],"item":["tr"]}},
	  "th":{"type":"Text","props":{"text":{"$template":"THREAD ${title} on ${branch}"}}},
	  "tr":{"type":"Text","props":{"text":{"$template":"${label} -> ${value}"}}},
	  "ask":{"type":"AskUI","slots":{"header":["ah"]}},
	  "ah":{"type":"Text","props":{"text":"ASK HEADER"}},
	  "ts":{"type":"ThemeStudio","slots":{"header":["tsh"]}},
	  "tsh":{"type":"Text","props":{"text":"STUDIO HEADER"}}
	`)
	c := NewCtx(fixtureData(), nil)
	out := frame(t, c, d, 0, 100, 120)
	wantAll(t, out, "METRIC TITLE", "$4", "METRIC FOOT", "CL Tip", "plain text", "[ Got it ]",
		"Repo=r-x", "Branch=main", "NOTE BY", "NOTE X", "Draft ready.", "GROUP Lists", "Name!", "FORM ACTIONS",
		"THREAD Fix the login bug on fix/login", "Status -> working", "Branch -> fix/login", "ASK HEADER", "STUDIO HEADER")
	for _, gone := range []string{"Outlay", "+1", "Docs", "move", "[ Save ]"} {
		if strings.Contains(out, gone) {
			t.Fatalf("still draws the default %q:\n%s", gone, out)
		}
	}
}
