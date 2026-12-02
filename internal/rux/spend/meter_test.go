package spend

import (
	"bytes"
	"math/rand"
	"os"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// feed writes body to a meter in random-sized pieces, as a network read would.
func feed(t *testing.T, ct string, body []byte, seed int64) (authapi.Tokens, string, bool) {
	t.Helper()
	m := NewMeter(ct)
	r := rand.New(rand.NewSource(seed))
	for len(body) > 0 {
		n := min(len(body), 1+r.Intn(97))
		m.Write(body[:n])
		body = body[n:]
	}
	return m.Result()
}

func TestMeterShapes(t *testing.T) {
	cases := []struct {
		file, ct, model string
		want            authapi.Tokens
	}{
		// Anthropic streamed: input and cache from message_start, output from the last message_delta.
		// The text delta that quotes "usage" JSON mustn't count.
		{"anthropic_stream.sse", "text/event-stream; charset=utf-8", "claude-opus-5-5-20261101",
			authapi.Tokens{Input: 12, Output: 350, CacheRead: 30000, CacheWrite: 2048}},
		{"anthropic.json", "application/json", "claude-haiku-4-5-20251001", authapi.Tokens{Input: 100, Output: 20}},
		// Chat Completions streamed (Gemini's OpenAI-compatible API): cached tokens split out of the prompt.
		{"chat_stream.sse", "text/event-stream", "gemini-2.5-flash", authapi.Tokens{Input: 200, CacheRead: 1000, Output: 300, Reasoning: 120}},
		{"chat.json", "application/json", "gpt-4.1-2025-04-14", authapi.Tokens{Input: 500, Output: 40}},
		// Responses streamed with CRLF line ends (Codex, API key or ChatGPT backend).
		{"responses_stream.sse", "text/event-stream", "gpt-5.1-codex", authapi.Tokens{Input: 1000, CacheRead: 8000, Output: 700, Reasoning: 512}},
		{"responses.json", "application/json", "o4-mini-2025-04-16", authapi.Tokens{Input: 1500, CacheRead: 500, Output: 100, Reasoning: 64}},
	}
	for _, c := range cases {
		body, err := os.ReadFile("testdata/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		for seed := int64(0); seed < 20; seed++ {
			got, model, ok := feed(t, c.ct, body, seed)
			if !ok || got != c.want || model != c.model {
				t.Fatalf("%s (seed %d): got %+v %q %v, want %+v %q", c.file, seed, got, model, ok, c.want, c.model)
			}
		}
		// All at once too.
		m := NewMeter(c.ct)
		m.Write(body)
		if got, _, _ := m.Result(); got != c.want {
			t.Errorf("%s in one write: %+v", c.file, got)
		}
	}
}

// A response.completed bigger than the meter keeps whole: the usage comes from the tail, the model
// from the head, and the meter never holds the whole event.
func TestMeterBigEvent(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"r\",\"model\":\"gpt-5-codex\",\"output\":[{\"type\":\"reasoning\",\"encrypted_content\":\"")
	b.WriteString(strings.Repeat("A", 3<<20))
	b.WriteString("\"}],\"usage\":{\"input_tokens\":50,\"input_tokens_details\":{\"cached_tokens\":10},\"output_tokens\":5,\"output_tokens_details\":{\"reasoning_tokens\":2},\"total_tokens\":55}}}\n\n")
	m := NewMeter("text/event-stream")
	body := b.Bytes()
	for len(body) > 0 {
		n := min(len(body), 32<<10)
		m.Write(body[:n])
		body = body[n:]
		if cap(m.data.buf) > 2*maxEvent {
			t.Fatalf("the meter holds %d bytes", cap(m.data.buf))
		}
	}
	got, model, ok := m.Result()
	if want := (authapi.Tokens{Input: 40, CacheRead: 10, Output: 5, Reasoning: 2}); !ok || got != want || model != "gpt-5-codex" {
		t.Fatalf("got %+v %q %v", got, model, ok)
	}
}

