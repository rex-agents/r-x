package rux

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rix"
	"github.com/rex-agents/r-x/internal/rux/quorum"
	"github.com/rex-agents/r-x/internal/sys"
)

// The model proxy. Guests never hold model keys: they get ANTHROPIC_BASE_URL and
// OPENAI_BASE_URL pointing at the authority's guest listener, and their thread token as the
// API key. The proxy checks the token, swaps in the real key from the thread's vault source,
// and forwards the request. Real keys live in memory only, for vaultTTL.
//
// Every provider the authority knows is served at /proxy/NAME: the built-ins and those in the
// authority's own ~/.rux/harness.json (the proxying host's, in a pack too). An Anthropic-kind
// provider's API root is /proxy/NAME (clients add /v1/messages); an OpenAI-kind one's base
// URL (its "…/v1") is /proxy/NAME/v1. Built-in anthropic and openai at their own hosts keep
// their credential lookup (API key or Claude subscription); other providers get the rix
// secret harness.json names as their key, or none.

const (
	vaultTTL      = 10 * time.Minute
	oauthBeta     = "oauth-2025-04-20"
	anthropicHost = "https://api.anthropic.com"
	openaiHost    = "https://api.openai.com"
	// chatgptCodexBase is where Codex sends its Responses requests when signed in with ChatGPT
	// (codex-rs/model-provider-info/src/lib.rs, CHATGPT_CODEX_BASE_URL): POST …/responses with
	// the access token as Bearer and the chatgpt-account-id header.
	chatgptCodexBase = "https://chatgpt.com/backend-api/codex"
	// chatgptExpiryMargin: a ChatGPT access token is dropped from the cache this long before it
	// expires, so the vault refreshes it in time.
	chatgptExpiryMargin = 5 * time.Minute
)

// Credential is a model credential a vault source returns.
type Credential struct {
	// Kind is "api_key" (sent as x-api-key for Anthropic, Bearer for OpenAI) or "oauth" (a
	// Claude Code subscription token, sk-ant-oat…, sent as Bearer with the oauth beta header) or
	// "chatgpt" (a Codex ChatGPT sign-in's access token, for Codex threads only: the proxy sends
	// their requests to the ChatGPT backend with it and Account).
	Kind  string
	Value string
	// Account is a ChatGPT login's account ID (the chatgpt-account-id header).
	Account string
	// Expires is when Value stops working, if the vault knows: the proxy holds it no longer.
	Expires time.Time
}

// chatgptCredential is the model credential a Codex login file gives: its API key, or its
// ChatGPT sign-in.
func chatgptCredential(t rix.CodexToken) Credential {
	if t.APIKey != "" {
		return credentialFor(t.APIKey)
	}
	return Credential{Kind: "chatgpt", Value: t.Access, Account: t.AccountID, Expires: t.Expires}
}

// VaultSource gives the authority model credentials. The local one reads rix on this host; the
// quorum adds one that asks the vault host's authority ("leader"). Credential is the built-in
// "anthropic" or "openai" provider's (whichever of their usual secrets is there); Secret is one
// named secret, a configured provider's key. account is "" for the default credentials or a
// named rix account, which must be there: a missing one is an error, never the default.
// Implementations needn't cache: the proxy holds results for vaultTTL.
//
// The same source gives the authority's other credentials, so a thread's vault decides all of
// them: Secrets are the secrets an action lists, each NAME or NAME@ACCOUNT (a named account's,
// never the default's), all present or an error; GitHub is the GitHub token. thread is "" for
// the authority's own use (repo listing, pull request cards).
type VaultSource interface {
	Credential(ctx context.Context, thread, provider, account string) (Credential, error)
	Secret(ctx context.Context, thread, name, account string) (string, error)
	Secrets(ctx context.Context, thread string, names []string) (map[string]string, error)
	GitHub(ctx context.Context, thread string) (*rixGitHubCred, error)
}

// vaultSource is the vault source registered under name.
func (s *server) vaultSource(name string) (VaultSource, error) {
	s.mu.Lock()
	src := s.vaults[name]
	s.mu.Unlock()
	if src == nil {
		return nil, fmt.Errorf("vault source %q isn't available on this authority", name)
	}
	return src, nil
}

