package spend

import (
	"net/http"
	"testing"
	"time"
)

func TestQuotaHeaders(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	h := http.Header{}
	// Anthropic, API key.
	h.Set("anthropic-ratelimit-requests-limit", "4000")
	h.Set("anthropic-ratelimit-requests-remaining", "3999")
	h.Set("anthropic-ratelimit-requests-reset", "2026-12-02T10:00:06Z")
	h.Set("anthropic-ratelimit-input-tokens-limit", "2000000")
	h.Set("anthropic-ratelimit-input-tokens-remaining", "1500000")
	h.Set("anthropic-ratelimit-input-tokens-reset", "2026-12-02T10:00:01Z")
	q := Quota(h, now)
	if len(q) != 2 || q[0].Name != "input-tokens" || q[0].UsedPct != 25 || q[1].Name != "requests" || q[1].Remaining != 3999 || q[1].Reset != "2026-12-02T10:00:06Z" {
		t.Fatalf("anthropic: %+v", q)
	}
	// Claude subscription: unified windows, utilization a share, reset unix seconds.
	h = http.Header{}
	h.Set("anthropic-ratelimit-unified-status", "allowed")
	h.Set("anthropic-ratelimit-unified-5h-utilization", "0.42")
	h.Set("anthropic-ratelimit-unified-5h-reset", "1795950000")
	h.Set("anthropic-ratelimit-unified-7d-utilization", "0.1")
	h.Set("anthropic-ratelimit-unified-7d-status", "allowed")
	q = Quota(h, now)
	if len(q) != 3 || q[0].Name != "5h" || q[0].UsedPct != 42 || q[0].Reset != time.Unix(1795950000, 0).UTC().Format(time.RFC3339) ||
		q[1].Name != "7d" || q[1].UsedPct != 10 || q[2].Name != "plan" || q[2].Status != "allowed" {
		t.Fatalf("subscription: %+v", q)
	}
	// OpenAI: durations.
	h = http.Header{}
	h.Set("x-ratelimit-limit-tokens", "30000000")
	h.Set("x-ratelimit-remaining-tokens", "29000000")
	h.Set("x-ratelimit-reset-tokens", "6m0s")
	q = Quota(h, now)
	if len(q) != 1 || q[0].Name != "tokens" || q[0].Reset != "2026-12-02T10:06:00Z" || q[0].UsedPct != 3.3 {
		t.Fatalf("openai: %+v", q)
	}
	// ChatGPT backend (Codex): percent and window minutes.
	h = http.Header{}
	h.Set("x-codex-primary-used-percent", "17.5")
	h.Set("x-codex-primary-window-minutes", "300")
	h.Set("x-codex-primary-reset-after-seconds", "3600")
	h.Set("x-codex-secondary-used-percent", "3")
	h.Set("x-codex-secondary-window-minutes", "10080")
	q = Quota(h, now)
	if len(q) != 2 || q[0].Name != "5h" || q[0].UsedPct != 17.5 || q[0].Reset != "2026-12-02T11:00:00Z" || q[1].Name != "7d" || q[1].UsedPct != 3 {
		t.Fatalf("codex: %+v", q)
	}
	if q := Quota(http.Header{"Content-Type": {"application/json"}}, now); q != nil {
		t.Fatalf("no quota headers: %+v", q)
	}
}
