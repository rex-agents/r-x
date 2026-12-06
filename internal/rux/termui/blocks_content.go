package termui

// Content blocks: Heading, Text, Eyebrow, Badge, Metric, Callout, KeyValue, Button and Chart,
// and the HIG controls (Label, Toggle, Progress, Gauge, ListRow, TextField, SearchField,
// SegmentedControl, Picker, Slider, Stepper, MenuButton, ...) in their terminal form.

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/uispec"
	"github.com/rex-agents/r-x/internal/rux/wsdata"
)

func init() {
	register("Heading", block{render: renderHeading})
	register("Text", block{render: renderText})
	register("Eyebrow", block{render: func(c *Ctx, n *node, w, h int) []string {
		return []string{c.muted(strings.ToUpper(str(n.p, "text")))}
	}})
	register("Badge", block{render: func(c *Ctx, n *node, w, h int) []string {
		return []string{c.badge(str(n.p, "text"), str(n.p, "tone"), boolp(n.p, "dot"))}
	}})
	register("Metric", block{render: renderMetric})
	register("Callout", block{render: renderCallout})
	register("KeyValue", block{render: renderKeyValue})
	register("Button", block{render: renderButton, focus: true, key: keyPress})
	register("Chart", block{render: renderChart})

	// HIG controls.
	register("Label", block{render: func(c *Ctx, n *node, w, h int) []string {
		return []string{strings.TrimSpace(Icon(str(n.p, "icon")) + " " + cmpOr(str(n.p, "title"), str(n.p, "text")))}
	}})
	register("Toggle", block{render: renderToggle, focus: true, key: keyToggle})
	register("Progress", block{render: renderProgress})
	register("Gauge", block{render: renderProgress})
	register("ListRow", block{render: renderListRow, focus: true, key: keyPress})
	register("TextField", block{render: renderField, focus: true, key: keyField})
	register("SearchField", block{render: renderField, focus: true, key: keyField})
	register("SegmentedControl", block{render: renderChoice, focus: true, key: keyChoice})
	register("Picker", block{render: renderChoice, focus: true, key: keyChoice})
	register("Slider", block{render: renderProgress, degraded: "Progress"})
	register("Stepper", block{render: renderProgress, degraded: "Progress"})
	register("DatePicker", block{render: renderField, degraded: "TextField"})
	register("MenuButton", block{render: renderTrigger, focus: true, key: keyPress, degraded: "Button"})
	register("Alert", block{render: renderTrigger, focus: true, key: keyPress, degraded: "Button"})
	register("ConfirmationDialog", block{render: renderTrigger, focus: true, key: keyPress, degraded: "Button"})
	register("Collection", block{render: renderCollection, key: keyCollection, degraded: "Grid"})
}

var (
	mdBold = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	mdCode = regexp.MustCompile("`([^`]+)`")
	mdLink = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
)

// inline renders **bold**, `code` and [links](url) in s.
func (c *Ctx) inline(s string, base lipgloss.Style) string {
	type span struct {
		a, b int
		out  string
	}
	var spans []span
	for _, m := range mdLink.FindAllStringSubmatchIndex(s, -1) {
		spans = append(spans, span{m[0], m[1], base.Underline(true).Foreground(c.Theme.Accent).Render(s[m[2]:m[3]])})
	}
	for _, m := range mdBold.FindAllStringSubmatchIndex(s, -1) {
		spans = append(spans, span{m[0], m[1], base.Bold(true).Render(s[m[2]:m[3]])})
	}
	for _, m := range mdCode.FindAllStringSubmatchIndex(s, -1) {
		spans = append(spans, span{m[0], m[1], base.Foreground(c.Theme.Accent).Render(s[m[2]:m[3]])})
	}
	var sb strings.Builder
	at := 0
	for at < len(s) {
		next := -1
		for i, sp := range spans {
			if sp.a >= at && (next < 0 || sp.a < spans[next].a) {
				next = i
			}
		}
		if next < 0 {
			sb.WriteString(base.Render(s[at:]))
			break
		}
		if spans[next].a > at {
			sb.WriteString(base.Render(s[at:spans[next].a]))
		}
		sb.WriteString(spans[next].out)
		at = spans[next].b
	}
	return sb.String()
}

