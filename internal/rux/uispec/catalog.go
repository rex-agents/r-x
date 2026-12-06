// Package uispec is the one definition of rux's rich UI: the json-render style spec agents send
// with `rux ui` (https://json-render.dev), its component catalog, and the expressions that read
// the spec's state. Each platform translates it with its own renderer: the web app
// (web/src/blocks/threadui.tsx) and the terminal (transcript/ui.go). `rux ui --catalog` prints
// the catalog for agents and `rux ui --schema` prints it as JSON Schema.
package uispec

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Prop is one prop of a component. Type is string, number, boolean, array, object, any, or
// enum:a|b|c. Doc is the short note the catalog shows after the name.
type Prop struct {
	Name     string
	Type     string
	Doc      string
	Required bool
}

// Component is one element type.
type Component struct {
	Name     string
	Group    string
	Props    []Prop
	Children bool   // it lays out child elements
	Doc      string // a note after the props
}

func p(name, typ, doc string) Prop   { return Prop{Name: name, Type: typ, Doc: doc} }
func req(name, typ, doc string) Prop { return Prop{Name: name, Type: typ, Doc: doc, Required: true} }
func enum(name string, vals ...string) Prop {
	return Prop{Name: name, Type: "enum:" + strings.Join(vals, "|")}
}

