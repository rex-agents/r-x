package rux

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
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
// a guest has no codex.
func fakeRoxShared(t *testing.T, s *server) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$@\" >> " + log + "\ncase \"$1\" in\ninspect) echo '{\"phase\":\"ready\",\"backend\":\"container\",\"engine\":\"docker\"}';;\n" +
		"exec) case \"$*\" in *\"command -v 'codex'\"*) exit 1;; esac;;\nesac\nexit 0\n"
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

// A task's agents share its guest by default: a worktree each, on task/<branch>/<name>; read-only
// agents get a detached one. When the guest is too small, or lacks the agent's CLI, an agent gets
// its own guest and start_thread says why; asking for shared then is refused.
func TestPlacementSharedVsOwn(t *testing.T) {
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
	out, err := start(`{"prompt":"implement it","name":"impl-a","role":"implementer"}`)
	if err != nil || !strings.Contains(out, "in your guest, in the worktree /home/u/work/shop/.rux/wt/impl-a on branch task/main/impl-a") {
		t.Fatalf("shared writer: %v %s", err, out)
	}
	a := s.agentOfTask(task, "impl-a").view()
	if a.Placement != "shared" || !a.SharedGuest || a.Guest != guest || a.Worktree != "/home/u/work/shop/.rux/wt/impl-a" || a.WorktreeOf != "/home/u/work/shop" ||
		a.WorktreeBase != "main" || a.Branch != "task/main/impl-a" || a.ReadOnly || a.Memory != "" {
		t.Errorf("impl-a: %+v", a)
	}
	// Its runner starts in the task's guest, in its worktree; no rox up, no rox add, no clone.
	waitFor(t, "impl-a's runner", func() bool { return strings.Contains(readLog(log), "--thread "+a.ID) })
	calls := unquoted(readLog(log))
	if !strings.Contains(calls, "'--dir' '/home/u/work/shop/.rux/wt/impl-a' '--worktree-of' '/home/u/work/shop' '--worktree-base' 'main' '--branch' 'task/main/impl-a'") ||
		strings.Contains("\n"+calls, "\nup ") || strings.Contains(calls, "add "+guest) || strings.Contains(calls, "rux-"+a.ID) {
		t.Errorf("rox calls:\n%s", calls)
	}

	// A second writer doesn't fit in 4 GiB (1 + 2 + 2): its own guest, and why.
	out, err = start(`{"prompt":"implement it too","name":"impl-b","role":"implementer"}`)
	if err != nil || !strings.Contains(out, "It has its own guest, since your guest has 4 GiB of memory and its agents would need 5 GiB") {
		t.Fatalf("second writer: %v %s", err, out)
	}
	if b := s.agentOfTask(task, "impl-b").view(); b.Placement != "own" || b.Worktree != "" || b.SharedGuest {
		t.Errorf("impl-b: %+v", b)
	}
	// …and asking for shared is refused.
	if _, err := start(`{"prompt":"x","name":"impl-c","placement":"shared"}`); err == nil || !strings.Contains(err.Error(), "placement shared: your guest has 4 GiB") {
		t.Errorf("shared when full: %v", err)
	}
	// A reviewer reads (1 GiB): it fits, read-only, with no branch.
	out, err = start(`{"prompt":"review both","name":"critic","role":"reviewer"}`)
	if err != nil || !strings.Contains(out, "read-only, in a detached worktree /home/u/work/shop/.rux/wt/critic of main") {
		t.Fatalf("reviewer: %v %s", err, out)
	}
	c := s.agentOfTask(task, "critic").view()
	if c.Placement != "shared" || !c.ReadOnly || c.Branch != "" {
		t.Errorf("critic: %+v", c)
	}
	waitFor(t, "critic's runner", func() bool { return strings.Contains(readLog(log), "--thread "+c.ID) })
	if calls := unquoted(readLog(log)); !strings.Contains(calls, "'--dir' '/home/u/work/shop/.rux/wt/critic' '--worktree-of' '/home/u/work/shop' '--worktree-base' 'main' '--read-only'") {
		t.Errorf("critic's runner:\n%s", calls)
	}
	// The guest is full now: anything more is own, and says so.
	if out, _ := start(`{"prompt":"x","name":"tester","role":"tester","access":"read"}`); !strings.Contains(out, "It has its own guest, since your guest has 4 GiB") {
		t.Errorf("a reader in a full guest: %s", out)
	}
	if v := s.agentOfTask(task, "tester").view(); !v.ReadOnly || v.Placement != "own" {
		t.Errorf("tester: %+v", v)
	}

	// The roster: what each agent is, and the guest they share.
	ro := s.rosterOf(task)
	if ro.Guest == nil || ro.Guest.Name != guest || ro.Guest.Writers != 1 || ro.Guest.Readers != 1 || ro.Guest.Need != 4<<30 || ro.Guest.Memory != 4<<30 {
		t.Errorf("roster guest: %+v", ro.Guest)
	}
	for _, ag := range ro.Agents {
		switch ag.Name {
		case "impl-a":
			if ag.Placement != "shared" || ag.Worktree != a.Worktree || ag.Base != "main" || ag.Branch != "task/main/impl-a" {
				t.Errorf("impl-a's roster entry: %+v", ag)
			}
		case "critic":
			if !ag.ReadOnly || ag.Placement != "shared" {
				t.Errorf("critic's roster entry: %+v", ag)
			}
		case "impl-b":
			if ag.Placement != "own" {
				t.Errorf("impl-b's roster entry: %+v", ag)
			}
		}
	}
	// The monitor's guests: the task owns it, its agents share it.
	s.guestLister = func() []roxGuest { return []roxGuest{{Name: guest, Phase: "running", Backend: "container"}} }
	s.guestStats = func() []containerStat { return nil }
	if gs := s.localGuests(); len(gs) != 1 || gs[0].Thread != "T" || len(gs[0].Agents) != 2 {
		t.Errorf("guest info: %+v", gs)
	}

	// Bad values, and own on request.
	for args, want := range map[string]string{
		`{"prompt":"x","placement":"nearby"}`: `placement is "shared"`,
		`{"prompt":"x","access":"admin"}`:     `access is "write"`,
		`{"prompt":"x","name":"a..b"}`:        "no \"..\"",
	} {
		if _, err := start(args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}
	out, err = start(`{"prompt":"x","name":"solo","placement":"own"}`)
	if err != nil || strings.Contains(out, "worktree") || s.agentOfTask(task, "solo").view().Placement != "own" {
		t.Errorf("own: %v %s", err, out)
	}
}

// What else keeps an agent out of the task's guest: a CLI the guest lacks, a size or runtime of
// its own, a task whose checkout rux doesn't know yet, a manager's workers.
func TestPlacementFallbacks(t *testing.T) {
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
		`{"prompt":"x","engine":"codex"}`:                             "your guest has no Codex",
		`{"prompt":"x","memory":"8G"}`:                                "it asked for a size of its own",
		`{"prompt":"x","runtime":"linux"}`:                            "it asked for a linux guest",
		`{"prompt":"x","engine":"harness","model":"deepseek/v4-pro"}`: "",
	} {
		out := toolText(t)(s.callManagerTool(task, "start_thread", json.RawMessage(args)))
		if want == "" {
			if !strings.Contains(out, "in your guest") {
				t.Errorf("%s: %s", args, out)
			}
		} else if !strings.Contains(out, want) {
			t.Errorf("%s: %s, want %q", args, out, want)
		}
	}
	fresh := taskThread(t, s, threadMeta{ID: "U", Token: "U-tok", Status: "running", Title: "u", Project: pid, Repo: repo, PromptSent: true, Guest: "rv-shop-0123456789ac"})
	if out := toolText(t)(s.callManagerTool(fresh, "start_thread", json.RawMessage(`{"prompt":"x"}`))); !strings.Contains(out, "rux doesn't know your checkout's folder and branch yet") {
		t.Errorf("a task without a known checkout: %s", out)
	}
	// Asking for shared when it can't is refused, with the reason; by default it falls back.
	if _, err := s.callManagerTool(task, "start_thread", json.RawMessage(`{"prompt":"x","engine":"codex","placement":"shared"}`)); err == nil ||
		!strings.Contains(err.Error(), "placement shared: your guest has no Codex") || !strings.Contains(err.Error(), `placement "own"`) {
		t.Errorf("an explicit shared that can't be: %v", err)
	}
	asleep := taskThread(t, s, threadMeta{ID: "V", Token: "V-tok", Status: "asleep", Title: "v", Project: pid, Repo: repo, PromptSent: true,
		Guest: "rv-shop-0123456789ad", WorkDir: "/w/shop", Branch: "main"})
	if share, note, err := s.planPlacement(context.Background(), asleep, "", &createReq{Name: "a"}); err != nil || share != nil || !strings.Contains(note, "your guest is asleep") {
		t.Errorf("an asleep task: %+v %q %v", share, note, err)
	}
	mgr := taskThread(t, s, threadMeta{ID: "M", Token: "M-tok", Status: "running", Kind: "manager", Project: pid, PromptSent: true, Guest: "rv-mgr-0123456789ab", WorkDir: "/w/m", Branch: "main"})
	if _, err := s.callManagerTool(mgr, "start_thread", json.RawMessage(`{"prompt":"x","placement":"shared"}`)); err == nil || !strings.Contains(err.Error(), "is for a task's agents") {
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

// Picking a shared agent merges its branch into the task's: the task worked on the base, so the
// work goes on a branch of the task's (pushed, the PR's head). A second pick that conflicts stops,
// changes nothing and asks; uncommitted work stops a pick too. The diff comes from the branches.
func TestPickMergesWorktree(t *testing.T) {
	gh := newFakeGitHubREST(t)
	repo, origin := shopRepo(t)
	s, task := sharedLocalTask(t, repo)
	s.gh = &github{token: "tok", tokenAt: time.Now()}
	a := sharedAgent(t, s, task, "A", "impl-a", "alpha\n", false)
	b := sharedAgent(t, s, task, "B", "impl-b", "beta\n", false)
	critic := sharedAgent(t, s, task, "C", "critic", "", true)
	for _, ag := range []*thread{a, b} {
		if err := s.reportResult(ag, authapi.AgentResult{Summary: "done", Status: "ok", Branch: ag.view().Branch}); err != nil {
			t.Fatal(err)
		}
	}
	// The in-app diff: from the agent's branch, against the task's.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/threads/T/agents/impl-b/diff", nil)
	req.SetPathValue("id", "T")
	req.SetPathValue("name", "impl-b")
	s.handleAgentDiff(rec, req)
	var d agentDiff
	json.Unmarshal(rec.Body.Bytes(), &d)
	if rec.Code != 200 || d.Branch != "task/main/impl-b" || d.Base != "main" || !strings.Contains(d.Stat, "a.txt") || !strings.Contains(d.Patch, "+beta") || !strings.Contains(d.Patch, "-one") {
		t.Errorf("diff: %d %+v", rec.Code, d)
	}
	if _, err := s.diffOf(context.Background(), task, critic); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("a reviewer's diff: %v", err)
	}

	p, err := s.pickAgent(context.Background(), task, "impl-a", "user", "smaller", true)
	if err != nil {
		t.Fatal(err)
	}
	head := taskPRBranch(ptr(task.view()))
	if p.Merged != "fast forward" || p.From != "task/main/impl-a" || p.Branch != head || p.PR != 12 || p.Error != "" {
		t.Fatalf("pick: %+v", p)
	}
	if body := gh.bodies[0]; body["head"] != head || body["base"] != "main" || !strings.Contains(body["body"].(string), "was merged into this branch") {
		t.Errorf("PR: %+v", body)
	}
	if cur := gitIn(t, repo, "symbolic-ref", "--short", "HEAD"); cur != head || task.view().Branch != head {
		t.Errorf("the task's branch: %q / %q", cur, task.view().Branch)
	}
	if got, _ := os.ReadFile(filepath.Join(repo, "a.txt")); string(got) != "alpha\n" {
		t.Errorf("a.txt in the task's checkout: %q", got)
	}
	if got := gitIn(t, origin, "rev-parse", head); got != gitIn(t, repo, "rev-parse", "HEAD") {
		t.Errorf("origin's %s is %s", head, got)
	}
	if gitIn(t, origin, "rev-parse", "main") != gitIn(t, repo, "rev-parse", "main") {
		t.Error("main moved")
	}
	if e := lastEventOf(t, task, "rux_pick"); e == nil || !strings.Contains(e["text"].(string), "merged into "+head+" · PR #12") {
		t.Errorf("rux_pick: %v", e)
	}

	// Switching to impl-b conflicts: aborted, nothing changed, the user is asked.
	before := gitIn(t, repo, "rev-parse", "HEAD")
	_, err = s.pickAgent(context.Background(), task, "impl-b", "user", "", true)
	var ce *conflictError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "conflicts in a.txt") || !strings.Contains(err.Error(), "nothing changed") {
		t.Fatalf("conflicting pick: %v", err)
	}
	if gitIn(t, repo, "rev-parse", "HEAD") != before || gitIn(t, repo, "status", "--porcelain") != "" {
		t.Error("the conflicting pick left changes")
	}
	if _, err := os.Stat(filepath.Join(repo, ".git", "MERGE_HEAD")); err == nil {
		t.Error("a merge is still in progress")
	}
	// Through the API it's a 409, and still nothing changes.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/api/threads/x/pick", strings.NewReader(`{"agent":"impl-b"}`))
	req.SetPathValue("id", task.view().ID)
	s.handlePick(rec, req)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "a.txt") || gitIn(t, repo, "rev-parse", "HEAD") != before {
		t.Errorf("POST pick with a conflict: %d %s", rec.Code, rec.Body)
	}
	if e := lastEventOf(t, task, "rux_pick_needed"); e == nil || !strings.Contains(e["text"].(string), "picking impl-b stopped") {
		t.Errorf("rux_pick_needed: %v", e)
	}
	if p := task.view().Pick; p == nil || p.Agent != "impl-a" {
		t.Errorf("the pick after the conflict: %+v", p)
	}
	// Uncommitted work stops a pick.
	os.WriteFile(filepath.Join(b.view().Worktree, "c.txt"), []byte("wip"), 0o644)
	if _, err := s.pickAgent(context.Background(), task, "impl-b", "user", "", false); err == nil || !strings.Contains(err.Error(), "uncommitted changes") {
		t.Errorf("a dirty worktree: %v", err)
	}
	if d := gh.destructive(); len(d) > 0 {
		t.Errorf("merged, closed or deleted on GitHub: %v", d)
	}
}