func renderHeading(c *Ctx, n *node, w, h int) []string {
	text := str(n.p, "text")
	if c.Theme.Upper {
		text = strings.ToUpper(text)
	}
	lvl := int(num(n.p, "level", 2))
	st := lipgloss.NewStyle().Bold(true)
	if lvl <= 2 {
		st = st.Foreground(c.Theme.Accent)
	}
	out := wrap(st.Render(text), w)
	if lvl == 1 {
		out = append(out, c.fg(c.Theme.Accent).Render(strings.Repeat("━", min(ansi.StringWidth(text), w))))
	}
	return out
}

func renderText(c *Ctx, n *node, w, h int) []string {
	st := lipgloss.NewStyle()
	if t := str(n.p, "tone"); t != "" && t != "default" {
		st = st.Foreground(c.Theme.Tone(t))
	}
	if str(n.p, "size") == "lg" || str(n.p, "weight") == "bold" {
		st = st.Bold(true)
	}
	if boolp(n.p, "truncate") {
		return []string{fit(c.inline(str(n.p, "text"), st), w)}
	}
	return wrap(c.inline(str(n.p, "text"), st), w)
}

func (c *Ctx) badge(text, tone string, dot bool) string {
	col := c.Theme.Tone(cmpOr(tone, "muted"))
	if tone == "" || tone == "default" {
		col = c.Theme.Muted
	}
	if dot {
		return c.fg(col).Render("● ") + text
	}
	return c.fg(col).Render("[" + text + "]")
}

func renderMetric(c *Ctx, n *node, w, h int) []string {
	val := uispec.Str(n.p["value"])
	st := lipgloss.NewStyle().Bold(true)
	if t := str(n.p, "tone"); t != "" && t != "default" {
		st = st.Foreground(c.Theme.Tone(t))
	}
	line := st.Render(val)
	// The workspace's parts: leading and accessory around the number, title in the label's place,
	// footer in the delta's and the trend's.
	if l, ok := c.slotInline(n, "leading", w/3); ok {
		line = l + " " + line
	}
	foot, hasFoot := c.slot(n, "footer", w, max(h-2, 1))
	if d := str(n.p, "delta"); d != "" && !hasFoot {
		col := c.Theme.Muted
		if strings.HasPrefix(d, "+") {
			col = c.Theme.Success
		} else if strings.HasPrefix(d, "-") || strings.HasPrefix(d, "−") {
			col = c.Theme.Danger
		}
		line += " " + c.fg(col).Render(d)
	}
	if a, ok := c.slotInline(n, "accessory", w/3); ok {
		line = spread(line, a, w)
	}
	title, ok := c.slotInline(n, "title", w)
	if !ok {
		title = c.muted(str(n.p, "label"))
	}
	out := []string{title, line}
	if hasFoot {
		return append(out, foot...)
	}
	// trend: a sparkline under the number (a source's history).
	var trend []float64
	for _, v := range asList(n.p["trend"]) {
		if f, ok := v.(float64); ok {
			trend = append(trend, f)
		}
	}
	if len(trend) >= 2 {
		out = append(out, c.spark(trend, max(w, 8)))
	}
	return out
}

func renderCallout(c *Ctx, n *node, w, h int) []string {
	col := c.Theme.Tone(cmpOr(str(n.p, "tone"), "info"))
	bar := c.fg(col).Render("▌ ")
	var out []string
	// The workspace's parts: leading before the title, title, body for the text, actions under it.
	lead, hasLead := c.slotInline(n, "leading", (w-2)/3)
	title, ok := c.slotInline(n, "title", max(w-2-ansi.StringWidth(lead)-1, 1))
	if !ok && str(n.p, "title") != "" {
		title = lipgloss.NewStyle().Bold(true).Foreground(col).Render(str(n.p, "title"))
	}
	if hasLead {
		title = strings.TrimSpace(lead + " " + title)
	}
	if title != "" {
		out = append(out, bar+title)
	}
	body, ok := c.slot(n, "body", w-2, max(h-len(out), 1))
	if !ok {
		body = wrap(c.inline(str(n.p, "text"), lipgloss.NewStyle()), w-2)
	}
	for _, l := range body {
		out = append(out, bar+l)
	}
	if a, ok := c.slotInline(n, "actions", w-2); ok {
		out = append(out, bar+a)
	}
	return out
}

