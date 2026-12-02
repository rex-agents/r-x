package rux

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rix"
	"github.com/rex-agents/r-x/internal/sys"
)

// The web composer picks a model in three steps: provider type, model, effort. A provider type is
// how a thread runs: Claude Code or Codex (agent CLIs in the guest) or rux's own agent loop (engine
// "harness") on any provider the model proxy serves: Anthropic, OpenAI, and the other built-ins and
// harness.json providers usable on this host (OpenRouter, Ollama, oMLX, …).
// Each lists models with the efforts that model takes; no efforts means the effort step is skipped.

type modelProvider struct {
	ID     string        `json:"id"`               // claude-code, codex, or a provider name: anthropic, openai, ollama, …
	Name   string        `json:"name"`             // what the picker shows
	Engine string        `json:"engine,omitempty"` // "harness" for the API providers; the engine create takes
	Models []claudeModel `json:"models,omitempty"` // absent until listed: GET /api/models?provider=ID
	Lazy   bool          `json:"lazy,omitempty"`   // the models come from the provider's API; ask for them
	// Codex: what its threads sign in with through the model proxy ("API key", "ChatGPT
	// sign-in", "vault host"), or, when there's nothing, Missing says what to store.
	Auth    string `json:"auth,omitempty"`
	Missing string `json:"missing,omitempty"`
}

var openAIEffortRe = regexp.MustCompile(`^(gpt-5|o\d)`)

// harnessEfforts are the efforts a harness-engine model takes: Anthropic's bigger models, and OpenAI's
// reasoning models (which only know low, medium and high).
func harnessEfforts(provider, id string) []string {
	switch provider {
	case "anthropic":
		if strings.Contains(id, "haiku") {
			return nil
		}
		return allEfforts
	case "openai":
		if openAIEffortRe.MatchString(id) {
			return []string{"low", "medium", "high"}
		}
	}
	return nil
}

// harnessFallback is offered when the provider's model list can't be fetched (no key on this host).
var harnessFallback = map[string][]string{
	"anthropic": {"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"},
	"openai":    {"gpt-5"},
}

type providerModelCache struct {
	mu sync.Mutex
	m  map[string]cachedProviderModels
}

type cachedProviderModels struct {
	models []claudeModel
	err    string
	at     time.Time
}

var providerModels providerModelCache

// listProvider lists one provider's models for the picker (cached for an hour, a few minutes after a failure).
func (s *server) listProvider(ctx context.Context, id string) ([]claudeModel, string) {
	cfg := loadHarnessConfig()
	cacheKey := id
	if pc, ok := cfg.provider(id); ok {
		cacheKey += "|" + normBase(pc.Kind, pc.BaseURL) // a harness.json edit isn't hidden by the cache
	}
	providerModels.mu.Lock()
	defer providerModels.mu.Unlock()
	if c, ok := providerModels.m[cacheKey]; ok && time.Since(c.at) < map[bool]time.Duration{true: 5 * time.Minute, false: time.Hour}[c.err != ""] {
		return c.models, c.err
	}
	var out []claudeModel
	errs := ""
	switch id {
	case "claude-code":
		ms, err := s.models.list()
		out = ms
		if err != nil {
			errs = err.Error()
		}
	case "codex":
		out = []claudeModel{codexModel}
		if ids, err := codexModels(ctx); err == nil {
			for _, spec := range ids {
				if spec != codexEngine {
					out = append(out, claudeModel{Value: spec, Name: strings.TrimPrefix(spec, codexEngine+"/"), Efforts: allEfforts})
				}
			}
		} else {
			errs = err.Error()
		}
	default:
		if _, ok := cfg.provider(id); !ok {
			return nil, "no provider named " + id
		}
		ids, err := listProviderModels(ctx, cfg, id)
		if err != nil || len(ids) == 0 {
			if err != nil {
				errs = err.Error()
			} else {
				errs = "the provider lists no models"
			}
			ids = nil
			for _, m := range harnessFallback[id] {
				ids = append(ids, id+"/"+m)
			}
		}
		for _, spec := range ids {
			bare := strings.TrimPrefix(spec, id+"/")
			out = append(out, claudeModel{Value: spec, Name: bare, Efforts: harnessEfforts(id, bare)})
		}
	}
	if providerModels.m == nil {
		providerModels.m = map[string]cachedProviderModels{}
	}
	providerModels.m[cacheKey] = cachedProviderModels{out, errs, time.Now()}
	return out, errs
}

