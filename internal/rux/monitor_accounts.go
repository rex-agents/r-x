package rux

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// The monitor's spend by model account: pack-wide, from every authority's thread summaries
// (each thread's provider, pinned account, and cost today and over the last 7 days, which the
// authority running it counts in its own local days). Shown only once named accounts exist.
//
// Cost is the model proxy's estimate (metering.go): every request any engine makes through the
// proxy, priced from the price table. An API key's estimate is what's billed (at list prices); a
// Claude subscription's or a ChatGPT sign-in's is covered by the plan. A thread the proxy never
// saw (no model proxy) counts what its engine reported: Claude Code's own estimate, or nothing
// for Codex and the harness, which show as "not tracked".

// acctSpend is one provider and account's spend.
type acctSpend struct {
	Provider, Account  string // Account "" is the default
	Label              string // "claude · work", "gemini · default"
	Today, Week, Total float64
	Tokens             int64
	Threads            int             // threads pinned to it
	Untracked          int             // of those, ones with no cost at all (no proxy, and an engine that reports none)
	Plans              map[string]int  // threads by plan (authapi.Plan*), metered ones
	Quota              []authapi.Quota // the latest windows a thread on it saw
}

// costTracked reports whether a thread's cost is known: the proxy metered it, or (no proxy) its
// engine is Claude Code, which reports cost; the rux harness and Codex report none.
func costTracked(t authapi.ThreadSummary) bool {
	if t.Usage != nil {
		return true
	}
	return t.Engine != "harness" && !strings.HasPrefix(t.Model, codexEngine)
}

// agentLabel names what a thread's model runs on, as the app's headers do: claude, codex, or the
// harness provider.
func agentLabel(t authapi.ThreadSummary) string {
	switch {
	case strings.HasPrefix(t.Model, codexEngine):
		return "codex"
	case t.Engine == "harness":
		return cmpOr(t.Provider, "harness")
	case t.Provider == "anthropic" || t.Provider == "":
		return "claude"
	}
	return t.Provider
}

// spendByAccount sums threads' cost by provider and account, biggest week first, then by name.
func spendByAccount(threads []authapi.ThreadSummary) []acctSpend {
	by := map[string]*acctSpend{}
	quotaAt := map[string]string{}
	for _, t := range threads {
		provider := cmpOr(t.Provider, "anthropic")
		key := provider + "@" + t.Account
		a := by[key]
		if a == nil {
			a = &acctSpend{Provider: provider, Account: t.Account, Plans: map[string]int{}}
			by[key] = a
		}
		a.Threads++
		if t.Usage != nil {
			a.Plans[cmpOr(t.Usage.Plan, "unknown")]++
			if len(t.Usage.Quota) > 0 && t.Updated >= quotaAt[key] {
				a.Quota, quotaAt[key] = t.Usage.Quota, t.Updated
			}
		}
		if !costTracked(t) {
			a.Untracked++
			continue
		}
		a.Today += t.CostToday
		a.Week += t.CostWeek
		a.Total += t.Cost
		a.Tokens += t.Tokens
	}
	out := make([]acctSpend, 0, len(by))
	for _, a := range by {
		a.Label = accountName(a.Provider) + " · " + cmpOr(a.Account, "default")
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Week != out[j].Week {
			return out[i].Week > out[j].Week
		}
		return out[i].Label < out[j].Label
	})
	return out
}

// accountName is the provider's short name in the spend table: claude for anthropic.
func accountName(provider string) string {
	if provider == "anthropic" {
		return "claude"
	}
	return provider
}

func usd(v float64) string { return fmt.Sprintf("$%.2f", v) }

// spendText is a spend cell: dollars, "not tracked" when nothing in it reports cost, or dollars
// with a note when some of its threads don't.
func spendText(v float64, a acctSpend) string {
	switch {
	case a.Untracked == a.Threads:
		return "not tracked"
	case a.Untracked > 0:
		return usd(v) + "*"
	}
	return usd(v)
}

// billing says what an account's dollars are: "est. · billed" for API keys, "est. · covered by
// plan" for a subscription or ChatGPT sign-in, "est." when it's mixed or unknown.
func (a acctSpend) billing() string {
	var api, plan int
	for p, n := range a.Plans {
		switch {
		case p == authapi.PlanAPI:
			api += n
		case covered(p):
			plan += n
		}
	}
	switch {
	case api > 0 && plan == 0:
		return "est. · billed (API key)"
	case plan > 0 && api == 0:
		if a.Plans[authapi.PlanChatGPT] > 0 {
			return "est. · covered by plan (ChatGPT)"
		}
		return "est. · covered by plan"
	case api > 0:
		return "est. · part billed, part covered by plan"
	}
	return "est."
}

// quotaText is an account's quota windows, short: "5h 42% · 7d 10%", or requests and tokens left.
func quotaText(q []authapi.Quota) string {
	var parts []string
	for _, w := range q {
		switch {
		case w.UsedPct > 0 || (w.Limit == 0 && w.Status != ""):
			parts = append(parts, fmt.Sprintf("%s %.0f%%", w.Name, w.UsedPct))
		case w.Limit > 0:
			parts = append(parts, fmt.Sprintf("%s %s/%s left", w.Name, tokText(w.Remaining), tokText(w.Limit)))
		}
	}
	return strings.Join(parts, " · ")
}

