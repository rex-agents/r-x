package authapi

// Results and picks after a fan-out (multi-agent threads, phase 2; #53).
//
// A task's agents each end with report_result. Implementers report tests, a diff stat and risks;
// a reviewer also reports a verdict on the others (AgentReview). TaskResults is all of it as the
// compare view, the TUI's compare table and the task_results tool show it, assembled in one place
// (BuildResults) so they agree. Decide is the auto-pick rule: it names a winner only when it's
// clear, and says why not otherwise.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// AgentReview is a reviewer's verdict on the other agents, part of its report_result.
type AgentReview struct {
	// Recommend is the agent it recommends, by name.
	Recommend string `json:"recommend,omitempty"`
	// ClearlyBetter: the recommended agent's work is clearly better than the others'.
	ClearlyBetter bool `json:"clearly_better,omitempty"`
	// Scores are 0–10, by agent name.
	Scores map[string]float64 `json:"scores,omitempty"`
	// Risks it found, by agent name.
	Risks map[string][]string `json:"risks,omitempty"`
	// Take: what's worth taking from the others into the recommended one (the compare view's
	// Combine column).
	Take []string `json:"take,omitempty"`
}

// TaskPick is the agent whose work a task kept. Picking opens a PR from its branch (or only marks
// it chosen), stops the other agents and keeps their branches. A shared agent's work (one in its
// task's guest, in a worktree) goes on the task's own ref, rux/task-<id>, built from the base the
// task pinned when it started plus the agent's commit, and the PR comes from there. The PR itself
// is never merged: that's the user's.
type TaskPick struct {
	Agent   string `json:"agent"`
	AgentID string `json:"agent_id"`
	// Branch is the PR's head: the agent's work branch (rux made it), or the task's ref for a
	// shared agent's pick.
	Branch string `json:"branch,omitempty"`
	// Commit is the agent's commit that was picked; Head the commit Branch was pushed at.
	Commit string `json:"commit,omitempty"`
	Head   string `json:"head,omitempty"`
	// From is the agent's worktree branch, and Merged how its commit went onto the task's ref
	// ("fast forward", "merge" or "up to date"), for a shared agent's pick.
	From   string `json:"from,omitempty"`
	Merged string `json:"merged,omitempty"`
	Base   string `json:"base,omitempty"`
	PR     int    `json:"pr,omitempty"`
	PRURL  string `json:"pr_url,omitempty"`
	// By is who picked: "user" (in the app, the TUI or the API, or by confirming a pick the
	// orchestrator asked for) or "auto" (rux's auto-pick, the project's setting, on evidence rux
	// worked out itself).
	By string `json:"by"`
	// Asked is who asked for the pick the user confirmed: "orchestrator" or "auto".
	Asked  string `json:"asked,omitempty"`
	Reason string `json:"reason,omitempty"`
	At     string `json:"at"` // RFC 3339
	// Stopped are the agents whose turns the pick interrupted.
	Stopped []string `json:"stopped,omitempty"`
	// Previous is the agent picked before, when the pick was switched.
	Previous string `json:"previous,omitempty"`
	// Error says why no PR was opened, when one was wanted (the pick stands).
	Error string `json:"error,omitempty"`
}

// PickApproval is a pick waiting for the user: the orchestrator's pick_result (or auto-pick
// without evidence of its own) asks, and only the user's tap in the app (or a POST …/pick with its
// id, from the signed-in owner) completes it. It's bound to the agent, its commit and what the
// pick will do, and used once.
type PickApproval struct {
	ID      string `json:"id"`
	Agent   string `json:"agent"`
	AgentID string `json:"agent_id"`
	Commit  string `json:"commit,omitempty"` // the agent's commit it picks
	Head    string `json:"head,omitempty"`   // the PR's head branch
	Base    string `json:"base,omitempty"`   // the PR's base
	Repo    string `json:"repo,omitempty"`
	PR      bool   `json:"pr"`              // it opens (or updates) a PR
	Merge   bool   `json:"merge,omitempty"` // it builds the task's ref from the base and the commit
	Reason  string `json:"reason,omitempty"`
	Asked   string `json:"asked"` // orchestrator or auto
	Created string `json:"created"`
}

