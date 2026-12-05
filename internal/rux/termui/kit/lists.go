package kit

// Lists: Select (6), Table (9), Multi-select (10), Kanban (13), Agent states (14), Agent tree
// (21), Sources (26), Tabs (18) and the Command palette (4).

import (
	"fmt"
	"strings"
)

// Option is a row of a Select or Multi-select.
type Option struct {
	Label  string
	Detail string // muted, in a second column
	Status string // a status glyph before the label ("working", "waiting", ...); "" for none
	On     bool   // multi-select: checked
}

// Select is one choice from a list: › on the cursor's row (6).
type Select struct {
	Title   string
	Options []Option
	Cursor  int
	LabelW  int // the label column's width (0: the longest label + 2)
	Hints   []string
}

func labelWidth(opts []Option, w int) int {
	if w > 0 {
		return w
	}
	n := 0
	for _, o := range opts {
		n = max(n, W(o.Label))
	}
	return n + 2
}

// Render draws the select w wide.
func (x Select) Render(s Style, w int) []string {
	var out []string
	if x.Title != "" {
		out = append(out, s.Strong(x.Title), "")
	}
	lw := labelWidth(x.Options, x.LabelW)
	for i, o := range x.Options {
		if i == x.Cursor {
			out = append(out, s.Sel(Fit("› "+Pad(o.Label, lw)+o.Detail, min(w, 2+lw+W(o.Detail)+2))))
			continue
		}
		out = append(out, "  "+Pad(o.Label, lw)+s.Muted(o.Detail))
	}
	if len(x.Hints) > 0 {
		out = append(out, "", s.Hints(x.Hints, 2))
	}
	return Block(out, w, -1)
}

// MultiSelect is several choices from a list: [x] on the checked rows (10).
type MultiSelect struct {
	Title   string
	Options []Option
	Cursor  int
	LabelW  int
	Hints   []string
}

// Render draws the multi-select w wide.
func (x MultiSelect) Render(s Style, w int) []string {
	n := 0
	for _, o := range x.Options {
		if o.On {
			n++
		}
	}
	out := []string{Spread(s.Strong(x.Title), s.Muted(fmt.Sprintf("%d selected", n)), w), ""}
	lw := labelWidth(x.Options, x.LabelW)
	for i, o := range x.Options {
		box := "[ ]"
		if o.On {
			box = "[x]"
		}
		mark := ""
		if o.Status != "" {
			mark = StatusGlyph(o.Status) + " "
		}
		if i == x.Cursor {
			out = append(out, s.Sel(Pad("› "+box+" "+mark+Pad(o.Label, lw)+o.Detail, 2+4+W(mark)+lw+W(o.Detail)+2)))
			continue
		}
		bs := box
		if o.On {
			bs = s.Good(box)
		}
		if mark != "" {
			mark = s.Status(o.Status, "") + " "
		}
		out = append(out, "  "+bs+" "+mark+Pad(o.Label, lw)+s.Muted(o.Detail))
	}
	if len(x.Hints) > 0 {
		out = append(out, "", s.Hints(x.Hints, 2))
	}
	return Block(out, w, -1)
}

// Column is a table column.
type Column struct {
	Title string
	Width int  // 0: the rest of the row
	Right bool // right-aligned
}

// Cell is a table cell: text in a tone, or a status ("● working").
type Cell struct {
	Text   string
	Tone   string
	Status string // draws StatusGlyph(Status)+" "+Text in the status's tone
}

// Table is rows under a header, › on the cursor's row (9; the process monitor's too).
type Table struct {
	Columns  []Column
	Rows     [][]Cell
	Cursor   int  // -1: no cursor
	HeadSel  bool // the header on the selection fill (the process monitor)
	NoRule   bool // no rule under the header
	Footer   string
	FooterR  string
	Indent   int // columns before the first column (2: room for the cursor)
	MaxWidth int // the rows' width (0: w)
}

func (t Table) cells(cells []string, w int) string {
	var sb strings.Builder
	used := t.Indent
	for i, c := range t.Columns {
		cw := c.Width
		if cw == 0 || i == len(t.Columns)-1 && cw > w-used {
			cw = max(w-used, 0)
		}
		txt := ""
		if i < len(cells) {
			txt = cells[i]
		}
		if c.Right {
			txt = Fit(strings.Repeat(" ", max(cw-W(txt)-2, 0))+txt, cw)
		} else {
			txt = Fit(txt, cw)
		}
		sb.WriteString(txt)
		used += cw
	}
	return sb.String()
}

