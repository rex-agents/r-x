package rux

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// The composer's editor (web/vendor/prosemirror.js, built by webvendor/build.sh) is embedded,
// served as JavaScript, loaded by the page and cached by the service worker with the app shell.
func TestWebVendorBundle(t *testing.T) {
	s := dirServer(t)
	app, _ := s.routes()
	get := func(path string) (string, string, int) {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Body.String(), w.Header().Get("Content-Type"), w.Code
	}
	body, ct, code := get("/vendor/prosemirror.js")
	if code != 200 || !strings.HasPrefix(ct, "text/javascript") {
		t.Fatalf("GET /vendor/prosemirror.js: %d %q", code, ct)
	}
	if !strings.Contains(body, "var PM=") || !strings.Contains(body, "prosemirror.LICENSE.txt") {
		t.Errorf("the bundle doesn't set PM or point at its license notices")
	}
	if lic, _, code := get("/vendor/prosemirror.LICENSE.txt"); code != 200 || !strings.Contains(lic, "prosemirror-view@") || !strings.Contains(lic, "markdown-it@") {
		t.Errorf("license notices: %d", code)
	}
	if page, _, _ := get("/"); !strings.Contains(page, `<script src="vendor/prosemirror.js"></script>`) {
		t.Errorf("index.html doesn't load the bundle")
	}
	if sw, _, _ := get("/sw.js"); !strings.Contains(sw, `"vendor/prosemirror.js"`) {
		t.Errorf("sw.js doesn't cache the bundle")
	}
}
