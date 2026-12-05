package termui

// The system layer's catalog blocks in the terminal (web/src/render/catalogSystem.ts; INVENTORY
// S5, S7, S8, S9 and the presence kit): Backdrop, Notification, Help, PresenceStack, SourceChip,
// AgentCursor and Form. They draw the TUIKit look (docs/design/agentic-os-homescreen/
// TUIKit.dc.html): Notification is the toast box (19), Help the keys box (20), Form the labelled
// rows (23). termui/kit imports termui, so these draw the kit's frames with toneBox rather than
// calling it.
//
//	Backdrop        the void's rings of dots (orbit, halo), a dot grid, or nothing (fade, none)
//	Notification    ◉ lead · just now / what happened / o open  esc dismiss, in a rounded box
//	Help            keys in groups, two columns, in a box titled "keys"
//	PresenceStack   ◉ ◦◦ C: the lead, its helpers (hollow) and you
//	SourceChip      [▸ ~/Developer/r-x ●]: a folder, file or service with its health
//	AgentCursor     ▲ your agent · writing
//	Form            labelled rows: text, segmented ( opus │ sonnet ), select ‹ medium ›, [x], read-only

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func init() {
	register("Backdrop", block{render: renderBackdrop, fill: true})
	register("Notification", block{render: renderNotification, focus: true, key: keyNotification})
	register("Help", block{render: renderHelp})
	register("PresenceStack", block{render: renderPresenceStack})
	register("SourceChip", block{render: renderSourceChip})
	register("AgentCursor", block{render: renderAgentCursor})
	register("Form", block{render: renderForm, focus: true, typing: true, key: keyForm})

	// NewThread is a conversation (blocks_session.go, whose init runs before this file's): its
	// slots wrap it, a header above and the actions and footer under it.
	if b, ok := registry["NewThread"]; ok {
		inner := b.render
		b.render = func(c *Ctx, n *node, w, h int) []string {
			if !n.hasAnySlot("header", "actions", "footer") {
				return inner(c, n, w, h)
			}
			head, _ := c.slot(n, "header", w, max(h/4, 1))
			var foot []string
			if a, ok := c.slotInline(n, "actions", w); ok {
				foot = append(foot, a)
			}
			if f, ok := c.slot(n, "footer", w, max(h/4, 1)); ok {
				foot = append(foot, f...)
			}
			body := inner(c, n, w, max(h-len(head)-len(foot), 1))
			return append(append(head, body...), foot...)
		}
		registry["NewThread"] = b
	}
}

// ---- Backdrop ----

// backdropTone is the color of a backdrop's accent dots.
func (c *Ctx) backdropTone(tone string) lipgloss.TerminalColor {
	switch tone {
	case "needs":
		return c.Theme.Needs
	case "calm":
		return c.Theme.Muted
	case "focus":
		return c.Theme.Accent
	}
	return c.agentColor()
}

