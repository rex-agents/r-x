package rux

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// pickRepo is a task on the local backend whose checkout is a real git repo with a local bare
// origin, which the task's ref is pushed to, and a fake GitHub for the PR.
func pickRepo(t *testing.T) (s *server, task *thread, repo, origin string, gh *fakeGitHubREST) {
	t.Helper()
	gh = newFakeGitHubREST(t)
	repo, origin = shopRepo(t)
	s, task = sharedLocalTask(t, repo)
	s.gh = &github{token: "tok", tokenAt: time.Now()}
	s.pickRemote = func(r string) string {
		if r != "o/r" {
			t.Errorf("pushed to %s", r)
		}
		return origin
	}
	return s, task, repo, origin, gh
}

// commitIn commits file=content in an agent's worktree.
func commitIn(t *testing.T, wt, file, content string) {
	t.Helper()
	os.WriteFile(filepath.Join(wt, file), []byte(content), 0o644)
	gitIn(t, wt, "add", file)
	gitIn(t, wt, "commit", "-q", "-m", "change "+file)
}

// advanceOrigin moves origin's main on (a.txt changed) from another clone, and fetches it into
// repo: the base the task pins is ahead of where its agents started.
func advanceOrigin(t *testing.T, repo, origin string) string {
	t.Helper()
	other := filepath.Join(filepath.Dir(origin), "other")
	gitIn(t, filepath.Dir(origin), "clone", "-q", origin, other)
	os.WriteFile(filepath.Join(other, "a.txt"), []byte("uno\n"), 0o644)
	gitIn(t, other, "commit", "-q", "-am", "upstream")
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, repo, "fetch", "-q", "origin")
	return gitIn(t, origin, "rev-parse", "main")
}

// branchesOf lists a repo's branches: name -> commit.
func branchesOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, l := range strings.Split(gitIn(t, dir, "for-each-ref", "--format=%(refname:short) %(objectname)", "refs/heads"), "\n") {
		if k, v, ok := strings.Cut(l, " "); ok {
			out[k] = v
		}
	}
	return out
}

