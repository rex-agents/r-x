package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rix"
)

// accountThread adds a thread with token tok pinned to accounts.
func accountThread(t *testing.T, s *server, id, tok string, accounts map[string]string) *thread {
	t.Helper()
	th, err := openThread(filepath.Join(s.dataDir, "threads", id), &threadMeta{ID: id, Token: tok, Status: "idle", Backend: "rox", Accounts: accounts})
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.threads[id] = th
	s.mu.Unlock()
	return th
}

// The proxy asks the vault for the thread's pinned account, per provider, and sends that credential.
func TestProxyUsesPinnedAccount(t *testing.T) {
	up := newFakeUpstream(t)
	cfg := harnessConfig{Providers: map[string]providerConf{
		"gemini": {Kind: "openai", BaseURL: up.URL + "/v1beta/openai", Key: "GEMINI_API_KEY"},
	}}
	v := &fakeVault{
		cred: Credential{Kind: "api_key", Value: "sk-ant-api03-DEFAULT"},
		named: map[string]Credential{
			"anthropic@work":   {Kind: "oauth", Value: "sk-ant-oat01-WORK"},
			"anthropic@client": {Kind: "api_key", Value: "sk-ant-api03-CLIENT"},
			"openai@client":    {Kind: "api_key", Value: "sk-CLIENT"},
		},
		secrets: map[string]string{"GEMINI_API_KEY": "g-DEFAULT", "GEMINI_API_KEY@work": "g-WORK"},
	}
	s, srv := customProxy(t, cfg, v, up.URL+"/base")
	accountThread(t, s, "tw", "tok-work", map[string]string{"anthropic": "work", "gemini": "work"})
	accountThread(t, s, "tc", "tok-client", map[string]string{"anthropic": "client", "openai": "client"})
	accountThread(t, s, "tg", "tok-gone", map[string]string{"anthropic": "gone"})

	cases := []struct {
		tok, provider, path string
		check               func(h http.Header) bool
	}{
		{"tok", "anthropic", "/v1/messages", func(h http.Header) bool { return h.Get("x-api-key") == "sk-ant-api03-DEFAULT" }},
		{"tok-work", "anthropic", "/v1/messages", func(h http.Header) bool {
			return h.Get("Authorization") == "Bearer sk-ant-oat01-WORK" && strings.Contains(h.Get("anthropic-beta"), oauthBeta)
		}},
		{"tok-client", "anthropic", "/v1/messages", func(h http.Header) bool { return h.Get("x-api-key") == "sk-ant-api03-CLIENT" }},
		{"tok-client", "openai", "/v1/chat/completions", func(h http.Header) bool { return h.Get("Authorization") == "Bearer sk-CLIENT" }},
		{"tok-work", "gemini", "/v1/chat/completions", func(h http.Header) bool { return h.Get("Authorization") == "Bearer g-WORK" }},
		// A provider the thread pins no account for uses the default.
		{"tok-client", "gemini", "/v1/chat/completions", func(h http.Header) bool { return h.Get("Authorization") == "Bearer g-DEFAULT" }},
	}
	for _, c := range cases {
		resp, body := proxyReq(t, "POST", srv.URL+"/proxy/"+c.provider+c.path, map[string]string{"x-api-key": c.tok})
		if resp.StatusCode != 200 {
			t.Fatalf("%s %s: %d %s", c.tok, c.provider, resp.StatusCode, body)
		}
		if r := up.next(t); !c.check(r.Header) {
			t.Errorf("%s %s: upstream headers %v", c.tok, c.provider, r.Header)
		}
	}

	// A missing account is an error naming provider and account; nothing goes upstream.
	resp, body := proxyReq(t, "POST", srv.URL+"/proxy/anthropic/v1/messages", map[string]string{"x-api-key": "tok-gone"})
	if resp.StatusCode != 403 || !strings.Contains(body, "anthropic@gone") || !strings.Contains(body, "rix auth claude --account gone") {
		t.Errorf("missing account: %d %q", resp.StatusCode, body)
	}
	select {
	case r := <-up.seen:
		t.Errorf("a request with a missing account went upstream: %v", r.Header)
	case <-time.After(50 * time.Millisecond):
	}
	// The cache is per account: the default thread's credential didn't serve the work thread.
	if !contains(v.accounts, "anthropic@work") || !contains(v.accounts, "anthropic") {
		t.Errorf("vault asked %v", v.accounts)
	}
}

