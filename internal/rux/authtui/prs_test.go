package authtui

import (
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// rux agent on a conversation linking pull requests: each is a card with what the authority says
// of it, and a PR it can't fetch is a plain card with why.
func TestChatPullRequestCards(t *testing.T) {
	f := newFake(t)
	f.events = map[string][]string{"m-web": {
		`{"id":1,"ts":1,"ev":{"type":"rux_user","text":"what's open?"}}`,
		`{"id":2,"ts":2,"ev":{"type":"assistant","message":{"content":[{"type":"text","text":"Opened https://github.com/o/r/pull/38, and https://github.com/o/secret/pull/2 needs a look."}]}}}`,
		`{"id":3,"ts":3,"ev":{"type":"result","duration_ms":1000,"num_turns":1}}`,
	}}
	f.prs = map[string]authapi.PullRequest{"o/r#38": {Repo: "o/r", Number: 38, URL: "https://github.com/o/r/pull/38", State: "open",
		Title: "web: a pull request widget", Author: "octo", Base: "main", Head: "feat/pr-widget", Additions: 120, Deletions: 7, Files: 5,
		Checks: &authapi.PRChecks{Passing: 3, Failing: 1, Failed: []string{"lint"}}, Review: "approved", Mergeable: "conflicts"}}
	m := bootChat(t, f, Target{Thread: "m-web"})
	v := chatView(m)
	for _, want := range []string{"⇄ o/r #38", "● open", "web: a pull request widget", "octo", "main ← feat/pr-widget", "+120 −7 5 files",
		"✓ 3", "✗ 1", "failing: lint", "✓ approved", "✗ conflicts", "⇄ o/secret #2", "no GitHub credential", "https://github.com/o/secret/pull/2"} {
		if !strings.Contains(v, want) {
			t.Errorf("conversation lacks %q\n%s", want, v)
		}
	}
	f.mu.Lock()
	asks := strings.Join(f.prAsks, ",")
	f.mu.Unlock()
	if asks != "o/r#38 ,o/secret#2 " && asks != "o/secret#2 ,o/r#38 " {
		t.Errorf("asked the authority %q, want each PR once", asks)
	}

	// A card drawn again after prStale asks again, with refresh.
	for k, it := range m.links.prs {
		it.at = time.Now().Add(-2 * prStale)
		m.links.prs[k] = it
	}
	m.repaint()
	chatView(m)
	drive(m, m.links.fetchAll(m.c))
	f.mu.Lock()
	n := len(f.prAsks)
	last := f.prAsks[n-1]
	f.mu.Unlock()
	if n != 4 || !strings.HasSuffix(last, " 1") {
		t.Errorf("after prStale: %d asks, last %q; want 4, with refresh", n, last)
	}
}
