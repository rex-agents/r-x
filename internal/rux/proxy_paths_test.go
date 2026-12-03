package rux

import (
	"strings"
	"testing"
)

func TestProxyPathPolicy(t *testing.T) {
	for _, c := range []struct {
		provider       string
		builtin        bool
		path           string
		allowed, known bool
	}{
		{"anthropic", true, "v1/messages", true, true},
		{"anthropic", true, "v1/messages/count_tokens", true, true},
		{"anthropic", true, "v1/models", true, true},
		{"anthropic", true, "v1/messages/batches", false, false},
		{"anthropic", true, "v1/messages/batches/abc/results", false, false},
		{"anthropic", true, "v1//Files/x", false, false},
		{"anthropic", true, "v1/organizations/usage_report", false, false},
		{"anthropic", true, "api/hello", true, false},
		{"openai", true, "v1/responses", true, true},
		{"openai", true, "v1/responses/compact", true, true},
		{"openai", true, "v1/chat/completions", true, true},
		{"openai", true, "v1/embeddings", true, true},
		{"openai", true, "v1/fine_tuning/jobs", false, false},
		{"openai", true, "v1/files", false, false},
		{"openai", true, "v1/organization/admin_api_keys", false, false},
		{"openai", true, "v1/vector_stores", false, false},
		{"omlx", false, "v1/chat/completions", true, true},
		{"omlx", false, "v1/anything/else", true, true},
		{"omlx", false, "v1/files", false, false},
		{"omlx", false, "v1/batches", false, false},
	} {
		a, k := proxyPathAllowed(c.provider, c.builtin, c.path)
		if a != c.allowed || k != c.known {
			t.Errorf("%s %s: allowed %v known %v, want %v %v", c.provider, c.path, a, k, c.allowed, c.known)
		}
	}
}

func TestProxyRefusesNonModelPaths(t *testing.T) {
	up := meterUpstream(t)
	_, task, srv := meterServer(t, up.URL, &fakeVault{cred: Credential{Kind: "api_key", Value: "sk-real"}}, harnessConfig{})
	task.mu.Lock()
	tok := task.meta.Token
	task.mu.Unlock()
	for _, path := range []string{"/proxy/anthropic/v1/files", "/proxy/anthropic/v1/messages/batches", "/proxy/openai/v1/fine_tuning/jobs"} {
		if code, body, _ := proxyCall(t, srv, tok, path, `{}`); code != 403 || !strings.Contains(body, "model requests only") {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
	if code, body, _ := proxyCall(t, srv, tok, "/proxy/anthropic/v1/messages", `{"model":"claude-opus-5-5","max_tokens":10,"messages":[]}`); code != 200 {
		t.Errorf("messages: %d %s", code, body)
	}
}
