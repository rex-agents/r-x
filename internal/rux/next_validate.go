package rux

// Checking the props of blocks an agent writes into a /next workspace. The web build writes each
// block's props as JSON Schema into guide.json (web/src/render/catalog.ts, blockSchemas); this
// checks values against the subset of JSON Schema that Zod emits for the catalog, and reports
// each problem precisely ("Threads/browse: element "side": SplitPane.width must be at least 120")
// so the agent can fix its own output. Values written as expressions ({"$state": ...}) are
// resolved by the app at render time and aren't checked.

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

// jsonSchema is the part of JSON Schema the catalog uses.
type jsonSchema struct {
	Type                 schemaTypes            `json:"type"`
	Enum                 []any                  `json:"enum"`
	Const                any                    `json:"const"`
	Minimum              *float64               `json:"minimum"`
	Maximum              *float64               `json:"maximum"`
	MinLength            *int                   `json:"minLength"`
	MaxLength            *int                   `json:"maxLength"`
	MinItems             *int                   `json:"minItems"`
	MaxItems             *int                   `json:"maxItems"`
	Pattern              string                 `json:"pattern"`
	Properties           map[string]*jsonSchema `json:"properties"`
	Required             []string               `json:"required"`
	AdditionalProperties json.RawMessage        `json:"additionalProperties"`
	Items                *jsonSchema            `json:"items"`
	AnyOf                []*jsonSchema          `json:"anyOf"`
	OneOf                []*jsonSchema          `json:"oneOf"`
}

// schemaTypes is JSON Schema's "type": one name or a list of them.
type schemaTypes []string

func (t *schemaTypes) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*t = schemaTypes{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*t = many
	return nil
}

func (t schemaTypes) allows(got string) bool {
	if len(t) == 0 {
		return true
	}
	for _, x := range t {
		if x == got || (x == "number" && got == "integer") {
			return true
		}
	}
	return false
}

func (t schemaTypes) String() string {
	names := make([]string, len(t))
	for i, x := range t {
		names[i] = schemaTypeName(x)
	}
	return strings.Join(names, " or ")
}

