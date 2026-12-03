package rux

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Native handoff: a thread's agent in its own harness (Claude Code or Codex), run
// interactively in a terminal (a Rex pane, from rux agent --native), on the thread's real
// session.
//
// One session must have one writer. The runner keeps claude -p (or the Codex bridge) running
// between turns and feeds it the thread's messages, so it can't run beside an interactive
// claude --resume of the same session: both would append to the session file, and each would
// miss the other's turns. So the runner hands the session off instead:
//
//  1. The authority sends the runner "native" (POST /api/threads/{id}/native). A thread in the
//     middle of a turn says busy, unless forced, which interrupts the turn first.
//  2. The runner stops its agent process (closing its stdin, as an effort change does), holds
//     every new message in its inbox, writes the interactive launch to STATE/native.json and
//     answers with rux_native {state: handed_off, attach: [...]}.
//  3. The pane runs attach (rux __attach --state STATE) in the guest, or on the host for a host
//     thread, which takes STATE/native.lock for as long as the harness runs.
//  4. When the lock comes free (the harness exited, the pane closed), or nobody attached within
//     nativeGrace, or POST .../native/release asks while nobody is attached, the runner hands
//     the session back: it imports the turns taken natively into the thread's events (Claude
//     Code only), marks the session resumable, and delivers the held messages to a fresh
//     claude --resume.

// nativeGrace is how long a handed-off session waits for its pane to attach.
var nativeGrace = 2 * time.Minute

// nativePoll is how often the runner checks whether the native harness is still attached.
var nativePoll = time.Second

var errNative = errors.New("the session is open in its native harness")

// nativeHold is a session handed off to its native harness.
type nativeHold struct {
	id      string        // the request that handed it off
	harness string        // claude or codex
	attach  []string      // what to run, where the runner runs, to attach
	done    chan struct{} // closed when it's handed back
	mark    nativeMark    // where the session file was at the handoff, for importing the native turns
}

type nativeMark struct {
	path string
	size int64
}

// nativeLaunch is STATE/native.json: the interactive harness attach runs.
type nativeLaunch struct {
	Thread  string   `json:"thread"`
	Harness string   `json:"harness"`
	Bin     string   `json:"bin"`
	Args    []string `json:"args"`
	Env     []string `json:"env"`
	Dir     string   `json:"dir"`
	Session string   `json:"session,omitempty"`
	// Where the session file was at the handoff, so a restarted runner still imports the native turns.
	MarkPath string `json:"mark_path,omitempty"`
	MarkSize int64  `json:"mark_size,omitempty"`
}

func (r *runner) nativeFile(name string) string { return filepath.Join(r.stateDir, "native."+name) }

// systemPrompt is what the thread's Claude Code appends to its system prompt.
func (r *runner) systemPrompt() string {
	return agentPrompt{Role: r.role, Project: r.project, Authority: r.authority, Notes: r.notes}.String()
}

// claudeSessionArgs are the claude flags that make it this thread's agent, headless or not:
// the authority's MCP tools, the allowed tools, model, effort, system prompt and session.
func (r *runner) claudeSessionArgs(model string) []string {
	var args []string
	tools := r.allowedTools
	if r.httpBase != "" && r.engine != "harness" {
		// Every thread gets the authority's tools for starting and managing sub-agents.
		// The config holds the thread token, so it goes in a file only this user can read
		// rather than in claude's arguments, which every process in the guest can see.
		cfg, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"rux": map[string]any{
			"type": "http", "url": r.httpBase + "/mcp", "headers": map[string]string{"Authorization": "Bearer " + r.token}}}})
		path := filepath.Join(r.stateDir, "mcp.json")
		if err := writeFileAtomic(path, cfg); err == nil {
			args = append(args, "--mcp-config", path)
		}
		tools = strings.TrimSpace(tools + " mcp__rux")
	}
	if tools != "" {
		args = append(args, "--allowedTools", tools)
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	if r.effort != "" {
		args = append(args, "--effort", r.effort)
	}
	args = append(args, "--append-system-prompt", r.systemPrompt())
	if r.started.Load() {
		args = append(args, "--resume", r.sessionID)
	} else {
		args = append(args, "--session-id", r.sessionID)
	}
	return args
}

