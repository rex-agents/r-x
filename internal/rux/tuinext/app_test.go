package tuinext

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/authtui"
)

type fakeAPI struct {
	st       authtui.WorkspaceState
	designed []string
	conv     authtui.DesignConv
	moves    []string
	sent     []string
	commits  []string
}

func (f *fakeAPI) Workspace(rev int) (authtui.WorkspaceState, error) {
	if rev == f.st.Rev && rev > 0 {
		return authtui.WorkspaceState{Rev: rev, Unchanged: true}, nil
	}
	return f.st, nil
}
func (f *fakeAPI) CommitWorkspace(doc json.RawMessage, label string) (authtui.WorkspaceState, error) {
	f.commits = append(f.commits, label)
	f.st.Rev++
	f.st.Cursor++
	f.st.Doc = doc
	return f.st, nil
}
func (f *fakeAPI) MoveWorkspace(op string, v int) (authtui.WorkspaceState, error) {
	f.moves = append(f.moves, op)
	return f.st, nil
}
func (f *fakeAPI) WorkspaceViewing(name, device string) error { return nil }
func (f *fakeAPI) Design(conv, prompt, ws string, c authtui.DesignClient) (string, error) {
	f.designed = append(f.designed, prompt+"|"+ws+"|"+c.Kind)
	return "c1", nil
}
func (f *fakeAPI) DesignConversation(id string) (authtui.DesignConv, error) { return f.conv, nil }
func (f *fakeAPI) Threads(string) ([]authapi.ThreadSummary, error) {
	return []authapi.ThreadSummary{{ID: "t1", Title: "Fix the login bug", Status: "working", Project: "r-x"}}, nil
}
func (f *fakeAPI) Projects() ([]authtui.Project, error)                    { return nil, nil }
func (f *fakeAPI) ThreadEvents(string, int) ([]authtui.StoredEvent, error) { return nil, nil }
func (f *fakeAPI) Send(id, text string) error                              { f.sent = append(f.sent, id+":"+text); return nil }

// run feeds a message and runs the commands it returns (one level), like the program would.
func run(m *Model, msg tea.Msg) {
	_, cmd := m.Update(msg)
	drain(m, cmd, 0)
}

func drain(m *Model, cmd tea.Cmd, depth int) {
	if cmd == nil || depth > 3 {
		return
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-ch:
	case <-time.After(50 * time.Millisecond):
		return // a timer (cursor blink, spinner): not part of the flow
	}
	switch x := msg.(type) {
	case tea.BatchMsg:
		for _, c := range x {
			drain(m, c, depth+1)
		}
	case nil, tickMsg:
	default:
		if _, isKey := msg.(tea.KeyMsg); isKey {
			return
		}
		_, next := m.Update(msg)
		drain(m, next, depth+1)
	}
}

func init() { tick = func(string, time.Duration) tea.Cmd { return nil } }

func screen(m *Model) string { return ansi.Strip(m.View()) }

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "ctrl+e":
		return tea.KeyMsg{Type: tea.KeyCtrlE}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func TestTUINextDesignChatAppliesLive(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	zone.NewGlobal()
	api := &fakeAPI{}
	m := New(api, Options{})
	run(m, tea.WindowSizeMsg{Width: 160, Height: 40})
	run(m, m.fetchData()())
	run(m, m.fetchWorkspace()())
	out := screen(m)
	if !strings.Contains(out, "built-in workspace") || !strings.Contains(out, "Fix the login bug") || !strings.Contains(out, "1 Today") {
		t.Fatalf("defaults with live threads:\n%s", out)
	}

	// ctrl+e opens the design chat; enter sends the request to the server's composer.
	run(m, key("ctrl+e"))
	for _, r := range "make it calm" {
		run(m, key(string(r)))
	}
	api.conv = authtui.DesignConv{ID: "c1", Status: "composing", Phase: "composing", Turns: []authtui.DesignTurn{{Role: "user", Text: "make it calm"}}}
	run(m, key("enter"))
	if len(api.designed) != 1 || api.designed[0] != "make it calm||terminal" {
		t.Fatalf("design requests: %v", api.designed)
	}
	if out := screen(m); !strings.Contains(out, "Design this workspace") || !strings.Contains(out, "composing…") {
		t.Fatalf("the panel shows the request in progress:\n%s", out)
	}

	// The composer finishes and commits a version: the TUI fetches it and shows it.
	api.st = authtui.WorkspaceState{Rev: 5, Cursor: 7, CanUndo: true, Entry: &authtui.WorkspaceEntry{V: 7, By: "composer", Label: "make it calm"},
		Doc: json.RawMessage(`{"workspaces":[{"name":"Calm","layout":"p","panels":{"p":{"title":"Quiet","spec":{"root":"h","elements":{"h":{"type":"Heading","props":{"text":"Breathe"}}}}}}}]}`)}
	api.conv = authtui.DesignConv{ID: "c1", Status: "idle", Turns: []authtui.DesignTurn{{Role: "user", Text: "make it calm"}, {Role: "agent", Text: "A quiet workspace.", Version: 7, Scope: "workspace"}}}
	run(m, m.fetchDesign()())
	out = screen(m)
	for _, want := range []string{"1 Calm", "Breathe", "A quiet workspace.", "v7, workspace"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}

	// esc leaves the composer; ctrl+z (not typing) undoes on the server.
	run(m, key("esc"))
	run(m, tea.KeyMsg{Type: tea.KeyCtrlZ})
	if len(api.moves) != 1 || api.moves[0] != "undo" {
		t.Fatalf("undo: %v", api.moves)
	}
}

func TestTUINextButtonsCommitChanges(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	zone.NewGlobal()
	api := &fakeAPI{st: authtui.WorkspaceState{Rev: 1, Cursor: 1, Doc: json.RawMessage(`{"workspaces":[{"name":"W","layout":"p","panels":{"p":{"title":"P","spec":{"root":"b","elements":{
		"b":{"type":"Button","props":{"label":"Paper"},"on":{"press":{"action":"applyThemePreset","params":{"preset":"paper"}}}}}}}}}]}`)}}
	m := New(api, Options{})
	run(m, tea.WindowSizeMsg{Width: 120, Height: 30})
	run(m, m.fetchWorkspace()())
	m.View()
	run(m, key("enter"))
	if len(api.commits) != 1 || !strings.Contains(string(api.st.Doc), `"Paper"`) {
		t.Fatalf("the preset should be committed as a version: %v %s", api.commits, api.st.Doc)
	}
}
