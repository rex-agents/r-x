package kit

// Watching things: Dashboard (3), Diff viewer (7), Log stream (11), Process monitor (15),
// Markdown (24), Heatmap (25) and the Status line (27).

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Stat is a dashboard card: a label, a value in a tone, and a line under it.
type Stat struct {
	Label, Value, Tone, Sub string
}

// Bar is a labelled bar: a count against the most, or a percentage.
type Bar struct {
	Label string
	Frac  float64
	Value string    // the number after the bar
	Tone  string    // default good
	Spark []float64 // draws a sparkline instead of a bar
}

// Bars is a titled list of bars (threads by project, a host's meters).
type Bars struct {
	Title, Right string
	Bars         []Bar
	LabelW, BarW int
	Gap          int // spaces between the bar and its value (default 1)
}

// Render draws the bars w wide.
func (b Bars) Render(s Style, w int) []string {
	var out []string
	if b.Title != "" || b.Right != "" {
		out = append(out, Spread(s.Muted(b.Title), s.Muted(b.Right), w))
	}
	lw := cmpInt(b.LabelW, 17)
	bw := cmpInt(b.BarW, 24)
	gap := strings.Repeat(" ", cmpInt(b.Gap, 1))
	for _, x := range b.Bars {
		label := Pad(s.Muted(x.Label), lw)
		if W(x.Label) >= lw {
			label = s.Muted(x.Label) + " "
		}
		if x.Spark != nil {
			out = append(out, label+s.Good(Fit(Spark(x.Spark), bw))+gap+x.Value)
			continue
		}
		out = append(out, label+s.Meter(x.Frac, bw, cmpOr(x.Tone, "good"))+gap+x.Value)
	}
	return Block(out, w, -1)
}

// Dashboard is the cards along the top and bars under them (3).
type Dashboard struct {
	Stats []Stat
	Left  Bars
	Right Bars
}

// Render draws the dashboard w wide.
func (d Dashboard) Render(s Style, w int) []string {
	n := max(len(d.Stats), 1)
	cw := (w - 2*(n-1)) / n
	var cards [][]string
	var widths []int
	for _, st := range d.Stats {
		tone := cmpOr(st.Tone, "strong")
		body := []string{s.Muted(strings.ToUpper(st.Label)), s.Tone(tone, st.Value), s.Muted(st.Sub)}
		cards = append(cards, s.Box("", body, cw, "", ""))
		widths = append(widths, cw)
	}
	out := append(Side(cards, widths, 2), "")
	lw := w * 45 / 100
	out = append(out, Side([][]string{d.Left.Render(s, lw), d.Right.Render(s, w-lw-4)}, []int{lw, w - lw - 4}, 4)...)
	return Block(out, w, -1)
}

// DiffLine is a line of one side of a diff: its number ("" for a wrapped line), its text, and
// whether it's removed (left) or added (right).
type DiffLine struct {
	N       string
	Text    string
	Changed bool
}

// Diff is two versions side by side (7).
type Diff struct {
	Path, Summary string
	Left, Right   string // the sides' titles: "main", "working tree"
	L, R          []DiffLine
	Hints         []string
}

// Render draws the diff w wide.
func (d Diff) Render(s Style, w int) []string {
	out := []string{s.Strong(d.Path) + "  " + s.Muted(d.Summary), ""}
	hw := w / 2
	side := func(lines []DiffLine, tone string, sw int) []string {
		var body []string
		for _, l := range lines {
			txt := Pad(l.N, 2) + "  " + l.Text
			if l.Changed {
				body = append(body, s.Tone(tone, Fit(txt, sw-4)))
			} else {
				body = append(body, s.Muted(Pad(l.N, 2))+"  "+l.Text)
			}
		}
		return body
	}
	rows := max(len(d.L), len(d.R))
	l := s.Box(d.Left, Block(side(d.L, "bad", hw), hw-4, rows), hw, "", "")
	r := s.Box(d.Right, Block(side(d.R, "good", w-hw), w-hw-4, rows), w-hw, "", "")
	out = append(out, Side([][]string{l, r}, []int{hw, w - hw}, 0)...)
	if len(d.Hints) > 0 {
		out = append(out, s.Hints(d.Hints, 2))
	}
	return Block(out, w, -1)
}

