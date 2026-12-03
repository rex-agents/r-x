package rux

// Decisions (docs/rux/lead-and-sub-agents.md, "Decisions"): the orchestrator asks the user a
// question with request_decision, and the user's answer may make rux do something safely.
//
//   - Consent. A decision waits on the task (one at a time; a new one replaces it). Only the
//     signed-in owner's answer completes it: a tap in the app or the TUI, or POST
//     /api/threads/{id}/decision with its id, on the owner's listener (friends and review guests
//     can't reach it). It's used once, expires after a day, and nothing an agent writes (its
//     messages, its events, a runner's forged rux_decision events) counts as an answer.
//   - Binding. An option's action is checked and bound when the decision is asked, and the card
//     shows what it will do. An open_pr is bound to the agent, its commit and the PR's head and
//     base: if any of them changed by the time the user taps, the action is refused.
//   - Actions. open_pr opens a PR from an agent's work; stop_agents interrupts agents' turns;
//     none (or no action) only tells the orchestrator the answer. rux never merges.
//
// open_pr is the safe path the pick hardening built:
//   - Pins. When a task starts its first agent, rux pins the repo, the base branch and the base's
//     commit. Every PR of the task goes to that repo and that base.
//   - Refs. An agent works on a branch rux made for it (its worktree's, or rux/<task>/<name> in a
//     guest of its own); a PR comes from there, never from a branch a report names. For an agent
//     in the task's guest the PR is from the task's own ref, rux/task-<id>, built in a worktree of
//     its own (never the task's checkout): the pinned base plus the agent's commit. rux pushes
//     only that ref, to https://github.com/<repo>.git, with an explicit refspec, and refuses any
//     other (the base, main, master, the default branch, the task's branch, an agent's branch).
//   - One at a time. Decisions and their actions are serialized (a lock per task, and a persisted
//     "under way"), and opening another agent's PR rebuilds the task's ref from the base and the
//     new commit: the PR from it is updated, or the earlier PR (from another branch) is closed
//     with a note.

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// taskPin is what a task's PRs are pinned to, from when its first agent started.
type taskPin struct {
	Repo       string    `json:"repo,omitempty"`        // owner/name on GitHub; "" when it isn't
	Base       string    `json:"base,omitempty"`        // the PR's base branch; "" for the repo's default
	BaseCommit string    `json:"base_commit,omitempty"` // the base's commit then, from the task's checkout
	Default    string    `json:"default,omitempty"`     // the repo's default branch, when the checkout knew it
	TaskBranch string    `json:"task_branch,omitempty"` // the task checkout's branch then
	Pushed     string    `json:"pushed,omitempty"`      // the commit rux last pushed the task's ref at
	At         time.Time `json:"at"`
}

// pickBusy is an open_pr under way, saved with the task.
type pickBusy struct {
	Agent   string    `json:"agent"`
	By      string    `json:"by"`
	Started time.Time `json:"started"`
}

// decisionTTL is how long a decision waits for the user.
const decisionTTL = 24 * time.Hour

var optionIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// taskRef is the task's own branch an open_pr builds for an agent in the task's guest.
func taskRef(taskID string) string { return "rux/task-" + taskID }

// agentWorkBranch is the branch rux makes for a task's agent with a guest of its own.
func agentWorkBranch(taskID, name string) string { return "rux/" + taskID + "/" + name }

var (
	refSafeRe  = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	repoSlugRe = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)
	shaRe      = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
)

// validWorkBranch: b is a branch name rux would make (git's rules, more strictly).
func validWorkBranch(b string) bool {
	return b != "" && len(b) <= 200 && refSafeRe.MatchString(b) && !strings.Contains(b, "..") && !strings.Contains(b, "//") &&
		!strings.HasPrefix(b, "/") && !strings.HasSuffix(b, "/") && !strings.HasPrefix(b, "-") && !strings.HasPrefix(b, ".") &&
		!strings.HasSuffix(b, ".") && !strings.HasSuffix(b, ".lock") && !strings.Contains(b, "/.")
}

// workBranchOf is the branch rux made for agent m: its worktree's (from when it started; a
// runner's later reports don't change it), or the one its own guest checked out. "" when rux
// made none (a read-only agent, or one started before rux made branches for own guests).
func workBranchOf(m threadMeta) string {
	if m.ReadOnly {
		return ""
	}
	if m.AgentBranch != "" {
		return m.AgentBranch
	}
	if m.Placement == "shared" && workspaceOf(&m) == authapi.WorkspaceWorktree && m.Name != "" && m.WorktreeBase != "" {
		return worktreeBranch(m.WorktreeBase, m.Name)
	}
	return ""
}

func shortSHA(c string) string {
	if len(c) > 7 {
		return c[:7]
	}
	return c
}

// ---- the pin ----

