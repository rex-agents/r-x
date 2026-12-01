package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeRelease serves a goreleaser-shaped release: /download/TAG/checksums.txt and the archive.
func fakeRelease(t *testing.T, tag string, files map[string]string, corrupt bool) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	archive := buf.Bytes()
	sum := sha256.Sum256(archive)
	if corrupt {
		sum[0] ^= 0xff
	}
	name := archiveFor(tag, runtime.GOOS, runtime.GOARCH)
	mux := http.NewServeMux()
	mux.HandleFunc("/download/"+tag+"/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  %s\n%s  r-x_other.tar.gz\n", hex.EncodeToString(sum[:]), name, strings.Repeat("0", 64))
	})
	mux.HandleFunc("/download/"+tag+"/"+name, func(w http.ResponseWriter, r *http.Request) { w.Write(archive) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	old := Releases
	Releases = srv.URL
	t.Cleanup(func() { Releases = old })
	oldLook := lookPath
	lookPath = func(string) (string, error) { return "", errors.New("not on PATH") }
	t.Cleanup(func() { lookPath = oldLook })
}

func release(version string) map[string]string {
	files := map[string]string{"README.md": "readme"}
	for _, p := range Programs {
		files[p] = "#!/bin/sh\necho " + p + " " + version + "\n"
	}
	return files
}

func installOld(t *testing.T, dir string, programs ...string) {
	for _, p := range programs {
		if err := os.WriteFile(filepath.Join(dir, p), []byte("old "+p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func read(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstallArchive(t *testing.T) {
	fakeRelease(t, "v0.10.0", release("v0.10.0"), false)
	dir := t.TempDir()
	installOld(t, dir, Programs...)
	// A running copy holds the old inode: it must keep reading the old bytes after the swap.
	running, err := os.Open(filepath.Join(dir, "rux"))
	if err != nil {
		t.Fatal(err)
	}
	defer running.Close()

	var steps []string
	res, err := InstallArchive("v0.10.0", dir, Programs, func(s string) { steps = append(steps, s) })
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Replaced) != 4 || len(res.Skipped) != 0 || len(steps) == 0 {
		t.Fatalf("result %+v, steps %v", res, steps)
	}
	for _, p := range Programs {
		path := filepath.Join(dir, p)
		if got := read(t, path); !strings.Contains(got, p+" v0.10.0") {
			t.Errorf("%s: %q", p, got)
		}
		if got := read(t, path+".old"); got != "old "+p {
			t.Errorf("%s.old: %q", p, got)
		}
		if st, _ := os.Stat(path); st.Mode().Perm()&0o111 == 0 {
			t.Errorf("%s isn't executable: %v", p, st.Mode())
		}
	}
	if b := make([]byte, 7); true {
		n, _ := running.ReadAt(b, 0)
		if string(b[:n]) != "old rux" {
			t.Errorf("the running copy's inode changed: %q", b[:n])
		}
	}
	// No temp files left behind.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("left %s", e.Name())
		}
	}
}

func TestInstallArchiveChecksumMismatch(t *testing.T) {
	fakeRelease(t, "v0.10.0", release("v0.10.0"), true)
	dir := t.TempDir()
	installOld(t, dir, Programs...)
	_, err := InstallArchive("v0.10.0", dir, Programs, nil)
	if err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("want a checksum error, got %v", err)
	}
	for _, p := range Programs {
		if got := read(t, filepath.Join(dir, p)); got != "old "+p {
			t.Errorf("%s was touched: %q", p, got)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != len(Programs) {
		t.Errorf("left files behind: %v", entries)
	}
}

func TestInstallArchiveMissingBinaryLeavesAllOld(t *testing.T) {
	files := release("v0.10.0")
	delete(files, "rox-rex")
	fakeRelease(t, "v0.10.0", files, false)
	dir := t.TempDir()
	installOld(t, dir, Programs...)
	if _, err := InstallArchive("v0.10.0", dir, Programs, nil); err == nil {
		t.Fatal("want an error for the missing binary")
	}
	for _, p := range Programs {
		if got := read(t, filepath.Join(dir, p)); got != "old "+p {
			t.Errorf("%s changed though the set was incomplete: %q", p, got)
		}
	}
}

func TestInstallArchivePermissionError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	fakeRelease(t, "v0.10.0", release("v0.10.0"), false)
	dir := t.TempDir()
	installOld(t, dir, Programs...)
	os.Chmod(dir, 0o555)
	defer os.Chmod(dir, 0o755)
	_, err := InstallArchive("v0.10.0", dir, Programs, nil)
	var pe *PermissionError
	if !errors.As(err, &pe) || pe.Dir != dir || !strings.Contains(err.Error(), "sudo rux update") {
		t.Fatalf("want a PermissionError naming %s, got %v", dir, err)
	}
}

func TestInstallArchiveSkipsCopiesElsewhere(t *testing.T) {
	fakeRelease(t, "v0.10.0", release("v0.10.0"), false)
	dir, other := t.TempDir(), t.TempDir()
	installOld(t, dir, "rux", "rix")
	installOld(t, other, "rox")
	lookPath = func(p string) (string, error) {
		if p == "rox" {
			return filepath.Join(other, "rox"), nil
		}
		return "", errors.New("no")
	}
	res, err := InstallArchive("v0.10.0", dir, Programs, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Skipped) != 1 || res.Skipped[0].Program != "rox" {
		t.Fatalf("skipped %+v", res.Skipped)
	}
	if got := read(t, filepath.Join(other, "rox")); got != "old rox" {
		t.Errorf("rox elsewhere was touched")
	}
	// rox-rex wasn't installed anywhere: it comes along, beside rux. It had no old copy.
	var rexOld string = "unset"
	for _, r := range res.Replaced {
		if r.Program == "rox-rex" {
			rexOld = r.Old
		}
	}
	if rexOld != "" {
		t.Errorf("rox-rex: old %q", rexOld)
	}
}

func TestInstallArchiveRefusesNonRelease(t *testing.T) {
	if _, err := InstallArchive("v1.0.0-rc.1", t.TempDir(), Programs, nil); err == nil {
		t.Error("a prerelease tag should be refused")
	}
}

func TestBrewUpgradeRunsFakeBrew(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip()
	}
	dir := t.TempDir()
	logf := filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"brew $*\" >> " + logf + "\necho \"==> fake brew $1\"\n"
	brew := filepath.Join(dir, "brew")
	if err := os.WriteFile(brew, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	var out bytes.Buffer
	if err := BrewUpgrade(context.Background(), "", &out); err != nil {
		t.Fatal(err)
	}
	if got := read(t, logf); got != "brew update\nbrew upgrade --cask rex-agents/tap/r-x\n" {
		t.Errorf("brew calls:\n%s", got)
	}
	if !strings.Contains(out.String(), "==> fake brew upgrade") || !strings.Contains(out.String(), "$ brew upgrade --cask rex-agents/tap/r-x") {
		t.Errorf("output wasn't streamed:\n%s", out.String())
	}
	// A failing brew is an error naming the step.
	os.WriteFile(brew, []byte("#!/bin/sh\nexit 1\n"), 0o755)
	if err := BrewUpgrade(context.Background(), brew, &out); err == nil || !strings.Contains(err.Error(), "brew update") {
		t.Errorf("want brew update's failure, got %v", err)
	}
}
