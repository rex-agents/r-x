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

// overflowThread fills t1 with what tends to push a page sideways on a phone: long unbroken
// URLs and paths, long inline code, fenced code, tables and diffs, tool output, PR cards, file
// chips with long names, rux ui tables, charts, code and diffs, an image, a thread card, a long
// branch and an account pill.
func overflowThread(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	fakeGitHubPRs(t)
	s, th, _ := testServer(t)
	s.name = "friday"
	s.gh = &github{token: "tok", tokenAt: time.Now()}
	// a project whose settings carry a long model name and a branch, for its settings page
	if s.projects == nil {
		s.projects = map[string]*project{}
	}
	s.mu.Lock()
	p := s.ensureProjectLocked("https://github.com/rex-agents/r-x-with-a-rather-long-repository-name-for-testing")
	p.Branch, p.Model, p.Effort = "main", "claude-opus-5-5-with-a-very-long-model-identifier", "xhigh"
	s.mu.Unlock()
	th.meta.Title = "Make the conversation never scroll sideways on a phone, whatever_the_agent_prints_into_it"
	th.meta.Repo = "https://github.com/rex-agents/r-x-with-a-rather-long-repository-name-for-testing"
	th.meta.Branch = "fix/mobile-chat-hscroll-with-an-absurdly-long-branch-name-that-never-breaks"
	th.meta.Model = "claude-opus-5-5-with-a-very-long-model-identifier"
	th.meta.Accounts = map[string]string{"anthropic": "work-account-with-a-long-name", "openai": "personal"}
	app, _ := s.routes()
	srv := httptest.NewServer(s.userOnly(app)) // with the web app's request checks, as rux serve has
	t.Cleanup(srv.Close)

	long := "https://example.com/" + strings.Repeat("a-very-long-path-segment/", 12) + "?q=" + strings.Repeat("x", 80)
	path := "/home/workspace/work/r-x/internal/rux/" + strings.Repeat("deeply_nested_directory_name/", 8) + "file_with_a_long_name.go"
	codeLine := "func main() { fmt.Println(\"" + strings.Repeat("this line is far too long for a phone ", 6) + "\") }"
	ev := func(v any) {
		b, _ := json.Marshal(v)
		th.event(b)
	}
	text := func(s string) {
		ev(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": s}}}})
	}
	ev(map[string]any{"type": "rux_user", "mid": "m1", "text": "Look at " + long + " and " + path + " and https://github.com/o/r/pull/1 — also `" + strings.Repeat("inline_code_", 10) + "`",
		"files": []any{
			map[string]any{"name": "a-really-long-attachment-filename-that-goes-on-and-on-and-on-forever.pdf", "mime": "application/pdf", "size": 123456, "url": "/x.pdf"},
			map[string]any{"name": strings.Repeat("unbroken", 12) + ".txt", "mime": "text/plain", "size": 42, "url": "/y.txt"},
		}})
	ev(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
		map[string]any{"type": "tool_use", "id": "b1", "name": "Bash", "input": map[string]any{"command": "cd " + path + " && " + codeLine}}}}})
	ev(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": "b1", "content": strings.Repeat(codeLine+"\n", 3) + long + "\nhttps://github.com/o/r/pull/5\n"}}}})
	ev(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
		map[string]any{"type": "tool_use", "id": "e1", "name": "Edit", "input": map[string]any{"file_path": path, "old_string": codeLine, "new_string": codeLine + " // changed"}}}}})
	ev(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": "e1", "content": "The file " + path + " has been updated."}}}})
	text("Here's what I found at " + long + " in `" + path + "` and `" + strings.Repeat("LongInlineCode", 8) + "`.\n\n" +
		"```go\n" + codeLine + "\n```\n\n" +
		"| column one | a long column header | " + strings.Repeat("wide", 10) + " | path |\n|---|---|---|---|\n| " + strings.Repeat("cell ", 10) + " | " + long + " | x | " + path + " |\n\n" +
		"```diff\n--- a/" + path + "\n+++ b/" + path + "\n@@ -1 +1 @@\n-" + codeLine + "\n+" + codeLine + " // changed\n```\n\n" +
		"- https://github.com/o/r/pull/1\n- https://github.com/o/r/pull/2\n- https://github.com/o/r/pull/3 and https://github.com/o/r/pull/4\n- https://github.com/o/r/pull/5 and https://github.com/o/private/pull/9\n\n" +
		"The worker is [fixing the login bug with a long title that keeps going](rux:thread/t1 \"pushed fix/login-with-a-very-long-branch-name-that-never-ends; tests pass\").\n\n" +
		"> a quote with " + strings.Repeat("unbroken", 15) + "\n\n" + strings.Repeat("Supercalifragilistic", 8))
	ev(map[string]any{"type": "rux_ui", "ui": "u1", "title": "a wide rux ui " + strings.Repeat("title", 15), "spec": map[string]any{"root": "r", "elements": map[string]any{
		"r":  map[string]any{"type": "Stack", "props": map[string]any{}, "children": []any{"h", "t", "c", "k", "d", "kv", "pr", "tl", "l"}},
		"h":  map[string]any{"type": "Heading", "props": map[string]any{"text": "Heading " + strings.Repeat("unbroken", 10)}},
		"t":  map[string]any{"type": "Table", "props": map[string]any{"columns": []any{"name", "path", "url", "status", "more"}, "rows": []any{[]any{"one", path, long, "ok", strings.Repeat("w", 60)}, []any{"two", "x", "y", "fail", "z"}}}},
		"c":  map[string]any{"type": "Chart", "props": map[string]any{"kind": "bar", "title": "chart", "series": []any{map[string]any{"name": "s", "points": []any{[]any{"a-long-category-label", 3}, []any{"b", 5}, []any{"c", 2}}}}}},
		"k":  map[string]any{"type": "Code", "props": map[string]any{"code": codeLine + "\n" + codeLine, "language": "go", "filename": path}},
		"d":  map[string]any{"type": "Diff", "props": map[string]any{"patch": "--- a/" + path + "\n+++ b/" + path + "\n@@ -1 +1 @@\n-" + codeLine + "\n+" + codeLine + " // changed\n"}},
		"kv": map[string]any{"type": "KeyValue", "props": map[string]any{"items": []any{map[string]any{"key": "branch", "value": th.meta.Branch}, map[string]any{"key": "url", "value": long}}}},
		"pr": map[string]any{"type": "PullRequest", "props": map[string]any{"repo": "o/r", "number": 1}},
		"tl": map[string]any{"type": "Timeline", "props": map[string]any{"items": []any{map[string]any{"label": "build " + strings.Repeat("x", 40), "lane": "lane-" + strings.Repeat("y", 40), "start": "2026-11-30T10:00:00Z", "end": "2026-11-30T10:05:00Z"}}}},
		"l":  map[string]any{"type": "List", "props": map[string]any{"items": []any{map[string]any{"title": strings.Repeat("listitem", 12), "sub": long, "badge": "badge"}}}},
	}}})
	ev(map[string]any{"type": "rux_asset", "file": "wide.svg", "name": strings.Repeat("wide-image-", 8) + ".svg", "caption": "a wide image " + strings.Repeat("caption", 10), "mime": "image/svg+xml", "inline": true, "size": 300,
		"url": "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="2400" height="300"><rect width="2400" height="300" fill="teal"/></svg>`))})
	ev(map[string]any{"type": "rux_asset", "file": "log.txt", "name": strings.Repeat("long-log-file-name-", 6) + ".txt", "caption": "", "mime": "text/plain", "size": 3000, "url": "/z.txt"})
	ev(map[string]any{"type": "rux_tool", "run": "r1", "tool": "publish-mac-app-with-a-long-name", "state": "done", "ms": 3000, "args": map[string]any{"path": path, "flag": strings.Repeat("x", 60)},
		"log": codeLine, "summary": "published to " + long})
	ev(map[string]any{"type": "rux_review", "state": "started", "title": "review " + strings.Repeat("title", 12), "port": 3000, "url": long})
	ev(map[string]any{"type": "rux_error", "text": "error: " + path + " " + long})
	ev(map[string]any{"type": "rux_settings", "model": th.meta.Model, "effort": "high"})
	ev(map[string]any{"type": "result", "subtype": "success", "duration_ms": 3000, "num_turns": 2})
	ev(map[string]any{"type": "rux_user", "mid": "m2", "text": "[rux] worker w-abc123 (\"a worker with a long title " + strings.Repeat("unbroken", 8) + "\") finished. Its last message:\n\n" + long + "\n\nUse read_thread"})
	ev(map[string]any{"type": "rux_queued", "mid": "m3", "text": strings.Repeat("queued", 20) + " " + long})
	return srv, p.ID
}

// overflowJS measures sideways scroll: the document's and every scroll container's, and lists
// the elements that reach past the viewport without a box of their own that scrolls or clips
// them inside it. Wide content may scroll inside its own box: only pre, code, table and diff
// wrappers, rux ui's own scrollers and the composer's attachment strip.
const overflowJS = `(() => {
  const W = innerWidth, out = [];
  const name = (e) => e.tagName.toLowerCase() + (e.id ? "#" + e.id : "") + (typeof e.className === "string" && e.className.trim() ? "." + e.className.trim().split(/\s+/).join(".") : "");
  const path = (e) => { const p = []; for (let x = e; x && x !== document.body && p.length < 5; x = x.parentElement) p.unshift(name(x)); return p.join(" > "); };
  const se = document.scrollingElement;
  if (se.scrollWidth > se.clientWidth + 1) out.push("the page scrolls sideways: scrollWidth " + se.scrollWidth + " > " + se.clientWidth);
  if (document.body.scrollWidth > document.body.clientWidth + 1 && getComputedStyle(document.body).overflowX !== "visible") out.push("body scrolls sideways: " + document.body.scrollWidth + " > " + document.body.clientWidth);
  const own = (e) => e.matches("pre, pre *, table, .tbl, .ui-table-wrap, .ui-code, .ui-code *, .ui-diff, .ui-diff *, .ui-chart, .ui-chart *, .ui-tl, .md-table, .hscroll");
  const clips = (e) => getComputedStyle(e).overflowX !== "visible";
  // over: how far r reaches past the box that holds it (the nearest that scrolls or clips, or
  // the viewport), or 0; null when that box scrolls wide content on purpose.
  const over = (from, r) => {
    let a = from;
    while (a && a !== document.documentElement && !clips(a)) a = a.parentElement;
    if (!a || a === document.documentElement) return r.right > W + 1 ? ["the viewport", r.right - W] : null;
    if (own(a) || /hidden|clip/.test(getComputedStyle(a).overflowX)) return null; // scrolls on purpose, or cut off (an ellipsis)
    const right = a.getBoundingClientRect().left + a.clientLeft + a.clientWidth;
    return r.right > right + 1 ? [name(a), r.right - right] : null;
  };
  const flagged = new Set();
  for (const e of document.querySelectorAll("body *")) {
    const cs = getComputedStyle(e);
    if (cs.display === "none" || cs.visibility === "hidden") continue;
    if (/auto|scroll/.test(cs.overflowX) && e.scrollWidth > e.clientWidth + 1 && !own(e)) out.push("scrolls sideways (" + e.scrollWidth + " > " + e.clientWidth + "): " + path(e));
    const r = e.getBoundingClientRect();
    if (r.width === 0) continue;
    const o = over(e.parentElement, r);
    if (!o) continue;
    flagged.add(e);
    if (!flagged.has(e.parentElement)) out.push("wider than " + o[0] + " by " + Math.round(o[1]) + "px: " + path(e));
  }
  // Text that runs out of its box (a long URL, path or word) doesn't widen the box itself.
  const tw = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let n; (n = tw.nextNode());) {
    const p = n.parentElement;
    if (!n.textContent.trim() || !p || flagged.has(p) || !p.getClientRects().length) continue;
    const rg = document.createRange(); rg.selectNodeContents(n);
    const r = rg.getBoundingClientRect();
    if (r.width === 0) continue;
    const o = over(p, r);
    if (o) { flagged.add(p); out.push("text wider than " + o[0] + " by " + Math.round(o[1]) + "px: " + path(p) + " \"" + n.textContent.trim().slice(0, 40) + "…\""); }
  }
  return out;
})()`

// The conversation never scrolls sideways on a phone: only wide things (code, tables, diffs)
// scroll, each in its own box. A long URL, path, branch, file name, PR card or rux ui table
// once pushed the whole thread sideways on an iPhone. Checked at 390 and 375 wide, with every
// step opened, and on a computer and with the full-width setting so they stay as they were.
// RUX_TEST_SHOTS=DIR saves screenshots.
func TestWebNoSidewaysScroll(t *testing.T) {
	srv, pid := overflowThread(t)
	b := startChrome(t)
	shots := os.Getenv("RUX_TEST_SHOTS")
	shot := func(name string) {
		if shots == "" {
			return
		}
		var r struct{ Data string }
		json.Unmarshal(b.call("Page.captureScreenshot", map[string]any{"format": "png"}), &r)
		data, _ := base64.StdEncoding.DecodeString(r.Data)
		os.WriteFile(filepath.Join(shots, name+".png"), data, 0o644)
	}
	b.call("Emulation.setUserAgentOverride", map[string]any{"userAgent": "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1"})
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 3, "mobile": true})
	b.navigate(srv.URL + "/#/t/t1")
	ready := `document.querySelectorAll(".tx .prcard").length >= 9 && !!document.querySelector(".tx .ui-block .ui-table") && !!document.querySelector(".tx .asset img")`
	deadline := time.Now().Add(15 * time.Second)
	for ok := false; !ok; time.Sleep(100 * time.Millisecond) {
		if b.eval(ready, &ok); !ok && time.Now().After(deadline) {
			t.Fatal("the thread didn't render")
		}
	}
	b.eval(`document.querySelectorAll(".tx .step").forEach(e => e.classList.add("open")), true`, new(bool))
	time.Sleep(300 * time.Millisecond)

	check := func(what string) {
		t.Helper()
		var bad []string
		b.eval(overflowJS, &bad)
		if len(bad) > 0 {
			if len(bad) > 40 {
				bad = append(bad[:40], fmt.Sprintf("… and %d more", len(bad)-40))
			}
			t.Errorf("%s: the conversation scrolls sideways:\n  %s", what, strings.Join(bad, "\n  "))
		}
	}
	size := func(w, h int, dpr float64, mobile bool) {
		b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": w, "height": h, "deviceScaleFactor": dpr, "mobile": mobile})
		time.Sleep(300 * time.Millisecond)
	}
	check("390×844")
	b.eval(`document.querySelector(".tx").scrollIntoView({block: "start"}), true`, new(bool))
	shot("mobile-390-top")
	b.eval(`document.querySelector(".thread-info").click(), true`, new(bool))
	b.waitTrue("the thread details sheet", `!!document.querySelector(".thread-sheet[open]")`)
	check("390×844 thread details")
	shot("mobile-390-thread-details")
	b.eval(`document.querySelector(".thread-sheet header button").click(), true`, new(bool))
	b.eval(`document.querySelector(".tx .ui-block").scrollIntoView({block: "start"}), true`, new(bool))
	shot("mobile-390-ui")
	b.eval(`document.querySelector(".tx .err-line").scrollIntoView({block: "center"}), true`, new(bool))
	shot("mobile-390-cards")
	size(375, 667, 2, true)
	check("375×667")
	shot("mobile-375")
	size(1280, 900, 1, false)
	check("1280×900")
	shot("desktop")
	b.eval(`document.body.dataset.wide = "", true`, new(bool)) // settings → Display → full width
	time.Sleep(300 * time.Millisecond)
	check("1280×900, full width")
	shot("desktop-wide")
	b.eval(`delete document.body.dataset.wide, true`, new(bool))

	// The pages with the model picker (provider, model and effort): the project's settings
	// ("defaults for new threads" once reached past a phone's edge: a long model name, then a
	// listed one with its effort), a new thread in the project and on its own, with the phone's
	// model sheet open, and the authority's settings.
	pages := []struct{ name, hash, ready, open string }{
		{"project-settings", "#/p/" + pid + "/settings", `document.querySelector(".mpick select[aria-label=model]")?.value === "claude-opus-5-5-with-a-very-long-model-identifier"`,
			// then a listed model, so the effort shows too
			`(() => { const set = (l, v) => { const e = document.querySelector(".mpick select[aria-label=" + l + "]"); e.value = v; e.dispatchEvent(new Event("change")); return e; }; set("model", "opus"); return !set("effort", "xhigh").closest(".ddl").hidden; })()`},
		{"new-thread-project", "#/new/p/" + pid, `!!document.querySelector(".composer-card")`, ""},
		{"new-thread", "#/new", `!!document.querySelector(".composer-card")`, `document.querySelector(".composer-card .mpill")?.click(), !!document.querySelector(".msheet")`},
		{"settings", "#/settings", `!!document.querySelector(".col.form h2")`, ""},
	}
	for _, pg := range pages {
		for _, sz := range []struct {
			w, h   int
			dpr    float64
			mobile bool
		}{{390, 844, 3, true}, {375, 667, 2, true}, {1280, 900, 1, false}} {
			size(sz.w, sz.h, sz.dpr, sz.mobile)
			b.navigate(srv.URL + "/#/archive") // a fresh page each time, not the same hash again
			b.navigate(srv.URL + "/" + pg.hash)
			deadline := time.Now().Add(15 * time.Second)
			for ok := false; !ok; time.Sleep(100 * time.Millisecond) {
				if b.eval(pg.ready, &ok); !ok && time.Now().After(deadline) {
					t.Fatalf("%s didn't render", pg.name)
				}
			}
			time.Sleep(300 * time.Millisecond)
			what := fmt.Sprintf("%s at %d×%d", pg.name, sz.w, sz.h)
			check(what)
			b.eval(`document.querySelector(".mpick, .composer-card, .col.form h2").scrollIntoView({block: "center"}), true`, new(bool))
			shot(fmt.Sprintf("%s-%d", pg.name, sz.w))
			if pg.name == "settings" && !sz.mobile {
				b.eval(`const search = document.querySelector(".settings-search input"); search.value = "mascot"; search.dispatchEvent(new Event("input"))`, nil)
				b.waitTrue("the matching Settings section", `[...document.querySelectorAll(".settings-nav button:not([hidden])")].map(b => b.textContent).join() === "Appearance"`)
				b.eval(`document.querySelector(".settings-nav button:not([hidden])").click()`, nil)
				shot("settings-search-desktop")
			}
			if pg.open != "" && (sz.mobile || pg.name == "project-settings") {
				var opened bool
				if b.eval(pg.open, &opened); !opened {
					t.Errorf("%s: the model sheet or effort didn't open", what)
				}
				time.Sleep(300 * time.Millisecond)
				check(what + ", opened")
				shot(fmt.Sprintf("%s-%d-open", pg.name, sz.w))
			}
		}
	}
}
