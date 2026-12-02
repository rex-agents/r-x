package rux

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/authtui"
)

func TestResolveAgentRef(t *testing.T) {
	checkout := t.TempDir()
	if out, err := exec.Command("git", "-C", checkout, "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	exec.Command("git", "-C", checkout, "remote", "add", "origin", "https://github.com/acme/api.git").Run()
	elsewhere := t.TempDir()

	ps := []projectView{
		{project: project{ID: "acme-api", Name: "api", Repo: "https://github.com/acme/api.git"}},
		{project: project{ID: "web", Name: "Web App", Dir: "/srv/web"}},
	}
	ts := []threadView{
		{threadMeta: threadMeta{ID: "t-lead1", Title: "lead", Kind: "lead"}},
		{threadMeta: threadMeta{ID: "t-mgr01", Title: "api manager", Kind: "manager", Project: "acme-api"}},
		{threadMeta: threadMeta{ID: "t-fix01", Title: "fix the login bug", Project: "acme-api"},
			SubAgents: []authapi.SubAgentSummary{{ID: "s-tests1", Name: "tests"}, {ID: "s-lint01", Name: "lint"}}},
		{threadMeta: threadMeta{ID: "web", Title: "a thread whose id is a project's"}},
		{threadMeta: threadMeta{ID: "t-task1", Title: "fix rounding", Project: "acme-api"}, Agents: []authapi.AgentSummary{{ID: "t-agentc", Name: "impl-claude"}}},
	}
	cases := []struct {
		ref, wd string
		want    authtui.Target
		err     string
	}{
		{"", elsewhere, authtui.Target{Lead: true}, ""},                                 // outside a project: the lead
		{"", checkout, authtui.Target{Project: "acme-api", ProjectName: "api"}, ""},     // in one: its manager
		{"lead", checkout, authtui.Target{Lead: true}, ""},                              // the lead by name
		{"api", elsewhere, authtui.Target{Project: "acme-api", ProjectName: "api"}, ""}, // project by name
		{"acme-api", elsewhere, authtui.Target{Project: "acme-api", ProjectName: "api"}, ""},
		{"web app", elsewhere, authtui.Target{Project: "web", ProjectName: "Web App"}, ""},   // project by name, any case
		{"web", elsewhere, authtui.Target{Thread: "web"}, ""},                                // an exact thread id beats a project id
		{"t-task1/impl-claude", elsewhere, authtui.Target{Thread: "t-agentc"}, ""},           // a task's agent by name: its own thread
		{"t-fix01", elsewhere, authtui.Target{Thread: "t-fix01"}, ""},                        // thread id
		{"t-fix", elsewhere, authtui.Target{Thread: "t-fix01"}, ""},                          // id prefix
		{"Fix the login bug", elsewhere, authtui.Target{Thread: "t-fix01"}, ""},              // title
		{"t-fix01/tests", elsewhere, authtui.Target{Thread: "t-fix01", Sub: "s-tests1"}, ""}, // THREAD/SUB by name
		{"t-fix01/s-lint01", elsewhere, authtui.Target{Thread: "t-fix01", Sub: "s-lint01"}, ""},
		{"s-tests1", elsewhere, authtui.Target{Thread: "t-fix01", Sub: "s-tests1"}, ""}, // a sub-agent's id alone
		{"t-fix01/nope", elsewhere, authtui.Target{}, "sub-agent"},
		{"t-", elsewhere, authtui.Target{}, "matches"}, // ambiguous prefix
		{"nothing", elsewhere, authtui.Target{}, "no thread, project or sub-agent"},
	}
	for _, c := range cases {
		got, err := resolveAgentRef(c.ref, c.wd, ts, ps)
		switch {
		case c.err != "":
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q: err %v, want one with %q", c.ref, err, c.err)
			}
		case err != nil:
			t.Errorf("%q: %v", c.ref, err)
		case got != c.want:
			t.Errorf("%q in %s: %+v, want %+v", c.ref, c.wd, got, c.want)
		}
	}
}
