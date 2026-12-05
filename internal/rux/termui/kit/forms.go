package kit

// Asking you things: Wizard (2), Permission (16), Text input (17), Toast (19), Help (20),
// Form (23) and Progress (12).

import (
	"fmt"
	"strings"
)

// Wizard is a step of a multi-step flow (2): the steps as a track, the question, and a
// checklist.
type Wizard struct {
	Title    string
	Steps    []string
	Step     int // the current step, 0-based
	Question string
	Options  []Option // Detail is the state ("connected"); DetailTone colors it
	Tones    []string // per option: the detail's tone (default muted)
	Cursor   int
	LabelW   int
	Hints    []string
}

// Render draws the wizard w wide.
func (z Wizard) Render(s Style, w int) []string {
	out := []string{Spread(s.Strong(z.Title), s.Muted(fmt.Sprintf("step %d of %d", z.Step+1, len(z.Steps))), w), ""}
	const seg = 8 // a node and its line: "●━━━━━━━"
	var done, todo strings.Builder
	var labels []string
	for i, st := range z.Steps {
		node := "○"
		if i <= z.Step {
			node = "●"
		}
		line := ""
		if i < len(z.Steps)-1 {
			line = strings.Repeat("━", seg-1)
		}
		if i <= z.Step {
			done.WriteString(node + line)
		} else {
			todo.WriteString(node + line)
		}
		lab := Pad(st, max(seg+1, W(st)+2))
		if i == len(z.Steps)-1 {
			lab = st
		}
		if i == z.Step {
			labels = append(labels, s.Strong(lab))
		} else {
			labels = append(labels, s.Muted(lab))
		}
	}
	out = append(out, s.Good(done.String())+s.Dim(todo.String()), strings.Join(labels, ""), "")
	out = append(out, Wrap(z.Question, w)...)
	out = append(out, "")
	lw := labelWidth(z.Options, z.LabelW)
	for i, o := range z.Options {
		box := "[ ]"
		if o.On {
			box = "[x]"
		}
		tone := "muted"
		if i < len(z.Tones) && z.Tones[i] != "" {
			tone = z.Tones[i]
		}
		if i == z.Cursor {
			out = append(out, s.Sel(" › "+box+" "+Pad(o.Label, lw))+" "+s.Tone(tone, o.Detail))
			continue
		}
		out = append(out, "   "+box+" "+Pad(o.Label, lw)+" "+s.Tone(tone, o.Detail))
	}
	if len(z.Hints) > 0 {
		out = append(out, "", s.Hints(z.Hints, 2))
	}
	return Block(out, w, -1)
}

// Arg is a named value: a tool call's argument, a form's field.
type Arg struct{ Name, Value string }

// Permission is an agent asking to call a tool (16): who, the tool, its arguments, what it
// does, and the answers (1 allow once, 2 always, 0 deny), in a warning frame.
type Permission struct {
	Role, Tag, Who string // the asking agent's mark and name ("◆ hl home-lab")
	Tool           string
	Args           []Arg
	Warning        string
	Selected       int // the highlighted answer: 1 or 2 (0: 1); -1 for deny
}

// Render draws the request as a box w wide.
func (p Permission) Render(s Style, w int) []string {
	body := []string{s.Mark(p.Role, "", p.Tag) + " " + s.Strong(p.Who) + " wants to call a tool", "", s.Accent(p.Tool)}
	aw := 0
	for _, a := range p.Args {
		aw = max(aw, W(a.Name)+2)
	}
	for _, a := range p.Args {
		body = append(body, s.Muted("  "+Pad(a.Name+":", aw))+a.Value)
	}
	if p.Warning != "" {
		body = append(body, "")
		for _, l := range Wrap(p.Warning, w-4) {
			body = append(body, s.Warn(l))
		}
	}
	sel := p.Selected
	if sel == 0 {
		sel = 1
	}
	key := func(k string, n int, label string) string {
		if n == sel {
			return s.Sel(" "+k+" ") + " " + label
		}
		return s.Strong(k) + " " + label
	}
	body = append(body, "", key("1", 1, "allow once")+"  "+key("2", 2, "always")+"  "+key("0", -1, "deny"))
	return s.Box("permission", body, w, "warn", "warn")
}

// Input is a text field (17): a label, the value in a frame with the caret, a hint under it
// (a problem, in warning) and a suggestion ⇥ accepts.
type Input struct {
	Label      string
	Value      string
	Focused    bool
	Problem    string
	Suggestion string
}

// Render draws the field w wide.
func (in Input) Render(s Style, w int) []string {
	out := []string{s.Strong(in.Label), ""}
	v := in.Value
	if in.Focused {
		v += s.Cursor()
	}
	out = append(out, s.Box("", []string{v}, w, "", "")...)
	if in.Problem != "" {
		out = append(out, s.Warn("? "+in.Problem))
	}
	if in.Suggestion != "" {
		out = append(out, "", s.Muted("suggestion:")+" "+s.Good(in.Suggestion)+"  "+s.Muted("⇥ accept"))
	}
	return Block(out, w, -1)
}

// Toast is a notification (19): who and when, what happened, and keys to act on it. Where it
// shows (the corner, the status line) is the host's business.
type Toast struct {
	Role, Status, Who, When string
	Text                    string
	Actions                 []Arg // Name is the key, Value the label; the first is highlighted
}

