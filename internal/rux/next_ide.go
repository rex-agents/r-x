package rux

// The IDE endpoints for the /next app: the access registry, a thread workspace's files (list,
// read, write) and terminals (a shell in a thread's guest, or on the host) over a WebSocket.
// They're on the app mux, which only the allowed user reaches (userOnly; friends get friendApp).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/creack/pty"
)

const (
	ideMaxFile  = 2 << 20 // bytes the editor reads or writes
	ideMaxList  = 20000   // paths a listing returns
	ideMaxTerms = 16      // terminals open at once
)

var ideTerms atomic.Int32

// routesNextIDE registers the IDE endpoints for the /next app: files, terminal, access registry.
func (s *server) routesNextIDE(app *http.ServeMux) {
	app.HandleFunc("GET /api/next/access", s.handleNextAccess)
	app.HandleFunc("GET /api/next/files", s.handleNextFiles)
	app.HandleFunc("GET /api/next/file", s.handleNextFileGet)
	app.HandleFunc("PUT /api/next/file", s.handleNextFilePut)
	app.HandleFunc("GET /api/next/term", s.handleNextTerm)
}

// ideRelPath checks a path the browser sent: relative to the workspace, no "..", no NUL. It
// returns it cleaned, with forward slashes.
func ideRelPath(p string) (string, error) {
	if p == "" || strings.ContainsRune(p, 0) || strings.Contains(p, "\\") {
		return "", errors.New("invalid path")
	}
	if strings.HasPrefix(p, "/") {
		return "", errors.New("the path must be relative to the workspace")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", errors.New("the path can't leave the workspace")
		}
	}
	c := path.Clean(p)
	if c == "." || c == "" {
		return "", errors.New("that's the workspace's folder, not a file")
	}
	return c, nil
}

type ideAccessEntry struct {
	Kind     string `json:"kind"` // host or thread
	ID       string `json:"id"`
	Title    string `json:"title"`
	Role     string `json:"role,omitempty"` // lead, manager, "" for a worker
	Project  string `json:"project,omitempty"`
	Status   string `json:"status,omitempty"`
	Backend  string `json:"backend,omitempty"`
	Guest    string `json:"guest,omitempty"`
	WorkDir  string `json:"work_dir,omitempty"`
	Files    bool   `json:"files"`
	Terminal bool   `json:"terminal"`
	Note     string `json:"note,omitempty"` // why a capability is off
}

// ideWorkDir is the folder a thread's runner works in: as it reported (rux_checkout), else
// where the runner puts it by its own rule (runner.go: rox's checkout, else ~/work/<repo name>,
// else ~/work/scratch). Threads from before WorkDir was recorded only have the rule; rox guests'
// home is /home/workspace.
func ideWorkDir(m *threadMeta) string {
	if d := strings.TrimRight(cmpOr(cmpOr(m.WorkDir, m.Worktree), m.Checkout), "/"); d != "" {
		return d
	}
	if m.Backend == "local" || m.Guest == "" {
		return ""
	}
	name := "scratch"
	if m.Repo != "" {
		name = projectName(m.Repo)
	}
	return "/home/workspace/work/" + name
}

func ideRoleRank(kind string) int {
	switch kind {
	case "lead":
		return 0
	case "manager":
		return 1
	}
	return 2
}

func (s *server) handleNextAccess(w http.ResponseWriter, r *http.Request) {
	host, _ := os.Hostname()
	out := []ideAccessEntry{{Kind: "host", ID: "host", Title: cmpOr(s.authName(), host), Backend: host, Terminal: true}}
	var ts []ideAccessEntry
	for _, t := range s.allThreads() {
		m := t.view()
		if m.Status == "destroyed" || m.Status == "destroying" || m.Archived {
			continue
		}
		local := m.Backend == "local"
		if !local && m.Guest == "" {
			continue
		}
		e := ideAccessEntry{Kind: "thread", ID: m.ID, Title: cmpOr(m.Title, cmpOr(m.Name, m.ID)), Role: m.Kind, Project: m.Project, Status: m.Status,
			Backend: m.Backend, Guest: m.Guest, WorkDir: ideWorkDir(&m), Terminal: true}
		e.Files = e.WorkDir != ""
		if !e.Files {
			e.Note = "its workspace folder isn't known yet"
		}
		ts = append(ts, e)
	}
	sort.SliceStable(ts, func(i, j int) bool {
		if a, b := ideRoleRank(ts[i].Role), ideRoleRank(ts[j].Role); a != b {
			return a < b
		}
		return ts[i].Title < ts[j].Title
	})
	writeJSONResp(w, 200, map[string]any{"entries": append(out, ts...)})
}

