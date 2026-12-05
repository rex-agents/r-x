package termui

// The documents blocks in the terminal (web/src/blocks/doc.tsx; TUIKit 24 Markdown):
//
// Document: a markdown file in a thread's workspace. Read mode draws the page: the title bold in
// the accent over a rule, lists and [x] tasks, quotes and agent notes, aligned tables under a
// rule, numbered code in the theme's syntax colours, the agent's ==highlight== in green, word-
// wrapped to the panel and scrolled with up/down, pgup/pgdown, home/end; its frontmatter is the
// byline in the kit's Markdown footer ("maintained by ◆ r-x · last edit by splitview"), pinned
// under the page with where you are. Write mode, or i in read mode, is the CodeEditor's editor on
// the same file (ctrl+s saves, esc goes back to the page). The file comes from the props, else
// the one opened in a FileExplorer (/ide/file), like CodeEditor; the host loads it through IDE.
//
// Outline: the page's headings, › on the one being read. PropertiesCard: the frontmatter (or
// given items) as key/value rows. SuggestedEdit: the Decision card with the diff in its body; 1
// writes the change to the file, 0 dismisses.

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

func init() {
	register("Document", block{render: renderDoc, fill: true, focus: true, key: keyDoc})
	// An Outline takes focus when it binds item events (outlineFocus), so its headings can be walked.
	register("Outline", block{render: renderOutline, key: keyOutline})
	register("PropertiesCard", block{render: renderProperties})
	register("SuggestedEdit", block{render: renderSuggestedEdit, focus: true, typing: true, key: keySuggestedEdit})
}

func (c *Ctx) docWriting(n *node) bool { return str(n.p, "mode") == "write" || c.editing(n) }

func isMarkdownPath(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".md", ".markdown", ".mdx", ".mdown":
		return true
	}
	return false
}

// ---- Frontmatter ----

type frontField struct {
	key  string
	vals []string // one value, or a list
}

// frontmatter is a page's flat YAML frontmatter (docModel.ts frontmatter) and the first body line.
func frontmatter(lines []string) ([]frontField, int) {
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil, 0
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if t := strings.TrimSpace(lines[i]); t == "---" || t == "..." {
			end = i
			break
		}
	}
	if end < 0 {
		return nil, 0
	}
	unquote := func(s string) string { return strings.Trim(strings.TrimSpace(s), `"'`) }
	var fields []frontField
	for _, l := range lines[1:end] {
		if m := fmItem.FindStringSubmatch(l); m != nil && len(fields) > 0 {
			f := &fields[len(fields)-1]
			if len(f.vals) == 1 && f.vals[0] == "" {
				f.vals = nil
			}
			f.vals = append(f.vals, unquote(m[1]))
			continue
		}
		m := fmKey.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		v := strings.TrimSpace(m[2])
		if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
			var vals []string
			for _, x := range strings.Split(v[1:len(v)-1], ",") {
				if x = unquote(x); x != "" {
					vals = append(vals, x)
				}
			}
			fields = append(fields, frontField{strings.TrimSpace(m[1]), vals})
			continue
		}
		fields = append(fields, frontField{strings.TrimSpace(m[1]), []string{unquote(v)}})
	}
	start := end + 1
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	return fields, start
}

var (
	fmItem = regexp.MustCompile(`^\s+-\s+(.*)$`)
	fmKey  = regexp.MustCompile(`^([A-Za-z_][\w -]*):\s*(.*)$`)
)

func frontGet(fields []frontField, keys ...string) string {
	for _, k := range keys {
		for _, f := range fields {
			if strings.EqualFold(f.key, k) {
				return strings.Join(f.vals, ", ")
			}
		}
	}
	return ""
}

// ---- Document ----

