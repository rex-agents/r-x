package rux

import (
	"encoding/json"
	"net/http"
	"time"
)

// Where you are in a thread, kept by the authority so every device opens it at the same place:
// the last event you've seen (what's "new" past it), the last reply you've seen (the list's
// unread dot), and where you were scrolled. A sub-agent is a thread of its own, with its own.
type viewState struct {
	Seen      int64     `json:"seen,omitempty"`      // the last event seen
	SeenReply time.Time `json:"seen_reply,omitzero"` // the reply (Replied) last seen
	Ev        int64     `json:"ev,omitempty"`        // the event at the top of the screen
	Off       float64   `json:"off,omitempty"`       // how far its top is above the screen's, px
	Bottom    bool      `json:"bottom,omitempty"`    // scrolled to the end
	At        time.Time `json:"at,omitzero"`         // when the scroll position was saved
}

// handleView is PUT /api/threads/{id}/view (or …/subagents/{sub}/view) {seen, seen_reply, pos,
// ev, off, bottom}: seen marks only move forward (another device may have seen more); the scroll
// position is the latest. GET …/events/page?resume=1 opens at it and returns it as "view".
func (s *server) handleView(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	var req struct {
		viewState
		Pos bool `json:"pos"` // ev, off and bottom are set
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		httpErr(w, 400, "bad view")
		return
	}
	t.mu.Lock()
	// A new value, not changed in place: copies of the meta (taken under the lock, used without
	// it) share the pointer.
	v := &viewState{}
	if t.meta.View != nil {
		*v = *t.meta.View
	}
	v.Seen = max(v.Seen, min(req.Seen, t.lastIDLocked()))
	if req.SeenReply.After(v.SeenReply) {
		v.SeenReply = req.SeenReply
	}
	if req.Pos {
		v.Ev, v.Off, v.Bottom, v.At = req.Ev, req.Off, req.Bottom, time.Now()
	}
	t.meta.View = v
	out := *v
	err := t.saveMeta()
	t.mu.Unlock()
	if err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	writeJSONResp(w, 200, out)
}

// resumeFrom is where a page opening at the saved view starts: the first event not yet seen,
// or the one you were scrolled to if that's earlier. 0: no saved view.
func resumeFrom(v *viewState) int64 {
	if v == nil || v.Seen == 0 {
		return 0
	}
	from := v.Seen + 1
	if !v.Bottom && v.Ev > 0 {
		from = min(from, v.Ev)
	}
	return from
}
