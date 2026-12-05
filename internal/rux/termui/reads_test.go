package termui

import (
	"encoding/json"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// FixtureReads is what the rux API would answer for the reads data sources make, built from a
// test's fixture data, so workspaces with sources draw real content in goldens (Reader).
func FixtureReads(threads []authapi.ThreadSummary, projects []Project, ov *Overview, m *Metrics) map[string]any {
	conv := func(v any) any {
		b, _ := json.Marshal(v)
		var out any
		json.Unmarshal(b, &out)
		return out
	}
	var ts []any
	for _, t := range threads {
		r := map[string]any{"id": t.ID, "title": t.Title, "project": t.Project, "status": t.Status, "updated": t.Updated,
			"kind": t.Kind, "connected": t.Status != "archived", "cost": t.Cost}
		if t.Archived {
			r["archived"] = true
		}
		if t.Parent != "" {
			r["parent"] = t.Parent
		}
		ts = append(ts, r)
		for _, s := range t.SubAgents {
			ts = append(ts, map[string]any{"id": s.ID, "title": s.Name, "status": s.Status, "parent": t.ID, "project": t.Project, "connected": true})
		}
	}
	var ps []any
	for _, p := range projects {
		ps = append(ps, map[string]any{"id": p.ID, "name": p.Name, "threads": float64(p.Threads), "active": float64(p.Working)})
	}
	out := map[string]any{"/api/threads": ts, "/api/threads?authority=all": ts, "/api/projects": ps}
	if ov != nil {
		o, _ := conv(ov).(map[string]any)
		if o != nil {
			o["usage"] = map[string]any{"today_cost": 4.5, "today_turns": 42.0}
			out["/api/overview"] = o
		}
	}
	if m != nil {
		out["/api/next/metrics"] = conv(m)
	}
	return out
}

func readFrom(reads map[string]any, url string) (any, bool, string, time.Time) {
	v, ok := reads[url]
	if !ok {
		return nil, true, "404 not in the fixture", now
	}
	return v, true, "", now
}

func (f fakeData) Read(url string) (any, bool, string, time.Time) {
	return readFrom(FixtureReads(f.threads, f.Projects(), f.Overview(), f.Metrics()), url)
}
