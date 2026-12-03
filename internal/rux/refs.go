package rux

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Resolving what a user types for a thread or a project, for the commands that talk to the
// local authority (rux thread, rux agent, rux claude, rux codex, rux project). The resolve*
// functions are pure; the find* ones fetch from the authority first (callAuthority, which
// honors $RUX_AUTHORITY_URL).

// refError is a ref that matched nothing, or more than one thing.
type refError struct {
	kind, ref  string
	candidates []string // "id  title" lines when ambiguous
}

func (e *refError) Error() string {
	if len(e.candidates) == 0 {
		return fmt.Sprintf("there's no %s %q", e.kind, e.ref)
	}
	return fmt.Sprintf("%q matches %d %ss; use an id:\n  %s", e.ref, len(e.candidates), e.kind, strings.Join(e.candidates, "\n  "))
}

// listThreads is GET /api/threads: this authority's threads, newest first, archived ones
// only with all.
func listThreads(all bool) ([]threadView, error) {
	var ts []threadView
	if err := callAuthority("GET", "/api/threads", nil, &ts); err != nil {
		return nil, err
	}
	if !all {
		ts = slices.DeleteFunc(ts, func(t threadView) bool { return t.Archived })
	}
	return ts, nil
}

// resolveThread picks the thread ref names: its exact id, else the one id ref is a prefix of,
// else the one whose title is ref (ignoring case). Threads that aren't archived win over
// archived ones at each step. Several matches are an error listing them.
func resolveThread(ref string, ts []threadView) (threadView, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return threadView{}, &refError{kind: "thread", ref: ref}
	}
	for _, t := range ts {
		if t.ID == ref {
			return t, nil
		}
	}
	steps := []func(threadView) bool{
		func(t threadView) bool { return strings.HasPrefix(t.ID, ref) },
		func(t threadView) bool { return strings.EqualFold(strings.TrimSpace(t.Title), ref) },
	}
	for _, match := range steps {
		for _, archived := range []bool{false, true} {
			var hits []threadView
			for _, t := range ts {
				if t.Archived == archived && match(t) {
					hits = append(hits, t)
				}
			}
			switch len(hits) {
			case 0:
				continue
			case 1:
				return hits[0], nil
			}
			e := &refError{kind: "thread", ref: ref}
			for _, t := range hits {
				e.candidates = append(e.candidates, t.ID+"  "+t.Title)
			}
			return threadView{}, e
		}
	}
	return threadView{}, &refError{kind: "thread", ref: ref}
}

// resolveThreadRef resolves THREAD or THREAD/SUB: the thread as resolveThread does, and the
// sub-agent's id (by exact id, unique id prefix, or name) when ref has one, else "".
func resolveThreadRef(ref string, ts []threadView) (t threadView, sub string, err error) {
	tref, sref, hasSub := strings.Cut(ref, "/")
	if t, err = resolveThread(tref, ts); err != nil || !hasSub {
		return t, "", err
	}
	if bossKind(t.Kind) {
		// A manager's or the lead's threads are threads of their own, not its sub-agents: an old
		// link to one as THREAD/NAME opens that thread.
		var started []threadView
		for _, x := range ts {
			if x.Parent == t.ID && x.ID != t.ID {
				if x.Name != "" && x.Name == sref {
					return x, "", nil
				}
				started = append(started, x)
			}
		}
		w, err := resolveThread(sref, started)
		if err != nil {
			if re, ok := err.(*refError); ok {
				re.kind = "thread started by " + t.ID
			}
			return t, "", err
		}
		return w, "", nil
	}
	// A sub-agent is a thread too: one this authority runs is in ts with its own title.
	var subs []threadView
	for _, s := range t.SubAgents {
		subs = append(subs, threadView{threadMeta: threadMeta{ID: s.ID, Title: s.Name}})
	}
	s, err := resolveThread(sref, subs)
	if err != nil {
		if re, ok := err.(*refError); ok {
			re.kind = "sub-agent of " + t.ID
		}
		return t, "", err
	}
	return t, s.ID, nil
}