// ideThread is the thread a request names, with its workspace folder.
func (s *server) ideThread(w http.ResponseWriter, id string) (*thread, threadMeta, string, bool) {
	t := s.get(id)
	if t == nil {
		httpErr(w, 404, "no such thread")
		return nil, threadMeta{}, "", false
	}
	m := t.view()
	if m.Status == "destroyed" {
		httpErr(w, 404, "that thread is gone")
		return nil, m, "", false
	}
	dir := ideWorkDir(&m)
	if dir == "" {
		httpErr(w, 409, "rux doesn't know this thread's workspace folder yet")
		return nil, m, "", false
	}
	if m.Backend != "local" && m.Guest == "" {
		httpErr(w, 409, "this thread has no guest yet")
		return nil, m, "", false
	}
	return t, m, dir, true
}

// ---- listing ----

const ideListScript = `cd "$1" 2>/dev/null || { echo "rux can't find the workspace's folder" >&2; exit 3; }
if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  git ls-files -co --exclude-standard -z 2>/dev/null | head -c 8000000
else
  find . \( -name .git -o -name node_modules \) -prune -o -type f -print0 2>/dev/null | head -c 8000000
fi`

// idePaths turns NUL-separated listing output into clean relative paths, at most ideMaxList.
func idePaths(out []byte) ([]string, bool) {
	var ps []string
	truncated := false
	for _, b := range bytes.Split(out, []byte{0}) {
		p := strings.TrimPrefix(string(b), "./")
		if p == "" || !utf8.ValidString(p) {
			continue
		}
		if len(ps) >= ideMaxList {
			truncated = true
			break
		}
		ps = append(ps, p)
	}
	sort.Strings(ps)
	return ps, truncated
}

func (s *server) handleNextFiles(w http.ResponseWriter, r *http.Request) {
	t, m, dir, ok := s.ideThread(w, r.URL.Query().Get("thread"))
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	var paths []string
	var truncated bool
	var err error
	if m.Backend == "local" {
		paths, truncated, err = listLocalWorkspace(ctx, localWorkRoot(t, &m), dir)
	} else {
		cmd := exec.CommandContext(ctx, s.roxBin, "exec", m.Guest, "--", "sh", "-c", ideListScript, "sh", dir)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		var out []byte
		if out, err = cmd.Output(); err != nil {
			err = errors.New(outputLine(stderr.String(), err))
		} else {
			paths, truncated = idePaths(out)
		}
	}
	if err != nil {
		httpErr(w, 502, err.Error())
		return
	}
	if paths == nil {
		paths = []string{}
	}
	writeJSONResp(w, 200, map[string]any{"root": dir, "paths": paths, "truncated": truncated})
}

// listLocalWorkspace lists dir (inside root) with git when it's a repo, else by walking it.
func listLocalWorkspace(ctx context.Context, root, dir string) ([]string, bool, error) {
	if _, ok := relInside(root, dir); !ok {
		return nil, false, fmt.Errorf("the workspace %s isn't in the folder rux made for it", dir)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return nil, false, errors.New("rux can't find the workspace's folder")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		cmd := exec.CommandContext(ctx, "git", "-C", dir, "ls-files", "-co", "--exclude-standard", "-z")
		if out, err := cmd.Output(); err == nil {
			ps, tr := idePaths(out)
			return ps, tr, nil
		}
	}
	var ps []string
	truncated := false
	err := fs.WalkDir(os.DirFS(dir), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if n := d.Name(); p != "." && (n == ".git" || n == "node_modules") {
				return fs.SkipDir
			}
			return nil
		}
		if len(ps) >= ideMaxList {
			truncated = true
			return fs.SkipAll
		}
		ps = append(ps, p)
		return nil
	})
	sort.Strings(ps)
	return ps, truncated, err
}

// ---- reading ----

type ideFile struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	Size     int    `json:"size"`
	Binary   bool   `json:"binary,omitempty"`
	TooLarge bool   `json:"too_large,omitempty"`
}

func ideFileOf(rel string, data []byte) ideFile {
	f := ideFile{Path: rel, Size: len(data)}
	switch {
	case len(data) > ideMaxFile:
		f.TooLarge = true
	case isBinary(data):
		f.Binary = true
	default:
		f.Content = string(data)
	}
	return f
}