// isExpression reports whether v is a json-render dynamic value like {"$state": "/path"}.
func isExpression(v any) bool {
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

func jsonTypeOf(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case float64:
		if x == math.Trunc(x) {
			return "integer"
		}
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "unknown"
}

func schemaTypeName(t string) string {
	switch t {
	case "object":
		return "an object"
	case "array":
		return "a list"
	case "integer":
		return "a whole number"
	}
	return "a " + t
}

func fmtNum(f float64) string {
	if f == math.Trunc(f) {
		return fmt.Sprintf("%d", int64(f))
	}
	return fmt.Sprintf("%g", f)
}

func jsonList(vs []any) string {
	out := make([]string, len(vs))
	for i, v := range vs {
		b, _ := json.Marshal(v)
		out[i] = string(b)
	}
	return strings.Join(out, ", ")
}

// validate appends a message for each way v breaks s. path names v ("SplitPane.actions[0].icon").
func (s *jsonSchema) validate(v any, path string, probs *[]string) {
	if s == nil || isExpression(v) {
		return
	}
	if len(s.AnyOf) > 0 || len(s.OneOf) > 0 {
		alts := append(append([]*jsonSchema{}, s.AnyOf...), s.OneOf...)
		var consts []any
		for _, a := range alts {
			var sub []string
			a.validate(v, path, &sub)
			if len(sub) == 0 {
				return
			}
			if a.Const != nil {
				consts = append(consts, a.Const)
			}
		}
		if len(consts) == len(alts) {
			*probs = append(*probs, fmt.Sprintf("%s must be one of %s", path, jsonList(consts)))
		} else {
			*probs = append(*probs, fmt.Sprintf("%s doesn't match any allowed form", path))
		}
		return
	}
	if s.Const != nil {
		if !jsonEqualValues(v, s.Const) {
			*probs = append(*probs, fmt.Sprintf("%s must be %s", path, jsonList([]any{s.Const})))
		}
		return
	}
	if len(s.Enum) > 0 {
		for _, e := range s.Enum {
			if jsonEqualValues(v, e) {
				return
			}
		}
		if len(s.Enum) > 12 {
			b, _ := json.Marshal(v)
			*probs = append(*probs, fmt.Sprintf("%s: %s isn't one of the %d allowed values (rux workspace --catalog lists them)", path, b, len(s.Enum)))
		} else {
			*probs = append(*probs, fmt.Sprintf("%s must be one of %s", path, jsonList(s.Enum)))
		}
		return
	}
	got := jsonTypeOf(v)
	if !s.Type.allows(got) {
		*probs = append(*probs, fmt.Sprintf("%s must be %s, not %s", path, s.Type, schemaTypeName(got)))
		return
	}
	switch x := v.(type) {
	case float64:
		if s.Minimum != nil && x < *s.Minimum {
			*probs = append(*probs, fmt.Sprintf("%s must be at least %s (got %s)", path, fmtNum(*s.Minimum), fmtNum(x)))
		}
		if s.Maximum != nil && x > *s.Maximum {
			*probs = append(*probs, fmt.Sprintf("%s must be at most %s (got %s)", path, fmtNum(*s.Maximum), fmtNum(x)))
		}
	case string:
		n := len([]rune(x))
		if s.MinLength != nil && n < *s.MinLength {
			*probs = append(*probs, fmt.Sprintf("%s must have at least %d characters", path, *s.MinLength))
		}
		if s.MaxLength != nil && n > *s.MaxLength {
			*probs = append(*probs, fmt.Sprintf("%s must have at most %d characters (got %d)", path, *s.MaxLength, n))
		}
		if s.Pattern != "" {
			if re, err := regexp.Compile(s.Pattern); err == nil && !re.MatchString(x) {
				*probs = append(*probs, fmt.Sprintf("%s %q doesn't match %s", path, x, s.Pattern))
			}
		}
	case []any:
		if s.MinItems != nil && len(x) < *s.MinItems {
			*probs = append(*probs, fmt.Sprintf("%s needs at least %d items (got %d)", path, *s.MinItems, len(x)))
		}
		if s.MaxItems != nil && len(x) > *s.MaxItems {
			*probs = append(*probs, fmt.Sprintf("%s takes at most %d items (got %d)", path, *s.MaxItems, len(x)))
		}
		for i, it := range x {
			s.Items.validate(it, fmt.Sprintf("%s[%d]", path, i), probs)
		}
	case map[string]any:
		s.validateObject(x, path, probs)
	}
}

func (s *jsonSchema) validateObject(x map[string]any, path string, probs *[]string) {
	for _, r := range s.Required {
		if _, ok := x[r]; !ok {
			*probs = append(*probs, fmt.Sprintf("%s.%s is required", path, r))
		}
	}
	keys := make([]string, 0, len(x))
	for k := range x {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	closed := strings.TrimSpace(string(s.AdditionalProperties)) == "false"
	var extra *jsonSchema
	if !closed && len(s.AdditionalProperties) > 0 {
		json.Unmarshal(s.AdditionalProperties, &extra)
	}
	for _, k := range keys {
		if ps, ok := s.Properties[k]; ok {
			if x[k] == nil { // json-render treats null as "not given"
				continue
			}
			ps.validate(x[k], path+"."+k, probs)
			continue
		}
		if closed {
			*probs = append(*probs, fmt.Sprintf("%s has no %q (it takes %s)", path, k, s.knownProps()))
		} else if extra != nil {
			extra.validate(x[k], path+"."+k, probs)
		}
	}
}

func (s *jsonSchema) knownProps() string {
	if len(s.Properties) == 0 {
		return "nothing"
	}
	ks := make([]string, 0, len(s.Properties))
	for k := range s.Properties {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return strings.Join(ks, ", ")
}

func jsonEqualValues(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// specElement is one element of a panel's json-render spec, as the checks need it.
type specElement struct {
	Type     string          `json:"type"`
	Props    json.RawMessage `json:"props"`
	Children []string        `json:"children"`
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
	s.validate(props, el.Type, &probs)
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
		for _, c := range els[k].Children {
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
