package rux

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The web app takes state-changing requests only from its own pages and from non-browser
// clients, only as JSON, and only at the host names it's served at; the friend app too.
func TestWebAppRequestChecks(t *testing.T) {
	s, _, _ := testServer(t)
	s.allowUser = "me@github"
	if err := s.saveMembers([]member{{Login: "sam@github"}}); err != nil {
		t.Fatal(err)
	}
	s.setShared(s.get("t1"), "sam@github", true)
	app, _ := s.routes()
	h := s.userOnly(app)
	const ts = "mac.tail1.ts.net"
	type req struct {
		login, method, path, body, ctype, host string
		hdr                                    map[string]string
		remote                                 string
		sock                                   bool
	}
	do := func(q req) (int, string, http.Header) {
		r := httptest.NewRequest(q.method, q.path, strings.NewReader(q.body))
		r.RemoteAddr = cmpOr(q.remote, "100.64.0.9:5555") // via tailscale serve
		r.Host = cmpOr(q.host, ts)
		if q.login != "" {
			r.Header.Set("Tailscale-User-Login", q.login)
		}
		if q.ctype != "" {
			r.Header.Set("Content-Type", q.ctype)
		}
		for k, v := range q.hdr {
			r.Header.Set(k, v)
		}
		if q.sock {
			r = r.WithContext(context.WithValue(r.Context(), unixConnKey, true))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String(), w.Result().Header
	}
	const js = "application/json"
	addSam := `{"login":"pat@github","name":"Pat"}`
	cross := map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}
	sameSite := map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "https://" + ts + ":8443"} // another port: the review host
	foreign := map[string]string{"Origin": "https://evil.example"}                                    // a browser without Sec-Fetch-Site
	otherPort := map[string]string{"Origin": "https://" + ts + ":8443"}
	same := map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "https://" + ts}
	sameOld := map[string]string{"Origin": "https://" + ts}

	for name, hdr := range map[string]map[string]string{"cross-site": cross, "same-site": sameSite, "foreign Origin": foreign, "another port's Origin": otherPort} {
		if code, body, _ := do(req{login: "me@github", method: "POST", path: "/api/members", body: addSam, ctype: js, hdr: hdr}); code != 403 {
			t.Errorf("%s POST /api/members: %d %s", name, code, body)
		}
		if code, body, _ := do(req{login: "me@github", method: "POST", path: "/api/threads/t1/destroy", hdr: hdr}); code != 403 {
			t.Errorf("%s bodyless POST: %d %s", name, code, body)
		}
		if code, body, _ := do(req{login: "sam@github", method: "POST", path: "/api/threads/t1/feedback", body: `{"text":"x"}`, ctype: js, hdr: hdr}); code != 403 {
			t.Errorf("%s friend POST: %d %s", name, code, body)
		}
		// Unproxied loopback is refused the same way: a page in a browser on this machine.
		if code, body, _ := do(req{method: "POST", path: "/api/members", body: addSam, ctype: js, hdr: hdr, remote: "127.0.0.1:5000", host: "127.0.0.1:7700"}); code != 403 {
			t.Errorf("%s loopback POST: %d %s", name, code, body)
		}
	}
	if code, body, _ := do(req{login: "me@github", method: "POST", path: "/api/members", body: addSam, ctype: js, hdr: same}); code != 200 {
		t.Errorf("same-origin POST: %d %s", code, body)
	}
	if code, body, _ := do(req{login: "me@github", method: "POST", path: "/api/members", body: `{"login":"lee@github"}`, ctype: js, hdr: sameOld}); code != 200 {
		t.Errorf("same-origin POST without Sec-Fetch-Site: %d %s", code, body)
	}
	if code, body, _ := do(req{login: "sam@github", method: "POST", path: "/api/threads/t1/feedback", body: `{"text":"looks good"}`, ctype: js, hdr: same}); code != 201 {
		t.Errorf("same-origin friend POST: %d %s", code, body)
	}
	// The CLI and TUI: no browser headers, over the socket or loopback.
	if code, body, _ := do(req{method: "POST", path: "/api/members", body: `{"login":"kim@github"}`, ctype: js, remote: "@", host: "authority", sock: true}); code != 200 {
		t.Errorf("socket POST: %d %s", code, body)
	}
	if code, body, _ := do(req{method: "POST", path: "/api/members", body: `{"login":"jo@github"}`, ctype: js, remote: "127.0.0.1:5000", host: "127.0.0.1:7700"}); code != 200 {
		t.Errorf("loopback POST: %d %s", code, body)
	}
	// A body must be JSON, whoever sends it.
	for _, ct := range []string{"text/plain", "text/plain;charset=UTF-8", "application/x-www-form-urlencoded", "multipart/form-data; boundary=x", ""} {
		if code, body, _ := do(req{login: "me@github", method: "POST", path: "/api/members", body: `{"login":"zed@github"}`, ctype: ct, hdr: same}); code != 415 {
			t.Errorf("%q body: %d %s", ct, code, body)
		}
	}
	if code, body, _ := do(req{login: "me@github", method: "POST", path: "/api/members", body: `{"login":"zed@github"}`, ctype: "application/json; charset=utf-8", hdr: same}); code != 200 {
		t.Errorf("json with a charset: %d %s", code, body)
	}
	// Host names a browser only reaches through someone else's DNS.
	for _, host := range []string{"evil.example", "evil.example:7700", "rebind.attacker.test"} {
		if code, body, _ := do(req{method: "GET", path: "/api/me", remote: "127.0.0.1:5000", host: host, hdr: map[string]string{"Sec-Fetch-Site": "same-origin"}}); code != http.StatusMisdirectedRequest {
			t.Errorf("host %s: %d %s", host, code, body)
		}
	}
	for _, host := range []string{"127.0.0.1:7700", "localhost:7700", "[::1]:7700", "mac", ts, "100.64.0.1:7700"} {
		if code, body, _ := do(req{method: "GET", path: "/api/me", remote: "127.0.0.1:5000", host: host}); code != 200 {
			t.Errorf("host %s: %d %s", host, code, body)
		}
	}
	s.allowHosts = "rux.example.org"
	if code, body, _ := do(req{method: "GET", path: "/api/me", remote: "127.0.0.1:5000", host: "rux.example.org"}); code != 200 {
		t.Errorf("--allow-host: %d %s", code, body)
	}
	// Cross-site reads stay unreadable to other pages, and the app can't be framed elsewhere.
	_, _, hd := do(req{login: "me@github", method: "GET", path: "/"})
	if hd.Get("X-Frame-Options") != "SAMEORIGIN" || !strings.Contains(hd.Get("Content-Security-Policy"), "frame-ancestors 'self'") ||
		hd.Get("X-Content-Type-Options") != "nosniff" || hd.Get("Referrer-Policy") != "same-origin" || hd.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("headers %v", hd)
	}
}

