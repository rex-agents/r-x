package tuinext

// Drilling into agents from the lead chat (the web's lead bubble does the same,
// web/src/shell/LeadCorner.tsx): the agents an Agents roster or an AgentLink in the conversation
// names are rows you can pick, and picking one opens that agent's conversation right in the lead
// chat, with a breadcrumb back. tab / shift+tab walk the rows (with an empty composer), enter opens
// the picked one, and esc goes back a step. While an agent is open its conversation shows, your
// messages go to it, and its own rosters and links drill further.

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/termui/kit"
	"github.com/rex-agents/r-x/internal/rux/transcript"
	"github.com/rex-agents/r-x/internal/rux/uispec"
)

// drillStop is an agent on the drill stack, or a row that opens one.
type drillStop struct{ id, title string }

// chatTarget is the thread the lead chat shows: the agent drilled into, else the lead.
func (m *Model) chatTarget(h *homeState) string {
	if n := len(h.drill); n > 0 {
		return h.drill[n-1].id
	}
	return m.leadThread()
}

// drillInto opens thread id: on top of the stack, or back to it when it's already on it; the lead
// itself empties the stack.
func (h *homeState) drillInto(s drillStop, lead string) {
	h.sel, h.scroll, h.draft = 0, 0, ""
	if s.id == "" || s.id == lead {
		h.drill = nil
		return
	}
	for i, d := range h.drill {
		if d.id == s.id {
			h.drill = h.drill[:i+1]
			return
		}
	}
	h.drill = append(h.drill, s)
}

// startAgent opens the model on the lead chat, drilled into thread id ("lead": the lead itself).
// The stop's title comes from the thread once the threads arrive (drillDecorate).
func startAgent(m *Model, id string) {
	h := homeOf(m)
	h.show = showLead
	if id != "lead" {
		h.drill = []drillStop{{id: id}}
	}
}

// drillKey takes the keys that pick and open agents, and the composer's enter while drilled in.
// ok is false for the keys it leaves to leadKey.
func drillKey(m *Model, h *homeState, k tea.KeyMsg) (tea.Cmd, bool) {
	switch k.String() {
	case "tab", "shift+tab":
		if h.draft != "" || len(h.targets) == 0 {
			return nil, true
		}
		n := len(h.targets)
		if k.String() == "tab" {
			h.sel = h.sel%n + 1
		} else {
			h.sel = (h.sel+n-2+n)%n + 1
		}
		return nil, true
	case "enter":
		if strings.TrimSpace(h.draft) == "" && h.sel > 0 && h.sel <= len(h.targets) {
			t := h.targets[h.sel-1]
			h.drillInto(t, m.leadThread())
			return m.fetchEvents(t.id), true
		}
		if top := len(h.drill); top > 0 && strings.TrimSpace(h.draft) != "" {
			id, text := h.drill[top-1].id, strings.TrimSpace(h.draft)
			h.draft, h.scroll = "", 0
			return tea.Batch(func() tea.Msg {
				if err := m.api.Send(id, text); err != nil {
					return flashMsg("not sent: " + errText(err))
				}
				return nil
			}, m.fetchEvents(id)), true
		}
	case "esc":
		if h.draft != "" {
			return nil, false
		}
		if h.sel > 0 {
			h.sel = 0
			return nil, true
		}
		if len(h.drill) > 0 {
			h.drill, h.scroll = h.drill[:len(h.drill)-1], 0
			return nil, true
		}
	}
	return nil, false
}

