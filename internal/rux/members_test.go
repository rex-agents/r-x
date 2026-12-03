package rux

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A friend reaches only the threads shared with them, read-only, and leaves feedback; the
// owner forwards it to the agent as their own quoted message.
func TestFriendsWatchAndLeaveFeedback(t *testing.T) {
	s, th, srv := testServer(t)
	s.allowUser = "me@github"
	th.mu.Lock()
	th.meta.Title = "the shop screen"
	th.mu.Unlock()
	th.event(ruxEv("assistant", "message", map[string]any{"content": []any{map[string]any{"type": "text", "text": "Here's the new header, with the logo on the left."}}}))
	th.mu.Lock()
	ref := len(th.events) // the reply's event id
	th.mu.Unlock()
	app, _ := s.routes()
	h := s.userOnly(app)
	call := func(login, method, path, body string) (int, string) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = "100.64.0.9:5555" // via tailscale serve
		r.Host = "mac.tail1.ts.net"
		r.Header.Set("Tailscale-User-Login", login)
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		b, _ := io.ReadAll(w.Result().Body)
		return w.Code, string(b)
	}
	friend := "sam@github"

	if code, _ := call(friend, "GET", "/api/threads/t1", ""); code != 403 {
		t.Fatalf("a stranger got %d", code)
	}
	if code, body := call("me@github", "POST", "/api/members", `{"login":"sam@github","name":"Sam"}`); code != 200 {
		t.Fatalf("add member: %d %s", code, body)
	}
	if code, body := call(friend, "GET", "/api/me", ""); code != 200 || !strings.Contains(body, `"role":"guest"`) || !strings.Contains(body, `"name":"Sam"`) {
		t.Fatalf("me: %d %s", code, body)
	}
	if code, _ := call(friend, "GET", "/api/threads/t1", ""); code != 404 {
		t.Fatalf("an unshared thread: %d", code)
	}
	if code, body := call(friend, "PUT", "/api/threads/t1/share", `{"login":"sam@github","shared":true}`); code != 403 {
		t.Fatalf("a friend shared a thread: %d %s", code, body)
	}
	if code, body := call("me@github", "PUT", "/api/threads/t1/share", `{"login":"sam@github","shared":true}`); code != 200 {
		t.Fatalf("share: %d %s", code, body)
	}
	code, body := call(friend, "GET", "/api/threads/t1", "")
	if code != 200 || !strings.Contains(body, "the shop screen") || strings.Contains(body, "rv-x-") || strings.Contains(body, "tok") {
		t.Fatalf("the shared thread: %d %s", code, body)
	}
	if code, body := call(friend, "GET", "/api/shared", ""); code != 200 || !strings.Contains(body, "the shop screen") {
		t.Fatalf("shared list: %d %s", code, body)
	}
	for _, p := range []string{"POST /api/threads/t1/messages", "GET /api/pack", "GET /api/threads", "POST /api/threads/t1/wake", "GET /api/members", "POST /api/threads/t1/feedback/x/send"} {
		m, path, _ := strings.Cut(p, " ")
		if code, _ := call(friend, m, path, `{"text":"hi"}`); code != 403 && code != 404 {
			t.Errorf("friend %s: %d", p, code)
		}
	}

	if code, body := call(friend, "POST", "/api/threads/t1/feedback", fmt.Sprintf(`{"text":"the logo feels too small","ref":%d}`, ref)); code != 201 {
		t.Fatalf("feedback: %d %s", code, body)
	}
	fb := lastEvent(t, th, "rux_feedback")
	if fb["name"] != "Sam" || fb["text"] != "the logo feels too small" || !strings.Contains(fb["about"].(string), "new header") {
		t.Fatalf("feedback event %v", fb)
	}
	fid := fb["fid"].(string)

	th.mu.Lock()
	th.meta.Status = "asleep" // the forward queues it and wakes the thread
	th.mu.Unlock()
	s.roxBin = "/nonexistent/rox"
	if code, body := call("me@github", "POST", "/api/threads/t1/feedback/"+fid+"/send", `{}`); code != 202 {
		t.Fatalf("send: %d %s", code, body)
	}
	if code, _ := call("me@github", "POST", "/api/threads/t1/feedback/"+fid+"/send", `{}`); code != 409 {
		t.Fatalf("sent twice: %d", code)
	}
	fr := dialRunner(t, srv, true)
	got := fr.take(t, 2)
	if want := "Feedback from Sam, about your message “Here's the new header"; !strings.HasPrefix(got[1].Text, want) || !strings.Contains(got[1].Text, "> the logo feels too small") {
		t.Fatalf("forwarded %q", got[1].Text)
	}
	if lastEvent(t, th, "rux_feedback_sent")["fid"] != fid {
		t.Fatal("no rux_feedback_sent")
	}

	if code, _ := call("me@github", "DELETE", "/api/members/sam@github", ""); code != 200 {
		t.Fatal("remove member")
	}
	if code, _ := call(friend, "GET", "/api/threads/t1", ""); code != 403 {
		t.Fatalf("a removed friend still gets in: %d", code)
	}
	if len(th.view().Shared) != 0 {
		t.Fatalf("still shared with %v", th.view().Shared)
	}
	_ = http.StatusOK
}

func lastEvent(t *testing.T, th *thread, typ string) map[string]any {
	t.Helper()
	th.mu.Lock()
	defer th.mu.Unlock()
	for i := len(th.events) - 1; i >= 0; i-- {
		var se storedEvent
		json.Unmarshal(th.events[i], &se)
		var e map[string]any
		if json.Unmarshal(se.Ev, &e) == nil && e["type"] == typ {
			return e
		}
	}
	t.Fatalf("no %s event", typ)
	return nil
}
