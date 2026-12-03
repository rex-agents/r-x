package rux

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rex-agents/r-x/internal/rux/quorum"
)

// countingRix is a vault host's rix that counts what it's asked.
type countingRix struct {
	fakeRix
	gets atomic.Int32
}

func (c *countingRix) Get(ctx context.Context, name string) (quorum.Secret, error) {
	c.gets.Add(1)
	s, err := c.fakeRix.Get(ctx, name)
	if err == nil && name == "github" {
		s.Fields = map[string]string{"username": "x-access-token", "source": "vault"}
	}
	return s, err
}

// fakeGitHubAPI answers GitHub's /user for the commit identity, whatever the token.
func fakeGitHubAPI(t *testing.T) {
	old := ghClient
	ghClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body := `{"id":7,"login":"octo","name":"Octo Cat"}`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	t.Cleanup(func() { ghClient = old })
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// vaultPack is a two-authority pack: a is the vault host (its rix is vh), b a member whose rix
// has its own, different values, which must never be used for b's leader-vault threads.
func vaultPack(t *testing.T) (a, b *testAuthority, vh *countingRix, memberLocal *localVault) {
	t.Helper()
	vh = &countingRix{fakeRix: fakeRix{vals: map[string]string{"github": "ghp-vault-host",
		"BUTLER_API_KEY": "butler-vault-host", "BUTLER_API_KEY@work": "butler-work-account"}}}
	a = newTestAuthority(t, "a", vh)
	b = newTestAuthority(t, "b", &fakeRix{vals: map[string]string{}})
	// b's own rix, for threads (and uses) on the local vault.
	memberLocal = &localVault{
		secrets: func(names ...string) (map[string]string, error) {
			out := map[string]string{}
			for _, n := range names {
				if n == "BUTLER_API_KEY" {
					out[n] = "butler-member-local"
				}
			}
			return out, nil
		},
		accountSecrets: func(account string, names ...string) (map[string]string, error) {
			out := map[string]string{}
			for _, n := range names {
				if n == "BUTLER_API_KEY" && account == "work" {
					out[n] = "butler-member-work"
				}
			}
			return out, nil
		},
		github: func() (*rixGitHubCred, error) {
			return &rixGitHubCred{Username: "x-access-token", Password: "ghp-member-local", Source: "vault"}, nil
		},
		env: func(string) string { return "" },
	}
	b.s.SetVaultSource("local", memberLocal)
	b.s.gh = &github{fetch: b.s.vaultGitHub, vault: b.s.defaultVault}
	b.s.tools.leaderVault = func() bool { return b.s.defaultVault() == "leader" }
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
	return a, b, vh, memberLocal
}

func audit(t *testing.T, a *testAuthority) string {
	t.Helper()
	data, _ := os.ReadFile(filepath.Join(a.s.dataDir, "quorum-audit.jsonl"))
	return string(data)
}

func allow(t *testing.T, a, b *testAuthority, names ...string) {
	t.Helper()
	if err := a.s.node.Allow(context.Background(), "b", names...); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "policy on b", 10*time.Second, func() bool {
		for _, n := range names {
			if !b.s.node.Config().Policy.Allows("b", n) {
				return false
			}
		}
		return true
	})
}

