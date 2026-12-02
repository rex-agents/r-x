package rix

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeJWT is an unsigned JWT with these claims: enough for the expiry and account readers.
func fakeJWT(claims map[string]any) string {
	b, _ := json.Marshal(claims)
	return "eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
}

func writeAuth(t *testing.T, v map[string]any) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "auth.json")
	b, _ := json.Marshal(v)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// tokenServer is a fake auth.openai.com/oauth/token: it hands out at-N/rt-N and spends each
// refresh token once, as the real one does.
func tokenServer(t *testing.T, now func() time.Time) (*atomic.Int32, *[]map[string]string) {
	t.Helper()
	var n atomic.Int32
	var bodies []map[string]string
	used := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "bad request", 400)
			return
		}
		bodies = append(bodies, body)
		if used[body["refresh_token"]] {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"code":"refresh_token_reused","message":"already used"}}`))
			return
		}
		used[body["refresh_token"]] = true
		i := n.Add(1)
		json.NewEncoder(w).Encode(map[string]string{
			"access_token":  fakeJWT(map[string]any{"exp": now().Add(10 * 24 * time.Hour).Unix(), "n": i}),
			"refresh_token": "rt-new-" + string(rune('0'+i)),
			"id_token":      fakeJWT(map[string]any{"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "acct-1"}}),
		})
	}))
	t.Cleanup(srv.Close)
	oldURL, oldNow := CodexRefreshURL, codexNow
	CodexRefreshURL, codexNow = srv.URL, now
	t.Cleanup(func() { CodexRefreshURL, codexNow = oldURL, oldNow })
	return &n, &bodies
}

func TestCodexLoginFreshTokenIsUsedAsIs(t *testing.T) {
	now := time.Now()
	n, _ := tokenServer(t, func() time.Time { return now })
	access := fakeJWT(map[string]any{"exp": now.Add(5 * 24 * time.Hour).Unix()})
	path := writeAuth(t, map[string]any{"auth_mode": "chatgpt", "OPENAI_API_KEY": nil,
		"tokens": map[string]any{"access_token": access, "refresh_token": "rt-0", "account_id": "acct-9", "id_token": "x"}})
	tok, err := CodexLoginToken(context.Background(), path)
	if err != nil || tok.Access != access || tok.AccountID != "acct-9" || tok.APIKey != "" {
		t.Fatalf("token %+v, %v", tok, err)
	}
	if tok.Expires.Unix() != now.Add(5*24*time.Hour).Unix() {
		t.Errorf("expires %v", tok.Expires)
	}
	if n.Load() != 0 {
		t.Error("a fresh token was refreshed")
	}
}

func TestCodexLoginRefreshesAndWritesBack(t *testing.T) {
	now := time.Now()
	_, bodies := tokenServer(t, func() time.Time { return now })
	old := fakeJWT(map[string]any{"exp": now.Add(10 * time.Minute).Unix()}) // inside the margin
	path := writeAuth(t, map[string]any{"auth_mode": "chatgpt", "OPENAI_API_KEY": nil, "last_refresh": "2026-11-01T00:00:00Z",
		"tokens":         map[string]any{"access_token": old, "refresh_token": "rt-0", "id_token": "x", "login_owner_id": "keep-me"},
		"agent_identity": map[string]any{"keep": true}})
	tok, err := CodexLoginToken(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if tok.Access == old || tok.AccountID != "acct-1" || !tok.Expires.After(now.Add(9*24*time.Hour)) {
		t.Errorf("refreshed token %+v", tok)
	}
	if len(*bodies) != 1 {
		t.Fatalf("%d refreshes", len(*bodies))
	}
	b := (*bodies)[0]
	if b["grant_type"] != "refresh_token" || b["refresh_token"] != "rt-0" || b["client_id"] != "app_EMoamEEZ73f0CkXaXp7hrann" {
		t.Errorf("refresh request %v", b)
	}
	// The file has the new tokens, a new last_refresh, everything else as it was, and stays 0600.
	f, err := readCodexAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	if f.str("access_token") != tok.Access || f.str("refresh_token") != "rt-new-1" || f.str("login_owner_id") != "keep-me" {
		t.Errorf("tokens on disk %v", f.tokens)
	}
	if !strings.Contains(string(f.raw["agent_identity"]), "keep") || string(f.raw["auth_mode"]) != `"chatgpt"` {
		t.Errorf("other fields lost: %v", f.raw)
	}
	var last time.Time
	json.Unmarshal(f.raw["last_refresh"], &last)
	if last.Unix() != now.Unix() {
		t.Errorf("last_refresh %v", last)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
	// The next call uses the saved token.
	if again, err := CodexLoginToken(context.Background(), path); err != nil || again.Access != tok.Access || len(*bodies) != 1 {
		t.Errorf("second read %+v %v, %d refreshes", again, err, len(*bodies))
	}
}

// Another process (a local codex) refreshed first and spent the refresh token: the authority's
// refresh is refused, and it uses what the other one saved.
func TestCodexLoginLosesTheRaceGracefully(t *testing.T) {
	now := time.Now()
	n, _ := tokenServer(t, func() time.Time { return now })
	expired := fakeJWT(map[string]any{"exp": now.Add(-time.Minute).Unix()})
	path := writeAuth(t, map[string]any{"tokens": map[string]any{"access_token": expired, "refresh_token": "rt-0", "account_id": "a"}})
	// The other process has spent rt-0 already...
	if _, err := refreshCodex(context.Background(), "rt-0"); err != nil {
		t.Fatal(err)
	}
	// ...and its save lands after the authority read the file, while its refresh is in flight.
	winner := fakeJWT(map[string]any{"exp": now.Add(24 * time.Hour).Unix()})
	f, _ := readCodexAuth(path)
	srvURL := CodexRefreshURL
	swap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.tokens["access_token"], f.tokens["refresh_token"] = winner, "rt-winner"
		b, _ := json.Marshal(f.tokens)
		f.raw["tokens"] = b
		data, _ := json.Marshal(f.raw)
		os.WriteFile(path, data, 0o600)
		resp, err := http.Post(srvURL, "application/json", r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		var v any
		json.NewDecoder(resp.Body).Decode(&v)
		json.NewEncoder(w).Encode(v)
	}))
	defer swap.Close()
	CodexRefreshURL = swap.URL
	tok, err := CodexLoginToken(context.Background(), path)
	if err != nil || tok.Access != winner {
		t.Fatalf("token %+v, %v; want the winner's", tok, err)
	}
	if n.Load() != 1 {
		t.Errorf("%d successful refreshes, want only the winner's", n.Load())
	}
}

func TestCodexLoginExpiredAndUnrefreshable(t *testing.T) {
	now := time.Now()
	tokenServer(t, func() time.Time { return now })
	expired := fakeJWT(map[string]any{"exp": now.Add(-time.Minute).Unix()})
	path := writeAuth(t, map[string]any{"tokens": map[string]any{"access_token": expired, "refresh_token": "rt-0", "account_id": "a"}})
	if _, err := refreshCodex(context.Background(), "rt-0"); err != nil { // spent elsewhere, file not updated
		t.Fatal(err)
	}
	_, err := CodexLoginToken(context.Background(), path)
	if err == nil || !strings.Contains(err.Error(), "refresh_token_reused") || !strings.Contains(err.Error(), "codex login") {
		t.Errorf("error %v", err)
	}
}

func TestCodexLoginAPIKeyAndEmpty(t *testing.T) {
	path := writeAuth(t, map[string]any{"auth_mode": "apikey", "OPENAI_API_KEY": "sk-FILE", "tokens": nil})
	if tok, err := CodexLoginToken(context.Background(), path); err != nil || tok.APIKey != "sk-FILE" || tok.Access != "" {
		t.Errorf("api key file: %+v %v", tok, err)
	}
	path = writeAuth(t, map[string]any{"OPENAI_API_KEY": nil})
	if _, err := CodexLoginToken(context.Background(), path); err == nil || !strings.Contains(err.Error(), "rix auth codex") {
		t.Errorf("empty file: %v", err)
	}
}

// With no exp in the access token, codex's 8-day rule decides.
func TestCodexLoginOpaqueTokenRefreshesAfterEightDays(t *testing.T) {
	now := time.Now()
	n, _ := tokenServer(t, func() time.Time { return now })
	path := writeAuth(t, map[string]any{"last_refresh": now.Add(-24 * time.Hour).Format(time.RFC3339),
		"tokens": map[string]any{"access_token": "opaque", "refresh_token": "rt-0", "account_id": "a"}})
	if tok, err := CodexLoginToken(context.Background(), path); err != nil || tok.Access != "opaque" || n.Load() != 0 {
		t.Errorf("a day old: %+v %v, %d refreshes", tok, err, n.Load())
	}
	now = now.Add(8 * 24 * time.Hour)
	if tok, err := CodexLoginToken(context.Background(), path); err != nil || tok.Access == "opaque" || n.Load() != 1 {
		t.Errorf("nine days old: %+v %v, %d refreshes", tok, err, n.Load())
	}
}
