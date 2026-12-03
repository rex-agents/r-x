package rux

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/selfupdate"
)

// withVersion runs the test as a released rux.
func withVersion(t *testing.T, v string) {
	old := Version
	Version = v
	t.Cleanup(func() { Version = old })
}

func withInstall(t *testing.T, in selfupdate.Install) {
	old := updateDetectFn
	updateDetectFn = func() selfupdate.Install { return in }
	t.Cleanup(func() { updateDetectFn = old })
}

// fakeReleaseAPI serves GitHub's latest-release endpoint and counts calls.
func fakeReleaseAPI(t *testing.T, tag string) *atomic.Int32 {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("If-None-Match") == `"`+tag+`"` {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", `"`+tag+`"`)
		fmt.Fprintf(w, `{"tag_name":%q,"html_url":"https://github.com/rex-agents/r-x/releases/tag/%s","prerelease":false,"draft":false,"assets":[{"name":"checksums.txt"},{"name":"checksums.txt.sig"},{"name":"r-x_%s_%s_%s.tar.gz"}]}`, tag, tag, strings.TrimPrefix(tag, "v"), runtime.GOOS, runtime.GOARCH)
	}))
	t.Cleanup(srv.Close)
	old := selfupdate.API
	selfupdate.API = srv.URL
	t.Cleanup(func() { selfupdate.API = old })
	// The fake release has no checksums.txt.sig.
	t.Cleanup(selfupdate.SetReleaseKey(""))
	return &calls
}

func TestUpdateStatusFromGitHub(t *testing.T) {
	withVersion(t, "v0.9.0")
	withInstall(t, selfupdate.Install{Method: selfupdate.MethodHomebrew})
	calls := fakeReleaseAPI(t, "v0.10.0")
	t.Setenv(selfupdate.NoCheckEnv, "")
	s := dirServer(t)

	// Before any check, the cache is empty: current version, nothing available, no network.
	if st := s.refreshUpdate(context.Background(), 0, false); st.Available || st.Current != "v0.9.0" || calls.Load() != 0 {
		t.Fatalf("from an empty cache: %+v, %d calls", st, calls.Load())
	}
	// POST /api/update checks now.
	w := httptest.NewRecorder()
	s.handleUpdate(w, httptest.NewRequest("POST", "/api/update", nil))
	var st authapi.UpdateStatus
	json.Unmarshal(w.Body.Bytes(), &st)
	if !st.Available || st.Latest != "v0.10.0" || st.Method != "homebrew" || st.Command != "brew upgrade --cask rex-agents/tap/r-x" ||
		st.URL == "" || st.Checked == "" {
		t.Fatalf("status: %s", w.Body)
	}
	// It's in the host info, and so the local pack view, and in the quorum report.
	if h := s.localHost(); h.Update == nil || !h.Update.Available {
		t.Errorf("host info: %+v", h.Update)
	}
	var rep authapi.UpdateStatus
	if json.Unmarshal(s.quorumReport(t.Context()).Host.Update, &rep) != nil || rep.Latest != "v0.10.0" {
		t.Errorf("quorum report: %+v", rep)
	}
	// A restart reads the cache (with its ETag) and doesn't ask again within the hour.
	s2 := dirServer(t)
	s2.dataDir = s.dataDir
	s2.refreshUpdate(context.Background(), 0, false)
	if st := s2.refreshUpdate(context.Background(), updateStartAge, true); !st.Available || calls.Load() != 1 {
		t.Errorf("after a restart: %+v, %d calls", st, calls.Load())
	}

	// Turned off: no nag, no network.
	t.Setenv(selfupdate.NoCheckEnv, "1")
	w = httptest.NewRecorder()
	s.handleUpdate(w, httptest.NewRequest("POST", "/api/update", nil))
	json.Unmarshal(w.Body.Bytes(), &st)
	if st.Available || !st.Disabled || calls.Load() != 1 {
		t.Errorf("with %s=1: %s, %d calls", selfupdate.NoCheckEnv, w.Body, calls.Load())
	}
	t.Setenv(selfupdate.NoCheckEnv, "")
	off := false
	cfg, _ := json.Marshal(authorityConfig{UpdateCheck: &off})
	os.WriteFile(authorityPath(s.dataDir, "json"), cfg, 0o600)
	if st := s.refreshUpdate(context.Background(), 0, true); st.Available || !st.Disabled || calls.Load() != 1 {
		t.Errorf("with update_check false: %+v", st)
	}
}

