package rux

import (
	"encoding/json"
	"strings"
	"testing"
)

// routesGuide knows the blocks these tests use; props aren't checked (the real guide's schemas
// are tested elsewhere, and its action names come from the web build).
var routesGuide = &nextGuideFile{Blocks: []string{"ThreadList", "Chat", "ThreadInfo", "NewThread", "FileExplorer", "Text", "Button", "Stack"}}

func routedWorkspace(extra string) json.RawMessage {
	return json.RawMessage(`[{"name":"Messages","layout":"list","panels":{"list":{"title":"Threads","spec":{"root":"l","elements":{"l":{"type":"ThreadList","props":{}}}}}}` + extra + `}]`)
}

const goodRoutes = `,
 "overlays": {"filters": {"kind": "drawer", "title": "Filters", "anchor": "end", "spec": {"root": "t", "elements": {"t": {"type": "Text", "props": {"text": "f"}}}}}},
 "routes": {
  "/t/:thread": {"title": "Conversation", "layout": {"split": "row", "children": ["list", "chat"]},
    "panels": {"chat": {"title": "Chat", "spec": {"root": "c", "elements": {"c": {"type": "Chat", "props": {}}}}}},
    "overlays": {"more": {"kind": "menu", "title": "More", "spec": {"root": "b", "elements": {
      "b": {"type": "Button", "props": {"label": "Files"}, "on": {"press": {"action": "navigate", "params": {"to": "/t/:thread/files"}}}}}}}}},
  "/t/:thread/files": {"layout": {"split": "row", "children": ["files", "chat"]},
    "panels": {"files": {"title": "Files", "spec": {"root": "f", "elements": {"f": {"type": "FileExplorer", "props": {}}}}}}},
  "/t/:thread/info": {"present": "dialog", "scene": {"root": "i", "elements": {"i": {"type": "ThreadInfo", "props": {}}}}},
  "/new": {"present": "sheet", "over": "/", "scene": {"root": "s", "elements": {
    "s": {"type": "Stack", "props": {}, "children": ["n", "x"]},
    "n": {"type": "NewThread", "props": {}},
    "x": {"type": "Button", "props": {"label": "Filters"}, "on": {"press": [{"action": "openOverlay", "params": {"id": "filters"}}, {"action": "navigate", "params": {"to": ".."}}]}}}}}
 }`

func TestNextRoutesAcceptsAWorkspaceOfRoutes(t *testing.T) {
	next, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": routedWorkspace(goodRoutes)}, routesGuide)
	if err != nil || len(probs) > 0 {
		t.Fatalf("good routes were refused: %v\n%s", err, strings.Join(probs, "\n"))
	}
	w := next.Workspaces[0]
	if !strings.Contains(string(w.Routes), `"/t/:thread/files"`) || !strings.Contains(string(w.Overlays), `"filters"`) {
		t.Fatalf("routes or overlays lost in the merge: %s / %s", w.Routes, w.Overlays)
	}
	// The same workspace again keeps its id (and the person's arrangement); a changed route doesn't.
	again, _, _ := mergeAgentDoc(next, map[string]json.RawMessage{"workspaces": routedWorkspace(goodRoutes)}, routesGuide)
	if again.Workspaces[0].ID != w.ID {
		t.Fatalf("an unchanged routed workspace got a new id")
	}
	changed, _, _ := mergeAgentDoc(next, map[string]json.RawMessage{"workspaces": routedWorkspace(strings.Replace(goodRoutes, `"Conversation"`, `"Chat"`, 1))}, routesGuide)
	if changed.Workspaces[0].ID == w.ID {
		t.Fatalf("a changed route kept the old id")
	}
}

func TestNextRoutesV1StillValid(t *testing.T) {
	if _, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": routedWorkspace("")}, routesGuide); err != nil || len(probs) > 0 {
		t.Fatalf("a v1 workspace was refused: %v %v", err, probs)
	}
}

