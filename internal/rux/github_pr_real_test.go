package rux

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// realGitHub is a github holding the token in $RUX_GITHUB_TOKEN_FILE, for the tests that ask the
// real GitHub; they skip without it (CI never sets it).
func realGitHub(t *testing.T) *github {
	t.Helper()
	path := os.Getenv("RUX_GITHUB_TOKEN_FILE")
	if path == "" {
		t.Skip("set RUX_GITHUB_TOKEN_FILE to a file with a GitHub token to ask the real GitHub")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return &github{token: strings.TrimSpace(string(b)), tokenAt: time.Now()}
}

// rex-agents/r-x's own PRs, as the real GitHub has them: #38 merged, #39 open with CI checks,
// #33 closed without merging, #13 closed with its head gone (no commits), and one that isn't there.
func TestPRRealGitHub(t *testing.T) {
	g := realGitHub(t)
	for _, c := range []struct {
		n     int
		state string
	}{{38, "merged"}, {39, "open"}, {33, "closed"}, {13, "closed"}, {999999, ""}} {
		p := g.pullRequest("rex-agents/r-x", c.n, false)
		b, _ := json.Marshal(p)
		t.Logf("#%d %s", c.n, b)
		if p.State != c.state {
			t.Errorf("#%d state %q, want %q (error %q)", c.n, p.State, c.state, p.Error)
		}
		if c.state == "" {
			if !strings.Contains(p.Error, "not found") {
				t.Errorf("#%d error %q", c.n, p.Error)
			}
			continue
		}
		if p.Title == "" || p.Author == "" || p.Base != "main" || p.Head == "" || p.Updated == "" || (p.Files == 0 && c.n != 13) {
			t.Errorf("#%d lacks facts: %+v", c.n, p)
		}
		if (c.state == "merged" || c.state == "closed") && p.Mergeable != "" {
			t.Errorf("#%d mergeable %q once %s", c.n, p.Mergeable, c.state)
		}
		if c.state == "open" && p.Mergeable == "" {
			t.Errorf("#%d open without mergeable", c.n)
		}
	}
	if p := g.pullRequest("rex-agents/r-x", 39, false); p.Checks == nil || p.Checks.Passing+p.Checks.Failing+p.Checks.Pending == 0 {
		t.Errorf("#39 has no checks: %+v", p.Checks)
	}
}
