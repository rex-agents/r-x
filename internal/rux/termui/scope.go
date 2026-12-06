package termui

// Repeats and the expressions that read data (web/src/data, internal/rux/wsdata): an element with
// "repeat": {"statePath": "/data/busy"} draws its children once per item of that list, and inside
// them {"$item": "title"}, {"$index": true}, {"$template": "${title}"} and {"$computed": "ago",
// "args": {...}} read the item or format a value, as json-render does in the web app.
//
// A repeated child's key is "<key>#<scope id>" ("row#2", or "cell#2.0" in a nested repeat), so
// blocks that walk n.el.Children draw every copy; c.lookup finds the element and its scope, and
// everything drawn inside it (its own children, which keep their plain keys) gets the scope too.

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rux/wsdata"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// scope is one item of a repeat.
type scope struct {
	id    string // "2", "2.0" for a nested repeat
	item  any
	index int
	base  string // the item's state path, "/data/busy/2"
}

// lookup finds an element by its key in the current spec: a plain key, or a repeated copy.
func (c *Ctx) lookup(key string) (e wsspec.Element, sc *scope, ok bool) {
	base := key
	if i := strings.IndexByte(key, '#'); i >= 0 {
		base = key[:i]
		sc = c.scopes[key]
	}
	e, ok = c.spec.Elements[base]
	return e, sc, ok
}

