package rux

// Multi-agent threads, phase 3 (#53; docs/rux/lead-and-sub-agents.md): one shared guest per task,
// with a git worktree per agent.
//
// A task's agent runs in the task's guest by default (placement "shared"), with a runner, a
// process and a transcript of its own, as any thread that shares a guest. It works in a git
// worktree of the task's checkout, <checkout>/.rux/wt/<name>, on its own branch
// task/<task branch>/<name>, which its runner makes when it first starts. A read-only agent (a
// reviewer, by default) gets a detached worktree it can't write to or push from.
//
// The guest has to have room: the task's own agent takes 1 GiB of it, each writing agent 2 GiB
// and each read-only one 1 GiB. An agent that doesn't fit, needs an agent CLI the guest lacks, or
// asks for a size, runtime or authority of its own gets its own guest (placement "own") instead,
// and start_thread says why; asked for "shared" explicitly, it's refused.
//
// Picking a shared agent's work merges its branch into the task's branch, in the task's checkout,
// and the PR is the task's. Worktrees are removed when their agent is removed, and with the task.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// agentShare is where a shared agent works in its task's guest.
type agentShare struct {
	Worktree string // <task checkout>/.rux/wt/<name>
	Of       string // the task's checkout
	Base     string // the task's branch, which the worktree starts from
	Branch   string // the worktree's branch: task/<task branch>/<name>; "" for a read-only agent
}

// What a shared guest's memory is reserved for.
const (
	orchestratorMem uint64 = 1 << 30 // the task's own agent
	writerMem       uint64 = 2 << 30 // a writing agent: its engine, builds and tests
	readerMem       uint64 = 1 << 30 // a read-only agent
	fallbackMem     uint64 = 4 << 30 // a guest whose size rux doesn't know
)

// worktreePath is agent name's worktree in the task's checkout.
func worktreePath(checkout, name string) string {
	return strings.TrimRight(checkout, "/") + "/.rux/wt/" + name
}

// worktreeBranch is the branch of agent name's worktree, off the task's branch.
func worktreeBranch(taskBranch, name string) string { return "task/" + taskBranch + "/" + name }

// readOnlyRole: an agent with this role reads by default (reviewers, critics, judges).
func readOnlyRole(role string) bool { return authapi.IsReviewer(authapi.AgentSummary{Role: role}) }

// worktreeArgs are the runner's flags for a shared agent: its worktree, whose checkout it
// belongs to, the branch it starts from and its own branch (or --read-only).
func worktreeArgs(m *threadMeta) []string {
	a := []string{"--dir", m.Worktree, "--worktree-of", m.WorktreeOf}
	if m.WorktreeBase != "" {
		a = append(a, "--worktree-base", m.WorktreeBase)
	}
	if m.ReadOnly {
		return append(a, "--read-only")
	}
	if m.Branch != "" {
		a = append(a, "--branch", m.Branch)
	}
	return a
}

// liveShared reports whether t is a shared agent that still holds a place in its guest.
func liveShared(m *threadMeta) bool {
	return m.Placement == "shared" && !m.Archived && m.Status != "destroyed" && m.Status != "destroying" && m.Status != "failed" && m.Status != "lost"
}

// sharersOf lists the live shared agents in task's guest: on the rox backend every thread with
// the guest (nested agents too), on the local backend the task's own agents.
func (s *server) sharersOf(task *thread) []*thread {
	tm := task.view()
	var out []*thread
	if tm.Guest == "" {
		for _, c := range s.childrenOf(task) {
			if m := c.view(); liveShared(&m) {
				out = append(out, c)
			}
		}
		return out
	}
	for _, t := range s.allThreads() {
		if t == task {
			continue
		}
		if m := t.view(); m.Guest == tm.Guest && liveShared(&m) {
			out = append(out, t)
		}
	}
	return out
}

// guestShare is what a task's guest holds: GET …/agents's "guest", for the roster and the monitor.
type guestShare struct {
	Name    string `json:"name,omitempty"`
	Memory  uint64 `json:"memory"`  // bytes; rux's default when the guest didn't say
	CPUs    int    `json:"cpus,omitempty"`
	Need    uint64 `json:"need"`    // what its agents reserve of it
	Writers int    `json:"writers"` // shared agents with worktrees of their own
	Readers int    `json:"readers"` // read-only shared agents
}

