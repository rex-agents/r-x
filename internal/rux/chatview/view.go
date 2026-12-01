// Package chatview is the conversation view rux draws for an authority thread: `rux agent`
// full screen, and the authority TUI's conversation, docked beside the list or full screen.
// It is the look the in-process harness had: the transcript, the prompt in a rounded box, the welcome with the authority's mascot, the
// command palette (ctrl+o) and the shortcuts (?).
//
// The view holds no connection: its host feeds it a Conv (decoded from the thread's events
// with Decode) and does what the Actions it returns ask (send, interrupt, open a link, quit). Click zones are marked with bubblezone; the host scans its whole frame.
package chatview

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/transcript"
)

// Welcome is what an empty conversation shows: the logo beside a greeting.
type Welcome struct {
	Title string               // "Welcome to Rexy"
	Logo  func(float64) string // the authority's mascot at a shimmer phase; nil: none
	Lines []string             // what talking here does
	Rows  [][2]string          // facts: project, directory, ...
}

// Item is an extra command of the palette.
type Item struct {
	Label, Hint string
	Act         Action
}

// Conv is what the view shows.
type Conv struct {
	// Key names the conversation (a thread id, or id/sub-agent), for which tool calls are open.
	Key      string
	Snap     harness.Snapshot
	Header   string // the line above the transcript (status, totals); "" for none
	Notice   string // a line under Header, such as that an r-x update is out; "" for none
	ReadOnly bool   // a sub-agent's conversation: no input, no interrupt
	// Attach is that files can go with a message (/attach PATH, or paste or drop a path).
	Attach bool
	// Placeholder is the input's hint (for a read-only conversation: why it's read-only); Left
	// labels the composer's top left and Where its top right. Harness, Model and Effort fill its
	// hint row (transcript.Composer); with Harness empty the row has just the send key.
	Placeholder, Left, Where string
	Harness, Model, Effort   string
	Welcome                  *Welcome // shown while Snap has no entries
	Commands                 []Item   // the host's own palette commands
	Shortcuts                [][2]string
	// Links looks up an agent link's card for the transcript (authapi/links.go); ok is false
	// until the host knows it. nil: every card shows as unresolved.
	Links func(ref string) (authapi.AgentLink, bool)
	// PRs looks up a GitHub pull request's card (authapi/pr.go); ok is false until the host
	// knows it. nil: every PR card is plain.
	PRs func(repo string, number int) (authapi.PullRequest, bool)
}

// Kind is what an Action asks the host to do.
type Kind int

const (
	None      Kind = iota
	Send           // send Text to the conversation
	Interrupt      // end the conversation's turn
	Back           // esc with nothing to interrupt: the host decides (back to a list, the main thread)
	Quit
	Command  // a host command: Text is its Item's Act.Text
	OpenLink // open an agent link: Text is its ref, Index its place in Links()
)

// Action is what a key or click asks for.
type Action struct {
	Kind  Kind
	Text  string
	Index int
	Files []string // Send: the paths of the files attached to the message
}

type panel int

const (
	panelNone panel = iota
	panelPalette
	panelShortcuts
)

type paletteState struct {
	items  []Item
	filter string
	cursor int
}

// View is the conversation view's state.
type View struct {
	W, H      int
	Tr        *transcript.Renderer
	VP        scroll
	Input     textarea.Model
	Follow    bool // stay at the bottom as entries arrive
	ExpandAll bool
	Expanded  map[string]map[int]bool // by Conv.Key, the tool calls opened with a click
	Flash     string
	Phase     float64 // the logo's light
	// EscBack makes esc go back even while the agent works (a conversation an agent link opened:
	// esc returns to the one it was in); /stop and the palette still interrupt.
	EscBack bool

	linkSel  int        // the focused agent link, -1 for none
	attached []Attached // files for the next message (/attach)
	quote    string     // a message to find and mark once the conversation has entries (Highlight)

	c       Conv
	panel   panel
	palette *paletteState
	zones   map[string]func() (tea.Cmd, Action) // the frame's own: the palette, the welcome
}

