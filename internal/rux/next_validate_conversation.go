package rux

// Structure checks for the conversation blocks (web/src/render/catalogConversation.ts) that their
// JSON Schemas can't express:
//
//   - none of them takes children;
//   - a Checklist has one source (items, markdown with task lines, or a thread's plan), and only
//     a given list can be ticked (variant checkbox);
//   - an AttachmentCard is static (a title) or live (a thread, for kind pr or thread), and links
//     only to https or an address in this app (#/<workspace>/<route>);
//   - a ThreadInspector lists each section once;
//   - a ConversationHeader's glyph and meta go only on the variants that draw them;
//   - a Composer's @ button is the boxed variant's;
//   - a Conversation peeking at its last messages (limit) can't pin a decision under them.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var conversationBlocks = map[string]bool{
	"Conversation": true, "Chat": true, "LeadChat": true, "AgentSession": true, "Composer": true,
	"ConversationHeader": true, "AttachmentCard": true, "ThreadInspector": true, "Checklist": true, "StatusPill": true,
}

// taskLine is a markdown task-list line: "- [ ] …", "- [x] …", "- [~] …" (in progress), "- [!] …".
var taskLine = regexp.MustCompile(`(?m)^\s*(?:[-*+]|\d+[.)])\s+\[[ xX~!>-]\]\s+\S`)

func init() {
	registerBlockCheck("conversation", func(s blockScope) []string { return checkConversationBlocks(s.Where, s.Elements) })
}

func checkConversationBlocks(where string, els map[string]specElement) []string {
	var probs []string
	keys := make([]string, 0, len(els))
	for k := range els {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	set := func(r json.RawMessage) bool { return len(r) > 0 && string(r) != "null" }
	add := func(format string, a ...any) { probs = append(probs, where+": "+fmt.Sprintf(format, a...)) }
	for _, k := range keys {
		el := els[k]
		if !conversationBlocks[el.Type] {
			continue
		}
		if len(el.Children) > 0 {
			add("%s %q takes no children", el.Type, k)
		}
		var p struct {
			Source   string          `json:"source"`
			Items    json.RawMessage `json:"items"`
			Markdown *string         `json:"markdown"`
			Thread   json.RawMessage `json:"thread"`
			Variant  string          `json:"variant"`
			Kind     string          `json:"kind"`
			Title    json.RawMessage `json:"title"`
			Href     string          `json:"href"`
			Sections []string        `json:"sections"`
			Limit    json.RawMessage `json:"limit"`
			Decision string          `json:"decision"`
			Glyph    json.RawMessage `json:"glyph"`
			Meta     json.RawMessage `json:"meta"`
			Mention  bool            `json:"mention"`
		}
		json.Unmarshal(el.Props, &p)
		switch el.Type {
		case "Checklist":
			given := 0
			for _, b := range []bool{set(p.Items), p.Markdown != nil, set(p.Thread)} {
				if b {
					given++
				}
			}
			src := p.Source
			if src == "" {
				switch {
				case set(p.Items):
					src = "items"
				case p.Markdown != nil:
					src = "markdown"
				default:
					src = "plan"
				}
			}
			switch {
			case given > 1:
				add("Checklist %q has more than one source; give items, markdown or thread (a plan), not several", k)
			case src == "items" && !set(p.Items):
				add("Checklist %q has source items but no items", k)
			case src == "markdown" && p.Markdown == nil:
				add("Checklist %q has source markdown but no markdown", k)
			case src == "markdown" && !taskLine.MatchString(*p.Markdown):
				add(`Checklist %q: its markdown has no task lines ("- [ ] …", "- [x] …")`, k)
			}
			if p.Variant == "checkbox" && src == "plan" {
				add("Checklist %q: a thread's plan can't be ticked; use variant card or plain (checkbox is for items or markdown)", k)
			}
		case "AttachmentCard":
			kind := p.Kind
			if kind == "" {
				kind = "link"
			}
			live := set(p.Thread)
			if live && kind != "pr" && kind != "thread" {
				add("AttachmentCard %q: thread is for kind pr (its pull request) or thread (the thread itself), not %s", k, kind)
			}
			if !live && !set(p.Title) {
				add("AttachmentCard %q needs a title (or a thread, for kind pr or thread)", k)
			}
			if p.Href != "" && !strings.HasPrefix(p.Href, "https://") && !strings.HasPrefix(p.Href, "#/") {
				add("AttachmentCard %q: href must be an https URL or an address in this app (#/<workspace>/<route>)", k)
			}
		case "ThreadInspector":
			seen := map[string]bool{}
			for _, s := range p.Sections {
				if seen[s] {
					add("ThreadInspector %q lists section %q twice", k, s)
				}
				seen[s] = true
			}
		case "ConversationHeader":
			v := p.Variant
			if v == "" {
				v = "centered"
			}
			if set(p.Glyph) && v != "channel" && v != "project" {
				add("ConversationHeader %q: glyph is drawn only by the channel and project variants, not %s", k, v)
			}
			if set(p.Meta) && v != "inspector" && v != "lead" {
				add("ConversationHeader %q: meta is drawn only by the inspector and lead variants, not %s", k, v)
			}
		case "Composer":
			if p.Mention && p.Variant != "boxed" {
				add("Composer %q: the @ button (mention) is the boxed variant's", k)
			}
		case "Conversation":
			if set(p.Limit) && p.Decision == "pinned" {
				add("Conversation %q peeks at its last messages (limit) but pins the decision under them; use decision inline or none with a limit", k)
			}
		}
	}
	return probs
}
