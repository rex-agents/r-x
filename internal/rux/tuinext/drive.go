package tuinext

// Agents driving this terminal (docs/rux/drive.md). The lead, and the helpers it delegates to,
// see what's on screen and act on it through the authority's broker: the TUI follows GET
// /api/next/drive/stream as a "terminal" screen, tells the broker what it shows (POST
// /drive/state: on connect, on change and every 30s), and answers each command with the screen
// after it (POST /drive/result). Commands run one at a time, through the model's own Update path
// on the bubbletea goroutine, so the UI reacts exactly as it does to the person's keys and
// clicks:
//
//	click         focus the element and do what a click does there (termui Ctx.Click: a list
//	              row picks it, a tab shows it, a button presses, a field or chat takes focus)
//	double_click  the doubleClick gesture, else a click
//	right_click   the contextMenu (else longPress) gesture: m / shift+f10 on a person's keyboard
//	hover         focus (hoverStart fires, termui/gestures.go)
//	type          focus, then each character as a key; submit is enter
//	press         the key, named the web's way ("ArrowDown", "mod+k") as the terminal's key
//	scroll        a list moves its cursor; a chat pages; a panel scrolls by lines
//	select        rights to the option in a Picker, SegmentedControl or tab group; a list's row by name
//	navigate      another workspace (by name) and/or a route of it
//
// Each agent has a cursor: its name tag over the element it acts on ("▶ impl-claude", "✎" while
// it types), in the lead's mint or a colour from its id, there during and 3s after an action.
// While agents drive, the status line says so; ctrl+x takes the screen back (POST /drive/stop).

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/rex-agents/r-x/internal/rux/authtui"
	"github.com/rex-agents/r-x/internal/rux/termui"
)

// driveAPI is the broker's side of the client (authtui.Client).
type driveAPI interface {
	DriveStream(ctx context.Context, client, device string, fn func(authtui.SSE)) error
	DriveState(authtui.DriveState) error
	DriveResult(authtui.DriveResult) error
	DriveStop(client string) error
}

// Pacing, so a person can follow along (tests set them to 0: every step runs at once).
var (
	driveAim    = 300 * time.Millisecond // the cursor shows on the element before it acts
	driveKey    = 35 * time.Millisecond  // between typed characters
	driveSettle = 150 * time.Millisecond // after the action, before the screen is read
	driveShow   = 3 * time.Second        // a cursor stays this long after its last action
	driveStateN = 30 * time.Second       // the state is posted at least this often
)

const (
	driveMaxElements = 300
	driveMaxText     = 3000
)

type driveCursor struct {
	agent  authtui.DriveAgent
	target termui.SnapElement // where it points (Zone "" for nowhere in particular)
	at     time.Time
	typing bool
}

type driveStep struct {
	run   func() tea.Cmd
	after time.Duration // the pause before the next step
}

type driveJob struct {
	cmd   authtui.DriveCommand
	seq   int
	steps []driveStep
	err   string
}

type driveState struct {
	api    driveAPI
	client string
	ch     chan tea.Msg
	cancel context.CancelFunc

	queue   []authtui.DriveCommand
	job     *driveJob
	seq     int
	refs    map[string]termui.SnapElement // the last screen's elements, by ref
	cursors map[string]*driveCursor       // by agent id
	acting  bool                          // the keys going through Update are an agent's

	posted   authtui.DriveState
	postedAt time.Time
}

type (
	driveEventMsg struct{ ev authtui.SSE }
	driveStepMsg  struct{ seq int }
	driveDoneMsg  struct{ seq int }
	driveTickMsg  struct{}
)

var (
	driveMu     sync.Mutex
	driveStates = map[*Model]*driveState{}
)

func driveOf(m *Model) *driveState {
	driveMu.Lock()
	defer driveMu.Unlock()
	s := driveStates[m]
	if s == nil {
		s = &driveState{client: newClientID(), ch: make(chan tea.Msg, 64), refs: map[string]termui.SnapElement{}, cursors: map[string]*driveCursor{}}
		s.api, _ = m.api.(driveAPI)
		driveStates[m] = s
	}
	return s
}

func newClientID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return "tui-" + hex.EncodeToString(b)
}