// guestShareOf sums up what task's guest holds.
func (s *server) guestShareOf(task *thread) guestShare {
	m := task.view()
	g := guestShare{Name: m.Guest, Memory: s.guestMemory(&m), CPUs: m.CPUs, Need: orchestratorMem}
	for _, c := range s.sharersOf(task) {
		if c.view().ReadOnly {
			g.Readers++
			g.Need += readerMem
		} else {
			g.Writers++
			g.Need += writerMem
		}
	}
	return g
}

// guestMemory is the memory of m's guest, as rux started it.
func (s *server) guestMemory(m *threadMeta) uint64 {
	if b := memoryBytes(cmpOr(m.Memory, s.memory)); b > 0 {
		return b
	}
	return fallbackMem
}

// gibText shows bytes as GiB: "4 GiB", "1.5 GiB".
func gibText(b uint64) string {
	return strconv.FormatFloat(float64(b)/(1<<30), 'f', -1, 64) + " GiB"
}

// planPlacement decides where task's new agent runs: in the task's guest (a worktree there) or a
// guest of its own. asked is start_thread's placement ("", "shared" or "own"). With "" it's shared
// when it can be and the note says why it isn't; with "shared" what's in the way is an error.
func (s *server) planPlacement(ctx context.Context, task *thread, asked string, req *createReq) (*agentShare, string, error) {
	switch asked {
	case "own":
		return nil, "", nil
	case "", "shared":
	default:
		return nil, "", errors.New(`placement is "shared" (in your guest, in a worktree of your checkout) or "own" (a guest of its own)`)
	}
	why := s.whyNotShared(ctx, task, req)
	if why == "" {
		m := task.view()
		sh := &agentShare{Of: m.WorkDir, Base: m.Branch, Worktree: worktreePath(m.WorkDir, req.Name)}
		if !req.ReadOnly {
			sh.Branch = worktreeBranch(m.Branch, req.Name)
		}
		return sh, "", nil
	}
	if asked == "shared" {
		return nil, "", fmt.Errorf("placement shared: %s. Use placement \"own\" for a guest of its own", why)
	}
	return nil, "It has its own guest, since " + why + ".", nil
}

// whyNotShared says what keeps req's agent out of task's guest, or "".
func (s *server) whyNotShared(ctx context.Context, task *thread, req *createReq) string {
	m := task.view()
	switch {
	case m.Kind != "" || task.authority != "":
		return "only a task's agents share its guest (a manager's or the lead's workers get their own)"
	case m.Backend != "local" && m.Guest == "":
		return "your thread has no guest to share"
	case m.Backend == "local" && s.backend != "local":
		return "your thread runs on the host, unsandboxed"
	case asleepStatus(m.Status) || m.Status == "lost" || m.Status == "failed" || m.Status == "destroyed" || m.Status == "destroying":
		return "your guest is " + m.Status
	case m.WorkDir == "" || m.Branch == "":
		return "rux doesn't know your checkout's folder and branch yet (a thread started before worktrees, or one whose checkout failed)"
	case req.Placement.Authority != "" && req.Placement.Authority != s.authName():
		return "it asked for authority " + req.Placement.Authority
	case req.Runtime != "":
		return "it asked for a " + req.Runtime + " guest"
	case req.CPUs != 0 || req.Memory != "":
		return "it asked for a size of its own"
	case strings.Contains(req.Name, ".."):
		return "its name has \"..\", which a git branch can't"
	}
	if cli := s.agentCLIOf(req); cli != "" && cli != s.agentCLIOf(&createReq{Engine: m.Engine, Model: m.Model}) && !s.guestHas(ctx, &m, cli) {
		name := map[string]string{"claude": "Claude Code", "codex": "Codex"}[cli]
		return "your guest has no " + cmpOr(name, cli) + " (it was started for " + cmpOr(s.agentOf(m.Model), "claude") + ")"
	}
	g := s.guestShareOf(task)
	need := g.Need + writerMem
	if req.ReadOnly {
		need = g.Need + readerMem
	}
	if need > g.Memory {
		return fmt.Sprintf("your guest has %s of memory and its agents would need %s with this one (1 GiB for you, 2 GiB per writing agent, 1 GiB per read-only one); give the project more memory to keep more agents in one guest",
			gibText(g.Memory), gibText(need))
	}
	return ""
}

