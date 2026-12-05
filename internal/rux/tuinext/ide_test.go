package tuinext

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/coder/websocket"
	zone "github.com/lrstanley/bubblezone"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/authtui"
)

func TestKeyBytes(t *testing.T) {
	cases := []struct {
		k    tea.KeyMsg
		app  bool
		want string
	}{
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("é")}, false, "é"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("b"), Alt: true}, false, "\x1bb"},
		{tea.KeyMsg{Type: tea.KeySpace}, false, " "},
		{tea.KeyMsg{Type: tea.KeyEnter}, false, "\r"},
		{tea.KeyMsg{Type: tea.KeyBackspace}, false, "\x7f"},
		{tea.KeyMsg{Type: tea.KeyTab}, false, "\t"},
		{tea.KeyMsg{Type: tea.KeyEsc}, false, "\x1b"},
		{tea.KeyMsg{Type: tea.KeyCtrlC}, false, "\x03"},
		{tea.KeyMsg{Type: tea.KeyCtrlD}, false, "\x04"},
		{tea.KeyMsg{Type: tea.KeyCtrlZ}, false, "\x1a"},
		{tea.KeyMsg{Type: tea.KeyCtrlBackslash}, false, "\x1c"},
		{tea.KeyMsg{Type: tea.KeyUp}, false, "\x1b[A"},
		{tea.KeyMsg{Type: tea.KeyUp}, true, "\x1bOA"},
		{tea.KeyMsg{Type: tea.KeyLeft}, false, "\x1b[D"},
		{tea.KeyMsg{Type: tea.KeyShiftTab}, false, "\x1b[Z"},
		{tea.KeyMsg{Type: tea.KeyPgDown}, false, "\x1b[6~"},
		{tea.KeyMsg{Type: tea.KeyDelete}, false, "\x1b[3~"},
		{tea.KeyMsg{Type: tea.KeyCtrlRight}, false, "\x1b[1;5C"},
		{tea.KeyMsg{Type: tea.KeyF1}, false, "\x1bOP"},
		{tea.KeyMsg{Type: tea.KeyF5}, false, "\x1b[15~"},
	}
	for _, c := range cases {
		if got := string(keyBytes(c.k, c.app)); got != c.want {
			t.Errorf("%s (app %v): %q, want %q", c.k, c.app, got, c.want)
		}
	}
}

// ideFake is the fake authority with the IDE endpoints: files from maps, shells from a
// websocket server.
type ideFake struct {
	*fakeAPI
	mu     sync.Mutex
	files  map[string]string
	saves  []string
	term   *authtui.Client
	failed bool
}

func (f *ideFake) IDEFiles(thread string) (authtui.IDEFiles, error) {
	if thread != "t1" {
		return authtui.IDEFiles{}, errors.New("no such thread")
	}
	var ps []string
	for p := range f.files {
		ps = append(ps, p)
	}
	return authtui.IDEFiles{Root: "/work/r-x", Paths: ps}, nil
}
func (f *ideFake) IDEFile(thread, path string) (authtui.IDEFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.files[path]
	if !ok {
		return authtui.IDEFile{}, errors.New("no such file")
	}
	return authtui.IDEFile{Path: path, Content: c, Size: len(c)}, nil
}
func (f *ideFake) IDESaveFile(thread, path, content string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saves = append(f.saves, path+"="+content)
	f.files[path] = content
	return nil
}
func (f *ideFake) DialTerm(target string) (*authtui.TermConn, error) { return f.term.DialTerm(target) }

const ideWorkspace = `{"workspaces":[{"name":"IDE",
  "layout":{"split":"row","sizes":[30,70],"children":["files",{"split":"column","sizes":[50,50],"children":["code","term"]}]},
  "panels":{
    "files":{"title":"Files","spec":{"root":"f","elements":{"f":{"type":"FileExplorer","props":{}}}}},
    "code":{"title":"Code","spec":{"root":"e","elements":{"e":{"type":"CodeEditor","props":{}}}}},
    "term":{"title":"Shell","spec":{"root":"s","elements":{"s":{"type":"Terminal","props":{"target":"host"}}}}}}}]}`

// pump renders and feeds the IDE's messages to the model until the screen has want.
func pump(t *testing.T, m *Model, want string) string {
	t.Helper()
	s := ideOf(m)
	deadline := time.After(5 * time.Second)
	for {
		out := screen(m)
		if strings.Contains(out, want) {
			return out
		}
		select {
		case msg := <-s.ch:
			m.Update(msg)
		case <-deadline:
			t.Fatalf("waiting for %q:\n%s", want, out)
		}
	}
}

