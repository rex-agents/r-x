package rux

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"regexp"
	"strings"
	"sync"
)

// The web app's Content-Security-Policy. Its pages run only the scripts it ships: its own files,
// and any inline script in its index.html by hash (computed from the embedded build, so it's
// always the one served; the Vite build has none). Images, media and requests stay on this origin (plus data: and blob:
// images); its only other origins are the web font's stylesheet and files. No plugins, no <base>,
// and only this origin may frame it (the list view's panel frames the app itself).

var inlineScriptRe = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

var appCSP = sync.OnceValue(func() string {
	b, _ := webFS.ReadFile("web/next/index.html")
	return cspFor(b)
})

// cspFor is the policy for a page whose inline scripts are those in page.
func cspFor(page []byte) string {
	src := []string{"'self'"}
	for _, m := range inlineScriptRe.FindAllSubmatch(page, -1) {
		sum := sha256.Sum256(m[1])
		src = append(src, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	return strings.Join([]string{
		"default-src 'self'",
		"script-src " + strings.Join(src, " "),
		"style-src 'self' 'unsafe-inline' https://fonts.googleapis.com",
		"font-src 'self' https://fonts.gstatic.com",
		"img-src 'self' data: blob:",
		"media-src 'self' blob:",
		"connect-src 'self'",
		"frame-src 'self'",
		"worker-src 'self'",
		"manifest-src 'self'",
		"object-src 'none'",
		"base-uri 'none'",
		"form-action 'self'",
		"frame-ancestors 'self'",
	}, "; ")
}

// withCSP serves the web app's files with its policy.
func withCSP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", appCSP())
		h.Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}
