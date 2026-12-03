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

// Pull request links in a conversation are cards in the web app: one per PR in each state, from
// the authority's GitHub fetch (a fake GitHub here), a plain one for a PR it can't see, none for
// issues; a PR a Bash command printed, one in your message and a rux ui PullRequest are cards too.
// RUX_PR_SHOTS=DIR saves screenshots (desktop and phone) there.
func TestWebPRCards(t *testing.T) {
	fakeGitHubPRs(t)
	s, th, _ := testServer(t)
	s.gh = &github{token: "tok", tokenAt: time.Now()}
	app, _ := s.routes()
	srv := httptest.NewServer(s.userOnly(app)) // with the web app's request checks, as rux serve has
	t.Cleanup(srv.Close)

	ev := func(format string, args ...any) { th.event(json.RawMessage(fmt.Sprintf(format, args...))) }
	ev(`{"type":"rux_user","text":%q,"mid":"m1"}`, "Can you check https://github.com/o/r/pull/1 before I merge?")
	ev(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"b1","name":"Bash","input":{"command":"gh pr create --fill"}}]}}`)
	ev(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"b1","content":"Creating pull request for feat/model-accounts into main\n\nhttps://github.com/o/r/pull/5\n"}]}}`)
	ev(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":%q}]}}`,
		"Here's where things stand:\n\n- [the widget](https://github.com/o/r/pull/1) has a failing lint check\n- the proxmox spike is https://github.com/o/r/pull/2.\n- https://github.com/o/r/pull/3 merged, https://github.com/o/r/pull/4 was closed\n- model accounts: https://github.com/o/r/pull/5 has conflicts\n\nI couldn't see https://github.com/o/private/pull/9, and https://github.com/o/r/issues/7 is an issue.")
	ev(`{"type":"rux_ui","ui":"u1","title":"the release PR","spec":{"root":"a","elements":{"a":{"type":"PullRequest","props":{"repo":"o/r","number":3}}}}}`)
	ev(`{"type":"result","subtype":"success","duration_ms":3000,"num_turns":2}`)

	b := startChrome(t)
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1100, "height": 1500, "deviceScaleFactor": 1, "mobile": false})
	b.navigate(srv.URL + "/?panel&bar&work-panel#/t/t1")
	const cards = `[...document.querySelectorAll(".tx .prcard")]`
	var got []string
	want := []string{"o/r#1 pr-open", "o/r#5 pr-open", "o/r#1 pr-open", "o/r#2 pr-draft", "o/r#3 pr-merged", "o/r#4 pr-closed", "o/r#5 pr-open", "o/private#9 plain", "o/r#3 pr-merged"}
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		b.eval(cards+`.map(e => e.dataset.pr + " " + e.className.replace("prcard ", ""))`, &got)
		if strings.Join(got, ",") == strings.Join(want, ",") {
			break
		}
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("cards %q, want %q", got, want)
	}
	var texts []string
	b.eval(cards+`.map(e => e.textContent)`, &texts)
	for i, w := range map[int][]string{
		2: {"o/r #1", "open", "web: a pull request widget", "octo", "main ← feat/pr-widget", "+120 −7 · 5 files", "✓ 1", "✗ 3", "◌ 1", "1 skipped", "failing: lint, ci/legacy", "○ review required", "no conflicts", "open on GitHub"},
		3: {"draft", "spike: a proxmox backend"},
		4: {"merged", "✓ approved"},
		5: {"closed", "an older take"},
		6: {"± changes requested", "✗ conflicts"},
		7: {"o/private #9", "GitHub", "not found, or the GitHub credential can't see it", "github.com/o/private/pull/9"},
	} {
		for _, s := range w {
			if !strings.Contains(texts[i], s) {
				t.Errorf("card %d (%s) lacks %q: %s", i, got[i], s, texts[i])
			}
		}
	}
	for i, s := range texts {
		if strings.Contains(s, "null") || strings.Contains(s, "undefined") {
			t.Errorf("card %d: %s", i, s)
		}
	}
	var hrefs []string
	b.eval(cards+`.map(e => e.href + " " + e.target)`, &hrefs)
	if hrefs[3] != "https://github.com/o/r/pull/2 _blank" {
		t.Errorf("card opens %q", hrefs[3])
	}
	if n := b.evalInt(`document.querySelectorAll('.tx a.alink-t[href^="https://github.com/o/r/pull/"]').length`); n != 5 {
		t.Errorf("%d PR links in the reply, want 5", n)
	}

	if dir := os.Getenv("RUX_PR_SHOTS"); dir != "" {
		shot := func(name string) {
			var r struct{ Data string }
			json.Unmarshal(b.call("Page.captureScreenshot", map[string]any{"format": "png", "captureBeyondViewport": false}), &r)
			png, _ := base64.StdEncoding.DecodeString(r.Data)
			os.WriteFile(filepath.Join(dir, name), png, 0o644)
		}
		b.eval(`document.querySelector(".setup")?.remove(), true`, new(bool)) // the first run's naming step
		b.eval(`document.querySelector(".tx .ubub").scrollIntoView({block: "start"}), true`, new(bool))
		time.Sleep(300 * time.Millisecond)
		shot("pr-cards-desktop.png")
		b.eval(`[...document.querySelectorAll(".tx .prcard")].pop().scrollIntoView({block: "end"}), true`, new(bool))
		time.Sleep(300 * time.Millisecond)
		shot("pr-cards-desktop-2.png")
		b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 1900, "deviceScaleFactor": 2, "mobile": true})
		time.Sleep(500 * time.Millisecond)
		b.eval(`document.querySelector(".tx .ubub").scrollIntoView({block: "start"}), true`, new(bool))
		time.Sleep(300 * time.Millisecond)
		shot("pr-cards-mobile.png")
	}
}