func TestUpdateStatusDevBuild(t *testing.T) {
	withVersion(t, "development")
	withInstall(t, selfupdate.Install{Method: selfupdate.MethodDev})
	calls := fakeReleaseAPI(t, "v0.10.0")
	s := dirServer(t)
	if st := s.refreshUpdate(context.Background(), 0, true); st.Available || st.Method != "dev" || calls.Load() != 0 {
		t.Errorf("dev build: %+v, %d calls", st, calls.Load())
	}
}

func TestUpdateStatusOffline(t *testing.T) {
	withVersion(t, "v0.9.0")
	withInstall(t, selfupdate.Install{Method: selfupdate.MethodArchive})
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close() // nothing listens there
	old := selfupdate.API
	selfupdate.API = srv.URL
	t.Cleanup(func() { selfupdate.API = old })
	s := dirServer(t)
	st := s.refreshUpdate(context.Background(), 0, true)
	if st.Available || st.Error == "" {
		t.Errorf("offline: %+v", st)
	}
}

// A member that's behind shows in the leader's /api/pack, with the command for its host.
func TestUpdateStatusReachesTheLeader(t *testing.T) {
	a := newTestAuthority(t, "a", &fakeRix{vals: map[string]string{}})
	b := newTestAuthority(t, "b", &fakeRix{vals: map[string]string{}})
	a.s.update.status = &authapi.UpdateStatus{Current: "v0.10.0", Latest: "v0.10.0", Method: "homebrew"}
	b.s.update.status = &authapi.UpdateStatus{Current: "v0.9.0", Latest: "v0.10.0", Available: true, Method: "archive", Command: "rux update",
		URL: "https://github.com/rex-agents/r-x/releases/tag/v0.10.0"}
	if err := a.s.node.Create(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "a leads", 10*time.Second, func() bool { return a.s.node.IsLeader() })
	waitUntil(t, "invite", 10*time.Second, func() bool { _, _, err := a.s.node.Invite(); return err == nil })
	code, _, _ := a.s.node.Invite()
	if err := b.s.node.Join(context.Background(), a.qURL, code); err != nil {
		t.Fatal(err)
	}
	var got map[string]*authapi.UpdateStatus
	waitUntil(t, "both statuses on the leader", 15*time.Second, func() bool {
		got = map[string]*authapi.UpdateStatus{}
		for _, x := range a.pack(t).Authorities {
			got[x.Name] = x.Host.Update
		}
		return got["a"] != nil && got["b"] != nil
	})
	if got["a"].Available || !got["b"].Available || got["b"].Command != "rux update" || got["b"].Current != "v0.9.0" {
		t.Errorf("leader's pack: a %+v, b %+v", got["a"], got["b"])
	}
	// And through the member, every client sees the same.
	waitUntil(t, "b's status through b", 10*time.Second, func() bool {
		for _, x := range b.pack(t).Authorities {
			if x.Name == "b" && x.Host.Update != nil && x.Host.Update.Available {
				return true
			}
		}
		return false
	})
	if n := authapi.UpdateNotice(a.pack(t)); !strings.Contains(n, "b runs v0.9.0") || !strings.Contains(n, "rux update") {
		t.Errorf("notice: %q", n)
	}
}

