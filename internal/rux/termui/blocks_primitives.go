package termui

// The primitives (web/src/render/catalogPrimitives.ts) in the terminal: one-line marks, and the
// containers (Box, Pressable, Popover, List, ScrollArea) a workspace builds its own rows, nodes
// and cards from in a block's slots.

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func init() {
	one := func(f func(c *Ctx, n *node) string) func(c *Ctx, n *node, w, h int) []string {
		return func(c *Ctx, n *node, w, h int) []string { return []string{fit(f(c, n), w)} }
	}
	register("Icon", block{render: one(func(c *Ctx, n *node) string {
		return c.toned(Icon(str(n.p, "name")), str(n.p, "tone"))
	})})
	register("StatusShape", block{render: one(func(c *Ctx, n *node) string {
		st := StatusOf(str(n.p, "status"))
		if boolp(n.p, "label") {
			return c.StatusBadge(st)
		}
		return c.StatusGlyph(st)
	})})
	register("GlyphTile", block{render: one(func(c *Ctx, n *node) string {
		g := cmpOr(str(n.p, "glyph"), "·")
		s := c.agentFg("◆ " + g)
		if b := int(num(n.p, "badge", 0)); b > 0 {
			s += " " + c.warn(fmt.Sprintf("?%d", b))
		}
		return s
	})})
	register("CountBadge", block{render: one(func(c *Ctx, n *node) string {
		if k := int(num(n.p, "count", -1)); k >= 0 {
			return c.warn(fmt.Sprintf("?%d", k))
		}
		return c.warn("●")
	})})
	register("PresenceDot", block{render: one(func(c *Ctx, n *node) string {
		if str(n.p, "kind") == "helper" {
			return c.agentFg("○")
		}
		return c.fg(c.presenceColor(cmpOr(str(n.p, "state"), "ready"))).Render("●")
	})})
	register("Avatar", block{render: one(func(c *Ctx, n *node) string {
		return c.accent("(" + initials(str(n.p, "name")) + ")")
	})})
	register("Chip", block{render: one(func(c *Ctx, n *node) string {
		label := str(n.p, "label")
		switch str(n.p, "kind") {
		case "thread":
			return c.StatusGlyph(StatusOf(str(n.p, "status"))) + " " + label
		case "pr":
			return c.accent("⇡ " + label)
		case "source":
			return c.muted("▸ ") + label
		case "mention":
			return c.agentFg("@" + strings.TrimPrefix(label, "@"))
		}
		return c.muted("#") + label
	})})
	register("Kbd", block{render: one(func(c *Ctx, n *node) string { return c.muted("[" + str(n.p, "keys") + "]") })})
	register("Spinner", block{render: one(func(c *Ctx, n *node) string {
		return c.agentFg("⟳ ") + c.muted(cmpOr(str(n.p, "label"), "Loading…"))
	})})
	register("Sparkline", block{render: func(c *Ctx, n *node, w, h int) []string {
		var d []float64
		for _, v := range asList(n.p["data"]) {
			if f, ok := v.(float64); ok {
				d = append(d, f)
			}
		}
		return []string{c.agentFg(c.spark(d, min(w, max(len(d), 8))))}
	}})
	register("Markdown", block{render: func(c *Ctx, n *node, w, h int) []string {
		out := c.mdLines(strings.Split(str(n.p, "text"), "\n"), w, true)
		if k := int(num(n.p, "clamp", 0)); k > 0 && len(out) > k {
			out = out[:k]
		}
		return out
	}})
	register("Image", block{render: one(func(c *Ctx, n *node) string { return c.muted("▣ " + cmpOr(str(n.p, "alt"), "image")) })})
	register("HighlightText", block{render: one(func(c *Ctx, n *node) string {
		t, q := str(n.p, "text"), strings.ToLower(str(n.p, "query"))
		if i := strings.Index(strings.ToLower(t), q); q != "" && i >= 0 {
			return t[:i] + c.accent(lipgloss.NewStyle().Underline(true).Render(t[i:i+len(q)])) + t[i+len(q):]
		}
		return t
	})})
	register("SectionHeader", block{render: func(c *Ctx, n *node, w, h int) []string {
		head := c.muted(strings.ToUpper(str(n.p, "text")))
		if k, ok := n.p["count"].(float64); ok {
			head += c.muted(fmt.Sprintf(" %d", int(k)))
		}
		if a, ok := c.slotLine(n, "actions", max(w-ansi.StringWidth(head)-1, 1)); ok {
			return []string{head + strings.Repeat(" ", max(w-ansi.StringWidth(head)-ansi.StringWidth(a), 1)) + a}
		}
		return []string{head}
	}})
	register("Empty", block{render: func(c *Ctx, n *node, w, h int) []string {
		var out []string
		if t := str(n.p, "title"); t != "" {
			out = append(out, c.bold(t))
		}
		if t := str(n.p, "text"); t != "" {
			out = append(out, wrap(c.muted(t), w)...)
		}
		if a, ok := c.slot(n, "actions", w, max(h-len(out), 1)); ok {
			out = append(out, a...)
		}
		return out
	}})
	register("Spacer", block{render: func(c *Ctx, n *node, w, h int) []string {
		if k := int(num(n.p, "size", 0)); k > 0 {
			return make([]string, min(k/2+1, h))
		}
		return []string{""}
	}})
	register("Box", block{render: renderBox})
	register("Region", block{render: func(c *Ctx, n *node, w, h int) []string { return c.stack(n, w, h, 0, 0) }})
	register("ScrollArea", block{render: func(c *Ctx, n *node, w, h int) []string {
		if mh := int(num(n.p, "maxHeight", 0)); mh > 0 {
			h = min(h, max(mh/18, 2))
		}
		return c.stack(n, w, h, 0, 0)
	}})
	register("Pressable", block{render: renderPressable, focus: true, key: keyPressable})
	register("Popover", block{render: renderPopover, focus: true, key: keyPopover})
	register("List", block{render: renderList, focus: true, key: keyList})
}

