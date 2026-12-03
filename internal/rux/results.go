package rux

// A task's results (#53; docs/rux/lead-and-sub-agents.md, "Results"). Each agent ends with
// report_result: a summary and whatever fields, links and files it chooses. The results view puts
// them side by side (authapi.BuildResults): a column per agent, a row per field any of them
// reported, plus links, files, the diff rux reads from git for an agent with a branch of its own,
// cost and time. Nothing here assumes what the agents were for; the orchestrator (and the skill
// it follows) decides what to do with the results, and asks the user with request_decision.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// taskResults assembles a task's results view.
func (s *server) taskResults(task *thread) authapi.TaskResults {
	r := s.rosterOf(task)
	m := task.view()
	repo, base := s.projectTarget(&m)
	if p := m.PickPin; p != nil {
		repo, base = p.Repo, p.Base
	}
	res := authapi.BuildResults(authapi.ResultsInput{Task: m.ID, Agents: r.Agents, PR: m.PR, Repo: repo, Base: base})
	if m.PickPin != nil {
		res.BaseCommit = m.PickPin.BaseCommit
	}
	for _, c := range res.Columns {
		if c.Agent.Workspace == authapi.WorkspaceWorktree {
			res.TaskRef = taskRef(m.ID)
		}
	}
	if d := m.Decision; d != nil {
		if at, err := time.Parse(time.RFC3339, d.Created); err == nil && time.Since(at) <= decisionTTL {
			res.Decision = d
		}
	}
	res.Last = m.LastDecision
	res.Busy = s.picking(m.ID)
	return res
}

// handleResults is GET /api/threads/{id}/results: the task's results view.
func (s *server) handleResults(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	writeJSONResp(w, 200, s.taskResults(t))
}

// noteWork works out agent c's commit and diff size (its Work) once it reports, for the results;
// best effort, for an agent with a branch rux made for it.
func (s *server) noteWork(ctx context.Context, c *thread) {
	m := c.view()
	task := s.get(m.Parent)
	if task == nil || workBranchOf(m) == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	s.candidateOf(ctx, task, c, s.ensurePin(ctx, task))
	c.mu.Lock()
	s.rosterChanged(c)
	c.mu.Unlock()
}

// resultsText is the results view as text, for task_results.
func resultsText(r authapi.TaskResults) string {
	var b strings.Builder
	if len(r.Columns) == 0 {
		b.WriteString("No agent of this task has reported a result yet (agents call report_result when they finish).\n")
	}
	for _, c := range r.Columns {
		a := c.Agent
		fmt.Fprintf(&b, "\n%s (%s", a.Name, engineOfSummary(a))
		if a.Model != "" {
			b.WriteString(" · " + a.Model)
		}
		if a.Role != "" {
			b.WriteString(" · " + a.Role)
		}
		b.WriteString(")")
		if c.PR {
			b.WriteString(" · in the task's PR")
		}
		b.WriteString("\n")
		if c.Working {
			b.WriteString("  still working, no result yet\n")
		} else {
			res := a.Result
			fmt.Fprintf(&b, "  %s: %s\n", cmpOr(res.Status, "reported"), strings.ReplaceAll(res.Summary, "\n", " "))
			for _, f := range res.Fields {
				fmt.Fprintf(&b, "  %s: %s\n", f.Key, strings.ReplaceAll(authapi.FieldText(f.Value), "\n", " "))
			}
			for _, l := range res.Links {
				fmt.Fprintf(&b, "  link: %s %s\n", l.Title, l.URL)
			}
			for _, f := range res.Files {
				if f.File != "" {
					fmt.Fprintf(&b, "  file: %s (shared as %s; view_file reads it)\n", f.Path, f.File)
				} else {
					fmt.Fprintf(&b, "  file: %s (not shared: %s)\n", f.Path, f.Error)
				}
			}
			if res.Branch != "" && res.Branch != a.WorkBranch {
				fmt.Fprintf(&b, "  branch (as it reported it): %s\n", res.Branch)
			}
		}
		fmt.Fprintf(&b, "  workspace: %s, %s", cmpOr(a.Workspace, "-"), cmpOr(a.Access, authapi.AccessWrite))
		if a.WorkBranch != "" {
			fmt.Fprintf(&b, " · branch %s", a.WorkBranch)
			if a.Work != nil && a.Work.Commit != "" {
				fmt.Fprintf(&b, " at %s", shortSHA(a.Work.Commit))
			}
		}
		b.WriteString("\n")
		if c.Diff.Known {
			fmt.Fprintf(&b, "  diff (rux read it from git): +%d -%d in %d files\n", c.Diff.Added, c.Diff.Deleted, c.Diff.Files)
		}
		cost := fmt.Sprintf("cost %s est.", usdText(a.Cost))
		if a.Usage != nil && covered(a.Usage.Plan) {
			cost += " (covered by plan)"
		}
		fmt.Fprintf(&b, "  %s · %s tokens · %s\n", cost, tokText(a.Tokens), (time.Duration(c.ElapsedMS) * time.Millisecond).Round(time.Second))
	}
	b.WriteString("\n")
	if r.PR != nil {
		b.WriteString("The task's PR: " + prText(r.PR) + ". Never merge: that's the user's.\n")
	}
	if r.Decision != nil {
		b.WriteString(decisionText(r.Decision))
	} else if l := r.Last; l != nil {
		if l.Declined {
			fmt.Fprintf(&b, "The user declined your last question (%s).\n", l.Question)
		} else {
			fmt.Fprintf(&b, "The user answered your last question (%s): %s.\n", l.Question, l.Label)
		}
	}
	fmt.Fprintf(&b, "Link the results for the user as [the results](rux:thread/%s).", r.Task)
	return b.String()
}

