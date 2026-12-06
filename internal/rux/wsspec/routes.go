package wsspec

// Workspaces as trees of routes (the workspace document v2; web/src/shell/routes.ts is the
// reference). A workspace's layout and panels are its "/" route; Routes adds more ("/t/:thread",
// "/t/:thread/files", "/new"), each a scene spec or a layout of panels with its own backdrop,
// theme and overlays, inheriting what it doesn't name from its parent. A route presented as a
// dialog, sheet, drawer or popover opens over the route under it. Overlays (dialog, sheet,
// popover, drawer, toast, menu) are catalog-block specs.

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Route is one route of a workspace.
type Route struct {
	Title    string           `json:"title,omitempty"`
	Present  string           `json:"present,omitempty"` // page (default), dialog, sheet, drawer, popover
	Over     string           `json:"over,omitempty"`    // the route a presented route opens over (default: its parent)
	Scene    *Spec            `json:"scene,omitempty"`
	Layout   *Layout          `json:"layout,omitempty"`
	Panels   map[string]Panel `json:"panels,omitempty"`
	Backdrop *Spec            `json:"backdrop,omitempty"`
	Theme    json.RawMessage  `json:"theme,omitempty"`
	Overlays Overlays         `json:"overlays,omitempty"`
}

// Overlay is something a workspace or route draws over its surface.
type Overlay struct {
	Kind   string `json:"kind"` // dialog, sheet, popover, drawer, toast, menu
	Title  string `json:"title"`
	Spec   Spec   `json:"spec"`
	Anchor string `json:"anchor,omitempty"` // center, top, bottom, start, end
	Size   string `json:"size,omitempty"`   // fit, wide, full
}

// Routes are a workspace's routes by path. Reading them is lenient: a route that doesn't parse
// is left out rather than failing the whole document (the server reports it to whoever wrote it).
type Routes map[string]Route

func (r *Routes) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		*r = nil
		return nil
	}
	out := Routes{}
	for k, v := range raw {
		var x Route
		if json.Unmarshal(v, &x) == nil {
			out[k] = x
		}
	}
	*r = out
	return nil
}

// Overlays are overlays by id, read as leniently as Routes.
type Overlays map[string]Overlay

func (o *Overlays) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		*o = nil
		return nil
	}
	out := Overlays{}
	for k, v := range raw {
		var x Overlay
		if json.Unmarshal(v, &x) == nil {
			out[k] = x
		}
	}
	*o = out
	return nil
}

var (
	paramSeg  = regexp.MustCompile(`^:[A-Za-z][A-Za-z0-9]*$`)
	staticSeg = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	// Presents are how a route can open; OverlayKinds what an overlay can be.
	Presents     = []string{"page", "dialog", "sheet", "drawer", "popover"}
	OverlayKinds = []string{"dialog", "sheet", "popover", "drawer", "toast", "menu"}
)

// ValidPattern reports whether p is "/" or segments of lowercase words and :params.
func ValidPattern(p string) bool {
	if p == "/" {
		return true
	}
	if !strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") {
		return false
	}
	segs := strings.Split(p[1:], "/")
	seen := map[string]bool{}
	for _, s := range segs {
		switch {
		case paramSeg.MatchString(s):
			if seen[s] {
				return false
			}
			seen[s] = true
		case !staticSeg.MatchString(s):
			return false
		}
	}
	return len(segs) <= 6
}

