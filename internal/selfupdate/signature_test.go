package selfupdate

import (
	"bytes"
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
	"time"

	"github.com/rex-agents/r-x/internal/minisign"
)

// signedRelease serves a release whose checksums.txt is signed with a new key, which it
// makes this build's releaseKey (or leaves it empty). Tests change what it serves.
type signedRelease struct {
	sums, sig []byte
	archive   []byte
	noSig     bool
	notes     []string
}

func newSignedRelease(t *testing.T, tag string, setKey bool) *signedRelease {
	t.Helper()
	var buf bytes.Buffer
	writeTarGz(t, &buf, release(tag))
	r := &signedRelease{archive: buf.Bytes()}
	sum := sha256.Sum256(r.archive)
	name := archiveFor(tag, runtime.GOOS, runtime.GOARCH)
	r.sums = fmt.Appendf(nil, "%s  %s\n", hex.EncodeToString(sum[:]), name)
	pub, sec, err := minisign.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := minisign.Sign(sec, r.sums, "file:checksums.txt")
	if err != nil {
		t.Fatal(err)
	}
	r.sig = []byte(sig)

	mux := http.NewServeMux()
	mux.HandleFunc("/download/"+tag+"/checksums.txt", func(w http.ResponseWriter, _ *http.Request) { w.Write(r.sums) })
	mux.HandleFunc("/download/"+tag+"/checksums.txt.sig", func(w http.ResponseWriter, req *http.Request) {
		if r.noSig {
			http.NotFound(w, req)
			return
		}
		w.Write(r.sig)
	})
	mux.HandleFunc("/download/"+tag+"/"+name, func(w http.ResponseWriter, _ *http.Request) { w.Write(r.archive) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	oldReleases, oldKey, oldNote, oldAllow := Releases, releaseKey, note, AllowUnsigned
	Releases = srv.URL
	if setKey {
		releaseKey = pub.String()
	} else {
		releaseKey = ""
	}
	note = func(format string, a ...any) { r.notes = append(r.notes, fmt.Sprintf(format, a...)) }
	AllowUnsigned = false
	t.Setenv(AllowUnsignedEnv, "")
	t.Cleanup(func() { Releases, releaseKey, note, AllowUnsigned = oldReleases, oldKey, oldNote, oldAllow })
	return r
}

func fetch(tag string) error {
	return fetchArchive(tag, archiveFor(tag, runtime.GOOS, runtime.GOARCH), &bytes.Buffer{})
}

func TestSignedChecksumsVerify(t *testing.T) {
	newSignedRelease(t, "v2.0.0", true)
	if err := fetch("v2.0.0"); err != nil {
		t.Fatal(err)
	}
}

func TestChangedChecksumsRefused(t *testing.T) {
	r := newSignedRelease(t, "v2.0.0", true)
	r.sums = append(r.sums, "0000  extra.tar.gz\n"...)
	var ue *UnsignedError
	if err := fetch("v2.0.0"); !errors.As(err, &ue) {
		t.Fatalf("fetch = %v, want an UnsignedError", err)
	}
}

func TestChangedSignatureRefused(t *testing.T) {
	r := newSignedRelease(t, "v2.0.0", true)
	lines := strings.Split(string(r.sig), "\n")
	b := []byte(lines[1])
	b[20] ^= 1 // still base64, another signature
	if b[20] == '+' || b[20] == '/' || b[20] == '=' {
		b[20] = 'A'
	}
	lines[1] = string(b)
	r.sig = []byte(strings.Join(lines, "\n"))
	if err := fetch("v2.0.0"); err == nil || !strings.Contains(err.Error(), "--allow-unsigned") {
		t.Fatalf("fetch = %v, want a refusal", err)
	}
}

func TestMissingSignatureRefusedWithKey(t *testing.T) {
	r := newSignedRelease(t, "v2.0.0", true)
	r.noSig = true
	err := fetch("v2.0.0")
	var ue *UnsignedError
	if !errors.As(err, &ue) || !strings.Contains(err.Error(), "isn't signed") {
		t.Fatalf("fetch = %v, want an UnsignedError for the missing signature", err)
	}
}

func TestMissingSignatureSkippedWithoutKey(t *testing.T) {
	r := newSignedRelease(t, "v2.0.0", false)
	r.noSig = true
	if err := fetch("v2.0.0"); err != nil {
		t.Fatal(err)
	}
	if len(r.notes) != 1 || !strings.Contains(r.notes[0], "no release signing key") {
		t.Fatalf("notes = %q, want one saying the signature wasn't checked", r.notes)
	}
}

func TestAllowUnsigned(t *testing.T) {
	r := newSignedRelease(t, "v2.0.0", true)
	r.noSig = true
	AllowUnsigned = true
	if err := fetch("v2.0.0"); err != nil {
		t.Fatalf("with AllowUnsigned: %v", err)
	}
	AllowUnsigned = false
	t.Setenv(AllowUnsignedEnv, "1")
	if err := fetch("v2.0.0"); err != nil {
		t.Fatalf("with %s=1: %v", AllowUnsignedEnv, err)
	}
	if len(r.notes) != 2 {
		t.Fatalf("notes = %q, want one per allowed install", r.notes)
	}
	// It doesn't excuse a download that doesn't match checksums.txt.
	r.archive = append(r.archive, 0)
	if err := fetch("v2.0.0"); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("fetch = %v, want a SHA-256 mismatch", err)
	}
}

func TestSelfUpdateCommandAllowUnsigned(t *testing.T) {
	old := AllowUnsigned
	t.Cleanup(func() { AllowUnsigned = old })
	AllowUnsigned = false
	u := &Updater{Program: "rox", Version: "development"}
	c := u.SelfUpdateCommand("x")
	c.SetArgs([]string{"--allow-unsigned"})
	c.SilenceErrors, c.SilenceUsage = true, true
	_ = c.Execute() // a development build doesn't update; the flag is set first
	if !AllowUnsigned {
		t.Fatal("--allow-unsigned didn't set AllowUnsigned")
	}
}

func TestDownloadSizeCaps(t *testing.T) {
	r := newSignedRelease(t, "v2.0.0", false)
	oldMax := maxArchive
	maxArchive = int64(len(r.archive) - 1)
	t.Cleanup(func() { maxArchive = oldMax })
	if err := fetch("v2.0.0"); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("archive past the cap: %v", err)
	}
	maxArchive = oldMax

	r.sums = append(r.sums, bytes.Repeat([]byte("#"), maxManifest)...)
	if err := fetch("v2.0.0"); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("checksums.txt past the cap: %v", err)
	}
}

