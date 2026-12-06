package termui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// The library's TV blocks, if a TV design ever reaches the terminal, keep their meaning in its
// signal language: the focus hero is the first live thread, agent cards are glyph, title and
// status, project shelves are the rollup, the voice hint draws nothing.
func TestTVLibraryBlocksDrawInTheTerminal(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	var d wsspec.Doc
	if err := json.Unmarshal([]byte(`{"workspaces":[{"id":"lr","name":"Living Room","layout":"p","panels":{"p":{"title":"TV","spec":{"root":"s","elements":{
	  "s":{"type":"TVScreen","props":{"label":"Living Room","title":"Living Room","subtitle":"on jarvis","focusStyle":"lift"},"children":["home"]},
	  "home":{"type":"TVSection","props":{"gap":"tight"},"children":["hero","brief","pills","voice","pinned"]},
	  "hero":{"type":"TVHero","props":{"variant":"focus"}},
	  "brief":{"type":"TVHero","props":{"title":"Tonight's brief","source":"brief"}},
	  "pills":{"type":"TVShelf","props":{"title":"Projects","caption":"Each tile is a project agent","source":"projects","cardStyle":"project-tile","create":true}},
	  "voice":{"type":"TVVoiceHint","props":{}},
	  "pinned":{"type":"TVShelf","props":{"title":"Pinned"},"children":["c1","c2"]},
	  "c1":{"type":"TVCard","props":{"title":"SplitView","style":"agent","glyph":"rx","project":"r-x","status":"working","line":"Making rows 66pt"}},
	  "c2":{"type":"TVCard","props":{"title":"New project","style":"create"}}
	}}}}}]}`), &d); err != nil {
		t.Fatal(err)
	}
	c := NewCtx(fixtureData(), nil)
	out := frame(t, c, d, 0, 100, 40)
	for _, want := range []string{
		"Living Room · on jarvis",
		"r-x · thread", "Fix the login bug", // the focus hero: the first live thread (not the lead)
		"Tonight's brief", "One thread is running, one is ready for review, and one needs you.",
		"Projects  Each tile is a project agent", "◆ r-x", "◆ web", "+ New project",
		"● SplitView", "Making rows 66pt",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Hold to talk") {
		t.Errorf("the voice hint has nothing to say in a terminal:\n%s", out)
	}
}
