package termui

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

var update = flag.Bool("update", false, "rewrite the golden files")

var now = time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

type fakeData struct{ threads []authapi.ThreadSummary }

func (f fakeData) Threads() []authapi.ThreadSummary { return f.threads }
func (f fakeData) Projects() []Project {
	return []Project{{ID: "r-x", Name: "r-x", Repo: "rex-agents/r-x", Threads: 3, Working: 1}, {ID: "web", Name: "web", Threads: 1}}
}
func (f fakeData) Now() time.Time { return now }
func (f fakeData) Chat(id string, w, h int, focused bool) string {
	lines := []string{"you: what's the status of " + id + "?", "agent: tests pass; opening the PR."}
	for len(lines) < h-1 {
		lines = append(lines, "")
	}
	return strings.Join(append(lines[:h-1], "> message…"), "\n")
}

var fixtureMetrics = func() *Metrics {
	var m Metrics
	json.Unmarshal([]byte(`{"turns_total":420,
	  "days":[{"label":"Nov 22","turns":12},{"label":"Nov 23","turns":30},{"label":"Nov 24","turns":18},{"label":"Nov 25","turns":44},{"label":"Nov 26","turns":25},{"label":"Nov 27","turns":51},{"label":"Nov 28","turns":38}],
	  "hours":[{"label":"13:00","turns":2},{"label":"18:00","turns":6},{"label":"23:00","turns":1},{"label":"04:00","turns":0},{"label":"09:00","turns":9},{"label":"12:00","turns":4}],
	  "projects":[{"project":"rex-agents/r-x","turns":300},{"project":"rex-agents/web","turns":120}],
	  "usage":{"windows":[{"name":"five_hour","pct":42,"resets":"2026-12-05T14:00:00Z"},{"name":"seven_day","pct":81,"resets":"2026-12-08T12:00:00Z"}]},
	  "hosts":[{"host":"mac-studio","labels":["06:00","09:00","12:00"],"load":[20,35,60,40,55],"mem":[50,52,58,61,60],"guests":[1,2,3,3,2],"samples":40}]}`), &m)
	return &m
}()

var fixtureHistory = func() *History {
	var h History
	json.Unmarshal([]byte(`{"cursor":2,"entries":[{"v":1,"at":"2026-12-05T10:00:00Z","by":"you","label":"Today"},{"v":2,"at":"2026-12-05T11:30:00Z","by":"composer","who":"claude","label":"A review workspace"}]}`), &h)
	return &h
}()

func (f fakeData) Overview() *Overview {
	var o Overview
	json.Unmarshal([]byte(`{"host":{"name":"mac-studio","cpus":10,"mem_bytes":68719476736,"load":[4.2,3.1,2.0]},
	  "guests":[{"name":"rux-t1","phase":"running","cpu":55,"mem_bytes":2147483648,"thread_title":"Fix the login bug","streaming":true},{"name":"rux-t3","phase":"stopped"}]}`), &o)
	return &o
}
func (f fakeData) Metrics() *Metrics { return fixtureMetrics }
func (f fakeData) History() *History { return fixtureHistory }
func (f fakeData) Live() []LivePoint {
	return []LivePoint{{1, 0, 1, 1.2}, {2, 1, 2, 2.5}, {2, 1, 2, 3.0}, {1, 1, 2, 4.2}}
}

