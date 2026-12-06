package tuinext

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/authtui"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// driveDoc is the fixture: a thread list beside a little form, and a second workspace.
const driveDoc = `{"workspaces":[{"name":"Inbox","layout":{"split":"row","sizes":[50,50],"children":["list","form"]},"panels":{
 "list":{"title":"Threads","spec":{"root":"tl","elements":{"tl":{"type":"ThreadList","props":{"title":"Today","compact":true}}}}},
 "form":{"title":"Compose","spec":{"root":"s","elements":{
   "s":{"type":"Stack","children":["h","f","t","p","b"]},
   "h":{"type":"Heading","props":{"text":"Write a note"}},
   "f":{"type":"TextField","props":{"label":"Subject","placeholder":"What about?","value":{"$bindState":"/form/subject"}},"on":{"submit":{"action":"setState","params":{"statePath":"/form/sent","value":true}}}},
   "t":{"type":"Toggle","props":{"label":"Urgent","value":{"$bindState":"/form/urgent"}}},
   "p":{"type":"Picker","props":{"label":"Tone","options":["Calm","Direct","Warm"],"value":{"$bindState":"/form/tone"}}},
   "b":{"type":"Button","props":{"label":"Archive"},"on":{"press":{"action":"setState","params":{"statePath":"/form/archived","value":true}}}}}}}}},
 {"name":"Second","layout":"p","panels":{"p":{"title":"Two","spec":{"root":"h","elements":{"h":{"type":"Heading","props":{"text":"second space"}}}}}}}]}`

// fakeBroker records what the TUI tells the broker (the driveAPI without a network).
type fakeBroker struct {
	mu      sync.Mutex
	results []authtui.DriveResult
	states  []authtui.DriveState
	stops   []string
}

func (f *fakeBroker) DriveStream(ctx context.Context, client, device string, fn func(authtui.SSE)) error {
	<-ctx.Done()
	return ctx.Err()
}
func (f *fakeBroker) DriveState(s authtui.DriveState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states = append(f.states, s)
	return nil
}
func (f *fakeBroker) DriveResult(r authtui.DriveResult) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.results = append(f.results, r)
	return nil
}
func (f *fakeBroker) DriveStop(client string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops = append(f.stops, client)
	return nil
}

func (f *fakeBroker) last(t *testing.T) authtui.DriveResult {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.results) == 0 {
		t.Fatal("no result posted")
	}
	return f.results[len(f.results)-1]
}

// brokerAPI is the fake authority with the drive endpoints.
type brokerAPI struct {
	*fakeAPI
	*fakeBroker
}

func noPacing(t *testing.T) {
	a, k, s := driveAim, driveKey, driveSettle
	driveAim, driveKey, driveSettle = 0, 0, 0
	t.Cleanup(func() { driveAim, driveKey, driveSettle = a, k, s })
}

func driveModel(t *testing.T, w, h int) (*Model, *fakeBroker) {
	t.Helper()
	lipgloss.SetColorProfile(termenv.Ascii)
	zone.NewGlobal()
	noPacing(t)
	b := &fakeBroker{}
	api := &fakeAPI{threads: []authapi.ThreadSummary{
		{ID: "t1", Title: "Fix the login bug", Status: "working", Project: "r-x"},
		{ID: "t2", Title: "Write the release notes", Status: "waiting", Project: "r-x"},
	}, st: authtui.WorkspaceState{Rev: 1, Cursor: 1, Doc: json.RawMessage(driveDoc)}}
	m := New(brokerAPI{api, b}, Options{})
	run(m, tea.WindowSizeMsg{Width: w, Height: h})
	run(m, m.fetchData()())
	run(m, m.fetchWorkspace()())
	m.View()
	return m, b
}

var cmdN int

