// Package transcript draws an agent's transcript: the look chatview gives rux agent and the
// terminal UI's chats. It holds the palette, the transcript renderer and a few text helpers.
package transcript

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/termtext"
)

// The look: quiet greys, with the Rex icon's orange, pink and violet for accents.
var (
	Orange   = lipgloss.Color("#ff9a3c")
	Pink     = lipgloss.Color("#f472b6")
	Violet   = lipgloss.Color("#a78bfa")
	Accent   = Pink
	Green    = lipgloss.Color("#4ade80")
	Yellow   = lipgloss.Color("#facc15")
	Red      = lipgloss.Color("#f87171")
	Dim      = lipgloss.Color("244")
	Faint    = lipgloss.Color("239")
	Text     = lipgloss.Color("252")
	StDim    = lipgloss.NewStyle().Foreground(Dim)
	StFaint  = lipgloss.NewStyle().Foreground(Faint)
	StAccent = lipgloss.NewStyle().Foreground(Accent)
	StBold   = lipgloss.NewStyle().Bold(true).Foreground(Text)
	StText   = lipgloss.NewStyle().Foreground(Text)
)

// Renderer draws an agent's transcript, for chatview: rux agent and the terminal UI's chats.
type Renderer struct {
	Spin spinner.Model
	// ReadOnly leaves out the hint that esc interrupts a working agent.
	ReadOnly bool
	// Links looks up an agent link's card (ok is false while it isn't known yet); nil draws every
	// card unresolved. LinkSel is the focused card (-1: none) and Highlight an entry to mark (-1:
	// none): the message a link pointed at.
	Links func(ref string) (authapi.AgentLink, bool)
	// PRs looks up a pull request's card (prs.go); ok is false while it isn't known yet. nil draws
	// every PR card plain.
	PRs       func(repo string, number int) (authapi.PullRequest, bool)
	LinkSel   int
	Highlight int

	// Threads is the authority's threads, for an Agents roster (agents.go), and ProjectNames its
	// projects' names by id; nil Threads draws the roster as a hint of where to see it.
	Threads      func() []authapi.ThreadSummary
	ProjectNames map[string]string

	// Found is the links the last Render drew, in order; Offsets each entry's first line.
	Found   []Link
	Offsets []int
	uiEntry int    // the ui entry being drawn, -1 outside Render
	prefix  string // Render's zone prefix
	md      *glamour.TermRenderer
	mdWidth int
	cache   map[string]string
	// drawn is each entry as the last Render drew it, by index. An entry is redrawn only when what
	// it's drawn from changes, so a frame of a long transcript (a spinner tick, a new event) is
	// mostly lookups.
	drawn    []drawnEntry
	drawnGen int               // themeGen the entries were drawn in
	prCards  map[string]string // PR cards as drawn, by what they show
}

// drawnEntry is an entry as Render drew it, and what it was drawn from.
type drawnEntry struct {
	key   drawKey
	block string
	links []Link
	prs   []authapi.PRSpan
}

// drawKey is everything an entry's block depends on besides the palette (themeGen).
type drawKey struct {
	e      harness.Entry
	w      int
	open   bool
	prefix string
	live   bool   // the last entry of a working turn: text streams, thinking shows "thinking…"
	reply  bool   // a text that ends its turn: it carries its time
	spin   string // a running tool's spinner frame
	day    string // today: a stamp shows the time today, and the date before
}

// New makes a renderer.
func New() *Renderer {
	sp := spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(lipgloss.NewStyle().Foreground(Pink)))
	return &Renderer{Spin: sp, cache: map[string]string{}, LinkSel: -1, Highlight: -1, uiEntry: -1}
}

func (t *Renderer) markdown(s string, width int) string {
	if t.md == nil || t.mdWidth != width {
		style := styles.DarkStyleConfig
		zero := uint(0)
		style.Document.Margin = &zero
		style.Document.BlockPrefix, style.Document.BlockSuffix = "", ""
		style.Code.Prefix, style.Code.Suffix = "", ""
		t.md, _ = glamour.NewTermRenderer(glamour.WithStyles(style), glamour.WithWordWrap(max(width, 20)))
		t.mdWidth, t.cache = width, map[string]string{}
	}
	if out, ok := t.cache[s]; ok {
		return out
	}
	// Agents write the text: it's cleaned of terminal control sequences before glamour styles it.
	text := termtext.Clean(s)
	out := text
	if r, err := t.md.Render(text); err == nil {
		out = strings.Trim(r, "\n")
	}
	t.cache[s] = out
	return out
}

