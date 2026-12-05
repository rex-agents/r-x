package termui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// convFake is fixtureData with transcripts, so conversations draw from them (without the kit,
// which termui's own tests can't import: the slotted stream needs only the transcript).
type convFake struct{ fakeData }

func (convFake) Transcript(id string) (Transcript, bool) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 5, h, m, 0, 0, time.UTC) }
	switch id {
	case "t1":
		return Transcript{Working: true, Entries: []harness.Entry{
			{Kind: "user", Text: "Is the login fixed?", At: at(9, 0)},
			{Kind: "tool", Tool: "Read", Label: "auth/login.go", At: at(11, 30)},
			{Kind: "text", Text: "Almost: one test left.", At: at(11, 31)},
		}}, true
	case "lead1":
		return Transcript{Entries: []harness.Entry{
			{Kind: "user", Text: "Which branch?", At: at(11, 40)},
			{Kind: "tool", Tool: "Bash", Label: "git branch", At: at(11, 41)},
			{Kind: "ui", UI: "u1", Text: `{"root":"r","elements":{"r":{"type":"PullRequest","props":{"title":"Fix login","url":"https://x/pr/9"}}}}`, At: at(11, 41)},
			{Kind: "error", Text: "the guest went away", At: at(11, 42)},
		}}, true
	}
	return Transcript{}, false
}

