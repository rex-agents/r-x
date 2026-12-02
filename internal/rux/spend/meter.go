// Package spend meters model use at the authority's model proxy: token counts read from the
// providers' responses as they pass (streamed or not), prices to estimate their cost, and the
// rate-limit and quota headers the providers send.
//
// A Meter sees a response body's bytes as the proxy relays them; it never holds the stream back
// and keeps only what it needs: the current server-sent event's data (bounded), or a JSON body's
// head and tail. It understands the API shapes rux's engines use:
//
//   - Anthropic Messages: "usage" on the message (input, output, cache creation and cache read
//     tokens); streamed, message_start carries the input side and message_delta the cumulative
//     output (newer API versions repeat the input side there too);
//   - OpenAI Chat Completions and the OpenAI-compatible providers (Gemini's, OpenRouter, vLLM,
//     Ollama, …): "usage" with prompt_tokens (cached ones in prompt_tokens_details) and
//     completion_tokens (reasoning in completion_tokens_details); streamed, the last chunk has it
//     when the client asked with stream_options.include_usage;
//   - OpenAI Responses, which Codex uses with an API key and with a ChatGPT sign-in (the ChatGPT
//     backend speaks it too): "usage" with input_tokens (cached in input_tokens_details) and
//     output_tokens (reasoning in output_tokens_details); streamed, on response.completed (or
//     response.incomplete / response.failed).
//
// In a stream every usage report replaces the fields it carries (they're cumulative), so the last
// one wins; a JSON body has one.
package spend

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

const (
	// maxEvent is the most of one event's (or JSON body's) data a meter keeps whole. Past it, only
	// the head (for the model) and the tail (where usage sits) are kept.
	maxEvent = 1 << 20
	headKeep = 16 << 10
	tailKeep = 256 << 10
)

// Meter reads token usage from a response body as it passes. Write it every chunk of the body;
// then Result. Not safe for concurrent use.
type Meter struct {
	sse     bool
	state   int     // the current SSE line's: lineStart, lineData or lineOther
	space   bool    // a data line's payload hasn't started: drop one leading space
	partial []byte  // an undecided SSE line's first bytes
	data    capture // SSE: the current event's data; JSON: the whole body
	usage   rawUsage
	model   string
	seen    bool
}

// NewMeter makes a meter for a response of this Content-Type: text/event-stream is read as
// server-sent events, anything else as one JSON document.
func NewMeter(contentType string) *Meter {
	return &Meter{sse: strings.Contains(strings.ToLower(contentType), "event-stream")}
}

// Write takes the next bytes of the body. It never fails.
func (m *Meter) Write(p []byte) (int, error) {
	n := len(p)
	if !m.sse {
		m.data.write(p)
		return n, nil
	}
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			m.lineBytes(p)
			break
		}
		m.lineBytes(p[:i])
		m.endLine()
		p = p[i+1:]
	}
	return n, nil
}

// Line states: a line's first bytes decide whether it's a data line (whose payload goes into
// the event's capture as it comes) or anything else (skipped).
const (
	lineStart = iota // undecided: fewer than len("data:") bytes seen
	lineData
	lineOther
)

// lineBytes adds to the current line, which may arrive in pieces.
func (m *Meter) lineBytes(p []byte) {
	for len(p) > 0 && m.state == lineStart {
		take := min(5-len(m.partial), len(p))
		m.partial = append(m.partial, p[:take]...)
		p = p[take:]
		switch {
		case string(m.partial) == "data:":
			m.state, m.space = lineData, true
			if m.data.n > 0 {
				m.data.write([]byte("\n")) // a multi-line event's data lines join with newlines
			}
		case !bytes.HasPrefix([]byte("data:"), m.partial):
			m.state = lineOther // event:, id:, retry:, comments
		}
	}
	if m.state != lineData || len(p) == 0 {
		return
	}
	if m.space { // one space after the colon isn't part of the data
		m.space = false
		if p[0] == ' ' {
			p = p[1:]
		}
	}
	m.data.write(p)
}

func (m *Meter) endLine() {
	switch m.state {
	case lineData:
		m.data.trimCR()
	default:
		if len(m.partial) == 0 || string(m.partial) == "\r" { // a blank line (LF or CRLF) ends the event
			m.dispatch()
		}
	}
	m.state, m.space, m.partial = lineStart, false, m.partial[:0]
}