func renderKeyValue(c *Ctx, n *node, w, h int) []string {
	items, _ := n.p["items"].([]any)
	lw := 0
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			lw = max(lw, utf8.RuneCountInString(cmpOr(str(m, "label"), str(m, "key"))))
		}
	}
	lw = min(lw, w/2)
	var out []string
	for i, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		// An item template draws the pair its own way, $item = {label, value}.
		if l, ok := c.template(n, "item", map[string]any{"label": cmpOr(str(m, "label"), str(m, "key")), "value": m["value"]}, i, w, max(h-len(out), 1)); ok {
			out = append(out, l...)
			continue
		}
		out = append(out, c.muted(fit(cmpOr(str(m, "label"), str(m, "key")), lw))+"  "+uispec.Str(m["value"]))
	}
	return out
}

func renderButton(c *Ctx, n *node, w, h int) []string {
	label := cmpOr(str(n.p, "label"), str(n.p, "title"), str(n.p, "text"), "Button")
	if ic := str(n.p, "icon"); ic != "" {
		label = Icon(ic) + " " + label
	}
	st := lipgloss.NewStyle()
	switch str(n.p, "variant") {
	case "primary":
		st = st.Bold(true).Foreground(c.Theme.Accent)
	case "danger":
		st = st.Foreground(c.Theme.Danger)
	case "ghost":
		st = st.Foreground(c.Theme.Muted)
	}
	if c.Focus == n.id {
		return []string{lipgloss.NewStyle().Bold(true).Foreground(c.Theme.AccentText).Background(c.Theme.Accent).Render("[ " + label + " ]")}
	}
	return []string{st.Render("[ " + label + " ]")}
}

func keyPress(c *Ctx, n *node, k string) (bool, []Action) {
	if k != "enter" && k != " " && k != "space" {
		return false, nil
	}
	return true, c.fire(n, "press")
}

// bindPath is the state path a prop is two-way bound to ({"$bindState": "/path"}), or "".
func bindPath(n *node, prop string) string {
	if m, ok := n.el.Props[prop].(map[string]any); ok {
		p, _ := m["$bindState"].(string)
		return p
	}
	return ""
}

func renderToggle(c *Ctx, n *node, w, h int) []string {
	mark := "[ ]"
	if boolp(n.p, "value") {
		mark = c.accent("[✓]")
	}
	label := str(n.p, "label")
	if c.Focus == n.id {
		label = c.accent(label)
	}
	out := []string{mark + " " + label}
	if d := str(n.p, "description"); d != "" {
		out = append(out, "    "+c.muted(d))
	}
	return out
}

func keyToggle(c *Ctx, n *node, k string) (bool, []Action) {
	if k != "enter" && k != " " && k != "space" {
		return false, nil
	}
	if p := bindPath(n, "value"); p != "" {
		c.State.Set(p, !boolp(n.p, "value"))
	}
	return true, c.fire(n, "change")
}

// bar draws frac (0-1) as a w-wide bar.
func (c *Ctx) bar(frac float64, w int, col lipgloss.TerminalColor) string {
	frac = math.Max(0, math.Min(1, frac))
	full := int(math.Round(frac * float64(w)))
	return c.fg(col).Render(strings.Repeat("█", full)) + c.fg(c.Theme.Border).Render(strings.Repeat("░", w-full))
}

func renderProgress(c *Ctx, n *node, w, h int) []string {
	label := cmpOr(str(n.p, "label"), str(n.p, "title"))
	v, has := n.p["value"].(float64)
	lo, hi := num(n.p, "min", 0), num(n.p, "max", 1)
	if hi <= lo {
		hi = lo + 1
	}
	if !has {
		return []string{c.accent("⠋ ") + cmpOr(label, "Working…")}
	}
	if hi == 1 && v > 1 {
		hi = 100
	}
	frac := (v - lo) / (hi - lo)
	pct := fmt.Sprintf(" %3.0f%%", frac*100)
	bw := max(w-ansi.StringWidth(pct), 4)
	var out []string
	if label != "" {
		out = append(out, label)
	}
	return append(out, c.bar(frac, bw, c.Theme.Tone(cmpOr(str(n.p, "tone"), "accent")))+pct)
}

