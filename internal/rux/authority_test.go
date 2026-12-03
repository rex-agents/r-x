package rux

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rix"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

type fakeVault struct {
	cred     Credential
	err      error
	calls    atomic.Int32
	secrets  map[string]string // for Secret; asked names are in asked
	asked    []string
	named    map[string]Credential // PROVIDER@ACCOUNT -> credential
	accounts []string              // PROVIDER[@ACCOUNT] asked of Credential
}

func (f *fakeVault) Credential(ctx context.Context, thread, provider, account string) (Credential, error) {
	f.calls.Add(1)
	f.accounts = append(f.accounts, provider+atAccount(account))
	if c, ok := f.named[provider+atAccount(account)]; ok {
		return c, nil
	}
	if account != "" {
		return Credential{}, missingAccount(provider, account)
	}
	return f.cred, f.err
}

func (f *fakeVault) Secret(ctx context.Context, thread, name, account string) (string, error) {
	f.calls.Add(1)
	f.asked = append(f.asked, name+atAccount(account))
	if v := f.secrets[name+atAccount(account)]; v != "" {
		return v, nil
	}
	return "", errors.New("no " + name)
}

func (f *fakeVault) Secrets(ctx context.Context, thread string, names []string) (map[string]string, error) {
	out := map[string]string{}
	for _, n := range names {
		f.asked = append(f.asked, n)
		v := f.secrets[n]
		if v == "" {
			return nil, errors.New("no " + n)
		}
		out[n] = v
	}
	return out, nil
}

func (f *fakeVault) GitHub(ctx context.Context, thread string) (*rixGitHubCred, error) {
	f.calls.Add(1)
	if v := f.secrets["github"]; v != "" {
		return &rixGitHubCred{Username: "x-access-token", Password: v}, nil
	}
	return nil, errors.New("no github")
}

// proxyServer is an authority with one thread (token "tok"), a vault and a fake upstream.
func proxyServer(t *testing.T, v VaultSource) (*server, *httptest.Server, *httptest.Server, chan *http.Request) {
	t.Helper()
	seen := make(chan *http.Request, 4)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: ok\n\n"))
	}))
	t.Cleanup(up.Close)
	s, _, _ := testServer(t)
	s.vaults = map[string]VaultSource{"local": v}
	s.proxy = newModelProxy(s)
	s.proxy.config = func() harnessConfig { return harnessConfig{} }
	for _, p := range []string{"anthropic", "openai"} {
		s.proxy.upstreams[p], _ = url.Parse(up.URL + "/base")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/proxy/{provider}/{path...}", s.handleProxy)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return s, srv, up, seen
}

func do(t *testing.T, req *http.Request) (*http.Response, string) {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var sb strings.Builder
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		sb.WriteString(sc.Text() + "\n")
	}
	return resp, sb.String()
}

func TestProxyRejectsBadToken(t *testing.T) {
	v := &fakeVault{cred: Credential{Kind: "api_key", Value: "sk-ant-api03-REAL"}}
	_, srv, _, seen := proxyServer(t, v)
	for _, hdr := range []map[string]string{nil, {"x-api-key": "nope"}, {"Authorization": "Bearer nope"}} {
		req, _ := http.NewRequest("POST", srv.URL+"/proxy/anthropic/v1/messages", strings.NewReader("{}"))
		for k, val := range hdr {
			req.Header.Set(k, val)
		}
		resp, _ := do(t, req)
		if resp.StatusCode != 401 {
			t.Errorf("headers %v: status %d, want 401", hdr, resp.StatusCode)
		}
	}
	if len(seen) != 0 || v.calls.Load() != 0 {
		t.Error("a request with a bad token reached the vault or upstream")
	}
	req, _ := http.NewRequest("POST", srv.URL+"/proxy/other/v1/x", nil)
	req.Header.Set("x-api-key", "tok")
	if resp, _ := do(t, req); resp.StatusCode != 404 {
		t.Errorf("unknown provider: status %d, want 404", resp.StatusCode)
	}
}

