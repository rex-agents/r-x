package termui

// The conversation group's slots in the terminal (web/src/render/catalogConversation.ts): the
// rows a conversation's templates see as $item (the same shapes as conversationModel.ts's
// messageItem and attachmentItem), the stream drawn row by row when the workspace designs any of
// its rows, and the slotted forms of the header, attachment card, checklist, pill and inspector.
// With no slot given every block draws exactly as blocks_conversation.go always has.

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// ---- $item rows ----

func msOf(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// youRow is your message ($item.from "you"); Files are "name · size" lines.
func youRow(e harness.Entry, i int, at string) map[string]any {
	files := []any{}
	for _, l := range strings.Split(e.Files, "\n") {
		if name := strings.TrimSpace(strings.SplitN(l, " · ", 2)[0]); name != "" {
			files = append(files, map[string]any{"name": name})
		}
	}
	return map[string]any{"key": fmt.Sprintf("m%d", i), "from": "you", "name": "You", "role": "you", "text": e.Text, "ts": msOf(e.At), "time": at,
		"pending": e.Queued, "live": false, "sources": []any{}, "tools": []any{}, "files": files}
}

// agentRow starts the agent's turn ($item.from "agent"); its text, tools and sources fill in.
func agentRow(t authapi.ThreadSummary, e harness.Entry, i int, at string) map[string]any {
	role := roleOf(t)
	if p := projectShort(t.Project); p != "" && (role == "thread" || role == "sub-agent") {
		role += " · " + p
	}
	return map[string]any{"key": fmt.Sprintf("m%d", i), "from": "agent", "name": AgentName(t), "role": role, "text": "", "ts": msOf(e.At), "time": at,
		"pending": false, "live": false, "sources": []any{}, "tools": []any{}, "files": []any{}}
}

func addText(row map[string]any, text string) {
	if s, _ := row["text"].(string); s != "" {
		row["text"] = s + "\n\n" + text
	} else {
		row["text"] = text
	}
}

// toolRow is a tool line ($item {verb, target, state}); the kit's "working" is the web's running.
func toolRow(verb, target, state string) map[string]any {
	if state == "working" {
		state = "running"
	}
	return map[string]any{"verb": verb, "target": target, "state": state}
}

func sourceRows(cs []KitChip) []any {
	out := []any{}
	for _, c := range cs {
		out = append(out, map[string]any{"kind": cmpOr(c.Kind, "file"), "label": c.Name})
	}
	return out
}

var attachKinds = map[string]string{"PullRequest": "pr", "AgentLink": "thread"}

// attachmentRow is a ui entry the agent sent, as the attachment template's $item: its spec's root
// says what it is (a PullRequest is a pr, an AgentLink a thread).
func attachmentRow(e harness.Entry) map[string]any {
	var spec struct {
		Root     string `json:"root"`
		Elements map[string]struct {
			Type  string         `json:"type"`
			Props map[string]any `json:"props"`
		} `json:"elements"`
	}
	_ = json.Unmarshal([]byte(e.Text), &spec)
	root := spec.Elements[spec.Root]
	kind := attachKinds[root.Type]
	if kind == "" {
		kind = "ui"
	}
	return map[string]any{"key": e.UI, "kind": kind, "title": cmpOr(e.Label, str(root.Props, "title"), str(root.Props, "label"), root.Type),
		"url": cmpOr(str(root.Props, "url"), str(root.Props, "href")), "name": "", "mime": ""}
}

// plain is a value as JSON would have it (a decision as the web's $item sees it).
func plain(v any) map[string]any {
	b, _ := json.Marshal(v)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

// ---- the stream ----

// convStreamSlots are a conversation's per-row slots; given any, the stream is drawn row by row.
var convStreamSlots = []string{"message", "tool", "attachment", "day", "note", "turn", "working", "decision"}

func anySlot(n *node, names ...string) bool {
	for _, s := range names {
		if n.hasSlot(s) {
			return true
		}
	}
	return false
}

const rowH = 40 // the most lines one templated row takes

// convStream draws the turns one at a time: a templated row by its template, anything else by the
// kit (or a plain line without it). A message drawn by the kit keeps its own parts; its templated
// tool lines, attachments and decision follow its text.
func (c *Ctx) convStream(n *node, turns []KitMessage, w int) []string {
	var out []string
	kitOne := func(m KitMessage) []string {
		if kitPainter != nil {
			return kitPainter.Chat(c.Theme, []KitMessage{m}, w >= 80, w)
		}
		head := c.bold(m.Name) + " " + c.muted(m.At)
		return append([]string{head}, wrap(m.Text, w)...)
	}
	tpl := func(name string, row any, i int) ([]string, bool) { return c.template(n, name, row, i, w, rowH) }
	// parts are a kit-drawn message's templated parts, drawn after it.
	parts := func(m *KitMessage, i int) []string {
		var extra []string
		var keep []KitMsgItem
		for j, it := range m.Items {
			var name string
			switch it.Kind {
			case "tool":
				name = "tool"
			case "attachment":
				name = "attachment"
			case "decision":
				name = "decision"
			}
			if name != "" && n.hasSlot(name) {
				l, _ := tpl(name, it.Row, j)
				extra = append(extra, l...)
				continue
			}
			if it.Kind != "attachment" {
				keep = append(keep, it)
			}
		}
		m.Items = keep
		return extra
	}
	// decisions draws a templated message's decision (the waiting one rides on the last message).
	decisions := func(m KitMessage) {
		for j, it := range m.Items {
			if it.Kind != "decision" {
				continue
			}
			if l, ok := tpl("decision", it.Row, j); ok {
				out = append(out, l...)
			} else if kitPainter != nil {
				out = append(out, kitOne(KitMessage{Role: m.Role, Name: m.Name, Tag: m.Tag, Status: m.Status, Items: []KitMsgItem{it}})...)
			} else {
				out = append(out, c.Decision(*it.Decision, w)...)
			}
		}
	}
	var last time.Time
	for i, m := range turns {
		if n.hasSlot("day") && m.Row != nil {
			if ms, _ := m.Row["ts"].(int64); ms > 0 {
				ts := time.UnixMilli(ms).In(c.now().Location())
				if last.IsZero() || ts.Sub(last) >= time.Hour || ts.YearDay() != last.YearDay() || ts.Year() != last.Year() {
					l, _ := tpl("day", map[string]any{"day": dayWord(ts, c.now()), "time": ts.Format("15:04")}, i)
					out = append(out, l...)
				}
				last = ts
			}
		}
		switch {
		case m.Spinner != "":
			if l, ok := tpl("working", m.Row, i); ok {
				out = append(out, l...)
				continue
			}
			out = append(out, kitOne(m)...)
		case m.Quiet:
			if l, ok := tpl("note", m.Row, i); ok {
				out = append(out, l...)
				decisions(m)
				continue
			}
			out = append(out, kitOne(m)...)
		case m.Row != nil && n.hasSlot("message"):
			l, _ := tpl("message", m.Row, i)
			out = append(out, l...)
			// The message template draws the whole message; the decision still shows.
			decisions(m)
		default:
			mm := m
			extra := parts(&mm, i)
			if mm.Text != "" || len(mm.Items) > 0 || m.Row != nil {
				out = append(out, kitOne(mm)...)
			}
			out = append(out, extra...)
		}
	}
	return out
}

// dayWord is the web's day separator word: Today, Yesterday, a weekday this week, else a date.
func dayWord(ts, now time.Time) string {
	y1, m1, d1 := ts.Date()
	y2, m2, d2 := now.Date()
	days := int(time.Date(y2, m2, d2, 0, 0, 0, 0, time.UTC).Sub(time.Date(y1, m1, d1, 0, 0, 0, 0, time.UTC)).Hours() / 24)
	switch {
	case days <= 0:
		return "Today"
	case days == 1:
		return "Yesterday"
	case days < 7:
		return ts.Weekday().String()
	case y1 != y2:
		return ts.Format("Jan 2, 2006")
	}
	return ts.Format("Jan 2")
}

// latestMessage is the last message of a session's conversation, as its $item (for the per-row
// events the terminal fires from the keyboard), or nil.
func (c *Ctx) latestMessage(n *node) map[string]any {
	id := c.sessionThread(n)
	tp, ok := c.Data.(Transcripts)
	if id == "" || !ok {
		return nil
	}
	tr, ok := tp.Transcript(id)
	if !ok {
		return nil
	}
	t, _ := c.threadByID(id)
	turns := c.convTurns(t, tr, true, false, 80)
	for i := len(turns) - 1; i >= 0; i-- {
		if turns[i].Row != nil && turns[i].Row["from"] != nil {
			return turns[i].Row
		}
	}
	return nil
}

// ---- ConversationHeader ----

var headerSlots = []string{"leading", "title", "subtitle", "path", "chip", "actions", "presence"}

// headerChipRows are a thread's source chips as the chip template's $item (conversationModel.ts's
// headerChips): its folder, its PR, its branch and guest, its model and spend.
func headerChipRows(t authapi.ThreadSummary) []map[string]any {
	var out []map[string]any
	if p := projectShort(t.Project); p != "" {
		out = append(out, map[string]any{"kind": "folder", "label": "~/" + p, "health": "ok"})
	}
	if t.PR != nil && t.PR.PR > 0 {
		out = append(out, map[string]any{"kind": "service", "label": fmt.Sprintf("github · PR #%d", t.PR.PR), "health": "ok"})
	}
	if t.Branch != "" {
		out = append(out, map[string]any{"kind": "folder", "label": strings.Join(nonEmpty(t.Branch, guestOf(t)), " · "), "health": ""})
	}
	if m := strings.Join(nonEmpty(t.Model, money0(t.Cost)), " · "); m != "" {
		out = append(out, map[string]any{"kind": "plain", "label": m, "health": ""})
	}
	return out
}

// convHeadSlotted is the header with the workspace's slots in place of its parts, or false when
// it gave none. The parts sit as convHeadLines draws them: leading and title (or the path) at the
// left, presence and actions at the right, the subtitle (the meta line or the chips) under them.
func (c *Ctx) convHeadSlotted(n *node, t authapi.ThreadSummary, variant string, w int, chips bool) ([]string, bool) {
	if !anySlot(n, headerSlots...) {
		return nil, false
	}
	level, status := ThreadLevel(t), ThreadStatus(t)
	title := cmpOr(t.Title, t.ID)
	line := func(name, dflt string) string {
		if l, ok := c.slotLine(n, name, w); ok {
			return l
		}
		return dflt
	}
	var lead, head, right, sub string
	switch variant {
	case "lead":
		lead, head, right = c.AgentMark(LevelLead, status), c.bold("Lead"), c.fg(c.Theme.Agent).Render(status.Word())
	case "inspector":
		lead, head = c.AgentMark(level, status), c.bold(title)
		sub = "  " + c.fg(c.Theme.Agent).Render(strings.Join(nonEmpty(roleOf(t), projectShort(t.Project), status.Word()), " · "))
	case "channel", "project":
		name := cmpOr(projectShort(t.Project), title)
		lead = c.fg(c.Theme.Agent).Render("◆ " + monogramOf(name))
		head = c.bold(map[bool]string{true: "# ", false: ""}[variant == "channel"] + name)
		right = line("presence", c.muted("◉ ◦ you"))
	default: // centered: the path, its last crumb the title
		crumbs := []string{c.fg(c.Theme.Agent).Render("◉") + " lead"}
		if t.Kind != "lead" {
			if p := projectShort(t.Project); p != "" {
				crumbs = append(crumbs, c.fg(c.Theme.Agent).Render("◆ "+monogramOf(p))+" "+p)
			}
			if t.Kind != "manager" {
				crumbs = append(crumbs, c.AgentMark(level, status)+" "+c.bold(title))
			}
		}
		if l, ok := c.slotLine(n, "title", w); ok {
			crumbs[len(crumbs)-1] = l
		}
		head = line("path", strings.Join(crumbs, c.muted(" › ")))
		lead = line("leading", "")
		right = c.muted(strings.Join(nonEmpty(t.Model, money0(t.Cost)), " · "))
	}
	if variant != "centered" {
		lead, head = line("leading", lead), line("title", head)
	}
	if variant != "channel" && variant != "project" {
		if p, ok := c.slotLine(n, "presence", w); ok {
			right = strings.TrimSpace(right + " " + p)
		}
	}
	right = line("actions", right)
	out := []string{spread(strings.TrimSpace(lead+" "+head), right, w)}
	if l, ok := c.slotLine(n, "subtitle", w); ok {
		return append(out, l), true
	}
	if sub != "" {
		out = append(out, ansi.Truncate(sub, w, "…"))
	}
	if chips && variant != "inspector" && variant != "lead" {
		var cs []string
		for i, ch := range headerChipRows(t) {
			if l, ok := c.template(n, "chip", ch, i, w, 1); ok {
				cs = append(cs, strings.Join(l, " "))
			} else if ch["kind"] != "plain" {
				cs = append(cs, c.muted("[")+c.accent("›")+" "+ch["label"].(string)+c.muted("]"))
			}
		}
		if len(cs) > 0 {
			out = append(out, ansi.Truncate(strings.Join(cs, " "), w, "…"))
		}
	}
	return out, true
}

// ---- Checklist ----

// checkItem is a checklist row as its item template and per-row events see it.
func checkItem(r checkRow, i int) map[string]any {
	return map[string]any{"label": r.label, "state": r.state, "owner": r.owner, "detail": r.detail, "index": i}
}

var checkItemEvents = []string{"itemPress", "itemDoubleClick", "itemContextMenu", "itemLongPress", "itemHoverStart", "itemHoverEnd"}

// checklistLive reports whether a Checklist binds a per-row event: then it takes focus and a cursor.
func checklistLive(n *node) bool {
	for _, e := range checkItemEvents {
		if n.el.On[e] != nil {
			return true
		}
	}
	return false
}

// keyChecklist moves a live Checklist's cursor (the terminal's pointer: hover) and fires its
// rows' events: enter is itemPress and itemDoubleClick, m or shift+f10 itemContextMenu.
func keyChecklist(c *Ctx, n *node, k string) (used bool, acts []Action) {
	rows, _ := c.checklistRows(n)
	if len(rows) == 0 || !checklistLive(n) {
		return false, nil
	}
	cur := min(c.Local[n.id], len(rows)-1)
	switch k {
	case "up", "k":
		c.Local[n.id] = max(cur-1, 0)
	case "down", "j":
		c.Local[n.id] = min(cur+1, len(rows)-1)
	case "space", " ":
		return true, c.itemEvent(n, "itemPress", checkItem(rows[cur], cur))
	default:
		return c.itemKey(n, k, checkItem(rows[cur], cur))
	}
	if now := c.Local[n.id]; now != cur {
		return true, c.itemMoved(n, checkItem(rows[cur], cur), checkItem(rows[now], now))
	}
	return true, nil
}
