package rux

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
)

// Development only (make dev, scripts/dev.sh): with RUX_NEXT_DEV set to a running Vite dev server
// (http://127.0.0.1:5173), the authority forwards /next/ to it instead of serving the embedded
// build, so the dev app (:7800/next/) hot-reloads as web/ changes. ReverseProxy passes the HMR
// websocket's upgrade through. No CSP on these pages: Vite injects inline scripts.

// nextDevProxy is the /next/ handler for RUX_NEXT_DEV, or nil when it isn't set.
func nextDevProxy() http.Handler {
	raw := os.Getenv("RUX_NEXT_DEV")
	if raw == "" {
		return nil
	}
	target, err := url.Parse(raw)
	if err != nil || target.Scheme == "" || target.Host == "" {
		fmt.Fprintf(os.Stderr, "rux: RUX_NEXT_DEV=%q isn't a URL like http://127.0.0.1:5173; serving the embedded /next/\n", raw)
		return nil
	}
	fmt.Fprintf(os.Stderr, "rux: /next/ is served by the Vite dev server at %s (RUX_NEXT_DEV)\n", target)
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target) // the path is kept: Vite's base is /next/
			r.SetXForwarded()
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			http.Error(w, "The Vite dev server isn't answering at "+target.String()+" ("+err.Error()+"). Is make dev's web half running?", http.StatusBadGateway)
		},
	}
}
