package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func nativeRunner(t *testing.T) *runner {
	t.Helper()
	dir := t.TempDir()
	r := &runner{thread: "t1", token: "tok", stateDir: filepath.Join(dir, "state"), dir: filepath.Join(dir, "work"),
		claudeBin: "claude", allowedTools: "Bash", httpBase: "http://10.0.0.1:7701"}
	r.ready, r.retry, r.inNotify = make(chan struct{}), make(chan struct{}, 1), make(chan struct{}, 1)
	close(r.ready)
	if err := r.load(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.logf.Close() })
	old, oldGrace := nativePoll, nativeGrace
	nativePoll, nativeGrace = 10*time.Millisecond, 5*time.Second
	t.Cleanup(func() { nativePoll, nativeGrace = old, oldGrace })
	return r
}

// nativeEvents are the rux_native events the runner emitted, in order.
func nativeEvents(r *runner) []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []map[string]any
	for _, l := range r.lines {
		var m wireMsg
		var ev map[string]any
		if json.Unmarshal(l, &m) == nil && json.Unmarshal(m.Ev, &ev) == nil && ev["type"] == "rux_native" {
			out = append(out, ev)
		}
	}
	return out
}

func lastNative(t *testing.T, r *runner) map[string]any {
	t.Helper()
	evs := nativeEvents(r)
	if len(evs) == 0 {
		t.Fatal("no rux_native event")
	}
	return evs[len(evs)-1]
}

