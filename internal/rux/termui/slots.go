package termui

// Slots (web/src/render/slots.tsx): a block's named parts a workspace replaces with its own
// elements, "slots": {"header": ["h"], "item": ["row"]}. A block asks for a slot and draws its
// default when the workspace left it out. A template slot is drawn once per row with that row as
// $item, as a repeat's children are (scope.go).

import (
	"strconv"
)

// hasSlot reports whether the workspace gave the element this slot.
func (n *node) hasSlot(name string) bool { return len(n.el.Slots[name]) > 0 }

// slot draws a slot's elements top to bottom in w columns and at most h rows; ok is false when
// the workspace didn't give it, so the block draws its default.
func (c *Ctx) slot(n *node, name string, w, h int) (lines []string, ok bool) {
	keys := n.el.Slots[name]
	if len(keys) == 0 {
		return nil, false
	}
	for _, k := range keys {
		if len(lines) >= h {
			break
		}
		lines = append(lines, c.el(k, w, h-len(lines), 1)...)
	}
	return lines, true
}

// slotLine is a slot drawn into one row (a title, a leading mark), or "" and false.
func (c *Ctx) slotLine(n *node, name string, w int) (string, bool) {
	l, ok := c.slot(n, name, w, 1)
	if !ok {
		return "", false
	}
	if len(l) == 0 {
		return "", true
	}
	return l[0], true
}

// template draws a template slot once for item (row index i): its elements see the row as $item.
// ok is false when the workspace didn't give it.
func (c *Ctx) template(n *node, name string, item any, i int, w, h int) (lines []string, ok bool) {
	keys := n.el.Slots[name]
	if len(keys) == 0 {
		return nil, false
	}
	id := n.key + "." + name + "." + strconv.Itoa(i)
	if c.scope != nil {
		id = c.scope.id + "/" + id
	}
	sc := &scope{id: id, item: item, index: i}
	prev := c.scope
	c.scope = sc
	defer func() { c.scope = prev }()
	for _, k := range keys {
		if len(lines) >= h {
			break
		}
		lines = append(lines, c.el(k, w, h-len(lines), 1)...)
	}
	return lines, true
}
