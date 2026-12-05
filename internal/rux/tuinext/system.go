package tuinext

// The system layer in the terminal UI (INVENTORY S3, S5, S9; TUIKit 04, 19, 20): the lead's palette,
// the keys, and toasts. Only the lead is global, so these sit over everything, the void and the
// lead chat included.
//
//	ctrl+k  the palette: ask your lead, what needs you, go to the void, a workspace or a route
//	?       the keys (when nothing takes text)
//	toasts  a thread finished, failed or asks you; a route's toast overlay. Bottom right, 6s;
//	        o opens the thread, esc dismisses.

import (
	"fmt"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/termui"
	"github.com/rex-agents/r-x/internal/rux/termui/kit"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// toastTTL is how long a toast shows.
const toastTTL = 6 * time.Second

type sysToast struct {
	role, status, who, text, thread string
	at                              time.Time
}

type sysState struct {
	palette bool
	query   string
	cursor  int
	help    bool
	toast   *sysToast
	seen    map[string]string // thread → what a toast last saw (status and decision)
	primed  bool
}

var (
	sysMu     sync.Mutex
	sysStates = map[*Model]*sysState{}
)

func sysOf(m *Model) *sysState {
	sysMu.Lock()
	defer sysMu.Unlock()
	s := sysStates[m]
	if s == nil {
		s = &sysState{seen: map[string]string{}}
		sysStates[m] = s
	}
	return s
}

// The system layer sees every message first: it's over everything.
func init() {
	updateHooks = append([]func(*Model, tea.Msg) (bool, tea.Cmd){systemUpdate}, updateHooks...)
}

func systemUpdate(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	s := sysOf(m)
	switch msg := msg.(type) {
	case dataMsg:
		if msg.err == nil {
			s.noteThreads(m, msg.threads)
		}
	case tea.KeyMsg:
		return s.key(m, msg)
	}
	return false, nil
}

// showToast puts up a toast now.
func (m *Model) showToast(role, status, who, text, thread string) {
	sysOf(m).toast = &sysToast{role: role, status: status, who: who, text: text, thread: thread, at: time.Now()}
}

func (s *sysState) liveToast() *sysToast {
	if s.toast != nil && time.Since(s.toast.at) < toastTTL {
		return s.toast
	}
	return nil
}

// noteThreads toasts what changed since the last poll: a thread finished, failed or asks you.
func (s *sysState) noteThreads(m *Model, ts []authapi.ThreadSummary) {
	for _, t := range ts {
		if t.Archived {
			continue
		}
		st := termui.ThreadStatus(t)
		dec := ""
		if t.Decision != nil {
			dec = t.Decision.ID
		}
		now := string(st) + "/" + dec
		was, known := s.seen[t.ID]
		s.seen[t.ID] = now
		if !s.primed || (known && was == now) {
			continue
		}
		// Who tells you: the thread's project manager, else the lead (TUIKit 19: "◉ lead · just now").
		role, who := "lead", "lead"
		if p := projectName(t.Project); p != "" && t.Kind != "lead" {
			role, who = "manager", p
		}
		name := cmpOr(t.Title, t.ID)
		switch {
		case dec != "" && (!known || !strings.HasSuffix(was, "/"+dec)):
			what := name + " needs you: "
			if t.Kind == "lead" {
				what = "Needs you: "
			}
			m.showToast(role, "", who, what+t.Decision.Question, t.ID)
		case known && st == termui.StatusFailed:
			m.showToast(role, "", who, name+" failed. The log is in its thread.", t.ID)
		case known && st == termui.StatusDone:
			m.showToast(role, "", who, name+" finished.", t.ID)
		}
	}
	s.primed = true
}

// typingNow is whether keys are text right now (a composer or field has them).
func (m *Model) typingNow() bool {
	h := homeOf(m)
	switch h.show {
	case showVoid:
		return h.value != ""
	case showLead:
		return h.draft != ""
	}
	return (m.panel && m.input.Focused()) || m.ctx.Typing() || m.focusedChat() != nil
}

func (s *sysState) key(m *Model, k tea.KeyMsg) (bool, tea.Cmd) {
	key := k.String()
	if key == "ctrl+c" {
		return false, nil
	}
	if s.palette {
		return true, s.paletteKey(m, k)
	}
	if s.help {
		s.help = false // any key closes the keys
		return true, nil
	}
	switch key {
	case "ctrl+k":
		s.palette, s.query, s.cursor = true, "", 0
		return true, nil
	case "?":
		if !m.typingNow() {
			s.help = true
			return true, nil
		}
	}
	if t := s.liveToast(); t != nil && !m.typingNow() && homeOf(m).show == showWorkspaces {
		switch {
		case key == "o" && t.thread != "":
			s.toast = nil
			return true, m.openThread(t.thread)
		case key == "esc" && !m.routeOpen():
			s.toast = nil
			return true, nil
		}
	}
	return false, nil
}

// routeOpen is whether esc has something of the route's to close (an overlay, a presented
// route, its decision).
func (m *Model) routeOpen() bool {
	ws := m.workspace()
	if !usesRoutes(ws) || m.routes == nil {
		return false
	}
	n := m.routes[strings.ToLower(ws.Name)]
	return n != nil && (len(n.Open) > 0 || n.Resolved.Under != nil || n.Decision != nil)
}

// openThread shows a thread: the lead chat for the lead, else the workspaces with it selected.
func (m *Model) openThread(id string) tea.Cmd {
	h := homeOf(m)
	if id != "" && id == m.leadThread() {
		h.show, h.scroll = showLead, 0
		return nil
	}
	m.ctx.State.Set("/selection/thread", id)
	h.leave(m)
	return tea.Batch(m.fetchEvents(id), m.syncFocus())
}

// ---- the palette ----

// palItem is a palette row.
type palItem struct {
	section, glyph, label, detail string
	run                           func() tea.Cmd
}

// paletteItems are the palette's rows for the query: ask your lead, what needs you, go to the
// void or a workspace, the routes of the workspace on screen.
func (m *Model) paletteItems(q string, st kit.Style) (items []palItem, total int) {
	h := homeOf(m)
	var all []palItem
	// Needs you: decisions first (the lead's first of all), then failures.
	lead := m.leadThread()
	var needs, failed []palItem
	for _, t := range m.threads {
		if t.Archived {
			continue
		}
		t := t
		where := strings.Join(nonEmptyStr(projectName(t.Project), t.Guest), " · ")
		switch {
		case t.Decision != nil:
			it := palItem{"Needs you", st.Warn("?"), "Decision: " + t.Decision.Question, cmpOr(askerName(t), where), func() tea.Cmd { return m.openThread(t.ID) }}
			if t.ID == lead {
				needs = append([]palItem{it}, needs...)
			} else {
				needs = append(needs, it)
			}
		case termui.ThreadStatus(t) == termui.StatusFailed:
			failed = append(failed, palItem{"Needs you", st.Bad("✕"), cmpOr(t.Title, t.ID), strings.Join(nonEmptyStr(where, "failed"), " · "), func() tea.Cmd { return m.openThread(t.ID) }})
		}
	}
	all = append(append(all, needs...), failed...)
	// Go to: the void, then the workspaces.
	all = append(all, palItem{"Go to", st.Good("◎"), "The void", "home · just you and your agent · ctrl+h", func() tea.Cmd { h.show = showVoid; return nil }})
	for i, w := range m.doc.Workspaces {
		if m.only != "" && !strings.EqualFold(w.Name, m.only) {
			continue
		}
		i, name := i, w.Name
		detail := strings.Join(sortedPanelTitles(w), " · ")
		if h.show == showWorkspaces && i == m.active {
			detail = "you're here"
		} else if i < 9 && m.only == "" {
			detail = strings.Join(nonEmptyStr(detail, fmt.Sprintf("alt+%d", i+1)), " · ")
		}
		all = append(all, palItem{"Go to", st.Muted(kit.Glyph(name)), name, detail, func() tea.Cmd {
			h.leave(m)
			return m.switchTo(i)
		}})
	}
	// The routes of the workspace on screen.
	if ws := m.workspace(); ws.Routed() {
		n := m.nav(ws)
		r := ws.Resolve(n.Path)
		for _, p := range ws.Patterns() {
			path, ok := wsspec.FillPath(p, r.Params)
			if !ok {
				continue
			}
			detail := ws.Resolve(path).Title
			if path == r.Path && h.show == showWorkspaces {
				detail = "you're here"
			}
			all = append(all, palItem{ws.Name, st.Muted("/"), path, detail, func() tea.Cmd {
				h.leave(m)
				n.Path, n.Open = path, nil
				m.ctx.Focus = ""
				return m.syncFocus()
			}})
		}
	}
	total = len(all)
	q = strings.TrimSpace(q)
	if q != "" {
		items = append(items, palItem{"", st.GoodBold("◉"), "Ask your lead: “" + q + "”", "⏎", func() tea.Cmd { return m.askLead(h, q) }})
		lq := strings.ToLower(q)
		for _, it := range all {
			if strings.Contains(strings.ToLower(it.label+" "+it.detail), lq) {
				items = append(items, it)
			}
		}
		return items, total
	}
	return all, total
}

func sortedPanelTitles(w wsspec.Workspace) []string {
	var out []string
	for _, id := range sortedPanels(w) {
		if t := w.Panels[id].Title; t != "" {
			out = append(out, t)
		}
		if len(out) == 3 {
			break
		}
	}
	return out
}

func (s *sysState) paletteKey(m *Model, k tea.KeyMsg) tea.Cmd {
	st := kit.NewStyle(m.ctx.Theme)
	items, _ := m.paletteItems(s.query, st)
	key := k.String()
	switch key {
	case "esc", "ctrl+k":
		s.palette = false
		return nil
	case "up", "ctrl+p":
		if len(items) > 0 {
			s.cursor = (s.cursor - 1 + len(items)) % len(items)
		}
		return nil
	case "down", "ctrl+n", "tab":
		if len(items) > 0 {
			s.cursor = (s.cursor + 1) % len(items)
		}
		return nil
	case "enter":
		s.palette = false
		if s.cursor < len(items) {
			return items[min(s.cursor, len(items)-1)].run()
		}
		return nil
	case "ctrl+j", "alt+enter": // ctrl+⏎: ask the lead whatever is selected
		s.palette = false
		if q := strings.TrimSpace(s.query); q != "" {
			return m.askLead(homeOf(m), q)
		}
		return nil
	case "backspace":
		s.query = dropRune(s.query)
		s.cursor = 0
		return nil
	case "ctrl+u":
		s.query, s.cursor = "", 0
		return nil
	}
	if t := typed(k); t != "" {
		s.query += t
		s.cursor = 0
	}
	return nil
}

// paletteBox draws the palette (TUIKit 04; the Lead artboard's ⌘K): the query, sections of rows
// (the highlighted one on the selection fill), and the count with the keys, w wide and at most
// h tall.
func (s *sysState) paletteBox(m *Model, st kit.Style, w, h int) []string {
	items, total := m.paletteItems(s.query, st)
	iw := w - 4
	body := []string{st.GoodBold("›") + " " + s.query + st.Cursor() + st.Muted(map[bool]string{true: "  Ask your lead, or jump anywhere…", false: ""}[s.query == ""]), ""}
	lw := 0
	for _, it := range items {
		lw = max(lw, kit.W(it.label))
	}
	lw = min(lw+3, iw*3/5)
	type row struct {
		text string
		item int // -1: a section's title
	}
	var rows []row
	sec := "\x00"
	for i, it := range items {
		if it.section != sec {
			if it.section != "" {
				if len(rows) > 0 {
					rows = append(rows, row{"", -1})
				}
				rows = append(rows, row{st.Muted(strings.ToUpper(it.section)), -1})
			}
			sec = it.section
		}
		// The label in its column, or longer when its detail still fits.
		label := kit.Pad(it.label, lw)
		if kit.W(it.label) >= lw {
			label = kit.Trunc(it.label, iw-4-min(kit.W(it.detail), 16)) + "  "
		}
		line := " " + it.glyph + " " + label
		if i == s.cursor {
			rows = append(rows, row{st.Sel(kit.Fit(ansi.Strip(line)+it.detail, iw)), i})
			continue
		}
		rows = append(rows, row{line + st.Muted(kit.Trunc(it.detail, iw-kit.W(line))), i})
	}
	if len(items) == 0 {
		rows = append(rows, row{st.Muted(" Nothing matches. ⏎ asks your lead."), -1})
	}
	// Scroll so the highlighted row shows.
	room := max(h-2-len(body)-2, 3)
	start := 0
	for i, r := range rows {
		if r.item == s.cursor && i >= room {
			start = i - room + 1
		}
	}
	for i := start; i < len(rows) && i < start+room; i++ {
		body = append(body, rows[i].text)
	}
	body = append(body, "", st.Muted(fmt.Sprintf("%d of %d · ⏎ open  ⌃⏎ ask lead  ↑↓ move  esc", len(items), total)))
	return st.Box("", body, w, "", "")
}

// helpBox is the keys (TUIKit 20).
func helpBox(m *Model, st kit.Style, w int) []string {
	groups := []kit.KeyGroup{
		// No workspace keys: the palette or the void's @ opens one; esc (once nothing else wants it) or ctrl+h is the void.
		{Title: "global", Keys: []kit.Arg{{Name: "ctrl+k", Value: "palette"}, {Name: "ctrl+h", Value: "the void"}, {Name: "?", Value: "this help"}, {Name: "ctrl+c", Value: "quit"}}},
		{Title: "workspaces", Keys: []kit.Arg{{Name: "esc", Value: "the void"}, {Name: "tab", Value: "focus"}, {Name: "[ ]", Value: "tabs"}, {Name: "ctrl+e", Value: "design"}}},
		{Title: "routes", Keys: []kit.Arg{{Name: "ctrl+g", Value: "go to"}, {Name: "esc", Value: "close"}, {Name: "⌫", Value: "back"}}},
		{Title: "agents", Keys: []kit.Arg{{Name: "1-9", Value: "answer"}, {Name: "0", Value: "decline"}, {Name: "ctrl+z", Value: "undo"}, {Name: "ctrl+y", Value: "redo"}}},
	}
	return kit.Help{Groups: groups}.Render(st, w)
}

// toastBox is a toast (TUIKit 19).
func toastBox(t *sysToast, st kit.Style, w int) []string {
	acts := []kit.Arg{{Name: "esc", Value: "dismiss"}}
	if t.thread != "" {
		acts = append([]kit.Arg{{Name: "o", Value: "open"}}, acts...)
	}
	return kit.Toast{Role: t.role, Status: t.status, Who: t.who, When: "just now", Text: t.text, Actions: acts}.Render(st, w)
}

// systemView draws the system layer over a frame: a toast at the bottom right, the palette or
// the keys on top.
func systemView(m *Model, frame string) string {
	s := sysOf(m)
	t := s.liveToast()
	if !s.palette && !s.help && t == nil {
		return frame
	}
	lines := strings.Split(frame, "\n")
	st := kit.NewStyle(termui.ResolveTheme(wsspec.MergeTheme(m.doc.Theme), m.termDark))
	w, h := m.w, len(lines)
	if t != nil && w >= 30 && h >= 8 {
		tw := min(44, w-2)
		box := toastBox(t, st, tw)
		lines = splice(lines, box, max(w-tw-2, 0), max(h-len(box)-2, 0)) // above the status line, inside the frame
	}
	switch {
	case s.palette:
		pw := min(76, w-4)
		top := max(h/8, 1)
		box := s.paletteBox(m, st, pw, h-top-1)
		lines = splice(lines, box, (w-pw)/2, top)
	case s.help:
		hw := min(64, w-4)
		box := helpBox(m, st, hw)
		lines = splice(lines, box, (w-hw)/2, max((h-len(box))/2, 0))
	}
	return strings.Join(lines, "\n")
}

// splice draws box over lines at column x, row y.
func splice(lines, box []string, x, y int) []string {
	out := append([]string{}, lines...)
	for i, b := range box {
		row := y + i
		if row < 0 || row >= len(out) {
			continue
		}
		bw := ansi.StringWidth(b)
		l := out[row]
		left := ansi.Truncate(l, x, "")
		left += strings.Repeat(" ", max(x-ansi.StringWidth(left), 0))
		right := ansi.TruncateLeft(l, x+bw, "")
		out[row] = left + "\x1b[m" + b + "\x1b[m" + right
	}
	return out
}
