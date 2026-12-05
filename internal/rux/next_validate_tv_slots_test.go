package rux

import (
	"encoding/json"
	"strings"
	"testing"
)

// TV slots: a TVButton in a focus hero's actions slot sits inside the screen (slot edges count as
// kids); a TVButtonRow takes TVButton children (their primaries count) and nothing else.
func TestTVSlotsAndButtonChildren(t *testing.T) {
	var els map[string]specElement
	if err := json.Unmarshal([]byte(`{
	  "s":{"type":"TVScreen","props":{"label":"Home"},"children":["home"]},
	  "home":{"type":"TVSection","props":{},"slots":{"header":["hh"]},"children":["hero","shelf","row","bad"]},
	  "hh":{"type":"Text","props":{"text":"Home"}},
	  "hero":{"type":"TVHero","props":{"variant":"focus"},"slots":{"actions":["open"]}},
	  "open":{"type":"TVButton","props":{"label":"Open","role":"primary"}},
	  "shelf":{"type":"TVShelf","props":{"source":"threads"},"slots":{"item":["card"]}},
	  "card":{"type":"Text","props":{"text":"x"}},
	  "row":{"type":"TVButtonRow","props":{"label":"Go"},"children":["b1","b2"]},
	  "b1":{"type":"TVButton","props":{"label":"A"}},
	  "b2":{"type":"TVButton","props":{"label":"B","role":"primary"}},
	  "bad":{"type":"TVButtonRow","props":{"label":"Bad","buttons":[{"label":"1","role":"primary"},{"label":"2","role":"primary"}]},"children":["b3","note"]},
	  "b3":{"type":"TVButton","props":{"label":"C","role":"primary"}},
	  "note":{"type":"Text","props":{"text":"hi"}}
	}`), &els); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(checkTVBlocks("tv", "s", els, true), "\n")
	for _, want := range []string{
		`TVButtonRow "bad" takes no children but TVButtons; "note" is a Text`,
		`TVButtonRow "bad" has 3 primary buttons`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	for _, not := range []string{`"open"`, `"row"`, `TVButton "b1"`} {
		if strings.Contains(all, not) {
			t.Errorf("unexpected problem about %s:\n%s", not, all)
		}
	}
}