func renderListRow(c *Ctx, n *node, w, h int) []string {
	// The workspace's parts: leading (the icon's place), title, subtitle, trailing (the value's),
	// accessory (the chevron's) and actions (the swipe actions, shown while it has focus).
	title, ok := c.slotInline(n, "title", w*2/3)
	if !ok {
		title = str(n.p, "title")
	}
	if lead, ok := c.slotInline(n, "leading", w/4); ok {
		title = lead + " " + title
	} else if ic := str(n.p, "icon"); ic != "" {
		title = Icon(ic) + " " + title
	}
	trail, ok := c.slotInline(n, "trailing", w/3)
	if !ok {
		trail = cmpOr(str(n.p, "value"), str(n.p, "trailing"))
	}
	if acc, ok := c.slotInline(n, "accessory", w/4); ok {
		trail = strings.TrimSpace(trail + " " + acc)
	} else if str(n.p, "accessory") == "chevron" || n.el.On["press"] != nil {
		trail = strings.TrimSpace(trail + " ›")
	}
	left := title
	if c.Focus == n.id {
		left = c.accent("▸ ") + lipgloss.NewStyle().Bold(true).Render(title)
	} else {
		left = "  " + left
	}
	gap := w - ansi.StringWidth(left) - ansi.StringWidth(trail)
	out := []string{left + strings.Repeat(" ", max(gap, 1)) + c.muted(trail)}
	if s, ok := c.slot(n, "subtitle", w-2, max(h-1, 1)); ok {
		for _, l := range s {
			out = append(out, "  "+l)
		}
	} else if s := str(n.p, "subtitle"); s != "" {
		out = append(out, "  "+c.muted(s))
	}
	if c.Focus == n.id {
		if a, ok := c.slotInline(n, "actions", w-2); ok {
			out = append(out, "  "+a)
		}
	}
	return out
}

func renderField(c *Ctx, n *node, w, h int) []string {
	label := str(n.p, "label")
	val := str(n.p, "value")
	shown := val
	if shown == "" {
		shown = c.muted(cmpOr(str(n.p, "placeholder"), " "))
	}
	if n.el.Type == "SearchField" {
		shown = "⌕ " + shown
	}
	fw := max(w-2, 4)
	if c.Focus == n.id {
		shown += c.accent("▏")
	}
	field := c.fg(c.Theme.Border).Render("[") + fit(shown, fw) + c.fg(c.Theme.Border).Render("]")
	if c.Focus == n.id {
		field = c.accent("[") + fit(shown, fw) + c.accent("]")
	}
	var out []string
	if label != "" {
		out = append(out, c.muted(label))
	}
	return append(out, field)
}

// Typing reports whether the focused element takes text, so keys like q go to it.
func (c *Ctx) Typing() bool {
	if registry[c.FocusedType()].typing {
		return true
	}
	switch c.FocusedType() {
	case "TextField", "SearchField":
		return true
	case "Chat", "Conversation":
		return c.ChatThread() != "" // an empty one has no composer
	case "AgentSession", "LeadChat", "NewThread":
		return true // its chat's composer, or its own
	}
	return false
}

func keyField(c *Ctx, n *node, k string) (bool, []Action) {
	p := bindPath(n, "value")
	val := str(n.p, "value")
	switch {
	case k == "enter":
		return true, c.fire(n, "submit")
	case k == "backspace":
		if p != "" && val != "" {
			r := []rune(val)
			c.State.Set(p, string(r[:len(r)-1]))
		}
		return true, nil
	case k == "esc" && n.el.Type == "SearchField" && val != "":
		if p != "" {
			c.State.Set(p, "")
		}
		return true, nil
	case k == "space" || k == " ":
		k = " "
	}
	if utf8.RuneCountInString(k) == 1 {
		if p != "" {
			c.State.Set(p, val+k)
		}
		return true, nil
	}
	return false, nil
}

func choiceOptions(n *node) []string {
	l, _ := n.p["options"].([]any)
	if l == nil {
		l, _ = n.p["items"].([]any)
	}
	var out []string
	for _, o := range l {
		if m, ok := o.(map[string]any); ok {
			out = append(out, cmpOr(str(m, "label"), str(m, "value")))
		} else {
			out = append(out, uispec.Str(o))
		}
	}
	return out
}

