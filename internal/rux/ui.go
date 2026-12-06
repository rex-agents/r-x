package rux

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/rex-agents/r-x/internal/rux/uispec"
)

// Agents show UI in their thread with `rux ui`: a json-render style spec
// (https://json-render.dev) whose element types come from the catalog in uispec,
// rendered by each platform its own way (the web app's web/src/blocks/threadui.tsx, transcript/ui.go). A spec sent with
// --ask is a question: the user's answer goes back to the agent as a message.

// normalizeSpec checks a spec against the catalog and returns its flat form (uispec.Normalize).
func normalizeSpec(raw json.RawMessage) (json.RawMessage, error) { return uispec.Normalize(raw) }

// handleUIPost is on the runner listener: POST /ui?thread=ID with the thread
// token and {"spec": ..., "ask": bool, "title": "..."}.
func (s *server) handleUIPost(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.URL.Query().Get("thread"))
	if t == nil {
		http.Error(w, "forbidden", 403)
		return
	}
	t.mu.Lock()
	tok, gone := t.meta.Token, t.meta.Status == "destroyed"
	t.mu.Unlock()
	if gone || subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")), []byte(tok)) != 1 {
		http.Error(w, "forbidden", 403)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		http.Error(w, "spec too large (2 MB limit; put big data like diffs in files)", 413)
		return
	}
	var req struct {
		Spec  json.RawMessage `json:"spec"`
		Ask   bool            `json:"ask"`
		Title string          `json:"title"`
	}
	if err := json.Unmarshal(body, &req); err != nil || len(req.Spec) == 0 {
		http.Error(w, "expected {\"spec\": ...}", 400)
		return
	}
	spec, err := normalizeSpec(req.Spec)
	if err == nil {
		err = checkReviewsUI(t, spec) // review_ui.go
	}
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	id := "ui-" + randHex(4)
	t.event(ruxEv("rux_ui", "ui", id, "title", clipText(req.Title, 200), "ask", req.Ask, "spec", spec))
	writeJSONResp(w, 201, map[string]string{"ui": id})
}

// handleUIAnswer records the user's answer to a UI block (a form submit or a
// button) and sends it to the thread's agent as a message.
func (s *server) handleUIAnswer(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	var req struct {
		Action string          `json:"action"`
		Params json.RawMessage `json:"params,omitempty"`
		State  json.RawMessage `json:"state,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		httpErr(w, 400, "bad JSON")
		return
	}
	ui := r.PathValue("ui")
	req.Action = cmpOr(strings.TrimSpace(req.Action), "submit")
	t.mu.Lock()
	defer t.mu.Unlock()
	title := ""
	found := false
	note := func(l []byte) bool {
		if !bytes.Contains(l, []byte(`"rux_ui"`)) {
			return true
		}
		var se storedEvent
		if json.Unmarshal(l, &se) != nil {
			return true
		}
		var e struct{ Type, UI, Title string }
		if json.Unmarshal(se.Ev, &e) == nil && e.Type == "rux_ui" && e.UI == ui {
			found, title = true, e.Title
		}
		return true
	}
	for _, l := range t.events {
		note(l)
	}
	if !found && t.evBase > 0 { // an older UI: the log has it
		t.diskReaderLocked().scan(note)
	}
	if !found {
		httpErr(w, 404, "no such UI in this thread")
		return
	}
	if s.answerApproval(ui, req.Action) {
		t.appendLocked("rux", 0, ruxEv("rux_ui_answer", "ui", ui, "action", req.Action))
		writeJSONResp(w, 202, map[string]bool{"ok": true})
		return
	}
	lost := t.meta.Status == "lost"
	if lost && t.meta.SharedGuest {
		httpErr(w, 409, errGuestGone.Error())
		return
	}
	asleep := t.send == nil && asleepStatus(t.meta.Status)
	if t.send == nil && !lost && !asleep {
		httpErr(w, 409, "the thread's runner isn't connected")
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%sThe user answered your UI %s", wakePrefix, ui)
	if title != "" {
		fmt.Fprintf(&b, " (%q)", title)
	}
	fmt.Fprintf(&b, ": action %q", req.Action)
	if len(req.Params) > 0 && string(req.Params) != "null" {
		fmt.Fprintf(&b, ", params %s", req.Params)
	}
	if len(req.State) > 0 && string(req.State) != "null" && string(req.State) != "{}" {
		fmt.Fprintf(&b, "\nform values: %s", req.State)
	}
	if err := t.queueLocked(wireMsg{T: "user", Text: b.String()}); err != nil {
		httpErr(w, 500, "saving the answer: "+err.Error())
		return
	}
	t.appendLocked("rux", 0, ruxEv("rux_ui_answer", "ui", ui, "action", req.Action, "params", req.Params, "state", req.State))
	switch {
	case lost:
		go s.reprovision(t) // waits for t.mu
	case asleep:
		go s.wakeIfAsleep(t) // the answer is queued for when the runner connects
	}
	writeJSONResp(w, 202, map[string]bool{"ok": true})
}
