package uikit

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Node is one element: an atom, or an instance of a library component.
type Node struct {
	Type     string         `json:"type,omitempty"`
	Props    map[string]any `json:"props,omitempty"`
	Children []*Node        `json:"children,omitempty"`
	// Slots are an instance's named slot contents (its children fill the slot "children").
	Slots   map[string]NodeList `json:"slots,omitempty"`
	Visible any                 `json:"visible,omitempty"`
	// When keeps a node of a library tree only while the instance set that param ("!p": unset).
	When string `json:"when,omitempty"`
	// Slot, in a library tree, is where that slot's elements go.
	Slot string `json:"$slot,omitempty"`
	// From, in expanded output, names the components this atom is the root of, outermost first.
	From []string `json:"from,omitempty"`
}

// NodeList is a slot's contents: one element or a list of them.
type NodeList []*Node

// UnmarshalJSON takes one element or a list.
func (l *NodeList) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '[' {
		var xs []*Node
		err := json.Unmarshal(b, &xs)
		*l = xs
		return err
	}
	var n Node
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*l = NodeList{&n}
	return nil
}

// Doc is a rux-ui/2 document: a screen or a surface.
type Doc struct {
	V        int                   `json:"v"`
	Screen   string                `json:"screen,omitempty"`
	Title    string                `json:"title,omitempty"`
	Template string                `json:"template"`
	Props    map[string]any        `json:"props,omitempty"`
	Slots    map[string]NodeList   `json:"slots,omitempty"`
	State    map[string]any        `json:"state,omitempty"`
	Defs     map[string]*Component `json:"defs,omitempty"`
}

// Expanded is a document expanded to atoms: what renderers draw.
type Expanded struct {
	V     int            `json:"v"`
	Title string         `json:"title,omitempty"`
	Root  *Node          `json:"root"`
	State map[string]any `json:"state,omitempty"`
}

// Limits keep a document's expansion bounded.
const (
	MaxDepth = 64
	MaxNodes = 8000
)

// Parse reads a rux-ui/2 document.
func Parse(b []byte) (*Doc, error) {
	var d Doc
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	if d.V != 2 {
		return nil, fmt.Errorf(`"v" must be 2 (rux-ui/2); v1 specs are rux ui's`)
	}
	return &d, nil
}

// Error lists every problem found in a document, each with the path to it.
type Error []string

func (e Error) Error() string {
	if len(e) > 12 {
		return strings.Join(e[:12], "\n") + fmt.Sprintf("\n… and %d more", len(e)-12)
	}
	return strings.Join(e, "\n")
}

type expander struct {
	lib   *Library
	defs  map[string]*Component
	errs  Error
	nodes int
}

func (x *expander) errf(at, f string, a ...any) {
	if len(x.errs) < 50 {
		x.errs = append(x.errs, at+": "+fmt.Sprintf(f, a...))
	}
}

// scope is what a library tree is expanded with: its instance's params and expanded slots.
type scope struct {
	params map[string]any
	slots  map[string][]*Node
}

// Expand validates d and expands it, with lib, down to atoms.
func (l *Library) Expand(d *Doc) (*Expanded, error) {
	x := &expander{lib: l, defs: d.Defs}
	for name, c := range d.Defs {
		if c.Name == "" {
			c.Name = name
		}
		if c.Layer == "template" {
			x.errf("defs."+name, "a surface can define molecules and organisms, not templates")
		}
		if l.Find(name) != nil || FindAtom(name) != nil {
			x.errf("defs."+name, "%s is already in the library; pick another name", name)
		}
		for _, e := range l.checkComponent(c, d.Defs) {
			x.errs = append(x.errs, "defs."+e)
		}
	}
	layer, tpl := l.layerOf(d.Template, d.Defs)
	if layer != "template" {
		x.errf("template", "%q isn't a template; one of %s", d.Template, strings.Join(l.namesOf("template"), ", "))
		return nil, x.errs
	}
	for name, list := range d.Slots {
		def, ok := tpl.Slots[name]
		if !ok {
			x.errf("slots."+name, "%s has no slot %q; its slots: %s", d.Template, name, strings.Join(keys(tpl.Slots), ", "))
			continue
		}
		for i, n := range list {
			if lay, _ := l.layerOf(n.Type, d.Defs); lay != "" && len(def.Accepts) > 0 && !slices.Contains(def.Accepts, lay) {
				x.errf(fmt.Sprintf("slots.%s[%d]", name, i), "%s is a %s; this slot takes %s", n.Type, lay, strings.Join(def.Accepts, " or "))
			}
		}
	}
	root := x.node(&Node{Type: d.Template, Props: d.Props, Slots: d.Slots}, scope{}, "doc", 0)
	if len(x.errs) > 0 {
		return nil, x.errs
	}
	if len(root) != 1 {
		return nil, Error{"doc: the template must expand to one element"}
	}
	return &Expanded{V: 2, Title: d.Title, Root: root[0], State: d.State}, nil
}

