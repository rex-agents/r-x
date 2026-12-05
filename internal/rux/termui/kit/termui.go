package kit

// The bridge to termui's catalog blocks: termui can't import the kit (the kit imports it), so its
// data and insight blocks (termui/blocks_data.go, blocks_insights.go) describe what to draw as
// termui.Kit* values and this painter, installed from init, draws them with the kit's components.
// Any binary that links the kit (tuinext, and so rux) gets kit-drawn blocks.

import (
	"strings"

	"github.com/rex-agents/r-x/internal/rux/termui"
)

func init() { termui.UseKit(painter{}) }

type painter struct{}

func table(x termui.KitTable) Table {
	t := Table{Cursor: x.Cursor, HeadSel: x.HeadSel, Footer: x.Footer, FooterR: x.FooterR, Indent: x.Indent}
	for _, c := range x.Columns {
		t.Columns = append(t.Columns, Column{Title: c.Title, Width: c.Width, Right: c.Right})
	}
	for _, r := range x.Rows {
		var row []Cell
		for _, c := range r {
			row = append(row, Cell{Text: c.Text, Tone: c.Tone, Status: c.Status})
		}
		t.Rows = append(t.Rows, row)
	}
	return t
}

func (painter) Table(t termui.Theme, x termui.KitTable, w int) []string {
	return table(x).Render(NewStyle(t), w)
}

func (painter) Kanban(t termui.Theme, x termui.KitKanban, w int) []string {
	s := NewStyle(t)
	k := Kanban{Rows: x.Rows, Hints: x.Hints}
	for li, l := range x.Lanes {
		lane := Lane{Status: l.Status, Title: l.Title}
		for ci, c := range l.Cards {
			title := c.Title
			if x.Cursor[0] == li && x.Cursor[1] == ci {
				// The focused card: its title on the selection fill (as a table's cursor row).
				n := max(len(x.Lanes), 1)
				title = s.Sel(Trunc(title, (w-2*(n-1))/n-6))
			}
			lane.Cards = append(lane.Cards, Card{Status: c.Status, Title: title, Sub: c.Sub})
		}
		k.Lanes = append(k.Lanes, lane)
	}
	return k.Render(s, w)
}

func (painter) Diff(t termui.Theme, x termui.KitDiff, w int) []string {
	s := NewStyle(t)
	if x.Unified != nil {
		out := []string{s.Strong(x.Path) + "  " + s.Muted(x.Summary), ""}
		nw := 2
		for _, l := range x.Unified {
			nw = max(nw, W(l.N))
		}
		var body []string
		for _, l := range x.Unified {
			n := strings.Repeat(" ", nw-W(l.N)) + l.N
			switch l.Sign {
			case "@":
				body = append(body, s.Muted(Fit(l.Text, w-4)))
			case "+":
				body = append(body, s.Good(Fit(n+" + "+l.Text, w-4)))
			case "-":
				body = append(body, s.Bad(Fit(n+" − "+l.Text, w-4)))
			default:
				body = append(body, s.Muted(n)+"   "+l.Text)
			}
		}
		out = append(out, s.Box("", body, w, "", "")...)
		if len(x.Hints) > 0 {
			out = append(out, s.Hints(x.Hints, 2))
		}
		return Block(out, w, -1)
	}
	d := Diff{Path: x.Path, Summary: x.Summary, Left: x.Left, Right: x.Right, Hints: x.Hints}
	for _, l := range x.L {
		d.L = append(d.L, DiffLine{N: l.N, Text: l.Text, Changed: l.Changed})
	}
	for _, l := range x.R {
		d.R = append(d.R, DiffLine{N: l.N, Text: l.Text, Changed: l.Changed})
	}
	return d.Render(s, w)
}

func (painter) Logs(t termui.Theme, x termui.KitLogs, w int) []string {
	s := NewStyle(t)
	if x.Run {
		// A run's steps, as the Code workspace's terminal: "src $ command", then ✓ / ✕ / ● steps
		// with muted meta.
		var out []string
		for _, l := range x.Lines {
			var mark string
			switch l.Step {
			case "ok":
				mark = s.Good("✓")
			case "fail":
				mark = s.Bad("✕")
			case "run":
				mark = s.Status("working", "")
			}
			text := l.Text
			if l.Step == "fail" {
				text = s.Bad(text)
			}
			line := mark + " " + text
			if mark == "" {
				line = text
				if l.Source != "" {
					line = s.Good(l.Source) + " " + s.Muted("$") + " " + text
				}
			}
			if l.Meta != "" {
				line += " " + s.Muted(l.Meta)
			}
			out = append(out, Trunc(line, w))
		}
		return Block(out, w, -1)
	}
	g := Logs{Filters: x.Filters, Following: x.Following}
	sw := 4
	for _, l := range x.Lines {
		sw = max(sw, W(l.Source)+2)
		text := l.Text
		if l.Meta != "" {
			text += " " + s.Muted(l.Meta)
		}
		g.Lines = append(g.Lines, LogLine{Time: l.Time, Level: l.Level, Source: l.Source, Text: text, Agent: l.Agent})
	}
	g.SourceW = min(sw, 12)
	out := g.Render(s, w)
	for i := range out {
		out[i] = Fit(out[i], w)
	}
	return out
}

