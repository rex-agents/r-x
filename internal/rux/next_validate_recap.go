package rux

// Structure checks for ThreadRecap, the daily brief (web/src/render/catalogRecap.ts), that its JSON
// Schema can't express: it renders its own sections and rows from live threads, so children put
// inside it would never show.

import (
	"fmt"
	"sort"
)

func init() {
	registerBlockCheck("recap", func(s blockScope) []string { return checkRecapBlocks(s.Where, s.Elements) })
}

func checkRecapBlocks(where string, els map[string]specElement) []string {
	var probs []string
	keys := make([]string, 0, len(els))
	for k := range els {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if el := els[k]; el.Type == "ThreadRecap" && len(el.Children) > 0 {
			probs = append(probs, fmt.Sprintf("%s: ThreadRecap %q takes no children: it builds its own sections and rows from live threads", where, k))
		}
	}
	return probs
}
