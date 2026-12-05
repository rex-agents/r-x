// Package kit is the terminal component kit: the 27 terminal twins of the workspace components
// (docs/design/agentic-os-homescreen/TUIKit.dc.html) and the two screens built from them, the
// void (what bare rux tui-next shows) and the lead chat. Components are plain values with a
// Render method that returns lines of exactly the width asked for, so a host can lay them out
// however it likes; nothing here reads the network or the clock.
//
// Colors come from a termui.Theme through roles the artboards use: text, strong (bold text),
// muted, dim (rules and frames), accent (links, the composer, the selected path), the agents'
// green (Theme.Agent: the lead, working agents, done steps), warning (anything waiting on you),
// danger, info (services) and a selection fill (Theme.Selection).
package kit

import (
	"math"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/termui"
)

// Style is a theme as the kit's roles.
type Style struct {
	T   termui.Theme
	sel lipgloss.TerminalColor
	c   *termui.Ctx // draws the signals (marks, statuses, decisions) in the theme
}

// NewStyle is the kit's roles for a theme.
func NewStyle(t termui.Theme) Style {
	c := termui.NewCtx(nil, nil)
	c.Theme = t
	sel := t.Selection
	if sel == nil {
		sel = selection(t)
	}
	return Style{T: t, sel: sel, c: c}
}

// DefaultStyle is the kit on the default dark theme.
func DefaultStyle() Style { return NewStyle(termui.ResolveTheme(nil, true)) }

// selection is the fill of a selected row for a Theme built without ResolveTheme (no Selection):
// the accent mixed into the background (the artboards' #1F2633 on graphite), or nothing when the
// theme's colors aren't known (reverse video then).
func selection(t termui.Theme) lipgloss.TerminalColor {
	bg, ok1 := t.Background.(lipgloss.CompleteColor)
	ac, ok2 := t.Accent.(lipgloss.CompleteColor)
	if !ok1 || !ok2 {
		return nil
	}
	b, okb := hexRGB(bg.TrueColor)
	a, oka := hexRGB(ac.TrueColor)
	if !okb || !oka {
		return nil
	}
	f := func(x, y float64) float64 { return math.Round(x*0.82 + y*0.18) }
	m := [3]float64{f(b[0], a[0]), f(b[1], a[1]), f(b[2], a[2])}
	hex := "#"
	for _, v := range m {
		hex += strconv.FormatInt(int64(v)+0x100, 16)[1:]
	}
	return lipgloss.Color(hex)
}

func hexRGB(s string) ([3]float64, bool) {
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return [3]float64{}, false
	}
	n, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return [3]float64{}, false
	}
	return [3]float64{float64(n >> 16 & 0xff), float64(n >> 8 & 0xff), float64(n & 0xff)}, true
}

func (s Style) fg(c lipgloss.TerminalColor) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

// Text is body text.
func (s Style) Text(x string) string { return s.fg(s.T.Text).Render(x) }

// Strong is bold text: names, titles, the key of a hint.
func (s Style) Strong(x string) string { return s.fg(s.T.Text).Bold(true).Render(x) }

// Muted is secondary text.
func (s Style) Muted(x string) string { return s.fg(s.T.Muted).Render(x) }

// Dim is rules, frames and the furthest rows of a fading list.
func (s Style) Dim(x string) string { return s.fg(s.T.Border).Faint(true).Render(x) }

// Accent is links, the composer's frame, mentions.
func (s Style) Accent(x string) string { return s.fg(s.T.Accent).Render(x) }

// Good is the agents' green (Theme.Agent): working, done steps, connected.
func (s Style) Good(x string) string { return s.fg(s.agent()).Render(x) }

// GoodBold is the lead's mark.
func (s Style) GoodBold(x string) string { return s.fg(s.agent()).Bold(true).Render(x) }

// agent is Theme.Agent, or Success for a Theme built without ResolveTheme.
func (s Style) agent() lipgloss.TerminalColor {
	if s.T.Agent != nil {
		return s.T.Agent
	}
	return s.T.Success
}

// Warn is anything waiting on you.
func (s Style) Warn(x string) string { return s.fg(s.T.Warning).Render(x) }

// Bad is failures.
func (s Style) Bad(x string) string { return s.fg(s.T.Danger).Render(x) }

// Info is services and numbers in code.
func (s Style) Info(x string) string { return s.fg(s.T.Info).Render(x) }

// Sel is a selected row: bold text on the selection fill.
func (s Style) Sel(x string) string {
	st := lipgloss.NewStyle().Bold(true)
	if s.sel != nil {
		return st.Foreground(s.T.Text).Background(s.sel).Render(x)
	}
	return st.Reverse(true).Render(x)
}

// Tone colors x by a tone name: text, strong, muted, dim, accent, good, warn, bad, info, sel,
// and the signal roles agent, needs, danger.
func (s Style) Tone(tone, x string) string {
	switch tone {
	case "strong":
		return s.Strong(x)
	case "muted":
		return s.Muted(x)
	case "dim":
		return s.Dim(x)
	case "accent":
		return s.Accent(x)
	case "good":
		return s.Good(x)
	case "goodbold", "lead":
		return s.GoodBold(x)
	case "warn":
		return s.Warn(x)
	case "bad":
		return s.Bad(x)
	case "info":
		return s.Info(x)
	case "sel":
		return s.Sel(x)
	case "agent", "needs", "danger":
		return s.fg(s.T.Tone(tone)).Render(x)
	}
	return s.Text(x)
}

