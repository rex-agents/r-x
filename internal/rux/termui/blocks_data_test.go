package termui

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/wsdata"
)

// The data views' rules, as web/src/blocks/dataModel.test.ts checks them (the kit-drawn goldens
// are in blocks_data_kit_test.go).

func dataThreads() []authapi.ThreadSummary {
	at := func(m int) string { return now.Add(-time.Duration(m) * time.Minute).Format(time.RFC3339) }
	return []authapi.ThreadSummary{
		{ID: "t-97", Title: "SplitView component", Project: "p-rx", Status: "running", Updated: at(12), Cost: 0.31},
		{ID: "t-12", Title: "auto-update trust", Project: "p-rm", Status: "idle", Updated: at(3 * 1440), Decision: &authapi.Decision{ID: "d", Question: "Trust?"}},
		{ID: "t-41", Title: "Green theme", Project: "p-cm", Status: "idle", Updated: at(300)},
		{ID: "t-07", Title: "Rebuild docs", Project: "p-rx", Status: "failed", Updated: at(120)},
		{ID: "t-96", Title: "HIG audit", Project: "p-rx", Status: "archived", Archived: true, Updated: at(1440)},
		{ID: "lead", Title: "jarvis", Kind: "lead", Status: "running", Updated: at(1)},
		{ID: "mgr", Title: "r-x", Kind: "manager", Project: "p-rx", Status: "idle", Updated: at(5)},
	}
}

func ids(rows []dataRow) string {
	var out []string
	for _, r := range rows {
		out = append(out, r.id)
	}
	return strings.Join(out, " ")
}

// threadRowsAny is dataThreads as JSON rows, as a threads source holds them.
func threadRowsAny() []any {
	var out []any
	for _, t := range dataThreads() {
		r := map[string]any{"id": t.ID, "title": t.Title, "project": t.Project, "status": t.Status, "updated": t.Updated, "kind": t.Kind}
		if t.Cost > 0 {
			r["cost"] = t.Cost
		}
		out = append(out, r)
	}
	return out
}

var threadColumns = []any{
	map[string]any{"key": "title", "label": "Thread"},
	map[string]any{"key": "status", "label": "Status", "kind": "status"},
	map[string]any{"key": "updated", "label": "Age", "kind": "age"},
	map[string]any{"key": "cost", "label": "Cost", "kind": "money"},
}

// Any rows: status words map to signal statuses, times to ages; sorting by them.
func TestDataTableAnyRows(t *testing.T) {
	cols, rows := dataTable(map[string]any{"rows": threadRowsAny()[:5], "columns": threadColumns}, now)
	if len(cols) != 4 || cols[0].title != "THREAD" || !cols[3].right {
		t.Fatalf("columns: %+v", cols)
	}
	if r := rows[0]; r.cells["status"] != "working" || r.cells["updated"] != "12m" || r.cells["cost"] != "$0.31" || r.thread != "t-97" {
		t.Errorf("row cells: %+v", r)
	}
	if rows[4].cells["status"] != "done" {
		t.Errorf("archived is done: %v", rows[4].cells)
	}
	sortData(rows, "status", false)
	if got := ids(rows); got != "t-97 t-07 t-12 t-41 t-96" {
		t.Errorf("by status (working, failed, idle, done): %s", got)
	}
	sortData(rows, "updated", false)
	if got := ids(rows); got != "t-97 t-07 t-41 t-96 t-12" {
		t.Errorf("by age: %s", got)
	}
	// No columns: the first row's plain fields; select picks the row's id field.
	cols, rows = dataTable(map[string]any{"rows": []any{map[string]any{"name": "g1", "cpu": 3.0, "nested": map[string]any{"x": 1}}}, "select": "name"}, now)
	if len(cols) != 2 || cols[0].key != "cpu" || rows[0].thread != "g1" {
		t.Errorf("inferred: %+v %+v", cols, rows)
	}
	_, rows = dataTable(map[string]any{"rows": []any{map[string]any{"m": 2048.0, "u": map[string]any{"usd": 3.0}}}, "columns": []any{map[string]any{"key": "m", "label": "M", "kind": "bytes"}, map[string]any{"key": "u/usd", "label": "U", "kind": "number"}}}, now)
	if rows[0].cells["m"] != bytesStr(2048) || rows[0].cells["u/usd"] != "3" {
		t.Errorf("bytes and nested: %v", rows[0].cells)
	}
}