func (c *Ctx) toned(s, tone string) string {
	if tone == "" || tone == "default" {
		return s
	}
	return c.fg(c.Theme.Tone(tone)).Render(s)
}

func initials(name string) string {
	var out []rune
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return r == ' ' || r == '.' || r == '_' || r == '-' }) {
		out = append(out, []rune(strings.ToUpper(w))[0])
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

// renderBox lays its children out as a Row or a Stack, inside its padding and border.
func renderBox(c *Ctx, n *node, w, h int) []string {
	pad := 0
	if p, ok := n.p["padding"].(float64); ok && p >= 2 {
		pad = 1
	}
	border := boolp(n.p, "border") || str(n.p, "material") == "card"
	iw, ih := w-2*pad, h
	if border {
		iw, ih = iw-2, h-2
	}
	var body []string
	if str(n.p, "direction") == "row" {
		body = renderRow(c, n, max(iw, 1), max(ih, 1))
	} else {
		body = c.stack(n, max(iw, 1), max(ih, 1), 0, c.gapRows(n.p, "gap"))
	}
	if pad > 0 {
		for i := range body {
			body[i] = " " + body[i]
		}
	}
	if boolp(n.p, "truncate") {
		for i := range body {
			body[i] = fit(body[i], max(iw, 1))
		}
	}
	if border {
		return c.cardBox(body, w, c.Focus == n.id)
	}
	return body
}

func renderPressable(c *Ctx, n *node, w, h int) []string {
	lead := "  "
	if c.Focus == n.id {
		lead = c.accent("▸ ")
	} else if boolp(n.p, "selected") || boolp(n.p, "current") {
		lead = c.accent("│ ")
	}
	body := c.stack(n, max(w-2, 1), h, 0, 0)
	if len(body) == 0 {
		body = []string{str(n.p, "label")}
	}
	for i := range body {
		if i == 0 {
			body[i] = lead + body[i]
		} else {
			body[i] = "  " + body[i]
		}
	}
	return body
}

func keyPressable(c *Ctx, n *node, k string) (bool, []Action) {
	if boolp(n.p, "disabled") {
		return false, nil
	}
	if k == "enter" || k == " " || k == "space" {
		return c.gesture(n, "press", "keyboard")
	}
	return false, nil
}

// A Popover shows its content under the anchor while it has focus (hover, focus) or once
// pressed open (press, longPress, contextMenu), or when its open prop is true.
func renderPopover(c *Ctx, n *node, w, h int) []string {
	out := c.stack(n, w, h, 0, 0)
	open := boolp(n.p, "open") || c.Local[n.id+":open"] == 1
	switch cmpOr(str(n.p, "openOn"), "hover") {
	case "hover", "focus":
		open = open || c.Focus == n.id
	}
	if open && len(out) < h {
		if body, ok := c.slot(n, "content", max(w-4, 1), h-len(out)-2); ok {
			out = append(out, c.cardBox(body, min(w, max(int(num(n.p, "width", 280))/8, 24)), true)...)
		}
	}
	return out
}

func keyPopover(c *Ctx, n *node, k string) (bool, []Action) {
	on := cmpOr(str(n.p, "openOn"), "hover")
	switch {
	case k == "esc" && c.Local[n.id+":open"] == 1:
		delete(c.Local, n.id+":open")
		return true, nil
	case k == "enter" && on == "press", (k == "shift+f10" || k == "m") && (on == "contextMenu" || on == "longPress"):
		c.Local[n.id+":open"] = 1 - c.Local[n.id+":open"]
		return true, nil
	}
	return false, nil
}

// listRowsOf are a List's rows and their ids.
func listRowsOf(n *node) ([]any, []string) {
	rows := asList(n.p["rows"])
	idf := cmpOr(str(n.p, "id"), "id")
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = fmt.Sprint(i)
		if m, ok := r.(map[string]any); ok && m[idf] != nil {
			ids[i] = fmt.Sprint(m[idf])
		}
	}
	return rows, ids
}