func TestUpdateNotice(t *testing.T) {
	pack := func(us ...*authapi.UpdateStatus) authapi.Pack {
		var p authapi.Pack
		for i, u := range us {
			p.Authorities = append(p.Authorities, authapi.AuthorityInfo{Name: []string{"jarvis", "friday", "mini"}[i], Host: authapi.HostInfo{Update: u}})
		}
		return p
	}
	cur := &authapi.UpdateStatus{Current: "v0.10.0", Latest: "v0.10.0"}
	brew := &authapi.UpdateStatus{Current: "v0.9.0", Latest: "v0.10.0", Available: true, Command: selfupdate.BrewCommand}
	arch := &authapi.UpdateStatus{Current: "v0.9.1", Latest: "v0.10.0", Available: true, Command: "rux update"}
	for _, tc := range []struct {
		p    authapi.Pack
		want string
	}{
		{pack(cur, nil), ""},
		{pack(cur, brew), "r-x v0.10.0 is out (friday runs v0.9.0): brew upgrade --cask rex-agents/tap/r-x"},
		{pack(brew, brew), "r-x v0.10.0 is out for 2 authorities (jarvis, friday): run brew upgrade --cask rex-agents/tap/r-x on each"},
		{pack(brew, cur, arch), "r-x v0.10.0 is out for 2 authorities (jarvis: brew upgrade --cask rex-agents/tap/r-x; mini: rux update)"},
	} {
		if got := authapi.UpdateNotice(tc.p); got != tc.want {
			t.Errorf("got  %q\nwant %q", got, tc.want)
		}
	}
}

func TestMonitorUpdateRow(t *testing.T) {
	now := time.Now()
	b, _ := json.Marshal(updateRow(&authapi.UpdateStatus{Current: "v0.9.0", Latest: "v0.10.0", Available: true, Command: "rux update", URL: "https://x/notes"}, now))
	if s := string(b); !strings.Contains(s, "update") || !strings.Contains(s, "v0.9.0 → **v0.10.0**") || !strings.Contains(s, "`rux update`") || !strings.Contains(s, "(https://x/notes)") {
		t.Errorf("available: %s", b)
	}
	b, _ = json.Marshal(updateRow(&authapi.UpdateStatus{Current: "v0.10.0", Latest: "v0.10.0", Checked: now.Add(-2 * time.Hour).Format(time.RFC3339)}, now))
	if s := string(b); !strings.Contains(s, "r-x v0.10.0 · up to date · checked 2h") {
		t.Errorf("current: %s", b)
	}
	if updateRow(nil, now) != nil {
		t.Error("an old authority has no row")
	}
}

// ---- rux update ----

type updateHarness struct {
	io        updateIO
	out       *bytes.Buffer
	restarts  []string
	refreshes []string
	home      string
}

func newUpdateHarness(t *testing.T, in selfupdate.Install, stdin string) *updateHarness {
	h := &updateHarness{out: &bytes.Buffer{}, home: t.TempDir()}
	h.io = updateIO{in: strings.NewReader(stdin), out: h.out, errOut: h.out, interactive: stdin != "",
		detect: func() selfupdate.Install { return in }, home: h.home,
		restart:    func(rux string) error { h.restarts = append(h.restarts, rux); return nil },
		refreshRex: func(rux, dir string) { h.refreshes = append(h.refreshes, rux) },
		brew:       selfupdate.BrewUpgrade, install: selfupdate.InstallArchive}
	return h
}

func TestRunUpdateDevBuildRefuses(t *testing.T) {
	withVersion(t, "development")
	h := newUpdateHarness(t, selfupdate.Install{Method: selfupdate.MethodDev}, "")
	if code := runUpdate(nil, h.io); code != 1 || !strings.Contains(h.out.String(), "development build") || !strings.Contains(h.out.String(), "brew install rex-agents/tap/r-x") {
		t.Errorf("exit %d: %s", code, h.out)
	}
}

