package rux

// Picking a task's result safely (docs/rux/lead-and-sub-agents.md, "Picking"). results.go has the
// compare view and the pick itself; this file has what a pick rests on:
//
//   - Consent. Only the user picks: in the app, the TUI or the API (POST /api/threads/{id}/pick,
//     on the owner's listener), or by confirming a pick the orchestrator asked for with
//     pick_result. That ask is a PickApproval, bound to the agent, its commit and what the pick
//     will do (the PR's head and base); the user's tap uses it up. Nothing an agent writes (its
//     messages, its events) counts as consent. Auto-pick, a project setting, picks without asking
//     only on evidence rux worked out itself.
//   - Pins. When a task starts its first agent, rux pins the repo, the base branch and the base's
//     commit. Every pick of the task goes to that repo and that base.
//   - Refs. An agent works on a branch rux made for it (its worktree's, or rux/<task>/<name> in a
//     guest of its own); a pick's PR comes from there, never from a branch a report names. A
//     shared agent's pick is built on the task's own ref, rux/task-<id>, in a worktree of its own
//     (never the task's checkout): the pinned base plus the agent's commit. rux pushes only that
//     ref, to https://github.com/<repo>.git, with an explicit refspec, and refuses any other
//     (the base, main, master, the default branch, the task's branch, an agent's branch).
//   - Evidence. The agent's commit and its diff's size come from git, not from its report. Tests
//     an agent reports are advisory; rux runs them itself (in a fresh worktree of each commit) only
//     when every candidate reported the same plain command.
//   - One at a time. A task's picks are serialized (a lock per task, and a persisted "pick under
//     way"), the same commit picked twice is the same pick, and picking again rebuilds the task's
//     ref from the base and the new commit: the PR from it is updated, or the earlier PR (from
//     another branch) is closed with a note. rux never merges a PR.

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// taskPin is what a task's picks are pinned to, from when its first agent started.
type taskPin struct {
	Repo       string    `json:"repo,omitempty"`        // owner/name on GitHub; "" when it isn't
	Base       string    `json:"base,omitempty"`        // the PR's base branch; "" for the repo's default
	BaseCommit string    `json:"base_commit,omitempty"` // the base's commit then, from the task's checkout
	Default    string    `json:"default,omitempty"`     // the repo's default branch, when the checkout knew it
	TaskBranch string    `json:"task_branch,omitempty"` // the task checkout's branch then
	Pushed     string    `json:"pushed,omitempty"`      // the commit rux last pushed the task's ref at
	At         time.Time `json:"at"`
}

// pickBusy is a pick under way, saved with the task.
type pickBusy struct {
	Agent   string    `json:"agent"`
	By      string    `json:"by"`
	Started time.Time `json:"started"`
}

// pickRequest is a pick to make.
type pickRequest struct {
	Agent  string // name or thread id
	By     string // user or auto
	Asked  string // who asked, for a confirmed approval: orchestrator or auto
	Reason string
	PR     bool
	// Commit is the agent's commit the picker saw; the pick is refused if it moved. "" takes the
	// current one.
	Commit string
	// Approval is the confirmed approval: its head, base and PR must still be what the pick does.
	Approval *authapi.PickApproval
}

// approvalTTL is how long a pick waits for the user's confirmation.
const approvalTTL = 24 * time.Hour

// taskRef is the task's own branch a shared agent's pick is built on.
func taskRef(taskID string) string { return "rux/task-" + taskID }

// agentWorkBranch is the branch rux makes for a task's agent with a guest of its own.
func agentWorkBranch(taskID, name string) string { return "rux/" + taskID + "/" + name }

