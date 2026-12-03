package rux

import (
	"log"
	"strings"
	"sync"
)

// The model proxy forwards a guest's request with the authority's credential, so it limits which
// API paths it forwards. Paths outside model use (files, batches, fine-tuning, organization and
// admin APIs, stored assistants and vector stores) are refused for every provider. For the
// built-in anthropic and openai providers, the paths Claude Code and Codex use are listed; any
// other path is still forwarded (a client update may add one) but logged, once per path, so the
// list can be kept up to date.

// proxyRefusedPaths are refused for every provider, with anything under them.
var proxyRefusedPaths = []string{
	"/v1/files", "/v1/uploads", "/v1/batches", "/v1/messages/batches",
	"/v1/fine_tuning", "/v1/fine-tunes", "/v1/fine_tunes",
	"/v1/organization", "/v1/organizations", "/v1/admin", "/v1/api_keys",
	"/v1/assistants", "/v1/threads", "/v1/vector_stores", "/v1/containers",
	"/v1/skills", "/v1/evals",
}

// proxyKnownPaths are the paths each built-in provider's clients use, with anything under them.
var proxyKnownPaths = map[string][]string{
	// Claude Code and the harness.
	"anthropic": {"/v1/messages", "/v1/messages/count_tokens", "/v1/models", "/v1/complete"},
	// Codex (with an API key, or the ChatGPT backend through /v1/...: responses, responses/compact,
	// models) and the harness.
	"openai": {"/v1/responses", "/v1/chat/completions", "/v1/completions", "/v1/embeddings", "/v1/models"},
}

// cleanProxyPath is the guest's path as the policy compares it: lower case, one slash between
// segments, no trailing slash.
func cleanProxyPath(p string) string {
	var segs []string
	for _, s := range strings.Split(strings.ToLower(p), "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	return "/" + strings.Join(segs, "/")
}

// underPath reports whether p is base or under it.
func underPath(p, base string) bool {
	return p == base || strings.HasPrefix(p, base+"/")
}

// proxyPathAllowed reports whether the proxy forwards path (the guest's path after
// /proxy/NAME) for provider, and whether the path is one its clients are known to use.
func proxyPathAllowed(provider string, builtin bool, path string) (allowed, known bool) {
	p := cleanProxyPath(path)
	for _, r := range proxyRefusedPaths {
		if underPath(p, r) {
			return false, false
		}
	}
	if !builtin {
		return true, true // an OpenAI- or Anthropic-compatible server: its own paths vary
	}
	for _, k := range proxyKnownPaths[provider] {
		if underPath(p, k) {
			return true, true
		}
	}
	return true, false
}

// unknownProxyPaths are the paths outside proxyKnownPaths already logged.
var unknownProxyPaths sync.Map

func noteUnknownProxyPath(provider, path string) {
	key := provider + " " + cleanProxyPath(path)
	if _, seen := unknownProxyPaths.LoadOrStore(key, true); !seen {
		log.Printf("model proxy: forwarding %s %s, a path its clients weren't known to use", provider, cleanProxyPath(path))
	}
}