// ensurePin pins task's repo and base (the project's, as they are now) and the base's commit,
// read in the task's checkout, unless it's pinned already. A pin without a commit (the checkout
// wasn't there yet) gets one the next time. It returns the pin.
func (s *server) ensurePin(ctx context.Context, task *thread) taskPin {
	task.mu.Lock()
	var p taskPin
	had := task.meta.PickPin != nil
	if had {
		p = *task.meta.PickPin
	}
	task.mu.Unlock()
	if had && p.BaseCommit != "" {
		return p
	}
	m := task.view()
	if !had {
		repo, base := s.projectTarget(&m)
		if !repoSlugRe.MatchString(repo) {
			repo = ""
		}
		p = taskPin{Repo: repo, Base: base, TaskBranch: m.Branch, At: time.Now().UTC()}
	}
	if m.WorkDir != "" && (m.Backend == "local" || m.Guest != "") && !asleepStatus(m.Status) {
		script := `cd ` + shQuote(m.WorkDir) + ` || exit 10; ` +
			`def=$(git symbolic-ref --short -q refs/remotes/origin/HEAD 2>/dev/null | sed 's#^origin/##'); echo "rux-default=$def"; ` +
			`b=` + shQuote(p.Base) + `; [ -n "$b" ] || b=$def; [ -n "$b" ] || exit 6; git check-ref-format --branch "$b" >/dev/null || exit 6; echo "rux-base=$b"; ` +
			`c=$(git rev-parse --verify -q "refs/remotes/origin/$b^{commit}" || git rev-parse --verify -q "refs/heads/$b^{commit}") || exit 7; echo "rux-commit=$c"`
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		out, err := s.guestSh(cctx, &m, false, script)
		cancel()
		if err == nil {
			if d := markerValue(out, "rux-default"); validWorkBranch(d) {
				p.Default = d
			}
			if c := markerValue(out, "rux-commit"); shaRe.MatchString(c) {
				p.BaseCommit = c
				if p.Base == "" {
					p.Base = markerValue(out, "rux-base")
				}
			}
		}
	}
	task.mu.Lock()
	if cur := task.meta.PickPin; cur == nil || cur.BaseCommit == "" {
		task.meta.PickPin = &p
		task.saveMeta()
	} else {
		p = *cur
	}
	task.mu.Unlock()
	return p
}

// projectTarget is the repo (owner/name, or "") and base branch ("" for the default) of task m's
// project now.
func (s *server) projectTarget(m *threadMeta) (repo, base string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	repo = repoSlug(m.Repo)
	if p := s.projects[m.Project]; p != nil {
		repo = cmpOr(repoSlug(p.Repo), repo)
		base = p.Branch
	}
	return repo, base
}

// ---- serializing decisions' actions ----

