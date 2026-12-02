package authtui

import (
	tea "github.com/charmbracelet/bubbletea"
)

// The agent panel: in the list on a wide terminal, the selected thread's (or project manager's)
// conversation sits docked to the right of the list instead of opening over it. enter talks in
// it, esc (or tab) hands the keys back to the list, and f opens it full screen.

const dockMinW = 140

// docked says the WORK list has the agent panel beside it.
func (m *Model) docked() bool {
	return !m.opts.Simple && m.tab == tabPack && m.listMode() && m.w >= dockMinW
}

func (m *Model) dockListW() int { return min(56, m.w*2/5) }

// convW is how wide the conversation is drawn: the panel's width when docked, else the screen's.
func (m *Model) convW() int {
	if m.docked() {
		return m.w - m.dockListW() - 1
	}
	return m.w
}

// dockTarget is the conversation the selection has: a thread's, or its project manager's.
// In the daily view the lead's is only there once it's opened: the Today pane comes first.
func (m *Model) dockTarget() string {
	if m.dailyOn() {
		if r := m.daySel(); r != nil && r.kind == rowLead {
			if l := m.leadThread(); l != nil && m.day.leadConv {
				return l.ID
			}
			return ""
		}
	}
	if n := m.current(); n != nil && n.th != nil {
		return n.th.ID
	}
	return ""
}

// syncDock points the panel at the selection, fetching its events the first time.
func (m *Model) syncDock() tea.Cmd {
	if !m.docked() {
		m.dockFocus = false
		return nil
	}
	m.layoutConversation()
	id := m.dockTarget()
	if id == "" {
		m.dockFocus = false
		return nil
	}
	if id == m.convID && m.convSub == "" && m.mgr == nil {
		return nil
	}
	m.convID, m.convSub, m.mgr = id, "", nil
	m.chat.SetValue("")
	m.refreshConversation()
	if len(m.events[m.convSlot()]) > 0 {
		return nil
	}
	return m.fetchEvents(id, "")
}

// dockTalk is enter on a docked selection: the keys go to the panel's input.
// A task's (or an agent's) conversation gives its AGENTS block the keys first.
func (m *Model) dockTalk() tea.Cmd {
	m.dockFocus = true
	if task := m.openTask(); task != nil {
		m.roster.keys, m.roster.sel = true, agentIndex(task, m.convID)+1
		m.chat.Blur()
		m.repaint()
		return m.wakeSoon(m.convID)
	}
	m.roster.keys = false
	return tea.Batch(m.chat.Focus(), m.wakeSoon(m.convID))
}

// dockKey takes the keys while the panel has them: esc (unless it interrupts a working agent)
// and tab go back to the list; everything else is the conversation's.
func (m *Model) dockKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if k.String() != "tab" {
		if ok, cmd := m.agentKey(k); ok {
			return m, cmd
		}
	}
	if s := k.String(); s == "tab" || (s == "esc" && !m.working()) {
		m.dockFocus = false
		m.chat.Blur()
		return m, nil
	}
	before := len(m.linkBack)
	_, cmd := m.convKey(k)
	if len(m.linkBack) > before { // an agent link opened: its conversation fills the screen
		m.linkBack[len(m.linkBack)-1].docked = true
		m.dockFocus = false
		return m, cmd
	}
	m.tab = tabPack // the conversation stays docked
	return m, cmd
}

// dockView is the list and the panel side by side.
func (m *Model) dockView(h int) []string {
	lw := m.dockListW()
	rw := m.w - lw - 1
	var left, right []string
	if m.dailyOn() {
		left, right = m.dailyListView(h, lw), m.dailyPane(h, rw)
	} else {
		left = m.listView(h, lw)
	}
	left = m.withFilter(left, lw)
	switch {
	case right != nil:
	case m.dockTarget() != "":
		right = m.threadView(h) // the footer has the keys
	default:
		hint := "nothing to talk to here"
		if n := m.current(); n != nil {
			switch {
			case n.kind == colLeader:
				hint = "enter starts your lead agent"
			case n.kind == colProject && n.noMgr && !n.scratch:
				hint = "enter starts this project's manager"
			case n.scratch:
				hint = "pick a thread"
			}
		}
		right = center(stDim.Render(hint), rw, h)
	}
	out := make([]string, h)
	sep := stFaint.Render("│")
	for y := range out {
		l, r := blank(lw), blank(rw)
		if y < len(left) {
			l = fit(left[y], lw)
		}
		if y < len(right) {
			r = fit(right[y], rw)
		}
		out[y] = l + sep + r
	}
	return out
}

// dockChips are the footer's key hints while docked.
func (m *Model) dockChips() []string {
	if m.dockFocus {
		if ac := m.agentChips("list"); ac != nil && m.chat.LinkSel() < 0 {
			return ac
		}
		esc := chip("esc", "list")
		if m.working() {
			esc = chip("esc", "interrupt") + "  " + chip("tab", "list")
		}
		if m.chat.LinkSel() >= 0 {
			esc = chip("enter", "open the link") + "  " + chip("esc", "let go")
		}
		return []string{chip("enter", "send"), esc, m.linkChip(), chip("ctrl+e", "expand"), chip("↑↓", "scroll"), chip("ctrl+c", "quit")}
	}
	if m.dailyOn() {
		return m.dailyChips()
	}
	chips := []string{chip("↑↓", "move")}
	if m.dockTarget() != "" {
		chips = append(chips, chip("enter", "talk"), chip("f", "full screen"))
	} else {
		chips = append(chips, chip("enter", "open"))
	}
	return append(chips, chip("←→", "fold"), chip("y", m.filterLabel()), chip("v", "tree"), chip("z", map[bool]string{true: "show all", false: "focus"}[m.focusedTree()]), chip("n", "new thread"), chip("m", "monitor"), chip(",", "settings"), chip("q", "quit"))
}