// LogLine is a line of a log.
type LogLine struct {
	Time, Level, Source, Text string
	Agent                     bool // the source is the lead (info in the accent)
}

// Logs is a live log (11): the filter, whether it follows, and the lines.
type Logs struct {
	Filters   []string
	Following bool
	Lines     []LogLine
	SourceW   int
}

// Render draws the log w wide.
func (g Logs) Render(s Style, w int) []string {
	head := s.Muted("filter:")
	for _, f := range g.Filters {
		head += " " + s.Accent(f)
	}
	if g.Following {
		head += "   " + s.Muted("│  following ● live")
	}
	out := []string{head, s.Rule(w)}
	sw := cmpInt(g.SourceW, 11)
	for _, l := range g.Lines {
		lv := Pad(l.Level, 5)
		switch {
		case l.Level == "error":
			lv = s.Bad(lv)
		case l.Level == "warn":
			lv = s.Warn(lv)
		case l.Agent:
			lv = s.Accent(lv)
		default:
			lv = s.Good(lv)
		}
		out = append(out, s.Muted(l.Time)+" "+lv+" "+s.Muted(Pad(l.Source, sw))+l.Text)
	}
	return Block(out, w, -1)
}

// Top is the process monitor (15): the host's meters on one line, then the agents' table.
type Top struct {
	CPU, Mem float64
	Summary  string
	Table    Table
	Hints    []string
}

// Render draws the monitor w wide.
func (t Top) Render(s Style, w int) []string {
	head := s.Muted("cpu") + " " + s.Meter(t.CPU, 30, "good") + fmt.Sprintf(" %.0f%%", t.CPU*100) + "   " +
		s.Muted("mem") + " " + s.Meter(t.Mem, 30, "accent") + fmt.Sprintf(" %.0f%%", t.Mem*100) + "   " + s.Muted(t.Summary)
	out := []string{Trunc(head, w), ""}
	tb := t.Table
	tb.HeadSel, tb.NoRule, tb.Cursor = true, true, -1
	out = append(out, tb.Render(s, w)...)
	if len(t.Hints) > 0 {
		out = append(out, "", s.Hints(t.Hints, 2))
	}
	return Block(out, w, -1)
}

// Markdown draws a little markdown (24): # headings, paragraphs (wrapped, **bold** strong,
// `code` in the accent), fenced code behind a rule, and • bullets.
func (s Style) Markdown(src string, w int) []string {
	var out []string
	code := false
	var para []string
	flush := func() {
		if len(para) > 0 {
			out = append(out, Wrap(s.inline(strings.Join(para, " ")), w)...)
			para = nil
		}
	}
	for _, l := range strings.Split(src, "\n") {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "```"):
			flush()
			code = !code
		case code:
			out = append(out, s.Dim("│")+" "+s.codeLine(l))
		case strings.HasPrefix(t, "#"):
			flush()
			out = append(out, s.Strong(t))
		case strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* "):
			flush()
			out = append(out, Wrap(s.Muted("•")+" "+s.inline(t[2:]), w)...)
		case t == "":
			flush()
			out = append(out, "")
		default:
			para = append(para, t)
		}
	}
	flush()
	return Block(out, w, -1)
}

// inline styles **strong** and `code` spans.
func (s Style) inline(x string) string {
	var sb strings.Builder
	for {
		i := strings.IndexAny(x, "*`")
		if i < 0 {
			sb.WriteString(x)
			return sb.String()
		}
		delim := "`"
		if strings.HasPrefix(x[i:], "**") {
			delim = "**"
		} else if x[i] == '*' {
			sb.WriteString(x[:i+1])
			x = x[i+1:]
			continue
		}
		j := strings.Index(x[i+len(delim):], delim)
		if j < 0 {
			sb.WriteString(x)
			return sb.String()
		}
		sb.WriteString(x[:i])
		in := x[i+len(delim) : i+len(delim)+j]
		if delim == "**" {
			sb.WriteString(s.Strong(in))
		} else {
			sb.WriteString(s.Accent(in))
		}
		x = x[i+2*len(delim)+j:]
	}
}