// act sends one command down the (fake) stream and returns the result the TUI posted.
func act(t *testing.T, m *Model, b *fakeBroker, agent authtui.DriveAgent, action string, args authtui.DriveArgs) authtui.DriveResult {
	t.Helper()
	cmdN++
	c := authtui.DriveCommand{ID: fmt.Sprintf("d-%d", cmdN), Agent: agent, Action: action, Args: args}
	data, _ := json.Marshal(c)
	before := len(b.results)
	_, cmd := driveUpdate(m, driveEventMsg{authtui.SSE{Name: "drive", Data: string(data)}})
	drain(m, cmd, 0)
	if len(b.results) == before {
		t.Fatalf("%s: no result", action)
	}
	r := b.last(t)
	if r.ID != c.ID {
		t.Fatalf("result for %s, want %s", r.ID, c.ID)
	}
	return r
}

var (
	lead = authtui.DriveAgent{ID: "lead1", Name: "lead", Kind: "lead"}
	impl = authtui.DriveAgent{ID: "t7", Name: "impl-claude", Kind: "helper"}
)

func ref(t *testing.T, sc *authtui.DriveScreen, role, name string) string {
	t.Helper()
	for _, e := range sc.Elements {
		if e.Role == role && strings.Contains(e.Name, name) {
			return e.Ref
		}
	}
	t.Fatalf("no %s %q in %+v", role, name, sc.Elements)
	return ""
}

func TestDriveScreenOfAWorkspace(t *testing.T) {
	m, b := driveModel(t, 120, 30)
	r := act(t, m, b, lead, "look", authtui.DriveArgs{})
	if !r.OK || r.Screen == nil {
		t.Fatalf("look: %+v", r)
	}
	sc := r.Screen
	if sc.Device != "terminal" || sc.Workspace != "Inbox" || sc.Route != "/" || sc.Size.W != 120 || sc.Size.H != 30 || sc.Client == "" {
		t.Fatalf("header: %+v", sc)
	}
	var got []string
	for _, e := range sc.Elements {
		s := e.Ref + " " + e.Role + " " + e.Name
		if e.Value != "" {
			s += " =" + e.Value
		}
		if e.Checked != nil {
			s += fmt.Sprintf(" checked=%v", *e.Checked)
		}
		got = append(got, s+" @"+e.Panel)
	}
	want := []string{
		// Reading order: top to bottom, then left to right, across the two panels.
		"e1 list Today @Threads",
		"e2 row ● Fix the login bug @Threads", // a list's rows, by their text
		"e3 textbox Subject @Compose",
		"e4 row ? Write the release notes @Threads",
		"e5 switch Urgent checked=false @Compose",
		"e6 combobox Tone =Calm @Compose", // nothing chosen: what it shows
		"e7 button Archive @Compose",
	}
	if len(got) != len(want) {
		t.Fatalf("elements:\n%s", strings.Join(got, "\n"))
	}
	for i, w := range want {
		if !strings.HasPrefix(got[i], w) {
			t.Errorf("element %d = %q, want %q…", i, got[i], w)
		}
	}
	if sc.Elements[5].Text != "options: Calm | Direct | Warm" {
		t.Errorf("picker options: %q", sc.Elements[5].Text)
	}
	if !strings.Contains(sc.Text, "Write a note") || strings.Contains(sc.Text, "│") || sc.Truncated {
		t.Errorf("text:\n%s", sc.Text)
	}
	// A look shows the agent's cursor; the state was posted with the workspace.
	if len(b.states) == 0 || b.states[len(b.states)-1].Workspace != "Inbox" || !b.states[len(b.states)-1].Visible {
		t.Errorf("state: %+v", b.states)
	}
}

