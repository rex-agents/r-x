package termui

// Insight blocks: the host, spend and activity blocks, from the authority's overview
// (/api/overview), sampled history (/api/next/metrics), live samples the host takes while the
// TUI is open, and the workspace's version history. The host provides them through Insights;
// without it (a test, an inline widget with no connection) the blocks say they're waiting.

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Overview is GET /api/overview's host and guests.
type Overview struct {
	Host struct {
		Name     string    `json:"name"`
		CPUs     int       `json:"cpus"`
		MemBytes int64     `json:"mem_bytes"`
		Load     []float64 `json:"load"`
	} `json:"host"`
	Guests []Guest `json:"guests"`
}

// Guest is one guest in the overview.
type Guest struct {
	Name        string  `json:"name"`
	Phase       string  `json:"phase"`
	CPU         float64 `json:"cpu"`
	MemBytes    int64   `json:"mem_bytes"`
	ThreadTitle string  `json:"thread_title,omitempty"`
	Streaming   bool    `json:"streaming"`
}

// Point is one bucket of agent turns.
type Point struct {
	Label string `json:"label"`
	Turns int    `json:"turns"`
}

// Metrics is GET /api/next/metrics.
type Metrics struct {
	TurnsTotal int     `json:"turns_total"`
	Days       []Point `json:"days"`
	Hours      []Point `json:"hours"`
	Projects   []struct {
		Project string `json:"project"`
		Turns   int    `json:"turns"`
	} `json:"projects"`
	Usage struct {
		Windows []struct {
			Name   string  `json:"name"`
			Pct    float64 `json:"pct"`
			Resets string  `json:"resets"`
		} `json:"windows"`
		Note string `json:"note"`
	} `json:"usage"`
	Hosts []struct {
		Host    string    `json:"host"`
		Labels  []string  `json:"labels"`
		Load    []float64 `json:"load"`
		Mem     []float64 `json:"mem"`
		Guests  []float64 `json:"guests"`
		Samples int       `json:"samples"`
	} `json:"hosts"`
}

// LivePoint is a sample the host took while the TUI was open, for Pulse's sparklines.
type LivePoint struct {
	Working, Waiting, Guests int
	Load                     float64
}

// History is GET /api/next/workspace/history.
type History struct {
	Cursor  int `json:"cursor"`
	Entries []struct {
		V     int       `json:"v"`
		At    time.Time `json:"at"`
		By    string    `json:"by"`
		Who   string    `json:"who"`
		Label string    `json:"label"`
	} `json:"entries"`
}

// Insights is the data the insight blocks show. A Data that implements it gets them; any
// method may return nil while the first fetch is under way.
type Insights interface {
	Overview() *Overview
	Metrics() *Metrics
	Live() []LivePoint
	History() *History
}

func init() {
	register("HostMonitor", block{render: renderHostMonitor})
	register("Usage", block{render: renderUsage})
	register("Pulse", block{render: renderPulse})
	register("ActivityChart", block{render: renderActivity})
	register("ProjectActivity", block{render: renderProjectActivity})
	register("HostCharts", block{render: renderHostCharts})
	register("SubscriptionUsage", block{render: renderSubscription})
	register("WorkspaceHistory", block{render: renderHistory, fill: true, focus: true, key: keyHistory})
}

func (c *Ctx) insights() Insights {
	in, _ := c.Data.(Insights)
	return in
}

func (c *Ctx) waiting(what string) []string { return []string{c.muted("Loading " + what + "…")} }

func (c *Ctx) bold(s string) string { return lipgloss.NewStyle().Bold(true).Render(s) }

func bytesStr(n int64) string {
	if n <= 0 {
		return "0"
	}
	u := []string{"B", "KB", "MB", "GB", "TB"}
	i := min(int(math.Log(float64(n))/math.Log(1024)), len(u)-1)
	v := float64(n) / math.Pow(1024, float64(i))
	if i >= 3 {
		return fmt.Sprintf("%.1f %s", v, u[i])
	}
	return fmt.Sprintf("%.0f %s", v, u[i])
}

// meter is a labelled bar: "label ████░░░░ value".
func (c *Ctx) meter(label, value string, frac float64, w int, col lipgloss.TerminalColor) string {
	lw := min(ansi.StringWidth(label), w/3)
	bw := max(w-lw-ansi.StringWidth(value)-2, 4)
	return fit(label, lw) + " " + c.bar(frac, bw, col) + " " + c.muted(value)
}

func (c *Ctx) toneFor(frac float64) lipgloss.TerminalColor {
	switch {
	case frac > 0.9:
		return c.Theme.Danger
	case frac > 0.7:
		return c.Theme.Warning
	}
	return c.Theme.Accent
}

