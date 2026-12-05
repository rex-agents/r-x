package rux

// Structure checks for the signal blocks (web/src/render/catalogSignals.ts) that their JSON
// Schemas can't express: a Decision is either live (a thread) or static (a question with options,
// or a permission naming its tool), only a permission takes tool, args and risk, it never offers a merge (options may open a PR; nothing merges from a decision); a StatusBadge or
// an AgentMark says what it shows; none of them takes children.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
)

var mergeWord = regexp.MustCompile(`(?i)\bmerg(e|es|ed|ing)\b`)

func init() {
	registerBlockCheck("signals", func(s blockScope) []string { return checkSignalBlocks(s.Where, s.Elements) })
}

func checkSignalBlocks(where string, els map[string]specElement) []string {
	var probs []string
	keys := make([]string, 0, len(els))
	for k := range els {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	set := func(r json.RawMessage) bool { return len(r) > 0 && string(r) != "null" }
	for _, k := range keys {
		el := els[k]
		switch el.Type {
		case "Decision", "StatusBadge", "AgentMark":
		default:
			continue
		}
		if len(el.Children) > 0 {
			probs = append(probs, fmt.Sprintf("%s: %s %q takes no children", where, el.Type, k))
		}
		var p struct {
			Thread   json.RawMessage `json:"thread"`
			Question json.RawMessage `json:"question"`
			Status   json.RawMessage `json:"status"`
			Level    *string         `json:"level"`
			Variant  *string         `json:"variant"`
			Tool     json.RawMessage `json:"tool"`
			Args     json.RawMessage `json:"args"`
			Risk     json.RawMessage `json:"risk"`
			Options  []struct {
				Label  any `json:"label"`
				Detail any `json:"detail"`
			} `json:"options"`
		}
		json.Unmarshal(el.Props, &p)
		switch el.Type {
		case "Decision":
			perm := p.Variant != nil && *p.Variant == "permission"
			if !perm {
				for _, f := range []struct {
					name string
					v    json.RawMessage
				}{{"tool", p.Tool}, {"args", p.Args}, {"risk", p.Risk}} {
					if set(f.v) {
						probs = append(probs, fmt.Sprintf("%s: Decision %q: %s is for variant \"permission\" (a tool asking to run)", where, k, f.name))
					}
				}
			}
			if perm && (set(p.Args) || set(p.Risk)) && !set(p.Tool) && !set(p.Thread) {
				probs = append(probs, fmt.Sprintf("%s: Decision %q: a permission with args or risk needs the tool it asks to call", where, k))
			}
			// Static: a question (with options), or a permission naming its tool (its question and
			// options have defaults: "<source> wants to call a tool", allow once / always / deny).
			static := set(p.Question) || (perm && set(p.Tool))
			switch {
			case static && set(p.Thread):
				probs = append(probs, fmt.Sprintf("%s: Decision %q has both a question and a thread; give question and options (static) or thread (live), not both", where, k))
			case static && !perm && len(p.Options) == 0:
				probs = append(probs, fmt.Sprintf("%s: Decision %q has a question but no options; give 1-9 options (0 always declines)", where, k))
			case !static && len(p.Options) > 0:
				probs = append(probs, fmt.Sprintf("%s: Decision %q has options but no question", where, k))
			}
			for i, o := range p.Options {
				for _, v := range []any{o.Label, o.Detail} {
					if s, ok := v.(string); ok && mergeWord.MatchString(s) {
						probs = append(probs, fmt.Sprintf("%s: Decision %q: options[%d] offers a merge; nothing merges from a decision (an option may open a PR)", where, k, i))
						break
					}
				}
			}
		case "StatusBadge":
			if !set(p.Status) && !set(p.Thread) {
				probs = append(probs, fmt.Sprintf("%s: StatusBadge %q needs a status or a thread", where, k))
			}
		case "AgentMark":
			if p.Level == nil && !set(p.Thread) {
				probs = append(probs, fmt.Sprintf("%s: AgentMark %q needs a level or a thread", where, k))
			}
			if p.Level != nil && (*p.Level == "lead" || *p.Level == "manager") && set(p.Status) {
				probs = append(probs, fmt.Sprintf("%s: AgentMark %q: status is for thread and subagent marks; a %s's mark doesn't show one", where, k, *p.Level))
			}
		}
	}
	return probs
}
