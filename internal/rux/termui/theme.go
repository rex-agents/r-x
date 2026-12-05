package termui

// Themes: a /next theme spec (ds/theme.ts ThemeSpec: colors, mode, shape, density, type) mapped
// onto terminal roles. Every color is a lipgloss.CompleteColor so it degrades with the terminal:
// truecolor uses the theme's hex, 256-color the nearest xterm color, and 16-color a semantic ANSI
// color picked by hue (an accent that's blue stays blue) rather than the nearest by distance,
// which on 16 colors is mostly grey.
//
// The terminal keeps its own background. When the theme's mode doesn't match the terminal's (a
// light theme in a dark terminal), body text stays the terminal's own foreground and the hues
// (accent and tones) are lifted to 3:1 contrast against the terminal's background.

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Theme is a resolved theme: terminal colors for each role, and the shape and density dials.
type Theme struct {
	Name, Mode string
	Text       lipgloss.TerminalColor
	Muted      lipgloss.TerminalColor
	Accent     lipgloss.TerminalColor
	AccentText lipgloss.TerminalColor // text on an accent fill
	Border     lipgloss.TerminalColor
	Success    lipgloss.TerminalColor
	Warning    lipgloss.TerminalColor
	Danger     lipgloss.TerminalColor
	Info       lipgloss.TerminalColor
	Background lipgloss.TerminalColor // the theme's own background, for --paint
	// Signals (signals.go; web/src/ds/signalTokens.ts): the agents' own hue, separate from Accent,
	// and Needs, for decisions and anything waiting for the person.
	Agent lipgloss.TerminalColor
	Needs lipgloss.TerminalColor
	// Library roles (TUIKit; web/src/ds/libraryTokens.ts): Service is connectors and services
	// (cyan in the kit; the info hue), Selection the fill of a selected row or cell (the accent
	// mixed into the background, the artboards' #1F2633 on graphite; nil when the theme's colors
	// aren't known, then use reverse video), and Syntax the code colors.
	Service   lipgloss.TerminalColor
	Selection lipgloss.TerminalColor
	Syntax    Syntax

	Rounded bool // shape.radius > 0
	Borders bool // shape.borderWidth > 0
	Thick   bool // shape.borderWidth >= 2
	Upper   bool // type.headingCase uppercase
	Density int  // 0 compact, 1 cozy, 2 comfortable
}

// Syntax is the code colors (colors.syntax in a theme spec; ds/libraryTokens.ts --syn-*).
type Syntax struct {
	Keyword, String, Number, Function, Type, Property, Tag, Comment lipgloss.TerminalColor
}

// syntaxDefaults are TUIKit's palette per mode (graphite's on dark, paper's on light).
var syntaxDefaults = map[string]map[string]string{
	"dark":  {"keyword": "#c9a3ff", "string": "#f2c97d", "number": "#f59e7a", "function": "#7fc8f8", "type": "#8ea2ff", "property": "#e4e4e7", "tag": "#7fc8f8", "comment": "#6b6c73"},
	"light": {"keyword": "#8a3fd1", "string": "#a15c00", "number": "#c2410c", "function": "#0b6ba8", "type": "#2f55d4", "property": "#2f55d4", "tag": "#0b6ba8", "comment": "#6b6b73"},
}

// The defaults per mode (ds/theme.ts seeds), used where the spec gives no color.
var defaults = map[string]map[string]string{
	"dark":  {"background": "#0f1115", "text": "#e6e6e6", "muted": "#9aa0aa", "accent": "#7aa2ff", "success": "#4cc38a", "warning": "#e5b53c", "danger": "#ef6461", "info": "#5cb8e6", "agent": "#3ee0a0", "needs": "#f5b94a"},
	"light": {"background": "#fafaf9", "text": "#1d1b18", "muted": "#6b6660", "accent": "#3a5bd9", "success": "#1f8a4c", "warning": "#a46a00", "danger": "#c4302b", "info": "#1f6fa8", "agent": "#0b8a5a", "needs": "#a86a00"},
}

