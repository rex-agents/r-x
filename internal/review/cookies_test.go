package review

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func jarValue(c *http.Client, u *url.URL, name string) string {
	for _, ck := range c.Jar.Cookies(u) {
		if ck.Name == name {
			return ck.Value
		}
	}
	return ""
}

// cookieApp sets the cookies /set asks for, with the headers /headers asks for, and reports the
// cookies it was sent on /seen.
func cookieApp(t *testing.T) *url.URL {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/set":
			for _, v := range r.URL.Query()["c"] {
				w.Header().Add("Set-Cookie", v)
			}
		case "/headers":
			w.Header().Set("Clear-Site-Data", `"cookies", "storage"`)
			w.Header().Set("Service-Worker-Allowed", "/")
			w.Header().Set("X-Kept", "1")
		case "/sw.js":
			w.Header().Set("Content-Type", "text/javascript")
			io.WriteString(w, "self.onfetch = () => {}")
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<!doctype html><html lang="en"><head><script>document.cookie</script></head><body></body></html>`)
		}
		io.WriteString(w, r.Header.Get("Cookie"))
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return u
}

func twoReviews(t *testing.T) (*httptest.Server, *Host) {
	t.Helper()
	mem := NewMemory()
	mem.Add(Review{ID: "rv1", Title: "One"}, cookieApp(t))
	mem.Add(Review{ID: "rv2", Title: "Two"}, cookieApp(t))
	h := &Host{Mode: Tailnet, Reviews: mem}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, h
}

func TestAppCookiesStayWithTheirReview(t *testing.T) {
	srv, _ := twoReviews(t)
	u, _ := url.Parse(srv.URL)
	one, two := client(), client()
	do(t, one, "GET", srv.URL+Prefix+"t/rv1", sam, "")
	do(t, two, "GET", srv.URL+Prefix+"t/rv2", sam, "")

	// The app's cookies are renamed under its review's prefix, the host's own names included.
	set := "/set?c=" + url.QueryEscape("sid=a1; Path=/; HttpOnly") + "&c=" + url.QueryEscape(reviewCookie+"=x") +
		"&c=" + url.QueryEscape(sessionCookie+"=y") + "&c=" + url.QueryEscape("bad name=z") + "&c=" + url.QueryEscape("=nameless")
	_, _, hdr := do(t, one, "GET", srv.URL+set, sam, "")
	got := hdr.Values("Set-Cookie")
	p1 := AppCookiePrefix("rv1")
	want := []string{p1 + "sid=a1; Path=/; HttpOnly", p1 + reviewCookie + "=x", p1 + sessionCookie + "=y"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("Set-Cookie %q, want %q", got, want)
	}
	if v := jarValue(one, u, reviewCookie); v == "x" || v == "" {
		t.Fatalf("review cookie %q", v)
	}

	// The browser holds both reviews' cookies and others for the name; each app sees only its own.
	for _, c := range []*http.Client{one, two} {
		c.Jar.SetCookies(u, []*http.Cookie{
			{Name: p1 + "sid", Value: "a1"},
			{Name: AppCookiePrefix("rv2") + "sid", Value: "b2"},
			{Name: "grafana_session", Value: "other"},
		})
	}
	// The app gets back the cookies it set under the host's names, never the host's own.
	if _, body, _ := do(t, one, "GET", srv.URL+"/seen", sam, ""); body != "sid=a1; "+reviewCookie+"=x; "+sessionCookie+"=y" {
		t.Errorf("review one's app was sent %q", body)
	}
	if _, body, _ := do(t, two, "GET", srv.URL+"/seen", sam, ""); body != "sid=b2" {
		t.Errorf("review two's app was sent %q", body)
	}
}

func TestResponseHeadersStayWithTheReview(t *testing.T) {
	srv, _ := twoReviews(t)
	c := client()
	do(t, c, "GET", srv.URL+Prefix+"t/rv1", sam, "")
	_, _, hdr := do(t, c, "GET", srv.URL+"/headers", sam, "")
	if hdr.Get("Clear-Site-Data") != "" || hdr.Get("Service-Worker-Allowed") != "" || hdr.Get("X-Kept") != "1" {
		t.Errorf("headers %v", hdr)
	}
	if code, _, _ := do(t, c, "GET", srv.URL+"/sw.js", map[string]string{"Tailscale-User-Login": "sam@example.com", "Service-Worker": "script"}, ""); code != http.StatusForbidden {
		t.Errorf("worker script: %d", code)
	}
	if code, _, _ := do(t, c, "GET", srv.URL+"/sw.js", sam, ""); code != http.StatusOK {
		t.Errorf("plain script: %d", code)
	}
}

func TestCookieShimRunsFirst(t *testing.T) {
	srv, _ := twoReviews(t)
	c := client()
	do(t, c, "GET", srv.URL+Prefix+"t/rv1", sam, "")
	_, page, _ := do(t, c, "GET", srv.URL+"/page", sam, "")
	shim := strings.Index(page, `<script src="`+Prefix+`cookie.js" nonce="`)
	if shim < 0 || shim > strings.Index(page, "<script>document.cookie") || shim < strings.Index(page, "<head>") {
		t.Fatalf("shim not first in head: %s", page)
	}
	_, js, hdr := do(t, c, "GET", srv.URL+Prefix+"cookie.js", sam, "")
	prefix, _ := json.Marshal(AppCookiePrefix("rv1"))
	if !strings.Contains(js, string(prefix)) || !strings.HasPrefix(hdr.Get("Content-Type"), "text/javascript") {
		t.Errorf("shim %s", js)
	}
	if code, _, _ := do(t, client(), "GET", srv.URL+Prefix+"cookie.js", sam, ""); code != http.StatusUnauthorized {
		t.Errorf("shim without a session: %d", code)
	}
	for _, tc := range []struct{ in, want string }{
		{`<html><head lang="x"><title>`, `<html><head lang="x">TAG<title>`},
		{`<!DOCTYPE html><html class="a"><body>`, `<!DOCTYPE html><html class="a">TAG<body>`},
		{`<!doctype html><p>`, `<!doctype html>TAG<p>`},
		{`<p>hi`, `TAG<p>hi`},
	} {
		if got := string(injectHead([]byte(tc.in), []byte("TAG"))); got != tc.want {
			t.Errorf("injectHead(%q) = %q", tc.in, got)
		}
	}
}

