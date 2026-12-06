package tuinext

import (
	"encoding/json"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/authtui"
	"github.com/rex-agents/r-x/internal/rux/termui"
	"github.com/rex-agents/r-x/internal/rux/transcript"
)

type fakeAPI struct {
	got      []string
	threads  []authapi.ThreadSummary
	st       authtui.WorkspaceState
	designed []string
	conv     authtui.DesignConv
	moves    []string
	sent     []string
	commits  []string
	paths    map[string]string // GetJSON answers by path (sources_test.go); others get the overview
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
	if f.threads != nil {
		return f.threads, nil
	}
	return []authapi.ThreadSummary{{ID: "t1", Title: "Fix the login bug", Status: "working", Project: "r-x"}}, nil
}
func (f *fakeAPI) Projects() ([]authtui.Project, error)                    { return nil, nil }
func (f *fakeAPI) ThreadEvents(string, int) ([]authtui.StoredEvent, error) { return nil, nil }
func (f *fakeAPI) Send(id, text string) error                              { f.sent = append(f.sent, id+":"+text); return nil }
func (f *fakeAPI) GetJSON(path string, out any) error {
	f.got = append(f.got, path)
	if body, ok := f.paths[path]; ok {
		return json.Unmarshal([]byte(body), out)
	}
	return json.Unmarshal([]byte(`{"host":{"name":"h","cpus":4,"load":[1]},"guests":[],"entries":[{"v":1,"label":"x"}],"days":[{"label":"a","turns":1}]}`), out)
}
func (f *fakeAPI) Interrupt(id string) error { f.sent = append(f.sent, "interrupt:"+id); return nil }
func (f *fakeAPI) Call(method, path string, body map[string]any) error {
	b, _ := json.Marshal(body)
	f.sent = append(f.sent, method+" "+path+" "+string(b))
	return nil
}
func (f *fakeAPI) StartLead(text string) (string, error) {
	f.sent = append(f.sent, "lead:"+text)
	return "lead1", nil
}
func (f *fakeAPI) CreateThread(r authtui.CreateReq) (string, error) {
	f.sent = append(f.sent, "new:"+r.Project+":"+r.Prompt)
	return "t9", nil
}
func (f *fakeAPI) Decide(task, id, option string, decline bool) (authapi.DecisionOutcome, error) {
	f.sent = append(f.sent, "decide:"+task+":"+id+":"+option)
	return authapi.DecisionOutcome{Label: option}, nil
}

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
	if !strings.Contains(out, "built-in workspace") || !strings.Contains(out, "Fix the login bug") || !strings.Contains(strings.SplitN(out, "\n", 2)[0], "Today") || strings.Contains(strings.SplitN(out, "\n", 2)[0], "Lead") {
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
	for _, want := range []string{" Calm ", "Breathe", "A quiet workspace.", "v7, workspace"} {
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

func TestTUINextNamedWorkspaceInIsolation(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	zone.NewGlobal()
	api := &fakeAPI{st: authtui.WorkspaceState{Rev: 1, Cursor: 1, Doc: json.RawMessage(`{"workspaces":[
	  {"name":"Alpha","layout":"p","panels":{"p":{"title":"First","spec":{"root":"h","elements":{"h":{"type":"Heading","props":{"text":"alpha"}}}}}}},
	  {"name":"Ops","layout":"p","panels":{"p":{"title":"Second","spec":{"root":"h","elements":{"h":{"type":"Heading","props":{"text":"ops board"}}}}}}}]}`)}}
	m := New(api, Options{Workspace: "ops"})
	run(m, tea.WindowSizeMsg{Width: 120, Height: 30})
	run(m, m.fetchWorkspace()())
	out := screen(m)
	if !strings.Contains(out, "ops board") || strings.Contains(out, "Alpha") || strings.Contains(out, "1-9") {
		t.Fatalf("only Ops, without workspace tabs:\n%s", out)
	}
	run(m, key("1"))
	if out := screen(m); !strings.Contains(out, "ops board") {
		t.Fatalf("number keys don't leave it:\n%s", out)
	}
	run(m, key("ctrl+e"))
	for _, r := range "darker" {
		run(m, key(string(r)))
	}
	run(m, key("enter"))
	if len(api.designed) != 1 || !strings.HasPrefix(api.designed[0], "darker|ops|") {
		t.Fatalf("the design chat changes only that workspace: %v", api.designed)
	}

	// A name that doesn't exist yet says how to make it.
	m = New(api, Options{Workspace: "Review"})
	run(m, tea.WindowSizeMsg{Width: 120, Height: 30})
	run(m, m.fetchWorkspace()())
	if out := screen(m); !strings.Contains(out, "No workspace called Review yet") {
		t.Fatalf("missing workspace:\n%s", out)
	}
}

func TestTUINextWorkspaceFromAFileReloads(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	zone.NewGlobal()
	path := t.TempDir() + "/board.json"
	os.WriteFile(path, []byte(`{"root":"h","elements":{"h":{"type":"Heading","props":{"text":"version one"}}}}`), 0o644)
	api := &fakeAPI{}
	m := New(api, Options{File: path})
	run(m, tea.WindowSizeMsg{Width: 100, Height: 24})
	run(m, m.fetchDoc()())
	if out := screen(m); !strings.Contains(out, "version one") || !strings.Contains(out, "board.json") {
		t.Fatalf("the file's spec:\n%s", out)
	}
	os.WriteFile(path, []byte(`{"root":"h","elements":{"h":{"type":"Heading","props":{"text":"version two"}}}}`), 0o644)
	os.Chtimes(path, time.Now().Add(time.Second), time.Now().Add(time.Second))
	run(m, m.fetchDoc()())
	if out := screen(m); !strings.Contains(out, "version two") {
		t.Fatalf("reloaded:\n%s", out)
	}
	run(m, tea.KeyMsg{Type: tea.KeyCtrlZ})
	if len(api.moves) != 0 {
		t.Fatal("a file's workspace has no server history")
	}
	names, err := List("", path)
	if err != nil || len(names) != 1 || names[0] != "board" {
		t.Fatalf("list: %v %v", names, err)
	}
}

func TestInlineWidgetsInReplies(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	m := New(&fakeAPI{}, Options{})
	_ = m // registers the inline hook
	tr := transcript.New()
	reply := "Here's the fleet:\n```json-render\n" + `{"root":"g","elements":{"g":{"type":"Grid","children":["a","b"]},"a":{"type":"Metric","props":{"label":"Working","value":3}},"b":{"type":"Metric","props":{"label":"Waiting","value":1}}}}` + "\n```\nAnything else?"
	out := ansi.Strip(tr.Render(harness.Snapshot{Entries: []harness.Entry{{Kind: "text", Text: reply}}}, 80, false, nil, "t:"))
	for _, want := range []string{"Here's the fleet", "Working", "Waiting", "Anything else?"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, `"Metric"`) {
		t.Errorf("the spec should be drawn, not shown as code:\n%s", out)
	}
	// rux ui specs still render as rux ui cards.
	if termui.TakesInline([]byte(`{"root":"t","elements":{"t":{"type":"Table","props":{"columns":["a"],"rows":[]}}}}`)) {
		t.Error("a rux ui Table isn't a /next spec")
	}
}

// one makes a model showing a single panel with one block.
func one(t *testing.T, api *fakeAPI, block string, props string) *Model {
	t.Helper()
	lipgloss.SetColorProfile(termenv.Ascii)
	zone.NewGlobal()
	m := New(api, Options{})
	var d wsspec.Doc
	if err := json.Unmarshal([]byte(`{"workspaces":[{"name":"W","layout":"p","panels":{"p":{"title":"P","spec":{"root":"b","elements":{"b":{"type":"`+block+`","props":`+props+`}}}}}}]}`), &d); err != nil {
		t.Fatal(err)
	}
	m.doc, m.local = d, false
	run(m, tea.WindowSizeMsg{Width: 120, Height: 30})
	run(m, m.fetchData()())
	m.View()
	run(m, key("tab"))
	return m
}

func TestTUINextNewThreadSessionStartsAndFollows(t *testing.T) {
	api := &fakeAPI{}
	m := one(t, api, "NewThread", `{"project":"r-x"}`)
	for _, r := range "fix it" {
		run(m, key(string(r)))
	}
	if !strings.Contains(screen(m), "> fix it") {
		t.Fatalf("draft:\n%s", screen(m))
	}
	run(m, key("enter"))
	if strings.Join(api.sent, ",") != "new:r-x:fix it" {
		t.Fatalf("sent: %v", api.sent)
	}
	if m.ctx.ChatThread() != "t9" {
		t.Fatalf("the session should follow its new thread, got %q", m.ctx.ChatThread())
	}
}

func TestTUINextLeadDecisionIsAnsweredWithADigit(t *testing.T) {
	api := &fakeAPI{threads: []authapi.ThreadSummary{{ID: "lead1", Kind: "lead", Status: "waiting",
		Decision: &authapi.Decision{ID: "d1", Question: "Keep which branch?", Options: []authapi.DecisionOption{{ID: "a", Label: "fix/login"}, {ID: "b", Label: "alt"}}}}}}
	m := one(t, api, "LeadChat", `{}`)
	if out := screen(m); !strings.Contains(out, "? Decision · lead") || !strings.Contains(out, "Keep which branch?") || !strings.Contains(out, " 2  alt") {
		t.Fatalf("decision:\n%s", out)
	}
	run(m, key("2"))
	if strings.Join(api.sent, ",") != "decide:lead1:d1:b" {
		t.Fatalf("sent: %v", api.sent)
	}
}

func TestTUINextInsightsFetchOnlyWhatIsShown(t *testing.T) {
	api := &fakeAPI{}
	// HostMonitor is a preset now: its sources read /api/overview once (host and guests share it).
	guide, err := os.ReadFile("../web/next/guide.json")
	if err != nil {
		t.Fatal(err)
	}
	m := one(t, api, "HostMonitor", `{}`)
	m.ctx.Guide, _ = wsspec.ParseGuide(guide)
	m.ctx.Guide.ExpandLegacy(&m.doc)
	drain(m, m.pollSources(nil), 0)
	if strings.Join(api.got, ",") != "/api/overview" {
		t.Fatalf("fetched: %v", api.got)
	}
	if out := screen(m); !strings.Contains(out, "4 CPUs") {
		t.Fatalf("host:\n%s", out)
	}
	api.got = nil
	m2 := one(t, api, "WorkspaceHistory", `{}`)
	run(m2, tickMsg{"insights"})
	if strings.Join(api.got, ",") != "/api/next/workspace/history" {
		t.Fatalf("fetched: %v", api.got)
	}
	run(m2, key("enter"))
	if strings.Join(api.moves, ",") != "restore" {
		t.Fatalf("moves: %v", api.moves)
	}
}

// There are no workspace tabs or number keys: the palette (or the void's @) opens a workspace,
// and esc, once nothing else wants it, goes back to the void. Arriving on a workspace whose only
// focusable block takes typing (Lead) still leaves keys as commands.
func TestTUINextEscGoesToTheVoidAndDigitsDontSwitch(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	zone.NewGlobal()
	api := &fakeAPI{}
	m := New(api, Options{})
	run(m, tea.WindowSizeMsg{Width: 160, Height: 40})
	run(m, m.fetchData()())
	m.View()
	run(m, m.switchTo(1)) // as the palette does
	m.View()
	if m.active != 1 || m.ctx.Typing() {
		t.Fatalf("on Lead: active %d, typing %v (focus %q)", m.active, m.ctx.Typing(), m.ctx.Focus)
	}
	out := m.View()
	if strings.Contains(out, "Projects") && strings.Contains(strings.SplitN(out, "\n", 2)[0], "Projects") {
		t.Fatalf("the top bar shows only the workspace on screen:\n%s", strings.SplitN(out, "\n", 2)[0])
	}
	run(m, key("3"))
	run(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("1"), Alt: true})
	if m.active != 1 || len(api.sent) != 0 {
		t.Fatalf("digits don't switch workspaces: active %d, sent %v", m.active, api.sent)
	}
	// tab focuses the session; esc lets go; esc again is the void.
	run(m, key("tab"))
	if !m.ctx.Typing() {
		t.Fatalf("tab should focus the session (focus %q)", m.ctx.Focus)
	}
	run(m, key("esc"))
	if m.ctx.Typing() || homeOf(m).show != showWorkspaces {
		t.Fatalf("the first esc lets go of the session (typing %v, show %d)", m.ctx.Typing(), homeOf(m).show)
	}
	run(m, key("esc"))
	if homeOf(m).show != showVoid {
		t.Fatalf("the second esc goes to the void (show %d)", homeOf(m).show)
	}
}
