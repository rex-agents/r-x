package termui

// The conversation group in the terminal (web/src/render/catalogConversation.ts, INVENTORY §2.4):
// Conversation (and Chat, LeadChat, AgentSession: blocks_session.go), Composer,
// ConversationHeader, AttachmentCard, ThreadInspector, Checklist and StatusPill.
//
// Conversations draw with termui/kit's Chat and Composer (kit/chat.go), the TUIChat artboard's
// look: "22:39  C you" over the text, tool lines (✓ read  path), sources, the waiting decision
// inline, a working line with the thread's step. kit imports termui, so termui can't call it:
// they draw through the KitPainter the kit installs (blocks_data.go: Chat, Composer, Box), and a
// host that can hand over a thread's turns
// implements Transcripts. Without either (termui's own tests, a host that only draws text), the
// blocks fall back to Data.Chat.

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// Transcript is a thread's conversation as the host has it.
type Transcript struct {
	Entries []harness.Entry
	Working bool
	// Draft is what's typed in the host's composer for this thread (the host owns the input).
	Draft string
}

// Transcripts is what a host implements, beside Data, to have conversations drawn with the kit.
type Transcripts interface {
	Transcript(threadID string) (Transcript, bool)
}

// KitMessage is one message as the kit draws it (kit.Message).
type KitMessage struct {
	Role    string // "you", or a Level: lead, manager, thread, subagent
	Name    string
	Initial string
	Tag     string // a manager's tag ("rx")
	Status  string // the agent's raw status, for its mark
	At      string // "22:39"
	Text    string
	Aside   string
	Source  string
	Quiet   bool
	Spinner string
	Items   []KitMsgItem
	// Row is the message as a template slot sees it ($item; conversation_slots.go), nil for a
	// message that's only a decision. The kit doesn't draw it.
	Row map[string]any
}

// KitMsgItem is a part of a message under its text (kit.Item).
type KitMsgItem struct {
	Kind                                       string // text, tool, bullet, sources, decision, blank
	Text, Status, Verb, Target, Note, NoteTone string
	Chips                                      []KitChip
	Decision                                   *DecisionCard
	// Row is the part as a template slot sees it: a tool line, an attachment, the decision.
	Row map[string]any
}

// KitChip is a source a message used (kit.Chip).
type KitChip struct {
	Name    string
	Service bool
	// Kind is file, folder or service, as a message's $item.sources has it.
	Kind string
}

// KitComposer is a composer as the kit draws it (kit.Composer).
type KitComposer struct {
	Title, Value, Placeholder, Chip, Hint string
	Focused                               bool
}

// The kit draws these through KitPainter (blocks_data.go): Chat (kit.Chat, stacked or gutter),
// Composer (kit.Composer) and Box (kit's rounded box with a title in its top edge).

func init() {
	register("ConversationHeader", block{render: renderConvHeader})
	register("AttachmentCard", block{render: renderAttachment})
	register("Checklist", block{render: renderChecklist, key: keyChecklist})
	register("StatusPill", block{render: renderStatusPill})
	register("ThreadInspector", block{render: renderInspector, fill: true})
	register("Composer", block{render: renderComposerBlock, focus: true, key: keyComposerBlock, typing: true})
}

// ---- names and verbs (conversationModel.ts) ----

var verbs = []struct {
	re   *regexp.Regexp
	verb string
}{
	{regexp.MustCompile(`(?i)^read$|^view$|^cat$|read_file|^read_thread$`), "read"},
	{regexp.MustCompile(`(?i)^write$|write_file|^create`), "wrote"},
	{regexp.MustCompile(`(?i)^(multi)?edit$|notebookedit|str_replace|apply_patch`), "edited"},
	{regexp.MustCompile(`(?i)^bash$|^shell$|^exec|^run`), "ran"},
	{regexp.MustCompile(`(?i)^grep$|^glob$|^search|^find|^ls$|^list_files`), "searched"},
	{regexp.MustCompile(`(?i)^webfetch$|^fetch|^http`), "fetched"},
	{regexp.MustCompile(`(?i)^websearch$`), "searched"},
	{regexp.MustCompile(`(?i)^task$|^start_thread$|^spawn|^agent$`), "started"},
	{regexp.MustCompile(`(?i)^list_threads$|^list`), "listed"},
	{regexp.MustCompile(`(?i)^todowrite$`), "planned"},
}

var mcpPrefix = regexp.MustCompile(`^mcp__([\w-]+)__`)