func fixtureData() fakeData {
	at := func(m int) string { return now.Add(-time.Duration(m) * time.Minute).Format(time.RFC3339) }
	return fakeData{threads: []authapi.ThreadSummary{
		{ID: "t1", Title: "Fix the login bug", Project: "r-x", Branch: "fix/login", Status: "working", Updated: at(2), Cost: 1.25, Model: "opus",
			SubAgents: []authapi.SubAgentSummary{{ID: "s1", Name: "scout-1", Status: "working"}}},
		{ID: "t2", Title: "Write the release notes", Project: "r-x", Status: "waiting", Updated: at(30)},
		{ID: "t3", Title: "Landing page copy", Project: "web", Status: "idle", Updated: at(60 * 5)},
		{ID: "lead1", Title: "jarvis", Kind: "lead", Status: "waiting", Updated: at(1), Model: "opus", Cost: 3.5,
			Decision: &authapi.Decision{ID: "d1", Question: "Which branch should I keep?", Options: []authapi.DecisionOption{{ID: "a", Label: "fix/login (tests pass)"}, {ID: "b", Label: "fix/login-alt"}}, Default: "a"}},
		{ID: "t4", Title: "Old spike", Project: "r-x", Status: "archived", Archived: true, Updated: at(60 * 48)},
	}}
}

