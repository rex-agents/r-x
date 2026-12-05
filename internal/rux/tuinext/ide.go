package tuinext

// The IDE panes' host side: termui.IDE on dataAdapter (a thread's files, open buffers, shells),
// fetched in goroutines that report back through a channel the model waits on, and a key hook
// that gives a focused Terminal (or a CodeEditor that's editing) every key before the model's
// own bindings. Shells are drawn by a VT emulator (vt10x) fed from the authority's websocket.

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/hinshun/vt10x"

	"github.com/rex-agents/r-x/internal/rux/authtui"
	"github.com/rex-agents/r-x/internal/rux/termui"
)

// ideAPI is what the IDE panes need of the authority (authtui.Client has it; a fake may not).
type ideAPI interface {
	IDEFiles(thread string) (authtui.IDEFiles, error)
	IDEFile(thread, path string) (authtui.IDEFile, error)
	IDESaveFile(thread, path, content string) error
	DialTerm(target string) (*authtui.TermConn, error)
}

// ideState is one model's IDE data. Its maps are only touched on the model's goroutine
// (renders, keys and the messages the fetches post); the shells lock themselves.
type ideState struct {
	ch        chan tea.Msg
	files     map[string]*termui.FileTree
	bufs      map[string]*termui.FileBuf
	crlf      map[*termui.FileBuf]bool
	loading   map[string]bool
	terms     map[string]*ideTerm
	redrawing atomic.Bool
}

var (
	ideMu     sync.Mutex
	ideStates = map[*Model]*ideState{}
)

func ideOf(m *Model) *ideState {
	ideMu.Lock()
	defer ideMu.Unlock()
	s := ideStates[m]
	if s == nil {
		s = &ideState{ch: make(chan tea.Msg, 64), files: map[string]*termui.FileTree{}, bufs: map[string]*termui.FileBuf{},
			crlf: map[*termui.FileBuf]bool{}, loading: map[string]bool{}, terms: map[string]*ideTerm{}}
		ideStates[m] = s
	}
	return s
}

type (
	ideFilesMsg struct {
		thread string
		tree   *termui.FileTree
	}
	ideFileMsg struct {
		key  string
		buf  *termui.FileBuf
		crlf bool
	}
	ideSavedMsg struct {
		buf     *termui.FileBuf
		version int
		err     error
	}
	ideRedrawMsg struct{}
)

func (s *ideState) wait() tea.Cmd { return func() tea.Msg { return <-s.ch } }

// redraw asks for a frame; one is pending at most.
func (s *ideState) redraw() {
	if s.redrawing.CompareAndSwap(false, true) {
		select {
		case s.ch <- ideRedrawMsg{}:
		default:
			s.redrawing.Store(false)
		}
	}
}

func init() {
	initHooks = append(initHooks, func(m *Model) tea.Cmd { return ideOf(m).wait() })
	updateHooks = append(updateHooks, ideUpdate)
}

func ideUpdate(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case ideFilesMsg:
		s := ideOf(m)
		delete(s.loading, "files\x00"+msg.thread)
		s.files[msg.thread] = msg.tree
		return true, s.wait()
	case ideFileMsg:
		s := ideOf(m)
		delete(s.loading, msg.key)
		s.bufs[msg.key] = msg.buf
		s.crlf[msg.buf] = msg.crlf
		return true, s.wait()
	case ideSavedMsg:
		b := msg.buf
		if msg.err != nil {
			b.Status = "save failed: " + firstLine(msg.err.Error())
		} else {
			b.Status = "saved"
			if b.Version == msg.version {
				b.Dirty = false
			}
		}
		return true, ideOf(m).wait()
	case ideRedrawMsg:
		s := ideOf(m)
		s.redrawing.Store(false)
		return true, s.wait()
	case tea.KeyMsg:
		return ideKey(m, msg)
	}
	return false, nil
}

