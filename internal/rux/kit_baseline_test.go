package rux

import (
	"net/http"
	"os"
	"testing"
	"time"
)

// TestKitBaselineServe serves the web app with the task demo on RUX_KIT_BASELINE (an address such
// as 127.0.0.1:7798) until killed. The ui-kit spike (internal/rux/uikit) screenshots it as the
// baseline its DSL screens are compared with. Skipped unless the variable is set.
func TestKitBaselineServe(t *testing.T) {
	addr := os.Getenv("RUX_KIT_BASELINE")
	if addr == "" {
		t.Skip("set RUX_KIT_BASELINE=127.0.0.1:PORT to serve the baseline")
	}
	s, ths := taskDemo(t)
	now := time.Now()
	appendAt(ths["T"], now.Add(-2*time.Minute), `{"type":"assistant","message":{"content":[{"type":"text","text":"Both implementers are past the regression test. Claude's fix rounds once, after conversion; Codex keeps exact minor units until the end. I'll ask the critic to compare them when both report."}]}}`)
	app, _ := s.routes()
	t.Logf("serving on http://%s", addr)
	if err := http.ListenAndServe(addr, s.userOnly(app)); err != nil {
		t.Fatal(err)
	}
}