// defaultVault is the vault source for the authority's own use, outside any thread.
func (s *server) defaultVault() string { return s.vaultFor(&threadMeta{}) }

// vaultGitHub is the GitHub token from the named vault source.
func (s *server) vaultGitHub(ctx context.Context, vault, thread string) (*rixGitHubCred, error) {
	src, err := s.vaultSource(vault)
	if err != nil {
		return nil, err
	}
	return src.GitHub(ctx, thread)
}

// SetVaultSource registers a vault source under a name ("local", "leader").
func (s *server) SetVaultSource(name string, v VaultSource) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vaults == nil {
		s.vaults = map[string]VaultSource{}
	}
	s.vaults[name] = v
	if s.proxy != nil {
		s.proxy.forget(name)
	}
}

type cachedCred struct {
	cred Credential
	at   time.Time
}

type modelProxy struct {
	s         *server
	upstreams map[string]*url.URL // built-in anthropic and openai at their own hosts
	chatgpt   *url.URL            // the ChatGPT backend Codex uses with a ChatGPT sign-in
	config    func() harnessConfig
	now       func() time.Time

	mu     sync.Mutex
	cache  map[string]cachedCred // vault+"/"+provider or "secret:"+name, +"/"+thread
	quotas map[string]quotaSeen  // provider@account → the latest rate-limit / quota headers (metering.go)
}

func newModelProxy(s *server) *modelProxy {
	a, _ := url.Parse(anthropicHost)
	o, _ := url.Parse(openaiHost)
	c, _ := url.Parse(chatgptCodexBase)
	return &modelProxy{s: s, upstreams: map[string]*url.URL{"anthropic": a, "openai": o}, chatgpt: c, config: loadHarnessConfig,
		now: time.Now, cache: map[string]cachedCred{}}
}

// proxyRoute is where /proxy/NAME/... goes.
type proxyRoute struct {
	name    string
	kind    string // "anthropic" or "openai": the API it speaks
	base    *url.URL
	stripV1 bool   // OpenAI kind: the guest's /proxy/NAME/v1 is the provider's base_url
	legacy  bool   // built-in anthropic or openai at its own host: Credential(provider)
	key     string // otherwise the secret with the key; "" sends none
	auth    string // "x-api-key" or "bearer"
	headers map[string]string
}

