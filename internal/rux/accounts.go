package rux

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rix"
)

// Named model accounts (docs/rix/accounts.md). The default account is the credentials rix has
// always kept; a project may choose a named one per proxy provider ({"anthropic": "work"}), and
// each thread pins its project's choice when it's made (threadMeta.Accounts), so the model proxy
// asks its vault for that account's credential. Nothing about accounts shows until rix has a
// named one.

// copyAccounts copies an accounts map, dropping default entries; nil when nothing's left.
func copyAccounts(m map[string]string) map[string]string {
	var out map[string]string
	for p, a := range m {
		if a == "" || a == rix.DefaultAccount {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[p] = a
	}
	return out
}

// legacyProvider reports whether a provider is the built-in anthropic or openai at its own host,
// whose credential is the vault's Credential (API key, subscription token, rix auth) rather than
// one named secret.
func legacyProvider(name string, pc providerConf) bool {
	b, builtin := builtinProviders[name]
	return builtin && (name == "anthropic" || name == "openai") && pc.Kind == b.Kind &&
		normBase(pc.Kind, pc.BaseURL) == normBase(b.Kind, b.BaseURL) && pc.Key == b.Key
}

// accountsByProvider maps each proxy provider to the named accounts this authority's rix has for
// it, sorted. Providers with none are left out, so an empty map means accounts stay hidden.
func accountsByProvider(cfg harnessConfig, list []rixAccount) map[string][]string {
	out := map[string][]string{}
	for _, name := range cfg.providerNames() {
		pc, ok := cfg.provider(name)
		if !ok || (pc.Kind != "anthropic" && pc.Kind != "openai") {
			continue
		}
		legacy := legacyProvider(name, pc)
		if !legacy && pc.Key == "" {
			continue // a keyless provider (Ollama) has nothing to choose
		}
		seen := map[string]bool{}
		for _, a := range list {
			match := (legacy && a.Provider == name) || (!legacy && a.Secret == pc.Key)
			if match && !seen[a.Name] {
				seen[a.Name] = true
				out[name] = append(out[name], a.Name)
			}
		}
		sort.Strings(out[name])
	}
	return out
}

// namedAccounts is accountsByProvider for this authority, or empty when rix has none (or isn't there).
func namedAccounts() map[string][]string {
	list, err := rixAccounts()
	if err != nil || len(list) == 0 {
		return map[string][]string{}
	}
	return accountsByProvider(loadHarnessConfig(), list)
}

// handleAccounts is GET /api/accounts: {"providers": {"anthropic": ["work"], ...}}, the named
// accounts a project may choose. Empty when there are none, and the app shows nothing.
func (s *server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	writeJSONResp(w, 200, map[string]any{"providers": namedAccounts(), "default": rix.DefaultAccount})
}

// validProjectAccounts checks a project's accounts setting: known proxy providers, valid names,
// and, where this authority's own rix is the vault, accounts it has. "" or "default" drops an entry.
func (s *server) validProjectAccounts(in map[string]string) (map[string]string, error) {
	cfg := loadHarnessConfig()
	var have map[string][]string
	if s.vaultFor(&threadMeta{}) == "local" {
		have = namedAccounts()
	}
	for provider, account := range in {
		if account == "" || account == rix.DefaultAccount {
			continue
		}
		if _, ok := servedProvider(cfg, provider); !ok {
			return nil, fmt.Errorf("accounts: the model proxy serves no provider %q", provider)
		}
		if err := rix.ValidAccount(account); err != nil {
			return nil, fmt.Errorf("accounts.%s: %v", provider, err)
		}
		if have != nil && !contains(have[provider], account) {
			return nil, fmt.Errorf("accounts.%s: rix has no %s account named %s (rix account ls lists them)", provider, provider, account)
		}
	}
	return copyAccounts(in), nil
}

// threadProvider is the proxy provider a thread's model runs on: openai for Codex, the harness
// model's provider, else anthropic (Claude Code).
func (s *server) threadProvider(m *threadMeta) string {
	if m.Engine == "harness" {
		if p, _, err := splitModel(m.Model); err == nil {
			return p
		}
	}
	if s.agentOf(m.Model) == "codex" {
		return "openai"
	}
	return "anthropic"
}

// threadAccount is the named account a thread's model uses, or "" for the default.
func (s *server) threadAccount(m *threadMeta) string { return m.Accounts[s.threadProvider(m)] }

// accountsText is "anthropic@work, gemini@work" for a thread's pinned accounts, or "".
func accountsText(m map[string]string) string {
	var parts []string
	for p, a := range m {
		parts = append(parts, p+"@"+a)
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

// roxAccountArgs are rox up's --account flags for a thread's accounts, when rix signs the guest's
// agents in (no model proxy): anthropic's account is Claude Code's, openai's is Codex's.
func roxAccountArgs(accounts map[string]string) []string {
	var out []string
	for _, pa := range [][2]string{{"anthropic", "claude"}, {"openai", "codex"}} {
		if a := accounts[pa[0]]; a != "" {
			out = append(out, "--account", pa[1]+"="+a)
		}
	}
	return out
}

// threadCost is a thread's cost: all of it, today's, and the last 7 days' (today included).
type threadCost struct{ Total, Today, Week float64 }

// costsLocked sums the thread's cost by window, in local days. t.mu is held.
func (t *thread) costsLocked(now time.Time) threadCost {
	if t.metered() { // the proxy's estimate, for every engine (metering.go)
		today, week := t.usage.windows(now)
		return threadCost{Total: round4(t.usage.USD), Today: round4(today), Week: round4(week)}
	}
	c := threadCost{Total: t.cost}
	now = now.In(time.Local)
	for i := 0; i < 7; i++ {
		v := t.costDays[now.AddDate(0, 0, -i).Format(time.DateOnly)]
		c.Week += v
		if i == 0 {
			c.Today = v
		}
	}
	return c
}
