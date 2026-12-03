package rux

import (
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"slices"
	"strings"
	"testing"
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