func (l *Library) namesOf(layer string) []string {
	var out []string
	for _, c := range l.sorted() {
		if c.Layer == layer {
			out = append(out, c.Name)
		}
	}
	return out
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// node expands one element in scope s (the scope of the tree it appears in). It returns a list:
// a slot reference expands to its slot's elements, and a node whose `when` fails to none.
func (x *expander) node(n *Node, s scope, at string, depth int) []*Node {
	sc := s
	if n == nil {
		return nil
	}
	if depth > MaxDepth {
		x.errf(at, "nested deeper than %d", MaxDepth)
		return nil
	}
	if n.Slot != "" {
		return s.slots[n.Slot]
	}
	visible := subst(n.Visible, s.params)
	if n.Visible != nil && visible == nil {
		return nil // visible was a param the instance didn't set
	}
	if slot, ok := strings.CutPrefix(n.When, "slot:"); ok {
		if len(sc.slots[slot]) == 0 {
			return nil
		}
	} else if n.When != "" {
		name, neg := strings.TrimPrefix(n.When, "!"), strings.HasPrefix(n.When, "!")
		v, set := s.params[name]
		if isExpr(v) { // decided at runtime
			cond := v
			if neg {
				cond = map[string]any{"$not": v}
			}
			visible = and(visible, cond)
		} else if set && truthy(v) == neg {
			return nil
		} else if !set && !neg {
			return nil
		}
	}
	props := map[string]any{}
	for k, v := range n.Props {
		if sv := subst(v, s.params); sv != nil {
			props[k] = sv
		}
	}
	x.nodes++
	if x.nodes > MaxNodes {
		if x.nodes == MaxNodes+1 {
			x.errf(at, "expands to more than %d elements", MaxNodes)
		}
		return nil
	}
	if a := FindAtom(n.Type); a != nil {
		x.checkProps(at, n.Type, props, a.Props)
		out := &Node{Type: n.Type, Props: props, Visible: visible}
		if len(n.Slots) > 0 {
			x.errf(at, "%s is an atom; it has children, not slots", n.Type)
		}
		if len(n.Children) > 0 && !a.Children {
			x.errf(at, "%s takes no children", n.Type)
		}
		for i, c := range n.Children {
			out.Children = append(out.Children, x.node(c, s, fmt.Sprintf("%s.children[%d]", at, i), depth+1)...)
		}
		if len(out.Props) == 0 {
			out.Props = nil
		}
		return []*Node{out}
	}
	_, c := x.lib.layerOf(n.Type, x.defs)
	if c == nil {
		x.errf(at, "unknown type %q", n.Type)
		return nil
	}
	x.checkProps(at, n.Type, props, c.Params)
	// The instance's slot contents belong to the caller: expand them in its scope.
	slots := map[string][]*Node{}
	fill := func(name string, list []*Node) {
		if _, ok := c.Slots[name]; !ok {
			x.errf(at, "%s has no slot %q", n.Type, name)
			return
		}
		for i, e := range list {
			slots[name] = append(slots[name], x.node(e, s, fmt.Sprintf("%s.slots.%s[%d]", at, name, i), depth+1)...)
		}
	}
	if len(n.Children) > 0 {
		fill("children", n.Children)
	}
	for _, name := range keys(n.Slots) {
		fill(name, n.Slots[name])
	}
	for name, def := range c.Slots {
		if def.Required && len(slots[name]) == 0 {
			x.errf(at, "%s needs something in its slot %q", n.Type, name)
		}
	}
	out := x.node(c.Tree, scope{params: props, slots: slots}, at+">"+n.Type, depth+1)
	for _, o := range out {
		o.From = append([]string{n.Type}, o.From...)
		o.Visible = and(visible, o.Visible)
	}
	return out
}

// checkProps checks props against what a type takes: no unknown props, required ones present,
// static values of enum and token types allowed, and expressions well formed.
func (x *expander) checkProps(at, typ string, props map[string]any, want map[string]Prop) {
	for _, k := range keys(props) {
		v := props[k]
		p, ok := want[k]
		if !ok {
			x.errf(at, "%s has no prop %q; its props: %s", typ, k, strings.Join(keys(want), ", "))
			continue
		}
		x.checkExpr(at+".props."+k, v)
		if isExpr(v) {
			continue
		}
		if allowed := enumOf(p.Type); allowed != nil {
			if s := fmt.Sprint(v); !slices.Contains(allowed, s) {
				x.errf(at+".props."+k, "%q isn't a %s; one of %s", s, strings.TrimPrefix(p.Type, "enum:"), strings.Join(allowed, " "))
			}
		}
		switch p.Type {
		case "space":
			if f, ok := v.(float64); !ok || f < 0 || f > 6 || f != float64(int(f)) {
				x.errf(at+".props."+k, "space is a step 0-6 of the spacing scale, not %v", v)
			}
		case "bool":
			if _, ok := v.(bool); !ok {
				x.errf(at+".props."+k, "expected true or false")
			}
		case "number":
			if _, ok := v.(float64); !ok {
				x.errf(at+".props."+k, "expected a number")
			}
		case "text":
			switch v.(type) {
			case string, float64:
			default:
				x.errf(at+".props."+k, "expected text")
			}
		}
	}
	for _, k := range keys(want) {
		if want[k].Required {
			if _, ok := props[k]; !ok {
				x.errf(at, "%s needs %q", typ, k)
			}
		}
	}
}

// Expression operators renderers evaluate. $param is replaced while expanding.
var exprOps = []string{"$state", "$item", "$bindState", "$bindItem", "$template", "$cond", "$eq", "$neq", "$not", "$and", "$or", "$fmt", "$concat", "$len", "$index"}

func (x *expander) checkExpr(at string, v any) {
	switch e := v.(type) {
	case map[string]any:
		op := ""
		for k := range e {
			if strings.HasPrefix(k, "$") && k != "$then" && k != "$else" {
				op = k
			}
		}
		if op != "" && !slices.Contains(exprOps, op) {
			x.errf(at, "unknown expression %s; one of %s", op, strings.Join(exprOps, " "))
		}
		for k, c := range e {
			x.checkExpr(at+"."+k, c)
		}
	case []any:
		for i, c := range e {
			x.checkExpr(at+"["+strconv.Itoa(i)+"]", c)
		}
	}
}

// subst replaces {"$param": NAME} (and {"$param": NAME, "default": V}) in v.
func subst(v any, params map[string]any) any {
	switch e := v.(type) {
	case map[string]any:
		if name, ok := e["$param"].(string); ok {
			if pv, ok := params[name]; ok {
				return pv
			}
			return e["default"]
		}
		out := make(map[string]any, len(e))
		expr := isExpr(e)
		for k, c := range e {
			// Inside an expression a missing param is null ({"$cond": null} is false); elsewhere
			// the key is left out.
			if sv := subst(c, params); sv != nil || expr {
				out[k] = sv
			}
		}
		return out
	case []any:
		out := make([]any, 0, len(e))
		for _, c := range e {
			out = append(out, subst(c, params))
		}
		return out
	}
	return v
}

// isExpr reports whether v is a runtime expression ({"$state": …} and the like).
func isExpr(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	for k := range m {
		if strings.HasPrefix(k, "$") {
			return true
		}
	}
	return false
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case []any:
		return len(x) > 0
	}
	return true
}

func and(a, b any) any {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	return map[string]any{"$and": []any{a, b}}
}