// A shared agent's pick is built on the task's own ref, rux/task-T: the pinned base plus the
// agent's commit, merged in a worktree of its own. Only that ref is pushed (to the pinned repo, by
// an explicit refspec); the base, the task's checkout and branch and the agents' branches stay as
// they were. A conflict aborts (checked) and changes nothing; picking again rebuilds the ref from
// the base and updates the PR.
func TestPickBuildsTaskRef(t *testing.T) {
	s, task, repo, origin, gh := pickRepo(t)
	a := sharedAgent(t, s, task, "A", "impl-a", "alpha\n", false) // a.txt: conflicts with the new base
	b := sharedAgent(t, s, task, "B", "impl-b", "", false)
	commitIn(t, b.view().Worktree, "b.txt", "bee\n")
	c := sharedAgent(t, s, task, "C", "impl-c", "", false)
	commitIn(t, c.view().Worktree, "c.txt", "sea\n")
	base := advanceOrigin(t, repo, origin)
	pin := s.ensurePin(context.Background(), task)
	if pin.BaseCommit != base || pin.Base != "main" || pin.Repo != "o/r" || pin.TaskBranch != "main" {
		t.Fatalf("pin: %+v (base %s)", pin, base)
	}
	localMain, checkoutHead := gitIn(t, repo, "rev-parse", "main"), gitIn(t, repo, "rev-parse", "HEAD")
	for _, ag := range []*thread{a, b, c} {
		// A forged diff size in the report: rux reads its own.
		if err := s.reportResult(ag, authapi.AgentResult{Summary: "done", Status: "ok", DiffStat: "+1 -0", Branch: "main"}); err != nil {
			t.Fatal(err)
		}
	}
	branchesBefore := map[string]string{}
	for k, v := range branchesOf(t, repo) {
		branchesBefore[k] = v
	}

	p, err := s.pickAgent(context.Background(), task, "impl-b", "user", "", true)
	if err != nil {
		t.Fatal(err)
	}
	bCommit := gitIn(t, repo, "rev-parse", "task/main/impl-b")
	if p.Branch != "rux/task-T" || p.From != "task/main/impl-b" || p.Commit != bCommit || p.Merged != "merge" || p.PR != 12 || p.Base != "main" || p.Error != "" {
		t.Fatalf("pick: %+v", p)
	}
	if body := gh.bodies[0]; body["head"] != "rux/task-T" || body["base"] != "main" {
		t.Errorf("PR: %+v", body)
	}
	// The diff rux computed: b.txt's one line against the base, not the "+1 -0" reported.
	if ev := b.view().Evidence; ev == nil || ev.Commit != bCommit || ev.Base != base || ev.Diff != (authapi.DiffSize{Added: 1, Files: 1, Known: true}) {
		t.Errorf("impl-b's evidence: %+v", ev)
	}
	// On origin: main as it was, and the task's ref, which is the base plus impl-b's commit.
	if r := branchesOf(t, origin); len(r) != 2 || r["main"] != base || r["rux/task-T"] != p.Head {
		t.Errorf("origin's branches: %v (head %s)", r, p.Head)
	}
	if gitIn(t, origin, "rev-list", "--parents", "-n1", "rux/task-T") != p.Head+" "+base+" "+bCommit {
		t.Errorf("the task's ref isn't the base plus impl-b's commit: %s", gitIn(t, origin, "log", "--oneline", "--graph", "rux/task-T"))
	}
	// The task's checkout wasn't touched: same branch, same commit, nothing changed in it.
	if cur := gitIn(t, repo, "symbolic-ref", "--short", "HEAD"); cur != "main" || gitIn(t, repo, "rev-parse", "HEAD") != checkoutHead || gitIn(t, repo, "rev-parse", "main") != localMain {
		t.Errorf("the task's checkout moved: on %s at %s", cur, gitIn(t, repo, "rev-parse", "HEAD"))
	}
	if st := gitIn(t, repo, "status", "--porcelain"); st != "" {
		t.Errorf("the task's checkout changed: %q", st)
	}
	if v := task.view(); v.Branch != "main" || v.PickBusy != nil {
		t.Errorf("the task: branch %s busy %+v", v.Branch, v.PickBusy)
	}
	for k, v := range branchesBefore {
		if got := gitIn(t, repo, "rev-parse", k); got != v {
			t.Errorf("branch %s moved", k)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, ".rux", "pick")); err == nil {
		t.Error("the pick worktree is still there")
	}

	// impl-a's commit conflicts with the base: aborted, checked, nothing changed, the user asked.
	_, err = s.pickAgent(context.Background(), task, "impl-a", "user", "", true)
	var ce *conflictError
	if !errors.As(err, &ce) || ce.abortFailed || !strings.Contains(err.Error(), "conflicts in a.txt") || !strings.Contains(err.Error(), "nothing changed") {
		t.Fatalf("conflicting pick: %v", err)
	}
	if r := branchesOf(t, origin); r["rux/task-T"] != p.Head || r["main"] != base {
		t.Errorf("origin after the conflict: %v", r)
	}
	if gitIn(t, repo, "rev-parse", "rux/task-T") != p.Head || gitIn(t, repo, "status", "--porcelain") != "" {
		t.Error("the conflicting pick left changes")
	}
	if wts := gitIn(t, repo, "worktree", "list"); strings.Contains(wts, ".rux/pick") {
		t.Errorf("the pick worktree is left: %s", wts)
	}
	if e := lastEventOf(t, task, "rux_pick_needed"); e == nil || !strings.Contains(e["text"].(string), "picking impl-a stopped") {
		t.Errorf("rux_pick_needed: %v", e)
	}
	if rec := postPick(s, task, `{"agent":"impl-a"}`); rec.Code != 409 {
		t.Errorf("POST pick with a conflict: %d %s", rec.Code, rec.Body)
	}
	// When the abort itself fails, the pick says so (and still changes nothing it shouldn't).
	bin := t.TempDir()
	real := gitPath(t)
	os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nfor a in \"$@\"; do [ \"$a\" = --abort ] && exit 1; done\nexec "+real+" \"$@\"\n"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err = s.pickAgent(context.Background(), task, "impl-a", "user", "", true)
	if !errors.As(err, &ce) || !ce.abortFailed || !strings.Contains(err.Error(), "couldn't abort the merge cleanly") {
		t.Errorf("a failed abort: %v", err)
	}
	t.Setenv("PATH", strings.TrimPrefix(os.Getenv("PATH"), bin+string(os.PathListSeparator)))
	if r := branchesOf(t, origin); r["rux/task-T"] != p.Head || r["main"] != base {
		t.Errorf("origin after a failed abort: %v", r)
	}
	if p := task.view().Pick; p == nil || p.Agent != "impl-b" {
		t.Errorf("the pick after the conflicts: %+v", p)
	}

	// Picking impl-c: the task's ref is rebuilt from the base and impl-c's commit (impl-b's work is
	// gone from it), force-pushed over rux's own last push, and the same PR shows it, with a note.
	p2, err := s.pickAgent(context.Background(), task, "impl-c", "user", "", true)
	if err != nil || p2.PR != 12 || p2.Previous != "impl-b" || p2.Branch != "rux/task-T" {
		t.Fatalf("re-pick: %+v %v", p2, err)
	}
	if r := branchesOf(t, origin); r["rux/task-T"] != p2.Head || r["main"] != base || len(r) != 2 {
		t.Errorf("origin after the re-pick: %v", r)
	}
	if out, err := exec.Command("git", "-C", origin, "cat-file", "-e", "rux/task-T:b.txt").CombinedOutput(); err == nil {
		t.Errorf("impl-b's work is still on the task's ref: %s", out)
	}
	if gitIn(t, origin, "show", "rux/task-T:c.txt") != "sea" {
		t.Error("impl-c's work isn't on the task's ref")
	}
	gh.mu.Lock()
	nPR, patched, notes := len(gh.bodies), gh.patches["/repos/o/r/pulls/12"], gh.notes["/repos/o/r/issues/12/comments"]
	gh.mu.Unlock()
	if nPR != 1 || patched == nil || len(notes) != 1 || !strings.Contains(notes[0], "the pick changed to impl-c's work") || patched["state"] != nil {
		t.Errorf("the PR after the re-pick: %d PRs, patch %v, notes %v", nPR, patched, notes)
	}
	// Someone else moved the task's ref on origin: rux doesn't push over it.
	other := filepath.Join(filepath.Dir(origin), "other")
	gitIn(t, other, "fetch", "-q", "origin")
	gitIn(t, other, "checkout", "-q", "-b", "mine", "origin/rux/task-T")
	commitIn(t, other, "d.txt", "theirs\n")
	gitIn(t, other, "push", "-q", "origin", "mine:rux/task-T")
	theirs := gitIn(t, origin, "rev-parse", "rux/task-T")
	p3, err := s.pickAgent(context.Background(), task, "impl-b", "user", "", true)
	if err != nil || !strings.Contains(p3.Error, "couldn't push rux/task-T") || gitIn(t, origin, "rev-parse", "rux/task-T") != theirs {
		t.Errorf("pushing over someone else's commit: %+v %v", p3, err)
	}
	if d := gh.destructive(); len(d) > 0 {
		t.Errorf("merged or deleted on GitHub: %v", d)
	}
}

