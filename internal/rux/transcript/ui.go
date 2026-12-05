package transcript

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/uispec"
)

// The terminal's translation of rux's rich UI (uispec): the same specs the web app renders
// (web/src/blocks/threadui.tsx), drawn with text. It is best effort: charts become sparklines and bars, a Graph a
// column layout with its edges listed, Tabs every tab in turn, and inputs show their values
// (answers are given in the web app, or by replying in words).

// UI renders a spec w columns wide. open shows everything (long tables and code in full).
func (t *Renderer) UI(spec string, w int, open bool) string {
	if InlineSpec != nil {
		if out, ok := InlineSpec(spec, max(w, 16)); ok {
			return out
		}
	}
	d, err := uispec.Parse([]byte(spec))
	if err != nil {
		return lipgloss.NewStyle().Foreground(Red).Render("✗ bad UI spec: " + err.Error())
	}
	r := &uiRender{t: t, d: d, open: open, seen: map[string]bool{}}
	return strings.Join(r.el(d.Root, max(w, 16)), "\n")
}

type uiRender struct {
	t    *Renderer
	d    *uispec.Doc
	open bool
	seen map[string]bool // guards against cycles
}

var str = uispec.Str

func num(v any, def float64) float64 { return uispec.Num(v, def) }

func list(v any) []any { l, _ := v.([]any); return l }

func toneStyle(tone string) lipgloss.Style {
	switch tone {
	case "green":
		return lipgloss.NewStyle().Foreground(Green)
	case "warn":
		return lipgloss.NewStyle().Foreground(Yellow)
	case "error":
		return lipgloss.NewStyle().Foreground(Red)
	case "muted":
		return StDim
	case "faint":
		return StFaint
	}
	return StText
}

func statusDot(s string) string {
	c := Dim
	switch s {
	case "running", "working":
		c = Green
	case "done", "idle":
		c = Text
	case "failed", "error":
		c = Red
	case "waiting", "starting":
		c = Yellow
	case "":
		return ""
	}
	return lipgloss.NewStyle().Foreground(c).Render("●") + " "
}

// width is the widest line.
func width(lines []string) int {
	n := 0
	for _, l := range lines {
		n = max(n, lipgloss.Width(l))
	}
	return n
}