// ResolveTheme maps a merged theme spec (wsspec.MergeTheme) to terminal colors. termDark is
// whether the terminal's background is dark (lipgloss.HasDarkBackground).
func ResolveTheme(spec map[string]any, termDark bool) Theme {
	colors, _ := spec["colors"].(map[string]any)
	mode, _ := spec["mode"].(string)
	if bg, ok := colors["background"].(string); ok {
		if rgb, ok := parseHex(bg); ok {
			mode = "light"
			if luminance(rgb) < 0.4 {
				mode = "dark"
			}
		}
	}
	if mode != "light" {
		mode = "dark"
	}
	termMode := "light"
	if termDark {
		termMode = "dark"
	}
	against := rgb{0x10, 0x10, 0x10}
	if !termDark {
		against = rgb{0xf8, 0xf8, 0xf8}
	}
	color := func(role string) string {
		if s, ok := colors[role].(string); ok {
			if _, ok := parseHex(s); ok {
				return s
			}
		}
		return defaults[mode][role]
	}
	matches := mode == termMode
	hue := func(role string, ansi string) lipgloss.TerminalColor {
		hex := color(role)
		c, _ := parseHex(hex)
		if !matches || contrast(c, against) < 3 {
			c = lift(c, against, 3)
		}
		return complete(c, ansi)
	}
	t := Theme{Mode: mode, Rounded: true, Borders: true, Density: 1}
	t.Name, _ = spec["name"].(string)
	if matches {
		tc, _ := parseHex(color("text"))
		t.Text = complete(lift(tc, against, 4.5), "")
		mc, _ := parseHex(color("muted"))
		if _, given := colors["muted"]; !given {
			mc = mix(tc, mustHex(color("background")), 0.4)
		}
		t.Muted = complete(lift(mc, against, 3), "8")
	} else {
		t.Text = lipgloss.NoColor{}
		t.Muted = lipgloss.ANSIColor(8)
	}
	t.Accent = hue("accent", "")
	t.Success = hue("success", "2")
	t.Warning = hue("warning", "3")
	t.Danger = hue("danger", "1")
	t.Info = hue("info", "6")
	t.Agent = hue("agent", "2")
	t.Needs = hue("needs", "3")
	t.Service = t.Info
	syn, _ := colors["syntax"].(map[string]any)
	synHue := func(role, ansi string) lipgloss.TerminalColor {
		hex, _ := syn[role].(string)
		c, ok := parseHex(hex)
		if !ok {
			c, _ = parseHex(syntaxDefaults[mode][role])
		}
		if !matches || contrast(c, against) < 3 {
			c = lift(c, against, 3)
		}
		return complete(c, ansi)
	}
	t.Syntax = Syntax{
		Keyword: synHue("keyword", "5"), String: synHue("string", "3"), Number: synHue("number", "1"), Function: synHue("function", "6"),
		Type: synHue("type", "4"), Property: synHue("property", ""), Tag: synHue("tag", "6"), Comment: synHue("comment", "8"),
	}
	ac, _ := parseHex(color("accent"))
	if luminance(ac) > 0.45 {
		t.AccentText = lipgloss.Color("#000000")
	} else {
		t.AccentText = lipgloss.Color("#ffffff")
	}
	t.Border = t.Muted
	bgc, _ := parseHex(color("background"))
	t.Background = complete(bgc, "")
	if ac, ok := t.Accent.(lipgloss.CompleteColor); ok {
		t.Selection = lipgloss.Color(mix(bgc, mustHex(ac.TrueColor), 0.18).hex())
	}
	if shape, ok := spec["shape"].(map[string]any); ok {
		if r, ok := shape["radius"].(float64); ok {
			t.Rounded = r > 0
		}
		if b, ok := shape["borderWidth"].(float64); ok {
			t.Borders, t.Thick = b > 0, b >= 2
		}
	}
	if ty, ok := spec["type"].(map[string]any); ok {
		t.Upper = ty["headingCase"] == "uppercase"
	}
	switch spec["density"] {
	case "compact":
		t.Density = 0
	case "comfortable":
		t.Density = 2
	}
	return t
}

// Tone is the color of a catalog tone (default, muted, accent, success, warning, danger, info) or
// a signal role (agent, needs).
func (t Theme) Tone(tone string) lipgloss.TerminalColor {
	switch tone {
	case "muted":
		return t.Muted
	case "accent":
		return t.Accent
	case "success":
		return t.Success
	case "warning":
		return t.Warning
	case "danger":
		return t.Danger
	case "info":
		return t.Info
	case "agent":
		return t.Agent
	case "needs":
		return t.Needs
	}
	return t.Text
}