func choiceValue(n *node, i int) any {
	l, _ := n.p["options"].([]any)
	if l == nil {
		l, _ = n.p["items"].([]any)
	}
	if i < 0 || i >= len(l) {
		return nil
	}
	if m, ok := l[i].(map[string]any); ok {
		if v, ok := m["value"]; ok {
			return v
		}
		// A HIG option ({id, label}) is chosen by its id, as on the web.
		if v, ok := m["id"]; ok {
			return v
		}
		return m["label"]
	}
	return l[i]
}

// optionRow is an option as $item and /event/item: {id, label, selected} (blocks/hig.tsx optionRow).
func optionRow(n *node, i int, label string, cur int) map[string]any {
	return map[string]any{"id": choiceValue(n, i), "label": label, "selected": i == cur}
}

func renderChoice(c *Ctx, n *node, w, h int) []string {
	opts := choiceOptions(n)
	cur := 0
	for i := range opts {
		if uispec.Str(choiceValue(n, i)) == uispec.Str(n.p["value"]) {
			cur = i
		}
	}
	var out []string
	if l := str(n.p, "label"); l != "" {
		out = append(out, c.muted(l))
	}
	// An option template draws each segment's content, the option as $item.
	if n.hasSlot("option") {
		drawn := make([]string, len(opts))
		for i, o := range opts {
			drawn[i], _ = c.templateInline(n, "option", optionRow(n, i, o, cur), i, w)
		}
		opts = drawn
	}
	return append(out, c.tabStrip(opts, cur, c.Focus == n.id, w))
}

func keyChoice(c *Ctx, n *node, k string) (bool, []Action) {
	opts := choiceOptions(n)
	if len(opts) == 0 {
		return false, nil
	}
	cur := 0
	for i := range opts {
		if uispec.Str(choiceValue(n, i)) == uispec.Str(n.p["value"]) {
			cur = i
		}
	}
	switch k {
	case "left", "h":
		cur = (cur - 1 + len(opts)) % len(opts)
	case "right", "l":
		cur = (cur + 1) % len(opts)
	default:
		return c.rowKey(n, k, optionRow(n, cur, opts[cur], cur))
	}
	if p := bindPath(n, "value"); p != "" {
		c.State.Set(p, choiceValue(n, cur))
	}
	return true, append(c.fire(n, "change"), c.itemEvent(n, "select", optionRow(n, cur, opts[cur], cur))...)
}

// ---- Chart ----

func (c *Ctx) seriesColors() []lipgloss.TerminalColor {
	return []lipgloss.TerminalColor{c.Theme.Accent, c.Theme.Success, c.Theme.Warning, c.Theme.Info, c.Theme.Danger, c.Theme.Muted, c.Theme.Accent, c.Theme.Success}
}

type series struct {
	name string
	data []float64
}

func chartSeries(p map[string]any) []series {
	l, _ := p["series"].([]any)
	var out []series
	for _, s := range l {
		m, ok := s.(map[string]any)
		if !ok {
			continue
		}
		var d []float64
		for _, x := range asList(m["data"]) {
			d = append(d, uispec.Num(x, 0))
		}
		out = append(out, series{str(m, "name"), d})
	}
	return out
}

func asList(v any) []any { l, _ := v.([]any); return l }

// chartData is a Chart's labels and series (web/src/blocks/chartModel.ts): rows with an x field and
// y fields ("turns", or [{field, name}]), else the labels and series given.
func chartData(p map[string]any) ([]string, []series) {
	rows, ok := p["rows"].([]any)
	if !ok {
		return strs(p["labels"]), chartSeries(p)
	}
	x := str(p, "x")
	type yf struct{ field, name string }
	var ys []yf
	switch y := p["y"].(type) {
	case string:
		ys = []yf{{y, y}}
	case []any:
		for _, e := range y {
			if m, ok := e.(map[string]any); ok {
				ys = append(ys, yf{str(m, "field"), cmpOr(str(m, "name"), str(m, "field"))})
			}
		}
	}
	labels := make([]string, len(rows))
	for i, r := range rows {
		if x != "" {
			labels[i] = uispec.Str(wsdata.Field(r, x))
		} else {
			labels[i] = strconv.Itoa(i + 1)
		}
	}
	var out []series
	for _, y := range ys {
		d := make([]float64, len(rows))
		for i, r := range rows {
			d[i] = uispec.Num(wsdata.Field(r, y.field), 0)
		}
		out = append(out, series{y.name, d})
	}
	return labels, out
}

