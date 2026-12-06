package wsspec

// The /next workspace document (web/src/shell/setup.ts, internal/rux/next_workspace.go): an app
// theme and workspaces, each a layout tree of panels whose content is a json-render spec of
// catalog blocks, with optional per-device designs ("adapt").

import (
	"encoding/json"
	"errors"
	"sort"

	"github.com/rex-agents/r-x/internal/rux/wsdata"
)

// Doc is the whole workspace document as the server stores it.
type Doc struct {
	Summary    string                     `json:"summary,omitempty"`
	Theme      json.RawMessage            `json:"theme,omitempty"`
	Workspaces []Workspace                `json:"workspaces"`
	Layouts    map[string]json.RawMessage `json:"layouts,omitempty"` // the browser's panel arrangement
	Splits     map[string]json.RawMessage `json:"splits,omitempty"`  // the browser's SplitView sizes
}

// Workspace is one workspace: its layout tree, panels, own theme and per-device designs.
type Workspace struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
	// Chrome is the app's chrome over the workspace: "app" (the default, also "") draws the app's
	// top bar above it; "none" lets it fill the screen with its own WorkspaceHeader, Rail and
	// StatusBar. Only the lead stays global either way (setup.ts CHROMES).
	Chrome string `json:"chrome,omitempty"`
	// Sources are the live data its specs draw, each at /data/<name> (internal/rux/wsdata).
	Sources map[string]wsdata.Source `json:"sources,omitempty"`
	Layout  Layout                   `json:"layout"`
	Panels  map[string]Panel         `json:"panels"`
	Theme   json.RawMessage          `json:"theme,omitempty"`
	Adapt   map[string]Variant       `json:"adapt,omitempty"`
	// v2: the workspace as a tree of routes (its layout and panels are "/"), and overlays (routes.go).
	Routes   Routes   `json:"routes,omitempty"`
	Overlays Overlays `json:"overlays,omitempty"`
}

// Chromes are the values Workspace.Chrome takes.
var Chromes = []string{"app", "none"}

// ChromeBlocks are the blocks that are a workspace's own chrome; with one of them the app's top bar
// would be a second header (setup.ts CHROME_BLOCKS).
var ChromeBlocks = map[string]bool{"WorkspaceHeader": true, "Rail": true}

// DrawsOwnChrome reports whether any spec of the workspace (its panels, device designs and
// routes) places a WorkspaceHeader or a Rail.
func (w Workspace) DrawsOwnChrome() bool {
	has := func(s Spec) bool {
		for _, el := range s.Elements {
			if ChromeBlocks[el.Type] {
				return true
			}
		}
		return false
	}
	for _, p := range w.Panels {
		if has(p.Spec) {
			return true
		}
	}
	for _, v := range w.Adapt {
		for _, p := range v.Panels {
			if has(p.Spec) {
				return true
			}
		}
	}
	for _, r := range w.Routes {
		if r.Scene != nil && has(*r.Scene) {
			return true
		}
		for _, p := range r.Panels {
			if has(p.Spec) {
				return true
			}
		}
	}
	return false
}

// Variant is a workspace's design for one device.
type Variant struct {
	Layout *Layout          `json:"layout,omitempty"`
	Panels map[string]Panel `json:"panels,omitempty"`
	Theme  json.RawMessage  `json:"theme,omitempty"`
}

// Panel is one tile: a title, an icon and its spec.
type Panel struct {
	Title string `json:"title"`
	Icon  string `json:"icon,omitempty"`
	Spec  Spec   `json:"spec"`
}

// Spec is a flat json-render element map.
type Spec struct {
	Root     string             `json:"root"`
	Elements map[string]Element `json:"elements"`
}

// Element is one element of a spec. Fields json-render knows that the terminal doesn't use are
// kept in Extra, so a spec read and written back loses nothing.
type Element struct {
	Type     string         `json:"type"`
	Props    map[string]any `json:"props,omitempty"`
	Children []string       `json:"children,omitempty"`
	// Slots are named parts of a block a workspace replaces with its own elements (the guide's
	// per-block "slots"); a template slot (Guide.TemplateSlots) is drawn once per row.
	Slots   map[string][]string        `json:"slots,omitempty"`
	Visible any                        `json:"visible,omitempty"`
	On      map[string]any             `json:"on,omitempty"`
	Extra   map[string]json.RawMessage `json:"-"`
}

