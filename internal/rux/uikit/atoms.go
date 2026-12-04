package uikit

import "strings"

// A Prop is one prop an atom or a library component takes. Type is one of:
//
//	text    a string, or an expression that gives one
//	number  a number, or an expression
//	bool    true/false, or an expression
//	any     anything (data for a rich atom, a binding's value)
//	list    an array, or an expression that gives one
//	action  an action: {"action": NAME, "params": {…}}, {"set": "/path", "value": V},
//	        {"toggle": "/path"}, {"go": "#/route"}, or a list of them
//	node    (library params only) an element passed in, as a slot is
//	enum:a|b|c, and the token enums: tone, surface, space (0-6), radius, step, icon, palette
type Prop struct {
	Type     string `json:"type"`
	Required bool   `json:"required,omitempty"`
	Doc      string `json:"doc,omitempty"`
}

// Atom is one atom: the props it takes and whether it lays out children.
type Atom struct {
	Name     string
	Group    string
	Props    map[string]Prop
	Children bool
	Doc      string
}

func props(kv ...string) map[string]Prop {
	m := map[string]Prop{}
	for i := 0; i+1 < len(kv); i += 2 {
		name, typ := kv[i], kv[i+1]
		req := strings.HasSuffix(name, "*")
		m[strings.TrimSuffix(name, "*")] = Prop{Type: typ, Required: req}
	}
	return m
}

// Icons is the named icon set. Each renderer draws its own (web/kit.js: SVG; text.go: a glyph).
var Icons = []string{
	"calendar", "list", "tree", "sidebar", "search", "folder", "folder-plus", "spark", "pulse", "gear", "compose",
	"more", "info", "back", "chevron", "chevron-down", "paperclip", "arrow-up", "stop", "check", "x", "sliders",
	"contrast", "sparkle", "users", "play", "pause", "plus", "minus", "expand", "dollar", "split",
}

