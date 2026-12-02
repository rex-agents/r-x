package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// stageHooks replaces clearAttrs and verifySignature, recording the paths they saw and
// what was installed at dest each time. verify, if not nil, decides the signature check.
func stageHooks(t *testing.T, dest string, verify func(string) error) *[]string {
	t.Helper()
	var seen []string
	oldClear, oldVerify := clearAttrs, verifySignature
	clearAttrs = func(p string) {
		at := "-"
		if b, err := os.ReadFile(dest); err == nil {
			at = string(b)
		}
		seen = append(seen, "clear "+filepath.Base(p)+" while dest="+at)
	}
	verifySignature = func(p string) error {
		seen = append(seen, "verify "+filepath.Base(p))
		if verify != nil {
			return verify(p)
		}
		return nil
	}
	t.Cleanup(func() { clearAttrs, verifySignature = oldClear, oldVerify })
	return &seen
}

func archiveOf(t *testing.T, files map[string]string) *bytes.Reader {
	t.Helper()
	var buf bytes.Buffer
	writeTarGz(t, &buf, files)
	return bytes.NewReader(buf.Bytes())
}

func TestStageBinaryWritesANewFileUntouched(t *testing.T) {
	dir := t.TempDir()
	seen := stageHooks(t, filepath.Join(dir, "rox"), nil)
	body := "\xcf\xfa\xed\xfe signed mach-o bytes"
	path, err := stageBinary(archiveOf(t, map[string]string{"rox": body}), dir, "rox")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != dir || !strings.HasPrefix(filepath.Base(path), ".rox-new-") {
		t.Fatalf("staged at %s", path)
	}
	// Byte for byte the archive's copy, so its signature stays valid.
	if got := read(t, path); got != body {
		t.Fatalf("staged %q", got)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o755 {
		t.Fatalf("mode %v", fi.Mode())
	}
	base := filepath.Base(path)
	if want := []string{"clear " + base + " while dest=-", "verify " + base}; strings.Join(*seen, "|") != strings.Join(want, "|") {
		t.Fatalf("hooks %q, want %q", *seen, want)
	}
}

func TestStageBinaryRefusesABadSignature(t *testing.T) {
	dir := t.TempDir()
	stageHooks(t, filepath.Join(dir, "rox"), func(string) error { return errors.New("invalid signature") })
	_, err := stageBinary(archiveOf(t, map[string]string{"rox": "bin"}), dir, "rox")
	if err == nil || !strings.Contains(err.Error(), "invalid signature") {
		t.Fatalf("err %v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("left %v behind", left)
	}
}

// extract never writes through an existing file: one hard-linked elsewhere (or mapped by a
// running process) keeps its bytes.
func TestExtractMakesANewFile(t *testing.T) {
	dir := t.TempDir()
	dest, other := filepath.Join(dir, "rox.new"), filepath.Join(dir, "rox")
	installOld(t, dir, "rox")
	if err := os.Link(other, dest); err != nil {
		t.Fatal(err)
	}
	if err := extract(archiveOf(t, map[string]string{"rox": "new rox"}), "rox", dest); err != nil {
		t.Fatal(err)
	}
	if read(t, other) != "old rox" || read(t, dest) != "new rox" {
		t.Fatalf("rox %q, rox.new %q", read(t, other), read(t, dest))
	}
}

func TestInstallArchiveRenamesNewFilesIn(t *testing.T) {
	fakeRelease(t, "v0.10.0", release("v0.10.0"), false)
	dir := t.TempDir()
	installOld(t, dir, Programs...)
	before := map[string]os.FileInfo{}
	for _, p := range Programs {
		before[p], _ = os.Stat(filepath.Join(dir, p))
	}
	seen := stageHooks(t, filepath.Join(dir, "rux"), nil)
	if _, err := InstallArchive("v0.10.0", dir, Programs, nil); err != nil {
		t.Fatal(err)
	}
	for _, p := range Programs {
		now, _ := os.Stat(filepath.Join(dir, p))
		if os.SameFile(now, before[p]) {
			t.Errorf("%s was rewritten in place", p)
		}
		old, _ := os.Stat(filepath.Join(dir, p+".old"))
		if !os.SameFile(old, before[p]) {
			t.Errorf("%s.old isn't the previous file", p)
		}
	}
	// Each binary was cleared and checked while staged, before any swap.
	var clears, verifies int
	for _, s := range *seen {
		switch {
		case strings.HasPrefix(s, "clear "):
			clears++
			if !strings.HasSuffix(s, "dest=old rux") {
				t.Errorf("%s: cleared after the swap", s)
			}
		case strings.HasPrefix(s, "verify "):
			verifies++
		}
	}
	if clears != len(Programs) || verifies != len(Programs) {
		t.Fatalf("hooks %q", *seen)
	}
}

func TestInstallArchiveBadSignatureLeavesAllOld(t *testing.T) {
	fakeRelease(t, "v0.10.0", release("v0.10.0"), false)
	dir := t.TempDir()
	installOld(t, dir, Programs...)
	stageHooks(t, filepath.Join(dir, "rux"), func(p string) error {
		if strings.Contains(filepath.Base(p), "rix") {
			return errors.New("invalid signature")
		}
		return nil
	})
	if _, err := InstallArchive("v0.10.0", dir, Programs, nil); err == nil {
		t.Fatal("installed a binary that failed its signature check")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != len(Programs) {
		t.Fatalf("dir holds %v", entries)
	}
	for _, p := range Programs {
		if got := read(t, filepath.Join(dir, p)); got != "old "+p {
			t.Errorf("%s is %q", p, got)
		}
	}
}

// rox and rix self-update: a stale NAME.new from an earlier run, even one hard-linked to
// the running binary, is never written through.
func TestUpdaterReplaceRenamesANewFileIn(t *testing.T) {
	fakeRelease(t, "v0.10.0", release("v0.10.0"), false)
	dir := t.TempDir()
	self := filepath.Join(dir, "rox")
	installOld(t, dir, "rox")
	running := filepath.Join(dir, "running")
	for _, l := range []string{running, self + ".new"} {
		if err := os.Link(self, l); err != nil {
			t.Fatal(err)
		}
	}
	seen := stageHooks(t, self, nil)
	u := &Updater{Program: "rox", Version: "v0.9.0"}
	if err := u.replace(self, "v0.10.0"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, self); got != "#!/bin/sh\necho rox v0.10.0\n" {
		t.Fatalf("rox is %q", got)
	}
	if got := read(t, running); got != "old rox" {
		t.Fatalf("the running binary was rewritten: %q", got)
	}
	a, _ := os.Stat(self)
	b, _ := os.Stat(running)
	if os.SameFile(a, b) {
		t.Fatal("rox is the old file")
	}
	if len(*seen) != 2 || !strings.HasSuffix((*seen)[0], "dest=old rox") {
		t.Fatalf("hooks %q", *seen)
	}
	for _, e := range mustReadDir(t, dir) {
		if strings.HasPrefix(e, ".") {
			t.Errorf("left %s behind", e)
		}
	}
}

func TestUpdaterReplaceBadSignatureKeepsOld(t *testing.T) {
	fakeRelease(t, "v0.10.0", release("v0.10.0"), false)
	dir := t.TempDir()
	self := filepath.Join(dir, "rix")
	installOld(t, dir, "rix")
	stageHooks(t, self, func(string) error { return errors.New("invalid signature") })
	u := &Updater{Program: "rix", Version: "v0.9.0"}
	if err := u.replace(self, "v0.10.0"); err == nil {
		t.Fatal("replaced rix with a binary that failed its signature check")
	}
	if got := read(t, self); got != "old rix" {
		t.Fatalf("rix is %q", got)
	}
	if got := mustReadDir(t, dir); len(got) != 1 {
		t.Fatalf("dir holds %v", got)
	}
}

func TestClearXattrs(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no xattrs here")
	}
	path := filepath.Join(t.TempDir(), "rox")
	installOld(t, filepath.Dir(path), "rox")
	names := []string{"user.com.apple.quarantine", "user.com.apple.provenance"}
	if runtime.GOOS == "darwin" {
		names = []string{"com.apple.quarantine", "com.apple.provenance"}
	}
	for _, n := range names {
		if err := unix.Setxattr(path, n, []byte("x"), 0); err != nil {
			t.Skipf("can't set xattrs on this filesystem: %v", err)
		}
	}
	if err := clearXattrs(path); err != nil {
		t.Fatal(err)
	}
	if n, err := unix.Listxattr(path, nil); err != nil || n != 0 {
		t.Fatalf("%d bytes of xattrs left (%v)", n, err)
	}
	if read(t, path) != "old rox" {
		t.Fatal("clearing xattrs changed the file")
	}
	if err := clearXattrs(path); err != nil {
		t.Fatalf("on a file without xattrs: %v", err)
	}
}

func mustReadDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func writeTarGz(t *testing.T, w io.Writer, files map[string]string) {
	t.Helper()
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
}