func renderHostMonitor(c *Ctx, n *node, w, h int) []string {
	in := c.insights()
	if in == nil || in.Overview() == nil {
		return c.waiting("the host")
	}
	ov := in.Overview()
	load := 0.0
	if len(ov.Host.Load) > 0 {
		load = ov.Host.Load[0]
	}
	frac := math.Min(1, load/math.Max(1, float64(ov.Host.CPUs)))
	running := 0
	for _, g := range ov.Guests {
		if g.Phase == "running" {
			running++
		}
	}
	var parts []string
	if ov.Host.CPUs > 0 {
		parts = append(parts, fmt.Sprintf("%d CPUs", ov.Host.CPUs))
	}
	if ov.Host.MemBytes > 0 {
		parts = append(parts, bytesStr(ov.Host.MemBytes))
	}
	info := c.muted(strings.Join(parts, " · "))
	out := []string{spread(c.bold(ov.Host.Name), info, w),
		c.meter(fmt.Sprintf("Load %.1f", load), fmt.Sprintf("%.0f%%", frac*100), frac, w, c.toneFor(frac)),
		fmt.Sprintf("%s %s   %s %s", c.bold(fmt.Sprint(running)), c.muted("guests running"), c.bold(fmt.Sprint(len(ov.Guests))), c.muted("in all"))}
	if _, ok := n.p["showGuests"]; ok && !boolp(n.p, "showGuests") {
		return out
	}
	if len(ov.Guests) > 0 {
		out = append(out, "")
	}
	for _, g := range ov.Guests {
		phase := g.Phase
		col := c.statusColor(phase)
		if g.Streaming {
			col, phase = c.Theme.Accent, phase+" ⟳"
		}
		name := cmpOr(g.ThreadTitle, g.Name)
		out = append(out, spread(c.fg(col).Render("● ")+ansi.Truncate(name, max(w-14, 4), "…"), c.muted(phase), w))
		if g.Phase == "running" {
			out = append(out, "  "+c.muted(ansi.Truncate(fmt.Sprintf("%s · %.0f%% CPU · %s", g.Name, g.CPU, bytesStr(g.MemBytes)), w-2, "…")))
		}
	}
	return out
}

func money(v float64) string {
	if v >= 100 {
		return fmt.Sprintf("$%.0f", v)
	}
	return fmt.Sprintf("$%.2f", v)
}

func renderUsage(c *Ctx, n *node, w, h int) []string {
	if c.Data == nil {
		return c.waiting("spend")
	}
	var ts []struct {
		title string
		cost  float64
	}
	total, today := 0.0, 0.0
	for _, t := range c.Data.Threads() {
		if t.Cost <= 0 {
			continue
		}
		total += t.Cost
		today += t.CostToday
		ts = append(ts, struct {
			title string
			cost  float64
		}{cmpOr(t.Title, t.ID), t.Cost})
	}
	sort.SliceStable(ts, func(i, j int) bool { return ts[i].cost > ts[j].cost })
	out := []string{fmt.Sprintf("%s %s   %s %s", c.bold(money(total)), c.muted("all threads"), c.bold(money(today)), c.muted("today")), ""}
	for i, t := range ts {
		if i == 6 {
			break
		}
		out = append(out, c.meter(t.title, money(t.cost), t.cost/ts[0].cost, w, c.Theme.Accent))
	}
	if len(ts) == 0 {
		out = append(out, c.muted("No spend reported yet."))
	}
	return append(out, "", c.muted(ansi.Truncate("API-equivalent spend reported by each thread's agent.", w, "…")))
}

// spark is a one-line sparkline.
func (c *Ctx) spark(data []float64, w int) string {
	if len(data) == 0 {
		return ""
	}
	if len(data) > w {
		data = data[len(data)-w:]
	}
	lo, hi := bounds([]series{{data: data}})
	var sb strings.Builder
	for _, v := range data {
		sb.WriteRune(eighths[1+int(math.Round((v-lo)/(hi-lo)*7))])
	}
	return c.fg(c.Theme.Accent).Render(sb.String())
}

