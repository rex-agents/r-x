package chatview

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/harness"
)

// Data is a thread's stored events decoded into transcript entries, with the totals the
// title line uses.
type Data struct {
	Entries []harness.Entry
	Files   []string
	MS      int64
	Turns   int64
	Cost    float64
}

// workerName names the agent a "[rux] worker ID ("name") ..." message comes from.
var workerName = regexp.MustCompile(`^worker \S+ \("(.*?)"\)`)

// Decode turns a thread's stored events (the "ev" of each record of GET
// /api/threads/{id}/events) into transcript entries. Claude Code's stream-json goes through
// the harness's parser; rux's own events become user, note, ui and error entries.
func Decode(evs []json.RawMessage) Data { return DecodeAt(evs, nil) }

// DecodeAt is Decode with each event's time (unix ms, as stored): an entry's At is when the
// event that started it was posted.
func DecodeAt(evs []json.RawMessage, ts []int64) Data {
	var d Data
	var r harness.Replay
	announced := map[string]bool{} // message ids the runner has handed to the agent
	for i, raw := range evs {
		if i > 0 && i <= len(ts) && ts[i-1] > 0 { // entries the last event added
			for j := len(r.Entries) - 1; j >= 0 && r.Entries[j].At.IsZero(); j-- {
				r.Entries[j].At = time.UnixMilli(ts[i-1])
			}
		}
		var ev map[string]any
		if json.Unmarshal(raw, &ev) != nil {
			continue
		}
		str := func(k string) string { s, _ := ev[k].(string); return s }
		num := func(k string) float64 { f, _ := ev[k].(float64); return f }
		switch str("type") {
		case "rux_feedback": // a friend's note (members.go); the agent doesn't see it
			about := ""
			if a := str("about"); a != "" {
				about = " (on " + a + ")"
			}
			r.Add(harness.Entry{Kind: "note", UI: str("fid"), Text: "💬 " + cmpOr(str("name"), str("login")) + about + ": " + str("text") + " · send it on from the web app"})
		case "rux_feedback_sent":
			for i := range r.Entries {
				if r.Entries[i].Kind == "note" && r.Entries[i].UI == str("fid") {
					r.Entries[i].Text = strings.TrimSuffix(r.Entries[i].Text, " · send it on from the web app") + " · ✓ sent to the agent"
				}
			}
		case "rux_queued":
			// Sent, not yet handed to the agent (a wake or a turn away): shown until its rux_user.
			if mid := str("mid"); mid != "" && !announced[mid] {
				r.Add(harness.Entry{Kind: "user", From: "you", Text: str("text"), UI: mid, Queued: true, Files: attachedFiles(ev)})
			}
		case "rux_user":
			if mid := str("mid"); mid != "" {
				announced[mid] = true
				for i, e := range r.Entries {
					if e.Kind == "user" && e.Queued && e.UI == mid {
						r.Entries = append(r.Entries[:i:i], r.Entries[i+1:]...)
						break
					}
				}
			}
			text, from := str("text"), "you"
			if rest, ok := strings.CutPrefix(text, "[rux] "); ok {
				text, from = rest, "rux"
				if m := workerName.FindStringSubmatch(rest); m != nil {
					from = m[1]
				}
			}
			r.Add(harness.Entry{Kind: "user", From: from, Text: text, Files: attachedFiles(ev)})
		case "rux_imported": // a turn the guest reported that rux didn't queue (typed in a native session)
			from := "guest"
			if str("via") == "native" {
				from = "native session"
			}
			r.Add(harness.Entry{Kind: "note", Text: "⇄ " + from + ": " + str("text")})
		case "rux_error":
			r.Add(harness.Entry{Kind: "error", Text: str("text")})
		case "rux_asset":
			if quiet, _ := ev["quiet"].(bool); !quiet {
				d.Files = append(d.Files, str("name"))
				r.Add(harness.Entry{Kind: "note", Text: "▤ " + cmpOr(str("caption"), str("name"))})
			}
		case "rux_agent":
			switch str("op") {
			case "result":
				name := cmpOr(str("name"), "Agent")
				spec, _ := json.Marshal(map[string]any{"root": "result", "elements": map[string]any{
					"result":  map[string]any{"type": "Card", "props": map[string]string{"title": name + " reported its result"}, "children": []string{"summary"}},
					"summary": map[string]any{"type": "Text", "props": map[string]string{"text": str("text")}},
				}})
				r.Add(harness.Entry{Kind: "ui", Text: string(spec)})
			case "message":
				r.Add(harness.Entry{Kind: "note", Text: cmpOr(str("from"), "you") + " → " + str("to") + ": " + str("text")})
			}
		case "rux_ui":
			spec, _ := json.Marshal(ev["spec"])
			ask, _ := ev["ask"].(bool)
			r.Add(harness.Entry{Kind: "ui", UI: str("ui"), Label: str("title"), Text: string(spec), Ask: ask})
		case "rux_ui_answer":
			for i := len(r.Entries) - 1; i >= 0; i-- {
				if r.Entries[i].Kind == "ui" && r.Entries[i].UI == str("ui") {
					r.Entries[i].Result = cmpOr(str("action"), "submit")
					break
				}
			}
		case "rux_interrupt":
			r.Add(harness.Entry{Kind: "note", Text: "Interrupted"})
		case "rux_native":
			if note := nativeNote(ev); note != "" {
				r.Add(harness.Entry{Kind: "note", Text: note})
			}
		case "rux_native_held":
			r.Add(harness.Entry{Kind: "note", Text: "⇄ message held until the native session is handed back"})
		case "rux_guest_lost":
			r.Add(harness.Entry{Kind: "note", Text: "guest gone · the next message starts a new one"})
		case "rux_asleep":
			r.Add(harness.Entry{Kind: "note", Text: "asleep · the guest is stopped until the next message"})
		case "result":
			d.MS += int64(num("duration_ms"))
			d.Turns += int64(num("num_turns"))
			d.Cost += num("total_cost_usd")
		default:
			r.Event(ev)
		}
	}
	if n := len(evs); n > 0 && n <= len(ts) && ts[n-1] > 0 {
		for j := len(r.Entries) - 1; j >= 0 && r.Entries[j].At.IsZero(); j-- {
			r.Entries[j].At = time.UnixMilli(ts[n-1])
		}
	}
	d.Entries = r.Entries
	return d
}