// agentCLIOf is the agent CLI a request runs: claude or codex; "" for the harness, which needs none.
func (s *server) agentCLIOf(req *createReq) string {
	if req.Engine == "harness" {
		return ""
	}
	if req.Provider == "codex" {
		return "codex"
	}
	return s.agentOf(req.Model)
}

// guestHas reports whether m's guest has command cli.
func (s *server) guestHas(ctx context.Context, m *threadMeta, cli string) bool {
	if m.Backend == "local" {
		_, err := exec.LookPath(cli)
		return err == nil
	}
	_, err := s.guestSh(ctx, m, true, "command -v "+shQuote(cli))
	return err == nil
}

// guestSh runs a shell script in m's guest (on this host for the local backend) and returns its
// output. login runs it in a login shell, for the agents' PATH.
func (s *server) guestSh(ctx context.Context, m *threadMeta, login bool, script string) (string, error) {
	flag := "-c"
	if login {
		flag = "-lc"
	}
	var cmd *exec.Cmd
	if m.Backend == "local" {
		cmd = exec.CommandContext(ctx, "sh", flag, script)
	} else {
		if m.Guest == "" {
			return "", errors.New("no guest")
		}
		cmd = exec.CommandContext(ctx, s.roxBin, "exec", m.Guest, "--", "sh", flag, script)
	}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(ansiRe.ReplaceAllString(string(out), "")), err
}

// gitIdentity makes git commit as rux when the guest has no identity of its own.
const gitIdentity = `id=""; git config user.email >/dev/null 2>&1 || id="-c user.name=rux -c user.email=rux@users.noreply.github.com"; `

// removeWorktree removes a shared agent's worktree, once the agent is removed. A writer's
// uncommitted changes are committed to its branch first, so its work stays there; its branch is
// kept. A worktree whose changes can't be committed is left alone.
func (s *server) removeWorktree(t *thread) {
	m := t.view()
	if m.Worktree == "" || m.WorktreeOf == "" {
		return
	}
	wt, of := shQuote(m.Worktree), shQuote(m.WorktreeOf)
	script := `cd ` + of + ` 2>/dev/null || exit 0; ` + gitIdentity +
		`if [ -d ` + wt + ` ]; then chmod -R u+w ` + wt + ` 2>/dev/null; `
	if !m.ReadOnly {
		script += `if [ -n "$(git -C ` + wt + ` status --porcelain)" ]; then git -C ` + wt + ` add -A && git -C ` + wt + ` $id commit -q -m ` +
			shQuote("rux: "+cmpOr(m.Name, m.ID)+"'s uncommitted work when it was removed") + ` && echo rux-saved=1 || { echo rux-unsaved=1; exit 3; }; fi; `
	}
	script += `git worktree remove --force ` + wt + `; fi; git worktree prune; echo rux-removed=1`
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := s.guestSh(ctx, &m, false, script)
	switch {
	case strings.Contains(out, "rux-unsaved=1"):
		t.event(ruxEv("rux_error", "text", "kept the worktree "+m.Worktree+": its uncommitted changes couldn't be committed to "+m.Branch+" ("+outputLine(out, err)+")"))
	case err != nil:
		t.event(ruxEv("rux_error", "text", "couldn't remove the worktree "+m.Worktree+": "+outputLine(out, err)))
	case strings.Contains(out, "rux-removed=1"):
		text := "removed the worktree " + m.Worktree
		if m.Branch != "" && !m.ReadOnly {
			text += "; branch " + m.Branch + " keeps its work"
		}
		if strings.Contains(out, "rux-saved=1") {
			text += " (its uncommitted changes were committed there first)"
		}
		t.event(ruxEv("rux_setup", "text", text))
	}
}

