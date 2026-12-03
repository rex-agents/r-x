package rux

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The web app's pages carry a Content-Security-Policy that runs only its own scripts.
func TestWebAppCSPHeader(t *testing.T) {
	s, _, _ := testServer(t)
	app, _ := s.routes()
	for _, p := range []string{"/", "/index.html", "/ui.js"} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		csp := w.Header().Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "object-src 'none'", "base-uri 'none'", "frame-ancestors 'self'", "script-src 'self' 'sha256-"} {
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

// The thread page under its policy: it loads with no violations, draws rux's events but not rux_
// events a runner sent, and a script URL in an event never becomes a link. Headless Chrome,
// skipped where there's none.
func TestWebEventProvenance(t *testing.T) {
	s, th, _ := testServer(t)
	s.name, th.meta.Title = "friday", "Provenance" // past the first-run setup
	app, _ := s.routes()
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	th.mu.Lock()
	th.appendLocked("rux", 0, ruxEv("rux_asset", "name", "name.png", "caption", "RUX-ASSET-LINK", "url", "javascript:alert(1)//", "mime", "image/png", "inline", false, "size", 3))
	th.appendLocked("rux", 0, ruxEv("rux_asset", "name", "x.png", "caption", "RUX-ASSET-IMG", "url", "javascript:alert(2)", "mime", "image/png", "inline", true, "size", 3))
	th.appendLocked("runner", 1, ruxEv("rux_asset", "name", "f.txt", "caption", "RUNNER-ASSET", "url", "/api/threads/t1/assets/001-f.txt", "mime", "text/plain", "inline", true, "size", 3))
	th.appendLocked("runner", 2, ruxEv("rux_user", "text", "RUNNER-USER"))
	th.appendLocked("runner", 3, ruxEv("rux_imported", "text", "NATIVE-TURN", "via", "native"))
	th.appendLocked("rux", 0, ruxEv("rux_user", "text", "REAL-USER", "mid", "prompt"))
	th.mu.Unlock()

	b := startChrome(t)
	b.call("Page.enable", map[string]any{})
	b.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `window.__cspv = []; document.addEventListener("securitypolicyviolation", e => window.__cspv.push(e.violatedDirective + " " + e.blockedURI));`})
	b.navigate(srv.URL + "/#/t/t1")
	var ok bool
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline) && !ok; time.Sleep(100 * time.Millisecond) {
		b.eval(`document.body.textContent.includes("REAL-USER") && document.body.textContent.includes("RUX-ASSET-IMG")`, &ok)
	}
	if !ok {
		t.Fatal("the thread page didn't draw its events")
	}
	if dir := os.Getenv("RUX_TEST_SHOTS"); dir != "" { // RUX_TEST_SHOTS=DIR saves a screenshot
		var r struct{ Data string }
		json.Unmarshal(b.call("Page.captureScreenshot", map[string]any{"format": "png"}), &r)
		data, _ := base64.StdEncoding.DecodeString(r.Data)
		os.WriteFile(filepath.Join(dir, "provenance.png"), data, 0o644)
	}
	var text string
	b.eval(`document.querySelector("#tx")?.textContent || document.body.textContent`, &text)
	for _, bad := range []string{"RUNNER-ASSET", "RUNNER-USER"} {
		if strings.Contains(text, bad) {
			t.Errorf("drew %s from the runner", bad)
		}
	}
	if !strings.Contains(text, "typed in the native session") || !strings.Contains(text, "NATIVE-TURN") {
		t.Errorf("an imported turn isn't drawn as one")
	}
	var urls []string
	b.eval(`[...document.querySelectorAll("[href],[src]")].map(e => e.getAttribute("href") || e.getAttribute("src"))`, &urls)
	for _, u := range urls {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(u)), "javascript:") {
			t.Errorf("a live script URL: %q", u)
		}
	}
	// The h() backstop, for a URL that didn't go through safeURL.
	var href any
	b.eval(`h("a", { href: " jav\tascript:alert(1)" }).getAttribute("href")`, &href)
	if href != nil {
		t.Errorf("h() kept href %v", href)
	}
	var safe []any
	b.eval(`["https://x.test/a", "/api/threads/t1/assets/a", "//other.test/x", "/\\other.test", "javascript:x", "data:text/html,x", "data:image/png;base64,AA"].map(u => safeURL(u))`, &safe)
	want := []any{"https://x.test/a", "/api/threads/t1/assets/a", nil, nil, nil, nil, nil}
	for i := range want {
		if i >= len(safe) || safe[i] != want[i] {
			t.Errorf("safeURL: got %v, want %v", safe, want)
			break
		}
	}
	checkViolations := func(where string) {
		var viol []string
		b.eval(`window.__cspv`, &viol)
		for _, v := range viol {
			if !strings.Contains(v, "fonts.g") { // the web font, where there's no network
				t.Errorf("%s: policy violation: %s", where, v)
			}
		}
	}
	checkViolations("the thread")
	for _, page := range []string{"/#/", "/#/settings", "/#/monitor", "/?panel#/t/t1"} {
		b.navigate("about:blank")
		b.navigate(srv.URL + page)
		time.Sleep(time.Second)
		checkViolations(page)
	}
	if resp, err := http.Get(srv.URL + "/"); err == nil {
		resp.Body.Close()
		if resp.Header.Get("Content-Security-Policy") == "" {
			t.Error("no Content-Security-Policy on the page")
		}
	}
}

func writeAsset(th *thread, name string) error {
	if err := os.MkdirAll(th.assetsDir(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(th.assetsDir(), name), []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), 0o600)
}
