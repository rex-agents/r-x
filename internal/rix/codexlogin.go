package rix

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/sys"
)

// A Codex login file (~/.codex/auth.json, which rix auth codex records as auth_file) holds a
// ChatGPT sign-in: an OAuth access token, a refresh token and the ChatGPT account ID. The
// authority's model proxy uses it to send a Codex thread's requests to the ChatGPT backend, so
// guests never see it. CodexLoginToken reads it and, when the access token is near its end,
// refreshes it and writes the new tokens back, as codex does.
//
// What codex does, as of codex-cli 0.172 (github.com/openai/codex, codex-rs/login/src/auth/
// manager.rs and storage_commit.rs): it POSTs JSON {client_id, grant_type: "refresh_token",
// refresh_token} to https://auth.openai.com/oauth/token when the access token's exp is within
// 5 minutes (or, with no exp, last_refresh is 8 days old), and saves the answer under an flock
// on auth.json.lock beside the file, through a temporary file, only if the tokens on disk are
// still the ones it refreshed. Refresh tokens are single-use: of two processes that refresh with
// the same one, the second is refused (refresh_token_reused). This follows the same protocol, so
// a codex on the same machine using the same file sees the authority's refreshes and the other
// way round; the race codex has with itself (two refreshes at once) remains, and when the
// authority loses it, it rereads the file and uses what the winner saved.

// CodexToken is what a Codex login file gives the model proxy: a ChatGPT access token and its
// account, or an API key when the file holds one (codex login --with-api-key).
type CodexToken struct {
	APIKey    string
	Access    string
	AccountID string
	Expires   time.Time // the access token's exp; zero if unknown
}

// CodexRefreshURL and CodexClientID are codex's OAuth token endpoint and client.
var (
	CodexRefreshURL = "https://auth.openai.com/oauth/token"
	CodexClientID   = "app_EMoamEEZ73f0CkXaXp7hrann"
	codexHTTP       = &http.Client{Timeout: 45 * time.Second}
	codexNow        = time.Now
	codexMu         sync.Map // path -> *sync.Mutex: one refresh per file in this process
)

// codexRefreshMargin is how long before its exp a token is refreshed. It's more than codex's 5
// minutes because the proxy and a pack's vault caches hold a token for up to 10 minutes each.
const codexRefreshMargin = time.Hour

type codexAuthFile struct {
	raw    map[string]json.RawMessage // every field, kept as is when writing back
	tokens map[string]any
	apiKey string
}

func readCodexAuth(path string) (*codexAuthFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f := &codexAuthFile{}
	if err := json.Unmarshal(data, &f.raw); err != nil {
		return nil, fmt.Errorf("%s isn't a Codex login file: %v", path, err)
	}
	if v, ok := f.raw["OPENAI_API_KEY"]; ok {
		_ = json.Unmarshal(v, &f.apiKey)
	}
	if v, ok := f.raw["tokens"]; ok {
		_ = json.Unmarshal(v, &f.tokens)
	}
	return f, nil
}

func (f *codexAuthFile) str(key string) string {
	s, _ := f.tokens[key].(string)
	return s
}

