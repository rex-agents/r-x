package termui

// The TV blocks (TVScreen and friends) belong only in a workspace's adapt.tv design, which
// tui-next never picks (it uses the terminal design, else phone, tablet or desktop). When one
// shows up anyway, it draws as the nearest plain block: a heading, cards and tiles as lines,
// lists and charts with the terminal's own components.

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/uispec"
)

func init() {
	for _, name := range []string{"TVScreen", "TVSection", "TVTabBar"} {
		register(name, block{render: renderTVContainer, degraded: "Stack"})
	}
	register("TVHero", block{render: renderTVText, degraded: "Heading"})
	register("TVAlert", block{render: renderTVText, degraded: "Callout"})
	register("TVCard", block{render: renderTVCard, degraded: "ListRow"})
	register("TVStatTile", block{render: renderTVStat, degraded: "Metric"})
	register("TVButtonRow", block{render: renderTVButtons, degraded: "Row"})
	register("TVChart", block{render: renderTVChart, degraded: "Chart"})
	register("TVList", block{render: renderTVList, fill: true, focus: true, key: keyThreadList, degraded: "ThreadList"})
	register("TVShelf", block{render: renderTVList, fill: true, focus: true, key: keyThreadList, degraded: "ThreadList"})
}

func renderTVContainer(c *Ctx, n *node, w, h int) []string {
	var out []string
	if t := cmpOr(str(n.p, "title"), str(n.p, "label")); t != "" {
		if e := str(n.p, "eyebrow"); e != "" {
			out = append(out, c.muted(strings.ToUpper(e)))
		}
		out = append(out, c.bold(t), "")
	}
	if tabs := strs(n.p["tabs"]); len(tabs) > 0 {
		out = append(out, c.muted(strings.Join(tabs, " │ ")))
	}
	return append(out, c.stack(n, w, h-len(out), 0, 1)...)
}

func renderTVText(c *Ctx, n *node, w, h int) []string {
	var out []string
	if e := str(n.p, "eyebrow"); e != "" {
		out = append(out, c.muted(strings.ToUpper(e)))
	}
	out = append(out, c.fg(c.Theme.Tone(str(n.p, "tone"))).Bold(true).Render(str(n.p, "title")))
	return append(out, wrap(cmpOr(str(n.p, "summary"), str(n.p, "message")), w)...)
}

func renderTVCard(c *Ctx, n *node, w, h int) []string {
	right := c.muted(cmpOr(str(n.p, "badge"), str(n.p, "status")))
	out := []string{spread(c.fg(c.Theme.Tone(str(n.p, "tone"))).Render("▪ ")+c.bold(ansi.Truncate(str(n.p, "title"), w-12, "…")), right, w)}
	if s := str(n.p, "subtitle"); s != "" {
		out = append(out, "  "+c.muted(ansi.Truncate(s, w-2, "…")))
	}
	if p, ok := n.p["progress"]; ok {
		out = append(out, "  "+c.bar(uispec.Num(p, 0), w-4, c.Theme.Accent))
	}
	return out
}

func renderTVStat(c *Ctx, n *node, w, h int) []string {
	v := uispec.Str(n.p["value"]) + str(n.p, "unit")
	out := []string{c.muted(str(n.p, "label")), c.bold(v) + " " + c.muted(str(n.p, "delta"))}
	var d []float64
	for _, x := range asList(n.p["trend"]) {
		d = append(d, uispec.Num(x, 0))
	}
	if len(d) > 1 {
		out = append(out, c.spark(d, w))
	}
	return out
}

func renderTVButtons(c *Ctx, n *node, w, h int) []string {
	var bs []string
	for _, b := range asList(n.p["buttons"]) {
		if m, ok := b.(map[string]any); ok {
			bs = append(bs, "[ "+str(m, "label")+" ]")
		}
	}
	return []string{ansi.Truncate(strings.Join(bs, " "), w, "…")}
}

func renderTVChart(c *Ctx, n *node, w, h int) []string {
	var d []float64
	for _, x := range asList(n.p["data"]) {
		d = append(d, uispec.Num(x, 0))
	}
	out := []string{c.bold(str(n.p, "title"))}
	if len(d) == 0 {
		return append(out, c.muted(cmpOr(str(n.p, "summary"), "no data")))
	}
	out = append(out, c.columns(d, w-6, max(min(h-3, 6), 2), str(n.p, "unit"))...)
	return append(out, "      "+c.muted(axis(strs(n.p["labels"]), w-6)))
}

func renderTVList(c *Ctx, n *node, w, h int) []string {
	if items := asList(n.p["items"]); len(items) > 0 {
		out := []string{c.bold(str(n.p, "title"))}
		for _, it := range items {
			if m, ok := it.(map[string]any); ok {
				out = append(out, spread("  "+cmpOr(str(m, "title"), str(m, "label")), c.muted(cmpOr(str(m, "value"), str(m, "badge"))), w))
			} else {
				out = append(out, "  "+fmt.Sprint(it))
			}
		}
		return out
	}
	n.el.Type = "ThreadList" // a live source: the thread list it stands for
	return renderThreadList(c, n, w, h)
}
