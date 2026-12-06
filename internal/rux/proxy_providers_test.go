package rux

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/selfupdate"
)

// TestMain keeps the developer's own ~/.rux/harness.json out of the tests.
func TestMain(m *testing.M) {
	if fakeHostTool() { // iossim_test.go: this binary as a fake xcodebuild, simctl...
		return
	}
	// rux update's tests install fake release binaries, which aren't signed: skip the macOS check.
	selfupdate.SetSignatureCheck(func(string) error { return nil })
	// The host disk's thresholds (hostdisk.go) shouldn't depend on the machine running the tests.
	hostDiskSpace = func() (uint64, uint64) { return 1 << 40, 1 << 39 }
	dir, err := os.MkdirTemp("", "rux-test-harness")
	if err == nil {
		os.Setenv("RUX_HARNESS_CONFIG", filepath.Join(dir, "none.json"))
	}
	// The web app's build isn't committed; the tests that read it (guide.json, next/index.html)
	// fail without it, so say why up front and at the end.
	const noBuild = "rux tests: the web app isn't built (internal/rux/web/next); run make web, or cd web && npm run build, first"
	_, noWeb := fs.Stat(webFS, "web/next/guide.json")
	if noWeb != nil {
		fmt.Fprintln(os.Stderr, noBuild)
	}
	code := m.Run()
	os.RemoveAll(dir)
	if noWeb != nil {
		fmt.Fprintln(os.Stderr, noBuild)
	}
	os.Exit(code)
}

// fakeUpstream is a model server that records what reached it and answers as both APIs would.
type fakeUpstream struct {
	*httptest.Server
	seen chan *http.Request
}

func newFakeUpstream(t *testing.T) *fakeUpstream {
	t.Helper()
	f := &fakeUpstream{seen: make(chan *http.Request, 16)}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.seen <- r
		switch {
		case strings.HasSuffix(r.URL.Path, "/models"):
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"object":"list","data":[{"id":"model-a","type":"model","display_name":"A","created_at":"2025-01-01T00:00:00Z"},{"id":"model-b","type":"model","display_name":"B","created_at":"2025-01-01T00:00:00Z"}],"has_more":false}`)
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"hello from upstream"},"finish_reason":null}]}`+"\n\n")
			fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: ok\n\n")
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeUpstream) next(t *testing.T) *http.Request {
	t.Helper()
	select {
	case r := <-f.seen:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("nothing reached the upstream")
		return nil
	}
}

