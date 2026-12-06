package rux

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/review"
)

// The authority posts the review queue in the thread when a review starts and when its first
// note waits, not once per note; and a worker can't post another thread's queue.
func TestReviewQueueUI(t *testing.T) {
	rig := newReviewRig(t)
	c := http.DefaultClient
	var v reviewView
	if code := rcall(t, c, "POST", rig.app.URL+"/review?thread=t1", agent, `{"port":5173,"title":"Checkout"}`, &v); code != 201 {
		t.Fatalf("start: %d", code)
	}
	rcall(t, c, "POST", rig.app.URL+"/review?thread=t1", agent, `{"port":5173,"title":"Checkout v2"}`, nil) // an update: no new block
	uis := func() []map[string]any { return rig.events("rux_ui") }
	if n := len(uis()); n != 1 {
		t.Fatalf("after start: %d UI blocks", n)
	}
	spec, _ := json.Marshal(uis()[0]["spec"])
	if !strings.Contains(string(spec), `"type":"Reviews"`) || !strings.Contains(string(spec), `"review":"`+v.ID+`"`) {
		t.Fatalf("spec %s", spec)
	}

	sam := map[string]string{"Tailscale-User-Login": "sam@example.com", "Tailscale-User-Name": "Sam"}
	reviewer := jarClient()
	rcall(t, reviewer, "GET", rig.tailnet.URL+review.Prefix+"t/"+v.ID, sam, "", nil)
	note := func(text string) {
		if code := rcall(t, reviewer, "POST", rig.tailnet.URL+review.Prefix+"feedback", sam, `{"kind":"note","comment":"`+text+`"}`, nil); code != 201 {
			t.Fatalf("note: %d", code)
		}
	}
	note("one")
	note("two")
	if n := len(uis()); n != 2 {
		t.Fatalf("after two notes: %d UI blocks, want 2 (one for the first waiting note)", n)
	}
	// Triage empties the queue; the next note shows it again, where the conversation is now.
	var q struct{ Notes []review.Feedback }
	rcall(t, c, "GET", rig.app.URL+"/api/threads/t1/reviews", nil, "", &q)
	for _, n := range q.Notes {
		rcall(t, c, "PATCH", rig.app.URL+"/api/threads/t1/review-notes/"+n.ID, nil, `{"status":"dismissed"}`, nil)
	}
	note("three")
	if n := len(uis()); n != 3 {
		t.Fatalf("after the queue emptied and a note came: %d UI blocks, want 3", n)
	}

	// rux ui: a worker shows its own queue, not another thread's.
	mux := http.NewServeMux()
	mux.HandleFunc("POST /ui", rig.s.handleUIPost)
	post := func(spec string) int {
		req, _ := http.NewRequest("POST", "/ui?thread=t1", strings.NewReader(`{"spec":`+spec+`}`))
		req.Header.Set("Authorization", "Bearer tok")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w.Code
	}
	if code := post(`{"type":"Reviews"}`); code != 201 {
		t.Errorf("own queue: %d", code)
	}
	if code := post(`{"type":"Reviews","props":{"thread":"t1"}}`); code != 201 {
		t.Errorf("own queue by id: %d", code)
	}
	if code := post(`{"type":"Reviews","props":{"thread":"t2"}}`); code != 400 {
		t.Errorf("a worker showing another thread's queue: %d", code)
	}
	if code := post(`{"type":"Reviews","props":{"thread":"../x"}}`); code != 400 {
		t.Errorf("a bad id: %d", code)
	}
	rig.th.mu.Lock()
	rig.th.meta.Kind = "lead"
	rig.th.mu.Unlock()
	if code := post(`{"type":"Reviews","props":{"thread":"t2"}}`); code != 201 {
		t.Errorf("the lead showing a thread's queue: %d", code)
	}
}

func TestReviewsInPrompts(t *testing.T) {
	for _, p := range []agentPrompt{{Role: "lead"}, {Role: "manager", Project: "web"}} {
		if !strings.Contains(p.String(), `{"type": "Reviews", "props": {"thread": "ID"}}`) {
			t.Errorf("%s prompt doesn't say how to show a thread's review queue", p.Role)
		}
	}
	for _, p := range []agentPrompt{{Role: "lead", Local: true}, {Role: "manager", Local: true}} {
		if strings.Contains(p.String(), "Reviews") {
			t.Errorf("local %s prompt mentions Reviews; it has no rux ui", p.Role)
		}
	}
	if !strings.Contains(agentPrompt{}.String(), `{"type": "Reviews"}`) {
		t.Error("a worker isn't told it can show its review queue again")
	}
}
