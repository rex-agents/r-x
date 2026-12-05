package termui

// Per-row events (web/src/render/itemEvents.ts) for blocks that draw rows of their own: select,
// itemPress, itemDoubleClick, itemContextMenu, itemLongPress, itemHoverStart, itemHoverEnd. In a
// terminal the cursor is the pointer: moving it onto a row is itemHoverStart, enter is itemPress
// and itemDoubleClick, m or shift+f10 is itemContextMenu (itemLongPress when that isn't bound).

// itemEvent fires the element's binding for a per-row event, /event/item being the row.
func (c *Ctx) itemEvent(n *node, name string, row any) []Action {
	if n.el.On[name] == nil {
		return nil
	}
	c.State.Set("/event", map[string]any{"type": name, "item": row, "pointer": "keyboard"})
	return c.fire(n, name)
}

// itemKey maps a key on a block's current row to its per-row events: enter fires itemPress and
// itemDoubleClick, m and shift+f10 itemContextMenu. ok reports whether the key was one of them.
func (c *Ctx) itemKey(n *node, k string, row any) (ok bool, acts []Action) {
	switch k {
	case "enter":
		return true, append(c.itemEvent(n, "itemPress", row), c.itemEvent(n, "itemDoubleClick", row)...)
	case "m", "shift+f10":
		if n.el.On["itemContextMenu"] != nil {
			return true, c.itemEvent(n, "itemContextMenu", row)
		}
		if n.el.On["itemLongPress"] != nil {
			return true, c.itemEvent(n, "itemLongPress", row)
		}
	}
	return false, nil
}

// itemMoved fires itemHoverEnd on the row the cursor left and itemHoverStart on the one it's on.
func (c *Ctx) itemMoved(n *node, from, to any) []Action {
	return append(c.itemEvent(n, "itemHoverEnd", from), c.itemEvent(n, "itemHoverStart", to)...)
}
