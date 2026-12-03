package rux

// Where a task's agents work (#53; docs/rux/lead-and-sub-agents.md, "Workspaces").
//
// start_thread gives an agent a workspace and an access, and nothing else about it (its role is
// a label) changes where or how it works:
//
//   - worktree (the default): a git worktree of the task's checkout, <checkout>/.rux/wt/<name>,
//     on its own branch task/<task branch>/<name>, which its runner makes when it first starts;
//   - shared: the task's checkout itself, on the task's branch (agents that take turns on one tree);
//   - none: an empty folder, no checkout (research, reviews of things outside the repo);
//   - own-guest: a guest of its own with its own clone, on a branch rux makes for it.
//
// The first three run in the task's guest (Placement "shared"), each with a runner, a process and
// a transcript of its own. Access write (the default) or read: a read agent's editing tools are
// off and its pushes refused, and a worktree or clone of its own is made unwritable (the task's
// checkout, shared, is left as it is). Read access is never inferred from the role.
//
// Placement is the orchestrator's choice; rux refuses only what can't work (a task with no guest
// or checkout to share, an agent that asks for a size, runtime or authority of its own). Memory is
// advisory: start_thread and the roster warn when the agents' rough needs pass the guest's size,
// and nothing is refused for it. An agent whose engine's CLI the guest lacks gets it installed
// there on demand (provisionShared). A project's agent_workspace_default (auto, worktree, shared or
// own-guest) is the default; auto is worktree when the task has a guest to share, else own-guest.
//
// An open_pr of an agent in the task's guest builds the task's own ref, rux/task-<id>, from the
// pinned base and the agent's commit, in a worktree of its own (decision.go); the task's checkout
// isn't touched. Worktrees are removed when their agent is removed, and with the task.

import (
	"context"
	"errors"
	"fmt"

	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/assets"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// agentShare is where an agent works in its task's guest.
type agentShare struct {
	Mode     string // worktree, shared or none
	Worktree string // worktree: <task checkout>/.rux/wt/<name>; shared: the checkout; none: an empty folder
	Of       string // the task's checkout
	Base     string // the task's branch, which the worktree starts from
	Branch   string // the worktree's branch: task/<task branch>/<name>; "" for a read-only agent
}

// Rough memory needs in a task's guest, for the advisory warning (nothing is refused for them).
const (
	orchestratorMem uint64 = 512 << 20 // the task's own agent
	writerMem       uint64 = 1 << 30   // an agent that writes a checkout: its engine, builds and tests
	readerMem       uint64 = 512 << 20 // read access, or no checkout
	fallbackMem     uint64 = 4 << 30   // a guest whose size rux doesn't know
)

// workspaceOf is m's workspace: start_thread's, or for an agent from before workspaces, worktree
// or own-guest by where it ran; "" for a thread that isn't a task's agent.
func workspaceOf(m *threadMeta) string {
	if m.Workspace != "" {
		return m.Workspace
	}
	switch m.Placement {
	case "shared":
		return authapi.WorkspaceWorktree
	case "own":
		return authapi.WorkspaceOwnGuest
	}
	return ""
}

// accessOf is m's access, as start_thread says it.
func accessOf(m *threadMeta) string {
	if m.ReadOnly {
		return authapi.AccessRead
	}
	return authapi.AccessWrite
}

// memNeed is what an agent in a task's guest roughly needs.
func memNeed(m *threadMeta) uint64 {
	if m.ReadOnly || workspaceOf(m) == authapi.WorkspaceNone {
		return readerMem
	}
	return writerMem
}

// worktreePath is agent name's worktree in the task's checkout.
func worktreePath(checkout, name string) string {
	return strings.TrimRight(checkout, "/") + "/.rux/wt/" + name
}

// worktreeBranch is the branch of agent name's worktree, off the task's branch.
func worktreeBranch(taskBranch, name string) string { return "task/" + taskBranch + "/" + name }

// sharedArgs are the runner's flags for an agent in its task's guest, by its workspace.
func sharedArgs(m *threadMeta) []string {
	var a []string
	switch workspaceOf(m) {
	case authapi.WorkspaceShared:
		a = []string{"--dir", m.Worktree, "--shared-dir"} // the task's checkout: it isn't the agent's to lock
	case authapi.WorkspaceNone:
		a = []string{"--dir", m.Worktree}
	default:
		return worktreeArgs(m)
	}
	if m.ReadOnly {
		a = append(a, "--read-only")
	}
	return a
}

// worktreeArgs are the runner's flags for a worktree agent: its worktree, whose checkout it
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
	Memory  uint64 `json:"memory"` // bytes; rux's default when the guest didn't say
	CPUs    int    `json:"cpus,omitempty"`
	Need    uint64 `json:"need"`    // what its agents roughly need of it (advisory)
	Writers int    `json:"writers"` // agents in it that write a checkout
	Readers int    `json:"readers"` // agents with read access or no checkout
	// Warning says when the agents' rough needs pass the guest's memory; nothing is refused for it.
	Warning string `json:"warning,omitempty"`
}