func TestDriveActionsGoThroughTheUI(t *testing.T) {
	m, b := driveModel(t, 120, 30)
	sc := act(t, m, b, lead, "look", authtui.DriveArgs{}).Screen

	// click a button: its press runs.
	r := act(t, m, b, impl, "click", authtui.DriveArgs{Ref: ref(t, sc, "button", "Archive")})
	if !r.OK || m.ctx.State.Get("/form/archived") != true {
		t.Fatalf("click: %+v archived=%v", r, m.ctx.State.Get("/form/archived"))
	}
	if r.Screen.Focused != ref(t, r.Screen, "button", "Archive") {
		t.Errorf("the clicked button has focus: %q", r.Screen.Focused)
	}

	// type into the text field, character by character, then submit.
	sc = r.Screen
	r = act(t, m, b, impl, "type", authtui.DriveArgs{Ref: ref(t, sc, "textbox", "Subject"), Text: "Ship it today", Submit: true})
	if !r.OK || m.ctx.State.Str("/form/subject") != "Ship it today" || m.ctx.State.Get("/form/sent") != true {
		t.Fatalf("type: %+v subject=%q sent=%v", r, m.ctx.State.Str("/form/subject"), m.ctx.State.Get("/form/sent"))
	}
	for _, e := range r.Screen.Elements {
		if e.Name == "Subject" && e.Value != "Ship it today" {
			t.Errorf("the field's value in the screen: %q", e.Value)
		}
	}
	// clear and type again.
	r = act(t, m, b, impl, "type", authtui.DriveArgs{Ref: ref(t, r.Screen, "textbox", "Subject"), Text: "q", Clear: true})
	if m.ctx.State.Str("/form/subject") != "q" {
		t.Fatalf("clear: %q", m.ctx.State.Str("/form/subject"))
	}

	// a switch toggles; a picker selects by label.
	r = act(t, m, b, lead, "click", authtui.DriveArgs{Ref: ref(t, r.Screen, "switch", "Urgent")})
	if m.ctx.State.Get("/form/urgent") != true {
		t.Fatalf("toggle: %v", m.ctx.State.Get("/form/urgent"))
	}
	r = act(t, m, b, lead, "select", authtui.DriveArgs{Ref: ref(t, r.Screen, "combobox", "Tone"), Value: "warm"})
	if !r.OK || m.ctx.State.Str("/form/tone") != "Warm" {
		t.Fatalf("select: %+v tone=%q", r, m.ctx.State.Str("/form/tone"))
	}
	r = act(t, m, b, lead, "select", authtui.DriveArgs{Ref: ref(t, r.Screen, "combobox", "Tone"), Value: "Loud"})
	if r.OK || !strings.Contains(r.Error, "Calm, Direct, Warm") {
		t.Fatalf("an unknown option says what there is: %+v", r)
	}

	// clicking a list's row picks it: the thread is selected.
	sc = act(t, m, b, lead, "look", authtui.DriveArgs{}).Screen
	r = act(t, m, b, impl, "click", authtui.DriveArgs{Ref: ref(t, sc, "row", "release notes")})
	if !r.OK || m.ctx.State.Str("/selection/thread") != "t2" {
		t.Fatalf("row click: %+v selection=%q", r, m.ctx.State.Str("/selection/thread"))
	}
	// select on the list picks a row by name.
	r = act(t, m, b, impl, "select", authtui.DriveArgs{Ref: ref(t, r.Screen, "list", "Today"), Value: "login"})
	if !r.OK || m.ctx.State.Str("/selection/thread") != "t1" {
		t.Fatalf("list select: %+v selection=%q", r, m.ctx.State.Str("/selection/thread"))
	}

	// press: keys by the web's names; tab moves focus like the person's tab.
	before := m.ctx.Focus
	r = act(t, m, b, lead, "press", authtui.DriveArgs{Key: "Tab"})
	if !r.OK || m.ctx.Focus == before {
		t.Fatalf("press Tab: %+v focus %q → %q", r, before, m.ctx.Focus)
	}
	if r = act(t, m, b, lead, "press", authtui.DriveArgs{Key: "hyper+q"}); r.OK {
		t.Fatalf("an unknown key fails: %+v", r)
	}

	// a ref from an older screen is stale.
	r = act(t, m, b, lead, "click", authtui.DriveArgs{Ref: "e99"})
	if r.OK || r.Error != "stale ref e99: look again" {
		t.Fatalf("stale: %+v", r)
	}
	// a button doesn't take text.
	sc = act(t, m, b, lead, "look", authtui.DriveArgs{}).Screen
	if r = act(t, m, b, lead, "type", authtui.DriveArgs{Ref: ref(t, sc, "button", "Archive"), Text: "x"}); r.OK {
		t.Fatalf("typing into a button: %+v", r)
	}

	// navigate: another workspace by name; a missing one says what there is.
	r = act(t, m, b, lead, "navigate", authtui.DriveArgs{Workspace: "second"})
	if !r.OK || r.Screen.Workspace != "Second" || !strings.Contains(r.Screen.Text, "second space") {
		t.Fatalf("navigate: %+v", r)
	}
	if r = act(t, m, b, lead, "navigate", authtui.DriveArgs{Workspace: "Nope"}); r.OK || !strings.Contains(r.Error, "Inbox, Second") {
		t.Fatalf("navigate nowhere: %+v", r)
	}
	if r = act(t, m, b, lead, "navigate", authtui.DriveArgs{Route: "/t/1"}); r.OK || !strings.Contains(r.Error, "no routes") {
		t.Fatalf("a route of a workspace without routes: %+v", r)
	}

	// release: no screen, and the cursor goes.
	r = act(t, m, b, impl, "release", authtui.DriveArgs{})
	if !r.OK || r.Screen != nil {
		t.Fatalf("release: %+v", r)
	}
	if _, ok := driveOf(m).cursors[impl.ID]; ok {
		t.Fatal("the released agent's cursor stays")
	}
	if r = act(t, m, b, lead, "fly", authtui.DriveArgs{}); r.OK {
		t.Fatalf("unknown action: %+v", r)
	}
}

