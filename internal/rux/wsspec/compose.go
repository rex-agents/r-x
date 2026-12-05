package wsspec

// Asking the agent for a design, as the web app does (web/src/shell/compose.ts and the
// applyComposed step in web/src/app/store.ts), so the terminal can run the same composer: the
// system prompt is guide.json's guide (the browser's systemPrompt(), verbatim), the request is
// the current setup plus the workspace on screen and the scope, and the answer is repaired the
// same way: unknown blocks dropped, bad props removed, layouts fixed up.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/rex-agents/r-x/internal/rux/wsdata"
)

// Setup is what the composer answers: a summary, a scope, a theme and workspaces.
type Setup struct {
	Summary    string          `json:"summary,omitempty"`
	Scope      string          `json:"scope,omitempty"` // workspace (default), all or bar
	Theme      json.RawMessage `json:"theme,omitempty"`
	Workspaces []Workspace     `json:"workspaces"`
}

// ComposePrompt is the request as the agent reads it (compose.ts composePrompt), with scope
// "auto": the agent decides from the words. note is extra context about where the person is,
// such as that they're in the terminal.
func ComposePrompt(prompt string, current *Doc, active, note string) string {
	if current == nil || len(current.Workspaces) == 0 {
		return strings.TrimSpace(note + "\n\nThe person's request: " + prompt)
	}
	cur := struct {
		Summary    string          `json:"summary,omitempty"`
		Theme      json.RawMessage `json:"theme,omitempty"`
		Workspaces []Workspace     `json:"workspaces"`
	}{current.Summary, current.Theme, make([]Workspace, len(current.Workspaces))}
	for i, w := range current.Workspaces {
		w.ID = ""
		cur.Workspaces[i] = w
	}
	b, _ := json.Marshal(cur)
	where := ""
	if active != "" {
		where = fmt.Sprintf("The person is looking at the workspace %q.", active)
	}
	act := active
	if act == "" {
		act = "the current workspace"
	}
	rule := fmt.Sprintf(`Decide the scope from their words: "workspace" (only %q) unless they explicitly ask for every workspace / the whole app ("all") or for the top bar ("bar").`, act)
	return fmt.Sprintf("The person's current interface:\n%s\n\n%s\n%s\n%s\n\nTheir request: %s", b, where, note, rule, prompt)
}

var fenced = regexp.MustCompile("(?s)```(?:json)?\\s*(.*?)```")

// ExtractJSON finds the JSON object in the agent's text (fenced or bare).
func ExtractJSON(text string) (json.RawMessage, error) {
	body := text
	if m := fenced.FindStringSubmatch(text); m != nil {
		body = m[1]
	}
	a, b := strings.Index(body, "{"), strings.LastIndex(body, "}")
	if a < 0 || b <= a {
		return nil, errors.New("the agent didn't return JSON")
	}
	raw := json.RawMessage(body[a : b+1])
	if !json.Valid(raw) {
		return nil, errors.New("the agent's JSON doesn't parse")
	}
	return raw, nil
}

// RepairSpec drops unknown blocks and invalid props from a spec, recording what was removed
// (compose.ts repairSpec). It returns false when nothing usable is left.
func RepairSpec(s Spec, where string, g *Guide, problems *[]string) (Spec, bool) {
	out := Spec{Root: s.Root, Elements: map[string]Element{}}
	keys := make([]string, 0, len(s.Elements))
	for k := range s.Elements {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		el := s.Elements[k]
		if !g.Known(el.Type) {
			*problems = append(*problems, fmt.Sprintf("%s: %q isn't a block; removed it", where, el.Type))
			continue
		}
		props, removed, ok := g.CleanProps(el)
		for _, r := range removed {
			*problems = append(*problems, fmt.Sprintf("%s: %s; removed it", where, r))
		}
		if !ok {
			*problems = append(*problems, fmt.Sprintf("%s: %s is missing required props; removed it", where, el.Type))
			continue
		}
		el.Props = props
		out.Elements[k] = el
	}
	for k, el := range out.Elements {
		kids := el.Children[:0:0]
		for _, c := range el.Children {
			if _, ok := out.Elements[c]; ok && c != k {
				kids = append(kids, c)
			}
		}
		el.Children = kids
		for name, keys := range el.Slots {
			in := keys[:0:0]
			for _, c := range keys {
				if _, ok := out.Elements[c]; ok && c != k {
					in = append(in, c)
				}
			}
			el.Slots[name] = in
		}
		out.Elements[k] = el
	}
	if _, ok := out.Elements[out.Root]; !ok {
		*problems = append(*problems, where+": its root element was removed")
		return out, false
	}
	return out, true
}