// route resolves a provider name against the built-ins and harness.json.
func (p *modelProxy) route(name string) (proxyRoute, bool) {
	cfg := p.config()
	pc, ok := cfg.provider(name)
	if !ok || (pc.Kind != "anthropic" && pc.Kind != "openai") {
		return proxyRoute{}, false
	}
	rt := proxyRoute{name: name, kind: pc.Kind, key: pc.Key, headers: pc.Headers, auth: proxyAuth(pc)}
	if legacyProvider(name, pc) && p.upstreams[name] != nil {
		rt.base, rt.legacy = p.upstreams[name], true
		return rt, true
	}
	u, err := url.Parse(normBase(pc.Kind, pc.BaseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		log.Printf("model proxy: provider %s has a bad base_url %q", name, pc.BaseURL)
		return proxyRoute{}, false
	}
	u.RawQuery, u.Fragment, u.User = "", "", nil
	rt.base, rt.stripV1 = u, pc.Kind == "openai"
	return rt, true
}

func proxyAuth(pc providerConf) string {
	switch strings.ToLower(pc.Auth) {
	case "bearer":
		return "bearer"
	case "x-api-key":
		return "x-api-key"
	}
	if pc.Kind == "anthropic" {
		return "x-api-key"
	}
	return "bearer"
}

// upstreamPath maps the path after /proxy/NAME/ onto the provider's base. It refuses dot
// segments, so a request can't climb out of the base URL's path.
func (rt proxyRoute) upstreamPath(rest string) (string, bool) {
	for _, seg := range strings.Split(rest, "/") {
		if seg == ".." || seg == "." {
			return "", false
		}
	}
	rest = "/" + rest
	if rt.stripV1 {
		if rest == "/v1" {
			rest = ""
		} else {
			rest = strings.TrimPrefix(rest, "/v1/")
			if !strings.HasPrefix(rest, "/") {
				rest = "/" + rest
			}
		}
	}
	return rest, true
}

func (p *modelProxy) forget(vault string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k := range p.cache {
		if strings.HasPrefix(k, vault+"/") {
			delete(p.cache, k)
		}
	}
}

func cacheKey(vault, thread, account string, rt proxyRoute) string {
	what := rt.name
	if !rt.legacy {
		what = "secret:" + rt.key
	}
	return vault + "/" + what + "@" + account + "/" + thread
}

// drop forgets a cached credential the upstream refused, so the next request asks the vault.
func (p *modelProxy) drop(vault, thread, account string, rt proxyRoute) {
	p.mu.Lock()
	delete(p.cache, cacheKey(vault, thread, account, rt))
	p.mu.Unlock()
}

func (p *modelProxy) credential(ctx context.Context, vault, thread, account string, rt proxyRoute) (Credential, error) {
	key := cacheKey(vault, thread, account, rt)
	p.mu.Lock()
	c, ok := p.cache[key]
	p.mu.Unlock()
	if ok && p.now().Sub(c.at) < vaultTTL && (c.cred.Expires.IsZero() || p.now().Before(c.cred.Expires.Add(-chatgptExpiryMargin))) {
		return c.cred, nil
	}
	src, err := p.s.vaultSource(vault)
	if err != nil {
		return Credential{}, err
	}
	var cred Credential
	if rt.legacy {
		var err error
		if cred, err = src.Credential(ctx, thread, rt.name, account); err != nil {
			return Credential{}, err
		}
	} else {
		v, err := src.Secret(ctx, thread, rt.key, account)
		if err != nil {
			return Credential{}, err
		}
		cred = credentialFor(v)
	}
	if cred.Value == "" {
		return Credential{}, errors.New("the vault returned an empty credential")
	}
	p.mu.Lock()
	p.cache[key] = cachedCred{cred, p.now()}
	p.mu.Unlock()
	return cred, nil
}

// threadForToken finds the live thread a token belongs to.
func (s *server) threadForToken(tok string) *thread {
	if tok == "" {
		return nil
	}
	s.mu.Lock()
	ts := make([]*thread, 0, len(s.threads))
	for _, t := range s.threads {
		ts = append(ts, t)
	}
	s.mu.Unlock()
	var found *thread
	for _, t := range ts {
		t.mu.Lock()
		ok := subtle.ConstantTimeCompare([]byte(t.meta.Token), []byte(tok)) == 1 && t.meta.Status != "destroyed" && t.meta.Status != "destroying"
		t.mu.Unlock()
		if ok {
			found = t
		}
	}
	return found
}

// clientToken is the thread token as the SDKs send it.
func clientToken(r *http.Request) string {
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(a, "Bearer "))
	}
	if k := r.Header.Get("x-api-key"); k != "" {
		return k
	}
	return r.Header.Get("api-key")
}

