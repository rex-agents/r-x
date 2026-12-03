package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// Pull request cards (authapi/pr.go): GET /api/github/pr?repo=OWNER/REPO&number=N (or url=…) is
// the PR as a card shows it. The authority asks GitHub's GraphQL API once per PR (state, branches,
// size, the head commit's checks, the review decision and mergeability in one request) with the
// GitHub credential from rix, and keeps the answer for prTTL; refresh=1 (a card coming back into
// view) takes anything older than prRefreshTTL. The token stays here. With no credential, no
// access or no rate limit left, the card is plain: repo#number, the link and why (Error).

const (
	prTTL        = 45 * time.Second
	prRefreshTTL = 10 * time.Second
	// prUnknownTTL is how long an open PR whose mergeability GitHub hasn't worked out yet is kept.
	prUnknownTTL = 5 * time.Second
	prCacheMax   = 500
	// prReserve is the GraphQL budget left for everything else: below it, cards wait for the
	// reset and show what they had.
	prReserve = 100
)

// ghGraphQLURL is GitHub's GraphQL endpoint; a variable so tests can point it at a fake.
var ghGraphQLURL = "https://api.github.com/graphql"

// prCache holds the PRs fetched lately, and the rate limit's state.
type prCache struct {
	mu         sync.Mutex
	m          map[string]*prEntry
	limitUntil time.Time // out of rate limit until then
}

type prEntry struct {
	pr      authapi.PullRequest
	at      time.Time
	loading chan struct{} // closed when the fetch in flight is done
}

// ghToken is the GitHub token from the authority's default vault, as credential gets it
// (without the account lookup the commit identity needs).
func (g *github) ghToken() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return g.tokenFrom(ctx, g.defaultVault(), "")
}

// pullRequest is the PR repo#n as cached, fetched when it's older than prTTL (prRefreshTTL with
// refresh). Concurrent asks for one PR share a fetch.
func (g *github) pullRequest(repo string, n int, refresh bool) authapi.PullRequest {
	key := authapi.PRKey(repo, n)
	c := &g.prs
	c.mu.Lock()
	if c.m == nil {
		c.m = map[string]*prEntry{}
	}
	e := c.m[key]
	ttl := prTTL
	if refresh {
		ttl = prRefreshTTL
	}
	if e != nil && e.loading != nil {
		wait := e.loading
		c.mu.Unlock()
		<-wait
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.m[key].pr
	}
	if e != nil && time.Since(e.at) < ttl {
		c.mu.Unlock()
		return e.pr
	}
	if until := c.limitUntil; time.Now().Before(until) {
		defer c.mu.Unlock()
		if e != nil {
			return e.pr
		}
		return plainPR(repo, n, "GitHub's rate limit is used up until "+until.Local().Format("15:04"))
	}
	if e == nil {
		if len(c.m) >= prCacheMax {
			c.evictLocked()
		}
		e = &prEntry{}
		c.m[key] = e
	}
	done := make(chan struct{})
	e.loading = done
	old := e.pr
	c.mu.Unlock()

	pr, limit := g.fetchPR(repo, n)

	c.mu.Lock()
	defer c.mu.Unlock()
	if !limit.IsZero() && limit.After(c.limitUntil) {
		c.limitUntil = limit
	}
	if pr.State == "" && old.State != "" && pr.Error != errNoPR {
		// GitHub didn't answer this time (rate limit, network): keep what the card showed.
		pr = old
	}
	e.pr, e.at, e.loading = pr, time.Now(), nil
	if pr.Mergeable == authapi.PRUnknown {
		// GitHub works mergeability out in the background after the first ask: ask again soon.
		e.at = time.Now().Add(prUnknownTTL - prTTL)
	}
	close(done)
	return pr
}

// evictLocked drops the oldest quarter of the cache.
func (c *prCache) evictLocked() {
	type ka struct {
		k  string
		at time.Time
	}
	var all []ka
	for k, e := range c.m {
		if e.loading == nil {
			all = append(all, ka{k, e.at})
		}
	}
	for range len(all) / 4 {
		oldest := 0
		for i := range all {
			if all[i].at.Before(all[oldest].at) {
				oldest = i
			}
		}
		delete(c.m, all[oldest].k)
		all = append(all[:oldest], all[oldest+1:]...)
	}
}