// New returns an empty view.
func New() *View {
	ta := textarea.New()
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.CharLimit = 0
	ta.SetHeight(1)
	ta.KeyMap.InsertNewline.SetKeys("alt+enter", "ctrl+j")
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ta.FocusedStyle.Placeholder = transcript.StFaint
	ta.BlurredStyle = ta.FocusedStyle
	ta.Focus()
	return &View{Tr: transcript.New(), VP: scroll{Width: 80, Height: 20}, Input: ta, Follow: true, linkSel: -1,
		Expanded: map[string]map[int]bool{}, zones: map[string]func() (tea.Cmd, Action){}}
}

// LogoTick is the logo's shimmer clock.
type LogoTick struct{}

func logoTick() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return LogoTick{} })
}

// Init starts the cursor, the spinner and the logo's shimmer.
func (v *View) Init() tea.Cmd { return tea.Batch(textarea.Blink, v.Tr.Spin.Tick, logoTick()) }

// Conv is what the view shows now.
func (v *View) Conv() Conv { return v.c }

// Set shows c. The input keeps what's typed unless the conversation changed.
func (v *View) Set(c Conv) {
	if c.Key != v.c.Key {
		v.Follow = true
		v.linkSel, v.Tr.Highlight = -1, -1
		v.attached = nil // files attached here don't go to another conversation
	}
	if !c.Attach {
		v.attached = nil
	}
	v.c = c
	v.Input.Placeholder = c.Placeholder
	v.refresh()
}

// SetSize sets the view's size.
func (v *View) SetSize(w, h int) {
	if w == v.W && h == v.H {
		return
	}
	v.W, v.H = w, h
	v.Input.SetWidth(max(w-6, 10))
	v.refresh()
}

// Focus gives the input the keys; Blur takes them away.
func (v *View) Focus() tea.Cmd { return v.Input.Focus() }
func (v *View) Blur()          { v.Input.Blur() }
func (v *View) Focused() bool  { return v.Input.Focused() }

// Value is what's typed; SetValue replaces it.
func (v *View) Value() string { return v.Input.Value() }
func (v *View) SetValue(s string) {
	v.Input.SetValue(s)
	v.fitInput()
}

// InsertNewline adds a line to the input (shift+enter, where the terminal reports it).
func (v *View) InsertNewline() {
	if !v.c.ReadOnly && v.panel == panelNone {
		v.Input.InsertString("\n")
		v.fitInput()
	}
}

// Busy reports whether the conversation shows a spinner.
func (v *View) Busy() bool {
	st := v.c.Snap.Status
	return st == harness.Working || st == harness.Starting
}

// Working reports whether esc interrupts.
func (v *View) Working() bool { return !v.c.ReadOnly && v.c.Snap.Status == harness.Working }

// Tick handles the spinner's and the logo's clocks; other messages return nil.
func (v *View) Tick(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case spinner.TickMsg:
		var c tea.Cmd
		v.Tr.Spin, c = v.Tr.Spin.Update(msg)
		if v.Busy() {
			v.refresh()
		}
		return c
	case LogoTick:
		v.Phase += 0.12
		return logoTick()
	}
	return nil
}

// Update passes other messages (the cursor's blink) to the input.
func (v *View) Update(msg tea.Msg) tea.Cmd {
	var c tea.Cmd
	v.Input, c = v.Input.Update(msg)
	return c
}

// Mouse handles a click on a zone or the wheel.
func (v *View) Mouse(msg tea.MouseMsg) (tea.Cmd, Action) {
	if msg.Action == tea.MouseActionRelease && msg.Button == tea.MouseButtonLeft {
		for id, f := range v.zones {
			if zone.Get(id).InBounds(msg) {
				return f()
			}
		}
		return v.clickTranscript(msg)
	}
	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
		if msg.Button == tea.MouseButtonWheelUp {
			v.VP.LineUp(wheel)
		} else {
			v.VP.LineDown(wheel)
		}
		v.Follow = v.VP.AtBottom()
		return nil, Action{}
	}
	return nil, Action{}
}