// uiItems draws a ui entry of the lead chat: its Agents rosters and AgentLinks as rows you can pick
// (h.targets, in order), anything else as its title. A row marked › is the picked one.
func (m *Model) uiItems(st kit.Style, h *homeState) func(e harness.Entry) []kit.Item {
	h.targets = h.targets[:0]
	names := map[string]string{}
	for _, p := range m.projects {
		names[p.ID] = cmpOr(p.Name, p.ID)
	}
	return func(e harness.Entry) []kit.Item {
		label := []kit.Item{{Kind: "text", Text: st.Muted("◆ " + cmpOr(e.Label, "widget"))}}
		d, err := uispec.Parse([]byte(e.Text))
		if err != nil {
			return label
		}
		var rows []kit.Item
		add := func(s drillStop, status, doing string, depth int) {
			h.targets = append(h.targets, s)
			mark := "  "
			title := s.title
			if len(h.targets) == h.sel {
				mark, title = st.Accent("› "), st.Accent(title)
			}
			if depth > 0 {
				mark += st.Muted("↳ ")
			}
			rows = append(rows, kit.Item{Kind: "row", Status: status, Cols: []string{mark + title, "  " + st.Muted(doing)}})
		}
		// The elements in the spec's order (depth first from the root), so rows read as drawn.
		seen := map[string]bool{}
		var walk func(id string)
		walk = func(id string) {
			el, ok := d.Elements[id]
			if !ok || seen[id] {
				return
			}
			seen[id] = true
			p := d.Props(el)
			switch el.Type {
			case "Agents":
				for _, r := range transcript.AgentsRoster(m.threads, p, names) {
					add(drillStop{r.ID, r.Title}, r.Status, r.Doing, r.Depth)
				}
			case "AgentLink":
				if s, t, ok := m.linkStop(uispec.Str(p["ref"])); ok {
					add(drillStop{s.id, cmpOr(uispec.Str(p["title"]), s.title)}, transcript.AgentStatus(t), cmpOr(uispec.Str(p["summary"]), cmpOr(t.Step, t.Last)), 0)
				}
			}
			for _, c := range el.Children {
				walk(c)
			}
		}
		walk(d.Root)
		if len(rows) == 0 {
			return label
		}
		return append(label, rows...)
	}
}

// linkStop resolves an AgentLink's ref to the thread it opens: a sub-agent itself, a thread, a
// project's manager, or the lead.
func (m *Model) linkStop(ref string) (drillStop, authapi.ThreadSummary, bool) {
	kind, a, b := authapi.LinkRef(ref)
	want := ""
	switch kind {
	case "lead":
		want = m.leadThread()
	case "thread":
		want = cmpOr(b, a)
	case "project":
		for _, t := range m.threads {
			if t.Kind == "manager" && (t.Project == a || strings.EqualFold(projectName(t.Project), a)) {
				want = t.ID
			}
		}
	}
	for _, t := range m.threads {
		if want == "" {
			break
		}
		if t.ID == want || (kind == "thread" && b != "" && t.Parent == a && t.Name == b) {
			return drillStop{t.ID, cmpOr(t.Title, cmpOr(t.Name, t.ID))}, t, true
		}
	}
	return drillStop{}, authapi.ThreadSummary{}, false
}

// drillDecorate shows where the lead chat is drilled to: the breadcrumb in the top line, the
// agent's name on its messages and in the composer, and the keys.
func (m *Model) drillDecorate(st kit.Style, h *homeState, l *kit.Lead) {
	if h.sel > len(h.targets) {
		h.sel = 0
	}
	if len(h.targets) > 0 && h.draft == "" {
		l.Composer.Below = append(l.Composer.Below, st.Muted("tab picks an agent · enter opens it"))
	}
	if len(h.drill) == 1 && h.drill[0].id == m.leadThread() {
		h.drill = nil // opened on the lead's thread by its id: that's the lead chat itself
	}
	for i := range h.drill {
		if d := &h.drill[i]; d.title == "" {
			if t, ok := m.threadByID(d.id); ok {
				d.title = cmpOr(t.Title, cmpOr(t.Name, t.ID))
			}
		}
	}
	n := len(h.drill)
	if n == 0 {
		return
	}
	top := h.drill[n-1]
	top.title = cmpOr(top.title, top.id) // until the threads arrive
	crumbs := []string{"lead"}
	for _, d := range h.drill {
		crumbs = append(crumbs, cmpOr(d.title, d.id))
	}
	l.Title = strings.Join(crumbs, " › ")
	l.Presence = "esc goes back"
	role := kit.RoleThread
	if t, ok := m.threadByID(top.id); ok {
		l.Status = t.Status
		if t.Parent != "" {
			if p, ok := m.threadByID(t.Parent); ok && p.Kind != "manager" && p.Kind != "lead" {
				role = kit.RoleSubAgent
			}
		}
		if t.Kind == "manager" {
			role = kit.RoleManager
		}
	}
	for i := range l.Chat.Messages {
		if msg := &l.Chat.Messages[i]; msg.Role != "you" {
			msg.Role, msg.Name = role, top.title
		}
	}
	l.Composer.Placeholder = "Message " + top.title + "…"
}
