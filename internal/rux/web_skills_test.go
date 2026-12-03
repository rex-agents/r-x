package rux

import (
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// skillsPage serves the web app with a project whose skills cover every kind of row: on, off,
// a secret left out, a clash with the repo, and a guest's sync card.
func skillsPage(t *testing.T) (*server, *httptest.Server) {
	t.Helper()
	s := dirServer(t)
	s.skillsHome = skillHome(t, map[string]string{
		".agents/skills/go-testing/SKILL.md":    skillMD("Table-driven tests, -race, golden files, the repo's test helpers."),
		".claude/skills/release-notes/SKILL.md": skillMD("Drafts release notes from merged PRs since the last tag."),
		".claude/skills/pdf-forms/SKILL.md":     skillMD("Fill and flatten PDF forms with pypdf."),
		".claude/skills/pdf-forms/scripts/f.py": "print(1)",
		".codex/skills/infra-deploy/SKILL.md":   skillMD("Deploys the staging stack with terraform."),
		".codex/skills/infra-deploy/.env":       "AWS_SECRET_ACCESS_KEY=" + strings.Repeat("Zz9+", 10),
	})
	p := dirProject(t, s, map[string]string{
		".claude/skills/shop-money/SKILL.md": skillMD("Money is int64 minor units; round once; banker's rounding."),
		".agents/skills/go-testing/SKILL.md": skillMD("The repo's own go-testing skill."),
	})
	p.Skills = &skillPolicy{Mode: "choose", Enabled: []string{"go-testing", "release-notes", "infra-deploy"}, Known: []string{"go-testing", "release-notes", "infra-deploy"}}
	th, err := openThread(filepath.Join(s.dataDir, "threads", "w1"), &threadMeta{ID: "w1", Project: p.ID, Title: "checkout flow", Status: "idle",
		Guest: "rv-acme-shop-7f2a0c1d9e3b", Backend: "rox", SkillSync: &skillSync{Skills: []string{"infra-deploy", "release-notes"}, At: time.Now().Add(-2 * time.Minute)}})
	if err != nil {
		t.Fatal(err)
	}
	s.threads["w1"] = th
	th2, err := openThread(filepath.Join(s.dataDir, "threads", "w2"), &threadMeta{ID: "w2", Project: p.ID, Title: "refunds", Status: "running",
		Guest: "rv-acme-shop-a10b2c3d4e5f", Backend: "rox", SkillSync: &skillSync{Skills: []string{"release-notes"}, Pending: true}})
	if err != nil {
		t.Fatal(err)
	}
	s.threads["w2"] = th2
	app, _ := s.routes()
	srv := httptest.NewServer(s.userOnly(app)) // with the web app's request checks, as rux serve has
	t.Cleanup(srv.Close)
	return s, srv
}

func (b *browser) waitTrue(what, expr string) {
	b.t.Helper()
	var ok bool
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if b.eval(expr, &ok); ok {
			return
		}
	}
	b.t.Fatalf("timed out waiting for %s (%s)", what, expr)
}