// engineOfSummary is an agent's engine as start_thread names them.
func engineOfSummary(a authapi.AgentSummary) string {
	switch a.Engine {
	case "codex", "harness":
		return a.Engine
	}
	return "claude-code"
}

// clipList keeps at most n items of l, each at most w characters.
func clipList(l []string, n, w int) []string {
	var out []string
	for _, x := range l {
		if x = strings.TrimSpace(x); x != "" && len(out) < n {
			out = append(out, clipText(x, w))
		}
	}
	return out
}

// shareResultFiles shares the files an agent named in report_result: each path, in its workspace
// (relative to it, or absolute inside it), is read from its guest and stored as a shared file of
// the agent's thread, as `rux share` would. A file that can't be shared says why.
func (s *server) shareResultFiles(ctx context.Context, t *thread, paths []string) []authapi.ResultFile {
	if len(paths) == 0 {
		return nil
	}
	m := t.view()
	dir := strings.TrimRight(cmpOr(m.WorkDir, m.Worktree), "/")
	name := cmpOr(m.Name, m.ID)
	var out []authapi.ResultFile
	for _, p := range paths {
		f := authapi.ResultFile{Path: p}
		full, err := workspacePath(dir, p)
		if err == nil {
			var data []byte
			if data, err = s.readGuestFile(ctx, t, &m, dir, full); err == nil {
				f.File, f.URL, err = s.shareAssetBytes(t, data, path.Base(full), "with "+name+"'s result")
			}
		}
		if err != nil {
			f.Error = err.Error()
		}
		out = append(out, f)
	}
	return out
}

// workspacePath is p in the workspace dir: relative to it, or absolute inside it.
func workspacePath(dir, p string) (string, error) {
	if dir == "" {
		return "", errors.New("rux doesn't know your workspace's folder yet")
	}
	p = strings.TrimSpace(p)
	full := path.Clean(p)
	if !path.IsAbs(full) {
		full = path.Join(dir, full)
	}
	if full != dir && !strings.HasPrefix(full, dir+"/") {
		return "", fmt.Errorf("it's outside your workspace %s", dir)
	}
	if full == dir {
		return "", errors.New("that's your workspace's folder, not a file")
	}
	return full, nil
}

// guestFileScript prints the regular file $2 if, with every symlink resolved, it is inside the
// folder $1; at most N bytes. realpath -e is GNU's; macOS's realpath fails on a missing path.
const guestFileScript = `rp() { realpath -e "$1" 2>/dev/null || realpath "$1" 2>/dev/null; }
d=$(rp "$1") && [ -d "$d" ] || { echo "rux can't find your workspace's folder" >&2; exit 3; }
f=$(rp "$2") && [ -e "$f" ] || { echo "no such file" >&2; exit 3; }
case "$f" in "$d"/*) ;; *) echo "it's outside your workspace $1" >&2; exit 3 ;; esac
[ -f "$f" ] || { echo "it isn't a regular file" >&2; exit 3; }
exec head -c "$3" "$f"
`

