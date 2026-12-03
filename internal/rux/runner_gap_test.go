package rux

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A runner whose log lost its last events (its disk went read-only) numbers new ones after
// the server's, so the server keeps them instead of dropping them as ones it has.
func TestRunnerContinuesAfterServerSeq(t *testing.T) {
	r := nativeRunner(t)
	r.emit([]byte(`{"type":"a"}`))
	r.emit([]byte(`{"type":"b"}`)) // the server has 5 of this thread's events; the log, 2
	got := make(chan wireMsg, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		c, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := req.Context()
		var hello wireMsg
		readJSON(ctx, c, &hello)
		writeJSON(ctx, c, wireMsg{T: "sync", Have: 5})
		for {
			var m wireMsg
			if readJSON(ctx, c, &m) != nil {
				return
			}
			if m.T == "health" { // the guest disk report (runner_health.go)
				continue
			}
			got <- m
		}
	}))
	defer srv.Close()
	r.serverURL = "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.connectOnce(ctx)
	}()
	defer func() { cancel(); <-done }() // nothing of the connection writes to the state dir after the test
	deadline := time.Now().Add(5 * time.Second)
	for {
		r.mu.Lock()
		on := r.out != nil
		r.mu.Unlock()
		if on || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.emit([]byte(`{"type":"c"}`))
	select {
	case m := <-got:
		if m.T != "event" || m.Seq != 6 {
			t.Fatalf("got %s seq %d, want event seq 6", m.T, m.Seq)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.lines) != 6 {
		t.Fatalf("%d lines, want 6", len(r.lines))
	}
}
