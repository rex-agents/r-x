package uispec

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Spec is the flat form: a root element id, every element by id, and the state expressions read.
type Spec struct {
	Root     string                     `json:"root"`
	Elements map[string]json.RawMessage `json:"elements"`
	State    json.RawMessage            `json:"state,omitempty"`
}

// Normalize accepts the json-render flat form ({root, elements}) or a nested tree ({type, props,
// children: [...]}), checks it against the catalog, and returns the flat form.
func Normalize(raw json.RawMessage) (json.RawMessage, error) {
	var probe struct {
		Root     string          `json:"root"`
		Elements json.RawMessage `json:"elements"`
		Type     string          `json:"type"`
		State    json.RawMessage `json:"state"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, fmt.Errorf("spec isn't a JSON object: %v", err)
	}
	if probe.Root == "" && probe.Type != "" { // nested tree
		flat := Spec{Elements: map[string]json.RawMessage{}, State: probe.State}
		n := 0
		var walk func(json.RawMessage) (string, error)
		walk = func(node json.RawMessage) (string, error) {
			var e struct {
				Type     string            `json:"type"`
				Props    json.RawMessage   `json:"props,omitempty"`
				Children []json.RawMessage `json:"children,omitempty"`
				Visible  json.RawMessage   `json:"visible,omitempty"`
				On       json.RawMessage   `json:"on,omitempty"`
			}
			if err := json.Unmarshal(node, &e); err != nil {
				return "", err
			}
			n++
			id := fmt.Sprintf("e%d", n)
			var kids []string
			for _, c := range e.Children {
				k, err := walk(c)
				if err != nil {
					return "", err
				}
				kids = append(kids, k)
			}
			out := map[string]any{"type": e.Type}
			if len(e.Props) == 0 {
				e.Props = looseProps(node)
			}
			if len(e.Props) > 0 {
				out["props"] = e.Props
			}
			if len(kids) > 0 {
				out["children"] = kids
			}
			if len(e.Visible) > 0 {
				out["visible"] = e.Visible
			}
			if len(e.On) > 0 {
				out["on"] = e.On
			}
			b, _ := json.Marshal(out)
			flat.Elements[id] = b
			return id, nil
		}
		root, err := walk(raw)
		if err != nil {
			return nil, fmt.Errorf("bad element: %v", err)
		}
		flat.Root = root
		raw, _ = json.Marshal(flat)
	}
	var spec Spec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, fmt.Errorf("bad spec: %v", err)
	}
	if spec.Root == "" || spec.Elements[spec.Root] == nil {
		return nil, fmt.Errorf(`spec needs "root" naming one of its "elements"`)
	}
	var unknown []string
	for id, el := range spec.Elements {
		var e struct {
			Type     string          `json:"type"`
			Children json.RawMessage `json:"children,omitempty"`
		}
		if err := json.Unmarshal(el, &e); err != nil {
			return nil, fmt.Errorf("element %q: %v", id, err)
		}
		if !Known(e.Type) {
			unknown = append(unknown, fmt.Sprintf("%s (%q)", id, e.Type))
		}
		if err := checkProps(e.Type, el); err != nil {
			return nil, fmt.Errorf("element %q: %v", id, err)
		}
		var kids []string
		if len(e.Children) > 0 && json.Unmarshal(e.Children, &kids) != nil {
			return nil, fmt.Errorf("element %q: children must be a list of element ids", id)
		}
		for _, k := range kids {
			if spec.Elements[k] == nil {
				return nil, fmt.Errorf("element %q has child %q, which isn't in elements", id, k)
			}
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, fmt.Errorf("unknown component types: %s (run `rux ui --catalog`)", strings.Join(unknown, ", "))
	}
	return raw, nil
}

// Element is one element, decoded.
type Element struct {
	Type     string         `json:"type"`
	Props    map[string]any `json:"props"`
	Children []string       `json:"children"`
	Visible  any            `json:"visible"`
	On       map[string]any `json:"on"`
}

// Doc is a spec ready to render: its elements decoded and its state, for the expressions.
type Doc struct {
	Root     string
	Elements map[string]Element
	State    any
}

// Parse decodes a flat spec (as Normalize returns it).
func Parse(raw []byte) (*Doc, error) {
	var s struct {
		Root     string             `json:"root"`
		Elements map[string]Element `json:"elements"`
		State    any                `json:"state"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	if s.Elements[s.Root].Type == "" {
		return nil, fmt.Errorf("no root element")
	}
	if s.State == nil {
		s.State = map[string]any{}
	}
	return &Doc{Root: s.Root, Elements: s.Elements, State: s.State}, nil
}

// Get reads state at a JSON pointer ("/a/b/0").
func (d *Doc) Get(ptr string) any {
	v := d.State
	for _, part := range strings.Split(strings.TrimPrefix(ptr, "/"), "/") {
		if part == "" {
			continue
		}
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		switch x := v.(type) {
		case map[string]any:
			v = x[part]
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

var tmplVar = regexp.MustCompile(`\$\{(/[^}]*)\}`)

// Resolve evaluates the expressions in v against the state: $state, $bindState, $template, $cond.
func (d *Doc) Resolve(v any) any {
	switch x := v.(type) {
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = d.Resolve(e)
		}
		return out
	case map[string]any:
		if p, ok := x["$state"].(string); ok && len(x) == 1 {
			return d.Get(p)
		}
		if p, ok := x["$bindState"].(string); ok {
			return d.Get(p)
		}
		if t, ok := x["$template"]; ok {
			return tmplVar.ReplaceAllStringFunc(Str(t), func(m string) string { return Str(d.Get(m[2 : len(m)-1])) })
		}
		if c, ok := x["$cond"]; ok {
			if d.Cond(c) {
				return d.Resolve(x["$then"])
			}
			return d.Resolve(x["$else"])
		}
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = d.Resolve(e)
		}
		return out
	}
	return v
}

// Cond evaluates a condition: {$state, eq|neq}, {not}, a list (all), or a plain value.
func (d *Doc) Cond(c any) bool {
	switch x := c.(type) {
	case nil:
		return true
	case bool:
		return x
	case []any:
		for _, e := range x {
			if !d.Cond(e) {
				return false
			}
		}
		return true
	case map[string]any:
		if n, ok := x["not"]; ok {
			return !d.Cond(n)
		}
		if p, ok := x["$state"].(string); ok {
			v := d.Get(p)
			if eq, ok := x["eq"]; ok {
				return jsonEq(v, eq)
			}
			if neq, ok := x["neq"]; ok {
				return !jsonEq(v, neq)
			}
			return truthy(v)
		}
		return true
	}
	return truthy(c)
}

// Props is an element's props with their expressions evaluated.
func (d *Doc) Props(e Element) map[string]any {
	out, _ := d.Resolve(map[string]any(e.Props)).(map[string]any)
	if out == nil {
		out = map[string]any{}
	}
	return out
}

// Visible says the element shows ("visible" absent or true).
func (d *Doc) Visible(e Element) bool { return e.Visible == nil || d.Cond(e.Visible) }

func jsonEq(a, b any) bool {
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

// Str is v as text: strings as they are, numbers without trailing zeros, nil as "".
func Str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// Num is v as a number, or def.
func Num(v any, def float64) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
			return f
		}
	case bool:
		if x {
			return 1
		}
		return 0
	}
	return def
}

