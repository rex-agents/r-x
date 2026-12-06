package termui

// Agents driving the screen (docs/rux/drive.md): a frame as an agent reads it, and what the host
// needs to act on it like a person would. Snapshot lists the elements of the last frame an agent
// can act on, in reading order: each focusable block, each row of a list block (ThreadList,
// Table, List, TreeList…) and each tab of a tab group, with an ARIA-like role, a name and its
// state. Where each one is comes from the frame's bubblezone marks, read straight from the
// unscanned frame (zone.Get answers only after the zone worker catches up), so an element whose
// mark isn't in the frame is not on screen and isn't listed.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/rex-agents/r-x/internal/rux/uispec"
)

// Rect is a rectangle of cells on the screen.
type Rect struct{ X, Y, W, H int }

// ZoneRects finds the zones ids in an unscanned frame: each one's rectangle, from its start mark
// (its first cell) and its end mark (just after its last cell). A zone not in the frame is absent.
func ZoneRects(frame string, ids []string) map[string]Rect {
	out := map[string]Rect{}
	if zone.DefaultManager == nil || !zone.Enabled() {
		return out
	}
	want := map[string]string{}
	for _, id := range ids {
		if gid, _, ok := strings.Cut(zone.Mark(id, "\x00"), "\x00"); ok && gid != "" {
			want[gid] = id
		}
	}
	open := map[string][2]int{}
	for y, line := range strings.Split(frame, "\n") {
		for i := 0; ; {
			j := strings.Index(line[i:], "\x1b[")
			if j < 0 {
				break
			}
			j += i
			k := j + 2
			for k < len(line) && line[k] >= '0' && line[k] <= '9' {
				k++
			}
			if k == j+2 || k >= len(line) || line[k] != 'z' {
				i = j + 2
				continue
			}
			if id, ok := want[line[j:k+1]]; ok {
				x := ansi.StringWidth(line[:j])
				if s, started := open[id]; started {
					out[id] = Rect{X: s[0], Y: s[1], W: max(x-s[0], 1), H: y - s[1] + 1}
					delete(open, id)
				} else {
					open[id] = [2]int{x, y}
				}
			}
			i = k + 1
		}
	}
	return out
}

// SnapElement is one thing on screen an agent can act on.
type SnapElement struct {
	Zone string // the zone a click goes to: "n:NODE" or "t:GROUP:I"
	Node string // the block's node ("" for a tab of a tab group)
	Row  int    // a list row: its item index; -1 otherwise
	RowY int    // a list row: its line inside the zone
	Rect Rect   // where it is on screen (a list row: that row)
	Type string // the block type ("" for a tab of a tab group)

	Role, Name, Value, Panel, Text        string
	Checked, Selected, Expanded, Disabled *bool
}