// Border is the panel border style the theme asks for.
func (t Theme) BorderStyle() lipgloss.Border {
	switch {
	case t.Thick:
		return lipgloss.ThickBorder()
	case t.Rounded:
		return lipgloss.RoundedBorder()
	}
	return lipgloss.NormalBorder()
}

type rgb struct{ r, g, b uint8 }

func parseHex(s string) (rgb, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return rgb{}, false
	}
	n, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return rgb{}, false
	}
	return rgb{uint8(n >> 16), uint8(n >> 8), uint8(n)}, true
}

func mustHex(s string) rgb { c, _ := parseHex(s); return c }

func (c rgb) hex() string { return fmt.Sprintf("#%02x%02x%02x", c.r, c.g, c.b) }

func lin(v uint8) float64 {
	f := float64(v) / 255
	if f <= 0.03928 {
		return f / 12.92
	}
	return math.Pow((f+0.055)/1.055, 2.4)
}

func luminance(c rgb) float64 { return 0.2126*lin(c.r) + 0.7152*lin(c.g) + 0.0722*lin(c.b) }

func contrast(a, b rgb) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func mix(a, b rgb, t float64) rgb {
	f := func(x, y uint8) uint8 { return uint8(math.Round(float64(x)*(1-t) + float64(y)*t)) }
	return rgb{f(a.r, b.r), f(a.g, b.g), f(a.b, b.b)}
}

// lift moves c towards white (on a dark background) or black (on a light one) until it has
// min contrast against bg, keeping its hue as long as it can.
func lift(c, bg rgb, min float64) rgb {
	if contrast(c, bg) >= min {
		return c
	}
	to := rgb{255, 255, 255}
	if luminance(bg) > 0.4 {
		to = rgb{0, 0, 0}
	}
	for t := 0.05; t <= 1; t += 0.05 {
		if m := mix(c, to, t); contrast(m, bg) >= min {
			return m
		}
	}
	return to
}

// complete is c at every color depth: its hex, the nearest xterm-256 color, and a semantic ANSI
// color (ansi16 when given, else one picked by hue).
func complete(c rgb, ansi16 string) lipgloss.TerminalColor {
	if ansi16 == "" {
		ansi16 = strconv.Itoa(ansiByHue(c))
	}
	return lipgloss.CompleteColor{TrueColor: c.hex(), ANSI256: strconv.Itoa(nearest256(c)), ANSI: ansi16}
}

// nearest256 is the closest color of the xterm-256 cube or grey ramp.
func nearest256(c rgb) int {
	levels := []int{0, 95, 135, 175, 215, 255}
	idx := func(v uint8) int {
		best, bd := 0, 1<<30
		for i, l := range levels {
			if d := abs(int(v) - l); d < bd {
				best, bd = i, d
			}
		}
		return best
	}
	ri, gi, bi := idx(c.r), idx(c.g), idx(c.b)
	cube := 16 + 36*ri + 6*gi + bi
	cd := dist(c, rgb{uint8(levels[ri]), uint8(levels[gi]), uint8(levels[bi])})
	avg := (int(c.r) + int(c.g) + int(c.b)) / 3
	gi2 := min(max((avg-8+5)/10, 0), 23)
	gv := uint8(8 + 10*gi2)
	if dist(c, rgb{gv, gv, gv}) < cd {
		return 232 + gi2
	}
	return cube
}