// Atoms is every atom. Renderers implement exactly these (TestRenderersCoverAtoms).
var Atoms = []Atom{
	{Name: "Box", Group: "layout", Children: true, Doc: "the layout primitive: a flex row or column, or a grid",
		Props: props("dir", "enum:col|row|grid", "gap", "space", "pad", "space", "padx", "space", "pady", "space",
			"align", "enum:start|center|end|stretch|baseline", "justify", "enum:start|center|end|between",
			"wrap", "bool", "grow", "bool", "cols", "number", "minCol", "number", "surface", "surface",
			"border", "enum:none|line|line2|line3|accent|accent-dim|ok|warn|err", "edge", "enum:top|bottom|left|right|y",
			"radius", "radius", "width", "enum:auto|full|sidebar|details|nav|reading|composer|wide|tile", "height", "enum:auto|full|screen",
			"scroll", "bool", "sticky", "enum:top|bottom", "shadow", "enum:none|float|sheet", "as", "enum:div|header|nav|main|aside|section|footer",
			"hideOn", "enum:phone|desktop", "selected", "bool", "press", "action", "dots", "bool", "rail", "tone", "center", "bool")},
	{Name: "Spacer", Group: "layout", Doc: "takes the free space in a row or column"},
	{Name: "Divider", Group: "layout", Props: props("text", "text", "tone", "tone"), Doc: "a rule, with optional centred text"},
	{Name: "Each", Group: "layout", Children: true, Props: props("of*", "list", "as", "text", "empty", "text"),
		Doc: "repeats its children for each item of a list (runtime); $item reads the item"},

	{Name: "Text", Group: "content", Props: props("text*", "text", "step", "step", "weight", "enum:regular|medium|semibold|bold",
		"tone", "tone", "mono", "bool", "md", "bool", "truncate", "bool", "nowrap", "bool", "upper", "bool", "align", "enum:start|center|end", "wrap", "bool", "grow", "bool", "hand", "bool")},
	{Name: "Icon", Group: "content", Props: props("name*", "icon", "size", "enum:sm|md|lg|xl", "tone", "tone", "spin", "bool")},
	{Name: "Badge", Group: "content", Props: props("text*", "text", "tone", "tone", "variant", "enum:soft|outline|solid|plain", "dot", "bool", "mono", "bool")},
	{Name: "Dot", Group: "content", Props: props("status", "enum:ok|running|idle|warn|provisioning|failed|asleep|muted|accent", "size", "enum:sm|md")},
	{Name: "Avatar", Group: "content", Props: props("text*", "text", "tone", "tone", "shape", "enum:circle|square", "size", "enum:sm|md|lg")},
	{Name: "Kbd", Group: "content", Props: props("text*", "text")},
	{Name: "Link", Group: "content", Props: props("text*", "text", "href", "text", "tone", "tone", "press", "action", "step", "step")},
	{Name: "Code", Group: "content", Props: props("code*", "text", "block", "bool")},
	{Name: "Caret", Group: "content", Doc: "the blinking block cursor after 'working'"},

	{Name: "Button", Group: "controls", Props: props("label", "text", "icon", "icon", "variant", "enum:primary|default|ghost|danger|link|outline|soft",
		"size", "enum:sm|md|lg", "round", "bool", "press", "action", "full", "bool")},
	{Name: "IconButton", Group: "controls", Props: props("icon*", "icon", "label*", "text", "press", "action", "tone", "tone", "selected", "bool", "size", "enum:sm|md|lg", "surface", "surface")},
	{Name: "Input", Group: "controls", Props: props("value", "any", "placeholder", "text", "multiline", "bool", "rows", "number", "mono", "bool", "icon", "icon", "step", "step")},
	{Name: "Toggle", Group: "controls", Props: props("value", "any", "label", "text")},
	{Name: "Checkbox", Group: "controls", Props: props("value", "any", "label", "text")},
	{Name: "Segmented", Group: "controls", Props: props("options*", "list", "value", "any", "size", "enum:sm|md", "icons", "bool")},
	{Name: "Select", Group: "controls", Props: props("options*", "list", "value", "any", "label", "text", "plain", "bool")},

	{Name: "ProgressBar", Group: "feedback", Props: props("value*", "number", "max", "number", "tone", "tone", "size", "enum:sm|md")},
	{Name: "ProgressRing", Group: "feedback", Props: props("value*", "number", "max", "number", "tone", "tone", "label", "text")},

	{Name: "Chart", Group: "rich", Props: props("kind", "enum:bar|line", "labels", "list", "series*", "list", "height", "number", "yTicks", "number"),
		Doc: "a chart, drawn natively"},
	{Name: "Table", Group: "rich", Props: props("columns*", "list", "rows*", "list"), Doc: "a data table; columns [{key, label, align, mono}]"},
	{Name: "NodeMap", Group: "rich", Props: props("nodes*", "list", "edges", "list"),
		Doc: "a pannable map of cards joined by curves (the Tree view); nodes [{id, col, row, title, sub, meta, status, selected, warn}]"},
}

// FindAtom is the atom named n, or nil.
func FindAtom(n string) *Atom {
	for i := range Atoms {
		if Atoms[i].Name == n {
			return &Atoms[i]
		}
	}
	return nil
}

// enumOf gives the allowed values of an enum or token type, or nil for a free type.
func enumOf(typ string) []string {
	switch typ {
	case "tone":
		return Tone
	case "surface":
		return Surface
	case "palette":
		return Palette
	case "icon":
		return Icons
	case "radius":
		out := make([]string, 0, len(Radius))
		for k := range Radius {
			out = append(out, k)
		}
		return out
	case "step":
		out := make([]string, 0, len(Type))
		for _, s := range Type {
			out = append(out, s.Name)
		}
		return out
	}
	if v, ok := strings.CutPrefix(typ, "enum:"); ok {
		return strings.Split(v, "|")
	}
	return nil
}