func TestDriveCommandsTakeTurnsAndCancel(t *testing.T) {
	m, b := driveModel(t, 120, 30)
	act(t, m, b, lead, "look", authtui.DriveArgs{})
	driveAim = time.Hour // the first command waits on its cursor: the second queues behind it
	s := driveOf(m)
	send := func(c authtui.DriveCommand) tea.Cmd {
		data, _ := json.Marshal(c)
		_, cmd := driveUpdate(m, driveEventMsg{authtui.SSE{Name: "drive", Data: string(data)}})
		return cmd
	}
	n := len(b.results)
	send(authtui.DriveCommand{ID: "a", Agent: impl, Action: "click", Args: authtui.DriveArgs{Ref: "e7"}})
	send(authtui.DriveCommand{ID: "b", Agent: lead, Action: "look"})
	if s.job == nil || s.job.cmd.ID != "a" || len(s.queue) != 1 || len(b.results) != n {
		t.Fatalf("one at a time: job=%+v queue=%d", s.job, len(s.queue))
	}
	if s.driving() != 2 {
		t.Fatalf("two agents on the screen: %d", s.driving())
	}
	// The broker gives up on the first: the second runs.
	_, cmd := driveUpdate(m, driveEventMsg{authtui.SSE{Name: "cancel", Data: `{"id":"a"}`}})
	drain(m, cmd, 0)
	if r := b.last(t); r.ID != "b" || len(b.results) != n+1 || m.ctx.State.Get("/form/archived") == true {
		t.Fatalf("after cancel: %+v archived=%v", b.results[n:], m.ctx.State.Get("/form/archived"))
	}
	// ctrl+x takes the screen back while agents drive.
	send(authtui.DriveCommand{ID: "c", Agent: impl, Action: "click", Args: authtui.DriveArgs{Ref: "e7"}})
	run(m, tea.KeyMsg{Type: tea.KeyCtrlX})
	if len(b.stops) != 1 || s.job != nil || s.driving() != 0 {
		t.Fatalf("stop: stops=%v job=%+v", b.stops, s.job)
	}
	if out := screen(m); !strings.Contains(out, "you took the screen back") {
		t.Fatalf("the status line says so:\n%s", out)
	}
}

