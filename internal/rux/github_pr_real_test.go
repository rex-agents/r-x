package rux

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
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

// The web app's cards for rex-agents/r-x's real PRs; RUX_PR_SHOTS=DIR saves screenshots.
func TestWebPRCardsRealGitHub(t *testing.T) {
	g := realGitHub(t)
	s, th, _ := testServer(t)
	s.gh = g
	app, _ := s.routes()
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	ev := func(format string, args ...any) { th.event(json.RawMessage(fmt.Sprintf(format, args...))) }
	ev(`{"type":"rux_user","text":"where do the iOS review and model accounts PRs stand?","mid":"m1"}`)
	ev(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":%q}]}}`,
		"The iOS review work landed in https://github.com/rex-agents/r-x/pull/38. Model accounts is open as https://github.com/rex-agents/r-x/pull/39, and the voice spike was closed without merging: https://github.com/rex-agents/r-x/pull/33.")
	ev(`{"type":"result","subtype":"success","duration_ms":3000,"num_turns":1}`)

	b := startChrome(t)
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1000, "height": 1000, "deviceScaleFactor": 1, "mobile": false})
	b.navigate(srv.URL + "/#/t/t1")
	var got []string
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		b.eval(`[...document.querySelectorAll(".tx .prcard")].map(e => e.dataset.pr + " " + e.className.replace("prcard ", ""))`, &got)
		if strings.Join(got, ",") == "rex-agents/r-x#38 pr-merged,rex-agents/r-x#39 pr-open,rex-agents/r-x#33 pr-closed" {
			break
		}
	}
	if strings.Join(got, ",") != "rex-agents/r-x#38 pr-merged,rex-agents/r-x#39 pr-open,rex-agents/r-x#33 pr-closed" {
		t.Fatalf("cards %q", got)
	}
	var texts []string
	b.eval(`[...document.querySelectorAll(".tx .prcard")].map(e => e.textContent)`, &texts)
	for _, s := range texts {
		if strings.Contains(s, "undefined") || strings.Contains(s, "null") {
			t.Errorf("card: %s", s)
		}
	}
	dir := os.Getenv("RUX_PR_SHOTS")
	if dir == "" {
		return
	}
	shot := func(name string) {
		var r struct{ Data string }
		json.Unmarshal(b.call("Page.captureScreenshot", map[string]any{"format": "png"}), &r)
		png, _ := base64.StdEncoding.DecodeString(r.Data)
		os.WriteFile(filepath.Join(dir, name), png, 0o644)
	}
	b.eval(`document.querySelector(".setup")?.remove(), document.querySelector(".tx .ubub").scrollIntoView({block: "start"}), true`, new(bool))
	time.Sleep(400 * time.Millisecond)
	shot("pr-real-desktop.png")
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 1100, "deviceScaleFactor": 2, "mobile": true})
	time.Sleep(500 * time.Millisecond)
	b.eval(`document.querySelector(".tx .amsg").scrollIntoView({block: "start"}), true`, new(bool))
	time.Sleep(300 * time.Millisecond)
	shot("pr-real-mobile.png")
}
