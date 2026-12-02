package sim

// Refs for the screen as text. The helper returns elements; rux numbers them @e1, @e2… so an
// agent can say "tap @e3", and keeps the numbers stable from one snapshot to the next: an element
// that is still there (same role, identifier and label) keeps its ref, and refs are never reused
// for something else on the same device. A ref that's gone is an error, not a tap on whatever
// took its place.

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// interactiveRoles are roles an agent acts on.
var interactiveRoles = map[string]bool{
	"button": true, "textfield": true, "securetextfield": true, "searchfield": true, "textview": true,
	"checkbox": true, "switch": true, "toggle": true, "slider": true, "stepper": true, "picker": true,
	"link": true, "cell": true, "tab": true, "menuitem": true, "segment": true, "segmented": true, "key": true,
}

// Interactive reports whether an agent would act on the element.
func (e Element) Interactive() bool { return interactiveRoles[strings.ToLower(e.Role)] }

// Listed reports whether the element is worth a line: interactive, or it says something.
func (e Element) Listed() bool {
	return e.Interactive() || e.Label != "" || e.Value != "" || e.Identifier != ""
}

func (e Element) key() string {
	return strings.ToLower(e.Role) + "\x00" + e.Identifier + "\x00" + e.Label
}

// State is what rux remembers of a device's last snapshot.
type State struct {
	Device   string    `json:"device"`
	App      App       `json:"app"`
	Size     Size      `json:"size"`
	Next     int       `json:"next"` // the next ref number
	Elements []Element `json:"elements"`
}

// Ref finds an element by its ref ("@e3" or "e3").
func (s *State) Ref(ref string) (Element, bool) {
	ref = "@" + strings.TrimPrefix(ref, "@")
	for _, e := range s.Elements {
		if e.Ref == ref {
			return e, true
		}
	}
	return Element{}, false
}

// Change is one element that is still there but differs.
type Change struct {
	Before, After Element
}

// Diff is how a snapshot differs from the one before it.
type Diff struct {
	First      bool // there was no snapshot before
	AppChanged bool
	PrevApp    App
	Added      []Element
	Removed    []Element
	Changed    []Change
}

// Empty reports whether nothing changed.
func (d Diff) Empty() bool {
	return !d.First && !d.AppChanged && len(d.Added) == 0 && len(d.Removed) == 0 && len(d.Changed) == 0
}

// Assign numbers the snapshot's listed elements, reusing prev's refs for elements still on
// screen, and returns the new state and the diff. prev may be nil.
func Assign(prev *State, device string, snap Snapshot) (State, Diff) {
	st := State{Device: device, App: snap.App, Size: snap.Size, Next: 1}
	var d Diff
	var old []Element
	if prev != nil && prev.Device == device {
		st.Next = max(prev.Next, 1)
		old = prev.Elements
		d.PrevApp = prev.App
		d.AppChanged = prev.App.Bundle != snap.App.Bundle
	} else {
		d.First = true
	}
	used := make([]bool, len(old))
	for _, e := range snap.Elements {
		if !e.Listed() {
			continue
		}
		// The nearest unused element with the same key keeps its ref.
		best, bestDist := -1, math.Inf(1)
		for i, o := range old {
			if used[i] || o.key() != e.key() {
				continue
			}
			if dist := math.Hypot(o.Frame.X-e.Frame.X, o.Frame.Y-e.Frame.Y); dist < bestDist {
				best, bestDist = i, dist
			}
		}
		if best >= 0 {
			used[best] = true
			e.Ref = old[best].Ref
			if changed(old[best], e) {
				d.Changed = append(d.Changed, Change{Before: old[best], After: e})
			}
		} else {
			e.Ref = fmt.Sprintf("@e%d", st.Next)
			st.Next++
			if !d.First {
				d.Added = append(d.Added, e)
			}
		}
		st.Elements = append(st.Elements, e)
	}
	for i, o := range old {
		if !used[i] {
			d.Removed = append(d.Removed, o)
		}
	}
	return st, d
}

func changed(a, b Element) bool {
	return a.Value != b.Value || a.IsEnabled() != b.IsEnabled() || a.Selected != b.Selected || moved(a.Frame, b.Frame)
}

func moved(a, b Rect) bool {
	return math.Abs(a.X-b.X) > 1 || math.Abs(a.Y-b.Y) > 1 || math.Abs(a.W-b.W) > 1 || math.Abs(a.H-b.H) > 1
}

