package termui

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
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

func TestDataThreadRowsAndSort(t *testing.T) {
	names := map[string]string{"p-rx": "r-x"}
	rows := threadTableRows(dataThreads(), now, "", "", names)
	if got := ids(rows); got != "t-97 t-12 t-41 t-07" {
		t.Fatalf("active job threads: %s", got)
	}
	if got := ids(threadTableRows(dataThreads(), now, "all", "", nil)); got != "t-97 t-12 t-41 t-07 t-96" {
		t.Errorf("all: %s", got)
	}
	if got := ids(threadTableRows(dataThreads(), now, "waiting", "", nil)); got != "t-12" {
		t.Errorf("waiting: %s", got)
	}
	if r := rows[0]; r.cells["project"] != "r-x" || r.cells["status"] != "working" || r.cells["age"] != "12m" || r.cells["cost"] != "$0.31" {
		t.Errorf("row cells: %v", r.cells)
	}
	sortData(rows, "status", false)
	if got := ids(rows); got != "t-97 t-12 t-07 t-41" {
		t.Errorf("by status (working, waiting, failed, idle): %s", got)
	}
	sortData(rows, "age", false)
	if got := ids(rows); got != "t-97 t-07 t-41 t-12" {
		t.Errorf("by age: %s", got)
	}
	sortData(rows, "title", true)
	if got := ids(rows); got != "t-97 t-07 t-41 t-12" {
		t.Errorf("by title desc: %s", got)
	}
}

func TestDataStaticTable(t *testing.T) {
	p := map[string]any{
		"columns": []any{map[string]any{"key": "name", "label": "Name"}, map[string]any{"key": "state", "label": "State", "kind": "status"}, map[string]any{"key": "n", "label": "N", "kind": "number"}},
		"rows":    []any{map[string]any{"name": "b", "state": "idle", "n": 10.0}, map[string]any{"name": "a", "state": "working", "n": 9.0, "thread": "t-1"}, map[string]any{"name": "c", "state": "bogus"}},
	}
	cols, rows := staticTable(p)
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

func TestDataLanes(t *testing.T) {
	lanes := lanesByStatus(dataThreads(), now, "", true, map[string]string{"p-rm": "rox-macos"})
	var got []string
	for _, l := range lanes {
		got = append(got, l.Title+" "+strconv.Itoa(len(l.Cards)))
	}
	if strings.Join(got, ", ") != "working 1, waiting 1, failed 1, idle 1, done 1" {
		t.Fatalf("lanes: %v", got)
	}
	if lanes[1].Cards[0].Sub != "rox-macos · 3d" || lanes[1].threads[0] != "t-12" {
		t.Errorf("waiting card: %+v %v", lanes[1].Cards[0], lanes[1].threads)
	}
	noFail := lanesByStatus(dataThreads()[:3], now, "", false, nil)
	if len(noFail) != 3 {
		t.Errorf("no failed lane without failures, no done lane without showDone: %d lanes", len(noFail))
	}
	rs := ProjectRollups(dataThreads(), []Project{{ID: "p-rx", Name: "r-x"}, {ID: "p-rm", Name: "rox-macos"}})
	bp := lanesByProject(dataThreads(), rs, now)
	if len(bp) != 3 || bp[0].Title != "r-x" || bp[1].Status != "waiting" {
		t.Errorf("by project: %+v", bp)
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

func TestDataProcessesAndHealth(t *testing.T) {
	var ov Overview
	ov.Host.CPUs, ov.Host.MemBytes, ov.Host.Load = 10, 64<<30, []float64{3.1}
	ov.Guests = []Guest{{Name: "rux-a", Phase: "running", CPU: 12, MemBytes: 1 << 30, ThreadTitle: "SplitView component", Streaming: true},
		{Name: "rux-b", Phase: "running", CPU: 40, MemBytes: 2 << 30, ThreadTitle: "auto-update trust"}, {Name: "rux-c", Phase: "stopped"}}
	rows, cpu, _, sum, threads := processRows(&ov, dataThreads(), nil, false)
	if len(rows) != 2 || rows[0][1].Text != "auto-update trust" || rows[0][3].Status != "waiting" || threads[1] != "t-97" {
		t.Fatalf("rows: %+v %v", rows, threads)
	}
	if sum != "2 running · 1 waiting · 1 asleep" || int(cpu*100) != 31 {
		t.Errorf("summary %q cpu %v", sum, cpu)
	}
	c := NewCtx(fixtureData(), nil)
	kh := c.healthOf(&node{p: map[string]any{"stats": []any{map[string]any{"label": "tests", "value": "98.4%", "tone": "agent"}}}})
	var got []string
	for _, s := range kh.Stats {
		got = append(got, s.Label+" "+s.Value+" "+s.Tone)
	}
	if strings.Join(got, ", ") != "tests 98.4% agent, working 1 agent, needs you 2 needs" {
		t.Errorf("stats: %v", got)
	}
	if len(kh.Meters) != 3 || kh.Meters[0].Label != "cpu" || kh.Meters[2].Value != "42% of 5-hour" {
		t.Errorf("meters: %+v", kh.Meters)
	}
	if len(kh.Projects) == 0 || kh.Projects[0].Label != "r-x" {
		t.Errorf("projects: %+v", kh.Projects)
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