// Key handles a key. The host handles its own keys first.
func (v *View) Key(k tea.KeyMsg) (tea.Cmd, Action) {
	v.Flash = ""
	switch v.panel {
	case panelPalette:
		return v.paletteKey(k)
	case panelShortcuts:
		v.panel = panelNone
		if s := k.String(); s == "esc" || s == "?" {
			return nil, Action{}
		}
	}
	switch s := k.String(); s {
	case "ctrl+c":
		if v.Input.Value() != "" {
			v.SetValue("")
			return nil, Action{}
		}
		if len(v.attached) > 0 {
			v.detach("")
			return nil, Action{}
		}
		return nil, Action{Kind: Quit}
	case "ctrl+d":
		return nil, Action{Kind: Quit}
	case "ctrl+o", "ctrl+k":
		v.openPalette()
		return nil, Action{}
	case "?":
		if v.Input.Value() == "" {
			v.panel = panelShortcuts
			return nil, Action{}
		}
	case "esc":
		if v.linkSel >= 0 {
			v.linkSel = -1
			v.refresh()
			return nil, Action{}
		}
		if v.Working() && !v.EscBack {
			return nil, Action{Kind: Interrupt}
		}
		return nil, Action{Kind: Back}
	case "ctrl+e":
		v.ExpandAll = !v.ExpandAll
		v.refresh()
		return nil, Action{}
	case "ctrl+g":
		v.cycleLink()
		return nil, Action{}
	case "pgup", "ctrl+u", "ctrl+b":
		v.VP.HalfViewUp()
	case "pgdown", "ctrl+f":
		v.VP.HalfViewDown()
	case "home":
		v.VP.GotoTop()
	case "end":
		v.VP.GotoBottom()
	case "up", "down":
		if v.c.ReadOnly || v.Input.LineCount() < 2 {
			if s == "up" {
				v.VP.LineUp(1)
			} else {
				v.VP.LineDown(1)
			}
			v.Follow = v.VP.AtBottom()
			return nil, Action{}
		}
	case "enter":
		text := strings.TrimSpace(v.Input.Value())
		if text == "" && v.linkSel >= 0 && v.linkSel < len(v.Tr.Found) {
			return nil, Action{Kind: OpenLink, Text: v.Tr.Found[v.linkSel].Ref, Index: v.linkSel}
		}
		if strings.HasPrefix(text, "/") {
			v.SetValue("")
			return v.command(text)
		}
		if (text == "" && len(v.attached) == 0) || v.c.ReadOnly {
			return nil, Action{}
		}
		files := v.attachedPaths()
		v.SetValue("")
		v.attached = nil
		v.Follow = true
		return nil, Action{Kind: Send, Text: text, Files: files}
	}
	switch k.String() {
	case "pgup", "ctrl+u", "ctrl+b", "pgdown", "ctrl+f", "home", "end":
		v.Follow = v.VP.AtBottom()
		return nil, Action{}
	}
	if v.c.ReadOnly {
		return nil, Action{}
	}
	if k.Paste && v.c.Attach { // a dropped file pastes its path: attach it instead
		if fs := pastedFiles(string(k.Runes)); fs != nil {
			var paths []string
			for _, f := range fs {
				paths = append(paths, f.Path)
			}
			v.attach(paths)
			return nil, Action{}
		}
	}
	var c tea.Cmd
	v.Input, c = v.Input.Update(k)
	v.fitInput()
	return c, Action{}
}

func (v *View) command(text string) (tea.Cmd, Action) {
	f := strings.Fields(text)
	switch f[0] {
	case "/quit", "/exit", "/q":
		return nil, Action{Kind: Quit}
	case "/help", "/keys":
		v.panel = panelShortcuts
	case "/attach":
		v.attach(splitPaths(strings.TrimSpace(strings.TrimPrefix(text, f[0]))))
	case "/detach":
		v.detach(strings.TrimSpace(strings.TrimPrefix(text, f[0])))
	case "/interrupt", "/stop":
		if v.Working() {
			return nil, Action{Kind: Interrupt}
		}
		v.Flash = "Nothing to interrupt"
	case "/expand":
		v.ExpandAll = !v.ExpandAll
		v.refresh()
	default:
		for _, it := range v.c.Commands {
			if it.Hint == f[0] {
				return nil, it.Act
			}
		}
		v.Flash = "Unknown command. ctrl+o lists them all; ? shows shortcuts"
	}
	return nil, Action{}
}

func (v *View) fitInput() {
	lines := strings.Count(v.Input.Value(), "\n") + 1
	if w := v.Input.Width(); w > 0 {
		lines = max(lines, (lipgloss.Width(v.Input.Value())+w-1)/w)
	}
	if h := min(max(lines, 1), 8); h != v.Input.Height() {
		v.Input.SetHeight(h)
	}
}