// Key is a key cap in a numbered choice: " 1 " selected, " 2 " bold otherwise.
func (s Style) Key(k string, selected bool) string {
	if selected {
		return s.Sel(" " + k + " ")
	}
	return s.Strong(" " + k + " ")
}

// Cursor is the composer's caret: a selected blank cell.
func (s Style) Cursor() string { return s.Sel(" ") }

// ---- text helpers ----

// W is the display width of x.
func W(x string) int { return ansi.StringWidth(x) }

// Fit truncates or pads x to exactly w columns.
func Fit(x string, w int) string {
	if w <= 0 {
		return ""
	}
	if W(x) > w {
		x = ansi.Truncate(x, w, "…")
	}
	return x + strings.Repeat(" ", max(w-W(x), 0))
}

// Trunc shortens x to at most w columns, with an ellipsis.
func Trunc(x string, w int) string {
	if w <= 0 {
		return ""
	}
	if W(x) > w {
		return ansi.Truncate(x, w, "…")
	}
	return x
}

// Pad is x padded with spaces to at least w columns.
func Pad(x string, w int) string { return x + strings.Repeat(" ", max(w-W(x), 0)) }

// Spread puts left and right at the two ends of w columns.
func Spread(left, right string, w int) string {
	gap := w - W(left) - W(right)
	if gap < 1 {
		return Fit(left+" "+right, w)
	}
	return left + strings.Repeat(" ", gap) + right
}

// Center puts x in the middle of w columns (left of middle when it can't be exact).
func Center(x string, w int) string {
	x = Trunc(x, w)
	l := (w - W(x)) / 2
	return Fit(strings.Repeat(" ", max(l, 0))+x, w)
}

// Block is lines as exactly h lines of exactly w columns (h < 0: as many as there are).
func Block(lines []string, w, h int) []string {
	if h < 0 {
		h = len(lines)
	}
	out := make([]string, h)
	for i := range out {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		out[i] = Fit(l, w)
	}
	return out
}

// Wrap word-wraps x (which may hold styles) to w columns.
func Wrap(x string, w int) []string {
	if w < 1 {
		return nil
	}
	var out []string
	for _, p := range strings.Split(x, "\n") {
		out = append(out, strings.Split(ansi.Wrap(p, w, ""), "\n")...)
	}
	return out
}

// Side lays blocks side by side, each widths[i] wide, gap columns apart.
func Side(blocks [][]string, widths []int, gap int) []string {
	h := 0
	for _, b := range blocks {
		h = max(h, len(b))
	}
	out := make([]string, h)
	for row := range out {
		var sb strings.Builder
		for i, b := range blocks {
			if i > 0 {
				sb.WriteString(strings.Repeat(" ", gap))
			}
			l := ""
			if row < len(b) {
				l = b[row]
			}
			sb.WriteString(Fit(l, widths[i]))
		}
		out[row] = sb.String()
	}
	return out
}

// Rule is a dim horizontal rule.
func (s Style) Rule(w int) string { return s.Dim(strings.Repeat("─", max(w, 0))) }

// Box draws body in a rounded frame w wide (the body is w-4 wide: a space each side). The title,
// when given, sits in the top edge ("╭─ title ──╮"); tone colors the frame (default dim) and
// titleTone the title (default strong).
func (s Style) Box(title string, body []string, w int, tone, titleTone string) []string {
	if w < 4 {
		return Block(body, w, -1)
	}
	edge := func(x string) string {
		if tone == "" {
			return s.Dim(x)
		}
		return s.Tone(tone, x)
	}
	top := edge("╭" + strings.Repeat("─", w-2) + "╮")
	if title != "" {
		t := Trunc(title, w-6)
		tt := s.Tone(cmpOr(titleTone, "strong"), t)
		top = edge("╭─ ") + tt + edge(" "+strings.Repeat("─", max(w-5-W(t), 0))+"╮")
	}
	out := []string{top}
	for _, l := range body {
		out = append(out, edge("│")+" "+Fit(l, w-4)+" "+edge("│"))
	}
	return append(out, edge("╰"+strings.Repeat("─", w-2)+"╯"))
}

// Meter is a bar of frac filled in tone, the rest dim ░, w cells wide.
func (s Style) Meter(frac float64, w int, tone string) string {
	frac = math.Max(0, math.Min(1, frac))
	full := int(math.Round(frac * float64(w)))
	return s.Tone(tone, strings.Repeat("█", full)) + s.Dim(strings.Repeat("░", w-full))
}

// Spark is values as a sparkline of ▁-█, scaled to the largest.
func Spark(vals []float64) string {
	ticks := []rune("▁▂▃▄▅▆▇█")
	hi := 0.0
	for _, v := range vals {
		hi = math.Max(hi, v)
	}
	var sb strings.Builder
	for _, v := range vals {
		i := 0
		if hi > 0 {
			i = int(math.Round(v / hi * float64(len(ticks)-1)))
		}
		sb.WriteRune(ticks[min(max(i, 0), len(ticks)-1)])
	}
	return sb.String()
}

// Hints is a row of key hints ("⏎ open", "esc back"), muted, gap spaces apart.
func (s Style) Hints(hints []string, gap int) string {
	return s.Muted(strings.Join(hints, strings.Repeat(" ", gap)))
}

func cmpOr(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
