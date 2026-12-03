package rux

import (
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSecretScrubberEncodings(t *testing.T) {
	const sec = "s3cr3t-Value_42/+="
	s := newSecretScrubber([]string{sec, "abc"})
	basic := base64.StdEncoding.EncodeToString([]byte("user:" + sec))
	for _, in := range []string{
		sec,
		base64.StdEncoding.EncodeToString([]byte(sec)),
		base64.RawStdEncoding.EncodeToString([]byte(sec)),
		base64.URLEncoding.EncodeToString([]byte(sec)),
		base64.RawURLEncoding.EncodeToString([]byte(sec)),
		hex.EncodeToString([]byte(sec)),
		strings.ToUpper(hex.EncodeToString([]byte(sec))),
		url.QueryEscape(sec),
		url.PathEscape(sec),
		basic,
		base64.StdEncoding.EncodeToString([]byte("x" + sec + "yz")),
		base64.StdEncoding.EncodeToString([]byte("xy" + sec)),
	} {
		got := s.line("Authorization: " + in + " end")
		if strings.Contains(got, in) || !strings.Contains(got, "…") {
			t.Errorf("%q not scrubbed: %q", in, got)
		}
	}
	// Short values aren't scrubbed: they'd blank ordinary words.
	if got := s.line("abc def"); got != "abc def" {
		t.Errorf("short value scrubbed: %q", got)
	}
}

func TestSecretScrubberAcrossLines(t *testing.T) {
	const sec = "0123456789abcdefghij"
	s := newSecretScrubber([]string{sec})
	prev, next := s.pair("token: 0123456789", "abcdefghij and more")
	if strings.Contains(prev+next, "0123456789") || strings.Contains(prev+next, "abcdefghij") || !strings.HasSuffix(next, " and more") || !strings.HasPrefix(prev, "token: ") {
		t.Errorf("split secret: %q / %q", prev, next)
	}
	if p, n := s.pair("plain", "lines"); p != "plain" || n != "lines" {
		t.Errorf("plain lines changed: %q %q", p, n)
	}
	wrapped := base64.StdEncoding.EncodeToString([]byte("prefix bytes to wrap: " + sec + " suffix"))
	text := "a\n" + wrapped[:30] + "\n" + wrapped[30:] + "\nb"
	got := s.text(text)
	if strings.Contains(strings.ReplaceAll(got, "\n", ""), base64.RawStdEncoding.EncodeToString([]byte(sec))[4:20]) {
		t.Errorf("wrapped base64 not scrubbed: %q", got)
	}
}

func TestSandboxEnvDropsListedSecrets(t *testing.T) {
	env := sandboxEnv([]string{"HOME=/u", "TMPDIR=/t", "PATH=/bin", "API_KEY=k", "SIGN_KEY=s", "KEEP=x", sandboxSecretsEnv + "=API_KEY, SIGN_KEY"}, "/d", "/d/tmp")
	for _, gone := range []string{"API_KEY=k", "SIGN_KEY=s", "HOME=/u", "TMPDIR=/t"} {
		if slices.Contains(env, gone) {
			t.Errorf("%s kept: %v", gone, env)
		}
	}
	for _, kept := range []string{"HOME=/d", "TMPDIR=/d/tmp", "PATH=/bin", "KEEP=x"} {
		if !slices.Contains(env, kept) {
			t.Errorf("%s missing: %v", kept, env)
		}
	}
}

// An action run: its secrets are in its environment, RUX_SECRET_NAMES lists those rux sandbox
// drops (not the ones sandbox_secrets keeps), and its output and summary are scrubbed, also a
// secret printed across two lines.
func TestActionRunSecretsEnvAndScrubbing(t *testing.T) {
	s, _ := resourceServer(t)
	t.Cleanup(func() { settle(t, s) })
	s.vaults = map[string]VaultSource{"local": &fakeVault{secrets: map[string]string{"API_KEY": "k3y-0123456789", "SIGN_KEY": "s1gn-abcdefghij"}}}
	s.mu.Lock()
	p := s.ensureProjectLocked("https://github.com/acme/app.git")
	s.mu.Unlock()
	th, err := s.createThread(createReq{Project: p.ID, Prompt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	dir := dataTempDir(t)
	s.tools = newToolHost(dir)
	script := `echo "names=$RUX_SECRET_NAMES"; echo "raw $API_KEY"; printf '%s' "$SIGN_KEY" | base64; ` +
		`echo "half k3y-01234"; echo "56789 end"; echo "done $API_KEY" > "$RUX_RESULT"`
	spec := &toolSpec{Name: "t", Approval: "none", Secrets: []string{"API_KEY", "SIGN_KEY"}, SandboxSecrets: []string{"SIGN_KEY"},
		Run: script, Dir: dir, timeout: time.Minute}
	run := &toolRun{ID: "r1", Tool: "t", Thread: th.view().ID, notify: make(chan struct{}), state: "starting"}
	work := filepath.Join(dir, "runs", "r1")
	os.MkdirAll(work, 0o700)
	s.execRun(run, spec, p, th, work, map[string]string{}, &runRequest{})
	run.mu.Lock()
	out, summary := strings.Join(run.lines, "\n"), run.summary
	run.mu.Unlock()
	if !strings.Contains(out, "names=API_KEY") || strings.Contains(out, "names=API_KEY,SIGN_KEY") {
		t.Errorf("RUX_SECRET_NAMES: %s", out)
	}
	for _, leak := range []string{"k3y-0123456789", base64.StdEncoding.EncodeToString([]byte("s1gn-abcdefghij")), "k3y-01234", "56789 end"} {
		if strings.Contains(out, leak) {
			t.Errorf("output has %q:\n%s", leak, out)
		}
	}
	if !strings.Contains(out, " end") || strings.Contains(summary, "k3y") || !strings.Contains(summary, "done") {
		t.Errorf("output %q summary %q", out, summary)
	}
}
