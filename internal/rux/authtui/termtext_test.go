package authtui

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// controls are terminal sequences that must not reach the terminal from the authority's text.
var controls = []string{"\x1b]", "\x07", "\x1b[2J", "\x1b[?1049h", "\x1bP", "\x1b_", "\u009b", "\u009d", "\u0085"}

func checkNoControls(t *testing.T, what, s string) {
	t.Helper()
	for _, c := range controls {
		if strings.Contains(s, c) {
			t.Errorf("%s holds %q:\n%q", what, c, s)
		}
	}
}

func TestAuthorityTextIsCleanedForTheTerminal(t *testing.T) {
	f := newFake(t)
	f.mu.Lock()
	for i := range f.pack.Authorities {
		for j := range f.pack.Authorities[i].Threads {
			if th := &f.pack.Authorities[i].Threads[j]; th.ID == "t1" {
				th.Title = "fix the \x1b]0;new title\x07login \x1b]52;c;aGVsbG8=\x07bug 🚀\u009b2J"
			}
		}
	}
	f.events = map[string][]string{"t1": {
		`{"id":1,"ts":1,"ev":{"type":"rux_user","text":"fix it \u001b[2J\u001b[?1049h日本語"}}`,
		`{"id":2,"ts":2,"ev":{"type":"assistant","message":{"content":[{"type":"text","text":"See \u001b]8;;https://example.com\u001b\\the docs\u001b]8;;\u001b\\ and \u001bPq#0\u001b\\ \u001b_Gf=1\u001b\\**done** \u009d52;c;aGk=\u009c\u0085ok \u0007"}]}}}`,
	}}
	f.mu.Unlock()

	m := boot(t, f, 120, 40)
	checkNoControls(t, "the pack view", m.View())
	press(m, "right", "right", "up")
	if got := m.selected(colThread).name; got != "fix the login bug 🚀" {
		t.Errorf("thread title = %q", got)
	}
	checkNoControls(t, "the pack view", m.View())
	press(m, "enter")
	if m.convID != "t1" {
		t.Fatalf("conv %q", m.convID)
	}
	v := m.View()
	checkNoControls(t, "the conversation", v)
	for _, want := range []string{"fix it 日本語", "See the docs and", "done", "ok"} {
		if !strings.Contains(plain(v), want) {
			t.Errorf("conversation lacks %q\n%s", want, plain(v))
		}
	}
}

func TestStreamAndErrorsAreCleaned(t *testing.T) {
	f := newFake(t)
	c := NewClient(f.srv.URL)
	got := make(chan SSE, 4)
	go c.Stream(t.Context(), "/api/pack/stream", func(e SSE) { got <- e })
	<-got // the pack
	f.sse <- "event: thread.status\x1b]0;x\x07\ndata: {\"type\":\"thread.status\",\"data\":{\"id\":\"t1\",\"title\":\"a\\u001b]52;c;aGk=\\u0007b\\u009b31m\"}}\n\n"
	e := <-got
	if e.Name != "thread.status" || !strings.Contains(e.Data, `"title":"ab"`) {
		t.Errorf("event %+v", e)
	}
	checkNoControls(t, "the event", e.Data+e.Name)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(409)
		w.Write([]byte(`{"error":"busy \u001b]52;c;aGk=\u0007now"}`))
	}))
	defer srv.Close()
	_, err := NewClient(srv.URL).Pack()
	var ae *APIError
	if !errors.As(err, &ae) || ae.Message() != "busy now" {
		t.Errorf("error %v", err)
	}
	checkNoControls(t, "the error", err.Error()+ae.Message())
}
