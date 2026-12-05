package rux

// Structure checks for the navigation and list blocks (web/src/render/catalogNav.ts) that their
// JSON Schemas can't express:
//
//   - leaf blocks (WorkspaceHeader, Rail, PinnedStrip, StatusBar, AgentPath, ThreadList, TreeList,
//     FileExplorer, OptionList) take no children;
//   - a block draws a source or hand-written items, never both (Rail, Sidebar's rail,
//     SidebarSection, PinnedStrip, OptionList, TreeList, AgentPath's thread or path);
//   - a Sidebar is a sidebar: not in a SplitView's content or inspector pane, and the SplitPane
//     holding it has no title (the Sidebar is its header);
//   - a TabStrip with children has one per tab, and its tab ids are distinct;
//   - TreeList source notes isn't served yet, so it needs items; items aren't a thread's files;
//   - an OptionList's value is a list only when it's multi;
//   - a ThreadList's old compact can't contradict its variant.

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
)

func init() {
	registerBlockCheck("nav", func(s blockScope) []string { return checkNavBlocks(s.Where, s.Elements) })
}

var navLeaves = map[string]bool{
	"WorkspaceHeader": true, "Rail": true, "PinnedStrip": true, "StatusBar": true, "AgentPath": true,
	"ThreadList": true, "TreeList": true, "FileExplorer": true, "OptionList": true,
}

// navProps is every nav block's props that the checks read.
type navProps struct {
	Source   json.RawMessage   `json:"source"`
	Items    []json.RawMessage `json:"items"`
	Thread   json.RawMessage   `json:"thread"`
	Path     []json.RawMessage `json:"path"`
	Title    json.RawMessage   `json:"title"`
	Variant  *string           `json:"variant"`
	Compact  *bool             `json:"compact"`
	Multi    *bool             `json:"multi"`
	Value    json.RawMessage   `json:"value"`
	Subtitle json.RawMessage   `json:"subtitle"`
	Branch   json.RawMessage   `json:"branch"`
	Switcher json.RawMessage   `json:"switcher"`
	Rail     *struct {
		Source json.RawMessage   `json:"source"`
		Items  []json.RawMessage `json:"items"`
	} `json:"rail"`
	Tabs []struct {
		ID    *string `json:"id"`
		Label string  `json:"label"`
	} `json:"tabs"`
}

