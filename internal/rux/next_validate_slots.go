package rux

// Slots: a block's named parts a workspace replaces with its own elements (web/src/render/slots.tsx).
// A slot must be one the block lists in the guide, and name elements that exist.

import (
	"fmt"
	"sort"
	"strings"
)

func checkSlots(where, key string, el specElement, els map[string]specElement, g *nextGuideFile) []string {
	if len(el.Slots) == 0 {
		return nil
	}
	var probs []string
	names := make([]string, 0, len(el.Slots))
	for n := range el.Slots {
		names = append(names, n)
	}
	sort.Strings(names)
	var known map[string]string
	if g != nil {
		known = g.Slots[el.Type]
	}
	for _, n := range names {
		if g != nil {
			if _, ok := known[n]; !ok {
				have := make([]string, 0, len(known))
				for k := range known {
					have = append(have, k)
				}
				sort.Strings(have)
				msg := fmt.Sprintf("%s: element %q (%s) has no slot %q", where, key, el.Type, n)
				if len(have) > 0 {
					msg += " (its slots: " + strings.Join(have, ", ") + ")"
				} else {
					msg += " (it has no slots)"
				}
				probs = append(probs, msg)
			}
		}
		for _, c := range el.Slots[n] {
			if c == key {
				probs = append(probs, fmt.Sprintf("%s: element %q's slot %q names itself", where, key, n))
			} else if _, ok := els[c]; !ok {
				probs = append(probs, fmt.Sprintf("%s: element %q's slot %q names %q, which isn't in elements", where, key, n, c))
			}
		}
	}
	return probs
}
