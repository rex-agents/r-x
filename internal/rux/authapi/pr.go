package authapi

import (
	"regexp"
	"strconv"
	"strings"
)

// Pull request cards: a GitHub pull request link in a conversation
// (https://github.com/OWNER/REPO/pull/N) is drawn as a card with the PR's state, branches, size,
// checks and reviews, and so is a rux ui PullRequest element ({repo, number} or {url}). The
// authority fetches the PR with its GitHub credential (GET /api/github/pr?repo=OWNER/REPO&number=N)
// and caches it briefly; the token never leaves the authority. Without a credential or access, the
// card is plain: repo#number, the link and a hint (Error).

// PullRequest is what a PR card shows.
type PullRequest struct {
	Repo   string `json:"repo"` // owner/name
	Number int    `json:"number"`
	URL    string `json:"url"`
	// State is open, draft, merged or closed; empty when the PR couldn't be fetched (see Error).
	State     string `json:"state,omitempty"`
	Title     string `json:"title,omitempty"`
	Author    string `json:"author,omitempty"`
	Base      string `json:"base,omitempty"`
	Head      string `json:"head,omitempty"`
	Additions int    `json:"additions,omitempty"`
	Deletions int    `json:"deletions,omitempty"`
	Files     int    `json:"files,omitempty"`
	// Checks is the CI checks on the head commit; nil when it has none.
	Checks *PRChecks `json:"checks,omitempty"`
	// Review is approved, changes_requested, review_required or "" (no review needed).
	Review string `json:"review,omitempty"`
	// Mergeable is mergeable, conflicts or unknown (GitHub is still working it out); "" once
	// merged or closed.
	Mergeable string `json:"mergeable,omitempty"`
	Updated   string `json:"updated,omitempty"` // RFC 3339
	// Fetched is when the authority asked GitHub (RFC 3339).
	Fetched string `json:"fetched,omitempty"`
	// Error says why the card is plain: no GitHub credential, no access, rate limited, ….
	Error string `json:"error,omitempty"`
}

// PRChecks counts a head commit's CI checks.
type PRChecks struct {
	Passing int      `json:"passing"`
	Failing int      `json:"failing"`
	Pending int      `json:"pending"`
	Skipped int      `json:"skipped,omitempty"` // skipped or neutral
	Failed  []string `json:"failed,omitempty"`  // the failing checks' names
}

// PR states, review decisions and mergeability.
const (
	PROpen   = "open"
	PRDraft  = "draft"
	PRMerged = "merged"
	PRClosed = "closed"

	PRApproved         = "approved"
	PRChangesRequested = "changes_requested"
	PRReviewRequired   = "review_required"

	PRMergeable = "mergeable"
	PRConflicts = "conflicts"
	PRUnknown   = "unknown"
)

// PRSpan is a pull request link found in text: s[Start:End] is the URL.
type PRSpan struct {
	Start, End int
	Repo       string // owner/name
	Number     int
	URL        string // https://github.com/owner/name/pull/N
}

// Key is the PR as "owner/name#N".
func (p PRSpan) Key() string { return PRKey(p.Repo, p.Number) }

// PRKey is a PR's cache and lookup key: "owner/name#N", lower-cased (GitHub names aren't case
// sensitive).
func PRKey(repo string, n int) string { return strings.ToLower(repo) + "#" + strconv.Itoa(n) }

// PRURL is a PR's page on GitHub.
func PRURL(repo string, n int) string {
	return "https://github.com/" + repo + "/pull/" + strconv.Itoa(n)
}

// prRE matches a PR's URL, and any page of it (/files, /checks, #discussion_r…); not issues,
// commits or the PR list. The number must end the path segment: /pull/12abc isn't a PR.
var prRE = regexp.MustCompile(`https?://(?:www\.)?github\.com/([A-Za-z0-9](?:[A-Za-z0-9-]{0,38}))/([A-Za-z0-9._-]{1,100})/pull/([0-9]{1,9})((?:/[A-Za-z0-9._-]*)*(?:[?#][^\s<>()\[\]"'` + "`" + `]*)?)`)

// repoRE checks an owner/name.
var repoRE = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})/[A-Za-z0-9._-]{1,100}$`)

// ValidRepo says repo is an owner/name GitHub could have.
func ValidRepo(repo string) bool {
	return repoRE.MatchString(repo) && !strings.HasSuffix(repo, "/.") && !strings.HasSuffix(repo, "/..")
}

// FindPRs returns the GitHub pull request links in s, in order, each PR once. Trailing
// punctuation (a sentence's full stop, a closing bracket) isn't part of the link.
func FindPRs(s string) []PRSpan {
	var out []PRSpan
	seen := map[string]bool{}
	for _, m := range prRE.FindAllStringSubmatchIndex(s, -1) {
		end := m[1]
		// The number must end there or be followed by a path, query or fragment.
		if m[7] < len(s) && m[8] == m[9] {
			if c := s[m[7]]; c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '-' {
				continue
			}
		}
		for end > m[7] && strings.ContainsRune(".,;:!?'\")]}>*_`", rune(s[end-1])) {
			end--
		}
		n, err := strconv.Atoi(s[m[6]:m[7]])
		if err != nil || n <= 0 {
			continue
		}
		repo := s[m[2]:m[3]] + "/" + strings.TrimSuffix(s[m[4]:m[5]], ".git")
		if !ValidRepo(repo) {
			continue
		}
		sp := PRSpan{Start: m[0], End: end, Repo: repo, Number: n, URL: PRURL(repo, n)}
		if seen[sp.Key()] {
			continue
		}
		seen[sp.Key()] = true
		out = append(out, sp)
	}
	return out
}

// ParsePRRef reads a PR given as a URL, "owner/name#N", or repo and number apart. ok is false
// when it isn't one.
func ParsePRRef(repo string, number int, url string) (string, int, bool) {
	if url != "" {
		if ps := FindPRs(url); len(ps) > 0 {
			return ps[0].Repo, ps[0].Number, true
		}
		return "", 0, false
	}
	if r, n, ok := strings.Cut(repo, "#"); ok && number == 0 {
		repo = r
		number, _ = strconv.Atoi(n)
	}
	repo = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(repo), "https://github.com/"), ".git")
	if !ValidRepo(repo) || number <= 0 {
		return "", 0, false
	}
	return repo, number, true
}