func TestProxyInjectsKeys(t *testing.T) {
	cases := []struct {
		name, provider string
		cred           Credential
		check          func(t *testing.T, h http.Header)
	}{
		{"anthropic api key", "anthropic", Credential{Kind: "api_key", Value: "sk-ant-api03-REAL"}, func(t *testing.T, h http.Header) {
			if h.Get("x-api-key") != "sk-ant-api03-REAL" || h.Get("Authorization") != "" {
				t.Errorf("headers %v", h)
			}
		}},
		{"anthropic subscription token", "anthropic", Credential{Kind: "oauth", Value: "sk-ant-oat01-REAL"}, func(t *testing.T, h http.Header) {
			if h.Get("Authorization") != "Bearer sk-ant-oat01-REAL" || h.Get("x-api-key") != "" {
				t.Errorf("headers %v", h)
			}
			if b := h.Get("anthropic-beta"); !strings.Contains(b, "oauth-2025-04-20") || !strings.Contains(b, "prompt-caching-2024-07-31") {
				t.Errorf("anthropic-beta = %q, want the client's beta plus oauth", b)
			}
		}},
		{"openai", "openai", Credential{Kind: "api_key", Value: "sk-REAL"}, func(t *testing.T, h http.Header) {
			if h.Get("Authorization") != "Bearer sk-REAL" || h.Get("x-api-key") != "" {
				t.Errorf("headers %v", h)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := &fakeVault{cred: c.cred}
			_, srv, _, seen := proxyServer(t, v)
			req, _ := http.NewRequest("POST", srv.URL+"/proxy/"+c.provider+"/v1/messages?beta=true", strings.NewReader(`{"a":1}`))
			req.Header.Set("x-api-key", "tok") // the SDK sends the thread token as its key
			req.Header.Set("Cookie", "session=1")
			req.Header.Set("anthropic-beta", "prompt-caching-2024-07-31")
			resp, body := do(t, req)
			if resp.StatusCode != 200 || !strings.Contains(body, "data: ok") {
				t.Fatalf("status %d body %q", resp.StatusCode, body)
			}
			up := <-seen
			if up.URL.Path != "/base/v1/messages" || up.URL.RawQuery != "beta=true" {
				t.Errorf("upstream got %s?%s", up.URL.Path, up.URL.RawQuery)
			}
			c.check(t, up.Header)
			if up.Header.Get("Cookie") != "" {
				t.Error("cookie forwarded upstream")
			}
			for k, vals := range up.Header {
				for _, val := range vals {
					if val == "tok" || strings.Contains(val, "Bearer tok") {
						t.Errorf("thread token reached upstream in %s", k)
					}
				}
			}
			// The client never sees the real key.
			for k, vals := range resp.Header {
				for _, val := range vals {
					if strings.Contains(val, c.cred.Value) {
						t.Errorf("key leaked to the client in %s", k)
					}
				}
			}
			if strings.Contains(body, c.cred.Value) {
				t.Error("key leaked to the client in the body")
			}
		})
	}
}

func TestProxyCachesAndFailsClean(t *testing.T) {
	v := &fakeVault{cred: Credential{Kind: "api_key", Value: "sk-REAL"}}
	s, srv, _, seen := proxyServer(t, v)
	now := time.Now()
	s.proxy.now = func() time.Time { return now }
	get := func() *http.Response {
		req, _ := http.NewRequest("POST", srv.URL+"/proxy/anthropic/v1/messages", nil)
		req.Header.Set("Authorization", "Bearer tok")
		resp, _ := do(t, req)
		return resp
	}
	get()
	get()
	<-seen
	<-seen
	if v.calls.Load() != 1 {
		t.Errorf("vault asked %d times within the TTL, want 1", v.calls.Load())
	}
	now = now.Add(vaultTTL + time.Second)
	get()
	<-seen
	if v.calls.Load() != 2 {
		t.Errorf("vault asked %d times after the TTL, want 2", v.calls.Load())
	}
	// A vault error surfaces as a 403 naming it, and never as a forwarded request.
	v.err = errors.New("rix is down")
	s.proxy.forget("local")
	if resp := get(); resp.StatusCode != 403 {
		t.Errorf("status %d, want 403", resp.StatusCode)
	}
	// A destroyed thread's token stops working.
	s.threads["t1"].setStatus("destroyed")
	if resp := get(); resp.StatusCode != 401 {
		t.Errorf("destroyed thread: status %d, want 401", resp.StatusCode)
	}
}

func TestLocalVaultOrder(t *testing.T) {
	v := &localVault{
		secrets: func(names ...string) (map[string]string, error) { return map[string]string{}, nil },
		agent:   func(a, s string) string { return "" },
		env:     func(string) string { return "" },
	}
	if _, err := v.Credential(context.Background(), "t", "anthropic", ""); err == nil || !strings.Contains(err.Error(), "rix secret set") {
		t.Errorf("missing key error = %v", err)
	}
	v.agent = func(a, s string) string {
		if a == "claude" && s == "token_file" {
			return "sk-ant-oat01-X"
		}
		return ""
	}
	if c, err := v.Credential(context.Background(), "t", "anthropic", ""); err != nil || c.Kind != "oauth" {
		t.Errorf("rix auth claude token: %v %v", c, err)
	}
	v.secrets = func(names ...string) (map[string]string, error) {
		return map[string]string{"ANTHROPIC_API_KEY": "sk-ant-api03-Y"}, nil
	}
	if c, _ := v.Credential(context.Background(), "t", "anthropic", ""); c.Kind != "api_key" || c.Value != "sk-ant-api03-Y" {
		t.Errorf("a rix secret should win over the agent file: %v", c)
	}
	v.env = func(n string) string { return map[string]string{"OPENAI_API_KEY": "sk-O"}[n] }
	if c, _ := v.Credential(context.Background(), "t", "openai", ""); c.Value != "sk-O" {
		t.Errorf("env fallback: %v", c)
	}
}

func TestRunnerModelEnv(t *testing.T) {
	r := &runner{token: "tok", modelProxy: "http://h:7701/"}
	env := r.modelEnv([]string{"PATH=/bin", "ANTHROPIC_API_KEY=real", "CLAUDE_CODE_OAUTH_TOKEN=real2"})
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "real") {
		t.Errorf("real keys survive: %v", env)
	}
	for _, want := range []string{"ANTHROPIC_BASE_URL=http://h:7701/proxy/anthropic", "ANTHROPIC_AUTH_TOKEN=tok", "OPENAI_BASE_URL=http://h:7701/proxy/openai/v1", "OPENAI_API_KEY=tok", "PATH=/bin"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %s in %v", want, env)
		}
	}
}

