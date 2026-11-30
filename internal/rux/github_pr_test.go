package rux

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// fakeGitHubPRs is a GitHub GraphQL endpoint that knows a few PRs of o/r by number, counting the
// requests it gets.
// prHeads are the fake PRs' branches.
var prHeads = map[int]string{1: "feat/pr-widget", 2: "spike/proxmox", 3: "feat/landing-page", 4: "old/accounts", 5: "feat/model-accounts"}

// prTitles are the fake PRs' titles.
var prTitles = map[int]string{1: "web: a pull request widget in the app and the TUI", 2: "spike: a proxmox backend (LXC and cloud-init)",
	3: "site: pick your agent in the quick start", 4: "an older take on model accounts", 5: "model accounts: named accounts per provider"}

func fakeGitHubPRs(t *testing.T) (*atomic.Int32, *atomic.Value) {
	t.Helper()
	var hits atomic.Int32
	var remaining atomic.Value // the X-RateLimit-Remaining to answer with
	remaining.Store("4999")
	check := func(name, status, concl string) map[string]any {
		return map[string]any{"__typename": "CheckRun", "name": name, "status": status, "conclusion": concl}
	}
	pr := func(n int, state string, draft bool, mergeable, review string, checks []map[string]any) map[string]any {
		var rollup any
		if checks != nil {
			rollup = map[string]any{"contexts": map[string]any{"nodes": checks}}
		}
		return map[string]any{"number": n, "title": prTitles[n], "url": fmt.Sprintf("https://github.com/o/r/pull/%d", n),
			"state": state, "isDraft": draft, "updatedAt": "2026-11-30T10:00:00Z", "additions": 120, "deletions": 7, "changedFiles": 5,
			"baseRefName": "main", "headRefName": prHeads[n], "mergeable": mergeable, "reviewDecision": review,
			"author":  map[string]any{"login": "octo"},
			"commits": map[string]any{"nodes": []any{map[string]any{"commit": map[string]any{"statusCheckRollup": rollup}}}}}
	}
	prs := map[int]map[string]any{
		1: pr(1, "OPEN", false, "MERGEABLE", "REVIEW_REQUIRED", []map[string]any{
			check("build", "COMPLETED", "SUCCESS"), check("lint", "COMPLETED", "FAILURE"), check("test (macos)", "IN_PROGRESS", ""),
			{"__typename": "StatusContext", "context": "ci/legacy", "state": "ERROR"}, check("docs", "COMPLETED", "SKIPPED"), check("lint", "COMPLETED", "FAILURE")}),
		2: pr(2, "OPEN", true, "UNKNOWN", "", nil),
		3: pr(3, "MERGED", false, "UNKNOWN", "APPROVED", []map[string]any{check("build", "COMPLETED", "SUCCESS")}),
		4: pr(4, "CLOSED", false, "UNKNOWN", "", nil),
		5: pr(5, "OPEN", false, "CONFLICTING", "CHANGES_REQUESTED", nil),
		6: pr(6, "OPEN", false, "MERGEABLE", "", nil),
		7: pr(7, "MERGED", false, "UNKNOWN", "REVIEW_REQUIRED", nil),
	}
	// No review required, but a reviewer approved: reviewDecision is null.
	prs[4]["deletions"] = 0
	prs[6]["latestOpinionatedReviews"] = map[string]any{"nodes": []any{map[string]any{"state": "COMMENTED"}, map[string]any{"state": "APPROVED"}}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"message":"Bad credentials"}`)
			return
		}
		var body struct {
			Variables struct {
				Owner, Name string
				Number      int
			}
		}
		json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("X-RateLimit-Remaining", remaining.Load().(string))
		w.Header().Set("X-RateLimit-Reset", fmt.Sprint(time.Now().Add(20*time.Minute).Unix()))
		switch {
		case body.Variables.Name == "sso":
			w.WriteHeader(403)
			fmt.Fprint(w, `{"message":"Resource protected by organization SAML enforcement."}`)
			return
		case body.Variables.Name == "limited":
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(403)
			fmt.Fprint(w, `{"message":"API rate limit exceeded"}`)
			return
		}
		p, ok := prs[body.Variables.Number]
		if !ok || body.Variables.Owner != "o" || body.Variables.Name != "r" {
			fmt.Fprint(w, `{"data":{"repository":null},"errors":[{"type":"NOT_FOUND","message":"Could not resolve to a Repository"}]}`)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"repository": map[string]any{"nameWithOwner": "o/r", "pullRequest": p}}})
	}))
	t.Cleanup(srv.Close)
	old := ghGraphQLURL
	ghGraphQLURL = srv.URL
	t.Cleanup(func() { ghGraphQLURL = old })
	return &hits, &remaining
}

func getPR(t *testing.T, h http.Handler, query string) authapi.PullRequest {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/github/pr?"+query, nil))
	if rec.Code != 200 {
		t.Fatalf("GET %s: %d %s", query, rec.Code, rec.Body)
	}
	var pr authapi.PullRequest
	if err := json.Unmarshal(rec.Body.Bytes(), &pr); err != nil {
		t.Fatal(err)
	}
	return pr
}

func prServer(gh *github) (*server, http.Handler) {
	s := &server{threads: map[string]*thread{}, gh: gh}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/github/pr", s.handlePR)
	return s, mux
}

func TestPREndpointStates(t *testing.T) {
	hits, _ := fakeGitHubPRs(t)
	_, h := prServer(&github{token: "tok", tokenAt: time.Now()})

	open := getPR(t, h, "repo=o/r&number=1")
	if open.State != "open" || open.Title != prTitles[1] || open.Author != "octo" || open.Base != "main" || open.Head != "feat/pr-widget" ||
		open.Additions != 120 || open.Deletions != 7 || open.Files != 5 || open.Review != "review_required" || open.Mergeable != "mergeable" ||
		open.Updated != "2026-11-30T10:00:00Z" || open.Error != "" || open.URL != "https://github.com/o/r/pull/1" {
		t.Errorf("open PR = %+v", open)
	}
	if c := open.Checks; c == nil || c.Passing != 1 || c.Skipped != 1 || c.Failing != 3 || c.Pending != 1 || strings.Join(c.Failed, ",") != "lint,ci/legacy" {
		t.Errorf("open PR checks = %+v", c)
	}
	if p := getPR(t, h, "repo=o/r&number=2"); p.State != "draft" || p.Checks != nil || p.Mergeable != "unknown" || p.Review != "" {
		t.Errorf("draft PR = %+v", p)
	}
	if p := getPR(t, h, "url="+url.QueryEscape("https://github.com/o/r/pull/3/files")); p.State != "merged" || p.Mergeable != "" || p.Review != "approved" || p.Checks.Passing != 1 {
		t.Errorf("merged PR = %+v", p)
	}
	if p := getPR(t, h, "repo=o/r%234"); p.State != "closed" || p.Mergeable != "" {
		t.Errorf("closed PR = %+v", p)
	}
	if p := getPR(t, h, "repo=o/r&number=5"); p.State != "open" || p.Mergeable != "conflicts" || p.Review != "changes_requested" {
		t.Errorf("conflicting PR = %+v", p)
	}
	if p := getPR(t, h, "repo=o/r&number=6"); p.Review != "approved" {
		t.Errorf("approved without a required review = %+v", p)
	}
	if p := getPR(t, h, "repo=o/r&number=7"); p.State != "merged" || p.Review != "" || p.Mergeable != "" {
		t.Errorf("merged with review_required = %+v", p)
	}
	if p := getPR(t, h, "repo=o/r&number=404"); p.State != "" || !strings.Contains(p.Error, "not found") || p.URL != "https://github.com/o/r/pull/404" {
		t.Errorf("missing PR = %+v", p)
	}
	if p := getPR(t, h, "repo=o/sso&number=1"); p.State != "" || !strings.Contains(p.Error, "refused") {
		t.Errorf("403 PR = %+v", p)
	}
	if n := hits.Load(); n != 9 {
		t.Errorf("GitHub asked %d times, want 9", n)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/github/pr?repo=o/r/issues&number=1", nil))
	if rec.Code != 400 {
		t.Errorf("a bad repo: %d, want 400", rec.Code)
	}
}

func TestPREndpointCaches(t *testing.T) {
	hits, remaining := fakeGitHubPRs(t)
	s, h := prServer(&github{token: "tok", tokenAt: time.Now()})
	getPR(t, h, "repo=o/r&number=1")
	getPR(t, h, "repo=O/R&number=1")           // same PR, other case
	getPR(t, h, "repo=o/r&number=1&refresh=1") // fresher than prRefreshTTL
	if n := hits.Load(); n != 1 {
		t.Fatalf("GitHub asked %d times, want 1 (cached)", n)
	}
	age := func(d time.Duration) {
		s.gh.prs.mu.Lock()
		s.gh.prs.m["o/r#1"].at = time.Now().Add(-d)
		s.gh.prs.mu.Unlock()
	}
	age(20 * time.Second)
	getPR(t, h, "repo=o/r&number=1")
	if n := hits.Load(); n != 1 {
		t.Fatalf("GitHub asked %d times, want 1 (still within prTTL)", n)
	}
	getPR(t, h, "repo=o/r&number=1&refresh=1")
	if n := hits.Load(); n != 2 {
		t.Fatalf("GitHub asked %d times, want 2 (refresh of a 20s old card)", n)
	}
	age(time.Minute)
	getPR(t, h, "repo=o/r&number=1")
	if n := hits.Load(); n != 3 {
		t.Fatalf("GitHub asked %d times, want 3 (expired)", n)
	}

	// Nearly out of rate limit: cards keep what they had and new ones are plain until the reset.
	remaining.Store("3")
	age(time.Minute)
	if p := getPR(t, h, "repo=o/r&number=1"); p.State != "open" {
		t.Fatalf("PR with the limit nearly used = %+v", p)
	}
	before := hits.Load()
	if p := getPR(t, h, "repo=o/r&number=2"); p.State != "" || !strings.Contains(p.Error, "rate limit") {
		t.Errorf("new PR while rate limited = %+v", p)
	}
	age(time.Minute)
	if p := getPR(t, h, "repo=o/r&number=1"); p.State != "open" {
		t.Errorf("cached PR while rate limited = %+v", p)
	}
	if n := hits.Load(); n != before {
		t.Errorf("GitHub asked %d more times while rate limited", n-before)
	}
}

func TestPREndpointRateLimited(t *testing.T) {
	hits, _ := fakeGitHubPRs(t)
	_, h := prServer(&github{token: "tok", tokenAt: time.Now()})
	if p := getPR(t, h, "repo=o/limited&number=1"); !strings.Contains(p.Error, "rate limit") {
		t.Errorf("rate limited PR = %+v", p)
	}
	getPR(t, h, "repo=o/r&number=1")
	if n := hits.Load(); n != 1 {
		t.Errorf("GitHub asked %d times, want 1: it said the limit was used up", n)
	}
}

func TestPREndpointWithoutGitHub(t *testing.T) {
	hits, _ := fakeGitHubPRs(t)
	old := rixGitHubCredential
	rixGitHubCredential = func() (*rixGitHubCred, error) { return nil, errors.New("no GitHub credential") }
	t.Cleanup(func() { rixGitHubCredential = old })

	_, h := prServer(&github{})
	p := getPR(t, h, "repo=o/r&number=1")
	if p.State != "" || p.Repo != "o/r" || p.Number != 1 || p.URL != "https://github.com/o/r/pull/1" || !strings.Contains(p.Error, "rix auth github") {
		t.Errorf("PR without a credential = %+v", p)
	}
	_, h = prServer(&github{off: true})
	if p := getPR(t, h, "repo=o/r&number=1"); p.State != "" || !strings.Contains(p.Error, "off") {
		t.Errorf("PR with GitHub off = %+v", p)
	}
	_, h = prServer(&github{token: "bad", tokenAt: time.Now()})
	if p := getPR(t, h, "repo=o/r&number=1"); p.State != "" || !strings.Contains(p.Error, "rejected") {
		t.Errorf("PR with a bad token = %+v", p)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("GitHub asked %d times, want 1 (only with the bad token)", n)
	}
}

func TestPREndpointForFriends(t *testing.T) {
	fakeGitHubPRs(t)
	dir := t.TempDir()
	s, _ := prServer(&github{token: "tok", tokenAt: time.Now()})
	th, err := openThread(filepath.Join(dir, "t1"), &threadMeta{ID: "t1", Token: "x", Status: "idle", Repo: "https://github.com/o/other.git", Shared: []string{"amy@example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	th.mu.Lock()
	th.events = append(th.events, []byte(`{"id":1,"ev":{"type":"assistant","text":"opened https://github.com/o/r/pull/3."}}`))
	th.mu.Unlock()
	s.threads["t1"] = th
	amy := &member{Login: "amy@example.com"}
	ask := func(q string, m *member) authapi.PullRequest {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/github/pr?"+q, nil)
		if m != nil {
			r = withGuest(r, m)
		}
		s.handleFriendPR(rec, r)
		var pr authapi.PullRequest
		json.Unmarshal(rec.Body.Bytes(), &pr)
		return pr
	}
	if p := ask("repo=o/r&number=3&thread=t1", amy); p.State != "merged" {
		t.Errorf("a PR the shared thread links = %+v", p)
	}
	if p := ask("repo=o/other&number=9&thread=t1", amy); p.Error == "" || !strings.Contains(p.Error, "not found") {
		t.Errorf("a PR of the shared thread's repo = %+v (want it asked of GitHub)", p)
	}
	for _, c := range []struct {
		q string
		m *member
	}{
		{"repo=o/r&number=1&thread=t1", amy},                     // not in the thread
		{"repo=o/r&number=3", amy},                               // no thread
		{"repo=o/r&number=3&thread=t1", &member{Login: "bob@x"}}, // not shared with bob
	} {
		if p := ask(c.q, c.m); p.State != "" || !strings.Contains(p.Error, "shared with you") {
			t.Errorf("%s as %s = %+v, want a plain card", c.q, c.m.Login, p)
		}
	}
}

// An open PR whose mergeability GitHub hasn't worked out yet is asked about again after
// prUnknownTTL, not prTTL.
func TestPREndpointMergeableUnknown(t *testing.T) {
	hits, _ := fakeGitHubPRs(t)
	s, h := prServer(&github{token: "tok", tokenAt: time.Now()})
	if p := getPR(t, h, "repo=o/r&number=2"); p.Mergeable != "unknown" {
		t.Fatalf("draft = %+v", p)
	}
	getPR(t, h, "repo=o/r&number=2")
	if n := hits.Load(); n != 1 {
		t.Fatalf("asked %d times right away, want 1", n)
	}
	s.gh.prs.mu.Lock()
	s.gh.prs.m["o/r#2"].at = s.gh.prs.m["o/r#2"].at.Add(-prUnknownTTL)
	s.gh.prs.mu.Unlock()
	getPR(t, h, "repo=o/r&number=2")
	if n := hits.Load(); n != 2 {
		t.Errorf("asked %d times after prUnknownTTL, want 2", n)
	}
}