// renderBackdrop draws the void's art in cells: rings of dim dots around the middle with accent
// dots and the workspaces' glyphs on them (orbit), one ring around the lead's mark (halo), a dot
// grid (grid), or blank (fade, none, or under 40×8, where the art would only crowd).
func renderBackdrop(c *Ctx, n *node, w, h int) []string {
	h = max(h, 1)
	grid := make([][]string, h)
	for y := range grid {
		grid[y] = make([]string, w)
		for x := range grid[y] {
			grid[y][x] = " "
		}
	}
	put := func(x, y int, s string) {
		if y >= 0 && y < h && x >= 0 && x+ansi.StringWidth(ansi.Strip(s)) <= w {
			grid[y][x] = s
			for i := 1; i < ansi.StringWidth(ansi.Strip(s)); i++ {
				grid[y][x+i] = ""
			}
		}
	}
	kind := cmpOr(str(n.p, "kind"), "orbit")
	dim := c.fg(c.Theme.Border).Faint(true)
	accent := c.fg(c.backdropTone(str(n.p, "tone")))
	if w >= 40 && h >= 8 {
		cx, cy := float64(w)/2, float64(h)/2
		switch kind {
		case "grid":
			for y := 1; y < h; y += 2 {
				for x := 2; x < w; x += 4 {
					put(x, y, dim.Render("·"))
				}
			}
		case "orbit", "halo":
			radii := []float64{0.2, 0.34, 0.48}
			if kind == "halo" {
				radii = radii[:1]
			}
			glyphs := strs(n.p["glyphs"])
			gi := 0
			for ri, r := range radii {
				rx := r * float64(w)
				ry := rx * 0.42 * math.Min(1, float64(h)*2.2/float64(w))
				steps := int(rx * 1.6)
				for i := 0; i < steps; i++ {
					a := 2 * math.Pi * float64(i) / float64(steps)
					put(int(math.Round(cx+rx*math.Cos(a))), int(math.Round(cy+ry*math.Sin(a))), dim.Render("·"))
				}
				// Bodies on the ring: an accent dot, and the glyphs on the middle ring.
				body := func(deg float64, s string) {
					a := deg * math.Pi / 180
					put(int(math.Round(cx+rx*math.Cos(a))), int(math.Round(cy+ry*math.Sin(a))), s)
				}
				body(float64(40+ri*95), accent.Render("●"))
				if ri == 1 || kind == "halo" {
					for _, deg := range []float64{200, 290, 340, 110} {
						if gi < len(glyphs) {
							body(deg, c.muted(strings.ToUpper(glyphs[gi])))
							gi++
						}
					}
				}
			}
			if kind == "halo" {
				put(int(cx), int(cy), accent.Bold(true).Render("◉"))
			}
		}
	}
	out := make([]string, h)
	for y, row := range grid {
		out[y] = strings.Join(row, "")
	}
	return out
}

// ---- Notification ----

type noteAction struct{ key, label string }

func noteActions(p map[string]any) []noteAction {
	as, _ := p["actions"].([]any)
	var out []noteAction
	for _, a := range as {
		m, _ := a.(map[string]any)
		if l := str(m, "label"); l != "" {
			out = append(out, noteAction{str(m, "key"), l})
		}
	}
	return out
}

// renderNotification is a notification as the kit's toast box (TUIKit 19): who and when, the
// title (and body), and the action keys, the first highlighted. A "notification" draws its title
// bold; a "toast" is the compact one in the corner.
func renderNotification(c *Ctx, n *node, w, h int) []string {
	if dismissed := c.State.Str("/notifications/" + sessionKey(n)); dismissed != "" {
		return []string{c.muted("Dismissed.")}
	}
	bw := min(w, 72)
	if str(n.p, "variant") == "toast" {
		bw = min(w, 48)
	}
	iw := max(bw-4, 8)
	st := Status(str(n.p, "status"))
	mark := c.AgentMark(LevelLead, "")
	if _, ok := statusLook[st]; ok {
		mark = c.StatusGlyph(st)
	}
	head := mark + " " + c.bold(cmpOr(str(n.p, "from"), "Your agent"))
	if when := str(n.p, "when"); when != "" {
		head += c.muted(" · " + when)
	}
	// The workspace's parts: header (the byline), accessory (at its end), title, body, actions.
	if hd, ok := c.slotInline(n, "header", iw); ok {
		head = hd
	}
	if a, ok := c.slotInline(n, "accessory", iw/3); ok {
		head = spread(ansi.Truncate(head, max(iw-ansi.StringWidth(a)-1, 1), "…"), a, iw)
	}
	body := []string{ansi.Truncate(head, iw, "…")}
	if t, ok := c.slot(n, "title", iw, max(h/2, 1)); ok {
		body = append(body, t...)
	} else {
		title := str(n.p, "title")
		if str(n.p, "variant") != "toast" {
			title = c.bold(title)
		}
		body = append(body, wrap(title, iw)...)
	}
	if b, ok := c.slot(n, "body", iw, max(h/2, 1)); ok {
		body = append(body, b...)
	} else if b := str(n.p, "body"); b != "" {
		body = append(body, wrap(c.muted(b), iw)...)
	}
	if a, ok := c.slotInline(n, "actions", iw); ok {
		body = append(body, a)
		col := c.Theme.Border
		if c.Focus == n.id {
			col = c.Theme.Accent
		}
		return c.toneBox("", body, bw, col)
	}
	var acts []string
	for i, a := range noteActions(n.p) {
		k := cmpOr(a.key, strings.ToLower(a.label[:1]))
		if i == 0 {
			acts = append(acts, c.keyCell(k+" "+a.label, true))
			continue
		}
		acts = append(acts, c.bold(k)+" "+a.label)
	}
	acts = append(acts, c.bold("esc")+" dismiss")
	if c.Focus == n.id || len(acts) > 1 {
		body = append(body, optionRows(acts, iw)...)
	}
	col := c.Theme.Border
	if c.Focus == n.id {
		col = c.Theme.Accent
	}
	return c.toneBox("", body, bw, col)
}

