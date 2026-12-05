package termui_test

// The data views drawn by the kit (termui/kit, TUIKit.dc.html), golden at the artboard's sizes.
// An external test package: it links the kit, which installs its painter (kit/termui.go). Being
// in this package's test binary, every termui test runs with the kit linked, as rux does.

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
	"github.com/rex-agents/r-x/internal/rux/termui"
	_ "github.com/rex-agents/r-x/internal/rux/termui/kit"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

var kitNow = time.Date(2026, 12, 5, 22, 45, 0, 0, time.UTC)

// kitData is the artboards' own data: TUIKit's threads, jarvis's guests.
type kitData struct{}

func (kitData) Now() time.Time { return kitNow }
func (kitData) Projects() []termui.Project {
	return []termui.Project{{ID: "p-rx", Name: "r-x"}, {ID: "p-rm", Name: "rox-macos"}, {ID: "p-hl", Name: "home-lab"}, {ID: "p-cm", Name: "chrisdmacrae.com"}}
}
func (kitData) Chat(string, int, int, bool) string { return "" }
func (kitData) Threads() []authapi.ThreadSummary {
	at := func(m int) string { return kitNow.Add(-time.Duration(m) * time.Minute).Format(time.RFC3339) }
	dec := &authapi.Decision{ID: "d", Question: "Trust the new signing certificate?"}
	return []authapi.ThreadSummary{
		{ID: "t-97", Title: "SplitView component", Project: "p-rx", Status: "running", Updated: at(12), Cost: 0.31, Step: "pnpm test --breakpoints tv"},
		{ID: "t-98", Title: "tui-next: component TUI", Project: "p-rx", Status: "running", Updated: at(120), Cost: 1.40, Step: "node renderer.ts"},
		{ID: "t-12", Title: "Decide: auto-update trust", Project: "p-rm", Status: "idle", Updated: at(3 * 1440), Cost: 0.06, Decision: dec},
		{ID: "t-41", Title: "Green theme", Project: "p-cm", Status: "idle", Updated: at(300), Cost: 0.22},
		{ID: "t-07", Title: "Stuck: Proxmox nodes", Project: "p-hl", Status: "idle", Updated: at(3 * 1440), Cost: 0.03, Decision: dec},
		{ID: "t-96", Title: "HIG component audit", Project: "p-rx", Status: "archived", Archived: true, Updated: at(1440), Cost: 0.80},
		{ID: "lead", Title: "jarvis", Kind: "lead", Status: "running", Updated: at(1)},
	}
}
func (kitData) Overview() *termui.Overview {
	var o termui.Overview
	json.Unmarshal([]byte(`{"host":{"name":"jarvis","cpus":10,"mem_bytes":17179869184,"load":[3.1,2.0,1.5]},
	  "guests":[{"name":"rux-4102","phase":"running","cpu":12,"mem_bytes":220200960,"thread_title":"SplitView component","streaming":true},
	            {"name":"rux-4110","phase":"running","cpu":9,"mem_bytes":188743680,"thread_title":"tui-next: component TUI","streaming":true},
	            {"name":"rux-2210","phase":"running","cpu":0,"mem_bytes":41943040,"thread_title":"Decide: auto-update trust"},
	            {"name":"rux-2207","phase":"running","cpu":0,"mem_bytes":39845888,"thread_title":"Stuck: Proxmox nodes"},
	            {"name":"rux-0001","phase":"stopped"}]}`), &o)
	return &o
}
func (kitData) Metrics() *termui.Metrics {
	var m termui.Metrics
	json.Unmarshal([]byte(`{"turns_total":412,
	  "days":[{"date":"2026-11-16","label":"Nov 16","turns":12},{"date":"2026-11-17","label":"Nov 17","turns":30},{"date":"2026-11-18","label":"Nov 18","turns":0},{"date":"2026-11-19","label":"Nov 19","turns":44},{"date":"2026-11-20","label":"Nov 20","turns":25},{"date":"2026-11-21","label":"Nov 21","turns":5},{"date":"2026-11-22","label":"Nov 22","turns":0},
	          {"date":"2026-11-23","label":"Nov 23","turns":38},{"date":"2026-11-24","label":"Nov 24","turns":51},{"date":"2026-11-25","label":"Nov 25","turns":20},{"date":"2026-11-26","label":"Nov 26","turns":33},{"date":"2026-11-27","label":"Nov 27","turns":9},{"date":"2026-11-28","label":"Nov 28","turns":2},{"date":"2026-11-29","label":"Nov 29","turns":0},
	          {"date":"2026-11-30","label":"Nov 30","turns":40},{"date":"2026-12-01","label":"Dec 1","turns":28},{"date":"2026-12-02","label":"Dec 2","turns":47},{"date":"2026-12-03","label":"Dec 3","turns":12},{"date":"2026-12-04","label":"Dec 4","turns":16},{"date":"2026-12-05","label":"Dec 5","turns":0}],
	  "projects":[{"project":"rex-agents/r-x","turns":300},{"project":"rex-agents/rox-macos","turns":70},{"project":"home-lab","turns":42}],
	  "usage":{"windows":[{"name":"five_hour","pct":41,"resets":"2026-12-06T00:45:00Z"},{"name":"seven_day","pct":78,"resets":"2026-12-08T12:00:00Z"}]}}`), &m)
	return &m
}
func (kitData) Live() []termui.LivePoint {
	var out []termui.LivePoint
	for i := 0; i < 40; i++ {
		out = append(out, termui.LivePoint{Working: 2, Waiting: 2, Guests: 4, Load: 2 + float64((i*7)%9)/3})
	}
	return out
}
func (kitData) History() *termui.History { return nil }

