package rux

// Checking the props of blocks an agent writes into a /next workspace. The web build writes each
// block's props as JSON Schema into guide.json (web/src/render/catalog.ts, blockSchemas); the
// schema checks live in wsspec, shared with the terminal renderer (internal/rux/termui), and this
// file adds the checks a schema can't express.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// jsonSchema is the part of JSON Schema the catalog uses (wsspec.Schema).
type jsonSchema = wsspec.Schema

func fmtNum(f float64) string { return wsspec.FmtNum(f) }

// specElement is one element of a panel's json-render spec, as the checks need it.
type specElement struct {
	Type     string              `json:"type"`
	Props    json.RawMessage     `json:"props"`
	Children []string            `json:"children"`
	Slots    map[string][]string `json:"slots"`
}

// kids are an element's children and its slots' elements: everything it draws (parent maps).
func (e specElement) kids() []string {
	return wsspec.Element{Children: e.Children, Slots: e.Slots}.Kids()
}

// ---- Block structure checks, one registration per catalog group ----
//
// Each group's checks live in its own next_validate_<group>.go and register themselves from an
// init func, so groups can be added without editing a shared file:
//
//	func init() {
//		registerBlockCheck("nav", func(s blockScope) []string { return checkNavBlocks(s.Where, s.Elements) })
//	}
//
// checkPanel runs every registered check on every spec it checks (panels, route scenes and
// backdrops, overlays), in registration order: next_validate.go's own first, then the group files
// in file-name order.

// blockScope is what a structure check sees: one spec, where it is, and which device design it
// belongs to.
type blockScope struct {
	Where    string                 // the message prefix, e.g. "Team/threads" or "Team › /t/:thread › scene"
	Root     string                 // the spec's root element key
	Elements map[string]specElement // the spec's elements by key
	Device   string                 // the adapt design: "" for the base panels, else phone, tablet, desktop, tv or terminal
}

type blockCheck struct {
	name  string
	check func(blockScope) []string
}

var blockChecks []blockCheck

// registerBlockCheck adds a group's structure check. name is the group ("tv", "nav"); a name
// registered twice panics, so two files can't silently claim one group.
func registerBlockCheck(name string, check func(blockScope) []string) {
	for _, c := range blockChecks {
		if c.name == name {
			panic("rux: block check " + name + " registered twice")
		}
	}
	blockChecks = append(blockChecks, blockCheck{name, check})
}

// runBlockChecks runs every registered structure check on one spec.
func runBlockChecks(s blockScope) []string {
	var probs []string
	for _, c := range blockChecks {
		probs = append(probs, c.check(s)...)
	}
	return probs
}

func init() {
	registerBlockCheck("splitview", func(s blockScope) []string { return checkSplitViews(s.Where, s.Elements) })
}

// checkElementProps validates one element's props against its block's schema.
func checkElementProps(where, key string, el specElement, schemas map[string]*jsonSchema) []string {
	s := schemas[el.Type]
	if s == nil {
		return nil
	}
	var props any = map[string]any{}
	if len(el.Props) > 0 && string(el.Props) != "null" {
		if err := json.Unmarshal(el.Props, &props); err != nil {
			return []string{fmt.Sprintf("%s: element %q: props must be an object", where, key)}
		}
	}
	if _, ok := props.(map[string]any); !ok {
		return []string{fmt.Sprintf("%s: element %q: %s props must be an object", where, key, el.Type)}
	}
	var probs []string
	s.Validate(props, el.Type, &probs)
	for i := range probs {
		probs[i] = fmt.Sprintf("%s: element %q: %s", where, key, probs[i])
	}
	return probs
}