// PickEvidence is what rux worked out itself about an agent's work, rather than what the agent
// reported: its commit, the diff's size against the task's base (from git) and, when rux ran the
// tests in a fresh checkout of the commit, how they went.
type PickEvidence struct {
	Commit string         `json:"commit,omitempty"`
	Base   string         `json:"base,omitempty"` // the base commit the diff is against
	Diff   DiffSize       `json:"diff"`
	Tests  *VerifiedTests `json:"tests,omitempty"`
	At     string         `json:"at,omitempty"`
	Error  string         `json:"error,omitempty"` // why rux couldn't work it out
}

// VerifiedTests is a test run rux did itself.
type VerifiedTests struct {
	Cmd    string `json:"cmd"`
	Commit string `json:"commit"`
	Pass   bool   `json:"pass"`
	Exit   int    `json:"exit"`
	Output string `json:"output,omitempty"` // its last lines
	At     string `json:"at"`
}

// PickSettings are a project's auto-pick settings.
type PickSettings struct {
	// Auto: pick clear winners without asking (off by default).
	Auto bool `json:"auto"`
	// MaxLines is the largest diff (lines added + deleted) auto-pick keeps.
	MaxLines int `json:"max_lines"`
	// TrustReviewer: the user lets a reviewer's "clearly better" decide an auto-pick. Off, a
	// reviewer's verdict is advisory.
	TrustReviewer bool `json:"trust_reviewer,omitempty"`
}

// DefaultPickMaxLines is the diff size limit of auto-pick when a project doesn't set one.
const DefaultPickMaxLines = 400

// DiffSize is a change's size, parsed from a diff stat.
type DiffSize struct {
	Added   int  `json:"added"`
	Deleted int  `json:"deleted"`
	Files   int  `json:"files"`
	Known   bool `json:"known"` // the diff stat could be read
}

// Lines is the lines added and deleted.
func (d DiffSize) Lines() int { return d.Added + d.Deleted }

var (
	diffPlusRe  = regexp.MustCompile(`\+\s?(\d+)`)
	diffMinusRe = regexp.MustCompile(`(?:^|[\s(])[-−–]\s?(\d+)`)
	diffInsRe   = regexp.MustCompile(`(\d+)\s+insertions?`)
	diffDelRe   = regexp.MustCompile(`(\d+)\s+deletions?`)
	diffFilesRe = regexp.MustCompile(`(\d+)\s+files?`)
)

// ParseDiffStat reads a diff stat as agents report it: git diff --shortstat ("2 files changed,
// 97 insertions(+), 7 deletions(-)") or short forms ("+97 -7 in 2 files", "+97 −7 · 2 files").
func ParseDiffStat(s string) DiffSize {
	var d DiffSize
	num := func(re *regexp.Regexp) (int, bool) {
		m := re.FindStringSubmatch(s)
		if m == nil {
			return 0, false
		}
		n, err := strconv.Atoi(m[1])
		return n, err == nil
	}
	ins, okI := num(diffInsRe)
	del, okD := num(diffDelRe)
	if !okI && !okD {
		ins, okI = num(diffPlusRe)
		del, okD = num(diffMinusRe)
	}
	d.Added, d.Deleted = ins, del
	d.Files, _ = num(diffFilesRe)
	d.Known = okI || okD
	return d
}