// nativeCommand is the interactive harness for this thread's session. Call with procMu held.
func (r *runner) nativeCommand() (nativeLaunch, error) {
	cli, model := agentFor(r.model)
	l := nativeLaunch{Thread: r.thread, Dir: r.dir}
	switch {
	case r.engine == "harness":
		return l, fmt.Errorf("this thread runs rux's own agent loop (%s), which has no native harness; use the rux view", cmpOr(r.model, "its model"))
	case cli == "codex":
		thread := ""
		if b, err := os.ReadFile(filepath.Join(r.stateDir, "codex-thread")); err == nil {
			thread = strings.TrimSpace(string(b))
		}
		if thread == "" {
			return l, errors.New("this Codex thread has no Codex session yet; send it a first message, then open it natively")
		}
		l.Harness, l.Bin, l.Session = "codex", "codex", thread
		// The guest is the sandbox, as for the bridge's codex exec.
		l.Args = []string{"resume", thread, "--dangerously-bypass-approvals-and-sandbox"}
		if model != "" {
			l.Args = append(l.Args, "-m", model)
		}
		if r.effort != "" {
			e := r.effort
			if e == "max" {
				e = "xhigh"
			}
			l.Args = append(l.Args, "-c", `model_reasoning_effort="`+e+`"`)
		}
	default:
		l.Harness, l.Bin, l.Session = "claude", r.claudeBin, r.sessionID
		l.Args = r.claudeSessionArgs(model)
	}
	l.Env = append(r.modelEnv(append(os.Environ(), r.gitEnv...)), "RUX_THREAD_TOKEN="+r.token, "RUX_NATIVE=1")
	return l, nil
}

// nativeReply answers a native or native_release request in the thread's events, which is
// where the authority waits for it.
func (r *runner) nativeReply(id, state string, kv ...any) {
	r.emit(ruxEv("rux_native", append([]any{"id", id, "state", state}, kv...)...))
}

// handoff stops the thread's agent and hands its session to an interactive harness.
func (r *runner) handoff(id string, force bool) {
	r.procMu.Lock()
	if h := r.native; h != nil {
		r.procMu.Unlock()
		r.nativeReply(id, "handed_off", "attach", h.attach, "harness", h.harness, "session", r.sessionID, "dir", r.dir, "already", true)
		return
	}
	launch, err := r.nativeCommand()
	if err != nil {
		r.procMu.Unlock()
		r.nativeReply(id, "error", "error", err.Error())
		return
	}
	if r.busy.Load() {
		if !force {
			r.procMu.Unlock()
			r.nativeReply(id, "busy", "error", "the agent is in the middle of a turn; wait for it to finish, or force it, which interrupts the turn")
			return
		}
		if r.cmd != nil && r.cmd.Process != nil {
			r.cmd.Process.Signal(os.Interrupt)
			r.emit(ruxEv("rux_interrupt"))
		}
	}
	// From here sendUser holds messages instead of starting the agent again.
	h := &nativeHold{id: id, harness: launch.Harness, done: make(chan struct{})}
	r.native = h
	cmd, done := r.cmd, r.done
	if cmd != nil {
		r.stdin.Close() // claude -p and the bridge finish the turn they're on and exit
		r.retiring = cmd
	}
	r.procMu.Unlock()
	if cmd != nil {
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			cmd.Process.Kill()
			<-done
		}
	}
	r.busy.Store(false)
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	h.attach = []string{exe, "__attach", "--state", r.stateDir}
	if launch.Harness == "claude" {
		h.mark = claudeSessionMark(r.sessionID)
	}
	launch.MarkPath, launch.MarkSize = h.mark.path, h.mark.size
	b, _ := json.Marshal(launch)
	os.Remove(r.nativeFile("attached"))
	if err := os.WriteFile(r.nativeFile("json"), b, 0o600); err != nil {
		r.handBack(h, "", "couldn't write the launch: "+err.Error())
		r.nativeReply(id, "error", "error", err.Error())
		return
	}
	r.nativeReply(id, "handed_off", "attach", h.attach, "harness", h.harness, "session", launch.Session, "dir", r.dir)
	go r.watchNative(h, nativePoll, nativeGrace)
}

// watchNative hands the session back once attach has come and gone, or never came.
// poll and grace are nativePoll and nativeGrace, read by the caller (tests change them).
func (r *runner) watchNative(h *nativeHold, poll, grace time.Duration) {
	deadline := time.Now().Add(grace)
	for !fileExists(r.nativeFile("attached")) {
		select {
		case <-h.done:
			return
		case <-time.After(poll):
		}
		if time.Now().After(deadline) {
			r.handBack(h, "", "nobody opened it within "+grace.String())
			return
		}
	}
	for nativeAttached(r.nativeFile("lock")) {
		select {
		case <-h.done:
			return
		case <-time.After(poll):
		}
	}
	r.handBack(h, "", "the native harness exited")
}

// release is POST .../native/release: hand the session back now, unless a harness has it.
func (r *runner) release(id string) {
	r.procMu.Lock()
	h := r.native
	r.procMu.Unlock()
	if h == nil {
		r.nativeReply(id, "released", "already", true)
		return
	}
	if nativeAttached(r.nativeFile("lock")) {
		r.nativeReply(id, "attached", "error", "the native harness still has the session; exit it to hand it back")
		return
	}
	r.handBack(h, id, "released")
}

