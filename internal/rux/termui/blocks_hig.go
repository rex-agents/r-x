package termui

// The HIG blocks' slots in the terminal (web/src/blocks/hig.tsx): NavigationStack, Toolbar, Sheet,
// Collection and the modal triggers (Alert, ConfirmationDialog, MenuButton) draw a workspace's own
// parts where the web does, and their defaults (the degraded Card, Row, Stack, Grid and Button
// forms) when it gives none. A modal's inner parts (an Alert's header, a MenuButton's items, a
// ContextMenu's menu) aren't drawn: the terminal never opens the dialog or the menu.

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// slotInline is a slot drawn on one row: its elements' lines side by side (a bar's buttons, an
// icon and a title), at most w wide; ok is false when the workspace didn't give it.
func (c *Ctx) slotInline(n *node, name string, w int) (string, bool) {
	l, ok := c.slot(n, name, w, 8)
	if !ok {
		return "", false
	}
	return joinInline(l, w), true
}

// templateInline is a template slot drawn on one row for item (row index i), as slotInline.
func (c *Ctx) templateInline(n *node, name string, item any, i, w int) (string, bool) {
	l, ok := c.template(n, name, item, i, w, 8)
	if !ok {
		return "", false
	}
	return joinInline(l, w), true
}

func joinInline(lines []string, w int) string {
	var parts []string
	for _, l := range lines {
		if s := strings.TrimRight(l, " "); ansi.Strip(s) != "" {
			parts = append(parts, s)
		}
	}
	return ansi.Truncate(strings.Join(parts, " "), max(w, 0), "…")
}

// hasAnySlot reports whether the element fills any of the named slots.
func (n *node) hasAnySlot(names ...string) bool {
	for _, s := range names {
		if n.hasSlot(s) {
			return true
		}
	}
	return false
}

// bindsRowEvent reports whether the element binds any per-row event.
func bindsRowEvent(n *node) bool {
	for _, e := range []string{"select", "itemPress", "itemDoubleClick", "itemContextMenu", "itemLongPress", "itemHoverStart", "itemHoverEnd"} {
		if n.el.On[e] != nil {
			return true
		}
	}
	return false
}

// rowKey is itemKey for a block whose enter did nothing before rows had events: enter is its
// own only when itemPress or itemDoubleClick is bound, so it still reaches a press gesture.
func (c *Ctx) rowKey(n *node, k string, row any) (bool, []Action) {
	if k == "enter" && n.el.On["itemPress"] == nil && n.el.On["itemDoubleClick"] == nil {
		return false, nil
	}
	return c.itemKey(n, k, row)
}

// ---- NavigationStack ----

var navSlots = []string{"leading", "title", "actions", "search", "header"}

// renderNavStack is the degraded Card until a slot is given; then the bar (leading, title,
// actions), the header and search, a rule and the content.
func renderNavStack(c *Ctx, n *node, w, h int) []string {
	if !n.hasAnySlot(navSlots...) {
		return renderCard(c, n, w, h)
	}
	acts, _ := c.slotInline(n, "actions", w/2)
	lead, ok := c.slotInline(n, "leading", w/3)
	if !ok && str(n.p, "backLabel") != "" {
		lead = c.muted("‹ " + str(n.p, "backLabel"))
	}
	title, ok := c.slotInline(n, "title", max(w-ansi.StringWidth(lead)-ansi.StringWidth(acts)-2, 1))
	if !ok {
		title = c.bold(str(n.p, "title"))
	}
	out := []string{spread(strings.TrimSpace(lead+" "+title), acts, w)}
	if hd, ok := c.slot(n, "header", w, max(h-len(out), 1)); ok {
		out = append(out, hd...)
	}
	if s, ok := c.slot(n, "search", w, max(h-len(out), 1)); ok {
		out = append(out, s...)
	}
	out = append(out, c.fg(c.Theme.Border).Render(strings.Repeat("─", w)))
	return append(out, c.stack(n, w, max(h-len(out), 1), 0, 1)...)
}

// ---- Toolbar ----

// renderToolbar is the degraded Row of its children; with leading, actions or trailing the bar
// is drawn above them.
func renderToolbar(c *Ctx, n *node, w, h int) []string {
	if !n.hasAnySlot("leading", "actions", "trailing") {
		return renderRow(c, n, w, h)
	}
	trail, _ := c.slotInline(n, "trailing", w/3)
	lead, _ := c.slotInline(n, "leading", w/3)
	acts, _ := c.slotInline(n, "actions", max(w-ansi.StringWidth(lead)-ansi.StringWidth(trail)-2, 1))
	out := []string{spread(strings.TrimSpace(lead+" "+acts), trail, w)}
	if len(n.el.Children) > 0 {
		out = append(out, renderRow(c, n, w, max(h-1, 1))...)
	}
	return out
}

// ---- Sheet ----