func TestDataStaticTable(t *testing.T) {
	p := map[string]any{
		"columns": []any{map[string]any{"key": "name", "label": "Name"}, map[string]any{"key": "state", "label": "State", "kind": "status"}, map[string]any{"key": "n", "label": "N", "kind": "number"}},
		"rows":    []any{map[string]any{"name": "b", "state": "idle", "n": 10.0}, map[string]any{"name": "a", "state": "working", "n": 9.0, "thread": "t-1"}, map[string]any{"name": "c"}},
	}
	cols, rows := dataTable(p, now)
	if len(cols) != 3 || !cols[2].right || cols[0].title != "NAME" {
		t.Fatalf("columns: %+v", cols)
	}
	if rows[1].thread != "t-1" || rows[2].status != "" || rows[2].cells["n"] != "—" {
		t.Errorf("rows: %+v", rows)
	}
	sortData(rows, "n", false)
	if got := ids(rows); got != "1 0 2" {
		t.Errorf("numbers sort numerically, blanks last: %s", got)
	}
	lay := layoutCols(cols, 40, 2)
	sum := 0
	for _, c := range lay {
		sum += c.width
	}
	if sum != 38 {
		t.Errorf("columns fill the width: %d (%+v)", sum, lay)
	}
}

// Lanes from a groupBy source: laneOrder first, status keys take their look, cards read fields.
func TestDataLanes(t *testing.T) {
	groups := wsdata.Apply(threadRowsAny(), wsdata.Source{GroupBy: "status"}, nil)
	lanes := groupLanes(map[string]any{"groups": groups, "laneOrder": []any{"failed", "running"}, "cardSubtitle": "project"})
	var got []string
	for _, l := range lanes {
		got = append(got, l.Title+" "+strconv.Itoa(len(l.Cards))+" "+l.Status)
	}
	if strings.Join(got, ", ") != "failed 1 failed, running 2 working, idle 3 idle, archived 1 done" {
		t.Fatalf("lanes: %v", got)
	}
	if lanes[1].Cards[0].Sub != "p-rx" || lanes[1].threads[0] != "t-97" {
		t.Errorf("card: %+v %v", lanes[1].Cards[0], lanes[1].threads)
	}
	// Moving across a board skips empty lanes and clamps the card.
	board := []dataLane{{KitLane: KitLane{Cards: make([]KitCard, 3)}}, {}, {KitLane: KitLane{Cards: make([]KitCard, 1)}}}
	if l, c := boardMove(board, 0, 2, "right"); l != 2 || c != 0 {
		t.Errorf("right: %d %d", l, c)
	}
	if l, c := boardMove(board, 2, 0, "left"); l != 0 || c != 0 {
		t.Errorf("left: %d %d", l, c)
	}
	if l, c := boardMove(board, 0, 2, "down"); l != 0 || c != 2 {
		t.Errorf("down clamps: %d %d", l, c)
	}
}

