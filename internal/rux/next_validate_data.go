package rux

// Structure checks for the data views (web/src/render/catalogData.ts) that their JSON Schemas
// can't express: a Table's columns are distinct and its sort names one, rows it was written with
// (not bound to a source) carry only fields a column shows; a Kanban has groups or lanes, not
// both; a LogStream's source and lines agree; a DiffView has exactly one of patch and src; a
// folder is watched and a service connected; and none of them takes children.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

func init() {
	registerBlockCheck("data", func(s blockScope) []string { return checkDataBlocks(s.Where, s.Elements) })
}

var dataBlocks = map[string]bool{"Table": true, "Kanban": true, "DiffView": true, "LogStream": true, "SourcesPanel": true}

func checkDataBlocks(where string, els map[string]specElement) []string {
	var probs []string
	keys := make([]string, 0, len(els))
	for k := range els {
		if dataBlocks[els[k].Type] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		el := els[k]
		bad := func(format string, a ...any) {
			probs = append(probs, fmt.Sprintf("%s: %s %q", where, el.Type, k)+fmt.Sprintf(format, a...))
		}
		if len(el.Children) > 0 {
			bad(" takes no children")
		}
		var p map[string]json.RawMessage
		json.Unmarshal(el.Props, &p)
		has := func(name string) bool { r, ok := p[name]; return ok && string(r) != "null" }
		strp := func(name string) string { var s string; json.Unmarshal(p[name], &s); return s }
		switch el.Type {
		case "Table":
			checkTable(bad, p, has, strp)
		case "Kanban":
			switch {
			case has("groups") && has("lanes"):
				bad(` has both groups and lanes; groups are a source's {key, count, items}, lanes ones you write: give one`)
			case !has("groups") && !has("lanes"):
				bad(` needs groups (a source with groupBy: {"$state": "/data/<source>"}) or lanes`)
			}
			if has("lanes") {
				for _, f := range []string{"laneOrder", "cardTitle", "cardSubtitle", "cardStatus", "cardId"} {
					if has(f) {
						bad(`: %s reads groups, not lanes you write`, f)
					}
				}
			}
		case "DiffView":
			switch {
			case has("patch") && has("src"):
				bad(" has both patch and src; give one")
			case !has("patch") && !has("src"):
				bad(" needs a patch (a unified diff) or a src (a /api/threads/… file holding one)")
			}
			if has("patch") && !strings.Contains(strp("patch"), "@@") {
				bad(": patch has no hunks (@@ … @@); give git diff output")
			}
		case "LogStream":
			source := strp("source")
			if source == "" && has("lines") {
				source = "static"
			}
			switch {
			case source == "static" && !has("lines"):
				bad(` has source "static" but no lines`)
			case source != "static" && has("lines"):
				bad(` has lines with source %q; lines are for source "static"`, cmpOr(source, "thread"))
			case source == "static" && has("thread"):
				bad(`: thread is for source "thread"; static lines don't follow one`)
			}
			if strp("style") != "run" && has("lines") {
				var lines []struct {
					Step string `json:"step"`
				}
				json.Unmarshal(p["lines"], &lines)
				for i, l := range lines {
					if l.Step != "" {
						bad(`: lines[%d] has a step; steps draw only with style "run"`, i)
						break
					}
				}
			}
		case "SourcesPanel":
			var items []struct {
				Name  string `json:"name"`
				Kind  string `json:"kind"`
				State string `json:"state"`
			}
			json.Unmarshal(p["items"], &items)
			seen := map[string]bool{}
			for i, it := range items {
				switch {
				case it.Kind == "folder" && (it.State == "connected" || it.State == "sign-in"):
					bad(`: items[%d] %q is a folder; a folder is "watching" or "unreachable" (services are "connected" or "sign-in")`, i, it.Name)
				case it.Kind == "service" && it.State == "watching":
					bad(`: items[%d] %q is a service; a service is "connected", "sign-in" or "unreachable" (folders are "watching")`, i, it.Name)
				}
				if seen[it.Kind+"\x00"+it.Name] {
					bad(`: items[%d] %q is listed twice`, i, it.Name)
				}
				seen[it.Kind+"\x00"+it.Name] = true
			}
		}
	}
	return probs
}

func checkTable(bad func(string, ...any), p map[string]json.RawMessage, has func(string) bool, strp func(string) string) {
	if !has("rows") {
		bad(` needs rows: a data source ({"$state": "/data/<source>"}) or rows you write`)
	}
	var cols []struct {
		Key string `json:"key"`
	}
	json.Unmarshal(p["columns"], &cols)
	known := map[string]bool{}
	for _, c := range cols {
		if known[c.Key] {
			bad(`: column %q is given twice`, c.Key)
		}
		known[c.Key] = true
	}
	// Rows written into the spec (not bound to a source) show what the columns name.
	var rows []map[string]any
	if json.Unmarshal(p["rows"], &rows) == nil && len(cols) > 0 {
		for i, r := range rows {
			for _, key := range sortedMapKeys(r) {
				if !known[key] && key != "id" && key != "thread" && (strp("select") == "" || key != strp("select")) {
					bad(`: rows[%d] has %q, which no column shows (columns: %s)`, i, key, keyList(known))
					break
				}
			}
		}
	}
	if s := strp("sort"); s != "" {
		key, _, _ := strings.Cut(s, ":")
		if len(known) > 0 && !known[key] {
			bad(`: sort %q names no column (%s)`, key, keyList(known))
		}
	}
}

func sortedMapKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func keyList(m map[string]bool) string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return strings.Join(ks, ", ")
}