// ResultColumn is one agent's column in the compare view.
type ResultColumn struct {
	Agent AgentSummary `json:"agent"`
	// Diff is its diff's size as rux computed it from git (Known false until it has); ReportedDiff
	// is what the agent said.
	Diff         DiffSize `json:"diff"`
	ReportedDiff DiffSize `json:"reported_diff"`
	// TestsPass: true when its tests pass, false when they fail, as it reported them (advisory);
	// nil when it didn't say. Verified is rux's own run, nil when rux didn't run them.
	TestsPass *bool `json:"tests_pass,omitempty"`
	Verified  *bool `json:"verified,omitempty"`
	// Score, Recommended and ReviewRisks are the reviewers' verdict on it.
	Score       *float64 `json:"score,omitempty"`
	Recommended bool     `json:"recommended,omitempty"`
	ReviewRisks []string `json:"review_risks,omitempty"`
	// ElapsedMS is from its start to its result (or its last turn, or now).
	ElapsedMS int64 `json:"elapsed_ms"`
	// DiffURL is its branch's diff (a GitHub compare), when the repo is on GitHub.
	DiffURL string `json:"diff_url,omitempty"`
	// Best marks what it leads in: "tests", "smallest", "score".
	Best   []string `json:"best,omitempty"`
	Picked bool     `json:"picked,omitempty"`
	// Working: it hasn't reported yet and is still at it.
	Working bool `json:"working,omitempty"`
}

// ReviewerCard is a reviewer's verdict, shown over the columns.
type ReviewerCard struct {
	Agent  AgentSummary `json:"agent"`
	Review *AgentReview `json:"review,omitempty"`
}

// PickDecision is auto-pick's verdict: Clear with the agent and why, or why not. Clear rests only
// on evidence rux worked out itself (tests it ran, the diff from git) and, when the user
// delegated it, a reviewer's verdict. Suggest is the winner by the agents' own reports, advisory:
// at most it's offered to the user to confirm.
type PickDecision struct {
	Clear         bool   `json:"clear"`
	Agent         string `json:"agent,omitempty"`
	Reason        string `json:"reason,omitempty"` // "rux's test run passes; impl-codex's fail"
	Why           string `json:"why_not,omitempty"`
	Suggest       string `json:"suggest,omitempty"`
	SuggestReason string `json:"suggest_reason,omitempty"`
}

// TaskResults is the compare view's data: GET /api/threads/{id}/results.
type TaskResults struct {
	Task      string         `json:"task"`
	Columns   []ResultColumn `json:"columns"`
	Reviewers []ReviewerCard `json:"reviewers"`
	// Compare: two or more agents reported; the view shows itself.
	Compare bool `json:"compare"`
	// Settled: no agent of the task is still working.
	Settled  bool         `json:"settled"`
	Pick     *TaskPick    `json:"pick,omitempty"`
	Settings PickSettings `json:"auto_pick"`
	// Decision is what auto-pick makes of the results, whether or not it's on.
	Decision PickDecision `json:"decision"`
	Repo     string       `json:"repo,omitempty"` // owner/name, when on GitHub
	Base     string       `json:"base,omitempty"` // the branch a PR would go to
	// BaseCommit is the base's commit the task pinned when it started; TaskRef the task's own
	// branch a shared agent's pick is built on (rux/task-<id>).
	BaseCommit string `json:"base_commit,omitempty"`
	TaskRef    string `json:"task_ref,omitempty"`
	// Approval is a pick waiting for the user's confirmation; Picking a pick under way.
	Approval *PickApproval `json:"approval,omitempty"`
	Picking  bool          `json:"picking,omitempty"`
}

// IsReviewer: the agent judges others rather than writing: its result has a review, or its
// role says so.
func IsReviewer(a AgentSummary) bool {
	if a.Result != nil && a.Result.Review != nil {
		return true
	}
	r := strings.ToLower(a.Role)
	return strings.Contains(r, "review") || strings.Contains(r, "critic") || strings.Contains(r, "judge")
}

// TestsPass says whether r's tests pass: nil when it didn't report counts or an outcome.
func TestsPass(r *AgentResult) *bool {
	if r == nil {
		return nil
	}
	t, f := true, false
	if r.Tests != nil && (r.Tests.Failed > 0 || len(r.Tests.Failing) > 0) {
		return &f
	}
	if r.Status == "failed" {
		return &f
	}
	if r.Tests != nil && r.Tests.Passed > 0 {
		return &t
	}
	return nil
}

