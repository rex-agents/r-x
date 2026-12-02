package rox

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/sys"
)

// localGuest is a sys.Fake that runs a guest's SSH commands on this machine with HOME set to
// home, and everything else for real: a guest without a container.
func localGuest(t *testing.T, home string) *sys.Fake {
	t.Helper()
	fake := sys.NewFake()
	fake.Handle = func(c sys.Call) sys.Result {
		argv, env := c.Argv, c.Env
		if argv[0] == "ssh" {
			argv = []string{"bash", "-c", argv[len(argv)-1]}
			env = map[string]string{"HOME": home}
		}
		if argv[0] == "git" && env["GIT_ALLOW_PROTOCOL"] != "" {
			env = map[string]string{}
			for k, v := range c.Env {
				env[k] = v
			}
			env["GIT_ALLOW_PROTOCOL"] = "file" // production keeps ssh:https
		}
		if argv[0] == "rix" {
			return sys.Result{Code: 1, Stderr: "no rix here"}
		}
		res, err := sys.Real{}.Run(sys.Cmd{Argv: argv, Input: c.Stdin, Env: env})
		if err != nil {
			t.Fatalf("%v: %v", argv, err)
		}
		return res
	}
	return fake
}

func TestCloneHereSeedsCheckoutWithoutTheGuestFetching(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git missing")
	}
	isolate(t)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	origin := filepath.Join(t.TempDir(), "origin")
	os.MkdirAll(origin, 0o755)
	fixtureGit(t, origin, "init", "--quiet", "-b", "main")
	os.WriteFile(filepath.Join(origin, ProjectConfig), []byte(`{"container":{"memory":"6G"}}`), 0o644)
	os.WriteFile(filepath.Join(origin, ".rox.sh"), []byte("echo hi\n"), 0o644)
	fixtureGit(t, origin, "add", ".")
	fixtureGit(t, origin, "commit", "--quiet", "-m", "one")
	src := &Source{Name: "p", URL: "file://" + origin, Branch: "main"}

	home := t.TempDir()
	g := NewGuest("rv-p-000000000000", "container", "img", "workspace", "docker")
	g.GuestSocket = filepath.Join(home, ".rox", g.Name, "r.sock")
	os.MkdirAll(filepath.Dir(g.GuestSocket), 0o700)
	fake := localGuest(t, home)
	defer fake.Install()()

	b, err := readBranch(src, nil, true)
	if err != nil || b == nil || b.Hook == "" || b.Settings["container"] == nil {
		t.Fatalf("readBranch = %+v, %v", b, err)
	}
	workspace := filepath.Join(home, "p")
	// The guest can't reach the remote: only this machine's mirror has the branch.
	os.Rename(origin, origin+".away")
	if err := seedCheckout(g, workspace, src, b); err != nil {
		t.Fatal(err)
	}
	os.Rename(origin+".away", origin)
	if got := fixtureGit(t, workspace, "rev-parse", "HEAD"); got != b.Commit {
		t.Fatalf("HEAD = %s, want %s", got, b.Commit)
	}
	if got := fixtureGit(t, workspace, "remote", "get-url", "origin"); got != src.URL {
		t.Errorf("origin = %s", got)
	}
	if got := fixtureGit(t, workspace, "rev-parse", "--abbrev-ref", "main@{upstream}"); got != "origin/main" {
		t.Errorf("upstream = %s", got)
	}
	if _, err := os.Stat(filepath.Join(workspace, ".rox.sh")); err != nil {
		t.Error(".rox.sh not checked out")
	}
	if len(fake.Ran("ssh", "clone")) != 0 {
		t.Error("guest ran the clone stage")
	}

	// Like a project image's checkout: a later launch sends only the new commits and keeps prepared files.
	os.WriteFile(filepath.Join(workspace, "node_modules"), []byte("prepared"), 0o644)
	os.WriteFile(filepath.Join(origin, "two"), []byte("2"), 0o644)
	fixtureGit(t, origin, "add", ".")
	fixtureGit(t, origin, "commit", "--quiet", "-m", "two")
	if b, err = readBranch(src, nil, true); err != nil {
		t.Fatal(err)
	}
	before := len(fake.Ran("bundle", "create"))
	if err := seedCheckout(g, workspace, src, b); err != nil {
		t.Fatal(err)
	}
	bundles := fake.Ran("bundle", "create")
	if len(bundles) != before+1 || !strings.Contains(bundles[len(bundles)-1].Stdin, "^") {
		t.Errorf("second bundle should exclude what the guest has: %+v", bundles)
	}
	if got := fixtureGit(t, workspace, "rev-parse", "HEAD"); got != b.Commit {
		t.Errorf("HEAD = %s, want %s", got, b.Commit)
	}
	if _, err := os.Stat(filepath.Join(workspace, "node_modules")); err != nil {
		t.Error("prepared file was lost")
	}
	// Nothing new: no bundle at all.
	before = len(fake.Ran("bundle", "create"))
	if err := seedCheckout(g, workspace, src, b); err != nil {
		t.Fatal(err)
	}
	if len(fake.Ran("bundle", "create")) != before {
		t.Error("bundled although the guest has the commit")
	}
}

