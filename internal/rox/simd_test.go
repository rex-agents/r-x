package rox

import (
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSimdLaunchdPlist(t *testing.T) {
	p := SimdLaunchdPlist("/Users/a&b")
	if err := xml.Unmarshal([]byte(p), new(struct{})); err != nil {
		t.Fatalf("not XML: %v\n%s", err, p)
	}
	for _, want := range []string{
		"<string>" + SimdLabel + "</string>",
		"<key>LimitLoadToSessionType</key>\n\t<string>Aqua</string>",
		"<string>/bin/sh</string>\n\t\t<string>-c</string>",
		"<string>rox-simd</string>\n\t\t<string>/Users/a&amp;b</string>\n\t\t<string>/Users/a&amp;b/.local/bin/rox-simd</string>\n\t</array>",
		"<key>KeepAlive</key>\n\t<true/>",
		"<key>RunAtLoad</key>\n\t<true/>",
		"/Users/a&amp;b/Library/Logs/rox-simd.log",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("plist lacks %q:\n%s", want, p)
		}
	}
}

func TestTemplateSimdScript(t *testing.T) {
	for _, want := range []string{
		"xcrun clang -c -fobjc-arc", "xcrun swiftc -O", `-import-objc-header "$src/bridge/SimBridge.h"`,
		`launchctl bootstrap "gui/$uid"`, SimdLabel + ".plist", `rox-simd" check`,
	} {
		if !strings.Contains(templateSimdScript, want) {
			t.Errorf("script lacks %q", want)
		}
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	if out, err := exec.Command(bash, "-n", "-c", templateSimdScript).CombinedOutput(); err != nil {
		t.Errorf("bash -n: %v\n%s", err, out)
	}
}

func TestSimdVersion(t *testing.T) {
	if simdVersion("") != "dev" || simdVersion("v1.2.3") != "v1.2.3" {
		t.Error("simdVersion")
	}
}

// The launch script writes a new owner-only token before each start, then runs the helper.
func TestSimdLaunchScriptWritesToken(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	home := t.TempDir()
	bin := filepath.Join(home, "fake-simd")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' \"$1\" > \"$(dirname \"$0\")/ran\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var tokens []string
	for range 2 {
		if out, err := exec.Command(sh, "-c", simdLaunchScript, "rox-simd", home, bin).CombinedOutput(); err != nil {
			t.Fatalf("launch: %v\n%s", err, out)
		}
		p := filepath.Join(home, ".rox-simd", "token")
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("token mode %v", fi.Mode().Perm())
		}
		if di, _ := os.Stat(filepath.Dir(p)); di.Mode().Perm() != 0o700 {
			t.Errorf("token dir mode %v", di.Mode().Perm())
		}
		b, _ := os.ReadFile(p)
		tok := strings.TrimSpace(string(b))
		if len(tok) != 64 || strings.Trim(tok, "0123456789abcdef") != "" {
			t.Errorf("token %q isn't 32 bytes of hex", tok)
		}
		tokens = append(tokens, tok)
		if ran, _ := os.ReadFile(filepath.Join(home, "ran")); string(ran) != "serve\n" {
			t.Errorf("helper ran with %q, want serve", ran)
		}
	}
	if tokens[0] == tokens[1] {
		t.Error("two launches got the same token")
	}
}