// keyNotification runs an action by its key; esc dismisses the notification.
func keyNotification(c *Ctx, n *node, k string) (bool, []Action) {
	if k == "esc" {
		c.State.Set("/notifications/"+sessionKey(n), "dismissed")
		return true, c.fire(n, "dismiss")
	}
	as, _ := n.p["actions"].([]any)
	for _, a := range as {
		m, _ := a.(map[string]any)
		key := cmpOr(str(m, "key"), strings.ToLower(firstRune(str(m, "label"))))
		if key == "" || !strings.EqualFold(key, k) {
			continue
		}
		var acts []Action
		if b, ok := m["action"].(map[string]any); ok {
			if name, _ := b["action"].(string); name != "" {
				params, _ := c.resolveFor(n, b["params"]).(map[string]any)
				acts = append(acts, Action{Name: name, Params: params})
			}
		}
		return true, acts
	}
	return false, nil
}

func firstRune(s string) string {
	r, _ := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return ""
	}
	return string(r)
}

// ---- Help ----

// HelpGroup is a titled group of keys in the Help box.
type HelpGroup struct {
	Title string
	Keys  [][2]string // key, what it does
}

// DefaultHelp is the terminal's global keys (TUIKit 20), what Help shows when given no groups.
var DefaultHelp = []HelpGroup{
	{"global", [][2]string{{"ctrl+k", "palette"}, {"ctrl+h", "the void"}, {"?", "this help"}, {"q", "back / quit"}}},
	{"workspaces", [][2]string{{"1-9", "switch"}, {"tab", "focus"}, {"[ ]", "tabs"}, {"ctrl+e", "design"}}},
	{"routes", [][2]string{{"ctrl+g", "go to"}, {"esc", "close"}, {"⌫", "back"}}},
	{"decisions", [][2]string{{"1-9", "answer"}, {"0", "decline"}, {"ctrl+z", "undo"}}},
}

// HelpBox draws key groups in two columns in a box titled "keys" w wide (TUIKit 20).
func (c *Ctx) HelpBox(title string, groups []HelpGroup, w int) []string {
	return c.helpBox(title, groups, w, nil, nil)
}

// helpBox is HelpBox with a workspace's parts: header lines above the groups, and group drawing
// a group's column its own way (nil for the default).
func (c *Ctx) helpBox(title string, groups []HelpGroup, w int, header []string, group func(i int, g HelpGroup, w int) []string) []string {
	iw := max(w-4, 8)
	cw := iw / 2
	kw := 8
	for _, g := range groups {
		for _, k := range g.Keys {
			kw = max(kw, min(ansi.StringWidth(k[0])+2, 12))
		}
	}
	one := func(i int, g HelpGroup, w int) []string {
		if group != nil {
			return group(i, g, w)
		}
		out := []string{c.bold(g.Title)}
		for _, k := range g.Keys {
			key := k[0]
			pad := max(kw-ansi.StringWidth(key), 1)
			out = append(out, c.accent(key)+strings.Repeat(" ", pad)+k[1])
		}
		return out
	}
	body := append([]string(nil), header...)
	if len(header) > 0 {
		body = append(body, "")
	}
	for i := 0; i < len(groups); i += 2 {
		if i > 0 {
			body = append(body, "")
		}
		lw := cw
		if iw < 44 {
			lw = iw
		}
		l := one(i, groups[i], lw)
		var r []string
		if i+1 < len(groups) {
			r = one(i+1, groups[i+1], lw)
		}
		if iw < 44 { // narrow: one column
			body = append(body, l...)
			if len(r) > 0 {
				body = append(append(body, ""), r...)
			}
			continue
		}
		body = append(body, side([][]string{l, r}, []int{cw, iw - cw}, 0)...)
	}
	return c.toneBox(cmpOr(title, "keys"), body, w, c.Theme.Border)
}

