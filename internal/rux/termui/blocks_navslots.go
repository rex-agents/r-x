package termui

// The nav blocks' slots and per-row events (web/src/blocks/nav.tsx, navModel.ts): the $item
// each per-row slot and event sees, in the web's shapes (navRowItem, tabItem, crumbItem,
// optionItem, treeItem, threadItem), and the keys of the strips that only take focus when the
// element binds a per-row event (Rail, PinnedStrip, AgentPath).

import (
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

var itemEventNames = []string{"select", "itemPress", "itemDoubleClick", "itemContextMenu", "itemLongPress", "itemHoverStart", "itemHoverEnd"}

// itemsBound reports whether the element binds any per-row event.
func itemsBound(n *node) bool {
	for _, e := range itemEventNames {
		if n.el.On[e] != nil {
			return true
		}
	}
	return false
}

// focusForItems lets a strip with no keys of its own take focus when it binds per-row events,
// so the cursor can reach its tiles. (One that binds a gesture is focusable already.)
func (c *Ctx) focusForItems(n *node) {
	if itemsBound(n) && !bindsGesture(n.el.On) {
		c.focusables = append(c.focusables, n.id)
	}
}

// keyStrip is a strip's keys when it binds per-row events: ←/→ move its cursor (hover), enter
// presses and selects, m or shift+f10 is the context menu.
func (c *Ctx) keyStrip(n *node, k string, rows []map[string]any) (bool, []Action) {
	if len(rows) == 0 || !itemsBound(n) {
		return false, nil
	}
	cur := min(c.Local[n.id], len(rows)-1)
	next := cur
	switch k {
	case "left", "h":
		next = max(cur-1, 0)
	case "right", "l":
		next = min(cur+1, len(rows)-1)
	case "home":
		next = 0
	case "end":
		next = len(rows) - 1
	default:
		ok, acts := c.itemKey(n, k, rows[cur])
		if ok && k == "enter" {
			acts = append(acts, c.itemEvent(n, "select", rows[cur])...)
		}
		return ok, acts
	}
	c.Local[n.id] = next
	if next != cur {
		return true, c.itemMoved(n, rows[cur], rows[next])
	}
	return true, nil
}

// stripCursor marks a focused strip's cursor tile.
func (c *Ctx) stripCursor(n *node, i int, s string) string {
	if c.Focus == n.id && i == c.Local[n.id] {
		return c.accent("▸") + s
	}
	return s
}

// first is a slot's first line, or "".
func first(l []string) string {
	if len(l) == 0 {
		return ""
	}
	return l[0]
}

// selLine is a row drawn by a template on the selection fill, padded to w.
func (c *Ctx) selLine(s string, w int) string {
	s = ansi.Strip(s)
	return c.sel(s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0)))
}

// put sets m[k] = v unless v is empty, as the web's undefined fields are absent.
func put(m map[string]any, k, v string) {
	if v != "" {
		m[k] = v
	}
}

// navRowItem is a Rail tile's or SidebarSection row's $item.
func navRowItem(r navRow, selected bool) map[string]any {
	m := map[string]any{"id": r.id, "label": r.label, "badge": r.badge, "active": r.active, "selected": selected}
	put(m, "glyph", r.glyph)
	put(m, "icon", r.icon)
	put(m, "status", r.status)
	put(m, "detail", r.detail)
	return m
}

// tabItem is a TabStrip tab's $item.
func tabItem(t stripTab, i int, active bool) map[string]any {
	return map[string]any{"id": t.id, "label": t.label, "dirty": t.dirty, "agent": t.agent, "active": active, "index": i}
}

// crumbItem is an AgentPath crumb's $item.
func crumbItem(p crumb, i int, last bool) map[string]any {
	m := map[string]any{"level": string(p.level), "label": p.label, "index": i, "last": last}
	put(m, "status", string(p.status))
	put(m, "glyph", p.glyph)
	put(m, "id", p.id)
	return m
}

// optionItem is an OptionList row's $item: the label split around the query.
func optionItem(o option, q string, selected bool) map[string]any {
	before, match, after := o.label, "", ""
	if q != "" {
		if j := strings.Index(strings.ToLower(o.label), strings.ToLower(q)); j >= 0 {
			before, match, after = o.label[:j], o.label[j:j+len(q)], o.label[j+len(q):]
		}
	}
	m := map[string]any{"id": o.id, "label": o.label, "selected": selected, "before": before, "match": match, "after": after}
	put(m, "detail", o.detail)
	put(m, "glyph", o.glyph)
	put(m, "status", o.status)
	return m
}

// treeItem is a TreeList or FileExplorer row's $item.
func treeItem(r treeLine, selected bool) map[string]any {
	m := map[string]any{"id": r.id, "label": r.label, "depth": r.depth, "folder": r.folder, "open": r.open, "group": r.group, "active": r.active, "selected": selected}
	put(m, "glyph", r.glyph)
	put(m, "icon", r.icon)
	put(m, "marker", r.marker)
	put(m, "status", r.status)
	return m
}

// threadItem is a ThreadList row's $item: the row, its clock time and whether it's selected.
func threadItem(r listRow, selected bool, now time.Time) map[string]any {
	return map[string]any{
		"id": r.id, "title": r.title, "status": string(r.status), "level": string(r.level), "depth": r.depth,
		"glyph": r.glyph, "project": r.project, "meta": r.meta, "preview": r.preview, "updated": r.updated,
		"unread": 0, "time": clockTime(r.updated, now), "selected": selected,
	}
}

// clockTime is navModel.ts clockTime: "10:46 PM" today, "Yesterday", a weekday within the week,
// else "Dec 1".
func clockTime(rfc string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, rfc)
	if err != nil {
		return ""
	}
	t = t.In(now.Location())
	day := func(x time.Time) time.Time { return time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, x.Location()) }
	days := int(day(now).Sub(day(t)).Hours()/24 + 0.5)
	switch {
	case days <= 0:
		return t.Format("3:04 PM")
	case days == 1:
		return "Yesterday"
	case days < 7:
		return t.Format("Monday")
	}
	return t.Format("Jan 2")
}