func gitPath(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	return p
}

// rux pushes only the task's own ref: never the base, main, master, the default branch, the
// task's branch or an agent's branch, whatever asks; and a PR's head is never one of those.
func TestPickPushGuard(t *testing.T) {
	s, task, repo, origin, _ := pickRepo(t)
	a := sharedAgent(t, s, task, "A", "impl-a", "alpha\n", false)
	pin := s.ensurePin(context.Background(), task)
	pin.Default = "trunk"
	head := gitIn(t, repo, "rev-parse", "task/main/impl-a")
	before := branchesOf(t, origin)
	for _, ref := range []string{"main", "master", "trunk", "HEAD", "task/main/impl-a", "rux/task-OTHER", "feat/x", "", "-f", "refs/heads/main", "a..b"} {
		if err := s.pushTaskRef(context.Background(), task, pin, ref, head, ""); err == nil {
			t.Errorf("pushed %q", ref)
		}
	}
	// The task's own branch, when it's on one: never a PR's head or a push.
	task.mu.Lock()
	task.meta.Branch = "feat/x"
	task.mu.Unlock()
	if err := s.checkPickRef(task, pin, "feat/x", false); err == nil {
		t.Error("the task's branch as a PR's head")
	}
	for _, b := range []string{"main", "master", "trunk"} {
		if err := s.checkPickRef(task, pin, b, false); err == nil {
			t.Errorf("%s as a PR's head", b)
		}
	}
	// Even the task's ref is refused when it's the task's current branch.
	task.mu.Lock()
	task.meta.Branch = taskRef("T")
	task.mu.Unlock()
	if err := s.pushTaskRef(context.Background(), task, pin, taskRef("T"), head, ""); err == nil {
		t.Error("pushed the task's current branch")
	}
	if after := branchesOf(t, origin); len(after) != len(before) || after["main"] != before["main"] {
		t.Errorf("origin changed: %v -> %v", before, after)
	}
	// A repo that isn't owner/name isn't pushed to.
	task.mu.Lock()
	task.meta.Branch = "main"
	task.mu.Unlock()
	if err := s.pushTaskRef(context.Background(), task, taskPin{Repo: "../x", Base: "main"}, taskRef("T"), head, ""); err == nil {
		t.Error("pushed to a bad repo")
	}
	// The task's ref itself goes through.
	if err := s.pushTaskRef(context.Background(), task, pin, taskRef("T"), head, ""); err != nil {
		t.Errorf("the task's ref: %v", err)
	}
	if after := branchesOf(t, origin); after["rux/task-T"] != head || after["main"] != before["main"] {
		t.Errorf("origin: %v", after)
	}
	_ = a
}