func checkNavBlocks(where string, els map[string]specElement) []string {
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
	set := func(r json.RawMessage) bool { return len(r) > 0 && string(r) != "null" }
	add := func(f string, a ...any) { probs = append(probs, where+": "+fmt.Sprintf(f, a...)) }
	for _, k := range keys {
		el := els[k]
		switch el.Type {
		case "WorkspaceHeader", "Rail", "Sidebar", "SidebarSection", "PinnedStrip", "TabStrip", "StatusBar", "AgentPath", "ThreadList", "TreeList", "FileExplorer", "OptionList":
		default:
			continue
		}
		if navLeaves[el.Type] && len(el.Children) > 0 {
			add("%s %q takes no children", el.Type, k)
		}
		var p navProps
		json.Unmarshal(el.Props, &p)
		both := func(what string) {
			add("%s %q has both a source and items; give one (items replace the source)", what, k)
		}
		switch el.Type {
		case "WorkspaceHeader":
			if p.Variant != nil && *p.Variant == "wordmark" && !set(p.Title) {
				add("WorkspaceHeader %q is a wordmark with no title", k)
			}
			if set(p.Branch) && set(p.Subtitle) {
				add("WorkspaceHeader %q has both a subtitle and branch; branch selected fills the subtitle", k)
			}
			if set(p.Switcher) && p.Variant != nil && *p.Variant == "wordmark" {
				add("WorkspaceHeader %q: a wordmark has no project switcher (use variant bar)", k)
			}
		case "Rail", "SidebarSection", "PinnedStrip", "OptionList":
			if set(p.Source) && len(p.Items) > 0 {
				both(el.Type)
			}
			if el.Type == "OptionList" && !set(p.Source) && len(p.Items) == 0 {
				add("OptionList %q has nothing to pick: give items or a source (workspaces, projects, threads)", k)
			}
			if el.Type == "SidebarSection" && !set(p.Source) && len(p.Items) == 0 && len(el.Children) == 0 && !set(p.Title) {
				add("SidebarSection %q is empty: give a title with children, items or a source", k)
			}
			if el.Type == "OptionList" && set(p.Value) && p.Value[0] == '[' && (p.Multi == nil || !*p.Multi) {
				add("OptionList %q has a list as its value but isn't multi", k)
			}
			if el.Type == "PinnedStrip" {
				leads := 0
				for _, it := range p.Items {
					var pin struct {
						Kind string `json:"kind"`
					}
					json.Unmarshal(it, &pin)
					if pin.Kind == "lead" {
						leads++
					}
				}
				if leads > 1 {
					add("PinnedStrip %q pins the lead %d times; there is one lead", k, leads)
				}
			}
		case "Sidebar":
			if p.Rail != nil && set(p.Rail.Source) && len(p.Rail.Items) > 0 {
				add("Sidebar %q: its rail has both a source and items; give one", k)
			}
			// Only as the pane's child: a Sidebar in one of its slots (a header) isn't its column.
			if pk, ok := parent[k]; ok && els[pk].Type == "SplitPane" && slices.Contains(els[pk].Children, k) {
				role := paneRole(els, parent, pk)
				if role != "sidebar" {
					add("Sidebar %q is in a SplitView's %s pane; put it in the sidebar pane (the first)", k, role)
				}
				var pp struct {
					Title json.RawMessage `json:"title"`
				}
				json.Unmarshal(els[pk].Props, &pp)
				if set(pp.Title) {
					add("Sidebar %q: its SplitPane %q has a title too; leave the pane's title out (the Sidebar is its header)", k, pk)
				}
			}
		case "TabStrip":
			if n := len(el.Children); n > 0 && n != len(p.Tabs) {
				add("TabStrip %q has %d tabs but %d children; give one child per tab, or none", k, len(p.Tabs), n)
			}
			seen := map[string]bool{}
			for _, t := range p.Tabs {
				id := t.Label
				if t.ID != nil {
					id = *t.ID
				}
				if seen[id] {
					add("TabStrip %q has two tabs with the id %q; give each an id", k, id)
				}
				seen[id] = true
			}
		case "AgentPath":
			if set(p.Thread) && len(p.Path) > 0 {
				add("AgentPath %q has both a thread and a path; give one", k)
			}
		case "ThreadList":
			if p.Compact != nil && *p.Compact && p.Variant != nil && *p.Variant != "dense" {
				add("ThreadList %q: compact is the older spelling of variant dense; drop it (variant is %s)", k, *p.Variant)
			}
		case "TreeList":
			src := ""
			json.Unmarshal(p.Source, &src)
			if src == "notes" && len(p.Items) == 0 {
				add("TreeList %q: source notes isn't connected yet; give its items", k)
			}
			if len(p.Items) > 0 && set(p.Thread) {
				add("TreeList %q has items and a thread; a thread's files come from source files, not items", k)
			}
		}
	}
	return probs
}

// paneRole is a SplitPane's role: its role prop, else by its position among its SplitView's
// children (2 panes: sidebar, content; 3: sidebar, content, inspector; 1: content).
func paneRole(els map[string]specElement, parent map[string]string, pane string) string {
	var pp struct {
		Role *string `json:"role"`
	}
	json.Unmarshal(els[pane].Props, &pp)
	if pp.Role != nil {
		return *pp.Role
	}
	sv, ok := parent[pane]
	if !ok {
		return "content"
	}
	kids := els[sv].Children
	if len(kids) <= 1 {
		return "content"
	}
	for i, c := range kids {
		if c == pane {
			switch i {
			case 0:
				return "sidebar"
			case 1:
				return "content"
			}
			return "inspector"
		}
	}
	return "content"
}