func loadGuide(t *testing.T) *wsspec.Guide {
	t.Helper()
	b, err := os.ReadFile("../web/next/guide.json")
	if err != nil {
		t.Fatalf("guide.json: %v", err)
	}
	g, err := wsspec.ParseGuide(b)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func loadDoc(t *testing.T, name string) wsspec.Doc {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var d wsspec.Doc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// frame renders a workspace as plain text (no colors) at w×h.
func frame(t *testing.T, c *Ctx, d wsspec.Doc, ws int, w, h int) string {
	t.Helper()
	lines := c.Workspace(d.Theme, d.Workspaces[ws], w, h, true)
	c.SettleFocus()
	if len(lines) != h {
		t.Fatalf("%dx%d: got %d lines", w, h, len(lines))
	}
	for i, l := range lines {
		if lw := ansi.StringWidth(l); lw != w {
			t.Fatalf("%dx%d: line %d is %d wide: %q", w, h, i, lw, ansi.Strip(l))
		}
		lines[i] = strings.TrimRight(ansi.Strip(l), " ")
	}
	return strings.Join(lines, "\n") + "\n"
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name+".txt")
	if *update {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/rux/termui -update)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs from the golden file (go test -update to accept):\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

// TestGoldenWorkspaces renders /next workspace documents at a compact and a wide terminal size.
func TestGoldenWorkspaces(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	g := loadGuide(t)
	for _, f := range []struct{ file, name string }{{"command-center.json", "command-center"}, {"dashboard.json", "dashboard"}, {"", "today"}} {
		var d wsspec.Doc
		if f.file == "" {
			d = Default()
		} else {
			d = loadDoc(t, f.file)
		}
		for wi, ws := range d.Workspaces {
			for _, sz := range [][2]int{{80, 24}, {160, 48}} {
				c := NewCtx(fixtureData(), g)
				c.State.Set("/selection/thread", "t1")
				c.State.Set("/counts/waiting", 1)
				frame(t, c, d, wi, sz[0], sz[1]) // a first frame finds the focusables
				name := fmt.Sprintf("%s-%d-%dx%d", f.name, wi, sz[0], sz[1])
				golden(t, name, frame(t, c, d, wi, sz[0], sz[1]))
				if len(c.Problems) > 0 {
					t.Errorf("%s: %v", ws.Name, c.Problems)
				}
			}
		}
	}
}

// TestFixturesAreValidCatalogDocuments checks the fixtures and the default workspaces with the
// same validator the server uses on what agents write, so they render in /next too.
func TestFixturesAreValidCatalogDocuments(t *testing.T) {
	g := loadGuide(t)
	docs := map[string]wsspec.Doc{"default": Default(), "command-center": loadDoc(t, "command-center.json"), "dashboard": loadDoc(t, "dashboard.json")}
	for name, d := range docs {
		for _, w := range d.Workspaces {
			for pid, p := range w.Panels {
				for key, el := range p.Spec.Elements {
					if !g.Known(el.Type) {
						t.Errorf("%s/%s/%s: unknown block %q", name, pid, key, el.Type)
					}
					if probs := g.CheckProps(el); len(probs) > 0 {
						t.Errorf("%s/%s/%s: %v", name, pid, key, probs)
					}
				}
			}
		}
	}
}

// TestEveryCatalogBlockHasATerminalForm fails when the web catalog gains a block the terminal
// neither renders nor degrades: add it to blocks_*.go.
func TestEveryCatalogBlockHasATerminalForm(t *testing.T) {
	for _, b := range loadGuide(t).Blocks {
		if !Has(b) {
			t.Errorf("catalog block %q has no terminal form (internal/rux/termui/blocks_*.go)", b)
		}
	}
}

func TestFocusSelectionAndStack(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	d := Default()
	c := NewCtx(fixtureData(), nil)
	frame(t, c, d, 0, 160, 40)
	if c.FocusedType() != "ThreadList" {
		t.Fatalf("first focus: %q (%v)", c.FocusedType(), c.Focusables())
	}
	if ok, _ := c.Key("down"); !ok {
		t.Fatal("down on the list")
	}
	_, acts := c.Key("enter")
	if len(acts) != 1 || acts[0].Name != "selectThread" || c.State.Str("/selection/thread") != "t2" {
		t.Fatalf("enter: %v, selection %q", acts, c.State.Str("/selection/thread"))
	}
	out := frame(t, c, d, 0, 160, 40)
	if !strings.Contains(out, "status of t2") || !strings.Contains(out, "Write the release notes") {
		t.Fatalf("the chat and info should follow the selection:\n%s", out)
	}
	c.MoveFocus(1)
	if c.FocusedType() != "Chat" || !c.Typing() {
		t.Fatalf("tab to the chat: %q", c.FocusedType())
	}

	// Compact: the SplitView is a navigation stack; enter pushes the chat, esc pops it.
	c = NewCtx(fixtureData(), nil)
	out = frame(t, c, d, 0, 80, 24)
	if strings.Contains(out, "agent: tests pass") {
		t.Fatalf("compact should show the sidebar first:\n%s", out)
	}
	c.Key("enter")
	out = frame(t, c, d, 0, 80, 24)
	if !strings.Contains(out, "status of t1") || c.FocusedType() != "Chat" {
		t.Fatalf("enter should push the chat (focus %q):\n%s", c.FocusedType(), out)
	}
	if !c.Back() {
		t.Fatal("esc should pop the stack")
	}
	out = frame(t, c, d, 0, 80, 24)
	if !strings.Contains(out, "Fix the login bug") || c.FocusedType() != "ThreadList" {
		t.Fatalf("back to the list (focus %q):\n%s", c.FocusedType(), out)
	}
}

func TestButtonsAndStateActions(t *testing.T) {
	d := wsspec.Doc{}
	json.Unmarshal([]byte(`{"workspaces":[{"name":"W","layout":"p","panels":{"p":{"title":"P","spec":{"root":"s","elements":{
	  "s":{"type":"Stack","children":["b","t","m"]},
	  "b":{"type":"Button","props":{"label":"Go"},"on":{"press":[{"action":"setState","params":{"path":"/n","value":5}},{"action":"askAgent","params":{"prompt":"make it calm"}}]}},
	  "t":{"type":"Toggle","props":{"label":"Dark","value":{"$bindState":"/dark"}}},
	  "m":{"type":"Metric","props":{"label":"N","value":{"$state":"/n"}},"visible":{"$state":"/dark"}}}}}}}]}`), &d)
	c := NewCtx(nil, nil)
	frame(t, c, d, 0, 60, 12)
	_, acts := c.Key("enter")
	if c.State.Get("/n") != 5.0 || len(acts) != 1 || acts[0].Name != "askAgent" || acts[0].Params["prompt"] != "make it calm" {
		t.Fatalf("press: n=%v acts=%v", c.State.Get("/n"), acts)
	}
	if out := frame(t, c, d, 0, 60, 12); strings.Contains(out, "N") && strings.Contains(out, "5") {
		t.Fatalf("the metric is hidden until /dark:\n%s", out)
	}
	c.MoveFocus(1)
	c.Key("space")
	if out := frame(t, c, d, 0, 60, 12); !strings.Contains(out, "[✓] Dark") || !strings.Contains(out, "5") {
		t.Fatalf("toggle should bind /dark and show the metric:\n%s", out)
	}
}

func TestThemeColors(t *testing.T) {
	// 16 colors: hues keep their names.
	for hex, want := range map[string]int{"#7aa2ff": 12, "#3a5bd9": 4, "#4ce06b": 2, "#9df5ad": 10, "#c4302b": 1, "#e5b53c": 3, "#888888": 8, "#cccccc": 7, "#111111": 0, "#b4441c": 1} {
		if got := ansiByHue(mustHex(hex)); got != want {
			t.Errorf("ansiByHue(%s) = %d, want %d", hex, got, want)
		}
	}
	for hex, want := range map[string]int{"#000000": 16, "#ffffff": 231, "#ff0000": 196, "#808080": 244} {
		if got := nearest256(mustHex(hex)); got != want {
			t.Errorf("nearest256(%s) = %d, want %d", hex, got, want)
		}
	}
	// A light theme in a dark terminal: text follows the terminal, the accent is lifted to 3:1.
	var paper map[string]any
	json.Unmarshal([]byte(Presets["parchment"]), &paper)
	th := ResolveTheme(paper, true)
	if _, ok := th.Text.(lipgloss.NoColor); !ok {
		t.Errorf("light theme on a dark terminal should keep the terminal's text color, got %#v", th.Text)
	}
	cc := th.Accent.(lipgloss.CompleteColor)
	if r := contrast(mustHex(cc.TrueColor), rgb{0x10, 0x10, 0x10}); r < 3 {
		t.Errorf("accent %s has contrast %.2f on a dark terminal", cc.TrueColor, r)
	}
	// The same theme in a light terminal keeps its own colors.
	th = ResolveTheme(paper, false)
	if cc := th.Accent.(lipgloss.CompleteColor); cc.TrueColor != "#b4441c" {
		t.Errorf("paper accent on light: %s", cc.TrueColor)
	}
	var term map[string]any
	json.Unmarshal([]byte(Presets["terminal"]), &term)
	if th := ResolveTheme(term, true); th.Rounded || !th.Upper || th.Density != 0 {
		t.Errorf("terminal preset: square, uppercase headings, compact: %+v", th)
	}
}

func TestSizeClasses(t *testing.T) {
	for _, c := range []struct {
		w, h int
		want string
	}{{80, 24, Compact}, {120, 20, Compact}, {120, 40, Medium}, {200, 50, Wide}} {
		if got := SizeClass(c.w, c.h); got != c.want {
			t.Errorf("SizeClass(%d, %d) = %s, want %s", c.w, c.h, got, c.want)
		}
	}
	// A workspace's phone design applies in a compact terminal.
	d := wsspec.Doc{}
	json.Unmarshal([]byte(`{"workspaces":[{"name":"W","layout":"a","panels":{"a":{"title":"Wide one","spec":{"root":"x","elements":{"x":{"type":"Text","props":{"text":"desktop"}}}}}},
	  "adapt":{"phone":{"layout":"b","panels":{"b":{"title":"Phone one","spec":{"root":"y","elements":{"y":{"type":"Text","props":{"text":"phone"}}}}}}}}}]}`), &d)
	c := NewCtx(nil, nil)
	if out := frame(t, c, d, 0, 80, 24); !strings.Contains(out, "Phone one") {
		t.Errorf("compact uses the phone design:\n%s", out)
	}
	if out := frame(t, c, d, 0, 180, 50); !strings.Contains(out, "Wide one") {
		t.Errorf("wide uses the base design:\n%s", out)
	}
}