// providerTitles are the built-ins' names in the picker; a harness.json provider shows as named.
var providerTitles = map[string]string{"openrouter": "OpenRouter", "groq": "Groq", "deepseek": "DeepSeek", "xai": "xAI",
	"together": "Together", "gemini": "Gemini", "mistral": "Mistral", "ollama": "Ollama", "lmstudio": "LM Studio"}

// modelProviders is the picker's first step. Claude Code's models come with it; the others are listed on
// request. After the four fixed ones come the other providers the model proxy serves that are usable here.
func (s *server) modelProviders(models []claudeModel) []modelProvider {
	auth, missing := s.codexSignIn()
	out := []modelProvider{
		{ID: "claude-code", Name: "Claude Code", Models: models},
		{ID: "codex", Name: "Codex", Lazy: true, Auth: auth, Missing: missing},
		{ID: "anthropic", Name: "Anthropic API", Engine: "harness", Lazy: true},
		{ID: "openai", Name: "OpenAI API", Engine: "harness", Lazy: true},
	}
	cfg := loadHarnessConfig()
	for _, name := range usableProviders(cfg) {
		out = append(out, modelProvider{ID: name, Name: cmpOr(providerTitles[name], name), Engine: "harness", Lazy: true})
	}
	return out
}

// Hooks for tests: the rix secrets this host has, and whether a local server answers.
var (
	secretNamesFn = rixSecretNames
	probeFn       = func(ctx context.Context, hostport string) bool {
		c, err := (&net.Dialer{}).DialContext(ctx, "tcp", hostport)
		if err == nil {
			c.Close()
		}
		return err == nil
	}
)

var usable struct {
	mu  sync.Mutex
	key string
	at  time.Time
	out []string
}