func renderHelp(c *Ctx, n *node, w, h int) []string {
	gs, _ := n.p["groups"].([]any)
	var groups []HelpGroup
	for _, g := range gs {
		m, _ := g.(map[string]any)
		hg := HelpGroup{Title: str(m, "title")}
		ks, _ := m["keys"].([]any)
		for _, k := range ks {
			km, _ := k.(map[string]any)
			hg.Keys = append(hg.Keys, [2]string{str(km, "keys"), str(km, "label")})
		}
		groups = append(groups, hg)
	}
	if len(groups) == 0 {
		groups = DefaultHelp
	}
	if !n.hasAnySlot("header", "group") {
		return c.HelpBox(str(n.p, "title"), groups, min(w, 76))
	}
	bw := min(w, 76)
	header, _ := c.slot(n, "header", max(bw-4, 8), max(h/3, 1))
	var group func(i int, g HelpGroup, w int) []string
	if n.hasSlot("group") {
		// $item is the group as given ({title, keys: [{keys, label}]}), or the default's.
		group = func(i int, g HelpGroup, w int) []string {
			var row any
			if i < len(gs) {
				row = gs[i]
			} else {
				keys := make([]any, len(g.Keys))
				for j, k := range g.Keys {
					keys[j] = map[string]any{"keys": k[0], "label": k[1]}
				}
				row = map[string]any{"title": g.Title, "keys": keys}
			}
			l, _ := c.template(n, "group", row, i, w, max(h, 1))
			return l
		}
	}
	return c.helpBox(str(n.p, "title"), groups, bw, header, group)
}

// ---- Presence ----

// presenceColor is the lead's mark's color in a presence state.
func (c *Ctx) presenceColor(state string) lipgloss.TerminalColor {
	switch state {
	case "needs":
		return c.Theme.Needs
	case "asleep":
		return c.Theme.Muted
	}
	return c.agentColor()
}

// presenceWord is what a presence state says ("Working").
var presenceWord = map[string]string{"ready": "Ready", "listening": "Listening", "thinking": "Thinking", "working": "Working", "needs": "Needs you", "asleep": "Asleep"}

// renderPresenceStack is who's here: ◉ the lead (in its state's color), ◦ a helper each, your
// initial; then "Your agent + 2 helpers" when there's room. With no helpers given, the helpers
// are the working threads (at most three).
func renderPresenceStack(c *Ctx, n *node, w, h int) []string {
	state := cmpOr(str(n.p, "state"), "ready")
	helpers := strs(n.p["helpers"])
	if _, given := n.p["helpers"]; !given && c.Data != nil {
		for _, t := range c.Data.Threads() {
			if len(helpers) == 3 {
				break
			}
			if t.Kind != "lead" && !t.Archived && ThreadStatus(t) == StatusWorking {
				helpers = append(helpers, cmpOr(t.Title, t.ID))
			}
		}
	}
	line := c.fg(c.presenceColor(state)).Bold(true).Render("◉")
	if len(helpers) > 0 {
		line += " " + c.fg(c.agentColor()).Render(strings.Repeat("◦", len(helpers)))
	}
	if you := str(n.p, "you"); you != "" {
		line += " " + c.accent(strings.ToUpper(firstRune(you)))
	}
	label := "Your agent"
	if len(helpers) > 0 {
		label += fmt.Sprintf(" + %d helper", len(helpers))
		if len(helpers) > 1 {
			label += "s"
		}
	}
	if state != "ready" {
		label += " · " + strings.ToLower(presenceWord[state])
	}
	return []string{ansi.Truncate(line+"  "+c.muted(label), w, "…")}
}