// welcoming is true while the conversation is empty and there's a welcome to show.
func (v *View) welcoming() bool { return len(v.c.Snap.Entries) == 0 && v.c.Welcome != nil }

// refresh redraws the transcript into the viewport.
func (v *View) refresh() {
	if v.W == 0 {
		return
	}
	v.Tr.ReadOnly = v.c.ReadOnly || v.EscBack // no "esc to interrupt" when esc goes back
	v.Tr.Links, v.Tr.PRs, v.Tr.LinkSel = v.c.Links, v.c.PRs, v.linkSel
	v.VP.Width = max(v.W-4, 10)
	render := func() {
		v.VP.SetContent(v.Tr.Render(v.c.Snap, v.VP.Width, v.ExpandAll, v.Expanded[v.c.Key], v.toolPrefix()))
	}
	render()
	if v.quote != "" && len(v.c.Snap.Entries) > 0 {
		if i := findQuote(v.c.Snap.Entries, v.quote); i >= 0 {
			v.Tr.Highlight, v.Follow = i, false
			render()
			v.VP.SetYOffset(max(v.Tr.Offsets[i]-1, 0))
		}
		v.quote = ""
	}
	if v.Follow {
		v.VP.GotoBottom()
	}
}

func (v *View) toolPrefix() string { return "tool:" + v.c.Key + ":" }

// clickTranscript is a click in the transcript: a tool call (or thinking, or another agent's
// message) opens or closes, an agent link's card opens it. The transcript marks these zones as
// it draws; they're looked up on a click rather than registered every frame, which for a long
// transcript was most of a frame's work.
func (v *View) clickTranscript(msg tea.MouseMsg) (tea.Cmd, Action) {
	if v.welcoming() {
		return nil, Action{}
	}
	p := v.toolPrefix()
	for i, l := range v.Tr.Found {
		if zone.Get(transcript.LinkZone(p, i)).InBounds(msg) {
			return nil, Action{Kind: OpenLink, Text: l.Ref, Index: i}
		}
	}
	for i, e := range v.c.Snap.Entries {
		if transcript.Opens(e) && zone.Get(p+strconv.Itoa(i)).InBounds(msg) {
			v.Toggle(i)
			return nil, Action{}
		}
	}
	return nil, Action{}
}

// Toggle opens or closes entry i of the conversation.
func (v *View) Toggle(i int) {
	if v.Expanded[v.c.Key] == nil {
		v.Expanded[v.c.Key] = map[int]bool{}
	}
	v.Expanded[v.c.Key][i] = !v.Expanded[v.c.Key][i]
	v.Follow = false
	v.refresh()
}

// click registers a clickable zone for this frame.
func (v *View) click(id, s string, f func() (tea.Cmd, Action)) string {
	v.zones[id] = f
	return zone.Mark(id, s)
}

// ---- view ----

// View draws the conversation in W×H.
func (v *View) View() string {
	if v.W == 0 || v.H == 0 {
		return ""
	}
	v.zones = map[string]func() (tea.Cmd, Action){}
	w := v.W
	prompt := v.promptBox()
	var above []string
	switch v.panel {
	case panelPalette:
		above = append(above, v.paletteView())
	case panelShortcuts:
		above = append(above, v.shortcutsView())
	}
	if v.Flash != "" {
		above = append(above, lipgloss.PlaceHorizontal(w, lipgloss.Right, transcript.StDim.Render(transcript.Truncate(v.Flash, w-4))+"  "))
	}
	bottom := lipgloss.JoinVertical(lipgloss.Left, append(above, prompt)...)
	var top []string
	if v.c.Header != "" {
		top = append(top, transcript.Truncate(" "+v.c.Header, w))
	}
	if v.c.Notice != "" {
		top = append(top, transcript.Truncate(" "+transcript.StAccent.Render("↑ "+v.c.Notice), w))
	}
	rest := max(v.H-lipgloss.Height(bottom)-len(top), 3)

	var body string
	if v.welcoming() {
		body = lipgloss.Place(w, rest, lipgloss.Center, lipgloss.Center, v.welcome(rest))
	} else {
		if v.VP.Height != rest-1 {
			v.VP.Height = rest - 1
			if v.Follow {
				v.VP.GotoBottom()
			}
		}
		body = "\n" + lipgloss.NewStyle().PaddingLeft(2).Render(v.VP.View())
		body = lipgloss.NewStyle().Height(rest).MaxHeight(rest).Render(body)
	}
	out := strings.Split(lipgloss.JoinVertical(lipgloss.Left, append(top, body, bottom)...), "\n")
	for len(out) < v.H {
		out = append(out, "")
	}
	return strings.Join(out[:v.H], "\n")
}