// Catalog is every component, in the order the catalog lists them.
var Catalog = []Component{
	{Name: "Card", Group: "Layout", Children: true, Props: []Prop{p("title", "string", ""), p("subtitle", "string", ""), enum("tone", "green", "warn", "error"), p("anchor", "string", "a name a Graph node can open")}},
	{Name: "Stack", Group: "Layout", Children: true, Props: []Prop{enum("direction", "vertical", "horizontal"), p("gap", "number", "0-6"), enum("align", "start", "center", "end", "stretch"), p("wrap", "boolean", "")}},
	{Name: "Grid", Group: "Layout", Children: true, Props: []Prop{p("columns", "number", "1-6"), p("minWidth", "number", "px, responsive")}},
	{Name: "Tabs", Group: "Layout", Children: true, Props: []Prop{req("tabs", "array", "labels, one per child")}},
	{Name: "Heading", Group: "Layout", Props: []Prop{req("text", "string", ""), p("level", "number", "1-3")}},
	{Name: "Text", Group: "Layout", Props: []Prop{req("text", "string", "markdown"), enum("tone", "muted", "faint", "green", "warn", "error"), p("mono", "boolean", "")}},
	{Name: "Badge", Group: "Layout", Props: []Prop{req("text", "string", ""), enum("tone", "green", "warn", "error", "muted")}},
	{Name: "Divider", Group: "Layout"},

	{Name: "Stat", Group: "Data", Props: []Prop{req("label", "string", ""), req("value", "any", ""), p("sub", "string", ""), enum("tone", "green", "warn", "error"), p("trend", "number", "+ up, - down")}},
	{Name: "Meter", Group: "Data", Props: []Prop{req("label", "string", ""), req("value", "number", "0-1, or with max"), p("max", "number", ""), p("sub", "string", "")}},
	{Name: "KeyValue", Group: "Data", Props: []Prop{req("items", "array", "[{key, value}]")}},
	{Name: "Table", Group: "Data", Props: []Prop{req("columns", "array", "[string | {key, label, align (left|right), mono}]"), req("rows", "array", "[object | array]"), p("maxRows", "number", "")}},
	{Name: "List", Group: "Data", Props: []Prop{req("items", "array", "[string | {title*, sub, badge, status (running|idle|done|failed|waiting), href}]")}},
	{Name: "AgentLink", Group: "Data", Props: []Prop{req("ref", "string", "lead, project/NAME, thread/ID or thread/ID/SUB"), p("title", "string", ""), p("summary", "string", "the excerpt worth reading")},
		Doc: "a card that opens another agent's conversation, with its kind, project and live status"},
	{Name: "Agents", Group: "Data", Props: []Prop{p("title", "string", ""), p("project", "string", "a project's name or id: its agents"), p("thread", "string", "a thread id: the sub-agents it started"),
		enum("status", "active", "all", "working", "waiting", "failed"), p("max", "number", "")},
		Doc: "a live roster of agents (threads and their sub-agents): status, title, what each is doing; pressing one opens its conversation (in the lead chat, right there)"},
	{Name: "Reviews", Group: "Data", Props: []Prop{p("thread", "string", "a thread's id; default: this thread"), p("review", "string", "one review's id (rv-…); default: all of the thread's")},
		Doc: "the review queue (rux review), live: reviewers' notes with screenshots; the user sends picked notes to the agent, dismisses the rest, shares links, stops a review"},
	{Name: "PullRequest", Group: "Data", Props: []Prop{p("repo", "string", "owner/name"), p("number", "number", ""), p("url", "string", "https://github.com/OWNER/REPO/pull/N, instead of repo and number")},
		Doc: "a GitHub pull request's card: state, branches, size, checks, reviews, mergeable; opens it on GitHub"},
	{Name: "Timeline", Group: "Data", Props: []Prop{req("items", "array", "[{label*, start* (ISO time or ms), end, status, lane}]"), p("from", "any", ""), p("to", "any", "")},
		Doc: "a Gantt chart; lanes group bars into rows"},

	{Name: "Chart", Group: "Charts", Props: []Prop{enum("kind", "line", "area", "bar", "stackedBar", "sparkline"), p("labels", "array", "x labels"), req("series", "array", "[{name, data* [numbers]}]"),
		p("height", "number", "px"), p("yUnit", "string", ""), p("xLabel", "string", ""), p("yLabel", "string", ""), p("max", "number", "")}},
	{Name: "Graph", Group: "Charts", Props: []Prop{req("nodes", "array", "[{id*, label*, sub, status, col, badge, anchor (opens the Card with that anchor)}]"), p("edges", "array", "[{from*, to*, label, live (animated), dashed}]")},
		Doc: `columns come from "col" or from the edges (left to right)`},

	{Name: "Choice", Group: "Inputs", Props: []Prop{req("options", "array", "[string | {value, label, description}]"), p("multiple", "boolean", ""), p("value", "any", ""), p("label", "string", "")}},
	{Name: "Select", Group: "Inputs", Props: []Prop{req("options", "array", "as Choice"), p("value", "any", ""), p("label", "string", ""), p("placeholder", "string", "")}},
	{Name: "TextInput", Group: "Inputs", Props: []Prop{p("value", "string", ""), p("label", "string", ""), p("placeholder", "string", ""), p("multiline", "boolean", ""), p("rows", "number", "")}},
	{Name: "Toggle", Group: "Inputs", Props: []Prop{p("value", "boolean", ""), p("label", "string", "")}},
	{Name: "Button", Group: "Inputs", Props: []Prop{req("label", "string", ""), enum("variant", "primary", "default", "danger")}, Doc: "on.press"},
	{Name: "Buttons", Group: "Inputs", Children: true, Doc: "Buttons in a row"},

	{Name: "Code", Group: "Code", Props: []Prop{req("code", "string", ""), p("language", "string", ""), p("filename", "string", ""), p("startLine", "number", ""), p("highlight", "array", "[line numbers]")}},
	{Name: "Diff", Group: "Code", Props: []Prop{p("patch", "string", "unified git diff"), p("src", "string", "a shared file URL"), p("title", "string", ""), enum("view", "unified", "split")}, Doc: "patch or src"},
	{Name: "Image", Group: "Code", Props: []Prop{req("src", "string", "a URL from rux share"), p("caption", "string", ""), p("alt", "string", "")}},

	{Name: "Notifications", Group: "Settings", Props: []Prop{p("title", "string", ""), p("devices", "boolean", "list the registered devices; default true")},
		Doc: "push notification setup, live in the app: whether this device can get them and a Turn on button, every registered device (rename, mute, remove), Send a test. Send it when the user asks about notifications"},
}

// Find is the component named t, or nil.
func Find(t string) *Component {
	for i := range Catalog {
		if Catalog[i].Name == t {
			return &Catalog[i]
		}
	}
	return nil
}

