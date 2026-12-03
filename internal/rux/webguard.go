package rux

import (
	"log"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
)

// The web app's request checks, in front of the owner's app and the friend app alike (userOnly):
//
//   - A state-changing request (anything but GET, HEAD and OPTIONS) must come from the app's
//     own pages: net/http's CrossOriginProtection refuses one whose Sec-Fetch-Site isn't
//     same-origin (or none), or, from browsers that don't send it, whose Origin isn't the Host
//     it was sent to. A page on another port of the same name is another origin. Requests with
//     neither header (the rux CLI, TUI, curl) aren't from a browser and pass.
//   - A state-changing request with a body must say it's JSON, the only body the app takes.
//   - The Host must be a name the app is served at: an IP address, localhost, a single-label
//     name, a Tailscale (*.ts.net) name or one given with --allow-host. A browser sent to the
//     app under some other DNS name would treat that name's pages as the app's own origin.
//   - Responses say they may only be framed by the app itself (its agent panel is an iframe of
//     the app), aren't to be content-sniffed, and send the Referer only to the app.

// webGuard wraps h, the web app, in the checks above.
func (s *server) webGuard(h http.Handler) http.Handler {
	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpErr(w, http.StatusForbidden, "cross-origin request refused")
	}))
	var logged sync.Map
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.webHostAllowed(r) {
			if _, dup := logged.LoadOrStore(r.Host, true); !dup {
				log.Printf("refused web requests for host %q (add it with --allow-host if the app is served there)", r.Host)
			}
			httpErr(w, http.StatusMisdirectedRequest, "the web app isn't served at this host name")
			return
		}
		if unsafeMethod(r.Method) && r.ContentLength != 0 && !jsonContent(r) {
			httpErr(w, http.StatusUnsupportedMediaType, "request body must be application/json")
			return
		}
		h.ServeHTTP(w, r)
	})
	protected := cop.Handler(inner)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Frame-Options", "SAMEORIGIN")
		hd.Set("Content-Security-Policy", "frame-ancestors 'self'") // a handler with its own policy replaces it
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "same-origin")
		protected.ServeHTTP(w, r)
	})
}

func unsafeMethod(m string) bool {
	return m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions
}

func jsonContent(r *http.Request) bool {
	t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && t == "application/json"
}

// browserRequest reports whether r carries the headers browsers add to the requests pages
// make, which the rux CLI, TUI and curl don't.
func browserRequest(r *http.Request) bool {
	if r.Header.Get("Origin") != "" {
		return true
	}
	for k := range r.Header {
		if strings.HasPrefix(k, "Sec-Fetch-") {
			return true
		}
	}
	return false
}

// webHostAllowed reports whether r's Host is one the web app answers to (see above).
func (s *server) webHostAllowed(r *http.Request) bool {
	if onSock, _ := r.Context().Value(unixConnKey).(bool); onSock {
		return true
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	switch {
	case host == "" || net.ParseIP(host) != nil:
		return true
	case host == "localhost" || strings.HasSuffix(host, ".localhost"):
		return true
	case !strings.Contains(host, "."): // the machine's own or MagicDNS short name
		return true
	case strings.HasSuffix(host, ".ts.net"):
		return true
	}
	for _, h := range strings.Split(s.allowHosts, ",") {
		if h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), "."); h != "" && h == host {
			return true
		}
	}
	return false
}
