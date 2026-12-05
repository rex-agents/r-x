package rux

// Structure checks for the signal blocks (web/src/render/catalogSignals.ts) that their JSON
// Schemas can't express: a Decision is either live (a thread) or static (a question with options),
// never offers a merge (options may open a PR; nothing merges from a decision); a StatusBadge or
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
			Options  []struct {
				Label  any `json:"label"`
				Detail any `json:"detail"`
			} `json:"options"`
		}
		json.Unmarshal(el.Props, &p)
		switch el.Type {
		case "Decision":
			static := set(p.Question)
			switch {
			case static && set(p.Thread):
				probs = append(probs, fmt.Sprintf("%s: Decision %q has both a question and a thread; give question and options (static) or thread (live), not both", where, k))
			case static && len(p.Options) == 0:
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