func TestDriveCursorsOverTheFrame(t *testing.T) {
	m, b := driveModel(t, 120, 30)
	sc := act(t, m, b, lead, "look", authtui.DriveArgs{}).Screen
	act(t, m, b, impl, "click", authtui.DriveArgs{Ref: ref(t, sc, "button", "Archive")})
	act(t, m, b, lead, "click", authtui.DriveArgs{Ref: ref(t, sc, "row", "login")})
	out := screen(m)
	lines := strings.Split(out, "\n")
	find := func(s string) (int, int) {
		for y, l := range lines {
			if i := strings.Index(l, s); i >= 0 {
				return y, ansi.StringWidth(l[:i])
			}
		}
		t.Fatalf("no %q on screen:\n%s", s, out)
		return 0, 0
	}
	by, bx := find("[ Archive ]")
	cy, cx := find("▶ impl-claude")
	if cy != by || cx <= bx+len("[ Archive ]") {
		t.Errorf("impl-claude's tag is after the button on its row: button %d,%d tag %d,%d\n%s", by, bx, cy, cx, out)
	}
	ry, _ := find("Fix the login bug")
	ly, lx := find("▶ lead")
	if ly != ry || lx >= 60 {
		t.Errorf("the lead's tag is on the row it clicked, in the left panel: row %d tag %d,%d\n%s", ry, ly, lx, out)
	}
	if !strings.Contains(lines[len(lines)-1], "● 2 agents driving · ctrl+x stops") {
		t.Errorf("status line: %q", lines[len(lines)-1])
	}
	// Typing shows the pencil.
	s := driveOf(m)
	s.cursors[impl.ID].typing = true
	if !strings.Contains(screen(m), "▶ impl-claude ✎") {
		t.Errorf("typing tag:\n%s", screen(m))
	}
	// Cursors fade after their last action.
	for _, c := range s.cursors {
		c.at = time.Now().Add(-driveShow)
	}
	if out := screen(m); strings.Contains(out, "▶") || strings.Contains(out, "driving") {
		t.Errorf("faded:\n%s", out)
	}
}

func TestDriveCursorColours(t *testing.T) {
	mint := lipgloss.Color("#4fd1a5")
	if c := cursorColor(lead, mint); c != mint {
		t.Errorf("the lead is mint: %v", c)
	}
	a, b := cursorColor(impl, mint), cursorColor(impl, mint)
	if a != b || a == mint {
		t.Errorf("a helper's colour is stable and not the lead's: %v %v", a, b)
	}
	// FNV-1a 32 over the agent's id, mod the palette (the web hashes the same way).
	if got := cursorHash("a"); got != 0xe40c292c {
		t.Errorf("fnv1a(a) = %#x", got)
	}
	seen := map[lipgloss.TerminalColor]bool{}
	for _, id := range []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8"} {
		seen[cursorColor(authtui.DriveAgent{ID: id, Kind: "helper"}, mint)] = true
	}
	if len(seen) < 4 {
		t.Errorf("helpers spread over the palette: %d colours", len(seen))
	}
}

func TestDriveParseKey(t *testing.T) {
	for in, want := range map[string]string{
		"Enter": "enter", "Escape": "esc", "Tab": "tab", "shift+Tab": "shift+tab", "ArrowDown": "down", "ArrowLeft": "left",
		"PageDown": "pgdown", "PageUp": "pgup", "mod+k": "ctrl+k", "ctrl+c": "ctrl+c", "a": "a", "shift+a": "A", "alt+x": "alt+x",
		"Backspace": "backspace", "Space": " ", "F5": "f5", "Home": "home", "?": "?",
	} {
		k, err := parseKey(in)
		if err != nil || k.String() != want {
			t.Errorf("parseKey(%q) = %q, %v; want %q", in, k.String(), err, want)
		}
	}
	for _, in := range []string{"", "hyper+a", "NotAKey"} {
		if _, err := parseKey(in); err == nil {
			t.Errorf("parseKey(%q) should fail", in)
		}
	}
}

