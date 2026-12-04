package uikit

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// Layers, lowest first. A component may only be built from layers below its own, which also
// keeps library trees free of cycles.
var Layers = []string{"atom", "molecule", "organism", "template"}

func layerRank(l string) int {
	for i, x := range Layers {
		if x == l {
			return i
		}
	}
	return -1
}

// SlotDef is one named slot of a component: where its caller's elements go.
type SlotDef struct {
	Accepts  []string `json:"accepts,omitempty"` // layers allowed at the top of the slot (default: any lower layer)
	Required bool     `json:"required,omitempty"`
	Doc      string   `json:"doc,omitempty"`
}

// Component is a molecule, organism or template: a tree of lower layers, with params its tree
// reads with {"$param": NAME} and slots it places with {"$slot": NAME}.
type Component struct {
	Name   string             `json:"name"`
	Layer  string             `json:"layer"`
	Doc    string             `json:"doc,omitempty"`
	Params map[string]Prop    `json:"params,omitempty"`
	Slots  map[string]SlotDef `json:"slots,omitempty"`
	Tree   *Node              `json:"tree"`
	// Text, when set, is how a terminal draws this component instead of its expanded atoms:
	// a tree of atoms that reads the same params (an organism's hand-tuned terminal form).
	Text *Node `json:"text,omitempty"`
}

// Library is every component by name.
type Library struct {
	byName map[string]*Component
}

//go:embed library
var libraryFS embed.FS

// Default is the built-in library (library/*/*.json), loaded and checked at start.
var Default = mustLoad(libraryFS, "library")

func mustLoad(fsys fs.FS, root string) *Library {
	lib, err := Load(fsys, root)
	if err != nil {
		panic("uikit: " + err.Error())
	}
	return lib
}

// Load reads every *.json under root as one component, then checks them all.
func Load(fsys fs.FS, root string) (*Library, error) {
	lib := &Library{byName: map[string]*Component{}}
	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(p) != ".json" {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		var c Component
		if err := json.Unmarshal(b, &c); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if want := strings.TrimSuffix(path.Base(p), ".json"); c.Name != want {
			return fmt.Errorf("%s: name %q should be %q", p, c.Name, want)
		}
		if dir := path.Base(path.Dir(p)); dir != c.Layer+"s" {
			return fmt.Errorf("%s: a %s belongs in %ss/", p, c.Layer, c.Layer)
		}
		if FindAtom(c.Name) != nil || lib.byName[c.Name] != nil {
			return fmt.Errorf("%s: %s is defined twice", p, c.Name)
		}
		lib.byName[c.Name] = &c
		return nil
	})
	if err != nil {
		return nil, err
	}
	var errs []string
	for _, c := range lib.sorted() {
		errs = append(errs, lib.checkComponent(c, nil)...)
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("library: %s", strings.Join(errs, "; "))
	}
	return lib, nil
}

// Find is the component named n, or nil.
func (l *Library) Find(n string) *Component { return l.byName[n] }

func (l *Library) sorted() []*Component {
	out := make([]*Component, 0, len(l.byName))
	for _, c := range l.byName {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := layerRank(out[i].Layer), layerRank(out[j].Layer); a != b {
			return a < b
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Components lists the library's components, lowest layer first.
func (l *Library) Components() []*Component { return l.sorted() }

// layerOf is the layer of a type: an atom, a component of the library, or one of defs.
func (l *Library) layerOf(t string, defs map[string]*Component) (string, *Component) {
	if FindAtom(t) != nil {
		return "atom", nil
	}
	if c := defs[t]; c != nil {
		return c.Layer, c
	}
	if c := l.byName[t]; c != nil {
		return c.Layer, c
	}
	return "", nil
}

// checkComponent checks a component's own tree: every type exists and is of a lower layer, and
// every $param and $slot it reads is declared.
func (l *Library) checkComponent(c *Component, defs map[string]*Component) []string {
	var errs []string
	add := func(f string, a ...any) { errs = append(errs, c.Name+": "+fmt.Sprintf(f, a...)) }
	rank := layerRank(c.Layer)
	if rank < 1 {
		add("layer %q must be molecule, organism or template", c.Layer)
		return errs
	}
	if c.Tree == nil {
		add("no tree")
		return errs
	}
	for _, tree := range []*Node{c.Tree, c.Text} {
		if tree == nil {
			continue
		}
		walkNodes(tree, func(n *Node, at string) {
			if n.Slot != "" {
				if _, ok := c.Slots[n.Slot]; !ok {
					add("%s: slot %q isn't declared", at, n.Slot)
				}
				return
			}
			layer, _ := l.layerOf(n.Type, defs)
			switch {
			case layer == "":
				add("%s: unknown type %q", at, n.Type)
			case layerRank(layer) >= rank:
				add("%s: a %s can't use %s (a %s); build from lower layers", at, c.Layer, n.Type, layer)
			}
			if sl, ok := strings.CutPrefix(n.When, "slot:"); ok {
				if _, ok := c.Slots[sl]; !ok {
					add("%s: when %q: no such slot", at, n.When)
				}
			} else if n.When != "" {
				if _, ok := c.Params[strings.TrimPrefix(n.When, "!")]; !ok {
					add("%s: when %q isn't a param", at, n.When)
				}
			}
			static := map[string]any{}
			for k, v := range n.Props {
				refs := paramRefs(v)
				for _, p := range refs {
					if _, ok := c.Params[p]; !ok {
						add("%s.props.%s: $param %q isn't declared", at, k, p)
					}
				}
				if len(refs) == 0 {
					static[k] = v
				}
			}
			// Props fixed in the tree are checked now, so a library mistake fails at load.
			want := map[string]Prop{}
			if a := FindAtom(n.Type); a != nil {
				want = a.Props
			} else if _, sub := l.layerOf(n.Type, defs); sub != nil {
				want = sub.Params
			} else {
				return
			}
			x := &expander{lib: l, defs: defs}
			x.checkProps(at, n.Type, static, want)
			for _, e := range x.errs {
				if !strings.Contains(e, " needs ") { // a required prop may come from a $param
					add("%s", e)
				}
			}
		})
	}
	return errs
}

// paramRefs lists the $param names a value reads.
func paramRefs(v any) []string {
	var out []string
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if p, ok := x["$param"].(string); ok {
				out = append(out, p)
			}
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
	return out
}

func walkNodes(n *Node, f func(*Node, string)) {
	var walk func(n *Node, at string)
	walk = func(n *Node, at string) {
		if n == nil {
			return
		}
		f(n, at)
		for i, c := range n.Children {
			walk(c, fmt.Sprintf("%s.children[%d]", at, i))
		}
		for name, list := range n.Slots {
			for i, c := range list {
				walk(c, fmt.Sprintf("%s.slots.%s[%d]", at, name, i))
			}
		}
	}
	walk(n, "tree")
}
