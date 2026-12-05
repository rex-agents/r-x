package tuinext

// The host's side of the conversation blocks (termui/blocks_conversation.go): a thread's
// transcript, decoded from the events the model already fetches for its chat view, and what's
// typed in that view's input. termui then draws the conversation with termui/kit (kit.Chat and
// kit.Composer) instead of the chat view's own rendering; keys still go to the chat view, so
// sending, interrupting and history work as before.

import (
	"encoding/json"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/chatview"
	"github.com/rex-agents/r-x/internal/rux/termui"
)

// decoded caches a chat's decoded snapshot by how many events it was decoded from.
type decoded struct {
	n      int
	status string
	snap   harness.Snapshot
}

var transcripts = map[*chatState]decoded{}

// Transcript implements termui.Transcripts.
func (d dataAdapter) Transcript(id string) (termui.Transcript, bool) {
	d.m.shown[id] = true
	cs := d.m.chat(id)
	key := len(cs.events)
	c, ok := transcripts[cs]
	if !ok || c.n != key || c.status != cs.status {
		raw, ts := make([]json.RawMessage, len(cs.events)), make([]int64, len(cs.events))
		for i, e := range cs.events {
			raw[i], ts[i] = e.Ev, e.TS
		}
		c = decoded{n: key, status: cs.status, snap: chatview.DecodeAt(raw, ts).Snapshot(cs.status)}
		transcripts[cs] = c
	}
	return termui.Transcript{Entries: c.snap.Entries, Working: c.snap.Status == harness.Working, Draft: cs.view.Value()}, true
}