func renderPulse(c *Ctx, n *node, w, h int) []string {
	var live []LivePoint
	if in := c.insights(); in != nil {
		live = in.Live()
	}
	var last LivePoint
	if len(live) > 0 {
		last = live[len(live)-1]
	}
	pick := func(f func(LivePoint) float64) []float64 {
		var d []float64
		for _, p := range live {
			d = append(d, f(p))
		}
		return d
	}
	tiles := []struct {
		label, value string
		data         []float64
	}{
		{"Agents working", fmt.Sprint(last.Working), pick(func(p LivePoint) float64 { return float64(p.Working) })},
		{"Waiting for you", fmt.Sprint(last.Waiting), pick(func(p LivePoint) float64 { return float64(p.Waiting) })},
		{"Host load", fmt.Sprintf("%.1f", last.Load), pick(func(p LivePoint) float64 { return p.Load })},
		{"Guests running", fmt.Sprint(last.Guests), pick(func(p LivePoint) float64 { return float64(p.Guests) })},
	}
	cols := 2
	if w >= 88 {
		cols = 4
	} else if w < 36 {
		cols = 1
	}
	tw := (w - (cols-1)*2) / cols
	var out []string
	for i := 0; i < len(tiles); i += cols {
		rows := make([]string, 3)
		for j := i; j < i+cols && j < len(tiles); j++ {
			t := tiles[j]
			sp := c.spark(t.data, tw)
			if len(t.data) < 3 {
				sp = c.muted("gathering…")
			}
			cell := []string{c.muted(t.label), c.bold(t.value), sp}
			for r := range rows {
				if j > i {
					rows[r] += "  "
				}
				rows[r] += fit(cell[r], tw)
			}
		}
		out = append(out, rows...)
		out = append(out, "")
	}
	spend := 0.0
	if c.Data != nil {
		for _, t := range c.Data.Threads() {
			spend += t.Cost
		}
	}
	return append(out, c.muted(ansi.Truncate(fmt.Sprintf("Live since you opened rux · %d samples · $%.2f spent across threads", len(live), spend), w, "…")))
}

func (c *Ctx) metrics() *Metrics {
	if in := c.insights(); in != nil {
		return in.Metrics()
	}
	return nil
}

func renderActivity(c *Ctx, n *node, w, h int) []string {
	m := c.metrics()
	if m == nil {
		return c.waiting("activity")
	}
	pts, title, span := m.Days, "Turns per day", "in two weeks"
	if str(n.p, "range") == "24h" {
		pts, title, span = m.Hours, "Turns, last 24 hours", "today and overnight"
	}
	var labels []string
	var data []float64
	total := 0
	for _, p := range pts {
		labels = append(labels, p.Label)
		data = append(data, float64(p.Turns))
		total += p.Turns
	}
	out := []string{c.bold(title), c.muted(fmt.Sprintf("%d turns %s", total, span))}
	if len(data) == 0 {
		return append(out, c.muted("no data yet"))
	}
	ch := max(min(h-4, 8), 2)
	switch str(n.p, "kind") {
	case "heat":
		return append(out, c.heat(data, w), c.muted(axis(labels, w)))
	case "area":
		out = append(out, c.braille([]series{{"turns", data}}, w-6, ch, "", true)...)
	default:
		out = append(out, c.columns(data, w-6, ch, "")...)
	}
	return append(out, "      "+c.muted(axis(labels, w-6)))
}

func renderProjectActivity(c *Ctx, n *node, w, h int) []string {
	m := c.metrics()
	if m == nil {
		return c.waiting("activity")
	}
	var labels []string
	var data []float64
	for _, p := range m.Projects {
		l := p.Project
		if i := strings.LastIndex(l, "/"); i >= 0 {
			l = l[i+1:]
		}
		labels = append(labels, l)
		data = append(data, float64(p.Turns))
	}
	out := []string{c.bold("Turns by project"), c.muted("all time")}
	if len(data) == 0 {
		return append(out, c.muted("no data yet"))
	}
	return append(out, c.rankBars(labels, data, "", w)...)
}

func renderHostCharts(c *Ctx, n *node, w, h int) []string {
	m := c.metrics()
	if m == nil {
		return c.waiting("host history")
	}
	host := str(n.p, "host")
	var out []string
	for _, hs := range m.Hosts {
		if host != "" && hs.Host != host {
			continue
		}
		sub := "last 6 hours"
		if hs.Samples < 4 {
			sub = "filling in as samples arrive"
		}
		out = append(out, c.bold(hs.Host+": load and memory"), c.muted(sub))
		out = append(out, c.braille([]series{{"CPU load", hs.Load}, {"Memory", hs.Mem}}, w-6, max(min(h/3, 6), 2), "%", false)...)
		out = append(out, "      "+c.muted(axis(hs.Labels, w-6)),
			c.fg(c.Theme.Accent).Render("━ ")+"CPU load  "+c.fg(c.Theme.Success).Render("━ ")+"Memory", "")
		out = append(out, c.muted("Guests running ")+c.spark(hs.Guests, w-15), "")
	}
	if len(out) == 0 {
		return []string{c.muted("No host history yet. Samples arrive every 30 seconds.")}
	}
	return out
}

var windowNames = map[string]string{"five_hour": "5-hour window", "seven_day": "This week", "seven_day_opus": "Opus this week", "seven_day_sonnet": "Sonnet this week"}

