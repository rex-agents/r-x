package review

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// reviewCookieTTL is how long a tailnet (or local) review cookie lasts. Opening the review's
// link again makes a new one.
const reviewCookieTTL = 30 * 24 * time.Hour

// LoadKey reads the review host's cookie signing key from path, making it (32 random bytes,
// mode 0600) the first time.
func LoadKey(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil {
		if len(b) < 32 {
			return nil, fmt.Errorf("%s: key too short", path)
		}
		return b, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return LoadKey(path) // made at the same moment by someone else
	}
	if err != nil {
		return nil, err
	}
	if _, err := f.Write(key); err != nil {
		f.Close()
		return nil, err
	}
	return key, f.Close()
}

// reviewMAC binds a review cookie to the review, the reviewer's tailnet login (empty in Local
// mode), the listener's mode and the expiry.
func (h *Host) reviewMAC(id, login, exp string) []byte {
	m := hmac.New(sha256.New, h.key)
	m.Write([]byte("rx-review-cookie\x00" + h.Mode.String() + "\x00" + id + "\x00" + login + "\x00" + exp))
	return m.Sum(nil)
}

// signReview is the review cookie's value: the review id, its expiry and their MAC.
func (h *Host) signReview(id, login string, exp time.Time) string {
	e := strconv.FormatInt(exp.Unix(), 10)
	return base64.RawURLEncoding.EncodeToString([]byte(id)) + "." + e + "." +
		base64.RawURLEncoding.EncodeToString(h.reviewMAC(id, login, e))
}

// checkReview returns the review id of a cookie signReview made for login, if it hasn't expired.
func (h *Host) checkReview(v, login string, now time.Time) (string, bool) {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return "", false
	}
	id, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || len(id) == 0 {
		return "", false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || now.Unix() >= exp {
		return "", false
	}
	mac, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(mac, h.reviewMAC(string(id), login, parts[1])) {
		return "", false
	}
	return string(id), true
}

// AppCookiePrefix is what the app's cookies are called by in the reviewer's browser: cookies
// ignore ports, so the hostname's cookies are shared with whatever else it serves, other reviews
// included. The app only sees, and only sets, cookies under its own review's prefix.
func AppCookiePrefix(reviewID string) string {
	sum := sha256.Sum256([]byte("rx-review-app-cookie\x00" + reviewID))
	return "rv_" + hex.EncodeToString(sum[:8]) + "_"
}

// appCookies are a request's cookies for the review's app: those under its prefix, without it.
func appCookies(r *http.Request, reviewID string) []*http.Cookie {
	prefix := AppCookiePrefix(reviewID)
	var out []*http.Cookie
	for _, c := range r.Cookies() {
		if name, ok := strings.CutPrefix(c.Name, prefix); ok && name != "" {
			out = append(out, &http.Cookie{Name: name, Value: c.Value})
		}
	}
	return out
}

// prefixSetCookie renames the cookie a Set-Cookie line sets with prefix, leaving its value and
// attributes alone. A line without a usable name is dropped (false).
func prefixSetCookie(line, prefix string) (string, bool) {
	name, rest, ok := strings.Cut(line, "=")
	name = strings.TrimSpace(name)
	if !ok || !cookieName(name) {
		return "", false
	}
	return prefix + name + "=" + rest, true
}

// cookieName reports whether s is a cookie name (an RFC 7230 token).
func cookieName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= ' ' || c >= 0x7f || strings.IndexByte(`()<>@,;:\"/[]?={}`, c) >= 0 {
			return false
		}
	}
	return true
}

// filterResponseHeaders keeps the app's response from reaching past its own review: its cookies
// go under its review's prefix, and it can't clear the host's storage or widen a service
// worker's scope.
func filterResponseHeaders(h http.Header, reviewID string) {
	if lines := h.Values("Set-Cookie"); len(lines) > 0 {
		prefix := AppCookiePrefix(reviewID)
		h.Del("Set-Cookie")
		for _, l := range lines {
			if out, ok := prefixSetCookie(l, prefix); ok {
				h.Add("Set-Cookie", out)
			}
		}
	}
	h.Del("Clear-Site-Data")
	h.Del("Service-Worker-Allowed")
}

// cookieShim keeps document.cookie in step with the prefixing: the page reads its own review's
// cookies without the prefix, and the cookies it writes get it.
const cookieShim = `(function (p) {
  var d = Object.getOwnPropertyDescriptor(Document.prototype, "cookie");
  if (!d || !d.get || !d.set) return;
  Object.defineProperty(document, "cookie", {
    configurable: true,
    get: function () {
      return d.get.call(document).split("; ").filter(function (c) {
        return c.indexOf(p) === 0;
      }).map(function (c) { return c.slice(p.length); }).join("; ");
    },
    set: function (v) {
      v = String(v).replace(/^\s+/, "");
      var pair = v.split(";")[0];
      if (pair.indexOf("=") < 1) return;
      d.set.call(document, p + v);
    }
  });
})(%s);
`

var (
	headOpen = regexp.MustCompile(`(?i)<head\b[^>]*>`)
	htmlOpen = regexp.MustCompile(`(?i)<html\b[^>]*>`)
	doctype  = regexp.MustCompile(`(?i)^\s*<!doctype[^>]*>`)
)

// injectHead puts tag at the start of the page's <head>, so it runs before the page's scripts.
func injectHead(body, tag []byte) []byte {
	at := 0
	for _, re := range []*regexp.Regexp{headOpen, htmlOpen, doctype} {
		if loc := re.FindIndex(body); loc != nil {
			at = loc[1]
			break
		}
	}
	out := make([]byte, 0, len(body)+len(tag))
	out = append(out, body[:at]...)
	out = append(out, tag...)
	return append(out, body[at:]...)
}

// safeNext is a redirect target from a query: a path on this host, or "/". Browsers drop tabs and
// newlines from URLs and read backslashes as slashes, so those are refused rather than judged.
func safeNext(next string) string {
	plain := func(s string) bool {
		for _, r := range s {
			if r == '\\' || unicode.IsControl(r) || unicode.IsSpace(r) || r == unicode.ReplacementChar {
				return false
			}
		}
		return true
	}
	if !plain(next) || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") {
		return "/"
	}
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || u.Opaque != "" ||
		!plain(u.Path) || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		return "/"
	}
	return next
}
