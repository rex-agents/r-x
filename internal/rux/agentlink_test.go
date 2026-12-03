package rux

import (
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

func TestResolveLink(t *testing.T) {
	at := time.Date(2026, 11, 29, 9, 30, 0, 0, time.UTC)
	ps := []projectView{
		{project: project{ID: "acme-api", Name: "api", Repo: "https://github.com/acme/api.git"}, Manager: "t-mgr01", ManagerStatus: "idle"},
		{project: project{ID: "old", Name: "old app", Archived: true}},
		{project: project{ID: "fresh", Name: "fresh"}},
	}
	ts := []threadView{
		{threadMeta: threadMeta{ID: "t-lead1", Title: "lead", Kind: "lead", Status: "idle", Created: at, Updated: at}},
		{threadMeta: threadMeta{ID: "t-mgr01", Title: "api manager", Kind: "manager", Project: "acme-api", Status: "idle", Updated: at}},
		{threadMeta: threadMeta{ID: "t-fix01", Title: "fix the login bug", Project: "acme-api", Parent: "t-mgr01", Status: "running", Updated: at},
			SubAgents: []authapi.SubAgentSummary{{ID: "s-tests1", Name: "tests", Status: "idle"}}},
		{threadMeta: threadMeta{ID: "s-tests1", Title: "tests", Project: "acme-api", Parent: "t-fix01", Status: "idle", Updated: at}},
		{threadMeta: threadMeta{ID: "t-gone01", Title: "old spike", Project: "acme-api", Parent: "t-mgr01", Status: "destroyed", Archived: true}},
		// A thread an older build's manager started with a name: still a thread of its own.
		{threadMeta: threadMeta{ID: "t-docs01", Title: "write the docs", Name: "docs", Project: "acme-api", Parent: "t-mgr01", Worker: true, Status: "idle", Updated: at}},
	}
	cases := []struct {
		ref                        string
		state, kind, thread, sub   string
		title, status, projectName string
	}{
		{"lead", "ok", "lead", "t-lead1", "", "today's lead", "idle", ""},
		{"project/api", "ok", "manager", "t-mgr01", "", "api manager", "idle", "api"},
		{"project/acme/api", "ok", "manager", "t-mgr01", "", "api manager", "idle", "api"}, // by repo
		{"project/fresh", "ok", "manager", "", "", "fresh manager", "not started", "fresh"},
		{"project/old", "archived", "manager", "", "", "old app manager", "archived", "old app"},
		{"thread/t-fix01", "ok", "worker", "t-fix01", "", "fix the login bug", "running", "api"},
		{"thread/t-fix", "ok", "worker", "t-fix01", "", "fix the login bug", "running", "api"},             // id prefix
		{"thread/fix the login bug", "ok", "worker", "t-fix01", "", "fix the login bug", "running", "api"}, // title
		{"thread/t-fix01/tests", "ok", "sub-agent", "t-fix01", "s-tests1", "tests", "idle", "api"},
		{"thread/s-tests1", "ok", "sub-agent", "s-tests1", "", "tests", "idle", "api"}, // a worker's child, by its own id
		{"thread/t-mgr01", "ok", "manager", "t-mgr01", "", "api manager", "idle", "api"},
		// A manager's threads are threads, never its sub-agents: an old MANAGER/NAME link opens the thread.
		{"thread/t-docs01", "ok", "worker", "t-docs01", "", "write the docs", "idle", "api"},
		{"thread/t-mgr01/docs", "ok", "worker", "t-docs01", "", "write the docs", "idle", "api"},
		{"thread/t-mgr01/t-fix01", "ok", "worker", "t-fix01", "", "fix the login bug", "running", "api"},
		{"thread/t-gone01", "archived", "worker", "t-gone01", "", "old spike", "archived", "api"},
		{"t-fix01", "ok", "worker", "t-fix01", "", "fix the login bug", "running", "api"}, // a bare ref, as rux agent takes
		{"api", "ok", "manager", "t-mgr01", "", "api manager", "idle", "api"},
		{"s-tests1", "ok", "sub-agent", "s-tests1", "", "tests", "idle", "api"},
		{"thread/nope", "missing", "", "", "", "", "", ""},
		{"thread/t-fix01/nope", "missing", "", "", "", "", "", ""},
		{"project/nope", "missing", "", "", "", "", "", ""},
		{"", "missing", "", "", "", "", "", ""},
	}
	for _, c := range cases {
		l := resolveLink(c.ref, ts, ps)
		got := []string{l.State, l.Kind, l.Thread, l.Sub, l.Title, l.Status, l.ProjectName}
		want := []string{c.state, c.kind, c.thread, c.sub, c.title, c.status, c.projectName}
		if c.state == "missing" {
			got = got[:1]
			want = want[:1]
		}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%q: %q, want %q (%s)", c.ref, got, want, l.Error)
		}
	}
	if l := resolveLink("thread/t-fix01", ts, ps); l.Updated != "2026-11-29T09:30:00Z" {
		t.Errorf("updated %q", l.Updated)
	}
	if l := resolveLink("thread/nope", ts, ps); !strings.Contains(l.Error, "no thread") {
		t.Errorf("missing link's error %q", l.Error)
	}
}
