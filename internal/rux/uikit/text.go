package uikit

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Text draws an expanded document as plain text, w columns wide: the terminal's renderer of the
// same atoms web/kit.js draws. Rows lay their children side by side (fixed widths for the
// sidebar, details and nav columns), and everything else stacks. Color is the TUI's job; this
// shows that one document reaches both.
func Text(e *Expanded, w int) string {
	t := &textR{state: e.State}
	return strings.Join(t.node(e.Root, nil, max(w, 20)), "\n") + "\n"
}

type textR struct{ state map[string]any }

type item struct {
	as    string
	value any
	index int
}

var glyphs = map[string]string{
	"calendar": "▦", "list": "≡", "tree": "⑂", "sidebar": "◧", "search": "⌕", "folder": "▸", "folder-plus": "+", "spark": "✳",
	"pulse": "∿", "gear": "⚙", "compose": "✎", "more": "⋯", "info": "ⓘ", "back": "‹", "chevron": "›", "chevron-down": "▾",
	"paperclip": "⌇", "arrow-up": "↑", "stop": "■", "check": "✓", "x": "✕", "sliders": "≣", "contrast": "◐", "sparkle": "✦",
	"users": "☺", "play": "▶", "pause": "❚❚", "plus": "+", "minus": "−", "expand": "⤢", "dollar": "$", "split": "◫",
}

var textWidths = map[string]int{"sidebar": 30, "details": 30, "nav": 24, "tile": 2}

func (t *textR) node(n *Node, items []item, w int) []string {
	if n == nil || (n.Visible != nil && !truthy(t.ev(n.Visible, items))) {
		return nil
	}
	p := map[string]any{}
	for k, v := range n.Props {
		if k != "press" {
			p[k] = t.ev(v, items)
		}
	}
	str := func(k string) string {
		if v, ok := p[k]; ok && v != nil {
			return fmt.Sprint(v)
		}
		return ""
	}
	clip := func(s string) []string { return []string{ansi.Truncate(s, w, "…")} }
	switch n.Type {
	case "Each":
		var out []string
		list, _ := p["of"].([]any)
		for i, it := range list {
			sub := append(append([]item{}, items...), item{as: strOr(p["as"], "item"), value: it, index: i})
			for _, c := range n.Children {
				out = append(out, t.node(c, sub, w)...)
			}
		}
		return out
	case "Box":
		if str("hideOn") == "desktop" {
			return nil
		}
		inner := w
		if str("border") != "" && str("border") != "none" && str("edge") == "" {
			inner = w - 4
		}
		var lines []string
		if str("dir") == "row" {
			lines = t.row(n.Children, items, inner)
		} else {
			for _, c := range n.Children {
				lines = append(lines, t.node(c, items, inner)...)
			}
		}
		switch {
		case inner != w:
			out := []string{"┌" + strings.Repeat("─", w-2) + "┐"}
			for _, l := range lines {
				out = append(out, "│ "+pad(l, inner)+" │")
			}
			return append(out, "└"+strings.Repeat("─", w-2)+"┘")
		case str("edge") == "bottom":
			return append(lines, strings.Repeat("─", w))
		case str("edge") == "top":
			return append([]string{strings.Repeat("─", w)}, lines...)
		}
		return lines
	case "Spacer":
		return nil
	case "Divider":
		if s := str("text"); s != "" {
			side := max((w-ansi.StringWidth(s)-2)/2, 1)
			return clip(strings.Repeat("─", side) + " " + s + " " + strings.Repeat("─", side))
		}
		return []string{strings.Repeat("─", w)}
	case "Text":
		s := str("text")
		if p["upper"] == true {
			s = strings.ToUpper(s)
		}
		if p["wrap"] == true {
			return wrap(s, w)
		}
		return clip(s)
	case "Icon":
		return []string{glyphs[str("name")]}
	case "Badge":
		return []string{"[" + str("text") + "]"}
	case "Dot":
		if str("status") == "asleep" || str("status") == "muted" {
			return []string{"○"}
		}
		return []string{"●"}
	case "Avatar":
		return []string{"[" + str("text") + "]"}
	case "Kbd", "Link":
		return clip(strOr(p["text"], ""))
	case "Code":
		return clip(str("code"))
	case "Caret":
		return []string{"▋"}
	case "Button":
		return []string{"[ " + str("label") + " ]"}
	case "IconButton":
		return []string{glyphs[str("icon")]}
	case "Input":
		if v := str("value"); v != "" {
			return clip("› " + v)
		}
		return clip("› " + str("placeholder"))
	case "Toggle", "Checkbox":
		if truthy(p["value"]) {
			return []string{"[x]"}
		}
		return []string{"[ ]"}
	case "Segmented", "Select":
		var parts []string
		opts, _ := p["options"].([]any)
		if p["plain"] == true {
			return []string{strings.TrimSpace(str("label")+" "+str("value")) + " ▾"}
		}
		for _, o := range opts {
			v, l := o, o
			if m, ok := o.(map[string]any); ok {
				v, l = m["value"], strOr(m["label"], fmt.Sprint(m["value"]))
			}
			if fmt.Sprint(v) == str("value") {
				parts = append(parts, "["+fmt.Sprint(l)+"]")
			} else {
				parts = append(parts, " "+fmt.Sprint(l)+" ")
			}
		}
		return clip(strings.Join(parts, ""))
	case "ProgressBar":
		f, m := num(p["value"]), num(p["max"])
		if m == 0 {
			m = 1
		}
		n := int(float64(min(w, 30)) * min(f/m, 1))
		return []string{strings.Repeat("▓", n) + strings.Repeat("░", min(w, 30)-n)}
	case "ProgressRing":
		return []string{fmt.Sprintf("◔ %s", str("label"))}
	case "Chart":
		series, _ := p["series"].([]any)
		var data []any
		if len(series) > 0 {
			data, _ = series[0].(map[string]any)["data"].([]any)
		}
		top := 0.0
		for _, d := range data {
			top = max(top, num(d))
		}
		bars := []rune("▁▂▃▄▅▆▇█")
		var b strings.Builder
		for _, d := range data {
			i := 0
			if top > 0 {
				i = int(num(d) / top * float64(len(bars)-1))
			}
			b.WriteRune(bars[i])
		}
		return []string{b.String()}
	case "Table":
		return t.table(p, w)
	case "NodeMap":
		nodes, _ := p["nodes"].([]any)
		var out []string
		for _, x := range nodes {
			m, _ := x.(map[string]any)
			out = append(out, clip(fmt.Sprintf("%s● %v — %v", strings.Repeat("  ", int(num(m["col"]))), m["title"], strOr(m["sub"], "")))...)
		}
		return out
	}
	return []string{"?" + n.Type}
}