func renderSubscription(c *Ctx, n *node, w, h int) []string {
	m := c.metrics()
	if m == nil {
		return c.waiting("usage")
	}
	if len(m.Usage.Windows) == 0 {
		note := cmpOr(m.Usage.Note, "API keys have no subscription limits.")
		if strings.Contains(note, "403") || strings.Contains(strings.ToLower(note), "scope") {
			note = "The Claude token rux uses can run models but isn't allowed to read usage. A token from claude login (with the user:profile scope) can."
		}
		return append([]string{c.fg(c.Theme.Info).Render("ℹ ") + c.bold("Subscription limits aren't available")}, wrap(c.muted(note), w)...)
	}
	now := time.Now()
	if c.Data != nil {
		now = c.Data.Now()
	}
	var out []string
	for _, win := range m.Usage.Windows {
		label := windowNames[win.Name]
		if label == "" {
			label = strings.ReplaceAll(win.Name, "_", " ")
		}
		val := fmt.Sprintf("%.0f%%", win.Pct)
		if t, err := time.Parse(time.RFC3339, win.Resets); err == nil && t.After(now) {
			hrs := int(math.Round(t.Sub(now).Hours()))
			if hrs >= 24 {
				val += fmt.Sprintf(" · resets in %dd", int(math.Round(float64(hrs)/24)))
			} else {
				val += fmt.Sprintf(" · resets in %dh", hrs)
			}
		}
		out = append(out, c.meter(label, val, win.Pct/100, w, c.toneFor(win.Pct/100)))
	}
	return out
}

// ---- WorkspaceHistory: the versions, newest first; enter restores one ----

func (c *Ctx) history() *History {
	if in := c.insights(); in != nil {
		return in.History()
	}
	return nil
}

func renderHistory(c *Ctx, n *node, w, h int) []string {
	hs := c.history()
	if hs == nil {
		return c.waiting("versions")
	}
	es := hs.Entries
	if len(es) == 0 {
		return []string{c.muted("No versions yet.")}
	}
	now := time.Now()
	if c.Data != nil {
		now = c.Data.Now()
	}
	cur := min(c.Local[n.id], len(es)-1)
	c.Local[n.id] = cur
	focused := c.Focus == n.id
	rows := max(h, 1)
	start := scrollTo(cur, len(es), rows)
	c.rows(n, 0, 1, start)
	var out []string
	for i := start; i < len(es) && i < start+rows; i++ {
		e := es[len(es)-1-i]
		mark := "  "
		st := lipgloss.NewStyle()
		if e.V == hs.Cursor {
			mark, st = c.accent("● "), st.Bold(true)
		}
		if focused && i == cur {
			mark, st = c.accent("▸ "), st.Bold(true).Foreground(c.Theme.Accent)
		}
		when := c.muted(ago(now, e.At.Format(time.RFC3339)))
		label := fmt.Sprintf("v%d %s", e.V, cmpOr(e.Label, "change"))
		by := c.muted(cmpOr(e.Who, e.By))
		right := by + " " + when
		out = append(out, spread(mark+st.Render(ansi.Truncate(label, max(w-ansi.StringWidth(right)-4, 4), "…")), right, w))
	}
	return out
}

func keyHistory(c *Ctx, n *node, k string) (bool, []Action) {
	hs := c.history()
	if hs == nil || len(hs.Entries) == 0 {
		return false, nil
	}
	cur, done, enter := listKey(c.Local[n.id], len(hs.Entries), k)
	c.Local[n.id] = cur
	if enter {
		v := hs.Entries[len(hs.Entries)-1-cur].V
		return true, []Action{{Name: "restoreVersion", Params: map[string]any{"v": float64(v)}}}
	}
	return done, nil
}

// listKey moves a list cursor: the new cursor, whether the key was a list key, and whether it
// was enter.
func listKey(cur, n int, k string) (int, bool, bool) {
	cur = min(cur, n-1)
	switch k {
	case "up", "k":
		return max(cur-1, 0), true, false
	case "down", "j":
		return min(cur+1, n-1), true, false
	case "home", "g":
		return 0, true, false
	case "end", "G":
		return n - 1, true, false
	case "pgup":
		return max(cur-10, 0), true, false
	case "pgdown":
		return min(cur+10, n-1), true, false
	case "enter":
		return cur, true, true
	}
	return cur, false, false
}

// spread puts left and right on one w-wide line.
func spread(left, right string, w int) string {
	gap := w - ansi.StringWidth(left) - ansi.StringWidth(right)
	if gap < 1 {
		return ansi.Truncate(left+" "+right, w, "…")
	}
	return left + strings.Repeat(" ", gap) + right
}
