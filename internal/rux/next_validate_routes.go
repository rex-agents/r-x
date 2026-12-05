package rux

// Checks for a workspace's routes and overlays (the workspace document v2, web/src/shell/routes.ts):
// a workspace is a tree of routes ("/", "/t/:thread", "/t/:thread/files", "/new"), each a scene
// spec or a layout of panels with its own backdrop, theme and overlays; a route can be presented
// as a dialog, sheet, drawer or popover over the one under it. Overlays are catalog-block specs.
// The base layout and panels stay required: they are the "/" route, so v1 documents are valid v2.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

var (
	routeParamSeg  = regexp.MustCompile(`^:[A-Za-z][A-Za-z0-9]*$`)
	routeStaticSeg = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	overlayKinds   = []string{"dialog", "sheet", "popover", "drawer", "toast", "menu"}
	routePresents  = []string{"page", "dialog", "sheet", "drawer", "popover"}
	overlayAnchors = []string{"center", "top", "bottom", "start", "end"}
	overlaySizes   = []string{"fit", "wide", "full"}
	routeKeys      = []string{"title", "present", "over", "scene", "layout", "panels", "backdrop", "theme", "overlays"}
	overlayKeys    = []string{"kind", "title", "spec", "anchor", "size"}
)

const routeShape = `a route is {title?, scene? | layout?, panels?, present?: "page"|"dialog"|"sheet"|"drawer"|"popover", over?, backdrop?, theme?, overlays?}`
const overlayShape = `an overlay is {kind: "dialog"|"sheet"|"popover"|"drawer"|"toast"|"menu", title, spec: {root, elements}, anchor?, size?}`

// validRoutePattern reports whether p is "/" or segments of lowercase words and :params.
func validRoutePattern(p string) bool {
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
		case routeParamSeg.MatchString(s):
			if seen[s] {
				return false
			}
			seen[s] = true
		case !routeStaticSeg.MatchString(s):
			return false
		}
	}
	return len(segs) <= 6
}

// routePatternMatches reports whether a link ("/t/97", "/t/:thread/files") opens pattern.
func routePatternMatches(pattern, link string) bool {
	ps, ls := strings.Split(strings.Trim(pattern, "/"), "/"), strings.Split(strings.Trim(link, "/"), "/")
	if len(ps) != len(ls) {
		return false
	}
	for i := range ps {
		if !strings.HasPrefix(ps[i], ":") && ps[i] != ls[i] {
			return false
		}
	}
	return true
}

func routeParent(p string) string {
	if p == "/" {
		return ""
	}
	i := strings.LastIndex(p, "/")
	if i <= 0 {
		return "/"
	}
	return p[:i]
}

