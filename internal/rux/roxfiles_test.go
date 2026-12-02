package rux

import (
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rox"
)

func roxFilesGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// originRepo is a repository named origin with files committed on main, and a commit on
// other without them, standing in for a project's remote.
func originRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git missing")
	}
	dir := filepath.Join(t.TempDir(), "origin")
	os.MkdirAll(dir, 0o755)
	roxFilesGit(t, dir, "init", "--quiet", "-b", "main")
	roxFilesGit(t, dir, "config", "uploadpack.allowFilter", "true")
	os.WriteFile(filepath.Join(dir, "README"), []byte("hi\n"), 0o644)
	roxFilesGit(t, dir, "add", ".")
	roxFilesGit(t, dir, "commit", "--quiet", "-m", "base")
	roxFilesGit(t, dir, "branch", "other")
	for name, text := range files {
		os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
	}
	roxFilesGit(t, dir, "add", ".")
	roxFilesGit(t, dir, "commit", "--quiet", "--allow-empty", "-m", "rox files")
	return dir
}

// fakeRoxUp is a rox that logs each call's arguments and prints what rox up would. fail makes
// rox up end the way rox does when .rox.sh fails.
func fakeRoxUp(t *testing.T, s *server, fail bool) (log string) {
	t.Helper()
	dir := dataTempDir(t) // the fake rox may still be logging as the test ends
	log = filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$@\" >> " + log + "\n" +
		"case \"$1\" in\n" +
		"up|add)\n  echo 'Starting " + fakeGuest + "'\n"
	if fail {
		script += "  echo 'Running .rox.sh in " + fakeGuest + "'\n  echo 'npm ERR! missing script: setup'\n" +
			"  echo '✗ rox: .rox.sh failed in " + fakeGuest + "' >&2\n  exit 1 ;;\n"
	} else {
		script += "  echo 'Started " + fakeGuest + "'\n  exit 0 ;;\n"
	}
	script += "inspect) echo '{\"phase\":\"ready\",\"backend\":\"container\",\"engine\":\"docker\"}' ;;\nesac\nexit 0\n"
	bin := filepath.Join(dir, "rox")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s.roxBin, s.advertise, s.memory = bin, "127.0.0.1:1", "4G"
	return log
}

// provisionFor starts the thread's guest for repo and branch, and returns rox up's arguments
// once rox has run. provisionRox goes on to wait for the runner, so it runs in the background.
func provisionFor(t *testing.T, s *server, th *thread, log, repo, branch string, mut func(*threadMeta)) string {
	t.Helper()
	th.mu.Lock()
	th.meta.Repo, th.meta.Branch, th.meta.Guest, th.meta.Status = repo, branch, "", "provisioning"
	if mut != nil {
		mut(&th.meta)
	}
	th.mu.Unlock()
	go s.provisionRox(th)
	waitFor(t, "rox up", func() bool {
		st := th.view().Status
		// rux starts the runner with rox exec once rox up is done.
		return countCalls(log, "up") == 1 && (st == "failed" || st == "starting" && countCalls(log, "exec") == 1)
	})
	return readLog(log)
}

func threadLog(th *thread) string {
	b, _ := os.ReadFile(filepath.Join(th.dir, "events.jsonl"))
	return string(b)
}

func TestRepoWithNoRoxFilesStartsAsBefore(t *testing.T) {
	origin := originRepo(t, nil)
	s, th, _ := testServer(t)
	log := fakeRoxUp(t, s, false)
	up := provisionFor(t, s, th, log, "file://"+origin, "main", nil)
	if !strings.Contains(up, "up container --no-project --no-git-agent") || strings.Contains(up, "--clone-here") {
		t.Errorf("rox up %s", up)
	}
	if !strings.Contains(up, "--memory 4G") || !strings.Contains(up, `--repo '\''file://`+origin+`'\'' --branch '\''main'\''`) {
		t.Errorf("the runner should clone, with rux's default memory: %s", up)
	}
	if m := th.view(); m.Checkout != "" {
		t.Errorf("checkout = %q", m.Checkout)
	}
	if l := threadLog(th); strings.Contains(l, "found .rox") || strings.Contains(l, "couldn't read") {
		t.Errorf("log %s", l)
	}
}

