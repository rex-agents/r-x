package rux

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// The web app shows a chip in the top bar when one or more authorities in the pack have an
// update, and a panel listing them with the command for each. This drives the real page in
// headless Chrome against a real three-authority pack, two of them behind (skipped where
// there's no Chrome). With RUX_TEST_SCREENSHOTS=DIR it saves screenshots there.
func TestWebUpdateBadge(t *testing.T) {
	b := startChrome(t)
	auths := map[string]*testAuthority{}
	for _, name := range []string{"jarvis", "friday", "mini"} {
		auths[name] = newTestAuthority(t, name, &fakeRix{vals: map[string]string{}})
	}
	notes := "https://github.com/rex-agents/r-x/releases/tag/v0.10.0"
	auths["jarvis"].s.update.status = &authapi.UpdateStatus{Current: "v0.9.0", Latest: "v0.10.0", Available: true, Method: "homebrew",
		Command: "brew upgrade --cask rex-agents/tap/r-x", URL: notes, Checked: time.Now().UTC().Format(time.RFC3339)}
	auths["friday"].s.update.status = &authapi.UpdateStatus{Current: "v0.9.1", Latest: "v0.10.0", Available: true, Method: "archive",
		Command: "rux update", URL: notes, Checked: time.Now().UTC().Format(time.RFC3339)}
	auths["mini"].s.update.status = &authapi.UpdateStatus{Current: "v0.10.0", Latest: "v0.10.0", Method: "homebrew",
		Checked: time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339)}
	leader := auths["jarvis"]
	if err := leader.s.node.Create(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "jarvis leads", 10*time.Second, func() bool { return leader.s.node.IsLeader() })
	for _, name := range []string{"friday", "mini"} {
		waitUntil(t, "invite", 10*time.Second, func() bool { _, _, err := leader.s.node.Invite(); return err == nil })
		code, _, _ := leader.s.node.Invite()
		if err := auths[name].s.node.Join(context.Background(), leader.qURL, code); err != nil {
			t.Fatal(err)
		}
	}
	waitUntil(t, "three statuses on the leader", 15*time.Second, func() bool {
		n := 0
		for _, a := range leader.pack(t).Authorities {
			if a.Host.Update != nil && a.Status == "up" {
				n++
			}
		}
		return n == 3
	})

	shots := os.Getenv("RUX_TEST_SCREENSHOTS")
	shot := func(name string) {
		if shots == "" {
			return
		}
		var r struct{ Data string }
		json.Unmarshal(b.call("Page.captureScreenshot", map[string]any{"format": "png"}), &r)
		png, _ := base64.StdEncoding.DecodeString(r.Data)
		os.WriteFile(filepath.Join(shots, name+".png"), png, 0o644)
	}
	waitFor := func(what, expr string) {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			var ok bool
			b.eval(expr, &ok)
			if ok {
				return
			}
		}
		var html string
		b.eval(`document.querySelector("#top")?.outerHTML || document.body.innerHTML.slice(0, 2000)`, &html)
		t.Fatalf("timed out waiting for %s; top bar:\n%s", what, html)
	}

	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1280, "height": 800, "deviceScaleFactor": 1, "mobile": false})
	b.navigate(leader.app.URL + "/")
	b.eval(`localStorage.removeItem("rux.update.dismissed")`, nil)
	b.navigate(leader.app.URL + "/")
	waitFor("the update chip", `!!document.querySelector("#topupd:not([hidden]) .upd-chip")`)
	if n := b.evalInt(`+document.querySelector(".upd-chip .n").textContent`); n != 2 {
		t.Errorf("chip counts %d authorities, want 2", n)
	}
	b.eval(`document.querySelector(".upd-chip").click()`, nil)
	waitFor("the update panel", `!!document.querySelector(".upd-pop")`)
	var hosts []string
	b.eval(`[...document.querySelectorAll(".upd-host")].map(e => e.querySelector(".who b").textContent + " " + e.querySelector(".ver em").textContent + " " + e.querySelector("code").textContent)`, &hosts)
	if strings.Join(hosts, " | ") != "jarvis v0.10.0 brew upgrade --cask rex-agents/tap/r-x | friday v0.10.0 rux update" {
		t.Errorf("panel lists %q", hosts)
	}
	var link string
	b.eval(`document.querySelector(".upd-foot a")?.href`, &link)
	if link != notes {
		t.Errorf("release notes link %q", link)
	}
	shot("update-desktop")

	// The monitor shows each host's version, and the command on the ones behind.
	b.navigate(leader.app.URL + "/#/monitor")
	waitFor("the monitor tabs", `document.querySelectorAll(".monitor-nav button").length === 3`)
	b.eval(`[...document.querySelectorAll(".monitor-nav button")].find(b => b.textContent === "Hosts").click()`, nil)
	waitFor("the monitor's host list", `document.querySelectorAll(".monitor-host-list button").length === 3`)
	var mon string
	b.eval(`[...document.querySelectorAll(".monitor-host-list button")].map(button => {
		button.click();
		return document.querySelector(".mon-dash .ui-card[data-anchor^='host:']:not([hidden])").innerText;
	}).join("\n")`, &mon)
	for _, want := range []string{"r-x v0.9.1 → v0.10.0", "r-x v0.9.0 → v0.10.0", "brew upgrade --cask rex-agents/tap/r-x", "rux update", "r-x v0.10.0 · up to date"} {
		if !strings.Contains(mon, want) {
			t.Errorf("monitor lacks %q", want)
		}
	}
	b.eval(`(() => { const c = [...document.querySelectorAll(".ui-card, .card, [class*=card]")].find(e => e.innerText.includes("r-x v0.9.0")); c?.scrollIntoView({block: "center"}); })()`, nil)
	time.Sleep(300 * time.Millisecond)
	shot("update-monitor")

	// On a phone: the chip in the top bar, the panel as a sheet.
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 2, "mobile": true})
	b.navigate(leader.app.URL + "/#/")
	waitFor("the update chip on a phone", `!!document.querySelector("#topupd:not([hidden]) .upd-chip") && document.querySelector(".upd-chip").getBoundingClientRect().width > 0`)
	time.Sleep(1500 * time.Millisecond) // let the phone layout settle on its route first
	b.eval(`document.querySelector(".upd-chip").click()`, nil)
	waitFor("the panel on a phone", `!!document.querySelector(".upd-pop")`)
	time.Sleep(200 * time.Millisecond)
	shot("update-mobile")

	// Dismissed, it stays hidden after a reload, until a newer release is out.
	b.eval(`document.querySelector(".upd-foot button").click()`, nil)
	waitFor("the chip to go", `document.querySelector("#topupd").hidden`)
	b.navigate(leader.app.URL + "/#/")
	time.Sleep(1500 * time.Millisecond)
	var hidden bool
	b.eval(`document.querySelector("#topupd").hidden`, &hidden)
	if !hidden {
		t.Error("the chip came back after dismissing v0.10.0")
	}
	leader.s.update.mu.Lock()
	leader.s.update.status = &authapi.UpdateStatus{Current: "v0.9.0", Latest: "v0.11.0", Available: true, Method: "homebrew", Command: "brew upgrade --cask rex-agents/tap/r-x"}
	leader.s.update.mu.Unlock()
	waitFor("the chip for v0.11.0", `!document.querySelector("#topupd").hidden && +document.querySelector(".upd-chip .n").textContent === 1`)
}