// ResultsInput is what BuildResults works from.
type ResultsInput struct {
	Task     string
	Agents   []AgentSummary
	Pick     *TaskPick
	Settings PickSettings
	Repo     string // owner/name on GitHub, or ""
	Base     string
	Now      time.Time
}

func active(status string) bool {
	switch status {
	case "running", "provisioning", "starting", "waking":
		return true
	}
	return false
}

// BuildResults assembles the compare view: a column per implementer that reported (or is still
// working), the reviewers' verdicts on top, what each leads in, and auto-pick's decision.
func BuildResults(in ResultsInput) TaskResults {
	if in.Now.IsZero() {
		in.Now = time.Now()
	}
	if in.Settings.MaxLines <= 0 {
		in.Settings.MaxLines = DefaultPickMaxLines
	}
	out := TaskResults{Task: in.Task, Columns: []ResultColumn{}, Reviewers: []ReviewerCard{}, Pick: in.Pick, Settings: in.Settings,
		Repo: in.Repo, Base: in.Base, Settled: true}
	for _, a := range in.Agents {
		if active(a.Status) {
			out.Settled = false
		}
		if a.Status == "archived" && a.Result == nil {
			continue
		}
		if IsReviewer(a) {
			if a.Result != nil {
				out.Reviewers = append(out.Reviewers, ReviewerCard{Agent: a, Review: a.Result.Review})
			}
			continue
		}
		if a.Result == nil && !active(a.Status) {
			continue // never reported, and done: nothing to compare
		}
		c := ResultColumn{Agent: a, Working: a.Result == nil}
		end := in.Now
		if a.Result != nil {
			c.ReportedDiff = ParseDiffStat(a.Result.DiffStat)
			if c.ReportedDiff.Files == 0 && len(a.Result.Files) > 0 {
				c.ReportedDiff.Files = len(a.Result.Files)
			}
			if ev := a.Evidence; ev != nil && ev.Commit != "" && ev.Diff.Known {
				c.Diff = ev.Diff
			}
			if ev := a.Evidence; ev != nil && ev.Tests != nil && ev.Commit != "" && ev.Tests.Commit == ev.Commit {
				v := ev.Tests.Pass
				c.Verified = &v
			}
			c.TestsPass = TestsPass(a.Result)
			if t, err := time.Parse(time.RFC3339, a.Result.Reported); err == nil {
				end = t
			}
			branch := cmpStr(a.WorkBranch, a.Branch)
			if in.Repo != "" && branch != "" && branch != in.Base {
				if in.Base != "" {
					c.DiffURL = "https://github.com/" + in.Repo + "/compare/" + in.Base + "..." + branch
				} else {
					c.DiffURL = "https://github.com/" + in.Repo + "/compare/" + branch
				}
			}
		} else if t, err := time.Parse(time.RFC3339, a.Replied); err == nil && !active(a.Status) {
			end = t
		}
		if t, err := time.Parse(time.RFC3339, a.Created); err == nil && end.After(t) {
			c.ElapsedMS = end.Sub(t).Milliseconds()
		}
		c.Picked = in.Pick != nil && in.Pick.Agent == a.Name
		out.Columns = append(out.Columns, c)
	}
	// The reviewers' verdicts on each column.
	for i := range out.Columns {
		c := &out.Columns[i]
		n, sum := 0, 0.0
		for _, r := range out.Reviewers {
			if r.Review == nil {
				continue
			}
			if v, ok := r.Review.Scores[c.Agent.Name]; ok {
				n, sum = n+1, sum+v
			}
			if r.Review.Recommend == c.Agent.Name {
				c.Recommended = true
			}
			c.ReviewRisks = append(c.ReviewRisks, r.Review.Risks[c.Agent.Name]...)
		}
		if n > 0 {
			v := sum / float64(n)
			c.Score = &v
		}
	}
	reported := 0
	for _, c := range out.Columns {
		if !c.Working {
			reported++
		}
	}
	out.Compare = reported >= 2
	markBest(out.Columns)
	out.Decision = Decide(out.Columns, out.Reviewers, in.Settings)
	return out
}