func (e *Element) UnmarshalJSON(b []byte) error {
	type plain Element
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	var all map[string]json.RawMessage
	json.Unmarshal(b, &all)
	for _, k := range []string{"type", "props", "children", "slots", "visible", "on"} {
		delete(all, k)
	}
	if len(all) > 0 {
		p.Extra = all
	}
	*e = Element(p)
	return nil
}

// Kids are an element's children, then its slots' elements (slot names in order): every element it
// draws, for walks that need parents.
func (e Element) Kids() []string {
	if len(e.Slots) == 0 {
		return e.Children
	}
	out := append([]string{}, e.Children...)
	names := make([]string, 0, len(e.Slots))
	for n := range e.Slots {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		out = append(out, e.Slots[n]...)
	}
	return out
}

func (e Element) MarshalJSON() ([]byte, error) {
	type plain Element
	b, err := json.Marshal(plain(e))
	if err != nil || len(e.Extra) == 0 {
		return b, err
	}
	var m map[string]json.RawMessage
	json.Unmarshal(b, &m)
	for k, v := range e.Extra {
		if _, ok := m[k]; !ok {
			m[k] = v
		}
	}
	return json.Marshal(m)
}

// Layout is a layout node: a panel id, {"tabs": [...]} or {"split", "sizes", "children"}.
type Layout struct {
	Panel    string
	Tabs     []string
	Split    string // "row" or "column"
	Sizes    []float64
	Children []Layout
}

func (l *Layout) UnmarshalJSON(b []byte) error {
	var id string
	if json.Unmarshal(b, &id) == nil {
		*l = Layout{Panel: id}
		return nil
	}
	var n struct {
		Tabs     []string  `json:"tabs"`
		Split    string    `json:"split"`
		Sizes    []float64 `json:"sizes"`
		Children []Layout  `json:"children"`
	}
	if err := json.Unmarshal(b, &n); err != nil {
		return errors.New(`a layout node is "panelId", {"tabs": [...]} or {"split": "row"|"column", "sizes": [...], "children": [...]}`)
	}
	*l = Layout{Tabs: n.Tabs, Split: n.Split, Sizes: n.Sizes, Children: n.Children}
	return nil
}

func (l Layout) MarshalJSON() ([]byte, error) {
	switch {
	case l.Panel != "":
		return json.Marshal(l.Panel)
	case len(l.Tabs) > 0:
		return json.Marshal(map[string]any{"tabs": l.Tabs})
	}
	m := map[string]any{"split": l.Split, "children": l.Children}
	if len(l.Sizes) > 0 {
		m["sizes"] = l.Sizes
	}
	return json.Marshal(m)
}

// Panels lists the panel ids a layout names, in order.
func (l Layout) Panels() []string {
	switch {
	case l.Panel != "":
		return []string{l.Panel}
	case len(l.Tabs) > 0:
		return append([]string{}, l.Tabs...)
	}
	var out []string
	for _, c := range l.Children {
		out = append(out, c.Panels()...)
	}
	return out
}

// Devices are the screens a workspace can have its own design for.
var Devices = []string{"phone", "tablet", "desktop", "tv", "terminal"}

// ForDevice is what a workspace shows on a device (setup.ts forDevice): the variant's layout (or
// the base one) and its panels. A variant with its own layout shows only the panels that layout
// names; variant panels replace base panels of the same id. Theme is the variant's theme tweaks.
func (w Workspace) ForDevice(device string) (Layout, map[string]Panel, json.RawMessage) {
	v, ok := w.Adapt[device]
	if !ok {
		return w.Layout, w.Panels, nil
	}
	all := map[string]Panel{}
	for k, p := range w.Panels {
		all[k] = p
	}
	for k, p := range v.Panels {
		all[k] = p
	}
	if v.Layout == nil {
		return w.Layout, all, v.Theme
	}
	panels := map[string]Panel{}
	for _, id := range v.Layout.Panels() {
		if p, ok := all[id]; ok {
			panels[id] = p
		}
	}
	return *v.Layout, panels, v.Theme
}