func (painter) Top(t termui.Theme, x termui.KitTop, w int) []string {
	return Top{CPU: x.CPU, Mem: x.Mem, Summary: x.Summary, Table: table(x.Table), Hints: x.Hints}.Render(NewStyle(t), w)
}

func (painter) Sources(t termui.Theme, x termui.KitSources, w int) []string {
	src := Sources{Title: x.Title, NameW: x.NameW, Hints: x.Hints}
	for _, it := range x.Items {
		src.Items = append(src.Items, Source{Name: it.Name, Service: it.Service, State: it.State, Tone: it.Tone})
	}
	return src.Render(NewStyle(t), w)
}

func bars(x []termui.KitBar) []Bar {
	var out []Bar
	for _, b := range x {
		out = append(out, Bar{Label: b.Label, Frac: b.Frac, Value: b.Value, Tone: b.Tone, Spark: b.Spark})
	}
	return out
}

// fitBars sizes a list of bars to w: the label column, then the bar, then the widest value.
func fitBars(b Bars, w int) Bars {
	lw := b.LabelW
	if lw == 0 {
		for _, x := range b.Bars {
			lw = max(lw, W(x.Label)+2)
		}
		lw = min(max(lw, 5), max(w/3, 5))
	}
	vw := 0
	for _, x := range b.Bars {
		vw = max(vw, W(x.Value))
	}
	gap := cmpInt(b.Gap, 1)
	b.LabelW = lw
	cut := make([]Bar, len(b.Bars))
	for i, x := range b.Bars {
		x.Label = Trunc(x.Label, lw-1)
		cut[i] = x
	}
	b.Bars = cut
	if b.BarW == 0 {
		b.BarW = max(w-lw-gap-vw, 4)
	}
	return b
}

func (painter) Bars(t termui.Theme, x termui.KitBars, w int) []string {
	b := fitBars(Bars{Title: x.Title, Right: x.Right, Bars: bars(x.Bars), LabelW: x.LabelW, BarW: x.BarW, Gap: x.Gap}, w)
	return b.Render(NewStyle(t), w)
}

// Health is the lead chat's health panel (lead.go's side column) as a block: the numbers on one
// line (wrapped when narrow), the host's meters, then threads by project.
func (painter) Health(t termui.Theme, x termui.KitHealth, w int) []string {
	s := NewStyle(t)
	var out []string
	if x.Title != "" {
		out = append(out, s.Strong(x.Title), "")
	}
	if len(x.Stats) > 0 {
		line := ""
		for _, st := range x.Stats {
			v := s.Tone(cmpOr(st.Tone, "strong"), st.Value)
			if st.Sub != "" {
				v += " " + s.Muted(st.Sub)
			}
			part := s.Muted(st.Label) + " " + v
			if line != "" && W(line)+5+W(part) > w {
				out = append(out, line)
				line = ""
			}
			if line != "" {
				line += "     "
			}
			line += part
		}
		out = append(out, line, "")
	}
	if len(x.Meters) > 0 {
		out = append(out, fitBars(Bars{Bars: bars(x.Meters), LabelW: 5, Gap: 2}, w).Render(s, w)...)
	}
	if len(x.Projects) > 0 {
		if len(x.Meters) > 0 {
			out = append(out, "")
		}
		lw := 0
		for _, b := range x.Projects {
			lw = max(lw, W(b.Label)+2)
		}
		out = append(out, fitBars(Bars{Bars: bars(x.Projects), LabelW: min(max(lw, 11), max(w/3, 6))}, w).Render(s, w)...)
	}
	return Block(out, w, -1)
}

func (painter) Heatmap(t termui.Theme, x termui.KitHeatmap, w int) []string {
	return Heatmap{Title: x.Title, Range: x.Range, Rows: x.Rows, Values: x.Values, Summary: x.Summary}.Render(NewStyle(t), w)
}

func (painter) Progress(t termui.Theme, x termui.KitProgress, w int) []string {
	p := Progress{Title: x.Title, LabelW: x.LabelW, BarW: x.BarW, Footer: x.Footer}
	for _, st := range x.Steps {
		p.Steps = append(p.Steps, Step{Label: st.Label, Frac: st.Frac, State: st.State, Tone: st.Tone})
	}
	if p.LabelW == 0 {
		for _, st := range p.Steps {
			p.LabelW = max(p.LabelW, W(st.Label)+2)
		}
		p.LabelW = min(p.LabelW, max(w/3, 8))
	}
	if p.BarW == 0 {
		p.BarW = max(w-p.LabelW-6, 4)
	}
	return p.Render(NewStyle(t), w)
}