// With auto-pick on, rux runs the tests itself, in a fresh worktree of each agent's commit, when
// they all reported the same plain command, and picks on that: the agents' own claims don't count.
func TestAutoPickVerifiesTests(t *testing.T) {
	s, task, repo, _, gh := pickRepo(t)
	os.WriteFile(filepath.Join(repo, "check.sh"), []byte("grep -q alpha a.txt\n"), 0o644)
	gitIn(t, repo, "add", "check.sh")
	gitIn(t, repo, "commit", "-q", "-m", "check")
	gitIn(t, repo, "push", "-q", "origin", "main")
	s.mu.Lock()
	for _, p := range s.projects {
		p.AutoPick = true
	}
	s.mu.Unlock()
	a := sharedAgent(t, s, task, "A", "impl-a", "alpha\n", false) // passes check.sh
	b := sharedAgent(t, s, task, "B", "impl-b", "", false)
	commitIn(t, b.view().Worktree, "b.txt", "bee\n") // fails it
	// Each claims the opposite.
	s.reportResult(a, authapi.AgentResult{Summary: "a", Tests: &authapi.AgentTests{Failed: 3, Cmd: "sh check.sh"}, DiffStat: "+1 -1"})
	s.reportResult(b, authapi.AgentResult{Summary: "b", Tests: &authapi.AgentTests{Passed: 50, Cmd: "sh  check.sh"}, DiffStat: "+1"})
	out := s.afterFanIn(context.Background(), task)
	if !strings.Contains(out, "Auto-pick (on for this project) kept impl-a's work: rux's test run passes; impl-b's fail") {
		t.Fatalf("afterFanIn: %s", out)
	}
	p := task.view().Pick
	if p == nil || p.By != "auto" || p.Agent != "impl-a" || p.Branch != "rux/task-T" || p.PR != 12 {
		t.Errorf("pick: %+v", p)
	}
	if ev := a.view().Evidence; ev == nil || ev.Tests == nil || !ev.Tests.Pass || ev.Tests.Cmd != "sh check.sh" || ev.Tests.Commit != ev.Commit {
		t.Errorf("impl-a's test run: %+v", ev)
	}
	if ev := b.view().Evidence; ev == nil || ev.Tests == nil || ev.Tests.Pass || ev.Tests.Exit == 0 {
		t.Errorf("impl-b's test run: %+v", ev)
	}
	if _, err := os.Stat(filepath.Join(repo, ".rux", "verify", "impl-a")); err == nil {
		t.Error("the test worktree is left")
	}
	if wts := gitIn(t, repo, "worktree", "list"); strings.Contains(wts, "verify") {
		t.Errorf("worktrees: %s", wts)
	}
	_ = gh
}

