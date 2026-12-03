package termtext

import (
	"encoding/json"
	"testing"
)

func TestClean(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"plain", "hello, world", "hello, world"},
		{"newline and tab", "a\nb\tc", "a\nb\tc"},
		{"emoji and wide", "ship it 🚀 · 日本語テキスト · é", "ship it 🚀 · 日本語テキスト · é"},
		{"osc 52 bel", "a\x1b]52;c;aGVsbG8=\x07b", "ab"},
		{"osc 52 st", "a\x1b]52;c;aGVsbG8=\x1b\\b", "ab"},
		{"osc 8", "\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\", "link"},
		{"osc 0 title", "\x1b]0;new title\x07text", "text"},
		{"osc 2 title", "\x1b]2;new title\x1b\\text", "text"},
		{"csi color", "\x1b[31mred\x1b[0m", "red"},
		{"csi clear", "\x1b[2J\x1b[Hhome", "home"},
		{"csi private", "\x1b[?1049hx\x1b[?25l", "x"},
		{"dcs", "\x1bPq#0;2;0;0;0\x1b\\after", "after"},
		{"apc", "\x1b_Gf=100;AAAA\x1b\\after", "after"},
		{"pm and sos", "\x1b^pm\x1b\\\x1bXsos\x1b\\x", "x"},
		{"two-char escapes", "\x1bcreset\x1b7\x1b8\x1b(B", "reset"},
		{"lone esc at end", "end\x1b", "end"},
		{"unterminated osc", "keep\x1b]52;c;aGVsbG8=", "keep"},
		{"bel", "ding\x07dong", "dingdong"},
		{"c0", "a\x00b\x08c\rd\x0ce", "abcde"},
		{"del", "a\x7fb", "ab"},
		{"c1 csi", "\u009b31mred", "red"},
		{"c1 osc", "\u009d52;c;aGVsbG8=\u009cafter", "after"},
		{"c1 other", "a\u0085b\u0084c", "abc"},
		{"invalid utf-8", "a\x9bb\xffc", "a�b�c"},
		{"nested start", "\x1b]0;x\x1b[31mred", "red"},
	} {
		if got := Clean(c.in); got != c.want {
			t.Errorf("%s: Clean(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

func TestCleanJSON(t *testing.T) {
	in := `{"title":"\u001b]0;t\u0007Fix \u001b[1mit\u001b[0m","n":3,"ev":{"text":"x\u001b]52;c;aGk=\u0007y \u009b2J","ok":"a \"q\" <b> & 🚀"},` +
		`"list":["\u001b]8;;http://e\u001b\\l\u001b]8;;\u001b\\","plain"],"\u001b[31mkey":"v"}`
	out := CleanJSON([]byte(in))
	var got struct {
		Title string
		N     int
		Ev    json.RawMessage
		List  []string
		Key   string `json:"key"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode %s: %v", out, err)
	}
	var ev map[string]string
	if err := json.Unmarshal(got.Ev, &ev); err != nil {
		t.Fatal(err)
	}
	if got.Title != "Fix it" || got.N != 3 || ev["text"] != "xy " || ev["ok"] != `a "q" <b> & 🚀` ||
		len(got.List) != 2 || got.List[0] != "l" || got.List[1] != "plain" || got.Key != "v" {
		t.Errorf("CleanJSON = %s", out)
	}

	plain := []byte(`{"a":"b \"c\" 日本","d":[1,2,null]}`)
	if out := CleanJSON(plain); string(out) != string(plain) {
		t.Errorf("CleanJSON changed clean JSON: %s", out)
	}
}

func TestCleanData(t *testing.T) {
	if got := CleanData(`{"t":"a\u001b[2Jb"}`); got != `{"t":"ab"}` {
		t.Errorf("CleanData(json) = %q", got)
	}
	if got := CleanData("not json \x1b]0;t\x07ok"); got != "not json ok" {
		t.Errorf("CleanData(text) = %q", got)
	}
}