// A failed download leaves no temp file behind.
func TestFetchBinaryCleansUpOnFailure(t *testing.T) {
	r := newSignedRelease(t, "v2.0.0", true)
	r.noSig = true
	dir := t.TempDir()
	if err := FetchBinary("v2.0.0", runtime.GOOS, runtime.GOARCH, "rux", filepath.Join(dir, "rux")); err == nil {
		t.Fatal("FetchBinary installed an unsigned release")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("left behind: %v", entries)
	}
}

func TestCodeSignatureFailsClosed(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "rux")
	os.WriteFile(bin, []byte("x"), 0o755)
	if err := checkCodeSignature(bin, filepath.Join(dir, "no-codesign"), "", time.Second); err == nil {
		t.Error("passed without codesign")
	}
	if runtime.GOOS == "windows" {
		return
	}
	fake := func(name, script string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if err := checkCodeSignature(bin, fake("slow", "exec sleep 5\n"), "", 200*time.Millisecond); err == nil {
		t.Error("passed when codesign didn't finish")
	}
	if err := checkCodeSignature(bin, fake("fails", "echo 'code object is not signed at all' >&2; exit 1\n"), "", time.Second); err == nil || !strings.Contains(err.Error(), "not signed") {
		t.Errorf("failing codesign: %v", err)
	}
	args := filepath.Join(dir, "args")
	ok := fake("ok", `printf '%s\n' "$@" >"`+args+"\"\n")
	if err := checkCodeSignature(bin, ok, "", time.Second); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(args); string(got) != "--verify\n--strict\n"+bin+"\n" {
		t.Errorf("without a team ID, codesign got %q", got)
	}
	if err := checkCodeSignature(bin, ok, "ABCDE12345", time.Second); err != nil {
		t.Fatal(err)
	}
	want := "--verify\n--strict\n-R=anchor apple generic and certificate leaf[subject.OU] = \"ABCDE12345\"\n" + bin + "\n"
	if got, _ := os.ReadFile(args); string(got) != want {
		t.Errorf("with a team ID, codesign got %q, want %q", got, want)
	}
}
