package rux

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/rex-agents/r-x/internal/review"
	"github.com/rex-agents/r-x/internal/rux/uispec"
)

// The review queue in the conversation: a `rux ui` block with the catalog's Reviews component,
// which the app renders live from GET /api/threads/{id}/reviews (notes, screenshots, send, share,
// stop) and the terminal as a summary (docs/rux/review.md).
//
// The authority posts it itself, rather than asking the agent to: the agent ends its turn after
// rux review and isn't running when notes arrive (it mustn't poll), so it can't be the one to say
// "notes are waiting". It's posted when a review starts (so its link, sharing and stop are in the
// thread at once) and when a review's first waiting note arrives after none were waiting; later
// notes join the live block above rather than adding one per note. Agents can still show it any
// time with rux ui (the lead and managers for any thread).

// reviewsUISpec is the spec of a Reviews block for review rid of the thread it's posted in.
func reviewsUISpec(rid string) (json.RawMessage, error) {
	raw, _ := json.Marshal(map[string]any{"root": "q", "elements": map[string]any{
		"q": map[string]any{"type": "Reviews", "props": map[string]any{"review": rid}},
	}})
	return normalizeSpec(raw)
}

// postQueueUI posts review rid's queue in thread t. It has no title of its own: the block heads
// itself ("Review queue", how many notes wait) and names the review.
func postQueueUI(t *thread, rid string) {
	spec, err := reviewsUISpec(rid)
	if err != nil {
		log.Printf("review %s: the queue's UI: %v", rid, err)
		return
	}
	t.event(ruxEv("rux_ui", "ui", "ui-"+randHex(4), "title", "", "ask", false, "spec", spec))
}

// firstWaitingLocked says note nid is the only note of r waiting to be triaged: the queue was
// empty before it arrived. Hold h.mu.
func firstWaitingLocked(r *reviewRec, nid string) bool {
	for _, n := range r.Notes {
		if n.ID != nid && n.Status == review.StatusNew {
			return false
		}
	}
	return true
}

// checkReviewsUI keeps a worker's Reviews blocks to its own queue: the lead and managers show any
// thread's (the user asked them to), but a worker naming another thread would put that thread's
// notes, and its send button, in the wrong conversation.
func checkReviewsUI(t *thread, spec json.RawMessage) error {
	t.mu.Lock()
	kind, id := t.meta.Kind, t.meta.ID
	t.mu.Unlock()
	if kind == "lead" || kind == "manager" {
		return nil
	}
	d, err := uispec.Parse(spec)
	if err != nil {
		return nil // normalizeSpec has already checked it
	}
	for _, e := range d.Elements {
		if e.Type != "Reviews" {
			continue
		}
		if th, ok := e.Props["thread"].(string); ok && th != "" && th != id {
			return fmt.Errorf("Reviews: a thread shows only its own review queue (leave out \"thread\"); thread %q isn't this one", th)
		}
	}
	return nil
}