// plainPR is the card for a PR the authority couldn't fetch: its link and why.
func plainPR(repo string, n int, why string) authapi.PullRequest {
	return authapi.PullRequest{Repo: repo, Number: n, URL: authapi.PRURL(repo, n), Error: why}
}

// errNoPR is a PR's Error when GitHub says it isn't there, or the credential can't see it.
const errNoPR = "not found, or the GitHub credential can't see it"

const prQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    nameWithOwner
    pullRequest(number: $number) {
      number title url state isDraft updatedAt additions deletions changedFiles
      baseRefName headRefName mergeable reviewDecision
      author { login }
      latestOpinionatedReviews(first: 20) { nodes { state } }
      commits(last: 1) { nodes { commit { statusCheckRollup { contexts(first: 100) { nodes {
        __typename
        ... on CheckRun { name status conclusion }
        ... on StatusContext { context state }
      } } } } } }
    }
  }
}`

// ghPRResponse is prQuery's answer.
type ghPRResponse struct {
	Data struct {
		Repository *struct {
			NameWithOwner string `json:"nameWithOwner"`
			PullRequest   *struct {
				Number                   int                     `json:"number"`
				Title                    string                  `json:"title"`
				URL                      string                  `json:"url"`
				State                    string                  `json:"state"`
				IsDraft                  bool                    `json:"isDraft"`
				UpdatedAt                string                  `json:"updatedAt"`
				Additions                int                     `json:"additions"`
				Deletions                int                     `json:"deletions"`
				ChangedFiles             int                     `json:"changedFiles"`
				BaseRefName              string                  `json:"baseRefName"`
				HeadRefName              string                  `json:"headRefName"`
				Mergeable                string                  `json:"mergeable"`
				ReviewDecision           string                  `json:"reviewDecision"`
				Author                   *struct{ Login string } `json:"author"`
				LatestOpinionatedReviews struct {
					Nodes []struct{ State string } `json:"nodes"`
				} `json:"latestOpinionatedReviews"`
				Commits struct {
					Nodes []struct {
						Commit struct {
							StatusCheckRollup *struct {
								Contexts struct {
									Nodes []ghCheck `json:"nodes"`
								} `json:"contexts"`
							} `json:"statusCheckRollup"`
						} `json:"commit"`
					} `json:"nodes"`
				} `json:"commits"`
			} `json:"pullRequest"`
		} `json:"repository"`
	} `json:"data"`
	Errors []struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"errors"`
}

