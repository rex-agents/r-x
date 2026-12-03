package rux

import (
	"net/http"
	"sort"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// Agent links (authapi/links.go): GET /api/links?ref=REF[&ref=...] resolves each ref the way
// `rux agent REF` does (refs.go) into the card the web app and the TUI draw.

func (s *server) handleLinks(w http.ResponseWriter, r *http.Request) {
	refs := r.URL.Query()["ref"]
	if len(refs) > 50 {
		refs = refs[:50]
	}
	s.mu.Lock()
	all := make([]*thread, 0, len(s.threads))
	for _, t := range s.threads {
		all = append(all, t)
	}
	s.mu.Unlock()
	ts := make([]threadView, 0, len(all))
	for _, t := range all {
		ts = append(ts, s.viewOf(t))
	}
	ps := s.projectViews()
	out := make([]authapi.AgentLink, 0, len(refs))
	for _, ref := range refs {
		out = append(out, resolveLink(ref, ts, ps))
	}
	writeJSONResp(w, 200, out)
}

// resolveLink resolves an agent link's ref against the authority's threads and projects.
func resolveLink(ref string, ts []threadView, ps []projectView) authapi.AgentLink {
	l := authapi.AgentLink{Ref: ref}
	missing := func(err error) authapi.AgentLink {
		l.State = authapi.LinkMissing
		if err != nil {
			l.Error = err.Error()
		}
		return l
	}
	kind, a, b := authapi.LinkRef(ref)
	switch kind {
	case "lead":
		return leadLink(l, ts, ps)
	case "project":
		p, err := resolveProject(a, ps)
		if err != nil {
			return missing(err)
		}
		return managerLink(l, p, ts)
	case "thread":
		ref := a
		if b != "" {
			ref += "/" + b
		}
		t, sub, err := resolveThreadRef(ref, ts)
		if err != nil {
			return missing(err)
		}
		return threadLink(l, t, sub, ts, ps)
	}
	if a == "" {
		return missing(nil)
	}
	tg, err := resolveAgentRef(a, "", ts, ps)
	switch {
	case err != nil:
		return missing(err)
	case tg.Lead:
		return leadLink(l, ts, ps)
	case tg.Project != "":
		p, _ := resolveProject(tg.Project, ps)
		return managerLink(l, p, ts)
	}
	for _, t := range ts {
		if t.ID == tg.Thread {
			return threadLink(l, t, tg.Sub, ts, ps)
		}
	}
	return missing(nil)
}

func leadLink(l authapi.AgentLink, ts []threadView, _ []projectView) authapi.AgentLink {
	l.Kind, l.Title, l.State, l.Status = "lead", "today's lead", authapi.LinkOK, "not started"
	var leads []threadView
	for _, t := range ts {
		if t.Kind == "lead" && !t.Archived && t.Status != "destroyed" {
			leads = append(leads, t)
		}
	}
	sort.Slice(leads, func(i, j int) bool { return leads[i].Created.After(leads[j].Created) })
	if len(leads) > 0 {
		l.Thread, l.Status, l.Updated = leads[0].ID, leads[0].Status, stamp(leads[0].Updated)
	}
	return l
}

func managerLink(l authapi.AgentLink, p projectView, ts []threadView) authapi.AgentLink {
	l.Kind, l.Project, l.ProjectName, l.Title = "manager", p.ID, cmpOr(p.Name, p.ID), cmpOr(p.Name, p.ID)+" manager"
	l.State, l.Status = authapi.LinkOK, "not started"
	if p.Archived {
		l.State, l.Status = authapi.LinkArchived, "archived"
	}
	if p.Manager != "" {
		l.Thread, l.Status = p.Manager, cmpOr(p.ManagerStatus, l.Status)
		for _, t := range ts {
			if t.ID == p.Manager {
				l.Updated = stamp(t.Updated)
			}
		}
	}
	if l.Updated == "" {
		l.Updated = stamp(p.Activity)
	}
	return l
}

func threadLink(l authapi.AgentLink, t threadView, sub string, ts []threadView, ps []projectView) authapi.AgentLink {
	byID := map[string]threadView{}
	for _, x := range ts {
		byID[x.ID] = x
	}
	l.Thread, l.Project, l.Title, l.Status, l.Updated = t.ID, t.Project, cmpOr(t.Title, t.ID), t.Status, stamp(t.Updated)
	switch t.Kind {
	case "lead", authapi.LeadPastKind:
		l.Kind, l.Project = "lead", ""
		if t.Kind == authapi.LeadPastKind {
			l.Title = "lead · " + cmpOr(t.Day, "an earlier day")
		}
	case "manager":
		l.Kind = "manager"
	default:
		// A thread the user, a manager or the lead started is a thread of its own (a worker); one a
		// task started is that task's agent, a sub-agent.
		l.Kind = "worker"
		if p, ok := byID[t.Parent]; ok && !t.Worker && !bossKind(p.Kind) {
			l.Kind = "sub-agent"
		}
	}
	for _, p := range ps {
		if p.ID == l.Project {
			l.ProjectName = cmpOr(p.Name, p.ID)
		}
	}
	if l.Kind == "manager" {
		l.Title = cmpOr(l.ProjectName, l.Project) + " manager"
	}
	l.State = authapi.LinkOK
	if t.Archived {
		l.State, l.Status = authapi.LinkArchived, "archived"
	}
	if sub != "" {
		l.Kind, l.Sub, l.Title = "sub-agent", sub, sub
		for _, sa := range t.SubAgents {
			if sa.ID == sub {
				l.Title, l.Status = cmpOr(sa.Name, sa.ID), sa.Status
			}
		}
		if st, ok := byID[sub]; ok { // a sub-agent this authority runs is a thread too
			l.Updated = stamp(st.Updated)
			if st.Archived {
				l.State, l.Status = authapi.LinkArchived, "archived"
			}
		}
	}
	return l
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
