package quorum

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rix"
)

func TestPolicyAccounts(t *testing.T) {
	p := Policy{Members: map[string]MemberPolicy{
		"b": {Allow: []string{"ANTHROPIC_API_KEY", "anthropic@work", "GEMINI_API_KEY@work"}},
		"c": {Allow: []string{"*"}},
	}}
	for _, c := range []struct {
		member, secret string
		want           bool
	}{
		{"b", "ANTHROPIC_API_KEY", true},
		{"b", "ANTHROPIC_API_KEY@work", true},
		{"b", "CLAUDE_CODE_OAUTH_TOKEN@work", true},
		{"b", "claude@work", true},
		{"b", "ANTHROPIC_API_KEY@home", false}, // the default's name doesn't cover named accounts
		{"b", "CLAUDE_CODE_OAUTH_TOKEN", false},
		{"b", "OPENAI_API_KEY@work", false}, // anthropic@work isn't openai's
		{"b", "GEMINI_API_KEY@work", true},
		{"b", "GEMINI_API_KEY", false},
		{"b", "GEMINI_API_KEY@home", false},
		{"c", "OPENAI_API_KEY@x", true},
	} {
		if got := p.Allows(c.member, c.secret); got != c.want {
			t.Errorf("%s %s: %v, want %v", c.member, c.secret, got, c.want)
		}
	}
}

// A member reads a named account through the vault host when the policy allows PROVIDER@ACCOUNT;
// new members get only the defaults.
func TestLeaderVaultAccounts(t *testing.T) {
	nodes := createPack(t, "a", "b")
	a, b := nodes[0], nodes[1]
	a.vault.mu.Lock()
	a.vault.vals["ANTHROPIC_API_KEY@work"] = "sk-ant-api03-WORK"
	a.vault.mu.Unlock()
	ctx := context.Background()
	if _, err := b.n.Vault().Get(ctx, "t1", "ANTHROPIC_API_KEY@work"); !errors.Is(err, ErrVaultDenied) {
		t.Fatalf("a new member mustn't read a named account: %v", err)
	}
	if err := a.n.Allow(ctx, "b", "anthropic@work"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "policy replicated", 10*time.Second, func() bool { return b.n.Config().Policy.Allows("b", "ANTHROPIC_API_KEY@work") })
	s, err := b.n.Vault().Get(ctx, "t1", "ANTHROPIC_API_KEY@work")
	if err != nil || s.Value != "sk-ant-api03-WORK" {
		t.Fatalf("allowed: %+v %v", s, err)
	}
	if _, err := b.n.Vault().Get(ctx, "t1", "CLAUDE_CODE_OAUTH_TOKEN@work"); !errors.Is(err, ErrSecretMissing) {
		t.Fatalf("missing in the account: %v", err)
	}
}

// The vault host's rix answers NAME@ACCOUNT from the named account only.
func TestRixVaultAccounts(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	cfgDir := filepath.Join(dir, "config", "rix")
	os.MkdirAll(cfgDir, 0o700)
	def := filepath.Join(cfgDir, "claude-token")
	os.WriteFile(def, []byte("sk-ant-oat01-DEFAULT\n"), 0o600)
	work := filepath.Join(cfgDir, "work-token")
	os.WriteFile(work, []byte("sk-ant-oat01-WORK\n"), 0o600)
	os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(`{"agents":{"claude":{"token_file":"`+def+`"}},
		"accounts":{"claude":{"work":{"token_file":"`+work+`"}}}}`), 0o600)
	if err := rix.UpdateAccountSecrets(func(s map[string]map[string]string) error {
		s["GEMINI_API_KEY"] = map[string]string{"work": "g-WORK"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for name, want := range map[string]string{
		"CLAUDE_CODE_OAUTH_TOKEN":      "sk-ant-oat01-DEFAULT",
		"CLAUDE_CODE_OAUTH_TOKEN@work": "sk-ant-oat01-WORK",
		"claude@work":                  "sk-ant-oat01-WORK",
		"GEMINI_API_KEY@work":          "g-WORK",
	} {
		if s, err := (RixVault{}).Get(ctx, name); err != nil || s.Value != want {
			t.Errorf("%s: %+v %v", name, s, err)
		}
	}
	for _, name := range []string{"ANTHROPIC_API_KEY@work", "CLAUDE_CODE_OAUTH_TOKEN@home", "GEMINI_API_KEY@home", "X@Bad"} {
		if _, err := (RixVault{}).Get(ctx, name); !errors.Is(err, ErrSecretMissing) {
			t.Errorf("%s should be missing: %v", name, err)
		}
	}
}
