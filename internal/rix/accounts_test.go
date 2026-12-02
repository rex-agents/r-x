package rix

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/sys"
	"github.com/rex-agents/r-x/internal/ui"
)

func TestValidAccount(t *testing.T) {
	for _, ok := range []string{"work", "a", "client-x", "0", strings.Repeat("a", 32)} {
		if err := ValidAccount(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "default", "Work", "-x", "a_b", "a b", "a@b", "../x", strings.Repeat("a", 33)} {
		if ValidAccount(bad) == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func run(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	ui.SetOutput(&out, &bytes.Buffer{})
	root := RootCommand("test", nil)
	root.SetArgs(args)
	r, w, _ := os.Pipe()
	w.WriteString(stdin)
	w.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = old }()
	err := root.Execute()
	return out.String(), err
}

func TestAccountSecretsAndListing(t *testing.T) {
	dir := isolate(t)
	if _, err := run(t, "default-key", "secret", "set", "GEMINI_API_KEY", "--stdin"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "work-key", "secret", "set", "GEMINI_API_KEY", "--stdin", "--account", "work"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "sk-ant-api03-w", "secret", "set", "ANTHROPIC_API_KEY", "--stdin", "--account", "work"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "x", "secret", "set", "GEMINI_API_KEY", "--stdin", "--account", "default"); err == nil {
		t.Error("--account default should be refused")
	}
	// The default is untouched, and named values live apart from it, 0600.
	s, _ := LoadSecrets()
	if s["GEMINI_API_KEY"] != "default-key" || len(s) != 1 {
		t.Errorf("default secrets %v", s)
	}
	path := filepath.Join(dir, "config", "rix", "accounts", "secrets.json")
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("account secrets file %v %v", info, err)
	}
	// get --account gives the account's only; a name it lacks is missing, not the default's.
	out, err := run(t, "", "secret", "get", "--json", "--account", "work", "GEMINI_API_KEY", "OPENAI_API_KEY")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Values  map[string]string
		Missing []string
	}
	json.Unmarshal([]byte(out), &got)
	if got.Values["GEMINI_API_KEY"] != "work-key" || len(got.Missing) != 1 || got.Missing[0] != "OPENAI_API_KEY" {
		t.Errorf("get --account: %s", out)
	}
	// An agent account too.
	tok := secret(t, dir, "codex-auth.json", `{"tokens":{}}`)
	if err := AuthAccount("codex", "client-x", false, tok, false); err != nil {
		t.Fatal(err)
	}
	out, err = run(t, "", "account", "ls", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "work-key") || strings.Contains(out, "sk-ant") {
		t.Fatalf("account ls leaked a value: %s", out)
	}
	var ls struct{ Accounts []AccountInfo }
	json.Unmarshal([]byte(out), &ls)
	want := []AccountInfo{
		{Provider: "GEMINI_API_KEY", Name: "work", Kind: "secret", Secret: "GEMINI_API_KEY"},
		{Provider: "anthropic", Name: "work", Kind: "api_key", Secret: "ANTHROPIC_API_KEY"},
		{Provider: "openai", Name: "client-x", Kind: "chatgpt_login", Agent: "codex"},
	}
	if len(ls.Accounts) != len(want) {
		t.Fatalf("ls %s", out)
	}
	for i := range want {
		if ls.Accounts[i] != want[i] {
			t.Errorf("ls[%d] = %+v, want %+v", i, ls.Accounts[i], want[i])
		}
	}
	// rm by provider takes the provider's secrets in that account, and leaves others.
	if removed, err := RemoveAccount("anthropic", "work"); err != nil || !removed {
		t.Fatal(removed, err)
	}
	if v, ok, _ := AccountSecret("GEMINI_API_KEY", "work"); !ok || v != "work-key" {
		t.Error("rm anthropic work took GEMINI_API_KEY's work account")
	}
	if removed, _ := RemoveAccount("openai", "client-x"); !removed {
		t.Error("rm openai client-x")
	}
	c, _ := LoadConfig("")
	if _, has := c.Data["accounts"]; has {
		t.Errorf("the last agent account should take the accounts section: %v", c.Data)
	}
	if !fileExists(tok) {
		t.Error("rm must not delete a referenced Codex login file")
	}
	if removed, _ := RemoveAccount("openai", "client-x"); removed {
		t.Error("second rm should find nothing")
	}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestAuthAccountFilesAndAgentsFor(t *testing.T) {
	dir := isolate(t)
	def := secret(t, dir, "tok", "sk-ant-oat01-default")
	writeConfig(t, map[string]any{"agents": map[string]any{"claude": map[string]any{"token_file": def}}})
	// A named Claude account saved the way rix auth --account saves a pasted token.
	err := Update(ConfigLocation(""), func(data map[string]any) error {
		var saved, obsolete []string
		return updateAccountConfig(ConfigLocation(""), data, "claude", "work", map[string]string{"token_file": "sk-ant-oat01-work"}, &saved, &obsolete)
	})
	if err != nil {
		t.Fatal(err)
	}
	file := AccountFile(ConfigLocation(""), "claude", "work", "token_file")
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%s: %v %v", file, info, err)
	}
	if info, _ := os.Stat(filepath.Dir(file)); info.Mode().Perm() != 0o700 {
		t.Errorf("account dir mode %v", info.Mode())
	}
	c, _ := LoadConfig("")
	agents, err := c.AgentsFor(map[string]string{"claude": "work"})
	if err != nil {
		t.Fatal(err)
	}
	if !samePath(agents["claude"].Credential["token_file"], file) {
		t.Errorf("claude@work credential %v", agents["claude"].Credential)
	}
	plain, _ := c.Agents()
	if !samePath(plain["claude"].Credential["token_file"], def) { // macOS: TempDir is under /var, a symlink to /private/var
		t.Errorf("default changed: %v", plain["claude"].Credential)
	}
	env, err := agentEnvironment(agents, map[string]string{"claude": "1"})
	if err != nil || !strings.Contains(env, "sk-ant-oat01-work") || strings.Contains(env, "default") {
		t.Errorf("guest env for claude@work: %q %v", env, err)
	}
	if _, err := c.AgentsFor(map[string]string{"claude": "nope"}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("a missing account must be an error naming it, got %v", err)
	}
	if _, err := c.AgentsFor(map[string]string{"codex": "work"}); err == nil {
		t.Error("codex@work doesn't exist")
	}
}