// customProxy is an authority (thread token "tok") whose harness.json is cfg, behind /proxy.
func customProxy(t *testing.T, cfg harnessConfig, v *fakeVault, legacyBase string) (*server, *httptest.Server) {
	t.Helper()
	s, _, _ := testServer(t)
	s.vaults = map[string]VaultSource{"local": v}
	s.proxy = newModelProxy(s)
	s.proxy.config = func() harnessConfig { return cfg }
	if legacyBase != "" {
		for _, p := range []string{"anthropic", "openai"} {
			s.proxy.upstreams[p], _ = url.Parse(legacyBase)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/proxy/{provider}/{path...}", s.handleProxy)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return s, srv
}

func proxyReq(t *testing.T, method, u string, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, u, strings.NewReader(`{"model":"m"}`))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	return do(t, req)
}

func TestProxyCustomOpenAIProviders(t *testing.T) {
	up := newFakeUpstream(t)
	cfg := harnessConfig{Providers: map[string]providerConf{
		"omlx":   {Kind: "openai", BaseURL: up.URL + "/v1"},
		"router": {Kind: "openai", BaseURL: up.URL + "/api/v1/", Key: "ROUTER_KEY", Headers: map[string]string{"HTTP-Referer": "https://rux.example"}},
		"gem":    {Kind: "openai", BaseURL: up.URL + "/v1beta/openai"},
	}}
	v := &fakeVault{secrets: map[string]string{"ROUTER_KEY": "sk-or-REAL"}}
	_, srv := customProxy(t, cfg, v, "")
	bearer := map[string]string{"Authorization": "Bearer tok"}

	// Keyless: nothing is sent upstream as a key, and the vault isn't asked.
	resp, body := proxyReq(t, "POST", srv.URL+"/proxy/omlx/v1/chat/completions?x=1", bearer)
	if resp.StatusCode != 200 || !strings.Contains(body, "hello from upstream") {
		t.Fatalf("omlx: %d %q", resp.StatusCode, body)
	}
	r := up.next(t)
	if r.URL.Path != "/v1/chat/completions" || r.URL.RawQuery != "x=1" {
		t.Errorf("omlx upstream got %s?%s", r.URL.Path, r.URL.RawQuery)
	}
	if r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" {
		t.Errorf("keyless provider got credentials: %v", r.Header)
	}
	if v.calls.Load() != 0 {
		t.Error("the vault was asked for a keyless provider")
	}

	// A keyed provider gets its own secret as Bearer, its headers, and nothing of the thread token.
	resp, _ = proxyReq(t, "POST", srv.URL+"/proxy/router/v1/chat/completions", map[string]string{"x-api-key": "tok"})
	if resp.StatusCode != 200 {
		t.Fatalf("router: %d", resp.StatusCode)
	}
	r = up.next(t)
	if r.URL.Path != "/api/v1/chat/completions" {
		t.Errorf("router upstream path %s", r.URL.Path)
	}
	if r.Header.Get("Authorization") != "Bearer sk-or-REAL" || r.Header.Get("x-api-key") != "" || r.Header.Get("HTTP-Referer") != "https://rux.example" {
		t.Errorf("router headers %v", r.Header)
	}
	if len(v.asked) != 1 || v.asked[0] != "ROUTER_KEY" {
		t.Errorf("vault asked for %v", v.asked)
	}

	// A base without /v1: the guest's NAME/v1 is the base_url.
	proxyReq(t, "GET", srv.URL+"/proxy/gem/v1/models", bearer)
	if r = up.next(t); r.URL.Path != "/v1beta/openai/models" {
		t.Errorf("gem upstream path %s", r.URL.Path)
	}

	// No token, a stranger's token, an unknown provider: nothing reaches upstream.
	for _, c := range []struct {
		url  string
		hdr  map[string]string
		want int
	}{
		{srv.URL + "/proxy/omlx/v1/chat/completions", nil, 401},
		{srv.URL + "/proxy/omlx/v1/chat/completions", map[string]string{"Authorization": "Bearer nope"}, 401},
		{srv.URL + "/proxy/evil/v1/chat/completions", bearer, 404},
		{srv.URL + "/proxy/ollama/v1/chat/completions", nil, 401}, // a built-in still needs the token
	} {
		if resp, _ := proxyReq(t, "POST", c.url, c.hdr); resp.StatusCode != c.want {
			t.Errorf("%s %v: %d, want %d", c.url, c.hdr, resp.StatusCode, c.want)
		}
	}
	select {
	case r := <-up.seen:
		t.Errorf("a refused request reached upstream: %s", r.URL)
	default:
	}

	// A configured key that isn't in the vault fails clean.
	delete(v.secrets, "ROUTER_KEY")
	_, srv2 := customProxy(t, cfg, v, "")
	if resp, body := proxyReq(t, "POST", srv2.URL+"/proxy/router/v1/chat/completions", bearer); resp.StatusCode != 403 || strings.Contains(body, "sk-or") {
		t.Errorf("missing key: %d %q", resp.StatusCode, body)
	}
}