// usableProviders is the configured providers other than anthropic and openai that a thread could use
// now: those with their key in rix (or this process's environment), those harness.json names with no
// key, and keyless built-ins (Ollama, LM Studio) whose server answers. Cached for a minute.
func usableProviders(cfg harnessConfig) []string {
	b, _ := json.Marshal(cfg.Providers)
	usable.mu.Lock()
	defer usable.mu.Unlock()
	if usable.key == string(b) && time.Since(usable.at) < time.Minute {
		return usable.out
	}
	var have map[string]bool
	var probes []string
	ok := map[string]bool{}
	names := cfg.providerNames()
	for _, n := range names {
		pc, _ := cfg.provider(n)
		if n == "anthropic" || n == "openai" || (pc.Kind != "anthropic" && pc.Kind != "openai") {
			continue
		}
		_, inConfig := cfg.Providers[n]
		switch {
		case pc.Key != "":
			if have == nil {
				have, _ = secretNamesFn()
			}
			ok[n] = have[pc.Key] || os.Getenv(pc.Key) != ""
		case inConfig:
			ok[n] = true
		default:
			probes = append(probes, n)
		}
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	for _, n := range probes {
		pc, _ := cfg.provider(n)
		u, err := url.Parse(normBase(pc.Kind, pc.BaseURL))
		if err != nil || u.Host == "" {
			continue
		}
		hostport := u.Host
		if u.Port() == "" {
			hostport = net.JoinHostPort(u.Hostname(), map[bool]string{true: "443", false: "80"}[u.Scheme == "https"])
		}
		wg.Add(1)
		go func(n string) {
			defer wg.Done()
			up := probeFn(ctx, hostport)
			mu.Lock()
			ok[n] = up
			mu.Unlock()
		}(n)
	}
	wg.Wait()
	var out []string
	for _, n := range names {
		if ok[n] {
			out = append(out, n)
		}
	}
	usable.key, usable.at, usable.out = string(b), time.Now(), out
	return out
}

// applyProvider folds a create or settings request's provider ("claude-code", "codex", or any provider
// the model proxy serves: "anthropic", "openai", "ollama", one from harness.json) into the engine and
// model the rest of the code takes: codex/MODEL, or engine harness with provider/MODEL. A model that
// already names its provider is left alone.
func applyProvider(provider, engine, model string) (string, string, error) {
	switch provider = strings.TrimSpace(provider); provider {
	case "", "claude-code":
		return engine, model, nil
	case "codex":
		if model != "" && model != codexEngine && !strings.HasPrefix(model, codexEngine+"/") {
			model = codexEngine + "/" + model
		}
		return engine, cmpOr(model, codexEngine), nil
	}
	if _, ok := servedProvider(loadHarnessConfig(), provider); !ok {
		return "", "", errString(`provider must be "claude-code", "codex", "anthropic", "openai" or one in the authority's harness.json, not "` + provider + `"`)
	}
	if model != "" && !strings.HasPrefix(model, provider+"/") {
		model = provider + "/" + model
	}
	return "harness", model, nil
}

// servedProvider is a provider the model proxy serves, and its kind.
func servedProvider(cfg harnessConfig, name string) (string, bool) {
	pc, ok := cfg.provider(name)
	if !ok || (pc.Kind != "anthropic" && pc.Kind != "openai") {
		return "", false
	}
	return pc.Kind, true
}

type errString string

func (e errString) Error() string { return string(e) }

// Hooks for tests: what rix auth codex recorded on this host.
var (
	codexAPIKeyFileFn = func() string { return rixAgentCredential("codex", "api_key_file") }
	codexAuthFileFn   = func() string {
		cfg, err := rix.LoadConfig("")
		if err != nil {
			return ""
		}
		agents, err := cfg.Agents()
		if err != nil || agents["codex"] == nil {
			return ""
		}
		return sys.Expand(agents["codex"].Credential["auth_file"])
	}
)

var codexSignInCache struct {
	mu            sync.Mutex
	at            time.Time
	vault         string
	auth, missing string
}

// codexSignIn says what the model proxy would sign the default account's Codex threads in with,
// in the order it tries (an API key, then the ChatGPT sign-in), for the picker: auth names it,
// or missing says what to store. It reads what rix has without refreshing anything; on the
// leader vault it doesn't ask the vault host (that would read and audit a secret per page load).
// Cached for 30 seconds.
func (s *server) codexSignIn() (auth, missing string) {
	vault := s.defaultVault()
	c := &codexSignInCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.vault == vault && time.Since(c.at) < 30*time.Second {
		return c.auth, c.missing
	}
	auth, missing = localCodexSignIn()
	if vault == "leader" {
		auth, missing = "vault host", ""
	}
	c.vault, c.at, c.auth, c.missing = vault, time.Now(), auth, missing
	return auth, missing
}

func localCodexSignIn() (auth, missing string) {
	have, _ := secretNamesFn()
	if have["OPENAI_API_KEY"] || codexAPIKeyFileFn() != "" || os.Getenv("OPENAI_API_KEY") != "" {
		return "API key", ""
	}
	if p := codexAuthFileFn(); p != "" {
		switch rix.CodexLoginKind(p) {
		case "chatgpt":
			return "ChatGPT sign-in", ""
		case "api_key":
			return "API key", ""
		}
	}
	return "", "no OpenAI API key or ChatGPT sign-in in rix: rix secret set OPENAI_API_KEY, or codex login then rix auth codex"
}
