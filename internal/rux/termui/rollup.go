package termui

// The project rollup: per project, how many of its threads are in each status, for sidebar
// badges, pinned strips and TV project tiles. The terminal twin of web/src/app/rollup.ts
// (projectRollups / useProjectRollup), with the same rules:
//
//   - archived and destroyed threads don't count; nor do lead threads (the lead is global)
//   - a project's manager thread is its agent (Manager), not one of its threads
//   - every status is ThreadStatus: a decision or question waiting is StatusWaiting
//   - projects come in Data.Projects() order (all of them, even with no threads), then projects
//     only threads name, by id
//   - threads without a project aren't in any rollup

import (
	"sort"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// ProjectRollup is one project's thread counts.
type ProjectRollup struct {
	ID, Name string
	Total    int                    // threads counted (live, not the manager)
	Counts   map[Status]int         // threads per status; every status is present
	Manager  *authapi.ThreadSummary // the project's manager thread, when it has one
	Updated  string                 // the latest activity among its threads and manager
}

// Waiting, Working and Failed are shorthands for Counts.
func (r ProjectRollup) Waiting() int { return r.Counts[StatusWaiting] }
func (r ProjectRollup) Working() int { return r.Counts[StatusWorking] }
func (r ProjectRollup) Failed() int  { return r.Counts[StatusFailed] }

// ProjectRollups is the rollup of threads by project.
func ProjectRollups(threads []authapi.ThreadSummary, projects []Project) []ProjectRollup {
	var order []string
	by := map[string]*ProjectRollup{}
	get := func(id, name string) *ProjectRollup {
		if r, ok := by[id]; ok {
			return r
		}
		if name == "" {
			name = id
		}
		r := &ProjectRollup{ID: id, Name: name, Counts: map[Status]int{}}
		for _, s := range Statuses {
			r.Counts[s] = 0
		}
		by[id] = r
		order = append(order, id)
		return r
	}
	known := map[string]bool{}
	for _, p := range projects {
		get(p.ID, p.Name)
		known[p.ID] = true
	}
	for i := range threads {
		t := threads[i]
		if t.Project == "" || t.Archived || strings.EqualFold(t.Status, "destroyed") {
			continue
		}
		level := ThreadLevel(t)
		if level == LevelLead {
			continue
		}
		r := get(t.Project, "")
		if t.Updated != "" && (r.Updated == "" || later(t.Updated, r.Updated)) {
			r.Updated = t.Updated
		}
		if level == LevelManager {
			if r.Manager == nil {
				r.Manager = &threads[i]
			}
			continue
		}
		r.Counts[ThreadStatus(t)]++
		r.Total++
	}
	var extra []string
	out := make([]ProjectRollup, 0, len(order))
	for _, id := range order {
		if known[id] {
			out = append(out, *by[id])
		} else {
			extra = append(extra, id)
		}
	}
	sort.Strings(extra)
	for _, id := range extra {
		out = append(out, *by[id])
	}
	return out
}

// later reports whether RFC 3339 time a is after b (by text when either doesn't parse).
func later(a, b string) bool {
	ta, ea := time.Parse(time.RFC3339, a)
	tb, eb := time.Parse(time.RFC3339, b)
	if ea != nil || eb != nil {
		return a > b
	}
	return ta.After(tb)
}

// Rollup is ProjectRollups of the live data.
func (c *Ctx) Rollup() []ProjectRollup {
	if c.Data == nil {
		return nil
	}
	return ProjectRollups(c.Data.Threads(), c.Data.Projects())
}