// ToolVerb is a tool's past-tense verb: Read → read, Bash → ran.
func ToolVerb(name string) string {
	n := mcpPrefix.ReplaceAllString(name, "")
	for _, v := range verbs {
		if v.re.MatchString(n) {
			return v.verb
		}
	}
	n = strings.ToLower(strings.ReplaceAll(n, "_", " "))
	return ansi.Truncate(n, 24, "")
}

// AgentName is the short name the conversation shows for a thread: "lead", the project for a
// manager, the thread's first word ("splitview" for "SplitView component").
func AgentName(t authapi.ThreadSummary) string {
	switch {
	case t.Kind == "lead":
		return "lead"
	case t.Kind == "manager":
		return cmpOr(projectShort(t.Project), "manager")
	case t.Name != "":
		return t.Name
	}
	head := strings.TrimSpace(regexp.MustCompile(`[:·—–]`).Split(t.Title, 2)[0])
	if f := strings.Fields(head); len(f) > 1 {
		head = f[0]
	}
	head = strings.ToLower(regexp.MustCompile(`[^A-Za-z0-9._-]`).ReplaceAllString(head, ""))
	return cmpOr(ansi.Truncate(head, 24, ""), t.ID)
}

func projectShort(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// stepText is a thread's step, readable: "Bash npm test" → "running npm test".
func stepText(step string) string {
	s := strings.TrimSpace(step)
	if s == "" {
		return "working"
	}
	if f := strings.SplitN(s, " ", 2); len(f) == 2 {
		ing := map[string]string{"read": "reading", "wrote": "writing", "edited": "editing", "ran": "running", "searched": "searching", "fetched": "fetching", "started": "starting", "listed": "listing"}
		if w, ok := ing[ToolVerb(f[0])]; ok {
			return w + " " + f[1]
		}
	}
	return s
}

// ---- turns ----

// convTurns folds a transcript into the kit's messages: yours, and the agent's consecutive
// entries as one message (its text, tool lines unless hidden, the sources hidden tools used),
// then the waiting decision inside the last agent message, then the working line. Each message
// and part carries its Row for the conversation's template slots; attachments (the agent's ui
// entries) are only kept when the workspace designs them (the kit has no form for them).
func (c *Ctx) convTurns(t authapi.ThreadSummary, tr Transcript, showTools, attachments bool, w int) []KitMessage {
	level, status := ThreadLevel(t), t.Status
	name := AgentName(t)
	tag := ""
	if level == LevelManager {
		tag = monogramOf(name)
	}
	var out []KitMessage
	var cur *KitMessage
	var sources []KitChip
	seen := map[string]bool{}
	closeTurn := func() {
		if cur != nil && len(sources) > 0 {
			cur.Items = append(cur.Items, KitMsgItem{Kind: "blank"}, KitMsgItem{Kind: "sources", Chips: sources})
		}
		if cur != nil {
			cur.Row["sources"] = sourceRows(sources)
		}
		cur, sources, seen = nil, nil, map[string]bool{}
	}
	agentTurn := func(e harness.Entry, at string) *KitMessage {
		if cur == nil {
			out = append(out, KitMessage{Role: string(level), Name: name, Tag: tag, Status: status, At: at, Row: agentRow(t, e, len(out), at)})
			cur = &out[len(out)-1]
		}
		return cur
	}
	for _, e := range tr.Entries {
		at := ""
		if !e.At.IsZero() {
			at = e.At.Format("15:04")
		}
		switch e.Kind {
		case "user":
			closeTurn()
			text := e.Text
			if e.Queued {
				text += " " + c.muted("(queued)")
			}
			out = append(out, KitMessage{Role: "you", Name: "you", At: at, Text: text, Row: youRow(e, len(out), at)})
		case "text":
			m := agentTurn(e, at)
			addText(m.Row, e.Text)
			if m.Text == "" && len(m.Items) == 0 {
				m.Text = e.Text
			} else {
				m.Items = append(m.Items, KitMsgItem{Kind: "blank"}, KitMsgItem{Kind: "text", Text: e.Text})
			}
		case "tool":
			if !showTools {
				if src, ok := sourceOf(e.Tool, e.Label); ok && !seen[src.Name] && len(sources) < 3 {
					seen[src.Name] = true
					sources = append(sources, src)
				}
				continue
			}
			m := agentTurn(e, at)
			st := "done"
			switch {
			case e.IsError:
				st = "failed"
			case e.Running:
				st = "working"
			}
			if len(m.Items) > 0 && m.Items[len(m.Items)-1].Kind != "tool" || m.Text != "" && len(m.Items) == 0 {
				m.Items = append(m.Items, KitMsgItem{Kind: "blank"})
			}
			tool := toolRow(ToolVerb(e.Tool), e.Label, st)
			m.Row["tools"] = append(m.Row["tools"].([]any), tool)
			m.Items = append(m.Items, KitMsgItem{Kind: "tool", Status: st, Verb: ToolVerb(e.Tool), Target: e.Label, Row: tool})
		case "ui":
			if !attachments || e.Ask {
				continue
			}
			m := agentTurn(e, at)
			m.Items = append(m.Items, KitMsgItem{Kind: "attachment", Row: attachmentRow(e)})
		case "note", "error":
			closeTurn()
			tone := ""
			if e.Kind == "error" {
				tone = "danger"
			}
			out = append(out, KitMessage{Role: string(level), Name: name, Tag: tag, Status: status, At: at, Quiet: true, Text: c.muted(e.Text),
				Row: map[string]any{"text": e.Text, "tone": tone}})
		}
	}
	closeTurn()
	if t.Decision != nil {
		var projects []Project
		age := ""
		if c.Data != nil {
			projects, age = c.Data.Projects(), DecisionAge(t.Decision, c.Data.Now())
		}
		dc := &DecisionCard{Decision: t.Decision, Source: DecisionSource(t, projects), Age: age, Variant: "inline"}
		row := plain(t.Decision)
		if n := len(out); n > 0 && out[n-1].Role != "you" {
			out[n-1].Items = append(out[n-1].Items, KitMsgItem{Kind: "blank"}, KitMsgItem{Kind: "decision", Decision: dc, Row: row})
		} else {
			out = append(out, KitMessage{Role: string(level), Name: name, Tag: tag, Status: status, Items: []KitMsgItem{{Kind: "decision", Decision: dc, Row: row}}})
		}
	}
	if tr.Working {
		// The live turn: the last agent message, when nothing of yours came after it.
		if n := len(out); n > 0 && out[n-1].Row != nil && out[n-1].Row["from"] == "agent" {
			out[n-1].Row["live"] = true
		}
		out = append(out, KitMessage{Role: string(level), Name: name, Tag: tag, Status: "working", Quiet: true, Text: stepText(t.Step) + "…", Spinner: "⠋",
			Row: map[string]any{"step": stepText(t.Step) + "…", "name": name}})
	}
	return out
}

var pathish = regexp.MustCompile(`^(~|\.{0,2}/|[\w.-]+/)[\w./~@+*-]*$`)

// sourceOf is the source a tool call used: a service for an MCP tool, a file for a read or a
// write, a folder for a search; commands aren't sources.
func sourceOf(tool, target string) (KitChip, bool) {
	if m := mcpPrefix.FindStringSubmatch(tool); m != nil {
		return KitChip{Name: strings.ToLower(m[1]), Service: true, Kind: "service"}, true
	}
	target = strings.TrimSpace(target)
	if !pathish.MatchString(target) {
		return KitChip{}, false
	}
	switch ToolVerb(tool) {
	case "read", "wrote", "edited":
		return KitChip{Name: target, Kind: "file"}, true
	case "searched":
		if i := strings.Index(target, "*"); i > 0 {
			target = strings.TrimRight(target[:strings.LastIndex(target[:i], "/")+1], "/")
		}
		return KitChip{Name: target, Kind: "folder"}, target != ""
	}
	return KitChip{}, false
}

func monogramOf(name string) string {
	w := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') })
	switch {
	case len(w) == 0:
		return "··"
	case len(w) == 1:
		return ansi.Truncate(w[0], 2, "")
	}
	return w[0][:1] + w[1][:1]
}

// ---- the conversation ----

// convOpts is how a conversation block draws.
type convOpts struct {
	header    string // "none" hides the status line
	composer  string // "none" hides the composer (read-only)
	showTools bool
	limit     int
}

// convOptsOf reads a conversation block's props. The terminal shows tool lines unless showTools
// is false (the TUIChat artboard draws them; the web hides them by default).
func convOptsOf(n *node) convOpts {
	o := convOpts{header: str(n.p, "header"), composer: str(n.p, "composer"), showTools: true, limit: int(num(n.p, "limit", 0))}
	if v, ok := n.p["showTools"].(bool); ok {
		o.showTools = v
	}
	return o
}

// kitConversation draws a thread's conversation with the kit in w×h, or reports false when the
// kit or the host's transcript isn't there. The workspace's slots replace its regions (header,
// intro, composer, footer); given any per-row slot, the stream is drawn row by row
// (conversation_slots.go), which needs only the transcript.
func (c *Ctx) kitConversation(n *node, id string, o convOpts, w, h int) ([]string, bool) {
	tp, ok := c.Data.(Transcripts)
	stream := anySlot(n, convStreamSlots...)
	if !ok || kitPainter == nil && !stream {
		return nil, false
	}
	tr, ok := tp.Transcript(id)
	if !ok {
		return nil, false
	}
	t, _ := c.threadByID(id)
	if t.ID == "" {
		t.ID = id
	}
	focused := c.Focus == n.id
	var head []string
	if l, ok := c.slot(n, "header", w, 4); ok {
		head = l
	} else if o.header != "none" {
		head = c.convHeadLines(t, "centered", w, h >= 16)
	}
	var foot []string
	if l, ok := c.slot(n, "composer", w, 6); ok {
		foot = l
	} else if o.composer != "none" {
		draft := strings.ReplaceAll(tr.Draft, "\n", " ⏎ ")
		cc := KitComposer{Title: "you", Value: draft, Placeholder: "Message " + AgentName(t) + "…", Focused: focused, Hint: "enter send"}
		if kitPainter != nil {
			foot = kitPainter.Composer(c.Theme, cc, w)
		} else {
			foot = []string{"> " + ansi.Truncate(cmpOr(draft, c.muted(cc.Placeholder)), w-2, "…")}
		}
	}
	if l, ok := c.slot(n, "footer", w, 4); ok {
		foot = append(foot, l...)
	}
	turns := c.convTurns(t, tr, o.showTools, n.hasSlot("attachment"), w)
	if o.limit > 0 && len(turns) > o.limit {
		turns = turns[len(turns)-o.limit:]
	}
	var body []string
	if stream {
		body = c.convStream(n, turns, w)
	} else {
		body = kitPainter.Chat(c.Theme, turns, w >= 80, w) // TUIChat stacked; narrower, TUICompact's gutter
	}
	if len(turns) == 0 {
		body = []string{c.muted("No messages yet.")}
	}
	if l, ok := c.slot(n, "intro", w, h); ok {
		body = append(l, body...)
	}
	bh := h - len(head) - len(foot)
	if bh < 1 {
		return clip(append(head, foot...), w, h), true
	}
	if len(body) > bh {
		body = body[len(body)-bh:]
	}
	for len(body) < bh {
		body = append([]string{""}, body...)
	}
	return append(append(head, body...), foot...), true
}

// convHeadLines is the ConversationHeader's terminal form for a thread: its mark, title and status
// badge with model · spend at the right; with chips, a second line of its sources.
func (c *Ctx) convHeadLines(t authapi.ThreadSummary, variant string, w int, chips bool) []string {
	level, status := ThreadLevel(t), ThreadStatus(t)
	title := cmpOr(t.Title, t.ID)
	var out []string
	switch variant {
	case "lead":
		out = append(out, spread(c.AgentMark(LevelLead, status)+" "+c.bold("Lead"), c.fg(c.Theme.Agent).Render(status.Word()), w))
	case "inspector":
		out = append(out, ansi.Truncate(c.AgentMark(level, status)+" "+c.bold(title), w, "…"))
		out = append(out, ansi.Truncate("  "+c.fg(c.Theme.Agent).Render(strings.Join(nonEmpty(roleOf(t), projectShort(t.Project), status.Word()), " · ")), w, "…"))
	case "channel", "project":
		name := cmpOr(projectShort(t.Project), title)
		h := c.fg(c.Theme.Agent).Render("◆ "+monogramOf(name)) + " " + c.bold(map[bool]string{true: "# ", false: ""}[variant == "channel"]+name)
		out = append(out, spread(h, c.muted("◉ ◦ you"), w))
	default: // centered: the agent path
		path := c.fg(c.Theme.Agent).Render("◉") + " lead"
		if t.Kind != "lead" {
			if p := projectShort(t.Project); p != "" {
				path += c.muted(" › ") + c.fg(c.Theme.Agent).Render("◆ "+monogramOf(p)) + " " + p
			}
			if t.Kind != "manager" {
				path += c.muted(" › ") + c.AgentMark(level, status) + " " + c.bold(title)
			}
		}
		out = append(out, spread(ansi.Truncate(path, max(w-20, 10), "…"), c.muted(strings.Join(nonEmpty(t.Model, money0(t.Cost)), " · ")), w))
	}
	if chips {
		var cs []string
		if t.Project != "" {
			cs = append(cs, c.muted("[")+c.accent("›")+" ~/"+projectShort(t.Project)+c.muted("]"))
		}
		if t.PR != nil && t.PR.PR > 0 {
			cs = append(cs, c.muted("[")+c.fg(c.Theme.Info).Render("›")+fmt.Sprintf(" github · PR #%d", t.PR.PR)+c.muted("]"))
		}
		if t.Branch != "" {
			cs = append(cs, c.muted(strings.Join(nonEmpty(t.Branch, guestOf(t)), " · ")))
		}
		if len(cs) > 0 {
			out = append(out, ansi.Truncate(strings.Join(cs, " "), w, "…"))
		}
	}
	return out
}

func guestOf(t authapi.ThreadSummary) string {
	if t.Guest == "" {
		return ""
	}
	return "guest " + t.Guest
}

func roleOf(t authapi.ThreadSummary) string {
	switch {
	case t.Kind == "lead":
		return "lead"
	case t.Kind == "manager":
		return "project agent"
	case t.Name != "":
		return "sub-agent"
	}
	return "thread"
}

// ---- ConversationHeader ----

// subject is the thread a block names: "selected" (default), "lead", "project/NAME", an id.
func (c *Ctx) subject(which string) (authapi.ThreadSummary, bool) {
	if c.Data == nil {
		return authapi.ThreadSummary{}, false
	}
	switch {
	case which == "" || which == "selected":
		return c.threadByID(c.selected())
	case which == "lead":
		for _, t := range c.Data.Threads() {
			if t.Kind == "lead" && !deadStatus(t.Status) {
				return t, true
			}
		}
	case strings.HasPrefix(which, "project/"):
		p := strings.TrimPrefix(which, "project/")
		for _, t := range c.Data.Threads() {
			if t.Kind == "manager" && (t.Project == p || strings.HasSuffix(t.Project, "/"+p)) && !deadStatus(t.Status) {
				return t, true
			}
		}
	default:
		return c.threadByID(strings.TrimPrefix(which, "thread/"))
	}
	return authapi.ThreadSummary{}, false
}

func renderConvHeader(c *Ctx, n *node, w, h int) []string {
	t, ok := c.subject(str(n.p, "subject"))
	if !ok {
		return []string{c.muted("No thread selected.")}
	}
	if s := str(n.p, "title"); s != "" {
		t.Title = s
	}
	v := cmpOr(str(n.p, "variant"), "centered")
	show := !(n.p["sources"] == false) && h >= 2
	if l, ok := c.convHeadSlotted(n, t, v, w, show); ok {
		return clip(l, w, h)
	}
	return clip(c.convHeadLines(t, v, w, show), w, h)
}

// ---- AttachmentCard ----

var attachIcon = map[string]string{"pr": "⎇", "file": "▤", "link": "↗", "run": "▶", "thread": "●"}

func renderAttachment(c *Ctx, n *node, w, h int) []string {
	kind := cmpOr(str(n.p, "kind"), "link")
	title, sub, foot := str(n.p, "title"), str(n.p, "subtitle"), str(n.p, "footer")
	if which := str(n.p, "thread"); which != "" {
		t, ok := c.subject(which)
		switch {
		case !ok:
			title = cmpOr(title, "No such thread")
		case kind == "pr" && (t.PR == nil || t.PR.PR == 0):
			title, sub = cmpOr(title, "No pull request yet"), t.Title
		case kind == "pr":
			title = cmpOr(title, fmt.Sprintf("Pull request #%d", t.PR.PR))
			sub = cmpOr(sub, strings.Join(nonEmpty(t.Title, "github"), " · "))
			foot = cmpOr(foot, t.PR.Branch, t.Branch)
		default:
			title = cmpOr(title, t.Title)
			sub = cmpOr(sub, strings.Join(nonEmpty(projectShort(t.Project), ThreadStatus(t).Word()), " · "))
			foot = cmpOr(foot, stepText(t.Step))
		}
	}
	icon := attachIcon[kind]
	if icon == "" {
		icon = "↗"
	}
	bw := min(w, 60)
	// The workspace's slots replace the icon, title, subtitle, footer and action; body goes between.
	line := func(name, dflt string) string {
		if l, ok := c.slotLine(n, name, bw-4); ok {
			return l
		}
		return dflt
	}
	icon, title = line("leading", icon), line("title", title)
	body := []string{line("subtitle", c.muted(ansi.Truncate(sub, bw-4, "…")))}
	if l, ok := c.slot(n, "body", bw-4, 6); ok {
		body = append(body, l...)
	}
	if foot != "" || str(n.p, "href") != "" || n.hasSlot("footer") || n.hasSlot("actions") {
		body = append(body, spread(line("footer", c.muted(ansi.Truncate(foot, bw-12, "…"))), line("actions", c.accent(cmpOr(str(n.p, "action"), "open")+" ›")), bw-4))
	}
	if kitPainter != nil {
		return clip(kitPainter.Box(c.Theme, icon+" "+title, body, bw, ""), w, h)
	}
	return clip(append([]string{c.bold(icon + " " + title)}, body...), w, h)
}

// ---- Checklist ----

type checkRow struct{ label, state, detail, owner string }

var taskRe = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+\[([ xX~!>-])\]\s+(.+?)\s*$`)

func checkState(status string) string {
	switch strings.ToLower(status) {
	case "done", "archived", "merged", "completed":
		return "done"
	case "failed", "lost", "error":
		return "failed"
	case "running", "working":
		return "active"
	}
	return "pending"
}

// planOf is a thread's plan from what the API has: its agents (by status, with their step), its
// sub-agents, else its step as the one active row.
func planOf(t authapi.ThreadSummary) []checkRow {
	var out []checkRow
	for _, a := range t.Agents {
		out = append(out, checkRow{label: cmpOr(a.Name, a.Title, "agent"), state: checkState(a.Status), detail: stepText2(a.Step)})
	}
	if len(out) == 0 {
		for _, a := range t.SubAgents {
			out = append(out, checkRow{label: cmpOr(a.Name, a.ID), state: checkState(a.Status)})
		}
	}
	if len(out) == 0 && t.Step != "" {
		out = append(out, checkRow{label: stepText(t.Step), state: "active"})
	}
	return out
}

func stepText2(s string) string {
	if s == "" {
		return ""
	}
	return stepText(s)
}

func (c *Ctx) checklistRows(n *node) ([]checkRow, string) {
	if items, ok := n.p["items"].([]any); ok {
		var out []checkRow
		for _, it := range items {
			m, _ := it.(map[string]any)
			// The owner shows where a plan's step goes (muted after the label).
			out = append(out, checkRow{label: str(m, "label"), state: cmpOr(str(m, "state"), "pending"), detail: str(m, "owner"), owner: str(m, "owner")})
		}
		return out, "items"
	}
	if md := str(n.p, "markdown"); md != "" {
		var out []checkRow
		for _, l := range strings.Split(md, "\n") {
			m := taskRe.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			st := map[string]string{"x": "done", "X": "done", "~": "active", ">": "active", "!": "failed"}[m[1]]
			out = append(out, checkRow{label: m[2], state: cmpOr(st, "pending")})
		}
		return out, "markdown"
	}
	t, _ := c.subject(str(n.p, "thread"))
	return planOf(t), "plan"
}

// checklistLines draws a checklist. n is the Checklist whose slots (header, item, empty, footer)
// replace its parts, or nil; cur is its cursor row while it's focused and live, else -1.
func (c *Ctx) checklistLines(n *node, title string, rows []checkRow, checkbox bool, cur, w int) []string {
	var out []string
	if l, ok := c.slotIf(n, "header", w, 3); ok {
		out = append(out, l...)
	} else if title != "" {
		out = append(out, c.bold(title))
	}
	for i, r := range rows {
		pre := ""
		if cur >= 0 {
			pre = "  "
			if i == cur {
				pre = c.accent("› ")
			}
		}
		if n != nil {
			if l, ok := c.template(n, "item", checkItem(r, i), i, w-ansi.StringWidth(pre), rowH); ok {
				for _, x := range l {
					out = append(out, pre+x)
					pre = strings.Repeat(" ", ansi.StringWidth(pre))
				}
				continue
			}
		}
		var g, label string
		switch {
		case checkbox && r.state == "done":
			g, label = c.accent("[x]"), c.muted(r.label)
		case checkbox:
			g, label = c.muted("[ ]"), r.label
		case r.state == "done":
			g, label = c.fg(c.Theme.Agent).Render("✓"), r.label
		case r.state == "active":
			g, label = c.fg(c.Theme.Agent).Render("⠋"), c.bold(r.label)
		case r.state == "failed":
			g, label = c.fg(c.Theme.Danger).Render("✕"), r.label
		default:
			g, label = c.muted("○"), c.muted(r.label)
		}
		l := pre + g + " " + label
		if r.detail != "" {
			l += "  " + c.muted(r.detail)
		}
		out = append(out, ansi.Truncate(l, w, "…"))
	}
	if len(rows) == 0 {
		if l, ok := c.slotIf(n, "empty", w, 5); ok {
			out = append(out, l...)
		} else {
			out = append(out, c.muted("Nothing planned yet."))
		}
	}
	if l, ok := c.slotIf(n, "footer", w, 5); ok {
		out = append(out, l...)
	}
	return out
}

// slotIf is c.slot for a node that may be nil (a part drawn inside another block takes no slots).
func (c *Ctx) slotIf(n *node, name string, w, h int) ([]string, bool) {
	if n == nil {
		return nil, false
	}
	return c.slot(n, name, w, h)
}

func renderChecklist(c *Ctx, n *node, w, h int) []string {
	rows, src := c.checklistRows(n)
	title := str(n.p, "title")
	if title == "" && src == "plan" {
		title = "Plan"
	}
	// With a per-row event bound it takes focus (render.go only knows its static focus) and shows
	// its cursor while focused.
	cur := -1
	if checklistLive(n) && len(rows) > 0 {
		c.focusables = append(c.focusables, n.id)
		if c.Focus == n.id {
			cur = min(c.Local[n.id], len(rows)-1)
		}
	}
	return clip(c.checklistLines(n, title, rows, str(n.p, "variant") == "checkbox", cur, w), w, h)
}

// ---- StatusPill ----

func renderStatusPill(c *Ctx, n *node, w, h int) []string {
	agent := cmpOr(str(n.p, "agent"), "lead")
	t, ok := c.subject(agent)
	title := str(n.p, "title")
	if title == "" {
		title = "Your agent"
		if agent != "lead" && ok {
			title = AgentName(t)
		}
	}
	mark := c.fg(c.Theme.Agent).Render("◉")
	caption := str(n.p, "caption")
	switch {
	case ok && t.Decision != nil:
		mark = c.fg(c.Theme.Warning).Render("?")
		caption = cmpOr(caption, "needs you: one decision")
	case ok && t.Step != "" && (t.Status == "running" || t.Status == "working"):
		caption = cmpOr(caption, stepText(t.Step))
	case ok:
		caption = cmpOr(caption, ThreadStatus(t).Word())
	default:
		caption = cmpOr(caption, "asleep")
	}
	if agent != "lead" && ok {
		mark = c.AgentMark(ThreadLevel(t), ThreadStatus(t))
	}
	// The workspace's slots replace the dot, the name and the caption.
	if anySlot(n, "leading", "title", "caption") {
		part := func(name, dflt string) string {
			if l, ok := c.slotLine(n, name, w); ok {
				return l
			}
			return dflt
		}
		return clip([]string{ansi.Truncate(part("leading", mark)+" "+part("title", c.bold(title))+c.muted(" · ")+part("caption", c.muted(caption)), w, "…")}, w, h)
	}
	return clip([]string{ansi.Truncate(mark+" "+c.bold(title)+c.muted(" · "+caption), w, "…")}, w, h)
}

// ---- ThreadInspector ----

func renderInspector(c *Ctx, n *node, w, h int) []string {
	t, ok := c.subject(str(n.p, "thread"))
	if !ok {
		if l, ok := c.slot(n, "empty", w, h); ok {
			return l
		}
		return []string{c.muted("Pick a thread to see it here.")}
	}
	sections := map[string]bool{"started": true, "plan": true, "latest": true, "reply": true}
	if l := strs(n.p["sections"]); len(l) > 0 {
		sections = map[string]bool{}
		for _, s := range l {
			sections[s] = true
		}
	}
	// A part shows when it's in sections or the workspace gave its slot (as on the web).
	for sec, slot := range map[string]string{"started": "started", "plan": "plan", "latest": "latest", "details": "detail"} {
		sections[sec] = sections[sec] || n.hasSlot(slot)
	}
	var out []string
	if l, ok := c.slot(n, "header", w, 4); ok {
		out = l
	} else {
		out = c.convHeadLines(t, "inspector", w, false)
		out = append(out, c.fg(c.Theme.Border).Render(strings.Repeat("─", max(w, 1))))
	}
	if sections["started"] && t.Title != "" {
		by := "you"
		if p, ok := c.threadByID(t.Parent); ok {
			by = AgentName(p)
		}
		if l, ok := c.template(n, "started", map[string]any{"by": by, "prompt": t.Title}, 0, w, rowH); ok {
			out = append(out, l...)
		} else {
			out = append(out, wrap(c.muted("Started by ")+c.fg(c.Theme.Agent).Render(by)+c.muted(": "+t.Title), w)...)
		}
		out = append(out, "")
	}
	if sections["plan"] {
		if l, ok := c.slot(n, "plan", w, rowH); ok {
			out = append(out, l...)
		} else {
			out = append(out, c.checklistLines(nil, "Plan", planOf(t), false, -1, w)...)
		}
		out = append(out, "")
	}
	if sections["details"] {
		i := 0
		for _, r := range [][2]string{{"Project", t.Project}, {"Branch", t.Branch}, {"Guest", t.Guest}, {"Model", t.Model}, {"Spend", money0(t.Cost)}} {
			if r[1] == "" {
				continue
			}
			if l, ok := c.template(n, "detail", map[string]any{"label": r[0], "value": r[1]}, i, w, 2); ok {
				out = append(out, l...)
			} else {
				out = append(out, c.muted(fmt.Sprintf("%-8s", r[0]))+r[1])
			}
			i++
		}
		out = append(out, "")
	}
	var foot []string
	if l, ok := c.slot(n, "composer", w, 6); ok {
		foot = l
	} else if sections["reply"] && kitPainter != nil && h >= len(out)+4 {
		foot = kitPainter.Composer(c.Theme, KitComposer{Placeholder: "Reply to " + AgentName(t) + " (in its conversation)"}, w)
	}
	if l, ok := c.slot(n, "footer", w, 4); ok {
		foot = append(foot, l...)
	}
	if sections["latest"] {
		if tp, ok := c.Data.(Transcripts); ok {
			if tr, ok := tp.Transcript(t.ID); ok {
				for i := len(tr.Entries) - 1; i >= 0; i-- {
					if e := tr.Entries[i]; e.Kind == "text" {
						row := map[string]any{"name": AgentName(t), "text": e.Text, "ts": msOf(e.At), "time": e.At.Format("15:04")}
						if l, ok := c.template(n, "latest", row, 0, w, rowH); ok {
							out = append(out, l...)
							break
						}
						out = append(out, c.bold(AgentName(t))+" "+c.muted(e.At.Format("15:04")))
						out = append(out, wrap(e.Text, w)...)
						break
					}
				}
			}
		}
	}
	bh := h - len(foot)
	out = clip(out, w, max(bh, 0))
	for len(out) < bh {
		out = append(out, "")
	}
	return append(out, foot...)
}

// ---- Composer ----

func composerKey(n *node) string { return "/drafts/composer." + sessionKey(n) }

func renderComposerBlock(c *Ctx, n *node, w, h int) []string {
	target := cmpOr(str(n.p, "target"), "selected")
	ph := str(n.p, "placeholder")
	if ph == "" {
		ph = "Message your agent…"
		if target != "lead" {
			if t, ok := c.subject(target); ok {
				ph = "Message " + AgentName(t) + "…"
			}
		}
	}
	cc := KitComposer{Value: c.State.Str(composerKey(n)), Placeholder: ph, Chip: str(n.p, "chip"), Focused: c.Focus == n.id, Hint: "enter send"}
	if l, ok := c.slotLine(n, "chip", w/3); ok {
		cc.Chip = l
	}
	var out []string
	if kitPainter != nil {
		out = kitPainter.Composer(c.Theme, cc, w)
	} else {
		shown := cmpOr(cc.Value, c.muted(ph))
		if cc.Chip != "" && n.hasSlot("chip") {
			shown = cc.Chip + " " + shown
		}
		out = []string{"> " + ansi.Truncate(shown, w-2, "…")}
	}
	// The toolbar the web draws in the field (leading at its start, actions and send at its end) is
	// a line under the terminal's composer, there only when the workspace designs it.
	if anySlot(n, "leading", "actions", "send") {
		part := func(name string) string { l, _ := c.slotLine(n, name, w/2); return l }
		out = append(out, spread(part("leading"), strings.TrimSpace(part("actions")+" "+part("send")), w))
	}
	if l, ok := c.slot(n, "footer", w, 3); ok {
		out = append(out, l...)
	}
	return clip(out, w, h)
}

// keyComposerBlock types into the Composer; enter sends to the lead (startSession: the host
// starts or messages today's lead) and emits send, with the text at /composer/last. Other targets
// only emit send in the terminal (the host has no send-to-thread action; their conversations
// have their own composer).
func keyComposerBlock(c *Ctx, n *node, k string) (bool, []Action) {
	p := composerKey(n)
	val := c.State.Str(p)
	switch k {
	case "enter":
		text := strings.TrimSpace(val)
		if text == "" {
			return true, nil
		}
		c.State.Set(p, "")
		c.State.Set("/composer/last", text)
		acts := c.fire(n, "send")
		if cmpOr(str(n.p, "target"), "selected") == "lead" {
			acts = append(acts, Action{Name: "startSession", Params: map[string]any{"agent": "lead", "text": text, "key": sessionKey(n)}})
		}
		return true, acts
	case "backspace":
		if val != "" {
			r := []rune(val)
			c.State.Set(p, string(r[:len(r)-1]))
		}
		return true, nil
	case "space":
		k = " "
	}
	if len([]rune(k)) == 1 {
		c.State.Set(p, val+k)
		return true, nil
	}
	return false, nil
}
