package rux

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// The installed app opens /next, and its service worker is the /next build's, stamped with this
// build's version and allowed to control the whole origin.
func TestPWAOpensNext(t *testing.T) {
	s := dirServer(t)
	app, _ := s.routes()
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	w := get("/manifest.json")
	var raw map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if raw["start_url"] != "/next/" || raw["scope"] != "/next/" || raw["id"] != "/" {
		t.Errorf("manifest = %v", raw)
	}
	for _, ic := range raw["icons"].([]any) {
		if src := ic.(map[string]any)["src"].(string); !strings.HasPrefix(src, "/") {
			t.Errorf("icon %q isn't absolute: the manifest's scope is /next/ but the icons are at /", src)
		}
	}

	w = get("/sw.js")
	sw := w.Body.String()
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") || w.Header().Get("Service-Worker-Allowed") != "/" {
		t.Fatalf("GET /sw.js: %d %v", w.Code, w.Header())
	}
	if strings.Contains(sw, "__RUX_SHELL_VERSION__") || !strings.Contains(sw, `"`+shellVersion()+`"`) {
		t.Error("sw.js isn't stamped with the shell version")
	}
	for _, want := range []string{`addEventListener("push"`, `addEventListener("notificationclick"`, `"/next/"`} {
		if !strings.Contains(sw, want) {
			t.Errorf("sw.js lacks %s", want)
		}
	}

	// The /next page links the manifest and is an iOS home-screen app.
	page := get("/next/").Body.String()
	for _, want := range []string{`rel="manifest" href="/manifest.json"`, `name="apple-mobile-web-app-capable"`, `rel="apple-touch-icon"`} {
		if !strings.Contains(page, want) {
			t.Errorf("/next/ lacks %s", want)
		}
	}
}
