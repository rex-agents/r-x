package transcript

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// Agent links (authapi/links.go) are drawn as cards: a bordered block with the agent's kind,
// title and project, its status, the quote the link points at, its last activity and "open ›".

// Link is an agent link the last Render drew, in transcript order.
type Link struct {
	Ref, Text, Quote string
	Entry            int // the entry it's in
	Line             int // the card's first line in the rendered transcript
}

// LinkZone is the click zone of link i of a transcript rendered with zone prefix prefix.
func LinkZone(prefix string, i int) string { return fmt.Sprintf("%slink:%d", prefix, i) }

// workerRef is the thread a worker's "[rux]" message is about (the text after "[rux] ").
var workerRef = regexp.MustCompile(`^worker (\S+) \(`)

// workerHead is the start of a worker's message, which its row's head already names.
var workerHead = regexp.MustCompile(`^worker \S+ \("(?:[^"\\]|\\.)*"\):? ?`)

// workerLast is what a worker said last, as its "[rux]" message quotes it: its card's quote.
var workerLast = regexp.MustCompile(`(?s)Its last message:\n\n(.*?)(?:\n\nUse read_thread|$)`)

// startedRef is the worker a start_thread result names.
var startedRef = regexp.MustCompile(`^Started worker (\S+) `)

// entryLinks are the links entry e shows as cards: a text's markdown links, a worker's
// message's thread, and a start_thread or read_thread result's worker.
func entryLinks(e harness.Entry) []Link {
	var out []Link
	add := func(ref, text, quote string) {
		for _, l := range out {
			if l.Ref == ref {
				return
			}
		}
		out = append(out, Link{Ref: ref, Text: text, Quote: quote})
	}
	switch e.Kind {
	case "text":
		for _, l := range authapi.FindLinks(e.Text) {
			add(l.Ref, l.Text, l.Quote)
		}
	case "user":
		if e.From != "you" && e.From != "" {
			if m := workerRef.FindStringSubmatch(e.Text); m != nil {
				quote := ""
				if q := workerLast.FindStringSubmatch(e.Text); q != nil {
					quote = Truncate(strings.Join(strings.Fields(q[1]), " "), 160)
				}
				add(authapi.ThreadLink(m[1], ""), e.From, quote)
			}
		}
	case "tool":
		switch strings.TrimPrefix(e.Tool, "mcp__rux__") {
		case "start_thread", "read_thread":
			if m := startedRef.FindStringSubmatch(e.Result); m != nil {
				add(authapi.ThreadLink(m[1], ""), "", "")
			}
			for _, l := range authapi.FindLinks(e.Result) {
				add(l.Ref, l.Text, "")
			}
		}
	}
	return out
}

// KindIcon is the glyph of an agent kind: lead, manager, worker or sub-agent.
func KindIcon(kind string) string {
	switch kind {
	case "lead":
		return "✦"
	case "manager":
		return "◆"
	case "sub-agent":
		return "↳"
	}
	return "▸"
}

// Ago is how long ago an RFC 3339 time was: "now", "4m ago", "3h ago", "2d ago"; "" for none.
func Ago(rfc string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, rfc)
	if err != nil || t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

// statusPill is a status with its colored dot.
func (t *Renderer) statusPill(status string) string {
	c, dot := Faint, "○"
	switch status {
	case "running", "working":
		return t.Spin.View() + " " + lipgloss.NewStyle().Foreground(Green).Render(status)
	case "idle":
		c, dot = Green, "●"
	case "starting", "waking", "provisioning", "not started":
		c, dot = Yellow, "◌"
	case "failed", "lost":
		c, dot = Red, "✗"
	}
	return lipgloss.NewStyle().Foreground(c).Render(dot + " " + status)
}

// Card draws a link's card w columns wide. sel is the keyboard's focus; zoneID marks it for a click.
func (t *Renderer) Card(l Link, info authapi.AgentLink, known bool, w int, sel bool, zoneID string) string {
	w = min(max(w, 24), 72)
	inner := w - 4
	border := Faint
	if sel {
		border = Pink
	}
	dead := known && info.State != authapi.LinkOK
	kind := cmpOr(info.Kind, "agent")
	title := cmpOr(l.Text, info.Title, l.Ref)
	var pill string
	switch {
	case !known:
		pill = StFaint.Render("…")
	case info.State == authapi.LinkMissing:
		pill = StFaint.Render("not found")
	case info.State == authapi.LinkArchived:
		pill = StFaint.Render("archived")
	default:
		pill = t.statusPill(info.Status)
	}
	label := kind
	if kind == "worker" { // a thread of its own (one a manager or the lead started, too): never a sub-agent
		label = "thread"
	}
	head := lipgloss.NewStyle().Foreground(Violet).Render(KindIcon(kind)+" "+label) + "  "
	tw := inner - lipgloss.Width(head) - lipgloss.Width(pill) - 2
	tst := StBold
	if dead {
		tst = StDim
	}
	head += tst.Render(Truncate(title, max(tw, 6)))
	lines := []string{head + strings.Repeat(" ", max(inner-lipgloss.Width(head)-lipgloss.Width(pill), 1)) + pill}
	var meta []string
	if p := cmpOr(info.ProjectName, info.Project); p != "" {
		meta = append(meta, p)
	}
	if info.Title != "" && info.Title != title {
		meta = append(meta, info.Title)
	}
	if a := Ago(info.Updated, time.Now()); a != "" && !dead {
		meta = append(meta, a)
	}
	if known && info.State == authapi.LinkMissing {
		meta = append(meta, l.Ref)
	}
	if l.Quote != "" {
		q := WrapText(l.Quote, inner-2)
		ql := strings.Split(q, "\n")
		if len(ql) > 3 {
			ql = append(ql[:3], "…")
		}
		for _, s := range ql {
			lines = append(lines, StFaint.Render("│ ")+StDim.Italic(true).Render(s))
		}
	}
	open := ""
	switch {
	case dead:
	case sel:
		open = StAccent.Render("enter open ›")
	case known && info.Thread == "":
		open = StFaint.Render("not started")
	default:
		open = StAccent.Render("open ›")
	}
	m := StFaint.Render(Truncate(strings.Join(meta, " · "), max(inner-lipgloss.Width(open)-2, 6)))
	lines = append(lines, m+strings.Repeat(" ", max(inner-lipgloss.Width(m)-lipgloss.Width(open), 1))+open)
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(border).Padding(0, 1).Width(w - 2).Render(strings.Join(lines, "\n"))
	if zoneID != "" {
		box = zone.Mark(zoneID, box)
	}
	return box
}

// inlineCard draws an AgentLink element of a rux ui block. Within Render it counts as one of the
// transcript's links (focusable, clickable); elsewhere it's just drawn.
func (t *Renderer) inlineCard(l Link, w int) string {
	var info authapi.AgentLink
	known := false
	if t.Links != nil && l.Ref != "" {
		info, known = t.Links(l.Ref)
	}
	if t.uiEntry < 0 {
		return t.Card(l, info, known, w, false, "")
	}
	l.Entry, l.Line = t.uiEntry, t.Offsets[t.uiEntry]+1
	i := len(t.Found)
	t.Found = append(t.Found, l)
	return t.Card(l, info, known, w, i == t.LinkSel, LinkZone(t.prefix, i))
}
