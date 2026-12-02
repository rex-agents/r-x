package selfupdate

import (
	"os"
	"testing"
)

// TestMain turns off the macOS code signature check, which the tests' fake release binaries
// (text, not Mach-O) can't pass; stage_test.go tests the check itself through stageHooks.
func TestMain(m *testing.M) {
	verifySignature = func(string) error { return nil }
	os.Exit(m.Run())
}