func TestReviewCookieIsBoundToReviewer(t *testing.T) {
	srv, h := twoReviews(t)
	u, _ := url.Parse(srv.URL)
	c := client()
	do(t, c, "GET", srv.URL+Prefix+"t/rv1", sam, "")
	value := jarValue(c, u, reviewCookie)
	if value == "" || strings.Contains(value, "rv1") {
		t.Fatalf("review cookie %q", value)
	}
	with := func(login, cookie string) int {
		code, _, _ := do(t, &http.Client{}, "GET", srv.URL+Prefix+"me",
			map[string]string{"Tailscale-User-Login": login, "Cookie": reviewCookie + "=" + cookie}, "")
		return code
	}
	if code := with("sam@example.com", value); code != http.StatusOK {
		t.Fatalf("sam with own cookie: %d", code)
	}
	if code := with("kim@example.com", value); code != http.StatusUnauthorized {
		t.Errorf("another login with sam's cookie: %d", code)
	}
	if code := with("sam@example.com", "rv1"); code != http.StatusUnauthorized {
		t.Errorf("bare review id: %d", code)
	}
	parts := strings.Split(value, ".")
	other := h.signReview("rv2", "sam@example.com", time.Now().Add(time.Hour))
	if code := with("sam@example.com", strings.Split(other, ".")[0]+"."+parts[1]+"."+parts[2]); code != http.StatusUnauthorized {
		t.Errorf("review swapped under the signature: %d", code)
	}
	if code := with("sam@example.com", other); code != http.StatusOK {
		t.Errorf("signed for rv2: %d", code)
	}
	if _, ok := h.checkReview(h.signReview("rv1", "sam@example.com", time.Now().Add(-time.Second)), "sam@example.com", time.Now()); ok {
		t.Error("expired cookie accepted")
	}
	// Another host with a different key doesn't take it; one with the same key does.
	if _, ok := (&Host{Mode: Tailnet, key: []byte("another key, 32 bytes long......")}).checkReview(value, "sam@example.com", time.Now()); ok {
		t.Error("cookie accepted under another key")
	}
	if _, ok := (&Host{Mode: Local, key: h.key}).checkReview(value, "sam@example.com", time.Now()); ok {
		t.Error("cookie accepted by another mode")
	}
}

func TestLoadKeyPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reviews", "cookie.key")
	a, err := LoadKey(path)
	if err != nil || len(a) != 32 {
		t.Fatalf("key %d %v", len(a), err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file %v %v", fi, err)
	}
	b, err := LoadKey(path)
	if err != nil || string(a) != string(b) {
		t.Fatalf("second load %v", err)
	}
	os.WriteFile(path, []byte("short"), 0o600)
	if _, err := LoadKey(path); err == nil {
		t.Error("short key accepted")
	}
	// Cookies outlive a restart of the host when it keeps its key.
	mem := NewMemory()
	mem.Add(Review{ID: "rv1"}, cookieApp(t))
	first := &Host{Mode: Tailnet, Reviews: mem, Key: a}
	first.init()
	value := first.signReview("rv1", "sam@example.com", time.Now().Add(time.Hour))
	second := httptest.NewServer(&Host{Mode: Tailnet, Reviews: mem, Key: a})
	defer second.Close()
	if code, _, _ := do(t, &http.Client{}, "GET", second.URL+Prefix+"me",
		map[string]string{"Tailscale-User-Login": "sam@example.com", "Cookie": reviewCookie + "=" + value}, ""); code != http.StatusOK {
		t.Errorf("after restart: %d", code)
	}
}

func TestNextStaysOnHost(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", "/"},
		{"/cart?x=1#top", "/cart?x=1#top"},
		{"/a/b", "/a/b"},
		{"//x.example", "/"},
		{"///x.example", "/"},
		{"/\\x.example", "/"},
		{"/%09/x.example", "/"},
		{"/\t/x.example", "/"},
		{"/\n/x.example", "/"},
		{"/ /x.example", "/"},
		{"/　/x.example", "/"},
		{"https://x.example/", "/"},
		{"javascript:alert(1)", "/"},
		{"x.example", "/"},
		{"/%2F/x.example", "/"},
		{"/\x00x", "/"},
	} {
		if got := safeNext(tc.in); got != tc.want {
			t.Errorf("safeNext(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	srv, _ := twoReviews(t)
	nc := &http.Client{Jar: client().Jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for next, want := range map[string]string{"/%09/x.example": "/", "/cart": "/cart"} {
		if _, _, hdr := do(t, nc, "GET", srv.URL+Prefix+"t/rv1?next="+next, sam, ""); hdr.Get("Location") != want {
			t.Errorf("next=%s went to %q", next, hdr.Get("Location"))
		}
	}
}

func TestCookieShimInBrowser(t *testing.T) {
	mem := NewMemory()
	mem.Add(Review{ID: "rv1"}, cookieApp(t))
	srv := httptest.NewServer(&Host{Mode: Local, Reviews: mem})
	t.Cleanup(srv.Close)
	p := openBrowser(t, 800, 600, 1, false)
	p.do("Page.navigate", map[string]any{"url": srv.URL + Prefix + "t/rv1?next=" + url.QueryEscape("/set?c=vis=1")})
	p.waitFor("the app", `location.pathname === "/set" && document.readyState === "complete"`)
	p.do("Page.navigate", map[string]any{"url": srv.URL + "/page"})
	p.waitFor("the page", `location.pathname === "/page" && document.readyState === "complete"`)
	// A cookie for the hostname from something else is out of the page's sight.
	p.eval(`Object.getOwnPropertyDescriptor(Document.prototype, "cookie").set.call(document, "elsewhere=1; path=/")`)
	p.eval(`document.cookie = "theme=dark; path=/"`)
	if got := p.eval(`document.cookie`); got != "vis=1; theme=dark" {
		t.Errorf("document.cookie = %v", got)
	}
	if got := p.eval(`fetch("/seen").then(r => r.text())`); got != "vis=1; theme=dark" {
		t.Errorf("the app was sent %v", got)
	}
}