// At is the innermost listed element of the state under the point, if any.
func (s *State) At(x, y float64) (Element, bool) {
	return ElementAt(s.Elements, x, y)
}

// ElementAt is the innermost element under the point: the deepest, then the smallest.
func ElementAt(els []Element, x, y float64) (Element, bool) {
	var hits []Element
	for _, e := range els {
		if e.Frame.W > 0 && e.Frame.H > 0 && e.Frame.Contains(x, y) {
			hits = append(hits, e)
		}
	}
	if len(hits) == 0 {
		return Element{}, false
	}
	slices.SortStableFunc(hits, func(a, b Element) int {
		if a.Depth != b.Depth {
			return b.Depth - a.Depth
		}
		return int(a.Frame.W*a.Frame.H - b.Frame.W*b.Frame.H)
	})
	return hits[0], true
}

// Line is one element as a line of text: `@e3 button "General" (at 60,900 1086x132)`.
func (e Element) Line() string {
	var b strings.Builder
	if e.Ref != "" {
		b.WriteString(e.Ref + " ")
	}
	b.WriteString(cmpOr(e.Role, "element"))
	if e.Label != "" {
		fmt.Fprintf(&b, " %q", e.Label)
	}
	if e.Value != "" && e.Value != e.Label {
		fmt.Fprintf(&b, " value=%q", truncate(e.Value, 120))
	}
	if e.Identifier != "" {
		fmt.Fprintf(&b, " id=%s", e.Identifier)
	}
	if !e.IsEnabled() {
		b.WriteString(" disabled")
	}
	if e.Selected {
		b.WriteString(" selected")
	}
	fmt.Fprintf(&b, " (at %.0f,%.0f %.0fx%.0f)", e.Frame.X, e.Frame.Y, e.Frame.W, e.Frame.H)
	return b.String()
}

// Text is the state as an agent reads it: the app, then each element indented by depth.
func (s *State) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s), screen %dx%d px\n", cmpOr(s.App.Name, "?"), cmpOr(s.App.Bundle, "?"), s.Size.W, s.Size.H)
	if len(s.Elements) == 0 {
		b.WriteString("(no accessibility elements on screen)\n")
		return b.String()
	}
	base := math.MaxInt
	for _, e := range s.Elements {
		base = min(base, e.Depth)
	}
	for _, e := range s.Elements {
		b.WriteString(strings.Repeat("  ", min(e.Depth-base, 8)))
		b.WriteString(e.Line())
		b.WriteByte('\n')
	}
	return b.String()
}

// Text is the diff as lines: "+ new", "- gone", "~ changed". Empty for a first snapshot.
func (d Diff) Text(app App) string {
	if d.First {
		return ""
	}
	var b strings.Builder
	if d.AppChanged {
		fmt.Fprintf(&b, "the app changed: %s (%s), was %s (%s)\n", cmpOr(app.Name, "?"), app.Bundle, cmpOr(d.PrevApp.Name, "?"), d.PrevApp.Bundle)
	}
	if d.Empty() {
		return "no changes since the last snapshot\n"
	}
	fmt.Fprintf(&b, "since the last snapshot: %d new, %d gone, %d changed\n", len(d.Added), len(d.Removed), len(d.Changed))
	for _, e := range d.Added {
		b.WriteString("+ " + e.Line() + "\n")
	}
	for _, e := range d.Removed {
		b.WriteString("- " + e.Line() + "\n")
	}
	for _, c := range d.Changed {
		b.WriteString("~ " + c.After.Line())
		var what []string
		if c.Before.Value != c.After.Value {
			what = append(what, fmt.Sprintf("value was %q", truncate(c.Before.Value, 60)))
		}
		if c.Before.IsEnabled() != c.After.IsEnabled() {
			what = append(what, map[bool]string{true: "was disabled", false: "was enabled"}[c.After.IsEnabled()])
		}
		if c.Before.Selected != c.After.Selected {
			what = append(what, map[bool]string{true: "was not selected", false: "was selected"}[c.After.Selected])
		}
		if moved(c.Before.Frame, c.After.Frame) {
			what = append(what, fmt.Sprintf("moved from %.0f,%.0f %.0fx%.0f", c.Before.Frame.X, c.Before.Frame.Y, c.Before.Frame.W, c.Before.Frame.H))
		}
		b.WriteString(": " + strings.Join(what, ", ") + "\n")
	}
	return b.String()
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