// checkSplitViews checks what a schema can't say about SplitViews: their children are 2-3
// SplitPanes in sidebar, content, inspector order with one content pane; a pane's tabs match its
// children; side-only props aren't on the content pane; a header action is a button or a menu.
func checkSplitViews(where string, els map[string]specElement) []string {
	var probs []string
	keys := make([]string, 0, len(els))
	for k := range els {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	type paneProps struct {
		Role        *string           `json:"role"`
		Tabs        []json.RawMessage `json:"tabs"`
		Collapsible *bool             `json:"collapsible"`
		Collapsed   *bool             `json:"collapsed"`
		Width       *float64          `json:"width"`
		MinWidth    *float64          `json:"minWidth"`
		MaxWidth    *float64          `json:"maxWidth"`
		Actions     []struct {
			Action json.RawMessage `json:"action"`
			Menu   json.RawMessage `json:"menu"`
		} `json:"actions"`
	}
	parent := map[string]string{}
	for _, k := range keys {
		for _, c := range els[k].kids() {
			parent[c] = k
		}
	}
	rank := map[string]int{"sidebar": 0, "content": 1, "inspector": 2}
	ids := map[string]string{}
	for _, k := range keys {
		el := els[k]
		switch el.Type {
		case "SplitView":
			var vp struct {
				ID *string `json:"id"`
			}
			json.Unmarshal(el.Props, &vp)
			id := "split"
			if vp.ID != nil {
				id = *vp.ID
			}
			if other, dup := ids[id]; dup {
				probs = append(probs, fmt.Sprintf("%s: SplitViews %q and %q share the id %q; give each its own id so their sizes save separately", where, other, k, id))
			}
			ids[id] = k
			n := len(el.Children)
			if n < 2 || n > 3 {
				probs = append(probs, fmt.Sprintf("%s: SplitView %q needs 2 or 3 SplitPane children (sidebar, content, inspector), not %d", where, k, n))
			}
			seen := map[string]string{}
			last := -1
			for i, c := range el.Children {
				ch, ok := els[c]
				if !ok {
					continue // reported as a missing child elsewhere
				}
				if ch.Type != "SplitPane" {
					probs = append(probs, fmt.Sprintf("%s: SplitView %q's child %q is a %s; its children must be SplitPane elements", where, k, c, ch.Type))
					continue
				}
				var pp paneProps
				json.Unmarshal(ch.Props, &pp)
				role := defaultPaneRole(i, n)
				if pp.Role != nil {
					role = *pp.Role
				}
				if r, ok := rank[role]; ok {
					if prev, dup := seen[role]; dup {
						probs = append(probs, fmt.Sprintf("%s: SplitView %q has two %s panes (%q and %q)", where, k, role, prev, c))
					} else if r < last {
						probs = append(probs, fmt.Sprintf("%s: SplitView %q's panes are out of order; put them sidebar, content, inspector", where, k))
					}
					seen[role] = c
					last = max(last, r)
				}
			}
			if _, ok := seen["content"]; !ok && n >= 2 && n <= 3 {
				probs = append(probs, fmt.Sprintf("%s: SplitView %q needs a content pane (role \"content\", or the middle child)", where, k))
			}
		case "SplitPane":
			var pp paneProps
			json.Unmarshal(el.Props, &pp)
			if p, ok := parent[k]; !ok || els[p].Type != "SplitView" {
				probs = append(probs, fmt.Sprintf("%s: SplitPane %q must be a child of a SplitView", where, k))
			} else {
				pv := els[p]
				idx := 0
				for i, c := range pv.Children {
					if c == k {
						idx = i
					}
				}
				role := defaultPaneRole(idx, len(pv.Children))
				if pp.Role != nil {
					role = *pp.Role
				}
				if role == "content" {
					var bad []string
					for name, set := range map[string]bool{"collapsible": pp.Collapsible != nil, "collapsed": pp.Collapsed != nil, "width": pp.Width != nil, "minWidth": pp.MinWidth != nil, "maxWidth": pp.MaxWidth != nil} {
						if set {
							bad = append(bad, name)
						}
					}
					sort.Strings(bad)
					if len(bad) > 0 {
						probs = append(probs, fmt.Sprintf("%s: SplitPane %q is the content pane; %s apply to sidebar and inspector panes only", where, k, strings.Join(bad, ", ")))
					}
				}
			}
			if pp.MinWidth != nil && pp.MaxWidth != nil && *pp.MinWidth > *pp.MaxWidth {
				probs = append(probs, fmt.Sprintf("%s: SplitPane %q: minWidth %s is more than maxWidth %s", where, k, fmtNum(*pp.MinWidth), fmtNum(*pp.MaxWidth)))
			}
			if len(pp.Tabs) > 0 && len(pp.Tabs) != len(el.Children) {
				probs = append(probs, fmt.Sprintf("%s: SplitPane %q has %d tabs but %d children; child N is tab N's content", where, k, len(pp.Tabs), len(el.Children)))
			}
			for i, a := range pp.Actions {
				hasAction, hasMenu := len(a.Action) > 0 && string(a.Action) != "null", len(a.Menu) > 0 && string(a.Menu) != "null"
				if hasAction == hasMenu {
					probs = append(probs, fmt.Sprintf("%s: SplitPane %q: actions[%d] needs exactly one of action or menu", where, k, i))
				}
			}
		}
	}
	return probs
}

func defaultPaneRole(i, n int) string {
	switch {
	case n <= 1:
		return "content"
	case i == 0:
		return "sidebar"
	case i == 1:
		return "content"
	}
	return "inspector"
}