// TestDriveOverHTTP runs the TUI as a program against a fake broker: the stream says hello and
// sends commands; the TUI posts its state and each result.
func TestDriveOverHTTP(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	zone.NewGlobal()
	noPacing(t)
	cmds := make(chan string, 4)
	type post struct {
		path string
		body map[string]any
	}
	posts := make(chan post, 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/next/drive/stream":
			if r.URL.Query().Get("device") != "terminal" || r.URL.Query().Get("client") == "" {
				http.Error(w, "bad", 400)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			bw := bufio.NewWriter(w)
			fmt.Fprintf(bw, "event: hello\ndata: {\"client\":%q}\n\n: ping\n\n", r.URL.Query().Get("client"))
			bw.Flush()
			w.(http.Flusher).Flush()
			for {
				select {
				case <-r.Context().Done():
					return
				case c := <-cmds:
					fmt.Fprintf(bw, "event: drive\ndata: %s\n\n", c)
					bw.Flush()
					w.(http.Flusher).Flush()
				}
			}
		case "/api/next/drive/state", "/api/next/drive/result", "/api/next/drive/stop":
			var body map[string]any
			b, _ := io.ReadAll(r.Body)
			json.Unmarshal(b, &body)
			posts <- post{r.URL.Path, body}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	api := &fakeAPI{st: authtui.WorkspaceState{Rev: 1, Cursor: 1, Doc: json.RawMessage(driveDoc)}}
	m := New(httpBroker{api, authtui.NewClient(srv.URL)}, Options{})
	p := tea.NewProgram(m, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer())
	done := make(chan struct{})
	go func() { p.Run(); close(done) }()
	defer func() { driveOf(m).cancel(); p.Quit(); <-done }()
	p.Send(tea.WindowSizeMsg{Width: 120, Height: 30})

	next := func(path string) map[string]any {
		t.Helper()
		for {
			select {
			case x := <-posts:
				if x.path == path {
					return x.body
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("no POST %s", path)
			}
		}
	}
	if st := next("/api/next/drive/state"); st["visible"] != true || st["client"] == "" {
		t.Fatalf("state on hello: %v", st)
	}
	cmds <- `{"id":"d-1","agent":{"id":"lead1","name":"lead","kind":"lead"},"action":"look","args":{}}`
	r := next("/api/next/drive/result")
	sc, _ := r["screen"].(map[string]any)
	if r["id"] != "d-1" || r["ok"] != true || sc["device"] != "terminal" || sc["workspace"] != "Inbox" {
		t.Fatalf("look result: %v", r)
	}
	var archive string
	for _, e := range sc["elements"].([]any) {
		el := e.(map[string]any)
		if el["name"] == "Archive" {
			archive = el["ref"].(string)
		}
	}
	cmds <- `{"id":"d-2","agent":{"id":"t7","name":"impl-claude","kind":"helper"},"action":"click","args":{"ref":"` + archive + `"},"timeoutMs":30000}`
	if r := next("/api/next/drive/result"); r["id"] != "d-2" || r["ok"] != true {
		t.Fatalf("click result: %v", r)
	}
	cmds <- `{"id":"d-3","agent":{"id":"t7","name":"impl-claude","kind":"helper"},"action":"click","args":{"ref":"e404"}}`
	if r := next("/api/next/drive/result"); r["id"] != "d-3" || r["ok"] != false || r["error"] != "stale ref e404: look again" {
		t.Fatalf("stale result: %v", r)
	}
	p.Send(tea.KeyMsg{Type: tea.KeyCtrlX})
	if st := next("/api/next/drive/stop"); st["client"] == "" {
		t.Fatalf("stop: %v", st)
	}
}

// httpBroker is the fake authority with a real client for the drive endpoints.
type httpBroker struct {
	*fakeAPI
	c *authtui.Client
}

func (h httpBroker) DriveStream(ctx context.Context, client, device string, fn func(authtui.SSE)) error {
	return h.c.DriveStream(ctx, client, device, fn)
}
func (h httpBroker) DriveState(s authtui.DriveState) error   { return h.c.DriveState(s) }
func (h httpBroker) DriveResult(r authtui.DriveResult) error { return h.c.DriveResult(r) }
func (h httpBroker) DriveStop(client string) error           { return h.c.DriveStop(client) }

// shotDoc is a workspace for the screenshot: threads, the selected thread's conversation, a form.
const shotDoc = `{"workspaces":[{"name":"Inbox","layout":{"split":"row","sizes":[30,40,30],"children":["list","chat","form"]},"panels":{
 "list":{"title":"Threads","spec":{"root":"tl","elements":{"tl":{"type":"ThreadList","props":{"title":"Today"}}}}},
 "chat":{"title":"Conversation","spec":{"root":"c","elements":{"c":{"type":"Chat","props":{}}}}},
 "form":{"title":"Compose","spec":{"root":"s","elements":{
   "s":{"type":"Stack","children":["h","f","t","p","b"]},
   "h":{"type":"Heading","props":{"text":"Write a note"}},
   "f":{"type":"TextField","props":{"label":"Subject","placeholder":"What about?","value":{"$bindState":"/form/subject"}}},
   "t":{"type":"Toggle","props":{"label":"Urgent","value":{"$bindState":"/form/urgent"}}},
   "p":{"type":"Picker","props":{"label":"Tone","options":["Calm","Direct","Warm"],"value":{"$bindState":"/form/tone"}}},
   "b":{"type":"Button","props":{"label":"Archive","variant":"primary"},"on":{"press":{"action":"setState","params":{"statePath":"/form/archived","value":true}}}}}}}}}]}`

// TestDriveShot writes a frame of two agents driving the built-in workspace, in colour, for a
// screenshot (web/scripts/term-shot.mjs): RUX_DRIVE_SHOT=/tmp/drive.ansi go test -run TestDriveShot.
func TestDriveShot(t *testing.T) {
	out := os.Getenv("RUX_DRIVE_SHOT")
	if out == "" {
		t.Skip("RUX_DRIVE_SHOT is not set")
	}
	m, b := driveModel(t, 160, 40)
	lipgloss.SetColorProfile(termenv.TrueColor)
	var d wsspec.Doc
	json.Unmarshal([]byte(shotDoc), &d)
	m.doc, m.local = d, false
	m.View()
	sc := act(t, m, b, lead, "look", authtui.DriveArgs{}).Screen
	for _, e := range sc.Elements {
		t.Logf("%s %s %q =%q @%s", e.Ref, e.Role, e.Name, e.Value, e.Panel)
	}
	sc = act(t, m, b, lead, "click", authtui.DriveArgs{Ref: ref(t, sc, "row", "release notes")}).Screen
	act(t, m, b, impl, "type", authtui.DriveArgs{Ref: ref(t, sc, "textbox", "Subject"), Text: "Release notes for v0.9"})
	driveOf(m).cursors[impl.ID].typing = true // mid-typing, as the person sees it
	os.WriteFile(out, []byte(m.View()), 0o644)
	look, _ := json.MarshalIndent(act(t, m, b, lead, "look", authtui.DriveArgs{}).Screen, "", "  ")
	os.WriteFile(strings.TrimSuffix(out, ".ansi")+"-screen.json", look, 0o644) // what the agent reads
}