func TestResolvePlacement(t *testing.T) {
	s := &server{name: "mac"}
	cases := []struct {
		p       authapi.Placement
		vault   string
		local   bool
		wantErr bool
	}{
		{authapi.Placement{}, "", false, false},
		{authapi.Placement{Local: true}, "local", true, false},
		{authapi.Placement{Authority: "mac"}, "leader", false, false},
		{authapi.Placement{Authority: "other"}, "", false, true},
		{authapi.Placement{}, "bogus", false, true},
	}
	for _, c := range cases {
		local, _, err := s.resolvePlacement(c.p, c.vault)
		if (err != nil) != c.wantErr || local != c.local {
			t.Errorf("%+v vault %q: local=%v err=%v", c.p, c.vault, local, err)
		}
	}
	var req createReq
	if err := json.Unmarshal([]byte(`{"prompt":"x","placement":{"local":true,"authority":"mac"},"vault":"leader"}`), &req); err != nil ||
		!req.Placement.Local || req.Placement.Authority != "mac" || req.Vault != "leader" {
		t.Errorf("createReq JSON: %+v %v", req, err)
	}
}

func TestPackShape(t *testing.T) {
	s, th, _ := testServer(t)
	s.name = "mac"
	s.selfURL = "http://127.0.0.1:7700"
	s.guestLister = func() []roxGuest {
		return []roxGuest{{Name: "rv-x-0123456789ab", Phase: "ready", Backend: "container"}}
	}
	s.attach(th)
	child, err := openThread(filepath.Join(s.dataDir, "threads", "t2"), &threadMeta{ID: "t2", Parent: "t1", Title: "worker", Status: "running", Token: "x", Backend: "local"})
	if err != nil {
		t.Fatal(err)
	}
	s.threads["t2"] = child
	th.mu.Lock()
	th.appendLocked("runner", 1, json.RawMessage(`{"type":"result","total_cost_usd":0.5}`))
	th.mu.Unlock()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/pack", s.handlePack)
	mux.HandleFunc("GET /api/pack/stream", s.handlePackStream)
	mux.HandleFunc("GET /api/threads", s.handleList)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/pack")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var p authapi.Pack
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		t.Fatal(err)
	}
	if p.Leader != "mac" || p.Term != 0 || p.VaultHost != "mac" || !p.VaultOK || len(p.Authorities) != 1 {
		t.Fatalf("pack = %+v", p)
	}
	a := p.Authorities[0]
	if !a.Local || a.Status != "up" || a.Name != "mac" || a.Host.OS == "" || a.Host.CPUs < 1 || a.Host.GuestsMax < 1 || a.Host.GuestsUsed != 1 {
		t.Errorf("authority = %+v", a)
	}
	var parent authapi.ThreadSummary
	for _, ts := range a.Threads {
		if ts.ID == "t1" {
			parent = ts
		}
	}
	if parent.Authority != "mac" || parent.Guest == "" || parent.Cost != 0.5 || len(parent.SubAgents) != 1 || parent.SubAgents[0].ID != "t2" || parent.Updated == "" {
		t.Errorf("thread = %+v", parent)
	}
	for _, ts := range a.Threads {
		if ts.ID == "t2" && !ts.Placement.Local {
			t.Errorf("a local-backend thread should say placement.local: %+v", ts)
		}
	}
	// Wire names are the contract.
	raw, _ := json.Marshal(p)
	for _, k := range []string{`"leader"`, `"term"`, `"vault_host"`, `"vault_ok"`, `"authorities"`, `"guests_max"`, `"guests_used"`, `"subagents"`, `"placement"`} {
		if !strings.Contains(string(raw), k) {
			t.Errorf("pack JSON lacks %s: %s", k, raw)
		}
	}

	// /api/threads gains the pack fields beside the web app's.
	resp2, err := http.Get(srv.URL + "/api/threads")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	var list []map[string]any
	json.NewDecoder(resp2.Body).Decode(&list)
	if len(list) != 2 || list[0]["authority"] != "mac" || list[0]["title"] == nil || list[0]["subagents"] == nil {
		t.Errorf("threads = %v", list)
	}

	// The stream opens with a pack snapshot, then a thread.status on a change.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/pack/stream", nil)
	sresp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer sresp.Body.Close()
	sc := bufio.NewScanner(sresp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	next := func() (string, authapi.PackEvent) {
		var name string
		for sc.Scan() {
			l := sc.Text()
			if strings.HasPrefix(l, "event: ") {
				name = strings.TrimPrefix(l, "event: ")
			}
			if strings.HasPrefix(l, "data: ") {
				var ev struct {
					Type string          `json:"type"`
					Data json.RawMessage `json:"data"`
				}
				json.Unmarshal([]byte(strings.TrimPrefix(l, "data: ")), &ev)
				return name, authapi.PackEvent{Type: ev.Type, Data: ev.Data}
			}
		}
		t.Fatal("stream ended")
		return "", authapi.PackEvent{}
	}
	if name, ev := next(); name != "pack" || ev.Type != authapi.EventPack {
		t.Fatalf("first event %q %q", name, ev.Type)
	}
	th.setStatus("running")
	for {
		name, ev := next()
		if name == "thread.status" {
			var sum authapi.ThreadSummary
			json.Unmarshal(ev.Data.(json.RawMessage), &sum)
			if sum.ID != "t1" || sum.Status != "running" {
				t.Errorf("status event = %+v", sum)
			}
			break
		}
	}
}

