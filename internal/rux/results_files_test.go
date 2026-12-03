package rux

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// resultFileTree is a workspace ws inside root, with a file outside both and links to it.
func resultFileTree(t *testing.T) (root, ws, outside string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, outside = filepath.Join(base, "work"), filepath.Join(base, "private")
	ws = filepath.Join(root, "repo")
	for _, d := range []string{filepath.Join(ws, "out"), outside} {
		os.MkdirAll(d, 0o755)
	}
	os.WriteFile(filepath.Join(ws, "out", "notes.md"), []byte("notes"), 0o644)
	os.WriteFile(filepath.Join(outside, "key"), []byte("private"), 0o644)
	os.WriteFile(filepath.Join(root, "sibling"), []byte("sibling"), 0o644)
	os.Symlink(filepath.Join(outside, "key"), filepath.Join(ws, "abs"))
	os.Symlink("../../private/key", filepath.Join(ws, "rel"))
	os.Symlink("../sibling", filepath.Join(ws, "up"))
	os.Symlink("out/notes.md", filepath.Join(ws, "inside"))
	os.Symlink(outside, filepath.Join(ws, "dirlink"))
	if err := syscall.Mkfifo(filepath.Join(ws, "fifo"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, ws, outside
}

func TestResultFilesStayInTheWorkspace(t *testing.T) {
	root, ws, _ := resultFileTree(t)
	ok := map[string]string{"out/notes.md": "notes", "inside": "notes"}
	refused := map[string]string{"abs": "outside", "rel": "outside", "up": "outside", "dirlink/key": "outside",
		"fifo": "regular file", "out": "regular file", "missing": "no such file"}

	t.Run("local", func(t *testing.T) {
		for p, want := range ok {
			b, err := readLocalWorkspaceFile(root, ws, filepath.Join(ws, p))
			if err != nil || string(b) != want {
				t.Errorf("%s: %q, %v", p, b, err)
			}
		}
		for p, want := range refused {
			if b, err := readLocalWorkspaceFile(root, ws, filepath.Join(ws, p)); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %q, %v (want %q)", p, b, err, want)
			}
		}
		// A workspace the runner reports outside the folder rux made isn't read from.
		if _, err := readLocalWorkspaceFile(filepath.Join(root, "repo", "out"), ws, filepath.Join(ws, "out/notes.md")); err == nil {
			t.Error("read from a workspace outside the provisioned folder")
		}
	})

	t.Run("guest script", func(t *testing.T) {
		if _, err := exec.LookPath("realpath"); err != nil {
			t.Skip("no realpath")
		}
		run := func(p string) (string, error) {
			var stderr strings.Builder
			cmd := exec.Command("sh", "-c", guestFileScript, "sh", ws, filepath.Join(ws, p), "100")
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if err != nil {
				return "", &exec.ExitError{Stderr: []byte(stderr.String())}
			}
			return string(out), nil
		}
		for p, want := range ok {
			if out, err := run(p); err != nil || out != want {
				t.Errorf("%s: %q, %v", p, out, err)
			}
		}
		for p, want := range refused {
			out, err := run(p)
			ee, _ := err.(*exec.ExitError)
			if err == nil || ee == nil || !strings.Contains(string(ee.Stderr), want) {
				t.Errorf("%s: %q, %v (want %q)", p, out, err, want)
			}
		}
	})
}
