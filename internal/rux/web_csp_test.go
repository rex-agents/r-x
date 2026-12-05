package rux

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// The web app's pages carry a Content-Security-Policy that runs only its own scripts.
func TestWebAppCSPHeader(t *testing.T) {
	s, _, _ := testServer(t)
	app, _ := s.routes()
	for _, p := range []string{"/", "/next/", "/next/index.html", "/icon.svg"} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		csp := w.Header().Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "object-src 'none'", "base-uri 'none'", "frame-ancestors 'self'", "script-src 'self'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: policy %q lacks %q", p, csp, want)
			}
		}
		if strings.Contains(csp, "unsafe-eval") || strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
			t.Errorf("%s: policy %q", p, csp)
		}
	}
	// One hash per inline script, so a page with none allows only its files.
	if got := cspFor([]byte(`<script src="a.js"></script>`)); !strings.Contains(got, "script-src 'self';") {
		t.Errorf("no inline scripts: %s", got)
	}
	if got := cspFor([]byte(`<script>x()</script>`)); !strings.Contains(got, "script-src 'self' 'sha256-") {
		t.Errorf("an inline script: %s", got)
	}
}

// "/" and the old app's index open the web app at /next/, query and all; without its build,
// /next/ says how to build it.
func TestWebAppRoot(t *testing.T) {
	get := func(h http.Handler, p string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		return w
	}
	built := webApp(fstest.MapFS{"next/index.html": {Data: []byte("<!doctype html>next")}, "icon.svg": {Data: []byte("<svg/>")}})
	for p, want := range map[string]string{"/": "/next/", "/index.html": "/next/", "/?thread=t1": "/next/?thread=t1"} {
		if w := get(built, p); w.Code != http.StatusFound || w.Header().Get("Location") != want {
			t.Errorf("%s: %d to %q, want %q", p, w.Code, w.Header().Get("Location"), want)
		}
	}
	if w := get(built, "/next/"); w.Code != 200 || !strings.Contains(w.Body.String(), "next") {
		t.Errorf("/next/: %d %q", w.Code, w.Body)
	}
	bare := webApp(fstest.MapFS{"icon.svg": {Data: []byte("<svg/>")}})
	if w := get(bare, "/next/"); w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "make web") {
		t.Errorf("/next/ unbuilt: %d %q", w.Code, w.Body)
	}
	if w := get(bare, "/icon.svg"); w.Code != 200 {
		t.Errorf("/icon.svg unbuilt: %d", w.Code)
	}
}

// Shared files are sandboxed, and a PDF is a download.
func TestSharedFilesSandboxed(t *testing.T) {
	s, th, _ := testServer(t)
	app, _ := s.routes()
	for _, name := range []string{"001-a.svg", "002-b.pdf", "003-c.html"} {
		if err := writeAsset(th, name); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "/api/threads/t1/assets/"+name, nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d", name, w.Code)
		}
		if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
			t.Errorf("%s: policy %q", name, csp)
		}
		if name == "002-b.pdf" && !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") {
			t.Errorf("a PDF opens inline: %q", w.Header().Get("Content-Disposition"))
		}
	}
}

func writeAsset(th *thread, name string) error {
	if err := os.MkdirAll(th.assetsDir(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(th.assetsDir(), name), []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), 0o600)
}