// renderSourceChip is where something came from: [▸ ~/Developer/r-x ●], a folder (▸), a file (·)
// or a service (›), with its health (agent: connected, needs: sign in, muted: unreachable).
func renderSourceChip(c *Ctx, n *node, w, h int) []string {
	icon := map[string]string{"folder": "▸", "file": "·", "service": "›"}[str(n.p, "kind")]
	if icon == "" {
		icon = "▸"
	}
	svc := c.Theme.Service
	if svc == nil {
		svc = c.Theme.Info
	}
	iconSt := c.accent(icon)
	if str(n.p, "kind") == "service" {
		iconSt = c.fg(svc).Render(icon)
	}
	label := str(n.p, "label")
	dot := ""
	switch str(n.p, "health") {
	case "ok":
		dot = " " + c.fg(c.agentColor()).Render("●")
	case "needs":
		dot = " " + c.fg(c.Theme.Needs).Render("●")
	case "off":
		dot = " " + c.muted("●")
		label = c.muted(label)
	}
	br := c.fg(c.Theme.Border)
	room := max(w-5-ansi.StringWidth(dot), 4)
	return []string{br.Render("[") + iconSt + " " + ansi.Truncate(label, room, "…") + dot + br.Render("]")}
}

// renderAgentCursor is where an agent (or you) is working: ▲ and its label, in the agent's green
// (the lead), hollow △ (a helper) or the accent (you).
func renderAgentCursor(c *Ctx, n *node, w, h int) []string {
	label := str(n.p, "label")
	switch str(n.p, "kind") {
	case "helper":
		return []string{ansi.Truncate(c.fg(c.agentColor()).Render("△ "+label), w, "…")}
	case "you":
		return []string{ansi.Truncate(c.accent("▲ "+label), w, "…")}
	}
	return []string{ansi.Truncate(c.fg(c.agentColor()).Bold(true).Render("▲")+" "+c.fg(c.agentColor()).Render(label), w, "…")}
}

// ---- Form ----

type formOption struct{ value, label, detail string }

type formField struct {
	label, kind, bind, placeholder, value, detail string
	options                                       []formOption
}

func formFields(p map[string]any) []formField {
	fs, _ := p["fields"].([]any)
	var out []formField
	for _, f := range fs {
		m, _ := f.(map[string]any)
		ff := formField{label: str(m, "label"), kind: cmpOr(str(m, "kind"), "text"), bind: str(m, "bind"), placeholder: str(m, "placeholder"), value: str(m, "value"), detail: str(m, "detail")}
		os, _ := m["options"].([]any)
		for _, o := range os {
			om, _ := o.(map[string]any)
			ff.options = append(ff.options, formOption{str(om, "value"), cmpOr(str(om, "label"), str(om, "value")), str(om, "detail")})
		}
		out = append(out, ff)
	}
	return out
}

// formPath is where a field's value lives: its bind, else the form's own state.
func formPath(n *node, i int, f formField) string {
	if f.bind != "" {
		return f.bind
	}
	return fmt.Sprintf("/forms/%s/%d", sessionKey(n), i)
}

// formValue is a field's current value: the state's, else its own value, else a choice's first.
func (c *Ctx) formValue(n *node, i int, f formField) string {
	switch v := c.State.Get(formPath(n, i, f)).(type) {
	case string:
		return v
	case bool:
		if v {
			return "true"
		}
		return "false"
	}
	if f.value != "" {
		return f.value
	}
	if (f.kind == "segmented" || f.kind == "select") && len(f.options) > 0 {
		return f.options[0].value
	}
	return ""
}