// Markdown renders s as markdown wrapped to width, the way messages are drawn.
func (t *Renderer) Markdown(s string, width int) string { return t.markdown(s, width) }

// Render draws snap at width w. expandAll shows everything; expanded opens single tool
// calls by index. Tool calls are marked as zones prefix+index, so a click can open them, and
// agent links as LinkZone(prefix, n).
func (t *Renderer) Render(snap harness.Snapshot, w int, expandAll bool, expanded map[int]bool, prefix string) string {
	var out []string
	t.Found, t.Offsets = nil, make([]int, len(snap.Entries))
	t.prefix = prefix
	defer func() { t.uiEntry = -1 }()
	line := 0 // where the next block starts
	bar := lipgloss.NewStyle().Foreground(Pink).Render("▌")
	if t.drawnGen != themeGen {
		t.drawn, t.drawnGen = nil, themeGen
	}
	if len(t.drawn) > len(snap.Entries) {
		t.drawn = t.drawn[:len(snap.Entries)]
	}
	day := time.Now().Format("2006-01-02")
	for i, e := range snap.Entries {
		t.Offsets[i] = line
		t.uiEntry = -1
		block, links, prs := t.draw(snap, i, e, w, expandAll || expanded[i], prefix, day)
		if block == "" && len(links) == 0 && len(prs) == 0 {
			continue
		}
		if len(links) > 0 {
			var cards []string
			at := line
			if block != "" {
				at += strings.Count(block, "\n") + 1
			}
			for _, l := range links {
				l.Entry, l.Line = i, at
				var info authapi.AgentLink
				known := false
				if t.Links != nil {
					info, known = t.Links(l.Ref)
				}
				c := t.Card(l, info, known, w-2, len(t.Found) == t.LinkSel, LinkZone(prefix, len(t.Found)))
				cards = append(cards, c)
				at += strings.Count(c, "\n") + 1
				t.Found = append(t.Found, l)
			}
			card := HangIndent(strings.Join(cards, "\n"), "  ", "  ")
			if block == "" {
				block = card
			} else {
				block += "\n" + card
			}
		}
		if len(prs) > 0 {
			cards := make([]string, len(prs))
			for j, p := range prs {
				cards[j] = t.prCard(p, w-2)
			}
			card := HangIndent(strings.Join(cards, "\n"), "  ", "  ")
			if block == "" {
				block = card
			} else {
				block += "\n" + card
			}
		}
		if i == t.Highlight {
			block = HangIndent(block, bar, bar)
		}
		out = append(out, block)
		line += strings.Count(block, "\n") + 2
	}
	switch {
	case snap.Status == harness.Working:
		detail := Truncate(cmp.Or(snap.Detail, "working"), max(w-24, 10))
		hint := ""
		if !t.ReadOnly {
			hint = StFaint.Render("  esc to interrupt")
		}
		out = append(out, t.Spin.View()+" "+StDim.Render(detail)+hint)
	case snap.Status == harness.Starting:
		out = append(out, t.Spin.View()+" "+StDim.Render(Truncate(cmp.Or(snap.Detail, "starting"), max(w-4, 10))))
	}
	return strings.Join(out, "\n\n") + "\n"
}

