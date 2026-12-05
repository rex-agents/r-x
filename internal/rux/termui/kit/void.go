package kit

// The void: what bare rux tui-next shows (TUIVoid.dc.html, TUIVoidCompact.dc.html). The
// terminal's home: your lead's presence, a composer to message your agents, suggestions to run
// with 1–9, and @ to pick a workspace. On a big terminal your agents orbit it: managers (◆ and
// their project's tag) and working threads on two rings of dots. At 80×24 the rings go.

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"
)

// Suggestion is something to ask, and the workspace it's about ("" for none).
type Suggestion struct{ Text, Workspace string }

// DefaultSuggestions are the void's suggestions when the host has none of its own.
var DefaultSuggestions = []Suggestion{
	{"What changed in my folders today?", ""},
	{"Review the open PRs", "Code"},
	{"Why did the last build fail?", "Messages"},
	{"Summarize what my threads did today", "Team"},
	{"Update the docs for the last PR", "Wiki"},
	{"Turn today’s notes into tasks", "Notebook"},
	{"Add a folder as a new project", ""},
	{"Connect an MCP server", ""},
	{"Show threads waiting on me", ""},
}

// Body is an agent orbiting the void.
type Body struct {
	Role, Status string
	Tag          string // a manager's tag ("rx")
	Name         string // a thread's name, muted after its mark ("splitview"); "" for none
}

// Space is a workspace @ can pick.
type Space struct {
	Name  string
	Glyph string // its two-letter tile ("CD"); "" derives one from the name
	Desc  string
}

// Notice is a line at the bottom of the void: what needs you, what failed.
type Notice struct {
	Status string // "waiting" (the label in warning), "failed" (the glyph in danger)
	Label  string // "1 decision", "docs build failed"
	Detail string // muted after it ("rox-macos manager")
	Key    string // the key that opens it ("ctrl+k")
}

// Void is the void's state.
type Void struct {
	Host, Version string // the authority and the workspace version, at the top right

	Presence string // the lead's state ("Awake")
	Detail   string // what it's doing ("watching 3 folders, 4 services")
	Short    string // Detail at 80×24 ("3 folders, 4 services"); "" uses Detail

	Value   string // what's typed
	Chip    string // the workspace the message is for (picked with @)
	Focused bool

	Suggestions []Suggestion
	Pick        int // the highlighted suggestion

	Spaces []Space // what @ offers
	Active int     // the highlighted workspace while @ is open

	Bodies  []Body
	Notices []Notice
}

var atQuery = regexp.MustCompile(`(^|\s)@(\S*)$`)

// Query is what follows an @ being typed, and whether one is (the autocomplete is open).
func (v Void) Query() (string, bool) {
	m := atQuery.FindStringSubmatch(v.Value)
	if m == nil {
		return "", false
	}
	return m[2], true
}

// Matches are the workspaces the @ query matches, in order.
func (v Void) Matches() []Space {
	q, _ := v.Query()
	var out []Space
	for _, s := range v.Spaces {
		if strings.Contains(strings.ToLower(s.Name), strings.ToLower(q)) {
			out = append(out, s)
		}
	}
	return out
}

// WithoutQuery is Value with the @query being typed taken out (picking or closing it).
func (v Void) WithoutQuery() string {
	return atQuery.ReplaceAllString(v.Value, "$1")
}

// Glyph is a workspace's two-letter tile: the initials of two words, else the first letter and
// the next consonant ("Code": CD).
func Glyph(name string) string {
	f := strings.Fields(name)
	if len(f) >= 2 {
		return strings.ToUpper(string([]rune(f[0])[:1]) + string([]rune(f[1])[:1]))
	}
	r := []rune(name)
	if len(r) == 0 {
		return "··"
	}
	out := []rune{unicode.ToUpper(r[0])}
	for _, c := range r[1:] {
		if unicode.IsLetter(c) && !strings.ContainsRune("aeiouyAEIOUY", c) {
			out = append(out, unicode.ToUpper(c))
			break
		}
	}
	if len(out) < 2 && len(r) > 1 {
		out = append(out, unicode.ToUpper(r[1]))
	}
	return string(out)
}

// Compact reports whether a w×h void is the 80×24 one: no orbits, a shorter line.
func Compact(w, h int) bool { return w < 100 || h < 30 }

// agentLine is what the presence box says: the lead's state, or that it's listening.
func (v Void) agentLine(compact bool) string {
	_, open := v.Query()
	switch {
	case open:
		return "Listening · pick a workspace"
	case strings.TrimSpace(v.Value) != "" && v.Chip != "":
		return "Listening · in " + v.Chip
	case strings.TrimSpace(v.Value) != "":
		return "Listening…"
	case v.Chip != "":
		return "Ready in " + v.Chip
	}
	d := v.Detail
	if compact && v.Short != "" {
		d = v.Short
	}
	return strings.Join(nonEmpty(cmpOr(v.Presence, "Awake"), d), " · ")
}

// overlay is styled text placed at a column of a row.
type overlay struct {
	x    int
	text string
}