func unknownKeys(raw json.RawMessage, allowed []string) []string {
	var m map[string]json.RawMessage
	json.Unmarshal(raw, &m)
	var out []string
	for k := range m {
		if !slices.Contains(allowed, k) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func rawGiven(raw json.RawMessage) bool { return len(raw) > 0 && string(raw) != "null" }

// checkSpec checks a bare spec ({root, elements}) the way a panel's is checked.
func checkSpec(where string, spec json.RawMessage, known map[string]bool, g *nextGuideFile) []string {
	panel, _ := json.Marshal(map[string]json.RawMessage{"title": json.RawMessage(`"spec"`), "spec": spec})
	return checkPanel(where, panel, known, g, "")
}

// checkOverlays checks a map of overlays (the workspace's or a route's).
func checkOverlays(where string, raw json.RawMessage, known map[string]bool, g *nextGuideFile) (ids []string, probs []string) {
	if !rawGiven(raw) {
		return nil, nil
	}
	var ovs map[string]json.RawMessage
	if err := json.Unmarshal(raw, &ovs); err != nil {
		return nil, []string{where + `: "overlays" is {"<id>": overlay}; ` + overlayShape}
	}
	for _, id := range sortedKeysOf(ovs) {
		w := fmt.Sprintf("%s › overlay %s", where, id)
		var o struct {
			Kind   string          `json:"kind"`
			Title  string          `json:"title"`
			Spec   json.RawMessage `json:"spec"`
			Anchor string          `json:"anchor"`
			Size   string          `json:"size"`
		}
		if err := json.Unmarshal(ovs[id], &o); err != nil {
			probs = append(probs, w+": "+overlayShape)
			continue
		}
		ids = append(ids, id)
		for _, k := range unknownKeys(ovs[id], overlayKeys) {
			probs = append(probs, fmt.Sprintf("%s: unknown key %q (%s)", w, k, overlayShape))
		}
		if !slices.Contains(overlayKinds, o.Kind) {
			probs = append(probs, fmt.Sprintf("%s: kind %q isn't one of %s", w, o.Kind, strings.Join(overlayKinds, ", ")))
		}
		if strings.TrimSpace(o.Title) == "" || len(o.Title) > 40 {
			probs = append(probs, w+": an overlay needs a title of 1-40 characters")
		}
		if o.Anchor != "" && !slices.Contains(overlayAnchors, o.Anchor) {
			probs = append(probs, fmt.Sprintf("%s: anchor %q isn't one of %s", w, o.Anchor, strings.Join(overlayAnchors, ", ")))
		}
		if o.Size != "" && !slices.Contains(overlaySizes, o.Size) {
			probs = append(probs, fmt.Sprintf("%s: size %q isn't one of %s", w, o.Size, strings.Join(overlaySizes, ", ")))
		}
		if !rawGiven(o.Spec) {
			probs = append(probs, w+": an overlay needs a spec (what it shows)")
		} else {
			probs = append(probs, checkSpec(w, o.Spec, known, g)...)
		}
	}
	return ids, probs
}

// checkRoutes checks a workspace's routes and overlays, and that the navigate and openOverlay
// actions in its specs name routes and overlays it has.
func checkRoutes(name string, w wsWorkspace, known map[string]bool, g *nextGuideFile) []string {
	if !rawGiven(w.Routes) && !rawGiven(w.Overlays) {
		return nil
	}
	overlayIDs, probs := checkOverlays(name, w.Overlays, known, g)
	var routes map[string]json.RawMessage
	if rawGiven(w.Routes) {
		if err := json.Unmarshal(w.Routes, &routes); err != nil {
			return append(probs, name+`: "routes" is {"<path>": route}; `+routeShape)
		}
	}
	if len(routes) > 24 {
		probs = append(probs, fmt.Sprintf("%s: %d routes; give at most 24", name, len(routes)))
	}
	patterns := []string{"/"}
	for p := range routes {
		if p != "/" {
			patterns = append(patterns, p)
		}
	}
	type route struct {
		Title    string                     `json:"title"`
		Present  string                     `json:"present"`
		Over     string                     `json:"over"`
		Scene    json.RawMessage            `json:"scene"`
		Layout   json.RawMessage            `json:"layout"`
		Panels   map[string]json.RawMessage `json:"panels"`
		Backdrop json.RawMessage            `json:"backdrop"`
		Overlays json.RawMessage            `json:"overlays"`
	}
	parsed := map[string]route{}
	for _, p := range sortedKeysOf(routes) {
		var r route
		if err := json.Unmarshal(routes[p], &r); err != nil {
			probs = append(probs, fmt.Sprintf("%s › %s: %s", name, p, routeShape))
			continue
		}
		parsed[p] = r
	}
	for _, p := range sortedKeysOf(routes) {
		where := name + " › " + p
		if !validRoutePattern(p) {
			probs = append(probs, fmt.Sprintf(`%s: %q isn't a route path; use "/" or segments of lowercase words and :params, like "/t/:thread/files"`, name, p))
			continue
		}
		r, ok := parsed[p]
		if !ok {
			continue
		}
		for _, k := range unknownKeys(routes[p], routeKeys) {
			probs = append(probs, fmt.Sprintf("%s: unknown key %q (%s)", where, k, routeShape))
		}
		if len(r.Title) > 40 {
			probs = append(probs, where+": the title is over 40 characters")
		}
		if rawGiven(r.Scene) && rawGiven(r.Layout) {
			probs = append(probs, where+": a route shows a scene or a layout of panels, not both")
		}
		if r.Present != "" && !slices.Contains(routePresents, r.Present) {
			probs = append(probs, fmt.Sprintf("%s: present %q isn't one of %s", where, r.Present, strings.Join(routePresents, ", ")))
		}
		if r.Present != "" && r.Present != "page" {
			if p == "/" {
				probs = append(probs, where+`: "/" is always a page`)
			} else if !rawGiven(r.Scene) {
				probs = append(probs, fmt.Sprintf("%s: a %s route needs a scene: what the %s shows", where, r.Present, r.Present))
			}
		}
		if r.Over != "" && (r.Over == p || !slices.Contains(patterns, r.Over)) {
			probs = append(probs, fmt.Sprintf("%s: over names %q, which isn't another route of %s", where, r.Over, name))
		}
		if rawGiven(r.Scene) {
			probs = append(probs, checkSpec(where+" › scene", r.Scene, known, g)...)
		}
		if rawGiven(r.Backdrop) {
			probs = append(probs, checkSpec(where+" › backdrop", r.Backdrop, known, g)...)
		}
		for _, id := range sortedKeysOf(r.Panels) {
			probs = append(probs, checkPanel(where+"/"+id, r.Panels[id], known, g, "")...)
		}
		if rawGiven(r.Layout) {
			var refs []string
			if err := layoutRefs(r.Layout, &refs, 0); err != nil {
				probs = append(probs, where+": "+err.Error())
			}
			for _, ref := range refs {
				found := w.Panels[ref] != nil || r.Panels[ref] != nil
				for q := routeParent(p); q != "" && !found; q = routeParent(q) {
					found = parsed[q].Panels[ref] != nil
				}
				if !found {
					probs = append(probs, fmt.Sprintf("%s: the layout names panel %q, which is in neither the workspace's panels nor this route's or its parents'", where, ref))
				}
			}
		}
		ids, ps := checkOverlays(where, r.Overlays, known, g)
		overlayIDs = append(overlayIDs, ids...)
		probs = append(probs, ps...)
	}
	return append(probs, checkRouteLinks(name, w, patterns, overlayIDs)...)
}

// checkRouteLinks finds navigate and openOverlay bindings anywhere in the workspace's specs (on
// events and in props, like SplitPane header actions) and reports the ones that go nowhere.
func checkRouteLinks(name string, w wsWorkspace, patterns, overlayIDs []string) []string {
	var docs []any
	for _, raw := range []json.RawMessage{w.Routes, w.Overlays, w.Adapt} {
		var v any
		if rawGiven(raw) && json.Unmarshal(raw, &v) == nil {
			docs = append(docs, v)
		}
	}
	for _, raw := range w.Panels {
		var v any
		if json.Unmarshal(raw, &v) == nil {
			docs = append(docs, v)
		}
	}
	seen := map[string]bool{}
	var probs []string
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		if depth > 40 {
			return
		}
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				walk(e, depth+1)
			}
		case map[string]any:
			if a, _ := x["action"].(string); a == "navigate" || a == "openOverlay" {
				params, _ := x["params"].(map[string]any)
				switch a {
				case "navigate":
					to, _ := params["to"].(string)
					if strings.HasPrefix(to, "/") && !slices.ContainsFunc(patterns, func(p string) bool { return routePatternMatches(p, to) }) && !seen["n"+to] {
						seen["n"+to] = true
						probs = append(probs, fmt.Sprintf("%s: navigate to %q names no route of this workspace (it has %s)", name, to, strings.Join(sortedStrings(patterns), ", ")))
					}
				case "openOverlay":
					id, _ := params["id"].(string)
					if id != "" && !slices.Contains(overlayIDs, id) && !seen["o"+id] {
						seen["o"+id] = true
						probs = append(probs, fmt.Sprintf("%s: openOverlay %q names no overlay of this workspace or its routes", name, id))
					}
				}
			}
			for _, k := range sortedKeysOf(x) {
				walk(x[k], depth+1)
			}
		}
	}
	for _, d := range docs {
		walk(d, 0)
	}
	return probs
}

func sortedKeysOf[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedStrings(xs []string) []string {
	out := append([]string{}, xs...)
	sort.Strings(out)
	return out
}