// guestShareOf sums up what task's guest holds.
func (s *server) guestShareOf(task *thread) guestShare {
	m := task.view()
	g := guestShare{Name: m.Guest, Memory: s.guestMemory(&m), CPUs: m.CPUs, Need: orchestratorMem}
	for _, c := range s.sharersOf(task) {
		cm := c.view()
		if n := memNeed(&cm); n == writerMem {
			g.Writers++
			g.Need += n
		} else {
			g.Readers++
			g.Need += n
		}
	}
	g.Warning = memWarning(g.Memory, g.Need)
	return g
}

// memWarning is the advisory note when need passes the guest's memory.
func memWarning(memory, need uint64) string {
	if need <= memory {
		return ""
	}
	return fmt.Sprintf("the task's guest has %s of memory and its agents may need about %s (roughly 0.5 GiB for the orchestrator, 1 GiB per agent writing a checkout, 0.5 GiB per read or no-checkout agent); they share it, so builds may be slow or run out of memory. Give the project more memory, or start heavy agents with workspace own-guest",
		gibText(memory), gibText(need))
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

// workspaceHelp says what start_thread's workspace takes.
const workspaceHelp = `workspace is "worktree" (its own worktree and branch of your checkout, in your guest), "shared" (your checkout itself, in your guest), "none" (an empty folder in your guest, no checkout) or "own-guest" (a guest of its own)`

// planWorkspace decides where task's new agent works. asked is start_thread's workspace ("" for
// the project's default). It returns the share in the task's guest (nil for a guest of its own),
// a note for start_thread's reply (why it's in a guest of its own, a memory warning), and an
// error when an explicit workspace can't work.
func (s *server) planWorkspace(ctx context.Context, task *thread, asked string, req *createReq) (*agentShare, string, error) {
	mode := asked
	if mode == "" {
		mode = s.projectWorkspaceDefault(req.Project)
	}
	switch mode {
	case authapi.WorkspaceOwnGuest:
		req.Workspace = mode
		return nil, "", nil
	case "auto", authapi.WorkspaceWorktree, authapi.WorkspaceShared, authapi.WorkspaceNone:
	default:
		return nil, "", errors.New(workspaceHelp)
	}
	try := mode
	if try == "auto" {
		try = authapi.WorkspaceWorktree
	}
	if why := s.whyNotShared(task, req, try); why != "" {
		if mode == "auto" {
			req.Workspace = authapi.WorkspaceOwnGuest
			return nil, "It has a guest of its own, since " + why + ".", nil
		}
		return nil, "", fmt.Errorf("workspace %s: %s. Use workspace own-guest for a guest of its own", try, why)
	}
	m := task.view()
	sh := &agentShare{Mode: try, Of: m.WorkDir, Base: m.Branch}
	switch try {
	case authapi.WorkspaceWorktree:
		sh.Worktree = worktreePath(m.WorkDir, req.Name)
		if !req.ReadOnly {
			sh.Branch = worktreeBranch(m.Branch, req.Name)
		}
	case authapi.WorkspaceShared:
		sh.Worktree = m.WorkDir
	case authapi.WorkspaceNone:
		sh.Worktree = noneDir(&m, req.Name)
	}
	req.Workspace = try
	var notes []string
	need := s.guestShareOf(task).Need + memNeed(&threadMeta{ReadOnly: req.ReadOnly, Workspace: try})
	if w := memWarning(s.guestMemory(&m), need); w != "" {
		notes = append(notes, "Note: "+w+".")
	}
	if cli := s.agentCLIOf(req); cli != "" && cli != s.agentCLIOf(&createReq{Engine: m.Engine, Model: m.Model}) && !s.guestHas(ctx, &m, cli) {
		notes = append(notes, "Your guest has no "+cliName(cli)+" yet: rux installs it there before the agent starts (a minute or two).")
	}
	return sh, strings.Join(notes, " "), nil
}

// noneDir is the empty folder of a workspace-none agent in the task's guest: beside the task's
// checkout (not in it, so git doesn't see the checkout from there).
func noneDir(task *threadMeta, name string) string {
	parent := "/tmp"
	if task.WorkDir != "" {
		parent = filepath.Dir(strings.TrimRight(task.WorkDir, "/"))
	}
	return parent + "/rux-" + task.ID + "-" + name
}

// projectWorkspaceDefault is a project's agent_workspace_default, "auto" when it has none.
func (s *server) projectWorkspaceDefault(pid string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.projects[pid]; p != nil && p.AgentWorkspaceDefault != "" {
		return p.AgentWorkspaceDefault
	}
	return "auto"
}

// whyNotShared says what keeps req's agent out of task's guest with workspace mode, or "". Only
// what can't work counts: memory is advisory, and a missing agent CLI is installed.
func (s *server) whyNotShared(task *thread, req *createReq, mode string) string {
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
	case mode != authapi.WorkspaceNone && (m.WorkDir == "" || m.Branch == ""):
		return "rux doesn't know your checkout's folder and branch yet (a thread started before worktrees, or one whose checkout failed)"
	case req.Placement.Authority != "" && req.Placement.Authority != s.authName():
		return "it asked for authority " + req.Placement.Authority
	case req.Runtime != "":
		return "it asked for a " + req.Runtime + " guest"
	case req.CPUs != 0 || req.Memory != "":
		return "it asked for a size of its own"
	case mode == authapi.WorkspaceWorktree && strings.Contains(req.Name, ".."):
		return "its name has \"..\", which a git branch can't"
	}
	return ""
}