// ghCheck is a check run (name, status, conclusion) or a commit status (context, state).
type ghCheck struct {
	Typename   string `json:"__typename"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	Context    string `json:"context"`
	State      string `json:"state"`
}

// fetchPR asks GitHub for repo#n. limit, when set, is when the rate limit allows asking again.
func (g *github) fetchPR(repo string, n int) (authapi.PullRequest, time.Time) {
	token, err := g.ghToken()
	if err != nil {
		return plainPR(repo, n, "no GitHub credential on the authority (rix auth github): "+err.Error()), time.Time{}
	}
	owner, name, _ := strings.Cut(repo, "/")
	body, _ := json.Marshal(map[string]any{"query": prQuery, "variables": map[string]any{"owner": owner, "name": name, "number": n}})
	req, err := http.NewRequest("POST", ghGraphQLURL, bytes.NewReader(body))
	if err != nil {
		return plainPR(repo, n, err.Error()), time.Time{}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := ghClient.Do(req)
	if err != nil {
		log.Printf("GitHub PR %s#%d: %v", repo, n, err)
		return plainPR(repo, n, "couldn't reach GitHub"), time.Time{}
	}
	defer resp.Body.Close()
	limit := rateLimitReset(resp)
	var out ghPRResponse
	decErr := json.NewDecoder(resp.Body).Decode(&out)
	switch {
	case resp.StatusCode == 401:
		return plainPR(repo, n, "GitHub rejected the authority's credential"), limit
	case resp.StatusCode == 403 && limit.IsZero():
		// Not the rate limit: SAML SSO, an IP allow list, a token without access.
		return plainPR(repo, n, "GitHub refused the authority's credential for "+repo), limit
	case resp.StatusCode == 403 || resp.StatusCode == 429:
		if limit.IsZero() {
			limit = time.Now().Add(time.Minute)
		}
		return plainPR(repo, n, "GitHub's rate limit is used up until "+limit.Local().Format("15:04")), limit
	case resp.StatusCode != 200:
		return plainPR(repo, n, "GitHub answered "+resp.Status), limit
	case decErr != nil:
		return plainPR(repo, n, "GitHub: "+decErr.Error()), limit
	}
	r := out.Data.Repository
	if r == nil || r.PullRequest == nil {
		why := errNoPR
		for _, e := range out.Errors {
			switch e.Type {
			case "RATE_LIMITED":
				if limit.IsZero() {
					limit = time.Now().Add(time.Minute)
				}
				return plainPR(repo, n, "GitHub's rate limit is used up until "+limit.Local().Format("15:04")), limit
			case "NOT_FOUND", "FORBIDDEN":
			default:
				why = "GitHub: " + e.Message
			}
		}
		return plainPR(repo, n, why), limit
	}
	p := r.PullRequest
	pr := authapi.PullRequest{Repo: cmpOrStr(r.NameWithOwner, repo), Number: n, URL: cmpOrStr(p.URL, authapi.PRURL(repo, n)),
		Title: p.Title, Base: p.BaseRefName, Head: p.HeadRefName, Additions: p.Additions, Deletions: p.Deletions,
		Files: p.ChangedFiles, Updated: p.UpdatedAt, Fetched: time.Now().UTC().Format(time.RFC3339)}
	if p.Author != nil {
		pr.Author = p.Author.Login
	}
	switch {
	case p.State == "MERGED":
		pr.State = authapi.PRMerged
	case p.State == "CLOSED":
		pr.State = authapi.PRClosed
	case p.IsDraft:
		pr.State = authapi.PRDraft
	default:
		pr.State = authapi.PROpen
	}
	if pr.State == authapi.PROpen || pr.State == authapi.PRDraft {
		switch p.Mergeable {
		case "MERGEABLE":
			pr.Mergeable = authapi.PRMergeable
		case "CONFLICTING":
			pr.Mergeable = authapi.PRConflicts
		default:
			pr.Mergeable = authapi.PRUnknown
		}
	}
	// reviewDecision is null where the base branch doesn't require reviews (and often once merged
	// or closed): then the reviewers' latest approvals or change requests say it.
	pr.Review = strings.ToLower(p.ReviewDecision)
	if pr.Review == "" {
		for _, r := range p.LatestOpinionatedReviews.Nodes {
			switch r.State {
			case "CHANGES_REQUESTED":
				pr.Review = authapi.PRChangesRequested
			case "APPROVED":
				if pr.Review == "" {
					pr.Review = authapi.PRApproved
				}
			}
		}
	}
	if (pr.State == authapi.PRMerged || pr.State == authapi.PRClosed) && pr.Review == authapi.PRReviewRequired {
		pr.Review = "" // nothing to ask of anyone now
	}
	if ns := p.Commits.Nodes; len(ns) > 0 && ns[0].Commit.StatusCheckRollup != nil {
		pr.Checks = summarizeChecks(ns[0].Commit.StatusCheckRollup.Contexts.Nodes)
	}
	return pr, limit
}

// summarizeChecks counts checks as passing, failing or pending, naming the failing ones.
func summarizeChecks(cs []ghCheck) *authapi.PRChecks {
	if len(cs) == 0 {
		return nil
	}
	out := &authapi.PRChecks{}
	for _, c := range cs {
		name, result := c.Name, c.Conclusion
		if c.Typename == "StatusContext" {
			name, result = c.Context, c.State
		} else if c.Status != "COMPLETED" {
			result = "PENDING"
		}
		switch result {
		case "SUCCESS":
			out.Passing++
		case "NEUTRAL", "SKIPPED":
			out.Skipped++ // as GitHub counts them: neither passing nor failing
		case "FAILURE", "ERROR", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED", "STARTUP_FAILURE":
			out.Failing++
			if !slices.Contains(out.Failed, name) { // a check run by two events (push, pull_request)
				out.Failed = append(out.Failed, name)
			}
		default: // PENDING, EXPECTED, STALE, QUEUED, IN_PROGRESS…
			out.Pending++
		}
	}
	return out
}

// rateLimitReset is when GitHub's rate limit allows asking again, when this response says it's
// (nearly) used up: x-ratelimit-remaining under prReserve, or a secondary limit's retry-after.
func rateLimitReset(resp *http.Response) time.Time {
	if s := resp.Header.Get("Retry-After"); s != "" {
		if secs, err := strconv.Atoi(s); err == nil {
			return time.Now().Add(time.Duration(secs) * time.Second)
		}
	}
	rem, err := strconv.Atoi(resp.Header.Get("X-RateLimit-Remaining"))
	if err != nil || rem >= prReserve {
		return time.Time{}
	}
	reset, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64)
	if err != nil {
		return time.Now().Add(time.Minute)
	}
	return time.Unix(reset, 0)
}

func cmpOrStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// prQueryArgs reads a PR from GET /api/github/pr's query: repo and number, or url.
func prQueryArgs(r *http.Request) (string, int, error) {
	q := r.URL.Query()
	n, _ := strconv.Atoi(q.Get("number"))
	repo, n, ok := authapi.ParsePRRef(q.Get("repo"), n, q.Get("url"))
	if !ok {
		return "", 0, errors.New("want repo=OWNER/REPO&number=N, or url=https://github.com/OWNER/REPO/pull/N")
	}
	return repo, n, nil
}

// handlePR is GET /api/github/pr: a pull request's card.
func (s *server) handlePR(w http.ResponseWriter, r *http.Request) {
	repo, n, err := prQueryArgs(r)
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	if !s.gh.enabled() {
		writeJSONResp(w, 200, plainPR(repo, n, "GitHub access is off (rux serve --github=false)"))
		return
	}
	writeJSONResp(w, 200, s.gh.pullRequest(repo, n, r.URL.Query().Get("refresh") == "1"))
}

// handleFriendPR is GET /api/github/pr for a friend (members.go): only a PR one of the threads
// shared with them links (thread=ID), or of that thread's repo, so a friend can't read the
// owner's other private repos through the authority's credential.
func (s *server) handleFriendPR(w http.ResponseWriter, r *http.Request) {
	repo, n, err := prQueryArgs(r)
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	g := guestOf(r)
	t := s.get(r.URL.Query().Get("thread"))
	if g == nil || t == nil || !sharedWith(t, g.Login) || !threadMentionsPR(t, repo, n) {
		writeJSONResp(w, 200, plainPR(repo, n, "this pull request isn't in a thread shared with you"))
		return
	}
	s.handlePR(w, r)
}

// threadMentionsPR says t's conversation links repo#n, or t works on repo.
func threadMentionsPR(t *thread, repo string, n int) bool {
	key := authapi.PRKey(repo, n)
	needle := []byte("/pull/" + strconv.Itoa(n))
	links := func(ev []byte) bool {
		if !bytes.Contains(ev, needle) {
			return false
		}
		// Events are JSON: the URL sits in a string, which FindPRs reads as it is.
		for _, p := range authapi.FindPRs(string(ev)) {
			if p.Key() == key {
				return true
			}
		}
		return false
	}
	t.mu.Lock()
	if strings.EqualFold(repoSlug(t.meta.Repo), repo) {
		t.mu.Unlock()
		return true
	}
	for _, ev := range t.events {
		if links(ev) {
			t.mu.Unlock()
			return true
		}
	}
	older := t.diskReaderLocked() // events no longer in memory, read without the lock
	t.mu.Unlock()
	found := false
	older.scan(func(ev []byte) bool {
		found = links(ev)
		return !found
	})
	return found
}

// repoSlug is owner/name of a GitHub repo given as owner/name or a URL; "" otherwise.
func repoSlug(repo string) string {
	repo = strings.TrimSpace(repo)
	for _, p := range []string{"https://github.com/", "http://github.com/", "git@github.com:", "github.com/"} {
		repo = strings.TrimPrefix(repo, p)
	}
	repo = strings.TrimSuffix(strings.TrimSuffix(repo, "/"), ".git")
	if !authapi.ValidRepo(repo) {
		return ""
	}
	return repo
}

// rixGitHubCredential is where ghToken gets the token; tests replace it.
var rixGitHubCredential = rixGitHub