// expand gives a repeating element one copy of its children per item, and records each copy's scope.
func (c *Ctx) expand(e *wsspec.Element, outer *scope) {
	raw, ok := e.Extra["repeat"]
	if !ok {
		return
	}
	var r struct {
		StatePath any `json:"statePath"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return
	}
	var items any
	var base string
	switch p := r.StatePath.(type) {
	case string:
		items, base = c.State.Get(p), strings.TrimSuffix(p, "/")
	case map[string]any:
		f, _ := p["$item"].(string)
		if outer == nil {
			return
		}
		items, base = itemField(outer.item, f), strings.TrimSuffix(outer.base+"/"+strings.Trim(f, "/"), "/")
	}
	list, _ := items.([]any)
	if c.scopes == nil {
		c.scopes = map[string]*scope{}
	}
	var kids []string
	for i, it := range list {
		id := strconv.Itoa(i)
		if outer != nil {
			id = outer.id + "." + id
		}
		sc := &scope{id: id, item: it, index: i, base: base + "/" + strconv.Itoa(i)}
		for _, k := range e.Children {
			kk := k
			if j := strings.IndexByte(k, '#'); j >= 0 {
				kk = k[:j]
			}
			c.scopes[kk+"#"+id] = sc
			kids = append(kids, kk+"#"+id)
		}
	}
	e.Children = kids
}

// itemField reads a field of a repeat item: "" is the item itself; "a/b" and "a.b" nest.
func itemField(item any, f string) any {
	if f == "" || f == "/" {
		return item
	}
	return wsdata.Field(item, f)
}

func (c *Ctx) funcs() map[string]wsdata.Func {
	if c.fns == nil {
		now := time.Now
		if c.Data != nil {
			now = c.Data.Now
		}
		c.fns = wsdata.Functions(now)
	}
	return c.fns
}

// resolveFor evaluates expressions as an element sees them: with its repeat item, if any.
func (c *Ctx) resolveFor(n *node, v any) any {
	var sc *scope
	if n != nil {
		sc = n.scope
	}
	return c.resolve(v, sc)
}

var tmplRef = regexp.MustCompile(`\$\{([^}]+)\}`)

// resolve evaluates json-render's expressions in v: $state, $bindState, $item, $index, $bindItem,
// $cond, $computed and $template.
func (c *Ctx) resolve(v any, sc *scope) any {
	switch x := v.(type) {
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = c.resolve(e, sc)
		}
		return out
	case map[string]any:
		if p, ok := x["$state"].(string); ok && len(x) == 1 {
			return c.State.Get(p)
		}
		if p, ok := x["$bindState"].(string); ok {
			return c.State.Get(p)
		}
		if f, ok := x["$item"].(string); ok && len(x) == 1 {
			if sc == nil {
				return nil
			}
			return itemField(sc.item, f)
		}
		if f, ok := x["$bindItem"].(string); ok {
			if sc == nil {
				return nil
			}
			return itemField(sc.item, f)
		}
		if x["$index"] == true && len(x) == 1 {
			if sc == nil {
				return nil
			}
			return float64(sc.index)
		}
		if cond, ok := x["$cond"]; ok {
			if c.cond(cond, sc) {
				return c.resolve(x["$then"], sc)
			}
			return c.resolve(x["$else"], sc)
		}
		if name, ok := x["$computed"].(string); ok {
			f := c.funcs()[name]
			if f == nil {
				return nil
			}
			args, _ := c.resolve(x["args"], sc).(map[string]any)
			if args == nil {
				args = map[string]any{}
			}
			return f(args)
		}
		if t, ok := x["$template"].(string); ok {
			return tmplRef.ReplaceAllStringFunc(t, func(m string) string {
				ref := m[2 : len(m)-1]
				if strings.HasPrefix(ref, "/") {
					return wsdata.Str(c.State.Get(ref))
				}
				if sc != nil {
					if v := itemField(sc.item, ref); v != nil {
						return wsdata.Str(v)
					}
				}
				return wsdata.Str(c.State.Get("/" + ref))
			})
		}
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = c.resolve(e, sc)
		}
		return out
	}
	return v
}

// props resolves an element's props in a scope.
func (c *Ctx) props(p map[string]any, sc *scope) map[string]any {
	out, _ := c.resolve(map[string]any(p), sc).(map[string]any)
	if out == nil {
		out = map[string]any{}
	}
	return out
}

// cond evaluates a visibility condition: {"$state"|"$item"|"$index", eq|neq|gt|gte|lt|lte}, a
// list (all), {"$and": [...]}, {"$or": [...]}, {"not": ...}, or a plain value.
func (c *Ctx) cond(v any, sc *scope) bool {
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return x
	case []any:
		for _, e := range x {
			if !c.cond(e, sc) {
				return false
			}
		}
		return true
	case map[string]any:
		if n, ok := x["not"]; ok {
			return !c.cond(n, sc)
		}
		if l, ok := x["$and"].([]any); ok {
			return c.cond(l, sc)
		}
		if l, ok := x["$or"].([]any); ok {
			for _, e := range l {
				if c.cond(e, sc) {
					return true
				}
			}
			return false
		}
		var got any
		switch {
		case x["$state"] != nil:
			p, _ := x["$state"].(string)
			got = c.State.Get(p)
		case x["$item"] != nil:
			f, _ := x["$item"].(string)
			if sc != nil {
				got = itemField(sc.item, f)
			}
		case x["$index"] == true:
			if sc != nil {
				got = float64(sc.index)
			}
		default:
			return true
		}
		cmp := func(op string) (int, bool) {
			want, ok := x[op]
			if !ok {
				return 0, false
			}
			want = c.resolve(want, sc)
			a, aok := got.(float64)
			b, bok := want.(float64)
			if aok && bok {
				switch {
				case a < b:
					return -1, true
				case a > b:
					return 1, true
				}
				return 0, true
			}
			return strings.Compare(wsdata.Str(got), wsdata.Str(want)), true
		}
		if want, ok := x["eq"]; ok {
			return jsonSame(got, c.resolve(want, sc))
		}
		if want, ok := x["neq"]; ok {
			return !jsonSame(got, c.resolve(want, sc))
		}
		compared := false
		for _, op := range []string{"gt", "gte", "lt", "lte"} {
			d, ok := cmp(op)
			if !ok {
				continue
			}
			compared = true
			if (op == "gt" && d <= 0) || (op == "gte" && d < 0) || (op == "lt" && d >= 0) || (op == "lte" && d > 0) {
				return false
			}
		}
		if compared {
			return true
		}
		return truthy(got)
	}
	return truthy(v)
}

func jsonSame(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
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
