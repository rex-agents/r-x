package rux

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The thread page shows what keeps a thread from working above the composer, with the restart
// action, and the top bar shows a host disk that's full. RUX_TEST_SHOTS=DIR saves screenshots.
func TestWebHealthBanners(t *testing.T) {
	old := hostDiskSpace
	hostDiskSpace = func() (uint64, uint64) { return 500 << 30, 700 << 20 }
	t.Cleanup(func() { hostDiskSpace = old })
	s, th, _ := testServer(t)
	s.name = "friday"
	th.mu.Lock()
	th.meta.Title = "fix the login bug"
	th.meta.Connected = true
	th.send = make(chan wireMsg, 1)
	th.store.runner = runnerHealth{ReadOnly: true, Free: 300 << 20, Total: 20 << 30, Err: "storing the inbox: the disk is read-only (read-only file system)"}
	th.store.undelivered = 1
	th.appendLocked("rux", 0, ruxEv("rux_user", "text", "please fix the login bug"))
	th.mu.Unlock()
	app, _ := s.routes()
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)

	b := startChrome(t)
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 2, "mobile": true})
	b.navigate(srv.URL + "/#/t/t1")
	ready := `!document.querySelector(".healthbar")?.hidden && /read-only/.test(document.querySelector(".healthbar").textContent) && !document.querySelector("#topdisk").hidden`
	deadline := time.Now().Add(15 * time.Second)
	for ok := false; !ok; time.Sleep(100 * time.Millisecond) {
		if b.eval(ready, &ok); !ok && time.Now().After(deadline) {
			var html string
			b.eval(`(document.querySelector(".healthbar")?.outerHTML || "no bar") + " | " + document.querySelector("#topdisk").outerHTML`, &html)
			t.Fatalf("the banners didn't show: %s", html)
		}
	}
	var got struct {
		Bar, Chip string
		Restart   bool
	}
	b.eval(`({bar: document.querySelector(".healthbar span").textContent, chip: document.querySelector("#topdisk").textContent,
		restart: [...document.querySelectorAll(".healthbar button")].some(x => x.textContent === "restart guest")})`, &got)
	if !got.Restart {
		t.Errorf("no restart guest button in %q", got.Bar)
	}
	if got.Chip == "" || !strings.Contains(got.Chip, "disk full") {
		t.Errorf("disk chip %q, want disk full", got.Chip)
	}
	if !strings.Contains(got.Bar, "hasn't been delivered") {
		t.Errorf("bar %q doesn't mention the undelivered message", got.Bar)
	}
	if dir := os.Getenv("RUX_TEST_SHOTS"); dir != "" {
		var r struct{ Data string }
		json.Unmarshal(b.call("Page.captureScreenshot", map[string]any{"format": "png"}), &r)
		data, _ := base64.StdEncoding.DecodeString(r.Data)
		os.WriteFile(filepath.Join(dir, "health-banners.png"), data, 0o644)
	}

	// Healthy again: the bar goes once the thread's health event comes.
	th.mu.Lock()
	th.store.runner, th.store.undelivered = runnerHealth{}, 0
	th.healthEventLocked()
	th.mu.Unlock()
	deadline = time.Now().Add(15 * time.Second)
	for ok := false; !ok; time.Sleep(100 * time.Millisecond) {
		if b.eval(`document.querySelector(".healthbar").hidden`, &ok); !ok && time.Now().After(deadline) {
			t.Fatal("the health bar stayed after the thread recovered")
		}
	}
}




// The home page's top bar shows the host disk chip.
func TestWebDiskChipHome(t *testing.T) {
	old := hostDiskSpace
	hostDiskSpace = func() (uint64, uint64) { return 500 << 30, 3 << 30 }
	t.Cleanup(func() { hostDiskSpace = old })
	s, _, _ := testServer(t)
	s.name = "friday"
	app, _ := s.routes()
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	b := startChrome(t)
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 2, "mobile": true})
	b.navigate(srv.URL + "/#/")
	deadline := time.Now().Add(15 * time.Second)
	for ok := false; !ok; time.Sleep(100 * time.Millisecond) {
		if b.eval(`!document.querySelector("#topdisk").hidden && document.querySelector("#topdisk").offsetWidth > 0 && /disk low/.test(document.querySelector("#topdisk").textContent)`, &ok); !ok && time.Now().After(deadline) {
			t.Fatal("no disk chip on the home page")
		}
	}
	if dir := os.Getenv("RUX_TEST_SHOTS"); dir != "" {
		var r struct{ Data string }
		json.Unmarshal(b.call("Page.captureScreenshot", map[string]any{"format": "png"}), &r)
		data, _ := base64.StdEncoding.DecodeString(r.Data)
		os.WriteFile(filepath.Join(dir, "disk-chip.png"), data, 0o644)
	}
}