func renderChart(c *Ctx, n *node, w, h int) (out []string) {
	out = c.chartHead(n, w)
	labels, ss := chartData(n.p)
	unit := str(n.p, "unit")
	if len(ss) == 0 || len(ss[0].data) == 0 {
		if l, ok := c.slot(n, "empty", w, max(h, 1)); ok {
			return l
		}
		return append(out, c.muted("no data"))
	}
	// The footer slot goes under the plot (web: ChartFrame's footer).
	if foot, ok := c.slot(n, "footer", w, 2); ok {
		h -= len(foot)
		defer func() { out = append(out, foot...) }()
	}
	ch := max(min(int(num(n.p, "height", 160)/24), h-len(out)-2), 2)
	switch str(n.p, "kind") {
	case "rank":
		return append(out, c.rankBars(labels, ss[0].data, unit, w)...)
	case "heat":
		return append(out, c.heat(ss[0].data, w), c.muted(axis(labels, w)))
	case "bar":
		out = append(out, c.columns(ss[0].data, w-6, ch, unit)...)
	default:
		out = append(out, c.braille(ss, w-6, ch, unit, str(n.p, "kind") == "area")...)
	}
	out = append(out, "      "+c.muted(axis(labels, w-6)))
	if len(ss) > 1 {
		var leg []string
		for i, s := range ss {
			leg = append(leg, c.fg(c.seriesColors()[i%8]).Render("━ ")+s.name)
		}
		out = append(out, strings.Join(leg, "  "))
	}
	return out
}

// chartHead is the title and subtitle, or the header slot; the actions slot at the first line's right.
func (c *Ctx) chartHead(n *node, w int) []string {
	out, ok := c.slot(n, "header", w, 2)
	if !ok {
		if t := str(n.p, "title"); t != "" {
			out = append(out, lipgloss.NewStyle().Bold(true).Render(t))
		}
		if s := str(n.p, "subtitle"); s != "" {
			out = append(out, c.muted(s))
		}
	}
	if a, ok := c.slotLine(n, "actions", w/2); ok {
		if len(out) == 0 {
			out = []string{""}
		}
		out[0] = spread(ansi.Truncate(out[0], w-ansi.StringWidth(a)-1, "…"), a, w)
	}
	return out
}

// axis spreads the first, middle and last labels over w columns.
func axis(labels []string, w int) string {
	if len(labels) == 0 || w < 8 {
		return ""
	}
	first, last := labels[0], labels[len(labels)-1]
	mid := labels[len(labels)/2]
	if len(labels) < 3 || w < ansi.StringWidth(first+mid+last)+4 {
		return fit(first, w-ansi.StringWidth(last)) + last
	}
	half := (w - ansi.StringWidth(mid)) / 2
	return fit(first, half) + mid + strings.Repeat(" ", max(w-half-ansi.StringWidth(mid)-ansi.StringWidth(last), 1)) + last
}

func bounds(ss []series) (lo, hi float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	for _, s := range ss {
		for _, v := range s.data {
			lo, hi = math.Min(lo, v), math.Max(hi, v)
		}
	}
	lo = math.Min(lo, 0)
	if hi <= lo {
		hi = lo + 1
	}
	return
}

func yLabel(v float64, unit string) string {
	s := uispec.Str(math.Round(v*10) / 10)
	if unit == "$" {
		s = "$" + s
	} else if unit == "%" {
		s += "%"
	}
	return fmt.Sprintf("%5s ", ansi.Truncate(s, 5, ""))
}