// Render draws the toast as a box w wide.
func (t Toast) Render(s Style, w int) []string {
	body := []string{s.Mark(t.Role, t.Status, "") + " " + s.Strong(t.Who) + s.Muted(" · "+t.When)}
	body = append(body, Wrap(t.Text, w-4)...)
	var acts []string
	for i, a := range t.Actions {
		if i == 0 {
			acts = append(acts, s.Sel(" "+a.Name+" "+a.Value+" "))
			continue
		}
		acts = append(acts, s.Strong(a.Name)+" "+a.Value)
	}
	if len(acts) > 0 {
		body = append(body, strings.Join(acts, "  "))
	}
	return s.Box("", body, w, "", "")
}

// KeyGroup is a titled group of key bindings for Help.
type KeyGroup struct {
	Title string
	Keys  []Arg // Name is the key, Value what it does
}

// Help is the keys (20): groups in two columns, in a frame titled "keys".
type Help struct {
	Groups []KeyGroup // laid out in pairs: left, right
	KeyW   int        // the key column's width (0: 8)
}

// Render draws the help as a box w wide.
func (h Help) Render(s Style, w int) []string {
	iw := w - 4
	cw := iw / 2
	kw := cmpInt(h.KeyW, 8)
	group := func(g KeyGroup) []string {
		out := []string{s.Strong(g.Title)}
		for _, k := range g.Keys {
			key := k.Name
			if W(key) >= kw {
				key = s.Accent(key) + " "
			} else {
				key = Pad(s.Accent(key), kw)
			}
			out = append(out, key+k.Value)
		}
		return out
	}
	var body []string
	for i := 0; i < len(h.Groups); i += 2 {
		if i > 0 {
			body = append(body, "")
		}
		l := group(h.Groups[i])
		var r []string
		if i+1 < len(h.Groups) {
			r = group(h.Groups[i+1])
		}
		body = append(body, Side([][]string{l, r}, []int{cw, iw - cw}, 0)...)
	}
	return s.Box("keys", body, w, "", "")
}

// Field is a form field.
type Field struct {
	Label   string
	Kind    string   // "text" (the default), "secret", "radio", "checks"
	Value   string   // text, secret: the value; radio: the chosen option
	Note    string   // muted, after the value ("from keychain")
	Options []string // radio, checks
	On      []bool   // checks
}

// Form is a few fields and the buttons that submit it (23).
type Form struct {
	Title, Kind string // "Connect a service", "MCP server"
	Fields      []Field
	Buttons     []string // the first is the primary one
	LabelW      int
	FieldW      int // a text field's inner width
	Hint        string
}

// Render draws the form w wide.
func (f Form) Render(s Style, w int) []string {
	out := []string{Spread(s.Strong(f.Title), s.Muted(f.Kind), w), ""}
	lw := cmpInt(f.LabelW, 11)
	fw := cmpInt(f.FieldW, 34)
	for _, fd := range f.Fields {
		l := s.Muted(Pad(fd.Label, lw))
		switch fd.Kind {
		case "radio":
			var parts []string
			for _, o := range fd.Options {
				if o == fd.Value {
					parts = append(parts, s.Good("(•)")+" "+o)
				} else {
					parts = append(parts, s.Dim("( )")+" "+o)
				}
			}
			l += strings.Join(parts, "  ")
		case "checks":
			var parts []string
			for i, o := range fd.Options {
				if i < len(fd.On) && fd.On[i] {
					parts = append(parts, s.Good("[x]")+" "+o)
				} else {
					parts = append(parts, s.Dim("[ ]")+" "+o)
				}
			}
			l += strings.Join(parts, "  ")
		default:
			v := fd.Value
			if fd.Kind == "secret" {
				v = strings.Repeat("●", W(fd.Value))
			}
			if fd.Note != "" {
				v += "  " + s.Muted(fd.Note)
			}
			l += s.Dim("[") + " " + Fit(v, fw-2) + " " + s.Dim("]")
		}
		out = append(out, l)
	}
	out = append(out, "")
	var bs []string
	for i, b := range f.Buttons {
		if i == 0 {
			bs = append(bs, s.Sel(" "+b+" "))
		} else {
			bs = append(bs, s.Muted(" "+b))
		}
	}
	last := strings.Join(bs, "  ")
	if f.Hint != "" {
		last += "    " + s.Muted(f.Hint)
	}
	out = append(out, last)
	return Block(out, w, -1)
}

// Step is a row of a progress list.
type Step struct {
	Label string
	Frac  float64 // 0-1
	State string  // "done", "wait"; "" shows the percentage
	Tone  string  // the bar's tone (default good)
}

// Progress is several things finishing (12): a bar each, and what's left.
type Progress struct {
	Title  string
	Steps  []Step
	LabelW int
	BarW   int
	Footer string
}

// Render draws the progress w wide.
func (p Progress) Render(s Style, w int) []string {
	out := []string{s.Strong(p.Title), ""}
	lw := cmpInt(p.LabelW, 18)
	bw := cmpInt(p.BarW, 22)
	for _, st := range p.Steps {
		label := st.Label
		if W(label) >= lw {
			label += " "
		} else {
			label = Pad(label, lw)
		}
		state := fmt.Sprintf("%.0f%%", st.Frac*100)
		switch st.State {
		case "done":
			state = s.Good("done")
		case "wait":
			state = s.Warn("wait")
		}
		barW := bw - max(W(label)-lw, 0)
		out = append(out, label+s.Meter(st.Frac, barW, cmpOr(st.Tone, "good"))+" "+state)
	}
	if p.Footer != "" {
		out = append(out, "", s.Muted(p.Footer))
	}
	return Block(out, w, -1)
}