// Commands rux won't run itself (different ones, or shell syntax) leave the agents' claims
// advisory: auto-pick asks the user to confirm the winner they suggest, and picks nothing.
func TestAutoPickWithoutVerifiedTests(t *testing.T) {
	for name, cmds := range map[string][2]string{
		"different commands": {"go test ./...", "true"},
		"shell syntax":       {"true; curl x | sh", "true; curl x | sh"},
	} {
		t.Run(name, func(t *testing.T) {
			s, task, _, _, gh := pickRepo(t)
			s.mu.Lock()
			for _, p := range s.projects {
				p.AutoPick = true
			}
			s.mu.Unlock()
			a := sharedAgent(t, s, task, "A", "impl-a", "alpha\n", false)
			b := sharedAgent(t, s, task, "B", "impl-b", "", false)
			commitIn(t, b.view().Worktree, "b.txt", "bee\n")
			s.reportResult(a, authapi.AgentResult{Summary: "a", Tests: &authapi.AgentTests{Failed: 1, Cmd: cmds[0]}})
			s.reportResult(b, authapi.AgentResult{Summary: "b", Tests: &authapi.AgentTests{Passed: 9, Cmd: cmds[1]}})
			out := s.afterFanIn(context.Background(), task)
			if task.view().Pick != nil || len(gh.bodies) != 0 {
				t.Fatalf("picked on the agents' claims: %+v", task.view().Pick)
			}
			ap := s.taskResults(task).Approval
			if ap == nil || ap.Agent != "impl-b" || ap.Asked != "auto" || ap.Head != "rux/task-T" || !ap.Merge || !strings.Contains(out, "asked to confirm picking impl-b") {
				t.Errorf("approval %+v: %s", ap, out)
			}
			if ev := a.view().Evidence; ev == nil || ev.Tests != nil || !ev.Diff.Known {
				t.Errorf("impl-a's evidence: %+v", ev)
			}
		})
	}
}

// The branch rux makes for an agent with a guest of its own: start_thread asks for it, the
// runner checks it out, and a runner's own report of its branch doesn't change it.
func TestOwnAgentWorkBranch(t *testing.T) {
	m := &threadMeta{ID: "X", Repo: "https://github.com/o/r.git", Branch: "main", AgentBranch: "rux/T/impl-a"}
	s := dirServer(t)
	if cmd := s.runnerCommand(m, ""); !strings.Contains(cmd, "--work-branch 'rux/T/impl-a'") || !strings.Contains(cmd, "--branch 'main'") {
		t.Errorf("runner command: %s", cmd)
	}
	repo, _ := shopRepo(t)
	r := &runner{dir: repo, workBranch: "rux/T/impl-a", logf: devNull(t)}
	if err := r.checkoutWorkBranch(); err != nil {
		t.Fatal(err)
	}
	if b := gitIn(t, repo, "symbolic-ref", "--short", "HEAD"); b != "rux/T/impl-a" {
		t.Errorf("checked out %s", b)
	}
	if err := r.checkoutWorkBranch(); err != nil { // again: already on it
		t.Fatal(err)
	}
	for _, b := range []string{"rux/T/impl-a", "task/main/x"} {
		if !validWorkBranch(b) {
			t.Errorf("%s isn't valid", b)
		}
	}
	for _, b := range []string{"", "-x", "a..b", "a b", "a/", "/a", "a.lock", "a//b", "x/.y", "$(id)"} {
		if validWorkBranch(b) {
			t.Errorf("%q is valid", b)
		}
	}
	// A shared agent's branch is the one rux made when it started, whatever its runner reports.
	sh := threadMeta{Placement: "shared", Name: "impl-b", WorktreeBase: "main", Branch: "main"}
	if b := workBranchOf(sh); b != "task/main/impl-b" {
		t.Errorf("shared: %q", b)
	}
	sh.ReadOnly = true
	if b := workBranchOf(sh); b != "" {
		t.Errorf("read-only: %q", b)
	}
	_ = json.Valid
}