func TestProxyRefusesBadRoutes(t *testing.T) {
	for _, c := range []struct {
		rest    string
		stripV1 bool
		want    string
		ok      bool
	}{
		{"v1/chat/completions", true, "/chat/completions", true},
		{"v1", true, "", true},
		{"chat/completions", true, "/chat/completions", true},
		{"v1/messages", false, "/v1/messages", true},
		{"v1/../../admin", true, "", false},
		{"v1/./x", false, "", false},
	} {
		got, ok := proxyRoute{stripV1: c.stripV1}.upstreamPath(c.rest)
		if got != c.want || ok != c.ok {
			t.Errorf("upstreamPath(%q, %v) = %q, %v", c.rest, c.stripV1, got, ok)
		}
	}
	p := &modelProxy{upstreams: map[string]*url.URL{}, config: func() harnessConfig {
		return harnessConfig{Providers: map[string]providerConf{
			"file":    {Kind: "openai", BaseURL: "file:///etc"},
			"nohost":  {Kind: "openai", BaseURL: "http:///x"},
			"weird":   {Kind: "gemini", BaseURL: "http://h"},
			"Bad/Nam": {Kind: "openai", BaseURL: "http://h"},
		}}
	}}
	for _, n := range []string{"file", "nohost", "weird", "Bad/Nam", "nope"} {
		if _, ok := p.route(n); ok {
			t.Errorf("route(%q) should be refused", n)
		}
	}
}

func TestProxyCustomAnthropicProvider(t *testing.T) {
	up := newFakeUpstream(t)
	cfg := harnessConfig{Providers: map[string]providerConf{
		"mlxa":  {Kind: "anthropic", BaseURL: up.URL + "/anth/v1", Key: "MLX_KEY"},
		"mlxb":  {Kind: "anthropic", BaseURL: up.URL, Key: "MLX_KEY", Auth: "bearer"},
		"local": {Kind: "anthropic", BaseURL: up.URL + "/local"},
	}}
	v := &fakeVault{secrets: map[string]string{"MLX_KEY": "mlx-REAL"}}
	_, srv := customProxy(t, cfg, v, "")
	hdr := map[string]string{"x-api-key": "tok", "anthropic-beta": "prompt-caching-2024-07-31"}

	proxyReq(t, "POST", srv.URL+"/proxy/mlxa/v1/messages", hdr)
	r := up.next(t)
	if r.URL.Path != "/anth/v1/messages" || r.Header.Get("x-api-key") != "mlx-REAL" || r.Header.Get("Authorization") != "" {
		t.Errorf("mlxa: %s %v", r.URL.Path, r.Header)
	}
	if strings.Contains(r.Header.Get("anthropic-beta"), oauthBeta) || r.Header.Get("anthropic-beta") != "prompt-caching-2024-07-31" {
		t.Errorf("an API key gets the client's beta header as is: %q", r.Header.Get("anthropic-beta"))
	}
	proxyReq(t, "POST", srv.URL+"/proxy/mlxb/v1/messages", hdr)
	if r = up.next(t); r.URL.Path != "/v1/messages" || r.Header.Get("Authorization") != "Bearer mlx-REAL" || r.Header.Get("x-api-key") != "" {
		t.Errorf("mlxb (auth bearer): %s %v", r.URL.Path, r.Header)
	}
	proxyReq(t, "POST", srv.URL+"/proxy/local/v1/messages", hdr)
	if r = up.next(t); r.URL.Path != "/local/v1/messages" || r.Header.Get("x-api-key") != "" || r.Header.Get("Authorization") != "" {
		t.Errorf("keyless anthropic: %s %v", r.URL.Path, r.Header)
	}

	// The Anthropic SDK, as the headless engine and Claude Code use it, joins its paths onto /proxy/NAME.
	ids, err := harness.ListAnthropicModels(context.Background(), "tok", srv.URL+"/proxy/mlxa")
	if err != nil || len(ids) != 2 {
		t.Fatalf("listing through the proxy: %v %v", ids, err)
	}
	if r = up.next(t); r.URL.Path != "/anth/v1/models" {
		t.Errorf("SDK path through the proxy: %s", r.URL.Path)
	}
}

