package rux

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func remoteMCPFixture(t *testing.T) (*server, *remoteMCP, *httptest.Server) {
	t.Helper()
	s, _, _ := testServer(t)
	s.projects = map[string]*project{"acme/shop": {ID: "acme/shop", Name: "shop"}}
	m := newRemoteMCP(s, s.dataDir)
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	m.addr = strings.TrimPrefix(srv.URL, "http://")
	funnels := 0
	m.funnel = func(public bool, _ []int, _ int) (int, string, error) {
		if !public {
			t.Fatal("remote MCP must go on Funnel, not just the tailnet")
		}
		funnels++
		return 8443, "https://mac.tail.ts.net:8443", nil
	}
	s.remoteMCP = m
	return s, m, srv
}

func mcpPost(t *testing.T, url, auth, origin, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var b strings.Builder
	buf := make([]byte, 1<<16)
	for {
		n, err := res.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return res.StatusCode, b.String()
}

const toolsList = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`

// A token reaches the MCP server by header or as a secret path; nothing else gets in.
func TestRemoteMCPTokens(t *testing.T) {
	_, m, srv := remoteMCPFixture(t)
	out, err := m.mint("claude-cloud", true, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.Token, mcpTokenPrefix) || out.URL != "https://mac.tail.ts.net:8443/mcp" || out.SecretURL != out.URL+"/"+out.Token || out.Scope != "lead" {
		t.Fatalf("minted: %+v", out)
	}
	if d := out.Expires.Sub(out.Created); d != mcpDefaultTTL {
		t.Fatalf("default ttl %v", d)
	}
	// The token itself is never stored.
	if b, _ := os.ReadFile(m.path); strings.Contains(string(b), out.Token) || !strings.Contains(string(b), hashMCPToken(out.Token)) {
		t.Fatalf("stored: %s", b)
	}
	if code, body := mcpPost(t, srv.URL+"/mcp", out.Token, "", toolsList); code != 200 || !strings.Contains(body, `"list_threads"`) || !strings.Contains(body, `"screen_look"`) {
		t.Fatalf("by header: %d %s", code, body)
	}
	if code, body := mcpPost(t, srv.URL+"/mcp/"+out.Token, "", "", toolsList); code != 200 || !strings.Contains(body, `"list_threads"`) {
		t.Fatalf("by secret path: %d %s", code, body)
	}
	for _, c := range []struct {
		url, auth, origin string
		want              int
	}{
		{srv.URL + "/mcp", "", "", 401},
		{srv.URL + "/mcp", "ruxmcp_nope", "", 401},
		{srv.URL + "/mcp", "not-a-token", "", 401},
		{srv.URL + "/mcp/" + out.Token, "", "https://evil.example", 403},
		{srv.URL + "/api/threads", out.Token, "", 404},
		{srv.URL + "/", out.Token, "", 404},
	} {
		if code, body := mcpPost(t, c.url, c.auth, c.origin, toolsList); code != c.want {
			t.Errorf("%s auth=%q origin=%q: %d %s, want %d", c.url, c.auth, c.origin, code, body, c.want)
		}
	}
	// GET has no stream: 405; DELETE (a client ending its session) is fine.
	res, _ := http.Get(srv.URL + "/mcp/" + out.Token)
	if res.StatusCode != 405 {
		t.Errorf("GET: %d", res.StatusCode)
	}
	if _, err := m.mint("claude-cloud", true, "", 0); err == nil {
		t.Error("a second token with the same name")
	}
	if _, err := m.mint("Bad Name", true, "", 0); err == nil {
		t.Error("a bad name")
	}
	if _, err := m.mint("long", true, "", 91*24*time.Hour); err == nil {
		t.Error("longer than 90 days")
	}
	// Revoked or expired: refused.
	if err := m.revoke("claude-cloud"); err != nil {
		t.Fatal(err)
	}
	if code, _ := mcpPost(t, srv.URL+"/mcp", out.Token, "", toolsList); code != 401 {
		t.Errorf("revoked: %d", code)
	}
	short, _ := m.mint("short", true, "", time.Hour)
	m.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if code, body := mcpPost(t, srv.URL+"/mcp", short.Token, "", toolsList); code != 401 || !strings.Contains(body, "expired") {
		t.Errorf("expired: %d %s", code, body)
	}
}

// A project token is that project's manager; every tool call is audited; calls are rate limited.
func TestRemoteMCPScopeAuditAndRate(t *testing.T) {
	_, m, srv := remoteMCPFixture(t)
	out, err := m.mint("codex-laptop", false, "shop", 7*24*time.Hour)
	if err != nil || out.Scope != "project" || out.Project != "acme/shop" || out.ProjectName != "shop" {
		t.Fatalf("project token: %+v %v", out, err)
	}
	if _, err := m.mint("x", false, "nope", 0); err == nil {
		t.Error("an unknown project")
	}
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_project","arguments":{}}}`
	if code, body := mcpPost(t, srv.URL+"/mcp", out.Token, "", call); code != 200 || !strings.Contains(body, "shop") {
		t.Fatalf("get_project as the shop's manager: %d %s", code, body)
	}
	b, _ := os.ReadFile(m.audit)
	var line map[string]any
	json.Unmarshal([]byte(strings.TrimSpace(string(b))), &line)
	if line["token"] != "codex-laptop" || line["tool"] != "get_project" || line["from"] == "" {
		t.Fatalf("audit: %s", b)
	}
	views, _, _ := m.list()
	if len(views) != 1 || views[0].Calls != 1 || views[0].LastUsed.IsZero() {
		t.Fatalf("usage: %+v", views)
	}
	// The bucket empties after mcpRatePerMinute calls in an instant.
	frozen := time.Now()
	m.now = func() time.Time { return frozen }
	got429 := false
	for i := 0; i < mcpRatePerMinute+5 && !got429; i++ {
		code, _ := mcpPost(t, srv.URL+"/mcp", out.Token, "", toolsList)
		got429 = code == 429
	}
	if !got429 {
		t.Error("no 429 past the rate limit")
	}
}

