package kit

// The lead chat (TUIChat.dc.html, TUICompact.dc.html): your conversation with the lead, with
// what it's watching beside it. Wide: the conversation in a frame titled lead, your composer
// under it, and the threads, health and sources down the right. At 80×24: the conversation
// alone under a back line, your threads' latest lines, then the composer.

import (
	"fmt"
	"strings"
)

// ThreadRow is a thread in the lead chat's threads panel.
type ThreadRow struct {
	Status, Title, Project, Age string
}

// Health is the lead chat's health panel: a line of numbers, the host's meters, and threads by
// project.
type Health struct {
	Stats    []Stat // inline: "tests 98.4%   needs you 2"
	Meters   []Bar  // "cpu" (a sparkline), "mem", "tok"
	Projects []Bar
}

// Activity is a thread's latest line, under the conversation at 80×24.
type Activity struct {
	Status, Name, Text, Spinner, Detail string
}

// Lead is the lead chat's state.
type Lead struct {
	Tabs     []string // the workspaces, for the top bar
	Active   int      // the highlighted one (-1: none)
	Presence string   // what the lead is doing ("watching 3 folders, 4 services")
	Status   string   // the lead's status, for its mark
	Host     string
	Version  string // "v89"
	// Title names the conversation shown: "" is the lead's; drilled into an agent, its path
	// ("lead › tui-next › impl-claude").
	Title string

	Chat     Chat
	Composer Composer
	Scroll   int // lines scrolled up from the end of the conversation

	Threads  []ThreadRow
	Health   *Health
	Sources  []Source
	Activity []Activity

	Needs    int    // decisions waiting on you, everywhere
	Tokens   string // "48k tok"
	Deciding bool   // a decision is waiting in this conversation: the keys say 1–9 answers
}

// Wide reports whether a w-wide lead chat has the right column.
func Wide(w int) bool { return w >= 150 }

// Render draws the lead chat at w×h.
func (l Lead) Render(s Style, w, h int) []string {
	if w < 100 || h < 24 {
		return l.compact(s, w, h)
	}
	out := []string{l.topBar(s, w), ""}
	mainH := h - 4
	lw := w
	if Wide(w) {
		lw = w - 72
	}
	comp := l.Composer
	comp.Title = cmpOr(comp.Title, "you")
	cl := comp.Render(s, lw)
	ch := l.Chat
	ch.Stacked = true
	bodyH := mainH - len(cl) - 2
	conv := s.Box(cmpOr(l.Title, "lead"), Block(tail(ch.Render(s, lw-4), bodyH, l.Scroll), lw-4, bodyH), lw, "", "goodbold")
	left := append(conv, cl...)
	if Wide(w) {
		left = Side([][]string{left, l.side(s, 70, mainH)}, []int{lw, 70}, 2)
	}
	out = append(out, Block(left, w, mainH)...)
	out = append(out, "")
	hints := "ctrl+k palette · ctrl+h void · ⇥ next pane · / command · @ mention · ? keys"
	if l.Deciding {
		hints = "1–9 answer · 0 decline · " + hints
	}
	out = append(out, Spread(s.Muted(hints), l.needs(s, "need you")+"  "+s.Muted(l.Tokens), w))
	return Block(out, w, h)
}

func (l Lead) needs(s Style, what string) string {
	if l.Needs == 0 {
		return ""
	}
	return s.Warn(strings.TrimSpace(fmt.Sprintf("? %d %s", l.Needs, what)))
}

// tail is the last h lines of lines, scrolled up by off (blank lines first when they're fewer).
func tail(lines []string, h, off int) []string {
	if h <= 0 {
		return nil
	}
	end := len(lines) - min(max(off, 0), max(len(lines)-h, 0))
	start := max(end-h, 0)
	return lines[start:end]
}

func (l Lead) topBar(s Style, w int) string {
	left := s.Sel(" rux ") + " "
	for i, t := range l.Tabs {
		lab := fmt.Sprintf("%d %s", i+1, t)
		if i == l.Active {
			left += s.Sel(" "+lab+" ") + " "
		} else {
			left += s.Muted(" "+lab+" ") + " "
		}
	}
	mid := s.Mark(RoleLead, l.Status, "") + " " + s.Strong("lead") + s.Muted(" · "+l.Presence)
	right := s.Muted(strings.Join(nonEmpty("● "+l.Host, l.Version), "  "))
	lw, mw, rw := W(left), W(mid), W(right)
	if lw+mw+rw+4 > w {
		return Spread(left, right, w)
	}
	x := max((w-mw)/2, lw+2)
	return Spread(Pad(left, x)+mid, right, w)
}