// row lays children side by side. Children that draw one line join on one line, a Spacer
// pushing what follows to the right; otherwise each child gets a column.
func (t *textR) row(kids []*Node, items []item, w int) []string {
	var cols [][]string
	var widths []int
	multi := false
	spacerAt := -1
	fixed, flex := 0, 0
	for _, c := range kids {
		if c.Type == "Spacer" {
			spacerAt = len(cols)
			continue
		}
		cw := 0
		if c.Type == "Box" {
			if s, _ := c.Props["width"].(string); textWidths[s] > 0 {
				cw = textWidths[s]
			}
		}
		lines := t.node(c, items, max(cw, w/2))
		if len(lines) == 0 {
			continue
		}
		if len(lines) > 1 || cw > 2 {
			multi = true
		}
		cols, widths = append(cols, lines), append(widths, cw)
		if cw > 0 {
			fixed += cw + 1
		} else {
			flex++
		}
	}
	if !multi {
		var left, right []string
		for i, c := range cols {
			s := strings.Join(c, " ")
			if spacerAt >= 0 && i >= spacerAt {
				right = append(right, s)
			} else {
				left = append(left, s)
			}
		}
		l, r := strings.Join(left, " "), strings.Join(right, " ")
		if r == "" {
			return []string{ansi.Truncate(l, w, "…")}
		}
		gap := w - ansi.StringWidth(l) - ansi.StringWidth(r)
		if gap < 1 {
			return []string{ansi.Truncate(l+" "+r, w, "…")}
		}
		return []string{l + strings.Repeat(" ", gap) + r}
	}
	// Columns: re-render flexible children at their share of the width.
	share := max((w-fixed)/max(flex, 1)-1, 10)
	i := 0
	for _, c := range kids {
		if c.Type == "Spacer" {
			continue
		}
		if i < len(widths) && widths[i] == 0 {
			cols[i] = t.node(c, items, share)
			widths[i] = share
		}
		i++
	}
	height := 0
	for _, c := range cols {
		height = max(height, len(c))
	}
	out := make([]string, height)
	for li := range out {
		var b strings.Builder
		for ci, c := range cols {
			l := ""
			if li < len(c) {
				l = c[li]
			}
			if ci > 0 {
				b.WriteString("│")
			}
			b.WriteString(pad(l, widths[ci]))
		}
		out[li] = strings.TrimRight(b.String(), " ")
	}
	return out
}