func (v *View) welcome(h int) string {
	wc := v.c.Welcome
	key := func(k string) string { return transcript.StBold.Render(k) }
	bar := lipgloss.NewStyle().Border(lipgloss.NormalBorder(), false, false, false, true).BorderForeground(transcript.Pink).PaddingLeft(1)
	var info []string
	for _, r := range wc.Rows {
		info = append(info, transcript.StDim.Render(fmt.Sprintf("%-11s", r[0]))+transcript.StText.Render(r[1]))
	}
	var lines []string
	for _, l := range wc.Lines {
		lines = append(lines, transcript.StDim.Render(l))
	}
	if len(info) > 0 {
		lines = append(lines, "", strings.Join(info, "\n"))
	}
	text := lipgloss.JoinVertical(lipgloss.Left,
		lipgloss.NewStyle().Foreground(transcript.Pink).Bold(true).Render(wc.Title),
		v.click("cv:w:palette", key("ctrl+o"), func() (tea.Cmd, Action) { v.openPalette(); return nil, Action{} })+transcript.StDim.Render(" for commands · ")+
			v.click("cv:w:keys", key("?"), func() (tea.Cmd, Action) { v.panel = panelShortcuts; return nil, Action{} })+transcript.StDim.Render(" for shortcuts"),
		"",
		bar.Render(lipgloss.JoinVertical(lipgloss.Left, lines...)),
	)
	if wc.Logo == nil {
		return text
	}
	logo := wc.Logo(v.Phase)
	switch {
	case v.W >= lipgloss.Width(logo)+lipgloss.Width(text)+8:
		return lipgloss.JoinHorizontal(lipgloss.Center, logo, "    ", text)
	case h >= lipgloss.Height(logo)+lipgloss.Height(text)+2 && v.W >= lipgloss.Width(logo)+2:
		return lipgloss.JoinVertical(lipgloss.Center, logo, "", text)
	}
	return text
}

// promptBox is the composer (transcript.Composer, the box every chat in the TUI draws): who
// it's for at the top left, where the agent works at the top right, the input, and the hint
// row with harness · model · effort and the send key. A read-only conversation keeps it, locked,
// with its Placeholder as the reason.
func (v *View) promptBox() string {
	c := transcript.Composer{Width: v.W, Border: transcript.StFaint, For: v.c.Left, Where: v.c.Where,
		Input: v.Input.View(), Harness: v.c.Harness, Model: v.c.Model, Effort: v.c.Effort, Attach: v.c.Attach}
	for _, a := range v.attached {
		c.Files = append(c.Files, a.Label())
	}
	if v.c.ReadOnly {
		c.Disabled = v.c.Placeholder
	}
	return c.View()
}

func (v *View) panelBox(color lipgloss.Color, body string) string {
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(color).Padding(0, 1).
		Width(max(v.W-6, 10)).MarginLeft(2).Render(body)
}

func (v *View) shortcutsView() string {
	keys := [][2]string{
		{"enter", "send"}, {"alt+enter / ctrl+j", "new line"},
		{"esc", "interrupt the agent"}, {"ctrl+o", "commands"},
		{"ctrl+e", "open every tool call (or click one)"}, {"pgup / pgdn", "scroll (or the mouse wheel)"},
	}
	if v.c.Attach {
		keys = append(keys, [2]string{"/attach PATH", "attach files to the message (or paste or drop them)"}, [2]string{"/detach [N]", "take them off (ctrl+c with no text: all)"})
	}
	if len(v.Tr.Found) > 0 {
		keys = append(keys, [2]string{"ctrl+g, enter", "pick an agent link, open it (or click its card)"})
	}
	keys = append(keys, v.c.Shortcuts...)
	keys = append(keys, [2]string{"ctrl+c", "clear the prompt, or quit"})
	var lines []string
	for _, k := range keys {
		lines = append(lines, transcript.StBold.Render(fmt.Sprintf("%-20s", k[0]))+transcript.StDim.Render(k[1]))
	}
	return v.panelBox(transcript.Faint, strings.Join(lines, "\n")+"\n"+transcript.StFaint.Render("any key closes"))
}