// side is the right column: threads, health, sources, as far as they fit in h.
func (l Lead) side(s Style, w, h int) []string {
	var out []string
	add := func(box []string) {
		if len(out)+len(box) <= h {
			out = append(out, box...)
		}
	}
	if len(l.Threads) > 0 {
		var body []string
		for _, t := range l.Threads {
			row := Pad(Trunc(t.Title, 23), 24)
			if StatusGlyph(t.Status) == "✓" {
				body = append(body, s.Muted(StatusGlyph(t.Status)+" "+row+Pad(t.Project, 13)+t.Age))
				continue
			}
			body = append(body, s.Status(t.Status, "")+" "+row+s.Muted(Pad(Trunc(t.Project, 12), 13))+t.Age)
		}
		add(s.Box(fmt.Sprintf("threads %d", len(l.Threads)), body, w, "", ""))
	}
	if hl := l.Health; hl != nil {
		var body []string
		if len(hl.Stats) > 0 {
			var parts []string
			for _, st := range hl.Stats {
				v := s.Tone(cmpOr(st.Tone, "strong"), st.Value)
				if st.Sub != "" {
					v += " " + st.Sub
				}
				parts = append(parts, s.Muted(st.Label)+" "+v)
			}
			body = append(body, strings.Join(parts, "     "), "")
		}
		if len(hl.Meters) > 0 {
			body = append(body, Bars{Bars: hl.Meters, LabelW: 5, BarW: 30, Gap: 2}.Render(s, w-4)...)
		}
		if len(hl.Projects) > 0 {
			body = append(body, "")
			body = append(body, Bars{Bars: hl.Projects, LabelW: 11, BarW: 30}.Render(s, w-4)...)
		}
		add(s.Box("health", body, w, "", ""))
	}
	if len(l.Sources) > 0 {
		add(s.Box("sources", Sources{Items: l.Sources, NameW: 24}.Render(s, w-4), w, "", ""))
	}
	return out
}

// compact is the lead chat at 80×24.
func (l Lead) compact(s Style, w, h int) []string {
	// The top bar: rux, the active workspace first, the rest as far as they fit.
	left := s.Sel(" rux ") + " "
	var rest []string
	for i, t := range l.Tabs {
		lab := fmt.Sprintf("%d %s", i+1, t)
		if i == l.Active {
			left += s.Sel(" "+lab+" ") + " "
		} else {
			rest = append(rest, lab)
		}
	}
	right := strings.Join(nonEmpty(strings.TrimSpace(l.needs(s, "")), s.Mark(RoleLead, l.Status, "")+" "+s.Muted(l.Host)), " ")
	room := w - W(left) - W(right) - 2
	tabs := ""
	for i, r := range rest {
		next := strings.TrimSpace(tabs + " " + r)
		if W(next)+2 > room && i < len(rest) {
			tabs = strings.TrimSpace(tabs + " …")
			break
		}
		tabs = next
	}
	out := []string{Spread(left+s.Muted(tabs), right, w)}
	out = append(out, Trunc(s.Muted("‹ esc")+"  "+s.Strong(cmpOr(l.Title, "lead"))+s.Muted(" · "+l.Presence), w), s.Rule(w))

	ch := l.Chat
	ch.Stacked = false
	ch.MarkW, ch.NameW = 1, 5
	body := ch.Render(s, w)
	if len(l.Activity) > 0 {
		body = append(body, "")
		for _, a := range l.Activity {
			line := s.Status(a.Status, "") + " " + s.Muted(a.Name) + "  " + a.Text
			if a.Spinner != "" {
				line += " " + s.Good(a.Spinner)
			}
			if a.Detail != "" {
				line += "   " + s.Muted(a.Detail)
			}
			body = append(body, Trunc(line, w))
		}
	}
	comp := l.Composer
	comp.Title, comp.Below, comp.Hint = "", nil, ""
	cl := comp.Render(s, w)
	bodyH := h - len(out) - len(cl) - 2
	body = tail(body, bodyH, l.Scroll)
	out = append(out, Block(body, w, bodyH)...)
	out = append(out, "")
	out = append(out, cl...)
	hints := "⏎ send · esc void · ⇥ focus · alt+1–9 workspace · ctrl+e design"
	if l.Deciding {
		hints = "1–9 answer · 0 decline · ⇥ focus · alt+1–9 workspace · ctrl+e design"
	}
	out = append(out, s.Muted(hints))
	return Block(out, w, h)
}
