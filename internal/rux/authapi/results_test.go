package authapi

import (
	"strings"
	"testing"
	"time"
)

func TestParseDiffStat(t *testing.T) {
	for in, want := range map[string]DiffSize{
		"2 files changed, 97 insertions(+), 7 deletions(-)": {97, 7, 2, true},
		" 1 file changed, 3 insertions(+)":                  {3, 0, 1, true},
		"1 file changed, 12 deletions(-)":                   {0, 12, 1, true},
		"+82 -7 in 2 files":                                 {82, 7, 2, true},
		"+97 −7 · 2 files":                                  {97, 7, 2, true},
		"+143":                                              {143, 0, 0, true},
		"small":                                             {},
		"":                                                  {},
	} {
		if got := ParseDiffStat(in); got != want {
			t.Errorf("ParseDiffStat(%q) = %+v, want %+v", in, got, want)
		}
	}
}

// impl is an implementer's roster entry with a result.
func impl(name string, passed, failed int, diff string) AgentSummary {
	return AgentSummary{ID: "id-" + name, Name: name, Role: "implementer", Status: "idle", Created: "2026-12-02T10:00:00Z",
		Result: &AgentResult{Summary: name + " did it", Status: "ok", Tests: &AgentTests{Passed: passed, Failed: failed}, DiffStat: diff,
			Branch: "task/x." + name, Reported: "2026-12-02T10:16:00Z"}, WorkBranch: "rux/T/" + name}
}

func critic(rv *AgentReview) AgentSummary {
	return AgentSummary{ID: "id-critic", Name: "critic", Role: "reviewer", Status: "idle", Created: "2026-12-02T10:17:00Z",
		Result: &AgentResult{Summary: "Recommend impl-claude.", Status: "ok", Review: rv, Reported: "2026-12-02T10:20:00Z"}}
}

func build(agents ...AgentSummary) TaskResults {
	return BuildResults(ResultsInput{Task: "T", Agents: agents, Repo: "acme/shop", Base: "main", Settings: PickSettings{Auto: true},
		Now: time.Date(2026, 12, 2, 11, 0, 0, 0, time.UTC)})
}

// verified is a as rux would see it after working out its evidence: its diff from git as it
// reported it, and a test run of its commit as its tests went.
func verified(a AgentSummary) AgentSummary {
	if a.Result == nil || IsReviewer(a) {
		return a
	}
	ev := &PickEvidence{Commit: "c-" + a.Name, Diff: ParseDiffStat(a.Result.DiffStat)}
	if p := TestsPass(a.Result); p != nil {
		ev.Tests = &VerifiedTests{Cmd: "go test ./...", Commit: ev.Commit, Pass: *p}
	}
	a.Evidence = ev
	return a
}

func TestBuildResults(t *testing.T) {
	working := AgentSummary{ID: "id-w", Name: "impl-slow", Status: "running", Created: "2026-12-02T10:00:00Z"}
	gone := AgentSummary{ID: "id-g", Name: "gone", Status: "archived"}
	r := build(impl("impl-claude", 41, 0, "+97 -7 in 2 files"), impl("impl-codex", 38, 2, "+143 -22 in 4 files"),
		critic(&AgentReview{Recommend: "impl-claude", Scores: map[string]float64{"impl-claude": 8.6, "impl-codex": 7.4},
			Risks: map[string][]string{"impl-codex": {"changes invoice.Lines untested"}}, Take: []string{"its JPY test"}}),
		working, gone)
	if len(r.Columns) != 3 || len(r.Reviewers) != 1 || !r.Compare || r.Settled {
		t.Fatalf("columns %d reviewers %d compare %v settled %v", len(r.Columns), len(r.Reviewers), r.Compare, r.Settled)
	}
	c, x, w := r.Columns[0], r.Columns[1], r.Columns[2]
	if c.Agent.Name != "impl-claude" || !c.Recommended || c.Score == nil || *c.Score != 8.6 || len(c.ReviewRisks) != 0 ||
		c.ReportedDiff != (DiffSize{97, 7, 2, true}) || c.Diff.Known || c.TestsPass == nil || !*c.TestsPass || c.ElapsedMS != 16*60*1000 {
		t.Errorf("impl-claude column: %+v", c)
	}
	if c.DiffURL != "https://github.com/acme/shop/compare/main...rux/T/impl-claude" {
		t.Errorf("diff url %q", c.DiffURL)
	}
	if strings.Join(c.Best, ",") != "tests,smallest,score" || len(x.Best) != 0 {
		t.Errorf("best: %v / %v", c.Best, x.Best)
	}
	if x.Recommended || x.TestsPass == nil || *x.TestsPass || strings.Join(x.ReviewRisks, "") != "changes invoice.Lines untested" {
		t.Errorf("impl-codex column: %+v", x)
	}
	if !w.Working || w.Agent.Name != "impl-slow" {
		t.Errorf("working column: %+v", w)
	}
	// A reviewer is one by its role or by its verdict.
	if !IsReviewer(AgentSummary{Role: "critic"}) || IsReviewer(AgentSummary{Role: "implementer"}) || !IsReviewer(critic(&AgentReview{})) {
		t.Error("IsReviewer")
	}
	// No repo: no diff link; no base: GitHub's default.
	r = BuildResults(ResultsInput{Agents: []AgentSummary{impl("a", 1, 0, "+1")}})
	if r.Columns[0].DiffURL != "" || r.Compare {
		t.Errorf("no repo: %+v", r.Columns[0])
	}
	r = BuildResults(ResultsInput{Repo: "o/r", Agents: []AgentSummary{impl("a", 1, 0, "+1")}})
	if r.Columns[0].DiffURL != "https://github.com/o/r/compare/rux/T/a" {
		t.Errorf("no base: %q", r.Columns[0].DiffURL)
	}
}