func renderDoc(c *Ctx, n *node, w, h int) []string {
	if c.docWriting(n) {
		return renderEditor(c, n, w, h)
	}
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
		return []string{c.muted("Select a thread, then open a page in its files.")}
	case p == "":
		return []string{c.muted("Open a page in the files to read it here.")}
	}
	_, b := c.editorBuf(n)
	if b == nil {
		return c.waiting(p)
	}
	hint := ""
	if c.Focus == n.id && b.Err == "" && !b.Binary && !b.TooLarge {
		hint = c.muted("i edit · r reload")
	}
	out := []string{spread(c.muted(ansi.Truncate(cleanText(p), max(w-20, 8), "…")), hint, w)}
	md := isMarkdownPath(p)
	src, fields := b.Lines, []frontField(nil)
	if md {
		var start int
		fields, start = frontmatter(b.Lines)
		src = b.Lines[start:]
	}
	// The header slot replaces the path line ($item: the page, as on the web).
	if md && str(n.p, "header") != "none" {
		if l, ok := c.template(n, "header", c.docHeaderItem(n, fields, src, th, p), 0, w, 3); ok {
			out = l
			// The header shows the title (as the web's does), so the page starts after its # line.
			i := 0
			for i < len(src) && strings.TrimSpace(src[i]) == "" {
				i++
			}
			if i < len(src) {
				if m := mdHeading.FindStringSubmatch(strings.TrimSpace(src[i])); m != nil && len(m[1]) == 1 {
					for i++; i < len(src) && strings.TrimSpace(src[i]) == ""; i++ {
					}
					src = src[i:]
				}
			}
		}
	}
	switch {
	case b.Err != "":
		return append(out, wrap(c.fg(c.Theme.Danger).Render(b.Err), w)...)
	case b.Binary:
		return append(out, c.muted("(a binary file)"))
	case b.TooLarge:
		return append(out, c.muted("(too large to show here)"))
	}
	var body []string
	if md && boolProp(n.p, "properties") && len(fields) > 0 {
		props, ok := c.slot(n, "properties", w, h)
		if !ok {
			props = c.propRows(fields, w)
		}
		body = append(props, "")
	}
	page, heads := c.mdPage(src, w, md, strListProp(n.p, "highlight"))
	// Where each heading is in the body, for an Outline's jump (keyOutline).
	for i, at := range heads {
		c.Local[fmt.Sprintf("%s#head%d", n.id, i)] = len(body) + at
	}
	body = append(body, page...)
	foot := c.docFooter(n, fields, th)
	if l, ok := c.template(n, "footer", map[string]any{"status": cmpOr(b.Status, map[bool]string{true: "Unsaved", false: "Saved"}[b.Dirty]), "words": float64(wordCount(b.Lines)), "dirty": b.Dirty}, 0, w, 1); ok {
		foot = ""
		if len(l) > 0 {
			foot = l[0]
		}
	}
	bodyH := max(h-1, 1)
	if foot != "" {
		bodyH = max(h-2, 1)
	}
	top := max(min(c.Local[n.id+"#top"], len(body)-bodyH), 0)
	c.Local[n.id+"#top"] = top
	c.Local[n.id+"#lines"] = len(body)
	// The heading being read, for an Outline: the last one at or above the top line.
	active := 0
	for i, at := range heads {
		if at <= top+1 {
			active = i
		}
	}
	c.Local["doc#active"] = active
	out = append(out, body[top:min(top+bodyH, len(body))]...)
	if foot != "" {
		for len(out) < h-1 {
			out = append(out, "")
		}
		where := ""
		if len(body) > bodyH {
			where = fmt.Sprintf("%d%%", min(100, (top+bodyH)*100/max(len(body), 1)))
		}
		out = append(out, spread(foot, c.muted(where), w))
	}
	return out
}

// docHeaderItem is the page as the header slot sees it ($item, web DocumentBlock's): its title,
// path, crumb, maintainer, last editor and branch.
func (c *Ctx) docHeaderItem(n *node, fields []frontField, src []string, thread, p string) map[string]any {
	title := frontGet(fields, "title")
	for _, l := range src {
		if t := strings.TrimSpace(l); t != "" {
			if m := mdHeading.FindStringSubmatch(t); title == "" && m != nil && len(m[1]) == 1 {
				title = m[2]
			}
			break
		}
	}
	if title == "" {
		title = titleFromPath(p)
	}
	by, _ := n.p["byline"].(map[string]any)
	crumb := []any{}
	if pr := c.threadProject(thread); pr != "" {
		crumb = append(crumb, pr)
	}
	dirs := strings.Split(p, "/")
	for _, d := range dirs[:len(dirs)-1] {
		if d != "" && d != "." {
			crumb = append(crumb, titleFromPath(d))
		}
	}
	branch := ""
	if t, ok := c.threadByID(thread); ok {
		branch = t.Branch
	}
	return map[string]any{
		"title": title, "path": p, "crumb": crumb, "branch": branch,
		"maintainer": cmpOr(str(by, "maintainer"), frontGet(fields, "maintainer", "project"), c.threadProject(thread)),
		"edited":     cmpOr(str(by, "edited"), frontGet(fields, "edited", "edited_by", "thread")),
	}
}