// handBack ends a handoff: the native turns go into the thread's events, and the held
// messages go to a fresh agent on the same session.
func (r *runner) handBack(h *nativeHold, id, why string) {
	r.procMu.Lock()
	if r.native != h {
		r.procMu.Unlock()
		return
	}
	imported := 0
	if h.harness == "claude" {
		imported = r.importNative(h.mark)
		if !r.started.Load() && claudeSessionMark(r.sessionID).path != "" {
			r.started.Store(true) // the native harness started the session; resume it from now on
			r.saveSession()
		}
	}
	os.Remove(r.nativeFile("json"))
	os.Remove(r.nativeFile("attached"))
	// Released goes out before the held messages can, so the thread reads in order.
	r.nativeReply(cmpOr(id, h.id), "released", "why", why, "imported", imported)
	r.native = nil
	close(h.done)
	r.procMu.Unlock()
	select { // the held messages go now
	case r.inNotify <- struct{}{}:
	default:
	}
}

// nativeHeld blocks while the session is handed off, and reports whether it was.
func (r *runner) nativeHeld() bool {
	r.procMu.Lock()
	h := r.native
	r.procMu.Unlock()
	if h == nil {
		return false
	}
	<-h.done
	return true
}

// claudeSessionMark finds Claude Code's file for a session and its size now.
func claudeSessionMark(session string) nativeMark {
	root := os.Getenv("CLAUDE_CONFIG_DIR")
	if root == "" {
		home, _ := os.UserHomeDir()
		root = filepath.Join(home, ".claude")
	}
	matches, _ := filepath.Glob(filepath.Join(root, "projects", "*", session+".jsonl"))
	if len(matches) == 0 {
		return nativeMark{}
	}
	st, err := os.Stat(matches[0])
	if err != nil {
		return nativeMark{}
	}
	return nativeMark{path: matches[0], size: st.Size()}
}

// importNative replays what the native harness added to the session file as the thread's
// events: the user's prompts as rux_user, Claude Code's messages as they are. It returns how
// many it added. Call with procMu held.
func (r *runner) importNative(before nativeMark) int {
	after := claudeSessionMark(r.sessionID)
	if after.path == "" {
		return 0
	}
	f, err := os.Open(after.path)
	if err != nil {
		return 0
	}
	defer f.Close()
	if before.path == after.path {
		if _, err := f.Seek(before.size, io.SeekStart); err != nil {
			return 0
		}
	}
	n := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), wsReadLimit)
	for sc.Scan() {
		if ev := nativeEvent(sc.Bytes()); ev != nil {
			r.emit(ev)
			n++
		}
	}
	return n
}

// nativeEvent turns one line of Claude Code's session file into a thread event, or nil.
func nativeEvent(line []byte) json.RawMessage {
	var e struct {
		Type        string          `json:"type"`
		IsMeta      bool            `json:"isMeta"`
		IsSidechain bool            `json:"isSidechain"`
		Message     json.RawMessage `json:"message"`
	}
	if json.Unmarshal(line, &e) != nil || e.IsMeta || e.IsSidechain || len(e.Message) == 0 {
		return nil
	}
	switch e.Type {
	case "assistant":
		b, _ := json.Marshal(map[string]any{"type": "assistant", "message": e.Message, "native": true})
		return b
	case "user":
		var m struct {
			Content json.RawMessage `json:"content"`
		}
		json.Unmarshal(e.Message, &m)
		var text string
		if json.Unmarshal(m.Content, &text) == nil {
			// Claude Code's own commands (/model, ...) are wrapped in tags; they aren't the user's words.
			if t := strings.TrimSpace(text); t == "" || strings.HasPrefix(t, "<") {
				return nil
			}
			return ruxEv("rux_user", "text", text, "via", "native")
		}
		var parts []map[string]any
		if json.Unmarshal(m.Content, &parts) != nil {
			return nil
		}
		var words []string
		results := false
		for _, p := range parts {
			switch p["type"] {
			case "text":
				if s, _ := p["text"].(string); s != "" && !strings.HasPrefix(strings.TrimSpace(s), "<") {
					words = append(words, s)
				}
			case "tool_result":
				results = true
			}
		}
		if results {
			b, _ := json.Marshal(map[string]any{"type": "user", "message": e.Message, "native": true})
			return b
		}
		if len(words) > 0 {
			return ruxEv("rux_user", "text", strings.Join(words, "\n"), "via", "native")
		}
	}
	return nil
}