// A stream cut off before its last blank line still counts what it said; one without usage
// (an error, a models list) reports none.
func TestMeterPartialAndNone(t *testing.T) {
	m := NewMeter("text/event-stream")
	m.Write([]byte("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"model\":\"claude-sonnet-4-5\",\"usage\":{\"input_tokens\":7,\"output_tokens\":1}}}"))
	if got, _, ok := m.Result(); !ok || got.Input != 7 || got.Output != 1 {
		t.Fatalf("cut-off stream: %+v %v", got, ok)
	}
	for _, body := range []string{`{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`, `{"data":[{"id":"gpt-5"}]}`, `not json`} {
		m := NewMeter("application/json")
		m.Write([]byte(body))
		if _, _, ok := m.Result(); ok {
			t.Errorf("%s: usage seen", body)
		}
	}
	// A newer Anthropic message_delta repeats the input side: it replaces message_start's.
	m = NewMeter("text/event-stream")
	m.Write([]byte("data: {\"type\":\"message_start\",\"message\":{\"model\":\"claude-opus-5-5\",\"usage\":{\"input_tokens\":5,\"cache_read_input_tokens\":0,\"output_tokens\":1}}}\n\n" +
		"data: {\"type\":\"message_delta\",\"usage\":{\"input_tokens\":5,\"cache_read_input_tokens\":100,\"output_tokens\":40}}\n\n"))
	if got, _, _ := m.Result(); got != (authapi.Tokens{Input: 5, CacheRead: 100, Output: 40}) {
		t.Fatalf("message_delta with input: %+v", got)
	}
}

func TestPrices(t *testing.T) {
	tab := NewTable(nil)
	for model, want := range map[string]float64{
		"claude-opus-5-5":                             5,
		"anthropic/claude-opus-5-5":                   5,
		"claude-opus-4-1-20250805":                    15,
		"claude-opus-4-20250514":                      15,
		"claude-sonnet-4-5[1m]":                       3,
		"us.anthropic.claude-haiku-4-5-20251001-v1:0": 1,
		"gpt-5.1-codex":                               1.25,
		"gpt-5.1-codex-mini":                          0.25,
		"gpt-5.2-codex":                               1.75,
		"gpt-4o-mini-2024-07-18":                      0.15,
		"o3-2025-04-16":                               2,
		"o3-mini":                                     1.1,
		"models/gemini-2.5-pro":                       1.25,
		"gemini-3-pro-preview":                        2,
		"openrouter/deepseek/deepseek-chat":           0.28,
	} {
		p, ok := tab.Lookup(model)
		if !ok || p.Input != want {
			t.Errorf("%s: %+v %v, want input %v", model, p, ok, want)
		}
	}
	for _, model := range []string{"claude-fable-5-2", "llama3.1:8b", "", "o30"} {
		if p, ok := tab.Lookup(model); ok {
			t.Errorf("%s priced: %+v", model, p)
		}
	}
	// Opus 5.5: 1M input, 100k output, 2M cache reads, 200k cache writes.
	p, _ := tab.Lookup("claude-opus-5-5")
	got := p.Cost(authapi.Tokens{Input: 1e6, Output: 1e5, CacheRead: 2e6, CacheWrite: 2e5})
	if want := 5 + 2.5 + 1.0 + 1.25; abs(got-want) > 1e-9 {
		t.Errorf("cost %v, want %v", got, want)
	}
	// Overrides win, by prefix, and price cached tokens at input when they don't say.
	tab = NewTable(map[string]Price{"claude-fable": {Input: 20, Output: 100}, "claude-opus-5-5": {Input: 4, Output: 20, CacheRead: 0.4, CacheWrite: 5}})
	if p, ok := tab.Lookup("claude-fable-5-2"); !ok || p.Input != 20 || p.CacheRead != 20 {
		t.Errorf("fable override: %+v %v", p, ok)
	}
	if p, _ := tab.Lookup("anthropic/claude-opus-5-5-20261101"); p.Input != 4 {
		t.Errorf("opus override: %+v", p)
	}
	if p, _ := tab.Lookup("claude-sonnet-5-5"); p.Input != 3 {
		t.Errorf("built-in under overrides: %+v", p)
	}
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}
