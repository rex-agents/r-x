// Package termtext makes text from the authority and its agents safe to print in a terminal:
// it keeps the characters and drops terminal control sequences, so text shows as text and
// can't change the terminal's state. Callers clean text before styling it (glamour, lipgloss),
// never after, so their own styling still works.
package termtext

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Clean returns s without terminal control sequences or control characters:
//   - ESC-introduced sequences, with their parameters and terminators: CSI (ESC [), OSC (ESC ]),
//     DCS (ESC P), SOS (ESC X), PM (ESC ^), APC (ESC _), and two- or three-character escapes
//     such as ESC c or ESC ( B;
//   - their 8-bit forms (U+009B CSI, U+009D OSC, U+0090 DCS, U+0098 SOS, U+009E PM, U+009F
//     APC) and every other C1 control (U+0080–U+009F);
//   - C0 controls (U+0000–U+001F) except newline and tab, and DEL (U+007F).
//
// Invalid UTF-8 becomes U+FFFD. Everything else, emoji and wide characters included, is
// unchanged.
func Clean(s string) string {
	if clean(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n <= 1:
			b.WriteRune(utf8.RuneError)
			i += n
		case r == 0x1b:
			i = skipEscape(s, i+n)
		case r >= 0x80 && r <= 0x9f:
			i = skipC1(s, r, i+n)
		case r == '\n' || r == '\t':
			b.WriteByte(byte(r))
			i += n
		case r < 0x20 || r == 0x7f:
			i += n
		default:
			b.WriteString(s[i : i+n])
			i += n
		}
	}
	return b.String()
}

// clean reports whether s has nothing for Clean to change.
func clean(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 && c != '\n' && c != '\t' || c == 0x7f {
			return false
		}
		if c >= 0x80 {
			r, n := utf8.DecodeRuneInString(s[i:])
			if r == utf8.RuneError && n <= 1 || r <= 0x9f {
				return false
			}
			i += n - 1
		}
	}
	return true
}

// skipEscape skips the rest of an escape sequence whose ESC ended just before i, and returns
// where the text after it starts.
func skipEscape(s string, i int) int {
	if i >= len(s) {
		return i
	}
	switch c := s[i]; {
	case c == '[':
		return skipCSI(s, i+1)
	case c == ']' || c == 'P' || c == 'X' || c == '^' || c == '_':
		return skipString(s, i+1)
	case c >= 0x20 && c <= 0x2f: // intermediates, then a final character
		for i < len(s) && s[i] >= 0x20 && s[i] <= 0x2f {
			i++
		}
		if i < len(s) && s[i] >= 0x30 && s[i] <= 0x7e {
			i++
		}
		return i
	case c >= 0x30 && c <= 0x7e: // a two-character escape, such as ESC c or ESC 7
		return i + 1
	}
	return i // a lone ESC: the next character is text, or cleaned in turn
}

// skipC1 skips an 8-bit control r whose encoding ended just before i, with the sequence it
// introduces, if any.
func skipC1(s string, r rune, i int) int {
	switch r {
	case 0x9b: // CSI
		return skipCSI(s, i)
	case 0x9d, 0x90, 0x98, 0x9e, 0x9f: // OSC, DCS, SOS, PM, APC
		return skipString(s, i)
	}
	return i
}

// skipCSI skips a control sequence's parameter and intermediate bytes and its final byte. A
// character that can't be part of the sequence ends it there.
func skipCSI(s string, i int) int {
	for i < len(s) && s[i] >= 0x20 && s[i] <= 0x3f {
		i++
	}
	if i < len(s) && s[i] >= 0x40 && s[i] <= 0x7e {
		i++
	}
	return i
}

// skipString skips a control string (OSC, DCS, SOS, PM, APC) through its terminator: BEL,
// ESC \ or U+009C. An unterminated one runs to the end of s, as a terminal would take it.
func skipString(s string, i int) int {
	for i < len(s) {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == 0x07 || r == 0x9c:
			return i + n
		case r == 0x1b:
			if i+1 < len(s) && s[i+1] == '\\' {
				return i + 2
			}
			return i // another sequence starts: the caller cleans it
		}
		i += n
	}
	return i
}

// CleanJSON returns the JSON document b with every string in it (keys and values) put through
// Clean, so whatever it's decoded into, json.RawMessage fields included, holds clean text. The
// rest of b is unchanged; a string that isn't valid JSON is left for the decoder to reject.
func CleanJSON(b []byte) []byte {
	var out []byte // nil until something changes
	last := 0      // b[last:] isn't in out yet
	for i := 0; i < len(b); i++ {
		if b[i] != '"' {
			continue
		}
		start := i
		plain := true // no escapes, controls or non-ASCII: nothing to clean
		for i++; i < len(b) && b[i] != '"'; i++ {
			switch c := b[i]; {
			case c == '\\':
				plain = false
				i++
			case c < 0x20 || c >= 0x7f:
				plain = false
			}
		}
		if i >= len(b) {
			break
		}
		if plain {
			continue
		}
		lit := b[start : i+1]
		var s string
		if json.Unmarshal(lit, &s) != nil {
			continue
		}
		c := Clean(s)
		if c == s {
			continue
		}
		out = append(out, b[last:start]...)
		out = append(out, quote(c)...)
		last = i + 1
	}
	if out == nil {
		return b
	}
	return append(out, b[last:]...)
}

// quote is s as a JSON string, with <, > and & left as they are.
func quote(s string) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return bytes.TrimRight(buf.Bytes(), "\n")
}

// CleanData cleans a payload that is usually JSON (an SSE event's data): its strings when it's
// JSON, else the whole text.
func CleanData(s string) string {
	if json.Valid([]byte(s)) {
		return string(CleanJSON([]byte(s)))
	}
	return Clean(s)
}