// ---- the command palette (ctrl+o) ----

func (v *View) openPalette() {
	p := &paletteState{}
	add := func(label, hint string, a Action) { p.items = append(p.items, Item{label, hint, a}) }
	if v.Working() {
		add("Interrupt the agent", "esc", Action{Kind: Interrupt})
	}
	p.items = append(p.items, v.c.Commands...)
	for i := len(v.Tr.Found) - 1; i >= 0 && i >= len(v.Tr.Found)-9; i-- {
		l := v.Tr.Found[i]
		add("Open "+v.linkLabel(l), "link", Action{Kind: OpenLink, Text: l.Ref, Index: i})
	}
	add(map[bool]string{true: "Close every tool call", false: "Open every tool call"}[v.ExpandAll], "ctrl+e", Action{Kind: Command, Text: "expand"})
	add("Shortcuts", "?", Action{Kind: Command, Text: "shortcuts"})
	add("Quit", "ctrl+c", Action{Kind: Quit})
	v.palette, v.panel = p, panelPalette
}

func (p *paletteState) shown() []Item {
	if p.filter == "" {
		return p.items
	}
	var out []Item
	for _, it := range p.items {
		if strings.Contains(strings.ToLower(it.Label), strings.ToLower(p.filter)) {
			out = append(out, it)
		}
	}
	return out
}

// run does a palette item: the view's own, or the host's as an Action.
func (v *View) run(it Item) (tea.Cmd, Action) {
	v.panel = panelNone
	if it.Act.Kind == Command {
		switch it.Act.Text {
		case "expand":
			v.ExpandAll = !v.ExpandAll
			v.refresh()
			return nil, Action{}
		case "shortcuts":
			v.panel = panelShortcuts
			return nil, Action{}
		}
	}
	return nil, it.Act
}

func (v *View) paletteKey(k tea.KeyMsg) (tea.Cmd, Action) {
	p := v.palette
	items := p.shown()
	switch k.String() {
	case "esc", "ctrl+c", "ctrl+o", "ctrl+k":
		v.panel = panelNone
	case "up", "ctrl+p":
		p.cursor = max(p.cursor-1, 0)
	case "down", "ctrl+n", "tab":
		p.cursor = min(p.cursor+1, max(len(items)-1, 0))
	case "backspace":
		if p.filter != "" {
			p.filter, p.cursor = p.filter[:len(p.filter)-1], 0
		}
	case "enter":
		if len(items) > 0 {
			return v.run(items[min(p.cursor, len(items)-1)])
		}
	default:
		if k.Type == tea.KeyRunes || k.Type == tea.KeySpace {
			p.filter += string(k.Runes)
			p.cursor = 0
		}
	}
	return nil, Action{}
}

func (v *View) paletteView() string {
	p := v.palette
	items := p.shown()
	rows := min(10, max(v.H/2-4, 4))
	start := max(0, p.cursor-rows+1)
	var lines []string
	width := max(v.W-12, 10)
	for i := start; i < len(items) && i < start+rows; i++ {
		it := items[i]
		mark, st := "  ", transcript.StText
		if i == p.cursor {
			mark, st = transcript.StAccent.Render("▸ "), transcript.StBold
		}
		label := st.Render(it.Label)
		gap := width - lipgloss.Width(label) - lipgloss.Width(it.Hint) - 2
		lines = append(lines, v.click(fmt.Sprintf("cv:pal:%d", i), mark+label+strings.Repeat(" ", max(gap, 1))+transcript.StFaint.Render(it.Hint),
			func() (tea.Cmd, Action) { return v.run(it) }))
	}
	if len(items) == 0 {
		lines = append(lines, transcript.StDim.Render("  nothing matches"))
	}
	foot := transcript.StFaint.Render("↑↓ choose · enter run · type to search") + "  " + p.filter + transcript.StAccent.Render("▏")
	return v.panelBox(transcript.Faint, strings.Join(lines, "\n")+"\n"+transcript.StFaint.Render(strings.Repeat("─", width))+"\n"+foot)
}
