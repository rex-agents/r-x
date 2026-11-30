package chatview

import (
	"encoding/json"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"
)

func init() { zone.NewGlobal() }

// events is a small thread: the user's message, Claude Code's reply with a tool call and its
// result, a rux ui card, and the turn's result.
func events() []json.RawMessage {
	lines := []string{
		`{"type":"rux_user","text":"fix the login bug"}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Looking at **auth**."},{"type":"tool_use","id":"tu1","name":"Read","input":{"file_path":"auth.go"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu1","content":"package auth"}]}}`,
		`{"type":"rux_user","text":"[rux] worker t2 (\"tests\") finished"}`,
		`{"type":"rux_ui","ui":"u1","title":"plan","ask":true,"spec":{"root":"c","elements":{"c":{"type":"Card","props":{"title":"Pick"}}}}}`,
		`{"type":"rux_ui_answer","ui":"u1","action":"approve"}`,
		`{"type":"rux_interrupt"}`,
		`{"type":"result","duration_ms":12000,"num_turns":3,"total_cost_usd":0.5}`,
	}
	out := make([]json.RawMessage, len(lines))
	for i, l := range lines {
		out[i] = json.RawMessage(l)
	}
	return out
}

func TestDecodeEvents(t *testing.T) {
	d := Decode(events())
	var kinds []string
	for _, e := range d.Entries {
		kinds = append(kinds, e.Kind+":"+e.From)
	}
	want := "user:you text: tool: user:tests ui: note:"
	if got := strings.Join(kinds, " "); got != want {
		t.Fatalf("entries %q, want %q", got, want)
	}
	if d.Entries[2].Result != "package auth" || d.Entries[4].Result != "approve" {
		t.Errorf("tool result %q, ui answer %q", d.Entries[2].Result, d.Entries[4].Result)
	}
	if d.StatsLine() != "3 turns · 12s" {
		t.Errorf("stats %q", d.StatsLine())
	}
	snap := d.Snapshot("running")
	if snap.Status != StatusOf("running") || snap.Detail == "" {
		t.Errorf("running snapshot %+v", snap.Status)
	}
	if s := d.Snapshot("idle"); s.Entries[2].Running {
		t.Error("an idle thread's tool calls still run")
	}
}

func render(v *View) string {
	return ansi.Strip(zone.Scan(v.View()))
}

// The event→render pipeline: decoded events drawn by the view, at a fixed size.
func TestRenderConversation(t *testing.T) {
	v := New()
	v.SetSize(100, 30)
	d := Decode(events())
	v.Set(Conv{Key: "t1", Snap: d.Snapshot("running"), Header: "● mac · running", Placeholder: "Message this thread",
		Left: "api manager", Where: "mac · g-1", Harness: "claude code", Model: "opus", Effort: "high"})
	out := render(v)
	lines := strings.Split(out, "\n")
	if len(lines) != 30 {
		t.Fatalf("%d lines, want 30", len(lines))
	}
	for _, want := range []string{
		"● mac · running", "❯ fix the login bug", "Looking at auth.", "Read auth.go", "package auth",
		"◆ plan", "✓ answered: approve", "esc to interrupt",
		"╭─ api manager", "Message this thread", "mac · g-1 ─╮", "claude code · opus · effort high · enter send ↑ ─╯",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("view lacks %q\n%s", want, out)
		}
	}
	if !strings.HasPrefix(lines[len(lines)-1], "╰") || !strings.HasPrefix(lines[len(lines)-3], "╭") {
		t.Errorf("the prompt box isn't at the bottom:\n%s", out)
	}
}