// draw is entry i's block, links and pull requests: as drawn before when nothing it depends on
// changed.
func (t *Renderer) draw(snap harness.Snapshot, i int, e harness.Entry, w int, open bool, prefix, day string) (string, []Link, []authapi.PRSpan) {
	if e.Kind == "ui" {
		// A ui block's agent links count themselves into Found as it draws: drawn afresh.
		t.uiEntry = i
		t.keep(i, drawnEntry{})
		return t.entry(snap, i, e, w, open, prefix), entryLinks(e), nil
	}
	k := drawKey{e: e, w: w, open: open, prefix: prefix, day: day,
		live: snap.Status == harness.Working && i == len(snap.Entries)-1}
	switch {
	case e.Kind == "text":
		k.reply = isReply(snap, i)
	case e.Kind == "tool" && e.Running:
		k.spin = t.Spin.View()
	}
	if i < len(t.drawn) && t.drawn[i].key == k {
		return t.drawn[i].block, t.drawn[i].links, t.drawn[i].prs
	}
	d := drawnEntry{key: k, block: t.entry(snap, i, e, w, open, prefix), links: entryLinks(e), prs: entryPRs(e)}
	t.keep(i, d)
	return d.block, d.links, d.prs
}

// keep stores entry i as drawn.
func (t *Renderer) keep(i int, d drawnEntry) {
	if i < len(t.drawn) {
		t.drawn[i] = d
	} else {
		t.drawn = append(t.drawn, d)
	}
}

// entry draws entry i, or "" for nothing.
func (t *Renderer) entry(snap harness.Snapshot, i int, e harness.Entry, w int, open bool, prefix string) string {
	last := i == len(snap.Entries)-1
	switch e.Kind {
	case "user":
		from := cmp.Or(e.From, "you")
		body := WrapText(e.Text, w-4)
		if from == "you" {
			files := attachedLines(e.Files, w)
			if e.Queued { // sent, not yet handed to the agent
				return StDim.Render(HangIndent(body, "❯ ", "  ")) + files + "\n" + StFaint.Render("  sent · waiting for the agent")
			}
			return StText.Render(HangIndent(body, StAccent.Render("❯ "), "  ")) + files + stampLine(e.At)
		}
		if workerRef.MatchString(e.Text) && !open { // a worker's news: one line, then its card; a click opens the rest
			first, _, _ := strings.Cut(e.Text, "\n")
			first, _, _ = strings.Cut(first, ". Its last message")
			body = WrapText(workerHead.ReplaceAllString(first, ""), w-4)
		}
		if !open && strings.Count(body, "\n") > 10 {
			body = strings.Join(strings.Split(body, "\n")[:10], "\n") + "\n" + StFaint.Render("…")
		}
		head := StDim.Render("◂ " + from)
		if !e.At.IsZero() {
			head += StFaint.Render(" · " + Stamp(e.At, time.Now()))
		}
		if !open {
			head = zone.Mark(fmt.Sprintf("%s%d", prefix, i), head)
		}
		return head + "\n" + StText.Render(HangIndent(body, "  ", "  "))
	case "text":
		text := strings.TrimSpace(authapi.StripLinks(e.Text))
		if text == "" {
			return ""
		}
		var body string
		if last && snap.Status == harness.Working {
			body = WrapText(text, w-2) // still streaming
		} else {
			body = t.textWithWidgets(text, w-2)
		}
		out := HangIndent(strings.TrimLeft(body, " "), "  ", "  ")
		if isReply(snap, i) {
			out += stampLine(e.At)
		}
		return out
	case "thinking":
		text := strings.TrimSpace(e.Text)
		if text == "" {
			if last && snap.Status == harness.Working {
				return StDim.Italic(true).Render("  thinking…")
			}
			return ""
		}
		body := WrapText(text, w-4)
		if !open {
			lines := strings.Split(body, "\n")
			if len(lines) > 2 {
				body = "… " + strings.Join(lines[len(lines)-2:], "\n")
			}
		}
		return zone.Mark(fmt.Sprintf("%s%d", prefix, i), StFaint.Italic(true).Render(HangIndent(body, "  ", "  ")))
	case "tool":
		dot := lipgloss.NewStyle().Foreground(Green).Render("●")
		switch {
		case e.Running:
			dot = t.Spin.View()
		case e.IsError:
			dot = lipgloss.NewStyle().Foreground(Red).Render("●")
		}
		label := strings.ReplaceAll(e.Label, "\n", " ")
		if lw := w - lipgloss.Width(e.Tool) - 8; lipgloss.Width(label) > lw && lw > 10 && !open {
			label = Truncate(label, lw)
		}
		head := dot + " " + StBold.Render(e.Tool) + " " + StDim.Render(label)
		line := zone.Mark(fmt.Sprintf("%s%d", prefix, i), head)
		if !e.Running {
			res := strings.TrimRight(e.Result, "\n")
			lines := strings.Split(res, "\n")
			show := 3
			if open {
				show = 400
			}
			more := ""
			if len(lines) > show {
				more = StFaint.Render(fmt.Sprintf("… %d more lines, click to open", len(lines)-show))
				lines = lines[:show]
			}
			for j := range lines {
				if !open {
					lines[j] = Truncate(lines[j], w-8)
				}
			}
			st := StDim
			if e.IsError {
				st = lipgloss.NewStyle().Foreground(Red)
			}
			body := st.Render(strings.Join(lines, "\n"))
			if open {
				body = st.Render(WrapText(strings.Join(lines, "\n"), w-6))
			}
			if more != "" {
				body += "\n" + more
			}
			if strings.TrimSpace(res) != "" {
				line += "\n" + HangIndent(body, StFaint.Render("  └ "), "    ")
			}
		}
		return line
	case "ui":
		head := StAccent.Render("◆ ") + StDim.Render(cmp.Or(e.Label, "ui"))
		switch {
		case e.Result != "":
			head += "  " + lipgloss.NewStyle().Foreground(Green).Render("✓ answered: "+e.Result)
		case e.Ask:
			head += "  " + lipgloss.NewStyle().Foreground(Yellow).Render("? waiting for your answer") + StFaint.Render(" · answer in the web app, or reply here")
		}
		return zone.Mark(fmt.Sprintf("%s%d", prefix, i), head) + "\n" + HangIndent(t.UI(e.Text, w-2, open), "  ", "  ")
	case "note":
		return StFaint.Render(HangIndent(WrapText(e.Text, w-4), "  · ", "    "))
	case "error":
		return lipgloss.NewStyle().Foreground(Red).Render(HangIndent(WrapText(e.Text, w-4), "  ✗ ", "    "))
	}
	return ""
}

