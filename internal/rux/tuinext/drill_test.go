package tuinext

import (
	"encoding/json"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/authtui"
)

// The lead chat drills into agents: an Agents roster the lead sent lists them, tab picks one,
// enter opens its conversation in the lead chat (messages go to it), esc goes back.
func TestLeadChatDrillsIntoAgents(t *testing.T) {
	api := &fakeAPI{threads: []authapi.ThreadSummary{
		{ID: "lead1", Kind: "lead", Status: "idle", Updated: "2026-12-05T22:49:00Z"},
		{ID: "tui", Title: "tui-next", Project: "p-rx", Parent: "mgr", Status: "running", Updated: "2026-12-05T22:48:00Z", Step: "racing"},
		{ID: "impl-a", Title: "impl-claude", Name: "impl-claude", Project: "p-rx", Parent: "tui", Status: "running", Updated: "2026-12-05T22:47:00Z", Step: "Edit focus.go"},
	}}
	m := home(t, api, 120, 40)
	h := homeOf(m)
	h.show = showLead
	ev := func(v any) authtui.StoredEvent { b, _ := json.Marshal(v); return authtui.StoredEvent{ID: 1, Ev: b} }
	m.chat("lead1").events = []authtui.StoredEvent{ev(map[string]any{"type": "rux_ui", "ui": "u1", "title": "Agents",
		"spec": map[string]any{"root": "a", "elements": map[string]any{"a": map[string]any{"type": "Agents", "props": map[string]any{}}}}})}
	tuiEvents := []authtui.StoredEvent{ev(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "Racing two renderers."}}}})}

	out := screen(m)
	for _, want := range []string{"tui-next", "impl-claude", "Edit focus.go", "tab picks an agent"} {
		if !strings.Contains(out, want) {
			t.Fatalf("the roster lacks %q:\n%s", want, out)
		}
	}
	run(m, key("tab"))
	if out := screen(m); !strings.Contains(out, "› tui-next") {
		t.Fatalf("tab picks the first agent:\n%s", out)
	}
	run(m, key("enter"))
	m.chat("tui").events = tuiEvents // the fake API's fetch has none
	out = screen(m)
	if m.chatTarget(h) != "tui" || !strings.Contains(out, "lead › tui-next") || !strings.Contains(out, "Racing two renderers.") {
		t.Fatalf("enter opens tui-next in the lead chat:\n%s", out)
	}
	typeText(m, "how far along")
	run(m, key("enter"))
	if api.sent[len(api.sent)-1] != "tui:how far along" {
		t.Fatalf("drilled in, messages go to the agent: %v", api.sent)
	}
	run(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.chatTarget(h) != "lead1" || h.show != showLead {
		t.Fatalf("esc goes back to the lead's conversation: %q show %d", m.chatTarget(h), h.show)
	}
	run(m, key("esc"))
	if h.show != showVoid {
		t.Fatal("esc again leaves the lead chat, as before")
	}
}
