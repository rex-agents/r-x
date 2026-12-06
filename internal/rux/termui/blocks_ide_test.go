package termui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

type fakeIDE struct {
	fakeData
	files  map[string]*FileTree
	bufs   map[string]*FileBuf
	saved  []string
	terms  []string
	reload []string
}

func (f *fakeIDE) IDEFiles(thread string, reload bool) *FileTree {
	if reload {
		f.reload = append(f.reload, "files:"+thread)
	}
	return f.files[thread]
}
func (f *fakeIDE) IDEFile(thread, path string, reload bool) *FileBuf {
	return f.bufs[thread+":"+path]
}
func (f *fakeIDE) IDESave(thread string, b *FileBuf) {
	f.saved = append(f.saved, thread+":"+b.Path+":"+strings.Join(b.Lines, "\n"))
	b.Dirty, b.Status = false, "saved"
}
func (f *fakeIDE) IDETerm(target string, w, h int, focused bool) (string, []string) {
	f.terms = append(f.terms, target)
	return "guest rux-t1", []string{"$ echo hi", "hi"}
}

func ideDoc(t *testing.T) wsspec.Doc {
	t.Helper()
	var d wsspec.Doc
	err := json.Unmarshal([]byte(`{"workspaces":[{"id":"ide","name":"IDE",
	  "layout":{"split":"row","sizes":[30,70],"children":["files",{"split":"column","sizes":[60,40],"children":["code","term"]}]},
	  "panels":{
	    "files":{"title":"Files","spec":{"root":"f","elements":{"f":{"type":"FileExplorer","props":{}}}}},
	    "code":{"title":"Code","spec":{"root":"e","elements":{"e":{"type":"CodeEditor","props":{}}}}},
	    "term":{"title":"Shell","spec":{"root":"s","elements":{"s":{"type":"Terminal","props":{"target":"thread"}}}}}}}]}`), &d)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func newFakeIDE() *fakeIDE {
	return &fakeIDE{fakeData: fixtureData(),
		files: map[string]*FileTree{"t1": {Root: "/work/r-x", Paths: []string{"README.md", "cmd/rux/main.go", "go.mod", "internal/a.go"}}},
		bufs: map[string]*FileBuf{
			"t1:cmd/rux/main.go": {Path: "cmd/rux/main.go", Lines: []string{"package main", "", "func main() {", "\tprintln(\"hi\")", "}"}},
		}}
}

func TestIDEBlocks(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	f := newFakeIDE()
	d := ideDoc(t)
	c := NewCtx(f, nil)
	out := frame(t, c, d, 0, 160, 40)
	if !strings.Contains(out, "Select a thread to browse its files") || !strings.Contains(out, "Select a thread, then open a file") {
		t.Fatalf("no thread yet:\n%s", out)
	}
	c.State.Set("/selection/thread", "t1")
	out = frame(t, c, d, 0, 160, 40)
	for _, want := range []string{"r-x", "▸ cmd/", "▸ internal/", "README.md", "go.mod", "guest rux-t1", "$ echo hi", "Open a file in the files"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	if len(f.terms) == 0 || f.terms[len(f.terms)-1] != "thread:t1" {
		t.Fatalf("terminal target: %v", f.terms)
	}
	if strings.Index(out, "cmd/") > strings.Index(out, "README.md") {
		t.Fatalf("folders should come first:\n%s", out)
	}

	// Open cmd/, then cmd/rux/, then main.go.
	c.Focus = "files/f"
	if ok, _ := c.Key("enter"); !ok {
		t.Fatal("enter on a folder")
	}
	out = frame(t, c, d, 0, 160, 40)
	if !strings.Contains(out, "▾ cmd/") || !strings.Contains(out, "▸ rux/") {
		t.Fatalf("cmd/ should be open:\n%s", out)
	}
	c.Key("down")
	c.Key("enter")
	c.Key("down")
	_, acts := c.Key("enter")
	if len(acts) != 0 || c.State.Str("/ide/file") != "cmd/rux/main.go" || c.State.Str("/ide/thread") != "t1" {
		t.Fatalf("enter on a file: %v, /ide/file %q", acts, c.State.Str("/ide/file"))
	}
	out = frame(t, c, d, 0, 160, 40)
	for _, want := range []string{"main.go · 5 lines · go", "  1 package main", "  3 func main() {", `  4     println("hi")`} {
		if !strings.Contains(out, want) {
			t.Fatalf("editor missing %q:\n%s", want, out)
		}
	}
	// left goes back to the parent folder.
	c.Key("left")
	c.Key("left")
	if c.Local["files/f"] != 1 || c.dirOpen(c.nodes["files/f"], "cmd/rux") {
		t.Fatalf("left: cursor %d", c.Local["files/f"])
	}
	c.Key("r")
	if len(f.reload) != 1 {
		t.Fatalf("r should reload the list: %v", f.reload)
	}
}

func TestCodeEditorEditing(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	f := newFakeIDE()
	d := ideDoc(t)
	c := NewCtx(f, nil)
	c.State.Set("/selection/thread", "t1")
	c.State.Set("/ide/file", "cmd/rux/main.go")
	frame(t, c, d, 0, 160, 40)
	c.Focus = "code/e"
	if c.Captures() || c.Typing() {
		t.Fatal("viewing shouldn't capture keys")
	}
	if ok, _ := c.Key("down"); !ok || c.Local["code/e#top"] != 1 {
		t.Fatalf("down scrolls: top %d", c.Local["code/e#top"])
	}
	c.Key("home")
	c.Key("i")
	if !c.Captures() {
		t.Fatal("i should start editing")
	}
	out := frame(t, c, d, 0, 160, 40)
	if !strings.Contains(out, "EDIT") {
		t.Fatalf("edit mode header:\n%s", out)
	}
	b := f.bufs["t1:cmd/rux/main.go"]
	for _, k := range []string{"down", "down", "end", "enter", "x", ":", "=", "1", "tab", "q"} {
		c.Key(k)
	}
	if got := b.Lines[3]; got != "x:=1\tq" || !b.Dirty || len(b.Lines) != 6 {
		t.Fatalf("after typing: %q (dirty %v, %d lines)", b.Lines, b.Dirty, len(b.Lines))
	}
	for range 3 {
		c.Key("backspace")
	}
	c.Key("home")
	c.Key("backspace") // joins with the line above
	if b.Lines[2] != "func main() {x:=" || len(b.Lines) != 5 {
		t.Fatalf("after backspace: %q", b.Lines)
	}
	c.Key("ctrl+s")
	if len(f.saved) != 1 || !strings.Contains(f.saved[0], "func main() {x:=\n\tprintln") || b.Dirty {
		t.Fatalf("save: %v", f.saved)
	}
	c.Key("esc")
	if c.Captures() {
		t.Fatal("esc should stop editing")
	}
	// Enter keeps the indent.
	c.Key("i")
	c.setCursor(c.nodes["code/e"], 3, 15)
	c.Key("enter")
	if b.Lines[4] != "\t" {
		t.Fatalf("indent: %q", b.Lines)
	}
}

func TestCodeEditorHighlightsAndCleans(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	b := &FileBuf{Path: "x.go", Lines: []string{"package main // \x1b[31mred", "func f() {}"}}
	hl := highlight(b, "x.go", ResolveTheme(nil, true).Syntax)
	if len(hl) != 2 {
		t.Fatalf("lines: %d", len(hl))
	}
	line := drawSegs(hl[0], 0, 80, -1)
	if strings.Contains(line, "\x1b[31m") || !strings.Contains(line, "·[31mred") {
		t.Fatalf("control characters should be drawn, not sent: %q", line)
	}
	if !strings.Contains(line, "\x1b[") {
		t.Fatalf("no colors: %q", line)
	}
	// The cursor past the end of a line is a reversed blank.
	lipgloss.SetColorProfile(termenv.Ascii)
	if got := drawSegs([]seg{{text: "ab"}}, 0, 10, 2); got != "ab " {
		t.Fatalf("cursor at the end: %q", got)
	}
	if got := drawSegs([]seg{{text: "a\tb"}}, 0, 10, -1); got != "a   b" {
		t.Fatalf("tabs: %q", got)
	}
	if got := drawSegs([]seg{{text: "abcdefgh"}}, 2, 3, -1); got != "cde" {
		t.Fatalf("panned: %q", got)
	}
}

func TestTerminalCaptures(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	f := newFakeIDE()
	d := ideDoc(t)
	c := NewCtx(f, nil)
	c.State.Set("/selection/thread", "t1")
	frame(t, c, d, 0, 160, 40)
	c.Focus = "term/s"
	if !c.Captures() || !c.Typing() || c.FocusedTerm() != "thread:t1" {
		t.Fatalf("terminal: captures %v, target %q", c.Captures(), c.FocusedTerm())
	}
	out := frame(t, c, d, 0, 160, 40)
	if !strings.Contains(out, "ctrl+] leaves") {
		t.Fatalf("the way out should show:\n%s", out)
	}
}