// StatusOf maps an authority thread status to the harness status the view draws.
func StatusOf(status string) harness.Status {
	switch status {
	case "running":
		return harness.Working
	case "starting", "waking":
		return harness.Starting
	case "failed":
		return harness.Failed
	case "asleep", "sleeping", "lost", "destroyed", "archived":
		return harness.Stopped
	}
	return harness.Waiting
}

// Snapshot is what the transcript renderer draws for a thread (or sub-agent) with the given
// authority status.
func (d Data) Snapshot(status string) harness.Snapshot {
	snap := harness.Snapshot{Entries: append([]harness.Entry(nil), d.Entries...), Status: StatusOf(status)}
	switch snap.Status {
	case harness.Working:
		snap.Detail = "thinking"
		for _, e := range snap.Entries {
			if e.Kind == "tool" && e.Running {
				snap.Detail = e.Tool + " " + e.Label
			}
		}
	case harness.Starting:
		snap.Detail = status
	}
	if snap.Status != harness.Working {
		for i := range snap.Entries {
			snap.Entries[i].Running = false // no result is coming for these
		}
	}
	return snap
}

// StatsLine is the totals shown next to the title: "3 turns · 12s".
func (d Data) StatsLine() string {
	var bits []string
	if d.Turns > 0 {
		bits = append(bits, fmt.Sprintf("%d turns", d.Turns))
	}
	if d.MS > 0 {
		bits = append(bits, fmt.Sprintf("%ds", d.MS/1000))
	}
	return strings.Join(bits, " · ")
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// nativeNote describes a native handoff event (rux agent --native), or "" for none worth showing.
func nativeNote(ev map[string]any) string {
	str := func(k string) string { s, _ := ev[k].(string); return s }
	switch str("state") {
	case "handed_off":
		if already, _ := ev["already"].(bool); already {
			return ""
		}
		return "⇄ opened in " + harnessName(str("harness")) + " (session " + str("session") + "); messages wait until it's handed back"
	case "released":
		if already, _ := ev["already"].(bool); already {
			return ""
		}
		note := "⇄ handed back to rux"
		if n, _ := ev["imported"].(float64); n > 0 {
			note += fmt.Sprintf(" · %d native messages above", int(n))
		}
		return note
	case "busy", "error", "attached":
		return "⇄ not opened natively: " + str("error")
	}
	return ""
}

func harnessName(h string) string {
	switch h {
	case "claude":
		return "Claude Code"
	case "codex":
		return "Codex"
	}
	return cmpOr(h, "its harness")
}

// attachedFiles are a rux_user or rux_queued event's attachments, a line each (Entry.Files): the
// images by name (their URL's file, without the shared-files number) and the other files
// as "name · size".
func attachedFiles(ev map[string]any) string {
	var out []string
	imgs, _ := ev["images"].([]any)
	for _, u := range imgs {
		s, _ := u.(string)
		if s == "" {
			continue
		}
		name := s[strings.LastIndexByte(s, '/')+1:]
		if un, err := url.PathUnescape(name); err == nil {
			name = un
		}
		if i := strings.IndexByte(name, '-'); i > 0 && strings.Trim(name[:i], "0123456789") == "" {
			name = name[i+1:]
		}
		out = append(out, name)
	}
	files, _ := ev["files"].([]any)
	for _, f := range files {
		m, _ := f.(map[string]any)
		name, _ := m["name"].(string)
		size, _ := m["size"].(float64)
		out = append(out, cmpOr(name, "file")+" · "+humanSize(int64(size)))
	}
	return strings.Join(out, "\n")
}

// humanSize is a file size for people: 512 B, 3 KB, 1.2 MB.
func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}