// CodexLoginToken returns the login in the Codex login file at path, refreshed if its access
// token is near its end.
func CodexLoginToken(ctx context.Context, path string) (CodexToken, error) {
	m, _ := codexMu.LoadOrStore(path, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	f, err := readCodexAuth(path)
	if err != nil {
		return CodexToken{}, err
	}
	if f.str("access_token") == "" {
		if f.apiKey != "" {
			return CodexToken{APIKey: f.apiKey}, nil
		}
		return CodexToken{}, fmt.Errorf("%s has no ChatGPT sign-in. Sign in with: codex login, then run: rix auth codex", path)
	}
	tok := f.token()
	if !tok.Expires.IsZero() && codexNow().Add(codexRefreshMargin).Before(tok.Expires) {
		return tok, nil
	}
	if tok.Expires.IsZero() && !f.refreshDue() {
		return tok, nil
	}
	if f.str("refresh_token") == "" {
		return tok, nil // nothing to refresh with: let the backend judge the token
	}
	got, err := refreshCodex(ctx, f.str("refresh_token"))
	if err != nil {
		// Another process (a local codex) may have refreshed first, which spends the refresh
		// token this one had: use what it saved.
		if again, rerr := readCodexAuth(path); rerr == nil && again.str("refresh_token") != f.str("refresh_token") && again.str("access_token") != "" {
			return again.token(), nil
		}
		if !tok.Expires.IsZero() && codexNow().Before(tok.Expires) {
			return tok, nil // still good for a while; try again next time
		}
		return CodexToken{}, fmt.Errorf("the ChatGPT sign-in in %s has expired and couldn't be refreshed (%v). Sign in again with: codex login, then run: rix auth codex", path, err)
	}
	if err := saveCodexRefresh(path, f.str("refresh_token"), got); err != nil {
		return CodexToken{}, err
	}
	for k, v := range got {
		f.tokens[k] = v
	}
	return f.token(), nil
}

func (f *codexAuthFile) token() CodexToken {
	t := CodexToken{Access: f.str("access_token"), AccountID: f.str("account_id")}
	claims := jwtClaims(t.Access)
	if exp, ok := claims["exp"].(float64); ok {
		t.Expires = time.Unix(int64(exp), 0)
	}
	if t.AccountID == "" {
		t.AccountID = chatgptAccount(jwtClaims(f.str("id_token")))
		if t.AccountID == "" {
			t.AccountID = chatgptAccount(claims)
		}
	}
	return t
}

// refreshDue is codex's rule for a token with no exp: refresh once last_refresh is 8 days old.
func (f *codexAuthFile) refreshDue() bool {
	var last time.Time
	if v, ok := f.raw["last_refresh"]; ok {
		_ = json.Unmarshal(v, &last)
	}
	return last.IsZero() || codexNow().Sub(last) > 8*24*time.Hour
}

// chatgptAccount is the account ID in an OpenAI ID or access token's claims.
func chatgptAccount(claims map[string]any) string {
	auth, _ := claims["https://api.openai.com/auth"].(map[string]any)
	s, _ := auth["chatgpt_account_id"].(string)
	return s
}

// jwtClaims decodes a JWT's payload without checking it: the authority only reads the expiry
// and account of a token the issuer will check.
func jwtClaims(tok string) map[string]any {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil
	}
	var c map[string]any
	_ = json.Unmarshal(b, &c)
	return c
}

// refreshCodex trades a refresh token for new tokens: the fields of the answer that are set,
// among id_token, access_token and refresh_token.
func refreshCodex(ctx context.Context, refresh string) (map[string]string, error) {
	body, _ := json.Marshal(map[string]string{"client_id": CodexClientID, "grant_type": "refresh_token", "refresh_token": refresh})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, CodexRefreshURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := codexHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error any `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		msg := fmt.Sprint(e.Error)
		if m, ok := e.Error.(map[string]any); ok {
			msg = fmt.Sprint(cmpAny(m["code"], m["message"]))
		}
		if e.Error == nil {
			msg = strings.TrimSpace(string(data))
		}
		return nil, fmt.Errorf("the token endpoint answered %s: %s", resp.Status, msg)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		return nil, fmt.Errorf("the token endpoint's answer isn't JSON: %v", err)
	}
	out := map[string]string{}
	for _, k := range []string{"id_token", "access_token", "refresh_token"} {
		if s, _ := got[k].(string); s != "" {
			out[k] = s
		}
	}
	if out["access_token"] == "" {
		return nil, errors.New("the token endpoint's answer has no access_token")
	}
	return out, nil
}

func cmpAny(a, b any) any {
	if s, _ := a.(string); s != "" {
		return s
	}
	return b
}

// saveCodexRefresh writes refreshed tokens into the login file, as codex does: under the flock
// on PATH.lock, only if the file still holds the refresh token they came from, and through a
// temporary file. If another process saved a newer login meanwhile, the file is left alone.
func saveCodexRefresh(path, from string, got map[string]string) error {
	l, err := lockWithin(path+".lock", 10*time.Second)
	if err != nil {
		return fmt.Errorf("locking %s: %v", path, err)
	}
	defer l.Unlock()
	f, err := readCodexAuth(path)
	if err != nil {
		return err
	}
	if f.str("refresh_token") != from {
		return nil
	}
	for k, v := range got {
		f.tokens[k] = v
	}
	tokens, _ := json.Marshal(f.tokens)
	f.raw["tokens"] = tokens
	last, _ := json.Marshal(codexNow().UTC().Format(time.RFC3339Nano))
	f.raw["last_refresh"] = last
	data, err := sys.MarshalIndent(f.raw)
	if err != nil {
		return err
	}
	return sys.WriteAtomic(path, data, 0o600, false)
}

func lockWithin(path string, d time.Duration) (*sys.Lock, error) {
	deadline := time.Now().Add(d)
	for {
		l, err := sys.TryLock(path)
		if !errors.Is(err, sys.ErrBusy) || time.Now().After(deadline) {
			return l, err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// CodexLoginKind says what a Codex login file holds without refreshing it: "chatgpt" (a
// ChatGPT sign-in), "api_key", or "" (none, or no such file).
func CodexLoginKind(path string) string {
	f, err := readCodexAuth(path)
	switch {
	case err != nil:
		return ""
	case f.str("access_token") != "":
		return "chatgpt"
	case f.apiKey != "":
		return "api_key"
	}
	return ""
}