func TestRunUpdateCheck(t *testing.T) {
	withVersion(t, "v0.9.0")
	fakeReleaseAPI(t, "v0.10.0")
	h := newUpdateHarness(t, selfupdate.Install{Method: selfupdate.MethodHomebrew}, "")
	h.io.pack = func() (authapi.Pack, error) {
		return authapi.Pack{Authorities: []authapi.AuthorityInfo{
			{Name: "here", Local: true, Host: authapi.HostInfo{Update: &authapi.UpdateStatus{Current: "v0.9.0", Latest: "v0.10.0", Available: true}}},
			{Name: "friday", Host: authapi.HostInfo{Update: &authapi.UpdateStatus{Current: "v0.8.0", Latest: "v0.10.0", Available: true, Command: "rux update"}}},
			{Name: "mini", Host: authapi.HostInfo{Update: &authapi.UpdateStatus{Current: "v0.10.0", Latest: "v0.10.0"}}},
		}}, nil
	}
	code := runUpdate([]string{"--check"}, h.io)
	out := h.out.String()
	if code != 0 || !strings.Contains(out, "r-x v0.10.0 is out (this is v0.9.0, installed with Homebrew)") ||
		!strings.Contains(out, "brew upgrade --cask rex-agents/tap/r-x") || !strings.Contains(out, "friday") || strings.Contains(out, "mini") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestRunUpdateNonInteractiveNeedsYes(t *testing.T) {
	withVersion(t, "v0.9.0")
	fakeReleaseAPI(t, "v0.10.0")
	h := newUpdateHarness(t, selfupdate.Install{Method: selfupdate.MethodArchive, Dir: t.TempDir()}, "")
	if code := runUpdate(nil, h.io); code != 1 || !strings.Contains(h.out.String(), "--yes") {
		t.Errorf("exit %d: %s", code, h.out)
	}
}

func TestRunUpdateHomebrew(t *testing.T) {
	withVersion(t, "v0.9.0")
	fakeReleaseAPI(t, "v0.10.0")
	bin := t.TempDir()
	calls := filepath.Join(bin, "calls")
	os.WriteFile(filepath.Join(bin, "brew"), []byte("#!/bin/sh\necho \"$*\" >> "+calls+"\necho \"==> $1 done\"\n"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	h := newUpdateHarness(t, selfupdate.Install{Method: selfupdate.MethodHomebrew, Dir: bin}, "y\n")
	if code := runUpdate(nil, h.io); code != 0 {
		t.Fatalf("exit %d:\n%s", code, h.out)
	}
	got, _ := os.ReadFile(calls)
	if string(got) != "update\nupgrade --cask rex-agents/tap/r-x\n" {
		t.Errorf("brew ran:\n%s", got)
	}
	// The Rex actions are rewritten by the new rux, so they match its commands.
	if len(h.refreshes) != 1 {
		t.Errorf("Rex actions refreshed %d times", len(h.refreshes))
	}
	if !strings.Contains(h.out.String(), "==> upgrade done") || !strings.Contains(h.out.String(), "Update rux, rox, rix and rox-rex from v0.9.0 to v0.10.0 (Homebrew)?") {
		t.Errorf("output:\n%s", h.out)
	}
	// Homebrew can't install a chosen version.
	h = newUpdateHarness(t, selfupdate.Install{Method: selfupdate.MethodHomebrew}, "")
	if code := runUpdate([]string{"--version", "v0.9.5"}, h.io); code != 1 || !strings.Contains(h.out.String(), "Homebrew installs the tap's current release") {
		t.Errorf("--version with brew: %d %s", code, h.out)
	}
}

// fakeReleaseServer serves a release archive and its checksums.txt, as GitHub's download URLs.
func fakeReleaseServer(t *testing.T, tag string, corrupt bool) {
	t.Helper()
	t.Setenv(selfupdate.AllowUnsignedEnv, "1")
	t.Cleanup(selfupdate.SetSignatureCheck(func(string) error { return nil }))
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, p := range selfupdate.Programs {
		body := "new " + p + " " + tag
		tw.WriteHeader(&tar.Header{Name: p, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		io.WriteString(tw, body)
	}
	tw.Close()
	gz.Close()
	sum := sha256.Sum256(buf.Bytes())
	if corrupt {
		sum[1] ^= 1
	}
	name := fmt.Sprintf("r-x_%s_%s_%s.tar.gz", strings.TrimPrefix(tag, "v"), runtime.GOOS, runtime.GOARCH)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/download/" + tag + "/checksums.txt":
			fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), name)
		case "/download/" + tag + "/" + name:
			w.Write(buf.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	old := selfupdate.Releases
	selfupdate.Releases = srv.URL
	t.Cleanup(func() { selfupdate.Releases = old })
}

func TestRunUpdateArchiveEndToEnd(t *testing.T) {
	withVersion(t, "v0.9.0")
	fakeReleaseAPI(t, "v0.10.0")
	fakeReleaseServer(t, "v0.10.0", false)
	dir := t.TempDir()
	for _, p := range selfupdate.Programs {
		os.WriteFile(filepath.Join(dir, p), []byte("old "+p), 0o755)
	}
	h := newUpdateHarness(t, selfupdate.Install{Method: selfupdate.MethodArchive, Dir: dir, Exe: filepath.Join(dir, "rux")}, "")
	// A running authority: rux update says to restart it, and --restart does.
	os.WriteFile(authorityPath(h.home, "pid"), []byte(fmt.Sprint(os.Getpid())), 0o600)
	if code := runUpdate([]string{"--yes"}, h.io); code != 0 {
		t.Fatalf("exit %d:\n%s", code, h.out)
	}
	for _, p := range selfupdate.Programs {
		if b, _ := os.ReadFile(filepath.Join(dir, p)); string(b) != "new "+p+" v0.10.0" {
			t.Errorf("%s: %q", p, b)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, p+".old")); string(b) != "old "+p {
			t.Errorf("%s.old: %q", p, b)
		}
	}
	out := h.out.String()
	if !strings.Contains(out, "Updated to v0.10.0") || !strings.Contains(out, "rux authority stop && rux authority start") || len(h.restarts) != 0 {
		t.Errorf("output:\n%s", out)
	}
	h.out.Reset()
	if code := runUpdate([]string{"--yes", "--restart", "--version", "0.10.0"}, h.io); code != 0 || len(h.restarts) != 1 || h.restarts[0] != filepath.Join(dir, "rux") {
		t.Errorf("--restart: exit %d, restarts %v\n%s", code, h.restarts, h.out)
	}
}

func TestRunUpdateArchiveChecksumMismatch(t *testing.T) {
	withVersion(t, "v0.9.0")
	fakeReleaseAPI(t, "v0.10.0")
	fakeReleaseServer(t, "v0.10.0", true)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "rux"), []byte("old rux"), 0o755)
	h := newUpdateHarness(t, selfupdate.Install{Method: selfupdate.MethodArchive, Dir: dir}, "")
	code := runUpdate([]string{"--yes"}, h.io)
	if b, _ := os.ReadFile(filepath.Join(dir, "rux")); code != 1 || string(b) != "old rux" || !strings.Contains(h.out.String(), "SHA-256") || !strings.Contains(h.out.String(), "Nothing was changed") {
		t.Errorf("exit %d, rux %q:\n%s", code, b, h.out)
	}
}

func TestRunUpdateArchivePermissionError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	withVersion(t, "v0.9.0")
	fakeReleaseAPI(t, "v0.10.0")
	fakeReleaseServer(t, "v0.10.0", false)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "rux"), []byte("old rux"), 0o755)
	os.Chmod(dir, 0o555)
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	h := newUpdateHarness(t, selfupdate.Install{Method: selfupdate.MethodArchive, Dir: dir}, "")
	if code := runUpdate([]string{"--yes"}, h.io); code != 1 || !strings.Contains(h.out.String(), "can't write to "+dir) || !strings.Contains(h.out.String(), "sudo rux update") {
		t.Errorf("exit %d:\n%s", code, h.out)
	}
}

func TestRunUpdateUpToDate(t *testing.T) {
	withVersion(t, "v0.10.0")
	fakeReleaseAPI(t, "v0.10.0")
	h := newUpdateHarness(t, selfupdate.Install{Method: selfupdate.MethodArchive, Dir: t.TempDir()}, "")
	h.io.install = func(string, string, []string, func(string)) (selfupdate.ArchiveResult, error) {
		return selfupdate.ArchiveResult{}, errors.New("must not install")
	}
	if code := runUpdate(nil, h.io); code != 0 || !strings.Contains(h.out.String(), "rux v0.10.0 is the latest release") {
		t.Errorf("exit %d: %s", code, h.out)
	}
}