// RepairLayout keeps only the panels that exist (compose.ts repairLayout).
func RepairLayout(n Layout, have map[string]bool) (Layout, bool) {
	switch {
	case n.Panel != "":
		return n, have[n.Panel]
	case len(n.Tabs) > 0:
		var tabs []string
		for _, t := range n.Tabs {
			if have[t] {
				tabs = append(tabs, t)
			}
		}
		return Layout{Tabs: tabs}, len(tabs) > 0
	}
	var kids []Layout
	var sizes []float64
	for i, c := range n.Children {
		if k, ok := RepairLayout(c, have); ok {
			kids = append(kids, k)
			if len(n.Sizes) == len(n.Children) {
				sizes = append(sizes, n.Sizes[i])
			}
		}
	}
	switch len(kids) {
	case 0:
		return Layout{}, false
	case 1:
		return kids[0], true
	}
	split := n.Split
	if split != "column" {
		split = "row"
	}
	return Layout{Split: split, Sizes: sizes, Children: kids}, true
}

// ParseSetup parses and repairs the agent's text into a Setup (compose.ts parseSetup).
func ParseSetup(text string, g *Guide) (Setup, []string, error) {
	raw, err := ExtractJSON(text)
	if err != nil {
		return Setup{}, nil, err
	}
	// Blocks that are presets now (Fleet, Pulse, AgentMap…) become their sources and plain blocks.
	if g != nil && len(g.Legacy) > 0 {
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) == nil && m["workspaces"] != nil {
			m["workspaces"] = wsdata.ExpandWorkspacesJSON(m["workspaces"], g.Legacy)
			raw, _ = json.Marshal(m)
		}
	}
	var in Setup
	if err := json.Unmarshal(raw, &in); err != nil {
		return Setup{}, nil, fmt.Errorf("the answer isn't a setup: %v", err)
	}
	if in.Scope != "" && !slices.Contains([]string{"workspace", "all", "bar"}, in.Scope) {
		return Setup{}, nil, fmt.Errorf("scope %q isn't workspace, all or bar", in.Scope)
	}
	if len(in.Workspaces) > 12 {
		return Setup{}, nil, errors.New("workspaces: give at most 12")
	}
	var problems []string
	out := Setup{Summary: in.Summary, Scope: in.Scope, Theme: in.Theme}
	for _, w := range in.Workspaces {
		if strings.TrimSpace(w.Name) == "" {
			problems = append(problems, "a workspace without a name; skipped it")
			continue
		}
		panels := map[string]Panel{}
		for _, pid := range sortedKeys(w.Panels) {
			p := w.Panels[pid]
			if s, ok := RepairSpec(p.Spec, w.Name+" › "+cmpOr(p.Title, pid), g, &problems); ok {
				p.Spec = s
				panels[pid] = p
			}
		}
		have := map[string]bool{}
		for k := range panels {
			have[k] = true
		}
		var adapt map[string]Variant
		for _, d := range Devices {
			v, ok := w.Adapt[d]
			if !ok {
				continue
			}
			vp := map[string]Panel{}
			for _, pid := range sortedKeys(v.Panels) {
				p := v.Panels[pid]
				if s, ok := RepairSpec(p.Spec, w.Name+" › "+d+" › "+cmpOr(p.Title, pid), g, &problems); ok {
					p.Spec = s
					vp[pid] = p
				}
			}
			vhave := map[string]bool{}
			for k := range have {
				vhave[k] = true
			}
			for k := range vp {
				vhave[k] = true
			}
			nv := Variant{Theme: v.Theme}
			if len(vp) > 0 {
				nv.Panels = vp
			}
			if v.Layout != nil {
				if l, ok := RepairLayout(*v.Layout, vhave); ok {
					nv.Layout = &l
				} else {
					problems = append(problems, fmt.Sprintf("%s › %s: its layout named no panels that exist; used the base layout", w.Name, d))
				}
			}
			if nv.Layout != nil || nv.Panels != nil || len(nv.Theme) > 0 {
				if adapt == nil {
					adapt = map[string]Variant{}
				}
				adapt[d] = nv
			}
		}
		layout, ok := RepairLayout(w.Layout, have)
		placed := map[string]bool{}
		if ok {
			for _, p := range layout.Panels() {
				placed[p] = true
			}
		}
		var missing []string
		for _, k := range sortedKeys(panels) {
			if !placed[k] {
				missing = append(missing, k)
			}
		}
		if len(missing) > 0 {
			problems = append(problems, fmt.Sprintf("%s: %d panel(s) weren't in the layout; added them as tabs", w.Name, len(missing)))
			if ok {
				layout = Layout{Split: "row", Children: []Layout{layout, {Tabs: missing}}}
			} else {
				layout, ok = Layout{Tabs: missing}, true
			}
		}
		if !ok || len(panels) == 0 {
			problems = append(problems, w.Name+": nothing valid left; skipped it")
			continue
		}
		routes, overlays := RepairRoutes(w, panels, g, &problems) // routes.go
		nw := Workspace{Name: w.Name, Chrome: w.Chrome, Layout: layout, Panels: panels, Theme: w.Theme, Adapt: adapt, Routes: routes, Overlays: overlays}
		// Data sources (internal/rux/wsdata): keep the ones that can run; say what the specs read that isn't there.
		if g != nil && len(w.Sources) > 0 {
			nw.Sources = g.Data.Repair(w.Sources, w.Name, &problems)
		}
		if g != nil && g.Data != nil {
			problems = append(problems, g.Data.CheckRefs(w.Name, map[string]any{"panels": nw.Panels, "adapt": nw.Adapt, "routes": nw.Routes, "overlays": nw.Overlays}, nw.Sources)...)
		}
		if nw.Chrome != "" && !slices.Contains(Chromes, nw.Chrome) {
			problems = append(problems, fmt.Sprintf("%s: chrome %q isn't app or none; used the default", w.Name, nw.Chrome))
			nw.Chrome = ""
		}
		// A workspace that draws its own header or rail fills the screen, unless the agent said otherwise.
		if nw.Chrome == "" && nw.DrawsOwnChrome() {
			nw.Chrome = "none"
		}
		out.Workspaces = append(out.Workspaces, nw)
	}
	if len(out.Workspaces) == 0 && len(out.Theme) == 0 {
		return out, problems, fmt.Errorf("none of the workspaces had valid panels\n%s", strings.Join(first(problems, 6), "\n"))
	}
	return out, problems, nil
}

