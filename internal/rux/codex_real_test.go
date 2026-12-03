package rux

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/harness"
)

// The real Codex CLI against the authority's model proxy, as a thread's bridge runs it: Codex
// must send its requests to the proxy with the thread token, never to OpenAI with whatever
// sign-in it has, and the proxy forwards them with the vault's credential. This needs codex on
// PATH (npm i -g @openai/codex) and skips without it.

// fakeResponses is a model upstream that answers every Responses request with a short streamed
// turn, recording what it was sent.
type fakeResponses struct {
	mu   sync.Mutex
	reqs []*http.Request
}

const responsesTurn = `event: response.created
data: {"type":"response.created","response":{"id":"resp_1"}}

event: response.output_item.done
data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","role":"assistant","id":"msg_1","content":[{"type":"output_text","text":"pong"}]}}

event: response.completed
data: {"type":"response.completed","response":{"id":"resp_1","usage":{"input_tokens":3,"input_tokens_details":{"cached_tokens":0},"output_tokens":1,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":4}}}

`

func (f *fakeResponses) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	f.mu.Lock()
	f.reqs = append(f.reqs, r)
	f.mu.Unlock()
	if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/responses") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Write([]byte(responsesTurn))
}

func (f *fakeResponses) seen() []*http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*http.Request(nil), f.reqs...)
}

// realCodexProxy is an authority with thread t1 (token "tok") on Codex, whose built-in openai
// and ChatGPT upstreams are a fake Responses server. Requests reaching the proxy are recorded.
func realCodexProxy(t *testing.T, v VaultSource) (proxyURL string, up *fakeResponses, atProxy func() []http.Header) {
	t.Helper()
	up = &fakeResponses{}
	upSrv := httptest.NewServer(up)
	t.Cleanup(upSrv.Close)
	s, _, _ := testServer(t)
	s.vaults = map[string]VaultSource{"local": v}
	s.proxy = newModelProxy(s)
	s.proxy.config = func() harnessConfig { return harnessConfig{} }
	s.proxy.upstreams["openai"], _ = url.Parse(upSrv.URL + "/openai")
	s.proxy.chatgpt, _ = url.Parse(upSrv.URL + "/backend-api/codex")
	s.threads["t1"].meta.Model = "codex"
	var mu sync.Mutex
	var hdrs []http.Header
	mux := http.NewServeMux()
	mux.HandleFunc("/proxy/{provider}/{path...}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hdrs = append(hdrs, r.Header.Clone())
		mu.Unlock()
		s.handleProxy(w, r)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL, up, func() []http.Header {
		mu.Lock()
		defer mu.Unlock()
		return append([]http.Header(nil), hdrs...)
	}
}

// runRealCodex runs one turn of the real codex through the bridge's engine, with the env and
// config a thread's runner gives it, in home (its HOME and CODEX_HOME), and returns the reply
// or the error.
func runRealCodex(t *testing.T, bin, proxy, home string, c *harness.Codex) (string, error) {
	t.Helper()
	r := &runner{token: "tok", modelProxy: proxy}
	// A guest has no sign-in of its own; a stray OPENAI_API_KEY here must not be used either.
	env := r.modelEnv(append(os.Environ(), "HOME="+home, "CODEX_HOME="+filepath.Join(home, ".codex"), "OPENAI_API_KEY=sk-GUEST-MUST-NOT-BE-USED"))
	os.MkdirAll(filepath.Join(home, ".codex"), 0o700)
	c.Bypass = true
	c.Config = codexProxyConfig(proxy)
	var cmd *exec.Cmd
	c.Command = func(a []string) *exec.Cmd {
		cmd = exec.Command(bin, a...)
		cmd.Env, cmd.Dir = env, home
		return cmd
	}
	reply, err := c.RunTurn(context.Background(), "say pong", &bridgeSink{emit: func(map[string]any) {}})
	if cmd != nil && cmd.Process != nil {
		// RunTurn starts codex in its own process group; what it left running there (a plugin
		// sync's git clone into home) goes before home is removed.
		pgid := cmd.Process.Pid
		t.Cleanup(func() { reapGroup(pgid) })
	}
	return reply, err
}

// codexHome is a HOME for the real codex. The test's cleanup removes it with retries, as codex
// can still be writing there for a moment as it ends.
func codexHome(t *testing.T) string {
	t.Helper()
	return dataTempDir(t)
}

// reapGroup kills process group pgid and waits, up to 10s, until it's gone.
func reapGroup(pgid int) {
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if syscall.Kill(-pgid, 0) == syscall.ESRCH {
			return
		}
	}
}

