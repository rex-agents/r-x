package wsdata

// The blocks rux used to draw from fixed code (Fleet, HostMonitor, Pulse, AgentMap, a Table of
// threads…) are presets now: data sources plus plain blocks (web/src/data/presets.ts, carried in
// guide.json's "legacy"). ExpandLegacy rewrites a workspace in place as the web app does: every
// legacy element becomes its preset's elements under the same key, and the preset's sources join
// the workspace's, named after the element. A preset's values read the old element's props with
// {"$prop": name, "default"|"then"/"else"|"map"}; a value that comes out undefined is left out.

import (
	"bytes"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

// Preset is one legacy block's preset.
type Preset struct {
	Type string `json:"type"`
	// When matches only when each prop is one of these values (nil: the prop is absent).
	When     map[string][]any `json:"when,omitempty"`
	Sources  map[string]any   `json:"sources"`
	Root     string           `json:"root"`
	Elements map[string]any   `json:"elements"`
}

// undefined marks a filled value that is left out.
type undefinedT struct{}

var undefined = undefinedT{}

func jsTruthy(v any) bool {
	switch x := v.(type) {
	case nil, undefinedT:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	}
	return true
}

// fill puts the element's props into a preset value.
func fill(v any, props map[string]any) any {
	switch x := v.(type) {
	case []any:
		out := []any{}
		for _, e := range x {
			if y := fill(e, props); y != undefined {
				out = append(out, y)
			}
		}
		return out
	case map[string]any:
		if name, ok := x["$prop"].(string); ok {
			got, has := props[name]
			if !has || got == nil {
				got = undefined
			}
			def, hasDef := x["default"]
			if !hasDef {
				def = undefined
			}
			if m, ok := x["map"].(map[string]any); ok {
				k := ""
				if got != undefined {
					k = Str(got)
				}
				if r, ok := m[k]; ok {
					return r
				}
				return def
			}
			_, hasThen := x["then"]
			_, hasElse := x["else"]
			if hasThen || hasElse {
				pick := "else"
				if jsTruthy(got) {
					pick = "then"
				}
				if r, ok := x[pick]; ok {
					return r
				}
				return undefined
			}
			if got == undefined {
				return def
			}
			return got
		}
		out := map[string]any{}
		for k, e := range x {
			if y := fill(e, props); y != undefined {
				out[k] = y
			}
		}
		return out
	}
	return v
}

func (p Preset) matches(el map[string]any) bool {
	if el["type"] != p.Type {
		return false
	}
	props, _ := el["props"].(map[string]any)
	for k, vals := range p.When {
		v := props[k]
		ok := false
		for _, x := range vals {
			if (x == nil && v == nil) || (x != nil && v != nil && jsonEq(x, v)) {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

var (
	startsLetter = regexp.MustCompile(`^[A-Za-z]`)
	notNameChar  = regexp.MustCompile(`[^A-Za-z0-9_]`)
	dataPath     = regexp.MustCompile(`/(data|sources)/([A-Za-z][A-Za-z0-9_]*)`)
)

// LegacySourceName is the source name for element key k's preset source s: letters, digits and _,
// starting with a letter, at most 32.
func LegacySourceName(k, s string, taken func(string) bool) string {
	base := notNameChar.ReplaceAllString(k, "_")
	if !startsLetter.MatchString(k) {
		base = "x" + base
	}
	cut := 31 - len(s) - 1
	if cut < 0 {
		cut = 0
	}
	if len(base) > cut {
		base = base[:cut]
	}
	name := base + "_" + s
	if len(name) > 32 {
		name = name[:32]
	}
	for i := 2; taken(name); i++ {
		if len(name) > 29 {
			name = name[:29]
		}
		name += itoa(i)
	}
	return name
}

func itoa(i int) string { return Str(float64(i)) }

// rename points /data/<s> and /sources/<s> at the renamed sources.
func rename(v any, names map[string]string) any {
	b, _ := json.Marshal(v)
	text := dataPath.ReplaceAllStringFunc(string(b), func(m string) string {
		g := dataPath.FindStringSubmatch(m)
		if n, ok := names[g[2]]; ok {
			return "/" + g[1] + "/" + n
		}
		return m
	})
	var out any
	json.Unmarshal([]byte(text), &out)
	return out
}

func sortedKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func expandSpec(spec, ws map[string]any, presets []Preset) bool {
	els, _ := spec["elements"].(map[string]any)
	changed := false
	for _, key := range sortedKeys(els) {
		el, ok := els[key].(map[string]any)
		if !ok {
			continue
		}
		var p *Preset
		for i := range presets {
			if presets[i].matches(el) {
				p = &presets[i]
				break
			}
		}
		if p == nil {
			continue
		}
		props, _ := el["props"].(map[string]any)
		if props == nil {
			props = map[string]any{}
		}
		sources, ok := ws["sources"].(map[string]any)
		if !ok {
			sources = map[string]any{}
			ws["sources"] = sources
		}
		names := map[string]string{}
		used := map[string]bool{}
		for _, s := range sortedKeys(p.Sources) {
			n := LegacySourceName(key, s, func(n string) bool { _, in := sources[n]; return in || used[n] })
			names[s], used[n] = n, true
		}
		for _, s := range sortedKeys(p.Sources) {
			d, _ := fill(p.Sources[s], props).(map[string]any)
			if f, ok := d["from"].(string); ok && names[f] != "" {
				d["from"] = names[f]
			}
			sources[names[s]] = d
		}
		kid := func(k string) string {
			if k == p.Root {
				return key
			}
			return key + "__" + k
		}
		for _, k := range sortedKeys(p.Elements) {
			e, _ := rename(fill(p.Elements[k], props), names).(map[string]any)
			if kids, ok := e["children"].([]any); ok {
				for i, c := range kids {
					kids[i] = kid(Str(c))
				}
			}
			if slots, ok := e["slots"].(map[string]any); ok {
				for _, v := range slots {
					if kids, ok := v.([]any); ok {
						for i, c := range kids {
							kids[i] = kid(Str(c))
						}
					}
				}
			}
			if v, ok := el["visible"]; ok && k == p.Root {
				e["visible"] = v
			}
			els[kid(k)] = e
		}
		changed = true
	}
	return changed
}

// HasExpression reports whether v holds a json-render expression anywhere ({"$state": …},
// {"$item": …}, {"$computed": …}…).
func HasExpression(v any) bool {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			if HasExpression(e) {
				return true
			}
		}
	case map[string]any:
		for k, e := range x {
			if strings.HasPrefix(k, "$") || HasExpression(e) {
				return true
			}
		}
	}
	return false
}

func specsOf(v any, out *[]map[string]any) {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			specsOf(e, out)
		}
	case map[string]any:
		_, root := x["root"].(string)
		_, els := x["elements"].(map[string]any)
		if root && els {
			*out = append(*out, x)
			return
		}
		for _, k := range sortedKeys(x) {
			if k != "sources" && k != "theme" {
				specsOf(x[k], out)
			}
		}
	}
}

// ExpandLegacy expands a workspace's legacy blocks in place; it reports whether anything changed.
func ExpandLegacy(ws map[string]any, presets []Preset) bool {
	if ws == nil || len(presets) == 0 {
		return false
	}
	var specs []map[string]any
	specsOf(ws, &specs)
	changed := false
	for _, s := range specs {
		if expandSpec(s, ws, presets) {
			changed = true
		}
	}
	return changed
}

// NeedsExpanding is a quick check: does the JSON name a legacy block type at all?
func NeedsExpanding(b []byte, presets []Preset) bool {
	for _, p := range presets {
		if strings.Contains(string(b), `"`+p.Type+`"`) {
			return true
		}
	}
	return false
}

// ExpandWorkspacesJSON expands the legacy blocks of a JSON list of workspaces; it returns the
// input itself when nothing changed.
func ExpandWorkspacesJSON(raw json.RawMessage, presets []Preset) json.RawMessage {
	if !NeedsExpanding(raw, presets) {
		return raw
	}
	var ws []any
	if json.Unmarshal(raw, &ws) != nil {
		return raw
	}
	changed := false
	for _, w := range ws {
		if m, ok := w.(map[string]any); ok && ExpandLegacy(m, presets) {
			changed = true
		}
	}
	if !changed {
		return raw
	}
	b, _ := json.Marshal(ws)
	return b
}

// ExpandDocJSON expands the legacy blocks of a whole document ({..., "workspaces": [...]}).
func ExpandDocJSON(raw json.RawMessage, presets []Preset) json.RawMessage {
	if !NeedsExpanding(raw, presets) {
		return raw
	}
	var d map[string]json.RawMessage
	if json.Unmarshal(raw, &d) != nil || d["workspaces"] == nil {
		return raw
	}
	ws := ExpandWorkspacesJSON(d["workspaces"], presets)
	if bytes.Equal(ws, d["workspaces"]) {
		return raw
	}
	d["workspaces"] = ws
	b, _ := json.Marshal(d)
	return b
}