// endSharedAgents ends task's shared agents when the task's runner or guest goes: they're
// archived, and on the local backend their runners stop and their worktrees are removed (in a
// guest, they go with it).
func (s *server) endSharedAgents(task *thread, why string) {
	for _, c := range s.childrenOf(task) {
		m := c.view()
		if m.Placement != "shared" || m.Archived && m.Status == "destroyed" {
			continue
		}
		if m.Backend == "local" {
			s.stopLocal(c)
			s.removeWorktree(c)
		}
		c.mu.Lock()
		c.meta.Archived = true
		c.saveMeta()
		c.setStatusLocked("destroyed")
		c.mu.Unlock()
		c.event(ruxEv("rux_setup", "text", why+", and this agent with it"))
	}
}

// sharedBusy reports whether one of task's shared agents is doing something, so its guest
// mustn't sleep.
func (s *server) sharedBusy(task *thread) bool {
	for _, c := range s.sharersOf(task) {
		c.mu.Lock()
		busy := len(c.outbox) > 0 || c.meta.Status != "idle" && !asleepStatus(c.meta.Status)
		id := c.meta.ID
		c.mu.Unlock()
		if busy || s.tools.activeFor(id) {
			return true
		}
	}
	return false
}

// sleepShared marks task's shared agents asleep with it: their runners stopped with the guest.
func (s *server) sleepShared(task *thread) {
	for _, c := range s.sharersOf(task) {
		c.mu.Lock()
		if c.meta.Status == "idle" {
			c.meta.Connected = false
			c.setStatusLocked("asleep")
		}
		c.mu.Unlock()
	}
}

// wakeShared starts a shared agent's runner again once its task's guest is up: it wakes the task
// if it's asleep, then waits for the guest.
func (s *server) wakeShared(t *thread, m threadMeta) error {
	if p := s.get(m.Parent); p != nil {
		s.wakeIfAsleep(p)
	}
	deadline := time.Now().Add(3 * time.Minute)
	for {
		var rec struct{ Phase string }
		if err := runJSON(30*time.Second, &rec, s.roxBin, "inspect", m.Guest, "--json"); err == nil && rec.Phase == "ready" {
			break
		}
		if time.Now().After(deadline) {
			return errors.New("its task's guest " + m.Guest + " didn't start")
		}
		time.Sleep(3 * time.Second)
	}
	script := s.runnerScript(&m, guestRuntime(&m), runnerLog(&m))
	if out, err := exec.Command(s.roxBin, "exec", m.Guest, "--", "sh", "-c", script).CombinedOutput(); err != nil {
		return errors.New("couldn't restart the runner: " + outputLine(string(out), err))
	}
	return nil
}

// ---- picking a shared agent's work: a merge into the task's branch ----

// conflictError is a pick whose merge conflicts: nothing was changed.
type conflictError struct {
	agent, from, into string
	files             []string
}

func (e *conflictError) Error() string {
	return fmt.Sprintf("merging %s's branch %s into %s conflicts in %s; the merge was aborted, so nothing changed. Ask %s to merge %s into its branch and resolve it (or resolve it in the task's checkout), then pick again",
		e.agent, e.from, e.into, strings.Join(e.files, ", "), e.agent, e.into)
}

// taskPRBranch is the branch a task's picked work goes on when the task works on the PR's base
// itself: rux/<title>-<id>.
func taskPRBranch(m *threadMeta) string {
	b := slug(m.Title)
	if len(b) > 40 {
		b = strings.Trim(b[:40], "-")
	}
	id := m.ID
	if len(id) > 6 {
		id = id[len(id)-6:]
	}
	return "rux/" + cmpOr(b, "task") + "-" + id
}

// mergeResult is what a pick's merge did.
type mergeResult struct {
	Branch string // the task's branch the work went into
	How    string // fast-forward, merge or up to date
}

