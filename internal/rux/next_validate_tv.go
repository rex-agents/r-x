package rux

// Structure checks for the TV blocks (web/src/render/catalogTv.ts) that a JSON Schema can't
// express. TV blocks belong only in a workspace's adapt.tv design. A TVScreen is a panel's root.
// Dense controls (text fields, toggles, editors) never go in a TVScreen. A TVTabBar has one child
// per tab. Shelves, lists, charts and stat tiles have data (children, items, a live source or a
// value). An alert has at most one cancel button and a way to present it. A button row has at most
// two primary buttons (its own and its TVButton children), and the leaf blocks take no children.
// Slots (wsspec.Element.Slots) count as an element's kids for "inside a TVScreen" and a card's
// parent, so a TVButton in a hero's actions slot sits in the screen like any child. The design library's TV rules: live
// shelves draw the card styles their source has (agent for threads, project pills or tiles for
// projects, a create card only for projects); agent and project cards show one of the six
// statuses; tints are for project tiles; a focus hero has no children and something to follow,
// once per screen; a banner hero has a title; one voice hint per screen; a tab bar's avatar and
// actions are the bar variant's. Messages name the element, so the agent can fix its output.

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// tvBlocks are the catalog's "tv" group (catalogTv.ts TV_BLOCK_NAMES).
var tvBlocks = []string{"TVScreen", "TVTabBar", "TVSection", "TVShelf", "TVCard", "TVStatTile", "TVChart", "TVList", "TVButtonRow", "TVButton", "TVAlert", "TVHero", "TVVoiceHint"}

// tvSignalStatuses are the six statuses an agent or project card shows as a shape and a word.
var tvSignalStatuses = []string{"provisioning", "working", "idle", "waiting", "failed", "done"}

