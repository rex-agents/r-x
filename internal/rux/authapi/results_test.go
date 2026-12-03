package authapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestParseDiffStat(t *testing.T) {
	d := ParseDiffStat(" 2 files changed, 97 insertions(+), 7 deletions(-)")
	if !d.Known || d.Added != 97 || d.Deleted != 7 || d.Files != 2 || d.Lines() != 104 {
		t.Fatalf("got %+v", d)
	}
	if d := ParseDiffStat(" 1 file changed, 3 insertions(+)"); !d.Known || d.Added != 3 || d.Deleted != 0 {
		t.Fatalf("got %+v", d)
	}
	if d := ParseDiffStat(""); d.Known {
		t.Fatalf("empty: %+v", d)
	}
}

// Fields keep their order through JSON, and only scalars (or lists of them) are values.
func TestFieldsRoundTrip(t *testing.T) {
	var r AgentResult
	in := `{"summary":"s","fields":{"zeta":1,"alpha":"two","ok":true,"sources":["a","b"],"gone":null},"files":["out/report.md"],"reported":"2026-12-03T10:00:00Z"}`
	if err := json.Unmarshal([]byte(in), &r); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, f := range r.Fields {
		keys = append(keys, f.Key)
	}
	if strings.Join(keys, ",") != "zeta,alpha,ok,sources" {
		t.Fatalf("order: %v", keys)
	}
	if r.Fields.Get("zeta") != 1.0 || r.Fields.Get("sources") != "a; b" || r.Fields.Get("ok") != true {
		t.Fatalf("values: %+v", r.Fields)
	}
	if len(r.Files) != 1 || r.Files[0].Path != "out/report.md" {
		t.Fatalf("files: %+v", r.Files)
	}
	b, _ := json.Marshal(r)
	if !strings.Contains(string(b), `"fields":{"zeta":1,"alpha":"two","ok":true,"sources":"a; b"}`) {
		t.Fatalf("marshal: %s", b)
	}
	var f Fields
	if err := json.Unmarshal([]byte(`{"x":{"y":1}}`), &f); err == nil || !strings.Contains(err.Error(), "fields.x") {
		t.Fatalf("an object value: %v", err)
	}
	if _, err := CleanFields(Fields{{"bad\nkey", "v"}}); err == nil {
		t.Fatal("a bad key passed")
	}
	if _, err := CleanFields(Fields{{"a", "1"}, {"a", "2"}}); err == nil {
		t.Fatal("a duplicate key passed")
	}
}

// A result saved before results were free-form loads, its old schema folded into fields.
func TestLegacyResult(t *testing.T) {
	var r AgentResult
	in := `{"summary":"old","status":"ok","tests":{"passed":41,"failed":0,"cmd":"go test ./..."},"diff_stat":"+82 -7","risks":["a","b"],"files":["x.go"],"review":{"recommend":"impl-a","scores":{"impl-a":8}},"reported":"2026-12-01T10:00:00Z"}`
	if err := json.Unmarshal([]byte(in), &r); err != nil {
		t.Fatal(err)
	}
	if r.Fields.Get("tests") != "41 passed, 0 failed" || r.Fields.Get("diff") != "+82 -7" || r.Fields.Get("risks") != "a; b" || r.Fields.Get("recommends") != "impl-a" {
		t.Fatalf("fields: %+v", r.Fields)
	}
	if len(r.Files) != 1 || r.Files[0].Path != "x.go" {
		t.Fatalf("files: %+v", r.Files)
	}
}

func TestBuildResults(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	res := func(f Fields) *AgentResult {
		return &AgentResult{Summary: "s", Fields: f, Reported: now.Add(-time.Minute).Format(time.RFC3339)}
	}
	agents := []AgentSummary{
		{ID: "1", Name: "scout-a", Role: "reviewer", Status: "idle", Created: now.Add(-10 * time.Minute).Format(time.RFC3339), Result: res(Fields{{"sources", 4.0}, {"confidence", "high"}})},
		{ID: "2", Name: "scout-b", Status: "idle", Created: now.Add(-5 * time.Minute).Format(time.RFC3339), Result: res(Fields{{"confidence", "low"}, {"open questions", 2.0}}),
			Workspace: WorkspaceWorktree, WorkBranch: "task/x/scout-b", Work: &AgentWork{Commit: "abc", Diff: DiffSize{Added: 3, Known: true}}},
		{ID: "3", Name: "busy", Status: "running"},
		{ID: "4", Name: "quiet", Status: "idle"},
	}
	r := BuildResults(ResultsInput{Task: "t", Agents: agents, Now: now, PR: &TaskPR{AgentID: "2"}})
	if len(r.Columns) != 3 || r.Columns[2].Agent.Name != "busy" || !r.Columns[2].Working {
		t.Fatalf("columns: %+v", r.Columns)
	}
	if strings.Join(r.Keys, ",") != "sources,confidence,open questions" {
		t.Fatalf("keys: %v", r.Keys)
	}
	if !r.Compare || r.Settled {
		t.Fatalf("compare %v settled %v", r.Compare, r.Settled)
	}
	if !r.Columns[1].Diff.Known || r.Columns[1].Diff.Added != 3 || r.Columns[0].Diff.Known {
		t.Fatalf("diffs: %+v", r.Columns)
	}
	if !r.Columns[1].PR || r.Columns[0].PR {
		t.Fatal("PR mark")
	}
	if r.Columns[0].ElapsedMS != (9 * time.Minute).Milliseconds() {
		t.Fatalf("elapsed %d", r.Columns[0].ElapsedMS)
	}
}
