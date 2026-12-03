package spend

import (
	"regexp"
	"sort"
	"strings"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// TableVersion names the built-in price table: bump it whenever a price changes, so a usage
// record says which prices its estimate used.
const TableVersion = "2026-12-01"

// Price is a model's list price in US dollars per million tokens. CacheRead and CacheWrite are
// the prices of cached input read and written (Anthropic's 5-minute cache write; OpenAI and
// Gemini don't bill writes, so theirs is the input price).
type Price struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cache_read,omitempty"`
	CacheWrite float64 `json:"cache_write,omitempty"`
}

// Cost is what these tokens cost at p.
func (p Price) Cost(t authapi.Tokens) float64 {
	return (float64(t.Input)*p.Input + float64(t.Output)*p.Output +
		float64(t.CacheRead)*p.CacheRead + float64(t.CacheWrite)*p.CacheWrite) / 1e6
}

// anthropic is a Claude model's price: cache reads are a tenth of input, 5-minute cache writes
// 1.25 times it.
func anthropic(in, out float64) Price {
	return Price{Input: in, Output: out, CacheRead: in / 10, CacheWrite: in * 1.25}
}

// cached is an OpenAI-style price: cache reads at their own price, no charge for writes beyond input.
func cached(in, out, read float64) Price {
	return Price{Input: in, Output: out, CacheRead: read, CacheWrite: in}
}

// builtin is the price table, keyed by model name prefix (after normalizing: see Normalize); the
// longest matching prefix wins. Standard (not batch, not priority) list prices; long-context
// surcharges (Gemini over 200k, Claude's 1M-context tier) aren't modelled.
//
// The Claude 5 family's entries assume each tier kept the Claude 4.5 generation's prices (Opus
// $5/$25, Sonnet $3/$15, Haiku $1/$5); Fable isn't priced (tokens only) until a price is
// configured. Override any of them in harness.json's "prices".
var builtin = map[string]Price{
	// Anthropic
	"claude-opus-5":     anthropic(5, 25),
	"claude-sonnet-5":   anthropic(3, 15),
	"claude-haiku-5":    anthropic(1, 5),
	"claude-opus-4-6":   anthropic(5, 25),
	"claude-opus-4-5":   anthropic(5, 25),
	"claude-opus-4-1":   anthropic(15, 75),
	"claude-opus-4":     anthropic(15, 75),
	"claude-sonnet-4":   anthropic(3, 15),
	"claude-haiku-4":    anthropic(1, 5),
	"claude-3-7-sonnet": anthropic(3, 15),
	"claude-3-5-sonnet": anthropic(3, 15),
	"claude-3-5-haiku":  anthropic(0.8, 4),
	"claude-3-opus":     anthropic(15, 75),
	"claude-3-haiku":    {Input: 0.25, Output: 1.25, CacheRead: 0.03, CacheWrite: 0.3},
	// OpenAI
	"gpt-5.2":            cached(1.75, 14, 0.175),
	"gpt-5":              cached(1.25, 10, 0.125), // gpt-5, gpt-5.1, their -codex and -codex-max
	"gpt-5-mini":         cached(0.25, 2, 0.025),
	"gpt-5.1-codex-mini": cached(0.25, 2, 0.025),
	"gpt-5-codex-mini":   cached(0.25, 2, 0.025),
	"gpt-5-nano":         cached(0.05, 0.4, 0.005),
	"gpt-5-pro":          cached(15, 120, 15),
	"codex-mini":         cached(1.5, 6, 0.375),
	"gpt-4.1":            cached(2, 8, 0.5),
	"gpt-4.1-mini":       cached(0.4, 1.6, 0.1),
	"gpt-4.1-nano":       cached(0.1, 0.4, 0.025),
	"gpt-4o":             cached(2.5, 10, 1.25),
	"gpt-4o-mini":        cached(0.15, 0.6, 0.075),
	"o3":                 cached(2, 8, 0.5),
	"o3-pro":             cached(20, 80, 20),
	"o3-mini":            cached(1.1, 4.4, 0.55),
	"o4-mini":            cached(1.1, 4.4, 0.275),
	// Google
	"gemini-3-pro":          cached(2, 12, 0.2),
	"gemini-2.5-pro":        cached(1.25, 10, 0.125),
	"gemini-2.5-flash":      cached(0.3, 2.5, 0.03),
	"gemini-2.5-flash-lite": cached(0.1, 0.4, 0.01),
	"gemini-2.0-flash":      cached(0.1, 0.4, 0.025),
	// Others served through OpenAI-compatible providers
	"deepseek-chat":     cached(0.28, 0.42, 0.028),
	"deepseek-reasoner": cached(0.28, 0.42, 0.028),
	"kimi-k2":           cached(0.6, 2.5, 0.15),
	"glm-4.6":           cached(0.6, 2.2, 0.11),
}

