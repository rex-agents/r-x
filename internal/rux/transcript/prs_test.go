package transcript

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

func TestEntryPRs(t *testing.T) {
	for _, c := range []struct {
		e    harness.Entry
		want string
	}{
		{harness.Entry{Kind: "text", Text: "see https://github.com/o/r/pull/1 and https://github.com/o/r/issues/2"}, "o/r#1"},
		{harness.Entry{Kind: "user", From: "you", Text: "review https://github.com/o/r/pull/3/files?"}, "o/r#3"},
		{harness.Entry{Kind: "tool", Tool: "Bash", Result: "https://github.com/o/r/pull/4\nhttps://github.com/o/r/pull/5\nhttps://github.com/o/r/pull/6"}, "o/r#4 o/r#5"},
		{harness.Entry{Kind: "tool", Tool: "Read", Result: "https://github.com/o/r/pull/4"}, ""},
		{harness.Entry{Kind: "tool", Tool: "Bash", Running: true, Result: "https://github.com/o/r/pull/4"}, ""},
		{harness.Entry{Kind: "thinking", Text: "https://github.com/o/r/pull/4"}, ""},
	} {
		var got []string
		for _, p := range entryPRs(c.e) {
			got = append(got, p.Key())
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%+v: %q, want %q", c.e, got, c.want)
		}
	}
}

// prStates is a PR in each state, as the authority answers.
func prStates() map[string]authapi.PullRequest {
	up := time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339)
	base := authapi.PullRequest{Repo: "rex-agents/r-x", Author: "octo", Base: "main", Additions: 120, Deletions: 7, Files: 5, Updated: up}
	mk := func(n int, state, title, head string, f func(*authapi.PullRequest)) authapi.PullRequest {
		p := base
		p.Number, p.URL, p.State, p.Title, p.Head = n, authapi.PRURL("rex-agents/r-x", n), state, title, head
		f(&p)
		return p
	}
	return map[string]authapi.PullRequest{
		"rex-agents/r-x#38": mk(38, "open", "web: a pull request widget", "feat/pr-widget", func(p *authapi.PullRequest) {
			p.Checks = &authapi.PRChecks{Passing: 12, Failing: 2, Pending: 1, Failed: []string{"lint", "test (macos)"}}
			p.Review, p.Mergeable = "review_required", "mergeable"
		}),
		"rex-agents/r-x#39": mk(39, "draft", "spike: proxmox backend", "spike/proxmox", func(p *authapi.PullRequest) { p.Mergeable = "unknown" }),
		"rex-agents/r-x#37": mk(37, "merged", "site: the landing page", "feat/landing-page", func(p *authapi.PullRequest) {
			p.Checks, p.Review = &authapi.PRChecks{Passing: 14}, "approved"
		}),
		"rex-agents/r-x#30": mk(30, "closed", "an old idea", "old/idea", func(p *authapi.PullRequest) {}),
		"rex-agents/r-x#41": mk(41, "open", "model accounts", "feat/model-accounts", func(p *authapi.PullRequest) {
			p.Review, p.Mergeable = "changes_requested", "conflicts"
		}),
	}
}

// A conversation linking PRs draws a card for each, with the facts the authority gave; one it
// couldn't fetch is plain, and one not known yet shows its link.
func TestRenderPullRequestCards(t *testing.T) {
	prs := prStates()
	prs["o/private#2"] = authapi.PullRequest{Repo: "o/private", Number: 2, URL: authapi.PRURL("o/private", 2), Error: "not found, or the GitHub credential can't see it"}
	r := New()
	r.PRs = func(repo string, n int) (authapi.PullRequest, bool) {
		p, ok := prs[authapi.PRKey(repo, n)]
		return p, ok
	}
	snap := harness.Snapshot{Entries: []harness.Entry{
		{Kind: "text", Text: "Opened https://github.com/rex-agents/r-x/pull/38. Also https://github.com/rex-agents/r-x/pull/39, https://github.com/rex-agents/r-x/pull/37, https://github.com/rex-agents/r-x/pull/30 and https://github.com/rex-agents/r-x/pull/41."},
		{Kind: "user", From: "you", Text: "and https://github.com/o/private/pull/2 and https://github.com/o/later/pull/9?"},
	}}
	out := ansi.Strip(r.Render(snap, 80, false, nil, "t:"))
	for _, want := range []string{
		"⇄ rex-agents/r-x #38", "● open", "web: a pull request widget", "octo · main ← feat/pr-widget · +120 −7 5 files",
		"checks ✓ 12  ✗ 2  ◌ 1  failing: lint, test (macos)", "○ review required · no conflicts · updated 3h ago",
		"https://github.com/rex-agents/r-x/pull/38",
		"● draft", "spike: proxmox backend", "● merged", "✓ 14", "✓ approved", "● closed", "an old idea",
		"± changes requested · ✗ conflicts",
		"⇄ o/private #2", "GitHub", "not found, or the GitHub credential can't see it", "https://github.com/o/private/pull/2",
		"⇄ o/later #9", "…", "https://github.com/o/later/pull/9",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("transcript lacks %q\n%s", want, out)
		}
	}
	for _, l := range strings.Split(out, "\n") {
		if w := ansi.StringWidth(l); w > 80 {
			t.Errorf("line %d wide: %q", w, l)
		}
	}
	if strings.Count(out, "╭") != 7 {
		t.Errorf("%d cards, want 7\n%s", strings.Count(out, "╭"), out)
	}
	if testing.Verbose() {
		t.Log("\n" + out)
	}

	// A rux ui PullRequest is the same card.
	ui := ansi.Strip(r.UI(`{"root":"a","elements":{"a":{"type":"PullRequest","props":{"repo":"rex-agents/r-x","number":37}}}}`, 70, false))
	if !strings.Contains(ui, "● merged") || !strings.Contains(ui, "site: the landing page") {
		t.Errorf("PullRequest element:\n%s", ui)
	}
	if bad := ansi.Strip(r.UI(`{"root":"a","elements":{"a":{"type":"PullRequest","props":{"repo":"x"}}}}`, 70, false)); !strings.Contains(bad, "needs repo and number") {
		t.Errorf("a PullRequest without a number: %s", bad)
	}
}