// Guide is guide.json, written by the web build (web/scripts/emit-guide.mjs): the composer's
// system prompt, the block names, the icon names and each block's props as JSON Schema.
type Guide struct {
	Guide   string             `json:"guide"`
	Blocks  []string           `json:"blocks"`
	Icons   []string           `json:"icons"`
	Schemas map[string]*Schema `json:"schemas"`
	// Slots are each block's named slots (block → slot → what goes there); TemplateSlots are the
	// slot names drawn once per row; Gestures the event names any element may bind in "on".
	Slots         map[string]map[string]string `json:"slots,omitempty"`
	TemplateSlots []string                     `json:"templateSlots,omitempty"`
	Gestures      []string                     `json:"gestures,omitempty"`
	// Presets are the theme presets (name → theme), from web/src/ds/theme.ts.
	Presets map[string]json.RawMessage `json:"presets,omitempty"`
	// Data is the catalog of reads and writes sources and the api action use (web/src/data/catalog.ts).
	Data *wsdata.Manifest `json:"data,omitempty"`
	// Legacy are the presets the old fixed blocks became (web/src/data/presets.ts): a document
	// that still names one (Fleet, Pulse, AgentMap…) is expanded with them (wsdata.ExpandLegacy).
	Legacy []wsdata.Preset `json:"legacy,omitempty"`
}

// ExpandLegacy rewrites the doc's legacy blocks (Fleet, Pulse, AgentMap…) as their presets; it
// reports whether anything changed. A nil guide or one without presets changes nothing.
func (g *Guide) ExpandLegacy(d *Doc) bool {
	if g == nil || len(g.Legacy) == 0 || d == nil {
		return false
	}
	raw, _ := json.Marshal(d.Workspaces)
	out := wsdata.ExpandWorkspacesJSON(raw, g.Legacy)
	if string(out) == string(raw) {
		return false
	}
	var ws []Workspace
	if json.Unmarshal(out, &ws) != nil {
		return false
	}
	d.Workspaces = ws
	return true
}

// ParseGuide reads guide.json.
func ParseGuide(b []byte) (*Guide, error) {
	var g Guide
	if err := json.Unmarshal(b, &g); err != nil {
		return nil, err
	}
	if len(g.Blocks) == 0 {
		return nil, errors.New("guide.json lists no blocks")
	}
	return &g, nil
}

// Known reports whether the catalog has a block.
func (g *Guide) Known(block string) bool {
	if g == nil {
		return true
	}
	for _, b := range g.Blocks {
		if b == block {
			return true
		}
	}
	return false
}

// CheckProps validates an element's props against its block's schema, returning each problem.
func (g *Guide) CheckProps(el Element) []string {
	if g == nil || g.Schemas[el.Type] == nil {
		return nil
	}
	var probs []string
	props := map[string]any{}
	for k, v := range el.Props {
		props[k] = v
	}
	g.Schemas[el.Type].Validate(props, el.Type, &probs)
	return probs
}

// CleanProps returns el's props without the ones its schema rejects, and what was removed. An
// element whose required props are missing (and not expressions) is reported by ok = false.
func (g *Guide) CleanProps(el Element) (props map[string]any, removed []string, ok bool) {
	props = map[string]any{}
	for k, v := range el.Props {
		props[k] = v
	}
	s := (*Schema)(nil)
	if g != nil {
		s = g.Schemas[el.Type]
	}
	if s == nil {
		return props, nil, true
	}
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	closed := string(s.AdditionalProperties) == "false"
	for _, k := range keys {
		ps, known := s.Properties[k]
		if !known {
			if closed {
				removed = append(removed, el.Type+"."+k+" isn't a prop")
				delete(props, k)
			}
			continue
		}
		if props[k] == nil {
			continue
		}
		var probs []string
		ps.Validate(props[k], el.Type+"."+k, &probs)
		if len(probs) > 0 {
			removed = append(removed, probs[0])
			delete(props, k)
		}
	}
	for _, r := range s.Required {
		if _, has := props[r]; !has {
			return props, append(removed, el.Type+"."+r+" is required"), false
		}
	}
	return props, removed, true
}
