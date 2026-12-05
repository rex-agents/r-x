package rux

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAskAnthropicUsesVaultKey(t *testing.T) {
	var gotKey, gotModel string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		var body struct{ Model string }
		json.NewDecoder(r.Body).Decode(&body)
		gotModel = body.Model
		w.Write([]byte(`{"content":[{"type":"text","text":"hello"}]}`))
	}))
	defer up.Close()
	t.Setenv("RUX_ANTHROPIC_URL", up.URL)
	s := &server{dataDir: t.TempDir()}
	s.vaults = map[string]VaultSource{"local": &fakeVault{cred: Credential{Kind: "api_key", Value: "sk-real"}}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	reply, model, err := s.askAnthropic(ctx, "sys", "user")
	if err != nil || reply != "hello" || model != authorityModel || gotKey != "sk-real" || gotModel != authorityModel {
		t.Errorf("reply=%q model=%q key=%q sent=%q err=%v", reply, model, gotKey, gotModel, err)
	}
}

// The model API's answer shapes that leave no usable reply: thinking only, a cut-off answer, a refusal.
func TestAskAnthropicReplyShapes(t *testing.T) {
	var sent map[string]any
	var answer string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&sent)
		w.Write([]byte(answer))
	}))
	defer up.Close()
	t.Setenv("RUX_ANTHROPIC_URL", up.URL)
	s := &server{dataDir: t.TempDir()}
	s.vaults = map[string]VaultSource{"local": &fakeVault{cred: Credential{Kind: "api_key", Value: "sk"}}}
	for _, c := range []struct{ answer, wantErr string }{
		{`{"stop_reason":"end_turn","content":[{"type":"thinking","thinking":"hm"}]}`, "no text"},
		{`{"stop_reason":"max_tokens","content":[{"type":"text","text":"{\"text\": \"Sh"}]}`, "max_tokens"},
		{`{"stop_reason":"refusal","content":[]}`, "declined"},
		{`{"stop_reason":"end_turn","content":[{"type":"text","text":"ok {}"}]}`, ""},
	} {
		answer = c.answer
		_, _, err := s.askAnthropic(context.Background(), "sys", "user")
		if (c.wantErr == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.wantErr)) {
			t.Errorf("%s: err = %v, want %q", c.answer, err, c.wantErr)
		}
	}
	if th, _ := sent["thinking"].(map[string]any); th["type"] != "disabled" || sent["max_tokens"].(float64) < 4000 {
		t.Errorf("request: thinking=%v max_tokens=%v", sent["thinking"], sent["max_tokens"])
	}
}