func TestRememberAccounts(t *testing.T) {
	isolate(t)
	if err := rememberAccounts("rv-x-000000000000", map[string]string{"claude": "work", "codex": "client-x"}); err != nil {
		t.Fatal(err)
	}
	if err := rememberAccounts("rv-x-000000000000", map[string]string{"codex": "default"}); err != nil {
		t.Fatal(err)
	}
	s, _ := loadState("rv-x-000000000000")
	if len(s.Accounts) != 1 || s.Accounts["claude"] != "work" {
		t.Errorf("state accounts %v", s.Accounts)
	}
	if rememberAccounts("g", map[string]string{"gemini": "work"}) == nil || rememberAccounts("g", map[string]string{"claude": "Bad"}) == nil {
		t.Error("bad accounts accepted")
	}
	if _, err := parseAccountArgs([]string{"claude"}); err == nil {
		t.Error("claude without =NAME accepted")
	}
}

// A guest launched with codex=client-x gets that account's login file, not the default's; an
// account that's gone fails the push instead of falling back.
func TestPushCodexAccountLoginFile(t *testing.T) {
	dir := isolate(t)
	t.Setenv("ROX_BIN", "/bin/rox")
	def := secret(t, dir, "default-auth.json", `{"who":"default"}`)
	named := secret(t, dir, "client-auth.json", `{"who":"client-x"}`)
	writeConfig(t, map[string]any{
		"agents":   map[string]any{"codex": map[string]any{"auth_file": def}},
		"accounts": map[string]any{"codex": map[string]any{"client-x": map[string]any{"auth_file": named}}},
	})
	g := codexGuest()
	if err := rememberAccounts(g.Name, map[string]string{"codex": "client-x"}); err != nil {
		t.Fatal(err)
	}
	fake := sys.NewFake()
	restore := fake.Install()
	c, _ := LoadConfig("")
	if err := PushCredentials(c, g, &Outcome{}); err != nil {
		t.Fatal(err)
	}
	restore()
	calls := fake.Ran("rix codex-auth")
	if len(calls) != 1 || !strings.Contains(calls[0].Stdin, "client-x") {
		t.Fatalf("codex-auth calls %+v", fake.Calls)
	}
	// Without the account, the default's.
	_ = rememberAccounts(g.Name, map[string]string{"codex": "default"})
	fake = sys.NewFake()
	restore = fake.Install()
	_ = PushCredentials(c, g, &Outcome{})
	restore()
	if calls := fake.Ran("rix codex-auth"); len(calls) != 1 || !strings.Contains(calls[0].Stdin, `"default"`) {
		t.Fatalf("default codex-auth calls %+v", fake.Calls)
	}
	_ = rememberAccounts(g.Name, map[string]string{"codex": "gone"})
	fake = sys.NewFake()
	restore = fake.Install()
	err := PushCredentials(c, g, &Outcome{})
	restore()
	if err == nil || len(fake.Ran("rix codex-auth")) != 0 {
		t.Errorf("a missing account must fail without pushing: %v %+v", err, fake.Calls)
	}
}

// samePath reports whether a and b name the same file, after resolving symlinks.
func samePath(a, b string) bool {
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	if errA != nil || errB != nil {
		return a == b
	}
	return ra == rb
}