// echoTerm is an authority's /api/next/term: hello, then every byte it gets echoed back.
func echoTerm(t *testing.T) (*httptest.Server, chan string) {
	got := make(chan string, 100)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/next/term" || r.URL.Query().Get("target") != "host" {
			http.Error(w, "bad target", 400)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		c.Write(ctx, websocket.MessageText, []byte(`{"type":"hello","label":"host test"}`))
		c.Write(ctx, websocket.MessageBinary, []byte("\x1b[32mready\x1b[0m $ "))
		for {
			typ, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			if typ == websocket.MessageText {
				got <- "ctl:" + string(data)
				continue
			}
			got <- string(data)
			if string(data) == "\x04" {
				c.Write(ctx, websocket.MessageText, []byte(`{"type":"exit","code":0}`))
				c.Close(websocket.StatusNormalClosure, "exited")
				return
			}
			c.Write(ctx, websocket.MessageBinary, data)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

func newIDEModel(t *testing.T) (*Model, *ideFake, chan string) {
	lipgloss.SetColorProfile(termenv.Ascii)
	zone.NewGlobal()
	srv, got := echoTerm(t)
	f := &ideFake{fakeAPI: &fakeAPI{st: authtui.WorkspaceState{Rev: 1, Cursor: 1, Doc: json.RawMessage(ideWorkspace)}},
		files: map[string]string{"main.go": "package main\r\n\r\nfunc main() {}\r\n", "docs/notes.md": "# Notes\n"}, term: authtui.NewClient(srv.URL)}
	m := New(f, Options{})
	run(m, tea.WindowSizeMsg{Width: 140, Height: 40})
	run(m, m.fetchWorkspace()())
	m.ctx.State.Set("/selection/thread", "t1")
	t.Cleanup(func() {
		for _, tm := range ideOf(m).terms {
			tm.close()
		}
	})
	return m, f, got
}

func TestIDEFilesOpenEditSave(t *testing.T) {
	m, f, _ := newIDEModel(t)
	pump(t, m, "▸ docs/")
	pump(t, m, "main.go")
	// Focus the explorer and open main.go (after docs/).
	m.ctx.Focus = "files/f"
	run(m, tea.KeyMsg{Type: tea.KeyDown})
	run(m, key("enter"))
	out := pump(t, m, "1 package main")
	if !strings.Contains(out, "3 func main() {}") {
		t.Fatalf("the editor should follow the explorer:\n%s", out)
	}
	// Edit: i, then text (q and tab would otherwise be the model's), ctrl+s saves.
	m.ctx.Focus = "code/e"
	run(m, key("i"))
	if !m.ctx.Captures() {
		t.Fatal("i should start editing")
	}
	for _, k := range []tea.KeyMsg{key("q"), {Type: tea.KeyTab}, {Type: tea.KeyRunes, Runes: []rune("ok\nend"), Paste: true}} {
		run(m, k)
	}
	run(m, tea.KeyMsg{Type: tea.KeyCtrlS})
	pump(t, m, "saved")
	f.mu.Lock()
	saves := f.saves
	f.mu.Unlock()
	if len(saves) != 1 || saves[0] != "main.go=q\tok\r\nendpackage main\r\n\r\nfunc main() {}\r\n" {
		t.Fatalf("saved (CRLF kept): %q", saves)
	}
	run(m, key("esc"))
	if m.ctx.Captures() {
		t.Fatal("esc should stop editing")
	}
}

func TestIDETerminalOverWebsocket(t *testing.T) {
	m, _, got := newIDEModel(t)
	out := pump(t, m, "ready $")
	if !strings.Contains(out, "host test") {
		t.Fatalf("the hello label:\n%s", out)
	}
	// The pty is sized to the block.
	select {
	case ctl := <-got:
		if !strings.HasPrefix(ctl, `ctl:{"cols":`) || !strings.Contains(ctl, `"type":"resize"`) {
			t.Fatalf("resize: %s", ctl)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no resize")
	}
	m.ctx.Focus = "term/s"
	for _, k := range []tea.KeyMsg{key("q"), key("1"), {Type: tea.KeyTab}, {Type: tea.KeyEsc}, {Type: tea.KeyCtrlC}} {
		run(m, k)
	}
	want := []string{"q", "1", "\t", "\x1b", "\x03"}
	for _, w := range want {
		select {
		case g := <-got:
			if g != w {
				t.Fatalf("sent %q, want %q", g, w)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("waiting for %q", w)
		}
	}
	pump(t, m, "ready $ q1")
	if m.ctx.FocusedTerm() != "host" {
		t.Fatal("keys shouldn't move focus off the terminal")
	}
	// ctrl+] leaves.
	run(m, tea.KeyMsg{Type: tea.KeyCtrlCloseBracket})
	if m.ctx.FocusedTerm() != "" {
		t.Fatal("ctrl+] should leave the terminal")
	}
	// The shell exits: the screen says so.
	m.ctx.Focus = "term/s"
	run(m, tea.KeyMsg{Type: tea.KeyCtrlD})
	pump(t, m, "exited (0)")
}