func waitNative(t *testing.T, what string, f func() bool) {
	t.Helper()
	for i := 0; i < 500; i++ {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func (r *runner) handedOff() bool {
	r.procMu.Lock()
	defer r.procMu.Unlock()
	return r.native != nil
}

func TestHandoffHoldsMessagesUntilTheHarnessLetsGo(t *testing.T) {
	r := nativeRunner(t)
	r.handoff("n1", false)
	ev := lastNative(t, r)
	if ev["state"] != "handed_off" || ev["harness"] != "claude" || ev["session"] != r.sessionID || ev["id"] != "n1" {
		t.Fatalf("handoff %v", ev)
	}
	attach, _ := ev["attach"].([]any)
	if len(attach) != 4 || attach[1] != "__attach" || attach[3] != r.stateDir {
		t.Errorf("attach %v", attach)
	}
	var l nativeLaunch
	b, _ := os.ReadFile(r.nativeFile("json"))
	if json.Unmarshal(b, &l) != nil || l.Bin != "claude" || l.Dir != r.dir {
		t.Fatalf("native.json %s", b)
	}
	args := strings.Join(l.Args, " ")
	for _, want := range []string{"--session-id " + r.sessionID, "--mcp-config", "mcp__rux", "--append-system-prompt"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %s: %s", want, args)
		}
	}
	if strings.Contains(args, "Bearer") {
		t.Errorf("the thread token is in claude's arguments: %s", args)
	}
	if b, err := os.ReadFile(filepath.Join(r.stateDir, "mcp.json")); err != nil || !strings.Contains(string(b), "Bearer tok") {
		t.Errorf("mcp.json: %s %v", b, err)
	} else if st, _ := os.Stat(filepath.Join(r.stateDir, "mcp.json")); st.Mode().Perm() != 0o600 {
		t.Errorf("mcp.json mode %v", st.Mode())
	}
	if strings.Contains(args, "-p ") || strings.Contains(args, "stream-json") {
		t.Errorf("the native harness is headless: %s", args)
	}
	if env := strings.Join(l.Env, "\n"); !strings.Contains(env, "RUX_THREAD_TOKEN=tok") {
		t.Error("no thread token in the harness's environment")
	}
	if err := r.sendUser("m1", "hi"); err != errNative {
		t.Errorf("sendUser while handed off: %v", err)
	}

	// attach takes the lock; a release then has to wait for it.
	lf, _ := os.OpenFile(r.nativeFile("lock"), os.O_CREATE|os.O_RDWR, 0o600)
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(r.nativeFile("attached"), []byte("1\n"), 0o600)
	time.Sleep(50 * time.Millisecond)
	r.release("n2")
	if ev := lastNative(t, r); ev["state"] != "attached" || !r.handedOff() {
		t.Fatalf("released under an attached harness: %v", ev)
	}
	// The harness exits: the runner hands the session back by itself.
	syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
	waitNative(t, "the handback", func() bool { return !r.handedOff() })
	if ev := lastNative(t, r); ev["state"] != "released" || ev["why"] != "the native harness exited" {
		t.Errorf("handback %v", ev)
	}
	if fileExists(r.nativeFile("json")) {
		t.Error("native.json outlived the handoff")
	}
	r.release("n3")
	if ev := lastNative(t, r); ev["state"] != "released" || ev["already"] != true {
		t.Errorf("second release %v", ev)
	}
}

func TestHandoffRefusesAMidTurnAgentUnlessForced(t *testing.T) {
	r := nativeRunner(t)
	r.busy.Store(true)
	r.handoff("n1", false)
	if ev := lastNative(t, r); ev["state"] != "busy" || r.handedOff() {
		t.Fatalf("busy %v", ev)
	}
	r.handoff("n2", true)
	if ev := lastNative(t, r); ev["state"] != "handed_off" || r.busy.Load() {
		t.Fatalf("forced %v", ev)
	}
}

func TestHandoffWithNobodyAttachingComesBack(t *testing.T) {
	r := nativeRunner(t)
	nativeGrace = 50 * time.Millisecond
	r.handoff("n1", false)
	waitNative(t, "the handback", func() bool { return !r.handedOff() })
	if ev := lastNative(t, r); ev["state"] != "released" || !strings.Contains(ev["why"].(string), "nobody opened it") {
		t.Errorf("%v", ev)
	}
}

func TestHandoffNeedsANativeHarness(t *testing.T) {
	r := nativeRunner(t)
	r.engine, r.model = "harness", "anthropic/claude-opus-5-5"
	r.handoff("n1", false)
	if ev := lastNative(t, r); ev["state"] != "error" || !strings.Contains(ev["error"].(string), "no native harness") {
		t.Errorf("harness engine: %v", ev)
	}
	r.engine, r.model = "", "codex/gpt-5.5-codex"
	r.handoff("n2", false)
	if ev := lastNative(t, r); ev["state"] != "error" || !strings.Contains(ev["error"].(string), "no Codex session yet") {
		t.Errorf("codex with no thread: %v", ev)
	}
	os.WriteFile(filepath.Join(r.stateDir, "codex-thread"), []byte("cx-123\n"), 0o600)
	r.effort = "max"
	r.handoff("n3", false)
	ev := lastNative(t, r)
	if ev["state"] != "handed_off" || ev["harness"] != "codex" || ev["session"] != "cx-123" {
		t.Fatalf("codex: %v", ev)
	}
	var l nativeLaunch
	b, _ := os.ReadFile(r.nativeFile("json"))
	json.Unmarshal(b, &l)
	if got := strings.Join(l.Args, " "); l.Bin != "codex" || !strings.HasPrefix(got, "resume cx-123 ") || !strings.Contains(got, `model_reasoning_effort="xhigh"`) {
		t.Errorf("codex launch %s %s", l.Bin, got)
	}
}

func TestHandbackImportsTheNativeTurns(t *testing.T) {
	r := nativeRunner(t)
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	file := filepath.Join(cfg, "projects", "-work", r.sessionID+".jsonl")
	os.MkdirAll(filepath.Dir(file), 0o700)
	os.WriteFile(file, []byte(`{"type":"user","message":{"role":"user","content":"from rux"}}`+"\n"), 0o600)
	r.handoff("n1", false)
	f, _ := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o600)
	for _, l := range []string{
		`{"type":"user","message":{"role":"user","content":"typed natively"}}`,
		`{"type":"user","isMeta":true,"message":{"role":"user","content":"caveat"}}`,
		`{"type":"user","message":{"role":"user","content":"<command-name>/model</command-name>"}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"tu1","name":"Bash","input":{"command":"ls"}}]}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu1","content":"a.go"}]}}`,
		`{"type":"assistant","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"a sub-agent"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"done natively"}]}}`,
		`{"type":"summary","summary":"x"}`,
	} {
		f.WriteString(l + "\n")
	}
	f.Close()
	r.release("n2")
	ev := lastNative(t, r)
	if ev["state"] != "released" || ev["imported"] != float64(4) {
		t.Fatalf("release %v", ev)
	}
	if !r.started.Load() {
		t.Error("the session isn't marked resumable")
	}
	var users []string
	r.mu.Lock()
	for _, l := range r.lines {
		var m wireMsg
		var e map[string]any
		json.Unmarshal(l, &m)
		json.Unmarshal(m.Ev, &e)
		if e["type"] == "rux_user" {
			users = append(users, e["text"].(string))
		}
	}
	r.mu.Unlock()
	if strings.Join(users, "|") != "typed natively" {
		t.Errorf("imported user turns %q", users)
	}
}