func TestSkillsSettingsInBrowser(t *testing.T) {
	b := startChrome(t)
	s, srv := skillsPage(t)
	b.navigate(srv.URL + "/#/p/acme-shop/settings")
	b.waitTrue("the skills list", `document.querySelectorAll(".sk[data-skill]:not([data-source=rux])").length === 6`)

	// Grouped by source, with the warnings inline.
	var groups []string
	b.eval(`[...document.querySelectorAll(".sk-group > .gh h2")].map(e => e.textContent)`, &groups)
	if !slices.Equal(groups, []string{"from this machine", "Built-in skills", "in the repo", "sync"}) {
		t.Errorf("groups %v", groups)
	}
	var text string
	b.eval(`document.querySelector('.sk[data-skill="infra-deploy"]').textContent`, &text)
	if !strings.Contains(text, "secret found") || !strings.Contains(text, "infra-deploy/.env looks like a .env file holding AWS_SECRET_ACCESS_KEY") {
		t.Errorf("infra-deploy row: %s", text)
	}
	b.eval(`document.querySelector('.sk[data-skill="go-testing"][data-source="repo"]').textContent`, &text)
	if !strings.Contains(text, "same name") || !strings.Contains(text, "always on") {
		t.Errorf("repo go-testing row: %s", text)
	}
	if n := b.evalInt(`document.querySelectorAll('.sk[data-skill="go-testing"][data-source="host"] .sk-switch:disabled').length`); n != 1 {
		t.Error("the host's go-testing should be locked off: the repo's wins")
	}
	// Engine chips: release-notes is in ~/.claude/skills, so Codex doesn't get it; the harness loads none.
	var off []string
	b.eval(`[...document.querySelectorAll('.sk[data-skill="release-notes"] .sk-cap.off')].map(e => e.textContent)`, &off)
	if !slices.Equal(off, []string{"codex", "harness"}) {
		t.Errorf("release-notes engines off: %v", off)
	}
	b.eval(`document.querySelector(".sk-head .hint").textContent`, &text)
	if text != "4 of 6 go into this project's guests" {
		t.Errorf("count %q", text)
	}
	b.eval(`[...document.querySelectorAll(".sk-sync .g")].map(e => e.textContent).join(" | ")`, &text)
	if !strings.Contains(text, "rv-acme-shop-7f2a0c1d9e3b2 skills · synced 2m ago") || !strings.Contains(text, "change waiting · busy, syncs after the turn") {
		t.Errorf("sync cards: %s", text)
	}

	// The filter.
	b.eval(`(() => { const i = document.querySelector(".sk-search input"); i.value = "pdf"; i.dispatchEvent(new Event("input")); return 0 })()`, new(int))
	b.waitTrue("filtered", `document.querySelectorAll(".sk[data-skill]:not([data-source=rux])").length === 1`)
	b.eval(`(() => { const i = document.querySelector(".sk-search input"); i.value = ""; i.dispatchEvent(new Event("input")); return 0 })()`, new(int))
	b.waitTrue("unfiltered", `document.querySelectorAll(".sk[data-skill]:not([data-source=rux])").length === 6`)

	// Switch pdf-forms on and release-notes off, and save.
	b.eval(`document.querySelector('.sk[data-skill="pdf-forms"] .sk-switch').click(), 0`, new(int))
	b.eval(`document.querySelector('.sk[data-skill="release-notes"] .sk-switch').click(), 0`, new(int))
	b.waitTrue("toggled", `document.querySelector('.sk[data-skill="pdf-forms"] .sk-switch').getAttribute("aria-checked") === "true"`)
	b.eval(`document.querySelector("form.new button.start").click(), 0`, new(int))
	waitFor(t, "the project's skills to save", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		p := s.projects["acme-shop"].Skills
		return p != nil && slices.Equal(p.Enabled, []string{"go-testing", "infra-deploy", "pdf-forms"})
	})

	// The page has the save back (it reloads the list then), so the next changes aren't undone by it.
	b.waitTrue("the page to finish saving", `document.querySelector("form.new .saved")?.textContent === "saved"`)
	// All on, then back to following the authority's default.
	b.eval(`[...document.querySelectorAll(".sk-tools .seg2 button")].find(e => e.textContent.startsWith("all on")).click(), 0`, new(int))
	b.waitTrue("all on", `document.querySelectorAll('.sk[data-source="host"] .sk-switch[aria-checked="true"]').length === 3`)
	b.eval(`document.querySelector(".sk-follow button").click(), 0`, new(int))
	b.eval(`document.querySelector("form.new button.start").click(), 0`, new(int))
	waitFor(t, "the project to follow the default", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.projects["acme-shop"].Skills == nil
	})

	// On a phone, nothing pushes the page sideways.
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 2, "mobile": true})
	b.navigate(srv.URL + "/#/p/acme-shop/settings")
	b.waitTrue("the skills list on a phone", `document.querySelectorAll(".sk[data-skill]:not([data-source=rux])").length === 6`)
	// (The model picker above it is wider than a phone already; that's not the skills section's.)
	var wide []string
	b.eval(`(() => { const W = document.querySelector("#main").clientWidth; return [...document.querySelectorAll(".sk-box *, .sk-jump *, .sk-head *")].filter(e => e.getBoundingClientRect().right > W + 1).map(e => e.className + ": " + (e.textContent || "").slice(0, 40)) })()`, &wide)
	if len(wide) > 0 {
		t.Errorf("the skills section is wider than a phone: %v", wide)
	}
}

func TestSkillsDefaultInBrowser(t *testing.T) {
	b := startChrome(t)
	s, srv := skillsPage(t)
	b.navigate(srv.URL + "/#/settings")
	b.waitTrue("the Skills tab", `[...document.querySelectorAll(".settings-nav button")].some(b => b.textContent === "Skills")`)
	b.eval(`[...document.querySelectorAll(".settings-nav button")].find(b => b.textContent === "Skills").click()`, nil)
	b.waitTrue("the default list", `document.querySelectorAll("#set-skills .sk[data-skill]:not([data-source=rux])").length === 4`)
	// The settings page is drawn again when the persona, theme or prefs arrive, which starts the
	// editor over; if that happens mid-way, do it again on the new one.
	saved := func() bool {
		p := loadDefaultSkills(s.dataDir)
		return p.Mode == "choose" && slices.Equal(p.Enabled, []string{"go-testing", "infra-deploy", "release-notes"})
	}
	for try := 0; !saved(); try++ {
		if try == 5 {
			t.Fatal("the default didn't save")
		}
		var ok bool
		b.eval(`(() => {
			const sec = document.querySelector("#set-skills");
			if (!sec || !sec.querySelector('.sk[data-skill="pdf-forms"] .sk-switch')) return false;
			[...sec.querySelectorAll(".seg2 button")].find(e => e.textContent === "choose").click();
			const sw = sec.querySelector('.sk[data-skill="pdf-forms"] .sk-switch');
			if (sw.getAttribute("aria-checked") === "true") sw.click();
			if (!sec.isConnected || sec.querySelector('.sk[data-skill="pdf-forms"] .sk-switch').getAttribute("aria-checked") !== "false") return false;
			sec.querySelectorAll("button.start")[0].click();
			return true;
		})()`, &ok)
		for deadline := time.Now().Add(3 * time.Second); ok && !saved() && time.Now().Before(deadline); {
			time.Sleep(50 * time.Millisecond)
		}
		if !ok {
			time.Sleep(200 * time.Millisecond)
		}
	}
}