// Every auto-pick rule, one at a time.
func TestDecide(t *testing.T) {
	cases := []struct {
		name   string
		agents []AgentSummary
		max    int
		agent  string // the clear winner, or ""
		reason string // part of Reason, or of Why when there's no winner
	}{
		{"tests: only one passes", []AgentSummary{impl("impl-claude", 41, 0, "+97 -7"), impl("impl-codex", 38, 2, "+143 -22")}, 0,
			"impl-claude", "tests pass, impl-codex's fail"},
		{"tests: three agents", []AgentSummary{impl("a", 5, 0, "+1"), impl("b", 0, 3, "+1"), impl("c", 1, 1, "+1")}, 0,
			"a", "tests pass, b's and c's fail"},
		{"tests: both pass, no reviewer", []AgentSummary{impl("a", 5, 0, "+1"), impl("b", 5, 0, "+1")}, 0,
			"", "more than one agent's tests pass, and no reviewer judged them"},
		{"tests: both fail", []AgentSummary{impl("a", 1, 4, "+1"), impl("b", 0, 3, "+1")}, 0, "", "no agent's tests pass"},
		{"tests: one passes, the other didn't say", []AgentSummary{impl("a", 5, 0, "+1"), {Name: "b", Status: "idle", Result: &AgentResult{Summary: "?"}}}, 0,
			"", "the tests don't tell them apart"},
		{"reviewer: clearly better", []AgentSummary{impl("a", 5, 0, "+10 -2"), impl("b", 5, 0, "+1"), critic(&AgentReview{Recommend: "a", ClearlyBetter: true})}, 0,
			"a", "critic rates it clearly better"},
		{"reviewer: recommends, not clearly", []AgentSummary{impl("a", 5, 0, "+1"), impl("b", 5, 0, "+1"), critic(&AgentReview{Recommend: "a"})}, 0,
			"", "no reviewer rates one clearly better"},
		{"reviewer: agrees with the tests", []AgentSummary{impl("a", 5, 0, "+1"), impl("b", 1, 2, "+1"), critic(&AgentReview{Recommend: "a", ClearlyBetter: true})}, 0,
			"a", "tests pass, b's fail; critic rates it clearly better"},
		{"reviewer: disagrees with the tests", []AgentSummary{impl("a", 5, 0, "+1"), impl("b", 1, 2, "+1"), critic(&AgentReview{Recommend: "b"})}, 0,
			"", "only a's tests pass, but the reviewer recommends another agent"},
		{"reviewers disagree", []AgentSummary{impl("a", 5, 0, "+1"), impl("b", 5, 0, "+1"), critic(&AgentReview{Recommend: "a", ClearlyBetter: true}),
			{Name: "critic-2", Role: "reviewer", Status: "idle", Result: &AgentResult{Summary: "b", Review: &AgentReview{Recommend: "b"}}}}, 0,
			"", "the reviewers recommend different agents"},
		{"risks: the reviewer flagged one", []AgentSummary{impl("a", 5, 0, "+1"), impl("b", 1, 2, "+1"),
			critic(&AgentReview{Risks: map[string][]string{"a": {"drops a lock"}}})}, 0, "", "the reviewer flagged 1 risk for a: drops a lock"},
		{"risks: only the loser's", []AgentSummary{impl("a", 5, 0, "+1"), impl("b", 1, 2, "+1"),
			critic(&AgentReview{Risks: map[string][]string{"b": {"x"}}})}, 0, "a", "tests pass"},
		{"size: over the limit", []AgentSummary{impl("a", 5, 0, "+380 -40"), impl("b", 1, 2, "+1")}, 0, "", "a's diff is 420 lines, over the 400-line limit"},
		{"size: under a project's own limit", []AgentSummary{impl("a", 5, 0, "+380 -40"), impl("b", 1, 2, "+1")}, 500, "a", "tests pass"},
		{"size: under a tighter limit", []AgentSummary{impl("a", 5, 0, "+80 -40"), impl("b", 1, 2, "+1")}, 100, "", "over the 100-line limit"},
		{"size: unknown", []AgentSummary{impl("a", 5, 0, ""), impl("b", 1, 2, "+1")}, 0, "", "a didn't report its diff's size"},
		{"one result", []AgentSummary{impl("a", 5, 0, "+1")}, 0, "", "fewer than two agents reported a result"},
	}
	for _, c := range cases {
		// On the agents' reports alone, the rule only suggests: never a clear pick.
		r := BuildResults(ResultsInput{Agents: c.agents, Settings: PickSettings{Auto: true, MaxLines: c.max}})
		d := r.Decision
		if d.Clear {
			t.Errorf("%s: picked on the agents' own reports: %+v", c.name, d)
		}
		if c.agent != "" && (d.Suggest != c.agent || !strings.Contains(d.SuggestReason, c.reason)) {
			t.Errorf("%s, reported: %+v, want the suggestion %s (%s)", c.name, d, c.agent, c.reason)
		}
		if c.agent == "" && (d.Suggest != "" || !strings.Contains(d.Why, c.reason)) {
			t.Errorf("%s, reported: %+v, want no suggestion: %s", c.name, d, c.reason)
		}
		// On rux's own evidence (its test runs, the diff from git), with the reviewer's verdict
		// delegated, the same rule picks.
		var ev []AgentSummary
		for _, a := range c.agents {
			ev = append(ev, verified(a))
		}
		d = BuildResults(ResultsInput{Agents: ev, Settings: PickSettings{Auto: true, MaxLines: c.max, TrustReviewer: true}}).Decision
		want := strings.Replace(strings.Replace(c.reason, "tests pass,", "rux's test run passes;", 1), "tests pass", "rux's test run passes", 1)
		if c.agent != "" {
			if !d.Clear || d.Agent != c.agent || !strings.Contains(d.Reason, want) {
				t.Errorf("%s: %+v, want %s (%s)", c.name, d, c.agent, c.reason)
			}
			continue
		}
		if d.Clear {
			t.Errorf("%s: %+v, want no pick: %s", c.name, d, c.reason)
		}
	}
	// A reviewer's verdict decides only when the user delegated it.
	ag := []AgentSummary{verified(impl("a", 5, 0, "+10 -2")), verified(impl("b", 5, 0, "+1")), critic(&AgentReview{Recommend: "a", ClearlyBetter: true})}
	if d := BuildResults(ResultsInput{Agents: ag, Settings: PickSettings{Auto: true}}).Decision; d.Clear || d.Suggest != "a" || !strings.Contains(d.Why, "advisory") {
		t.Errorf("an undelegated reviewer decided: %+v", d)
	}
	// The diff rux computed counts, not the one reported: a big change reported as small isn't picked.
	big := verified(impl("a", 5, 0, "+3 -1"))
	big.Evidence.Diff = DiffSize{Added: 900, Deleted: 10, Files: 9, Known: true}
	if d := BuildResults(ResultsInput{Agents: []AgentSummary{big, verified(impl("b", 0, 2, "+1"))}, Settings: PickSettings{Auto: true}}).Decision; d.Clear || !strings.Contains(d.Why, "910 lines") {
		t.Errorf("a reported diff counted: %+v", d)
	}
	// Without a computed diff, no pick, whatever the report says.
	nodiff := verified(impl("a", 5, 0, "+3 -1"))
	nodiff.Evidence.Diff = DiffSize{}
	if d := BuildResults(ResultsInput{Agents: []AgentSummary{nodiff, verified(impl("b", 0, 2, "+1"))}, Settings: PickSettings{Auto: true}}).Decision; d.Clear || !strings.Contains(d.Why, "couldn't compute") {
		t.Errorf("no computed diff: %+v", d)
	}
	// A test run of another commit doesn't count.
	stale := verified(impl("a", 5, 0, "+3 -1"))
	stale.Evidence.Tests.Commit = "older"
	if d := BuildResults(ResultsInput{Agents: []AgentSummary{stale, verified(impl("b", 0, 2, "+1"))}, Settings: PickSettings{Auto: true}}).Decision; d.Clear {
		t.Errorf("a stale test run counted: %+v", d)
	}
	// A failed status counts as failing tests, and blocks a reviewer's pick.
	a, b := impl("a", 0, 0, "+1"), impl("b", 3, 0, "+1")
	a.Result.Status, a.Result.Tests = "failed", nil
	if d := build(a, b).Decision; d.Suggest != "b" {
		t.Errorf("failed status: %+v", d)
	}
	a.Result.Tests = &AgentTests{Passed: 4}
	if d := build(a, impl("b", 3, 0, "+1"), critic(&AgentReview{Recommend: "a", ClearlyBetter: true})).Decision; d.Clear || d.Suggest != "" {
		t.Errorf("a failed agent picked: %+v", d)
	}
	// Failing names count as failures.
	x := impl("x", 9, 0, "+1")
	x.Result.Tests.Failing = []string{"TestTotal/JPY"}
	if p := TestsPass(x.Result); p == nil || *p {
		t.Error("failing names: not failing")
	}
}