// renderSheet is the degraded Stack of its content; header and actions make a title row above
// it and footer goes under it. (Its trigger isn't drawn: the content is already showing.)
func renderSheet(c *Ctx, n *node, w, h int) []string {
	if !n.hasAnySlot("header", "actions", "footer") {
		return renderStack(c, n, w, h)
	}
	var out []string
	if n.hasAnySlot("header", "actions") {
		acts, _ := c.slotInline(n, "actions", w/2)
		hd, ok := c.slotInline(n, "header", max(w-ansi.StringWidth(acts)-1, 1))
		if !ok {
			hd = c.bold(str(n.p, "title"))
		}
		out = append(out, spread(hd, acts, w))
	}
	foot, _ := c.slot(n, "footer", w, max(h/3, 1))
	out = append(out, c.stack(n, w, max(h-len(out)-len(foot), 1), 0, 0)...)
	return append(out, foot...)
}

// ---- Modal triggers: Alert, ConfirmationDialog, MenuButton ----

// renderTrigger is the degraded Button, or the trigger slot in its brackets.
func renderTrigger(c *Ctx, n *node, w, h int) []string {
	t, ok := c.slotInline(n, "trigger", max(w-4, 1))
	if !ok {
		return renderButton(c, n, w, h)
	}
	if c.Focus == n.id {
		return []string{c.accent("[ ") + t + c.accent(" ]")}
	}
	return []string{"[ " + t + " ]"}
}

// ---- Collection ----

// collectionRow is a Collection item as $item and /event/item: the item as given, with selected.
func collectionRow(n *node, it map[string]any) map[string]any {
	row := make(map[string]any, len(it)+1)
	for k, v := range it {
		row[k] = v
	}
	row["selected"] = slices.Contains(strs(n.p["value"]), str(it, "id"))
	return row
}

func collectionItems(n *node) []map[string]any {
	var out []map[string]any
	for _, x := range asList(n.p["items"]) {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// renderCollection: a Collection had no terminal form of its own (the degraded Grid of no
// children); given an item template, an empty slot or a per-row event it lists its items, one
// a line, with a cursor.
func renderCollection(c *Ctx, n *node, w, h int) []string {
	if !n.hasAnySlot("item", "empty") && !bindsRowEvent(n) {
		return renderGrid(c, n, w, h)
	}
	if !slices.Contains(c.focusables, n.id) {
		c.focusables = append(c.focusables, n.id)
	}
	items := collectionItems(n)
	if len(items) == 0 {
		if e, ok := c.slot(n, "empty", w, h); ok {
			return e
		}
		return []string{c.muted("Nothing here.")}
	}
	cur := min(c.Local[n.id], len(items)-1)
	focused := c.Focus == n.id
	var out []string
	for i, it := range items {
		if len(out) >= h {
			break
		}
		row := collectionRow(n, it)
		line, ok := c.templateInline(n, "item", row, i, max(w-2, 1))
		if !ok {
			line = strings.TrimSpace(Icon(str(it, "icon")) + " " + str(it, "title"))
			if s := str(it, "subtitle"); s != "" {
				line += c.muted(" · " + s)
			}
		}
		if row["selected"] == true {
			line += " " + c.accent("✓")
		}
		mark := "  "
		if focused && i == cur {
			mark = c.accent("▸ ")
			line = lipgloss.NewStyle().Bold(true).Render(line)
		}
		out = append(out, mark+line)
	}
	return out
}

// keyCollection: ↑↓ move (hover), enter selects (with a selection mode) and presses the item,
// m opens its context menu.
func keyCollection(c *Ctx, n *node, k string) (bool, []Action) {
	items := collectionItems(n)
	if len(items) == 0 {
		return false, nil
	}
	prev := min(c.Local[n.id], len(items)-1)
	cur, moved, enter := listKey(prev, len(items), k)
	if moved && !enter {
		if cur == prev {
			return true, nil
		}
		c.Local[n.id] = cur
		return true, c.itemMoved(n, collectionRow(n, items[prev]), collectionRow(n, items[cur]))
	}
	it := items[cur]
	if !enter {
		return c.rowKey(n, k, collectionRow(n, it))
	}
	var acts []Action
	if mode := str(n.p, "selectionMode"); mode == "single" || mode == "multiple" {
		id := str(it, "id")
		sel := strs(n.p["value"])
		switch {
		case slices.Contains(sel, id) && mode == "multiple":
			sel = slices.DeleteFunc(slices.Clone(sel), func(s string) bool { return s == id })
		case mode == "multiple":
			sel = append(slices.Clone(sel), id)
		default:
			sel = []string{id}
		}
		if p := bindPath(n, "value"); p != "" {
			v := make([]any, len(sel))
			for i, s := range sel {
				v[i] = s
			}
			c.State.Set(p, v)
			n.p["value"] = v
		}
		if slices.Contains(sel, id) {
			acts = append(acts, c.itemEvent(n, "select", collectionRow(n, it))...)
		}
		acts = append(acts, c.fire(n, "change")...)
	}
	_, more := c.itemKey(n, "enter", collectionRow(n, it))
	return true, append(append(acts, more...), c.fire(n, "press")...)
}

// threadInfoRow is the thread as ThreadInfo's header and footer templates see it ($item): its
// JSON, as the web's useThreads has it. (ThreadInfo itself is in blocks_live.go.)
func threadInfoRow(t any) map[string]any {
	var m map[string]any
	if b, err := json.Marshal(t); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}
