package termui

// The IDE blocks: FileExplorer (a thread's workspace as a tree), CodeEditor (a file with syntax
// highlighting and line numbers, editable) and Terminal (a shell on the host or in a thread's
// guest, drawn by the host's VT emulator). The host provides the files and the shells through
// IDE; without it the blocks say they have no connection.
//
// FileExplorer and CodeEditor talk through state: enter on a file sets /ide/file and /ide/thread,
// and a CodeEditor with no path prop shows that file.
//
// Keys: FileExplorer: up/down move, enter opens a file or folds a folder, r reloads.
// CodeEditor: up/down/pgup/pgdown/home/end scroll, left/right pan, i edits, r reloads; while
// editing (Captures) every key goes to it: arrows move, typing inserts, enter splits the line,
// backspace/delete join, ctrl+s saves, esc stops editing. Terminal: every key goes to the shell
// (the host converts keys to bytes) except ctrl+], which leaves the terminal.

import (
	"fmt"
	"hash/fnv"
	"path"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// FileTree is a thread's workspace files.
type FileTree struct {
	Root      string
	Paths     []string // relative to Root, files only
	Truncated bool
	Err       string
}

// FileBuf is an open file. The host keeps it (so unsaved edits survive switching files); the
// CodeEditor edits Lines in place and bumps Version, and sets Dirty.
type FileBuf struct {
	Path             string
	Lines            []string
	Binary, TooLarge bool
	Err              string // loading failed
	Dirty            bool
	Version          int
	Status           string // the last save: "saving…", "saved", or why it failed
}

// IDE is the files and shells the IDE blocks show. A Data that implements it gets them. The
// file methods return nil while a fetch is under way (the host redraws when it lands).
type IDE interface {
	IDEFiles(thread string, reload bool) *FileTree
	IDEFile(thread, path string, reload bool) *FileBuf
	// IDESave writes b (a buffer IDEFile returned) and sets its Status and Dirty.
	IDESave(thread string, b *FileBuf)
	// IDETerm draws the shell for target ("host" or "thread:ID") in w×h, connecting on the
	// first call and resizing the pty to w×h; label names where it runs.
	IDETerm(target string, w, h int, focused bool) (label string, lines []string)
}

func init() {
	register("FileExplorer", block{render: renderFiles, fill: true, focus: true, key: keyFiles})
	register("CodeEditor", block{render: renderEditor, fill: true, focus: true, key: keyEditor})
	register("Terminal", block{render: renderTerminal, fill: true, focus: true, typing: true})
	register("RunLog", block{render: renderRunLog})
}

func (c *Ctx) ide() IDE {
	in, _ := c.Data.(IDE)
	return in
}

func (c *Ctx) noIDE() []string { return []string{c.muted("(no connection to the authority)")} }

// ---- FileExplorer ----

func (c *Ctx) filesThread(n *node) string {
	return cmpOr(str(n.p, "thread"), c.State.Str("/selection/thread"))
}

type fileRow struct {
	path  string // the file's or folder's path
	name  string
	depth int
	dir   bool
}

// fileRows is the tree of paths as rows, folders first, descending only into open folders.
func fileRows(paths []string, open func(dir string) bool) []fileRow {
	type dirNode struct {
		dirs  map[string]*dirNode
		files []string
	}
	root := &dirNode{dirs: map[string]*dirNode{}}
	for _, p := range paths {
		parts := strings.Split(p, "/")
		d := root
		for _, seg := range parts[:len(parts)-1] {
			nd := d.dirs[seg]
			if nd == nil {
				nd = &dirNode{dirs: map[string]*dirNode{}}
				d.dirs[seg] = nd
			}
			d = nd
		}
		d.files = append(d.files, parts[len(parts)-1])
	}
	var out []fileRow
	var walk func(d *dirNode, prefix string, depth int)
	walk = func(d *dirNode, prefix string, depth int) {
		for _, name := range sortedKeys(d.dirs) {
			p := prefix + name
			out = append(out, fileRow{path: p, name: name, depth: depth, dir: true})
			if open(p) {
				walk(d.dirs[name], p+"/", depth+1)
			}
		}
		sort.Strings(d.files)
		for _, f := range d.files {
			out = append(out, fileRow{path: prefix + f, name: f, depth: depth})
		}
	}
	walk(root, "", 0)
	return out
}

func (c *Ctx) dirOpen(n *node, dir string) bool { return c.Local[n.id+"#open:"+dir] == 1 }

func (c *Ctx) visibleFiles(n *node, t *FileTree) []fileRow {
	// A search slot filters by /nav/query (the field there binds it), every folder open.
	if q := strings.ToLower(strings.TrimSpace(c.State.Str("/nav/query"))); q != "" && n.hasSlot("search") {
		var paths []string
		for _, p := range t.Paths {
			if strings.Contains(strings.ToLower(p), q) {
				paths = append(paths, p)
			}
		}
		return fileRows(paths, func(string) bool { return true })
	}
	return fileRows(t.Paths, func(d string) bool { return c.dirOpen(n, d) })
}

// fileItem is a file row's $item, a TreeList row's shape (blocks_navslots.go treeItem).
func (c *Ctx) fileItem(n *node, r fileRow, selected bool) map[string]any {
	id := r.path
	if r.dir {
		id += "/"
	}
	open := c.State.Str("/ide/file") == r.path && c.State.Str("/ide/thread") == c.filesThread(n)
	return treeItem(treeLine{id: id, label: r.name, depth: r.depth, folder: r.dir, open: r.dir && c.dirOpen(n, r.path), active: !r.dir && open}, selected || (!r.dir && open))
}

func renderFiles(c *Ctx, n *node, w, h int) []string {
	ide := c.ide()
	if ide == nil {
		return c.noIDE()
	}
	th := c.filesThread(n)
	if th == "" {
		return []string{c.muted("Select a thread to browse its files.")}
	}
	t := ide.IDEFiles(th, false)
	if t == nil {
		return c.waiting("files")
	}
	if t.Err != "" {
		return wrap(c.fg(c.Theme.Danger).Render("Files: "+t.Err), w)
	}
	heads := []string{c.muted(ansi.Truncate(cmpOr(path.Base(t.Root), "files"), w, "…"))}
	if l, ok := c.slot(n, "header", w, 2); ok {
		heads = l
	} else {
		if s, ok := c.slotLine(n, "title", w); ok {
			heads[0] = s
		}
		if a, ok := c.slotLine(n, "actions", w/2); ok {
			heads[0] = spread(ansi.Truncate(heads[0], max(w-ansi.StringWidth(a)-1, 1), "…"), a, w)
		}
	}
	if s, ok := c.slotLine(n, "search", w); ok {
		heads = append(heads, s)
	}
	head := heads[0]
	rows := c.visibleFiles(n, t)
	foot := len(n.el.Slots["footer"])
	if len(rows) == 0 {
		if l, ok := c.slot(n, "empty", w, max(h-len(heads), 1)); ok {
			return append(heads, l...)
		}
		return append(heads, c.muted("(no files)"))
	}
	focused := c.Focus == n.id
	cur := min(c.Local[n.id], len(rows)-1)
	bodyH := max(h-len(heads)-foot, 1)
	if t.Truncated {
		bodyH = max(bodyH-1, 1)
	}
	top := scrollTop(c.Local[n.id+"#top"], cur, bodyH, len(rows))
	c.Local[n.id+"#top"] = top
	open := c.State.Str("/ide/file")
	out := append([]string{head}, heads[1:]...)
	for i := top; i < len(rows) && i < top+bodyH; i++ {
		r := rows[i]
		icon := "  "
		if r.dir {
			icon = "▸ "
			if c.dirOpen(n, r.path) {
				icon = "▾ "
			}
		}
		name := cleanText(r.name)
		st := lipgloss.NewStyle()
		if r.dir {
			name += "/"
			st = st.Foreground(c.Theme.Info)
		}
		if !r.dir && r.path == open && c.State.Str("/ide/thread") == th {
			st = st.Bold(true)
		}
		mark := " "
		if focused && i == cur {
			mark, st = c.accent("▸"), st.Bold(true).Foreground(c.Theme.Accent)
		}
		line := mark + strings.Repeat("  ", r.depth) + c.muted(icon) + st.Render(name)
		if l, ok := c.template(n, "item", c.fileItem(n, r, false), i, max(w-1-2*r.depth, 1), 1); ok {
			line = mark + strings.Repeat("  ", r.depth) + first(l)
			if focused && i == cur {
				line = mark + c.selLine(strings.Repeat("  ", r.depth)+first(l), w-1)
			}
		}
		out = append(out, ansi.Truncate(line, w, "…"))
	}
	if t.Truncated {
		out = append(out, c.muted("(list truncated)"))
	}
	if foot > 0 {
		for len(out) < h-foot {
			out = append(out, "")
		}
		f, _ := c.slot(n, "footer", w, foot)
		out = append(out, f...)
	}
	return out
}

// scrollTop keeps the cursor inside a window of h rows over n.
func scrollTop(top, cur, h, n int) int {
	if cur < top {
		top = cur
	}
	if cur >= top+h {
		top = cur - h + 1
	}
	return max(min(top, n-h), 0)
}

func keyFiles(c *Ctx, n *node, k string) (used bool, acts []Action) {
	ide := c.ide()
	th := c.filesThread(n)
	if ide == nil || th == "" {
		return false, nil
	}
	if k == "r" {
		ide.IDEFiles(th, true)
		return true, nil
	}
	t := ide.IDEFiles(th, false)
	if t == nil || t.Err != "" {
		return false, nil
	}
	rows := c.visibleFiles(n, t)
	if len(rows) == 0 {
		return false, nil
	}
	prev := min(c.Local[n.id], len(rows)-1)
	if k == "m" || k == "shift+f10" {
		return c.itemKey(n, k, c.fileItem(n, rows[prev], false))
	}
	cur, done, enter := listKey(c.Local[n.id], len(rows), k)
	r := rows[cur]
	// The cursor is the terminal's pointer: the row it lands on gets itemHoverStart.
	defer func() {
		if now := min(c.Local[n.id], len(rows)-1); now != prev && now >= 0 {
			acts = append(acts, c.itemMoved(n, c.fileItem(n, rows[prev], false), c.fileItem(n, rows[now], false))...)
		}
	}()
	var ev []Action
	if enter {
		_, ev = c.itemKey(n, "enter", c.fileItem(n, r, false))
	}
	switch {
	case k == "right" || k == "l":
		if r.dir {
			c.Local[n.id+"#open:"+r.path] = 1
		}
		return true, nil
	case k == "left" || k == "h":
		if r.dir && c.dirOpen(n, r.path) {
			delete(c.Local, n.id+"#open:"+r.path)
		} else if i := strings.LastIndex(r.path, "/"); i > 0 { // to the parent folder
			for j, pr := range rows {
				if pr.dir && pr.path == r.path[:i] {
					c.Local[n.id] = j
				}
			}
		}
		return true, nil
	}
	c.Local[n.id] = cur
	if !enter {
		return done, nil
	}
	if r.dir {
		if c.dirOpen(n, r.path) {
			delete(c.Local, n.id+"#open:"+r.path)
		} else {
			c.Local[n.id+"#open:"+r.path] = 1
		}
		return true, ev
	}
	return true, append(append([]Action{
		{Name: "setState", Params: map[string]any{"path": "/ide/thread", "value": th}},
		{Name: "setState", Params: map[string]any{"path": "/ide/file", "value": r.path}},
	}, ev...), c.itemEvent(n, "select", c.fileItem(n, r, true))...)
}

// ---- CodeEditor ----

// editorFile is the thread and path a CodeEditor shows: its props, else the file the explorer
// opened.
func (c *Ctx) editorFile(n *node) (thread, file string) {
	if p := str(n.p, "path"); p != "" {
		return cmpOr(str(n.p, "thread"), c.State.Str("/selection/thread")), p
	}
	return cmpOr(str(n.p, "thread"), c.State.Str("/ide/thread"), c.State.Str("/selection/thread")), c.State.Str("/ide/file")
}

func (c *Ctx) editorBuf(n *node) (string, *FileBuf) {
	ide := c.ide()
	th, p := c.editorFile(n)
	if ide == nil || th == "" || p == "" {
		return th, nil
	}
	return th, ide.IDEFile(th, p, false)
}

func (c *Ctx) editing(n *node) bool { return c.Local[n.id+"#edit"] == 1 }

// Captures reports whether the focused element takes every key, tab and esc included: a
// CodeEditor while editing, a Terminal always. The host sends it keys before its own bindings.
func (c *Ctx) Captures() bool {
	n := c.nodes[c.Focus]
	if n == nil {
		return false
	}
	switch n.el.Type {
	case "Terminal":
		return true
	case "CodeEditor", "Document": // a Document edits with the CodeEditor's editor (blocks_doc.go)
		return c.editing(n)
	}
	return false
}

// FocusedTerm is the shell the focused Terminal shows ("host", "thread:ID"), or "".
func (c *Ctx) FocusedTerm() string {
	n := c.nodes[c.Focus]
	if n == nil || n.el.Type != "Terminal" {
		return ""
	}
	return c.termTarget(n)
}

// gutterW is the width of the line numbers for n lines.
func gutterW(n int) int { return max(len(fmt.Sprint(n)), 3) + 1 }

func renderEditor(c *Ctx, n *node, w, h int) (lines []string) {
	if c.ide() == nil {
		return c.noIDE()
	}
	th, p := c.editorFile(n)
	if th == "" || p == "" {
		if l, ok := c.slot(n, "empty", w, h); ok {
			return l
		}
	}
	switch {
	case th == "":
		return []string{c.muted("Select a thread, then open a file in its files.")}
	case p == "":
		return []string{c.muted("Open a file in the files to see it here.")}
	}
	_, b := c.editorBuf(n)
	if b == nil {
		return c.waiting(p)
	}
	edit := c.editing(n)
	focused := c.Focus == n.id
	// The header (TUIKit 05): the file, its size and kind, then who's in it or what the keys do.
	name := c.bold(cleanText(path.Base(p)))
	if b.Dirty {
		name += c.fg(c.Theme.Warning).Render(" ●")
	}
	meta := fmt.Sprintf("%d lines", len(b.Lines))
	if ext := strings.TrimPrefix(path.Ext(p), "."); ext != "" {
		meta += " · " + ext
	}
	name += c.muted(" · " + meta)
	agent, marked := c.presence(n)
	var hint string
	switch {
	case edit:
		hint = c.accent("EDIT") + c.muted(" ctrl+s save · esc done")
	case focused && b.Err == "" && !b.Binary && !b.TooLarge:
		hint = c.muted("i edit · r reload")
	}
	if agent != "" && !edit {
		hint = strings.TrimSpace(c.fg(c.Theme.Agent).Render("● "+agent) + "  " + hint)
	}
	if b.Status != "" {
		col := c.Theme.Muted
		if b.Status != "saved" && b.Status != "saving…" {
			col = c.Theme.Danger
		}
		hint = c.fg(col).Render(b.Status) + "  " + hint
	}
	out := []string{spread(name, hint, w)}
	// The toolbar slot replaces the header line; a footer slot takes the last line.
	if l, ok := c.slotLine(n, "toolbar", w); ok {
		out[0] = l
	}
	foot, _ := c.slot(n, "footer", w, 1)
	defer func() {
		if len(foot) > 0 {
			for len(lines) < h-1 {
				lines = append(lines, "")
			}
			lines = append(lines[:min(len(lines), h-1)], foot...)
		}
	}()
	switch {
	case b.Err != "":
		return append(out, wrap(c.fg(c.Theme.Danger).Render(b.Err), w)...)
	case b.Binary:
		return append(out, c.muted("(a binary file)"))
	case b.TooLarge:
		return append(out, c.muted("(too large to show here)"))
	}
	if len(b.Lines) == 0 {
		b.Lines = []string{""}
	}
	bodyH := max(h-1-len(foot), 1)
	gw := gutterW(len(b.Lines))
	tw := max(w-gw, 1)
	row, col := c.cursor(n, b)
	top := c.Local[n.id+"#top"]
	if edit {
		top = scrollTop(top, row, bodyH, len(b.Lines))
	}
	top = max(min(top, len(b.Lines)-bodyH), 0)
	c.Local[n.id+"#top"] = top
	left := c.Local[n.id+"#left"]
	if edit {
		dc := displayCol(b.Lines[row], col)
		if dc < left {
			left = dc
		}
		if dc >= left+tw {
			left = dc - tw + 1
		}
		c.Local[n.id+"#left"] = left
	}
	hl := highlight(b, p, c.Theme.Syntax)
	gut := c.fg(c.Theme.Muted)
	mark := c.fg(c.Theme.Agent).Render("+")
	for i := top; i < len(b.Lines) && i < top+bodyH; i++ {
		num := fmt.Sprintf("%*d", gw-1, i+1)
		if edit && i == row {
			num = c.accent(num)
		} else {
			num = gut.Render(num)
		}
		cur := -1
		if edit && i == row {
			cur = displayCol(b.Lines[i], col)
		}
		var segs []seg
		if i < len(hl) {
			segs = hl[i]
		} else {
			segs = []seg{{text: b.Lines[i]}}
		}
		sep := " "
		if marked[i+1] {
			sep = mark
		}
		out = append(out, num+sep+drawSegs(segs, left, tw, cur))
	}
	return out
}

// presence is the agent a CodeEditor's presence prop puts in the file ("splitview editing") and
// the lines it marks (1-based: its changed lines and its caret's). The web also shows a working
// thread's edits live; the terminal draws what the composer gives.
func (c *Ctx) presence(n *node) (string, map[int]bool) {
	pr, _ := n.p["presence"].(map[string]any)
	if pr == nil {
		return "", nil
	}
	marked := map[int]bool{}
	lines, _ := pr["lines"].([]any)
	for _, l := range lines {
		if f, ok := l.(float64); ok {
			marked[int(f)] = true
		}
	}
	if cur, _ := pr["cursor"].(map[string]any); cur != nil {
		if f, ok := cur["line"].(float64); ok {
			marked[int(f)] = true
		}
	}
	return cmpOr(str(pr, "agent"), "an agent") + " " + cmpOr(str(pr, "state"), "editing"), marked
}

// cursor is the editor's cursor, kept inside the buffer.
func (c *Ctx) cursor(n *node, b *FileBuf) (row, col int) {
	row = max(min(c.Local[n.id+"#row"], len(b.Lines)-1), 0)
	col = max(min(c.Local[n.id+"#col"], utf8.RuneCountInString(b.Lines[row])), 0)
	return row, col
}

func (c *Ctx) setCursor(n *node, row, col int) {
	c.Local[n.id+"#row"], c.Local[n.id+"#col"] = row, col
}

func keyEditor(c *Ctx, n *node, k string) (bool, []Action) {
	ide := c.ide()
	th, b := c.editorBuf(n)
	if b == nil {
		return false, nil
	}
	if c.editing(n) {
		return editKey(c, n, ide, th, b, k), nil
	}
	if b.Err != "" || b.Binary || b.TooLarge {
		if k == "r" {
			ide.IDEFile(th, b.Path, true)
			return true, nil
		}
		return false, nil
	}
	bodyH := 10
	top := c.Local[n.id+"#top"]
	switch k {
	case "i", "e":
		c.Local[n.id+"#edit"] = 1
		if r, _ := c.cursor(n, b); r < top || r > top+20 {
			c.setCursor(n, top, 0)
		}
	case "up", "k":
		top--
	case "down", "j":
		top++
	case "pgup":
		top -= bodyH
	case "pgdown", " ", "space":
		top += bodyH
	case "home", "g":
		top = 0
	case "end", "G":
		top = len(b.Lines)
	case "left", "h":
		c.Local[n.id+"#left"] = max(c.Local[n.id+"#left"]-8, 0)
	case "right", "l":
		c.Local[n.id+"#left"] += 8
	case "ctrl+s":
		if b.Dirty {
			ide.IDESave(th, b)
		}
	case "r":
		if !b.Dirty {
			ide.IDEFile(th, b.Path, true)
		} else {
			b.Status = "unsaved changes: ctrl+s saves them first"
		}
	default:
		return false, nil
	}
	c.Local[n.id+"#top"] = max(min(top, len(b.Lines)-1), 0)
	return true, nil
}

// editKey is a key while editing.
func editKey(c *Ctx, n *node, ide IDE, th string, b *FileBuf, k string) bool {
	row, col := c.cursor(n, b)
	line := []rune(b.Lines[row])
	changed := false
	switch k {
	case "esc":
		delete(c.Local, n.id+"#edit")
		return true
	case "ctrl+s":
		ide.IDESave(th, b)
		return true
	case "up":
		if row > 0 {
			row--
		}
	case "down":
		if row < len(b.Lines)-1 {
			row++
		}
	case "left":
		if col > 0 {
			col--
		} else if row > 0 {
			row--
			col = utf8.RuneCountInString(b.Lines[row])
		}
	case "right":
		if col < len(line) {
			col++
		} else if row < len(b.Lines)-1 {
			row, col = row+1, 0
		}
	case "home", "ctrl+a":
		col = 0
	case "end", "ctrl+e":
		col = len(line)
	case "pgup":
		row = max(row-10, 0)
	case "pgdown":
		row = min(row+10, len(b.Lines)-1)
	case "enter":
		indent := leadingSpace(line[:col])
		rest := string(line[col:])
		b.Lines[row] = string(line[:col])
		b.Lines = append(b.Lines[:row+1], append([]string{indent + rest}, b.Lines[row+1:]...)...)
		row, col = row+1, utf8.RuneCountInString(indent)
		changed = true
	case "backspace", "ctrl+h":
		switch {
		case col > 0:
			b.Lines[row] = string(line[:col-1]) + string(line[col:])
			col--
			changed = true
		case row > 0:
			col = utf8.RuneCountInString(b.Lines[row-1])
			b.Lines[row-1] += b.Lines[row]
			b.Lines = append(b.Lines[:row], b.Lines[row+1:]...)
			row--
			changed = true
		}
	case "delete", "ctrl+d":
		switch {
		case col < len(line):
			b.Lines[row] = string(line[:col]) + string(line[col+1:])
			changed = true
		case row < len(b.Lines)-1:
			b.Lines[row] += b.Lines[row+1]
			b.Lines = append(b.Lines[:row+1], b.Lines[row+2:]...)
			changed = true
		}
	default:
		text := k
		switch k {
		case "space":
			text = " "
		case "tab":
			text = "\t"
		}
		if utf8.RuneCountInString(text) != 1 {
			return true // another key: taken, so it doesn't reach the workspace
		}
		r, _ := utf8.DecodeRuneInString(text)
		if r != '\t' && !unicode.IsPrint(r) {
			return true
		}
		line = append(line[:col], append([]rune{r}, line[col:]...)...)
		b.Lines[row] = string(line)
		col++
		changed = true
	}
	if changed {
		b.Dirty = true
		b.Version++
		if b.Status == "saved" {
			b.Status = ""
		}
	}
	c.setCursor(n, row, col)
	return true
}

func leadingSpace(r []rune) string {
	i := 0
	for i < len(r) && (r[i] == ' ' || r[i] == '\t') {
		i++
	}
	return string(r[:i])
}

// ---- highlighting ----

type seg struct {
	text string
	st   lipgloss.Style
	set  bool
}

type hlEntry struct {
	key   uint64
	lines [][]seg
}

// hlCache keeps the last highlight of each buffer, so a frame only lexes a file when it changed.
var hlCache = map[*FileBuf]hlEntry{}

const tabW = 4

// highlight is b's lines as styled segments: chroma's lexer for the file name, coloured from the
// theme's syntax palette (Theme.Syntax, the web's --syn-*).
func highlight(b *FileBuf, name string, syn Syntax) [][]seg {
	hsh := fnv.New64a()
	fmt.Fprintf(hsh, "%d|%v|%s|%d", b.Version, syn, name, len(b.Lines))
	key := hsh.Sum64()
	if e, ok := hlCache[b]; ok && e.key == key {
		return e.lines
	}
	if len(hlCache) > 32 {
		hlCache = map[*FileBuf]hlEntry{}
	}
	text := strings.Join(b.Lines, "\n")
	lexer := lexers.Match(path.Base(name))
	if lexer == nil && len(text) < 64<<10 {
		lexer = lexers.Analyse(text)
	}
	lines := tokenLines(text, lexer, syn)
	hlCache[b] = hlEntry{key: key, lines: lines}
	return lines
}

// codeLines is a code fence's lines highlighted for its info string ("json", "go").
func codeLines(src []string, lang string, syn Syntax) [][]seg {
	text := strings.Join(src, "\n")
	lexer := lexers.Get(lang)
	if lexer == nil && lang == "" && len(text) < 64<<10 {
		lexer = lexers.Analyse(text)
	}
	return tokenLines(text, lexer, syn)
}

// synStyle is a token's colour from the syntax palette (nothing for plain text).
func synStyle(t chroma.TokenType, syn Syntax) (lipgloss.Style, bool) {
	st := lipgloss.NewStyle()
	var col lipgloss.TerminalColor
	switch {
	case t.InCategory(chroma.Comment):
		return st.Foreground(syn.Comment).Italic(true), syn.Comment != nil
	case t == chroma.KeywordConstant || t.InSubCategory(chroma.LiteralNumber):
		col = syn.Number
	case t == chroma.KeywordType || t == chroma.NameClass || t == chroma.NameBuiltin:
		col = syn.Type
	case t.InCategory(chroma.Keyword):
		col = syn.Keyword
	case t.InSubCategory(chroma.LiteralString):
		col = syn.String
	case t == chroma.NameTag:
		col = syn.Tag
	case t == chroma.NameFunction:
		col = syn.Function
	case t == chroma.NameAttribute || t == chroma.NameProperty:
		col = syn.Property
	}
	if col == nil {
		return st, false
	}
	return st.Foreground(col), true
}

func tokenLines(text string, lexer chroma.Lexer, syn Syntax) [][]seg {
	if lexer == nil || len(text) > 1<<20 {
		lexer = lexers.Fallback
	}
	lexer = chroma.Coalesce(lexer)
	lines := make([][]seg, 1, strings.Count(text, "\n")+1)
	it, err := lexer.Tokenise(nil, text)
	if err != nil {
		return nil
	}
	for tok := it(); tok != chroma.EOF; tok = it() {
		st, set := synStyle(tok.Type, syn)
		parts := strings.Split(tok.Value, "\n")
		for i, part := range parts {
			if i > 0 {
				lines = append(lines, nil)
			}
			if part != "" {
				lines[len(lines)-1] = append(lines[len(lines)-1], seg{text: part, st: st, set: set})
			}
		}
	}
	return lines
}

// displayCol is the column rune col of s starts at, tabs expanded.
func displayCol(s string, col int) int {
	d, i := 0, 0
	for _, r := range s {
		if i == col {
			break
		}
		d += runeW(r, d)
		i++
	}
	return d
}

func runeW(r rune, at int) int {
	if r == '\t' {
		return tabW - at%tabW
	}
	if w := ansi.StringWidth(string(r)); w > 0 {
		return w
	}
	return 1
}

// cleanRune is how a rune of a file is drawn: control characters as a visible dot, so a file
// can't drive the terminal.
func cleanRune(r rune) rune {
	if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
		return '·'
	}
	return r
}

func cleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		return cleanRune(r)
	}, s)
}

// drawSegs draws a line's segments from display column left, w wide, with the cursor (a
// reversed cell) at display column cur (-1 for none).
func drawSegs(segs []seg, left, w, cur int) string {
	var sb strings.Builder
	d := 0
	right := left + w
	cursorDrawn := cur < 0
	put := func(text string, st lipgloss.Style, set bool, at int) {
		if at == cur {
			sb.WriteString(lipgloss.NewStyle().Reverse(true).Render(text))
			cursorDrawn = true
			return
		}
		if set {
			sb.WriteString(st.Render(text))
		} else {
			sb.WriteString(text)
		}
	}
	for _, s := range segs {
		var run strings.Builder
		flush := func() {
			if run.Len() > 0 {
				put(run.String(), s.st, s.set, -2)
				run.Reset()
			}
		}
		for _, r := range s.text {
			rw := runeW(r, d)
			txt := string(cleanRune(r))
			if r == '\t' {
				txt = strings.Repeat(" ", rw)
			}
			if d >= left && d+rw <= right {
				if d == cur {
					flush()
					put(txt, s.st, s.set, d)
				} else {
					run.WriteString(txt)
				}
			}
			d += rw
		}
		flush()
	}
	if !cursorDrawn && cur >= left && cur < right {
		sb.WriteString(strings.Repeat(" ", max(cur-max(d, left), 0)))
		sb.WriteString(lipgloss.NewStyle().Reverse(true).Render(" "))
	}
	return sb.String()
}