// cliName is an agent CLI's product name.
func cliName(cli string) string {
	return cmpOr(map[string]string{"claude": "Claude Code", "codex": "Codex"}[cli], cli)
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
	if m.Worktree == "" || m.WorktreeOf == "" || workspaceOf(&m) != authapi.WorkspaceWorktree || m.Worktree == m.WorktreeOf {
		return // only a worktree of its own goes: never the task's checkout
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
	if workspaceOf(&cm) != authapi.WorkspaceWorktree || cm.ReadOnly || cm.Branch == "" {
		return d, errors.New(d.Agent + " has no branch of its own (workspace " + workspaceOf(&cm) + ", access " + accessOf(&cm) + ")")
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

// installAgentCLI installs agent CLI cli (claude or codex) into guest, the way rox installs a
// guest's agents: its bootstrap's agents stage, run over rox exec. A task's agent whose engine
// the task's guest lacks gets it this way instead of a guest of its own.
func (s *server) installAgentCLI(t *thread, guest, cli string) error {
	if cli != "claude" && cli != "codex" {
		return fmt.Errorf("rux doesn't know how to install %q", cli)
	}
	t.event(ruxEv("rux_setup", "text", "installing "+cliName(cli)+" in the task's guest "+guest+" (it wasn't there)"))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.roxBin, "exec", guest, "--stdin", "--", "bash", "-s", "--", "agents", cli+"=latest")
	cmd.Stdin = strings.NewReader(assets.Bootstrap())
	out, err := cmd.CombinedOutput()
	if err != nil {
		return errors.New(outputLine(string(out), err))
	}
	if out, err := exec.CommandContext(ctx, s.roxBin, "exec", guest, "--", "sh", "-lc", "command -v "+cli).CombinedOutput(); err != nil {
		return errors.New("it still isn't on the PATH: " + outputLine(string(out), err))
	}
	t.event(ruxEv("rux_setup", "text", "installed "+cliName(cli)+" in "+guest))
	return nil
}