// nativeAttached reports whether an attach holds the lock file.
func nativeAttached(path string) bool {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false
	}
	defer f.Close()
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return true
	}
	syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false
}

// runAttach is rux __attach --state DIR, run in the thread's guest (or on its host) by rux
// open --native: the thread's harness, interactive in this terminal, on the session the
// runner handed off. Holding native.lock tells the runner the session is taken.
func runAttach(args []string) {
	fs := flag.NewFlagSet("__attach", flag.ExitOnError)
	state := fs.String("state", "", "the thread's runner state directory")
	fs.Parse(args)
	if *state == "" {
		fail("rux __attach needs --state")
	}
	b, err := os.ReadFile(filepath.Join(*state, "native.json"))
	if err != nil {
		fail("this thread's session isn't handed off (no %s). Open it with rux agent THREAD --native", filepath.Join(*state, "native.json"))
	}
	var l nativeLaunch
	if err := json.Unmarshal(b, &l); err != nil {
		fail("reading native.json: %v", err)
	}
	lf, err := os.OpenFile(filepath.Join(*state, "native.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		fail("%v", err)
	}
	locked := false
	for i := 0; i < 30 && !locked; i++ { // the runner's check takes the lock for an instant
		locked = syscall.Flock(int(lf.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil
		if !locked {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if !locked {
		fail("thread %s's session is already open in another terminal", l.Thread)
	}
	os.WriteFile(filepath.Join(*state, "native.attached"), []byte(fmt.Sprintf("%d\n", os.Getpid())), 0o600)
	defer os.Remove(filepath.Join(*state, "native.attached"))

	fmt.Fprintf(os.Stderr, "\x1b[2mrux · thread %s · %s session %s, handed off by rux.\nMessages sent to the thread wait until you exit, which hands the session back.\x1b[0m\n\n",
		l.Thread, l.Harness, cmpOr(l.Session, "(new)"))
	bin, err := exec.LookPath(l.Bin)
	if err != nil {
		fail("%s isn't installed here: %v", l.Bin, err)
	}
	cmd := exec.Command(bin, l.Args...)
	cmd.Dir, cmd.Env = l.Dir, terminalEnv(l.Env, os.Environ())
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	signal.Ignore(os.Interrupt) // ctrl+c is the harness's, through the terminal
	err = cmd.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			fmt.Fprintf(os.Stderr, "rux: %v\n", err)
			code = 1
		} else {
			code = ee.ExitCode()
		}
	}
	os.Remove(filepath.Join(*state, "native.attached"))
	syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
	fmt.Fprintf(os.Stderr, "\n\x1b[2mrux · handed thread %s back to rux.\x1b[0m\n", l.Thread)
	os.Exit(code)
}

// noteTurn keeps busy: a result ends the turn.
func (r *runner) noteTurn(b []byte) {
	var e struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(b, &e) == nil && e.Type == "result" {
		r.busy.Store(false)
	}
}

// restoreNative picks a handoff back up after the runner restarts (an upgrade re-execs it),
// so a harness still attached keeps the session to itself.
func (r *runner) restoreNative() {
	b, err := os.ReadFile(r.nativeFile("json"))
	if err != nil {
		return
	}
	var l nativeLaunch
	if json.Unmarshal(b, &l) != nil {
		os.Remove(r.nativeFile("json"))
		return
	}
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	h := &nativeHold{id: "restored", harness: l.Harness, done: make(chan struct{}),
		attach: []string{exe, "__attach", "--state", r.stateDir}}
	if l.Harness == "claude" {
		h.mark = nativeMark{path: l.MarkPath, size: l.MarkSize}
	}
	r.native = h
	go r.watchNative(h, nativePoll, nativeGrace)
}

// terminalVars describe the terminal the harness runs in, which the runner (a daemon) doesn't
// have: attach's own values replace the runner's.
var terminalVars = map[string]bool{"TERM": true, "COLORTERM": true, "TERM_PROGRAM": true, "TERM_PROGRAM_VERSION": true,
	"LANG": true, "LC_ALL": true, "LC_CTYPE": true, "COLUMNS": true, "LINES": true, "REX_BLOCK": true, "REX_SESSION": true, "REX_SERVER": true}

// terminalEnv is the runner's environment for the harness, with this terminal's variables.
func terminalEnv(runner, here []string) []string {
	out := make([]string, 0, len(runner)+len(terminalVars))
	for _, kv := range runner {
		if k, _, _ := strings.Cut(kv, "="); !terminalVars[k] {
			out = append(out, kv)
		}
	}
	for _, kv := range here {
		if k, _, _ := strings.Cut(kv, "="); terminalVars[k] {
			out = append(out, kv)
		}
	}
	return out
}
