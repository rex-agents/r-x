package rux

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// sharedDemo is the mockups' task with its agents in one guest (#53 phase 3): impl-claude and
// impl-codex in worktrees of the task's checkout (real ones, under root), the critic read-only.
// The task runs on the local backend, so the diffs are read from real git branches.
func sharedDemo(t *testing.T, root string) (*server, map[string]*thread) {
	t.Helper()
	gitEnvForTests(t)
	s, th := taskDemo(t)
	s.memory = "4G"
	repo := filepath.Join(root, "work", "shop")
	os.MkdirAll(filepath.Join(repo, "cart"), 0o755)
	gitIn(t, root, "init", "-q", "-b", "main", repo)
	total := "package cart\n\n// Total sums the cart's lines in the display currency.\nfunc Total(c Cart) Money {\n\tvar sum Money\n\tfor _, l := range c.Lines {\n\t\tsum += l.Price.Convert(c.Currency).Round()\n\t}\n\treturn sum.Discount(c.Discount)\n}\n"
	os.WriteFile(filepath.Join(repo, "cart", "total.go"), []byte(total), 0o644)
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "cart")
	gitIn(t, repo, "checkout", "-q", "-b", "cart-rounding")
	excludeLine(filepath.Join(repo, ".git", "info", "exclude"), "/.rux/")
	const guest = "rv-acme-shop-7f2a91c3d4e5"
	set := func(id string, f func(m *threadMeta)) {
		th[id].mu.Lock()
		f(&th[id].meta)
		th[id].meta.Guest, th[id].meta.Backend = guest, "local"
		th[id].saveMeta()
		th[id].mu.Unlock()
	}
	set("T", func(m *threadMeta) { m.WorkDir, m.Branch, m.Memory = repo, "cart-rounding", "8G" })
	change := map[string]string{
		"A": strings.Replace(total, "\tvar sum Money\n\tfor _, l := range c.Lines {\n\t\tsum += l.Price.Convert(c.Currency).Round()\n\t}\n\treturn sum.Discount(c.Discount)",
			"\tvar sum Money\n\tfor _, l := range c.Lines {\n\t\tsum += l.Price\n\t}\n\t// Discount, convert and round once, at the end.\n\treturn sum.Discount(c.Discount).Convert(c.Currency).Round()", 1),
		"B": strings.Replace(total, "\tvar sum Money\n\tfor _, l := range c.Lines {\n\t\tsum += l.Price.Convert(c.Currency).Round()\n\t}\n\treturn sum.Discount(c.Discount)",
			"\treturn SumExact(c.Lines).Discount(c.Discount).Convert(c.Currency).Round()", 1),
	}
	for _, id := range []string{"A", "B", "C"} {
		name := th[id].meta.Name
		wt := worktreePath(repo, name)
		ro := id == "C"
		set(id, func(m *threadMeta) {
			m.Placement, m.SharedGuest, m.Worktree, m.WorktreeOf, m.WorktreeBase, m.ReadOnly = "shared", true, wt, repo, "cart-rounding", ro
			m.Branch = ""
			if !ro {
				m.Branch = worktreeBranch("cart-rounding", name)
			}
		})
		if ro {
			gitIn(t, repo, "worktree", "add", "-q", "--detach", wt, "cart-rounding")
			continue
		}
		gitIn(t, repo, "worktree", "add", "-q", "-b", worktreeBranch("cart-rounding", name), wt, "cart-rounding")
		os.WriteFile(filepath.Join(wt, "cart", "total.go"), []byte(change[id]), 0o644)
		os.WriteFile(filepath.Join(wt, "cart", "total_rounding_test.go"), []byte("package cart\n\nimport \"testing\"\n\nfunc TestRounding(t *testing.T) {\n\t// EUR → USD, 15% off: one rounding.\n}\n"), 0o644)
		gitIn(t, wt, "add", ".")
		gitIn(t, wt, "commit", "-q", "-m", name+": round once")
	}
	return s, th
}