// markBest marks the column with the only passing tests, the smallest known diff and the top
// score, when there's more than one column and a single leader.
func markBest(cols []ResultColumn) {
	var rep []int
	for i, c := range cols {
		if !c.Working {
			rep = append(rep, i)
		}
	}
	if len(rep) < 2 {
		return
	}
	only := func(pick func(c ResultColumn) (float64, bool), label string, lower bool) {
		best, bi, tie := 0.0, -1, false
		for _, i := range rep {
			v, ok := pick(cols[i])
			if !ok {
				continue
			}
			switch {
			case bi < 0 || (lower && v < best) || (!lower && v > best):
				best, bi, tie = v, i, false
			case v == best:
				tie = true
			}
		}
		if bi >= 0 && !tie {
			cols[bi].Best = append(cols[bi].Best, label)
		}
	}
	passing := 0
	for _, i := range rep {
		if p := cols[i].TestsPass; p != nil && *p {
			passing++
		}
	}
	if passing == 1 {
		for _, i := range rep {
			if p := cols[i].TestsPass; p != nil && *p {
				cols[i].Best = append(cols[i].Best, "tests")
			}
		}
	}
	only(func(c ResultColumn) (float64, bool) { d := c.shownDiff(); return float64(d.Lines()), d.Known }, "smallest", true)
	only(func(c ResultColumn) (float64, bool) {
		if c.Score == nil {
			return 0, false
		}
		return *c.Score, true
	}, "score", false)
}

// shownDiff is the diff size to show and compare: rux's own when it has one, else the reported.
func (c ResultColumn) shownDiff() DiffSize {
	if c.Diff.Known {
		return c.Diff
	}
	return c.ReportedDiff
}

// Decide is the auto-pick rule. It picks an agent only when all of these hold:
//   - rux ran the tests itself and exactly that agent's run passes while every other's fails, or
//     (when the user delegated it, set.TrustReviewer) a reviewer rates it clearly better, and no
//     reviewer recommends another and the tests don't point elsewhere;
//   - no reviewer flagged a risk for it;
//   - rux computed its diff from git, and it's at most set.MaxLines lines (added + deleted);
//   - it didn't report a failure.
//
// Otherwise it says why not, and the user picks. The agents' own reports (their tests, a
// reviewer's verdict the user didn't delegate) give at most a suggestion (Suggest), never a pick.
func Decide(cols []ResultColumn, reviewers []ReviewerCard, set PickSettings) PickDecision {
	if set.MaxLines <= 0 {
		set.MaxLines = DefaultPickMaxLines
	}
	d := decide(cols, reviewers, set.MaxLines, func(c ResultColumn) *bool { return c.Verified }, set.TrustReviewer, true)
	if d.Clear {
		return d
	}
	adv := decide(cols, reviewers, set.MaxLines, func(c ResultColumn) *bool { return c.TestsPass }, true, false)
	if adv.Clear {
		d.Suggest, d.SuggestReason = adv.Agent, adv.Reason
	} else {
		d.Why = adv.Why // what keeps even the reports from naming one is the clearer reason
	}
	return d
}