// The conversation group's slots and per-row events in the terminal: a Conversation's messages,
// day separators and working line from its templates, another's tool lines, attachment, note and
// decision; the header's, card's, pill's, inspector's and composer's parts; a Checklist's rows
// with their events.
func TestConversationSlots(t *testing.T) {
	d := wsspec.Doc{}
	if err := json.Unmarshal([]byte(`{"workspaces":[{"name":"W","layout":{"split":"row","children":["a","b"]},"panels":{
	"a":{"title":"A","spec":{"root":"s","elements":{
	  "s":{"type":"Stack","children":["c1","c2"]},
	  "c1":{"type":"Conversation","props":{"thread":"t1"},"slots":{"header":["hd"],"message":["msg"],"day":["dy"],"working":["wk"],"composer":["cmp"],"footer":["ft"]},
	        "on":{"itemContextMenu":{"action":"setState","params":{"path":"/ui/ctx","value":{"$state":"/event/item/text"}}}}},
	  "hd":{"type":"Text","props":{"text":"MY HEADER"}},
	  "msg":{"type":"Text","props":{"text":{"$template":"MSG ${from} ${name}: ${text} [${tools/0/verb}]"}}},
	  "dy":{"type":"Text","props":{"text":{"$template":"DAY ${day} ${time}"}}},
	  "wk":{"type":"Text","props":{"text":{"$template":"WORKING ${name} ${step}"}}},
	  "cmp":{"type":"Text","props":{"text":"MY COMPOSER"}},
	  "ft":{"type":"Text","props":{"text":"MY FOOTER"}},
	  "c2":{"type":"Conversation","props":{"thread":"lead"},"slots":{"tool":["tl"],"attachment":["at"],"note":["nt"],"decision":["dc"]}},
	  "tl":{"type":"Text","props":{"text":{"$template":"TOOL ${verb} ${target} ${state}"}}},
	  "at":{"type":"Text","props":{"text":{"$template":"ATTACH ${kind} ${title} ${url}"}}},
	  "nt":{"type":"Text","props":{"text":{"$template":"NOTE ${tone} ${text}"}}},
	  "dc":{"type":"Text","props":{"text":{"$template":"DECIDE ${question}"}}}
	}}},
	"b":{"title":"B","spec":{"root":"s","elements":{
	  "s":{"type":"Stack","children":["h","card","pill","ck","cm","ti"]},
	  "h":{"type":"ConversationHeader","props":{"variant":"channel","subject":"t1"},"slots":{"title":["ht"],"chip":["hc"],"actions":["ha"]}},
	  "ht":{"type":"Text","props":{"text":"HEADER TITLE"}},
	  "hc":{"type":"Text","props":{"text":{"$template":"CHIP ${kind}:${label}"}}},
	  "ha":{"type":"Kbd","props":{"keys":"⌘I"}},
	  "card":{"type":"AttachmentCard","props":{"kind":"pr","title":"PR 9","subtitle":"sub","footer":"f"},"slots":{"leading":["cl"],"actions":["ca"]}},
	  "cl":{"type":"Text","props":{"text":"LEAD"}},
	  "ca":{"type":"Text","props":{"text":"REVIEW"}},
	  "pill":{"type":"StatusPill","props":{"agent":"lead"},"slots":{"caption":["pc"]}},
	  "pc":{"type":"Text","props":{"text":"PILL CAPTION"}},
	  "ck":{"type":"Checklist","props":{"items":[{"label":"Ship it","state":"done"},{"label":"Tell people","state":"pending","owner":"lead"}]},"slots":{"item":["ci"],"footer":["cf"]},
	        "on":{"itemPress":{"action":"setState","params":{"path":"/ui/pressed","value":{"$state":"/event/item/label"}}},
	              "itemHoverStart":{"action":"setState","params":{"path":"/ui/hover","value":{"$state":"/event/item/index"}}}}},
	  "ci":{"type":"Text","props":{"text":{"$template":"STEP ${index} ${label} ${state} @${owner}"}}},
	  "cf":{"type":"Text","props":{"text":"CHECK FOOTER"}},
	  "cm":{"type":"Composer","props":{"target":"lead"},"slots":{"chip":["cc"],"send":["cs"],"footer":["cmf"]}},
	  "cc":{"type":"Text","props":{"text":"CHIP"}},
	  "cs":{"type":"Text","props":{"text":"SEND"}},
	  "cmf":{"type":"Text","props":{"text":"COMPOSER HINT"}},
	  "ti":{"type":"ThreadInspector","props":{"thread":"t1","sections":["plan"]},"slots":{"started":["st"],"detail":["dt"]}},
	  "st":{"type":"Text","props":{"text":{"$template":"STARTED BY ${by}"}}},
	  "dt":{"type":"Text","props":{"text":{"$template":"DETAIL ${label}=${value}"}}}
	}}}}}]}`), &d); err != nil {
		t.Fatal(err)
	}
	c := NewCtx(convFake{fixtureData()}, nil)
	out := frame(t, c, d, 0, 200, 90)
	for _, want := range []string{
		"MY HEADER", "DAY Today 09:00", "MSG you You: Is the login fixed?", "DAY Today 11:30", "MSG agent fix: Almost: one test left. [read]",
		"WORKING fix working", "MY COMPOSER", "MY FOOTER",
		"TOOL ran git branch done", "ATTACH pr Fix login https://x/pr/9", "NOTE danger the guest went away", "DECIDE Which branch should I keep?",
		"HEADER TITLE", "CHIP folder:~/r-x", "[⌘I]", "LEAD", "REVIEW", "PILL CAPTION",
		"STEP 0 Ship it done @", "STEP 1 Tell people pending @lead", "CHECK FOOTER", "@CHIP", "SEND", "COMPOSER HINT",
		"STARTED BY you", "DETAIL Branch=fix/login", "DETAIL Spend=",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("lacks %q:\n%s", want, out)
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
	// The Checklist binds row events, so it takes focus: down hovers the next row, enter presses it.
	focus("/ck")
	c.Key("down")
	c.Key("enter")
	if c.State.Str("/ui/pressed") != "Tell people" || c.State.Get("/ui/hover") != 1 {
		t.Fatalf("checklist: pressed %q hover %v", c.State.Str("/ui/pressed"), c.State.Get("/ui/hover"))
	}
	// A conversation's shift+f10 is its latest message's context menu.
	focus("/c1")
	c.Key("shift+f10")
	if c.State.Str("/ui/ctx") != "Almost: one test left." {
		t.Fatalf("itemContextMenu: %q", c.State.Str("/ui/ctx"))
	}
}
