package transcript

import (
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// The Agents component (uispec): a live roster of agents, the lead's threads and their
// sub-agents. The web app draws it from GET /api/threads (web/src/blocks/agentsModel.ts, its twin);
// the terminal needs the threads from its host (Renderer.Threads). Each row is an agent link, so
// ctrl+g walks the rows and enter opens one, as with AgentLink cards. Without threads (a plain
// transcript) it says how to see the roster.

// AgentRow is one agent in a roster.
type AgentRow struct {
	ID, Title, Status, Project, Doing string
	Depth                             int  // 1: a sub-agent under the task above it
	Sub                               bool // started by another thread (not a manager or the lead)
}

// AgentsRoster is the agents an Agents roster with props p shows, sub-agents under the thread that
// started them, newest first: as agentsModel.ts's agentsRoster. names maps project ids to names.
// Props: project (a name or id), thread (an id: everything below it), status (active (default),
// all, working, waiting, failed), max.
func AgentsRoster(ts []authapi.ThreadSummary, p map[string]any, names map[string]string) []AgentRow {
	want := strings.TrimSpace(str(p["status"]))
	if want == "" {
		want = "active"
	}
	project := strings.TrimSpace(str(p["project"]))
	for id, n := range names {
		if project != "" && strings.EqualFold(n, project) {
			project = id
		}
	}
	byID := map[string]authapi.ThreadSummary{}
	for _, t := range ts {
		byID[t.ID] = t
	}
	pool := ts
	parent := strings.TrimSpace(str(p["thread"]))
	if parent != "" {
		below := map[string]bool{parent: true}
		for grew := true; grew; {
			grew = false
			for _, t := range ts {
				if t.Parent != "" && below[t.Parent] && !below[t.ID] {
					below[t.ID], grew = true, true
				}
			}
		}
		pool = nil
		for _, t := range ts {
			if t.ID != parent && below[t.ID] {
				pool = append(pool, t)
			}
		}
	}
	isSub := func(t authapi.ThreadSummary) bool {
		if t.Parent == "" || t.Parent == parent {
			return false
		}
		pt, ok := byID[t.Parent]
		return ok && pt.Kind != "manager" && pt.Kind != "lead"
	}
	shown := func(t authapi.ThreadSummary) bool {
		s := AgentStatus(t)
		switch {
		case t.Kind == "lead" || t.Status == "destroyed":
			return false
		case t.Kind == "manager" && s != "waiting":
			return false
		case project != "" && t.Project != project:
			return false
		}
		switch want {
		case "all":
			return true
		case "working":
			return s == "working" || s == "provisioning"
		case "waiting", "failed":
			return s == want
		}
		return s != "done"
	}
	newest := func(xs []authapi.ThreadSummary) {
		sort.SliceStable(xs, func(i, j int) bool { return xs[i].Updated > xs[j].Updated })
	}
	subs := map[string][]authapi.ThreadSummary{}
	var tops []authapi.ThreadSummary
	for _, t := range pool {
		if !shown(t) {
			continue
		}
		if isSub(t) {
			subs[t.Parent] = append(subs[t.Parent], t)
		} else {
			tops = append(tops, t)
		}
	}
	newest(tops)
	row := func(t authapi.ThreadSummary, depth int) AgentRow {
		s := AgentStatus(t)
		doing := cmpOr(t.Last, t.Step)
		if s == "working" || s == "provisioning" {
			doing = cmpOr(t.Step, t.Last)
		}
		return AgentRow{ID: t.ID, Title: cmpOr(t.Title, t.Name, t.ID), Status: s, Project: cmpOr(names[t.Project], t.Project),
			Doing: strings.Join(strings.Fields(doing), " "), Depth: depth, Sub: isSub(t) || (parent != "" && t.Parent == parent)}
	}
	var out []AgentRow
	for _, t := range tops {
		out = append(out, row(t, 0))
		ss := subs[t.ID]
		newest(ss)
		for _, s := range ss {
			out = append(out, row(s, 1))
		}
	}
	if n := int(num(p["max"], 0)); n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

// AgentStatus is the status a roster shows: a decision or a question waiting outranks what the
// thread is doing (ds/signalsModel.ts threadStatus).
func AgentStatus(t authapi.ThreadSummary) string {
	s := strings.ToLower(t.Status)
	switch {
	case t.Archived || s == "archived" || s == "done" || s == "destroyed" || s == "stopped":
		return "done"
	case t.Decision != nil || t.NeedsInput || s == "waiting" || s == "blocked":
		return "waiting"
	case s == "failed" || s == "lost" || s == "error":
		return "failed"
	case s == "provisioning" || s == "starting" || s == "waking" || s == "queued":
		return "provisioning"
	case s == "running" || s == "working" || s == "native" || s == "busy":
		return "working"
	}
	return "idle"
}

// agents draws an Agents roster: a row per agent, each an agent link (Found) when drawn in a
// transcript, so it can be focused and opened like an AgentLink card.
func (r *uiRender) agents(p map[string]any, w int) []string {
	title := str(p["title"])
	var out []string
	if title != "" {
		out = append(out, StBold.Render(ansi.Truncate(title, w, "…")))
	}
	if r.t.Threads == nil {
		return append(out, StAccent.Render("◇ ")+StText.Render("Agents")+StFaint.Render(ansi.Truncate("  in the lead chat (rux) or the web app; rux thread ls lists them", max(w-8, 4), "…")))
	}
	rows := AgentsRoster(r.t.Threads(), p, r.t.ProjectNames)
	if len(rows) == 0 {
		return append(out, StDim.Render("No agents here right now."))
	}
	for _, a := range rows {
		lead := ""
		if a.Depth > 0 {
			lead = StFaint.Render("  ↳ ")
		}
		mark := "  "
		if r.t.uiEntry >= 0 && len(r.t.Found) == r.t.LinkSel {
			mark = StAccent.Render("› ")
		}
		line := mark + lead + statusDot(agentDot(a.Status)) + StText.Render(a.Title)
		if a.Doing != "" {
			line += StDim.Render("  " + a.Doing)
		}
		if r.t.uiEntry >= 0 {
			r.t.Found = append(r.t.Found, Link{Ref: authapi.LinkScheme + authapi.ThreadLink(a.ID, ""), Text: a.Title, Entry: r.t.uiEntry, Line: r.t.Offsets[r.t.uiEntry] + 1})
		}
		out = append(out, ansi.Truncate(line, w, "…"))
	}
	return out
}

// agentDot maps a roster status onto statusDot's words.
func agentDot(s string) string {
	switch s {
	case "working":
		return "running"
	case "provisioning":
		return "starting"
	}
	return s
}