// accountsCard is the monitor's "Spend by account" card, or nil when no named account exists
// (none in this authority's rix, and no thread in the pack pinned to one).
func (s *server) accountsCard(threads []authapi.ThreadSummary, named map[string][]string) any {
	anyNamed := len(named) > 0
	for _, t := range threads {
		if t.Account != "" {
			anyNamed = true
		}
	}
	if !anyNamed {
		return nil
	}
	spend := spendByAccount(threads)
	var tiles, rows []any
	partial, quota := false, false
	for _, a := range spend {
		if a.Untracked > 0 && a.Untracked < a.Threads {
			partial = true
		}
		sub := fmt.Sprintf("today %s · %d thread%s", spendText(a.Today, a), a.Threads, map[bool]string{true: "", false: "s"}[a.Threads == 1])
		if a.Untracked < a.Threads {
			sub += " · " + a.billing()
		}
		value := spendText(a.Week, a)
		tone := ""
		if a.Untracked == a.Threads {
			tone = "muted"
		}
		if len(tiles) < 6 {
			tiles = append(tiles, el("Stat", P{"label": a.Label, "value": value, "sub": sub, "tone": tone}))
		}
		dash := func(v float64) string { // narrow columns: "not tracked" once, in the 7 days column
			if a.Untracked == a.Threads {
				return "–"
			}
			return spendText(v, a)
		}
		tok := "–"
		if a.Tokens > 0 {
			tok = tokText(a.Tokens)
		}
		q := quotaText(a.Quota)
		quota = quota || q != ""
		rows = append(rows, P{"account": a.Label, "today": dash(a.Today), "week": spendText(a.Week, a), "total": dash(a.Total),
			"tokens": tok, "billing": map[bool]string{true: "–", false: a.billing()}[a.Untracked == a.Threads], "quota": cmpOr(q, "–"), "threads": fmt.Sprint(a.Threads)})
	}
	// Each thread's cost beside its account: the week's biggest first.
	list := append([]authapi.ThreadSummary(nil), threads...)
	sort.Slice(list, func(i, j int) bool {
		if list[i].CostWeek != list[j].CostWeek {
			return list[i].CostWeek > list[j].CostWeek
		}
		return list[i].ID < list[j].ID
	})
	var trows []any
	for _, t := range list {
		if len(trows) >= 8 {
			break
		}
		if costTracked(t) && t.CostWeek == 0 {
			continue
		}
		if !costTracked(t) && t.Account == "" {
			continue // the default's untracked threads say nothing the account table doesn't
		}
		week := usd(t.CostWeek)
		if !costTracked(t) {
			week = "not tracked"
		}
		trows = append(trows, P{"thread": clipText(cmpOr(t.Title, t.ID), 48), "account": agentLabel(t) + " · " + cmpOr(t.Account, "default"),
			"week": week, "authority": t.Authority})
	}
	note := "Estimated at list prices from the tokens the model proxy metered, for every engine. With an API key that's the bill; " +
		"on a Claude subscription or ChatGPT sign-in the plan covers it, and the estimate is what the same use would cost on the API. " +
		"Threads the proxy never saw show their engine's own report: Claude Code's, or not tracked."
	if partial {
		note += " * some of the account's threads aren't tracked."
	}
	cols := []any{"account", P{"key": "today", "label": "today", "align": "right"}, P{"key": "week", "label": "7 days", "align": "right"},
		P{"key": "total", "label": "all time", "align": "right"}, P{"key": "tokens", "label": "tokens", "align": "right"}, "billing"}
	if quota {
		cols = append(cols, "quota")
	}
	cols = append(cols, P{"key": "threads", "label": "threads", "align": "right"})
	kids := []any{
		el("Grid", P{"columns": min(len(tiles), 4), "minWidth": 150}, tiles...),
		el("Table", P{"columns": cols, "rows": rows}),
	}
	if len(trows) > 0 {
		kids = append(kids, el("Table", P{"columns": []any{"thread", "account", P{"key": "week", "label": "7 days", "align": "right"}, "authority"}, "rows": trows}))
	}
	kids = append(kids, el("Text", P{"text": note, "tone": "faint"}))
	return el("Card", P{"title": "Spend by account", "subtitle": "every thread in the pack, by the model account it's pinned to · estimated · 7 days include today"},
		el("Stack", P{"gap": 3}, kids...))
}

// monAccounts is this authority's named accounts by provider, asked of rix at most once a minute.
func (s *server) monAccounts(now time.Time) map[string][]string {
	s.mon.mu.Lock()
	if now.Sub(s.mon.accountsAt) < time.Minute && s.mon.accounts != nil {
		a := s.mon.accounts
		s.mon.mu.Unlock()
		return a
	}
	s.mon.mu.Unlock()
	a := namedAccounts()
	s.mon.mu.Lock()
	s.mon.accounts, s.mon.accountsAt = a, now
	s.mon.mu.Unlock()
	return a
}