// titleFromPath is a file or folder name as a title ("split-view.md" → "Split view"), as docModel.ts's.
func titleFromPath(p string) string {
	base := strings.TrimSuffix(path.Base(p), path.Ext(p))
	base = strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(base))
	if base == "" {
		return p
	}
	return strings.ToUpper(base[:1]) + base[1:]
}

// wordCount counts a file's words (the footer's count).
func wordCount(lines []string) int {
	n := 0
	for _, l := range lines {
		n += len(strings.Fields(l))
	}
	return n
}

// docFooter is the kit's Markdown footer: "• maintained by ◆ r-x · last edit by splitview",
// from the byline prop, the frontmatter, else the thread's project. "" with nothing to say.
func (c *Ctx) docFooter(n *node, fields []frontField, thread string) string {
	by, _ := n.p["byline"].(map[string]any)
	if str(n.p, "header") == "none" {
		return ""
	}
	maint := cmpOr(str(by, "maintainer"), frontGet(fields, "maintainer", "project"), c.threadProject(thread))
	edited := cmpOr(str(by, "edited"), frontGet(fields, "edited", "edited_by", "thread"))
	if maint == "" && edited == "" {
		return ""
	}
	agent := c.fg(c.Theme.Agent)
	s := c.muted("•")
	if maint != "" {
		s += c.muted(" maintained by ") + c.AgentMark(LevelManager, "") + " " + agent.Render(cleanText(maint))
	}
	if edited != "" {
		s += c.muted(" · last edit by ") + agent.Render(cleanText(edited))
	}
	return s
}

// threadProject is the name of a thread's project, "" when unknown.
func (c *Ctx) threadProject(id string) string {
	if c.Data == nil || id == "" {
		return ""
	}
	for _, t := range c.Data.Threads() {
		if t.ID != id || t.Project == "" {
			continue
		}
		for _, p := range c.Data.Projects() {
			if p.ID == t.Project {
				return p.Name
			}
		}
		return t.Project
	}
	return ""
}

func keyDoc(c *Ctx, n *node, k string) (bool, []Action) {
	if c.docWriting(n) {
		return keyEditor(c, n, k)
	}
	th, b := c.editorBuf(n)
	if b == nil {
		return false, nil
	}
	top, page := c.Local[n.id+"#top"], 10
	switch k {
	case "i", "e":
		if b.Err != "" || b.Binary || b.TooLarge {
			return false, nil
		}
		c.Local[n.id+"#edit"] = 1
		c.setCursor(n, 0, 0)
		c.Local[n.id+"#top"] = 0
		return true, nil
	case "r":
		if !b.Dirty {
			c.ide().IDEFile(th, b.Path, true)
		} else {
			b.Status = "unsaved changes: i, then ctrl+s saves them first"
		}
		return true, nil
	case "up", "k":
		top--
	case "down", "j":
		top++
	case "pgup":
		top -= page
	case "pgdown", " ", "space":
		top += page
	case "home", "g":
		top = 0
	case "end", "G":
		top = c.Local[n.id+"#lines"]
	default:
		return false, nil
	}
	c.Local[n.id+"#top"] = max(min(top, c.Local[n.id+"#lines"]-1), 0)
	return true, nil
}

func boolProp(p map[string]any, k string) bool { b, _ := p[k].(bool); return b }