// A shared-guest task in headless Chrome: the roster says where each agent works and what the
// guest holds, the agent's side panel has its guest, worktree and branch, its diff opens from its
// worktree branch, and the compare view says a pick merges; on a phone, the guest's line.
func TestWebSharedTask(t *testing.T) {
	// RUX_TEST_SHOTS=DIR saves screenshots there. The checkout is then ~/work/shop (when there's
	// none), so the paths read as they would in a guest.
	shots := os.Getenv("RUX_TEST_SHOTS")
	root, err := filepath.EvalSymlinks(dataTempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	if home, _ := os.UserHomeDir(); shots != "" && strings.HasPrefix(home, "/home/") {
		if _, err := os.Stat(filepath.Join(home, "work", "shop")); os.IsNotExist(err) {
			root = home
			t.Cleanup(func() { os.RemoveAll(filepath.Join(home, "work", "shop")) })
		}
	}
	s, th := sharedDemo(t, root)
	app, _ := s.routes()
	srv := httptest.NewServer(s.userOnly(app)) // with the web app's request checks, as rux serve has
	t.Cleanup(srv.Close)
	b := startChrome(t)
	shot := func(name string) {
		if shots == "" {
			return
		}
		time.Sleep(400 * time.Millisecond) // fonts and the last paint
		var r struct{ Data string }
		json.Unmarshal(b.call("Page.captureScreenshot", map[string]any{"format": "png"}), &r)
		data, _ := base64.StdEncoding.DecodeString(r.Data)
		os.WriteFile(filepath.Join(shots, name+".png"), data, 0o644)
	}
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": false})
	b.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `window.__errs = []; addEventListener("error", e => __errs.push(e.message)); addEventListener("unhandledrejection", e => __errs.push(String(e.reason)));`})
	b.navigate(srv.URL + "/#/t/T")
	waitJS := func(what, expr string) {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			var ok bool
			b.eval(expr, &ok)
			if ok {
				return
			}
		}
		var page string
		b.eval(`location.hash + " errors: " + JSON.stringify(window.__errs) + " strip: " + document.querySelector("#tstrip").innerText.slice(0, 600) + " main: " + document.querySelector("#main").innerText.slice(0, 400)`, &page)
		t.Fatalf("timed out waiting for %s; page: %s", what, page)
	}
	text := func(sel string) string {
		var v string
		b.eval(`(document.querySelector(`+"`"+sel+"`"+`) || {}).innerText || ""`, &v)
		return v
	}

	// The roster: each agent's worktree (the critic's read-only), and the guest they share.
	waitJS("the roster", `document.querySelectorAll("#tstrip .acard").length === 4 && !!document.querySelector("#tstrip .gshare")`)
	if c := text(`#tstrip .acard[data-agent="impl-claude"] .wt`); c != "wt/impl-claude" {
		t.Errorf("impl-claude's worktree tag: %q", c)
	}
	if c := text(`#tstrip .acard[data-agent="critic"] .wt`); c != "read-only · wt/critic" {
		t.Errorf("critic's tag: %q", c)
	}
	var g string
	b.eval(`document.querySelector("#tstrip .gshare").textContent + " | " + document.querySelector("#tstrip .gshare").title`, &g)
	if !strings.Contains(g, "shared guest rv-acme-shop-7f2a91c3d4e5") || !strings.Contains(g, "6 GiB of 8 GiB") || !strings.Contains(g, "they share its CPU, memory and disk") {
		t.Errorf("the guest chip: %q", g)
	}
	if n := text(`#tstrip .acard[data-agent="orchestrator"] .wt`); n != "" {
		t.Errorf("the orchestrator has a worktree tag: %q", n)
	}
	waitJS("the timeline", `document.querySelectorAll(".tl .lane").length >= 3`)
	shot("shared-task")

	// An agent's side panel: where it works; its diff, from its branch.
	b.eval(`document.querySelector('#tstrip .acard[data-agent="impl-claude"]').click()`, nil)
	waitJS("the agent's page", `location.hash === "#/t/T/a/impl-claude" && !!document.querySelector('.agside .akv[data-where="shared"]')`)
	where := text(`.agside .akv[data-where="shared"]`)
	for _, want := range []string{"shared · rv-acme-shop-7f2a91c3d4e5 (8 GiB)", "/.rux/wt/impl-claude", "task/cart-rounding/impl-claude", "cart-rounding", "shares the guest's CPU, memory and disk with 2 other agents"} {
		if !strings.Contains(where, want) {
			t.Errorf("where lacks %q:\n%s", want, where)
		}
	}
	shot("shared-agent")
	b.eval(`[...document.querySelectorAll(".agside .agacts button")].find(e => e.textContent === "diff").click()`, nil)
	waitJS("the diff", `!!document.querySelector(".dlg-diff .dpatch") && document.querySelector(".dlg-diff .dpatch").innerText.includes("Discount, convert and round once")`)
	if h := text(`.dlg-diff .dh`); !strings.Contains(h, "task/cart-rounding/impl-claude vs cart-rounding") {
		t.Errorf("diff header: %q", h)
	}
	if st := text(`.dlg-diff .dstat`); !strings.Contains(st, "cart/total.go") || !strings.Contains(st, "2 files changed") {
		t.Errorf("diff stat: %q", st)
	}
	if n := b.evalInt(`document.querySelectorAll(".dlg-diff .dpatch .a").length`); n < 3 {
		t.Errorf("%d added lines marked", n)
	}
	shot("shared-diff")
	b.eval(`document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }))`, nil)
	waitJS("the diff to close, staying on the agent", `!document.querySelector(".dlg-diff") && location.hash === "#/t/T/a/impl-claude"`)
	b.navigate(srv.URL + "/#/t/T/a/critic")
	waitJS("the critic's page", `!!document.querySelector('.agside .akv[data-where="shared"]')`)
	if w := text(`.agside .akv[data-where="shared"]`); !strings.Contains(w, "read-only: can't write or push") || !strings.Contains(w, "none (read-only, detached)") {
		t.Errorf("the critic's where:\n%s", w)
	}
	var btns []string
	b.eval(`[...document.querySelectorAll(".agside .agacts button")].map(e => e.textContent)`, &btns)
	for _, x := range btns {
		if x == "diff" {
			t.Error("a read-only agent has a diff button")
		}
	}

	// The compare view: in-app diffs for shared agents, and a pick merges.
	for _, id := range []string{"A", "B", "C"} {
		th[id].mu.Lock()
		th[id].meta.Status = "idle"
		th[id].mu.Unlock()
	}
	for id, args := range map[string]string{
		"A": `{"summary":"Rounds once, at the end.","status":"ok","tests":{"passed":41,"failed":0},"diff_stat":"+9 -3 in 2 files"}`,
		"B": `{"summary":"SumExact (big.Rat).","status":"ok","tests":{"passed":38,"failed":2},"diff_stat":"+8 -4 in 2 files"}`,
		"C": `{"summary":"Recommend impl-claude.","status":"ok","review":{"recommend":"impl-claude","scores":{"impl-claude":8.6,"impl-codex":7.4}}}`,
	} {
		if _, err := s.callManagerTool(th[id], "report_result", json.RawMessage(args)); err != nil {
			t.Fatal(err)
		}
	}
	if br := th["A"].view().Result.Branch; br != "task/cart-rounding/impl-claude" {
		t.Errorf("report_result's branch: %q", br)
	}
	s.afterFanIn(context.Background(), th["T"])
	b.navigate(srv.URL + "/#/t/T/results")
	waitJS("the compare view", `document.querySelectorAll(".cmp .ccol").length === 2 && !!document.querySelector('.ccol[data-agent="impl-codex"] button[data-diff]') && document.querySelector(".res").textContent.includes("Picking builds")`)
	if n := text(`.res`); !strings.Contains(n, "Picking builds rux/task-T from the base") || !strings.Contains(n, "in a worktree of its own") || !strings.Contains(n, "← rux/task-T") {
		t.Errorf("the pick note: %s", n)
	}
	b.eval(`document.querySelector(".ccol .cf").scrollIntoView({ block: "center" })`, nil)
	shot("shared-compare")
	b.eval(`document.querySelector('.ccol[data-agent="impl-codex"] button[data-diff]').click()`, nil)
	waitJS("impl-codex's diff", `!!document.querySelector(".dlg-diff .dpatch") && document.querySelector(".dlg-diff .dpatch").innerText.includes("SumExact")`)
	b.eval(`document.querySelector(".dlg-diff .dh button").click()`, nil)
	waitJS("closed", `!document.querySelector(".dlg-diff")`)
	var errs []string
	b.eval(`window.__errs`, &errs)
	if len(errs) > 0 {
		t.Errorf("page errors: %v", errs)
	}

	// The phone: the shared guest's line under the summary; nothing scrolls sideways.
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 2, "mobile": true})
	b.navigate(srv.URL + "/?phone#/t/T")
	waitJS("the phone roster", `document.querySelectorAll("#tstrip .mroster .mrow").length === 4 && !!document.querySelector("#tstrip .mgs")`)
	if g := text(`#tstrip .mgs`); g != "shared guest · 3 agents · 6 GiB of 8 GiB reserved" {
		t.Errorf("the phone's guest line: %q", g)
	}
	if w := b.evalInt(`document.documentElement.scrollWidth`); w > 390 {
		t.Errorf("the phone page is %dpx wide", w)
	}
	b.eval(`document.querySelector("#main").scrollTop = 0`, nil)
	shot("shared-phone")
}