// isBinary says data looks like something other than UTF-8 text: a NUL, or invalid UTF-8 in its
// first 8000 bytes (allowing for a character cut at the end).
func isBinary(b []byte) bool {
	head := b
	if len(head) > 8000 {
		head = head[:8000]
		for i := 0; i < 3 && len(head) > 0 && !utf8.Valid(head); i++ {
			head = head[:len(head)-1]
		}
	}
	return bytes.IndexByte(head, 0) >= 0 || !utf8.Valid(head)
}

func (s *server) handleNextFileGet(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rel, err := ideRelPath(q.Get("path"))
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	t, m, dir, ok := s.ideThread(w, q.Get("thread"))
	if !ok {
		return
	}
	var data []byte
	if m.Backend == "local" {
		data, err = readLocalIDEFile(localWorkRoot(t, &m), dir, rel)
	} else {
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, s.roxBin, "exec", m.Guest, "--", "sh", "-c", guestFileScript, "sh", dir, dir+"/"+rel, fmt.Sprint(ideMaxFile+1))
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if data, err = cmd.Output(); err != nil {
			err = errors.New(outputLine(stderr.String(), err))
		}
	}
	if err != nil {
		httpErr(w, 404, err.Error())
		return
	}
	writeJSONResp(w, 200, ideFileOf(rel, data))
}

// ideRoot opens the workspace dir (inside root) as an os.Root, so no symlink leads out of it.
func ideRoot(root, dir string) (*os.Root, error) {
	if _, ok := relInside(root, dir); !ok {
		return nil, fmt.Errorf("the workspace %s isn't in the folder rux made for it", dir)
	}
	rt, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errors.New("rux can't find the workspace's folder")
	}
	return rt, nil
}

func readLocalIDEFile(root, dir, rel string) ([]byte, error) {
	rt, err := ideRoot(root, dir)
	if err != nil {
		return nil, err
	}
	defer rt.Close()
	f, err := rt.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errors.New("no such file")
		}
		return nil, errors.New("it's outside the workspace")
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("it isn't a regular file")
	}
	return io.ReadAll(io.LimitReader(f, ideMaxFile+1))
}

// ---- writing ----

// ideWriteScript writes stdin to the file $2 if its folder, with every symlink resolved, is inside
// the workspace $1, and it is a regular file or doesn't exist yet. A symlink is followed only
// while it stays inside.
const ideWriteScript = `rp() { realpath -e "$1" 2>/dev/null || realpath "$1" 2>/dev/null; }
d=$(rp "$1") && [ -d "$d" ] || { echo "rux can't find the workspace's folder" >&2; exit 3; }
p=$(rp "$(dirname "$2")") && [ -d "$p" ] || { echo "its folder doesn't exist" >&2; exit 3; }
case "$p/" in "$d"/*) ;; *) echo "it's outside the workspace" >&2; exit 3 ;; esac
f="$p/$(basename "$2")"
if [ -L "$f" ]; then t=$(rp "$f") || { echo "it's a broken link" >&2; exit 3; }; case "$t" in "$d"/*) f=$t ;; *) echo "it's outside the workspace" >&2; exit 3 ;; esac; fi
[ ! -e "$f" ] || [ -f "$f" ] || { echo "it isn't a regular file" >&2; exit 3; }
cat > "$f"`

func (s *server) handleNextFilePut(w http.ResponseWriter, r *http.Request) {
	var req struct{ Thread, Path, Content string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, ideMaxFile*2+4096)).Decode(&req); err != nil {
		httpErr(w, 400, "expected {thread, path, content} (2 MB at most)")
		return
	}
	if len(req.Content) > ideMaxFile {
		httpErr(w, 413, "the file is over the 2 MB limit")
		return
	}
	rel, err := ideRelPath(req.Path)
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	t, m, dir, ok := s.ideThread(w, req.Thread)
	if !ok {
		return
	}
	if m.Backend == "local" {
		err = writeLocalIDEFile(localWorkRoot(t, &m), dir, rel, []byte(req.Content))
	} else {
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, s.roxBin, "exec", m.Guest, "--stdin", "--", "sh", "-c", ideWriteScript, "sh", dir, dir+"/"+rel)
		cmd.Stdin = strings.NewReader(req.Content)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if err = cmd.Run(); err != nil {
			err = errors.New(outputLine(stderr.String(), err))
		}
	}
	if err != nil {
		httpErr(w, 409, err.Error())
		return
	}
	writeJSONResp(w, 200, map[string]any{"ok": true, "path": rel, "size": len(req.Content)})
}