// Render draws the void at w×h.
func (v Void) Render(s Style, w, h int) []string {
	compact := Compact(w, h)
	rows := make([][]overlay, h)
	put := func(y, x int, text string) {
		if y >= 0 && y < h && x >= 0 && x < w {
			rows[y] = append(rows[y], overlay{x, Trunc(text, w-x)})
		}
	}
	center := func(y int, text string) { put(y, max((w-W(text))/2, 0), text) }

	// The top bar.
	put(0, 1, s.Sel(" rux ")+" "+s.Muted("next"))
	right := s.Mark(RoleLead, "", "") + " " + s.Muted(strings.Join(nonEmpty(v.Host, v.Version), " · "))
	put(0, max(w-W(right)-1, 0), right)

	ct := h/2 - 6 // the composer's top row
	if compact {
		ct = h/2 - 4
	}
	// The presence box.
	who := s.Mark(RoleLead, "", "") + " " + s.Strong("Your agent")
	line := v.agentLine(compact)
	if compact {
		who += s.Muted(" · " + line)
	} else {
		who += "  " + s.Muted(line)
	}
	for i, l := range s.Box("", []string{who}, min(W(who)+4, w-2), "", "") {
		center(ct-4+i, l)
	}
	// The composer.
	cw := min(92, w-8)
	ph := "Ask anything, or type @ for a workspace"
	if v.Chip != "" {
		ph = "Ask " + v.Chip + "…"
	}
	for i, l := range (Composer{Value: v.Value, Chip: v.Chip, Placeholder: ph, Focused: v.Focused, Hint: "ctrl+k", Tone: "accent"}).Render(s, cw) {
		center(ct+i, l)
	}

	// The bottom: what needs you, then the keys.
	notices := v.Notices
	if compact && len(notices) > 1 {
		notices = notices[:1]
	}
	if len(notices) > 2 {
		notices = notices[:2]
	}
	ind := 2
	if compact {
		ind = 1
	}
	for i, n := range notices {
		put(h-1-len(notices)+i, ind, s.notice(n))
	}
	hints := "⏎ ask   ↑↓ pick   1–9 run a suggestion   @ open a workspace   ctrl+k palette   alt+1–9 workspaces   ctrl+e design   q quit"
	if compact || w < 130 {
		hints = "⏎ ask  ↑↓ pick  1–9 run  @ workspace  ctrl+k palette  q quit"
	}
	put(h-1, 1, s.Muted(hints))

	// Under the composer: the @ list, or the suggestions.
	top := ct + 4
	room := h - top - len(notices) - 1 - 4
	if _, open := v.Query(); open {
		for i, l := range v.spaceList(s, cw, max(h-top-len(notices)-2, 4)) {
			center(top+i, l)
		}
	} else {
		n := min(len(v.Suggestions), 9, max(room, 0))
		for i := 0; i < n; i++ {
			center(top+i, v.suggestion(s, i, n, compact))
		}
	}

	var dots [][]rune
	if !compact {
		dots = v.orbits(w, h, ct+2)
		v.place(s, rows, w, h, ct+2)
	}
	out := make([]string, h)
	for y := range out {
		out[y] = compose(s, rows[y], dots, y, w)
	}
	return out
}

// notice draws a line of what needs you.
func (s Style) notice(n Notice) string {
	var l string
	if n.Status == "waiting" {
		l = s.Warn(StatusGlyph(n.Status) + " " + n.Label)
	} else {
		l = s.Status(n.Status, "") + " " + s.Muted(n.Label)
	}
	switch {
	case n.Detail != "" && n.Key != "":
		l += s.Muted(" · "+n.Detail+" · ") + s.Strong(n.Key)
	case n.Detail != "":
		l += s.Muted(" · " + n.Detail)
	case n.Key != "":
		l += s.Muted(" · ") + s.Strong(n.Key)
	}
	return l
}

// suggestion draws suggestion i of n: the picked one on the selection fill, the rest fading
// with distance (text, then muted, then dim), the last cut short.
func (v Void) suggestion(s Style, i, n int, compact bool) string {
	sg := v.Suggestions[i]
	text, ws := sg.Text, sg.Workspace
	if compact && i >= 4 {
		ws = ""
	}
	if i == n-1 && n >= 6 {
		text = Trunc(text, max(W(text)*2/3, 8))
		ws = ""
	}
	num := fmt.Sprint(i + 1)
	if i == v.Pick {
		l := " " + num + "  " + text
		if ws != "" {
			l += "  @" + ws
		}
		return s.Sel(l + " ")
	}
	tone, wsTone := "text", "accent"
	switch {
	case i >= 6:
		tone, wsTone = "dim", "dim"
	case i >= 3:
		tone, wsTone = "muted", "dim"
	}
	l := s.Dim(num+"  ") + s.Tone(tone, text)
	if ws != "" {
		l += s.Tone(wsTone, "  @"+ws)
	}
	return l
}

