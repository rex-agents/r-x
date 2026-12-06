// Package wsspec is the JSON-render layer shared by rux's two renderers of a /next workspace:
// the web app (web/src) and the terminal (internal/rux/termui). The catalog's source of truth is
// the web app's Zod catalog (web/src/render/catalog.ts); the web build writes every block's props
// as JSON Schema into guide.json, and this package checks values against the subset of JSON
// Schema that Zod emits, reads the workspace document, and ports the composer's request and
// repair steps (web/src/shell/compose.ts) so the terminal can ask the agent for a design too.
package wsspec

// Checking the props of blocks against the catalog's schemas. Each problem is reported precisely
// ("SplitPane.width must be at least 120") so an agent can fix its own output. Values written as
// expressions ({"$state": ...}) are resolved at render time and aren't checked.

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

// Schema is the part of JSON Schema the catalog uses.
type Schema struct {
	Type                 schemaTypes        `json:"type"`
	Enum                 []any              `json:"enum"`
	Const                any                `json:"const"`
	Minimum              *float64           `json:"minimum"`
	Maximum              *float64           `json:"maximum"`
	MinLength            *int               `json:"minLength"`
	MaxLength            *int               `json:"maxLength"`
	MinItems             *int               `json:"minItems"`
	MaxItems             *int               `json:"maxItems"`
	Pattern              string             `json:"pattern"`
	Properties           map[string]*Schema `json:"properties"`
	Required             []string           `json:"required"`
	AdditionalProperties json.RawMessage    `json:"additionalProperties"`
	Items                *Schema            `json:"items"`
	AnyOf                []*Schema          `json:"anyOf"`
	OneOf                []*Schema          `json:"oneOf"`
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

// IsExpression reports whether v is a json-render dynamic value like {"$state": "/path"}.
func IsExpression(v any) bool {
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

// JSONTypeOf names the JSON Schema type of a decoded JSON value.
func JSONTypeOf(v any) string {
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

// FmtNum formats a number without a needless decimal point.
func FmtNum(f float64) string {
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

// Validate appends a message for each way v breaks s. path names v ("SplitPane.actions[0].icon").
func (s *Schema) Validate(v any, path string, probs *[]string) {
	if s == nil || IsExpression(v) {
		return
	}
	if len(s.AnyOf) > 0 || len(s.OneOf) > 0 {
		alts := append(append([]*Schema{}, s.AnyOf...), s.OneOf...)
		var consts []any
		for _, a := range alts {
			var sub []string
			a.Validate(v, path, &sub)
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
		if !JSONEqual(v, s.Const) {
			*probs = append(*probs, fmt.Sprintf("%s must be %s", path, jsonList([]any{s.Const})))
		}
		return
	}
	if len(s.Enum) > 0 {
		for _, e := range s.Enum {
			if JSONEqual(v, e) {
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
	got := JSONTypeOf(v)
	if !s.Type.allows(got) {
		*probs = append(*probs, fmt.Sprintf("%s must be %s, not %s", path, s.Type, schemaTypeName(got)))
		return
	}
	switch x := v.(type) {
	case float64:
		if s.Minimum != nil && x < *s.Minimum {
			*probs = append(*probs, fmt.Sprintf("%s must be at least %s (got %s)", path, FmtNum(*s.Minimum), FmtNum(x)))
		}
		if s.Maximum != nil && x > *s.Maximum {
			*probs = append(*probs, fmt.Sprintf("%s must be at most %s (got %s)", path, FmtNum(*s.Maximum), FmtNum(x)))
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
			s.Items.Validate(it, fmt.Sprintf("%s[%d]", path, i), probs)
		}
	case map[string]any:
		s.validateObject(x, path, probs)
	}
}

func (s *Schema) validateObject(x map[string]any, path string, probs *[]string) {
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
	var extra *Schema
	if !closed && len(s.AdditionalProperties) > 0 {
		json.Unmarshal(s.AdditionalProperties, &extra)
	}
	for _, k := range keys {
		if ps, ok := s.Properties[k]; ok {
			if x[k] == nil { // json-render treats null as "not given"
				continue
			}
			ps.Validate(x[k], path+"."+k, probs)
			continue
		}
		if closed {
			*probs = append(*probs, fmt.Sprintf("%s has no %q (it takes %s)", path, k, s.knownProps()))
		} else if extra != nil {
			extra.Validate(x[k], path+"."+k, probs)
		}
	}
}

func (s *Schema) knownProps() string {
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

// JSONEqual compares two decoded JSON values.
func JSONEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