// braille draws line (or area) series with braille dots: 2×4 dots per cell.
func (c *Ctx) braille(ss []series, w, h int, unit string, area bool) []string {
	w = max(w, 4)
	lo, hi := bounds(ss)
	dw, dh := w*2, h*4
	cells := make([][]rune, h)
	owner := make([][]int, h)
	for i := range cells {
		cells[i] = make([]rune, w)
		owner[i] = make([]int, w)
		for j := range owner[i] {
			owner[i][j] = -1
		}
	}
	bit := [4][2]rune{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}
	set := func(x, y, si int) {
		if x < 0 || x >= dw || y < 0 || y >= dh {
			return
		}
		cy, cx := y/4, x/2
		cells[cy][cx] |= bit[y%4][x%2]
		owner[cy][cx] = si
	}
	for si, s := range ss {
		n := len(s.data)
		prevY := -1
		for x := 0; x < dw; x++ {
			fi := float64(x) / float64(max(dw-1, 1)) * float64(max(n-1, 0))
			i := int(fi)
			v := s.data[i]
			if i+1 < n {
				v += (s.data[i+1] - v) * (fi - float64(i))
			}
			y := dh - 1 - int(math.Round((v-lo)/(hi-lo)*float64(dh-1)))
			if area {
				for yy := y; yy < dh; yy++ {
					set(x, yy, si)
				}
			} else {
				set(x, y, si)
				if prevY >= 0 {
					for yy := min(prevY, y); yy <= max(prevY, y); yy++ {
						set(x, yy, si)
					}
				}
			}
			prevY = y
		}
	}
	cols := c.seriesColors()
	out := make([]string, h)
	for r := 0; r < h; r++ {
		var sb strings.Builder
		switch r {
		case 0:
			sb.WriteString(c.muted(yLabel(hi, unit)))
		case h - 1:
			sb.WriteString(c.muted(yLabel(lo, unit)))
		default:
			sb.WriteString("      ")
		}
		for x := 0; x < w; x++ {
			if cells[r][x] == 0 {
				sb.WriteByte(' ')
				continue
			}
			sb.WriteString(c.fg(cols[owner[r][x]%8]).Render(string(0x2800 + cells[r][x])))
		}
		out[r] = sb.String()
	}
	return out
}

var eighths = []rune(" ▁▂▃▄▅▆▇█")

// columns draws one series as vertical bars.
func (c *Ctx) columns(data []float64, w, h int, unit string) []string {
	lo, hi := bounds([]series{{data: data}})
	n := len(data)
	bw := max(w/max(n, 1), 1)
	out := make([]string, h)
	for r := 0; r < h; r++ {
		var sb strings.Builder
		switch r {
		case 0:
			sb.WriteString(c.muted(yLabel(hi, unit)))
		case h - 1:
			sb.WriteString(c.muted(yLabel(lo, unit)))
		default:
			sb.WriteString("      ")
		}
		for i := 0; i < n && (i+1)*bw <= w; i++ {
			v := (data[i] - lo) / (hi - lo) * float64(h*8)
			level := int(math.Round(v)) - (h-1-r)*8
			ch := ' '
			if level >= 8 {
				ch = '█'
			} else if level > 0 {
				ch = eighths[level]
			}
			cell := strings.Repeat(string(ch), max(bw-1, 1))
			sb.WriteString(c.fg(c.Theme.Accent).Render(cell))
			if bw > 1 {
				sb.WriteByte(' ')
			}
		}
		out[r] = sb.String()
	}
	return out
}

func (c *Ctx) rankBars(labels []string, data []float64, unit string, w int) []string {
	_, hi := bounds([]series{{data: data}})
	lw := 0
	for _, l := range labels {
		lw = max(lw, ansi.StringWidth(l))
	}
	lw = min(lw, w/3)
	var out []string
	for i, v := range data {
		l := ""
		if i < len(labels) {
			l = labels[i]
		}
		val := strings.TrimSpace(yLabel(v, unit))
		bw := max(w-lw-ansi.StringWidth(val)-2, 4)
		full := int(math.Round(v / hi * float64(bw)))
		out = append(out, fit(l, lw)+" "+c.fg(c.Theme.Accent).Render(strings.Repeat("█", max(full, 0)))+" "+c.muted(val))
	}
	return out
}

func (c *Ctx) heat(data []float64, w int) string {
	lo, hi := bounds([]series{{data: data}})
	shades := []rune(" ░▒▓█")
	var sb strings.Builder
	for i := 0; i < w; i++ {
		v := data[i*len(data)/max(w, 1)]
		sb.WriteRune(shades[int(math.Round((v-lo)/(hi-lo)*4))])
	}
	return c.fg(c.Theme.Accent).Render(sb.String())
}
