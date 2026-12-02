package rux

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rix"
	"github.com/rex-agents/r-x/internal/rux/quorum"
)

func fakeJWT(claims map[string]any) string {
	b, _ := json.Marshal(claims)
	return "eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
}

// codexLoginFile writes a Codex login file (auth.json) whose access token expires at exp.
func codexLoginFile(t *testing.T, dir, name, access, refresh, account string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	b, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "OPENAI_API_KEY": nil,
		"tokens": map[string]any{"access_token": access, "refresh_token": refresh, "account_id": account, "id_token": "x"}})
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A pack member's Codex thread uses the vault host's ChatGPT sign-in: the vault host refreshes
// it (it alone spends the refresh token) and hands out the access token only; a named account's
// login goes by codex@ACCOUNT, which openai@ACCOUNT allows.
func TestCodexChatGPTFromTheVaultHost(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	cfgDir := filepath.Join(dir, "config", "rix")
	os.MkdirAll(cfgDir, 0o700)
	expiring := fakeJWT(map[string]any{"exp": time.Now().Add(10 * time.Minute).Unix()})
	fresh := fakeJWT(map[string]any{"exp": time.Now().Add(5 * 24 * time.Hour).Unix()})
	def := codexLoginFile(t, dir, "auth.json", expiring, "rt-default", "acct-default")
	client := codexLoginFile(t, dir, "client-auth.json", fresh, "rt-client", "acct-client")
	os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(`{"agents":{"codex":{"auth_file":"`+def+`"}},
		"accounts":{"codex":{"client":{"auth_file":"`+client+`"}}}}`), 0o600)

	var refreshes atomic.Int32
	refreshed := fakeJWT(map[string]any{"exp": time.Now().Add(10 * 24 * time.Hour).Unix(), "r": 1})
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if body["refresh_token"] != "rt-default" || refreshes.Add(1) > 1 {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"code":"refresh_token_reused"}}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"access_token": refreshed, "refresh_token": "rt-default-2"})
	}))
	defer tokens.Close()
	old := rix.CodexRefreshURL
	rix.CodexRefreshURL = tokens.URL
	defer func() { rix.CodexRefreshURL = old }()

	a := newTestAuthority(t, "a", quorum.RixVault{})
	b := newTestAuthority(t, "b", &fakeRix{vals: map[string]string{}})
	ctx := context.Background()
	if err := a.s.node.Create(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "a leads", 10*time.Second, func() bool { return a.s.node.IsLeader() })
	waitUntil(t, "invite", 10*time.Second, func() bool { _, _, err := a.s.node.Invite(); return err == nil })
	code, _, _ := a.s.node.Invite()
	if err := b.s.node.Join(ctx, a.qURL, code); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "b in the pack", 10*time.Second, func() bool { return b.s.node.InPack() && b.s.node.Config().VaultHost == "a" })

	leader, err := b.s.vaultSource("leader")
	if err != nil {
		t.Fatal(err)
	}
	c, err := leader.Credential(ctx, "t1", "openai", "")
	if err != nil || c.Kind != "chatgpt" || c.Value != refreshed || c.Account != "acct-default" {
		t.Fatalf("default login via the vault host: %+v %v", c, err)
	}
	if c.Expires.IsZero() || c.Expires.Before(time.Now().Add(9*24*time.Hour)) {
		t.Errorf("expires %v", c.Expires)
	}
	if refreshes.Load() != 1 {
		t.Errorf("%d refreshes on the vault host, want 1", refreshes.Load())
	}
	// The vault host saved the refreshed login.
	if data, _ := os.ReadFile(def); !strings.Contains(string(data), "rt-default-2") {
		t.Errorf("vault host's login file not updated: %s", data)
	}
	// Nothing the member was sent holds the refresh token.
	s, err := b.s.node.Vault().Get(ctx, "t1", "codex")
	if err != nil {
		t.Fatal(err)
	}
	if blob, _ := json.Marshal(s); strings.Contains(string(blob), "rt-default") {
		t.Errorf("the member got the refresh token: %s", blob)
	}

	// A named account needs openai@client in the policy.
	if _, err := leader.Credential(ctx, "t1", "openai", "client"); err == nil {
		t.Error("codex@client read without the policy allowing it")
	}
	allow(t, a, b, "openai@client")
	c, err = leader.Credential(ctx, "t1", "openai", "client")
	if err != nil || c.Kind != "chatgpt" || c.Value != fresh || c.Account != "acct-client" {
		t.Errorf("client account via the vault host: %+v %v", c, err)
	}

	// An API key on the vault host wins over its ChatGPT sign-in.
	if err := rix.UpdateSecrets(func(m map[string]string) error { m["OPENAI_API_KEY"] = "sk-VAULT"; return nil }); err != nil {
		t.Fatal(err)
	}
	b.s.node.Vault().Invalidate()
	if c, err := leader.Credential(ctx, "t2", "openai", ""); err != nil || c.Kind != "api_key" || c.Value != "sk-VAULT" {
		t.Errorf("API key on the vault host: %+v %v", c, err)
	}
}
