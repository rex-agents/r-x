package rux

// Structure checks for the documents-and-code blocks (web/src/render/catalogDocs.ts): Document,
// Outline, PropertiesCard, SuggestedEdit, CodeEditor, Terminal and RunLog, for what their JSON
// Schemas can't express. Each renders itself, so children never show; every file path must stay
// inside the thread's workspace; a suggested edit must change something; a host terminal belongs
// to no thread; and a run log has at most one step running.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// docPathOK is catalogDocs.ts docPathOK: relative, without ".." segments or backslashes.
func docPathOK(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, `\`) {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

func init() {
	registerBlockCheck("doc", func(s blockScope) []string { return checkDocBlocks(s.Where, s.Elements) })
}

// docBlocks are the group's blocks and what each renders instead of children.
var docBlocks = map[string]string{
	"Document":       "it renders its file",
	"Outline":        "it lists the page's headings",
	"PropertiesCard": "it renders the page's properties",
	"SuggestedEdit":  "it renders its diff",
	"CodeEditor":     "it renders its files",
	"Terminal":       "it renders its shell",
	"RunLog":         "it renders its steps",
}

func checkDocBlocks(where string, els map[string]specElement) []string {
	var probs []string
	keys := make([]string, 0, len(els))
	for k := range els {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		el := els[k]
		why, ok := docBlocks[el.Type]
		if !ok {
			continue
		}
		bad := func(format string, a ...any) {
			probs = append(probs, fmt.Sprintf("%s: %s %q ", where, el.Type, k)+fmt.Sprintf(format, a...))
		}
		if len(el.Children) > 0 {
			bad("takes no children: %s", why)
		}
		var props map[string]any
		_ = json.Unmarshal(el.Props, &props) // a bound value ({"$state": ...}) isn't a string, and is checked when it's used
		if p, ok := props["path"].(string); ok && !docPathOK(p) {
			bad("path %q must be relative to the thread's workspace, without \"..\"", p)
		}
		switch el.Type {
		case "SuggestedEdit":
			before, bOK := props["before"].(string)
			after, aOK := props["after"].(string)
			if bOK && aOK && before == after {
				bad("changes nothing: before and after are the same")
			}
			if bOK && strings.TrimSpace(before) == "" {
				bad("needs the text it replaces in before")
			}
		case "Terminal":
			if t, _ := props["target"].(string); t == "host" {
				if th, _ := props["thread"].(string); th != "" {
					bad("is a host shell, so it can't also name thread %q (use target \"thread\")", th)
				}
			}
		case "RunLog":
			steps, _ := props["steps"].([]any)
			running := 0
			for _, s := range steps {
				if m, _ := s.(map[string]any); m != nil && m["status"] == "running" {
					running++
				}
			}
			if running > 1 {
				bad("has %d steps running: a run log runs one step at a time", running)
			}
		case "CodeEditor":
			if pr, _ := props["presence"].(map[string]any); pr != nil {
				if _, hasPath := props["path"]; !hasPath {
					bad("presence marks lines, so it needs the file they're in (path)")
				}
			}
		case "Document":
			mode, isStr := props["mode"].(string)
			_, bound := props["mode"].(map[string]any)
			if g, _ := props["ghost"].(string); g != "" && !bound && (!isStr || mode != "write") {
				bad("ghost text is a completion offered while writing: set mode \"write\"")
			}
		}
	}
	return probs
}