// looseProps is a nested element's props written beside its type ({"type": "PullRequest",
// "repo": "o/r", "number": 3}) rather than under "props"; nil when it has none.
func looseProps(node json.RawMessage) json.RawMessage {
	var all map[string]json.RawMessage
	if json.Unmarshal(node, &all) != nil {
		return nil
	}
	for _, k := range []string{"type", "props", "children", "visible", "on", "id", "key"} {
		delete(all, k)
	}
	if len(all) == 0 {
		return nil
	}
	b, _ := json.Marshal(all)
	return b
}

// prURL matches a pull request's URL on GitHub.
var prURL = regexp.MustCompile(`^https?://(?:www\.)?github\.com/[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+/pull/[0-9]+(?:[/?#]\S*)?$`)

// prRepo matches owner/name.
var prRepo = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)

// checkProps checks the props of the components whose props must make sense together: a
// PullRequest needs url, or repo and number. Expressions ($state…) pass: they're read later.
func checkProps(typ string, el json.RawMessage) error {
	if typ == "Reviews" {
		return checkReviews(el)
	}
	if typ != "PullRequest" {
		return nil
	}
	var e struct {
		Props map[string]any `json:"props"`
	}
	json.Unmarshal(el, &e)
	isExpr := func(v any) bool { _, ok := v.(map[string]any); return ok }
	repo, url, num := e.Props["repo"], e.Props["url"], e.Props["number"]
	if isExpr(repo) || isExpr(url) || isExpr(num) {
		return nil
	}
	if u, ok := url.(string); ok && u != "" {
		if !prURL.MatchString(u) {
			return fmt.Errorf("PullRequest url %q isn't a GitHub pull request (https://github.com/OWNER/REPO/pull/N)", u)
		}
		return nil
	}
	r, _ := repo.(string)
	if r == "" {
		return fmt.Errorf(`PullRequest needs "repo" (owner/name) and "number", or "url"`)
	}
	if !prRepo.MatchString(r) {
		return fmt.Errorf("PullRequest repo %q isn't owner/name", r)
	}
	switch n := num.(type) {
	case float64:
		if n >= 1 && n == float64(int(n)) {
			return nil
		}
	case string:
		if i, err := strconv.Atoi(n); err == nil && i >= 1 {
			return nil
		}
	}
	return fmt.Errorf("PullRequest %s needs a pull request \"number\"", r)
}
