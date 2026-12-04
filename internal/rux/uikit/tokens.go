// Package uikit is a spike of rux's layered UI system (docs/research/bespoke-ui.md §4): a design
// library in five layers, and rux-ui/2, the DSL that composes it.
//
//   - Primitives: the design tokens (this file). They are the web app's own tokens, so a theme
//     set with `rux theme` restyles everything built here.
//   - Atoms: the only things a renderer draws (atoms.go): web/kit.js for the browser, text.go for
//     a terminal.
//   - Molecules, organisms and templates: library specs written in the DSL itself
//     (library/*/*.json), each a tree of lower layers with params and slots.
//
// A screen is a rux-ui/2 document: a template, its slots filled with organisms and molecules, and
// state. Expand validates it and expands every layer down to atoms; renderers only see atoms,
// runtime expressions ($state, $item, …) and Each.
package uikit

import (
	"fmt"
	"sort"
	"strings"
)

// Color is a primitive color token: its CSS custom property and its value in the default (dark)
// theme. Themes (`rux theme`) override the same properties at runtime.
type Color struct{ Name, Value string }

// Colors are the web app's tokens (internal/rux/web/index.html :root), in its order.
// TestTokensMatchWebApp keeps the two the same.
var Colors = []Color{
	{"bg", "#1a1512"}, {"panel", "#241e1a"}, {"raise", "#312822"}, {"line", "#3c322b"}, {"line2", "#302721"}, {"line3", "#514239"},
	{"text", "#ede6df"}, {"bright", "#fff3e8"}, {"muted", "#b2a69c"}, {"faint", "#948a80"},
	{"accent", "#f0965f"}, {"accent-dim", "#c8794a"}, {"accent-bg", "rgba(240, 150, 95, .12)"},
	{"ok", "#83c98d"}, {"err", "#ff8175"}, {"warn", "#ffc861"}, {"warm", "#f0965f"}, {"ink", "#1a1512"},
	{"green", "var(--ok)"}, {"green-dim", "#5fae6e"}, {"green-bg", "rgba(131, 201, 141, .1)"}, {"glow", "none"},
	{"accent2", "#d97bb6"}, {"ok-bg", "rgba(131, 201, 141, .12)"}, {"warn-bg", "rgba(255, 200, 97, .14)"}, {"scrim", "rgba(20, 16, 14, .86)"}, {"select", "#ede6df"},
}

// Kit-only tokens the web app spells inline today; named here so atoms can use them.
var kitColors = []Color{
	{"sheet", "#2a231e"}, {"err-bg", "rgba(255, 129, 117, .12)"},
	{"e-claude", "#e8a46b"}, {"e-codex", "#7fb4ff"}, {"e-harness", "#a78bfa"},
	{"pal-yellow", "#ffd98a"}, {"pal-orange", "#f6b48c"}, {"pal-green", "#b9e2b9"}, {"pal-pink", "#e9b6d6"}, {"pal-blue", "#a9c8f5"}, {"pal-gray", "#cfc6bd"},
}

// Step is a type step: size and line height in px.
type Step struct {
	Name         string
	Size, Height float64
}

// Type is the type scale. body is the app's 13px/1.6.
var Type = []Step{
	{"caption", 11.5, 16}, {"small", 12, 18}, {"label", 13, 20}, {"body", 13, 21}, {"reading", 14, 23},
	{"title", 15, 22}, {"headline", 21, 28}, {"display", 30, 36}, {"hero", 48, 52},
}

// Space is the spacing scale, 0–6, in px.
var Space = []int{0, 4, 8, 12, 16, 24, 32}

// Radius names corner radii, in px (pill and full are 999).
var Radius = map[string]int{"none": 0, "sm": 4, "control": 8, "field": 10, "card": 12, "sheet": 14, "pill": 999, "full": 999}

// Tone names the color tokens text, icons and borders may use.
var Tone = []string{"text", "bright", "muted", "faint", "accent", "accent-dim", "ok", "warn", "err", "accent2", "ink", "e-claude", "e-codex", "e-harness"}

// Surface names the background tokens a Box may use.
var Surface = []string{"none", "bg", "panel", "raise", "sheet", "line", "line3", "accent-bg", "ok-bg", "warn-bg", "err-bg", "accent", "bright"}

// Palette names the content hues (whiteboard notes and the like); themes map them.
var Palette = []string{"yellow", "orange", "green", "pink", "blue", "gray"}

// Fonts are the font stacks: the app's sans, mono, and the board's hand.
var Fonts = map[string]string{
	"sans": `-apple-system, BlinkMacSystemFont, Inter, system-ui, sans-serif`,
	"mono": `"JetBrains Mono", ui-monospace, "SF Mono", SFMono-Regular, Menlo, Consolas, monospace`,
	"hand": `Caveat, "Bradley Hand", cursive`,
}

// TokensCSS is the primitives as CSS custom properties: what web/kit.css is written against.
func TokensCSS() string {
	var b strings.Builder
	b.WriteString(":root {\n")
	for _, c := range append(append([]Color{}, Colors...), kitColors...) {
		fmt.Fprintf(&b, "  --%s: %s;\n", c.Name, c.Value)
	}
	for _, f := range []string{"sans", "mono", "hand"} {
		fmt.Fprintf(&b, "  --%s: %s;\n", f, Fonts[f])
	}
	for i, s := range Space {
		fmt.Fprintf(&b, "  --s%d: %dpx;\n", i, s)
	}
	names := make([]string, 0, len(Radius))
	for n := range Radius {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(&b, "  --r-%s: %dpx;\n", n, Radius[n])
	}
	for _, s := range Type {
		fmt.Fprintf(&b, "  --t-%s: %gpx; --lh-%s: %gpx;\n", s.Name, s.Size, s.Name, s.Height)
	}
	b.WriteString("}\n")
	return b.String()
}