// ---- Terminal ----

func (c *Ctx) termTarget(n *node) string {
	t := str(n.p, "target")
	switch {
	case t == "host":
		return "host"
	case strings.HasPrefix(t, "thread:"):
		return t
	}
	if id := cmpOr(str(n.p, "thread"), c.State.Str("/selection/thread")); id != "" {
		return "thread:" + id
	}
	return ""
}

func renderTerminal(c *Ctx, n *node, w, h int) []string {
	ide := c.ide()
	if ide == nil {
		return c.noIDE()
	}
	target := c.termTarget(n)
	if target == "" {
		if l, ok := c.slot(n, "empty", w, h); ok {
			return l
		}
		return []string{c.muted("Select a thread for a shell in its guest (or set target: host).")}
	}
	focused := c.Focus == n.id
	label, lines := ide.IDETerm(target, w, max(h-1, 1), focused)
	hint := c.muted("focus it to type")
	if focused {
		hint = c.accent("typing") + c.muted(" · ctrl+] leaves")
	}
	owner, agent := "host", false
	if id, ok := strings.CutPrefix(target, "thread:"); ok {
		owner, agent = c.threadTitle(id), true
	}
	// The actions slot stands where the hint is; the header slot replaces the whole line.
	if l, ok := c.slotLine(n, "actions", max(w/2, 1)); ok {
		hint = l
	}
	head := spread(c.ownerHeader(cmpOr(str(n.p, "title"), "Terminal"), owner, agent, label), hint, w)
	if l, ok := c.slotLine(n, "header", w); ok {
		head = l
	}
	return append([]string{head}, lines...)
}

