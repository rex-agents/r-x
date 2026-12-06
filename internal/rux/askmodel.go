package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
)

// The authority's own model calls (a day's recap, days.go) go to Claude with the authority's
// model access.

// authorityModel is the model the authority asks: fast, and good enough for a recap.
const authorityModel = "claude-haiku-5-5"

// authorityMaxTokens leaves room for a long answer.
const authorityMaxTokens = 8000

// askAnthropic sends one message to Claude with the authority's own model access: the same vault
// source the model proxy uses for threads, so no key ever leaves the authority.
func (s *server) askAnthropic(ctx context.Context, system, user string) (reply, model string, err error) {
	vault := s.vaultFor(&threadMeta{})
	s.mu.Lock()
	src := s.vaults[vault]
	s.mu.Unlock()
	if src == nil {
		return "", "", fmt.Errorf("vault source %q isn't available on this authority", vault)
	}
	cred, err := src.Credential(ctx, "authority", "anthropic", "")
	if err != nil {
		return "", "", err
	}
	model = cmpOr(os.Getenv("RUX_AUTHORITY_MODEL"), authorityModel)
	sys := []map[string]string{{"type": "text", "text": system}}
	if cred.Kind == "oauth" { // a Claude Code subscription token must say whom it speaks for
		sys = append([]map[string]string{{"type": "text", "text": "You are Claude Code, Anthropic's official CLI for Claude."}}, sys...)
	}
	// No thinking: thinking blocks (on by default for the newer models) share max_tokens with the
	// answer, which can leave no text at all.
	body, _ := json.Marshal(map[string]any{"model": model, "max_tokens": authorityMaxTokens, "system": sys,
		"thinking": map[string]string{"type": "disabled"},
		"messages": []map[string]string{{"role": "user", "content": user}}})
	req, err := http.NewRequestWithContext(ctx, "POST", cmpOr(os.Getenv("RUX_ANTHROPIC_URL"), anthropicHost)+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	injectCredential(req.Header, "x-api-key", cred)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error struct{ Type, Message string }
		}
		json.Unmarshal(data, &e)
		log.Printf("authority model: %s answered %s: %s", model, resp.Status, truncate(string(data), 300))
		return "", "", fmt.Errorf("the model %s answered %s%s", model, resp.Status, cmpOr(": "+e.Error.Message, ""))
	}
	var out struct {
		Content    []struct{ Type, Text string }
		StopReason string `json:"stop_reason"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", "", err
	}
	var b strings.Builder
	var kinds []string
	for _, c := range out.Content {
		kinds = append(kinds, c.Type)
		if c.Type == "text" {
			b.WriteString(c.Text)
		}
	}
	reply = b.String()
	if reply == "" || out.StopReason == "max_tokens" || out.StopReason == "refusal" {
		log.Printf("authority model: %s stop_reason=%q blocks=%v reply=%q", model, out.StopReason, kinds, truncate(reply, 300))
	}
	switch {
	case out.StopReason == "refusal":
		return "", "", fmt.Errorf("the model %s declined to answer", model)
	case out.StopReason == "max_tokens":
		return "", "", fmt.Errorf("the model %s stopped at max_tokens before finishing", model)
	case strings.TrimSpace(reply) == "":
		return "", "", fmt.Errorf("the model %s sent no text (stop_reason %q, blocks %v)", model, out.StopReason, kinds)
	}
	return reply, model, nil
}

// truncate shortens s for a log line.
func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