func TestPlacementRoundTripAndSubAgents(t *testing.T) {
	s, th, _ := testServer(t)
	s.name, s.projects, s.started = "mac", map[string]*project{}, time.Now()
	s.roxBin, s.advertise = "/nonexistent/rox", "127.0.0.1:1"
	s.mu.Lock()
	s.ensureProjectLocked("").Zone = []string{"host"} // placement.local needs host in the zone
	s.mu.Unlock()
	s.attach(th)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/threads", s.handleCreate)
	mux.HandleFunc("GET /api/pack", s.handlePack)
	mux.HandleFunc("GET /api/threads/{id}/subagents/{sub}/events/page", s.subAgent(s.handleEventsPage))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/api/threads", "application/json", strings.NewReader(`{"prompt":"x","placement":{"local":true}}`))
	if err != nil || resp.StatusCode != 201 {
		t.Fatalf("create: %v %v", resp, err)
	}
	var created struct {
		ID        string
		Placement authapi.Placement
	}
	json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()
	if !created.Placement.Local {
		t.Errorf("the create reply lost placement.local: %+v", created)
	}
	pr, _ := http.Get(srv.URL + "/api/pack")
	var p authapi.Pack
	json.NewDecoder(pr.Body).Decode(&p)
	pr.Body.Close()
	found := false
	for _, ts := range p.Authorities[0].Threads {
		if ts.ID == created.ID {
			found = true
			if !ts.Placement.Local {
				t.Errorf("ThreadSummary.placement = %+v, want local", ts.Placement)
			}
		}
	}
	if !found {
		t.Fatal("new thread not in the pack")
	}
	if p.Authorities[0].Started == "" {
		t.Error("started is empty")
	}

	// A sub-agent's conversation is served under its parent only.
	child, _ := openThread(filepath.Join(s.dataDir, "threads", "c1"), &threadMeta{ID: "c1", Parent: "t1", Token: "c", Status: "idle"})
	child.event(json.RawMessage(`{"type":"result"}`))
	s.threads["c1"] = child
	for url, want := range map[string]int{"/api/threads/t1/subagents/c1/events/page": 200, "/api/threads/" + created.ID + "/subagents/c1/events/page": 404, "/api/threads/t1/subagents/zz/events/page": 404} {
		r, err := http.Get(srv.URL + url)
		if err != nil || r.StatusCode != want {
			t.Errorf("%s: %v %v", url, r, err)
		}
		r.Body.Close()
	}

	// Archived threads report the status "archived".
	th.mu.Lock()
	th.meta.Archived = true
	th.mu.Unlock()
	if sum := s.summaryOf(th); sum.Status != "archived" || !sum.Archived {
		t.Errorf("archived summary = %+v", sum)
	}
}