func segments(p string) []string {
	var out []string
	for _, s := range strings.Split(strings.Trim(p, "/"), "/") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Patterns are a workspace's route patterns, "/" first, then the rest sorted.
func (w Workspace) Patterns() []string {
	out := []string{"/"}
	for _, p := range sortedKeys(w.Routes) {
		if p != "/" && ValidPattern(p) {
			out = append(out, p)
		}
	}
	return out
}

// Routed reports whether a workspace has routes beyond "/".
func (w Workspace) Routed() bool { return len(w.Patterns()) > 1 }

// MatchPattern matches a path against a pattern, returning its params.
func MatchPattern(pattern, path string) (map[string]string, bool) {
	ps, xs := segments(pattern), segments(path)
	if len(ps) != len(xs) {
		return nil, false
	}
	out := map[string]string{}
	for i := range ps {
		if strings.HasPrefix(ps[i], ":") {
			v, err := url.PathUnescape(xs[i])
			if err != nil {
				v = xs[i]
			}
			out[ps[i][1:]] = v
		} else if ps[i] != xs[i] {
			return nil, false
		}
	}
	return out, true
}

// Match is the route a path opens: static segments beat params ("/t/new" before "/t/:thread").
func (w Workspace) Match(path string) (pattern string, params map[string]string, ok bool) {
	best := -1
	for _, p := range w.Patterns() {
		m, hit := MatchPattern(p, path)
		if !hit {
			continue
		}
		rank := 0
		for i, s := range segments(p) {
			if !strings.HasPrefix(s, ":") {
				rank += 1 << (8 - i)
			}
		}
		if rank > best {
			best, pattern, params, ok = rank, p, m, true
		}
	}
	return
}

// FillPath fills a pattern's params; false when one is missing.
func FillPath(pattern string, params map[string]string) (string, bool) {
	var out []string
	for _, s := range segments(pattern) {
		if !strings.HasPrefix(s, ":") {
			out = append(out, s)
			continue
		}
		v := params[s[1:]]
		if v == "" {
			return "", false
		}
		out = append(out, url.PathEscape(v))
	}
	return "/" + strings.Join(out, "/"), true
}

// ParentPattern is the pattern one level up ("" for "/").
func ParentPattern(p string) string {
	if p == "/" {
		return ""
	}
	s := segments(p)
	if len(s) <= 1 {
		return "/"
	}
	return "/" + strings.Join(s[:len(s)-1], "/")
}

// Chain is the routes a route inherits from, "/" first, ending with itself.
func (w Workspace) Chain(pattern string) []string {
	have := map[string]bool{}
	for _, p := range w.Patterns() {
		have[p] = true
	}
	var out []string
	for p := pattern; p != ""; p = ParentPattern(p) {
		if have[p] {
			out = append([]string{p}, out...)
		}
	}
	if len(out) == 0 || out[0] != "/" {
		out = append([]string{"/"}, out...)
	}
	return out
}

func isPage(r Route) bool { return r.Present == "" || r.Present == "page" }

// Surface is what a route draws as its main layer: the workspace as it is (Base, the "/" route
// with its per-device designs), one scene spec, or a route's layout of panels.
type Surface struct {
	Base   bool
	Scene  *Spec
	Layout Layout
	Panels map[string]Panel
	From   string // the route that designed it
}

// Resolved is a path resolved in a workspace.
type Resolved struct {
	Path, Pattern, Title string
	Params               map[string]string
	Present              string // page, dialog, sheet, drawer or popover
	Surface              Surface
	Content              *Panel    // a presented route's own content, drawn as Present over Under
	Under                *Resolved // the route a presented route opens over
	Overlays             map[string]Overlay
	Themes               []json.RawMessage // the routes' themes, root first (over the workspace's)
	Backdrop             *Spec
	Chain                []string
}

func (w Workspace) titleOf(p string) string {
	if r, ok := w.Routes[p]; ok && r.Title != "" {
		return r.Title
	}
	if p == "/" {
		return w.Name
	}
	s := segments(p)
	for i := len(s) - 1; i >= 0; i-- {
		if !strings.HasPrefix(s[i], ":") {
			return s[i]
		}
	}
	return w.Name
}

func (w Workspace) surfaceOf(chain []string) Surface {
	pool := map[string]Panel{}
	for k, p := range w.Panels {
		pool[k] = p
	}
	for _, p := range chain {
		for k, pp := range w.Routes[p].Panels {
			pool[k] = pp
		}
	}
	for i := len(chain) - 1; i >= 0; i-- {
		r, ok := w.Routes[chain[i]]
		if !ok || !isPage(r) {
			continue
		}
		if r.Scene != nil {
			return Surface{Scene: r.Scene, From: chain[i]}
		}
		if r.Layout != nil {
			panels := map[string]Panel{}
			for _, id := range r.Layout.Panels() {
				if p, ok := pool[id]; ok {
					panels[id] = p
				}
			}
			if len(panels) > 0 {
				return Surface{Layout: *r.Layout, Panels: panels, From: chain[i]}
			}
		}
	}
	return Surface{Base: true, Layout: w.Layout, Panels: w.Panels, From: "/"}
}

// Resolve resolves a path: the route it matches (an unknown path is "/"), its params, its
// surface, what it inherits, and for a presented route the route under it.
func (w Workspace) Resolve(path string) Resolved { return w.resolve(path, 0) }

func (w Workspace) resolve(path string, depth int) Resolved {
	pattern, params, ok := w.Match(path)
	if !ok {
		pattern, params = "/", map[string]string{}
	}
	chain := w.Chain(pattern)
	out := Resolved{Pattern: pattern, Params: params, Title: w.titleOf(pattern), Present: "page", Chain: chain, Overlays: map[string]Overlay{}}
	out.Path, _ = FillPath(pattern, params)
	for k, o := range w.Overlays {
		out.Overlays[k] = o
	}
	for _, p := range chain {
		r, ok := w.Routes[p]
		if !ok {
			continue
		}
		for k, o := range r.Overlays {
			out.Overlays[k] = o
		}
		if len(r.Theme) > 0 {
			out.Themes = append(out.Themes, r.Theme)
		}
		if r.Backdrop != nil {
			out.Backdrop = r.Backdrop
		}
	}
	out.Surface = w.surfaceOf(chain)
	own, has := w.Routes[pattern]
	if has && pattern != "/" && !isPage(own) && own.Scene != nil && depth < 4 {
		out.Present = own.Present
		over := ""
		if own.Over != "" && own.Over != pattern && slices.Contains(w.Patterns(), own.Over) {
			over = own.Over
		}
		for p := ParentPattern(pattern); over == "" && p != ""; p = ParentPattern(p) {
			if r, ok := w.Routes[p]; p == "/" || (ok && isPage(r)) {
				over = p
			}
		}
		up, ok := FillPath(over, params)
		if !ok {
			up = "/"
		}
		under := w.resolve(up, depth+1)
		out.Under = &under
		out.Surface = under.Surface
		out.Content = &Panel{Title: out.Title, Spec: *own.Scene}
		merged := map[string]Overlay{}
		for k, o := range under.Overlays {
			merged[k] = o
		}
		for k, o := range out.Overlays {
			merged[k] = o
		}
		out.Overlays = merged
		if out.Backdrop == nil {
			out.Backdrop = under.Backdrop
		}
	}
	return out
}

// Back is where Back goes from a resolved route: the route under a presented one, else the
// nearest route above it; "" at "/".
func (w Workspace) Back(r Resolved) string {
	if r.Under != nil {
		return r.Under.Path
	}
	for p := ParentPattern(r.Pattern); p != ""; p = ParentPattern(p) {
		if _, ok := w.Routes[p]; ok || p == "/" {
			if s, ok := FillPath(p, r.Params); ok {
				return s
			}
			return "/"
		}
	}
	return ""
}

// Link resolves a navigate target: params fill from the current route, ".." goes back, a
// relative path is under the current one. "" when it goes nowhere.
func (w Workspace) Link(cur Resolved, to string) string {
	if to == ".." {
		return w.Back(cur)
	}
	abs := to
	if !strings.HasPrefix(to, "/") {
		base := cur.Path
		if base == "/" {
			base = ""
		}
		abs = base + "/" + to
	}
	s, ok := FillPath(abs, cur.Params)
	if !ok {
		return ""
	}
	return s
}

// PathForSelection is where selecting something (key "thread", a value) takes a routed
// workspace: the current route with that param changed, or the first page route that takes just
// that param; "" when there's none.
func (w Workspace) PathForSelection(cur Resolved, key, value string) string {
	for _, s := range segments(cur.Pattern) {
		if s == ":"+key {
			if cur.Params[key] == value {
				return ""
			}
			params := map[string]string{}
			for k, v := range cur.Params {
				params[k] = v
			}
			params[key] = value
			p, _ := FillPath(cur.Pattern, params)
			return p
		}
	}
	var cands []string
	for _, p := range w.Patterns() {
		r := w.Routes[p]
		if !isPage(r) {
			continue
		}
		var ps []string
		for _, s := range segments(p) {
			if strings.HasPrefix(s, ":") {
				ps = append(ps, s[1:])
			}
		}
		if len(ps) == 1 && ps[0] == key {
			cands = append(cands, p)
		}
	}
	if len(cands) == 0 {
		return ""
	}
	sort.SliceStable(cands, func(i, j int) bool { return len(segments(cands[i])) < len(segments(cands[j])) })
	p, _ := FillPath(cands[0], map[string]string{key: value})
	return p
}

// ParamState are the route params that mirror shared state.
var ParamState = map[string]string{"thread": "/selection/thread", "project": "/selection/project"}

// RepairRoutes repairs a composer's routes and overlays like its panels (routes.ts repairRoutes).
func RepairRoutes(w Workspace, panels map[string]Panel, g *Guide, problems *[]string) (Routes, Overlays) {
	fix := func(s Spec, where string) (Spec, bool) { return RepairSpec(s, where, g, problems) }
	fixOverlays := func(in Overlays, where string) Overlays {
		var out Overlays
		for _, id := range sortedKeys(in) {
			o := in[id]
			if !slices.Contains(OverlayKinds, o.Kind) {
				*problems = append(*problems, fmt.Sprintf("%s: overlay %q has kind %q; removed it", where, id, o.Kind))
				continue
			}
			s, ok := fix(o.Spec, where+" › "+cmpOr(o.Title, id))
			if !ok {
				*problems = append(*problems, fmt.Sprintf("%s: overlay %q had nothing valid left; removed it", where, id))
				continue
			}
			o.Spec = s
			if out == nil {
				out = Overlays{}
			}
			out[id] = o
		}
		return out
	}
	overlays := fixOverlays(w.Overlays, w.Name)
	var routes Routes
	for _, p := range sortedKeys(w.Routes) {
		if !ValidPattern(p) {
			*problems = append(*problems, fmt.Sprintf(`%s: %q isn't a route path (like "/", "/new" or "/t/:thread"); removed it`, w.Name, p))
		}
	}
	for _, p := range sortedKeys(w.Routes) {
		if !ValidPattern(p) {
			continue
		}
		r, where := w.Routes[p], w.Name+" › "+p
		nr := Route{Title: r.Title, Theme: r.Theme}
		for _, id := range sortedKeys(r.Panels) {
			pd := r.Panels[id]
			if s, ok := fix(pd.Spec, where+" › "+cmpOr(pd.Title, id)); ok {
				pd.Spec = s
				if nr.Panels == nil {
					nr.Panels = map[string]Panel{}
				}
				nr.Panels[id] = pd
			}
		}
		if r.Scene != nil {
			if s, ok := fix(*r.Scene, where+" › scene"); ok {
				nr.Scene = &s
			}
		}
		if r.Backdrop != nil {
			if s, ok := fix(*r.Backdrop, where+" › backdrop"); ok {
				nr.Backdrop = &s
			}
		}
		if r.Layout != nil {
			if nr.Scene != nil {
				*problems = append(*problems, where+": a route shows a scene or a layout, not both; kept the scene")
			} else {
				have := map[string]bool{}
				for k := range panels {
					have[k] = true
				}
				for k := range nr.Panels {
					have[k] = true
				}
				for q := ParentPattern(p); q != ""; q = ParentPattern(q) {
					for k := range w.Routes[q].Panels {
						have[k] = true
					}
				}
				if l, ok := RepairLayout(*r.Layout, have); ok {
					nr.Layout = &l
				} else {
					*problems = append(*problems, where+": its layout named no panels that exist; it shows its parent's")
				}
			}
		}
		if !isPage(r) {
			switch {
			case p == "/":
				*problems = append(*problems, where+`: "/" is always a page`)
			case !slices.Contains(Presents, r.Present):
				*problems = append(*problems, fmt.Sprintf("%s: present %q isn't one of %s; opened it as a page", where, r.Present, strings.Join(Presents, ", ")))
			case nr.Scene == nil:
				*problems = append(*problems, fmt.Sprintf("%s: a %s route needs a scene (what the %s shows); opened it as a page", where, r.Present, r.Present))
			default:
				nr.Present = r.Present
			}
		}
		if r.Over != "" {
			if _, ok := w.Routes[r.Over]; (ok || r.Over == "/") && ValidPattern(r.Over) {
				if r.Over != p {
					nr.Over = r.Over
				}
			} else {
				*problems = append(*problems, fmt.Sprintf("%s: over names %q, which isn't a route; it opens over its parent", where, r.Over))
			}
		}
		nr.Overlays = fixOverlays(r.Overlays, where)
		if routes == nil {
			routes = Routes{}
		}
		routes[p] = nr
	}
	return routes, overlays
}