// ApplyComposed applies the composer's answer within its scope (store.ts applyComposed):
//   - "workspace" (the default): only the workspace on screen changes; a top-level theme becomes
//     its own theme, so the other workspaces keep their look. New workspaces are added.
//   - "all": the whole interface is replaced.
//   - "bar": only the app theme changes; workspaces that followed it keep their current look.
//
// newID makes ids for new workspaces. It returns the new document and whether anything changed.
func ApplyComposed(cur Doc, s Setup, active string, newID func() string) (Doc, bool) {
	scope := cmpOr(s.Scope, "workspace")
	ci := -1
	for i, w := range cur.Workspaces {
		if w.ID == active || (ci < 0 && w.Name == active) {
			ci = i
		}
	}
	if ci < 0 && active != "" && len(cur.Workspaces) > 0 && scope == "workspace" && len(s.Workspaces) > 0 {
		// A named workspace that doesn't exist yet (rux tui-next NAME): add it under that name.
		out := cur
		out.Workspaces = append([]Workspace{}, cur.Workspaces...)
		if s.Summary != "" {
			out.Summary = s.Summary
		}
		for i, w := range s.Workspaces {
			if i == 0 {
				w.Name = active
			}
			if len(w.Theme) == 0 && i == 0 {
				w.Theme = s.Theme
			}
			dup := false
			for _, x := range cur.Workspaces {
				dup = dup || x.Name == w.Name
			}
			if !dup {
				w.ID = newID()
				out.Workspaces = append(out.Workspaces, w)
			}
		}
		return out, len(out.Workspaces) > len(cur.Workspaces)
	}
	if ci < 0 && len(cur.Workspaces) > 0 {
		ci = 0
	}
	out := cur
	out.Workspaces = append([]Workspace{}, cur.Workspaces...)
	if s.Summary != "" {
		out.Summary = s.Summary
	}
	if (scope == "all" || ci < 0) && len(s.Workspaces) == 0 {
		if len(s.Theme) == 0 {
			return cur, false
		}
		out.Theme = s.Theme
		for i := range out.Workspaces {
			out.Workspaces[i].Theme = nil
		}
		return out, true
	}
	if scope == "all" || ci < 0 {
		if len(s.Theme) > 0 {
			out.Theme = s.Theme
		}
		out.Workspaces = nil
		for _, w := range s.Workspaces {
			w.ID = newID()
			out.Workspaces = append(out.Workspaces, w)
		}
		out.Layouts, out.Splits = nil, nil
		return out, true
	}
	if scope == "bar" {
		if len(s.Theme) == 0 {
			return cur, false
		}
		for i := range out.Workspaces {
			if len(out.Workspaces[i].Theme) == 0 {
				out.Workspaces[i].Theme = cur.Theme
			}
		}
		out.Theme = s.Theme
		return out, true
	}
	c := cur.Workspaces[ci]
	exists := func(name string) bool {
		for _, w := range cur.Workspaces {
			if w.Name == name {
				return true
			}
		}
		return false
	}
	mine := -1
	for i, w := range s.Workspaces {
		if w.Name == c.Name {
			mine = i
			break
		}
	}
	if mine < 0 {
		for i, w := range s.Workspaces {
			if !exists(w.Name) {
				mine = i
				break
			}
		}
	}
	if mine < 0 && len(s.Workspaces) > 0 {
		mine = 0
	}
	changed := false
	if mine >= 0 {
		n := s.Workspaces[mine]
		n.ID = c.ID
		if len(n.Theme) == 0 {
			n.Theme = cmpRaw(s.Theme, c.Theme)
		}
		if !sameShape(n, c) && out.Layouts != nil {
			layouts := map[string]json.RawMessage{}
			for k, v := range out.Layouts {
				if k != c.ID && !strings.HasPrefix(k, c.ID+"@") {
					layouts[k] = v
				}
			}
			out.Layouts = layouts
		}
		out.Workspaces[ci] = n
		changed = true
	} else if len(s.Theme) > 0 {
		out.Workspaces[ci].Theme = s.Theme
		changed = true
	}
	for i, w := range s.Workspaces {
		if i != mine && !exists(w.Name) {
			w.ID = newID()
			out.Workspaces = append(out.Workspaces, w)
			changed = true
		}
	}
	if !changed {
		return cur, false
	}
	return out, true
}