// handleProxy serves /proxy/NAME/... for every provider this authority knows: the built-ins
// and ~/.rux/harness.json's. Nothing else is reachable: NAME must be a configured provider,
// and the request goes to that provider's base URL only.
func (s *server) handleProxy(w http.ResponseWriter, r *http.Request) {
	p := s.proxy
	provider := r.PathValue("provider")
	rt, ok := p.route(provider)
	if !ok {
		http.NotFound(w, r)
		return
	}
	t := s.threadForToken(clientToken(r))
	if t == nil {
		http.Error(w, "invalid thread token", http.StatusUnauthorized)
		return
	}
	rest, ok := rt.upstreamPath(r.PathValue("path"))
	if !ok {
		http.Error(w, "bad path", http.StatusBadRequest)
		return
	}
	// Only model use goes through with the authority's credential (proxy_paths.go).
	if allowed, known := proxyPathAllowed(provider, rt.legacy, r.PathValue("path")); !allowed {
		proxyError(w, rt.kind, http.StatusForbidden, "rux's model proxy forwards model requests only, not "+cleanProxyPath(r.PathValue("path")))
		return
	} else if !known {
		noteUnknownProxyPath(provider, r.PathValue("path"))
	}
	if msg := s.budgetRefusal(t); msg != "" {
		// A reached budget (the agent's or its task's, metering.go). 402 with x-should-retry: false,
		// which the Anthropic and OpenAI clients don't retry, so the engine ends its turn with the message.
		w.Header().Set("x-should-retry", "false")
		proxyErrorCode(w, rt.kind, http.StatusPaymentRequired, "budget_exceeded", msg)
		return
	}
	t.mu.Lock()
	meta := t.meta
	t.mu.Unlock()
	var cred Credential
	vault, account := s.vaultFor(&meta), meta.Accounts[provider] // pinned when the thread was made; "" is the default
	if rt.legacy || rt.key != "" {
		var err error
		if cred, err = p.credential(r.Context(), vault, meta.ID, account, rt); err != nil {
			log.Printf("model proxy: thread %s, %s%s: %v", meta.ID, provider, atAccount(account), err)
			// Never forward without the credential: the provider would answer with its own
			// "missing key" error, which doesn't say where rux looks. A missing or denied
			// credential is a 403 (clients retry it a few times at most); a vault host that's
			// down is a 503, worth the clients' retries.
			status := http.StatusForbidden
			if errors.Is(err, quorum.ErrVaultUnreachable) {
				status = http.StatusServiceUnavailable
			}
			proxyError(w, rt.kind, status, "rux has no "+provider+atAccount(account)+" credential for this thread: "+err.Error())
			return
		}
	}
	base := rt.base
	if cred.Kind == "chatgpt" {
		// A ChatGPT sign-in is Codex's: it serves a Codex thread's Responses requests, sent where
		// codex itself sends them when signed in with ChatGPT. Nothing else gets it.
		if s.agentOf(meta.Model) != "codex" || meta.Engine == "harness" {
			proxyError(w, rt.kind, http.StatusForbidden, "rux's "+provider+atAccount(account)+" credential is a ChatGPT sign-in, which only Codex threads use. For other OpenAI clients, store an API key: rix secret set OPENAI_API_KEY, or rix auth codex --api-key")
			return
		}
		after, ok := strings.CutPrefix(rest, "/v1/")
		if !ok {
			proxyError(w, rt.kind, http.StatusNotFound, "the ChatGPT backend serves only Codex's /v1/... requests")
			return
		}
		base, rest = p.chatgpt, "/"+after
	}
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(base)
			pr.Out.URL.Path = strings.TrimSuffix(base.Path, "/") + rest
			pr.Out.URL.RawPath = ""
			pr.Out.Host = base.Host
			h := pr.Out.Header
			for _, k := range []string{"Authorization", "X-Api-Key", "Api-Key", "Cookie", "Proxy-Authorization"} {
				h.Del(k)
			}
			for k, v := range rt.headers {
				h.Set(k, v)
			}
			// Let Go's transport ask for gzip and undo it, so the meter reads plain bytes (the
			// guest's side is local; brotli or zstd would pass through unread).
			h.Del("Accept-Encoding")
			if cred.Value != "" {
				injectCredential(h, rt.auth, cred)
			}
			if cred.Kind == "chatgpt" && cred.Account != "" {
				h.Set("chatgpt-account-id", cred.Account)
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			// A refused credential (revoked, or refreshed elsewhere) isn't kept: the next request
			// asks the vault again, which rereads and, if it's due, refreshes it.
			if resp.StatusCode == http.StatusUnauthorized && cred.Value != "" {
				p.drop(vault, meta.ID, account, rt)
			}
			s.meterResponse(resp, t, provider, account, planOf(cred), "")
			return nil
		},
		Transport:     proxyTransport,
		FlushInterval: -1, // stream server-sent events as they arrive
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("model proxy: thread %s, %s: %v", meta.ID, provider, err)
			http.Error(w, "upstream request failed", http.StatusBadGateway)
		},
	}
	rp.ServeHTTP(w, r)
}