var (
	refSafeRe  = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	repoSlugRe = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)
	shaRe      = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
	// simpleCmdRe is a test command rux runs itself: words, no shell syntax.
	simpleCmdRe = regexp.MustCompile(`^[A-Za-z0-9 ._/:=,+@%-]+$`)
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
	if m.Placement == "shared" && m.Name != "" && m.WorktreeBase != "" {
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

// ---- serializing picks ----

// lockPick takes task's pick lock, waiting for a pick under way; the func releases it.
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

// picking reports whether a pick of task is under way.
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
// evidence. For a shared agent it reads the task's checkout (refusing uncommitted work); for one
// with its own guest it asks GitHub for its branch (or, off GitHub, its guest).
func (s *server) candidateOf(ctx context.Context, task, c *thread, pin taskPin) (candidate, error) {
	tm, cm := task.view(), c.view()
	name := cmpOr(cm.Name, cm.ID)
	cand := candidate{Head: workBranchOf(cm)}
	ev := authapi.PickEvidence{Base: pin.BaseCommit, At: time.Now().UTC().Format(time.RFC3339)}
	var err error
	switch {
	case cand.Head == "":
		ev.Error = name + " has no branch rux made for it"
	case cm.Placement == "shared" && cm.Worktree != "":
		cand.Shared = true
		of := cmpOr(cm.WorktreeOf, tm.WorkDir)
		script := `cd ` + shQuote(of) + ` || exit 10; ` +
			`if [ -d ` + shQuote(cm.Worktree) + ` ] && [ -n "$(git -C ` + shQuote(cm.Worktree) + ` status --porcelain)" ]; then echo rux-dirty=1; exit 4; fi; ` +
			`c=$(git rev-parse --verify -q ` + shQuote("refs/heads/"+cand.Head+"^{commit}") + `) || { echo rux-nobranch=1; exit 5; }; echo "rux-commit=$c"; `
		if pin.BaseCommit != "" {
			script += `st=$(git diff --shortstat ` + shQuote(pin.BaseCommit) + `..."$c") || exit 7; echo "rux-stat=$st"; echo rux-diff=1`
		}
		cctx, cancel := context.WithTimeout(ctx, time.Minute)
		out, gerr := s.guestSh(cctx, &tm, false, script)
		cancel()
		switch {
		case strings.Contains(out, "rux-dirty=1"):
			err = fmt.Errorf("%s has uncommitted changes in its worktree %s: ask it to commit them, then pick again", name, cm.Worktree)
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
	if old := c.meta.Evidence; old != nil && old.Tests != nil && old.Tests.Commit == cand.Commit && cand.Commit != "" {
		ev.Tests = old.Tests // rux's test run of this very commit stands
	}
	c.meta.Evidence = &ev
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
	if code, err := ghAPI(token, "repos/"+pin.Repo+"/branches/"+escapeRef(head), &br); err != nil || !shaRe.MatchString(br.Commit.SHA) {
		if err == nil {
			err = fmt.Errorf("GitHub %d", code)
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
	if code, err := ghAPI(token, "repos/"+pin.Repo+"/compare/"+escapeRef(base)+"..."+br.Commit.SHA, &cmp); err != nil {
		return br.Commit.SHA, d, fmt.Sprintf("GitHub's compare (%d): %v", code, err)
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

// conflictError is a pick whose merge conflicts: nothing was changed.
type conflictError struct {
	agent, from, into string
	files             []string
	abortFailed       bool
}

func (e *conflictError) Error() string {
	if e.abortFailed {
		return fmt.Sprintf("merging %s's branch %s onto %s conflicts in %s, and rux couldn't abort the merge cleanly in its pick worktree; the task's checkout and branches weren't touched, and nothing was pushed. Ask %s to merge the base into its branch and resolve it, then pick again",
			e.agent, e.from, e.into, strings.Join(e.files, ", "), e.agent)
	}
	return fmt.Sprintf("merging %s's branch %s onto %s conflicts in %s; the merge was aborted, so nothing changed. Ask %s to merge %s into its branch and resolve it, then pick again",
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
		`h=$(git rev-parse HEAD); cd ` + of + ` || exit 10; git update-ref -m 'rux: the task pick' ` + shQuote("refs/heads/"+ref) + ` "$h" || exit 12; ` + clean +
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

// ---- approvals: the user's confirmation ----

// requestPick asks the user to confirm picking agent: a PickApproval bound to its commit and what
// the pick will do, shown as a card in the app (and a notification). It replaces one waiting.
func (s *server) requestPick(ctx context.Context, task *thread, agent, reason, asked string) (*authapi.PickApproval, error) {
	release, err := s.lockPick(ctx, task.meta.ID)
	if err != nil {
		return nil, err
	}
	defer release()
	c, a, err := s.pickableAgent(task, agent)
	if err != nil {
		return nil, err
	}
	pin := s.ensurePin(ctx, task)
	cand, err := s.candidateOf(ctx, task, c, pin)
	if err != nil {
		return nil, err
	}
	if cand.Commit == "" {
		ev := c.view().Evidence
		why := "rux can't tell its commit"
		if ev != nil && ev.Error != "" {
			why += " (" + ev.Error + ")"
		}
		return nil, fmt.Errorf("%s: %s; the user can still pick in [the results](rux:thread/%s)", a.Name, why, task.meta.ID)
	}
	ap := &authapi.PickApproval{ID: randHex(16), Agent: a.Name, AgentID: a.ID, Commit: cand.Commit, Base: pin.Base, Repo: pin.Repo,
		Merge: cand.Shared, Reason: clipText(strings.TrimSpace(reason), 500), Asked: asked, Created: time.Now().UTC().Format(time.RFC3339)}
	ap.Head = cand.Head
	if cand.Shared {
		ap.Head = taskRef(task.meta.ID)
	}
	ap.PR = pin.Repo != "" && s.gh.enabled() && ap.Head != ""
	task.mu.Lock()
	task.meta.PickApproval = ap
	task.saveMeta()
	task.mu.Unlock()
	text := "confirm the pick: " + approvalText(ap)
	task.event(ruxEv("rux_pick_needed", "text", text, "why", "confirm", "agent", ap.Agent, "commit", ap.Commit))
	s.taskPoke(task.meta.ID)
	if s.hub.active() {
		s.hub.publish(authapi.PackEvent{Type: authapi.EventThreadStatus, Data: s.summaryOf(task)})
	}
	return ap, nil
}

// approvalText is what a pick waiting for confirmation will do: "impl-a (commit abc1234 · opens a
// PR into main from rux/task-…)".
func approvalText(ap *authapi.PickApproval) string {
	t := ap.Agent + " (commit " + shortSHA(ap.Commit)
	into := cmpOr(ap.Base, "the default branch")
	switch {
	case ap.PR:
		t += " · opens a PR into " + into + " from " + ap.Head
	case ap.Merge:
		t += " · builds " + ap.Head + " from " + into + ", no PR"
	default:
		t += " · marks it chosen, no PR"
	}
	return t + ")"
}

// confirmPick is the user's answer to a pick waiting for confirmation (id is its approval's):
// the approval is used up either way; confirmed, the pick is made as approved, or refused if the
// agent's commit (or what the pick would do) changed since.
func (s *server) confirmPick(ctx context.Context, task *thread, id string, decline bool) (*authapi.TaskPick, error) {
	release, err := s.lockPick(ctx, task.meta.ID)
	if err != nil {
		return nil, err
	}
	defer release()
	task.mu.Lock()
	ap := task.meta.PickApproval
	if ap == nil || id == "" || subtle.ConstantTimeCompare([]byte(ap.ID), []byte(id)) != 1 {
		task.mu.Unlock()
		return nil, errors.New("no such pick is waiting for you (it was confirmed, declined or replaced): pick in the compare view")
	}
	task.meta.PickApproval = nil // used up, whatever happens next
	task.saveMeta()
	task.mu.Unlock()
	if at, err := time.Parse(time.RFC3339, ap.Created); err != nil || time.Since(at) > approvalTTL {
		return nil, errors.New("that pick waited too long and expired: pick in the compare view")
	}
	if decline {
		task.event(ruxEv("rux_pick_declined", "agent", ap.Agent, "text", "you declined picking "+ap.Agent))
		s.taskPoke(task.meta.ID)
		s.wake(task.meta.ID, wakePrefix+"The user declined picking "+ap.Agent+". Ask them what they'd like instead; don't ask again for the same pick.")
		return nil, nil
	}
	p, err := s.pickLocked(ctx, task, pickRequest{Agent: ap.AgentID, By: "user", Asked: ap.Asked, Reason: ap.Reason, PR: ap.PR, Commit: ap.Commit, Approval: ap})
	if err == nil && ap.Asked == "orchestrator" {
		s.wake(task.meta.ID, wakePrefix+"The user confirmed: "+pickText(p)+". Tell them briefly; never merge.")
	}
	return p, err
}

// ---- tests rux runs itself ----

// verifyTimeout bounds one test run rux does itself.
var verifyTimeout = 10 * time.Minute

// verifyTests runs the tests of task's candidates itself when it simply and safely can: every
// candidate is a shared agent (its commit is in the task's checkout) and reported the same plain
// command (no shell syntax). Each runs in a fresh worktree of the agent's commit, with a timeout,
// and its outcome (the exit status) is kept as the agent's evidence. It says why not, or "".
func (s *server) verifyTests(ctx context.Context, task *thread, cands map[*thread]candidate) string {
	cmd := ""
	for c, cand := range cands {
		m := c.view()
		if !cand.Shared || cand.Commit == "" {
			return "rux runs the tests itself only for agents in the task's guest"
		}
		if m.Result == nil || m.Result.Tests == nil || strings.TrimSpace(m.Result.Tests.Cmd) == "" {
			return cmpOr(m.Name, m.ID) + " didn't report its test command"
		}
		k := strings.Join(strings.Fields(m.Result.Tests.Cmd), " ")
		if cmd == "" {
			cmd = k
		} else if k != cmd {
			return "the agents reported different test commands"
		}
	}
	if cmd == "" || len(cmd) > 200 || !simpleCmdRe.MatchString(cmd) {
		return "the test command isn't a plain one rux runs itself"
	}
	tm := task.view()
	for c, cand := range cands {
		m := c.view()
		if ev := m.Evidence; ev != nil && ev.Tests != nil && ev.Tests.Commit == cand.Commit && ev.Tests.Cmd == cmd {
			continue
		}
		name := cmpOr(m.Name, m.ID)
		var argv []string
		for _, w := range strings.Fields(cmd) {
			argv = append(argv, shQuote(w))
		}
		of := shQuote(tm.WorkDir)
		if !validWorkBranch(name) || strings.Contains(name, "/") {
			return "rux can't run the tests of an agent named " + strconv.Quote(name)
		}
		wtPath := strings.TrimRight(tm.WorkDir, "/") + "/.rux/verify/" + name
		wt, log := shQuote(wtPath), shQuote(wtPath+".log")
		secs := strconv.Itoa(int(verifyTimeout / time.Second))
		clean := `cd ` + of + `; git worktree remove --force ` + wt + ` >/dev/null 2>&1; rm -rf ` + wt + `; git worktree prune; `
		script := `cd ` + of + ` || exit 10; ` + clean + `mkdir -p "$(dirname ` + wt + `)"; git worktree add -q --detach ` + wt + ` ` + shQuote(cand.Commit) + ` || exit 11; cd ` + wt + ` || exit 11; ` +
			`if command -v timeout >/dev/null 2>&1; then timeout ` + secs + ` ` + strings.Join(argv, " ") + ` >` + log + ` 2>&1 </dev/null; else ` + strings.Join(argv, " ") + ` >` + log + ` 2>&1 </dev/null; fi; ` +
			`code=$?; tail -n 30 ` + log + `; rm -f ` + log + `; ` + clean + `echo "rux-exit=$code"`
		cctx, cancel := context.WithTimeout(ctx, verifyTimeout+time.Minute)
		out, _ := s.guestSh(cctx, &tm, false, script)
		cancel()
		code, err := strconv.Atoi(markerValue(out, "rux-exit"))
		if err != nil {
			return "rux couldn't run " + name + "'s tests: " + outputLine(stripMarkers(out), nil)
		}
		vt := &authapi.VerifiedTests{Cmd: cmd, Commit: cand.Commit, Pass: code == 0, Exit: code, Output: clipText(stripMarkers(out), 2000), At: time.Now().UTC().Format(time.RFC3339)}
		c.mu.Lock()
		if c.meta.Evidence != nil && c.meta.Evidence.Commit == cand.Commit {
			c.meta.Evidence.Tests = vt
			c.saveMeta()
		}
		c.mu.Unlock()
	}
	return ""
}

// pickableAgent finds the agent of task a pick names (by name or thread id), refusing reviewers.
func (s *server) pickableAgent(task *thread, ref string) (*thread, authapi.AgentSummary, error) {
	c := s.agentOfTask(task, ref)
	if c == nil {
		return nil, authapi.AgentSummary{}, fmt.Errorf("no agent %q in this task", ref)
	}
	c.mu.Lock()
	a := s.agentSummaryLocked(c)
	c.mu.Unlock()
	if authapi.IsReviewer(a) {
		return nil, a, fmt.Errorf("%s is a reviewer: pick one of the agents whose work it reviewed", a.Name)
	}
	return c, a, nil
}