// Only this machine's non-browser clients may use the local-only endpoints.
func TestLocalOnlyRefusesBrowsers(t *testing.T) {
	mk := func(remote string, hdr map[string]string, sock bool) *http.Request {
		r := httptest.NewRequest("POST", "/api/projects", nil)
		r.RemoteAddr = remote
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		if sock {
			r = r.WithContext(context.WithValue(r.Context(), unixConnKey, true))
		}
		return r
	}
	cases := []struct {
		name string
		r    *http.Request
		want bool
	}{
		{"socket", mk("@", nil, true), true},
		{"loopback curl", mk("127.0.0.1:5000", nil, false), true},
		{"loopback browser", mk("127.0.0.1:5000", map[string]string{"Origin": "http://127.0.0.1:41234"}, false), false},
		{"loopback browser fetch metadata", mk("127.0.0.1:5000", map[string]string{"Sec-Fetch-Site": "same-origin"}, false), false},
		{"tailscale serve", mk("127.0.0.1:5000", map[string]string{"Tailscale-User-Login": "me@github"}, false), false},
		{"tailnet", mk("100.64.0.9:5555", nil, false), false},
	}
	for _, c := range cases {
		if got := localOnly(c.r); got != c.want {
			t.Errorf("%s: localOnly %v, want %v", c.name, got, c.want)
		}
	}
}

func TestPushEndpointsArePushServices(t *testing.T) {
	old := pushLoopbackOK
	pushLoopbackOK = false
	defer func() { pushLoopbackOK = old }()
	for ep, want := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc":                    true,
		"https://updates.push.services.mozilla.com/wpush/v2/abc":     true,
		"https://web.push.apple.com/QK3abc":                          true,
		"https://wns2-par02p.notify.windows.com/w/?token=abc":        true,
		"https://fcm.googleapis.com:443/fcm/send/abc":                true,
		"https://fcm.googleapis.com:8443/fcm/send/abc":               false,
		"http://fcm.googleapis.com/fcm/send/abc":                     false,
		"https://example.com/push":                                   false,
		"https://push.apple.com.evil.example/x":                      false,
		"https://evilpush.apple.com/x":                               false,
		"https://127.0.0.1/x":                                        false,
		"http://127.0.0.1:7700/api/members":                          false,
		"https://100.64.0.1/x":                                       false,
		"https://user:pw@fcm.googleapis.com/fcm/send/abc":            false,
		"https://storage.googleapis.com/bucket/x":                    false,
		"https://mac.tail1.ts.net/api/threads/t1/destroy":            false,
		"https://autopush.prod.mozaws.net.push.services.mozilla.com": true,
	} {
		if got := pushEndpointOK(ep); got != want {
			t.Errorf("%s: %v, want %v", ep, got, want)
		}
	}
}