// chatgptProxy is proxyServer with the ChatGPT backend at the fake upstream's /backend-api/codex,
// and thread t1 on Codex.
func chatgptProxy(t *testing.T, v VaultSource) (*server, *httptest.Server, chan *http.Request) {
	s, srv, up, seen := proxyServer(t, v)
	s.proxy.chatgpt, _ = url.Parse(up.URL + "/backend-api/codex")
	s.threads["t1"].mu.Lock()
	s.threads["t1"].meta.Model = "codex/gpt-6"
	s.threads["t1"].mu.Unlock()
	return s, srv, seen
}

// A ChatGPT sign-in sends a Codex thread's Responses requests where codex sends them when signed
// in with ChatGPT, with the access token and the account header, never the thread token.
func TestProxyChatGPTLogin(t *testing.T) {
	v := &fakeVault{cred: Credential{Kind: "chatgpt", Value: "at-REAL", Account: "acct-1"}}
	_, srv, seen := chatgptProxy(t, v)
	req, _ := http.NewRequest("POST", srv.URL+"/proxy/openai/v1/responses", strings.NewReader(`{"model":"gpt-6","stream":true}`))
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("originator", "codex_exec")
	resp, body := do(t, req)
	if resp.StatusCode != 200 || !strings.Contains(body, "data: ok") {
		t.Fatalf("status %d body %q", resp.StatusCode, body)
	}
	up := <-seen
	if up.URL.Path != "/backend-api/codex/responses" {
		t.Errorf("upstream path %s", up.URL.Path)
	}
	if up.Header.Get("Authorization") != "Bearer at-REAL" || up.Header.Get("chatgpt-account-id") != "acct-1" || up.Header.Get("originator") != "codex_exec" {
		t.Errorf("upstream headers %v", up.Header)
	}
	if strings.Contains(body, "at-REAL") {
		t.Error("access token leaked to the client")
	}
	// Only /v1/... maps onto the backend.
	req, _ = http.NewRequest("GET", srv.URL+"/proxy/openai/models", nil)
	req.Header.Set("Authorization", "Bearer tok")
	if resp, _ := do(t, req); resp.StatusCode != 404 {
		t.Errorf("non-/v1 path: status %d", resp.StatusCode)
	}
}