// decide is the rule, with each agent's tests from testsOf. strict is rux's own evidence: it says
// so in its reasons and needs the diff rux computed; otherwise the reported diff does.
func decide(cols []ResultColumn, reviewers []ReviewerCard, maxLines int, testsOf func(ResultColumn) *bool, trustReview, strict bool) PickDecision {
	var rep []ResultColumn
	for _, c := range cols {
		if !c.Working {
			rep = append(rep, c)
		}
	}
	if len(rep) < 2 {
		return PickDecision{Why: "fewer than two agents reported a result"}
	}
	// By the tests: one passes, every other fails.
	byTests, reason := "", ""
	var pass, fail []string
	for _, c := range rep {
		switch p := testsOf(c); {
		case p == nil:
		case *p:
			pass = append(pass, c.Agent.Name)
		default:
			fail = append(fail, c.Agent.Name)
		}
	}
	if len(pass) == 1 && len(fail) == len(rep)-1 {
		byTests = pass[0]
		if strict {
			reason = "rux's test run passes; " + possessive(fail) + " fail"
		} else {
			reason = "tests pass, " + possessive(fail) + " fail"
		}
	}
	// By the reviewers: one recommends an agent as clearly better; none recommends another.
	byReview, reviewer := "", ""
	recs := map[string]bool{}
	for _, r := range reviewers {
		if r.Review == nil || r.Review.Recommend == "" {
			continue
		}
		recs[r.Review.Recommend] = true
		if r.Review.ClearlyBetter && byReview == "" {
			byReview, reviewer = r.Review.Recommend, r.Agent.Name
		}
	}
	if len(recs) > 1 {
		return PickDecision{Why: "the reviewers recommend different agents"}
	}
	if !trustReview {
		byReview = ""
	}
	winner := byTests
	switch {
	case byTests != "" && len(recs) == 1 && !recs[byTests]:
		return PickDecision{Why: fmt.Sprintf("only %s's tests pass, but the reviewer recommends another agent", byTests)}
	case byTests == "" && byReview != "":
		winner, reason = byReview, reviewer+" rates it clearly better"
	case byTests == "":
		why := "no agent is a clear winner: "
		switch {
		case strict && len(pass)+len(fail) == 0:
			why += "rux didn't run the tests itself (the agents' own reports are advisory)"
		case len(pass) > 1:
			why += "more than one agent's tests pass"
		case len(pass) == 0 && len(fail) > 0:
			why += "no agent's tests pass"
		default:
			why += "the tests don't tell them apart"
		}
		switch {
		case len(reviewers) == 0:
			why += ", and no reviewer judged them"
		case strict && !trustReview:
			why += ", and the reviewer's verdict is advisory (the project doesn't let it decide)"
		default:
			why += ", and no reviewer rates one clearly better"
		}
		return PickDecision{Why: why}
	case byReview == byTests:
		reason += "; " + reviewer + " rates it clearly better"
	}
	var c ResultColumn
	for _, x := range rep {
		if x.Agent.Name == winner {
			c = x
		}
	}
	if c.Agent.Name == "" {
		return PickDecision{Why: fmt.Sprintf("the reviewer recommends %s, which reported no result", winner)}
	}
	if c.Agent.Result != nil && c.Agent.Result.Status == "failed" {
		return PickDecision{Why: winner + " reported a failure"}
	}
	if len(c.ReviewRisks) > 0 {
		return PickDecision{Why: fmt.Sprintf("the reviewer flagged %s for %s: %s", plural(len(c.ReviewRisks), "risk"), winner, c.ReviewRisks[0])}
	}
	diff := c.Diff
	if !strict {
		diff = c.shownDiff()
	}
	if !diff.Known {
		if strict {
			return PickDecision{Why: "rux couldn't compute " + winner + "'s diff from git"}
		}
		return PickDecision{Why: winner + " didn't report its diff's size"}
	}
	if diff.Lines() > maxLines {
		return PickDecision{Why: fmt.Sprintf("%s's diff is %d lines, over the %d-line limit", winner, diff.Lines(), maxLines)}
	}
	return PickDecision{Clear: true, Agent: winner, Reason: reason}
}

// possessive is "impl-codex's", "a's and b's", "a's, b's and c's".
func possessive(names []string) string {
	sort.Strings(names)
	p := make([]string, len(names))
	for i, n := range names {
		p[i] = n + "'s"
	}
	if len(p) == 1 {
		return p[0]
	}
	return strings.Join(p[:len(p)-1], ", ") + " and " + p[len(p)-1]
}

func plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return strconv.Itoa(n) + " " + w + "s"
}

func cmpStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
