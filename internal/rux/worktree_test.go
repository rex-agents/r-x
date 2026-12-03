package rux

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// gitIn runs git in dir for a test, failing it on an error.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// gitEnvForTests gives git an identity and keeps the machine's config out.
func gitEnvForTests(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "0")
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(k, "Test")
	}
	for _, k := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "test@example.com")
	}
}

// shopRepo is a checkout (main, one commit, a.txt) with a bare origin, under a real path (macOS's
// temp folder is behind a symlink, and git reports real paths).
func shopRepo(t *testing.T) (repo, origin string) {
	t.Helper()
	gitEnvForTests(t)
	root, err := filepath.EvalSymlinks(dataTempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	repo, origin = filepath.Join(root, "shop"), filepath.Join(root, "origin.git")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "init", "-q", "-b", "main", repo)
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644)
	gitIn(t, repo, "add", "a.txt")
	gitIn(t, repo, "commit", "-q", "-m", "first")
	gitIn(t, repo, "remote", "add", "origin", origin)
	gitIn(t, repo, "push", "-q", "-u", "origin", "main")
	return repo, origin
}

// fakeRoxShared is a rox that logs its calls, says every guest is ready, and runs nothing in them;
// a guest has no codex until something is installed over rox exec --stdin (whose input it keeps).
func fakeRoxShared(t *testing.T, s *server) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$@\" >> " + log + "\ncase \"$1\" in\ninspect) echo '{\"phase\":\"ready\",\"backend\":\"container\",\"engine\":\"docker\"}';;\n" +
		"exec) case \"$*\" in *\"command -v 'codex'\"*|*\"command -v codex\"*) [ -f " + filepath.Join(dir, "stdin") + " ] || exit 1;; *--stdin*) cat >> " + filepath.Join(dir, "stdin") + ";; esac;;\nesac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "rox"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s.roxBin, s.advertise, s.memory = filepath.Join(dir, "rox"), "127.0.0.1:1", "4G"
	return log
}

// unquoted undoes a quote inside a quoted script: '\” is '.
func unquoted(s string) string { return strings.ReplaceAll(s, `'\''`, `'`) }

// fakeRunnerBin stands in for the rux binary the local backend starts runners with: it logs their
// arguments.
func fakeRunnerBin(t *testing.T, s *server) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "runners")
	os.WriteFile(filepath.Join(dir, "rux"), []byte("#!/bin/sh\necho \"$@\" >> "+log+"\n"), 0o755)
	s.selfBin = filepath.Join(dir, "rux")
	return log
}