// Read answers sources' reads from the artboards' data (termui.Reader).
func (k kitData) Read(url string) (any, bool, string, time.Time) {
	v, ok := termui.FixtureReads(k.Threads(), k.Projects(), k.Overview(), k.Metrics())[url]
	if !ok {
		return nil, true, "404 not in the fixture", kitNow
	}
	return v, true, "", kitNow
}

func kitGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name+".txt")
	if f := flag.Lookup("update"); f != nil && f.Value.String() == "true" {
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

func kitFrame(t *testing.T, c *termui.Ctx, d wsspec.Doc, ws, w, h int) string {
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

// kitGuide is guide.json: the data catalog the views' sources read.
func kitGuide(t *testing.T) *wsspec.Guide {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "web", "next", "guide.json"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := wsspec.ParseGuide(b)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func dataDoc(t *testing.T) wsspec.Doc {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	var d wsspec.Doc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// TestDataViewsGolden draws the data views' workspaces (testdata/data.json: the diff, a run log,
// the threads table and a log; the board, processes, health and sources) at TUIKit's 160×40 and
// at 80×24.
func TestDataViewsGolden(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	d := dataDoc(t)
	for wi, ws := range d.Workspaces {
		for _, sz := range [][2]int{{160, 40}, {80, 24}} {
			c := termui.NewCtx(kitData{}, kitGuide(t))
			kitFrame(t, c, d, wi, sz[0], sz[1])
			name := fmt.Sprintf("data-%d-%dx%d", wi, sz[0], sz[1])
			got := kitFrame(t, c, d, wi, sz[0], sz[1])
			kitGolden(t, name, got)
			if len(c.Problems) > 0 {
				t.Errorf("%s: %v", ws.Name, c.Problems)
			}
		}
	}
}

// TestDataViewsKeys: s sorts a table, ⏎ selects its thread; arrows move on a board and ⏎ selects.
func TestDataViewsKeys(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	d := dataDoc(t)
	c := termui.NewCtx(kitData{}, kitGuide(t))
	kitFrame(t, c, d, 0, 160, 40)
	for i := 0; i < 8 && c.FocusedType() != "Table"; i++ {
		c.MoveFocus(1)
	}
	if c.FocusedType() != "Table" {
		t.Fatalf("no table to focus: %v", c.Focusables())
	}
	out := kitFrame(t, c, d, 0, 160, 40)
	if !strings.Contains(out, "sort: status ▴") {
		t.Fatalf("the table starts sorted by status:\n%s", out)
	}
	c.Key("s")
	if out = kitFrame(t, c, d, 0, 160, 40); !strings.Contains(out, "sort: thread ▴") {
		t.Errorf("s sorts by the first column:\n%s", out)
	}
	c.Key("down")
	if _, acts := c.Key("enter"); len(acts) != 1 || acts[0].Name != "selectThread" {
		t.Errorf("enter on a row: %v", acts)
	}
	c = termui.NewCtx(kitData{}, kitGuide(t))
	kitFrame(t, c, d, 1, 160, 40)
	for i := 0; i < 8 && c.FocusedType() != "Kanban"; i++ {
		c.MoveFocus(1)
	}
	c.Key("right")
	if _, acts := c.Key("enter"); len(acts) != 1 || acts[0].Params["threadId"] != "t-41" {
		t.Errorf("right then enter selects the next lane's first card (idle, newest first): %v", acts)
	}
}

// TestInsightsThroughTheKit: the insight blocks draw the kit's heatmap, bars and progress.
// The old insight blocks, now presets (sources + Chart, Gauge, Metric, ListSection), as a document
// that still names them gets them.
func TestInsightsThroughTheKit(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	g := kitGuide(t)
	el := func(typ, props string) wsspec.Doc {
		var d wsspec.Doc
		json.Unmarshal([]byte(`{"workspaces":[{"id":"i","name":"I","layout":"p","panels":{"p":{"title":"p","spec":{"root":"r","elements":{"r":{"type":"`+typ+`","props":`+props+`}}}}}}]}`), &d)
		if !g.ExpandLegacy(&d) {
			t.Fatalf("%s isn't a legacy preset", typ)
		}
		return d
	}
	var all []string
	for _, x := range []struct{ typ, props string }{
		{"ActivityChart", `{"kind":"heat"}`}, {"ProjectActivity", `{}`}, {"SubscriptionUsage", `{}`}, {"HostMonitor", `{"showGuests":false}`},
	} {
		c := termui.NewCtx(kitData{}, g)
		d := el(x.typ, x.props)
		all = append(all, "== "+x.typ, kitFrame(t, c, d, 0, 80, 14))
	}
	kitGolden(t, "insights-kit-80x14", strings.Join(all, "\n"))
}

// TestDataDocIsAValidCatalogDocument checks testdata/data.json with the schemas the server checks
// what agents write with, so it renders in /next too.
func TestDataDocIsAValidCatalogDocument(t *testing.T) {
	b, err := os.ReadFile("../web/next/guide.json")
	if err != nil {
		t.Skipf("guide.json: %v", err)
	}
	g, err := wsspec.ParseGuide(b)
	if err != nil {
		t.Fatal(err)
	}
	if !g.Known("Table") {
		t.Skip("guide.json predates the data views: rebuild the web app (make web)")
	}
	for _, w := range dataDoc(t).Workspaces {
		for pid, p := range w.Panels {
			for key, el := range p.Spec.Elements {
				if probs := g.CheckProps(el); len(probs) > 0 {
					t.Errorf("%s/%s/%s: %v", w.Name, pid, key, probs)
				}
			}
		}
	}
}
