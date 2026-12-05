package chatview

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/transcript"
)

// A conversation's agent links: cards in the transcript, with ctrl+g, enter and esc, a click,
// the palette, and the message a link points at marked.
func TestAgentLinkKeys(t *testing.T) {
	evs := []json.RawMessage{
		json.RawMessage(`{"type":"rux_user","text":"[rux] worker t2 (\"tests\") finished a turn after 30s. Its last message:\n\nall green"}`),
		json.RawMessage(`{"type":"assistant","message":{"content":[{"type":"text","text":"See [the api manager](rux:project/api \"it owns the rollout\") and [gone](rux:thread/x9)."}]}}`),
		json.RawMessage(`{"type":"result","duration_ms":1000}`),
	}
	known := map[string]authapi.AgentLink{
		"thread/t2":   {State: "ok", Kind: "worker", Thread: "t2", Title: "tests", ProjectName: "web", Status: "idle", Updated: time.Now().Add(-4 * time.Minute).Format(time.RFC3339)},
		"project/api": {State: "ok", Kind: "manager", Thread: "m-api", Title: "api manager", ProjectName: "api", Status: "running"},
		"thread/x9":   {State: "missing"},
	}
	v := New()
	v.SetSize(90, 40)
	v.Set(Conv{Key: "m", Snap: Decode(evs).Snapshot("idle"), Links: func(r string) (authapi.AgentLink, bool) { l, ok := known[r]; return l, ok }})
	out := render(v)
	for _, want := range []string{"◂ tests", "finished a turn after 30s", "▸ thread", "web · 4m ago", "◆ manager", "the api manager", "│ it owns the rollout", "not found", "thread/x9", "open ›"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "Its last message") || !strings.Contains(out, "│ all green") || strings.Contains(out, "rux:project") {
		t.Errorf("the worker's row shows its whole message instead of quoting it on its card, or a link its URL\n%s", out)
	}
	if n := len(v.Links()); n != 3 {
		t.Fatalf("%d links", n)
	}
	key := func(k tea.KeyType) Action { _, a := v.Key(tea.KeyMsg{Type: k}); return a }
	key(tea.KeyCtrlG)
	key(tea.KeyCtrlG) // the manager
	if a := key(tea.KeyEnter); a.Kind != OpenLink || a.Text != "project/api" || a.Index != 1 {
		t.Errorf("enter on the manager's card: %+v", a)
	}
	if a := key(tea.KeyEsc); a.Kind != None || v.LinkSel() != -1 {
		t.Errorf("esc with a card focused: %+v, focus %d", a, v.LinkSel())
	}
	if a := key(tea.KeyEsc); a.Kind != Back {
		t.Errorf("esc after letting go: %+v", a)
	}
	// Typing still sends: enter with text isn't a link's.
	v.FocusLink(0)
	v.SetValue("hello")
	if a := key(tea.KeyEnter); a.Kind != Send {
		t.Errorf("enter with text: %+v", a)
	}
	// A click on a card opens it.
	v.View()
	zone.Scan(v.View())
	time.Sleep(20 * time.Millisecond) // bubblezone records zones asynchronously
	z := zone.Get(transcript.LinkZone(v.toolPrefix(), 2))
	if z.IsZero() {
		t.Fatal("the missing link's card has no zone")
	}
	if _, a := v.Mouse(tea.MouseMsg{X: z.StartX + 2, Y: z.StartY + 1, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft}); a.Kind != OpenLink || a.Text != "thread/x9" {
		t.Errorf("click: %+v", a)
	}
	// The palette lists them, newest first.
	v.openPalette()
	var labels []string
	for _, it := range v.palette.items {
		if it.Act.Kind == OpenLink {
			labels = append(labels, it.Label)
		}
	}
	if strings.Join(labels, "|") != "Open agent · gone|Open manager · the api manager|Open worker · tests" {
		t.Errorf("palette links %q", labels)
	}
}

// Highlight marks the entry with the quote once it's there, and scrolls to it.
func TestHighlightQuote(t *testing.T) {
	v := New()
	v.SetSize(80, 12)
	v.Set(Conv{Key: "a"})
	v.Highlight("the **auth** handler")
	var evs []json.RawMessage
	for i := 0; i < 30; i++ {
		evs = append(evs, json.RawMessage(`{"type":"rux_user","text":"filler"}`))
	}
	evs = append(evs[:5], append([]json.RawMessage{json.RawMessage(`{"type":"assistant","message":{"content":[{"type":"text","text":"Looking at the auth   handler now."}]}}`)}, evs[5:]...)...)
	v.Set(Conv{Key: "a", Snap: Decode(evs).Snapshot("idle")})
	if v.Tr.Highlight != 5 || v.Follow {
		t.Fatalf("highlight %d, follow %v", v.Tr.Highlight, v.Follow)
	}
	if out := render(v); !strings.Contains(out, "▌  Looking at the auth") {
		t.Errorf("not scrolled to the mark:\n%s", out)
	}
	v.Set(Conv{Key: "b"})
	if v.Tr.Highlight != -1 {
		t.Error("the mark outlived its conversation")
	}
}