// A task's agents share its guest by default. workspace says how: worktree (the default: its own
// worktree and branch, task/<branch>/<name>), shared (the task's checkout itself), none (an empty
// folder beside it) or own-guest. access read is the only thing that makes an agent read-only:
// its role is a label, so a "reviewer" writes unless asked otherwise. Memory is advisory: past the
// guest's, start_thread warns and still shares.
func TestWorkspaceModes(t *testing.T) {
	s := dirServer(t)
	log := fakeRoxShared(t, s)
	t.Cleanup(func() { settle(t, s) })
	repo := "https://github.com/o/r.git"
	pid := projectIDFor(repo)
	s.projects[pid] = &project{ID: pid, Name: "shop", Repo: repo}
	const guest = "rv-shop-0123456789ab"
	task := taskThread(t, s, threadMeta{ID: "T", Token: "T-tok", Status: "running", Title: "fix rounding", Project: pid, Repo: repo, PromptSent: true,
		Guest: guest, WorkDir: "/home/u/work/shop", Branch: "main"})
	start := func(args string) (string, error) {
		out, err := s.callManagerTool(task, "start_thread", json.RawMessage(args))
		if err != nil {
			return "", err
		}
		return toolTextOf(t, out, nil), nil
	}
	runnerOf := func(id string) string {
		t.Helper()
		waitFor(t, id+"'s runner", func() bool { return strings.Contains(readLog(log), "--thread "+id) })
		for _, l := range strings.Split(unquoted(readLog(log)), "\n") {
			if strings.Contains(l, "--thread "+id) || strings.Contains(l, "'--thread' '"+id+"'") {
				return l
			}
		}
		return unquoted(readLog(log))
	}

	// worktree (the default), write.
	out, err := start(`{"prompt":"implement it","name":"impl-a","role":"implementer"}`)
	if err != nil || !strings.Contains(out, "in your guest, in the worktree /home/u/work/shop/.rux/wt/impl-a on branch task/main/impl-a") || strings.Contains(out, "Note:") {
		t.Fatalf("worktree: %v %s", err, out)
	}
	a := s.agentOfTask(task, "impl-a").view()
	if a.Placement != "shared" || a.Workspace != "worktree" || !a.SharedGuest || a.Guest != guest || a.Worktree != "/home/u/work/shop/.rux/wt/impl-a" || a.WorktreeOf != "/home/u/work/shop" ||
		a.WorktreeBase != "main" || a.Branch != "task/main/impl-a" || a.ReadOnly || a.Memory != "" {
		t.Errorf("impl-a: %+v", a)
	}
	// Its runner starts in the task's guest, in its worktree; no rox up, no rox add, no clone.
	if l := runnerOf(a.ID); !strings.Contains(l, "'--dir' '/home/u/work/shop/.rux/wt/impl-a' '--worktree-of' '/home/u/work/shop' '--worktree-base' 'main' '--branch' 'task/main/impl-a'") {
		t.Errorf("impl-a's runner: %s", l)
	}
	if calls := readLog(log); strings.Contains("\n"+calls, "\nup ") || strings.Contains(calls, "add "+guest) || strings.Contains(calls, "rux-"+a.ID) {
		t.Errorf("rox calls:\n%s", calls)
	}

	// A role named "reviewer" is a label: without access read it writes, on a branch of its own.
	if _, err := start(`{"prompt":"review and fix","name":"critic","role":"reviewer"}`); err != nil {
		t.Fatal(err)
	}
	if c := s.agentOfTask(task, "critic").view(); c.ReadOnly || c.Branch != "task/main/critic" || c.Workspace != "worktree" {
		t.Errorf("a writer named reviewer: %+v", c)
	}
	// access read: a detached worktree, read-only.
	out, err = start(`{"prompt":"look","name":"reader","role":"implementer","access":"read"}`)
	if err != nil || !strings.Contains(out, "in a detached worktree /home/u/work/shop/.rux/wt/reader of main, with read access") {
		t.Fatalf("read: %v %s", err, out)
	}
	r := s.agentOfTask(task, "reader").view()
	if !r.ReadOnly || r.Branch != "" || r.Workspace != "worktree" {
		t.Errorf("reader: %+v", r)
	}
	if l := runnerOf(r.ID); !strings.Contains(l, "'--dir' '/home/u/work/shop/.rux/wt/reader' '--worktree-of' '/home/u/work/shop' '--worktree-base' 'main' '--read-only'") {
		t.Errorf("reader's runner: %s", l)
	}

	// shared: the task's checkout itself, which the runner leaves alone.
	out, err = start(`{"prompt":"run the app","name":"runner-1","workspace":"shared"}`)
	if err != nil || !strings.Contains(out, "working in your checkout /home/u/work/shop itself (on main)") {
		t.Fatalf("shared: %v %s", err, out)
	}
	sh := s.agentOfTask(task, "runner-1").view()
	if sh.Workspace != "shared" || sh.Worktree != "/home/u/work/shop" || sh.Branch != "main" || sh.WorktreeOf != "" && sh.WorktreeOf != "/home/u/work/shop" {
		t.Errorf("shared: %+v", sh)
	}
	if l := runnerOf(sh.ID); !strings.Contains(l, "'--dir' '/home/u/work/shop' '--shared-dir'") || strings.Contains(l, "--worktree-of") || strings.Contains(l, "'--branch'") {
		t.Errorf("shared runner: %s", l)
	}

	// none: an empty folder beside the checkout. The guest's 4 GiB is passed now (0.5 + 1 + 1 + 0.5
	// + 1 + 0.5 = 4.5 GiB): a warning, and it still shares.
	out, err = start(`{"prompt":"research it","name":"scout","workspace":"none"}`)
	if err != nil || !strings.Contains(out, "in an empty folder /home/u/work/rux-T-scout (no checkout)") ||
		!strings.Contains(out, "Note: the task's guest has 4 GiB of memory and its agents may need about 4.5 GiB") {
		t.Fatalf("none: %v %s", err, out)
	}
	n := s.agentOfTask(task, "scout").view()
	if n.Workspace != "none" || n.Placement != "shared" || n.Branch != "" || n.ReadOnly || n.Worktree != "/home/u/work/rux-T-scout" {
		t.Errorf("none: %+v", n)
	}
	if l := runnerOf(n.ID); !strings.Contains(l, "'--dir' '/home/u/work/rux-T-scout'") || strings.Contains(l, "--worktree-of") || strings.Contains(l, "--shared-dir") {
		t.Errorf("none runner: %s", l)
	}

	// The roster: what each agent is, and the guest they share, with the warning.
	ro := s.rosterOf(task)
	if g := ro.Guest; g == nil || g.Name != guest || g.Writers != 3 || g.Readers != 2 || g.Need != 9<<29 || g.Memory != 4<<30 || !strings.Contains(g.Warning, "may need about 4.5 GiB") {
		t.Errorf("roster guest: %+v", ro.Guest)
	}
	want := map[string]string{"impl-a": "worktree write", "critic": "worktree write", "reader": "worktree read", "runner-1": "shared write", "scout": "none write"}
	for _, ag := range ro.Agents {
		if got := ag.Workspace + " " + ag.Access; got != want[ag.Name] {
			t.Errorf("%s in the roster: %s, want %s", ag.Name, got, want[ag.Name])
		}
		if ag.Name == "impl-a" && (ag.Worktree != a.Worktree || ag.Base != "main" || ag.WorkBranch != "task/main/impl-a") {
			t.Errorf("impl-a's roster entry: %+v", ag)
		}
	}
	// The monitor's guests: the task owns it, its agents share it.
	s.guestLister = func() []roxGuest { return []roxGuest{{Name: guest, Phase: "running", Backend: "container"}} }
	s.guestStats = func() []containerStat { return nil }
	if gs := s.localGuests(); len(gs) != 1 || gs[0].Thread != "T" || len(gs[0].Agents) != 5 {
		t.Errorf("guest info: %+v", gs)
	}

	// own-guest on request; the placement of earlier builds still works (own = own-guest).
	for _, args := range []string{`{"prompt":"x","name":"solo","workspace":"own-guest"}`, `{"prompt":"x","name":"solo2","placement":"own"}`} {
		out, err = start(args)
		if err != nil || strings.Contains(out, "worktree") {
			t.Errorf("%s: %v %s", args, err, out)
		}
	}
	for _, name := range []string{"solo", "solo2"} {
		if v := s.agentOfTask(task, name).view(); v.Placement != "own" || v.Workspace != "own-guest" || v.Worktree != "" || v.AgentBranch != "rux/T/"+name {
			t.Errorf("%s: %+v", name, v)
		}
	}
	// Bad values.
	for args, want := range map[string]string{
		`{"prompt":"x","workspace":"nearby"}`: `workspace is "worktree"`,
		`{"prompt":"x","placement":"nearby"}`: `workspace is "worktree"`,
		`{"prompt":"x","access":"admin"}`:     `access is "write"`,
		`{"prompt":"x","name":"a..b"}`:        "no \"..\"",
	} {
		if _, err := start(args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}
}

// An agent whose CLI the task's guest lacks still shares it: rux installs the CLI there first, with
// rox's bootstrap over rox exec, then starts its runner.
func TestAgentCLIInstalledOnDemand(t *testing.T) {
	s := dirServer(t)
	log := fakeRoxShared(t, s)
	s.memory = "16G"
	t.Cleanup(func() { settle(t, s) })
	repo := "https://github.com/o/r.git"
	pid := projectIDFor(repo)
	s.projects[pid] = &project{ID: pid, Name: "shop", Repo: repo}
	const guest = "rv-shop-0123456789ab"
	task := taskThread(t, s, threadMeta{ID: "T", Token: "T-tok", Status: "running", Title: "t", Project: pid, Repo: repo, PromptSent: true,
		Guest: guest, WorkDir: "/w/shop", Branch: "main"})
	out := toolText(t)(s.callManagerTool(task, "start_thread", json.RawMessage(`{"prompt":"x","name":"impl-codex","engine":"codex"}`)))
	if !strings.Contains(out, "in your guest, in the worktree /w/shop/.rux/wt/impl-codex") || !strings.Contains(out, "Your guest has no Codex yet: rux installs it there") {
		t.Fatalf("start_thread: %s", out)
	}
	c := s.agentOfTask(task, "impl-codex")
	waitFor(t, "its runner", func() bool { return strings.Contains(readLog(log), "--thread "+c.meta.ID) })
	calls := readLog(log)
	install := strings.Index(calls, "exec "+guest+" --stdin -- bash -s -- agents codex=latest")
	runner := strings.Index(calls, "--thread "+c.meta.ID)
	if install < 0 || install > runner {
		t.Errorf("no install before the runner:\n%s", calls)
	}
	if st, err := os.ReadFile(filepath.Join(filepath.Dir(log), "stdin")); err != nil || !strings.Contains(string(st), "agents") {
		t.Errorf("the bootstrap wasn't sent: %v %.80q", err, st)
	}
	if v := c.view(); v.Placement != "shared" || v.Workspace != "worktree" {
		t.Errorf("impl-codex: %+v", v)
	}
	waitFor(t, "the install noted", func() bool {
		return hasEventText(c, "installed Codex in "+guest)
	})
}

// hasEventText reports whether t's log has an event whose text contains s.
func hasEventText(t *thread, s string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, l := range t.events {
		if strings.Contains(string(l), s) {
			return true
		}
	}
	return false
}

// What keeps an agent out of the task's guest: a size or runtime of its own, a task whose checkout
// rux doesn't know yet (except workspace none), an asleep guest, a manager's workers. Memory and a
// missing CLI don't.
func TestWorkspaceFallbacks(t *testing.T) {
	s := dirServer(t)
	fakeRoxShared(t, s)
	s.memory = "16G"
	bigHost(t, 16, 64<<30)
	t.Cleanup(func() { settle(t, s) })
	repo := "https://github.com/o/r.git"
	pid := projectIDFor(repo)
	s.projects[pid] = &project{ID: pid, Name: "shop", Repo: repo}
	task := taskThread(t, s, threadMeta{ID: "T", Token: "T-tok", Status: "running", Title: "t", Project: pid, Repo: repo, PromptSent: true,
		Guest: "rv-shop-0123456789ab", WorkDir: "/w/shop", Branch: "main"})
	for args, want := range map[string]string{
		`{"prompt":"x","memory":"8G"}`:                                "It has a guest of its own, since it asked for a size of its own",
		`{"prompt":"x","runtime":"linux"}`:                            "since it asked for a linux guest",
		`{"prompt":"x","engine":"harness","model":"deepseek/v4-pro"}`: "in your guest",
	} {
		if out := toolText(t)(s.callManagerTool(task, "start_thread", json.RawMessage(args))); !strings.Contains(out, want) {
			t.Errorf("%s: %s, want %q", args, out, want)
		}
	}
	fresh := taskThread(t, s, threadMeta{ID: "U", Token: "U-tok", Status: "running", Title: "u", Project: pid, Repo: repo, PromptSent: true, Guest: "rv-shop-0123456789ac"})
	if out := toolText(t)(s.callManagerTool(fresh, "start_thread", json.RawMessage(`{"prompt":"x"}`))); !strings.Contains(out, "rux doesn't know your checkout's folder and branch yet") {
		t.Errorf("a task without a known checkout: %s", out)
	}
	if out := toolText(t)(s.callManagerTool(fresh, "start_thread", json.RawMessage(`{"prompt":"x","workspace":"none"}`))); !strings.Contains(out, "in an empty folder /tmp/rux-U-") {
		t.Errorf("workspace none without a checkout: %s", out)
	}
	// An explicit mode that can't be is refused, with the reason; the default falls back.
	if _, err := s.callManagerTool(task, "start_thread", json.RawMessage(`{"prompt":"x","memory":"8G","workspace":"shared"}`)); err == nil ||
		!strings.Contains(err.Error(), "workspace shared: it asked for a size of its own") || !strings.Contains(err.Error(), "workspace own-guest") {
		t.Errorf("an explicit shared that can't be: %v", err)
	}
	asleep := taskThread(t, s, threadMeta{ID: "V", Token: "V-tok", Status: "asleep", Title: "v", Project: pid, Repo: repo, PromptSent: true,
		Guest: "rv-shop-0123456789ad", WorkDir: "/w/shop", Branch: "main"})
	if share, note, err := s.planWorkspace(context.Background(), asleep, "", &createReq{Name: "a"}); err != nil || share != nil || !strings.Contains(note, "your guest is asleep") {
		t.Errorf("an asleep task: %+v %q %v", share, note, err)
	}
	// The project's default: own-guest unless asked.
	s.projects[pid].AgentWorkspaceDefault = "own-guest"
	if share, _, err := s.planWorkspace(context.Background(), task, "", &createReq{Name: "b", Project: pid}); err != nil || share != nil {
		t.Errorf("own-guest by the project's default: %+v %v", share, err)
	}
	if share, _, err := s.planWorkspace(context.Background(), task, "worktree", &createReq{Name: "c", Project: pid}); err != nil || share == nil || share.Mode != "worktree" {
		t.Errorf("worktree asked, over the project's default: %+v %v", share, err)
	}
	s.projects[pid].AgentWorkspaceDefault = "shared"
	if share, _, _ := s.planWorkspace(context.Background(), task, "", &createReq{Name: "d", Project: pid}); share == nil || share.Mode != "shared" {
		t.Errorf("shared by the project's default: %+v", share)
	}
	mgr := taskThread(t, s, threadMeta{ID: "M", Token: "M-tok", Status: "running", Kind: "manager", Project: pid, PromptSent: true, Guest: "rv-mgr-0123456789ab", WorkDir: "/w/m", Branch: "main"})
	if _, err := s.callManagerTool(mgr, "start_thread", json.RawMessage(`{"prompt":"x","workspace":"worktree"}`)); err == nil || !strings.Contains(err.Error(), "is for a task's agents") {
		t.Errorf("a manager's shared worker: %v", err)
	}
}

// The runner makes a writer's worktree on its branch (and reuses the branch when it starts again),
// keeps .rux/ out of the task's git status, and reports where it works.
func TestRunnerMakesWorktree(t *testing.T) {
	repo, _ := shopRepo(t)
	newRunner := func(name string, readOnly bool) *runner {
		state := filepath.Join(t.TempDir(), name)
		os.MkdirAll(state, 0o700)
		r := &runner{thread: name, dir: worktreePath(repo, name), worktreeOf: repo, worktreeBase: "main", stateDir: state, readOnly: readOnly,
			ready: make(chan struct{}), allowedTools: defaultAllowedTools, serverURL: "ws://127.0.0.1:1/runner", token: "tok"}
		if !readOnly {
			r.branch = worktreeBranch("main", name)
		}
		if readOnly {
			r.allowedTools = readOnlyTools(r.allowedTools)
		}
		r.logf, _ = os.Create(filepath.Join(state, "log"))
		t.Cleanup(func() { r.logf.Close() })
		r.setupGitEnv()
		return r
	}
	r := newRunner("impl-a", false)
	if !r.prepare() {
		t.Fatalf("prepare failed: %s", r.lines)
	}
	wt := filepath.Join(repo, ".rux", "wt", "impl-a")
	if b := gitIn(t, wt, "symbolic-ref", "--short", "HEAD"); b != "task/main/impl-a" {
		t.Errorf("worktree branch %q", b)
	}
	if st := gitIn(t, repo, "status", "--porcelain"); st != "" {
		t.Errorf("the task's status lists its worktrees: %q", st)
	}
	var checkout struct{ Branch, Dir string }
	for _, l := range r.lines {
		var w wireMsg
		json.Unmarshal(l, &w)
		var e struct{ Type string }
		json.Unmarshal(w.Ev, &e)
		if e.Type == "rux_checkout" {
			json.Unmarshal(w.Ev, &checkout)
		}
	}
	if checkout.Branch != "task/main/impl-a" || checkout.Dir != wt {
		t.Errorf("rux_checkout: %+v", checkout)
	}
	// Work on its branch, then the worktree goes (as when it's removed) and it starts again: same branch.
	os.WriteFile(filepath.Join(wt, "a.txt"), []byte("two\n"), 0o644)
	gitIn(t, wt, "commit", "-q", "-am", "impl-a's change")
	gitIn(t, repo, "worktree", "remove", wt)
	r2 := newRunner("impl-a", false)
	if !r2.prepare() {
		t.Fatalf("prepare again: %s", r2.lines)
	}
	if b, _ := os.ReadFile(filepath.Join(wt, "a.txt")); string(b) != "two\n" {
		t.Errorf("the branch's work after a restart: %q", b)
	}

	// A read-only agent: detached at the task's branch, its files can't be written, it can't push,
	// and Claude Code gets no editing tools.
	ro := newRunner("critic", true)
	if !ro.prepare() {
		t.Fatalf("read-only prepare: %s", ro.lines)
	}
	rwt := filepath.Join(repo, ".rux", "wt", "critic")
	if _, err := exec.Command("git", "-C", rwt, "symbolic-ref", "-q", "HEAD").Output(); err == nil {
		t.Error("the read-only worktree isn't detached")
	}
	if st, _ := os.Stat(filepath.Join(rwt, "a.txt")); st == nil || st.Mode().Perm()&0o222 != 0 {
		t.Errorf("a.txt is writable: %v", st.Mode())
	}
	if os.Getuid() != 0 {
		if err := os.WriteFile(filepath.Join(rwt, "new.txt"), []byte("x"), 0o644); err == nil {
			t.Error("a read-only agent wrote a file")
		}
	}
	if tools := " " + ro.allowedTools + " "; strings.Contains(tools, " Edit ") || strings.Contains(tools, " Write ") || strings.Contains(tools, " NotebookEdit ") || !strings.Contains(tools, " Bash ") {
		t.Errorf("read-only tools: %q", ro.allowedTools)
	}
	push := exec.Command("git", "-C", rwt, "push", "origin", "HEAD:refs/heads/sneaky")
	push.Env = append(os.Environ(), ro.gitEnv...)
	if out, err := push.CombinedOutput(); err == nil || !strings.Contains(string(out), "read-only") {
		t.Errorf("a read-only agent pushed: %v %s", err, out)
	}
}

// sharedLocalTask is a task on the local backend whose checkout is repo, with a project on
// GitHub (o/r, base main).
func sharedLocalTask(t *testing.T, repo string) (*server, *thread) {
	t.Helper()
	s := dirServer(t)
	s.backend, s.memory = "local", "8G"
	fakeRunnerBin(t, s)
	r := "https://github.com/o/r.git"
	pid := projectIDFor(r)
	s.projects[pid] = &project{ID: pid, Name: "shop", Repo: r, Branch: "main"}
	task := taskThread(t, s, threadMeta{ID: "T", Token: "T-tok", Status: "running", Title: "fix rounding", Project: pid, Repo: r, PromptSent: true,
		Backend: "local", WorkDir: repo, Branch: "main"})
	return s, task
}

// sharedAgent adds a shared agent with its worktree (as its runner would have made it), and
// optionally a commit changing a.txt.
func sharedAgent(t *testing.T, s *server, task *thread, id, name, change string, readOnly bool) *thread {
	t.Helper()
	tm := task.view()
	excludeLine(filepath.Join(tm.WorkDir, ".git", "info", "exclude"), "/.rux/") // as the runner does
	m := threadMeta{ID: id, Token: id + "-tok", Status: "idle", Title: name, Project: tm.Project, Parent: tm.ID, Name: name, Role: "implementer", PromptSent: true,
		Backend: "local", Placement: "shared", Worktree: worktreePath(tm.WorkDir, name), WorktreeOf: tm.WorkDir, WorktreeBase: tm.Branch, ReadOnly: readOnly,
		Created: time.Now().Add(time.Duration(len(s.threads)) * time.Millisecond)}
	if readOnly {
		m.Role = "reviewer"
		gitIn(t, tm.WorkDir, "worktree", "add", "-q", "--detach", m.Worktree, tm.Branch)
	} else {
		m.Branch = worktreeBranch(tm.Branch, name)
		gitIn(t, tm.WorkDir, "worktree", "add", "-q", "-b", m.Branch, m.Worktree, tm.Branch)
	}
	if change != "" {
		os.WriteFile(filepath.Join(m.Worktree, "a.txt"), []byte(change), 0o644)
		gitIn(t, m.Worktree, "commit", "-q", "-am", name+"'s change")
	}
	return taskThread(t, s, m)
}

// The local backend starts a shared agent's runner in its worktree; removing the agent removes the
// worktree (committing what it hadn't), keeping its branch; archiving the task ends its agents.
func TestWorktreeCleanup(t *testing.T) {
	repo, _ := shopRepo(t)
	s, task := sharedLocalTask(t, repo)
	runners := filepath.Join(filepath.Dir(s.selfBin), "runners")
	out := toolText(t)(s.callManagerTool(task, "start_thread", json.RawMessage(`{"prompt":"implement it","name":"impl-a"}`)))
	if !strings.Contains(out, "in the worktree "+repo+"/.rux/wt/impl-a") {
		t.Fatalf("start_thread: %s", out)
	}
	a := s.agentOfTask(task, "impl-a")
	waitFor(t, "the runner", func() bool { return strings.Contains(readLog(runners), "--thread "+a.meta.ID) })
	if args := readLog(runners); !strings.Contains(args, "--dir "+repo+"/.rux/wt/impl-a --worktree-of "+repo+" --worktree-base main --branch task/main/impl-a") || strings.Contains(args, "--repo") {
		t.Errorf("the runner's arguments: %s", args)
	}
	// What its runner would have done, and some unfinished work.
	wt := a.view().Worktree
	gitIn(t, repo, "worktree", "add", "-q", "-b", "task/main/impl-a", wt, "main")
	os.WriteFile(filepath.Join(wt, "b.txt"), []byte("draft\n"), 0o644)
	out = toolText(t)(s.callManagerTool(task, "remove_thread", json.RawMessage(`{"thread_id":"impl-a"}`)))
	waitFor(t, "the worktree to go", func() bool { _, err := os.Stat(wt); return os.IsNotExist(err) && a.view().Status == "destroyed" })
	if msg := gitIn(t, repo, "log", "-1", "--format=%s", "task/main/impl-a"); !strings.Contains(msg, "impl-a's uncommitted work") {
		t.Errorf("the branch's last commit: %q", msg)
	}
	if b := gitIn(t, repo, "show", "task/main/impl-a:b.txt"); b != "draft" {
		t.Errorf("b.txt on the branch: %q", b)
	}
	if wts := gitIn(t, repo, "worktree", "list"); strings.Contains(wts, "impl-a") {
		t.Errorf("worktree list: %s", wts)
	}
	// A read-only agent's worktree goes too, write-protected as it is.
	critic := sharedAgent(t, s, task, "C", "critic", "", true)
	(&runner{dir: critic.meta.Worktree, logf: devNull(t)}).lockReadOnly()
	s.archiveThread(critic)
	waitFor(t, "the read-only worktree to go", func() bool { _, err := os.Stat(critic.meta.Worktree); return os.IsNotExist(err) })

	// Archiving the task ends its shared agents and removes their worktrees.
	b := sharedAgent(t, s, task, "B", "impl-b", "bee\n", false)
	s.archiveThread(task)
	waitFor(t, "impl-b to end with the task", func() bool {
		_, err := os.Stat(b.meta.Worktree)
		v := b.view()
		return os.IsNotExist(err) && v.Archived && v.Status == "destroyed"
	})
	if got := gitIn(t, repo, "show", "task/main/impl-b:a.txt"); got != "bee" {
		t.Errorf("impl-b's branch after the task: %q", got)
	}
}

func devNull(t *testing.T) *os.File {
	f, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// A task's guest doesn't sleep while a shared agent works in it; asleep, its agents are too.
func TestSharedGuestSleep(t *testing.T) {
	s := dirServer(t)
	fakeRoxShared(t, s)
	s.sleepAfter = time.Minute
	old := time.Now().Add(-time.Hour)
	task := taskThread(t, s, threadMeta{ID: "T", Token: "T-tok", Status: "idle", PromptSent: true, Guest: "rv-shop-0123456789ab", Updated: old})
	a := taskThread(t, s, threadMeta{ID: "A", Token: "A-tok", Status: "running", Parent: "T", Name: "impl-a", PromptSent: true, Guest: "rv-shop-0123456789ab",
		SharedGuest: true, Placement: "shared", Worktree: "/w/.rux/wt/impl-a"})
	task.mu.Lock()
	task.meta.Updated = old
	task.mu.Unlock()
	if s.sleepy(task) {
		t.Error("the task's guest sleeps while impl-a works")
	}
	a.mu.Lock()
	a.meta.Status = "idle"
	a.mu.Unlock()
	if !s.sleepy(task) {
		t.Error("the task's guest doesn't sleep when everyone's idle")
	}
	if s.sleepy(a) {
		t.Error("a shared agent stops its task's guest")
	}
	s.sleepThread(task)
	waitFor(t, "impl-a asleep", func() bool { return a.view().Status == "asleep" })
}