// codeLine colors a line of code a little: quoted strings in warning, the first word in purple
// when it's a keyword.
func (s Style) codeLine(l string) string {
	keywords := map[string]bool{"workspace": true, "import": true, "export": true, "const": true, "return": true, "func": true, "from": true, "function": true}
	f := strings.Fields(l)
	if len(f) > 0 && keywords[f[0]] {
		i := strings.Index(l, f[0])
		l = l[:i] + s.fg(purple).Render(f[0]) + l[i+len(f[0]):]
	}
	if a := strings.Index(l, `"`); a >= 0 {
		if b := strings.Index(l[a+1:], `"`); b >= 0 {
			l = l[:a] + s.Warn(l[a:a+b+2]) + l[a+b+2:]
		}
	}
	return l
}

// Heatmap is activity by weekday and week (25): ░▒▓█ by how busy, · for none.
type Heatmap struct {
	Title, Range string
	Rows         []string    // the rows' labels ("Mon")
	Values       [][]float64 // per row, per week: 0-1
	Summary      string
}

// Render draws the heatmap w wide.
func (h Heatmap) Render(s Style, w int) []string {
	out := []string{s.Strong(h.Title) + " " + s.Muted("· "+h.Range), ""}
	for i, lab := range h.Rows {
		l := s.Muted(Pad(lab, 3)) + " "
		if i < len(h.Values) {
			for _, v := range h.Values[i] {
				l += s.heatCell(v) + " "
			}
		}
		out = append(out, l)
	}
	out = append(out, "", s.Muted("less")+" "+s.heatCell(0)+" "+s.heatCell(0.2)+" "+s.heatCell(0.5)+" "+s.heatCell(0.7)+" "+s.heatCell(1)+" "+s.Muted("more")+"     "+s.Muted(h.Summary))
	return Block(out, w, -1)
}

func (s Style) heatCell(v float64) string {
	switch {
	case v <= 0:
		return s.Dim("·")
	case v < 0.35:
		return s.Good("░")
	case v < 0.6:
		return s.Good("▒")
	case v < 0.85:
		return s.Good("▓")
	}
	return s.GoodBold("█")
}

// StatusLine is the bottom bar (27): the mode, the agent path, the branch and folder, what
// needs you, tokens and the host, on one line.
type StatusLine struct {
	Mode   string // "NORMAL"
	Path   []PathPart
	Branch string // "feat/splitview ±2"
	Folder string
	Needs  int
	Tokens string // "48k tok"
	Host   string
}

// PathPart is an agent in the status line's path.
type PathPart struct{ Role, Status, Name, Tag string }

// Render draws the status line w wide.
func (l StatusLine) Render(s Style, w int) string {
	left := ""
	if l.Mode != "" {
		left = s.Sel(" " + l.Mode + " ")
	}
	for i, p := range l.Path {
		switch {
		case i == 0:
			left += s.GoodBold(" "+StatusGlyph("working")+" "+p.Name+" ") + " "
			continue
		case i > 1:
			left += " " + s.Muted("›") + " "
		}
		left += s.Mark(p.Role, p.Status, p.Tag)
		if p.Tag == "" {
			left += " " + s.Good(p.Name)
		}
	}
	var mid []string
	if l.Branch != "" {
		mid = append(mid, l.Branch)
	}
	if l.Folder != "" {
		mid = append(mid, l.Folder)
	}
	if len(mid) > 0 {
		left += " " + s.Muted("│ "+strings.Join(mid, " │ "))
	}
	right := ""
	if l.Needs > 0 {
		right = s.Warn(fmt.Sprintf("? %d", l.Needs)) + "  "
	}
	right += s.Muted(strings.Join(nonEmpty(l.Tokens, l.Host), " · "))
	return Spread(left, right, w)
}

func nonEmpty(xs ...string) []string {
	var out []string
	for _, x := range xs {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

// purple is code keywords' color (the themes have no role for it).
var purple = lipgloss.CompleteColor{TrueColor: "#C9A3FF", ANSI256: "183", ANSI: "5"}
