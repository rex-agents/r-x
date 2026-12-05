package termui

// Document in the terminal: a markdown file in a thread's workspace (web/src/blocks/doc.tsx). Read
// mode draws the page: headings bold in the accent, lists, quotes, code fences and tables, word-
// wrapped to the panel, scrolled with up/down, pgup/pgdown, home/end. Write mode, or i in read
// mode, is the CodeEditor's editor on the same file (ctrl+s saves, esc goes back to the page).
// The file comes from the props, else the one opened in a FileExplorer (/ide/file), like
// CodeEditor; the host loads it through IDE.

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func init() {
	register("Document", block{render: renderDoc, fill: true, focus: true, key: keyDoc})
}

func (c *Ctx) docWriting(n *node) bool { return str(n.p, "mode") == "write" || c.editing(n) }

func renderDoc(c *Ctx, n *node, w, h int) []string {
	if c.docWriting(n) {
		return renderEditor(c, n, w, h)
	}
	if c.ide() == nil {
		return c.noIDE()
	}
	th, p := c.editorFile(n)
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
	switch {
	case b.Err != "":
		return append(out, wrap(c.fg(c.Theme.Danger).Render(b.Err), w)...)
	case b.Binary:
		return append(out, c.muted("(a binary file)"))
	case b.TooLarge:
		return append(out, c.muted("(too large to show here)"))
	}
	body := c.mdLines(b.Lines, w, strings.HasSuffix(strings.ToLower(p), ".md") || strings.HasSuffix(strings.ToLower(p), ".markdown"))
	bodyH := max(h-1, 1)
	top := max(min(c.Local[n.id+"#top"], len(body)-bodyH), 0)
	c.Local[n.id+"#top"] = top
	c.Local[n.id+"#lines"] = len(body)
	return append(out, body[top:min(top+bodyH, len(body))]...)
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

var (
	mdHeading = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	mdBullet  = regexp.MustCompile(`^(\s*)([-*+•]|\d+[.)])\s+(.*)$`)
	mdTask    = regexp.MustCompile(`^\[([ xX])\]\s+`)
	mdRule    = regexp.MustCompile(`^\s*([-*_])(\s*[-*_]){2,}\s*$`)
)

// mdInline styles a line's inline markdown (blocks_content.go inline).
func (c *Ctx) mdInline(s string) string { return c.inline(s, lipgloss.NewStyle()) }

// mdLines draws markdown (or, when md is false, plain text) as wrapped terminal lines.
func (c *Ctx) mdLines(src []string, w int, md bool) []string {
	var out []string
	if !md {
		for _, l := range src {
			out = append(out, wrap(cleanText(l), w)...)
		}
		return out
	}
	blank := func() {
		if len(out) > 0 && out[len(out)-1] != "" {
			out = append(out, "")
		}
	}
	fence := false
	for _, raw := range src {
		l := cleanText(raw)
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
			if fence {
				blank()
			}
			continue
		}
		if fence {
			out = append(out, c.muted("│ ")+c.fg(c.Theme.Info).Render(ansi.Truncate(l, max(w-2, 1), "…")))
			continue
		}
		switch m := mdHeading.FindStringSubmatch(l); {
		case strings.TrimSpace(l) == "":
			blank()
		case m != nil:
			blank()
			text := strings.ReplaceAll(m[2], "**", "")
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
			for _, wl := range wrap(c.mdInline(strings.TrimSpace(strings.TrimLeft(l, "> "))), max(w-2, 1)) {
				out = append(out, c.accent("▌ ")+c.muted(wl))
			}
		case strings.HasPrefix(strings.TrimSpace(l), "|"):
			cells := strings.Split(strings.Trim(strings.TrimSpace(l), "|"), "|")
			if strings.Trim(strings.Join(cells, ""), " -:") == "" {
				continue // the header's |---| line
			}
			for i := range cells {
				cells[i] = c.mdInline(strings.TrimSpace(cells[i]))
			}
			out = append(out, ansi.Truncate(strings.Join(cells, c.muted(" │ ")), w, "…"))
		default:
			if b := mdBullet.FindStringSubmatch(l); b != nil {
				mark, text := "• ", b[3]
				if b[2][0] >= '0' && b[2][0] <= '9' {
					mark = b[2] + " "
				}
				if t := mdTask.FindStringSubmatch(text); t != nil {
					mark, text = "☐ ", text[len(t[0]):]
					if t[1] != " " {
						mark = c.fg(c.Theme.Success).Render("☑") + " "
					}
				}
				indent := strings.Repeat(" ", min(len(b[1]), 8))
				for i, wl := range wrap(c.mdInline(text), max(w-len(indent)-ansi.StringWidth(mark), 1)) {
					if i == 0 {
						out = append(out, indent+c.muted(mark)+wl)
					} else {
						out = append(out, indent+strings.Repeat(" ", ansi.StringWidth(mark))+wl)
					}
				}
				continue
			}
			out = append(out, wrap(c.mdInline(l), w)...)
		}
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}