// The local vault looks a named account up in its own storage only: never the default's
// secrets, files or environment.
func TestLocalVaultAccounts(t *testing.T) {
	v := &localVault{
		secrets: func(names ...string) (map[string]string, error) {
			return map[string]string{"ANTHROPIC_API_KEY": "sk-ant-api03-DEFAULT", "GEMINI_API_KEY": "g-DEFAULT"}, nil
		},
		accountSecrets: func(account string, names ...string) (map[string]string, error) {
			if account == "work" {
				return map[string]string{"GEMINI_API_KEY": "g-WORK"}, nil
			}
			return map[string]string{}, nil
		},
		agent: func(a, s string) string { return "sk-ant-oat01-DEFAULT" },
		accountAgent: func(agent, account, setting string) string {
			switch {
			case agent == "claude" && account == "work" && setting == "token_file":
				return "sk-ant-oat01-WORK"
			case agent == "codex" && account == "chat" && setting == "auth_file":
				return `{"tokens":{}}`
			}
			return ""
		},
		env: func(n string) string { return "ENV-" + n },
	}
	ctx := context.Background()
	if c, err := v.Credential(ctx, "t", "anthropic", "work"); err != nil || c.Value != "sk-ant-oat01-WORK" || c.Kind != "oauth" {
		t.Errorf("anthropic@work: %v %v", c, err)
	}
	if c, err := v.Credential(ctx, "t", "anthropic", ""); err != nil || c.Value != "sk-ant-api03-DEFAULT" {
		t.Errorf("anthropic default: %v %v", c, err)
	}
	if _, err := v.Credential(ctx, "t", "openai", "work"); err == nil || !strings.Contains(err.Error(), "no openai account named work") {
		t.Errorf("openai@work should be missing, not the env's: %v", err)
	}
	if _, err := v.Credential(ctx, "t", "openai", "chat"); err == nil || !strings.Contains(err.Error(), "no openai account named chat") {
		t.Errorf("a ChatGPT login account, without a login reader: %v", err)
	}
	// With the login file rix recorded for the account, the proxy uses its ChatGPT sign-in; the
	// default's login is never asked for a named account.
	var asked []string
	v.codexLogin = func(_ context.Context, account string) (rix.CodexToken, bool, error) {
		asked = append(asked, account)
		if account == "chat" {
			return rix.CodexToken{Access: "at-CHAT", AccountID: "acct-chat"}, true, nil
		}
		return rix.CodexToken{}, false, nil
	}
	if c, err := v.Credential(ctx, "t", "openai", "chat"); err != nil || c.Kind != "chatgpt" || c.Value != "at-CHAT" || c.Account != "acct-chat" {
		t.Errorf("a ChatGPT login account: %+v %v", c, err)
	}
	if _, err := v.Credential(ctx, "t", "openai", "work"); err == nil || strings.Join(asked, ",") != "chat,work" {
		t.Errorf("openai@work with no login: %v, logins asked %v", err, asked)
	}
	if s, err := v.Secret(ctx, "t", "GEMINI_API_KEY", "work"); err != nil || s != "g-WORK" {
		t.Errorf("gemini@work: %q %v", s, err)
	}
	if _, err := v.Secret(ctx, "t", "GEMINI_API_KEY", "home"); err == nil || !strings.Contains(err.Error(), "rix secret set GEMINI_API_KEY --account home") {
		t.Errorf("gemini@home: %v", err)
	}
}

