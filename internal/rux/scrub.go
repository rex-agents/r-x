package rux

import (
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"sort"
	"strings"
)

// sandboxSecretsEnv lists, comma-separated, the action secrets rux sandbox drops from the
// environment of the command it runs.
const sandboxSecretsEnv = "RUX_SECRET_NAMES"

// minScrubLen is the shortest secret (or encoded form of one) that's scrubbed: shorter ones
// would blank out ordinary words.
const minScrubLen = 6

// secretScrubber blanks an action's secrets out of its output: each value as is, and its
// common encodings (base64 standard and URL-safe, with and without padding, also when it sits
// inside a longer base64 string; hex; URL-encoded).
type secretScrubber struct{ forms []string }

func newSecretScrubber(secrets []string) *secretScrubber {
	seen := map[string]bool{}
	var forms []string
	add := func(f string) {
		if len(f) >= minScrubLen && !seen[f] {
			seen[f] = true
			forms = append(forms, f)
		}
	}
	for _, v := range secrets {
		if len(v) < minScrubLen {
			continue
		}
		add(v)
		b := []byte(v)
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding} {
			add(enc.EncodeToString(b))
			raw := enc.WithPadding(base64.NoPadding)
			add(raw.EncodeToString(b))
			// Inside a longer base64 string (user:secret in a Basic header, say) the secret
			// starts 0, 1 or 2 bytes into a 3-byte group: keep the characters that depend on
			// its bytes alone.
			for k := 0; k < 3; k++ {
				s := raw.EncodeToString(append(make([]byte, k), b...))
				s = s[(8*k+5)/6:]
				if (k+len(b))%3 != 0 {
					s = s[:len(s)-1]
				}
				if len(s) >= 8 {
					add(s)
				}
			}
		}
		add(hex.EncodeToString(b))
		add(strings.ToUpper(hex.EncodeToString(b)))
		add(url.QueryEscape(v))
		add(url.PathEscape(v))
	}
	// Longest first, so a form that contains another is blanked whole.
	sort.SliceStable(forms, func(i, j int) bool { return len(forms[i]) > len(forms[j]) })
	return &secretScrubber{forms: forms}
}

// line blanks the secrets in one line.
func (s *secretScrubber) line(l string) string {
	for _, f := range s.forms {
		l = strings.ReplaceAll(l, f, "…")
	}
	return l
}

// pair blanks a secret split across two consecutive lines (already scrubbed one by one): the
// end of prev and the start of next that hold it.
func (s *secretScrubber) pair(prev, next string) (string, string) {
	for _, f := range s.forms {
		joined := prev + next
		from := max(0, len(prev)-len(f)+1)
		i := strings.Index(joined[from:], f)
		if i < 0 {
			continue
		}
		i += from
		if i < len(prev) && i+len(f) > len(prev) {
			prev, next = prev[:i]+"…", "…"+next[i+len(f)-len(prev):]
		}
	}
	return prev, next
}

// text blanks the secrets in a whole output, also where one is split across lines.
func (s *secretScrubber) text(t string) string {
	lines := strings.Split(t, "\n")
	for i := range lines {
		lines[i] = s.line(lines[i])
		if i > 0 {
			lines[i-1], lines[i] = s.pair(lines[i-1], lines[i])
		}
	}
	return strings.Join(lines, "\n")
}