func TestNextRoutesReportsWhatsWrong(t *testing.T) {
	bad := `,
 "overlays": {"x": {"kind": "modal", "title": "", "spec": {"root": "q", "elements": {}}, "anchor": "left", "colour": 1}, "y": "nope"},
 "routes": {
  "/T/bad": {},
  "/a/": {},
  "/": {"present": "sheet"},
  "/sheet": {"present": "sheet"},
  "/both": {"scene": {"root": "t", "elements": {"t": {"type": "Text", "props": {}}}}, "layout": "list", "colour": 2},
  "/odd": {"present": "slide", "over": "/nowhere"},
  "/files": {"layout": {"split": "row", "children": ["list", "ghost"]}, "panels": {"p": {"title": "P", "spec": {"root": "z", "elements": {"z": {"type": "Bogus", "props": {}}}}}}},
  "/go": {"scene": {"root": "b", "elements": {"b": {"type": "Button", "props": {"label": "x"},
     "on": {"press": [{"action": "navigate", "params": {"to": "/missing/place"}}, {"action": "openOverlay", "params": {"id": "ghost"}}]}}}}}
 }`
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": routedWorkspace(bad)}, routesGuide)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(checkAgentWorkspacesAll(t, routedWorkspace(bad)), "\n")
	for _, want := range []string{
		`"/T/bad" isn't a route path`,
		`"/a/" isn't a route path`,
		`Messages › /: "/" is always a page`,
		`Messages › /sheet: a sheet route needs a scene`,
		`Messages › /both: a route shows a scene or a layout of panels, not both`,
		`Messages › /both: unknown key "colour"`,
		`Messages › /odd: present "slide" isn't one of`,
		`Messages › /odd: over names "/nowhere"`,
		`Messages › /files: the layout names panel "ghost"`,
		`Messages › /files/p: element "z" has unknown block type "Bogus"`,
		`Messages › overlay x: kind "modal" isn't one of`,
		`Messages › overlay x: an overlay needs a title`,
		`Messages › overlay x: anchor "left" isn't one of`,
		`Messages › overlay x: unknown key "colour"`,
		`Messages › overlay y: an overlay is`,
		`navigate to "/missing/place" names no route`,
		`openOverlay "ghost" names no overlay`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
	if len(probs) == 0 {
		t.Fatal("bad routes were accepted")
	}
}

// A workspace's chrome is "app" or "none" (or left out); anything else is reported.
func TestNextWorkspaceChrome(t *testing.T) {
	var ws []wsWorkspace
	for _, c := range []string{"", "app", "none"} {
		raw := routedWorkspace(`,"chrome":"` + c + `"`)
		if err := json.Unmarshal(raw, &ws); err != nil {
			t.Fatal(err)
		}
		if probs := checkAgentWorkspaces(ws, routesGuide); len(probs) != 0 {
			t.Errorf("chrome %q: %v", c, probs)
		}
	}
	json.Unmarshal(routedWorkspace(`,"chrome":"half"`), &ws)
	if probs := strings.Join(checkAgentWorkspaces(ws, routesGuide), "\n"); !strings.Contains(probs, `"chrome" is "app"`) {
		t.Fatalf("a bad chrome passed: %s", probs)
	}
}

// checkAgentWorkspacesAll is every problem, without the cap of 20 the agent sees.
func checkAgentWorkspacesAll(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	var ws []wsWorkspace
	if err := json.Unmarshal(raw, &ws); err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, b := range routesGuide.Blocks {
		known[b] = true
	}
	return checkRoutes(ws[0].Name, ws[0], known, routesGuide)
}

func TestNextRoutePatterns(t *testing.T) {
	for _, p := range []string{"/", "/new", "/t/:thread", "/t/:thread/files", "/p/:project"} {
		if !validRoutePattern(p) {
			t.Errorf("%s should be valid", p)
		}
	}
	for _, p := range []string{"", "new", "/t/", "/T", "/t/:", "/a/:x/:x", "/a b", "/1/2/3/4/5/6/7"} {
		if validRoutePattern(p) {
			t.Errorf("%q should be invalid", p)
		}
	}
	if !routePatternMatches("/t/:thread/files", "/t/97/files") || !routePatternMatches("/t/:thread", "/t/:thread") || routePatternMatches("/t/:thread", "/t/97/files") {
		t.Error("link matching")
	}
}