// renderForm draws labelled rows (TUIKit 23; MessagesNew's NewThread form): the label column,
// then each field in its form, the focused row marked ›, and the buttons.
func renderForm(c *Ctx, n *node, w, h int) []string {
	fields := formFields(n.p)
	focused := c.Focus == n.id
	cur := c.Local[n.id+"#row"]
	var out []string
	if hd, ok := c.slot(n, "header", w, max(h/3, 1)); ok {
		out = append(out, hd...)
	} else if t := str(n.p, "title"); t != "" {
		out = append(out, c.bold(t), "")
	}
	lw := 8
	for _, f := range fields {
		lw = max(lw, min(ansi.StringWidth(f.label)+2, 14))
	}
	fw := min(max(w-lw-2, 8), 52)
	br := c.fg(c.Theme.Border)
	for i, f := range fields {
		v := c.formValue(n, i, f)
		here := focused && i == cur
		var cell string
		switch f.kind {
		case "segmented":
			var parts []string
			for _, o := range f.options {
				if o.value == v {
					parts = append(parts, c.keyCell(o.label, true))
				} else {
					parts = append(parts, c.muted(" "+o.label+" "))
				}
			}
			cell = strings.Join(parts, br.Render("│"))
		case "select":
			label, detail := v, ""
			for _, o := range f.options {
				if o.value == v {
					label, detail = o.label, o.detail
				}
			}
			cell = br.Render("‹") + " " + label + " " + br.Render("›")
			if detail != "" {
				cell += "  " + c.muted(detail)
			}
		case "toggle":
			box := c.muted("[ ]")
			if v == "true" {
				box = c.fg(c.agentColor()).Render("[x]")
			}
			cell = box
			if f.detail != "" {
				cell += " " + f.detail
			}
		case "readonly":
			cell = c.muted(v)
		default:
			shown := v
			if shown == "" {
				shown = c.muted(cmpOr(f.placeholder, " "))
			}
			if here {
				shown += c.accent("▏")
			}
			edge := br
			if here {
				edge = c.fg(c.Theme.Accent)
			}
			cell = edge.Render("[") + " " + fit(shown, max(fw-4, 4)) + " " + edge.Render("]")
		}
		mark := "  "
		if here {
			mark = c.accent("› ")
		}
		label := fit(c.muted(f.label), lw)
		// An item template draws the label cell, the field (with its current value) as $item.
		if l, ok := c.templateInline(n, "item", c.formItem(n, i, f), i, lw-1); ok {
			label = fit(l, lw)
		}
		out = append(out, ansi.Truncate(mark+label+cell, w, "…"))
		if f.kind != "toggle" && f.detail != "" && f.kind != "readonly" {
			out = append(out, strings.Repeat(" ", lw)+c.muted(ansi.Truncate(f.detail, fw, "…")))
		}
	}
	var buttons []string
	if s, ok := n.p["submit"].(map[string]any); ok {
		buttons = append(buttons, c.keyCell(cmpOr(str(s, "label"), "Submit"), true))
	}
	if cancel := str(n.p, "cancel"); cancel != "" {
		buttons = append(buttons, c.muted(cancel))
	}
	if a, ok := c.slotInline(n, "actions", w); ok {
		buttons = []string{a}
	}
	if len(buttons) > 0 {
		hint := ""
		if focused {
			hint = c.muted("↑↓ field · ←→ choose · space toggle · ⏎ " + strings.ToLower(cmpOr(str(mapOf(n.p["submit"]), "label"), "submit")))
		}
		out = append(out, "", ansi.Truncate(strings.Join(buttons, "  ")+"   "+hint, w, "…"))
	}
	if f, ok := c.slot(n, "footer", w, max(h-len(out), 1)); ok {
		out = append(out, f...)
	}
	return out
}