// Render draws the table w wide.
func (t Table) Render(s Style, w int) []string {
	rw := w
	if t.MaxWidth > 0 {
		rw = min(w, t.MaxWidth)
	}
	var head []string
	for _, c := range t.Columns {
		head = append(head, c.Title)
	}
	ind := strings.Repeat(" ", t.Indent)
	var out []string
	if t.HeadSel {
		out = append(out, s.Sel(ind+t.cells(head, rw)))
	} else {
		out = append(out, s.Muted(ind+t.cells(head, rw)))
	}
	if !t.NoRule {
		out = append(out, ind+s.Rule(rw-t.Indent))
	}
	for i, r := range t.Rows {
		plain := make([]string, len(r))
		styled := make([]string, len(r))
		for j, c := range r {
			txt := c.Text
			if c.Status != "" {
				txt = StatusGlyph(c.Status) + " " + c.Text
			}
			plain[j] = txt
			cw := 0
			if j < len(t.Columns) {
				cw = t.Columns[j].Width
			}
			pad := Pad(txt, cw)
			switch {
			case c.Status != "":
				styled[j] = s.Status(c.Status, Pad(c.Text, max(cw-2, 0)))
			case c.Tone != "":
				styled[j] = s.Tone(c.Tone, pad)
			default:
				styled[j] = txt
			}
		}
		if i == t.Cursor {
			out = append(out, s.Sel(Fit("›"+ind[min(1, len(ind)):]+t.cells(plain, rw), rw)))
			continue
		}
		out = append(out, ind+t.cells(styled, rw))
	}
	if t.Footer != "" || t.FooterR != "" {
		out = append(out, "", Spread(s.Muted(t.Footer), s.Muted(t.FooterR), rw))
	}
	return Block(out, w, -1)
}

// Card is a Kanban card.
type Card struct {
	Status string
	Title  string
	Sub    string
}

// Lane is a Kanban column: its status names it and colors its title.
type Lane struct {
	Status string // working, waiting, idle, done
	Title  string // "working"
	Cards  []Card
}

// Kanban is threads by status in columns of cards (13).
type Kanban struct {
	Lanes []Lane
	Rows  int // card rows per lane (0: the most cards)
	Hints []string
}

// Render draws the board w wide: the lanes share it, 2 columns apart.
func (k Kanban) Render(s Style, w int) []string {
	n := max(len(k.Lanes), 1)
	lw := (w - 2*(n-1)) / n
	rows := k.Rows
	for _, l := range k.Lanes {
		rows = max(rows, len(l.Cards))
	}
	var blocks [][]string
	var widths []int
	for _, l := range k.Lanes {
		var body []string
		for i := 0; i < rows; i++ {
			if i > 0 {
				body = append(body, "")
			}
			if i >= len(l.Cards) {
				body = append(body, "", "")
				continue
			}
			c := l.Cards[i]
			title := Trunc(c.Title, lw-6)
			if l.Status == "done" {
				body = append(body, s.Muted(StatusGlyph(c.Status)+" "+title))
			} else {
				body = append(body, s.Status(c.Status, "")+" "+title)
			}
			body = append(body, "  "+s.Muted(Trunc(c.Sub, lw-6)))
		}
		tone := StatusTone(l.Status)
		if l.Status == "idle" {
			tone = "strong"
		}
		blocks = append(blocks, s.Box(fmt.Sprintf("%s %d", l.Title, len(l.Cards)), body, lw, "", tone))
		widths = append(widths, lw)
	}
	out := Side(blocks, widths, 2)
	if len(k.Hints) > 0 {
		out = append(out, s.Hints(k.Hints, 2))
	}
	return Block(out, w, -1)
}

// LegendRow is a row of the agent states legend.
type LegendRow struct {
	Mark, Name, Desc string // Mark is drawn already
}

// Legend is the agent states (14): every mark and status glyph with what it means.
func (s Style) Legend() []LegendRow {
	return []LegendRow{
		{s.Mark(RoleLead, "", ""), "lead", "your top-level agent"},
		{s.Mark(RoleManager, "", ""), "manager", "a project’s own agent"},
		{s.Status("working", ""), "working", "thread is running"},
		{s.Mark(RoleSubAgent, "", ""), "sub-agent", "racing on a task"},
		{s.Status("provisioning", ""), "provisioning", "guest is starting"},
		{s.Status("idle", ""), "idle", "finished its turn"},
		{s.Status("waiting", ""), "waiting", "a decision needs you"},
		{s.Status("failed", ""), "failed", "stopped with an error"},
		{s.Status("done", ""), "done", "finished"},
	}
}

// RenderLegend draws the legend w wide.
func (s Style) RenderLegend(w int) []string {
	var out []string
	for _, r := range s.Legend() {
		out = append(out, r.Mark+" "+Pad(r.Name, 14)+r.Desc)
	}
	return Block(out, w, -1)
}

// TreeNode is an agent in the tree, with its children.
type TreeNode struct {
	Role, Status, Name, Detail string
	DetailTone                 string // the detail's tone (default muted)
	Kids                       []TreeNode
}

// AgentTree is the lead, its managers, their threads and the threads' sub-agents (21).
type AgentTree struct {
	Root  TreeNode
	NameW int // the column the details start at (0: 28)
}