func withAccounts(t *testing.T, list []rixAccount) {
	t.Helper()
	old := rixAccounts
	rixAccounts = func() ([]rixAccount, error) { return list, nil }
	t.Cleanup(func() { rixAccounts = old })
}

func TestAccountsByProvider(t *testing.T) {
	cfg := harnessConfig{Providers: map[string]providerConf{"corp": {Kind: "anthropic", BaseURL: "https://corp.example", Key: "CORP_KEY"}}}
	got := accountsByProvider(cfg, []rixAccount{
		{Provider: "anthropic", Name: "work", Kind: "oauth", Agent: "claude"},
		{Provider: "anthropic", Name: "work", Kind: "api_key", Secret: "ANTHROPIC_API_KEY"},
		{Provider: "anthropic", Name: "home", Kind: "api_key", Secret: "ANTHROPIC_API_KEY"},
		{Provider: "openai", Name: "client-x", Kind: "chatgpt_login", Agent: "codex"},
		{Provider: "GEMINI_API_KEY", Name: "work", Kind: "secret", Secret: "GEMINI_API_KEY"},
		{Provider: "CORP_KEY", Name: "eu", Kind: "secret", Secret: "CORP_KEY"},
	})
	want := map[string][]string{"anthropic": {"home", "work"}, "openai": {"client-x"}, "gemini": {"work"}, "corp": {"eu"}}
	b1, _ := json.Marshal(got)
	b2, _ := json.Marshal(want)
	if string(b1) != string(b2) {
		t.Errorf("got %s, want %s", b1, b2)
	}
	if len(accountsByProvider(cfg, nil)) != 0 {
		t.Error("no accounts should list no providers")
	}
}