func pad(s string, w int) string {
	if d := w - lipgloss.Width(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

// side lays blocks out left to right, gap apart, each padded to its width.
func side(blocks [][]string, widths []int, gap int) []string {
	h := 0
	for _, b := range blocks {
		h = max(h, len(b))
	}
	out := make([]string, h)
	for y := range out {
		var b strings.Builder
		for i, bl := range blocks {
			if i > 0 {
				b.WriteString(strings.Repeat(" ", gap))
			}
			l := ""
			if y < len(bl) {
				l = bl[y]
			}
			b.WriteString(pad(l, widths[i]))
		}
		out[y] = strings.TrimRight(b.String(), " ")
	}
	return out
}

func (r *uiRender) kids(e uispec.Element, w int) [][]string {
	var out [][]string
	for _, k := range e.Children {
		if ls := r.el(k, w); len(ls) > 0 {
			out = append(out, ls)
		}
	}
	return out
}

func stack(blocks [][]string, gap int) []string {
	var out []string
	for i, b := range blocks {
		if i > 0 {
			for j := 0; j < gap; j++ {
				out = append(out, "")
			}
		}
		out = append(out, b...)
	}
	return out
}

func wrap(s string, w int) []string { return strings.Split(WrapText(s, max(w, 4)), "\n") }

func (r *uiRender) el(id string, w int) []string {
	e, ok := r.d.Elements[id]
	if !ok || r.seen[id] || !r.d.Visible(e) {
		return nil
	}
	r.seen[id] = true
	defer delete(r.seen, id)
	p := r.d.Props(e)
	s := func(k string) string { return str(p[k]) }
	switch e.Type {
	case "Card":
		inner := w - 4
		var body []string
		if s("title") != "" {
			body = append(body, StAccent.Render("▸ ")+StBold.Render(ansi.Truncate(s("title"), inner-2, "…")))
		}
		if s("subtitle") != "" {
			body = append(body, wrapStyled(StDim, s("subtitle"), inner)...)
		}
		if ks := r.kids(e, inner); len(ks) > 0 {
			if len(body) > 0 {
				body = append(body, "")
			}
			body = append(body, stack(ks, 1)...)
		}
		bc := Faint
		switch s("tone") {
		case "green":
			bc = Green
		case "warn":
			bc = Yellow
		case "error":
			bc = Red
		}
		box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(bc).Padding(0, 1).Width(w - 2)
		return strings.Split(box.Render(strings.Join(body, "\n")), "\n")
	case "Stack":
		gap := int(num(p["gap"], 2))
		if s("direction") == "horizontal" {
			ks := e.Children
			if len(ks) > 0 {
				cw := (w - 2*(len(ks)-1)) / len(ks)
				if cw >= 12 {
					var blocks [][]string
					var ws []int
					for _, k := range ks {
						if b := r.el(k, cw); len(b) > 0 {
							blocks, ws = append(blocks, b), append(ws, min(width(b), cw))
						}
					}
					if total := sum(ws) + 2*(len(ws)-1); total <= w {
						return side(blocks, ws, 2)
					}
				}
			}
		}
		return stack(r.kids(e, w), map[bool]int{true: 1}[gap >= 2]) // the default gap (2) spaces children
	case "Grid":
		cols := int(math.Max(1, math.Min(6, num(p["columns"], 2))))
		for cols > 1 && (w-2*(cols-1))/cols < 18 {
			cols--
		}
		cw := (w - 2*(cols-1)) / cols
		var rows [][]string
		var row [][]string
		for _, k := range e.Children {
			if b := r.el(k, cw); len(b) > 0 {
				row = append(row, b)
			}
			if len(row) == cols {
				rows = append(rows, side(row, repeat(cw, len(row)), 2))
				row = nil
			}
		}
		if len(row) > 0 {
			rows = append(rows, side(row, repeat(cw, len(row)), 2))
		}
		return stack(rows, 1)
	case "Tabs": // no switching in a transcript: every tab in turn
		tabs := list(p["tabs"])
		var out []string
		for i, k := range e.Children {
			name := fmt.Sprintf("tab %d", i+1)
			if i < len(tabs) {
				name = str(tabs[i])
			}
			if i > 0 {
				out = append(out, "")
			}
			out = append(out, StAccent.Render("▤ ")+StBold.Render(name))
			out = append(out, r.el(k, w)...)
		}
		return out
	case "Heading":
		switch int(num(p["level"], 2)) {
		case 1:
			return []string{lipgloss.NewStyle().Bold(true).Foreground(Accent).Render(ansi.Truncate(s("text"), w, "…"))}
		case 3:
			return []string{StFaint.Render("# ") + StDim.Render(ansi.Truncate(s("text"), w-2, "…"))}
		}
		return []string{StBold.Render(ansi.Truncate(s("text"), w, "…"))}
	case "Text":
		if p["mono"] == true {
			var out []string
			for _, l := range strings.Split(s("text"), "\n") {
				out = append(out, toneStyle(s("tone")).Render(ansi.Truncate(l, w, "…")))
			}
			return out
		}
		if tone := s("tone"); tone != "" {
			return wrapStyled(toneStyle(tone), s("text"), w)
		}
		return strings.Split(strings.Trim(r.t.markdown(s("text"), w), "\n"), "\n")
	case "Badge":
		return []string{badge(s("text"), s("tone"))}
	case "Divider":
		return []string{StFaint.Render(strings.Repeat("─", w))}
	case "Stat":
		out := []string{StDim.Render(ansi.Truncate(s("label"), w, "…")), toneStyle(s("tone")).Bold(true).Render(ansi.Truncate(s("value"), w, "…"))}
		var sub []string
		if tr, ok := p["trend"]; ok && tr != nil {
			v := num(tr, 0)
			if v >= 0 {
				sub = append(sub, lipgloss.NewStyle().Foreground(Green).Render("▲ "+fmtNum(v)))
			} else {
				sub = append(sub, lipgloss.NewStyle().Foreground(Red).Render("▼ "+fmtNum(-v)))
			}
		}
		if s("sub") != "" {
			sub = append(sub, StFaint.Render(s("sub")))
		}
		if len(sub) > 0 {
			out = append(out, ansi.Truncate(strings.Join(sub, " "), w, "…"))
		}
		return out
	case "Meter":
		mx := num(p["max"], 0)
		if p["max"] == nil {
			mx = 1
			if num(p["value"], 0) > 1 {
				mx = 100
			}
		}
		frac := math.Max(0, math.Min(1, num(p["value"], 0)/math.Max(mx, 1e-9)))
		pct := fmt.Sprintf("%d%%", int(math.Round(frac*100)))
		out := []string{pad(StDim.Render(ansi.Truncate(s("label"), w-6, "…")), w-lipgloss.Width(pct)) + StText.Render(pct), bar(frac, w, Accent)}
		if s("sub") != "" {
			out = append(out, StFaint.Render(ansi.Truncate(s("sub"), w, "…")))
		}
		return out
	case "KeyValue":
		items := list(p["items"])
		kw := 0
		for _, it := range items {
			m, _ := it.(map[string]any)
			kw = max(kw, lipgloss.Width(str(firstOf(m, "key", "k"))))
		}
		kw = min(kw, w/2)
		var out []string
		for _, it := range items {
			m, _ := it.(map[string]any)
			k := ansi.Truncate(str(firstOf(m, "key", "k")), kw, "…")
			out = append(out, StDim.Render(pad(k, kw))+"  "+StText.Render(ansi.Truncate(str(firstOf(m, "value", "v")), w-kw-2, "…")))
		}
		return out
	case "Table":
		return r.table(p, w)
	case "List":
		var out []string
		for _, it := range list(p["items"]) {
			m, ok := it.(map[string]any)
			if !ok {
				out = append(out, StFaint.Render("• ")+StText.Render(ansi.Truncate(str(it), w-2, "…")))
				continue
			}
			line := statusDot(str(m["status"])) + StText.Render(str(m["title"]))
			if b := str(m["badge"]); b != "" {
				line += " " + badge(b, "")
			}
			out = append(out, ansi.Truncate(line, w, "…"))
			if sub := str(m["sub"]); sub != "" {
				out = append(out, "  "+StDim.Render(ansi.Truncate(sub, w-2, "…")))
			}
		}
		return out
	case "Timeline":
		return r.timeline(p, w)
	case "Chart":
		return r.chart(p, w)
	case "Graph":
		return r.graph(p, w)
	case "Choice":
		multi := p["multiple"] == true
		var out []string
		if s("label") != "" {
			out = append(out, StDim.Render(s("label")))
		}
		for _, o := range options(p["options"]) {
			on := false
			if multi {
				for _, v := range list(p["value"]) {
					on = on || str(v) == str(o.value)
				}
			} else {
				on = p["value"] != nil && str(p["value"]) == str(o.value)
			}
			mk := map[bool]string{true: "(•)", false: "( )"}[on]
			if multi {
				mk = map[bool]string{true: "[x]", false: "[ ]"}[on]
			}
			st := StText
			if on {
				st = StAccent
			}
			line := st.Render(mk + " " + o.label)
			if o.desc != "" {
				line += "  " + StFaint.Render(o.desc)
			}
			out = append(out, ansi.Truncate(line, w, "…"))
		}
		return out
	case "Select":
		val := StFaint.Render(cmpOr(s("placeholder"), "choose…"))
		var names []string
		for _, o := range options(p["options"]) {
			names = append(names, o.label)
			if p["value"] != nil && str(o.value) == str(p["value"]) {
				val = StText.Render(o.label)
			}
		}
		out := field(s("label"), StFaint.Render("[ ")+val+StFaint.Render(" ▾ ]"))
		return append(out, StFaint.Render(ansi.Truncate(strings.Join(names, " · "), w, "…")))
	case "TextInput":
		v := StText.Render(s("value"))
		if s("value") == "" {
			v = StFaint.Render(cmpOr(s("placeholder"), " "))
		}
		return field(s("label"), StFaint.Render("[ ")+ansi.Truncate(v, w-4, "…")+StFaint.Render(" ]"))
	case "Toggle":
		sw := StFaint.Render("[ off ]")
		if p["value"] == true {
			sw = lipgloss.NewStyle().Foreground(Green).Render("[ on  ]")
		}
		return []string{sw + " " + StText.Render(s("label"))}
	case "Button":
		return []string{button(s("label"), s("variant"))}
	case "Buttons":
		var parts []string
		for _, b := range r.kids(e, w) {
			parts = append(parts, strings.Join(b, " "))
		}
		return []string{ansi.Truncate(strings.Join(parts, "  "), w, "…")}
	case "Code":
		return r.code(p, w)
	case "Diff":
		if s("patch") == "" {
			return []string{StAccent.Render("▤ ") + StBold.Render(cmpOr(s("title"), "diff")) + StFaint.Render("  open it in the web app")}
		}
		return r.diff(cmpOr(s("title"), "diff"), s("patch"), w)
	case "Image":
		return []string{StAccent.Render("▣ ") + StText.Render(cmpOr(s("caption"), s("alt"), "image")) + StFaint.Render("  open it in the web app")}
	case "AgentLink":
		return strings.Split(r.t.inlineCard(Link{Ref: s("ref"), Text: s("title"), Quote: s("summary")}, w), "\n")
	case "Agents":
		return r.agents(p, w)
	case "Reviews":
		return reviewsBlock(s("thread"), s("review"), w) // ui_reviews.go
	case "Notifications":
		// Push permission is the browser's: the terminal says where to turn them on.
		out := []string{StAccent.Render("◉ ") + StBold.Render(cmpOr(s("title"), "Notifications"))}
		return append(out, wrapStyled(StDim, "Push notifications are turned on per device in the rux app: open rux on your phone and ask your lead to turn on notifications. rux authority push devices lists the devices that get them.", w)...)
	case "PullRequest":
		repo, n, ok := authapi.ParsePRRef(s("repo"), int(num(p["number"], 0)), s("url"))
		if !ok {
			return []string{lipgloss.NewStyle().Foreground(Red).Render("✗ PullRequest needs repo and number, or url")}
		}
		return strings.Split(r.t.prCard(authapi.PRSpan{Repo: repo, Number: n, URL: authapi.PRURL(repo, n)}, w), "\n")
	}
	return []string{lipgloss.NewStyle().Foreground(Red).Render("✗ unknown component " + e.Type)}
}

func cmpOr(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func firstOf(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			return v
		}
	}
	return nil
}

func sum(xs []int) int {
	n := 0
	for _, x := range xs {
		n += x
	}
	return n
}

func repeat(v, n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func wrapStyled(st lipgloss.Style, s string, w int) []string {
	ls := wrap(s, w)
	for i := range ls {
		ls[i] = st.Render(ls[i])
	}
	return ls
}

func field(label, control string) []string {
	if label == "" {
		return []string{control}
	}
	return []string{StDim.Render(label), control}
}

func badge(text, tone string) string {
	st := StDim
	if tone != "" && tone != "muted" {
		st = toneStyle(tone)
	}
	return st.Render("[" + text + "]")
}

func button(label, variant string) string {
	st := lipgloss.NewStyle().Foreground(Text).Background(ChipBg).Padding(0, 1)
	switch variant {
	case "primary":
		st = st.Foreground(lipgloss.Color("0")).Background(Accent).Bold(true)
	case "danger":
		st = st.Foreground(Red)
	}
	return st.Render(cmpOr(label, "ok"))
}

func bar(frac float64, w int, c lipgloss.TerminalColor) string {
	n := int(math.Round(frac * float64(w)))
	return lipgloss.NewStyle().Foreground(c).Render(strings.Repeat("█", n)) + StFaint.Render(strings.Repeat("░", max(w-n, 0)))
}

type option struct {
	value       any
	label, desc string
}

func options(v any) []option {
	var out []option
	for _, o := range list(v) {
		if m, ok := o.(map[string]any); ok {
			out = append(out, option{value: m["value"], label: cmpOr(str(m["label"]), str(m["value"])), desc: str(m["description"])})
		} else {
			out = append(out, option{value: o, label: str(o)})
		}
	}
	return out
}

func fmtNum(v float64) string {
	a := math.Abs(v)
	switch {
	case a >= 1e9:
		return fmt.Sprintf("%.1fB", v/1e9)
	case a >= 1e6:
		return fmt.Sprintf("%.1fM", v/1e6)
	case a >= 1e4:
		return fmt.Sprintf("%.1fk", v/1e3)
	case a == math.Trunc(a):
		return fmt.Sprintf("%.0f", v)
	case a >= 10:
		return fmt.Sprintf("%.1f", v)
	}
	return fmt.Sprintf("%.2f", v)
}

func (r *uiRender) table(p map[string]any, w int) []string {
	type col struct {
		key, label string
		right      bool
	}
	var cols []col
	for _, c := range list(p["columns"]) {
		if m, ok := c.(map[string]any); ok {
			k := str(m["key"])
			cols = append(cols, col{key: k, label: cmpOr(str(m["label"]), k), right: m["align"] == "right"})
		} else {
			cols = append(cols, col{key: str(c), label: str(c)})
		}
	}
	if len(cols) == 0 {
		return nil
	}
	rows := list(p["rows"])
	limit := int(num(p["maxRows"], 50))
	if !r.open {
		limit = min(limit, 12)
	}
	more := 0
	if len(rows) > limit {
		more, rows = len(rows)-limit, rows[:limit]
	}
	cell := func(row any, i int) string {
		switch x := row.(type) {
		case []any:
			if i < len(x) {
				return strings.ReplaceAll(str(x[i]), "\n", " ")
			}
		case map[string]any:
			return strings.ReplaceAll(str(x[cols[i].key]), "\n", " ")
		}
		return ""
	}
	ws := make([]int, len(cols))
	for i, c := range cols {
		ws[i] = lipgloss.Width(c.label)
		for _, row := range rows {
			ws[i] = max(ws[i], lipgloss.Width(cell(row, i)))
		}
	}
	// Shrink the widest columns until the table fits.
	for sum(ws)+2*(len(ws)-1) > w {
		wi := 0
		for i := range ws {
			if ws[i] > ws[wi] {
				wi = i
			}
		}
		if ws[wi] <= 4 {
			break
		}
		ws[wi]--
	}
	line := func(get func(i int) string, st lipgloss.Style) string {
		var parts []string
		for i, c := range cols {
			v := ansi.Truncate(get(i), ws[i], "…")
			if c.right {
				v = strings.Repeat(" ", max(ws[i]-lipgloss.Width(v), 0)) + v
			} else {
				v = pad(v, ws[i])
			}
			parts = append(parts, v)
		}
		return st.Render(strings.TrimRight(strings.Join(parts, "  "), " "))
	}
	out := []string{line(func(i int) string { return cols[i].label }, StDim.Bold(true)), StFaint.Render(strings.Repeat("─", min(sum(ws)+2*(len(ws)-1), w)))}
	for _, row := range rows {
		out = append(out, line(func(i int) string { return cell(row, i) }, StText))
	}
	if more > 0 {
		out = append(out, StFaint.Render(fmt.Sprintf("… %d more rows, click to open", more)))
	}
	return out
}

var sparkRunes = []rune("▁▂▃▄▅▆▇█")

// spark draws data as w block characters, scaled to [0, max].
func spark(data []float64, w int, mx float64, c lipgloss.TerminalColor) string {
	if len(data) == 0 || w <= 0 {
		return ""
	}
	var b strings.Builder
	for i := 0; i < w; i++ {
		v := data[min(i*len(data)/w, len(data)-1)]
		if len(data) > w { // several points per cell: their mean
			lo, hi := i*len(data)/w, max((i+1)*len(data)/w, i*len(data)/w+1)
			s := 0.0
			for _, x := range data[lo:min(hi, len(data))] {
				s += x
			}
			v = s / float64(min(hi, len(data))-lo)
		}
		k := 0
		if mx > 0 {
			k = int(math.Round(math.Max(0, math.Min(1, v/mx)) * float64(len(sparkRunes)-1)))
		}
		b.WriteRune(sparkRunes[k])
	}
	return lipgloss.NewStyle().Foreground(c).Render(b.String())
}

// chartColors are the series colors, from the theme (ApplyTheme), without repeats.
func chartColors() []lipgloss.Color {
	var out []lipgloss.Color
	for _, c := range []lipgloss.Color{Accent, Green, Violet, Yellow, Red, Orange} {
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

func (r *uiRender) chart(p map[string]any, w int) []string {
	type series struct {
		name string
		data []float64
		c    lipgloss.Color
	}
	var ss []series
	n := 0
	palette := chartColors()
	for i, se := range list(p["series"]) {
		m, _ := se.(map[string]any)
		var data []float64
		for _, d := range list(m["data"]) {
			if dm, ok := d.(map[string]any); ok {
				d = dm["y"]
			}
			data = append(data, num(d, 0))
		}
		ss = append(ss, series{name: str(m["name"]), data: data, c: palette[i%len(palette)]})
		n = max(n, len(data))
	}
	if n == 0 {
		return []string{StFaint.Render("no data")}
	}
	labels := list(p["labels"])
	kind := cmpOr(str(p["kind"]), "line")
	unit := str(p["yUnit"])
	var out []string
	if str(p["yLabel"]) != "" {
		out = append(out, StFaint.Render(str(p["yLabel"])))
	}
	if kind == "bar" || kind == "stackedBar" {
		// One row per x label: horizontal bars.
		lw := 0
		for i := 0; i < n; i++ {
			if i < len(labels) {
				lw = max(lw, lipgloss.Width(str(labels[i])))
			}
		}
		lw = min(lw, w/3)
		mx := num(p["max"], 0)
		if p["max"] == nil {
			for i := 0; i < n; i++ {
				t := 0.0
				for _, s := range ss {
					if i < len(s.data) {
						if kind == "stackedBar" {
							t += s.data[i]
						} else {
							t = math.Max(t, s.data[i])
						}
					}
				}
				mx = math.Max(mx, t)
			}
		}
		bw := max(w-lw-10, 6)
		for i := 0; i < n; i++ {
			lab := ""
			if i < len(labels) {
				lab = ansi.Truncate(str(labels[i]), lw, "…")
			}
			if kind == "stackedBar" {
				var b strings.Builder
				t, used := 0.0, 0
				for _, s := range ss {
					if i < len(s.data) {
						k := int(math.Round(s.data[i] / math.Max(mx, 1e-9) * float64(bw)))
						b.WriteString(lipgloss.NewStyle().Foreground(s.c).Render(strings.Repeat("█", k)))
						used += k
						t += s.data[i]
					}
				}
				out = append(out, StDim.Render(pad(lab, lw))+" "+b.String()+" "+StDim.Render(fmtNum(t)+unit))
				continue
			}
			for si, s := range ss {
				v := 0.0
				if i < len(s.data) {
					v = s.data[i]
				}
				k := int(math.Round(v / math.Max(mx, 1e-9) * float64(bw)))
				l := lab
				if si > 0 {
					l = ""
				}
				out = append(out, StDim.Render(pad(l, lw))+" "+lipgloss.NewStyle().Foreground(s.c).Render(strings.Repeat("█", k))+" "+StDim.Render(fmtNum(v)+unit))
			}
		}
	} else {
		// line, area, sparkline: a sparkline per series, with its range.
		mx := num(p["max"], 0)
		if p["max"] == nil {
			for _, s := range ss {
				for _, v := range s.data {
					mx = math.Max(mx, v)
				}
			}
		}
		nw := 0
		if len(ss) > 1 {
			for _, s := range ss {
				nw = max(nw, lipgloss.Width(s.name))
			}
			nw = min(nw, w/4)
		}
		for _, s := range ss {
			last := 0.0
			if len(s.data) > 0 {
				last = s.data[len(s.data)-1]
			}
			tail := " " + fmtNum(last) + unit
			sw := max(w-nw-lipgloss.Width(tail)-map[bool]int{true: 1}[nw > 0], 4)
			sw = min(sw, max(len(s.data)*2, 8))
			line := spark(s.data, sw, mx, s.c) + StDim.Render(tail)
			if nw > 0 {
				line = StDim.Render(pad(ansi.Truncate(s.name, nw, "…"), nw)) + " " + line
			}
			out = append(out, line)
		}
		if kind != "sparkline" && len(labels) > 0 {
			first, last := str(labels[0]), str(labels[min(len(labels), n)-1])
			out = append(out, StFaint.Render(strings.Repeat(" ", nw+map[bool]int{true: 1}[nw > 0])+first+" … "+last+"   max "+fmtNum(mx)+unit))
		}
	}
	if len(ss) > 1 && (kind == "bar" || kind == "stackedBar") {
		var leg []string
		for _, s := range ss {
			leg = append(leg, lipgloss.NewStyle().Foreground(s.c).Render("■ ")+StDim.Render(s.name))
		}
		out = append(out, ansi.Truncate(strings.Join(leg, "  "), w, "…"))
	}
	if str(p["xLabel"]) != "" {
		out = append(out, StFaint.Render(str(p["xLabel"])))
	}
	return out
}

func toTime(v any) (time.Time, bool) {
	switch x := v.(type) {
	case float64:
		return time.UnixMilli(int64(x)), true
	case string:
		for _, f := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04", "2006-01-02"} {
			if t, err := time.Parse(f, x); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

func (r *uiRender) timeline(p map[string]any, w int) []string {
	type item struct {
		label, lane, status string
		s, e                time.Time
	}
	var items []item
	for _, it := range list(p["items"]) {
		m, _ := it.(map[string]any)
		s, ok := toTime(m["start"])
		if !ok {
			continue
		}
		e, ok := toTime(m["end"])
		if !ok {
			e = time.Now()
		}
		lab := str(m["label"])
		items = append(items, item{label: lab, lane: cmpOr(str(m["lane"]), lab), status: str(m["status"]), s: s, e: e})
	}
	if len(items) == 0 {
		return []string{StFaint.Render("no items")}
	}
	from, to := items[0].s, items[0].e
	for _, it := range items {
		if it.s.Before(from) {
			from = it.s
		}
		if it.e.After(to) {
			to = it.e
		}
	}
	if t, ok := toTime(p["from"]); ok {
		from = t
	}
	if t, ok := toTime(p["to"]); ok {
		to = t
	}
	if !to.After(from) {
		to = from.Add(time.Minute)
	}
	var lanes []string
	seen := map[string]bool{}
	lw := 0
	for _, it := range items {
		if !seen[it.lane] {
			seen[it.lane] = true
			lanes = append(lanes, it.lane)
			lw = max(lw, lipgloss.Width(it.lane))
		}
	}
	lw = min(lw, w/3)
	tw := max(w-lw-1, 8)
	span := to.Sub(from)
	x := func(t time.Time) int {
		return int(math.Max(0, math.Min(float64(tw-1), float64(t.Sub(from))/float64(span)*float64(tw))))
	}
	var out []string
	for _, lane := range lanes {
		track := []rune(strings.Repeat("·", tw))
		cols := make([]lipgloss.Color, tw)
		for _, it := range items {
			if it.lane != lane {
				continue
			}
			c := Accent
			switch it.status {
			case "running", "working":
				c = Green
			case "failed", "error":
				c = Red
			case "waiting", "starting":
				c = Yellow
			case "done", "idle":
				c = Violet
			}
			for i := x(it.s); i <= x(it.e); i++ {
				track[i], cols[i] = '━', c
			}
		}
		var b strings.Builder
		for i, ch := range track {
			if cols[i] != "" {
				b.WriteString(lipgloss.NewStyle().Foreground(cols[i]).Render(string(ch)))
			} else {
				b.WriteString(StFaint.Render(string(ch)))
			}
		}
		out = append(out, StDim.Render(pad(ansi.Truncate(lane, lw, "…"), lw))+" "+b.String())
	}
	f := "15:04"
	if span > 36*time.Hour {
		f = "Jan 2"
	}
	l, rt := from.Local().Format(f), to.Local().Format(f)
	out = append(out, strings.Repeat(" ", lw+1)+StFaint.Render(l+strings.Repeat(" ", max(tw-len(l)-len(rt), 1))+rt))
	return out
}

func (r *uiRender) graph(p map[string]any, w int) []string {
	type node struct{ id, label, sub, status string }
	var nodes []node
	col := map[string]int{}
	for _, n := range list(p["nodes"]) {
		m, _ := n.(map[string]any)
		if m == nil || m["id"] == nil {
			continue
		}
		id := str(m["id"])
		nodes = append(nodes, node{id: id, label: cmpOr(str(m["label"]), id), sub: str(m["sub"]), status: str(m["status"])})
		if c, ok := m["col"]; ok && c != nil {
			col[id] = int(num(c, 0))
		}
	}
	type edge struct{ from, to, label string }
	var edges []edge
	for _, e := range list(p["edges"]) {
		m, _ := e.(map[string]any)
		if m == nil || m["from"] == nil || m["to"] == nil {
			continue
		}
		edges = append(edges, edge{str(m["from"]), str(m["to"]), str(m["label"])})
	}
	// Columns from the edges: a node goes one right of what points at it.
	fixed := map[string]bool{}
	for id := range col {
		fixed[id] = true
	}
	for pass := 0; pass <= len(nodes); pass++ {
		changed := false
		for _, n := range nodes {
			if _, ok := col[n.id]; ok {
				continue
			}
			in := false
			for _, e := range edges {
				in = in || e.to == n.id
			}
			if !in {
				col[n.id], changed = 0, true
			}
		}
		for _, e := range edges {
			if f, ok := col[e.from]; ok && !fixed[e.to] && f+1 < len(nodes) {
				if c, ok := col[e.to]; !ok || c < f+1 {
					col[e.to], changed = f+1, true
				}
			}
		}
		if !changed {
			break
		}
	}
	nc := 0
	for _, n := range nodes {
		nc = max(nc, col[n.id]+1)
	}
	if nc == 0 {
		return []string{StFaint.Render("no nodes")}
	}
	cw := (w - 4*(nc-1)) / nc
	var out []string
	if cw >= 10 {
		blocks := make([][]string, nc)
		for _, n := range nodes {
			c := col[n.id]
			blocks[c] = append(blocks[c], ansi.Truncate(statusDot(n.status)+StText.Render(n.label), cw, "…"))
			if n.sub != "" {
				blocks[c] = append(blocks[c], "  "+StDim.Render(ansi.Truncate(n.sub, cw-2, "…")))
			}
		}
		var ws []int
		for _, b := range blocks {
			ws = append(ws, min(max(width(b), 1), cw))
		}
		out = append(out, side(blocks, ws, 4)...)
		// Arrows between the columns, on the first row.
		if len(out) > 0 && nc > 1 {
			var b strings.Builder
			for c := 0; c < nc; c++ {
				if c > 0 {
					b.WriteString(StFaint.Render(" ─▶ "))
				}
				l := ""
				if len(blocks[c]) > 0 {
					l = blocks[c][0]
				}
				b.WriteString(pad(l, ws[c]))
			}
			out[0] = b.String()
		}
	} else {
		for _, n := range nodes {
			out = append(out, ansi.Truncate(statusDot(n.status)+StText.Render(n.label), w, "…"))
		}
	}
	if len(edges) > 0 {
		label := map[string]string{}
		for _, n := range nodes {
			label[n.id] = n.label
		}
		out = append(out, "")
		for _, e := range edges {
			l := StText.Render(cmpOr(label[e.from], e.from)) + StFaint.Render(" → ") + StText.Render(cmpOr(label[e.to], e.to))
			if e.label != "" {
				l += StDim.Render("  " + e.label)
			}
			out = append(out, ansi.Truncate(l, w, "…"))
		}
	}
	return out
}

func (r *uiRender) code(p map[string]any, w int) []string {
	lines := strings.Split(strings.TrimRight(str(p["code"]), "\n"), "\n")
	start := int(num(p["startLine"], 1))
	hl := map[int]bool{}
	for _, h := range list(p["highlight"]) {
		hl[int(num(h, 0))] = true
	}
	head := cmpOr(str(p["filename"]), str(p["language"]), "code")
	out := []string{StFaint.Render("┌ ") + StDim.Render(head)}
	limit := len(lines)
	if !r.open {
		limit = min(limit, 24)
	}
	nw := len(fmt.Sprint(start + limit))
	for i, l := range lines[:limit] {
		n := start + i
		mark := StFaint.Render("│")
		if hl[n] {
			mark = StAccent.Render("▌")
		}
		ln := StFaint.Render(fmt.Sprintf("%*d ", nw, n))
		out = append(out, mark+ln+StText.Render(ansi.Truncate(strings.ReplaceAll(l, "\t", "    "), max(w-nw-2, 4), "…")))
	}
	if limit < len(lines) {
		out = append(out, StFaint.Render(fmt.Sprintf("└ … %d more lines, click to open", len(lines)-limit)))
	} else {
		out = append(out, StFaint.Render("└"))
	}
	return out
}

func (r *uiRender) diff(title, patch string, w int) []string {
	add, del, files := 0, 0, 0
	lines := strings.Split(strings.TrimRight(patch, "\n"), "\n")
	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			files++
		case strings.HasPrefix(l, "+") && !strings.HasPrefix(l, "+++"):
			add++
		case strings.HasPrefix(l, "-") && !strings.HasPrefix(l, "---"):
			del++
		}
	}
	green, red := lipgloss.NewStyle().Foreground(Green), lipgloss.NewStyle().Foreground(Red)
	out := []string{StAccent.Render("▤ ") + StBold.Render(title) + "  " + StDim.Render(fmt.Sprintf("%d file%s ", files, map[bool]string{true: "", false: "s"}[files == 1])) + green.Render(fmt.Sprintf("+%d", add)) + " " + red.Render(fmt.Sprintf("−%d", del))}
	limit := len(lines)
	if !r.open {
		limit = min(limit, 30)
	}
	for _, l := range lines[:limit] {
		l = ansi.Truncate(strings.ReplaceAll(l, "\t", "    "), w, "…")
		switch {
		case strings.HasPrefix(l, "diff --git "):
			out = append(out, StBold.Render(strings.TrimPrefix(strings.SplitN(l, " b/", 2)[len(strings.SplitN(l, " b/", 2))-1], "")))
		case strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"), strings.HasPrefix(l, "index "), strings.HasPrefix(l, "new file"), strings.HasPrefix(l, "deleted file"):
		case strings.HasPrefix(l, "@@"):
			out = append(out, StFaint.Render(l))
		case strings.HasPrefix(l, "+"):
			out = append(out, green.Render(l))
		case strings.HasPrefix(l, "-"):
			out = append(out, red.Render(l))
		default:
			out = append(out, StDim.Render(l))
		}
	}
	if limit < len(lines) {
		out = append(out, StFaint.Render(fmt.Sprintf("… %d more lines, click to open", len(lines)-limit)))
	}
	return out
}

// InlineSpec, when set, draws specs of another catalog inline (the terminal UI sets it to draw
// /next workspace specs with its terminal components); ok is false for specs it doesn't take,
// which then render as rux ui specs.
var InlineSpec func(spec string, w int) (string, bool)

// widgetFence is a fenced json-render spec in an agent's reply: ```json-render ... ```.
var widgetFence = regexp.MustCompile("(?s)```(?:json-render|jsonrender|rux-ui)\\s*\\n(.*?)```")

// textWithWidgets renders a reply's markdown, drawing each fenced json-render spec in it as an
// inline widget (InlineSpec's catalog, else rux ui's) rather than as code.
func (t *Renderer) textWithWidgets(text string, w int) string {
	locs := widgetFence.FindAllStringSubmatchIndex(text, -1)
	if len(locs) == 0 {
		return t.markdown(text, w)
	}
	var parts []string
	at := 0
	for _, m := range locs {
		if s := strings.TrimSpace(text[at:m[0]]); s != "" {
			parts = append(parts, t.markdown(s, w))
		}
		parts = append(parts, t.UI(text[m[2]:m[3]], w, false))
		at = m[1]
	}
	if s := strings.TrimSpace(text[at:]); s != "" {
		parts = append(parts, t.markdown(s, w))
	}
	return strings.Join(parts, "\n")
}