// proxyError answers with an error in the provider's own JSON shape, so the client shows the
// message (Claude Code and Codex print error.message) rather than a bare status.
func proxyError(w http.ResponseWriter, kind string, status int, msg string) {
	proxyErrorCode(w, kind, status, "rux_no_credential", msg)
}

// proxyErrorCode is proxyError with the OpenAI shape's error code.
func proxyErrorCode(w http.ResponseWriter, kind string, status int, code, msg string) {
	typ := "permission_error"
	if status >= 500 {
		typ = "api_error"
	}
	var body any
	if kind == "anthropic" {
		body = map[string]any{"type": "error", "error": map[string]string{"type": typ, "message": msg}}
	} else {
		body = map[string]any{"error": map[string]any{"type": typ, "code": code, "message": msg}}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

// proxyTransport has no overall timeout: a model's answer can stream for many minutes, and the
// request's context (the guest hanging up) ends it. It only bounds connecting and the wait
// for the response to start, which on a local model includes the whole prompt prefill.
var proxyTransport http.RoundTripper = &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	ForceAttemptHTTP2:     true,
	MaxIdleConns:          100,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   15 * time.Second,
	ResponseHeaderTimeout: 30 * time.Minute,
}

// injectCredential sets the real credential on an upstream request's headers. auth is
// "x-api-key" (Anthropic's style; a subscription token goes as Bearer with the oauth beta) or
// "bearer".
func injectCredential(h http.Header, auth string, c Credential) {
	switch {
	case auth == "x-api-key" && c.Kind == "oauth":
		h.Set("Authorization", "Bearer "+c.Value)
		beta := h.Values("anthropic-beta")
		have := false
		for _, v := range beta {
			for _, f := range strings.Split(v, ",") {
				if strings.TrimSpace(f) == oauthBeta {
					have = true
				}
			}
		}
		if !have {
			h.Set("anthropic-beta", strings.Join(append(beta, oauthBeta), ","))
		}
	case auth == "x-api-key":
		h.Set("x-api-key", c.Value)
	default:
		h.Set("Authorization", "Bearer "+c.Value)
	}
}

// ---- local vault: this host's rix ----

// localVault reads credentials from rix on this host: rix secret get NAME first, then the
// credential files `rix auth claude|codex` saved, then this process's environment.
type localVault struct {
	secrets        func(names ...string) (map[string]string, error)                 // rix secret get
	accountSecrets func(account string, names ...string) (map[string]string, error) // rix secret get --account
	agent          func(agent, setting string) string                               // a rix agent credential file's contents
	accountAgent   func(agent, account, setting string) string                      // a named account's credential file's contents
	env            func(string) string
	github         func() (*rixGitHubCred, error) // rix credential github
	// codexLogin is the Codex login file rix auth codex [--account NAME] recorded, refreshed
	// if due; ok is false when there's none.
	codexLogin func(ctx context.Context, account string) (tok rix.CodexToken, ok bool, err error)
}

// rixCodexLogin reads the Codex login file rix recorded for the default or a named account.
func rixCodexLogin(ctx context.Context, account string) (rix.CodexToken, bool, error) {
	cfg, err := rix.LoadConfig("")
	if err != nil {
		return rix.CodexToken{}, false, nil
	}
	path := ""
	if account == "" {
		if agents, err := cfg.Agents(); err == nil && agents["codex"] != nil {
			path = agents["codex"].Credential["auth_file"]
		}
	} else if cred, err := cfg.AgentAccount("codex", account); err == nil {
		path = cred["auth_file"]
	}
	if path == "" {
		return rix.CodexToken{}, false, nil
	}
	tok, err := rix.CodexLoginToken(ctx, sys.Expand(path))
	return tok, true, err
}

func newLocalVault() *localVault {
	return &localVault{
		github: func() (*rixGitHubCred, error) { return rixGitHubCredential() },
		secrets: func(names ...string) (map[string]string, error) {
			v, _, err := rixSecrets(names)
			return v, err
		},
		accountSecrets: func(account string, names ...string) (map[string]string, error) {
			v, _, err := rixAccountSecrets(account, names)
			return v, err
		},
		agent:        rixAgentCredential,
		accountAgent: rixAccountCredential,
		env:          os.Getenv,
		codexLogin:   rixCodexLogin,
	}
}

// rixAgentCredential reads the file rix auth saved for an agent's setting, such as claude's
// token_file (a subscription token) or api_key_file.
func rixAgentCredential(agent, setting string) string {
	cfg, err := rix.LoadConfig("")
	if err != nil {
		return ""
	}
	agents, err := cfg.Agents()
	if err != nil || agents[agent] == nil {
		return ""
	}
	path := agents[agent].Credential[setting]
	if path == "" {
		return ""
	}
	v, _ := sys.ReadTrim(path)
	return v
}

// rixAccountCredential reads the file rix auth --account saved for a named account's setting.
func rixAccountCredential(agent, account, setting string) string {
	cfg, err := rix.LoadConfig("")
	if err != nil {
		return ""
	}
	cred, err := cfg.AgentAccount(agent, account)
	if err != nil || cred[setting] == "" {
		return ""
	}
	v, _ := sys.ReadTrim(cred[setting])
	return v
}

func credentialFor(value string) Credential {
	if strings.HasPrefix(value, "sk-ant-oat") {
		return Credential{Kind: "oauth", Value: value}
	}
	return Credential{Kind: "api_key", Value: value}
}

func (v *localVault) Credential(ctx context.Context, thread, provider, account string) (Credential, error) {
	var names []string
	agent := ""
	switch provider {
	case "anthropic":
		names, agent = []string{"ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN"}, "claude"
	case "openai":
		names, agent = []string{"OPENAI_API_KEY"}, "codex"
	default:
		return Credential{}, fmt.Errorf("unknown provider %q", provider)
	}
	if account != "" {
		// A named account: its secrets, then the credential rix auth --account saved. Never the
		// default's, and never this process's environment.
		if got, err := v.accountSecrets(account, names...); err == nil {
			for _, n := range names {
				if got[n] != "" {
					return credentialFor(got[n]), nil
				}
			}
		}
		settings := []string{"api_key_file", "token_file"}
		if agent == "codex" {
			settings = []string{"api_key_file"}
		}
		for _, setting := range settings {
			if val := v.accountAgent(agent, account, setting); val != "" {
				return credentialFor(val), nil
			}
		}
		if agent == "codex" {
			if c, ok, err := v.chatgpt(ctx, account); ok {
				return c, err
			}
		}
		return Credential{}, missingAccount(provider, account)
	}
	if got, err := v.secrets(names...); err == nil {
		for _, n := range names {
			if got[n] != "" {
				return credentialFor(got[n]), nil
			}
		}
	}
	if provider == "anthropic" {
		for _, setting := range []string{"api_key_file", "token_file"} {
			if val := v.agent("claude", setting); val != "" {
				return credentialFor(val), nil
			}
		}
	} else if val := v.agent("codex", "api_key_file"); val != "" {
		return credentialFor(val), nil
	}
	for _, n := range names {
		if val := v.env(n); val != "" {
			return credentialFor(val), nil
		}
	}
	if provider == "openai" {
		// No API key anywhere: the ChatGPT sign-in rix auth codex recorded, if any.
		if c, ok, err := v.chatgpt(ctx, ""); ok {
			return c, err
		}
		return Credential{}, errors.New("rix has no OpenAI API key or Codex ChatGPT sign-in. Store a key with: rix secret set OPENAI_API_KEY (or rix auth codex --api-key), or sign in with: codex login, then: rix auth codex")
	}
	return Credential{}, fmt.Errorf("none of %s is in rix. Store one with: rix secret set %s", strings.Join(names, ", "), names[0])
}

// chatgpt is the Codex ChatGPT sign-in for the default or a named account; ok is false if rix
// has none.
func (v *localVault) chatgpt(ctx context.Context, account string) (Credential, bool, error) {
	if v.codexLogin == nil {
		return Credential{}, false, nil
	}
	tok, ok, err := v.codexLogin(ctx, account)
	if !ok {
		return Credential{}, false, nil
	}
	if err != nil {
		return Credential{}, true, err
	}
	return chatgptCredential(tok), true, nil
}

// missingAccount is the error for a named account the vault doesn't have.
func missingAccount(provider, account string) error {
	how := "rix secret set KEY --account " + account
	switch provider {
	case "anthropic":
		how = "rix auth claude --account " + account
	case "openai":
		how = "rix auth codex --account " + account + " --api-key, or a ChatGPT sign-in: rix auth codex --account " + account + " --auth-file PATH"
	}
	return fmt.Errorf("no %s account named %s in rix (the thread is pinned to it, so the default isn't used). Add it with: %s", provider, account, how)
}

// modelEnv points a child process (claude) at the authority's model proxy: the thread token is
// its API key, and the model keys a guest may have are removed. Without a proxy it's env as is.
func (r *runner) modelEnv(env []string) []string {
	if r.modelProxy == "" {
		return env
	}
	drop := map[string]bool{"ANTHROPIC_API_KEY": true, "ANTHROPIC_AUTH_TOKEN": true, "CLAUDE_CODE_OAUTH_TOKEN": true,
		"ANTHROPIC_BASE_URL": true, "OPENAI_API_KEY": true, "OPENAI_BASE_URL": true}
	out := make([]string, 0, len(env)+4)
	for _, kv := range env {
		if k, _, _ := strings.Cut(kv, "="); !drop[k] {
			out = append(out, kv)
		}
	}
	base := strings.TrimSuffix(r.modelProxy, "/")
	return append(out,
		"ANTHROPIC_BASE_URL="+base+"/proxy/anthropic",
		"ANTHROPIC_AUTH_TOKEN="+r.token,
		"OPENAI_BASE_URL="+base+"/proxy/openai/v1",
		"OPENAI_API_KEY="+r.token)
}

// Secret is one named secret from rix, then this process's environment.
func (v *localVault) Secret(ctx context.Context, thread, name, account string) (string, error) {
	if account != "" {
		if got, err := v.accountSecrets(account, name); err != nil {
			return "", err
		} else if got[name] != "" {
			return got[name], nil
		}
		return "", fmt.Errorf("%s has no account named %s in rix (the thread is pinned to it, so the default isn't used). Add it with: rix secret set %s --account %s", name, account, name, account)
	}
	if got, err := v.secrets(name); err == nil && got[name] != "" {
		return got[name], nil
	}
	if val := v.env(name); val != "" {
		return val, nil
	}
	return "", fmt.Errorf("%s isn't in rix. Store it with: rix secret set %s", name, name)
}

// Secrets reads an action's secrets from rix (rix secret get, with --account for NAME@ACCOUNT),
// and nothing else: unlike a model key, an action's secret never comes from the environment.
func (v *localVault) Secrets(ctx context.Context, thread string, names []string) (map[string]string, error) {
	out := map[string]string{}
	byAccount := map[string][]string{}
	var accounts, missing []string
	for _, n := range names {
		base, account, _ := strings.Cut(n, "@")
		if _, ok := byAccount[account]; !ok {
			accounts = append(accounts, account)
		}
		byAccount[account] = append(byAccount[account], base)
	}
	for _, account := range accounts {
		bases := byAccount[account]
		var got map[string]string
		var err error
		if account == "" {
			got, err = v.secrets(bases...)
		} else {
			got, err = v.accountSecrets(account, bases...)
		}
		if err != nil {
			return nil, err
		}
		for _, b := range bases {
			if val, ok := got[b]; ok {
				out[b+atAccount(account)] = val
			} else {
				missing = append(missing, b+atAccount(account))
			}
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("rix has no secret %s; run %s", strings.Join(missing, ", "), secretSetHint(missing[0]))
	}
	return out, nil
}

// secretSetHint is the rix command that stores a secret, NAME or NAME@ACCOUNT.
func secretSetHint(name string) string {
	if base, account, ok := strings.Cut(name, "@"); ok {
		return "rix secret set " + base + " --account " + account
	}
	return "rix secret set " + name
}

// GitHub is rix credential github on this host.
func (v *localVault) GitHub(ctx context.Context, thread string) (*rixGitHubCred, error) {
	return v.github()
}
