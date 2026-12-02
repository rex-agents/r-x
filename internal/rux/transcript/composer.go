package transcript

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Composer is the one message box of the terminal UIs, wherever a message is typed: the web
// app's composer card in text. A rounded box with who it's for at the top left and where the
// agent works at the top right, any attached files and the input inside, and the hint row on the
// bottom border: /attach (where files go with a message), harness · model · effort, and the send key.
//
//	╭─ api manager ─────────────────────────────────────── mac · g-api ─╮
//	│ Tell the manager what to do                                        │
//	╰──────────────── claude code · opus · effort high · enter send ↑ ─╯
//
// A read-only conversation keeps the box, locked: Disabled says why, in place of the input.
type Composer struct {
	Width  int
	Border lipgloss.Style // the frame: faint, or the accent when focused
	For    string         // top left: who the message goes to (styled)
	Where  string         // top right: where the agent works
	// Input is the rendered input (a text field's View); Placeholder shows when it's empty.
	Input, Placeholder string
	Disabled           string // why it's read-only ("" when it takes messages)
	// Harness, Model and Effort are the hint row's pickers; with Harness empty they're left out.
	Harness, Model, Effort string
	Attach                 bool     // files can go with the message (/attach, or paste or drop a path)
	Files                  []string // the files attached so far, drawn above the input ("name · size")
	Send                   string   // the send hint; "" is "enter send ↑"
}

// ComposerHarness names a thread's harness the way the web app's picker does.
func ComposerHarness(engine, model string) string {
	switch {
	case strings.HasPrefix(model, "codex"):
		return "codex"
	case engine == "harness":
		if i := strings.IndexByte(model, '/'); i > 0 {
			return model[:i]
		}
		return "rux harness"
	}
	return "claude code"
}

// Hint is the bottom border's row: attach, harness · model · effort, and the send key, fitting
// in w. It drops the effort, then the harness, then the model, then attach, to fit.
func (c Composer) Hint(w int) string {
	if c.Disabled != "" {
		return StFaint.Render("read only")
	}
	send := c.Send
	if send == "" {
		send = "enter send ↑"
	}
	var picks []string
	if c.Harness != "" {
		picks = []string{c.Harness, orStr(c.Model, "default"), "effort " + orStr(c.Effort, "default")}
	}
	attach := c.Attach
	for {
		var parts []string
		if attach {
			parts = append(parts, "/attach")
		}
		parts = append(parts, picks...)
		row := ""
		if len(parts) > 0 {
			row = StDim.Render(strings.Join(parts, " · ")) + StFaint.Render(" · ")
		}
		row += StAccent.Render(send)
		switch {
		case lipgloss.Width(row) <= w || (len(picks) == 0 && !attach):
			return row
		case len(picks) == 3:
			picks = picks[:2] // no effort
		case len(picks) == 2:
			picks = picks[1:] // no harness
		case len(picks) == 1:
			picks = nil
		default:
			attach = false
		}
	}
}

func orStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// View draws the composer, Width wide.
func (c Composer) View() string {
	w := max(c.Width, 12)
	b := c.Border
	top := b.Render("╭─")
	if c.For != "" {
		top += " " + c.For + " "
	}
	where := ""
	if c.Where != "" {
		where = " " + StDim.Render(Truncate(c.Where, max(w/2-4, 4))) + " "
	}
	top += b.Render(strings.Repeat("─", max(w-lipgloss.Width(top)-lipgloss.Width(where)-2, 1))) + where + b.Render("─╮")
	input := c.Input
	switch {
	case c.Disabled != "":
		input = StFaint.Render(Truncate("read only · "+c.Disabled, w-4))
	case input == "" && c.Placeholder != "":
		input = StFaint.Render(Truncate(c.Placeholder, w-4))
	}
	var mid []string
	for i, f := range c.Files {
		line := StAccent.Render("▤ ") + StDim.Render(Truncate(fmt.Sprintf("%d %s", i+1, f), max(w-6, 4)))
		mid = append(mid, b.Render("│")+" "+line+strings.Repeat(" ", max(w-4-lipgloss.Width(line), 0))+" "+b.Render("│"))
	}
	for _, line := range strings.Split(input, "\n") {
		mid = append(mid, b.Render("│")+" "+line+strings.Repeat(" ", max(w-4-lipgloss.Width(line), 0))+" "+b.Render("│"))
	}
	hint := c.Hint(w - 6)
	bottom := b.Render("╰"+strings.Repeat("─", max(w-lipgloss.Width(hint)-5, 1))) + " " + hint + " " + b.Render("─╯")
	return strings.Join(append(append([]string{top}, mid...), bottom), "\n")
}