// readGuestFile reads the file p, in the workspace dir of m's guest (on this host for the local
// backend), up to the shared-file limit. Symlinks are followed only while they stay inside the
// workspace, and only regular files are read.
func (s *server) readGuestFile(ctx context.Context, t *thread, m *threadMeta, dir, p string) ([]byte, error) {
	var data []byte
	var err error
	if m.Backend == "local" {
		data, err = readLocalWorkspaceFile(localWorkRoot(t, m), dir, p)
	} else {
		if m.Guest == "" {
			return nil, errors.New("no guest")
		}
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(cctx, s.roxBin, "exec", m.Guest, "--", "sh", "-c", guestFileScript, "sh", dir, p, strconv.Itoa(maxAssetBytes+1))
		var stderr strings.Builder
		cmd.Stderr = &stderr
		data, err = cmd.Output()
		if err != nil {
			return nil, errors.New(outputLine(stderr.String(), err))
		}
	}
	if err != nil {
		return nil, err
	}
	if len(data) > maxAssetBytes {
		return nil, fmt.Errorf("it's over the %d MB limit", maxAssetBytes>>20)
	}
	return data, nil
}

// shareAssetBytes stores data as a shared file of t; it returns the file's name and URL.
func (s *server) shareAssetBytes(t *thread, data []byte, name, caption string) (string, string, error) {
	tmp, err := os.CreateTemp("", "rux-share-*")
	if err != nil {
		return "", "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	tmp.Close()
	if err != nil {
		return "", "", err
	}
	u, err := s.storeAsset(t, tmp.Name(), name, caption, true)
	if err != nil {
		return "", "", err
	}
	file, _ := url.PathUnescape(path.Base(u))
	return file, u, nil
}

// localWorkRoot is the folder provisionLocal started t's local runner in: rux chose it, unlike
// the folder the runner reports working in.
func localWorkRoot(t *thread, m *threadMeta) string {
	if m.Worktree != "" && m.Placement == "shared" {
		return m.Worktree
	}
	return filepath.Join(t.dir, "work")
}

// relInside is p relative to base when it is inside base (or base itself), comparing as given
// and with base's symlinks resolved, since a runner may report either.
func relInside(base, p string) (string, bool) {
	try := func(b string) (string, bool) {
		rel, err := filepath.Rel(b, p)
		if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", false
		}
		return rel, true
	}
	if rel, ok := try(base); ok {
		return rel, true
	}
	if real, err := filepath.EvalSymlinks(base); err == nil && real != base {
		return try(real)
	}
	return "", false
}

// readLocalWorkspaceFile reads the regular file p in the workspace dir, both inside root, through
// an os.Root for dir: a symlink can't lead out of it, and FIFOs and devices aren't read.
func readLocalWorkspaceFile(root, dir, p string) ([]byte, error) {
	relDir, ok := relInside(root, dir)
	if !ok {
		return nil, fmt.Errorf("your workspace %s isn't in the folder rux made for you", dir)
	}
	relFile, ok := relInside(dir, p)
	if !ok || relFile == "." {
		return nil, fmt.Errorf("it's outside your workspace %s", dir)
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, errors.New("rux can't find your workspace's folder")
	}
	defer r.Close()
	if relDir != "." {
		sub, err := r.OpenRoot(relDir)
		if err != nil {
			return nil, errors.New("rux can't find your workspace's folder")
		}
		defer sub.Close()
		r = sub
	}
	st, err := r.Stat(relFile)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errors.New("no such file")
		}
		return nil, fmt.Errorf("it's outside your workspace %s", dir)
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("it isn't a regular file")
	}
	// Non-blocking, in case it was swapped for a FIFO since the Stat.
	f, err := r.OpenFile(relFile, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errors.New("no such file")
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("it isn't a regular file")
	}
	return io.ReadAll(io.LimitReader(f, maxAssetBytes+1))
}