func strListProp(p map[string]any, k string) []string {
	xs, _ := p[k].([]any)
	var out []string
	for _, x := range xs {
		if s, ok := x.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// ---- Markdown ----

var (
	mdHeading = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	mdBullet  = regexp.MustCompile(`^(\s*)([-*+•]|\d+[.)])\s+(.*)$`)
	mdTask    = regexp.MustCompile(`^\[([ xX])\]\s+`)
	mdRule    = regexp.MustCompile(`^\s*([-*_])(\s*[-*_]){2,}\s*$`)
	mdMark    = regexp.MustCompile(`==([^=\s][^=]*)==`)
	mdMention = regexp.MustCompile(`(^|[\s(])(@[a-z][\w-]*)`)
	mdWiki    = regexp.MustCompile(`\[\[([^\]|]*\|)?([^\]]+)\]\]`)
	mdCallout = regexp.MustCompile(`^\[!(\w+)\]\s*(.*)$`)
	mdSep     = regexp.MustCompile(`^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$`)
)

// mdInline styles a line's inline markdown (blocks_content.go inline) plus the agent's
// ==highlight==, @mentions and [[wiki links]]; marks are more passages to highlight.
func (c *Ctx) mdInline(s string, marks ...string) string {
	agent := c.fg(c.Theme.Agent)
	s = mdWiki.ReplaceAllString(s, "[$2](wiki)")
	for _, m := range marks {
		s = strings.ReplaceAll(s, m, "=="+m+"==")
	}
	var sb strings.Builder
	at := 0
	for _, m := range mdMark.FindAllStringSubmatchIndex(s, -1) {
		sb.WriteString(c.mentions(s[at:m[0]]))
		sb.WriteString(agent.Underline(true).Render(s[m[2]:m[3]]))
		at = m[1]
	}
	sb.WriteString(c.mentions(s[at:]))
	return sb.String()
}

func (c *Ctx) mentions(s string) string {
	agent := c.fg(c.Theme.Agent)
	var sb strings.Builder
	at := 0
	for _, m := range mdMention.FindAllStringSubmatchIndex(s, -1) {
		sb.WriteString(c.inline(s[at:m[4]], lipgloss.NewStyle()))
		sb.WriteString(agent.Render(s[m[4]:m[5]]))
		at = m[1]
	}
	sb.WriteString(c.inline(s[at:], lipgloss.NewStyle()))
	return sb.String()
}

// mdLines draws markdown (or, when md is false, plain text) as wrapped terminal lines.
func (c *Ctx) mdLines(src []string, w int, md bool) []string {
	out, _ := c.mdPage(src, w, md, nil)
	return out
}

// mdPage draws markdown as wrapped lines and says where each heading starts (for an Outline).
func (c *Ctx) mdPage(src []string, w int, md bool, marks []string) (out []string, heads []int) {
	if !md {
		for _, l := range src {
			out = append(out, wrap(cleanText(l), w)...)
		}
		return out, nil
	}
	blank := func() {
		if len(out) > 0 && out[len(out)-1] != "" {
			out = append(out, "")
		}
	}
	agent := c.fg(c.Theme.Agent)
	for i := 0; i < len(src); i++ {
		l := cleanText(src[i])
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "```") {
			lang := strings.TrimSpace(strings.TrimPrefix(t, "```"))
			var code []string
			for i++; i < len(src) && !strings.HasPrefix(strings.TrimSpace(src[i]), "```"); i++ {
				code = append(code, cleanText(src[i]))
			}
			blank()
			out = append(out, c.codeBlock(code, lang, w)...)
			continue
		}
		if strings.Contains(l, "|") && i+1 < len(src) && mdSep.MatchString(src[i+1]) {
			rows := [][]string{mdCells(l)}
			for i += 2; i < len(src) && strings.TrimSpace(src[i]) != "" && strings.Contains(src[i], "|"); i++ {
				rows = append(rows, mdCells(cleanText(src[i])))
			}
			i--
			blank()
			out = append(out, c.mdTable(rows, w, marks)...)
			continue
		}
		switch m := mdHeading.FindStringSubmatch(l); {
		case t == "":
			blank()
		case m != nil:
			blank()
			if len(m[1]) >= 2 && len(m[1]) <= 4 { // the sections an Outline lists (not the title)
				heads = append(heads, len(out))
			}
			text := strings.NewReplacer("**", "", "==", "").Replace(m[2])
			if len(m[1]) == 1 && c.Theme.Upper {
				text = strings.ToUpper(text)
			}
			st := c.fg(c.Theme.Accent).Bold(true)
			if len(m[1]) > 2 {
				st = st.Foreground(c.Theme.Text)
			}
			for _, wl := range wrap(text, w) {
				out = append(out, st.Render(wl))
			}
			if len(m[1]) == 1 {
				out = append(out, c.muted(strings.Repeat("─", min(ansi.StringWidth(text), w))))
			}
		case mdRule.MatchString(l):
			out = append(out, c.muted(strings.Repeat("─", w)))
		case strings.HasPrefix(l, ">"):
			q := strings.TrimSpace(strings.TrimLeft(l, "> "))
			if cm := mdCallout.FindStringSubmatch(q); cm != nil {
				// > [!agent] r-x · project agent note: the agent's note, its body under it.
				blank()
				head := cmpOr(cm[2], "Agent note")
				mark := c.accent("▌ ")
				if strings.EqualFold(cm[1], "agent") {
					mark = agent.Render("▌ ")
					head = c.AgentMark(LevelManager, "") + " " + c.bold(c.mdInline(head))
				} else {
					head = c.bold(c.mdInline(head))
				}
				out = append(out, ansi.Truncate(mark+head, w, "…"))
				for i+1 < len(src) && strings.HasPrefix(src[i+1], ">") {
					i++
					body := strings.TrimSpace(strings.TrimLeft(cleanText(src[i]), "> "))
					for _, wl := range wrap(c.mdInline(body, marks...), max(w-2, 1)) {
						out = append(out, mark+wl)
					}
				}
				continue
			}
			for _, wl := range wrap(c.mdInline(q, marks...), max(w-2, 1)) {
				out = append(out, c.accent("▌ ")+c.muted(wl))
			}
		default:
			if b := mdBullet.FindStringSubmatch(l); b != nil {
				mark, text := "• ", b[3]
				if b[2][0] >= '0' && b[2][0] <= '9' {
					mark = b[2] + " "
				}
				styledMark := c.muted(mark)
				if t := mdTask.FindStringSubmatch(text); t != nil {
					text = text[len(t[0]):]
					mark, styledMark = "[ ] ", c.muted("[ ] ")
					if t[1] != " " {
						styledMark = c.muted("[") + agent.Render("x") + c.muted("] ")
						text = c.muted(text)
					}
				}
				indent := strings.Repeat(" ", min(len(b[1]), 8))
				for i, wl := range wrap(c.mdInline(text, marks...), max(w-len(indent)-ansi.StringWidth(mark), 1)) {
					if i == 0 {
						out = append(out, indent+styledMark+wl)
					} else {
						out = append(out, indent+strings.Repeat(" ", ansi.StringWidth(mark))+wl)
					}
				}
				continue
			}
			out = append(out, wrap(c.mdInline(l, marks...), w)...)
		}
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out, heads
}

func mdCells(l string) []string {
	t := strings.TrimSpace(l)
	t = strings.TrimSuffix(strings.TrimPrefix(t, "|"), "|")
	cells := strings.Split(t, "|")
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

// mdTable draws a pipe table with aligned columns: the header bold over a rule.
func (c *Ctx) mdTable(rows [][]string, w int, marks []string) []string {
	cols := len(rows[0])
	styled := make([][]string, len(rows))
	widths := make([]int, cols)
	for r, row := range rows {
		styled[r] = make([]string, cols)
		for j := 0; j < cols; j++ {
			cell := ""
			if j < len(row) {
				cell = row[j]
			}
			if r == 0 {
				cell = c.bold(strings.ReplaceAll(cell, "**", ""))
			} else {
				cell = c.mdInline(cell, marks...)
			}
			styled[r][j] = cell
			widths[j] = max(widths[j], ansi.StringWidth(cell))
		}
	}
	line := func(cells []string) string {
		var sb strings.Builder
		for j, cell := range cells {
			if j > 0 {
				sb.WriteString("  ")
			}
			sb.WriteString(cell)
			if j < len(cells)-1 {
				sb.WriteString(strings.Repeat(" ", widths[j]-ansi.StringWidth(cell)))
			}
		}
		return ansi.Truncate(sb.String(), w, "…")
	}
	total := 0
	for _, x := range widths {
		total += x
	}
	out := []string{line(styled[0]), c.muted(strings.Repeat("─", min(total+2*(cols-1), w)))}
	for _, r := range styled[1:] {
		out = append(out, line(r))
	}
	return out
}

// codeBlock draws a fence as numbered code in the theme's syntax colours.
func (c *Ctx) codeBlock(code []string, lang string, w int) []string {
	hl := codeLines(code, lang, c.Theme.Syntax)
	gw := gutterW(len(code))
	gut := c.fg(c.Theme.Muted).Faint(true)
	var out []string
	for i, l := range code {
		segs := []seg{{text: l}}
		if i < len(hl) {
			segs = hl[i]
		}
		out = append(out, gut.Render(fmt.Sprintf("%*d", gw-1, i+1))+" "+drawSegs(segs, 0, max(w-gw, 1), -1))
	}
	return out
}

// ---- Outline ----

// docNode is the Document on screen (for an Outline or PropertiesCard beside it).
func (c *Ctx) docNode() *node {
	var best *node
	for _, n := range c.nodes {
		if n.el.Type == "Document" && (best == nil || n.id < best.id) {
			best = n
		}
	}
	return best
}

// docSource is the Document on screen's lines (frontmatter and body) and path.
func (c *Ctx) docSource() (fields []frontField, body []string, p string, ok bool) {
	n := c.docNode()
	if n == nil || c.ide() == nil {
		return nil, nil, "", false
	}
	_, b := c.editorBuf(n)
	if b == nil || b.Err != "" || b.Binary || b.TooLarge {
		return nil, nil, "", false
	}
	if !isMarkdownPath(b.Path) {
		return nil, b.Lines, b.Path, true
	}
	fields, start := frontmatter(b.Lines)
	return fields, b.Lines[start:], b.Path, true
}

// outlineHead is a heading as the Outline's item slot and item events see it ($item, as
// doc.tsx's OutlineRow): {text, level, active, index}.
type outlineHead struct {
	text  string
	level int
}

// docHeads are the Document on screen's sections (## to ####), as an Outline lists them.
func (c *Ctx) docHeads() ([]outlineHead, bool) {
	_, body, _, ok := c.docSource()
	if !ok {
		return nil, false
	}
	var heads []outlineHead
	fence := false
	for _, l := range body {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
			continue
		}
		if m := mdHeading.FindStringSubmatch(l); !fence && m != nil && len(m[1]) >= 2 && len(m[1]) <= 4 {
			heads = append(heads, outlineHead{strings.NewReplacer("**", "", "`", "", "==", "").Replace(cleanText(m[2])), len(m[1])})
		}
	}
	return heads, true
}

func outlineRow(hd outlineHead, i, active int) map[string]any {
	return map[string]any{"text": hd.text, "level": float64(hd.level), "active": i == active, "index": float64(i)}
}

// outlineFocus: an Outline that binds item events takes focus (like any element with a
// gesture), so the cursor can walk its headings.
func (c *Ctx) outlineFocus(n *node) bool {
	for _, e := range []string{"select", "itemPress", "itemDoubleClick", "itemContextMenu", "itemLongPress", "itemHoverStart", "itemHoverEnd"} {
		if n.el.On[e] != nil {
			return !bindsGesture(n.el.On)
		}
	}
	return false
}

func renderOutline(c *Ctx, n *node, w, h int) (out []string) {
	title := c.muted(strings.ToUpper(cmpOr(str(n.p, "title"), "On this page")))
	if l, ok := c.slotLine(n, "title", w); ok {
		title = l
	}
	out = []string{title}
	focusable := c.outlineFocus(n)
	if focusable {
		c.focusables = append(c.focusables, n.id)
		defer func() { out = c.mark("n:"+n.id, out, w) }()
	}
	heads, ok := c.docHeads()
	if !ok || len(heads) == 0 {
		if l, ok := c.slot(n, "empty", w, h-1); ok {
			return append(out, l...)
		}
	}
	if !ok {
		return append(out, c.muted("Open a page to see its outline."))
	}
	if len(heads) == 0 {
		return append(out, c.muted("This page has no headings."))
	}
	active := c.Local["doc#active"]
	cur := min(c.Local[n.id], len(heads)-1)
	for i, hd := range heads {
		indent := strings.Repeat("  ", max(hd.level-2, 0))
		line := "  " + c.muted(indent+hd.text)
		if i == active {
			line = c.accent("›") + " " + c.bold(indent+hd.text)
		}
		if l, ok := c.template(n, "item", outlineRow(hd, i, active), i, max(w-2, 1), 1); ok {
			mark := "  "
			if i == active {
				mark = c.accent("›") + " "
			}
			line = mark
			if len(l) > 0 {
				line += l[0]
			}
		}
		if focusable && c.Focus == n.id && i == cur {
			line = c.accent("▸") + ansi.Cut(line, 1, ansi.StringWidth(line))
		}
		out = append(out, ansi.Truncate(line, w, "…"))
	}
	return out
}

// keyOutline walks the headings (when it has focus): up/down move the cursor (hover), enter
// jumps the Document there and fires select, itemPress and itemDoubleClick; m the context menu.
func keyOutline(c *Ctx, n *node, k string) (used bool, acts []Action) {
	heads, ok := c.docHeads()
	if !ok || len(heads) == 0 {
		return false, nil
	}
	active := c.Local["doc#active"]
	cur := min(c.Local[n.id], len(heads)-1)
	prev := cur
	switch k {
	case "up", "k":
		cur = max(cur-1, 0)
	case "down", "j":
		cur = min(cur+1, len(heads)-1)
	case "home", "g":
		cur = 0
	case "end", "G":
		cur = len(heads) - 1
	case "enter":
		if d := c.docNode(); d != nil {
			if at, ok := c.Local[fmt.Sprintf("%s#head%d", d.id, cur)]; ok {
				c.Local[d.id+"#top"] = at
				c.Local["doc#active"] = cur
			}
		}
		row := outlineRow(heads[cur], cur, cur)
		_, more := c.itemKey(n, k, row)
		return true, append(c.itemEvent(n, "select", row), more...)
	default:
		return c.itemKey(n, k, outlineRow(heads[cur], cur, active))
	}
	c.Local[n.id] = cur
	if cur != prev {
		acts = c.itemMoved(n, outlineRow(heads[prev], prev, active), outlineRow(heads[cur], cur, active))
	}
	return true, acts
}

// ---- PropertiesCard ----

// propRows draws properties as label/value rows: tags as #tags, a project as ◆ name, agents
// with their marks (◉ the lead), a file muted.
func (c *Ctx) propRows(fields []frontField, w int) []string { return c.propRowsOf(nil, fields, w) }

// propItem is a property as the PropertiesCard's item slot sees it ($item): {label, value, kind}.
func propItem(f frontField) map[string]any {
	var v any = strings.Join(f.vals, ", ")
	if len(f.vals) > 1 {
		vs := make([]any, len(f.vals))
		for i, x := range f.vals {
			vs[i] = x
		}
		v = vs
	}
	kind := "text"
	switch strings.ToLower(f.key) {
	case "tags", "tag", "labels":
		kind = "tags"
	case "project", "maintainer":
		kind = "project"
	case "agents", "agent":
		kind = "agents"
	case "file", "path", "source":
		kind = "file"
	}
	return map[string]any{"label": f.key, "value": v, "kind": kind}
}

// propRowsOf draws the rows, each from a PropertiesCard's item template when n has one.
func (c *Ctx) propRowsOf(n *node, fields []frontField, w int) []string {
	if n != nil && n.hasSlot("item") {
		var out []string
		for i, f := range fields {
			l, _ := c.template(n, "item", propItem(f), i, w, 3)
			out = append(out, l...)
		}
		return out
	}
	lw := 0
	for _, f := range fields {
		lw = max(lw, ansi.StringWidth(f.key))
	}
	lw = min(lw, 12)
	agent := c.fg(c.Theme.Agent)
	var out []string
	for _, f := range fields {
		var v string
		switch strings.ToLower(f.key) {
		case "tags", "tag", "labels":
			var tags []string
			for _, t := range f.vals {
				tags = append(tags, c.accent("#"+strings.TrimPrefix(cleanText(t), "#")))
			}
			v = strings.Join(tags, " ")
		case "project", "maintainer":
			v = c.AgentMark(LevelManager, "") + " " + agent.Render(cleanText(strings.Join(f.vals, ", ")))
		case "agents", "agent":
			var parts []string
			for _, a := range f.vals {
				name, detail, _ := strings.Cut(a, ":")
				name = strings.TrimPrefix(strings.TrimSpace(name), "@")
				mark := agent.Render(name)
				if strings.EqualFold(name, "lead") {
					mark = c.AgentMark(LevelLead, "") + " " + name
				}
				if d := strings.TrimSpace(detail); d != "" {
					mark += c.muted(": " + d)
				}
				parts = append(parts, mark)
			}
			v = strings.Join(parts, c.muted(" · "))
		case "file", "path", "source":
			v = c.muted(cleanText(strings.Join(f.vals, ", ")))
		default:
			v = c.mdInline(cleanText(strings.Join(f.vals, ", ")))
		}
		label := ansi.Truncate(cleanText(f.key), lw, "…")
		out = append(out, ansi.Truncate(c.muted(label+strings.Repeat(" ", lw-ansi.StringWidth(label)))+"  "+v, w, "…"))
	}
	return out
}

func renderProperties(c *Ctx, n *node, w, h int) []string {
	var fields []frontField
	if items, _ := n.p["items"].([]any); len(items) > 0 {
		for _, it := range items {
			m, _ := it.(map[string]any)
			f := frontField{key: str(m, "label")}
			switch v := m["value"].(type) {
			case string:
				f.vals = []string{v}
			case []any:
				for _, x := range v {
					f.vals = append(f.vals, fmt.Sprint(x))
				}
			}
			if k := str(m, "kind"); k != "" && k != "text" {
				f.key = map[string]string{"tags": "tags", "project": "project", "agents": "agents", "file": "file", "link": f.key}[k]
				if f.key == "" {
					f.key = str(m, "label")
				}
			}
			fields = append(fields, f)
		}
		return c.propRowsOf(n, fields, w)
	}
	fields, _, p, ok := c.docSource()
	if !ok {
		if l, ok := c.slot(n, "empty", w, h); ok {
			return l
		}
		return []string{c.muted("Open a page to see its properties.")}
	}
	if want := strListProp(n.p, "fields"); len(want) > 0 {
		var picked []frontField
		for _, k := range want {
			for _, f := range fields {
				if strings.EqualFold(f.key, k) {
					picked = append(picked, f)
				}
			}
		}
		fields = picked
	}
	if len(fields) == 0 {
		if l, ok := c.slot(n, "empty", w, h); ok {
			return l
		}
		return []string{c.muted("This page has no properties (no frontmatter).")}
	}
	return c.propRowsOf(n, append(fields, frontField{"file", []string{p}}), w)
}

// ---- SuggestedEdit ----

func (c *Ctx) suggestion(n *node) DecisionCard {
	src := cmpOr(str(n.p, "from"), "Your agent")
	if by := str(n.p, "by"); by != "" {
		src += " · from the " + by + " thread"
	}
	head := cleanText(str(n.p, "path"))
	if s := str(n.p, "section"); s != "" {
		head += " · " + cleanText(s)
	}
	body := []string{c.muted(head)}
	before, after := strings.Split(str(n.p, "before"), "\n"), strings.Split(str(n.p, "after"), "\n")
	for _, l := range before {
		body = append(body, c.muted("− "+cleanText(l)))
	}
	for _, l := range after {
		body = append(body, c.fg(c.Theme.Agent).Render("+ "+cleanText(l)))
	}
	return DecisionCard{
		Decision: &authapi.Decision{ID: "edit", Question: cmpOr(str(n.p, "reason"), "Here's the change I'd write:"), Default: "write",
			Options: []authapi.DecisionOption{{ID: "write", Label: "Write to file", Detail: cmpOr(str(n.p, "consequence"), "Leaves an uncommitted change in the workspace")}}},
		Source: src, Decline: "Dismiss", Body: body, Answered: c.State.Str("/decisions/" + sessionKey(n)),
		Slots: c.decisionSlots(n),
	}
}

func renderSuggestedEdit(c *Ctx, n *node, w, h int) []string {
	return c.Decision(c.suggestion(n), w)
}

// keySuggestedEdit: 1 writes the change into the file (through the editor's buffer, saved), 0
// dismisses it.
func keySuggestedEdit(c *Ctx, n *node, k string) (_ bool, acts []Action) {
	key := "/decisions/" + sessionKey(n)
	if c.State.Str(key) != "" {
		return false, nil
	}
	switch k {
	case "0":
		chosen := c.decisionChosen(n, c.suggestion(n), k)
		c.State.Set(key, "Dismissed. The page is unchanged.")
		return true, chosen
	case "1":
		acts = c.decisionChosen(n, c.suggestion(n), k)
	default:
		return false, nil
	}
	ide := c.ide()
	th := cmpOr(str(n.p, "thread"), c.State.Str("/selection/thread"))
	p := str(n.p, "path")
	if ide == nil || th == "" {
		c.State.Set(key, "Couldn't write it: no thread workspace to write to.")
		return true, acts
	}
	b := ide.IDEFile(th, p, false)
	if b == nil {
		return true, acts // still loading: press again
	}
	text := strings.Join(b.Lines, "\n")
	before := str(n.p, "before")
	if before == "" || !strings.Contains(text, before) {
		c.State.Set(key, "Couldn't write it: the page no longer has the text this edit replaces.")
		return true, acts
	}
	b.Lines = strings.Split(strings.Replace(text, before, str(n.p, "after"), 1), "\n")
	b.Version++
	b.Dirty = true
	ide.IDESave(th, b)
	c.State.Set(key, "Wrote the change to "+p+". It's uncommitted.")
	return true, acts
}