// ideKey gives keys to a focused Terminal or an editing CodeEditor.
func ideKey(m *Model, k tea.KeyMsg) (bool, tea.Cmd) {
	if m.panel && m.input.Focused() {
		return false, nil
	}
	if target := m.ctx.FocusedTerm(); target != "" {
		if k.String() == "ctrl+]" {
			m.ctx.MoveFocus(1)
			return true, m.syncFocus()
		}
		s := ideOf(m)
		t := s.terms[target]
		if t == nil {
			return true, nil
		}
		if t.ended() {
			if k.Type == tea.KeyEnter { // reconnect
				t.close()
				delete(s.terms, target)
			}
			return true, nil
		}
		t.send(keyBytes(k, t.appCursor()))
		return true, nil
	}
	if !m.ctx.Captures() || k.String() == "ctrl+c" {
		return false, nil
	}
	if k.Paste || (k.Type == tea.KeyRunes && len(k.Runes) > 1) {
		for _, r := range k.Runes {
			s := string(r)
			switch r {
			case '\n':
				s = "enter"
			case '\r':
				continue
			}
			m.ctx.Key(s)
		}
		return true, nil
	}
	m.ctx.Key(k.String())
	return true, nil
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

// ---- termui.IDE ----

func (d dataAdapter) ideAPI() (ideAPI, bool) {
	a, ok := d.m.api.(ideAPI)
	return a, ok
}

const noIDE = "this connection has no IDE endpoints"

func (d dataAdapter) IDEFiles(thread string, reload bool) *termui.FileTree {
	s := ideOf(d.m)
	api, ok := d.ideAPI()
	if !ok {
		return &termui.FileTree{Err: noIDE}
	}
	if reload {
		delete(s.files, thread)
	}
	if t := s.files[thread]; t != nil {
		return t
	}
	key := "files\x00" + thread
	if !s.loading[key] {
		s.loading[key] = true
		go func() {
			fs, err := api.IDEFiles(thread)
			t := &termui.FileTree{Root: fs.Root, Paths: fs.Paths, Truncated: fs.Truncated}
			if err != nil {
				t.Err = firstLine(err.Error())
			}
			s.ch <- ideFilesMsg{thread: thread, tree: t}
		}()
	}
	return nil
}

func (d dataAdapter) IDEFile(thread, path string, reload bool) *termui.FileBuf {
	s := ideOf(d.m)
	api, ok := d.ideAPI()
	if !ok {
		return &termui.FileBuf{Path: path, Err: noIDE}
	}
	key := thread + "\x00" + path
	if b := s.bufs[key]; b != nil {
		if !reload || b.Dirty {
			return b
		}
		delete(s.bufs, key)
		delete(s.crlf, b)
	}
	if !s.loading[key] {
		s.loading[key] = true
		go func() {
			f, err := api.IDEFile(thread, path)
			b, crlf := fileBuf(path, f, err)
			s.ch <- ideFileMsg{key: key, buf: b, crlf: crlf}
		}()
	}
	return nil
}

// fileBuf is a fetched file as a buffer: its lines, without the \r of a CRLF file.
func fileBuf(path string, f authtui.IDEFile, err error) (*termui.FileBuf, bool) {
	b := &termui.FileBuf{Path: path, Binary: f.Binary, TooLarge: f.TooLarge}
	if err != nil {
		b.Err = firstLine(err.Error())
		return b, false
	}
	b.Lines = strings.Split(f.Content, "\n")
	crlf := strings.Contains(f.Content, "\r\n")
	if crlf {
		for i, l := range b.Lines {
			b.Lines[i] = strings.TrimSuffix(l, "\r")
		}
	}
	return b, crlf
}

func (d dataAdapter) IDESave(thread string, b *termui.FileBuf) {
	s := ideOf(d.m)
	api, ok := d.ideAPI()
	if !ok {
		b.Status = noIDE
		return
	}
	sep := "\n"
	if s.crlf[b] {
		sep = "\r\n"
	}
	content, path, ver := strings.Join(b.Lines, sep), b.Path, b.Version
	b.Status = "saving…"
	go func() {
		err := api.IDESaveFile(thread, path, content)
		s.ch <- ideSavedMsg{buf: b, version: ver, err: err}
	}()
}

func (d dataAdapter) IDETerm(target string, w, h int, focused bool) (string, []string) {
	s := ideOf(d.m)
	api, ok := d.ideAPI()
	if !ok {
		return target, []string{noIDE}
	}
	t := s.terms[target]
	if t == nil {
		t = newIDETerm(target, w, h, s.redraw)
		s.terms[target] = t
		go t.run(api)
	}
	t.resize(w, h)
	return t.draw(focused)
}

// ---- the shells ----

type ideTerm struct {
	target string
	vt     vt10x.Terminal
	notify func()

	mu         sync.Mutex
	conn       *authtui.TermConn
	label      string
	status     string // shown under the screen: connecting, exited, an error
	done       bool
	cols, rows int
	partial    []byte // an incomplete UTF-8 sequence from the last read
}

func newIDETerm(target string, w, h int, notify func()) *ideTerm {
	t := &ideTerm{target: target, notify: notify, status: "connecting…", cols: max(w, 2), rows: max(h, 1)}
	t.vt = vt10x.New(vt10x.WithSize(t.cols, t.rows), vt10x.WithWriter(termReply{t}))
	return t
}

// termReply sends the emulator's answers (cursor position reports and the like) to the shell.
type termReply struct{ t *ideTerm }

func (r termReply) Write(b []byte) (int, error) {
	go r.t.send(append([]byte(nil), b...)) // the emulator holds its lock while it writes
	return len(b), nil
}

func (t *ideTerm) run(api ideAPI) {
	conn, err := api.DialTerm(t.target)
	t.mu.Lock()
	if err != nil {
		t.status, t.done = "couldn't connect: "+firstLine(err.Error()), true
		t.mu.Unlock()
		t.notify()
		return
	}
	t.conn, t.status = conn, ""
	cols, rows := t.cols, t.rows
	t.mu.Unlock()
	conn.Resize(cols, rows)
	t.notify()
	for {
		out, ev, err := conn.Read()
		if err != nil {
			t.mu.Lock()
			if !t.done {
				t.status, t.done = "disconnected · enter reconnects", true
			}
			t.mu.Unlock()
			t.notify()
			return
		}
		if ev != nil {
			t.mu.Lock()
			switch ev.Type {
			case "hello":
				t.label = ev.Label
			case "exit":
				t.status, t.done = fmt.Sprintf("exited (%d) · enter reconnects", ev.Code), true
			case "error":
				t.status = ev.Text
			}
			t.mu.Unlock()
			t.notify()
			continue
		}
		t.feed(out)
		t.notify()
	}
}

// feed writes shell output to the emulator, keeping a split UTF-8 sequence for the next read.
func (t *ideTerm) feed(out []byte) {
	t.mu.Lock()
	buf := append(t.partial, out...)
	t.partial = nil
	// vt10x stops before an incomplete rune at the end; keep it for the next read.
	cut := len(buf)
	for i := len(buf) - 1; i >= 0 && i >= len(buf)-utf8.UTFMax; i-- {
		if utf8.RuneStart(buf[i]) {
			if !utf8.FullRune(buf[i:]) {
				cut = i
			}
			break
		}
	}
	t.partial = append([]byte(nil), buf[cut:]...)
	t.mu.Unlock()
	t.vt.Write(buf[:cut])
}

func (t *ideTerm) send(b []byte) {
	t.mu.Lock()
	c := t.conn
	t.mu.Unlock()
	if c != nil && len(b) > 0 {
		c.Write(b)
	}
}

func (t *ideTerm) ended() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.done
}

