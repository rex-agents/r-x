package tuinext

import (
	"encoding/json"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// zoneOf waits for bubblezone to record a zone from the last View (it scans in the background).
func zoneOf(t *testing.T, m *Model, id string) *zone.ZoneInfo {
	t.Helper()
	m.View()
	for i := 0; i < 100; i++ {
		if z := zone.Get(id); z != nil && !z.IsZero() {
			return z
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no zone %q (have %v)", id, m.ctx.Zoned())
	return nil
}

func click(x, y int) tea.MouseMsg {
	return tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}
}

func TestTUINextClickSelectsARow(t *testing.T) {
	api := &fakeAPI{threads: []authapi.ThreadSummary{
		{ID: "t1", Title: "First", Status: "working", Updated: "2026-12-05T11:00:00Z"},
		{ID: "t2", Title: "Second", Status: "idle", Updated: "2026-12-05T10:00:00Z"}}}
	m := one(t, api, "ThreadList", `{}`)
	z := zoneOf(t, m, "n:p/b")
	run(m, click(z.StartX+3, z.StartY+2)) // two lines per thread: the second thread's title
	if got := m.ctx.State.Str("/selection/thread"); got != "t2" {
		t.Fatalf("selection %q, want t2", got)
	}
}

func TestTUINextDragResizesAndSaves(t *testing.T) {
	api := &fakeAPI{}
	m := one(t, api, "Text", `{"text":"left"}`)
	var d wsspec.Doc
	json.Unmarshal([]byte(`{"workspaces":[{"name":"W","layout":{"split":"row","sizes":[50,50],"children":["a","b"]},"panels":{
	  "a":{"title":"A","spec":{"root":"x","elements":{"x":{"type":"Text","props":{"text":"a"}}}}},
	  "b":{"title":"B","spec":{"root":"x","elements":{"x":{"type":"Text","props":{"text":"b"}}}}}}}]}`), &d)
	m.doc = d
	z := zoneOf(t, m, "s:ws:W:0")
	zoneOf(t, m, "s:ws:W:1") // the drag measures every pane of the split: wait for both zones (bubblezone scans in the background)
	y := z.StartY + 3
	run(m, click(z.EndX, y))
	if m.drag == nil {
		t.Fatalf("pressing the edge at x=%d should start a drag", z.EndX)
	}
	run(m, tea.MouseMsg{X: z.EndX - 20, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
	run(m, tea.MouseMsg{X: z.EndX - 20, Y: y, Action: tea.MouseActionRelease})
	if len(api.commits) != 1 || api.commits[0] != "Resized panels" {
		t.Fatalf("commits: %v", api.commits)
	}
	if s := m.doc.Workspaces[0].Layout.Sizes; len(s) != 2 || s[0] >= 45 {
		t.Fatalf("sizes after the drag: %v", s)
	}
}
