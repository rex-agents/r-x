package rux

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

func TestSpendByAccount(t *testing.T) {
	threads := []authapi.ThreadSummary{
		{ID: "a", Provider: "anthropic", Account: "work", Cost: 20, CostWeek: 12.4, CostToday: 2},
		{ID: "b", Provider: "anthropic", Account: "work", Cost: 1, CostWeek: 0.5},
		{ID: "c", Provider: "anthropic", Cost: 9, CostWeek: 3.1, CostToday: 3.1},
		{ID: "d", Provider: "openai", Account: "client-x", Model: "codex/gpt-5"},             // Codex: no cost
		{ID: "e", Provider: "gemini", Account: "work", Engine: "harness", Model: "gemini/x"}, // harness: 0
		{ID: "f", Provider: "anthropic", Account: "work", Engine: "harness", Model: "anthropic/claude-opus-5-5"},
	}
	got := spendByAccount(threads)
	var lines []string
	for _, a := range got {
		lines = append(lines, fmt.Sprintf("%s %.2f/%.2f/%.2f %d/%d", a.Label, a.Today, a.Week, a.Total, a.Threads, a.Untracked))
	}
	want := []string{
		"claude · work 2.00/12.90/21.00 3/1",
		"claude · default 3.10/3.10/9.00 1/0",
		"gemini · work 0.00/0.00/0.00 1/1",
		"openai · client-x 0.00/0.00/0.00 1/1", // the account table names the provider; its threads say codex
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if spendText(0, got[2]) != "not tracked" || spendText(12.9, got[0]) != "$12.90*" || spendText(3.1, got[1]) != "$3.10" {
		t.Errorf("cells: %q %q %q", spendText(0, got[2]), spendText(12.9, got[0]), spendText(3.1, got[1]))
	}
}

// With the proxy metering them, Codex and harness threads have a cost too, and each account says
// whether its estimate is billed (API key) or covered by a plan, with its quota.
func TestSpendCardMetered(t *testing.T) {
	s := &server{}
	threads := []authapi.ThreadSummary{
		{ID: "a", Title: "claude sub", Provider: "anthropic", Account: "work", Cost: 4, CostWeek: 4, CostToday: 1, Tokens: 900000,
			Usage: &authapi.Usage{Plan: authapi.PlanSubscription, USD: 4, Quota: []authapi.Quota{{Name: "5h", UsedPct: 42}}}, Updated: "2026-12-02T10:00:00Z"},
		{ID: "d", Title: "codex job", Provider: "openai", Account: "client-x", Model: "codex/gpt-5.1-codex", Cost: 2.5, CostWeek: 2.5, Tokens: 300000,
			Usage: &authapi.Usage{Plan: authapi.PlanChatGPT, USD: 2.5}},
		{ID: "e", Title: "gemini job", Provider: "gemini", Account: "work", Engine: "harness", Model: "gemini/gemini-2.5-pro", Cost: 0.75, CostWeek: 0.75, Tokens: 100000,
			Usage: &authapi.Usage{Plan: authapi.PlanAPI, USD: 0.75}},
	}
	got := spendByAccount(threads)
	for _, a := range got {
		if a.Untracked != 0 {
			t.Errorf("%s: %d untracked", a.Label, a.Untracked)
		}
	}
	if got[0].Label != "claude · work" || got[0].billing() != "est. · covered by plan" || quotaText(got[0].Quota) != "5h 42%" ||
		got[1].billing() != "est. · covered by plan (ChatGPT)" || got[2].billing() != "est. · billed (API key)" {
		t.Fatalf("accounts: %+v", got)
	}
	b, _ := json.Marshal(s.accountsCard(threads, nil))
	for _, want := range []string{"$2.50", "$0.75", "300k", "covered by plan (ChatGPT)", "billed (API key)", "5h 42%", `"quota"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("card lacks %q: %s", want, b)
		}
	}
	if strings.Contains(string(b), `":"not tracked"`) {
		t.Errorf("a metered thread shows as not tracked: %s", b)
	}
}

func TestAccountsCardOptIn(t *testing.T) {
	s := &server{}
	plain := []authapi.ThreadSummary{{ID: "a", Provider: "anthropic", Cost: 3, CostWeek: 3}}
	if s.accountsCard(plain, map[string][]string{}) != nil {
		t.Error("no named account: no card")
	}
	if s.accountsCard(plain, map[string][]string{"anthropic": {"work"}}) == nil {
		t.Error("a named account in rix shows the card")
	}
	// A thread pinned to one shows it too (a pack member whose vault is the leader's).
	pinned := append(plain, authapi.ThreadSummary{ID: "b", Title: "fix login", Provider: "anthropic", Account: "work", CostWeek: 1.5, Authority: "mac"},
		authapi.ThreadSummary{ID: "c", Title: "codex job", Provider: "openai", Account: "client-x", Model: "codex", Authority: "nuc"})
	card := s.accountsCard(pinned, nil)
	b, _ := json.Marshal(card)
	for _, want := range []string{"Spend by account", "claude · work", "claude · default", "$1.50", "not tracked", "fix login", "codex · client-x", "Estimated at list prices"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("card lacks %q: %s", want, b)
		}
	}
}

// A thread's summary carries its cost today and over the last 7 days, from its result events'
// times, alongside its provider and account.
func TestThreadCostWindows(t *testing.T) {
	s, _, _ := testServer(t)
	th, err := openThread(filepath.Join(s.dataDir, "threads", "tw"), &threadMeta{ID: "tw", Token: "x", Status: "idle", Accounts: map[string]string{"anthropic": "work"}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, c := range []struct {
		at   time.Time
		cost float64
	}{{now, 1.25}, {now.AddDate(0, 0, -3), 2}, {now.AddDate(0, 0, -10), 4}} {
		line, _ := json.Marshal(storedEvent{TS: c.at.UnixMilli(), Src: "runner", Ev: json.RawMessage(fmt.Sprintf(`{"type":"result","total_cost_usd":%g}`, c.cost))})
		th.mu.Lock()
		th.addCost(line)
		th.mu.Unlock()
	}
	sum := s.summaryOf(th)
	if sum.Cost != 7.25 || sum.CostToday != 1.25 || sum.CostWeek != 3.25 || sum.Provider != "anthropic" || sum.Account != "work" {
		t.Errorf("summary %+v", sum)
	}
}
