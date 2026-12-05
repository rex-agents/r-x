package rux

// Structure checks for Document, a markdown file in a thread's workspace read as a wiki page or
// written as a note (web/src/render/catalogDocs.ts), that its JSON Schema can't express: it
// renders the file itself, so children never show, and its path must stay inside the workspace.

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

func checkDocBlocks(where string, els map[string]specElement) []string {
	var probs []string
	keys := make([]string, 0, len(els))
	for k := range els {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		el := els[k]
		if el.Type != "Document" {
			continue
		}
		if len(el.Children) > 0 {
			probs = append(probs, fmt.Sprintf("%s: Document %q takes no children: it renders its file", where, k))
		}
		var props map[string]any
		_ = json.Unmarshal(el.Props, &props) // a bound path ({"$state": ...}) isn't a string, and is checked when it's used
		if p, ok := props["path"].(string); ok && !docPathOK(p) {
			probs = append(probs, fmt.Sprintf("%s: Document %q path %q must be relative to the thread's workspace, without \"..\"", where, k, p))
		}
	}
	return probs
}