func writeLocalIDEFile(root, dir, rel string, data []byte) error {
	rt, err := ideRoot(root, dir)
	if err != nil {
		return err
	}
	defer rt.Close()
	if parent := path.Dir(rel); parent != "." {
		if st, err := rt.Stat(parent); err != nil || !st.IsDir() {
			return errors.New("its folder doesn't exist")
		}
	}
	if st, err := rt.Stat(rel); err == nil && !st.Mode().IsRegular() {
		return errors.New("it isn't a regular file")
	}
	f, err := rt.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NONBLOCK, 0o644)
	if err != nil {
		return errors.New("it's outside the workspace")
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ---- terminals ----

// termCommand is what a terminal target runs: argv, the folder, a label, and a line typed first.
func (s *server) termCommand(target string) (argv []string, dir, label, first string, err error) {
	if target == "host" {
		sh := cmpOr(os.Getenv("SHELL"), "/bin/zsh")
		home, _ := os.UserHomeDir()
		host, _ := os.Hostname()
		return []string{sh, "-l"}, home, "host " + host, "", nil
	}
	id, ok := strings.CutPrefix(target, "thread:")
	if !ok || id == "" {
		return nil, "", "", "", errors.New("target is host or thread:ID")
	}
	t := s.get(id)
	if t == nil {
		return nil, "", "", "", errors.New("no such thread")
	}
	m := t.view()
	if m.Status == "destroyed" {
		return nil, "", "", "", errors.New("that thread is gone")
	}
	wd := ideWorkDir(&m)
	if m.Backend == "local" {
		sh := cmpOr(os.Getenv("SHELL"), "/bin/zsh")
		root := localWorkRoot(t, &m)
		if _, ok := relInside(root, wd); wd == "" || !ok {
			wd = root
		}
		return []string{sh, "-l"}, wd, cmpOr(m.Title, m.ID) + " (on this host)", "", nil
	}
	if m.Guest == "" {
		return nil, "", "", "", errors.New("this thread has no guest yet")
	}
	if wd != "" {
		first = " cd -- " + shQuote(wd) + " 2>/dev/null; clear\r"
	}
	return []string{s.roxBin, "shell", m.Guest}, "", "guest " + m.Guest, first, nil
}

type termCtl struct {
	Type string `json:"type"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

func (s *server) handleNextTerm(w http.ResponseWriter, r *http.Request) {
	argv, dir, label, first, err := s.termCommand(r.URL.Query().Get("target"))
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	if ideTerms.Add(1) > ideMaxTerms {
		ideTerms.Add(-1)
		httpErr(w, 429, "too many terminals are open")
		return
	}
	defer ideTerms.Add(-1)
	// Default options: the Origin must match the Host, so another site can't open a shell.
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 100, Rows: 30})
	if err != nil {
		b, _ := json.Marshal(map[string]any{"type": "error", "text": "couldn't start the shell: " + err.Error()})
		c.Write(ctx, websocket.MessageText, b)
		c.Close(websocket.StatusInternalError, "start failed")
		return
	}
	defer ptmx.Close()
	kill := func() {
		if cmd.Process != nil {
			syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP) // its session (pty.Start makes one)
			cmd.Process.Kill()
		}
	}
	defer kill()
	hello, _ := json.Marshal(map[string]any{"type": "hello", "label": label})
	c.Write(ctx, websocket.MessageText, hello)
	if first != "" {
		ptmx.Write([]byte(first))
	}

	done := make(chan struct{})
	go func() { // the shell's output to the browser; when it ends, report the exit code
		defer close(done)
		buf := make([]byte, 32<<10)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 && c.Write(ctx, websocket.MessageBinary, buf[:n]) != nil {
				cancel()
				return
			}
			if err != nil {
				break
			}
		}
		code := 0
		if err := cmd.Wait(); err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
			} else {
				code = -1
			}
		}
		b, _ := json.Marshal(map[string]any{"type": "exit", "code": code})
		c.Write(ctx, websocket.MessageText, b)
		c.Close(websocket.StatusNormalClosure, "exited")
		cancel()
	}()
	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			break
		}
		if typ == websocket.MessageBinary {
			if _, err := ptmx.Write(data); err != nil {
				break
			}
			continue
		}
		var m termCtl
		if json.Unmarshal(data, &m) == nil && m.Type == "resize" && m.Cols > 0 && m.Rows > 0 && m.Cols < 1000 && m.Rows < 500 {
			pty.Setsize(ptmx, &pty.Winsize{Cols: uint16(m.Cols), Rows: uint16(m.Rows)})
		}
	}
	kill()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}