func TestWelcomeWhenEmpty(t *testing.T) {
	v := New()
	v.SetSize(120, 30)
	v.Set(Conv{Key: "lead", Placeholder: "Talk to jarvis", Welcome: &Welcome{Title: "Welcome to jarvis",
		Logo: func(float64) string { return "<LOGO>\n<LOGO>" }, Lines: []string{"Say hello."}, Rows: [][2]string{{"project", "api"}}}})
	out := render(v)
	for _, want := range []string{"<LOGO>", "Welcome to jarvis", "ctrl+o for commands", "Say hello.", "project    api", "Talk to jarvis"} {
		if !strings.Contains(out, want) {
			t.Errorf("welcome lacks %q\n%s", want, out)
		}
	}
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "ctrl+n":
		return tea.KeyMsg{Type: tea.KeyCtrlN}
	case "ctrl+o":
		return tea.KeyMsg{Type: tea.KeyCtrlO}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func TestKeysBecomeActions(t *testing.T) {
	v := New()
	v.SetSize(80, 24)
	v.Set(Conv{Key: "t1", Snap: Decode(events()).Snapshot("running")})
	v.Key(key("hi"))
	if _, a := v.Key(key("enter")); a.Kind != Send || a.Text != "hi" || v.Value() != "" {
		t.Errorf("enter: %+v, left %q", a, v.Value())
	}
	if _, a := v.Key(key("esc")); a.Kind != Interrupt {
		t.Errorf("esc on a working thread: %+v", a)
	}
	for _, k := range []string{"ctrl+n", "tab"} { // no agent tabs to cycle: tab is the host's
		if _, a := v.Key(key(k)); a.Kind != None {
			t.Errorf("%s: %+v", k, a)
		}
	}
	v.Key(key("ctrl+o"))
	if out := render(v); strings.Contains(out, "Go to ") || !strings.Contains(out, "Interrupt the agent") {
		t.Errorf("palette:\n%s", out)
	}
	v.Key(key("interrupt"))
	if _, a := v.Key(key("enter")); a.Kind != Interrupt {
		t.Errorf("palette pick: %+v", a)
	}
	// A sub-agent's conversation is read-only: no typing, no send, esc goes back.
	v.Set(Conv{Key: "t1/s1", Snap: Decode(events()).Snapshot("idle"), ReadOnly: true, Placeholder: "Read-only"})
	v.Key(key("x"))
	if _, a := v.Key(key("enter")); a.Kind != None || v.Value() != "" {
		t.Errorf("read-only took input: %+v %q", a, v.Value())
	}
	if _, a := v.Key(key("esc")); a.Kind != Back {
		t.Errorf("esc on a read-only conversation: %+v", a)
	}
}

func TestNativeNotes(t *testing.T) {
	d := Decode([]json.RawMessage{
		json.RawMessage(`{"type":"rux_native","id":"n1","state":"handed_off","harness":"claude","session":"s1","attach":["x"]}`),
		json.RawMessage(`{"type":"rux_native_held","id":"m1"}`),
		json.RawMessage(`{"type":"rux_native","id":"n1","state":"released","imported":3}`),
		json.RawMessage(`{"type":"rux_native","id":"n2","state":"busy","error":"mid-turn"}`),
	})
	var notes []string
	for _, e := range d.Entries {
		if e.Kind == "note" {
			notes = append(notes, e.Text)
		}
	}
	want := "⇄ opened in Claude Code (session s1); messages wait until it's handed back|⇄ message held until the native session is handed back|⇄ handed back to rux · 3 native messages above|⇄ not opened natively: mid-turn"
	if strings.Join(notes, "|") != want {
		t.Errorf("notes %q", notes)
	}
}

// A friend's feedback shows as a note, marked once it's sent to the agent.
func TestDecodeFeedback(t *testing.T) {
	evs := []json.RawMessage{
		json.RawMessage(`{"type":"rux_feedback","fid":"fb-1","name":"Sam","text":"bigger logo","about":"the file shot.png"}`),
	}
	d := Decode(evs)
	if len(d.Entries) != 1 || !strings.Contains(d.Entries[0].Text, "💬 Sam (on the file shot.png): bigger logo") || !strings.Contains(d.Entries[0].Text, "web app") {
		t.Fatalf("entries %+v", d.Entries)
	}
	d = Decode(append(evs, json.RawMessage(`{"type":"rux_feedback_sent","fid":"fb-1"}`)))
	if !strings.HasSuffix(d.Entries[0].Text, "✓ sent to the agent") {
		t.Fatalf("after send %q", d.Entries[0].Text)
	}
}
