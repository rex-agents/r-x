package rux

import (
	"os"
	"testing"
	"time"
)

// dataTempDir is a temporary dir for a test server's data, or a fake rox's log. Not t.TempDir: a thread's guest is set
// up in the background (rox up, then the runner, then the guest's kind), and those goroutines may
// still save a thread's files just after the test returns, which fails t.TempDir's cleanup with
// "directory not empty" (seen on macOS CI). This one is removed with retries while they finish.
func dataTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "rux-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for i := 0; i < 40; i++ {
			if os.RemoveAll(dir) == nil {
				if _, err := os.Stat(dir); os.IsNotExist(err) {
					return
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	return dir
}
