package kit

// Agent chat (component 1): a conversation with the lead, managers and threads, and the
// composer under it. Two layouts: Stacked (the lead chat screen: a header line with the time,
// then the body indented under it) and the gutter layout (the kit and 80×24: the speaker in a
// column on the left, the text beside it).

import (
	"strings"

	"github.com/rex-agents/r-x/internal/rux/termui"
)

// Message is one turn of a conversation.
type Message struct {
	Role    string // "you", or an agent role: RoleLead, RoleManager, RoleThread, RoleSubAgent
	Name    string // "you", "lead", "r-x", "splitview"
	Initial string // your avatar letter ("C"); "" draws the first letter of Name
	Tag     string // a manager's tag ("rx": "◆ rx")
	Status  string // the agent's status, for its mark's color
	At      string // "22:39"; shown in the stacked layout
	Text    string // the message's text (it may hold styles)
	Aside   string // muted text after Text ("(rox-macos manager · 3d)")
	Source  string // where it comes from, at the right ("github · PR #97")
	Quiet   bool   // the speaker's name muted (a thread's progress line)
	Spinner string // a spinner frame after the text ("⠋")
	Items   []Item // what follows the text: tool calls, bullets, rows, sources, a decision
}

// Item is a part of a message under its text.
type Item struct {
	Kind string // "text", "tool", "bullet", "row", "sources", "decision", "blank"
	Text string
	// tool: "✓ read   path   6 files"; row: "? rox-macos   approve a signing change   ~/path"
	Status, Verb, Target, Note, NoteTone string
	Cols                                 []string // a row's columns after its status glyph
	Widths                               []int    // their widths (the last takes the rest)
	Chips                                []Chip   // sources
	Decision                             *Decision
}

// Chip is a source a message used: a folder (▸ in the accent) or a service (› in info).
type Chip struct {
	Name    string
	Service bool
}

// Chat is a conversation drawn in one of the layouts.
type Chat struct {
	Messages []Message
	Stacked  bool // the header-then-body layout (the lead chat screen)
	MarkW    int  // gutter layout: the speaker mark's width (2 in the kit, 1 at 80×24)
	NameW    int  // gutter layout: the speaker name's width (8 in the kit, 5 at 80×24)
}

func (m Message) mark(s Style) string {
	if m.Role == "you" || m.Role == "" {
		i := m.Initial
		if i == "" && m.Name != "" {
			i = strings.ToUpper(m.Name[:1])
		}
		return s.Accent(i)
	}
	return s.Mark(m.Role, m.Status, m.Tag)
}

func (m Message) name(s Style) string {
	if m.Quiet {
		return s.Muted(m.Name)
	}
	return s.Strong(m.Name)
}

// Render draws the conversation w wide, a blank line between messages.
func (c Chat) Render(s Style, w int) []string {
	var out []string
	for i, m := range c.Messages {
		if i > 0 {
			out = append(out, "")
		}
		if c.Stacked {
			out = append(out, c.stacked(s, m, w)...)
		} else {
			out = append(out, c.gutter(s, m, w)...)
		}
	}
	return Block(out, w, -1)
}

// body is a message's text and items, w wide.
func (m Message) body(s Style, w int, first string) []string {
	var out []string
	text := m.Text
	if m.Aside != "" {
		text += " " + s.Muted(m.Aside)
	}
	if m.Spinner != "" {
		text += " " + s.Good(m.Spinner)
	}
	if first != "" {
		text = first
	}
	if text != "" {
		out = append(out, Wrap(text, w)...)
	}
	for _, it := range m.Items {
		out = append(out, it.render(s, w)...)
	}
	return out
}

func (it Item) render(s Style, w int) []string {
	switch it.Kind {
	case "blank":
		return []string{""}
	case "tool":
		// One line, whatever the call holds: a multi-line command (a heredoc) would otherwise
		// add lines the frame didn't count and push its top off the screen.
		target := strings.Join(strings.Fields(it.Target), " ")
		l := s.Tone(StatusTone(it.Status), StatusGlyph(it.Status)) + " " + s.Strong(Pad(it.Verb, 6)) + " "
		if it.Note != "" {
			l += Pad(target, 45) + s.Tone(cmpOr(it.NoteTone, "muted"), it.Note)
		} else {
			l += target
		}
		return []string{Trunc(l, w)}
	case "bullet":
		var out []string
		for i, l := range Wrap(it.Text, w-2) {
			if i == 0 {
				out = append(out, s.Muted("•")+" "+l)
			} else {
				out = append(out, "  "+l)
			}
		}
		return out
	case "row":
		l := s.Status(it.Status, "") + " "
		for i, col := range it.Cols {
			if i < len(it.Widths) {
				col = Pad(col, it.Widths[i])
			}
			l += col
		}
		return []string{Trunc(l, w)}
	case "sources":
		l := s.Muted("sources") + " "
		for _, c := range it.Chips {
			arrow := s.Accent("›")
			if c.Service {
				arrow = s.Info("›")
			}
			l += " " + s.Dim("[") + arrow + " " + c.Name + s.Dim("]")
		}
		return []string{Trunc(l, w)}
	case "decision":
		if it.Decision == nil {
			return nil
		}
		return s.Decision(*it.Decision, w)
	}
	return Wrap(it.Text, w)
}