// Table is the built-in prices with a configuration's overrides on top.
type Table struct {
	over map[string]Price // normalized key → price, from the configuration
}

// NewTable makes a price table. overrides (harness.json's "prices") are keyed by model name or
// prefix, like the built-ins, and win over them; a price without cache prices charges cached
// tokens at the input price.
func NewTable(overrides map[string]Price) *Table {
	t := &Table{over: map[string]Price{}}
	for k, p := range overrides {
		if p.CacheRead == 0 {
			p.CacheRead = p.Input
		}
		if p.CacheWrite == 0 {
			p.CacheWrite = p.Input
		}
		t.over[Normalize(k)] = p
	}
	return t
}

// Lookup is model's price, and whether there is one. It tries the overrides, then the built-in
// table, each by the longest prefix of the normalized name.
func (t *Table) Lookup(model string) (Price, bool) {
	n := Normalize(model)
	if n == "" {
		return Price{}, false
	}
	if t != nil {
		if p, ok := longest(t.over, n); ok {
			return p, true
		}
	}
	return longest(builtin, n)
}

func longest(m map[string]Price, n string) (Price, bool) {
	best, found := "", false
	var bp Price
	for k, p := range m {
		if k != "" && strings.HasPrefix(n, k) && len(k) > len(best) && (len(n) == len(k) || !isAlnum(n[len(k)])) {
			best, bp, found = k, p, true
		}
	}
	return bp, found
}

// isAlnum: a prefix must end at a boundary ("o3" matches "o3-2025-04-16", not "o30"); '-' and
// '.' are boundaries, so "gpt-5" matches "gpt-5.1-codex" (when nothing longer does).
func isAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

var (
	dateSuffix = regexp.MustCompile(`([-@]\d{8}|-\d{4}-\d{2}-\d{2}|-latest|-preview(-\d\d-\d\d)?|-v\d+(:\d+)?)$`)
	bracketTag = regexp.MustCompile(`\[[^\]]*\]$`)
)

// Normalize is a model name as the table keys it: lowercase, without a provider prefix
// ("anthropic/", "openai/", Bedrock's "us.anthropic."), a context tag ("[1m]"), or a date or
// version suffix ("-20250929", "-2024-08-06", "@20250514", "-latest", "-v1:0").
func Normalize(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	if i := strings.LastIndexByte(m, '/'); i >= 0 {
		m = m[i+1:]
	}
	for _, p := range []string{"us.anthropic.", "eu.anthropic.", "apac.anthropic.", "global.anthropic.", "anthropic.", "models/"} {
		m = strings.TrimPrefix(m, p)
	}
	m = bracketTag.ReplaceAllString(m, "")
	for {
		n := dateSuffix.ReplaceAllString(m, "")
		if n == m {
			break
		}
		m = n
	}
	return m
}

// Known lists the built-in table's keys and prices, sorted, for docs and rux thread usage --prices.
func Known() []struct {
	Model string
	Price Price
} {
	keys := make([]string, 0, len(builtin))
	for k := range builtin {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]struct {
		Model string
		Price Price
	}, len(keys))
	for i, k := range keys {
		out[i].Model, out[i].Price = k, builtin[k]
	}
	return out
}