// Snapshot is what the last frame shows an agent: the elements it can act on in reading order
// (top to bottom, left to right), at most limit of them. frame is the frame as the host drew it,
// before zone.Scan; panelTitle names a panel by its id.
func (c *Ctx) Snapshot(frame string, panelTitle func(string) string, limit int) []SnapElement {
	var ids []string
	for _, id := range c.focusables {
		ids = append(ids, "n:"+id)
	}
	for _, s := range c.tabSets {
		for i := range s.ids {
			ids = append(ids, "t:"+s.path+":"+strconv.Itoa(i))
		}
	}
	rects := ZoneRects(frame, ids)
	lines := strings.Split(frame, "\n")
	cells := func(r Rect, y int) string { // the plain text of row y of r
		if y < 0 || y >= len(lines) {
			return ""
		}
		return strings.TrimSpace(ansi.Strip(ansi.Cut(lines[y], r.X, r.X+r.W)))
	}
	title := func(panel string) string {
		if panelTitle != nil {
			if t := panelTitle(panel); t != "" {
				return t
			}
		}
		return panel
	}
	var out []SnapElement
	for _, id := range c.focusables {
		r, ok := rects["n:"+id]
		n := c.nodes[id]
		if !ok || n == nil {
			continue
		}
		e := SnapElement{Zone: "n:" + id, Node: id, Row: -1, Rect: r, Type: n.el.Type, Panel: title(n.panel)}
		c.describe(n, &e)
		switch {
		case e.Name != "":
		case e.Role == "list" || e.Role == "grid" || e.Role == "tree" || e.Role == "listbox" || e.Role == "log" || e.Role == "document":
			e.Name = e.Panel // a container is named by its panel, not by its first row
		default:
			for y := r.Y; y < r.Y+r.H && e.Name == ""; y++ {
				e.Name = cells(r, y)
			}
		}
		e.Name = short80(e.Name)
		out = append(out, e)
		// A list's rows, each one an element of its own: what a click on that row picks.
		per := c.Local[id+":per"]
		if per <= 0 {
			continue
		}
		head, start, cur := c.Local[id+":head"], c.Local[id+":start"], c.Local[id]
		for k := 0; head+k*per < r.H; k++ {
			y := head + k*per
			text := cells(r, r.Y+y)
			if !isRowText(text) {
				continue
			}
			row := SnapElement{Zone: "n:" + id, Node: id, Row: start + k, RowY: y, Rect: Rect{X: r.X, Y: r.Y + y, W: r.W, H: per}, Type: n.el.Type,
				Role: rowRole(n.el.Type), Name: short80(strings.TrimLeft(text, "▸▌│› ")), Panel: e.Panel}
			if start+k == cur {
				row.Selected = ptr(true)
			}
			var more []string
			for j := 1; j < per; j++ {
				if t := cells(r, r.Y+y+j); t != "" {
					more = append(more, t)
				}
			}
			row.Text = strings.Join(more, " · ")
			out = append(out, row)
		}
	}
	for _, s := range c.tabSets {
		for i, pid := range s.ids {
			zid := "t:" + s.path + ":" + strconv.Itoa(i)
			r, ok := rects[zid]
			if !ok {
				continue
			}
			out = append(out, SnapElement{Zone: zid, Row: -1, Rect: r, Role: "tab", Name: short80(title(pid)), Selected: ptr(c.Local[s.path] == i)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Rect.Y != out[j].Rect.Y {
			return out[i].Rect.Y < out[j].Rect.Y
		}
		return out[i].Rect.X < out[j].Rect.X
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func ptr[T any](v T) *T { return &v }

func short80(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > 80 {
		return string([]rune(s)[:79]) + "…"
	}
	return s
}

// isRowText reports whether a list's line is an item rather than a footer ("↓ 3 more · pgdn").
func isRowText(s string) bool {
	if s == "" || strings.HasPrefix(s, "↓") || strings.HasPrefix(s, "↑") {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool { return r > ' ' && !strings.ContainsRune("─│┄·…", r) }) >= 0
}

func rowRole(typ string) string {
	switch typ {
	case "TreeList", "Graph", "FileExplorer", "SidebarSection":
		return "treeitem"
	case "OptionList", "TVList", "TVShelf", "ThemeStudio":
		return "option"
	}
	return "row"
}

// Role is the ARIA-like role an element of block type typ has for an agent.
func Role(typ string) string {
	switch typ {
	case "Button", "MenuButton", "Alert", "ConfirmationDialog", "TVButton", "Pressable", "Popover", "DisclosureGroup", "Notification":
		return "button"
	case "TextField", "SearchField", "Composer", "CodeEditor", "SuggestedEdit", "Terminal",
		"Chat", "Conversation", "AgentSession", "LeadChat", "NewThread":
		return "textbox"
	case "Toggle":
		return "switch"
	case "Picker", "SegmentedControl":
		return "combobox"
	case "Tabs", "TabView", "PageView", "TabStrip":
		return "tablist"
	case "ListRow":
		return "row"
	case "List", "ThreadList", "WorkspaceHistory", "ThreadRecap", "TVList", "TVShelf":
		return "list"
	case "OptionList", "ThemeStudio":
		return "listbox"
	case "Table", "Kanban":
		return "grid"
	case "TreeList", "Graph", "FileExplorer", "SidebarSection":
		return "tree"
	case "Document":
		return "document"
	case "DiffView", "LogStream":
		return "log"
	case "Form":
		return "form"
	case "Decision", "AskUI":
		return "group"
	}
	return "button" // anything else focusable binds a gesture: press, doubleClick, contextMenu
}

// describe fills an element's role, name and state from its block and props.
func (c *Ctx) describe(n *node, e *SnapElement) {
	p := n.p
	e.Role = Role(n.el.Type)
	for _, k := range []string{"label", "title", "name", "text", "question", "placeholder", "ariaLabel"} {
		if s := strings.TrimSpace(str(p, k)); s != "" {
			e.Name = s
			break
		}
	}
	if boolp(p, "disabled") {
		e.Disabled = ptr(true)
	}
	switch n.el.Type {
	case "TextField", "SearchField":
		e.Value = str(p, "value")
		if e.Name == str(p, "value") {
			e.Name = cmpOr(str(p, "label"), str(p, "placeholder"))
		}
	case "Toggle":
		e.Checked = ptr(boolp(p, "value"))
	case "Picker", "SegmentedControl":
		opts := choiceOptions(n)
		if len(opts) > 0 {
			e.Value = opts[0] // what it shows with nothing chosen yet
		}
		for i, o := range opts {
			if uispec.Str(choiceValue(n, i)) == uispec.Str(p["value"]) {
				e.Value = o
			}
		}
		e.Text = "options: " + strings.Join(opts, " | ")
	case "Tabs", "TabView", "PageView":
		labels := tabLabels(n)
		if cur := c.Local[n.id]; cur < len(labels) {
			e.Value = labels[cur]
		}
		e.Text = "tabs: " + strings.Join(labels, " | ")
	case "DisclosureGroup":
		e.Expanded = ptr(c.Local[n.id] == 1)
	case "Slider", "Stepper", "Progress", "Gauge":
		if v, ok := p["value"]; ok {
			e.Value = fmt.Sprint(v)
		}
	}
	if c.Focus == n.id && (e.Role == "tab" || e.Role == "option") {
		e.Selected = ptr(true)
	}
}

// SelectKeys are the keys that pick value (an option's label or value, any case) in a Picker,
// SegmentedControl or tab group block on focus: as many rights as it takes from where it is.
func (c *Ctx) SelectKeys(node, value string) ([]string, error) {
	n := c.nodes[node]
	if n == nil {
		return nil, fmt.Errorf("that element is gone: look again")
	}
	var opts []string
	cur := 0
	match := func(i int, label string) bool {
		v := strings.ToLower(strings.TrimSpace(value))
		return strings.ToLower(label) == v || strings.ToLower(uispec.Str(choiceValue(n, i))) == v
	}
	switch n.el.Type {
	case "Picker", "SegmentedControl":
		opts = choiceOptions(n)
		for i := range opts {
			if uispec.Str(choiceValue(n, i)) == uispec.Str(n.p["value"]) {
				cur = i
			}
		}
	case "Tabs", "TabView", "PageView":
		opts = tabLabels(n)
		if k := len(n.el.Children); k > 0 && len(opts) > k {
			opts = opts[:k]
		}
		cur = c.Local[n.id]
		match = func(_ int, label string) bool { return strings.EqualFold(label, strings.TrimSpace(value)) }
	default:
		return nil, fmt.Errorf("a %s has no options to select: click the row or option instead", Role(n.el.Type))
	}
	for i, o := range opts {
		if match(i, o) {
			keys := make([]string, (i-cur+len(opts))%len(opts))
			for j := range keys {
				keys[j] = "right"
			}
			return keys, nil
		}
	}
	return nil, fmt.Errorf("no option %q: the options are %s", value, strings.Join(opts, ", "))
}

// IsList reports whether a node lays its items out in rows a click can pick.
func (c *Ctx) IsList(node string) bool { return c.Local[node+":per"] > 0 }

// NodeType is a node's block type in the last frame, or "".
func (c *Ctx) NodeType(node string) string {
	if n := c.nodes[node]; n != nil {
		return n.el.Type
	}
	return ""
}

// NodeTyping reports whether a node takes text while it has focus.
func (c *Ctx) NodeTyping(node string) bool {
	was := c.Focus
	c.Focus = node
	t := c.Typing()
	c.Focus = was
	return t
}

// ClearField empties a TextField's or SearchField's bound value; it reports whether it could.
func (c *Ctx) ClearField(node string) bool {
	n := c.nodes[node]
	if n == nil {
		return false
	}
	if p := bindPath(n, "value"); p != "" {
		c.State.Set(p, "")
		return true
	}
	return false
}

// Gesture fires a bound gesture ("doubleClick", "contextMenu") on a node as the mouse would;
// it reports whether the node binds it, and the actions for the host.
func (c *Ctx) Gesture(node, name string) (bool, []Action) {
	ok, acts := c.gesture(c.nodes[node], name, "mouse")
	return ok, c.apply(acts)
}