func TestCloneHereFetchFailureIsAnError(t *testing.T) {
	isolate(t)
	fake := sys.NewFake()
	fake.Handle = func(c sys.Call) sys.Result {
		if strings.Contains(c.Line(), " fetch ") {
			return sys.Result{Code: 128, Stderr: "fatal: repository not found"}
		}
		return sys.Result{}
	}
	defer fake.Install()()
	src := &Source{Name: "p", URL: "https://example.com/p.git", Branch: "main"}
	if b, err := readBranch(src, nil, false); b != nil || err != nil {
		t.Fatalf("without --clone-here a failed read falls back: %v %v", b, err)
	}
	_, err := readBranch(src, nil, true)
	if err == nil || !strings.Contains(err.Error(), "--clone-here") || !strings.Contains(err.Error(), "repository not found") {
		t.Fatalf("err = %v", err)
	}
}

func TestCloneHereFetchesGitHubWithRixToken(t *testing.T) {
	isolate(t)
	fake := sys.NewFake()
	fake.Handle = func(c sys.Call) sys.Result {
		if c.Argv[0] == "rix" {
			return sys.Result{Stdout: `{"username":"x-access-token","password":"tok-123"}`}
		}
		if strings.Contains(c.Line(), " fetch ") {
			return sys.Result{Code: 1, Stderr: "stop here"}
		}
		return sys.Result{}
	}
	defer fake.Install()()
	src := &Source{Name: "p", URL: "https://github.com/o/private.git", Branch: "main"}
	readBranch(src, nil, true)
	fetches := fake.Ran("git", "fetch")
	if len(fetches) != 1 {
		t.Fatalf("calls %+v", fake.Calls)
	}
	f := fetches[0]
	if f.Env["ROX_GITHUB_TOKEN"] != "tok-123" || strings.Contains(f.Line(), "tok-123") {
		t.Errorf("token should be in the environment only: %v %v", f.Argv, f.Env)
	}
	if !strings.Contains(f.Line(), "credential.helper= -c credential.https://github.com.helper=!f()") {
		t.Errorf("fetch %s", f.Line())
	}
	// Without --clone-here rox doesn't ask rix for a token.
	fake.Calls = nil
	readBranch(src, nil, false)
	if len(fake.Ran("rix")) != 0 {
		t.Error("asked rix without --clone-here")
	}
}

func TestGitTokenHelperAnswersGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git missing")
	}
	cmd := exec.Command("git", "-c", "credential.helper=", "-c", "credential.https://github.com.helper="+gitTokenHelper, "credential", "fill")
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_TERMINAL_PROMPT=0", "ROX_GITHUB_TOKEN=tok-9")
	cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\npath=o/r.git\n\n")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "username=x-access-token\npassword=tok-9") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestCloneHereNeedsAFetchableProject(t *testing.T) {
	o := &UpOptions{CloneHere: true}
	if err := checkCloneHere(o, nil, ""); err == nil {
		t.Error("no project")
	}
	if err := checkCloneHere(o, &Source{}, "/co"); err == nil {
		t.Error("with --local")
	}
	if err := checkCloneHere(o, &Source{}, ""); err != nil {
		t.Error(err)
	}
}
