package rux

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// Slim events (?slim=1 on /events and /events/page) are what the web app reads: a long thread's
// events are mostly what it never shows. A tool result carries its output twice (the second
// copy, tool_use_result, is for claude's own bookkeeping), the screenshots an agent looked at
// are base64 inside it, and claude's system events (thinking token counts, task notices) come by
// the thousand. Slim leaves out the system events but init, drops tool_use_result and turns each
// image into a link (GET …/events/{ev}/img/{n}) the page loads when it scrolls into view. On a
// 53 MB thread that's under a megabyte.

// slimEvent is a stored event (storedEvent JSON) as the web app wants it: base is the thread's
// URL (/api/threads/ID, or …/subagents/SUB) for image links. keep is false for events it skips.
func slimEvent(line json.RawMessage, base string) (out json.RawMessage, keep bool) {
	if bytes.Contains(line, []byte(`"type":"rux_gap"`)) {
		return nil, false // a placeholder for an event lost to a failed write (storage.go)
	}
	// Cheap checks first: most events need nothing.
	big := bytes.Contains(line, []byte(`"tool_use_result"`)) || bytes.Contains(line, []byte(`"base64"`))
	sys := bytes.Contains(line, []byte(`"type":"system"`))
	if !big && !sys {
		return line, true
	}
	var se struct {
		ID  int64                      `json:"id"`
		TS  int64                      `json:"ts"`
		Src string                     `json:"src"`
		Ev  map[string]json.RawMessage `json:"ev"`
	}
	if json.Unmarshal(line, &se) != nil || se.Ev == nil {
		return line, true
	}
	var typ, sub string
	json.Unmarshal(se.Ev["type"], &typ)
	json.Unmarshal(se.Ev["subtype"], &sub)
	if typ == "system" && sub != "init" {
		return nil, false
	}
	if !big {
		return line, true
	}
	delete(se.Ev, "tool_use_result")
	if raw, ok := se.Ev["message"]; ok && bytes.Contains(raw, []byte(`"base64"`)) {
		var msg map[string]json.RawMessage
		if json.Unmarshal(raw, &msg) == nil {
			var content []map[string]json.RawMessage
			if json.Unmarshal(msg["content"], &content) == nil {
				n := 0
				for _, part := range content {
					var parts []map[string]any
					if json.Unmarshal(part["content"], &parts) != nil {
						continue
					}
					for _, p := range parts {
						src, _ := p["source"].(map[string]any)
						if p["type"] != "image" || src == nil || src["type"] != "base64" {
							continue
						}
						p["source"] = map[string]any{"type": "url", "media_type": src["media_type"],
							"url": fmt.Sprintf("%s/events/%d/img/%d", base, se.ID, n)}
						n++
					}
					part["content"], _ = json.Marshal(parts)
				}
				msg["content"], _ = json.Marshal(content)
				se.Ev["message"], _ = json.Marshal(msg)
			}
		}
	}
	b, err := json.Marshal(se)
	if err != nil {
		return line, true
	}
	return b, true
}

// slimBase is the thread URL an /events or /events/page request was made under.
func slimBase(r *http.Request) string {
	p := strings.TrimSuffix(r.URL.Path, "/page")
	return strings.TrimSuffix(p, "/events")
}

// eventImages are the base64 images in a stored event's tool results, in order.
func eventImages(line json.RawMessage) (out []struct{ Mime, Data string }) {
	var se struct {
		Ev struct {
			Message struct {
				Content []struct {
					Content json.RawMessage `json:"content"`
				} `json:"content"`
			} `json:"message"`
		} `json:"ev"`
	}
	if json.Unmarshal(line, &se) != nil {
		return nil
	}
	for _, part := range se.Ev.Message.Content {
		var parts []struct {
			Type   string `json:"type"`
			Source struct {
				Type      string `json:"type"`
				MediaType string `json:"media_type"`
				Data      string `json:"data"`
			} `json:"source"`
		}
		if json.Unmarshal(part.Content, &parts) != nil {
			continue
		}
		for _, p := range parts {
			if p.Type == "image" && p.Source.Type == "base64" {
				out = append(out, struct{ Mime, Data string }{p.Source.MediaType, p.Source.Data})
			}
		}
	}
	return out
}

// handleEventImage is GET /api/threads/{id}/events/{ev}/img/{n}: an image from a tool result.
func (s *server) handleEventImage(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	ev, err1 := strconv.ParseInt(r.PathValue("ev"), 10, 64)
	n, err2 := strconv.Atoi(r.PathValue("n"))
	t.mu.Lock()
	var line json.RawMessage
	if err1 == nil && ev >= 1 && ev <= int64(len(t.events)) {
		line = t.events[ev-1]
	}
	t.mu.Unlock()
	imgs := eventImages(line)
	if err2 != nil || n < 0 || n >= len(imgs) {
		httpErr(w, 404, "no such image")
		return
	}
	mime := imgs[n].Mime
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		httpErr(w, 415, "not an image")
		return
	}
	data, err := base64.StdEncoding.DecodeString(imgs[n].Data)
	if err != nil {
		httpErr(w, 500, "bad image data")
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable") // an event never changes
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(data)
}