func TestProxyBuiltinOverrides(t *testing.T) {
	up := newFakeUpstream(t)
	bearer := map[string]string{"Authorization": "Bearer tok"}

	// anthropic moved to a local Anthropic-compatible server: Claude Code's calls go there, with
	// no key (harness.json named none), and the real Anthropic credential is never fetched.
	v := &fakeVault{cred: Credential{Kind: "oauth", Value: "sk-ant-oat01-REAL"}}
	_, srv := customProxy(t, harnessConfig{Providers: map[string]providerConf{
		"anthropic": {BaseURL: up.URL + "/omlx"},
		"openai":    {BaseURL: up.URL + "/v1"},
	}}, v, "http://127.0.0.1:1/unused")
	proxyReq(t, "POST", srv.URL+"/proxy/anthropic/v1/messages", bearer)
	r := up.next(t)
	if r.URL.Path != "/omlx/v1/messages" || r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" {
		t.Errorf("anthropic override: %s %v", r.URL.Path, r.Header)
	}
	// Codex and the OpenAI SDKs use OPENAI_BASE_URL=/proxy/openai/v1.
	proxyReq(t, "POST", srv.URL+"/proxy/openai/v1/chat/completions", bearer)
	if r = up.next(t); r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "" {
		t.Errorf("openai override: %s %v", r.URL.Path, r.Header)
	}
	if v.calls.Load() != 0 {
		t.Error("a moved built-in fetched the real credential")
	}

	// Moved, with its key named again: that key, the kind's way.
	v = &fakeVault{secrets: map[string]string{"OMLX_KEY": "omlx-REAL"}}
	_, srv = customProxy(t, harnessConfig{Providers: map[string]providerConf{
		"anthropic": {BaseURL: up.URL, Key: "OMLX_KEY"},
	}}, v, "http://127.0.0.1:1/unused")
	proxyReq(t, "POST", srv.URL+"/proxy/anthropic/v1/messages", bearer)
	if r = up.next(t); r.Header.Get("x-api-key") != "omlx-REAL" {
		t.Errorf("moved anthropic with a key: %v", r.Header)
	}

	// An entry that doesn't move the host keeps today's path and credentials, plus its headers.
	v = &fakeVault{cred: Credential{Kind: "oauth", Value: "sk-ant-oat01-REAL"}}
	_, srv = customProxy(t, harnessConfig{Providers: map[string]providerConf{
		"anthropic": {Headers: map[string]string{"X-Extra": "1"}},
	}}, v, up.URL+"/base")
	proxyReq(t, "POST", srv.URL+"/proxy/anthropic/v1/messages", bearer)
	r = up.next(t)
	if r.URL.Path != "/base/v1/messages" || r.Header.Get("Authorization") != "Bearer sk-ant-oat01-REAL" || r.Header.Get("X-Extra") != "1" ||
		!strings.Contains(r.Header.Get("anthropic-beta"), oauthBeta) {
		t.Errorf("unmoved anthropic: %s %v", r.URL.Path, r.Header)
	}
}