func sameShape(a, b Workspace) bool {
	x, _ := json.Marshal([]any{a.Layout, a.Panels, a.Adapt, a.Routes, a.Overlays})
	y, _ := json.Marshal([]any{b.Layout, b.Panels, b.Adapt, b.Routes, b.Overlays})
	return string(x) == string(y)
}

// MergeTheme layers theme specs, later ones winning group by group and dial by dial
// (ds/theme.ts mergeTheme). A layer that sets a background starts a new palette.
func MergeTheme(specs ...json.RawMessage) map[string]any {
	out := map[string]any{}
	lastBG := map[string]any(nil)
	for _, raw := range specs {
		var s map[string]any
		if len(raw) == 0 || json.Unmarshal(raw, &s) != nil {
			continue
		}
		for k, v := range s {
			if v == nil {
				continue
			}
			m, isObj := v.(map[string]any)
			switch {
			case k == "colors" && isObj && m["background"] != nil:
				out[k] = copyMap(m)
				lastBG = s
			case isObj:
				cur, _ := out[k].(map[string]any)
				n := copyMap(cur)
				for kk, vv := range m {
					n[kk] = vv
				}
				out[k] = n
			default:
				out[k] = v
			}
		}
	}
	if lastBG != nil && lastBG["mode"] == nil {
		delete(out, "mode")
	}
	return out
}

func copyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func first(xs []string, n int) []string {
	if len(xs) > n {
		return xs[:n]
	}
	return xs
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func cmpRaw(a, b json.RawMessage) json.RawMessage {
	if len(a) > 0 {
		return a
	}
	return b
}