func TestRestartedRunnerKeepsTheHandoff(t *testing.T) {
	r := nativeRunner(t)
	r.handoff("n1", false)
	r2 := &runner{thread: "t1", stateDir: r.stateDir, dir: r.dir, inNotify: make(chan struct{}, 1)}
	if err := r2.load(); err != nil {
		t.Fatal(err)
	}
	defer r2.logf.Close()
	r2.restoreNative()
	if !r2.handedOff() || r2.native.harness != "claude" {
		t.Fatal("a restarted runner forgot the handoff")
	}
}

func TestNativeAPIWaitsForTheRunner(t *testing.T) {
	s, th, _ := testServer(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /runner", s.handleRunner)
	mux.HandleFunc("POST /api/threads/{id}/native", s.handleNative)
	mux.HandleFunc("POST /api/threads/{id}/native/release", s.handleNativeRelease)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	post := func(path, body string) (int, map[string]any) {
		resp, err := http.Post(srv.URL+path, "application/json", bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	if code, out := post("/api/threads/t1/native", `{}`); code != 409 || !strings.Contains(out["error"].(string), "isn't connected; send it a message") {
		t.Fatalf("no runner: %d %v", code, out)
	}

	// A runner that answers native requests.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	u := "ws" + strings.TrimPrefix(srv.URL, "http") + "/runner?thread=t1&token=" + url.QueryEscape("tok")
	c, _, err := websocket.Dial(ctx, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	c.SetReadLimit(wsReadLimit)
	writeJSON(ctx, c, wireMsg{T: "hello", Info: map[string]string{"version": "x", "acks": "1"}})
	var sync wireMsg
	readJSON(ctx, c, &sync)
	forced := make(chan bool, 2)
	go func() {
		seq := int64(0)
		for {
			var m wireMsg
			if err := readJSON(ctx, c, &m); err != nil {
				return
			}
			var ev []byte
			switch m.T {
			case "native":
				forced <- m.Info["force"] == "1"
				ev = ruxEv("rux_native", "id", m.ID, "state", "handed_off", "harness", "claude", "session", "s1",
					"attach", []string{"/r/rux", "__attach", "--state", "/r/t1"})
			case "native_release":
				ev = ruxEv("rux_native", "id", m.ID, "state", "attached", "error", "still attached")
			default:
				continue
			}
			seq++
			writeJSON(ctx, c, wireMsg{T: "event", Seq: seq, Ev: ev})
		}
	}()
	waitOutbox(t, "the runner", func() bool { th.mu.Lock(); defer th.mu.Unlock(); return th.send != nil })
	code, out := post("/api/threads/t1/native", `{"force":true}`)
	if code != 200 || out["state"] != "handed_off" || out["guest"] != "rv-x-0123456789ab" || out["session"] != "s1" || len(out["attach"].([]any)) != 4 {
		t.Fatalf("native: %d %v", code, out)
	}
	if !<-forced {
		t.Error("force didn't reach the runner")
	}
	th.mu.Lock()
	status := th.meta.Status
	th.mu.Unlock()
	if status != "native" {
		t.Errorf("status %q", status)
	}
	if code, out := post("/api/threads/t1/native/release", ``); code != 409 || out["state"] != "attached" {
		t.Errorf("release: %d %v", code, out)
	}
}

func TestNativeEventSkipsWhatIsntAConversation(t *testing.T) {
	for line, want := range map[string]string{
		`{"type":"user","message":{"content":"hi"}}`:                                   "rux_user",
		`{"type":"user","message":{"content":[{"type":"text","text":"hi"}]}}`:          "rux_user",
		`{"type":"assistant","message":{"content":[{"type":"text","text":"x"}]}}`:      "assistant",
		`{"type":"user","message":{"content":[{"type":"tool_result","content":"x"}]}}`: "user",
		`{"type":"user","message":{"content":"<local-command-stdout>x"}}`:              "",
		`{"type":"file-history-snapshot"}`:                                             "",
		`not json`:                                                                     "",
	} {
		ev := nativeEvent([]byte(line))
		var e struct{ Type string }
		json.Unmarshal(ev, &e)
		if e.Type != want {
			t.Errorf("%s: %q, want %q", line, e.Type, want)
		}
	}
}

func TestAttachUsesThisTerminal(t *testing.T) {
	env := terminalEnv([]string{"TERM=dumb", "ANTHROPIC_BASE_URL=http://proxy", "LANG=C"}, []string{"TERM=xterm-ghostty", "HOME=/x", "COLORTERM=truecolor"})
	if got := strings.Join(env, " "); got != "ANTHROPIC_BASE_URL=http://proxy TERM=xterm-ghostty COLORTERM=truecolor" {
		t.Errorf("env %s", got)
	}
}
