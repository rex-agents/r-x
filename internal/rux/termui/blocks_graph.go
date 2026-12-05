package termui

// The Graph block in the terminal: any rows with an id and a parent as an outline tree (both of the
// web's looks, the map and the outline, draw this way here). graphModel ports
// web/src/blocks/graphModel.ts: which fields mean what is the block's props, top nodes can be
// grouped under a field (threads by project) and hung from one titled root. ↑↓ move, ↵ selects:
// the node's id goes to selectPath (/selection/thread by default, which Chat follows).

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/rex-agents/r-x/internal/rux/wsdata"
)

func init() {
	register("Graph", block{render: renderGraph, fill: true, focus: true, key: keyGraph})
}

type gnode struct {
	id, key, kind, title, sub, status string
	working                           bool
	children                          []*gnode
	row                               any // a template slot's $item (graphModel.ts TNode.row)
}

func gstr(v any) string {
	if v == nil {
		return ""
	}
	return wsdata.Str(v)
}

func gstamp(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		if t, err := time.Parse(time.RFC3339Nano, x); err == nil {
			return float64(t.UnixMilli())
		}
	}
	return 0
}

// graphModel builds the tree of rows (graphModel.ts); nil while rows aren't a list.
func graphModel(rows any, p map[string]any, now time.Time) *gnode {
	list, ok := rows.([]any)
	if !ok {
		return nil
	}
	f := func(k, def string) string { return cmpOr(str(p, k), def) }
	fID, fParent, fTitle, fStatus := f("id", "id"), f("parent", "parent"), f("title", "title"), f("status", "status")
	fSub, fTime, fGroup := str(p, "subtitle"), str(p, "time"), str(p, "group")
	var items []any
	byID := map[string]any{}
	for _, r := range list {
		if _, ok := r.(map[string]any); ok && gstr(wsdata.Field(r, fID)) != "" {
			items = append(items, r)
			byID[gstr(wsdata.Field(r, fID))] = r
		}
	}
	kids := map[string][]any{}
	for _, r := range items {
		par, id := gstr(wsdata.Field(r, fParent)), gstr(wsdata.Field(r, fID))
		if _, ok := byID[par]; ok && par != "" && par != id {
			kids[par] = append(kids[par], r)
		}
	}
	recent := func(l []any) []any {
		if fTime == "" {
			return l
		}
		out := append([]any{}, l...)
		sort.SliceStable(out, func(i, j int) bool { return gstamp(wsdata.Field(out[i], fTime)) > gstamp(wsdata.Field(out[j], fTime)) })
		return out
	}
	working := func(r any) bool { s := gstr(wsdata.Field(r, fStatus)); return s == "running" || s == "working" }
	seen := map[string]bool{}
	var node func(r any) *gnode
	node = func(r any) *gnode {
		id := gstr(wsdata.Field(r, fID))
		seen[id] = true
		status := gstr(wsdata.Field(r, fStatus))
		var parts []string
		if fSub != "" {
			parts = append(parts, gstr(wsdata.Field(r, fSub)))
		} else {
			parts = append(parts, status)
		}
		if fTime != "" {
			parts = append(parts, wsdata.Ago(wsdata.Field(r, fTime), now))
		}
		n := &gnode{id: id, key: id, kind: "item", title: cmpOr(gstr(wsdata.Field(r, fTitle)), id), sub: strings.Join(nonEmpty(parts...), " · "), status: status, working: working(r), row: r}
		for _, c := range recent(kids[id]) {
			if !seen[gstr(wsdata.Field(c, fID))] {
				n.children = append(n.children, node(c))
			}
		}
		return n
	}
	var tops []any
	busy := 0
	for _, r := range items {
		par, id := gstr(wsdata.Field(r, fParent)), gstr(wsdata.Field(r, fID))
		if _, ok := byID[par]; par == "" || !ok || par == id {
			tops = append(tops, r)
		}
		if working(r) {
			busy++
		}
	}
	tops = recent(tops)
	root := &gnode{id: "\x00root", kind: "root", title: str(p, "root"), working: busy > 0}
	root.sub = fmt.Sprintf("%d of %d working", busy, len(items))
	if s, ok := p["rootSubtitle"].(string); ok {
		root.sub = s
	}
	if fGroup == "" {
		for _, r := range tops {
			root.children = append(root.children, node(r))
		}
		return root
	}
	names := map[string]string{}
	for _, g := range asList(p["groupLabels"]) {
		names[gstr(wsdata.Field(g, "id"))] = gstr(wsdata.Field(g, "name"))
	}
	var order []string
	groups := map[string][]any{}
	for _, r := range tops {
		g := gstr(wsdata.Field(r, fGroup))
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], r)
	}
	for _, g := range order {
		gn := &gnode{id: "\x00g:" + g, kind: "group", title: cmpOr(names[g], g, "(none)")}
		for _, r := range groups[g] {
			gn.children = append(gn.children, node(r))
		}
		var all []*gnode
		var walk func(n *gnode)
		walk = func(n *gnode) {
			for _, c := range n.children {
				all = append(all, c)
				walk(c)
			}
		}
		walk(gn)
		w := 0
		for _, n := range all {
			if n.working {
				w++
			}
		}
		gn.working = w > 0
		gn.sub = fmt.Sprintf("%d/%d working", w, len(all))
		gn.row = map[string]any{"id": g, "title": gn.title, "subtitle": gn.sub, "kind": "group", "working": gn.working, "count": float64(len(all))}
		root.children = append(root.children, gn)
	}
	root.row = map[string]any{"id": "root", "title": root.title, "subtitle": root.sub, "kind": "root", "working": root.working, "count": float64(len(items))}
	return root
}