func ptr[T any](v T) *T { return &v }

// A task on a branch of its own takes the picked work on that branch, as a merge when both moved.
func TestPickMergeIntoTaskBranch(t *testing.T) {
	repo, _ := shopRepo(t)
	gitIn(t, repo, "checkout", "-q", "-b", "feat/x")
	s, task := sharedLocalTask(t, repo)
	task.mu.Lock()
	task.meta.Branch = "feat/x"
	task.mu.Unlock()
	a := sharedAgent(t, s, task, "A", "impl-a", "alpha\n", false)
	if a.view().Branch != "task/feat/x/impl-a" {
		t.Fatalf("branch %q", a.view().Branch)
	}
	// The task moved on meanwhile, in another file.
	os.WriteFile(filepath.Join(repo, "z.txt"), []byte("z\n"), 0o644)
	gitIn(t, repo, "add", "z.txt")
	gitIn(t, repo, "commit", "-q", "-m", "orchestrator's own")
	p, err := s.pickAgent(context.Background(), task, "impl-a", "user", "", false)
	if err != nil || p.Branch != "feat/x" || p.Merged != "merge" || p.PR != 0 {
		t.Fatalf("pick: %+v %v", p, err)
	}
	if cur := gitIn(t, repo, "symbolic-ref", "--short", "HEAD"); cur != "feat/x" {
		t.Errorf("checked out %s", cur)
	}
	if got, _ := os.ReadFile(filepath.Join(repo, "a.txt")); string(got) != "alpha\n" {
		t.Errorf("a.txt: %q", got)
	}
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
