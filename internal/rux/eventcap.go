package rux

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"unicode/utf8"
)

// Event size. A thread's events are kept in memory (the window, eventlog.go) and written to
// its log, so one event is capped at maxEventBytes. An event over it keeps its shape: its
// longest strings (a tool's output, a file it read) are cut, with a note saying how much, and
// images in it are replaced by a note, until it fits. Files and screenshots a guest shares
// travel separately (assets.go) and aren't affected.

const (
	maxEventBytes = 4 << 20
	// maxStoredLine is the longest events.jsonl line read back whole: an event at the cap
	// and its envelope. Longer lines, from before the cap, load as a short stand-in.
	maxStoredLine = maxEventBytes + 64<<10
	// runnerFrameLimit is the largest websocket message the authority reads from a runner.
	// Runners cap their events (runner.emit), and the authority caps whatever it stores, so
	// this only leaves room for runners from before the cap.
	runnerFrameLimit = 16 << 20
)

// keepHead is how much of a cut string stays.
const keepHead = 16 << 10

// capEvent returns ev, or a copy cut down to at most limit bytes.
func capEvent(ev json.RawMessage, limit int) json.RawMessage {
	if len(ev) <= limit {
		return ev
	}
	d := json.NewDecoder(bytes.NewReader(ev))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return truncatedStandIn(nil, len(ev), limit)
	}
	type cut struct {
		size  int
		apply func() int // makes the cut; returns the bytes it saved, roughly
	}
	var cuts []cut
	var walk func(v any, set func(any))
	walk = func(v any, set func(any)) {
		switch x := v.(type) {
		case map[string]any:
			if x["type"] == "image" {
				if src, ok := x["source"].(map[string]any); ok {
					if data, ok := src["data"].(string); ok && len(data) > 1024 {
						cuts = append(cuts, cut{len(data), func() int {
							clear(x)
							x["type"] = "text"
							x["text"] = fmt.Sprintf("[an image of %s was left out: events are kept under %d MB]", fmtBytes(int64(len(data))), limit>>20)
							return len(data)
						}})
						return
					}
				}
			}
			for k, e := range x {
				walk(e, func(n any) { x[k] = n })
			}
		case []any:
			for i, e := range x {
				walk(e, func(n any) { x[i] = n })
			}
		case string:
			if len(x) > keepHead*2 {
				cuts = append(cuts, cut{len(x), func() int {
					head := x[:keepHead]
					for len(head) > 0 && !utf8.ValidString(head) {
						head = head[:len(head)-1]
					}
					set(head + fmt.Sprintf("\n…[%s left out: events are kept under %d MB]", fmtBytes(int64(len(x)-len(head))), limit>>20))
					return len(x) - len(head)
				}})
			}
		}
	}
	walk(v, func(n any) { v = n })
	sort.SliceStable(cuts, func(i, j int) bool { return cuts[i].size > cuts[j].size })
	est := len(ev)
	for _, c := range cuts {
		if est <= limit-limit/16 {
			break
		}
		est -= c.apply()
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) == nil && b.Len()-1 <= limit {
		return json.RawMessage(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
	}
	top, _ := v.(map[string]any)
	return truncatedStandIn(top, len(ev), limit)
}

// truncatedStandIn replaces an event that can't be cut down: its short top-level fields
// (its type, subtype, ids) and a note.
func truncatedStandIn(top map[string]any, size, limit int) json.RawMessage {
	out := map[string]any{}
	for k, v := range top {
		switch x := v.(type) {
		case string:
			if len(x) <= 256 {
				out[k] = x
			}
		case json.Number, bool, nil:
			out[k] = x
		}
	}
	if _, ok := out["type"]; !ok {
		out["type"] = "rux_truncated"
	}
	out["truncated"] = size
	out["text"] = fmt.Sprintf("[an event of %s was left out: events are kept under %d MB]", fmtBytes(int64(size)), limit>>20)
	b, _ := json.Marshal(out)
	return b
}

// capStoredLine stands in for an events.jsonl line too long to load: head is its start and
// size its length. The stand-in keeps the line's id, time and source.
func capStoredLine(head []byte, size int64) []byte {
	var h eventHead
	if i := bytes.Index(head, []byte(`,"ev":`)); i > 0 {
		json.Unmarshal(append(append([]byte(nil), head[:i]...), '}'), &h)
	}
	b, _ := json.Marshal(storedEvent{ID: h.ID, TS: h.TS, Src: "rux", Ev: ruxEv("rux_truncated", "truncated", size,
		"text", fmt.Sprintf("[an event of %s is too large to show: events are kept under %d MB]", fmtBytes(size), maxEventBytes>>20))})
	return b
}
