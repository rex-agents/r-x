package termui

// The conversation group in the terminal (web/src/render/catalogConversation.ts, INVENTORY §2.4):
// Conversation (and Chat, LeadChat, AgentSession: blocks_session.go), Composer,
// ConversationHeader, AttachmentCard, ThreadInspector, Checklist and StatusPill.
//
// Conversations draw with termui/kit's Chat and Composer (kit/chat.go), the TUIChat artboard's
// look: "22:39  C you" over the text, tool lines (✓ read  path), sources, the waiting decision
// inline, a working line with the thread's step. kit imports termui, so termui can't call it:
// kit installs itself in ConvKit from its init, and a host that can hand over a thread's turns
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

// ConvTurn is one message as the kit draws it (kit.Message).
type ConvTurn struct {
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
	Items   []ConvItem
}

// ConvItem is a part of a message under its text (kit.Item).
type ConvItem struct {
	Kind                                       string // text, tool, bullet, sources, decision, blank
	Text, Status, Verb, Target, Note, NoteTone string
	Chips                                      []ConvChip
	Decision                                   *DecisionCard
}

// ConvChip is a source a message used (kit.Chip).
type ConvChip struct {
	Name    string
	Service bool
}

// ConvComposer is a composer as the kit draws it (kit.Composer).
type ConvComposer struct {
	Title, Value, Placeholder, Chip, Hint string
	Focused                               bool
}

// ConvKit draws conversations, composers and boxes: termui/kit, installed from its init.
type ConvKit interface {
	Chat(t Theme, turns []ConvTurn, stacked bool, w int) []string
	Composer(t Theme, c ConvComposer, w int) []string
	Box(t Theme, title string, body []string, w int, tone string) []string
}

// Kit is the installed ConvKit, nil until termui/kit is linked in.
var Kit ConvKit

