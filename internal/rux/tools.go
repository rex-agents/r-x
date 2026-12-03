package rux

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rex-agents/r-x/internal/rix"
)

// Host tools are small packages that run on the rux host (the Mac), which
// agents in guests can call with `rux action`: publishing a build to itch.io,
// signing, anything that needs the host or secrets the guests mustn't see.
//
// A tool is a folder ~/.rux/tools/NAME with a tool.json manifest and a script.
// The guest uploads the files the tool needs, the user approves the run in the
// thread (unless the project always allows it), and the script runs on the
// host with the secrets it lists, which come from rix (rix secret get). Its output streams into the
// thread, files it writes to $RUX_OUT are shared there, and the agent gets the
// result. Tools are off until turned on for a project.

type toolArg struct {
	Name        string `json:"name"`
	Type        string `json:"type"` // string (default), file (a file or folder from the guest), bool
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

type toolSetting struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Default     string `json:"default,omitempty"`
}

type toolSpec struct {
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Args        []toolArg     `json:"args,omitempty"`
	Settings    []toolSetting `json:"settings,omitempty"` // set per project in the app
	Approval    string        `json:"approval,omitempty"` // ask (default), every-run, none
	Secrets     []string      `json:"secrets,omitempty"`
	// SandboxSecrets are the secrets (by NAME) that commands run through rux sandbox still get;
	// rux sandbox drops the rest from their environment.
	SandboxSecrets []string `json:"sandbox_secrets,omitempty"`
	Concurrency    int      `json:"concurrency,omitempty"`
	Timeout        string   `json:"timeout,omitempty"`
	MaxUploadMB    int64    `json:"max_upload_mb,omitempty"`
	// MaxUnpackedMB caps an upload's unpacked size; the default is 4× MaxUploadMB.
	MaxUnpackedMB int64  `json:"max_unpacked_mb,omitempty"`
	Run           string `json:"run"`

	Dir     string   `json:"dir"`
	Error   string   `json:"error,omitempty"`   // why the manifest can't be used
	Missing []string `json:"missing,omitempty"` // secrets not in the secrets file
	// Builtin marks an action declared in rux (actions_builtin.go), which runs in its run's work
	// folder instead of Dir. Warning is shown with it in the project's settings.
	Builtin bool   `json:"builtin,omitempty"`
	Warning string `json:"warning,omitempty"`
	timeout time.Duration
}

var toolNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,40}$`)
var envNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type toolHost struct {
	dir, runsDir, stateDir string

	mu        sync.Mutex
	sems      map[string]chan struct{}
	runs      map[string]*toolRun
	approvals map[string]chan string // UI id -> the user's answer
	// leaderVault reports whether the authority's secrets come from the pack's vault host, whose
	// secret names it can't list: then no secret is marked missing ahead of a run.
	leaderVault func() bool
}

func newToolHost(dataDir string) *toolHost {
	return &toolHost{
		dir: filepath.Join(dataDir, "actions"), runsDir: filepath.Join(dataDir, "action-runs"),
		stateDir: filepath.Join(dataDir, "action-state"),
		sems:     map[string]chan struct{}{}, runs: map[string]*toolRun{}, approvals: map[string]chan string{},
	}
}

func envKey(name string) string {
	return strings.ToUpper(strings.NewReplacer("-", "_", ".", "_").Replace(name))
}

// load reads every tool's manifest. Broken ones come back with Error set.
func (h *toolHost) load() []*toolSpec {
	ents, _ := os.ReadDir(h.dir)
	// Only the names: values are fetched from the thread's vault when an action runs. The vault
	// host's names can't be listed, and neither can a named account's: those aren't checked here.
	remote := h.leaderVault != nil && h.leaderVault()
	var sec map[string]bool
	if !remote {
		var secErr error
		if sec, secErr = rixSecretNames(); secErr != nil {
			log.Printf("reading secret names from rix: %v", secErr)
		}
	}
	var out []*toolSpec
	for _, e := range ents {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(h.dir, e.Name())
		t := &toolSpec{Name: e.Name(), Dir: dir}
		if isBuiltinAction(e.Name()) {
			t.Error = e.Name() + " is a built-in action's name: rename this folder"
			out = append(out, t)
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, "tool.json"))
		if err == nil {
			err = json.Unmarshal(b, t)
		}
		t.Name, t.Dir = e.Name(), dir // the folder name wins
		t.Approval = cmpOr(t.Approval, "ask")
		t.timeout = 15 * time.Minute
		if t.Timeout != "" {
			if d, perr := time.ParseDuration(t.Timeout); perr == nil && d > 0 {
				t.timeout = d
			} else if err == nil {
				err = fmt.Errorf("bad timeout %q", t.Timeout)
			}
		}
		switch {
		case err != nil:
		case !toolNameRE.MatchString(t.Name):
			err = errors.New("the folder name must be lowercase letters, digits and dashes")
		case strings.TrimSpace(t.Run) == "":
			err = errors.New(`"run" is required`)
		case t.Approval != "ask" && t.Approval != "every-run" && t.Approval != "none":
			err = fmt.Errorf(`approval must be "ask", "every-run" or "none", not %q`, t.Approval)
		}
		for _, a := range t.Args {
			if err == nil && (!envNameRE.MatchString(envKey(a.Name)) || a.Name == "wait" || a.Name == "help") {
				err = fmt.Errorf("bad argument name %q", a.Name)
			}
			if err == nil && a.Type != "" && a.Type != "string" && a.Type != "file" && a.Type != "bool" {
				err = fmt.Errorf("argument %s: type must be string, file or bool", a.Name)
			}
		}
		envs := map[string]bool{}
		for _, k := range t.Secrets {
			// NAME, or NAME@ACCOUNT for a named rix account's; the action sees it as $NAME.
			base, account, named := strings.Cut(k, "@")
			if err == nil && !envNameRE.MatchString(base) {
				err = fmt.Errorf("bad secret name %q", k)
			}
			if err == nil && named {
				if aerr := rix.ValidAccount(account); aerr != nil {
					err = fmt.Errorf("bad secret %q: %v", k, aerr)
				}
			}
			if err == nil && envs[base] {
				err = fmt.Errorf("secret %s is listed twice", base)
			}
			envs[base] = true
			if !remote && !named && !sec[k] {
				t.Missing = append(t.Missing, k)
			}
		}
		for _, k := range t.SandboxSecrets {
			if err == nil && !envs[k] {
				err = fmt.Errorf("sandbox_secrets: %s isn't one of its secrets (list it by NAME, without @ACCOUNT)", k)
			}
		}
		if err != nil {
			t.Error = err.Error()
		}
		out = append(out, t)
	}
	out = append(out, builtinActions()...)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (h *toolHost) get(name string) *toolSpec {
	for _, t := range h.load() {
		if t.Name == name && (t.Builtin || !isBuiltinAction(name)) {
			return t
		}
	}
	return nil
}

func (h *toolHost) sem(t *toolSpec) chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := max(t.Concurrency, 1)
	if s := h.sems[t.Name]; s != nil && cap(s) == n {
		return s
	}
	s := make(chan struct{}, n)
	h.sems[t.Name] = s
	return s
}

// ---- runs ----

type toolRun struct {
	ID, Tool, Thread string
	// token lets a built-in action's run call back to the authority on loopback (handleHostSim).
	// It's only in the run's environment on the host, and stops working when the run ends.
	token string

	mu       sync.Mutex
	lines    []string
	notify   chan struct{} // closed and replaced on every change
	state    string        // approval, queued, running, done, failed, denied
	code     int
	summary  string
	detached bool // the caller stopped waiting; tell the thread when it ends
	ended    bool
	endedAt  time.Time // when it ended; pruneRunsLocked drops it some time after
}

func (r *toolRun) changed() {
	close(r.notify)
	r.notify = make(chan struct{})
}

func (r *toolRun) log(s string) {
	r.mu.Lock()
	r.lines = append(r.lines, s)
	if len(r.lines) > 5000 {
		r.lines = r.lines[len(r.lines)-5000:]
	}
	r.changed()
	r.mu.Unlock()
}

func (r *toolRun) setState(st string) {
	r.mu.Lock()
	r.state = st
	r.changed()
	r.mu.Unlock()
}

// ---- project settings ----

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// toolsFor returns the tools enabled for a project, and its settings for them.
func (s *server) toolsFor(pid string) ([]*toolSpec, *project) {
	s.mu.Lock()
	p := s.projects[pid]
	var pc project
	if p != nil {
		pc = *p
	}
	s.mu.Unlock()
	if p == nil {
		return nil, nil
	}
	var out []*toolSpec
	for _, t := range s.tools.load() {
		if t.Error == "" && contains(pc.Tools, t.Name) {
			out = append(out, t)
		}
	}
	return out, &pc
}

// handleToolsList is GET /api/tools: every installed tool, for the app.
func (s *server) handleToolsList(w http.ResponseWriter, r *http.Request) {
	writeJSONResp(w, 200, map[string]any{"dir": s.tools.dir, "secrets_hint": secretsHint, "tools": s.tools.load()})
}

// ---- guest API ----

func (s *server) guestThread(w http.ResponseWriter, r *http.Request) *thread {
	t := s.get(r.URL.Query().Get("thread"))
	if t != nil {
		t.mu.Lock()
		tok, gone := t.meta.Token, t.meta.Status == "destroyed"
		t.mu.Unlock()
		if !gone && subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")), []byte(tok)) == 1 {
			return t
		}
	}
	http.Error(w, "forbidden", 403)
	return nil
}

// handleGuestTools is GET /tools?thread=ID: the tools this thread can use.
func (s *server) handleGuestTools(w http.ResponseWriter, r *http.Request) {
	t := s.guestThread(w, r)
	if t == nil {
		return
	}
	tools, _ := s.toolsFor(t.view().Project)
	type out struct {
		Name        string    `json:"name"`
		Description string    `json:"description"`
		Args        []toolArg `json:"args"`
		Approval    string    `json:"approval"`
	}
	list := []out{}
	for _, tl := range tools {
		list = append(list, out{tl.Name, tl.Description, tl.Args, tl.Approval})
	}
	writeJSONResp(w, 200, list)
}

type runRequest struct {
	Args map[string]string               `json:"args"`
	Git  struct{ Branch, Commit string } `json:"git"`
}

// handleGuestToolRun is POST /tools/run?thread=ID&tool=NAME&wait=SECONDS. The
// body is a gzipped tar: rux-run.json first, then files/ARG/... for file
// arguments. The response streams NDJSON: {"log": line}..., then {"end": ...}.
func (s *server) handleGuestToolRun(w http.ResponseWriter, r *http.Request) {
	t := s.guestThread(w, r)
	if t == nil {
		return
	}
	m := t.view()
	tools, proj := s.toolsFor(m.Project)
	var spec *toolSpec
	for _, tl := range tools {
		if tl.Name == r.URL.Query().Get("tool") {
			spec = tl
		}
	}
	if spec == nil {
		http.Error(w, fmt.Sprintf("no action %q is enabled for this project (rux action lists them; the user turns actions on in the project's settings)", r.URL.Query().Get("tool")), 404)
		return
	}
	if len(spec.Missing) > 0 {
		http.Error(w, fmt.Sprintf("tool %s needs the secret %s, which rix on the host doesn't have; ask the user to run rix secret set %s", spec.Name, strings.Join(spec.Missing, ", "), spec.Missing[0]), 412)
		return
	}
	id := time.Now().Format("20060102-150405") + "-" + randHex(3)
	work := filepath.Join(s.tools.runsDir, id)
	in := filepath.Join(work, "in")
	if err := os.MkdirAll(in, 0o700); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	limit := int64(2048) << 20
	if spec.MaxUploadMB > 0 {
		limit = spec.MaxUploadMB << 20
	}
	unpacked := 4 * limit
	if spec.MaxUnpackedMB > 0 {
		unpacked = spec.MaxUnpackedMB << 20
	}
	req, files, err := readRunUpload(http.MaxBytesReader(w, r.Body, limit), in, spec, unpacked)
	if err != nil {
		os.RemoveAll(work)
		http.Error(w, err.Error(), 400)
		return
	}
	// Check the arguments against the manifest.
	vals := map[string]string{}
	for _, a := range spec.Args {
		v, ok := req.Args[a.Name]
		if a.Type == "file" {
			v, ok = files[a.Name]
		}
		if !ok && a.Required {
			os.RemoveAll(work)
			http.Error(w, fmt.Sprintf("%s needs --%s (rux action %s --help)", spec.Name, a.Name, spec.Name), 400)
			return
		}
		if ok {
			vals[a.Name] = v
		}
	}
	for k := range req.Args {
		if _, ok := vals[k]; !ok {
			os.RemoveAll(work)
			http.Error(w, fmt.Sprintf("%s has no argument %q (rux action %s --help)", spec.Name, k, spec.Name), 400)
			return
		}
	}

	run := &toolRun{ID: id, Tool: spec.Name, Thread: m.ID, notify: make(chan struct{}), state: "starting", token: randHex(24)}
	s.tools.mu.Lock()
	s.tools.pruneRunsLocked(time.Now())
	s.tools.runs[id] = run
	s.tools.mu.Unlock()
	go s.execRun(run, spec, proj, t, work, vals, req)

	// Stream until the run ends, the wait is up, or the caller goes away.
	wait := 90 * time.Second
	if n, err := time.ParseDuration(r.URL.Query().Get("wait") + "s"); err == nil && n >= 0 {
		wait = min(n, 9*time.Minute)
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(200)
	flush := func() {
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
	enc := json.NewEncoder(w)
	enc.Encode(map[string]any{"run": id})
	flush()
	deadline := time.After(wait)
	sent := 0
	for {
		run.mu.Lock()
		lines, notify, ended := run.lines[min(sent, len(run.lines)):], run.notify, run.ended
		sent = len(run.lines)
		end := map[string]any{"run": id, "state": run.state, "code": run.code, "summary": run.summary}
		run.mu.Unlock()
		for _, l := range lines {
			enc.Encode(map[string]string{"log": l})
		}
		if ended {
			enc.Encode(map[string]any{"end": end})
			flush()
			return
		}
		flush()
		select {
		case <-notify:
			continue
		case <-deadline:
		case <-r.Context().Done():
		}
		run.mu.Lock()
		if !run.ended {
			run.detached = true
			end["state"] = run.state
			run.mu.Unlock()
			end["detached"] = true
			enc.Encode(map[string]any{"end": end})
			flush()
			return
		}
		run.mu.Unlock()
	}
}

// handleGuestToolStatus is GET /tools/runs/RUN?thread=ID.
func (s *server) handleGuestToolStatus(w http.ResponseWriter, r *http.Request) {
	t := s.guestThread(w, r)
	if t == nil {
		return
	}
	s.tools.mu.Lock()
	run := s.tools.runs[r.PathValue("run")]
	s.tools.mu.Unlock()
	if run == nil || run.Thread != t.meta.ID {
		http.Error(w, "no such run (finished runs are kept for a while, until the server restarts)", 404)
		return
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	writeJSONResp(w, 200, map[string]any{"run": run.ID, "tool": run.Tool, "state": run.state, "code": run.code, "summary": run.summary,
		"log": run.lines[max(0, len(run.lines)-40):]})
}

// readRunUpload reads the upload, extracting file arguments under in/ARG/. The unpacked tar
// stream may be at most unpacked bytes. Returns the request and the host path of each file
// argument. On an error, the caller removes in.
func readRunUpload(body io.Reader, in string, spec *toolSpec, unpacked int64) (*runRequest, map[string]string, error) {
	zr, err := gzip.NewReader(body)
	if err != nil {
		return nil, nil, fmt.Errorf("bad upload: %v", err)
	}
	tr := tar.NewReader(&capReader{r: zr, left: unpacked})
	var req *runRequest
	files := map[string]string{}
	isFile := map[string]bool{}
	for _, a := range spec.Args {
		isFile[a.Name] = a.Type == "file"
	}
	roots := uploadRoots{}
	defer roots.close()
	fail := func(err error) (*runRequest, map[string]string, error) {
		if errors.Is(err, errUnpackedLimit) {
			err = fmt.Errorf("upload is over the unpacked limit of %d MB", unpacked>>20)
		}
		return nil, nil, err
	}
	for n := 0; ; n++ {
		hd, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail(fmt.Errorf("bad upload: %w", err))
		}
		if n >= uploadMaxEntries {
			return fail(fmt.Errorf("upload has more than %d entries", uploadMaxEntries))
		}
		if req == nil {
			if hd.Name != "rux-run.json" {
				return fail(errors.New("bad upload: rux-run.json must come first"))
			}
			req = &runRequest{}
			if err := json.NewDecoder(io.LimitReader(tr, 1<<20)).Decode(req); err != nil {
				return fail(fmt.Errorf("bad rux-run.json: %w", err))
			}
			continue
		}
		rest, ok := strings.CutPrefix(hd.Name, "files/")
		arg, rel, _ := strings.Cut(rest, "/")
		if !ok || !isFile[arg] {
			return fail(fmt.Errorf("unexpected file %q in upload", hd.Name))
		}
		rel = filepath.Clean(filepath.FromSlash(strings.TrimSuffix(rel, "/")))
		if rel == "." || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fail(fmt.Errorf("bad path %q in upload", hd.Name))
		}
		root := filepath.Join(in, arg)
		if top := strings.SplitN(rel, string(filepath.Separator), 2)[0]; files[arg] == "" {
			files[arg] = filepath.Join(root, top)
		} else if files[arg] != filepath.Join(root, top) {
			return fail(fmt.Errorf("argument %s got more than one file", arg))
		}
		// Every write goes through an os.Root for the argument, and never through a symlink.
		r, err := roots.get(in, arg)
		if err != nil {
			return fail(err)
		}
		if err := noSymlinkParents(r, rel); err != nil {
			return fail(err)
		}
		mkParent := func() error {
			if d := filepath.Dir(rel); d != "." {
				return r.MkdirAll(d, 0o755)
			}
			return nil
		}
		switch hd.Typeflag {
		case tar.TypeDir:
			if err := r.MkdirAll(rel, 0o755); err != nil {
				return fail(err)
			}
		case tar.TypeReg:
			if err := mkParent(); err != nil {
				return fail(err)
			}
			f, err := r.OpenFile(rel, os.O_CREATE|os.O_WRONLY|os.O_EXCL, os.FileMode(hd.Mode)&0o755|0o600)
			if err != nil {
				return fail(err)
			}
			_, err = io.Copy(f, tr)
			f.Close()
			if err != nil {
				if errors.Is(err, errUnpackedLimit) {
					return fail(err)
				}
				return fail(fmt.Errorf("upload failed: %w", err))
			}
		case tar.TypeSymlink:
			// Allowed when it resolves inside the argument, as app bundles' do.
			if err := mkParent(); err != nil {
				return fail(err)
			}
			if err := checkUploadLink(r, rel, hd.Linkname); err != nil {
				return fail(err)
			}
			if err := r.Symlink(hd.Linkname, rel); err != nil {
				return fail(err)
			}
		default:
			return fail(fmt.Errorf("unsupported file type in upload: %q", hd.Name))
		}
	}
	if req == nil {
		return fail(errors.New("bad upload: empty"))
	}
	if req.Args == nil {
		req.Args = map[string]string{}
	}
	return req, files, nil
}

// execRun approves, runs and reports a tool run.
func (s *server) execRun(run *toolRun, spec *toolSpec, proj *project, t *thread, work string, vals map[string]string, req *runRequest) {
	start := time.Now()
	ev := func(kv ...any) { t.event(ruxEv("rux_tool", append([]any{"run", run.ID, "tool", spec.Name}, kv...)...)) }
	finish := func(state string, code int, summary string) {
		run.mu.Lock()
		run.state, run.code, run.summary, run.ended, run.endedAt = state, code, summary, true, time.Now()
		detached := run.detached
		tail := run.lines[max(0, len(run.lines)-30):]
		run.changed()
		run.mu.Unlock()
		ev("state", state, "code", code, "summary", summary, "ms", time.Since(start).Milliseconds())
		os.RemoveAll(filepath.Join(work, "in"))
		if detached {
			msg := fmt.Sprintf("%sAction run %s (%s) ended: %s", wakePrefix, run.ID, spec.Name, state)
			if state == "failed" {
				msg += fmt.Sprintf(" (exit %d)", code)
			}
			if summary != "" {
				msg += "\n\n" + clipText(summary, 2000)
			}
			if len(tail) > 0 {
				msg += "\n\nLast output:\n" + clipText(strings.Join(tail, "\n"), 4000)
			}
			s.wake(t.meta.ID, msg)
		}
	}

	ev("state", "starting", "args", vals, "branch", req.Git.Branch, "commit", req.Git.Commit)

	// Approval.
	needs := spec.Approval == "every-run" || (spec.Approval == "ask" && !contains(proj.ToolsAllowed, spec.Name))
	if needs {
		run.setState("approval")
		run.log("waiting for the user to approve this run in the app")
		answer := s.askApproval(t, run, spec, vals, req)
		switch answer {
		case "always":
			s.mu.Lock()
			if p := s.projects[proj.ID]; p != nil && !contains(p.ToolsAllowed, spec.Name) {
				p.ToolsAllowed = append(p.ToolsAllowed, spec.Name)
				p.Updated = time.Now()
				s.saveProjectLocked(p)
			}
			s.mu.Unlock()
			fallthrough
		case "approve":
			run.log("approved")
		case "":
			finish("denied", -1, "nobody answered the approval request in time")
			return
		default:
			finish("denied", -1, "the user denied this run")
			return
		}
	}

	sem := s.tools.sem(spec)
	select {
	case sem <- struct{}{}:
	default:
		run.setState("queued")
		run.log("waiting for another " + spec.Name + " run to finish")
		ev("state", "queued")
		sem <- struct{}{}
	}
	defer func() { <-sem }()

	out := filepath.Join(work, "out")
	tmp := filepath.Join(work, "tmp")
	state := filepath.Join(s.tools.stateDir, spec.Name)
	for _, d := range []string{out, tmp, state} {
		os.MkdirAll(d, 0o700)
	}
	result := filepath.Join(work, "result.txt")
	home, _ := os.UserHomeDir()
	env := []string{
		"HOME=" + home, "USER=" + os.Getenv("USER"), "LANG=en_US.UTF-8", "TMPDIR=" + tmp,
		"PATH=" + strings.Join([]string{"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, "bin"), filepath.Join(home, ".local/bin"), os.Getenv("PATH"), "/usr/bin:/bin:/usr/sbin:/sbin"}, ":"),
		"RUX_BIN=" + s.selfBin, "RUX_TOOL=" + spec.Name, "RUX_TOOL_DIR=" + spec.Dir, "RUX_RUN=" + run.ID, "RUX_WORK=" + work, "RUX_OUT=" + out,
		"RUX_STATE=" + state, "RUX_RESULT=" + result, "RUX_THREAD=" + t.meta.ID, "RUX_PROJECT=" + proj.ID, "RUX_REPO=" + proj.Repo,
		"RUX_GIT_BRANCH=" + req.Git.Branch, "RUX_GIT_COMMIT=" + req.Git.Commit,
	}
	if spec.Builtin {
		// Only built-in actions call back to the authority: on loopback, with the run's token.
		env = append(env, "RUX_RUN_TOKEN="+run.token, "RUX_AUTHORITY="+s.hostCallbackURL(), "RUX_SIMD_ADDR="+s.simdAddr())
	}
	for k, v := range vals {
		env = append(env, "RUX_ARG_"+envKey(k)+"="+v)
	}
	for _, st := range spec.Settings {
		env = append(env, "RUX_SETTING_"+envKey(st.Name)+"="+cmpOr(proj.ToolSettings[spec.Name][st.Name], st.Default))
	}
	// The secrets come from the thread's vault, like its model keys: this host's rix, or the
	// pack's vault host (policed and audited there), never one standing in for the other.
	vault := s.vaultFor(&t.meta)
	sec, secErr := s.toolSecrets(vault, t.meta.ID, spec.Secrets)
	if secErr != nil {
		from := "rix"
		if vault != "local" {
			from = "the " + vault + " vault"
		}
		finish("failed", -1, "couldn't get its secrets from "+from+": "+secErr.Error())
		return
	}
	var secretVals, sandboxDrop []string
	for _, k := range spec.Secrets {
		base, _, _ := strings.Cut(k, "@")
		env = append(env, base+"="+sec[k])
		secretVals = append(secretVals, sec[k])
		if !contains(spec.SandboxSecrets, base) {
			sandboxDrop = append(sandboxDrop, base)
		}
	}
	if len(sandboxDrop) > 0 {
		// rux sandbox, which runs the guest's code (builds), drops these from its environment.
		env = append(env, sandboxSecretsEnv+"="+strings.Join(sandboxDrop, ","))
	}
	scr := newSecretScrubber(secretVals)
	scrub := scr.line

	ctx, cancel := context.WithTimeout(context.Background(), spec.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", spec.Run)
	cmd.Dir, cmd.Env = spec.Dir, env
	if spec.Builtin {
		cmd.Dir = work
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	logf, _ := os.Create(filepath.Join(work, "log.txt"))
	run.setState("running")
	ev("state", "running")
	if err := cmd.Start(); err != nil {
		pw.Close()
		finish("failed", -1, "couldn't start: "+err.Error())
		return
	}

	// Lines go to the caller as they come and to the thread in batches.
	var pending []string
	var pmu sync.Mutex
	stopFlush := make(chan struct{})
	flushed := make(chan struct{})
	go func() {
		defer close(flushed)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		emitted := 0
		for {
			var stop bool
			select {
			case <-tick.C:
			case <-stopFlush:
				stop = true
			}
			pmu.Lock()
			batch := pending
			pending = nil
			pmu.Unlock()
			if len(batch) > 0 && emitted < 200<<10 {
				text := strings.Join(batch, "\n")
				emitted += len(text)
				ev("log", text)
			}
			if stop {
				return
			}
		}
	}()
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		emit := func(l string) {
			if logf != nil {
				logf.WriteString(l + "\n")
			}
			run.log(l)
			pmu.Lock()
			pending = append(pending, l)
			pmu.Unlock()
		}
		// Each line is held until the next arrives (or a moment passes), so a secret split
		// across two lines is scrubbed too.
		lines := make(chan string)
		go func() {
			defer close(lines)
			sc := bufio.NewScanner(pr)
			sc.Buffer(make([]byte, 64<<10), 1<<20)
			for sc.Scan() {
				lines <- sc.Text()
			}
			io.Copy(io.Discard, pr)
		}()
		held, holding := "", false
		hold := time.NewTimer(time.Hour)
		hold.Stop()
		for {
			select {
			case l, ok := <-lines:
				if !ok {
					if holding {
						emit(held)
					}
					return
				}
				l = scrub(l)
				if holding {
					var prev string
					prev, l = scr.pair(held, l)
					emit(prev)
				}
				held, holding = l, true
				hold.Reset(time.Second)
			case <-hold.C:
				if holding {
					emit(held)
					holding = false
				}
			}
		}
	}()
	err := cmd.Wait()
	pw.Close()
	<-readDone
	close(stopFlush)
	<-flushed
	if logf != nil {
		logf.Close()
	}

	summary := ""
	if b, rerr := os.ReadFile(result); rerr == nil {
		summary = scr.text(strings.TrimSpace(string(b)))
	}
	// Share what the tool made.
	ents, _ := os.ReadDir(out)
	for _, e := range ents {
		if e.Type().IsRegular() {
			if u, serr := s.storeAsset(t, filepath.Join(out, e.Name()), e.Name(), spec.Name+" · "+e.Name(), false); serr != nil {
				run.log("couldn't share " + e.Name() + ": " + serr.Error())
			} else {
				run.log("shared " + e.Name() + " (" + u + ")")
			}
		}
	}
	code := cmd.ProcessState.ExitCode()
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		finish("failed", code, cmpOr(summary, "timed out after "+spec.timeout.String()))
	case err != nil:
		finish("failed", code, summary)
	default:
		finish("done", 0, summary)
	}
}

// askApproval shows an approval card in the thread and waits for the answer:
// approve, always, deny, or "" if nobody answers within a day.
func (s *server) askApproval(t *thread, run *toolRun, spec *toolSpec, vals map[string]string, req *runRequest) string {
	uiID := "ui-" + randHex(4)
	ch := make(chan string, 1)
	s.tools.mu.Lock()
	s.tools.approvals[uiID] = ch
	s.tools.mu.Unlock()
	defer func() {
		s.tools.mu.Lock()
		delete(s.tools.approvals, uiID)
		s.tools.mu.Unlock()
	}()

	var items []map[string]string
	for _, a := range spec.Args {
		v, ok := vals[a.Name]
		if !ok {
			continue
		}
		if a.Type == "file" {
			v = filepath.Base(v) + " (" + fmtBytes(dirSize(v)) + ")"
		}
		items = append(items, map[string]string{"key": a.Name, "value": v})
	}
	if req.Git.Branch != "" || req.Git.Commit != "" {
		items = append(items, map[string]string{"key": "from", "value": strings.TrimSpace(req.Git.Branch + " " + req.Git.Commit)})
	}
	kids := []any{}
	if spec.Description != "" {
		kids = append(kids, map[string]any{"type": "Text", "props": map[string]any{"text": spec.Description, "tone": "muted"}})
	}
	if spec.Warning != "" {
		kids = append(kids, map[string]any{"type": "Text", "props": map[string]any{"text": "⚠ " + spec.Warning, "tone": "warn"}})
	}
	if len(items) > 0 {
		kids = append(kids, map[string]any{"type": "KeyValue", "props": map[string]any{"items": items}})
	}
	btn := func(label, variant, action string) map[string]any {
		return map[string]any{"type": "Button", "props": map[string]any{"label": label, "variant": variant}, "on": map[string]any{"press": map[string]any{"action": action}}}
	}
	buttons := []any{btn("Run it", "primary", "approve")}
	if spec.Approval == "ask" {
		buttons = append(buttons, btn("Always allow here", "default", "always"))
	}
	buttons = append(buttons, btn("Deny", "danger", "deny"))
	kids = append(kids, map[string]any{"type": "Buttons", "children": buttons})
	spec2, _ := json.Marshal(map[string]any{"type": "Card", "props": map[string]any{"title": "Run " + spec.Name + " on the host?"}, "children": kids})
	flat, err := normalizeSpec(spec2)
	if err != nil {
		return ""
	}
	t.event(ruxEv("rux_ui", "ui", uiID, "title", "action", "ask", true, "spec", flat, "run", run.ID))
	select {
	case a := <-ch:
		return a
	case <-time.After(24 * time.Hour):
		return ""
	}
}

// answerApproval delivers a UI answer to a waiting tool run. It reports
// whether ui was a tool approval.
func (s *server) answerApproval(ui, action string) bool {
	s.tools.mu.Lock()
	ch := s.tools.approvals[ui]
	s.tools.mu.Unlock()
	if ch == nil {
		return false
	}
	select {
	case ch <- action:
	default:
	}
	return true
}

func dirSize(p string) int64 {
	var n int64
	filepath.Walk(p, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			n += info.Size()
		}
		return nil
	})
	return n
}

func fmtBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

// storeAssetBytes saves data as one of the thread's files without showing it
// on its own in the thread (the message it came with shows it).
func (s *server) storeAssetBytes(t *thread, data []byte, name string) (string, error) {
	if err := os.MkdirAll(t.assetsDir(), 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(t.assetsDir(), ".upload-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	f.Close()
	if err != nil {
		return "", err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	file, err := s.placeAsset(t, f.Name(), safeAssetName(name), int64(len(data)))
	if err != nil {
		return "", err
	}
	return "/api/threads/" + url.PathEscape(t.meta.ID) + "/assets/" + url.PathEscape(file), nil
}

// storeAsset copies a host file into the thread's shared files.
func (s *server) storeAsset(t *thread, src, name, caption string, quiet bool) (string, error) {
	st, err := os.Stat(src)
	if err != nil {
		return "", err
	}
	if st.Size() > maxAssetBytes {
		return "", fmt.Errorf("%s is over the %d MB limit", fmtBytes(st.Size()), maxAssetBytes>>20)
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	if err := os.MkdirAll(t.assetsDir(), 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(t.assetsDir(), ".upload-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	n, err := io.Copy(f, in)
	f.Close()
	if err != nil {
		return "", err
	}
	name = safeAssetName(name)
	t.mu.Lock()
	defer t.mu.Unlock()
	file, err := s.placeAsset(t, f.Name(), name, n)
	if err != nil {
		return "", err
	}
	ctype, inline := assetType(file)
	u := "/api/threads/" + url.PathEscape(t.meta.ID) + "/assets/" + url.PathEscape(file)
	t.appendLocked("rux", 0, ruxEv("rux_asset", "file", file, "name", name, "caption", caption,
		"mime", strings.Split(ctype, ";")[0], "inline", inline, "size", n, "url", u, "quiet", quiet))
	return u, nil
}

// toolSecrets reads an action's secrets (NAME or NAME@ACCOUNT) from a vault source.
func (s *server) toolSecrets(vault, thread string, names []string) (map[string]string, error) {
	if len(names) == 0 {
		return map[string]string{}, nil
	}
	src, err := s.vaultSource(vault)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return src.Secrets(ctx, thread, names)
}

// Finished runs stay for rux action status for keepRunsFor, and at most maxEndedRuns of them.
var (
	keepRunsFor  = 6 * time.Hour
	maxEndedRuns = 200
)

// pruneRunsLocked drops finished runs past keepRunsFor, then the oldest while there are more
// than maxEndedRuns. Runs not finished stay. Hold h.mu.
func (h *toolHost) pruneRunsLocked(now time.Time) {
	type ended struct {
		id string
		at time.Time
	}
	var done []ended
	for id, r := range h.runs {
		r.mu.Lock()
		e, at := r.ended, r.endedAt
		r.mu.Unlock()
		if !e {
			continue
		}
		if now.Sub(at) > keepRunsFor {
			delete(h.runs, id)
			continue
		}
		done = append(done, ended{id, at})
	}
	if len(done) <= maxEndedRuns {
		return
	}
	sort.Slice(done, func(i, j int) bool { return done[i].at.Before(done[j].at) })
	for _, d := range done[:len(done)-maxEndedRuns] {
		delete(h.runs, d.id)
	}
}
