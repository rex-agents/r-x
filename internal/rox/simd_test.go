package rox

import (
	"encoding/xml"
	"os/exec"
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
		"<string>/Users/a&amp;b/.local/bin/rox-simd</string>\n\t\t<string>serve</string>",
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