// spaceList is the @ autocomplete, as an inline list under the composer: the workspaces the
// query matches (its letters in the accent), the highlighted one on the selection fill with ↵,
// or a way to make a new one.
func (v Void) spaceList(s Style, w, h int) []string {
	q, _ := v.Query()
	ms := v.Matches()
	iw := w - 4
	var body []string
	nw := 12
	for _, m := range ms {
		nw = max(nw, W(m.Name)+3)
	}
	room := max(h-3, 1)
	start := 0
	if v.Active >= room {
		start = v.Active - room + 1
	}
	for i := start; i < len(ms) && i < start+room; i++ {
		m := ms[i]
		g := cmpOr(m.Glyph, Glyph(m.Name))
		if i == v.Active {
			body = append(body, s.Sel(Spread(" "+g+"  "+Pad(m.Name, nw)+Trunc(m.Desc, iw-nw-10), "↵ ", iw)))
			continue
		}
		body = append(body, " "+s.Muted(g)+"  "+Pad(highlight(s, m.Name, q), nw)+s.Muted(Trunc(m.Desc, iw-nw-10)))
	}
	if len(ms) == 0 {
		body = append(body, " "+s.Muted("No workspace matches “"+q+"”"))
		label := " +   New workspace"
		if q != "" {
			label += " “" + q + "”"
		}
		body = append(body, s.Sel(Spread(label+"…", "↵ ", iw)))
	}
	body = append(body, s.Muted(" ↑↓ move · ↵ open · esc close"))
	return s.Box("Workspaces", body, w, "", "muted")
}

// ---- the orbits ----

// ring is an ellipse of dots around the composer.
type ring struct{ rx, ry float64 }

func rings(w, h, cy int) []ring {
	ry := float64(min(cy, h-6-cy))
	return []ring{{float64(w) * 0.42, ry}, {float64(w) * 0.27, ry * 0.7}, {float64(w) * 0.345, ry * 0.85}}
}

// orbits is the rings' dots: a grid of runes, 0 where there's none.
func (v Void) orbits(w, h, cy int) [][]rune {
	g := make([][]rune, h)
	for i := range g {
		g[i] = make([]rune, w)
	}
	cx := float64(w) / 2
	for _, r := range rings(w, h, cy)[:2] {
		// The perimeter in cells, with rows counted twice (a cell is about twice as tall as wide).
		a, b := r.rx, r.ry*2
		p := math.Pi * (3*(a+b) - math.Sqrt((3*a+b)*(a+3*b)))
		n := int(p / 2.6)
		for k := 0; k < n; k++ {
			t := 2*math.Pi*float64(k)/float64(n) + 0.35*math.Sin(float64(k)*1.7)/float64(n)*6
			x := int(math.Round(cx + r.rx*math.Cos(t)))
			y := int(math.Round(float64(cy) + r.ry*math.Sin(t)))
			if y >= 0 && y < h-4 && x >= 0 && x < w {
				g[y][x] = '·'
			}
		}
	}
	return g
}

// place puts the bodies on the rings, where they don't cover the middle.
func (v Void) place(s Style, rows [][]overlay, w, h, cy int) {
	rs := rings(w, h, cy)
	cx := float64(w) / 2
	angles := []float64{205, 35, 330, 145, 300, 120, 60, 240}
	for i, b := range v.Bodies {
		if i >= len(angles) {
			break
		}
		r := rs[2]
		t := angles[i] * math.Pi / 180
		x := int(math.Round(cx + r.rx*math.Cos(t)))
		y := int(math.Round(float64(cy) + r.ry*math.Sin(t)))
		label := s.Mark(b.Role, b.Status, b.Tag)
		if b.Name != "" {
			label += " " + s.Muted(b.Name)
		}
		if math.Cos(t) < 0 {
			x -= W(label) - 1 // grow away from the middle
		}
		if y < 1 || y >= h-4 || x < 0 || x+W(label) > w || covered(rows[y], x-1, x+W(label)+1) {
			continue
		}
		rows[y] = append(rows[y], overlay{x, label})
	}
}

// near reports whether column x touches an overlay (dots keep a cell away from text).
func near(os []overlay, x int) bool {
	for _, o := range os {
		if x >= o.x-2 && x <= o.x+W(o.text)+1 {
			return true
		}
	}
	return false
}

func covered(os []overlay, a, b int) bool {
	for _, o := range os {
		if o.x < b && o.x+W(o.text) > a {
			return true
		}
	}
	return false
}

// compose draws a row: its overlays where they are, the rings' dots elsewhere.
func compose(s Style, os []overlay, dots [][]rune, y, w int) string {
	var sb strings.Builder
	x := 0
	for x < w {
		var hit *overlay
		for i := range os {
			if os[i].x == x {
				hit = &os[i]
				break
			}
		}
		if hit != nil && W(hit.text) > 0 {
			sb.WriteString(hit.text)
			x += W(hit.text)
			continue
		}
		// The run of plain cells up to the next overlay.
		end := w
		for _, o := range os {
			if o.x > x && o.x < end {
				end = o.x
			}
		}
		for ; x < end; x++ {
			if dots != nil && dots[y][x] != 0 && !near(os, x) {
				sb.WriteString(s.Dim(string(dots[y][x])))
			} else {
				sb.WriteByte(' ')
			}
		}
	}
	return Fit(sb.String(), w)
}