type graphRow struct {
	key, line string
	g         *gnode
}

// graphRows is the tree as outline lines; a titled root is the first line.
func (c *Ctx) graphRows(n *node) []graphRow {
	root := graphModel(n.p["nodes"], n.p, c.now())
	if root == nil {
		return nil
	}
	var rows []graphRow
	// A node or group template (the Graph's slots) draws the node's line after the tree's branches.
	drawn := func(g *gnode, prefix string, i int) (string, bool) {
		slot := "node"
		if g.kind != "item" {
			slot = "group"
		}
		l, ok := c.template(n, slot, g.row, i, 200, 1)
		if !ok {
			return "", false
		}
		if len(l) == 0 {
			return prefix, true
		}
		return prefix + l[0], true
	}
	mark := func(g *gnode) string {
		switch g.kind {
		case "root":
			return c.AgentMark(LevelLead, StatusIdle)
		case "group":
			if g.working {
				return c.AgentMark(LevelManager, StatusWorking)
			}
			return c.AgentMark(LevelManager, StatusIdle)
		}
		return c.AgentMark(LevelThread, StatusOf(g.status))
	}
	var walk func(g *gnode, prefix string)
	walk = func(g *gnode, prefix string) {
		for i, ch := range g.children {
			branch, stem := "├─ ", "│  "
			if i == len(g.children)-1 {
				branch, stem = "└─ ", "   "
			}
			title := ch.title
			if ch.kind == "group" {
				title = lipgloss.NewStyle().Bold(true).Render(title)
			}
			line := c.muted(prefix+branch) + mark(ch) + " " + title
			if ch.sub != "" {
				line += " " + c.muted(ch.sub)
			}
			if l, ok := drawn(ch, c.muted(prefix+branch), len(rows)); ok {
				line = l
			}
			rows = append(rows, graphRow{ch.key, line, ch})
			walk(ch, prefix+stem)
		}
	}
	if root.title != "" {
		line := mark(root) + " " + lipgloss.NewStyle().Bold(true).Render(root.title) + " " + c.muted(root.sub)
		if l, ok := drawn(root, "", 0); ok {
			line = l
		}
		rows = append(rows, graphRow{"", line, root})
	}
	walk(root, "")
	return rows
}

func renderGraph(c *Ctx, n *node, w, h int) []string {
	if _, ok := n.p["nodes"].([]any); !ok {
		return []string{c.muted("Loading…")}
	}
	rows := c.graphRows(n)
	if len(rows) == 0 {
		return []string{c.muted(cmpOr(str(n.p, "empty"), "Nothing to show yet."))}
	}
	cur := min(c.Local[n.id], len(rows)-1)
	start := scrollTo(cur, len(rows), h)
	c.rows(n, 0, 1, start)
	sel := c.State.Str(cmpOr(str(n.p, "selectPath"), "/selection/thread"))
	var out []string
	for i := start; i < len(rows) && i < start+h; i++ {
		l := rows[i].line
		switch {
		case c.Focus == n.id && i == cur:
			l = c.accent("▸") + l
		case rows[i].key != "" && rows[i].key == sel:
			l = c.accent("•") + l
		default:
			l = " " + l
		}
		out = append(out, l)
	}
	return out
}

func keyGraph(c *Ctx, n *node, k string) (used bool, acts []Action) {
	rows := c.graphRows(n)
	if len(rows) == 0 {
		return false, nil
	}
	cur := min(c.Local[n.id], len(rows)-1)
	prev := cur
	// The cursor is the terminal's pointer: the node it lands on gets nodeHoverStart.
	defer func() {
		if now := min(c.Local[n.id], len(rows)-1); now != prev {
			acts = append(acts, c.itemMoved(n, rows[prev].g.row, rows[now].g.row)...)
		}
	}()
	switch k {
	case "shift+f10", "m":
		return true, c.itemEvent(n, "itemContextMenu", rows[cur].g.row)
	case "up", "k":
		cur = max(cur-1, 0)
	case "down", "j":
		cur = min(cur+1, len(rows)-1)
	case "home", "g":
		cur = 0
	case "end", "G":
		cur = len(rows) - 1
	case "pgup":
		cur = max(cur-10, 0)
	case "pgdown":
		cur = min(cur+10, len(rows)-1)
	case "enter", "right", "l":
		c.Local[n.id] = cur
		key := rows[cur].key
		var more []Action
		if k == "enter" {
			more = c.itemEvent(n, "itemDoubleClick", rows[cur].g.row)
		}
		if key == "" {
			return true, more // the root or a group
		}
		more = append(more, c.itemEvent(n, "select", rows[cur].g.row)...)
		path := cmpOr(str(n.p, "selectPath"), "/selection/thread")
		if path == "/selection/thread" {
			return true, append([]Action{{Name: "selectThread", Params: map[string]any{"threadId": key}}}, more...)
		}
		return true, append([]Action{{Name: "setState", Params: map[string]any{"path": path, "value": key}}}, more...)
	default:
		return false, nil
	}
	c.Local[n.id] = cur
	return true, nil
}