// findThread fetches the threads, archived ones too, and resolves ref.
func findThread(ref string) (threadView, error) {
	ts, err := listThreads(true)
	if err != nil {
		return threadView{}, err
	}
	return resolveThread(ref, ts)
}

// listProjects is GET /api/projects, archived ones only with all.
func listProjects(all bool) ([]projectView, error) {
	var ps []projectView
	if err := callAuthority("GET", "/api/projects", nil, &ps); err != nil {
		return nil, err
	}
	if !all {
		ps = slices.DeleteFunc(ps, func(p projectView) bool { return p.Archived })
	}
	return ps, nil
}

// resolveProject picks the project ref names: its exact id, else the one named ref (ignoring
// case), else the one for the repo ref is (owner/name or a git URL), else the one id ref is a
// prefix of.
func resolveProject(ref string, ps []projectView) (projectView, error) {
	ref = strings.TrimSpace(ref)
	pick := func(match func(projectView) bool) (projectView, bool, error) {
		var hits []projectView
		for _, p := range ps {
			if match(p) {
				hits = append(hits, p)
			}
		}
		switch len(hits) {
		case 0:
			return projectView{}, false, nil
		case 1:
			return hits[0], true, nil
		}
		e := &refError{kind: "project", ref: ref}
		for _, p := range hits {
			e.candidates = append(e.candidates, p.ID+"  "+p.Name)
		}
		return projectView{}, false, e
	}
	if ref == "" {
		return projectView{}, &refError{kind: "project", ref: ref}
	}
	steps := []func(projectView) bool{
		func(p projectView) bool { return p.ID == ref },
		func(p projectView) bool { return strings.EqualFold(p.Name, ref) },
	}
	if repo, err := normalizeRepo(ref); err == nil {
		steps = append(steps, func(p projectView) bool { return p.Repo == repo || (p.Dir == "" && p.ID == projectIDFor(repo)) })
	}
	steps = append(steps, func(p projectView) bool { return strings.HasPrefix(p.ID, ref) })
	for _, m := range steps {
		if p, ok, err := pick(m); err != nil || ok {
			return p, err
		}
	}
	return projectView{}, &refError{kind: "project", ref: ref}
}

// projectForDir is the project for the git checkout dir is in: a local-directory project of
// that checkout, else the project of its origin remote. ok is false when there's none (not a
// checkout, or no project for it yet).
func projectForDir(dir string, ps []projectView) (p projectView, ok bool) {
	top, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return projectView{}, false
	}
	root := strings.TrimSpace(string(top))
	for _, p := range ps {
		if p.Dir != "" && sameDir(p.Dir, root) {
			return p, true
		}
	}
	out, err := exec.Command("git", "-C", root, "remote", "get-url", "origin").Output()
	if err != nil {
		return projectView{}, false
	}
	repo, err := normalizeRepo(strings.TrimSpace(string(out)))
	if err != nil {
		return projectView{}, false
	}
	id := projectIDFor(repo)
	for _, p := range ps {
		if p.Dir == "" && (p.ID == id || p.Repo == repo) {
			return p, true
		}
	}
	return projectView{}, false
}

// findProject fetches the projects and resolves ref; an empty ref is the working directory's
// project. It errors when there's none.
func findProject(ref string) (projectView, error) {
	ps, err := listProjects(true)
	if err != nil {
		return projectView{}, err
	}
	if ref != "" {
		return resolveProject(ref, ps)
	}
	wd, _ := os.Getwd()
	if p, ok := projectForDir(wd, ps); ok {
		return p, nil
	}
	return projectView{}, fmt.Errorf("%s isn't in a project's checkout; name the project (rux project ls lists them)", filepath.Base(wd))
}

// cwdProject is the working directory's project, if it has one on the authority.
func cwdProject() (projectView, bool, error) {
	ps, err := listProjects(false)
	if err != nil {
		return projectView{}, false, err
	}
	wd, _ := os.Getwd()
	p, ok := projectForDir(wd, ps)
	return p, ok, nil
}

// threadAPIPath is the API path of thread id, with suffix (such as "/archive").
func threadAPIPath(id, suffix string) string { return "/api/threads/" + url.PathEscape(id) + suffix }
