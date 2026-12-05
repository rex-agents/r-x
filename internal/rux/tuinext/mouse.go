package tuinext

// The mouse: clicks focus and press what's under the pointer (a list row, a tab, a button, a
// workspace in the top bar), the wheel scrolls lists, chats and long panels, and dragging the
// edge between two panels resizes them, saved into the workspace's layout when you let go.

import (
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/rex-agents/r-x/internal/rux/termui"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

type dragState struct {
	path string
	i    int
}

// under is the innermost zone at the pointer, with the pointer's place in it and its size.
func (m *Model) under(msg tea.MouseMsg, ids []string) (id string, x, y, w, h int) {
	best := -1
	for _, zid := range ids {
		z := zone.Get(zid)
		if z == nil || z.IsZero() || !z.InBounds(msg) {
			continue
		}
		zw, zh := z.EndX-z.StartX+1, z.EndY-z.StartY+1
		if area := zw * zh; best < 0 || area <= best {
			best, id, w, h = area, zid, zw, zh
			x, y = z.Pos(msg)
		}
	}
	return
}

func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	if m.drag != nil {
		return m.dragMouse(msg)
	}
	ids := m.ctx.Zoned()
	switch {
	case msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown:
		down := msg.Button == tea.MouseButtonWheelDown
		id, _, _, _, _ := m.under(msg, ids)
		if id == "" {
			return nil
		}
		if strings.HasPrefix(id, "n:") && m.isChat(id) {
			m.ctx.Focus = id[2:]
			cmd := m.syncFocus()
			if cs := m.focusedChat(); cs != nil {
				c2, _ := cs.view.Mouse(msg)
				return tea.Batch(cmd, c2)
			}
			return cmd
		}
		if !m.ctx.Wheel(id, down) {
			// Not a list: scroll the panel it's in.
			for _, zid := range ids {
				if strings.HasPrefix(zid, "p:") {
					if z := zone.Get(zid); z != nil && z.InBounds(msg) {
						m.ctx.Wheel(zid, down)
					}
				}
			}
		}
		return nil
	case msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft:
		return nil
	}
	// The top bar's workspaces.
	for i := range m.doc.Workspaces {
		if z := zone.Get("w:" + strconv.Itoa(i)); z != nil && z.InBounds(msg) && m.only == "" {
			m.active, m.ctx.Focus = i, ""
			return m.noteViewing()
		}
	}
	// The edge between two panels starts a drag.
	for _, zid := range ids {
		if !strings.HasPrefix(zid, "s:") {
			continue
		}
		z := zone.Get(zid)
		if z == nil || z.IsZero() || !z.InBounds(msg) {
			continue
		}
		x, y := z.Pos(msg)
		if path, i, ok := m.ctx.SplitEdge(zid, x, y, z.EndX-z.StartX+1, z.EndY-z.StartY+1); ok {
			m.drag = &dragState{path, i}
			return nil
		}
	}
	id, x, y, _, _ := m.under(msg, ids)
	if id == "" {
		return nil
	}
	if strings.HasPrefix(id, "n:") && m.isChat(id) {
		m.ctx.Focus = id[2:]
		cmd := m.syncFocus()
		if cs := m.focusedChat(); cs != nil {
			c2, act := cs.view.Mouse(msg) // a link card, a button in the transcript
			return tea.Batch(cmd, c2, m.chatAction(m.ctx.ChatThread(), act))
		}
		return cmd
	}
	_, acts := m.ctx.Click(id, x, y)
	return tea.Batch(m.actions(acts), m.syncFocus())
}

func (m *Model) isChat(id string) bool {
	was := m.ctx.Focus
	m.ctx.Focus = id[2:]
	chat := m.ctx.ChatThread() != ""
	m.ctx.Focus = was
	return chat
}

// dragMouse follows a drag of a split's edge, and saves the sizes when it ends.
func (m *Model) dragMouse(msg tea.MouseMsg) tea.Cmd {
	d := m.drag
	n, row := m.ctx.SplitCount(d.path)
	var extents []int
	start := -1
	for j := 0; j < n; j++ {
		z := zone.Get("s:" + d.path + ":" + strconv.Itoa(j))
		if z == nil || z.IsZero() {
			m.drag = nil
			return nil
		}
		if row {
			extents = append(extents, z.EndX-z.StartX+1)
			if start < 0 {
				start = z.StartX
			}
		} else {
			extents = append(extents, z.EndY-z.StartY+1)
			if start < 0 {
				start = z.StartY
			}
		}
	}
	pos := msg.X - start
	if !row {
		pos = msg.Y - start
	}
	if msg.Action == tea.MouseActionRelease {
		m.drag = nil
		sizes, ok := m.ctx.Sizes[d.path]
		if !ok {
			return nil
		}
		delete(m.ctx.Sizes, d.path)
		device := m.ctx.Device()
		return m.change("Resized panels", func(doc *wsspec.Doc, i int) {
			termui.ResizeLayout(&doc.Workspaces[i], device, d.path, sizes)
		})
	}
	m.ctx.Drag(d.path, d.i, pos, extents)
	return nil
}