// formItem is a field as the item template's $item: the field as given, value its current value
// (a toggle's a bool), as on the web (blocks/system.tsx Field).
func (c *Ctx) formItem(n *node, i int, f formField) map[string]any {
	row := map[string]any{}
	if fs, ok := n.p["fields"].([]any); ok && i < len(fs) {
		for k, v := range mapOf(fs[i]) {
			row[k] = v
		}
	}
	if v := c.State.Get(formPath(n, i, f)); v != nil {
		row["value"] = v
	} else if f.kind == "toggle" {
		row["value"] = f.value == "true"
	} else {
		row["value"] = c.formValue(n, i, f)
	}
	return row
}

func mapOf(v any) map[string]any { m, _ := v.(map[string]any); return m }

// keyForm: ↑↓ (and tab within the form) move between rows, ←→ change a choice, space flips a
// toggle, typing fills a text field, ⏎ submits (the submit action, then on.submit), esc fires on.cancel.
func keyForm(c *Ctx, n *node, k string) (bool, []Action) {
	fields := formFields(n.p)
	if len(fields) == 0 {
		return false, nil
	}
	row := n.id + "#row"
	cur := min(c.Local[row], len(fields)-1)
	f := fields[cur]
	path := formPath(n, cur, f)
	v := c.formValue(n, cur, f)
	switch k {
	case "up":
		c.Local[row] = max(cur-1, 0)
		return true, nil
	case "down":
		c.Local[row] = min(cur+1, len(fields)-1)
		return true, nil
	case "enter":
		var acts []Action
		// The raw props: the action's $state params resolve now, not as of the last frame.
		if s := mapOf(n.el.Props["submit"]); s != nil {
			if b := mapOf(s["action"]); b != nil {
				if name, _ := b["action"].(string); name != "" {
					params, _ := c.resolveFor(n, b["params"]).(map[string]any)
					acts = append(acts, Action{Name: name, Params: params})
				}
			}
		}
		return true, append(acts, c.fire(n, "submit")...)
	case "esc":
		if acts := c.fire(n, "cancel"); len(acts) > 0 {
			return true, acts
		}
		return false, nil
	}
	switch f.kind {
	case "segmented", "select":
		if k != "left" && k != "right" && k != " " && k != "space" {
			return false, nil
		}
		i := 0
		for j, o := range f.options {
			if o.value == v {
				i = j
			}
		}
		if k == "left" {
			i--
		} else {
			i++
		}
		if len(f.options) > 0 {
			c.State.Set(path, f.options[(i+len(f.options))%len(f.options)].value)
		}
		return true, nil
	case "toggle":
		if k == " " || k == "space" || k == "left" || k == "right" {
			c.State.Set(path, v != "true")
			return true, nil
		}
		return false, nil
	case "readonly":
		return false, nil
	}
	switch {
	case k == "backspace":
		if v != "" {
			r := []rune(v)
			c.State.Set(path, string(r[:len(r)-1]))
		}
		return true, nil
	case k == "space":
		k = " "
	}
	if utf8.RuneCountInString(k) == 1 {
		c.State.Set(path, v+k)
		return true, nil
	}
	return false, nil
}

// ---- Toasts (the route overlay's and the host's) ----

// ToastBox is a toast in the kit's toast box (TUIKit 19), w wide: who and when, the text, the
// action keys (the first highlighted). Hosts put it at the bottom right.
func (c *Ctx) ToastBox(who, when, text string, status Status, actions [][2]string, w int) []string {
	iw := max(w-4, 8)
	mark := c.AgentMark(LevelLead, "")
	if _, ok := statusLook[status]; ok {
		mark = c.StatusGlyph(status)
	}
	head := mark + " " + c.bold(cmpOr(who, "lead"))
	if when != "" {
		head += c.muted(" · " + when)
	}
	body := []string{ansi.Truncate(head, iw, "…")}
	body = append(body, wrap(text, iw)...)
	var acts []string
	for i, a := range actions {
		if i == 0 {
			acts = append(acts, c.keyCell(a[0]+" "+a[1], true))
			continue
		}
		acts = append(acts, c.bold(a[0])+" "+a[1])
	}
	if len(acts) > 0 {
		body = append(body, optionRows(acts, iw)...)
	}
	return c.toneBox("", body, w, c.Theme.Border)
}