func codexBin(t *testing.T) string {
	bin, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("codex isn't installed (npm i -g @openai/codex)")
	}
	return bin
}

func TestRealCodexThroughTheProxy(t *testing.T) {
	bin := codexBin(t)
	cases := []struct {
		name     string
		cred     Credential
		path     string
		wantAuth string
		account  string
	}{
		{"api key", Credential{Kind: "api_key", Value: "sk-REAL"}, "/openai/v1/responses", "Bearer sk-REAL", ""},
		{"chatgpt login", Credential{Kind: "chatgpt", Value: "at-REAL", Account: "acct-1"}, "/backend-api/codex/responses", "Bearer at-REAL", "acct-1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proxy, up, atProxy := realCodexProxy(t, &fakeVault{cred: tc.cred})
			c, home := &harness.Codex{}, codexHome(t)
			reply, err := runRealCodex(t, bin, proxy, home, c)
			if err != nil || reply != "pong" {
				t.Fatalf("turn: %q %v", reply, err)
			}
			thread := c.Thread()
			if thread == "" {
				t.Fatal("no Codex thread id")
			}
			// A second turn resumes the thread (codex exec resume) and goes the same way.
			if reply, err := runRealCodex(t, bin, proxy, home, c); err != nil || reply != "pong" {
				t.Fatalf("resumed turn: %q %v", reply, err)
			}
			hs := atProxy()
			if len(hs) < 2 {
				t.Fatalf("%d requests reached the proxy, want one per turn at least", len(hs))
			}
			for _, h := range hs {
				if h.Get("Authorization") != "Bearer tok" {
					t.Errorf("codex sent the proxy %q, want the thread token", h.Get("Authorization"))
				}
			}
			var n int
			for _, r := range up.seen() {
				if r.URL.Path != tc.path {
					t.Errorf("upstream got %s %s, want %s", r.Method, r.URL.Path, tc.path)
					continue
				}
				n++
				if r.Header.Get("Authorization") != tc.wantAuth || r.Header.Get("chatgpt-account-id") != tc.account {
					t.Errorf("upstream auth %q account %q", r.Header.Get("Authorization"), r.Header.Get("chatgpt-account-id"))
				}
			}
			if n < 2 {
				t.Errorf("%d Responses requests upstream, want one per turn", n)
			}
		})
	}
}

// With no credential, the proxy refuses and Codex's turn fails with the proxy's message, which
// says what to store.
func TestRealCodexNoCredential(t *testing.T) {
	bin := codexBin(t)
	v := &localVault{
		secrets: func(names ...string) (map[string]string, error) { return map[string]string{}, nil },
		agent:   func(a, s string) string { return "" },
		env:     func(string) string { return "" },
	}
	proxy, up, _ := realCodexProxy(t, v)
	_, err := runRealCodex(t, bin, proxy, codexHome(t), &harness.Codex{})
	if err == nil || !strings.Contains(err.Error(), "rix secret set OPENAI_API_KEY") || !strings.Contains(err.Error(), "rix auth codex") {
		t.Errorf("turn error %v, want the proxy's message", err)
	}
	if len(up.seen()) != 0 {
		t.Error("a request went upstream without a credential")
	}
}