func TestProxyStreamsAsItArrives(t *testing.T) {
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		<-release
		fmt.Fprint(w, "data: second\n\n")
	}))
	defer up.Close()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	_, srv := customProxy(t, harnessConfig{Providers: map[string]providerConf{"omlx": {Kind: "openai", BaseURL: up.URL + "/v1"}}}, &fakeVault{}, "")
	req, _ := http.NewRequest("POST", srv.URL+"/proxy/omlx/v1/chat/completions", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer tok")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	got := make(chan string, 1)
	go func() {
		if sc.Scan() {
			got <- sc.Text()
		}
	}()
	select {
	case line := <-got:
		if line != "data: first" {
			t.Errorf("first event %q", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the first event was held back until the response ended")
	}
	close(release)
	var rest []string
	for sc.Scan() {
		rest = append(rest, sc.Text())
	}
	if !strings.Contains(strings.Join(rest, "\n"), "data: second") {
		t.Errorf("rest of the stream: %q", rest)
	}
}

func TestHeadlessThroughProxyToCustomProvider(t *testing.T) {
	up := newFakeUpstream(t)
	_, srv := customProxy(t, harnessConfig{Providers: map[string]providerConf{"omlx": {Kind: "openai", BaseURL: up.URL + "/v1"}}}, &fakeVault{}, "")
	prov, err := proxiedProvider("omlx/Qwen3-Coder-30B", "openai", "", srv.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	if o, ok := prov.(*harness.OpenAI); !ok || o.BaseURL != srv.URL+"/proxy/omlx/v1" || prov.Name() != "omlx/Qwen3-Coder-30B" {
		t.Fatalf("provider %#v", prov)
	}
	conv := prov.New("be brief")
	conv.User("hi")
	turn, err := conv.Step(context.Background(), nil, func(harness.Delta) {})
	if err != nil || !strings.Contains(turn.Text, "hello from upstream") {
		t.Fatalf("turn %q, %v", turn.Text, err)
	}
	r := up.next(t)
	if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "" {
		t.Errorf("upstream got %s %v", r.URL.Path, r.Header)
	}

	a, err := proxiedProvider("mlxa/m", "anthropic", "", "http://h:7701/", "tok")
	if err != nil {
		t.Fatal(err)
	}
	if x, ok := a.(*harness.Anthropic); !ok || x.BaseURL != "http://h:7701/proxy/mlxa" {
		t.Errorf("anthropic-kind provider %#v", a)
	}
	if _, err := proxiedProvider("omlx/m", "gemini", "", "http://h", "tok"); err == nil {
		t.Error("an unknown kind is refused")
	}
	if p, err := proxiedProvider("openai/gpt-5", "", "", "http://h", "tok"); err != nil || p.(*harness.OpenAI).BaseURL != "http://h/proxy/openai/v1" {
		t.Errorf("built-in openai needs no kind: %v", err)
	}
}

func TestHarnessProviderInheritance(t *testing.T) {
	cfg := harnessConfig{Providers: map[string]providerConf{
		"ollama":    {},
		"openai":    {BaseURL: "http://localhost:8000/v1"},
		"anthropic": {BaseURL: "http://localhost:8000/v1"},
		"groq":      {Headers: map[string]string{"X": "1"}},
		"mine":      {BaseURL: "http://h/v1"},
	}}
	for _, c := range []struct{ name, kind, base, key string }{
		{"ollama", "openai", "http://localhost:11434/v1", ""},
		{"openai", "openai", "http://localhost:8000/v1", ""}, // moved: OPENAI_API_KEY isn't sent there
		{"anthropic", "anthropic", "http://localhost:8000/v1", ""},
		{"groq", "openai", "https://api.groq.com/openai/v1", "GROQ_API_KEY"},
		{"mine", "openai", "http://h/v1", ""},
		{"openrouter", "openai", "https://openrouter.ai/api/v1", "OPENROUTER_API_KEY"},
	} {
		pc, ok := cfg.provider(c.name)
		if !ok || pc.Kind != c.kind || pc.BaseURL != c.base || pc.Key != c.key {
			t.Errorf("provider(%s) = %+v, %v", c.name, pc, ok)
		}
	}
	if got := normBase("anthropic", "http://localhost:8000/v1/"); got != "http://localhost:8000" {
		t.Errorf("anthropic base %q", got)
	}
	if got := normBase("anthropic", ""); got != anthropicHost {
		t.Errorf("anthropic default %q", got)
	}
}

func writeHarnessConfig(t *testing.T, cfg harnessConfig) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "harness.json")
	b, _ := json.Marshal(cfg)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RUX_HARNESS_CONFIG", p)
	usable.mu.Lock()
	usable.key = "-"
	usable.mu.Unlock()
}

func TestPickerCustomProviders(t *testing.T) {
	up := newFakeUpstream(t)
	writeHarnessConfig(t, harnessConfig{Providers: map[string]providerConf{
		"omlx":   {Kind: "openai", BaseURL: up.URL + "/v1"},
		"openai": {BaseURL: up.URL + "/v1"},
	}})
	secrets := map[string]bool{}
	probed := map[string]bool{}
	var probedMu sync.Mutex // usableProviders probes Ollama and LM Studio at once
	oldS, oldP := secretNamesFn, probeFn
	secretNamesFn = func() (map[string]bool, error) { return secrets, nil }
	probeFn = func(ctx context.Context, hostport string) bool {
		probedMu.Lock()
		probed[hostport] = true
		probedMu.Unlock()
		return hostport == "localhost:1234"
	}
	t.Cleanup(func() { secretNamesFn, probeFn = oldS, oldP })

	s := &server{models: &modelCache{models: fallbackModels, at: time.Now()}}
	ids := func() string {
		var out []string
		for _, p := range s.modelProviders(nil) {
			out = append(out, p.ID+":"+p.Engine)
		}
		return strings.Join(out, " ")
	}
	// No keys: the four fixed ones, omlx (harness.json, keyless), and LM Studio, whose server answers.
	if got := ids(); got != "claude-code: codex: anthropic:harness openai:harness lmstudio:harness omlx:harness" {
		t.Errorf("providers: %s", got)
	}
	probedMu.Lock()
	ollama := probed["localhost:11434"]
	probedMu.Unlock()
	if !ollama {
		t.Error("ollama wasn't probed")
	}
	secrets["OPENROUTER_API_KEY"] = true
	usable.mu.Lock()
	usable.key = "-"
	usable.mu.Unlock()
	if got := ids(); !strings.Contains(got, "openrouter:harness") {
		t.Errorf("a provider with its key in rix should be listed: %s", got)
	}

	// Its models come from its server's GET /models; the overridden openai lists the same server.
	for _, id := range []string{"omlx", "openai"} {
		models, errMsg := s.listProvider(context.Background(), id)
		if errMsg != "" || len(models) != 2 || models[0].Value != id+"/model-a" {
			t.Errorf("listProvider(%s) = %v, %q", id, models, errMsg)
		}
		if r := up.next(t); r.URL.Path != "/v1/models" {
			t.Errorf("listed %s", r.URL.Path)
		}
	}
	if _, errMsg := s.listProvider(context.Background(), "nope"); errMsg == "" {
		t.Error("an unknown provider lists nothing")
	}

	// Creating on it: engine harness, model NAME/MODEL, and the runner is told the kind.
	e, m, err := applyProvider("omlx", "", "Qwen3-Coder-30B-A3B-Instruct-MLX-4bit")
	if err != nil || e != "harness" || m != "omlx/Qwen3-Coder-30B-A3B-Instruct-MLX-4bit" {
		t.Errorf("applyProvider = %q %q %v", e, m, err)
	}
	if e, m, _ := applyProvider("openrouter", "", "anthropic/claude-sonnet-4.5"); e != "harness" || m != "openrouter/anthropic/claude-sonnet-4.5" {
		t.Errorf("openrouter model with a slash: %q %q", e, m)
	}
	if _, _, err := applyProvider("evil", "", "x"); err == nil {
		t.Error("an unconfigured provider is refused")
	}
	if eng, err := s.resolveEngine("harness", "omlx/x"); err != nil || eng != "harness" {
		t.Errorf("resolveEngine omlx: %q %v", eng, err)
	}
	if _, err := s.resolveEngine("harness", "evil/x"); err == nil {
		t.Error("resolveEngine should refuse an unconfigured provider")
	}
	for _, bare := range []string{"qwen3-coder:30b", "anthropic/claude-sonnet-4.5", "Qwen3-Coder-30B-A3B-Instruct-MLX-4bit"} {
		if _, _, err := validHarnessSettings(bare, ""); err != nil {
			t.Errorf("validHarnessSettings(%q): %v", bare, err)
		}
	}
	for _, bare := range []string{"", "x/", "../x", "a b", "-x"} {
		if _, _, err := validHarnessSettings(bare, ""); err == nil {
			t.Errorf("validHarnessSettings(%q) should fail", bare)
		}
	}
	msg := s.settingsMsg(&threadMeta{Engine: "harness", Model: "omlx/x"}, projectSettings{})
	if msg.Info["model_kind"] != "openai" {
		t.Errorf("settings model_kind = %q", msg.Info["model_kind"])
	}
}

// The picker says what Codex threads sign in with, in the proxy's order, or that there's nothing.
func TestPickerCodexSignIn(t *testing.T) {
	dir := t.TempDir()
	secrets := map[string]bool{}
	apiKeyFile, authFile := "", ""
	oldS, oldK, oldA := secretNamesFn, codexAPIKeyFileFn, codexAuthFileFn
	secretNamesFn = func() (map[string]bool, error) { return secrets, nil }
	codexAPIKeyFileFn = func() string { return apiKeyFile }
	codexAuthFileFn = func() string { return authFile }
	t.Setenv("OPENAI_API_KEY", "")
	t.Cleanup(func() {
		secretNamesFn, codexAPIKeyFileFn, codexAuthFileFn = oldS, oldK, oldA
		codexSignInCache.at = time.Time{}
	})
	s := &server{models: &modelCache{models: fallbackModels, at: time.Now()}}
	codex := func() modelProvider {
		codexSignInCache.at = time.Time{}
		for _, p := range s.modelProviders(nil) {
			if p.ID == "codex" {
				return p
			}
		}
		t.Fatal("no codex provider")
		return modelProvider{}
	}
	if p := codex(); p.Auth != "" || !strings.Contains(p.Missing, "rix auth codex") || !strings.Contains(p.Missing, "rix secret set OPENAI_API_KEY") {
		t.Errorf("nothing stored: %+v", p)
	}
	authFile = filepath.Join(dir, "auth.json")
	os.WriteFile(authFile, []byte(`{"tokens":{"access_token":"at","refresh_token":"rt"}}`), 0o600)
	if p := codex(); p.Auth != "ChatGPT sign-in" || p.Missing != "" {
		t.Errorf("ChatGPT sign-in: %+v", p)
	}
	secrets["OPENAI_API_KEY"] = true
	if p := codex(); p.Auth != "API key" {
		t.Errorf("an API key wins: %+v", p)
	}
	delete(secrets, "OPENAI_API_KEY")
	os.WriteFile(authFile, []byte(`{"OPENAI_API_KEY":null,"tokens":null}`), 0o600)
	if p := codex(); p.Auth != "" || p.Missing == "" {
		t.Errorf("a signed-out login file: %+v", p)
	}
}

// The picker's provider lists are asked for by many requests at once (each web client's
// GET /api/models, and ?provider= for each lazy provider) while their caches expire: run
// them all together, with the caches dropped as they go, so -race finds any shared state
// left unlocked. TestPickerCustomProviders once died with "concurrent map writes" (its fake
// probe's map, written from usableProviders' parallel probes).
func TestPickerProvidersConcurrent(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"object":"list","data":[{"id":"model-a","type":"model"},{"id":"model-b","type":"model"}],"has_more":false}`)
	}))
	t.Cleanup(up.Close)
	writeHarnessConfig(t, harnessConfig{Providers: map[string]providerConf{
		"omlx":   {Kind: "openai", BaseURL: up.URL + "/v1"},
		"openai": {BaseURL: up.URL + "/v1"},
	}})
	var probes atomic.Int64
	oldS, oldP := secretNamesFn, probeFn
	secretNamesFn = func() (map[string]bool, error) { return map[string]bool{"OPENROUTER_API_KEY": true}, nil }
	probeFn = func(ctx context.Context, hostport string) bool { probes.Add(1); return hostport == "localhost:1234" }
	t.Cleanup(func() { secretNamesFn, probeFn = oldS, oldP })
	providerModels.mu.Lock()
	providerModels.m = nil
	providerModels.mu.Unlock()

	s := &server{models: &modelCache{models: fallbackModels, at: time.Now()}}
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 25 {
				switch (i + j) % 4 {
				case 0:
					ps := s.modelProviders(fallbackModels)
					if len(ps) < 4 || ps[0].ID != "claude-code" {
						t.Errorf("modelProviders: %+v", ps)
						return
					}
				case 1:
					id := []string{"omlx", "openai", "claude-code", "codex"}[j%4]
					if ms, _ := s.listProvider(context.Background(), id); len(ms) == 0 {
						t.Errorf("listProvider(%s) listed nothing", id)
						return
					}
				case 2: // a cache expires
					usable.mu.Lock()
					usable.key = "-"
					usable.mu.Unlock()
				case 3:
					providerModels.mu.Lock()
					providerModels.m = nil
					providerModels.mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	if probes.Load() == 0 {
		t.Error("no local server was probed")
	}
}
