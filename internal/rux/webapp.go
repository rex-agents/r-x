package rux

import (
	"io/fs"
	"net/http"
	"strings"
)

// The web app is the one in web/ (Vite, base /next/), built into internal/rux/web/next and
// embedded with webFS. "/" (and the old app's index) send the browser there; the query goes along
// (main.tsx reads it) and the browser keeps any #address. The build isn't committed (make web, CI
// and goreleaser make it), so a checkout that hasn't built it still compiles, and says what to
// run instead of a bare 404.

// nextMissingPage is what /next/ says when the build isn't embedded.
const nextMissingPage = `<!doctype html>
<meta charset="utf-8"><title>rux: the web app isn't built</title>
<body style="font:16px system-ui,sans-serif;max-width:36em;margin:4em auto;padding:0 1em">
<h1>The web app isn't built</h1>
<p>This rux was built without its web app. Run <code>make web</code> (or <code>cd web &amp;&amp; npm run build</code>) in the repository, then rebuild rux.</p>`

// webApp serves static (webFS's web/): "/" goes to /next/, and the rest are files (/next/...,
// /icon.svg).
func webApp(static fs.FS) http.Handler {
	files := http.FileServerFS(static)
	_, err := fs.Stat(static, "next/index.html")
	built := err == nil
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/" || r.URL.Path == "/index.html":
			to := "/next/"
			if r.URL.RawQuery != "" {
				to += "?" + r.URL.RawQuery
			}
			w.Header().Set("Cache-Control", "no-cache")
			http.Redirect(w, r, to, http.StatusFound)
		case (r.URL.Path == "/next" || strings.HasPrefix(r.URL.Path, "/next/")) && !built:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(nextMissingPage))
		default:
			files.ServeHTTP(w, r)
		}
	})
}
