package termui

import (
	"testing"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// The same fixture as web/src/app/rollup.test.ts, so the two stay twins.
func TestProjectRollups(t *testing.T) {
	th := func(id, project, status string) authapi.ThreadSummary {
		return authapi.ThreadSummary{ID: id, Project: project, Status: status}
	}
	b := th("b", "rx", "idle")
	b.Decision = &authapi.Decision{Question: "?"}
	d := th("d", "rx", "running")
	d.Archived = true
	m := th("m", "rx", "idle")
	m.Kind, m.Updated = "manager", "2026-01-03T00:00:00Z"
	l := th("l", "rx", "running")
	l.Kind = "lead"
	g := th("g", "hl", "idle")
	g.NeedsInput = true
	a := th("a", "rx", "running")
	a.Updated = "2026-01-02T00:00:00Z"
	threads := []authapi.ThreadSummary{a, b, th("c", "rx", "lost"), d, th("e", "rx", "destroyed"), m, l, th("f", "zz", "asleep"), g, th("n", "", "running")}
	projects := []Project{{ID: "hl", Name: "Homelab"}, {ID: "rx", Name: "r-x"}, {ID: "empty", Name: "Empty"}}

	r := ProjectRollups(threads, projects)
	var ids []string
	for _, x := range r {
		ids = append(ids, x.ID)
	}
	if got := len(ids); got != 4 || ids[0] != "hl" || ids[1] != "rx" || ids[2] != "empty" || ids[3] != "zz" {
		t.Fatalf("order %v", ids)
	}
	rx := r[1]
	if rx.Name != "r-x" || rx.Total != 3 || rx.Working() != 1 || rx.Waiting() != 1 || rx.Failed() != 1 {
		t.Errorf("rx %+v", rx)
	}
	if rx.Manager == nil || rx.Manager.ID != "m" || rx.Updated != "2026-01-03T00:00:00Z" {
		t.Errorf("rx manager/updated %+v", rx)
	}
	if r[0].Waiting() != 1 || r[2].Total != 0 || len(r[2].Counts) != len(Statuses) || r[3].Name != "zz" || r[3].Counts[StatusIdle] != 1 {
		t.Errorf("rollups %+v", r)
	}
	if got := ProjectRollups(threads, nil); len(got) != 3 || got[0].ID != "hl" || got[1].ID != "rx" || got[2].ID != "zz" {
		t.Errorf("no projects: %+v", got)
	}
}
