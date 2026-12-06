package termui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

const systemEls = `{
  "root": {"type":"Stack","children":["note","toast","ps","live","chips","cur","help","form"]},
  "note": {"type":"Notification","props":{"title":"Changelog draft is ready for review.","when":"Just now"}},
  "toast": {"type":"Notification","props":{"variant":"toast","from":"lead","when":"just now","title":"SplitView passed at all four breakpoints. Merge after #96?",
     "actions":[{"label":"open","key":"o","action":{"action":"selectThread","params":{"id":"t1"}}},{"label":"later","key":"l"}]}},
  "ps": {"type":"PresenceStack","props":{"state":"working","helpers":["impl-claude","critic"],"you":"chris"}},
  "live": {"type":"PresenceStack","props":{}},
  "chips": {"type":"Row","children":["c1","c2","c3"]},
  "c1": {"type":"SourceChip","props":{"kind":"folder","label":"~/Developer/r-x","health":"ok"}},
  "c2": {"type":"SourceChip","props":{"kind":"service","label":"linear","health":"needs"}},
  "c3": {"type":"SourceChip","props":{"kind":"service","label":"truenas","health":"off"}},
  "cur": {"type":"AgentCursor","props":{"label":"your agent · writing"}},
  "help": {"type":"Help","props":{}},
  "form": {"type":"Form","props":{"title":"New thread","fields":[
    {"label":"Project","kind":"readonly","value":"r-x · manager will own it"},
    {"label":"Prompt","kind":"text","bind":"/new/prompt","placeholder":"What should it do?"},
    {"label":"Model","kind":"segmented","bind":"/new/model","options":[{"value":"opus"},{"value":"sonnet"},{"value":"codex"}]},
    {"label":"Guest","kind":"select","bind":"/new/guest","options":[{"value":"small","label":"Small","detail":"2 CPU · jarvis"},{"value":"medium","label":"Medium","detail":"4 CPU · jarvis"}]},
    {"label":"Race","kind":"toggle","bind":"/new/race","detail":"2 sub-agents + critic"}],
    "submit":{"label":"Start thread","action":{"action":"askAgent","params":{"prompt":{"$state":"/new/prompt"}}}},"cancel":"Cancel"}}
}`

func TestSystemBlocks(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	var b strings.Builder
	for _, size := range [][2]int{{160, 40}, {80, 24}} {
		c := NewCtx(fixtureData(), nil)
		ws := signalDoc(t, systemEls)
		lines := c.Workspace(nil, ws, size[0], 80, true)
		fmt.Fprintf(&b, "── system blocks %dx%d ──\n", size[0], size[1])
		for _, l := range lines {
			if lw := ansi.StringWidth(l); lw != size[0] {
				t.Fatalf("%dx%d: a line is %d wide: %q", size[0], size[1], lw, ansi.Strip(l))
			}
			b.WriteString(strings.TrimRight(ansi.Strip(l), " ") + "\n")
		}
	}
	out := b.String()
	for _, want := range []string{"◉ Your agent · Just now", "Changelog draft is ready for review.", "◉ lead · just now", " o open   l later  esc dismiss",
		"◉ ◦◦ C  Your agent + 2 helpers · working", "[▸ ~/Developer/r-x ●]", "[› linear ●]", "▲ your agent · writing", "╭─ keys", "ctrl+k  palette",
		"New thread", "Project", "r-x · manager will own it", " opus │ sonnet │ codex ", "‹ Small ›  2 CPU · jarvis", "[ ] 2 sub-agents + critic", " Start thread   Cancel"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	golden(t, "system-blocks", out)
}

func TestFormKeys(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	c := NewCtx(fixtureData(), nil)
	ws := signalDoc(t, `{"root":`+strings.SplitN(strings.SplitN(systemEls, `"form": `, 2)[1], "\n}", 2)[0]+`}`)
	c.Workspace(nil, ws, 100, 30, true)
	c.Focus = c.Focusables()[0]
	if !c.Typing() {
		t.Fatal("a focused form takes text")
	}
	c.Key("down") // the prompt
	for _, k := range []string{"f", "i", "x"} {
		c.Key(k)
	}
	c.Key("down")
	c.Key("right") // sonnet
	c.Key("down")
	c.Key("left") // wraps to medium
	c.Key("down")
	c.Key("space")
	got := []any{c.State.Get("/new/prompt"), c.State.Get("/new/model"), c.State.Get("/new/guest"), c.State.Get("/new/race")}
	if fmt.Sprint(got) != "[fix sonnet medium true]" {
		t.Fatalf("form state: %v", got)
	}
	ok, acts := c.Key("enter")
	if !ok || len(acts) != 1 || acts[0].Name != "askAgent" || acts[0].Params["prompt"] != "fix" {
		t.Fatalf("submit: %v %v", ok, acts)
	}
	out := ansi.Strip(strings.Join(c.Workspace(nil, ws, 100, 30, true), "\n"))
	if !strings.Contains(out, "[x] 2 sub-agents + critic") || !strings.Contains(out, "‹ Medium ›") {
		t.Errorf("form after keys:\n%s", out)
	}
}

func TestNotificationKeys(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	c := NewCtx(fixtureData(), nil)
	ws := signalDoc(t, `{"root":{"type":"Notification","props":{"title":"Done","actions":[{"label":"open","key":"o","action":{"action":"selectThread","params":{"id":"t1"}}}]}}}`)
	c.Workspace(nil, ws, 80, 10, true)
	c.Focus = c.Focusables()[0]
	if ok, acts := c.Key("o"); !ok || len(acts) != 1 || acts[0].Name != "selectThread" {
		t.Fatalf("o: %v %v", ok, acts)
	}
	c.Key("esc")
	if out := ansi.Strip(strings.Join(c.Workspace(nil, ws, 80, 10, true), "\n")); !strings.Contains(out, "Dismissed.") {
		t.Errorf("esc dismisses:\n%s", out)
	}
}

func TestBackdropKinds(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	c := NewCtx(fixtureData(), nil)
	var b strings.Builder
	for _, kind := range []string{"orbit", "halo", "grid", "none"} {
		ws := signalDoc(t, `{"root":{"type":"Backdrop","props":{"kind":"`+kind+`","glyphs":["MS","TM","CD"]}}}`)
		fmt.Fprintf(&b, "── %s ──\n", kind)
		for _, l := range c.Workspace(nil, ws, 100, 24, true) {
			b.WriteString(strings.TrimRight(ansi.Strip(l), " ") + "\n")
		}
	}
	out := b.String()
	if !strings.Contains(out, "MS") || !strings.Contains(out, "◉") {
		t.Error("the orbit shows the glyphs and the halo the lead")
	}
	golden(t, "backdrop", out)
}