func TestGitHubTokenFromTheVaultHost(t *testing.T) {
	fakeGitHubAPI(t)
	a, b, vh, _ := vaultPack(t)
	ctx := context.Background()
	if v := b.s.defaultVault(); v != "leader" {
		t.Fatalf("a member's default vault is %q", v)
	}

	// The authority's own use (the repo picker, PR cards): the vault host's token, allowed by default.
	tok, err := b.s.gh.ghToken()
	if err != nil || tok != "ghp-vault-host" {
		t.Fatalf("PR card token: %q %v", tok, err)
	}

	// A thread's git credential helper: the vault host's token, for that thread.
	code, th := a.createThread(t, `{"prompt":"on b","placement":{"authority":"b"}}`)
	if code != 201 {
		t.Fatalf("create on b: %d %v", code, th)
	}
	id := th["id"].(string)
	cred := func(id string) (int, map[string]string) {
		req, _ := http.NewRequest("GET", b.guest.URL+"/git-credential?thread="+id, nil)
		req.Header.Set("Authorization", "Bearer "+b.s.get(id).meta.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		out := map[string]string{}
		json.Unmarshal(body, &out)
		if resp.StatusCode != 200 {
			out["error"] = string(body)
		}
		return resp.StatusCode, out
	}
	status, got := cred(id)
	if status != 200 || got["password"] != "ghp-vault-host" || got["login"] != "octo" {
		t.Fatalf("git credential on a leader-vault thread: %d %v", status, got)
	}
	if !strings.Contains(audit(t, a), `"member":"b","thread":"`+id+`","secret":"github"`) {
		t.Errorf("the vault host's audit doesn't name the thread:\n%s", audit(t, a))
	}

	// Cached on the member: a second ask doesn't reach the vault host, but is still audited
	// for the thread that made it.
	before := vh.gets.Load()
	if tok, err := b.s.gh.ghToken(); err != nil || tok != "ghp-vault-host" {
		t.Fatalf("cached token: %q %v", tok, err)
	}
	if status, _ := cred(id); status != 200 {
		t.Fatal("second git credential failed")
	}
	if n := vh.gets.Load(); n != before {
		t.Errorf("the vault host was asked %d more times; the member should cache", n-before)
	}

	// A thread on the local vault, started on b itself, gets the member's own token, as before.
	code, th = b.createThread(t, `{"prompt":"local","placement":{"authority":"b"},"vault":"local"}`)
	if code != 201 {
		t.Fatalf("create local-vault thread: %d %v", code, th)
	}
	if status, got := cred(th["id"].(string)); status != 200 || got["password"] != "ghp-member-local" {
		t.Errorf("git credential on a local-vault thread: %d %v", status, got)
	}
	// Placed from another authority, a thread can't choose b's own vault: it gets b's default.
	code, th = a.createThread(t, `{"prompt":"placed local","placement":{"authority":"b"},"vault":"local"}`)
	if code != 201 {
		t.Fatalf("create placed thread: %d %v", code, th)
	}
	if status, got := cred(th["id"].(string)); status != 200 || got["password"] != "ghp-vault-host" {
		t.Errorf("git credential on a placed thread that asked for b's vault: %d %v", status, got)
	}

	// Denied: a clear error with the command that allows it, and no fallback to b's own token.
	if err := a.s.node.Deny(ctx, "b", "github"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "deny on b", 10*time.Second, func() bool { return !b.s.node.Config().Policy.Allows("b", "github") })
	status, got = cred(id)
	if status != 502 || !strings.Contains(got["error"], "rux quorum policy allow b github") || strings.Contains(got["error"], "ghp-") {
		t.Errorf("git credential when the policy denies github: %d %v", status, got)
	}
	if _, err := b.s.gh.ghToken(); !errors.Is(err, quorum.ErrVaultDenied) {
		t.Errorf("PR card token when denied: %v", err)
	}
	if !strings.Contains(audit(t, a), `"member":"b","thread":"`+id+`","secret":"github","result":"denied"`) {
		t.Errorf("the denial isn't audited:\n%s", audit(t, a))
	}

	// Unreachable: an error that says so, still no fallback.
	allow(t, a, b, "github")
	a.kill()
	status, got = cred(id)
	if status != 502 || !strings.Contains(got["error"], "isn't reachable") || strings.Contains(got["error"], "ghp-") {
		t.Errorf("git credential with the vault host down: %d %v", status, got)
	}
}

func TestActionSecretsFromTheVaultHost(t *testing.T) {
	a, b, vh, _ := vaultPack(t)

	// Denied until allowed, by full name, with the command that allows it.
	_, err := b.s.toolSecrets("leader", "t1", []string{"BUTLER_API_KEY"})
	if !errors.Is(err, quorum.ErrVaultDenied) || !strings.Contains(err.Error(), "rux quorum policy allow b BUTLER_API_KEY") {
		t.Fatalf("an action secret the policy doesn't allow: %v", err)
	}
	allow(t, a, b, "BUTLER_API_KEY")
	sec, err := b.s.toolSecrets("leader", "t1", []string{"BUTLER_API_KEY"})
	if err != nil || sec["BUTLER_API_KEY"] != "butler-vault-host" {
		t.Fatalf("allowed action secret: %v %v", sec, err)
	}

	// A named account's secret is its own policy name, answered from that account.
	_, err = b.s.toolSecrets("leader", "t1", []string{"BUTLER_API_KEY@work"})
	if !errors.Is(err, quorum.ErrVaultDenied) || !strings.Contains(err.Error(), "rux quorum policy allow b BUTLER_API_KEY@work") {
		t.Fatalf("an account's secret the policy doesn't allow: %v", err)
	}
	allow(t, a, b, "BUTLER_API_KEY@work")
	sec, err = b.s.toolSecrets("leader", "t1", []string{"BUTLER_API_KEY@work"})
	if err != nil || sec["BUTLER_API_KEY@work"] != "butler-work-account" {
		t.Fatalf("an account's secret: %v %v", sec, err)
	}

	// Missing on the vault host: says where to store it.
	allow(t, a, b, "NOPE")
	if _, err := b.s.toolSecrets("leader", "t1", []string{"NOPE"}); err == nil || !strings.Contains(err.Error(), "the vault host a has no secret NOPE") || !strings.Contains(err.Error(), "rix secret set NOPE") {
		t.Errorf("a secret the vault host doesn't have: %v", err)
	}

	// Cached for the TTL (a policy change drops the cache, so fetch again first), and audited.
	if _, err := b.s.toolSecrets("leader", "t1", []string{"BUTLER_API_KEY"}); err != nil {
		t.Fatal(err)
	}
	before := vh.gets.Load()
	if _, err := b.s.toolSecrets("leader", "t2", []string{"BUTLER_API_KEY"}); err != nil {
		t.Fatal(err)
	}
	if vh.gets.Load() != before {
		t.Error("a cached secret was asked of the vault host again")
	}
	log := audit(t, a)
	for _, want := range []string{`"thread":"t1","secret":"BUTLER_API_KEY","result":"denied"`, `"thread":"t1","secret":"BUTLER_API_KEY","result":"ok"`,
		`"thread":"t1","secret":"BUTLER_API_KEY@work","result":"ok"`, `"secret":"NOPE","result":"missing"`} {
		if !strings.Contains(log, want) {
			t.Errorf("audit lacks %s:\n%s", want, log)
		}
	}
	waitUntil(t, "the cached use by t2 audited", 5*time.Second, func() bool {
		return strings.Contains(audit(t, a), `"thread":"t2","secret":"BUTLER_API_KEY","result":"ok (cached)"`)
	})

	// The local vault reads this host's rix, unchanged, accounts included.
	sec, err = b.s.toolSecrets("local", "t1", []string{"BUTLER_API_KEY", "BUTLER_API_KEY@work"})
	if err != nil || sec["BUTLER_API_KEY"] != "butler-member-local" || sec["BUTLER_API_KEY@work"] != "butler-member-work" {
		t.Errorf("local vault: %v %v", sec, err)
	}
	if _, err := b.s.toolSecrets("local", "t1", []string{"OTHER", "OTHER@work"}); err == nil ||
		err.Error() != "rix has no secret OTHER, OTHER@work; run rix secret set OTHER" {
		t.Errorf("local vault, missing: %v", err)
	}

	// Unreachable: an uncached secret fails, naming it; no fallback to b's rix.
	allow(t, a, b, "OTHER")
	a.kill()
	_, err = b.s.toolSecrets("leader", "t1", []string{"OTHER"})
	if !errors.Is(err, quorum.ErrVaultUnreachable) || !strings.Contains(err.Error(), "OTHER") {
		t.Errorf("an action secret with the vault host down: %v", err)
	}
}

func TestActionSecretNames(t *testing.T) {
	dir := t.TempDir()
	h := newToolHost(dir)
	h.leaderVault = func() bool { return true } // no rix needed to list names
	write := func(name, manifest string) {
		os.MkdirAll(filepath.Join(h.dir, name), 0o700)
		os.WriteFile(filepath.Join(h.dir, name, "tool.json"), []byte(manifest), 0o600)
	}
	write("ok", `{"run":"true","secrets":["BUTLER_API_KEY@work","OTHER"]}`)
	write("twice", `{"run":"true","secrets":["K","K@work"]}`)
	write("badacct", `{"run":"true","secrets":["K@Not Valid"]}`)
	write("sbok", `{"run":"true","secrets":["K@work","L"],"sandbox_secrets":["K"]}`)
	write("sbbad", `{"run":"true","secrets":["K"],"sandbox_secrets":["M"]}`)
	for _, tool := range h.load() {
		switch tool.Name {
		case "ok":
			if tool.Error != "" || len(tool.Missing) != 0 {
				t.Errorf("ok: %q missing %v", tool.Error, tool.Missing)
			}
		case "twice":
			if !strings.Contains(tool.Error, "listed twice") {
				t.Errorf("twice: %q", tool.Error)
			}
		case "badacct":
			if !strings.Contains(tool.Error, "bad secret") {
				t.Errorf("badacct: %q", tool.Error)
			}
		case "sbok":
			if tool.Error != "" {
				t.Errorf("sbok: %q", tool.Error)
			}
		case "sbbad":
			if !strings.Contains(tool.Error, "sandbox_secrets: M") {
				t.Errorf("sbbad: %q", tool.Error)
			}
		}
	}
}

// A read-only agent gets the GitHub token to clone, and none once its checkout is made or when it
// works in a worktree of its task's checkout.
func TestReadOnlyAgentGitCredential(t *testing.T) {
	_, tt, cred := readOnlyCredFixture(t)
	tt.mu.Lock()
	tt.meta.ReadOnly = true
	tt.mu.Unlock()
	if c := cred(); c != 200 {
		t.Fatalf("before its checkout: %d", c)
	}
	tt.mu.Lock()
	tt.statusFromEventLocked(ruxEv("rux_checkout", "branch", "main", "dir", "/w"))
	tt.mu.Unlock()
	if c := cred(); c != 403 {
		t.Errorf("after its checkout: %d", c)
	}
	tt.mu.Lock()
	tt.meta.CheckedOut, tt.meta.Worktree = false, "/w/.rux/wt/rev"
	tt.mu.Unlock()
	if c := cred(); c != 403 {
		t.Errorf("in a worktree: %d", c)
	}
	tt.mu.Lock()
	tt.meta.ReadOnly, tt.meta.Worktree = false, ""
	tt.mu.Unlock()
	if c := cred(); c != 200 {
		t.Errorf("a writer: %d", c)
	}
}

// readOnlyCredFixture is a thread on b and a call to its git credential endpoint.
func readOnlyCredFixture(t *testing.T) (*testAuthority, *thread, func() int) {
	t.Helper()
	fakeGitHubAPI(t)
	a, b, _, _ := vaultPack(t)
	allow(t, a, b, "github")
	code, th := a.createThread(t, `{"prompt":"review","placement":{"authority":"b"}}`)
	if code != 201 {
		t.Fatalf("create on b: %d %v", code, th)
	}
	id := th["id"].(string)
	tt := b.s.get(id)
	settled(t, tt)
	cred := func() int {
		req, _ := http.NewRequest("GET", b.guest.URL+"/git-credential?thread="+id, nil)
		tt.mu.Lock()
		req.Header.Set("Authorization", "Bearer "+tt.meta.Token)
		tt.mu.Unlock()
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	return b, tt, cred
}

// The read-only credential window is the authority's: a runner that connects and never reports
// its checkout still loses the token when the window passes or after a few answers.
func TestReadOnlyAgentGitCredentialWithoutCheckoutEvent(t *testing.T) {
	b, tt, cred := readOnlyCredFixture(t)
	tt.mu.Lock()
	tt.meta.ReadOnly = true
	id, tok := tt.meta.ID, tt.meta.Token
	tt.mu.Unlock()

	// The runner connects (and says nothing more): the window opens.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	u := "ws" + strings.TrimPrefix(b.guest.URL, "http") + "/runner?thread=" + id + "&token=" + tok
	c, _, err := websocket.Dial(ctx, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(websocket.StatusNormalClosure, "")
	if err := writeJSON(ctx, c, wireMsg{T: "hello", Info: map[string]string{"version": "x"}}); err != nil {
		t.Fatal(err)
	}
	var sync wireMsg
	if err := readJSON(ctx, c, &sync); err != nil || sync.T != "sync" {
		t.Fatalf("sync: %v %+v", err, sync)
	}
	tt.mu.Lock()
	opened := tt.meta.GitOpened
	tt.mu.Unlock()
	if opened.IsZero() {
		t.Fatal("connecting didn't open the read-only credential window")
	}

	// Within the window: the identity and the clone, then a retry; no more.
	for i := 0; i < readOnlyGitAnswers; i++ {
		if code := cred(); code != 200 {
			t.Fatalf("answer %d in the window: %d", i+1, code)
		}
	}
	if code := cred(); code != 403 {
		t.Errorf("answer past the count: %d", code)
	}

	// Past the window, with answers left: refused all the same, never having sent rux_checkout.
	tt.mu.Lock()
	tt.meta.GitAnswers, tt.meta.GitOpened = 0, time.Now().Add(-readOnlyGitWindow-time.Second)
	checkedOut := tt.meta.CheckedOut
	tt.mu.Unlock()
	if checkedOut {
		t.Fatal("the runner reported no checkout")
	}
	if code := cred(); code != 403 {
		t.Errorf("past the window: %d", code)
	}
}