func init() {
	initHooks = append(initHooks, driveInit)
	updateHooks = append(updateHooks, driveUpdate)
}

// driveInit connects the stream (not for a workspace file: no authority is behind it).
func driveInit(m *Model) tea.Cmd {
	s := driveOf(m)
	if s.api == nil || m.file != "" || s.cancel != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	go s.follow(ctx)
	return tea.Batch(s.wait(), tea.Tick(driveStateN, func(time.Time) tea.Msg { return driveTickMsg{} }))
}

func (s *driveState) wait() tea.Cmd { return func() tea.Msg { return <-s.ch } }

// follow keeps the stream open, reconnecting with backoff when it drops.
func (s *driveState) follow(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		s.api.DriveStream(ctx, s.client, "terminal", func(ev authtui.SSE) {
			select {
			case s.ch <- driveEventMsg{ev}:
			case <-ctx.Done():
			}
		})
		if time.Since(start) > 30*time.Second {
			backoff = time.Second // it was up a while: this is a fresh drop
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func driveUpdate(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	s := driveOf(m)
	switch msg := msg.(type) {
	case driveEventMsg:
		return true, tea.Batch(s.event(m, msg.ev), s.wait())
	case driveStepMsg:
		if s.job != nil && s.job.seq == msg.seq {
			return true, s.step(m)
		}
		return true, nil
	case driveDoneMsg:
		if s.job != nil && s.job.seq == msg.seq {
			return true, s.finish(m)
		}
		return true, nil
	case driveTickMsg:
		return true, tea.Batch(s.postState(m, true), tea.Tick(driveStateN, func(time.Time) tea.Msg { return driveTickMsg{} }))
	case tea.KeyMsg:
		if !s.acting && msg.String() == "ctrl+x" && s.driving() > 0 {
			return true, s.stop(m)
		}
	}
	if s.acting || s.api == nil {
		return false, nil
	}
	return false, s.postState(m, false)
}

// event handles one event from the stream.
func (s *driveState) event(m *Model, ev authtui.SSE) tea.Cmd {
	switch ev.Name {
	case "hello":
		s.posted = authtui.DriveState{} // a new registration: say what's on screen again
		return s.postState(m, true)
	case "drive":
		var c authtui.DriveCommand
		if err := json.Unmarshal([]byte(ev.Data), &c); err != nil || c.ID == "" {
			return nil
		}
		s.queue = append(s.queue, c)
		if s.job == nil {
			return s.next(m)
		}
	case "cancel":
		var c struct {
			ID string `json:"id"`
		}
		json.Unmarshal([]byte(ev.Data), &c)
		if s.job != nil && s.job.cmd.ID == c.ID {
			s.job = nil // the broker gave up on it: its remaining steps don't run
			return s.next(m)
		}
		for i, q := range s.queue {
			if q.ID == c.ID {
				s.queue = append(s.queue[:i], s.queue[i+1:]...)
				break
			}
		}
	}
	return nil
}

// state is what the screen shows, for POST /drive/state.
func (m *Model) driveState(client string) authtui.DriveState {
	st := authtui.DriveState{Client: client, Visible: true}
	switch homeOf(m).show {
	case showVoid:
		st.Title = "rux · the void"
		return st
	case showLead:
		st.Title, st.Route = "rux · your lead", "/lead"
		return st
	}
	ws := m.workspace()
	st.Workspace, st.Route = ws.Name, "/"
	if usesRoutes(ws) && m.routes != nil {
		if n := m.routes[strings.ToLower(ws.Name)]; n != nil && n.Path != "" {
			st.Route = n.Path
		}
	}
	st.Title = "rux · " + cmpOr(ws.Name, "workspace")
	return st
}

// postState tells the broker what's on screen when it changed (or always, with force).
func (s *driveState) postState(m *Model, force bool) tea.Cmd {
	if s.api == nil {
		return nil
	}
	st := m.driveState(s.client)
	if !force && st == s.posted {
		return nil
	}
	s.posted, s.postedAt = st, time.Now()
	return func() tea.Msg { s.api.DriveState(st); return nil }
}

// driving is how many agents are on the screen: acting now, waiting their turn, or within
// driveShow of their last action.
func (s *driveState) driving() int {
	who := map[string]bool{}
	if s.job != nil {
		who[s.job.cmd.Agent.ID] = true
	}
	for _, c := range s.queue {
		who[c.Agent.ID] = true
	}
	for id, c := range s.cursors {
		if time.Since(c.at) < driveShow {
			who[id] = true
		}
	}
	return len(who)
}

// stop takes the screen back: the commands here are dropped (the broker fails them) and the
// cursors go.
func (s *driveState) stop(m *Model) tea.Cmd {
	s.queue, s.job, s.cursors = nil, nil, map[string]*driveCursor{}
	m.flash, m.flashAt = "you took the screen back: agents can't use it for a minute", time.Now()
	client := s.client
	return func() tea.Msg { s.api.DriveStop(client); return nil }
}

// next starts the next queued command.
func (s *driveState) next(m *Model) tea.Cmd {
	if s.job != nil || len(s.queue) == 0 {
		return nil
	}
	c := s.queue[0]
	s.queue = s.queue[1:]
	s.seq++
	s.job = &driveJob{cmd: c, seq: s.seq}
	s.plan(m, s.job)
	return s.step(m)
}

// step runs the job's steps until one asks for a pause, then the rest after it.
func (s *driveState) step(m *Model) tea.Cmd {
	j := s.job
	var cmds []tea.Cmd
	for len(j.steps) > 0 && j.err == "" {
		st := j.steps[0]
		j.steps = j.steps[1:]
		s.acting = true
		cmds = append(cmds, st.run())
		s.acting = false
		if s.job != j {
			return tea.Batch(cmds...) // stopped by its own keys (it can't be) or replaced
		}
		if st.after > 0 && len(j.steps) > 0 && j.err == "" {
			seq := j.seq
			return tea.Batch(append(cmds, tea.Tick(st.after, func(time.Time) tea.Msg { return driveStepMsg{seq} }))...)
		}
	}
	if driveSettle > 0 && j.err == "" && j.cmd.Action != "release" && j.cmd.Action != "look" {
		seq := j.seq
		return tea.Batch(append(cmds, tea.Tick(driveSettle, func(time.Time) tea.Msg { return driveDoneMsg{seq} }))...)
	}
	return tea.Batch(append(cmds, s.finish(m))...)
}

// finish answers the job: ok and the screen after it, or its error. Then the next one.
func (s *driveState) finish(m *Model) tea.Cmd {
	j := s.job
	s.job = nil
	r := authtui.DriveResult{ID: j.cmd.ID, OK: j.err == "", Error: j.err}
	if j.cmd.Action != "release" && j.err == "" {
		sc := s.screen(m)
		r.Screen = &sc
	}
	var post tea.Cmd
	if s.api != nil {
		post = func() tea.Msg { s.api.DriveResult(r); return nil }
	}
	return tea.Batch(post, s.next(m), s.postState(m, false))
}

// screen reads the frame as the agent sees it, and keeps its refs for the next actions.
func (s *driveState) screen(m *Model) authtui.DriveScreen {
	st := m.driveState(s.client)
	sc := authtui.DriveScreen{Client: s.client, Device: "terminal", Workspace: st.Workspace, Route: st.Route, Title: st.Title,
		Size: authtui.DriveSize{W: m.w, H: m.h}, Elements: []authtui.DriveElement{}}
	if m.w == 0 {
		s.refs = map[string]termui.SnapElement{}
		return sc
	}
	frame := m.frame()
	var els []termui.SnapElement
	if homeOf(m).show == showWorkspaces {
		ws := m.workspace()
		els = m.ctx.Snapshot(frame, func(id string) string { return ws.Panels[id].Title }, driveMaxElements)
	}
	s.refs = map[string]termui.SnapElement{}
	for i, e := range els {
		ref := fmt.Sprintf("e%d", i+1)
		s.refs[ref] = e
		de := authtui.DriveElement{Ref: ref, Role: e.Role, Name: e.Name, Value: e.Value, Checked: e.Checked, Selected: e.Selected,
			Expanded: e.Expanded, Disabled: e.Disabled, Panel: e.Panel, Text: e.Text}
		if e.Role == "textbox" && !m.ctx.NodeTyping(e.Node) && !m.isChat("n:"+e.Node) {
			de.Role = "region" // a conversation with nothing to show has no composer
		}
		if e.Node != "" && e.Row < 0 && m.isChat("n:"+e.Node) {
			if cs := m.chat(m.chatThreadOf(e.Node)); cs != nil {
				de.Value = cs.view.Value()
			}
			de.Name = "Message " + m.threadTitle(m.chatThreadOf(e.Node)) // its composer, by the thread it sends to
		}
		if e.Node != "" && e.Node == m.ctx.Focus && e.Row < 0 {
			sc.Focused = ref
		}
		sc.Elements = append(sc.Elements, de)
	}
	sc.Text, sc.Truncated = screenText(frame)
	return sc
}

func (m *Model) chatThreadOf(node string) string {
	was := m.ctx.Focus
	m.ctx.Focus = node
	id := m.ctx.ChatThread()
	m.ctx.Focus = was
	return id
}

func (m *Model) threadTitle(id string) string {
	for _, t := range m.threads {
		if t.ID == id {
			return cmpOr(t.Title, id)
		}
	}
	return id
}

// screenText is the frame's text an agent reads: each line without styles, borders or runs of
// blanks, at most driveMaxText characters.
func screenText(frame string) (string, bool) {
	var b strings.Builder
	for _, l := range strings.Split(ansi.Strip(frame), "\n") {
		l = strings.Map(func(r rune) rune {
			if r >= 0x2500 && r <= 0x257f { // box drawing
				return ' '
			}
			return r
		}, l)
		l = strings.Join(strings.Fields(l), " ")
		if l == "" {
			continue
		}
		if b.Len()+len(l)+1 > driveMaxText {
			return b.String(), true
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l)
	}
	return b.String(), false
}

// ---- actions ----

// plan turns a command into steps (or an error).
func (s *driveState) plan(m *Model, j *driveJob) {
	c, a := j.cmd, j.cmd.Args
	fail := func(f string, args ...any) { j.err = fmt.Sprintf(f, args...) }
	cur := s.cursor(c.Agent)
	el, hasEl := termui.SnapElement{}, false
	if a.Ref != "" {
		e, ok := s.refs[a.Ref]
		if !ok {
			fail("stale ref %s: look again", a.Ref)
			return
		}
		el, hasEl = e, true
	}
	needRef := func() bool {
		if !hasEl {
			fail("%s needs a ref (from the last screen)", c.Action)
		}
		return hasEl
	}
	// aim moves the agent's cursor onto the element, then pauses so the person sees where.
	aim := driveStep{run: func() tea.Cmd { cur.target, cur.at, cur.typing = el, time.Now(), false; return nil }, after: driveAim}
	touch := func() tea.Cmd { cur.at = time.Now(); return nil }
	focus := driveStep{run: func() tea.Cmd { return m.driveFocus(el) }}

	switch c.Action {
	case "look":
		touch()
	case "release":
		delete(s.cursors, c.Agent.ID)
	case "click":
		if needRef() {
			j.steps = []driveStep{aim, {run: func() tea.Cmd { touch(); return m.driveClick(el) }}}
		}
	case "double_click":
		if needRef() {
			j.steps = []driveStep{aim, {run: func() tea.Cmd {
				touch()
				if el.Node == "" || el.Row >= 0 {
					return m.driveClick(el)
				}
				cmd := m.driveFocus(el)
				if ok, acts := m.ctx.Gesture(el.Node, "doubleClick"); ok {
					return tea.Batch(cmd, m.actions(acts), m.syncFocus())
				}
				return tea.Batch(cmd, m.driveClick(el))
			}}}
		}
	case "right_click":
		if needRef() {
			j.steps = []driveStep{aim, {run: func() tea.Cmd {
				touch()
				cmd := m.driveFocus(el)
				for _, g := range []string{"contextMenu", "longPress"} {
					if ok, acts := m.ctx.Gesture(el.Node, g); ok {
						return tea.Batch(cmd, m.actions(acts), m.syncFocus())
					}
				}
				j.err = fmt.Sprintf("%s has no context menu in the terminal", a.Ref)
				return cmd
			}}}
		}
	case "hover":
		if needRef() {
			j.steps = []driveStep{aim, focus}
		}
	case "type":
		if hasEl && el.Node != "" && !m.ctx.NodeTyping(el.Node) && !m.isChat("n:"+el.Node) {
			fail("%s is a %s: it doesn't take text", a.Ref, el.Role)
			return
		}
		if hasEl {
			j.steps = append(j.steps, aim, focus)
		} else {
			j.steps = append(j.steps, driveStep{run: func() tea.Cmd { cur.target, cur.at = s.focusedTarget(m), time.Now(); return nil }})
		}
		if a.Clear {
			j.steps = append(j.steps, driveStep{run: func() tea.Cmd { return m.driveClear() }})
		}
		for _, r := range a.Text {
			k := runeKey(r)
			j.steps = append(j.steps, driveStep{run: func() tea.Cmd {
				cur.at, cur.typing = time.Now(), true
				_, cmd := m.Update(k)
				return cmd
			}, after: driveKey})
		}
		end := driveStep{run: func() tea.Cmd { cur.typing = false; return nil }}
		if a.Submit {
			end.run = func() tea.Cmd {
				cur.typing, cur.at = false, time.Now()
				_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
				return cmd
			}
		}
		j.steps = append(j.steps, end)
	case "press":
		k, err := parseKey(a.Key)
		if err != nil {
			fail("%v", err)
			return
		}
		if hasEl {
			j.steps = append(j.steps, aim, focus)
		}
		j.steps = append(j.steps, driveStep{run: func() tea.Cmd {
			if !hasEl {
				cur.target = s.focusedTarget(m)
			}
			cur.at = time.Now()
			_, cmd := m.Update(k)
			return cmd
		}})
	case "scroll":
		dy := int(math.Round(a.DY))
		if dy == 0 {
			dy = 5
		}
		if hasEl {
			j.steps = append(j.steps, aim)
		}
		j.steps = append(j.steps, driveStep{run: func() tea.Cmd { cur.at = time.Now(); return m.driveScroll(el, hasEl, dy) }})
	case "select":
		if !needRef() {
			return
		}
		if el.Row >= 0 || el.Node == "" {
			j.steps = []driveStep{aim, {run: func() tea.Cmd { touch(); return m.driveClick(el) }}}
			return
		}
		keys, err := m.ctx.SelectKeys(el.Node, a.Value)
		if err != nil && m.ctx.IsList(el.Node) {
			// A list's rows are picked by name: the row whose name matches.
			if row, ok := s.rowNamed(el.Node, a.Value); ok {
				el = row
				j.steps = []driveStep{aim, {run: func() tea.Cmd { touch(); return m.driveClick(row) }}}
				return
			}
		}
		if err != nil {
			fail("%v", err)
			return
		}
		j.steps = append(j.steps, aim, focus)
		for _, k := range keys {
			msg, _ := parseKey(k)
			j.steps = append(j.steps, driveStep{run: func() tea.Cmd { touch(); _, cmd := m.Update(msg); return cmd }, after: driveKey * 4})
		}
	case "navigate":
		if a.Workspace == "" && a.Route == "" {
			fail("navigate needs a workspace or a route")
			return
		}
		j.steps = []driveStep{{run: func() tea.Cmd {
			cur.target, cur.at = termui.SnapElement{}, time.Now()
			cmd, err := m.driveNavigate(a.Workspace, a.Route)
			if err != nil {
				j.err = err.Error()
			}
			return cmd
		}}}
	default:
		fail("unknown action %q", c.Action)
	}
}

func (s *driveState) cursor(a authtui.DriveAgent) *driveCursor {
	c := s.cursors[a.ID]
	if c == nil {
		c = &driveCursor{}
		s.cursors[a.ID] = c
	}
	c.agent = a
	return c
}

// focusedTarget is the focused element as a cursor target.
func (s *driveState) focusedTarget(m *Model) termui.SnapElement {
	for _, e := range s.refs {
		if e.Node == m.ctx.Focus && e.Row < 0 && e.Node != "" {
			return e
		}
	}
	return termui.SnapElement{Zone: "n:" + m.ctx.Focus, Node: m.ctx.Focus, Row: -1}
}

func (s *driveState) rowNamed(node, name string) (termui.SnapElement, bool) {
	var rows []termui.SnapElement
	for _, e := range s.refs {
		if e.Node == node && e.Row >= 0 {
			rows = append(rows, e)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Row < rows[j].Row })
	want := strings.ToLower(strings.TrimSpace(name))
	for _, exact := range []bool{true, false} {
		for _, r := range rows {
			n := strings.ToLower(r.Name)
			if (exact && n == want) || (!exact && strings.Contains(n, want)) {
				return r, true
			}
		}
	}
	return termui.SnapElement{}, false
}

// driveFocus moves focus to an element, as a click on it would before anything else.
func (m *Model) driveFocus(el termui.SnapElement) tea.Cmd {
	if el.Node == "" {
		return nil
	}
	homeOf(m).leave(m) // an element of the workspaces: they show (no-op when they do)
	m.ctx.Focus = el.Node
	return m.syncFocus()
}

// driveClick does what a click on the element does (tuinext/mouse.go's path, without the pointer).
func (m *Model) driveClick(el termui.SnapElement) tea.Cmd {
	if el.Zone == "" {
		return nil
	}
	if el.Node != "" && (m.isChat(el.Zone) || (el.Row < 0 && m.ctx.IsList(el.Node))) {
		return m.driveFocus(el) // focus is the point: the composer (or the list) takes the keys
	}
	y := 0
	if el.Row >= 0 {
		y = el.RowY
	}
	_, acts := m.ctx.Click(el.Zone, 0, y)
	return tea.Batch(m.actions(acts), m.syncFocus())
}

// driveClear empties the focused field or chat composer before typing.
func (m *Model) driveClear() tea.Cmd {
	if cs := m.focusedChat(); cs != nil {
		var cmds []tea.Cmd
		for range utf8.RuneCountInString(cs.view.Value()) {
			_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
			cmds = append(cmds, cmd)
		}
		return tea.Batch(cmds...)
	}
	if m.ctx.ClearField(m.ctx.Focus) {
		m.render() // the field's props are read from the frame: draw it empty before the keys
	}
	return nil
}

// driveScroll scrolls by dy lines: a list moves its cursor, a chat pages, a panel scrolls.
func (m *Model) driveScroll(el termui.SnapElement, hasEl bool, dy int) tea.Cmd {
	node := m.ctx.Focus
	if hasEl && el.Node != "" {
		node = el.Node
	}
	if node != "" && m.isChat("n:"+node) {
		cmd := m.driveFocus(termui.SnapElement{Node: node})
		k := tea.KeyMsg{Type: tea.KeyPgDown}
		if dy < 0 {
			k.Type = tea.KeyPgUp
		}
		var cmds []tea.Cmd
		for range max(abs(dy)/10, 1) {
			_, c := m.Update(k)
			cmds = append(cmds, c)
		}
		return tea.Batch(append(cmds, cmd)...)
	}
	if node != "" && m.ctx.IsList(node) {
		for range abs(dy) {
			m.ctx.Wheel("n:"+node, dy > 0)
		}
		return nil
	}
	panel, _, _ := strings.Cut(node, "/")
	if panel == "" {
		if p := m.ctx.Panels(); len(p) > 0 {
			panel = p[0]
		}
	}
	m.ctx.Scroll(panel, dy)
	return nil
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// driveNavigate opens a workspace by name and/or goes to a route of the one on screen.
func (m *Model) driveNavigate(name, route string) (tea.Cmd, error) {
	var cmds []tea.Cmd
	if name != "" {
		i := findWorkspace(m.doc, name)
		if i < 0 {
			var names []string
			for _, w := range m.doc.Workspaces {
				names = append(names, w.Name)
			}
			return nil, fmt.Errorf("no workspace called %q: there are %s", name, strings.Join(names, ", "))
		}
		if m.only != "" && !strings.EqualFold(m.only, name) {
			return nil, fmt.Errorf("this terminal shows only the %s workspace", m.only)
		}
		homeOf(m).leave(m)
		cmds = append(cmds, m.switchTo(i))
	}
	if route != "" {
		ws := m.workspace()
		if !usesRoutes(ws) {
			return tea.Batch(cmds...), fmt.Errorf("the %s workspace has no routes", ws.Name)
		}
		homeOf(m).leave(m)
		n := m.nav(ws)
		if ws.Link(ws.Resolve(n.Path), route) == "" {
			return tea.Batch(cmds...), fmt.Errorf("no route %s in %s: its routes are %s", route, ws.Name, strings.Join(ws.Patterns(), ", "))
		}
		cmd, _ := m.routeAction(termui.Action{Name: "navigate", Params: map[string]any{"to": route}})
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...), nil
}

// ---- keys ----

// teaKeys are bubbletea's key names ("enter", "shift+tab", "ctrl+k", "pgdown") to their types.
var teaKeys = func() map[string]tea.KeyType {
	out := map[string]tea.KeyType{}
	for k := tea.KeyType(-200); k < 200; k++ {
		if s := k.String(); s != "" {
			if _, dup := out[s]; !dup {
				out[s] = k
			}
		}
	}
	return out
}()

// webKeys are the web's key names (KeyboardEvent.key) as the terminal's.
var webKeys = map[string]string{
	"enter": "enter", "return": "enter", "escape": "esc", "esc": "esc", "tab": "tab", "backspace": "backspace",
	"delete": "delete", "del": "delete", "arrowup": "up", "arrowdown": "down", "arrowleft": "left", "arrowright": "right",
	"up": "up", "down": "down", "left": "left", "right": "right", "pagedown": "pgdown", "pageup": "pgup", "pgdown": "pgdown",
	"pgup": "pgup", "home": "home", "end": "end", "space": " ", "spacebar": " ", " ": " ", "insert": "insert",
}

// parseKey turns a key name ("Enter", "shift+Tab", "ArrowDown", "mod+k", "a") into the key a
// terminal sends. mod is ctrl in a terminal.
func parseKey(name string) (tea.KeyMsg, error) {
	bad := func() (tea.KeyMsg, error) { return tea.KeyMsg{}, fmt.Errorf("unknown key %q", name) }
	if name == "" {
		return bad()
	}
	parts := strings.Split(name, "+")
	base := parts[len(parts)-1]
	if base == "" && strings.HasSuffix(name, "+") { // "ctrl++"
		base = "+"
	}
	var ctrl, alt, shift bool
	for _, p := range parts[:len(parts)-1] {
		switch strings.ToLower(p) {
		case "mod", "ctrl", "control", "cmd", "meta", "command":
			ctrl = true
		case "alt", "option", "opt":
			alt = true
		case "shift":
			shift = true
		case "":
		default:
			return bad()
		}
	}
	lower := strings.ToLower(base)
	if w, ok := webKeys[lower]; ok {
		base = w
	} else if len(lower) >= 2 && lower[0] == 'f' && strings.Trim(lower[1:], "0123456789") == "" {
		base = lower // F5 → f5
	}
	if utf8.RuneCountInString(base) == 1 && base != " " && !ctrl {
		r := []rune(base)[0]
		if shift {
			r = []rune(strings.ToUpper(base))[0]
		}
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}, Alt: alt}, nil
	}
	full := base
	if ctrl {
		full = "ctrl+" + strings.ToLower(full)
		if shift {
			full = "ctrl+shift+" + strings.ToLower(base)
		}
	} else if shift {
		full = "shift+" + full
	}
	if t, ok := teaKeys[full]; ok {
		k := tea.KeyMsg{Type: t, Alt: alt}
		if t == tea.KeySpace {
			k.Runes = []rune{' '}
		}
		return k, nil
	}
	return bad()
}

// runeKey is the key a typed character sends.
func runeKey(r rune) tea.KeyMsg {
	switch r {
	case ' ':
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	case '\n':
		return tea.KeyMsg{Type: tea.KeyEnter, Alt: true} // a new line, not a send
	case '\t':
		return tea.KeyMsg{Type: tea.KeyTab}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
}

// ---- cursors ----

// cursorPalette are the helpers' colours: an agent's id picks one (FNV-1a, 32 bit, mod 8), so
// an agent has the same colour on every screen. They read on light and dark backgrounds.
var cursorPalette = []string{"#5b8def", "#e8a23b", "#a77bf3", "#e5607a", "#22b2c9", "#ec7f42", "#5fae5a", "#d36fc6"}

// CursorColor is an agent's cursor colour: the lead's mint (the theme's agent colour) for the
// lead, else one from the palette by its id.
func cursorColor(a authtui.DriveAgent, lead lipgloss.TerminalColor) lipgloss.TerminalColor {
	if a.Kind == "lead" && lead != nil {
		return lead
	}
	return lipgloss.Color(cursorPalette[cursorHash(a.ID)%uint32(len(cursorPalette))])
}

func cursorHash(id string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(id))
	return h.Sum32()
}

// cursorTag is one cursor's place and label on the frame.
type cursorTag struct {
	x, y  int
	label string
	col   lipgloss.TerminalColor
}

// driveTags places the live cursors on a frame: each tag on its element's row (a list row's
// own), just after the element's text there, and inside the screen; tags that would overlap
// move down a row.
func (s *driveState) driveTags(m *Model, frame string) []cursorTag {
	var live []*driveCursor
	var zones []string
	for _, c := range s.cursors {
		if time.Since(c.at) < driveShow || (s.job != nil && s.job.cmd.Agent.ID == c.agent.ID) {
			live = append(live, c)
			if c.target.Zone != "" {
				zones = append(zones, c.target.Zone)
			}
		}
	}
	sort.Slice(live, func(i, j int) bool { return live[i].agent.ID < live[j].agent.ID })
	rects := termui.ZoneRects(frame, zones)
	lines := strings.Split(frame, "\n")
	taken := map[[2]int]bool{}
	var out []cursorTag
	for _, c := range live {
		label := "▶ " + cmpOr(c.agent.Name, c.agent.ID)
		if c.typing {
			label += " ✎"
		}
		lw := ansi.StringWidth(label) + 2
		r, ok := rects[c.target.Zone]
		var x, y int
		if ok {
			y = r.Y
			switch {
			case c.target.Row >= 0:
				y = r.Y + c.target.RowY
			case controlOnLastRow[c.target.Type]:
				y = r.Y + r.H - 1 // the field itself, under its label: the tag sits at its caret
			}
			text := ""
			if y < len(lines) {
				text = strings.TrimRight(ansi.Strip(ansi.Cut(lines[y], r.X, r.X+r.W)), " ")
				if controlOnLastRow[c.target.Type] {
					text = strings.TrimRight(text, " ]▏") // a field's caret, inside its brackets
				}
			}
			x = r.X + ansi.StringWidth(text) + 1
		} else {
			x, y = m.w-lw-1, 1 // nowhere in particular: the top right of the body
		}
		x = max(min(x, m.w-lw), 0)
		for taken[[2]int{y, x / max(lw, 1)}] && y < m.h-2 {
			y++
		}
		taken[[2]int{y, x / max(lw, 1)}] = true
		out = append(out, cursorTag{x: x, y: y, label: label, col: cursorColor(c.agent, m.ctx.Theme.Agent)})
	}
	return out
}

// controlOnLastRow are the blocks drawn as a label line over the control.
var controlOnLastRow = map[string]bool{"TextField": true, "SearchField": true, "Picker": true, "SegmentedControl": true}

// driveView scans the frame's zones and draws the cursors over it and, while agents drive, the
// status line that says so. The tags are placed from the marks before the scan and drawn after
// it, so they never cut a zone.
func driveView(m *Model, frame string) string {
	s := driveOf(m)
	n := s.driving()
	if n == 0 {
		return zone.Scan(frame)
	}
	tags := s.driveTags(m, frame)
	lines := strings.Split(zone.Scan(frame), "\n")
	for _, t := range tags {
		tag := lipgloss.NewStyle().Bold(true).Background(t.col).Foreground(lipgloss.Color("#101418")).Render(" " + t.label + " ")
		lines = splice(lines, []string{tag}, t.x, t.y)
	}
	if len(lines) > 0 {
		who := "1 agent"
		if n > 1 {
			who = fmt.Sprintf("%d agents", n)
		}
		dot := lipgloss.NewStyle().Foreground(m.ctx.Theme.Agent).Render("●")
		lines[len(lines)-1] = fitW(" "+dot+" "+who+" driving · "+lipgloss.NewStyle().Bold(true).Render("ctrl+x")+" stops", m.w)
	}
	return strings.Join(lines, "\n")
}