// mergePick merges agent c's worktree branch into the task's branch, in the task's checkout. When
// the task works on the PR's base itself (base; "" for the remote's default), the work goes on a
// new branch, taskPRBranch, checked out there instead: rux never commits to the base. A conflict
// aborts the merge and is a *conflictError.
func (s *server) mergePick(ctx context.Context, task, c *thread, base string) (mergeResult, error) {
	tm, cm := task.view(), c.view()
	from, name := cm.Branch, cmpOr(cm.Name, cm.ID)
	if tm.WorkDir == "" {
		return mergeResult{}, errors.New("rux doesn't know the task's checkout")
	}
	nb := shQuote(taskPRBranch(&tm))
	script := `cd ` + shQuote(tm.WorkDir) + ` || exit 10; ` + gitIdentity +
		`if [ -d ` + shQuote(cm.Worktree) + ` ] && [ -n "$(git -C ` + shQuote(cm.Worktree) + ` status --porcelain)" ]; then echo rux-dirty=1; exit 4; fi; ` +
		`cur=$(git symbolic-ref --short -q HEAD || true); base=` + shQuote(base) + `; ` +
		`[ -n "$base" ] || base=$(git symbolic-ref --short -q refs/remotes/origin/HEAD 2>/dev/null | sed 's#^origin/##'); ` +
		`if [ -z "$cur" ] || [ "$cur" = "$base" ]; then ` +
		`if git show-ref --verify -q refs/heads/` + nb + `; then git checkout -q ` + nb + ` || exit 11; else git checkout -q -b ` + nb + ` || exit 11; fi; cur=` + nb + `; fi; ` +
		`echo "rux-branch=$cur"; ` +
		`if git merge-base --is-ancestor ` + shQuote(from) + ` HEAD; then echo rux-merged=up-to-date; exit 0; fi; ` +
		`if git merge --ff-only -q ` + shQuote(from) + ` >/dev/null 2>&1; then echo rux-merged=fast-forward; exit 0; fi; ` +
		`if git $id merge --no-edit -q ` + shQuote(from) + `; then echo rux-merged=merge; exit 0; fi; ` +
		`files=$(git diff --name-only --diff-filter=U | tr '\n' ' '); ` +
		`if [ -n "$files" ]; then git merge --abort; echo "rux-conflict=$files"; exit 3; fi; exit 12`
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	out, err := s.guestSh(ctx, &tm, false, script)
	r := mergeResult{Branch: markerValue(out, "rux-branch"), How: strings.ReplaceAll(markerValue(out, "rux-merged"), "-", " ")}
	if r.Branch != "" && r.Branch != tm.Branch {
		task.mu.Lock()
		task.meta.Branch = r.Branch
		task.saveMeta()
		task.mu.Unlock()
	}
	switch {
	case strings.Contains(out, "rux-dirty=1"):
		return r, fmt.Errorf("%s has uncommitted changes in its worktree %s: ask it to commit them, then pick again", name, cm.Worktree)
	case markerValue(out, "rux-conflict") != "":
		return r, &conflictError{agent: name, from: from, into: cmpOr(r.Branch, tm.Branch), files: strings.Fields(markerValue(out, "rux-conflict"))}
	case err != nil || r.How == "":
		return r, fmt.Errorf("merging %s into the task's branch failed: %s", from, outputLine(stripMarkers(out), err))
	}
	return r, nil
}

// pushTaskBranch pushes the task's branch from its checkout, with the GitHub access rux gives the
// task's runner.
func (s *server) pushTaskBranch(ctx context.Context, task *thread, branch string) error {
	m := task.view()
	cred := `"$HOME/.local/bin/rux-runner"`
	env := s.runnerServerVar(guestRuntime(&m)) + `export RUX_CRED_URL="http://$srv/git-credential?thread=` + m.ID + `" RUX_CRED_TOKEN=` + shQuote(m.Token) + `; `
	if m.Backend == "local" {
		_, port, _ := net.SplitHostPort(s.advertise)
		cred = shQuote(s.selfBin)
		env = `export RUX_CRED_URL=` + shQuote("http://127.0.0.1:"+port+"/git-credential?thread="+m.ID) + ` RUX_CRED_TOKEN=` + shQuote(m.Token) + `; `
	}
	script := env + `cd ` + shQuote(m.WorkDir) + ` || exit 10; git remote get-url origin >/dev/null 2>&1 || { echo "the task's checkout has no remote origin"; exit 5; }; ` +
		`GIT_TERMINAL_PROMPT=0 git -c credential.https://github.com.helper=` + shQuote("!"+cred+" git-credential") + ` push -q -u origin ` + shQuote(branch)
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	out, err := s.guestSh(ctx, &m, false, script)
	if err != nil {
		return errors.New(outputLine(out, err))
	}
	return nil
}

