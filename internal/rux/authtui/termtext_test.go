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