// Render draws the tree w wide.
func (t AgentTree) Render(s Style, w int) []string {
	nw := cmpInt(t.NameW, 28)
	var out []string
	line := func(prefix string, n TreeNode) string {
		mark := s.Mark(n.Role, n.Status, "")
		if n.Role == RoleThread && n.Status != "working" {
			mark = s.Status(n.Status, "")
		}
		name := n.Name
		if n.Role == RoleLead {
			name = s.Strong(name)
		}
		l := prefix + mark + " " + name
		if n.Detail != "" {
			l = Pad(l, nw) + " " + s.Tone(cmpOr(n.DetailTone, "muted"), n.Detail)
		}
		return l
	}
	out = append(out, line("", t.Root))
	var walk func(n TreeNode, stem string)
	walk = func(n TreeNode, stem string) {
		for i, k := range n.Kids {
			last := i == len(n.Kids)-1
			br, next := "├─ ", "│  "
			if last {
				br, next = "└─ ", "   "
			}
			out = append(out, line(stem+br, k))
			walk(k, stem+next)
		}
	}
	walk(t.Root, "")
	return Block(out, w, -1)
}

func cmpInt(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

// Source is a folder or service an agent reads from.
type Source struct {
	Name    string
	Service bool   // a service (› in info) rather than a folder (▸ in the accent)
	State   string // "watching", "connected", "sign in again", "unreachable"
	Tone    string // the state's tone: good, warn, muted
}

// Sources is the folders and services agents read (26; the lead chat's sources panel).
type Sources struct {
	Title string // "" for none (in a framed panel)
	Items []Source
	NameW int
	Hints []string
}

// Render draws the sources w wide.
func (x Sources) Render(s Style, w int) []string {
	var out []string
	folders, services := 0, 0
	for _, it := range x.Items {
		if it.Service {
			services++
		} else {
			folders++
		}
	}
	if x.Title != "" {
		out = append(out, Spread(s.Strong(x.Title), s.Muted(fmt.Sprintf("%d folders · %d services", folders, services)), w), "")
	}
	nw := cmpInt(x.NameW, 28)
	for _, it := range x.Items {
		arrow := s.Accent("▸")
		if it.Service {
			arrow = s.Info("›")
		}
		out = append(out, arrow+" "+Pad(Trunc(it.Name, nw-3), nw-2)+s.Tone(cmpOr(it.Tone, "good"), "● "+it.State))
	}
	if len(x.Hints) > 0 {
		out = append(out, "", s.Hints(x.Hints, 2))
	}
	return Block(out, w, -1)
}

// Tabs is the numbered tab strip over a rule (18): the active tab on the selection fill.
type Tabs struct {
	Labels []string
	Active int
	Rule   bool
}

// Render draws the strip w wide.
func (t Tabs) Render(s Style, w int) []string {
	var parts []string
	for i, l := range t.Labels {
		lab := fmt.Sprintf(" %d %s ", i+1, l)
		if i == t.Active {
			parts = append(parts, s.Sel(lab))
		} else {
			parts = append(parts, s.Muted(lab))
		}
	}
	out := []string{Trunc(strings.Join(parts, " "), w)}
	if t.Rule {
		out = append(out, s.Rule(w))
	}
	return Block(out, w, -1)
}

// PaletteItem is a result of the command palette.
type PaletteItem struct {
	Label  string
	Detail string // muted, in a second column
}

// Palette is ctrl+k (4): a query, the results with the query's letters in the accent, and a
// count with the keys.
type Palette struct {
	Query  string
	Items  []PaletteItem
	Cursor int
	Total  int // how many there are to search (0: len(Items))
	LabelW int
}

// Render draws the palette as a box w wide.
func (p Palette) Render(s Style, w int) []string {
	iw := w - 4
	body := []string{s.GoodBold("›") + " " + p.Query + s.Cursor(), ""}
	lw := cmpInt(p.LabelW, 22)
	for i, it := range p.Items {
		if i == p.Cursor {
			body = append(body, s.Sel(Fit(" "+Pad(it.Label, lw)+it.Detail, iw)))
			continue
		}
		body = append(body, " "+Pad(highlight(s, it.Label, p.Query), lw)+s.Muted(it.Detail))
	}
	body = append(body, "")
	total := cmpInt(p.Total, len(p.Items))
	body = append(body, s.Muted(fmt.Sprintf("%d of %d · ⏎ open  ⌃⏎ ask lead  esc", len(p.Items), total)))
	return s.Box("", body, w, "", "")
}

// highlight draws the first match of q in x (any case) in the accent.
func highlight(s Style, x, q string) string {
	if q == "" {
		return x
	}
	i := strings.Index(strings.ToLower(x), strings.ToLower(q))
	if i < 0 {
		return x
	}
	return x[:i] + s.Accent(x[i:i+len(q)]) + x[i+len(q):]
}