// stacked: "22:39  C you" then the body indented 9 columns.
func (c Chat) stacked(s Style, m Message, w int) []string {
	head := s.Muted(Pad(m.At, 5)) + "  " + m.mark(s) + " " + m.name(s)
	if m.Source != "" {
		head = Spread(head, s.Muted(m.Source), w)
	}
	out := []string{Trunc(head, w)}
	for _, l := range m.body(s, min(w-9, 64), "") {
		out = append(out, strings.Repeat(" ", 9)+l)
	}
	return out
}

// gutter: the speaker's mark and name in a column, the text beside it.
func (c Chat) gutter(s Style, m Message, w int) []string {
	mw, nw := max(c.MarkW, 1), max(c.NameW, 1)
	mark := Pad(m.mark(s), mw) + " "
	name := m.name(s)
	if W(m.Name) >= nw {
		name += " "
	} else {
		name = Pad(name, nw)
	}
	gut := mark + name
	ind := mw + 1 + nw
	tw := w - W(gut)
	body := m.body(s, max(w-ind, 8), "")
	if len(body) == 0 {
		body = []string{""}
	}
	first := Trunc(body[0], max(tw, 1))
	if m.Source != "" {
		first = Spread(first, s.Muted(m.Source), max(tw, 1))
	}
	out := []string{gut + first}
	for _, l := range body[1:] {
		out = append(out, strings.Repeat(" ", ind)+l)
	}
	return out
}

// Composer is where you type to an agent: a framed line with the caret, a placeholder when it's
// empty, a hint at the right, and lines under the input (completions) inside the frame.
type Composer struct {
	Title       string   // in the top edge ("you"), in the accent; "" for none
	Value       string   // what's typed
	Placeholder string   // shown, muted, when Value is empty
	Chip        string   // the workspace it's addressed to ("Code": "@Code ›")
	Focused     bool     // draws the caret
	Hint        string   // at the right of the input line ("ctrl+k")
	Tone        string   // the frame's tone: "accent" (the void), "" dim
	Below       []string // lines inside the frame, under the input (completions)
}

// Render draws the composer w wide.
func (c Composer) Render(s Style, w int) []string {
	line := s.GoodBold("›") + " "
	if c.Chip != "" {
		line += s.Accent("@"+c.Chip) + " "
	}
	line += c.Value
	if c.Focused {
		line += s.Cursor()
	}
	if c.Value == "" && c.Placeholder != "" {
		line += " " + s.Muted(c.Placeholder)
	}
	iw := w - 4
	if c.Hint != "" {
		line = Spread(Trunc(line, iw-W(c.Hint)-1), s.Muted(c.Hint), iw)
	}
	body := append([]string{line}, c.Below...)
	return s.Box(c.Title, body, w, c.Tone, "accent")
}

// ---- the conversation blocks (termui/blocks_conversation.go) ----

// The painter (termui.go, installed from init) draws the catalog's Conversation, Chat, LeadChat,
// AgentSession, Composer, AttachmentCard and ThreadInspector with Chat, Composer and Box.

func (painter) Chat(t termui.Theme, turns []termui.KitMessage, stacked bool, w int) []string {
	c := Chat{Stacked: stacked, MarkW: 2, NameW: 8}
	if w < 100 {
		c.MarkW, c.NameW = 1, 5
	}
	for _, m := range turns {
		msg := Message{Role: m.Role, Name: m.Name, Initial: m.Initial, Tag: m.Tag, Status: m.Status, At: m.At, Text: m.Text,
			Aside: m.Aside, Source: m.Source, Quiet: m.Quiet, Spinner: m.Spinner}
		for _, it := range m.Items {
			item := Item{Kind: it.Kind, Text: it.Text, Status: it.Status, Verb: it.Verb, Target: it.Target, Note: it.Note, NoteTone: it.NoteTone, Decision: it.Decision}
			for _, ch := range it.Chips {
				item.Chips = append(item.Chips, Chip{Name: ch.Name, Service: ch.Service})
			}
			msg.Items = append(msg.Items, item)
		}
		c.Messages = append(c.Messages, msg)
	}
	return c.Render(NewStyle(t), w)
}

func (painter) Composer(t termui.Theme, c termui.KitComposer, w int) []string {
	return Composer{Title: c.Title, Value: c.Value, Placeholder: c.Placeholder, Chip: c.Chip, Focused: c.Focused, Hint: c.Hint}.Render(NewStyle(t), w)
}

func (painter) Box(t termui.Theme, title string, body []string, w int, tone string) []string {
	return NewStyle(t).Box(title, body, w, tone, "")
}

// Completions is the muted line of slash commands and mentions under a composer.
func (s Style) Completions(items []string) string {
	return s.Muted("  " + strings.Join(items, "  "))
}