// lockPick takes task's decision lock (requests, answers and their actions, one at a time),
// waiting for one under way; the func releases it.
func (s *server) lockPick(ctx context.Context, taskID string) (func(), error) {
	v, _ := s.pickLocks.LoadOrStore(taskID, make(chan struct{}, 1))
	ch := v.(chan struct{})
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// picking reports whether a decision's action of task is under way.
func (s *server) picking(taskID string) bool {
	v, ok := s.pickLocks.Load(taskID)
	return ok && len(v.(chan struct{})) > 0
}

// ---- candidates: an agent's commit and diff, from git ----

// candidate is an agent's work as rux sees it.
type candidate struct {
	Head   string // the branch rux made for it ("" when there's none)
	Commit string // its commit ("" when rux couldn't tell)
	Diff   authapi.DiffSize
	Shared bool // in the task's guest: its commit is in the task's checkout
}

// candidateOf works out agent c's commit and diff against the pinned base, and keeps them as its
// Work (shown in the results). For a shared agent it reads the task's checkout (refusing uncommitted work); for one
// with its own guest it asks GitHub for its branch (or, off GitHub, its guest).
func (s *server) candidateOf(ctx context.Context, task, c *thread, pin taskPin) (candidate, error) {
	tm, cm := task.view(), c.view()
	name := cmpOr(cm.Name, cm.ID)
	cand := candidate{Head: workBranchOf(cm)}
	ev := authapi.AgentWork{Base: pin.BaseCommit, At: time.Now().UTC().Format(time.RFC3339)}
	var err error
	switch {
	case cand.Head == "":
		ev.Error = name + " has no branch rux made for it"
	case cm.Placement == "shared" && cm.Worktree != "" && workspaceOf(&cm) == authapi.WorkspaceWorktree:
		cand.Shared = true
		of := cmpOr(cm.WorktreeOf, tm.WorkDir)
		script := `cd ` + shQuote(of) + ` || exit 10; ` +
			`if [ -d ` + shQuote(cm.Worktree) + ` ] && [ -n "$(git -C ` + shQuote(cm.Worktree) + ` status --porcelain)" ]; then echo rux-dirty=1; exit 4; fi; ` +
			`c=$(git rev-parse --verify -q ` + shQuote("refs/heads/"+cand.Head+"^{commit}") + `) || { echo rux-nobranch=1; exit 5; }; echo "rux-commit=$c"; `
		// Against the pinned base; without one (no GitHub), against the task's branch it started from.
		if base := cmpOr(pin.BaseCommit, cm.WorktreeBase); base != "" {
			script += `st=$(git diff --shortstat ` + shQuote(base) + `..."$c") || exit 7; echo "rux-stat=$st"; echo rux-diff=1`
		}
		cctx, cancel := context.WithTimeout(ctx, time.Minute)
		out, gerr := s.guestSh(cctx, &tm, false, script)
		cancel()
		switch {
		case strings.Contains(out, "rux-dirty=1"):
			err = fmt.Errorf("%s has uncommitted changes in its worktree %s: ask it to commit them, then ask again", name, cm.Worktree)
		case strings.Contains(out, "rux-nobranch=1"):
			ev.Error = "its branch " + cand.Head + " isn't in the task's checkout"
		case gerr != nil && markerValue(out, "rux-commit") == "":
			ev.Error = "git in the task's guest: " + outputLine(stripMarkers(out), gerr)
		}
		if c := markerValue(out, "rux-commit"); shaRe.MatchString(c) && err == nil {
			cand.Commit = c
			if strings.Contains(out, "rux-diff=1") {
				cand.Diff = authapi.ParseDiffStat(markerValue(out, "rux-stat"))
				cand.Diff.Known = true // an empty stat is no change
			}
		}
	case pin.Repo != "" && s.gh.enabled():
		cand.Commit, cand.Diff, ev.Error = s.githubCandidate(ctx, pin, cand.Head)
	default:
		cand.Commit, cand.Diff, ev.Error = s.guestCandidate(ctx, &cm, pin, cand.Head)
	}
	if err != nil {
		return cand, err
	}
	ev.Commit, ev.Diff = cand.Commit, cand.Diff
	c.mu.Lock()
	c.meta.Work = &ev
	c.saveMeta()
	c.mu.Unlock()
	return cand, nil
}

// githubCandidate is an own-guest agent's branch on GitHub: its commit, and its diff against the
// pinned base.
func (s *server) githubCandidate(ctx context.Context, pin taskPin, head string) (string, authapi.DiffSize, string) {
	var d authapi.DiffSize
	token, err := s.gh.ghToken()
	if err != nil {
		return "", d, "GitHub: " + err.Error()
	}
	var br struct {
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	if _, err := ghAPI(token, "repos/"+pin.Repo+"/branches/"+escapeRef(head), &br); err != nil || !shaRe.MatchString(br.Commit.SHA) {
		if err == nil {
			err = errors.New("GitHub gave no commit")
		}
		return "", d, "its branch " + head + " isn't on GitHub yet (" + err.Error() + ")"
	}
	base := cmpOr(pin.BaseCommit, pin.Base)
	if base == "" {
		var r struct {
			DefaultBranch string `json:"default_branch"`
		}
		if _, err := ghAPI(token, "repos/"+pin.Repo, &r); err != nil || !validWorkBranch(r.DefaultBranch) {
			return br.Commit.SHA, d, "the repo's default branch isn't known"
		}
		base = r.DefaultBranch
	}
	var cmp struct {
		Files []struct {
			Additions int `json:"additions"`
			Deletions int `json:"deletions"`
		} `json:"files"`
	}
	if _, err := ghAPI(token, "repos/"+pin.Repo+"/compare/"+escapeRef(base)+"..."+br.Commit.SHA, &cmp); err != nil {
		return br.Commit.SHA, d, "GitHub's compare: " + err.Error()
	}
	for _, f := range cmp.Files {
		d.Added += f.Additions
		d.Deleted += f.Deletions
	}
	d.Files, d.Known = len(cmp.Files), true
	return br.Commit.SHA, d, ""
}

// escapeRef escapes a branch for a GitHub REST path, keeping its slashes.
func escapeRef(r string) string {
	parts := strings.Split(r, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// guestCandidate is an own-guest agent's branch read in its guest, off GitHub.
func (s *server) guestCandidate(ctx context.Context, cm *threadMeta, pin taskPin, head string) (string, authapi.DiffSize, string) {
	var d authapi.DiffSize
	if cm.WorkDir == "" || (cm.Backend != "local" && cm.Guest == "") || asleepStatus(cm.Status) || cm.Status == "destroyed" {
		return "", d, "its guest isn't running"
	}
	script := `cd ` + shQuote(cm.WorkDir) + ` || exit 10; c=$(git rev-parse --verify -q ` + shQuote("refs/heads/"+head+"^{commit}") + `) || exit 5; echo "rux-commit=$c"; `
	if pin.BaseCommit != "" {
		script += `st=$(git diff --shortstat ` + shQuote(pin.BaseCommit) + `..."$c") && echo "rux-stat=$st" && echo rux-diff=1`
	}
	cctx, cancel := context.WithTimeout(ctx, time.Minute)
	out, err := s.guestSh(cctx, cm, false, script)
	cancel()
	c := markerValue(out, "rux-commit")
	if !shaRe.MatchString(c) {
		return "", d, "git in its guest: " + outputLine(stripMarkers(out), err)
	}
	if strings.Contains(out, "rux-diff=1") {
		d = authapi.ParseDiffStat(markerValue(out, "rux-stat"))
		d.Known = true
	}
	return c, d, ""
}

// ---- the task's ref: built in a worktree of its own, pushed alone ----

// conflictError is an open_pr whose merge conflicts: nothing was changed.
type conflictError struct {
	agent, from, into string
	files             []string
	abortFailed       bool
}

func (e *conflictError) Error() string {
	if e.abortFailed {
		return fmt.Sprintf("merging %s's branch %s onto %s conflicts in %s, and rux couldn't abort the merge cleanly in its pick worktree; the task's checkout and branches weren't touched, and nothing was pushed. Ask %s to merge the base into its branch and resolve it, then ask again",
			e.agent, e.from, e.into, strings.Join(e.files, ", "), e.agent)
	}
	return fmt.Sprintf("merging %s's branch %s onto %s conflicts in %s; the merge was aborted, so nothing changed. Ask %s to merge %s into its branch and resolve it, then ask again",
		e.agent, e.from, e.into, strings.Join(e.files, ", "), e.agent, e.into)
}

// mergeResult is what building the task's ref did.
type mergeResult struct {
	Head string // the commit the task's ref is at now
	How  string // fast forward, merge or up to date
}

// buildTaskRef points the task's ref at the pinned base plus commit, merged in a worktree of its
// own (<checkout>/.rux/pick, made fresh from the base and removed after). The task's checkout,
// its branch and the agents' branches aren't touched. A conflict aborts the merge, checks the
// abort left nothing behind, and is a *conflictError.
func (s *server) buildTaskRef(ctx context.Context, task *thread, agent, from, ref, baseCommit, commit string) (mergeResult, error) {
	tm := task.view()
	if tm.WorkDir == "" {
		return mergeResult{}, errors.New("rux doesn't know the task's checkout")
	}
	if !validWorkBranch(ref) || !shaRe.MatchString(baseCommit) || !shaRe.MatchString(commit) {
		return mergeResult{}, fmt.Errorf("refusing to build %q from %q and %q", ref, baseCommit, commit)
	}
	of := shQuote(tm.WorkDir)
	wt := shQuote(strings.TrimRight(tm.WorkDir, "/") + "/.rux/pick")
	clean := `cd ` + of + `; git worktree remove --force ` + wt + ` >/dev/null 2>&1; rm -rf ` + wt + `; git worktree prune; `
	script := `cd ` + of + ` || exit 10; ` + gitIdentity +
		`git check-ref-format ` + shQuote("refs/heads/"+ref) + ` || exit 6; ` + clean +
		`git worktree add -q --detach ` + wt + ` ` + shQuote(baseCommit) + ` || exit 11; cd ` + wt + ` || exit 11; ` +
		`if git merge-base --is-ancestor ` + shQuote(commit) + ` HEAD; then how=up-to-date; ` +
		`elif git merge --ff-only -q ` + shQuote(commit) + ` >/dev/null 2>&1; then how=fast-forward; ` +
		`elif git $id merge --no-edit -q ` + shQuote(commit) + ` >/dev/null 2>&1; then how=merge; ` +
		`else files=$(git diff --name-only --diff-filter=U | tr '\n' ' '); ` +
		`if git merge --abort >/dev/null 2>&1 && ! git rev-parse -q --verify MERGE_HEAD >/dev/null && [ -z "$(git status --porcelain --untracked-files=no)" ]; then echo rux-aborted=1; else echo rux-abort-failed=1; fi; ` +
		`echo "rux-conflict=${files:-?}"; ` + clean + `exit 3; fi; ` +
		`h=$(git rev-parse HEAD); cd ` + of + ` || exit 10; git update-ref -m 'rux: open_pr' ` + shQuote("refs/heads/"+ref) + ` "$h" || exit 12; ` + clean +
		`echo "rux-head=$h"; echo "rux-merged=$how"`
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	out, err := s.guestSh(cctx, &tm, false, script)
	r := mergeResult{Head: markerValue(out, "rux-head"), How: strings.ReplaceAll(markerValue(out, "rux-merged"), "-", " ")}
	switch {
	case markerValue(out, "rux-conflict") != "":
		return r, &conflictError{agent: agent, from: from, into: "the base (" + shortSHA(baseCommit) + ")", files: strings.Fields(markerValue(out, "rux-conflict")),
			abortFailed: !strings.Contains(out, "rux-aborted=1")}
	case err != nil || r.How == "" || !shaRe.MatchString(r.Head):
		return r, fmt.Errorf("building the task's branch %s from %s failed: %s", ref, from, outputLine(stripMarkers(out), err))
	}
	return r, nil
}

// checkPickRef refuses any branch but the task's own ref for a push, and any of the protected
// ones (the base, main, master, the default branch, the task's branch, an agent's branch) as a
// push or a PR's head.
func (s *server) checkPickRef(task *thread, pin taskPin, ref string, push bool) error {
	tm := task.view()
	if !validWorkBranch(ref) {
		return fmt.Errorf("%q isn't a branch rux pushes", ref)
	}
	protected := map[string]bool{"main": true, "master": true, "HEAD": true}
	for _, b := range []string{pin.Base, pin.Default, pin.TaskBranch, tm.Branch} {
		if b != "" {
			protected[b] = true
		}
	}
	if protected[ref] {
		return fmt.Errorf("refusing to use %s: it's the base, the default branch or the task's own branch", ref)
	}
	if push {
		if ref != taskRef(tm.ID) {
			return fmt.Errorf("refusing to push %s: rux pushes only the task's own branch %s", ref, taskRef(tm.ID))
		}
		for _, c := range s.childrenOf(task) {
			if workBranchOf(c.view()) == ref {
				return fmt.Errorf("refusing to push %s: it's an agent's branch", ref)
			}
		}
	}
	return nil
}

// pickRemoteURL is where the task's ref goes: the pinned GitHub repo, never the checkout's remote.
func (s *server) pickRemoteURL(repo string) string {
	if s.pickRemote != nil {
		return s.pickRemote(repo)
	}
	return githubGitURL + "/" + repo + ".git"
}

// pushTaskRef pushes commit head to the task's ref on the pinned repo, from the task's checkout,
// with the GitHub access rux gives the task's runner. lease is the commit rux pushed the ref at
// before ("" when it never did: the ref mustn't be there); a ref someone else moved is refused.
func (s *server) pushTaskRef(ctx context.Context, task *thread, pin taskPin, ref, head, lease string) error {
	if err := s.checkPickRef(task, pin, ref, true); err != nil {
		return err
	}
	if !repoSlugRe.MatchString(pin.Repo) {
		return fmt.Errorf("the task's repo %q isn't a GitHub owner/name", pin.Repo)
	}
	if !shaRe.MatchString(head) || (lease != "" && !shaRe.MatchString(lease)) {
		return errors.New("refusing to push: no commit")
	}
	m := task.view()
	cred := `"$HOME/.local/bin/rux-runner"`
	env := s.runnerServerVar(guestRuntime(&m)) + `export RUX_CRED_URL="http://$srv/git-credential?thread=` + m.ID + `" RUX_CRED_TOKEN=` + shQuote(m.Token) + `; `
	if m.Backend == "local" {
		_, port, _ := net.SplitHostPort(s.advertise)
		cred = shQuote(s.selfBin)
		env = `export RUX_CRED_URL=` + shQuote("http://127.0.0.1:"+port+"/git-credential?thread="+m.ID) + ` RUX_CRED_TOKEN=` + shQuote(m.Token) + `; `
	}
	dst := "refs/heads/" + ref
	script := env + `cd ` + shQuote(m.WorkDir) + ` || exit 10; ` +
		`GIT_TERMINAL_PROMPT=0 git -c credential.https://github.com.helper=` + shQuote("!"+cred+" git-credential") +
		` push -q --no-verify ` + shQuote("--force-with-lease="+dst+":"+lease) + ` ` + shQuote(s.pickRemoteURL(pin.Repo)) + ` ` + shQuote(head+":"+dst)
	cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	out, err := s.guestSh(cctx, &m, false, script)
	if err != nil {
		return errors.New(outputLine(out, err))
	}
	task.mu.Lock()
	if task.meta.PickPin != nil {
		task.meta.PickPin.Pushed = head
		task.saveMeta()
	}
	task.mu.Unlock()
	return nil
}

// ---- decisions ----

// decisionReq is request_decision's arguments.
type decisionReq struct {
	Question string                   `json:"question"`
	Options  []authapi.DecisionOption `json:"options"`
	Default  string                   `json:"default"`
}

// requestDecision checks a decision, binds its actions, and puts it in front of the user: a card
// in the app (and a notification). It replaces a decision that's waiting.
func (s *server) requestDecision(ctx context.Context, task *thread, req decisionReq) (*authapi.Decision, error) {
	q := strings.TrimSpace(req.Question)
	switch {
	case q == "":
		return nil, errors.New("question is required")
	case len(req.Options) == 0:
		return nil, errors.New("give at least one option (the user can always decline)")
	case len(req.Options) > 8:
		return nil, errors.New("at most 8 options")
	}
	release, err := s.lockPick(ctx, task.meta.ID)
	if err != nil {
		return nil, err
	}
	defer release()
	d := &authapi.Decision{ID: randHex(16), Question: clipText(q, 1000), Default: strings.TrimSpace(req.Default), Created: time.Now().UTC().Format(time.RFC3339)}
	seen := map[string]bool{}
	var pin *taskPin
	for i, o := range req.Options {
		o.ID, o.Label, o.Detail = strings.TrimSpace(o.ID), strings.TrimSpace(o.Label), strings.TrimSpace(o.Detail)
		if o.ID == "" {
			o.ID = fmt.Sprint(i + 1)
		}
		if !optionIDRe.MatchString(o.ID) {
			return nil, fmt.Errorf("option id %q: use 1 to 32 lowercase letters, digits, '_' or '-'", o.ID)
		}
		if seen[o.ID] {
			return nil, fmt.Errorf("option id %q is given twice", o.ID)
		}
		seen[o.ID] = true
		if o.Label == "" {
			return nil, fmt.Errorf("option %s needs a label", o.ID)
		}
		o.Label, o.Detail, o.Does, o.Bind = clipText(o.Label, 160), clipText(o.Detail, 1000), "", nil
		if a := o.Action; a != nil {
			a.Type = strings.TrimSpace(a.Type)
			switch a.Type {
			case "", authapi.ActionNone:
				o.Action = nil
			case authapi.ActionOpenPR:
				if pin == nil {
					p := s.ensurePin(ctx, task)
					pin = &p
				}
				b, err := s.bindPR(ctx, task, *pin, a.Agent)
				if err != nil {
					return nil, fmt.Errorf("option %s: %v", o.ID, err)
				}
				o.Action = &authapi.DecisionAction{Type: a.Type, Agent: b.Agent}
				o.Bind, o.Does = b, bindText(b)
			case authapi.ActionStopAgents:
				if len(a.Names) == 0 {
					return nil, fmt.Errorf("option %s: stop_agents needs names", o.ID)
				}
				var names []string
				for _, n := range a.Names {
					c := s.agentOfTask(task, n)
					if c == nil {
						return nil, fmt.Errorf("option %s: no agent %q in this task", o.ID, n)
					}
					names = append(names, cmpOr(c.view().Name, c.meta.ID))
				}
				o.Action = &authapi.DecisionAction{Type: a.Type, Names: names}
				o.Does = "stops " + strings.Join(names, ", ") + " (their turns are interrupted; their work stays)"
			default:
				return nil, fmt.Errorf(`option %s: action type is "open_pr" (with agent), "stop_agents" (with names) or "none"`, o.ID)
			}
		}
		d.Options = append(d.Options, o)
	}
	if d.Default != "" && !seen[d.Default] {
		return nil, fmt.Errorf("default %q isn't one of the options' ids", d.Default)
	}
	task.mu.Lock()
	replaced := task.meta.Decision
	task.meta.Decision = d
	task.saveMeta()
	task.mu.Unlock()
	if replaced != nil {
		task.event(ruxEv("rux_decision_answer", "id", replaced.ID, "text", "replaced by a newer question: "+clipText(replaced.Question, 200), "replaced", true))
	}
	task.event(ruxEv("rux_decision", "id", d.ID, "text", "asks you: "+clipText(d.Question, 300)))
	s.taskPoke(task.meta.ID)
	if s.hub.active() {
		s.hub.publish(authapi.PackEvent{Type: authapi.EventThreadStatus, Data: s.summaryOf(task)})
	}
	return d, nil
}

// prAgent finds the agent of task an open_pr names (by name or thread id).
func (s *server) prAgent(task *thread, ref string) (*thread, authapi.AgentSummary, error) {
	ref = strings.TrimPrefix(strings.TrimSpace(ref), "@")
	if ref == "" {
		return nil, authapi.AgentSummary{}, errors.New("open_pr needs agent: the agent whose work the PR has")
	}
	c := s.agentOfTask(task, ref)
	if c == nil {
		return nil, authapi.AgentSummary{}, fmt.Errorf("no agent %q in this task", ref)
	}
	c.mu.Lock()
	a := s.agentSummaryLocked(c)
	c.mu.Unlock()
	if a.WorkBranch == "" {
		return nil, a, fmt.Errorf("%s has no branch rux made for it (its workspace is %s, access %s), so there's no work of its own to open a PR from", a.Name, cmpOr(a.Workspace, "unknown"), cmpOr(a.Access, authapi.AccessWrite))
	}
	return c, a, nil
}

// bindPR works out what an open_pr of agent would do now: its commit and the PR's head and base.
func (s *server) bindPR(ctx context.Context, task *thread, pin taskPin, agent string) (*authapi.PRBinding, error) {
	c, a, err := s.prAgent(task, agent)
	if err != nil {
		return nil, err
	}
	cand, err := s.candidateOf(ctx, task, c, pin)
	if err != nil {
		return nil, err
	}
	if cand.Commit == "" {
		why := "rux can't tell its commit"
		if w := c.view().Work; w != nil && w.Error != "" {
			why += " (" + w.Error + ")"
		}
		return nil, fmt.Errorf("%s: %s", a.Name, why)
	}
	b := &authapi.PRBinding{Agent: a.Name, AgentID: a.ID, Commit: cand.Commit, Head: cand.Head, Base: pin.Base, Repo: pin.Repo, Merge: cand.Shared}
	if cand.Shared {
		b.Head = taskRef(task.meta.ID)
	}
	b.PR = pin.Repo != "" && s.gh.enabled() && b.Head != ""
	return b, nil
}

// bindText is what an open_pr does, as the card says it: "opens a PR into main from rux/task-… (impl-a's commit abc1234)".
func bindText(b *authapi.PRBinding) string {
	into := cmpOr(b.Base, "the default branch")
	t := ""
	switch {
	case b.PR:
		t = "opens a PR into " + into + " from " + b.Head
	case b.Merge:
		t = "builds " + b.Head + " from " + into + ", no PR (" + cmpOr(prOffWhy(b), "no GitHub repo") + ")"
	default:
		t = "marks it chosen, no PR"
	}
	t += " (" + b.Agent + "'s commit " + shortSHA(b.Commit)
	if b.Merge {
		t += ", on top of the base in a worktree of its own"
	}
	return t + "); never merged"
}

func prOffWhy(b *authapi.PRBinding) string {
	if b.Repo == "" {
		return "the project isn't a GitHub repo"
	}
	return "GitHub is off on this authority"
}

// answerDecision is the user's answer to the decision id: option's action runs, or with decline
// nothing does. The decision is used up either way; an answer to anything but the decision
// waiting is refused.
func (s *server) answerDecision(ctx context.Context, task *thread, id, option string, decline bool) (*authapi.DecisionOutcome, error) {
	release, err := s.lockPick(ctx, task.meta.ID)
	if err != nil {
		return nil, err
	}
	defer release()
	task.mu.Lock()
	d := task.meta.Decision
	if d == nil || id == "" || subtle.ConstantTimeCompare([]byte(d.ID), []byte(id)) != 1 {
		task.mu.Unlock()
		return nil, errors.New("no such question is waiting for you (it was answered, declined or replaced)")
	}
	var opt *authapi.DecisionOption
	for i := range d.Options {
		if d.Options[i].ID == option {
			opt = &d.Options[i]
		}
	}
	if opt == nil && !decline {
		task.mu.Unlock()
		return nil, fmt.Errorf("%q isn't one of its options", option)
	}
	task.meta.Decision = nil // used up, whatever happens next
	task.saveMeta()
	task.mu.Unlock()
	out := &authapi.DecisionOutcome{ID: d.ID, Question: d.Question, Declined: decline, At: time.Now().UTC().Format(time.RFC3339)}
	if at, err := time.Parse(time.RFC3339, d.Created); err != nil || time.Since(at) > decisionTTL {
		s.recordOutcome(task, out, "the question expired")
		return nil, errors.New("that question waited too long and expired")
	}
	if decline {
		s.recordOutcome(task, out, "")
		s.wake(task.meta.ID, wakePrefix+"The user declined your question \""+clipText(d.Question, 300)+"\" (none of the options). Ask them what they'd like instead; don't ask the same again.")
		return out, nil
	}
	out.Option, out.Label = opt.ID, opt.Label
	if a := opt.Action; a != nil {
		out.Action = a.Type
		switch a.Type {
		case authapi.ActionOpenPR:
			p, err := s.openPRLocked(ctx, task, opt.Bind)
			if err != nil {
				out.Error = err.Error()
			} else {
				out.Result = prText(p)
			}
		case authapi.ActionStopAgents:
			var did []string
			for _, n := range a.Names {
				c := s.agentOfTask(task, n)
				if c == nil {
					did = append(did, n+": gone")
					continue
				}
				did = append(did, n+": "+interruptTurn(c))
			}
			out.Result = "stopped agents (" + strings.Join(did, ", ") + ")"
		}
	}
	s.recordOutcome(task, out, "")
	msg := wakePrefix + "The user answered your question \"" + clipText(d.Question, 300) + "\": " + opt.Label + " (option " + opt.ID + ")."
	switch {
	case out.Error != "":
		msg += " Its action (" + out.Action + ") failed: " + out.Error + ". Tell them, and what you'll do about it."
	case out.Result != "":
		msg += " rux did it: " + out.Result + ". Tell them briefly; never merge."
	}
	s.wake(task.meta.ID, msg)
	return out, nil
}

// recordOutcome keeps how a decision was answered, with a note in the task's log.
func (s *server) recordOutcome(task *thread, out *authapi.DecisionOutcome, expired string) {
	text := "you chose " + out.Label
	switch {
	case expired != "":
		text, out.Error = "the question expired unanswered", expired
	case out.Declined:
		text = "you declined"
	}
	if out.Result != "" {
		text += " · " + out.Result
	}
	if out.Error != "" && expired == "" {
		text += " · " + out.Action + " failed: " + out.Error
	}
	task.mu.Lock()
	task.meta.LastDecision = out
	task.saveMeta()
	task.mu.Unlock()
	task.event(ruxEv("rux_decision_answer", "id", out.ID, "option", out.Option, "declined", out.Declined, "text", clipText(text, 600)))
	s.taskPoke(task.meta.ID)
	if s.hub.active() {
		s.hub.publish(authapi.PackEvent{Type: authapi.EventThreadStatus, Data: s.summaryOf(task)})
	}
}

// openPRLocked opens (or updates) the task's PR from an agent's work as b bound it; the task's
// decision lock is held. It works out the agent's commit again and refuses if it, the head or
// the base moved since. For an agent in the task's guest it builds the task's ref from the pinned
// base and that commit in a worktree of its own and pushes that ref alone; for one with its own
// guest, the branch rux made for it is the head. Then it opens a PR into the pinned base, or
// updates the task's PR when the head is the same and closes the earlier PR with a note when it
// isn't. It never merges.
func (s *server) openPRLocked(ctx context.Context, task *thread, b *authapi.PRBinding) (*authapi.TaskPR, error) {
	if b == nil {
		return nil, errors.New("the option has no PR bound to it")
	}
	c, a, err := s.prAgent(task, b.AgentID)
	if err != nil {
		return nil, err
	}
	pin := s.ensurePin(ctx, task)
	cand, err := s.candidateOf(ctx, task, c, pin)
	if err != nil {
		return nil, err
	}
	head := cand.Head
	if cand.Shared {
		head = taskRef(task.meta.ID)
	}
	if a.ID != b.AgentID || cand.Commit != b.Commit || head != b.Head || pin.Base != b.Base || pin.Repo != b.Repo {
		return nil, fmt.Errorf("%s's work isn't what the question showed any more (its commit is %s now, not %s, or the PR's head or base changed); ask again", a.Name, cmpOr(shortSHA(cand.Commit), "unknown"), shortSHA(b.Commit))
	}
	m := task.view()
	prev := m.PR
	if prev != nil && prev.AgentID == a.ID && prev.Commit == cand.Commit && (prev.PR > 0 || !b.PR) {
		return prev, nil // the same commit again is the same PR
	}
	task.mu.Lock()
	cutShort := task.meta.PickBusy
	task.meta.PickBusy = &pickBusy{Agent: a.Name, By: "user", Started: time.Now().UTC()}
	task.saveMeta()
	task.mu.Unlock()
	defer func() {
		task.mu.Lock()
		task.meta.PickBusy = nil
		task.saveMeta()
		task.mu.Unlock()
	}()
	if cutShort != nil {
		task.event(ruxEv("rux_setup", "text", "the last open_pr (of "+cutShort.Agent+") was cut short; this one starts over from the base"))
	}
	p := &authapi.TaskPR{Agent: a.Name, AgentID: a.ID, Commit: cand.Commit, Base: pin.Base, At: time.Now().UTC().Format(time.RFC3339)}
	if prev != nil && prev.Agent != a.Name {
		p.Previous = prev.Agent
	}
	wantPR := b.PR
	if cand.Shared {
		if pin.BaseCommit == "" {
			return nil, errors.New("rux couldn't pin the task's base commit (its checkout isn't readable now): wake the task and ask again")
		}
		mr, err := s.buildTaskRef(ctx, task, a.Name, cand.Head, head, pin.BaseCommit, cand.Commit)
		if err != nil {
			return nil, err
		}
		p.From, p.Merged, p.Branch, p.Head = cand.Head, mr.How, head, mr.Head
		if wantPR && pin.Repo != "" && s.gh.enabled() {
			if err := s.pushTaskRef(ctx, task, pin, head, mr.Head, pin.Pushed); err != nil {
				p.Error, wantPR = "couldn't push "+head+": "+err.Error(), false
			}
		}
	} else {
		p.Branch, p.Head = head, cand.Commit
		if err := s.checkPickRef(task, pin, head, false); err != nil {
			p.Error, wantPR = err.Error(), false
		}
	}
	if wantPR {
		switch {
		case pin.Repo == "":
			p.Error = "the project isn't a GitHub repo"
		case !s.gh.enabled():
			p.Error = "GitHub is off on this authority"
		case prev != nil && prev.PR > 0 && prev.Branch == head:
			// The same head (the task's ref, rebuilt): its PR now has the new work.
			p.PR, p.PRURL, p.Base = prev.PR, prev.PRURL, prev.Base
			s.notePR(ctx, pin.Repo, prev.PR, "rux: this PR now has "+a.Name+"'s work (commit "+shortSHA(cand.Commit)+"); the branch was rebuilt from the base and that commit.",
				map[string]any{"title": prTitle(&m), "body": prBody(&m, a, p)})
		default:
			n, u, base, err := s.openPR(ctx, pin.Repo, head, pin.Base, prTitle(&m), prBody(&m, a, p))
			if err != nil {
				p.Error = "couldn't open a PR: " + err.Error()
			} else {
				p.PR, p.PRURL, p.Base = n, u, base
				if prev != nil && prev.PR > 0 && prev.PR != n {
					s.closePR(ctx, pin.Repo, prev.PR, fmt.Sprintf("rux: the task's PR is now #%d, with %s's work; closing this one (nothing was merged).", n, a.Name))
				}
			}
		}
	}
	task.mu.Lock()
	task.meta.PR = p
	task.saveMeta()
	task.mu.Unlock()
	task.event(ruxEv("rux_pr", "agent", p.Agent, "id", p.AgentID, "branch", p.Branch, "commit", p.Commit, "pr", p.PR, "pr_url", p.PRURL, "error", p.Error, "text", prText(p)))
	s.taskPoke(task.meta.ID)
	return p, nil
}

// prText is an open_pr's outcome in a sentence: "PR #12 from rux/task-T with impl-a's work".
func prText(p *authapi.TaskPR) string {
	s := ""
	switch {
	case p.PR > 0:
		s = fmt.Sprintf("PR #%d from %s with %s's work (commit %s)", p.PR, p.Branch, p.Agent, shortSHA(p.Commit))
	case p.Merged != "":
		s = fmt.Sprintf("built %s from the base and %s's commit %s (%s), no PR", p.Branch, p.Agent, shortSHA(p.Commit), p.Merged)
	default:
		s = p.Agent + "'s work (commit " + shortSHA(p.Commit) + ") marked chosen, no PR"
	}
	if p.Error != "" {
		s += ": " + p.Error
	}
	if p.Previous != "" {
		s += "; it had " + p.Previous + "'s before"
	}
	return s
}

// decisionText is a waiting decision as the orchestrator and task_results see it.
func decisionText(d *authapi.Decision) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Waiting for the user to answer: %s\n", d.Question)
	for _, o := range d.Options {
		fmt.Fprintf(&b, "  - %s: %s", o.ID, o.Label)
		if o.Does != "" {
			fmt.Fprintf(&b, " (%s)", o.Does)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// handleDecision is POST /api/threads/{id}/decision {"id": ID, "option": OPTION} or
// {"id": ID, "decline": true}: the user's answer to the decision waiting. It's on the owner's
// listener only (friends and review guests can't reach it).
func (s *server) handleDecision(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	var req struct {
		ID, Option string
		Decline    bool
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		httpErr(w, 400, "bad JSON")
		return
	}
	out, err := s.answerDecision(r.Context(), t, req.ID, strings.TrimSpace(req.Option), req.Decline)
	if err != nil {
		httpErr(w, 409, err.Error())
		return
	}
	writeJSONResp(w, 200, out)
}

// ---- GitHub: the PR ----

// notePR comments on PR n and updates its title and body (patch); errors are ignored, since the
// PR stands.
func (s *server) notePR(ctx context.Context, repo string, n int, note string, patch map[string]any) {
	token, err := s.gh.ghToken()
	if err != nil {
		return
	}
	if patch != nil {
		ghSend(ctx, token, "PATCH", fmt.Sprintf("repos/%s/pulls/%d", repo, n), patch, &struct{}{})
	}
	ghSend(ctx, token, "POST", fmt.Sprintf("repos/%s/issues/%d/comments", repo, n), map[string]any{"body": note}, &struct{}{})
}

// closePR closes PR n with a note. It never merges it.
func (s *server) closePR(ctx context.Context, repo string, n int, note string) {
	s.notePR(ctx, repo, n, note, map[string]any{"state": "closed"})
}

func prTitle(m *threadMeta) string { return clipText(cmpOr(m.Title, "rux task "+m.ID), 200) }

// prBody describes the work for the PR: the agent, its result, and how the branch was made.
func prBody(m *threadMeta, a authapi.AgentSummary, p *authapi.TaskPR) string {
	var b strings.Builder
	fmt.Fprintf(&b, "From the rux task **%s**: the work of agent `%s`", cmpOr(m.Title, m.ID), a.Name)
	if a.Model != "" {
		fmt.Fprintf(&b, " (%s)", a.Model)
	}
	b.WriteString(".\n\n")
	if r := a.Result; r != nil {
		b.WriteString(r.Summary + "\n\n")
		for _, f := range r.Fields {
			fmt.Fprintf(&b, "- %s: %s\n", f.Key, authapi.FieldText(f.Value))
		}
	}
	if p.Merged != "" {
		fmt.Fprintf(&b, "\nThis branch is the task's own: the task's base plus `%s` at %s (%s), built by rux in a worktree of its own. ", p.From, shortSHA(p.Commit), p.Merged)
	} else if p.Commit != "" {
		fmt.Fprintf(&b, "\nAt commit %s. ", shortSHA(p.Commit))
	}
	b.WriteString("\nThe other agents' branches are kept. rux never merges the PR: that's yours.\n")
	return b.String()
}

// openPR opens a pull request on repo from head into base (the repo's default branch when ""),
// or finds the open one there already is. It returns its number, URL and base. It never merges.
func (s *server) openPR(ctx context.Context, repo, head, base, title, body string) (int, string, string, error) {
	token, err := s.gh.ghToken()
	if err != nil {
		return 0, "", base, err
	}
	if base == "" {
		var r struct {
			DefaultBranch string `json:"default_branch"`
		}
		if _, err := ghAPI(token, "repos/"+repo, &r); err != nil {
			return 0, "", base, err
		}
		base = r.DefaultBranch
	}
	if base == head {
		return 0, "", base, fmt.Errorf("its branch is %s, the PR's base", head)
	}
	var pr struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
		Message string `json:"message"`
		Errors  []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	code, err := ghPost(ctx, token, "repos/"+repo+"/pulls", map[string]any{"title": title, "head": head, "base": base, "body": body}, &pr)
	if err != nil {
		return 0, "", base, err
	}
	if code == 201 {
		return pr.Number, pr.HTMLURL, base, nil
	}
	msg := pr.Message
	for _, e := range pr.Errors {
		msg += ": " + e.Message
	}
	if code == 422 && strings.Contains(strings.ToLower(msg), "already exists") {
		owner, _, _ := strings.Cut(repo, "/")
		var open []struct {
			Number  int    `json:"number"`
			HTMLURL string `json:"html_url"`
		}
		q := url.Values{"head": {owner + ":" + head}, "base": {base}, "state": {"open"}}
		if _, err := ghAPI(token, "repos/"+repo+"/pulls?"+q.Encode(), &open); err == nil && len(open) > 0 {
			return open[0].Number, open[0].HTMLURL, base, nil
		}
	}
	return 0, "", base, fmt.Errorf("GitHub %d: %s", code, cmpOr(msg, http.StatusText(code)))
}

// ghPost POSTs JSON to a GitHub REST path, decoding the answer (an error's too) into v.
func ghPost(ctx context.Context, token, path string, in, v any) (int, error) {
	return ghSend(ctx, token, "POST", path, in, v)
}

// ghSend sends JSON to a GitHub REST path with method, decoding the answer into v.
func ghSend(ctx context.Context, token, method, path string, in, v any) (int, error) {
	b, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, method, ghRESTURL+strings.TrimPrefix(path, "/"), bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Content-Type", "application/json")
	resp, err := ghClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("GitHub: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	json.Unmarshal(body, v)
	return resp.StatusCode, nil
}