// The ChatGPT sign-in is for Codex only: a thread on another engine is refused it, with what to
// store instead.
func TestProxyChatGPTLoginIsCodexOnly(t *testing.T) {
	v := &fakeVault{cred: Credential{Kind: "chatgpt", Value: "at-REAL", Account: "acct-1"}}
	s, srv, seen := chatgptProxy(t, v)
	for _, c := range []struct{ model, engine string }{{"opus", ""}, {"openai/gpt-6", "harness"}, {"codex/gpt-6", "harness"}} {
		s.threads["t1"].mu.Lock()
		s.threads["t1"].meta.Model, s.threads["t1"].meta.Engine = c.model, c.engine
		s.threads["t1"].mu.Unlock()
		req, _ := http.NewRequest("POST", srv.URL+"/proxy/openai/v1/chat/completions", strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer tok")
		resp, body := do(t, req)
		if resp.StatusCode != 403 || !strings.Contains(body, "only Codex threads") || !strings.Contains(body, "rix secret set OPENAI_API_KEY") {
			t.Errorf("%s/%s: status %d body %s", c.model, c.engine, resp.StatusCode, body)
		}
	}
	if len(seen) != 0 {
		t.Error("a non-Codex request reached the upstream with the ChatGPT sign-in")
	}
}

// A ChatGPT token isn't held past its expiry (less a margin), and one the backend refuses is
// dropped, so the vault gets the chance to reread and refresh it.
func TestProxyChatGPTTokenLifetime(t *testing.T) {
	now := time.Now()
	v := &fakeVault{cred: Credential{Kind: "chatgpt", Value: "at-1", Account: "a", Expires: now.Add(chatgptExpiryMargin + 2*time.Minute)}}
	s, srv, seen := chatgptProxy(t, v)
	s.proxy.now = func() time.Time { return now }
	get := func() {
		req, _ := http.NewRequest("POST", srv.URL+"/proxy/openai/v1/responses", strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer tok")
		do(t, req)
		<-seen
	}
	get()
	get()
	if v.calls.Load() != 1 {
		t.Fatalf("vault asked %d times, want 1", v.calls.Load())
	}
	now = now.Add(3 * time.Minute) // within the margin of its expiry, well within the TTL
	get()
	if v.calls.Load() != 2 {
		t.Errorf("vault asked %d times after the token neared expiry, want 2", v.calls.Load())
	}
}

func TestProxyDropsRefusedCredential(t *testing.T) {
	v := &fakeVault{cred: Credential{Kind: "chatgpt", Value: "at-1", Account: "a"}}
	s, _, _, _ := proxyServer(t, v)
	var n atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte("ok"))
	}))
	t.Cleanup(up.Close)
	s.proxy.chatgpt, _ = url.Parse(up.URL)
	s.threads["t1"].meta.Model = "codex"
	mux := http.NewServeMux()
	mux.HandleFunc("/proxy/{provider}/{path...}", s.handleProxy)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	for i, want := range []int{401, 200} {
		req, _ := http.NewRequest("POST", srv.URL+"/proxy/openai/v1/responses", nil)
		req.Header.Set("Authorization", "Bearer tok")
		if resp, _ := do(t, req); resp.StatusCode != want {
			t.Errorf("request %d: status %d, want %d", i, resp.StatusCode, want)
		}
	}
	if v.calls.Load() != 2 {
		t.Errorf("vault asked %d times, want 2: the refused token must not be reused", v.calls.Load())
	}
}

// The local vault's openai order: API keys (rix secret, rix auth codex --api-key, env) first,
// then the ChatGPT sign-in rix auth codex recorded; with neither, an error naming all three.
func TestLocalVaultOpenAIPrecedence(t *testing.T) {
	ctx := context.Background()
	login := func(_ context.Context, account string) (rix.CodexToken, bool, error) {
		return rix.CodexToken{Access: "at-LOGIN", AccountID: "acct"}, true, nil
	}
	v := &localVault{
		secrets: func(names ...string) (map[string]string, error) { return map[string]string{}, nil },
		agent:   func(a, s string) string { return "" },
		env:     func(string) string { return "" },
	}
	_, err := v.Credential(ctx, "t", "openai", "")
	for _, want := range []string{"rix secret set OPENAI_API_KEY", "rix auth codex --api-key", "codex login, then: rix auth codex"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("no credential: %v lacks %q", err, want)
		}
	}
	v.codexLogin = login
	if c, err := v.Credential(ctx, "t", "openai", ""); err != nil || c.Kind != "chatgpt" || c.Value != "at-LOGIN" || c.Account != "acct" {
		t.Errorf("ChatGPT login: %+v %v", c, err)
	}
	v.env = func(n string) string { return map[string]string{"OPENAI_API_KEY": "sk-ENV"}[n] }
	if c, _ := v.Credential(ctx, "t", "openai", ""); c.Kind != "api_key" || c.Value != "sk-ENV" {
		t.Errorf("an API key should win over the ChatGPT login: %+v", c)
	}
	v.env = func(string) string { return "" }
	v.codexLogin = func(context.Context, string) (rix.CodexToken, bool, error) {
		return rix.CodexToken{}, true, errors.New("the ChatGPT sign-in in /x has expired")
	}
	if _, err := v.Credential(ctx, "t", "openai", ""); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Errorf("a broken login's error should surface: %v", err)
	}
	v.codexLogin = func(context.Context, string) (rix.CodexToken, bool, error) {
		return rix.CodexToken{APIKey: "sk-IN-AUTH-JSON"}, true, nil
	}
	if c, _ := v.Credential(ctx, "t", "openai", ""); c.Kind != "api_key" || c.Value != "sk-IN-AUTH-JSON" {
		t.Errorf("an API-key login file: %+v", c)
	}
}
