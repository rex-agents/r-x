package termui

// Insight blocks: the host, spend and activity blocks, from the authority's overview
// (/api/overview), sampled history (/api/next/metrics), live samples the host takes while the
// TUI is open, and the workspace's version history. The host provides them through Insights;
// without it (a test, an inline widget with no connection) the blocks say they're waiting.
//
// Bars, meters, the activity heatmap and the subscription windows (a multi-row progress) are
// drawn by the terminal kit (TUIKit.dc.html: Dashboard 03, Progress 12, Heatmap 25) through
// kitPainter (blocks_data.go); without the kit linked they fall back to this file's own drawing.

import (
	"fmt"
	"math"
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
	Date  string `json:"date,omitempty"` // a day's date (YYYY-MM-DD), for the heatmap's weekdays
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

func money(v float64) string {
	if v >= 100 {
		return fmt.Sprintf("$%.0f", v)
	}
	return fmt.Sprintf("$%.2f", v)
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

func (c *Ctx) metrics() *Metrics {
	if in := c.insights(); in != nil {
		return in.Metrics()
	}
	return nil
}

var windowNames = map[string]string{"five_hour": "5-hour window", "seven_day": "This week", "seven_day_opus": "Opus this week", "seven_day_sonnet": "Sonnet this week"}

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
		if l, ok := c.slot(n, "empty", w, h); ok {
			return l
		}
		return []string{c.muted("No versions yet.")}
	}
	now := time.Now()
	if c.Data != nil {
		now = c.Data.Now()
	}
	cur := min(c.Local[n.id], len(es)-1)
	c.Local[n.id] = cur
	focused := c.Focus == n.id
	// A toolbar slot takes the first line(s); the versions scroll under it.
	top, _ := c.slot(n, "toolbar", w, max(h-1, 1))
	rows := max(h-len(top), 1)
	start := scrollTo(cur, len(es), rows)
	c.rows(n, len(top), 1, start)
	out := top
	for i := start; i < len(es) && i < start+rows; i++ {
		e := es[len(es)-1-i]
		if l, ok := c.template(n, "item", hs.item(len(es)-1-i), i, max(w-2, 1), 1); ok {
			mark := "  "
			if focused && i == cur {
				mark = c.accent("▸ ")
			} else if e.V == hs.Cursor {
				mark = c.accent("● ")
			}
			out = append(out, mark+strings.Join(l, ""))
			continue
		}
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

func keyHistory(c *Ctx, n *node, k string) (used bool, acts []Action) {
	hs := c.history()
	if hs == nil || len(hs.Entries) == 0 {
		return false, nil
	}
	last := len(hs.Entries) - 1
	prev := min(c.Local[n.id], last)
	// The cursor is the terminal's pointer: the version it lands on gets itemHoverStart.
	defer func() {
		if now := min(c.Local[n.id], last); now != prev {
			acts = append(acts, c.itemMoved(n, hs.item(last-prev), hs.item(last-now))...)
		}
	}()
	if k == "m" || k == "shift+f10" {
		return c.itemKey(n, k, hs.item(last-prev))
	}
	cur, done, enter := listKey(c.Local[n.id], len(hs.Entries), k)
	c.Local[n.id] = cur
	if enter {
		v := hs.Entries[last-cur].V
		_, more := c.itemKey(n, k, hs.item(last-cur))
		return true, append([]Action{{Name: "restoreVersion", Params: map[string]any{"v": float64(v)}}}, more...)
	}
	return done, nil
}

// item is version i as an item template's $item and /event/item (history.tsx's versionItem).
func (hs *History) item(i int) map[string]any {
	e := hs.Entries[i]
	return map[string]any{"v": float64(e.V), "label": e.Label, "by": e.By, "who": e.Who, "at": e.At.Format(time.RFC3339), "current": e.V == hs.Cursor}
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

// subscriptionProgress is the subscription's windows as a multi-row progress (TUIKit 12): a bar
// each in the agents' green (amber over 70%, red over 90%), and when each resets under them.
func subscriptionProgress(m *Metrics, now time.Time) KitProgress {
	p := KitProgress{Title: "Subscription limits"}
	var resets []string
	for _, win := range m.Usage.Windows {
		label := windowNames[win.Name]
		if label == "" {
			label = strings.ReplaceAll(win.Name, "_", " ")
		}
		f := math.Max(0, math.Min(1, win.Pct/100))
		p.Steps = append(p.Steps, KitStep{Label: label, Frac: f, Tone: map[string]string{"agent": "good", "needs": "warn", "danger": "bad"}[loadTone(f, "agent")]})
		if t, err := time.Parse(time.RFC3339, win.Resets); err == nil && t.After(now) {
			hrs := int(math.Round(t.Sub(now).Hours()))
			when := fmt.Sprintf("%dh", hrs)
			if hrs >= 24 {
				when = fmt.Sprintf("%dd", int(math.Round(float64(hrs)/24)))
			}
			resets = append(resets, strings.ToLower(label)+" resets in "+when)
		}
	}
	p.Footer = strings.Join(resets, " · ")
	return p
}

// weekdayHeat lays daily turns out as weekday rows by week columns (TUIKit 25), scaled to the
// busiest day; false when the days carry no dates.
func weekdayHeat(days []Point, total int) (KitHeatmap, bool) {
	type cell struct {
		week, wd int
		turns    int
	}
	var cells []cell
	var first time.Time
	hi := 0
	for _, d := range days {
		t, err := time.Parse("2006-01-02", d.Date)
		if err != nil {
			return KitHeatmap{}, false
		}
		if first.IsZero() {
			first = t.AddDate(0, 0, -((int(t.Weekday()) + 6) % 7)) // that week's Monday
		}
		cells = append(cells, cell{week: int(t.Sub(first).Hours()/24) / 7, wd: (int(t.Weekday()) + 6) % 7, turns: d.Turns})
		hi = max(hi, d.Turns)
	}
	if len(cells) == 0 {
		return KitHeatmap{}, false
	}
	weeks := cells[len(cells)-1].week + 1
	hm := KitHeatmap{Title: "Agent activity", Range: fmt.Sprintf("last %d days", len(days)), Summary: fmt.Sprintf("%d turns", total),
		Rows: []string{"Mon", "", "Wed", "", "Fri", "", "Sun"}, Values: make([][]float64, 7)}
	for i := range hm.Values {
		hm.Values[i] = make([]float64, weeks)
	}
	for _, c := range cells {
		if hi > 0 {
			hm.Values[c.wd][c.week] = float64(c.turns) / float64(hi)
		}
	}
	return hm, true
}