func TestRepoWithRoxJSONLetsRoxSetUpTheGuest(t *testing.T) {
	origin := originRepo(t, map[string]string{".rox.json": `{"container": {"memory": "6G", "cpus": 3}, "agents": {"codex": true}}`})
	s, th, _ := testServer(t)
	log := fakeRoxUp(t, s, false)
	up := provisionFor(t, s, th, log, "file://"+origin, "main", nil)
	if !strings.Contains(up, "up container --project origin --repo file://"+origin+" --clone-here --hook-output --branch main --no-git-agent --agents claude") {
		t.Errorf("rox up %s", up)
	}
	// .rox.json sets memory and cpus, and rux has no setting of the thread's to put over them.
	if strings.Contains(up, "--memory") || strings.Contains(up, "--cpus") {
		t.Errorf(".rox.json's memory should beat rux's default: %s", up)
	}
	if !strings.Contains(up, `--dir "$HOME/origin"`) || strings.Contains(up, `--repo '\''file://`) {
		t.Errorf("the runner should work in rox's checkout: %s", up)
	}
	if m := th.view(); m.Checkout != "$HOME/origin" {
		t.Errorf("checkout = %q", m.Checkout)
	}
	if !strings.Contains(threadLog(th), "found .rox.json on main, so rox sets the guest up from them") {
		t.Errorf("log %s", threadLog(th))
	}
	// A restarted runner (wake, upgrade) works in the same checkout.
	m := th.view()
	if cmd := s.runnerCommand(&m, "container"); !strings.Contains(cmd, `--dir "$HOME/origin"`) {
		t.Errorf("runner %s", cmd)
	}
}

func TestThreadSettingsBeatRoxJSON(t *testing.T) {
	origin := originRepo(t, map[string]string{".rox.json": `{"container": {"memory": "6G", "cpus": 3}}`})
	s, th, _ := testServer(t)
	log := fakeRoxUp(t, s, false)
	up := provisionFor(t, s, th, log, "file://"+origin, "main", func(m *threadMeta) {
		m.CPUs, m.Memory, m.Runtime, m.GuestEngine = 2, "8G", "container", "podman"
	})
	for _, want := range []string{"up container ", "--cpus 2", "--memory 8G", "--engine podman"} {
		if !strings.Contains(up, want) {
			t.Errorf("want %s in %s", want, up)
		}
	}
}

func TestRepoWithRoxSHRunsTheHook(t *testing.T) {
	origin := originRepo(t, map[string]string{".rox.sh": "#!/bin/sh\nnpm ci\n"})
	s, th, _ := testServer(t)
	log := fakeRoxUp(t, s, false)
	up := provisionFor(t, s, th, log, "file://"+origin, "", nil)
	// No branch: rox finds the default one, as the runner's clone would.
	if !strings.Contains(up, "--project origin --repo file://"+origin+" --clone-here --hook-output --no-git-agent") || strings.Contains(up, "--branch") {
		t.Errorf("rox up %s", up)
	}
	// .rox.json doesn't set memory, so rux's default still applies.
	if !strings.Contains(up, "--memory 4G") {
		t.Errorf("rox up %s", up)
	}
	if !strings.Contains(threadLog(th), "found .rox.sh on the default branch") {
		t.Errorf("log %s", threadLog(th))
	}
}

func TestRepoWithBothRoxFiles(t *testing.T) {
	origin := originRepo(t, map[string]string{".rox.sh": "true\n", ".rox.json": `{"container": {"image": "ghcr.io/o/i"}}`})
	s, th, _ := testServer(t)
	log := fakeRoxUp(t, s, false)
	up := provisionFor(t, s, th, log, "file://"+origin, "main", nil)
	if !strings.Contains(up, "--clone-here --hook-output") || !strings.Contains(threadLog(th), "found .rox.json and .rox.sh on main") {
		t.Errorf("rox up %s\nlog %s", up, threadLog(th))
	}
	// The branch without them starts as before.
	s2, th2, _ := testServer(t)
	log2 := fakeRoxUp(t, s2, false)
	if up := provisionFor(t, s2, th2, log2, "file://"+origin, "other", nil); !strings.Contains(up, "--no-project") {
		t.Errorf("other branch: %s", up)
	}
}

func TestFailingRoxSHFailsTheThread(t *testing.T) {
	origin := originRepo(t, map[string]string{".rox.sh": "exit 1\n"})
	s, th, _ := testServer(t)
	log := fakeRoxUp(t, s, true)
	provisionFor(t, s, th, log, "file://"+origin, "main", nil)
	waitStatus(t, th, "failed")
	l := threadLog(th)
	if !strings.Contains(l, "rox up failed: the project's .rox.sh failed on main, so the guest isn't set up; its output is in the setup log above") {
		t.Errorf("log %s", l)
	}
	if !strings.Contains(l, "npm ERR! missing script: setup") {
		t.Errorf("the hook's output should be in the setup log: %s", l)
	}
}

