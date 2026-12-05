package rux

// Structure checks for the TV blocks (web/src/render/catalogTv.ts) that a JSON Schema can't
// express. TV blocks belong only in a workspace's adapt.tv design. A TVScreen is a panel's root.
// Dense controls (text fields, toggles, editors) never go in a TVScreen. A TVTabBar has one child
// per tab. Shelves, lists, charts and stat tiles have data (children, items, a live source or a
// value). An alert has at most one cancel button and a way to present it. A button row has at most
// two primary buttons, and the leaf blocks take no children. Messages name the element, so the
// agent can fix its output.

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// tvBlocks are the catalog's "tv" group (catalogTv.ts TV_BLOCK_NAMES).
var tvBlocks = []string{"TVScreen", "TVTabBar", "TVSection", "TVShelf", "TVCard", "TVStatTile", "TVChart", "TVList", "TVButtonRow", "TVAlert", "TVHero"}

// notOnTV are blocks too dense for a TV screen (catalogTv.ts NOT_ON_TV).
var notOnTV = []string{"TextField", "SearchField", "Slider", "Toggle", "Stepper", "DatePicker", "Picker", "MenuButton", "SegmentedControl", "Chat", "CodeEditor", "Terminal", "FileExplorer", "Document", "NewThread", "ThemeStudio", "AskUI", "SplitView"}

func init() {
	registerBlockCheck("tv", func(s blockScope) []string { return checkTVBlocks(s.Where, s.Root, s.Elements, s.Device == "tv") })
}

func checkTVBlocks(where, root string, els map[string]specElement, tv bool) []string {
	var probs []string
	keys := make([]string, 0, len(els))
	for k := range els {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parent := map[string]string{}
	for _, k := range keys {
		for _, c := range els[k].Children {
			parent[c] = k
		}
	}
	// inScreen: whether an element sits under a TVScreen (cycles are reported elsewhere; cap the walk).
	inScreen := func(k string) bool {
		for i := 0; i < 64 && k != ""; i++ {
			if els[k].Type == "TVScreen" {
				return true
			}
			k = parent[k]
		}
		return false
	}
	set := func(r json.RawMessage) bool { return len(r) > 0 && string(r) != "null" }
	for _, k := range keys {
		el := els[k]
		isTV := slices.Contains(tvBlocks, el.Type)
		if isTV && !tv {
			probs = append(probs, fmt.Sprintf(`%s: %s %q is a TV block; use TV blocks only in the workspace's "adapt": {"tv": ...} design`, where, el.Type, k))
			continue
		}
		if tv && slices.Contains(notOnTV, el.Type) && inScreen(k) {
			probs = append(probs, fmt.Sprintf("%s: %s %q is too dense for a TV screen (text entry, small controls and editors don't work with a remote); leave it out of the TVScreen", where, el.Type, k))
			continue
		}
		if !isTV {
			continue
		}
		var p struct {
			Tabs        []json.RawMessage `json:"tabs"`
			Source      *string           `json:"source"`
			Items       json.RawMessage   `json:"items"`
			Data        []json.RawMessage `json:"data"`
			Labels      []json.RawMessage `json:"labels"`
			Value       json.RawMessage   `json:"value"`
			Live        *string           `json:"live"`
			Actions     json.RawMessage   `json:"actions"`
			Buttons     json.RawMessage   `json:"buttons"`
			TriggerText *string           `json:"triggerLabel"`
			Open        json.RawMessage   `json:"open"`
		}
		json.Unmarshal(el.Props, &p)
		n := len(el.Children)
		switch el.Type {
		case "TVScreen":
			if k != root {
				probs = append(probs, fmt.Sprintf("%s: TVScreen %q must be the panel's root (spec.root); a TV panel is one TVScreen", where, k))
			}
			if n == 0 {
				probs = append(probs, fmt.Sprintf("%s: TVScreen %q has no children; put a TVTabBar or rows of TV blocks inside it", where, k))
			}
		case "TVTabBar":
			if len(p.Tabs) > 0 && len(p.Tabs) != n {
				probs = append(probs, fmt.Sprintf("%s: TVTabBar %q has %d tabs but %d children; child N is tab N's content", where, k, len(p.Tabs), n))
			}
		case "TVSection":
			if n == 0 {
				probs = append(probs, fmt.Sprintf("%s: TVSection %q has no children; put its row's blocks inside it", where, k))
			}
		case "TVShelf":
			if p.Source == nil && n == 0 {
				probs = append(probs, fmt.Sprintf(`%s: TVShelf %q has no cards; give it TVCard children or "source": "threads"`, where, k))
			}
			if p.Source != nil && n > 0 {
				probs = append(probs, fmt.Sprintf("%s: TVShelf %q has both a source and children; use one", where, k))
			}
			for _, c := range el.Children {
				if t := els[c].Type; t != "" && t != "TVCard" {
					probs = append(probs, fmt.Sprintf("%s: TVShelf %q: child %q is a %s; a shelf holds TVCard elements", where, k, c, t))
				}
			}
		case "TVChart":
			if p.Source == nil && len(p.Data) == 0 {
				probs = append(probs, fmt.Sprintf(`%s: TVChart %q has no data; give "data" (and "labels") or a "source"`, where, k))
			}
			if len(p.Labels) > 0 && len(p.Data) > 0 && len(p.Labels) != len(p.Data) {
				probs = append(probs, fmt.Sprintf("%s: TVChart %q has %d labels for %d data points; give one label per point", where, k, len(p.Labels), len(p.Data)))
			}
		case "TVList":
			if p.Source == nil && !set(p.Items) {
				probs = append(probs, fmt.Sprintf(`%s: TVList %q has no rows; give "items" or "source": "threads"`, where, k))
			}
		case "TVStatTile":
			if p.Live == nil && !set(p.Value) {
				probs = append(probs, fmt.Sprintf(`%s: TVStatTile %q has no number; give "value" or "live"`, where, k))
			}
		case "TVAlert":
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
			if cancels > 1 {
				probs = append(probs, fmt.Sprintf("%s: TVAlert %q has %d cancel buttons; give it at most one", where, k, cancels))
			}
			if p.TriggerText == nil && !set(p.Open) {
				probs = append(probs, fmt.Sprintf(`%s: TVAlert %q can't be presented; give "triggerLabel" or bind "open" to state`, where, k))
			}
		case "TVButtonRow":
			var bs []struct {
				Role string `json:"role"`
			}
			json.Unmarshal(p.Buttons, &bs)
			primary := 0
			for _, b := range bs {
				if b.Role == "primary" {
					primary++
				}
			}
			if primary > 2 {
				probs = append(probs, fmt.Sprintf("%s: TVButtonRow %q has %d primary buttons; keep one or two prominent", where, k, primary))
			}
		}
		if slices.Contains([]string{"TVCard", "TVStatTile", "TVChart", "TVList", "TVButtonRow", "TVAlert"}, el.Type) && n > 0 {
			probs = append(probs, fmt.Sprintf("%s: %s %q takes no children", where, el.Type, k))
		}
		if el.Type == "TVCard" {
			if pt := els[parent[k]].Type; parent[k] != "" && pt != "TVShelf" && pt != "TVSection" {
				probs = append(probs, fmt.Sprintf("%s: TVCard %q is inside a %s; put cards in a TVShelf (or a TVSection)", where, k, strings.TrimSpace(pt)))
			}
		}
	}
	return probs
}