// dispatch reads the finished event's (or body's) data.
func (m *Meter) dispatch() {
	defer m.data.reset()
	if m.data.n == 0 {
		return
	}
	if !m.data.over {
		if b := m.data.buf; bytes.Contains(b, []byte(`"usage"`)) || bytes.Contains(b, []byte(`"model"`)) {
			m.read(b)
		}
		return
	}
	// Too big to keep whole (a Responses API response.completed repeats the whole output): the
	// model from the head, the usage object from the tail.
	if mm := modelRe.FindSubmatch(m.data.head); mm != nil && m.model == "" {
		m.model = string(mm[1])
	}
	if u := lastUsage(m.data.tailBytes()); u != nil {
		m.add(u)
	}
}

var modelRe = regexp.MustCompile(`"model"\s*:\s*"([^"\\]{1,200})"`)

// envelope is every shape's usage and model, wherever it sits.
type envelope struct {
	Type     string    `json:"type"`
	Model    string    `json:"model"`
	Usage    *rawUsage `json:"usage"`
	Message  *inner    `json:"message"`  // Anthropic message_start
	Response *inner    `json:"response"` // OpenAI Responses stream events
}

type inner struct {
	Model string    `json:"model"`
	Usage *rawUsage `json:"usage"`
}

// rawUsage is the union of the providers' usage objects. Pointers tell a field that's there (and
// replaces what an earlier event said) from one that isn't.
type rawUsage struct {
	// Anthropic, and OpenAI Responses (which counts cached input inside input_tokens).
	InputTokens   *int64 `json:"input_tokens"`
	OutputTokens  *int64 `json:"output_tokens"`
	CacheCreation *int64 `json:"cache_creation_input_tokens"`
	CacheRead     *int64 `json:"cache_read_input_tokens"`
	InputDetails  *struct {
		CachedTokens *int64 `json:"cached_tokens"`
	} `json:"input_tokens_details"`
	OutputDetails *struct {
		ReasoningTokens *int64 `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
	// OpenAI Chat Completions and compatibles.
	PromptTokens     *int64 `json:"prompt_tokens"`
	CompletionTokens *int64 `json:"completion_tokens"`
	PromptDetails    *struct {
		CachedTokens     *int64 `json:"cached_tokens"`
		CacheWriteTokens *int64 `json:"cache_write_tokens"` // OpenRouter, for providers that bill writes
	} `json:"prompt_tokens_details"`
	CompletionDetails *struct {
		ReasoningTokens *int64 `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`

	// responses: set once a usage object of the Responses shape was seen (its input includes the cache).
	responses bool
	cached    *int64
	reasoning *int64
	cacheW    *int64
}

func (m *Meter) read(b []byte) {
	var e envelope
	if json.Unmarshal(b, &e) != nil {
		return
	}
	model, u := e.Model, e.Usage
	for _, in := range []*inner{e.Message, e.Response} {
		if in != nil {
			model = cmpOr(model, in.Model)
			if u == nil {
				u = in.Usage
			}
		}
	}
	if model != "" {
		m.model = model
	}
	if u != nil {
		m.add(u)
	}
}

// add merges one usage report: each field it has replaces the earlier value.
func (m *Meter) add(u *rawUsage) {
	set := func(dst **int64, v *int64) {
		if v != nil {
			x := *v
			*dst = &x
		}
	}
	has := false
	for _, v := range []*int64{u.InputTokens, u.OutputTokens, u.CacheCreation, u.CacheRead, u.PromptTokens, u.CompletionTokens} {
		has = has || v != nil
	}
	if !has {
		return
	}
	m.seen = true
	t := &m.usage
	set(&t.InputTokens, u.InputTokens)
	set(&t.OutputTokens, u.OutputTokens)
	set(&t.CacheCreation, u.CacheCreation)
	set(&t.CacheRead, u.CacheRead)
	set(&t.PromptTokens, u.PromptTokens)
	set(&t.CompletionTokens, u.CompletionTokens)
	if d := u.InputDetails; d != nil {
		t.responses = true
		set(&t.cached, d.CachedTokens)
	}
	if d := u.PromptDetails; d != nil {
		set(&t.cached, d.CachedTokens)
		set(&t.cacheW, d.CacheWriteTokens)
	}
	if d := u.OutputDetails; d != nil {
		t.responses = true
		set(&t.reasoning, d.ReasoningTokens)
	}
	if d := u.CompletionDetails; d != nil {
		set(&t.reasoning, d.ReasoningTokens)
	}
}

// Result is the body's usage, the model the response named, and whether any usage was seen. Call
// it once the body has ended (or was cut off: what was seen counts).
func (m *Meter) Result() (authapi.Tokens, string, bool) {
	if m.state != lineStart || len(m.partial) > 0 {
		m.endLine()
	}
	m.dispatch()
	if !m.seen {
		return authapi.Tokens{}, m.model, false
	}
	u := m.usage
	v := func(p *int64) int64 {
		if p == nil || *p < 0 {
			return 0
		}
		return *p
	}
	var t authapi.Tokens
	switch {
	case u.PromptTokens != nil || u.CompletionTokens != nil: // Chat Completions: prompt includes cached
		t.CacheRead = min(v(u.cached), v(u.PromptTokens))
		t.CacheWrite = min(v(u.cacheW), v(u.PromptTokens)-t.CacheRead)
		t.Input = v(u.PromptTokens) - t.CacheRead - t.CacheWrite
		t.Output = v(u.CompletionTokens)
	case u.responses: // Responses: input includes cached
		t.CacheRead = min(v(u.cached), v(u.InputTokens))
		t.Input = v(u.InputTokens) - t.CacheRead
		t.Output = v(u.OutputTokens)
	default: // Anthropic: input excludes the cache, which has its own counts
		t.Input, t.Output = v(u.InputTokens), v(u.OutputTokens)
		t.CacheRead, t.CacheWrite = v(u.CacheRead), v(u.CacheCreation)
	}
	t.Reasoning = min(v(u.reasoning), t.Output)
	return t, m.model, true
}

// lastUsage finds the last "usage" object in b, a JSON fragment (an event's tail), and decodes it.
func lastUsage(b []byte) *rawUsage {
	key := []byte(`"usage"`)
	for end := len(b); end > 0; {
		i := bytes.LastIndex(b[:end], key)
		if i < 0 {
			return nil
		}
		end = i
		rest := bytes.TrimLeft(b[i+len(key):], " \t\r\n")
		if len(rest) == 0 || rest[0] != ':' {
			continue
		}
		rest = bytes.TrimLeft(rest[1:], " \t\r\n")
		if len(rest) == 0 || rest[0] != '{' {
			continue
		}
		var u rawUsage
		if json.NewDecoder(bytes.NewReader(rest)).Decode(&u) == nil {
			return &u
		}
	}
	return nil
}

// capture keeps an event's data whole up to maxEvent, and past that its head and a tail ring.
type capture struct {
	buf  []byte
	n    int // bytes written
	over bool
	head []byte
	tail []byte // a ring of tailKeep bytes once over
	pos  int
}

func (c *capture) write(p []byte) {
	c.n += len(p)
	if !c.over {
		if len(c.buf)+len(p) <= maxEvent {
			c.buf = append(c.buf, p...)
			return
		}
		c.over = true
		c.head = append([]byte(nil), c.buf[:min(len(c.buf), headKeep)]...)
		old := c.buf
		c.buf = nil
		c.tail = make([]byte, 0, tailKeep)
		c.ring(old)
	}
	c.ring(p)
}

func (c *capture) ring(p []byte) {
	if len(p) >= tailKeep {
		c.tail = append(c.tail[:0], p[len(p)-tailKeep:]...)
		c.pos = 0
		return
	}
	for len(p) > 0 {
		if len(c.tail) < tailKeep {
			k := min(tailKeep-len(c.tail), len(p))
			c.tail = append(c.tail, p[:k]...)
			p = p[k:]
			continue
		}
		k := copy(c.tail[c.pos:], p)
		c.pos = (c.pos + k) % tailKeep
		p = p[k:]
	}
}

func (c *capture) tailBytes() []byte {
	if len(c.tail) < tailKeep {
		return c.tail
	}
	return append(append([]byte(nil), c.tail[c.pos:]...), c.tail[:c.pos]...)
}

// trimCR drops a data line's trailing \r (CRLF streams).
func (c *capture) trimCR() {
	if !c.over && len(c.buf) > 0 && c.buf[len(c.buf)-1] == '\r' {
		c.buf = c.buf[:len(c.buf)-1]
		c.n--
	}
}

func (c *capture) reset() {
	c.buf, c.n, c.over, c.head, c.tail, c.pos = c.buf[:0], 0, false, nil, nil, 0
	if cap(c.buf) > 64<<10 {
		c.buf = nil // don't hold a big event's buffer for the rest of the stream
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