// privateRemote serves origin over smart HTTP, only to requests with token as the password,
// like a private GitHub repository.
func privateRemote(t *testing.T, origin, token string) string {
	t.Helper()
	backend := filepath.Join(strings.TrimSpace(func() string { out, _ := exec.Command("git", "--exec-path").Output(); return string(out) }()), "git-http-backend")
	if _, err := os.Stat(backend); err != nil {
		t.Skip("no git-http-backend")
	}
	cgiHandler := &cgi.Handler{Path: backend, Env: []string{"GIT_PROJECT_ROOT=" + filepath.Dir(origin), "GIT_HTTP_EXPORT_ALL=1",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=uploadpack.allowFilter", "GIT_CONFIG_VALUE_0=true"}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); !ok || user != "x-access-token" || pass != token {
			w.Header().Set("WWW-Authenticate", `Basic realm="GitHub"`)
			http.Error(w, "Repository not found.", 401)
			return
		}
		cgiHandler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	old := githubGitURL
	githubGitURL = srv.URL
	t.Cleanup(func() { githubGitURL = old })
	return srv.URL + "/origin"
}

func TestPrivateRepoReadsWithTheGitHubToken(t *testing.T) {
	origin := originRepo(t, map[string]string{".rox.sh": "true\n"})
	const token = "ghs_secret123"
	repo := privateRemote(t, origin, token)

	// Without the token the files can't be read, and the thread starts as it always did.
	s, th, _ := testServer(t)
	log := fakeRoxUp(t, s, false)
	if up := provisionFor(t, s, th, log, repo, "main", nil); !strings.Contains(up, "--no-project") {
		t.Errorf("rox up %s", up)
	}
	if !strings.Contains(threadLog(th), "couldn't read main for .rox.json and .rox.sh") {
		t.Errorf("log %s", threadLog(th))
	}

	s, th, _ = testServer(t)
	s.gh = &github{token: token, tokenAt: time.Now(), ident: &ghIdent{Login: "u"}, identTok: token}
	log = fakeRoxUp(t, s, false)
	up := provisionFor(t, s, th, log, repo, "main", nil)
	if !strings.Contains(up, "--clone-here") || !strings.Contains(threadLog(th), "found .rox.sh on main") {
		t.Errorf("rox up %s\nlog %s", up, threadLog(th))
	}
	// The token goes to git in its environment, never to rox or the thread's log.
	if strings.Contains(up, token) || strings.Contains(threadLog(th), token) {
		t.Error("the token leaked")
	}
}

func TestReadRoxFiles(t *testing.T) {
	origin := originRepo(t, map[string]string{".rox.json": `{"linux": {"memory": "2G"}}`, "big": strings.Repeat("x", 1<<20)})
	f, err := readRoxFiles("file://"+origin, "main", "")
	if err != nil || f.Hook || f.Config == nil {
		t.Fatalf("%+v %v", f, err)
	}
	if v, ok := f.setting("linux", "memory"); !ok || v != "2G" {
		t.Errorf("linux.memory = %v", v)
	}
	if _, err := readRoxFiles("file://"+origin, "no-such-branch", ""); err == nil {
		t.Error("a missing branch should be an error")
	}
	// A .rox.json that doesn't parse still counts, so rox up reports it.
	origin = originRepo(t, map[string]string{".rox.json": `{nope`})
	if f, err := readRoxFiles("file://"+origin, "main", ""); err != nil || f.Config == nil {
		t.Errorf("%+v %v", f, err)
	}
}

func TestSharedGuestAddsTheProjectWithRox(t *testing.T) {
	origin := originRepo(t, map[string]string{".rox.sh": "true\n"})
	s, th, _ := testServer(t)
	log := fakeRoxUp(t, s, false)
	th.mu.Lock()
	th.meta.Repo, th.meta.Branch, th.meta.SharedGuest, th.meta.Status = "file://"+origin, "main", true, "provisioning"
	th.mu.Unlock()
	go s.provisionRox(th)
	waitFor(t, "runner start", func() bool { return strings.Contains(readLog(log), "nohup") })
	calls := readLog(log)
	if !strings.Contains(calls, "add "+th.view().Guest+" --project rux-t1 --repo file://"+origin+" --clone-here --hook-output --no-git-agent --no-agents --branch main") {
		t.Errorf("calls %s", calls)
	}
	if !strings.Contains(calls, `--dir "$HOME/rux-t1"`) || strings.Contains(calls, "work/rux-t1") {
		t.Errorf("the runner should work in rox's checkout: %s", calls)
	}
}

func TestRoxProjectIDMatchesRox(t *testing.T) {
	for _, name := range []string{"r-x", "My_Repo", "a__b", "--x--", strings.Repeat("abc-", 20), "Ünïcode"} {
		g := &rox.Guest{}
		if want := g.AddProject(name, "", "").ID; roxProjectID(name) != want {
			t.Errorf("roxProjectID(%q) = %q, rox says %q", name, roxProjectID(name), want)
		}
	}
}

func TestLocalRoxJSONMemoryBeatsTheDefault(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".rox.json"), []byte(`{"container": {"memory": "6G"}}`), 0o644)
	s, th, _ := testServer(t)
	log := fakeRoxUp(t, s, false)
	up := provisionFor(t, s, th, log, "", "", func(m *threadMeta) { m.LocalDir = dir })
	if !strings.Contains(up, "up container --local --no-git-agent") || strings.Contains(up, "--memory") || strings.Contains(up, "--clone-here") {
		t.Errorf("rox up %s", up)
	}
	if _, ok := readLocalRoxFiles(dir).setting("container", "memory"); !ok {
		t.Error("memory not read")
	}
	if f := readLocalRoxFiles(t.TempDir()); f.found() {
		t.Errorf("%+v", f)
	}
}