func renderList(c *Ctx, n *node, w, h int) []string {
	rows, ids := listRowsOf(n)
	if len(rows) == 0 {
		if e, ok := c.slot(n, "empty", w, h); ok {
			return e
		}
		return []string{c.muted("Nothing here.")}
	}
	cur := min(c.Local[n.id], len(rows)-1)
	sel := map[string]bool{}
	switch v := n.p["value"].(type) {
	case string:
		sel[v] = true
	case []any:
		for _, x := range v {
			sel[fmt.Sprint(x)] = true
		}
	}
	textf := cmpOr(str(n.p, "text"), "title")
	var out []string
	per, uniform := 0, true
	for i, r := range rows {
		if len(out) >= h {
			break
		}
		lines, ok := c.template(n, "item", r, i, max(w-2, 1), h-len(out))
		if !ok {
			t := fmt.Sprint(r)
			if m, isMap := r.(map[string]any); isMap {
				t = cmpOr(fmt.Sprint(m[textf]), ids[i])
			}
			lines = []string{t}
		}
		if i == 0 {
			per = len(lines)
		} else if len(lines) != per {
			uniform = false
		}
		lead := "  "
		switch {
		case c.Focus == n.id && i == cur:
			lead = c.accent("▸ ")
		case sel[ids[i]]:
			lead = c.accent("│ ")
		}
		for j := range lines {
			if j == 0 {
				lines[j] = lead + lines[j]
			} else {
				lines[j] = "  " + lines[j]
			}
		}
		out = append(out, lines...)
	}
	c.Local[n.id+":head"], c.Local[n.id+":start"] = 0, 0
	if uniform {
		c.Local[n.id+":per"] = max(per, 1)
	} else {
		c.Local[n.id+":per"] = 0
	}
	return out
}

func keyList(c *Ctx, n *node, k string) (bool, []Action) {
	rows, ids := listRowsOf(n)
	if len(rows) == 0 {
		return false, nil
	}
	cur := min(c.Local[n.id], len(rows)-1)
	switch k {
	case "down", "j":
		c.Local[n.id] = min(cur+1, len(rows)-1)
		return true, nil
	case "up", "k":
		c.Local[n.id] = max(cur-1, 0)
		return true, nil
	case "home", "g":
		c.Local[n.id] = 0
		return true, nil
	case "end", "G":
		c.Local[n.id] = len(rows) - 1
		return true, nil
	case "enter", " ", "space":
		ev := map[string]any{"type": "select", "pointer": "keyboard", "item": rows[cur], "index": cur}
		var acts []Action
		if mode := cmpOr(str(n.p, "selectionMode"), "single"); mode != "none" {
			if p := bindPath(n, "value"); p != "" {
				if mode == "multiple" {
					have := map[string]bool{}
					var next []any
					for _, x := range asList(n.p["value"]) {
						have[fmt.Sprint(x)] = true
						if fmt.Sprint(x) != ids[cur] {
							next = append(next, x)
						}
					}
					if !have[ids[cur]] {
						next = append(next, ids[cur])
					}
					c.State.Set(p, next)
				} else {
					c.State.Set(p, ids[cur])
				}
			}
			c.State.Set("/event", ev)
			acts = append(acts, c.fire(n, "select")...)
		}
		if k == "enter" {
			ev["type"] = "action"
			c.State.Set("/event", ev)
			acts = append(acts, c.fire(n, "action")...)
		}
		return true, acts
	}
	return false, nil
}