func dist(a, b rgb) int {
	dr, dg, db := int(a.r)-int(b.r), int(a.g)-int(b.g), int(a.b)-int(b.b)
	return dr*dr + dg*dg + db*db
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// ansiByHue picks the ANSI color (0-15) that names c's hue: greys by lightness, then red,
// yellow, green, cyan, blue or magenta, bright when c is light.
func ansiByHue(c rgb) int {
	r, g, b := float64(c.r)/255, float64(c.g)/255, float64(c.b)/255
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	l := (mx + mn) / 2
	sat := 0.0
	if mx != mn {
		if l > 0.5 {
			sat = (mx - mn) / (2 - mx - mn)
		} else {
			sat = (mx - mn) / (mx + mn)
		}
	}
	if sat < 0.18 {
		switch {
		case l < 0.2:
			return 0
		case l < 0.55:
			return 8
		case l < 0.85:
			return 7
		}
		return 15
	}
	var h float64
	switch mx {
	case r:
		h = math.Mod((g-b)/(mx-mn), 6)
	case g:
		h = (b-r)/(mx-mn) + 2
	default:
		h = (r-g)/(mx-mn) + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	var base int
	switch {
	case h < 20 || h >= 335:
		base = 1
	case h < 70:
		base = 3
	case h < 165:
		base = 2
	case h < 195:
		base = 6
	case h < 260:
		base = 4
	default:
		base = 5
	}
	if l > 0.6 {
		base += 8
	}
	return base
}

// Presets are the web app's built-in themes (ds/theme.ts THEME_PRESETS, with the homescreen
// canvas's workspace themes from ds/presets.ts), for applyThemePreset when guide.json has none.
// web/src/ds/presets.test.ts checks this copy has every web preset.
var Presets = map[string]string{
	"midnight":  `{"name":"Midnight","mode":"dark","colors":{"background":"#0e1116","accent":"#7aa2ff"},"shape":{"radius":8,"borderWidth":1,"gap":4},"density":"cozy"}`,
	"parchment": `{"name":"Parchment","mode":"light","colors":{"background":"#f6f3ee","text":"#1d1b18","accent":"#b4441c"},"shape":{"radius":4,"borderWidth":1,"gap":8},"density":"comfortable"}`,
	"terminal":  `{"name":"Terminal","mode":"dark","colors":{"background":"#050805","text":"#c8f7c5","accent":"#4ce06b"},"type":{"headingCase":"uppercase"},"shape":{"radius":0,"borderWidth":1,"gap":2},"density":"compact"}`,
	"soft":      `{"name":"Soft","mode":"light","colors":{"background":"#eef0f7","accent":"#6b5cff"},"shape":{"radius":18,"borderWidth":0,"gap":12},"density":"comfortable"}`,
	"legible":   `{"name":"Hyperlegible","mode":"dark","colors":{"background":"#000000","text":"#ffffff","accent":"#ffd400"},"shape":{"radius":6,"borderWidth":2,"gap":6},"density":"comfortable"}`,
	// The homescreen canvas's workspace themes (web/src/ds/presets.ts).
	"daylight": `{"name":"Daylight","mode":"light","colors":{"background":"#FFFFFF","surface":"#F5F5F7","text":"#1D1D1F","muted":"#66666B","accent":"#2B66F7","accentText":"#FFFFFF","success":"#0B7A50","agent":"#0B7A50","sidebar":{"background":"#F5F5F7"}},"fonts":{"sans":"Inter","display":"Inter","mono":"Geist Mono"},"type":{"size":15,"headingWeight":700},"shape":{"radius":14,"borderWidth":1,"gap":0,"controls":"pill"},"density":"cozy","elevation":0.2,"selection":"fill"}`,
	"dusk":     `{"name":"Dusk","mode":"light","colors":{"background":"#FFFFFF","surface":"#F6F6F8","text":"#16161A","muted":"#62626B","accent":"#4F5BD5","accentText":"#FFFFFF","success":"#0B7A50","agent":"#0B7A50","sidebar":{"background":"#17182B","text":"#ECECF4","muted":"#A3A4BC","line":"#3C3D4D","active":"#313659","agent":"#3EE0A0"},"rail":{"background":"#0F1020","text":"#ECECF4","muted":"#A3A4BC","agent":"#3EE0A0"}},"fonts":{"sans":"Inter","display":"Inter","mono":"Geist Mono"},"type":{"size":15,"headingWeight":700},"shape":{"radius":8,"borderWidth":1,"gap":0,"controls":"rounded"},"density":"cozy","elevation":0.25,"selection":"tint"}`,
	"graphite": `{"name":"Graphite","mode":"dark","colors":{"background":"#0F1012","surface":"#1A1B1F","text":"#E4E4E7","muted":"#8C8D94","accent":"#8EA2FF","accentText":"#0B0B10","success":"#3EE0A0","agent":"#3EE0A0","sidebar":{"background":"#121316"},"chrome":{"background":"#131417"},"syntax":{"keyword":"#C9A3FF","string":"#F2C97D","number":"#F59E7A","type":"#8EA2FF","tag":"#7FC8F8","comment":"#6B6C73","function":"#E4E4E7","property":"#E4E4E7"}},"fonts":{"sans":"Inter","display":"Inter","mono":"Geist Mono"},"type":{"size":14,"headingWeight":600},"selection":"tint","shape":{"radius":6,"borderWidth":1,"gap":0},"density":"compact","elevation":0.3}`,
	"paper":    `{"name":"Paper","mode":"light","colors":{"background":"#FFFFFF","surface":"#F6F7F8","text":"#18181B","muted":"#5F5F66","accent":"#2F55D4","accentText":"#FFFFFF","success":"#0B7A50","agent":"#0B7A50","sidebar":{"background":"#F6F7F8"},"syntax":{"keyword":"#8A3FD1","string":"#A15C00","type":"#2F55D4","property":"#2F55D4","comment":"#6B6B73","function":"#18181B"}},"fonts":{"sans":"Inter","display":"Newsreader","mono":"Geist Mono"},"type":{"size":16,"scale":1.25,"lineHeight":1.6,"headingWeight":600,"measure":80},"selection":"tint","shape":{"radius":6,"borderWidth":1,"gap":0},"density":"comfortable","elevation":0.15}`,
	"ink":      `{"name":"Ink","mode":"dark","colors":{"background":"#18181C","surface":"#1F1F24","text":"#ECECEF","muted":"#92929B","accent":"#7AB8FF","success":"#3EE0A0","agent":"#3EE0A0","sidebar":{"background":"#141417"},"rail":{"background":"#121215"},"link":"#8CC2FF"},"fonts":{"sans":"Inter","display":"Source Serif 4","mono":"Geist Mono","reading":"Source Serif 4"},"type":{"size":16,"scale":1.25,"lineHeight":1.65,"headingWeight":700,"measure":76},"selection":"tint","shape":{"radius":6,"borderWidth":1,"gap":0},"density":"cozy","elevation":0.3}`,
	"cinema":   `{"name":"Cinema","mode":"dark","colors":{"background":"#0B0D14","surface":"#1A1C26","text":"#F5F5F7","muted":"#9A9BA6","accent":"#8EA2FF","accentText":"#0B0D14","success":"#3EE0A0","warning":"#F5B94A","agent":"#3EE0A0","needs":"#F5B94A"},"fonts":{"sans":"Inter","display":"Inter","mono":"Geist Mono"},"type":{"size":17,"headingWeight":800},"shape":{"radius":16,"borderWidth":0,"gap":8,"controls":"pill"},"density":"comfortable","elevation":0.8,"motion":"lively","tvFocus":"lift"}`,
	"ember":    `{"name":"Ember","mode":"dark","colors":{"background":"#141017","surface":"#221C26","text":"#FBF6F2","muted":"#B3A7A2","accent":"#FFB07A","accentText":"#2A1407","success":"#3EE0A0","warning":"#F5B94A","info":"#8EA2FF","agent":"#3EE0A0","needs":"#F5B94A","you":"#8EA2FF"},"fonts":{"sans":"Plus Jakarta Sans","display":"Plus Jakarta Sans","mono":"Geist Mono"},"type":{"size":17,"headingWeight":800},"shape":{"radius":14,"borderWidth":0,"gap":8,"controls":"pill"},"density":"comfortable","elevation":0.7,"motion":"subtle","tvFocus":"ring"}`,
	"void":     `{"name":"Void","mode":"dark","colors":{"background":"#08080A","surface":"#141418","text":"#EDEDEF","muted":"#8B8B93","accent":"#8EA2FF","accentText":"#0B0B10","success":"#3EE0A0","warning":"#F5B94A","agent":"#3EE0A0","needs":"#F5B94A","you":"#8EA2FF","sidebar":{"background":"#0B0B0E","line":"#1E1E23"},"chrome":{"background":"#08080A","line":"#1E1E23"}},"fonts":{"sans":"Geist","display":"Geist","mono":"Geist Mono"},"type":{"size":15,"headingWeight":700},"shape":{"radius":14,"borderWidth":1,"gap":0,"controls":"pill"},"density":"cozy","elevation":0.5,"selection":"tint","focus":"glow"}`,
}
