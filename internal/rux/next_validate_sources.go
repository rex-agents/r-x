package rux

// Checking a workspace's data sources (web/src/data, internal/rux/wsdata) when an agent writes
// it: each source's fields have the right types, it reads a read guide.json's catalog has (with
// the params it needs) or reshapes a source that exists, and what the specs read from /data and
// /sources, or call with the api action, is there.

import (
	"encoding/json"
	"fmt"
	"sort"

	"github.com/rex-agents/r-x/internal/rux/wsdata"
)

// sourceFieldTypes are a source's fields and their JSON types ("" for any).
var sourceFieldTypes = map[string]string{
	"get": "string", "from": "string", "groupBy": "string", "params": "object", "where": "object",
	"poll": "number", "limit": "number", "first": "boolean", "count": "boolean", "history": "number", "sort": "",
}

func jsonType(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	case map[string]any:
		return "object"
	case []any:
		return "list"
	}
	return "null"
}

func checkSources(name string, w wsWorkspace, g *nextGuideFile) []string {
	var probs []string
	var m *wsdata.Manifest
	if g != nil {
		m = g.Data
	}
	var sources map[string]wsdata.Source
	if len(w.Sources) > 0 {
		var raw map[string]map[string]any
		if err := json.Unmarshal(w.Sources, &raw); err != nil {
			return []string{name + `: "sources" is {"<name>": {"get": "<read>"} or {"from": "<source>"}, ...}`}
		}
		names := make([]string, 0, len(raw))
		for n := range raw {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			keys := make([]string, 0, len(raw[n]))
			for k := range raw[n] {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				want, known := sourceFieldTypes[k]
				got := jsonType(raw[n][k])
				switch {
				case !known:
					probs = append(probs, fmt.Sprintf("%s: source %s: %q isn't a source field (get, params, poll, from, where, sort, limit, groupBy, first, count)", name, n, k))
				case k == "sort" && got != "string" && got != "list":
					probs = append(probs, fmt.Sprintf(`%s: source %s: sort is "field", "field:desc" or a list of them`, name, n))
				case want != "" && got != want:
					probs = append(probs, fmt.Sprintf("%s: source %s: %s is a %s, not a %s", name, n, k, want, got))
				}
			}
		}
		json.Unmarshal(w.Sources, &sources)
		probs = append(probs, m.Problems(sources, name)...)
	}
	if m != nil {
		probs = append(probs, m.CheckRefs(name, map[string]any{"panels": w.Panels, "adapt": w.Adapt, "routes": w.Routes, "overlays": w.Overlays}, sources)...)
	}
	return probs
}