func (t *ideTerm) close() {
	t.mu.Lock()
	c := t.conn
	t.done = true
	t.mu.Unlock()
	if c != nil {
		go c.Close()
	}
}

func (t *ideTerm) appCursor() bool { return t.vt.Mode()&vt10x.ModeAppCursor != 0 }

// resize sizes the emulator and the pty to w×h when that changed.
func (t *ideTerm) resize(w, h int) {
	w, h = max(w, 2), max(h, 1)
	t.mu.Lock()
	if w == t.cols && h == t.rows {
		t.mu.Unlock()
		return
	}
	t.cols, t.rows = w, h
	c := t.conn
	t.mu.Unlock()
	t.vt.Resize(w, h)
	if c != nil {
		go c.Resize(w, h)
	}
}

// vt10x's glyph attributes (its own constants aren't exported).
const (
	attrReverse   = 1 << 0
	attrUnderline = 1 << 1
	attrBold      = 1 << 2
	attrItalic    = 1 << 4
)

func vtColor(c vt10x.Color) (lipgloss.TerminalColor, bool) {
	switch {
	case c >= vt10x.DefaultFG:
		return nil, false
	case c < 256:
		return lipgloss.Color(fmt.Sprint(int(c))), true
	}
	return lipgloss.Color(fmt.Sprintf("#%06x", uint32(c))), true
}

func glyphStyle(g vt10x.Glyph) lipgloss.Style {
	st := lipgloss.NewStyle()
	if c, ok := vtColor(g.FG); ok {
		st = st.Foreground(c)
	}
	if c, ok := vtColor(g.BG); ok {
		st = st.Background(c)
	}
	return st.Reverse(g.Mode&attrReverse != 0).Underline(g.Mode&attrUnderline != 0).Bold(g.Mode&attrBold != 0).Italic(g.Mode&attrItalic != 0)
}

