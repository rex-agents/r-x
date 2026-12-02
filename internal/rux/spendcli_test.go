package rux

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

func TestSpendCLI(t *testing.T) {
	usd, tok, set, pos, err := parseSpendFlags([]string{"T1", "--usd", "$7.5", "--tokens=2M", "--task"}, "task", "json")
	if err != nil || *usd != 7.5 || *tok != 2_000_000 || !set["task"] || len(pos) != 1 || pos[0] != "T1" {
		t.Fatalf("flags: %v %v %v %v %v", usd, tok, set, pos, err)
	}
	if _, _, _, _, err := parseSpendFlags([]string{"--tokens", "lots"}); err == nil {
		t.Error("bad tokens accepted")
	}
	if n, _ := parseTokens("1.5m"); n != 1_500_000 {
		t.Errorf("1.5m = %d", n)
	}
	var b bytes.Buffer
	writeUsage(&b, "fix rounding", threadUsageResp{Thread: "A", Budget: &authapi.Budget{USD: 2.5},
		Usage: &authapi.Usage{Requests: 3, USD: 1.8, Plan: authapi.PlanSubscription, EngineUSD: 1.62, BudgetPct: 72, PriceTable: "2026-12-01",
			Tokens: authapi.Tokens{Input: 7000, Output: 21000, CacheRead: 1_200_000, CacheWrite: 107000},
			Models: []authapi.ModelUsage{{Provider: "anthropic", Model: "claude-opus-5-5", USD: 1.79, Priced: true, Requests: 2}},
			Quota:  []authapi.Quota{{Name: "5h", UsedPct: 42}}},
		Task: &authapi.TaskSpend{USD: 2.43, Tokens: 1_800_000, Limit: &authapi.Budget{USD: 10}, LimitFrom: "task", Pct: 24.3}})
	out := b.String()
	for _, want := range []string{"$1.80 est. · Claude subscription, covered by plan", "cache read 1.2M", "anthropic/claude-opus-5-5", "$1.62 by its own estimate",
		"quota    5h 42% used", "budget   $2.5 · 72% used", "task spend: $2.43 est. · 1.8M tokens · limit $10 (24%, set on the task)"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
}
