package rux

// Structure checks for the system-layer blocks (web/src/render/catalogSystem.ts) that their JSON
// Schemas can't express: Backdrop, Notification, Help, PresenceStack, SourceChip, AgentCursor and
// Form take no children; a Backdrop's glyphs are tile letters (one or two); a Notification's
// action keys are single, distinct, non-digit characters (digits answer decisions); a Form's
// choice fields have choices, a read-only field shows a value, a toggle has none, and its binds
// are distinct state paths. Messages name the element, so the agent can fix its output.

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// systemBlocks are the catalog's system group (catalogSystem.ts SYSTEM_BLOCKS).
var systemBlocks = []string{"Backdrop", "Notification", "Help", "PresenceStack", "SourceChip", "AgentCursor", "Form"}

func init() {
	registerBlockCheck("system", func(s blockScope) []string { return checkSystemBlocks(s.Where, s.Elements) })
}

func checkSystemBlocks(where string, els map[string]specElement) []string {
	var probs []string
	keys := make([]string, 0, len(els))
	for k := range els {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	add := func(f string, a ...any) { probs = append(probs, where+": "+fmt.Sprintf(f, a...)) }
	for _, k := range keys {
		el := els[k]
		if !slices.Contains(systemBlocks, el.Type) {
			continue
		}
		if len(el.Children) > 0 {
			add("%s %q takes no children", el.Type, k)
		}
		switch el.Type {
		case "Backdrop":
			var p struct {
				Glyphs []string `json:"glyphs"`
			}
			json.Unmarshal(el.Props, &p)
			for i, g := range p.Glyphs {
				if n := utf8.RuneCountInString(strings.TrimSpace(g)); n < 1 || n > 2 {
					add("Backdrop %q: glyphs[%d] %q should be one or two letters (a workspace's tile, like \"MS\")", k, i, g)
				}
			}
		case "Notification":
			var p struct {
				Actions []struct {
					Label string `json:"label"`
					Key   string `json:"key"`
				} `json:"actions"`
			}
			json.Unmarshal(el.Props, &p)
			seen := map[string]bool{}
			for i, a := range p.Actions {
				if a.Key == "" {
					continue
				}
				switch {
				case utf8.RuneCountInString(a.Key) != 1:
					add("Notification %q: actions[%d].key %q should be one character, like \"o\"", k, i, a.Key)
				case a.Key[0] >= '0' && a.Key[0] <= '9':
					add("Notification %q: actions[%d].key %q is a digit; digits answer decisions, use a letter", k, i, a.Key)
				case seen[strings.ToLower(a.Key)]:
					add("Notification %q: two actions use the key %q", k, a.Key)
				}
				seen[strings.ToLower(a.Key)] = true
			}
		case "Form":
			var p struct {
				Fields []struct {
					Label   string            `json:"label"`
					Kind    string            `json:"kind"`
					Bind    string            `json:"bind"`
					Value   *string           `json:"value"`
					Options []json.RawMessage `json:"options"`
				} `json:"fields"`
			}
			json.Unmarshal(el.Props, &p)
			if len(p.Fields) == 0 {
				add("Form %q has no fields; give 1-10", k)
			}
			binds := map[string]bool{}
			for i, f := range p.Fields {
				name := fmt.Sprintf("fields[%d]", i)
				if f.Label != "" {
					name += fmt.Sprintf(" (%q)", f.Label)
				}
				switch f.Kind {
				case "segmented", "select":
					if len(f.Options) < 2 {
						add("Form %q: %s is a %s; give it at least 2 options", k, name, f.Kind)
					}
				case "readonly":
					if f.Value == nil || *f.Value == "" {
						add("Form %q: %s is read-only; give the value it shows", k, name)
					}
				case "toggle":
					if len(f.Options) > 0 {
						add("Form %q: %s is a toggle; it takes no options (it's on or off)", k, name)
					}
				}
				if f.Bind == "" {
					continue
				}
				if !strings.HasPrefix(f.Bind, "/") {
					add("Form %q: %s binds %q; a bind is a state path starting with \"/\", like \"/new/model\"", k, name, f.Bind)
				}
				if binds[f.Bind] {
					add("Form %q: two fields bind %q", k, f.Bind)
				}
				binds[f.Bind] = true
			}
		}
	}
	return probs
}