// draw is the screen as lines, with the cursor when focused and the status on the last line.
func (t *ideTerm) draw(focused bool) (string, []string) {
	t.mu.Lock()
	label, status := cmpOr(t.label, t.target), t.status
	t.mu.Unlock()
	t.vt.Lock()
	cols, rows := t.vt.Size()
	cur := t.vt.Cursor()
	showCur := focused && t.vt.CursorVisible() && status == ""
	lines := make([]string, rows)
	for y := 0; y < rows; y++ {
		var sb strings.Builder
		var run strings.Builder
		var runG vt10x.Glyph
		flush := func() {
			if run.Len() > 0 {
				if runG.FG >= vt10x.DefaultFG && runG.BG >= vt10x.DefaultFG && runG.Mode&(attrReverse|attrUnderline|attrBold|attrItalic) == 0 {
					sb.WriteString(run.String())
				} else {
					sb.WriteString(glyphStyle(runG).Render(run.String()))
				}
				run.Reset()
			}
		}
		for x := 0; x < cols; x++ {
			g := t.vt.Cell(x, y)
			r := g.Char
			if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
				r = ' '
			}
			if showCur && x == cur.X && y == cur.Y {
				flush()
				g.Mode ^= attrReverse
				sb.WriteString(glyphStyle(g).Render(string(r)))
				continue
			}
			if run.Len() > 0 && (g.FG != runG.FG || g.BG != runG.BG || g.Mode != runG.Mode) {
				flush()
			}
			if run.Len() == 0 {
				runG = g
			}
			run.WriteRune(r)
		}
		flush()
		lines[y] = strings.TrimRight(sb.String(), " ")
	}
	t.vt.Unlock()
	if status != "" && rows > 0 {
		lines[rows-1] = lipgloss.NewStyle().Faint(true).Render("[" + status + "]")
	}
	return label, lines
}

// keyBytes is what a key sends to a shell. appCursor is the terminal's application cursor
// mode (arrows as ESC O x).
func keyBytes(k tea.KeyMsg, appCursor bool) []byte {
	var out []byte
	if k.Alt {
		out = append(out, 0x1b)
	}
	if k.Type == tea.KeyRunes {
		return append(out, string(k.Runes)...)
	}
	if k.Type >= 0 && (k.Type < 0x20 || k.Type == 0x7f) { // the control keys are their codes
		return append(out, byte(k.Type))
	}
	csi := func(s string) []byte { return append(out, "\x1b["+s...) }
	arrow := func(c string) []byte {
		if appCursor {
			return append(out, "\x1bO"+c...)
		}
		return csi(c)
	}
	switch k.Type {
	case tea.KeySpace:
		return append(out, ' ')
	case tea.KeyUp:
		return arrow("A")
	case tea.KeyDown:
		return arrow("B")
	case tea.KeyRight:
		return arrow("C")
	case tea.KeyLeft:
		return arrow("D")
	case tea.KeyHome:
		return arrow("H")
	case tea.KeyEnd:
		return arrow("F")
	case tea.KeyShiftTab:
		return csi("Z")
	case tea.KeyPgUp:
		return csi("5~")
	case tea.KeyPgDown:
		return csi("6~")
	case tea.KeyDelete:
		return csi("3~")
	case tea.KeyInsert:
		return csi("2~")
	case tea.KeyCtrlUp:
		return csi("1;5A")
	case tea.KeyCtrlDown:
		return csi("1;5B")
	case tea.KeyCtrlRight:
		return csi("1;5C")
	case tea.KeyCtrlLeft:
		return csi("1;5D")
	case tea.KeyShiftUp:
		return csi("1;2A")
	case tea.KeyShiftDown:
		return csi("1;2B")
	case tea.KeyShiftRight:
		return csi("1;2C")
	case tea.KeyShiftLeft:
		return csi("1;2D")
	case tea.KeyF1:
		return append(out, "\x1bOP"...)
	case tea.KeyF2:
		return append(out, "\x1bOQ"...)
	case tea.KeyF3:
		return append(out, "\x1bOR"...)
	case tea.KeyF4:
		return append(out, "\x1bOS"...)
	case tea.KeyF5:
		return csi("15~")
	case tea.KeyF6:
		return csi("17~")
	case tea.KeyF7:
		return csi("18~")
	case tea.KeyF8:
		return csi("19~")
	case tea.KeyF9:
		return csi("20~")
	case tea.KeyF10:
		return csi("21~")
	case tea.KeyF11:
		return csi("23~")
	case tea.KeyF12:
		return csi("24~")
	}
	return nil
}
