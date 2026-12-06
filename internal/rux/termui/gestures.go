package termui

// Gestures any element may bind in "on" (web/src/render/gestureNames.ts), as a terminal has them:
//   press        enter, or a click
//   doubleClick  enter on an element with no press; a second click within 400ms
//   contextMenu  shift+f10 or m (longPress when contextMenu isn't bound)
//   hoverStart / hoverEnd, focus / blur   focus moving onto and off the element
// Drags, pinches, zoom and swipes are web only. While a gesture's actions run /event holds
// {type, pointer: "keyboard"|"mouse", item, index}, as on the web.

import "time"

var pointerGestures = []string{"press", "doubleClick", "contextMenu", "longPress", "hoverStart", "focus"}

// bindsGesture reports whether an element binds a gesture that needs focus to reach it.
func bindsGesture(on map[string]any) bool {
	for _, g := range pointerGestures {
		if on[g] != nil {
			return true
		}
	}
	return false
}

// gesture fires a bound gesture on n: /event first, then its actions.
func (c *Ctx) gesture(n *node, name, pointer string) (bool, []Action) {
	if n == nil || n.el.On[name] == nil {
		return false, nil
	}
	ev := map[string]any{"type": name, "pointer": pointer}
	if n.scope != nil {
		ev["item"], ev["index"] = n.scope.item, n.scope.index
	}
	c.State.Set("/event", ev)
	return true, c.fire(n, name)
}

// gestureKey maps a key the focused block didn't use to a gesture.
func (c *Ctx) gestureKey(n *node, k string) (bool, []Action) {
	switch k {
	case "enter", " ", "space":
		if ok, a := c.gesture(n, "press", "keyboard"); ok {
			return ok, a
		}
		if k == "enter" {
			return c.gesture(n, "doubleClick", "keyboard")
		}
	case "shift+f10", "m":
		if ok, a := c.gesture(n, "contextMenu", "keyboard"); ok {
			return ok, a
		}
		return c.gesture(n, "longPress", "keyboard")
	}
	return false, nil
}

// doubleClicked reports whether a click on id is the second within 400ms (and remembers it).
func (c *Ctx) doubleClicked(id string) bool {
	now := time.Now()
	second := c.lastClick == id && now.Sub(c.lastClickAt) < 400*time.Millisecond
	c.lastClick, c.lastClickAt = id, now
	if second {
		c.lastClick = ""
	}
	return second
}

// FocusEvents fires hoverEnd and blur on the element that had focus (prev) and focus and
// hoverStart on the one that has it now. The host calls it when focus moves.
func (c *Ctx) FocusEvents(prev string) []Action {
	if prev == c.Focus {
		return nil
	}
	var out []Action
	if p := c.nodes[prev]; p != nil {
		_, a := c.gesture(p, "hoverEnd", "keyboard")
		_, b := c.gesture(p, "blur", "keyboard")
		out = append(append(out, a...), b...)
	}
	if n := c.nodes[c.Focus]; n != nil {
		_, a := c.gesture(n, "focus", "keyboard")
		_, b := c.gesture(n, "hoverStart", "keyboard")
		out = append(append(out, a...), b...)
	}
	return c.apply(out)
}