// Minting is local-only: through tailscale serve (or any proxy) it's refused.
func TestRemoteMCPMintIsLocalOnly(t *testing.T) {
	s, _, _ := remoteMCPFixture(t)
	mux := http.NewServeMux()
	s.routesRemoteMCP(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	post := func(hdr map[string]string) int {
		req, _ := http.NewRequest("POST", srv.URL+"/api/mcp/tokens", strings.NewReader(`{"name":"x"}`))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := post(map[string]string{"Tailscale-User-Login": "you@example.com"}); code != 403 {
		t.Errorf("through tailscale serve: %d", code)
	}
	if code := post(map[string]string{"X-Forwarded-For": "1.2.3.4"}); code != 403 {
		t.Errorf("through a proxy: %d", code)
	}
	if code := post(nil); code != 201 {
		t.Errorf("from this machine: %d", code)
	}
}

func TestParseTTL(t *testing.T) {
	for in, want := range map[string]time.Duration{"": 0, "7d": 7 * 24 * time.Hour, "12h": 12 * time.Hour, "90m": 90 * time.Minute} {
		if got, err := parseTTL(in); err != nil || got != want {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
	for _, bad := range []string{"0d", "x", "30s", "-1h"} {
		if _, err := parseTTL(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// A remote client is told how to use rux when it connects: the skill's guidance and its scope,
// without the setup sections. Threads keep the short line.
func TestRemoteMCPInstructions(t *testing.T) {
	s, m, srv := remoteMCPFixture(t)
	lead, _ := m.mint("chatgpt", true, "", 0)
	proj, _ := m.mint("shop-app", false, "shop", 0)
	init := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
	get := func(tok string) string {
		t.Helper()
		code, body := mcpPost(t, srv.URL+"/mcp/"+tok, "", "", init)
		var r struct {
			Result struct{ Instructions string } `json:"result"`
		}
		if code != 200 || json.Unmarshal([]byte(body), &r) != nil {
			t.Fatalf("initialize: %d %s", code, body)
		}
		return r.Result.Instructions
	}
	li := get(lead.Token)
	for _, want := range []string{"rux lead: it reaches every project", `"chatgpt"`, "list_threads", "screen_look", "Good habits", "Troubleshooting"} {
		if !strings.Contains(li, want) {
			t.Errorf("lead instructions lack %q", want)
		}
	}
	for _, not := range []string{"Get a token", "Connect your client", "name: rux-mcp", "claude mcp add"} {
		if strings.Contains(li, not) {
			t.Errorf("instructions keep the setup part %q", not)
		}
	}
	if pi := get(proj.Token); !strings.Contains(pi, "manager of the rux project shop") {
		t.Errorf("project instructions: %.200s", pi)
	}
	if got := s.mcpInstructions(&thread{meta: threadMeta{ID: "t1", Kind: "manager"}}); got != "Tools for managing the worker threads in this rux project." {
		t.Errorf("a thread's: %q", got)
	}
}
