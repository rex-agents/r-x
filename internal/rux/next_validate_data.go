package rux

// Structure checks for the data views (web/src/render/catalogData.ts) that their JSON Schemas
// can't express: each block's source and the props that go with it agree (static rows only with
// source static, live filters only with a live source), a static table's rows and sort name its
// columns and its status cells are status words, a DiffView has exactly one of patch and src, a
// folder is watched and a service connected, and none of them takes children.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

func init() {
	registerBlockCheck("data", func(s blockScope) []string { return checkDataBlocks(s.Where, s.Elements) })
}

var dataBlocks = map[string]bool{"Table": true, "Kanban": true, "DiffView": true, "LogStream": true, "HealthPanel": true, "ProcessMonitor": true, "SourcesPanel": true}

// The live tables' column keys (THREAD_COLUMNS and GUEST_COLUMNS in web/src/blocks/dataModel.ts).
var tableColumns = map[string][]string{
	"threads": {"id", "title", "project", "status", "age", "cost"},
	"guests":  {"name", "thread", "status", "cpu", "mem"},
}

var signalStatusWords = map[string]bool{"provisioning": true, "working": true, "idle": true, "waiting": true, "failed": true, "done": true}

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
			source := strp("source")
			if source == "" && has("lanes") {
				source = "static"
			}
			switch {
			case source == "static" && !has("lanes"):
				bad(` has source "static" but no lanes; give lanes [{title, status?, cards: [{title, sub?}]}]`)
			case source != "static" && has("lanes"):
				bad(` has lanes with source %q; lanes are for source "static"`, source)
			}
			if source == "static" {
				for _, f := range []string{"group", "project", "showDone"} {
					if has(f) {
						bad(`: %s is for live threads, not source "static"`, f)
					}
				}
			}
			if strp("group") == "project" && has("project") {
				bad(`: group "project" draws a lane per project; drop project, or group by status to show one project's threads`)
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
		case "HealthPanel":
			off := func(name string) bool { return string(p[name]) == "false" }
			var stats []any
			json.Unmarshal(p["stats"], &stats)
			if off("showHost") && off("showProjects") && len(stats) == 0 {
				bad(" shows only the thread counts with showHost and showProjects off; add stats or turn one back on")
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
	source := strp("source")
	if source == "" {
		source = "threads"
		if has("rows") {
			source = "static"
		}
	}
	var cols []struct {
		Key  string `json:"key"`
		Kind string `json:"kind"`
	}
	json.Unmarshal(p["columns"], &cols)
	known := map[string]bool{}
	if source == "static" {
		switch {
		case len(cols) == 0:
			bad(` has source "static" but no columns; give columns [{key, label, kind?}] and rows`)
		case !has("rows"):
			bad(` has source "static" but no rows`)
		}
		for _, f := range []string{"filter", "project"} {
			if has(f) {
				bad(`: %s is for source "threads"`, f)
			}
		}
		for _, c := range cols {
			if known[c.Key] {
				bad(`: column %q is given twice`, c.Key)
			}
			known[c.Key] = true
		}
		var rows []map[string]any
		json.Unmarshal(p["rows"], &rows)
		for i, r := range rows {
			for _, key := range sortedMapKeys(r) {
				if !known[key] && key != "id" && key != "thread" {
					bad(`: rows[%d] has %q, which no column shows (columns: %s)`, i, key, keyList(known))
					break
				}
			}
			for _, c := range cols {
				if c.Kind != "status" {
					continue
				}
				if s, ok := r[c.Key].(string); ok && !signalStatusWords[s] {
					bad(`: rows[%d].%s is %q; a status column takes provisioning, working, idle, waiting, failed or done`, i, c.Key, s)
				}
			}
		}
	} else {
		if has("rows") {
			bad(` has rows with source %q; rows are for source "static"`, source)
		}
		if source == "guests" && (has("filter") || has("project")) {
			bad(`: filter and project are for source "threads"`)
		}
		for _, k := range tableColumns[source] {
			known[k] = true
		}
		for _, c := range cols {
			if !known[c.Key] {
				bad(`: column %q isn't a %s column (%s)`, c.Key, source, strings.Join(tableColumns[source], ", "))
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
