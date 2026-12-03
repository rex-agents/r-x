package rux

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/sim"
	"github.com/rex-agents/r-x/internal/sim/simdfake"
)

// fakeSimd runs a fake rox-simd for rux sim, with its own state dir.
func fakeSimd(t *testing.T) *simdfake.Server {
	t.Helper()
	dir, err := os.MkdirTemp("", "simd") // short: Unix socket paths are limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	fake := simdfake.New()
	fake.Token = testSimdToken
	os.WriteFile(filepath.Join(dir, "token"), []byte(testSimdToken+"\n"), 0o600)
	t.Setenv("ROX_SIMD_TOKEN_FILE", filepath.Join(dir, "token"))
	srv, err := simdfake.Start(fake, filepath.Join(dir, "sock"), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	t.Setenv("ROX_SIMD_SOCK", srv.Sock)
	t.Setenv("RUX_SIM_STATE", filepath.Join(dir, "state"))
	t.Setenv("RUX_SIM_DEVICE", "")
	t.Setenv("RUX_ASSET_URL", "")
	return srv
}

func simRun(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := simMain(&out, args)
	return out.String(), err
}

func mustSim(t *testing.T, args ...string) string {
	t.Helper()
	out, err := simRun(t, args...)
	if err != nil {
		t.Fatalf("rux sim %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func TestSimDevicesAndPick(t *testing.T) {
	fakeSimd(t)
	out := mustSim(t, "devices")
	if !strings.Contains(out, "iPhone 17 Pro") || !strings.Contains(out, "1206x2622 @3x") || !strings.Contains(out, "Shutdown") {
		t.Fatalf("devices:\n%s", out)
	}
	// The booted iPhone is picked by default; the iPad by name.
	if out := mustSim(t, "apps"); !strings.Contains(out, "com.apple.Preferences") {
		t.Fatalf("apps:\n%s", out)
	}
	_, err := simRun(t, "-d", "ipad air 11-inch (m3)", "snapshot")
	if err == nil || !strings.Contains(err.Error(), "isn't booted") || !strings.Contains(err.Error(), "rux sim boot") {
		t.Fatalf("snapshot of a shut-down iPad: %v", err)
	}
	if _, err := simRun(t, "-d", "Pixel", "apps"); err == nil || !strings.Contains(err.Error(), `no simulator is called "Pixel"`) {
		t.Fatalf("unknown device: %v", err)
	}
	mustSim(t, "boot", "iPad Air 11-inch (M3)")
	if _, err := simRun(t, "apps"); err == nil || !strings.Contains(err.Error(), "2 simulators are booted") {
		t.Fatalf("two booted: %v", err)
	}
}

func TestSimSnapshotTapByRefAndDiff(t *testing.T) {
	srv := fakeSimd(t)
	mustSim(t, "launch", "Settings")
	out := mustSim(t, "snapshot")
	if !strings.Contains(out, "Settings (com.apple.Preferences), screen 1206x2622 px") || !strings.Contains(out, `cell "General"`) {
		t.Fatalf("snapshot:\n%s", out)
	}
	ref := ""
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, `cell "General"`) {
			ref = strings.Fields(line)[0]
		}
	}
	if !strings.HasPrefix(ref, "@e") {
		t.Fatalf("no ref for General:\n%s", out)
	}
	out = mustSim(t, "tap", ref, "-s")
	if !strings.Contains(out, "tapped "+ref+` cell "General"`) || !strings.Contains(out, `+ `) || !strings.Contains(out, `cell "About"`) {
		t.Fatalf("tap -s:\n%s", out)
	}
	// The tap went to the frame's centre, in screen pixels.
	var tap *simdfake.Input
	for _, in := range srv.Inputs() {
		if in.Op == "tap" {
			tap = &in
		}
	}
	if tap == nil || tap.Fields["x"] != 603.0 || tap.Fields["y"] != 986.0 {
		t.Fatalf("tap: %+v", tap)
	}
	// General is gone from the screen now: its ref fails instead of tapping something else.
	if _, err := simRun(t, "tap", ref); err == nil || !strings.Contains(err.Error(), "isn't on screen in the last snapshot") {
		t.Fatalf("stale ref: %v", err)
	}
	if out := mustSim(t, "snapshot", "--diff"); !strings.Contains(out, "no changes since the last snapshot") {
		t.Fatalf("diff:\n%s", out)
	}
	if out := mustSim(t, "snapshot", "--json"); !strings.Contains(out, `"ref": "@e`) || !strings.Contains(out, `"diff"`) {
		t.Fatalf("json:\n%s", out)
	}
	mustSim(t, "button", "home")
	if out := mustSim(t, "snapshot"); !strings.Contains(out, "the app changed (was Settings)") {
		t.Fatalf("home:\n%s", out)
	}
}

func TestSimTextKeySwipe(t *testing.T) {
	srv := fakeSimd(t)
	mustSim(t, "launch", "com.apple.Preferences")
	mustSim(t, "tap", "603", "515")
	mustSim(t, "text", "wifi")
	if out := mustSim(t, "snapshot"); !strings.Contains(out, `searchfield "Search" value="wifi"`) {
		t.Fatalf("typed:\n%s", out)
	}
	_, err := simRun(t, "text", "café ☕")
	if err == nil || !strings.Contains(err.Error(), "refused the request") || !strings.Contains(err.Error(), "'é'") {
		t.Fatalf("untypable: %v", err)
	}
	mustSim(t, "key", "cmd+a")
	mustSim(t, "key", "enter")
	if _, err := simRun(t, "key", "hyper+x"); err == nil {
		t.Fatal("unknown modifier")
	}
	mustSim(t, "swipe", "up")
	mustSim(t, "swipe", "10", "20", "30", "40", "--seconds", "1")
	mustSim(t, "tap", "100", "100", "--long", "2")
	var keys, swipes []simdfake.Input
	for _, in := range srv.Inputs() {
		switch in.Op {
		case "key":
			keys = append(keys, in)
		case "swipe":
			swipes = append(swipes, in)
		}
	}
	if len(keys) != 2 || keys[0].Fields["name"] != "a" || keys[0].Fields["modifiers"].([]any)[0] != "cmd" || keys[1].Fields["name"] != "enter" {
		t.Fatalf("keys: %+v", keys)
	}
	if len(swipes) != 3 || swipes[0].Fields["y1"].(float64) <= swipes[0].Fields["y2"].(float64) ||
		swipes[1].Fields["seconds"] != 1.0 || swipes[2].Fields["x1"] != swipes[2].Fields["x2"] || swipes[2].Fields["seconds"] != 2.0 {
		t.Fatalf("swipes: %+v", swipes)
	}
}

func TestSimScreenshot(t *testing.T) {
	fakeSimd(t)
	out := filepath.Join(t.TempDir(), "s.png")
	got := mustSim(t, "screenshot", "-o", out)
	b, err := os.ReadFile(out)
	if err != nil || !bytes.HasPrefix(b, []byte("\x89PNG")) || !strings.Contains(got, "not shared") {
		t.Fatalf("screenshot: %v %q", err, got)
	}
}

func TestSimErrorMapping(t *testing.T) {
	srv := fakeSimd(t)
	srv.SetUnsupported("snapshot", "AXPTranslator is missing in Xcode 27.0 beta")
	_, err := simRun(t, "snapshot")
	if err == nil || !strings.Contains(err.Error(), "this Xcode doesn't support that") || !strings.Contains(err.Error(), "AXPTranslator") || !strings.Contains(err.Error(), "rux sim doctor") {
		t.Fatalf("unsupported: %v", err)
	}
	srv.SetState("FAKE-IPHONE-17-PRO", "Booting")
	_, err = simRun(t, "-d", "FAKE-IPHONE-17-PRO", "apps")
	if err == nil || !strings.Contains(err.Error(), "still booting") {
		t.Fatalf("booting: %v", err)
	}
	if _, err := simRun(t, "launch", "Nope"); err == nil {
		t.Fatal("no booted device")
	}
	srv.SetState("FAKE-IPHONE-17-PRO", "Booted")
	if _, err := simRun(t, "launch", "Nope"); err == nil || !strings.HasPrefix(err.Error(), "not found: ") {
		t.Fatalf("not found: %v", err)
	}
	for code, want := range map[string]string{sim.CodeTimeout: "timed out", sim.CodeInternal: "rox-simd failed", sim.CodeBadRequest: "refused"} {
		if got := simExplain(&sim.Error{Code: code, Message: "x"}, ""); !strings.Contains(got.Error(), want) {
			t.Errorf("%s: %v", code, got)
		}
	}
	// No helper at all.
	t.Setenv("ROX_SIMD_SOCK", filepath.Join(t.TempDir(), "none"))
	_, err = simRun(t, "devices")
	if err == nil || !errors.As(err, new(simFail)) || !strings.Contains(err.Error(), "macos:xcode") {
		t.Fatalf("no helper: %v", err)
	}
}

func TestSimDoctor(t *testing.T) {
	fakeSimd(t)
	bin := filepath.Join(t.TempDir(), "rox-simd")
	os.WriteFile(bin, []byte("#!/bin/sh\necho 'frames ok'\necho 'accessibility unsupported: AXPTranslator missing'\n"), 0o755)
	t.Setenv("ROX_SIMD_BIN", bin)
	out, err := simRun(t, "doctor")
	if !strings.Contains(out, "$ rox-simd check") || !strings.Contains(out, "accessibility unsupported") || !strings.Contains(out, "rox-simd is running") {
		t.Fatalf("doctor:\n%s", out)
	}
	_ = err // on Linux the OS check fails unless ROX_SIMD_SOCK is set, which it is
	if err != nil {
		t.Fatalf("doctor: %v\n%s", err, out)
	}
	t.Setenv("ROX_SIMD_BIN", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("ROX_SIMD_SOCK", filepath.Join(t.TempDir(), "none"))
	out, err = simRun(t, "doctor")
	if err == nil || !strings.Contains(out, "✗") {
		t.Fatalf("doctor without helper:\n%s", out)
	}
}
