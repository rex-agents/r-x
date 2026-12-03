package selfupdate

import (
	"os"
	"testing"
)

// TestMain turns off the macOS code signature check, which the tests' fake release binaries
// (text, not Mach-O) can't pass; stage_test.go tests the check itself through stageHooks.
// It also starts with no release key, since the fake releases have no checksums.txt.sig;
// signature_test.go and check_test.go set one where they test signing.
func TestMain(m *testing.M) {
	verifySignature = func(string) error { return nil }
	releaseKey = ""
	os.Exit(m.Run())
}