func (t *textR) table(p map[string]any, w int) []string {
	cols, _ := p["columns"].([]any)
	rows, _ := p["rows"].([]any)
	keys, heads := []string{}, []string{}
	for _, c := range cols {
		if m, ok := c.(map[string]any); ok {
			keys, heads = append(keys, fmt.Sprint(m["key"])), append(heads, strOr(m["label"], fmt.Sprint(m["key"])))
		} else {
			keys, heads = append(keys, fmt.Sprint(c)), append(heads, fmt.Sprint(c))
		}
	}
	grid := [][]string{heads}
	for _, r := range rows {
		m, _ := r.(map[string]any)
		var line []string
		for _, k := range keys {
			line = append(line, strOr(m[k], ""))
		}
		grid = append(grid, line)
	}
	widths := make([]int, len(keys))
	for _, r := range grid {
		for i, c := range r {
			widths[i] = max(widths[i], ansi.StringWidth(c))
		}
	}
	var out []string
	for _, r := range grid {
		var b strings.Builder
		for i, c := range r {
			b.WriteString(pad(c, widths[i]+2))
		}
		out = append(out, ansi.Truncate(strings.TrimRight(b.String(), " "), w, "…"))
	}
	return out
}

// ev evaluates a runtime expression, as web/kit.js does.
func (t *textR) ev(v any, items []item) any {
	switch e := v.(type) {
	case []any:
		out := make([]any, len(e))
		for i, x := range e {
			out[i] = t.ev(x, items)
		}
		return out
	case map[string]any:
		switch {
		case e["$state"] != nil:
			return ptr(t.state, fmt.Sprint(e["$state"]))
		case e["$bindState"] != nil:
			return ptr(t.state, fmt.Sprint(e["$bindState"]))
		case e["$item"] != nil:
			if r := itemPath(items, fmt.Sprint(e["$item"])); r != nil {
				return r
			}
			return e["default"]
		case e["$cond"] != nil:
			if truthy(t.ev(e["$cond"], items)) {
				return t.ev(e["$then"], items)
			}
			return t.ev(e["$else"], items)
		case e["$eq"] != nil, e["$neq"] != nil:
			xs, _ := t.ev(firstOf(e["$eq"], e["$neq"]), items).([]any)
			eq := len(xs) == 2 && fmt.Sprint(xs[0]) == fmt.Sprint(xs[1]) && (xs[0] == nil) == (xs[1] == nil)
			return eq == (e["$eq"] != nil)
		case e["$not"] != nil:
			return !truthy(t.ev(e["$not"], items))
		case e["$and"] != nil, e["$or"] != nil:
			xs, _ := t.ev(firstOf(e["$and"], e["$or"]), items).([]any)
			all, any := true, false
			for _, x := range xs {
				all, any = all && truthy(x), any || truthy(x)
			}
			if e["$and"] != nil {
				return all
			}
			return any
		case e["$concat"] != nil:
			xs, _ := t.ev(e["$concat"], items).([]any)
			var b strings.Builder
			for _, x := range xs {
				if x != nil {
					b.WriteString(fmt.Sprint(x))
				}
			}
			return b.String()
		case e["$len"] != nil:
			xs, _ := t.ev(e["$len"], items).([]any)
			return float64(len(xs))
		}
		out := map[string]any{}
		for k, x := range e {
			out[k] = t.ev(x, items)
		}
		return out
	}
	return v
}

func firstOf(a, b any) any {
	if a != nil {
		return a
	}
	return b
}

func itemPath(items []item, path string) any {
	segs := strings.Split(path, ".")
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].as == segs[0] {
			return dig(items[i].value, segs[1:])
		}
	}
	if len(items) == 0 {
		return nil
	}
	return dig(items[len(items)-1].value, segs)
}

func dig(v any, segs []string) any {
	for _, s := range segs {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[s]
	}
	return v
}

func ptr(state map[string]any, path string) any {
	var v any = state
	for _, s := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if s == "" {
			continue
		}
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[s]
	}
	return v
}

func strOr(v any, def string) string {
	if v == nil {
		return def
	}
	return fmt.Sprint(v)
}

func num(v any) float64 {
	f, _ := v.(float64)
	return f
}

func pad(s string, w int) string {
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0))
}

func wrap(s string, w int) []string {
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && ansi.StringWidth(line)+1+ansi.StringWidth(word) > w {
			out = append(out, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}