// tvCardStylesFor are the card styles each live shelf source draws (catalogTv.ts cardStyle).
var tvCardStylesFor = map[string][]string{
	"threads":  {"agent", "lockup", "tile"},
	"projects": {"project-pill", "project-tile"},
}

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
		for _, c := range els[k].kids() {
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
	var focusHeroes, voiceHints []string
	featured := 0 // live shelves and agent/project cards a focus hero can follow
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
			Variant     string            `json:"variant"`
			Title       *string           `json:"title"`
			Summary     *string           `json:"summary"`
			Avatar      *string           `json:"avatar"`
			CardStyle   string            `json:"cardStyle"`
			Create      bool              `json:"create"`
			Style       string            `json:"style"`
			Status      *string           `json:"status"`
			Tint        json.RawMessage   `json:"tint"`
			Glyph       *string           `json:"glyph"`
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
			if p.Variant != "bar" && (p.Avatar != nil || set(p.Actions)) {
				probs = append(probs, fmt.Sprintf(`%s: TVTabBar %q: "avatar" and "actions" only show in the bar; set "variant": "bar" or leave them out`, where, k))
			}
		case "TVSection":
			if n == 0 {
				probs = append(probs, fmt.Sprintf("%s: TVSection %q has no children; put its row's blocks inside it", where, k))
			}
		case "TVShelf":
			if p.Source == nil && n == 0 {
				probs = append(probs, fmt.Sprintf(`%s: TVShelf %q has no cards; give it TVCard children or "source": "threads" or "projects"`, where, k))
			}
			if p.Source != nil && n > 0 {
				probs = append(probs, fmt.Sprintf("%s: TVShelf %q has both a source and children; use one", where, k))
			}
			if p.CardStyle != "" {
				if p.Source == nil {
					probs = append(probs, fmt.Sprintf(`%s: TVShelf %q: "cardStyle" styles live cards; give a "source", or set "style" on its TVCard children`, where, k))
				} else if ok := tvCardStylesFor[*p.Source]; ok != nil && !slices.Contains(ok, p.CardStyle) {
					probs = append(probs, fmt.Sprintf(`%s: TVShelf %q: source %q draws %s cards, not %q`, where, k, *p.Source, strings.Join(ok, ", "), p.CardStyle))
				}
			}
			if p.Create && (p.Source == nil || *p.Source != "projects") {
				probs = append(probs, fmt.Sprintf(`%s: TVShelf %q: "create" adds a New project card to "source": "projects" only; for other shelves add a TVCard with "style": "create"`, where, k))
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
			for _, c := range el.Children {
				var cp struct {
					Role string `json:"role"`
				}
				json.Unmarshal(els[c].Props, &cp)
				if els[c].Type != "TVButton" {
					probs = append(probs, fmt.Sprintf("%s: TVButtonRow %q takes no children but TVButtons; %q is a %s", where, k, c, els[c].Type))
				} else if cp.Role == "primary" {
					primary++
				}
			}
			if len(bs) == 0 && n == 0 {
				probs = append(probs, fmt.Sprintf(`%s: TVButtonRow %q has no buttons; give "buttons" or TVButton children`, where, k))
			}
			if primary > 2 {
				probs = append(probs, fmt.Sprintf("%s: TVButtonRow %q has %d primary buttons; keep one or two prominent", where, k, primary))
			}
		case "TVHero":
			if p.Variant == "focus" {
				focusHeroes = append(focusHeroes, k)
				if n > 0 {
					probs = append(probs, fmt.Sprintf(`%s: TVHero %q (variant focus) takes no children; its buttons come from the focused card ("Open thread", "Decide now", "Open project") and "Ask your agent"`, where, k))
				}
			} else if p.Title == nil {
				probs = append(probs, fmt.Sprintf(`%s: TVHero %q has no title; a banner needs one (or use "variant": "focus" to follow the focused card)`, where, k))
			}
		case "TVVoiceHint":
			voiceHints = append(voiceHints, k)
			if !inScreen(k) {
				probs = append(probs, fmt.Sprintf("%s: TVVoiceHint %q is outside a TVScreen; put it inside the screen", where, k))
			}
		case "TVCard":
			agentish := p.Style == "agent" || p.Style == "project-pill" || p.Style == "project-tile"
			if agentish {
				featured++
				if p.Status != nil && !slices.Contains(tvSignalStatuses, *p.Status) {
					probs = append(probs, fmt.Sprintf(`%s: TVCard %q (style %s): status %q isn't a status; use one of %s (it's drawn as a shape and a word, never a color alone)`, where, k, p.Style, *p.Status, strings.Join(tvSignalStatuses, ", ")))
				}
			}
			if p.Style == "create" && p.Status != nil {
				probs = append(probs, fmt.Sprintf(`%s: TVCard %q (style create) has a status; a create card is an action, give it a title (and an icon) only`, where, k))
			}
			if set(p.Tint) && p.Style != "project-tile" {
				probs = append(probs, fmt.Sprintf(`%s: TVCard %q: "tint" colors project tiles only; set "style": "project-tile" or leave it out`, where, k))
			}
		}
		if el.Type == "TVShelf" && p.Source != nil {
			featured++
		}
		if slices.Contains([]string{"TVCard", "TVStatTile", "TVChart", "TVList", "TVButton", "TVAlert", "TVVoiceHint"}, el.Type) && n > 0 {
			probs = append(probs, fmt.Sprintf("%s: %s %q takes no children", where, el.Type, k))
		}
		if el.Type == "TVCard" {
			if pt := els[parent[k]].Type; parent[k] != "" && pt != "TVShelf" && pt != "TVSection" {
				probs = append(probs, fmt.Sprintf("%s: TVCard %q is inside a %s; put cards in a TVShelf (or a TVSection)", where, k, strings.TrimSpace(pt)))
			}
		}
	}
	// Per screen (a TV panel is one TVScreen): one focus hero, with agent cards to follow; one voice hint.
	if len(focusHeroes) > 1 {
		probs = append(probs, fmt.Sprintf("%s: %d TVHeroes follow focus (%s); a screen has one", where, len(focusHeroes), strings.Join(focusHeroes, ", ")))
	}
	if len(focusHeroes) > 0 && featured == 0 {
		probs = append(probs, fmt.Sprintf(`%s: TVHero %q follows focus but there's nothing to follow; add a TVShelf with "source": "threads" or "projects" (or TVCards with style agent or project-*)`, where, focusHeroes[0]))
	}
	if len(voiceHints) > 1 {
		probs = append(probs, fmt.Sprintf("%s: %d TVVoiceHints (%s); a screen has one", where, len(voiceHints), strings.Join(voiceHints, ", ")))
	}
	return probs
}