// Known says t is a component in the catalog.
func Known(t string) bool { return Find(t) != nil }

// CatalogText is the COMPONENTS section of `rux ui --catalog`: one line per component.
func CatalogText() string {
	var b strings.Builder
	b.WriteString("COMPONENTS (props; * = required)\n")
	group := ""
	for _, c := range Catalog {
		if c.Group != group {
			group = c.Group
			head := group
			if group == "Inputs" {
				head += ` (bind "value" with $bindState)`
			}
			fmt.Fprintf(&b, "  %s\n", head)
		}
		var ps []string
		for _, pr := range c.Props {
			s := pr.Name
			if pr.Required {
				s += "*"
			}
			switch {
			case pr.Doc != "":
				s += " (" + pr.Doc + ")"
			case strings.HasPrefix(pr.Type, "enum:"):
				s += " (" + strings.TrimPrefix(pr.Type, "enum:") + ")"
			}
			ps = append(ps, s)
		}
		line := strings.Join(ps, ", ")
		if c.Doc != "" {
			line = strings.TrimPrefix(line+"; "+c.Doc, "; ")
		}
		if c.Children {
			line = strings.TrimSpace(line + "   children")
		}
		fmt.Fprintf(&b, "    %-10s%s\n", c.Name, line)
	}
	return strings.TrimRight(b.String(), "\n")
}

// JSONSchema is the spec's flat form ({root, elements, state}) as JSON Schema (draft 2020-12),
// each element checked against its component's props. Any prop may also be an expression.
func JSONSchema() []byte {
	expr := map[string]any{"type": "object", "description": "an expression: $state, $bindState, $template or $cond",
		"anyOf": []any{
			map[string]any{"required": []string{"$state"}}, map[string]any{"required": []string{"$bindState"}},
			map[string]any{"required": []string{"$template"}}, map[string]any{"required": []string{"$cond"}},
		}}
	var elements []any
	for _, c := range Catalog {
		props := map[string]any{}
		var required []string
		for _, pr := range c.Props {
			var t map[string]any
			switch {
			case strings.HasPrefix(pr.Type, "enum:"):
				t = map[string]any{"enum": strings.Split(strings.TrimPrefix(pr.Type, "enum:"), "|")}
			case pr.Type == "any":
				t = map[string]any{}
			default:
				t = map[string]any{"type": pr.Type}
			}
			if pr.Doc != "" {
				t["description"] = pr.Doc
			}
			props[pr.Name] = map[string]any{"anyOf": []any{t, map[string]any{"$ref": "#/$defs/expr"}}}
			if pr.Required {
				required = append(required, pr.Name)
			}
		}
		ps := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			ps["required"] = required
		}
		el := map[string]any{
			"type": "object", "required": []string{"type"},
			"properties": map[string]any{
				"type": map[string]any{"const": c.Name}, "props": ps,
				"visible": map[string]any{"description": "a condition: {$state, eq|neq}, {not}, or a list (all)"},
				"on":      map[string]any{"type": "object", "description": `{"press"|"change": {"action": NAME, "params": {...}}}`},
			},
		}
		if c.Children {
			el["properties"].(map[string]any)["children"] = map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "element ids"}
		}
		elements = append(elements, el)
	}
	schema := map[string]any{
		"$schema": "https://json-schema.org/draft/2020-12/schema", "$id": "https://rux.dev/schema/ui.json",
		"title": "rux ui spec", "description": "A json-render style spec. A nested tree ({type, props, children: [elements]}) is accepted too and flattened to this form.",
		"type": "object", "required": []string{"root", "elements"},
		"properties": map[string]any{
			"root":     map[string]any{"type": "string", "description": "the id of the top element"},
			"state":    map[string]any{"type": "object", "description": "the form's state, read with JSON pointers"},
			"elements": map[string]any{"type": "object", "additionalProperties": map[string]any{"$ref": "#/$defs/element"}},
		},
		"$defs": map[string]any{"expr": expr, "element": map[string]any{"oneOf": elements}},
	}
	b, _ := json.MarshalIndent(schema, "", "  ")
	return b
}
