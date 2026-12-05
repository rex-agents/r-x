package rux

// Structure checks for the HIG blocks (web/src/render/catalogHig.ts) that a JSON Schema can't
// express: a TabView has one child per tab, a PageView 2-10 pages, an Alert at most one cancel
// button, bar and menu buttons do exactly one thing, a search field has somewhere to write, and
// container blocks have children. Messages name the element so the agent can fix its output.

import (
	"encoding/json"
	"fmt"
	"sort"
)

func init() {
	registerBlockCheck("hig", func(s blockScope) []string { return checkHIGBlocks(s.Where, s.Elements) })
}

func checkHIGBlocks(where string, els map[string]specElement) []string {
	var probs []string
	keys := make([]string, 0, len(els))
	for k := range els {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	type bar struct {
		Action json.RawMessage `json:"action"`
		Menu   json.RawMessage `json:"menu"`
	}
	set := func(r json.RawMessage) bool { return len(r) > 0 && string(r) != "null" }
	checkBars := func(k, typ, field string, items []bar) {
		for i, a := range items {
			if set(a.Action) == set(a.Menu) {
				probs = append(probs, fmt.Sprintf("%s: %s %q: %s[%d] needs exactly one of action or menu", where, typ, k, field, i))
			}
		}
	}
	for _, k := range keys {
		el := els[k]
		var p struct {
			Tabs              []json.RawMessage `json:"tabs"`
			Actions           json.RawMessage   `json:"actions"`
			Items             json.RawMessage   `json:"items"`
			SearchPlaceholder *string           `json:"searchPlaceholder"`
			SearchState       *string           `json:"searchState"`
			Min               *float64          `json:"min"`
			Max               *float64          `json:"max"`
		}
		json.Unmarshal(el.Props, &p)
		n := len(el.Children)
		switch el.Type {
		case "TabView":
			if len(p.Tabs) > 0 && len(p.Tabs) != n {
				probs = append(probs, fmt.Sprintf("%s: TabView %q has %d tabs but %d children; child N is tab N's content", where, k, len(p.Tabs), n))
			}
		case "PageView":
			if n < 2 || n > 10 {
				probs = append(probs, fmt.Sprintf("%s: PageView %q needs 2-10 children (one per page), not %d", where, k, n))
			}
		case "Sheet", "NavigationStack", "ListSection", "DisclosureGroup", "ContextMenu":
			if n == 0 {
				probs = append(probs, fmt.Sprintf("%s: %s %q has no children; put its content inside it", where, el.Type, k))
			}
		case "Alert", "ConfirmationDialog":
			var acts []struct {
				Role string `json:"role"`
			}
			json.Unmarshal(p.Actions, &acts)
			cancels := 0
			for _, a := range acts {
				if a.Role == "cancel" {
					cancels++
				}
			}
			if el.Type == "Alert" && cancels > 1 {
				probs = append(probs, fmt.Sprintf("%s: Alert %q has %d cancel buttons; give it at most one", where, k, cancels))
			}
			if el.Type == "ConfirmationDialog" && cancels > 0 {
				probs = append(probs, fmt.Sprintf("%s: ConfirmationDialog %q adds its own Cancel; drop the cancel action (set cancelLabel to rename it)", where, k))
			}
		case "Slider", "Stepper":
			if p.Min != nil && p.Max != nil && *p.Min >= *p.Max {
				probs = append(probs, fmt.Sprintf("%s: %s %q: min %s must be less than max %s", where, el.Type, k, fmtNum(*p.Min), fmtNum(*p.Max)))
			}
		}
		if el.Type == "NavigationStack" {
			var items []bar
			json.Unmarshal(p.Actions, &items)
			checkBars(k, el.Type, "actions", items)
			if p.SearchState != nil && p.SearchPlaceholder == nil {
				probs = append(probs, fmt.Sprintf("%s: NavigationStack %q has searchState but no searchPlaceholder, so no search field shows", where, k))
			}
		}
		if el.Type == "Toolbar" {
			var items []bar
			json.Unmarshal(p.Items, &items)
			checkBars(k, el.Type, "items", items)
		}
		if el.Type == "ListRow" || el.Type == "SegmentedControl" || el.Type == "Toggle" {
			if n > 0 {
				probs = append(probs, fmt.Sprintf("%s: %s %q takes no children", where, el.Type, k))
			}
		}
	}
	return probs
}