// markerValue finds "key=value" on a line of out.
func markerValue(out, key string) string {
	for _, l := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), key+"="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// stripMarkers drops the rux-…= lines from a script's output.
func stripMarkers(out string) string {
	var keep []string
	for _, l := range strings.Split(out, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "rux-") {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

// ---- an agent's diff, from its worktree branch ----

// agentDiff is GET /api/threads/{id}/agents/{name}/diff.
type agentDiff struct {
	Agent       string `json:"agent"`
	Branch      string `json:"branch"`
	Base        string `json:"base"`
	Stat        string `json:"stat"`
	Patch       string `json:"patch"`
	Uncommitted string `json:"uncommitted,omitempty"` // git status --short in its worktree
	Truncated   bool   `json:"truncated,omitempty"`
}

const maxPatch = 400 << 10

// handleAgentDiff is GET /api/threads/{id}/agents/{name}/diff: a shared agent's branch against the
// task's branch it started from, read in the task's guest.
func (s *server) handleAgentDiff(w http.ResponseWriter, r *http.Request) {
	task := s.get(r.PathValue("id"))
	if task == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	c := s.agentOfTask(task, r.PathValue("name"))
	if c == nil {
		httpErr(w, 404, "no such agent in this task")
		return
	}
	d, err := s.diffOf(r.Context(), task, c)
	if err != nil {
		httpErr(w, 409, err.Error())
		return
	}
	writeJSONResp(w, 200, d)
}

func (s *server) diffOf(ctx context.Context, task, c *thread) (agentDiff, error) {
	tm, cm := task.view(), c.view()
	d := agentDiff{Agent: cmpOr(cm.Name, cm.ID), Branch: cm.Branch, Base: cm.WorktreeBase}
	if cm.Placement != "shared" || cm.Worktree == "" {
		return d, errors.New(d.Agent + " has a guest of its own; its diff is on GitHub once it pushes")
	}
	if cm.ReadOnly || cm.Branch == "" {
		return d, errors.New(d.Agent + " is read-only: it has no branch of its own")
	}
	if asleepStatus(tm.Status) || cm.Status == "destroyed" {
		return d, errors.New("the task's guest isn't running; open the task to wake it")
	}
	rng := shQuote(cm.WorktreeBase + "..." + cm.Branch)
	of := shQuote(cmpOr(cm.WorktreeOf, tm.WorkDir))
	script := `cd ` + of + ` || exit 10; git diff --stat=100 ` + rng + `; echo rux-patch=; git diff --no-color ` + rng + ` | head -c ` + strconv.Itoa(maxPatch+1) +
		`; echo; echo rux-status=; git -C ` + shQuote(cm.Worktree) + ` status --short 2>/dev/null | head -n 200`
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := s.guestSh(ctx, &tm, false, script)
	if err != nil {
		return d, errors.New("git diff in the task's guest: " + outputLine(out, err))
	}
	stat, rest, _ := strings.Cut(out, "rux-patch=")
	patch, status, _ := strings.Cut(rest, "rux-status=")
	d.Stat, d.Patch, d.Uncommitted = strings.TrimSpace(stat), strings.Trim(patch, "\n"), strings.TrimSpace(status)
	if len(d.Patch) > maxPatch {
		d.Patch, d.Truncated = d.Patch[:maxPatch], true
	}
	return d, nil
}

// worktreeShown is a worktree path as the UI shows it: under ~ when it's in a home folder.
func worktreeShown(p string) string {
	for _, home := range []string{"/root/", "/home/", "/Users/"} {
		if strings.HasPrefix(p, home) {
			rest := strings.TrimPrefix(p, home)
			if home != "/root/" {
				if _, after, ok := strings.Cut(rest, "/"); ok {
					rest = after
				} else {
					return p
				}
			}
			return filepath.ToSlash("~/" + rest)
		}
	}
	return p
}
