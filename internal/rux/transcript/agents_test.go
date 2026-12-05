package transcript

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// The same fixture as web/src/blocks/agentsModel.test.ts, so the twins agree.
func rosterThreads() []authapi.ThreadSummary {
	return []authapi.ThreadSummary{
		{ID: "lead", Kind: "lead", Status: "idle", Updated: "2026-12-05T22:49:00Z"},
		{ID: "mgr-rx", Kind: "manager", Project: "p-rx", Status: "idle", Updated: "2026-12-05T22:10:00Z"},
		{ID: "split", Title: "SplitView", Project: "p-rx", Parent: "mgr-rx", Status: "running", Updated: "2026-12-05T22:48:00Z", Step: "Bash npm test", Last: "Testing rows."},
		{ID: "tui", Title: "tui-next", Project: "p-rx", Parent: "mgr-rx", Status: "running", Updated: "2026-12-05T22:47:00Z", Step: "racing"},
		{ID: "impl-a", Title: "impl-claude", Name: "impl-claude", Project: "p-rx", Parent: "tui", Status: "running", Updated: "2026-12-05T22:46:00Z", Step: "Edit focus.go"},
		{ID: "impl-b", Title: "impl-codex", Name: "impl-codex", Project: "p-rx", Parent: "tui", Status: "idle", Updated: "2026-12-05T22:45:00Z", Last: "Done."},
		{ID: "docs", Title: "Docs", Project: "p-cm", Parent: "mgr-cm", Status: "failed", Updated: "2026-12-05T21:40:00Z", Last: "Deploy failed."},
		{ID: "old", Title: "Old", Project: "p-rx", Status: "archived", Archived: true, Updated: "2026-12-05T07:50:00Z"},
	}
}

func TestAgentsRoster(t *testing.T) {
	names := map[string]string{"p-rx": "r-x", "p-cm": "chrisdmacrae.com"}
	ids := func(p map[string]any) string {
		var out []string
		for _, r := range AgentsRoster(rosterThreads(), p, names) {
			out = append(out, strings.Repeat("  ", r.Depth)+r.ID)
		}
		return strings.Join(out, ",")
	}
	for _, c := range []struct {
		p    map[string]any
		want string
	}{
		{map[string]any{}, "split,tui,  impl-a,  impl-b,docs"},
		{map[string]any{"project": "chrisdmacrae.com"}, "docs"},
		{map[string]any{"project": "p-cm"}, "docs"},
		{map[string]any{"thread": "tui"}, "impl-a,impl-b"},
		{map[string]any{"status": "failed"}, "docs"},
		{map[string]any{"status": "working"}, "split,tui,  impl-a"},
		{map[string]any{"max": 2.0}, "split,tui"},
	} {
		if got := ids(c.p); got != c.want {
			t.Errorf("%v: %s, want %s", c.p, got, c.want)
		}
	}
	rows := AgentsRoster(rosterThreads(), map[string]any{}, names)
	if rows[0].Doing != "Bash npm test" || rows[3].Doing != "Done." || !rows[2].Sub || rows[0].Project != "r-x" {
		t.Errorf("rows = %+v", rows)
	}
	if !strings.Contains(ids(map[string]any{"status": "all"}), "old") {
		t.Error("status all leaves out the archived")
	}
}

// In a transcript each roster row is an agent link, so ctrl+g and enter open it; without the
// threads it says where to see the roster.
func TestAgentsDrawsLinks(t *testing.T) {
	spec := `{"root":"a","elements":{"a":{"type":"Agents","props":{"title":"Running now","thread":"tui"}}}}`
	r := New()
	if out := ansi.Strip(r.UI(spec, 80, false)); !strings.Contains(out, "rux thread ls") {
		t.Errorf("no threads: %q", out)
	}
	r.Threads = rosterThreads
	snap := harness.Snapshot{Entries: []harness.Entry{{Kind: "ui", UI: "u1", Label: "Agents", Text: spec}}}
	out := ansi.Strip(r.Render(snap, 80, false, nil, "t"))
	for _, want := range []string{"Running now", "impl-claude", "Edit focus.go", "impl-codex"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if len(r.Found) != 2 || r.Found[0].Ref != "rux:thread/impl-a" || r.Found[1].Ref != "rux:thread/impl-b" {
		t.Errorf("Found = %+v", r.Found)
	}
}