// WrapText wraps s to w columns.
func WrapText(s string, w int) string {
	return lipgloss.NewStyle().Width(max(w, 10)).Render(s)
}

// HangIndent prefixes the first line of s with first and the others with rest.
func HangIndent(s, first, rest string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		if i == 0 {
			lines[i] = first + lines[i]
		} else {
			lines[i] = rest + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

// Truncate cuts s to w columns, ending in … when it cut.
func Truncate(s string, w int) string {
	if w <= 1 || lipgloss.Width(s) <= w {
		return s
	}
	return ansi.Truncate(s, w, "…")
}

// Opens reports whether a click on the entry opens it: tool calls, thinking and messages
// from other agents. Render marks these as zones.
func Opens(e harness.Entry) bool {
	return e.Kind == "tool" || e.Kind == "thinking" || e.Kind == "ui" || (e.Kind == "user" && e.From != "you" && e.From != "")
}

// Stamp is when a message was posted: the time today, with the date before that.
func Stamp(at, now time.Time) string {
	at = at.Local()
	switch {
	case at.Format("2006-01-02") == now.Local().Format("2006-01-02"):
		return at.Format("3:04 PM")
	case at.Year() == now.Year():
		return at.Format("Jan 2, 3:04 PM")
	}
	return at.Format("Jan 2 2006, 3:04 PM")
}

// stampLine is a message's time on a faint line of its own under it, or "" without one.
func stampLine(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return "\n" + StFaint.Render("  "+Stamp(at, time.Now()))
}

// attachedLines are a message's attachments (Entry.Files) under it, a line each, or "".
func attachedLines(files string, w int) string {
	if files == "" {
		return ""
	}
	var b strings.Builder
	for _, f := range strings.Split(files, "\n") {
		b.WriteString("\n  " + StAccent.Render("▤ ") + StDim.Render(Truncate(f, max(w-6, 8))))
	}
	return b.String()
}

// isReply is whether text entry i ends its turn: no more text before the next message, and the
// turn isn't still going.
func isReply(snap harness.Snapshot, i int) bool {
	for _, e := range snap.Entries[i+1:] {
		switch e.Kind {
		case "text":
			return false
		case "user":
			return true
		}
	}
	return snap.Status != harness.Working
}