// A thread pins its project's accounts when it's made; editing the project changes new threads
// only. The lead uses defaults; a manager its project's; a sub-agent its parent's.
func TestThreadsPinAccounts(t *testing.T) {
	withAccounts(t, []rixAccount{
		{Provider: "anthropic", Name: "work", Kind: "oauth", Agent: "claude"},
		{Provider: "anthropic", Name: "home", Kind: "oauth", Agent: "claude"},
		{Provider: "openai", Name: "client-x", Kind: "api_key", Agent: "codex"},
	})
	s, _ := resourceServer(t)
	t.Cleanup(func() { settle(t, s) })
	s.mu.Lock()
	p := s.ensureProjectLocked("https://github.com/acme/app.git")
	s.mu.Unlock()
	mux := http.NewServeMux()
	mux.HandleFunc("PATCH /api/projects/{id}", s.handleProjectUpdate)
	mux.HandleFunc("GET /api/projects/{id}", s.handleProjectGet)
	mux.HandleFunc("GET /api/accounts", s.handleAccounts)
	mux.HandleFunc("POST /api/threads", s.handleCreate)
	api := httptest.NewServer(mux)
	t.Cleanup(api.Close)
	call := func(method, path, body string) (int, string) {
		req, _ := http.NewRequest(method, api.URL+path, strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		b.ReadFrom(resp.Body)
		return resp.StatusCode, b.String()
	}

	// The settings round-trip, and refuse what rix doesn't have.
	if code, body := call("GET", "/api/accounts", ""); code != 200 || !strings.Contains(body, `"anthropic":["home","work"]`) {
		t.Errorf("accounts: %d %s", code, body)
	}
	if code, body := call("PATCH", "/api/projects/"+p.ID, `{"accounts":{"anthropic":"work","openai":"client-x"}}`); code != 200 {
		t.Fatalf("patch: %d %s", code, body)
	}
	if _, body := call("GET", "/api/projects/"+p.ID, ""); !strings.Contains(body, `"accounts":{"anthropic":"work","openai":"client-x"}`) {
		t.Errorf("get: %s", body)
	}
	for _, bad := range []string{`{"anthropic":"nope"}`, `{"anthropic":"Bad Name"}`, `{"nosuch":"work"}`} {
		if code, body := call("PATCH", "/api/projects/"+p.ID, `{"accounts":`+bad+`}`); code != 400 {
			t.Errorf("%s: %d %s", bad, code, body)
		}
	}

	worker, err := s.createThread(createReq{Project: p.ID, Prompt: "work"})
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := s.createThread(createReq{Project: p.ID, Prompt: "plan", Kind: "manager"})
	if err != nil {
		t.Fatal(err)
	}
	lead, err := s.createThread(createReq{Project: p.ID, Prompt: "hi", Kind: "lead"})
	if err != nil {
		t.Fatal(err)
	}
	// The create API can't choose an account.
	code, body := call("POST", "/api/threads", `{"project":"`+p.ID+`","prompt":"x","accounts":{"anthropic":"home"}}`)
	if code != 201 || !strings.Contains(body, `"accounts":{"anthropic":"work","openai":"client-x"}`) {
		t.Errorf("api create: %d %s", code, body)
	}

	// Editing the project now changes new threads only.
	if code, body := call("PATCH", "/api/projects/"+p.ID, `{"accounts":{"anthropic":"home"}}`); code != 200 {
		t.Fatalf("patch: %d %s", code, body)
	}
	later, err := s.createThread(createReq{Project: p.ID, Prompt: "later"})
	if err != nil {
		t.Fatal(err)
	}
	// A sub-agent of the first worker keeps the worker's accounts, not the project's new ones.
	res, err := s.callManagerTool(worker, "start_thread", json.RawMessage(`{"prompt":"sub","title":"sub"}`))
	if err != nil {
		t.Fatal(err)
	}
	var sub *thread
	s.mu.Lock()
	for _, th := range s.threads {
		if th.meta.Parent == worker.meta.ID {
			sub = th
		}
	}
	s.mu.Unlock()
	if sub == nil {
		t.Fatalf("no sub-agent: %v", res)
	}
	// The manager's new workers get the project's current accounts.
	if _, err := s.callManagerTool(mgr, "start_thread", json.RawMessage(`{"prompt":"from the manager","title":"m"}`)); err != nil {
		t.Fatal(err)
	}
	var fromMgr *thread
	s.mu.Lock()
	for _, th := range s.threads {
		if th.meta.Parent == mgr.meta.ID {
			fromMgr = th
		}
	}
	s.mu.Unlock()

	for _, c := range []struct {
		name string
		th   *thread
		want string
	}{
		{"worker", worker, "anthropic@work, openai@client-x"},
		{"manager", mgr, "anthropic@work, openai@client-x"},
		{"lead", lead, ""},
		{"later", later, "anthropic@home"},
		{"sub-agent", sub, "anthropic@work, openai@client-x"},
		{"manager's worker", fromMgr, "anthropic@home"},
	} {
		if got := accountsText(c.th.view().Accounts); got != c.want {
			t.Errorf("%s: accounts %q, want %q", c.name, got, c.want)
		}
	}
	// Pinned on disk too: a restart keeps them.
	reopened, err := openThread(worker.dir, nil)
	if err == nil && accountsText(reopened.meta.Accounts) != "anthropic@work, openai@client-x" {
		t.Errorf("reopened: %v", reopened.meta.Accounts)
	}
	// Clearing goes back to the defaults.
	if code, body := call("PATCH", "/api/projects/"+p.ID, `{"accounts":{}}`); code != 200 || strings.Contains(body, `"accounts"`) {
		t.Errorf("clear: %d %s", code, body)
	}
}

func TestRoxAccountArgs(t *testing.T) {
	got := strings.Join(roxAccountArgs(map[string]string{"anthropic": "work", "openai": "x", "gemini": "y"}), " ")
	if got != "--account claude=work --account codex=x" {
		t.Errorf("got %q", got)
	}
}