// ownerHeader is "Terminal · ● splitview · zsh": what it is, whose it is (an agent's thread in
// the agents' green, or the host), and where it runs.
func (c *Ctx) ownerHeader(title, owner string, agent bool, where string) string {
	col := c.Theme.Muted
	if agent {
		col = c.Theme.Agent
	}
	s := c.bold(cleanText(title)) + "  " + c.fg(col).Render("● "+cleanText(owner))
	if where != "" {
		s += "  " + c.muted(cleanText(where))
	}
	return s
}

// threadTitle is a thread's title (its id when the data doesn't have it).
func (c *Ctx) threadTitle(id string) string {
	if c.Data != nil {
		for _, t := range c.Data.Threads() {
			if t.ID == id && t.Title != "" {
				return t.Title
			}
		}
	}
	return id
}

// ---- RunLog ----

// runGlyph is a step's mark: ✓ done, the spinner running, ✕ failed, ? waiting, · pending.
func (c *Ctx) runGlyph(status string) string {
	switch status {
	case "done":
		return c.fg(c.Theme.Agent).Render("✓")
	case "running":
		return c.fg(c.Theme.Agent).Render("⠋")
	case "failed":
		return c.fg(c.Theme.Danger).Render("✕")
	case "waiting":
		return c.fg(c.Theme.Needs).Render("?")
	}
	return c.muted("·")
}