// The graph model (graphModel.ts): parents, groups with labels, newest first, a titled root.
func TestGraphModel(t *testing.T) {
	rows := threadRowsAny()
	rows = append(rows, map[string]any{"id": "sub", "title": "critic", "parent": "t-97", "status": "working", "project": "p-rx"})
	root := graphModel(rows, map[string]any{"group": "project", "groupLabels": []any{map[string]any{"id": "p-rx", "name": "r-x"}}, "time": "updated", "root": "You"}, now)
	if root.title != "You" || root.sub != "3 of 8 working" {
		t.Fatalf("root: %+v", root)
	}
	var groups []string
	for _, g := range root.children {
		groups = append(groups, g.title+" "+g.sub)
	}
	if strings.Join(groups, ", ") != "(none) 1/1 working, r-x 2/5 working, p-cm 0/1 working, p-rm 0/1 working" {
		t.Errorf("groups: %v", groups)
	}
	var rx *gnode
	for _, g := range root.children {
		if g.title == "r-x" {
			rx = g
		}
	}
	if rx == nil || rx.children[0].id != "mgr" || rx.children[1].id != "t-97" || rx.children[1].children[0].id != "sub" || rx.children[1].sub != "running · 12m ago" {
		t.Errorf("r-x: %+v", rx)
	}
	if graphModel("loading", nil, now) != nil {
		t.Error("not a list: nil")
	}
	// The outline, and ↵ writes the node's id to selectPath.
	c := NewCtx(fixtureData(), nil)
	n := &node{id: "p/g", p: map[string]any{"nodes": rows, "selectPath": "/selection/item"}}
	if len(c.graphRows(n)) != 8 {
		t.Fatalf("rows: %d", len(c.graphRows(n)))
	}
	c.Local[n.id] = 0
	if _, acts := keyGraph(c, n, "enter"); len(acts) != 1 || acts[0].Name != "setState" || acts[0].Params["path"] != "/selection/item" {
		t.Errorf("enter: %+v", acts)
	}
}

func TestDataParsePatch(t *testing.T) {
	files := parsePatch("diff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n@@ -1,4 +1,4 @@ func f\n a\n-b\n-c\n+B\n d\n@@ -10 +10,2 @@\n z\n+y\ndiff --git a/new.md b/new.md\nnew file mode 100644\n--- /dev/null\n+++ b/new.md\n@@ -0,0 +1 @@\n+hi\n")
	if len(files) != 2 || files[0].name() != "x.go" || files[0].add != 2 || files[0].del != 2 || len(files[0].hunks) != 2 {
		t.Fatalf("files: %+v", files)
	}
	if files[1].status != "added" || files[1].name() != "new.md" {
		t.Errorf("new file: %+v", files[1])
	}
	l, r := diffSides(files[0], 0)
	var pairs []string
	for i := range l {
		pairs = append(pairs, l[i].N+":"+l[i].Text+"|"+r[i].N+":"+r[i].Text)
	}
	if got := strings.Join(pairs, " "); got != "1:a|1:a 2:b|2:B 3:c|: 4:d|3:d :⋯|:⋯ 10:z|10:z :|11:y" {
		t.Errorf("sides: %s", got)
	}
	if u := diffUnified(files[0], 1); len(u) != 3 || u[0].Sign != "@" || u[2].Sign != "+" || u[2].N != "11" {
		t.Errorf("unified from hunk 2: %+v", u)
	}
	if got := parsePatch("@@ -1 +1 @@\n-a\n+b\n"); len(got) != 1 || got[0].add != 1 {
		t.Errorf("a bare hunk: %+v", got)
	}
}

func TestDataSubscriptionAndHeat(t *testing.T) {
	p := subscriptionProgress(fixtureMetrics, now)
	if len(p.Steps) != 2 || p.Steps[1].Tone != "warn" || !strings.Contains(p.Footer, "5-hour window resets in 2h") {
		t.Errorf("progress: %+v", p)
	}
	days := []Point{{Date: "2026-11-30", Turns: 4}, {Date: "2026-12-01", Turns: 8}, {Date: "2026-12-07", Turns: 2}}
	hm, ok := weekdayHeat(days, 14)
	if !ok || len(hm.Values) != 7 || len(hm.Values[0]) != 2 || hm.Values[1][0] != 1 || hm.Values[0][1] != 0.25 {
		t.Errorf("heat: %+v", hm)
	}
	if _, ok := weekdayHeat([]Point{{Label: "Nov 22"}}, 0); ok {
		t.Error("days without dates have no heatmap")
	}
}