func init() {
	register("ConversationHeader", block{render: renderConvHeader})
	register("AttachmentCard", block{render: renderAttachment})
	register("Checklist", block{render: renderChecklist})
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
// then the waiting decision inside the last agent message, then the working line.
func (c *Ctx) convTurns(t authapi.ThreadSummary, tr Transcript, showTools bool, w int) []ConvTurn {
	level, status := ThreadLevel(t), t.Status
	name := AgentName(t)
	tag := ""
	if level == LevelManager {
		tag = monogramOf(name)
	}
	var out []ConvTurn
	var cur *ConvTurn
	var sources []ConvChip
	seen := map[string]bool{}
	closeTurn := func() {
		if cur != nil && len(sources) > 0 {
			cur.Items = append(cur.Items, ConvItem{Kind: "blank"}, ConvItem{Kind: "sources", Chips: sources})
		}
		cur, sources, seen = nil, nil, map[string]bool{}
	}
	agentTurn := func(at string) *ConvTurn {
		if cur == nil {
			out = append(out, ConvTurn{Role: string(level), Name: name, Tag: tag, Status: status, At: at})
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
			out = append(out, ConvTurn{Role: "you", Name: "you", At: at, Text: text})
		case "text":
			m := agentTurn(at)
			if m.Text == "" && len(m.Items) == 0 {
				m.Text = e.Text
			} else {
				m.Items = append(m.Items, ConvItem{Kind: "blank"}, ConvItem{Kind: "text", Text: e.Text})
			}
		case "tool":
			if !showTools {
				if src, ok := sourceOf(e.Tool, e.Label); ok && !seen[src.Name] && len(sources) < 3 {
					seen[src.Name] = true
					sources = append(sources, src)
				}
				continue
			}
			m := agentTurn(at)
			st := "done"
			switch {
			case e.IsError:
				st = "failed"
			case e.Running:
				st = "working"
			}
			if len(m.Items) > 0 && m.Items[len(m.Items)-1].Kind != "tool" || m.Text != "" && len(m.Items) == 0 {
				m.Items = append(m.Items, ConvItem{Kind: "blank"})
			}
			m.Items = append(m.Items, ConvItem{Kind: "tool", Status: st, Verb: ToolVerb(e.Tool), Target: e.Label})
		case "note", "error":
			closeTurn()
			out = append(out, ConvTurn{Role: string(level), Name: name, Tag: tag, Status: status, At: at, Quiet: true, Text: c.muted(e.Text)})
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
		if n := len(out); n > 0 && out[n-1].Role != "you" {
			out[n-1].Items = append(out[n-1].Items, ConvItem{Kind: "blank"}, ConvItem{Kind: "decision", Decision: dc})
		} else {
			out = append(out, ConvTurn{Role: string(level), Name: name, Tag: tag, Status: status, Items: []ConvItem{{Kind: "decision", Decision: dc}}})
		}
	}
	if tr.Working {
		out = append(out, ConvTurn{Role: string(level), Name: name, Tag: tag, Status: "working", Quiet: true, Text: stepText(t.Step) + "…", Spinner: "⠋"})
	}
	return out
}

var pathish = regexp.MustCompile(`^(~|\.{0,2}/|[\w.-]+/)[\w./~@+*-]*$`)

// sourceOf is the source a tool call used: a service for an MCP tool, a file for a read or a
// write, a folder for a search; commands aren't sources.
func sourceOf(tool, target string) (ConvChip, bool) {
	if m := mcpPrefix.FindStringSubmatch(tool); m != nil {
		return ConvChip{Name: strings.ToLower(m[1]), Service: true}, true
	}
	target = strings.TrimSpace(target)
	if !pathish.MatchString(target) {
		return ConvChip{}, false
	}
	switch ToolVerb(tool) {
	case "read", "wrote", "edited":
		return ConvChip{Name: target}, true
	case "searched":
		if i := strings.Index(target, "*"); i > 0 {
			target = strings.TrimRight(target[:strings.LastIndex(target[:i], "/")+1], "/")
		}
		return ConvChip{Name: target}, target != ""
	}
	return ConvChip{}, false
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
// kit or the host's transcript isn't there.
func (c *Ctx) kitConversation(n *node, id string, o convOpts, w, h int) ([]string, bool) {
	tp, ok := c.Data.(Transcripts)
	if !ok || Kit == nil {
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
	if o.header != "none" {
		head = c.convHeadLines(t, "centered", w, h >= 16)
	}
	var foot []string
	if o.composer != "none" {
		draft := strings.ReplaceAll(tr.Draft, "\n", " ⏎ ")
		foot = Kit.Composer(c.Theme, ConvComposer{Title: "you", Value: draft, Placeholder: "Message " + AgentName(t) + "…", Focused: focused, Hint: "enter send"}, w)
	}
	turns := c.convTurns(t, tr, o.showTools, w)
	if o.limit > 0 && len(turns) > o.limit {
		turns = turns[len(turns)-o.limit:]
	}
	body := Kit.Chat(c.Theme, turns, w >= 80, w) // TUIChat stacked; narrower, TUICompact's gutter
	if len(turns) == 0 {
		body = []string{c.muted("No messages yet.")}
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
	body := []string{c.muted(ansi.Truncate(sub, bw-4, "…"))}
	if foot != "" || str(n.p, "href") != "" {
		body = append(body, spread(c.muted(ansi.Truncate(foot, bw-12, "…")), c.accent(cmpOr(str(n.p, "action"), "open")+" ›"), bw-4))
	}
	if Kit != nil {
		return clip(Kit.Box(c.Theme, icon+" "+title, body, bw, ""), w, h)
	}
	return clip(append([]string{c.bold(icon + " " + title)}, body...), w, h)
}

// ---- Checklist ----

type checkRow struct{ label, state, detail string }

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
		out = append(out, checkRow{cmpOr(a.Name, a.Title, "agent"), checkState(a.Status), stepText2(a.Step)})
	}
	if len(out) == 0 {
		for _, a := range t.SubAgents {
			out = append(out, checkRow{cmpOr(a.Name, a.ID), checkState(a.Status), ""})
		}
	}
	if len(out) == 0 && t.Step != "" {
		out = append(out, checkRow{stepText(t.Step), "active", ""})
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
			out = append(out, checkRow{str(m, "label"), cmpOr(str(m, "state"), "pending"), str(m, "owner")})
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
			out = append(out, checkRow{m[2], cmpOr(st, "pending"), ""})
		}
		return out, "markdown"
	}
	t, _ := c.subject(str(n.p, "thread"))
	return planOf(t), "plan"
}

func (c *Ctx) checklistLines(title string, rows []checkRow, checkbox bool, w int) []string {
	var out []string
	if title != "" {
		out = append(out, c.bold(title))
	}
	for _, r := range rows {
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
		l := g + " " + label
		if r.detail != "" {
			l += "  " + c.muted(r.detail)
		}
		out = append(out, ansi.Truncate(l, w, "…"))
	}
	if len(rows) == 0 {
		out = append(out, c.muted("Nothing planned yet."))
	}
	return out
}

func renderChecklist(c *Ctx, n *node, w, h int) []string {
	rows, src := c.checklistRows(n)
	title := str(n.p, "title")
	if title == "" && src == "plan" {
		title = "Plan"
	}
	return clip(c.checklistLines(title, rows, str(n.p, "variant") == "checkbox", w), w, h)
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
	return clip([]string{ansi.Truncate(mark+" "+c.bold(title)+c.muted(" · "+caption), w, "…")}, w, h)
}

// ---- ThreadInspector ----

func renderInspector(c *Ctx, n *node, w, h int) []string {
	t, ok := c.subject(str(n.p, "thread"))
	if !ok {
		return []string{c.muted("Pick a thread to see it here.")}
	}
	sections := map[string]bool{"started": true, "plan": true, "latest": true, "reply": true}
	if l := strs(n.p["sections"]); len(l) > 0 {
		sections = map[string]bool{}
		for _, s := range l {
			sections[s] = true
		}
	}
	out := c.convHeadLines(t, "inspector", w, false)
	out = append(out, c.fg(c.Theme.Border).Render(strings.Repeat("─", max(w, 1))))
	if sections["started"] && t.Title != "" {
		by := "you"
		if p, ok := c.threadByID(t.Parent); ok {
			by = AgentName(p)
		}
		for _, l := range wrap(c.muted("Started by ")+c.fg(c.Theme.Agent).Render(by)+c.muted(": "+t.Title), w) {
			out = append(out, l)
		}
		out = append(out, "")
	}
	if sections["plan"] {
		out = append(out, c.checklistLines("Plan", planOf(t), false, w)...)
		out = append(out, "")
	}
	if sections["details"] {
		for _, r := range [][2]string{{"Project", t.Project}, {"Branch", t.Branch}, {"Guest", t.Guest}, {"Model", t.Model}, {"Spend", money0(t.Cost)}} {
			if r[1] != "" {
				out = append(out, c.muted(fmt.Sprintf("%-8s", r[0]))+r[1])
			}
		}
		out = append(out, "")
	}
	var foot []string
	if sections["reply"] && Kit != nil && h >= len(out)+4 {
		foot = Kit.Composer(c.Theme, ConvComposer{Placeholder: "Reply to " + AgentName(t) + " (in its conversation)"}, w)
	}
	if sections["latest"] {
		if tp, ok := c.Data.(Transcripts); ok {
			if tr, ok := tp.Transcript(t.ID); ok {
				for i := len(tr.Entries) - 1; i >= 0; i-- {
					if e := tr.Entries[i]; e.Kind == "text" {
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
	cc := ConvComposer{Value: c.State.Str(composerKey(n)), Placeholder: ph, Chip: str(n.p, "chip"), Focused: c.Focus == n.id, Hint: "enter send"}
	if Kit != nil {
		return clip(Kit.Composer(c.Theme, cc, w), w, h)
	}
	shown := cmpOr(cc.Value, c.muted(ph))
	return clip([]string{"> " + ansi.Truncate(shown, w-2, "…")}, w, h)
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