func renderRunLog(c *Ctx, n *node, w, h int) []string {
	id := cmpOr(str(n.p, "thread"), c.State.Str("/selection/thread"))
	owner := str(n.p, "owner")
	if owner == "" {
		owner = cmpOr(c.threadTitle(id), "your agent")
	}
	out := []string{ansi.Truncate(c.ownerHeader(cmpOr(str(n.p, "title"), "Terminal"), owner, true, cmpOr(str(n.p, "shell"), "zsh")), w, "…")}
	if l, ok := c.slotLine(n, "header", w); ok {
		out[0] = l
	}
	if cmd := str(n.p, "command"); cmd != "" {
		if l, ok := c.slot(n, "command", w, max(h-1, 1)); ok {
			out = append(out, l...)
		} else {
			out = append(out, wrap(c.fg(c.Theme.Agent).Render(cleanText(owner))+" "+c.muted("$")+" "+cleanText(cmd), w)...)
		}
	}
	steps, _ := n.p["steps"].([]any)
	if len(steps) == 0 && c.Data != nil {
		for _, t := range c.Data.Threads() {
			if t.ID == id && t.Step != "" {
				st := "done"
				switch ThreadStatus(t) {
				case StatusWorking, StatusProvisioning:
					st = "running"
				case StatusFailed:
					st = "failed"
				case StatusWaiting:
					st = "waiting"
				}
				steps = []any{map[string]any{"text": t.Step, "status": st}}
			}
		}
	}
	if len(steps) == 0 && str(n.p, "command") == "" {
		if l, ok := c.slot(n, "empty", w, max(h-1, 1)); ok {
			return append(out, l...)
		}
		return append(out, c.muted("Nothing has run yet."))
	}
	for i, s := range steps {
		m, _ := s.(map[string]any)
		// A step template draws the step ($item: {text, status, detail}).
		if l, ok := c.template(n, "step", m, i, w, 1); ok {
			out = append(out, l...)
			continue
		}
		line := c.runGlyph(str(m, "status")) + " " + cleanText(str(m, "text"))
		if d := str(m, "detail"); d != "" {
			line += " " + c.muted(cleanText(d))
		}
		out = append(out, ansi.Truncate(line, w, "…"))
	}
	return out
}
