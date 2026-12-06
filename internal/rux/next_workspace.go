package rux

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rux/wsdata"
)

// The /next app's workspace (its theme, workspaces, panels and saved layouts) lives here, on the
// server, so every browser sees the same one and the lead agent can read and change it
// (rux workspace). Every change is a version in a history that is never rewritten: each version
// names its parent, the cursor is the version in use, undo moves to the parent, redo to the
// newest child, and restoring any version just moves the cursor. Changing something after an
// undo starts a branch; the old branch stays in the timeline.
//
// Locking: wsStore has its own mutex and takes no other lock while holding it. Callers look up
// threads (s.mu, t.mu) before calling into the store, never while inside it.

const (
	wsMaxDoc     = 1 << 20 // one version's document
	wsMaxEntries = 400     // versions kept; the oldest go first (never the one in use)
	wsCoalesce   = 90 * time.Second
)

type wsStats struct {
	Workspaces int      `json:"workspaces"`
	Panels     int      `json:"panels"`
	Theme      string   `json:"theme,omitempty"`
	Names      []string `json:"names,omitempty"`
}

type wsEntry struct {
	V      int       `json:"v"`
	Parent int       `json:"parent"`
	At     time.Time `json:"at"`
	By     string    `json:"by"`            // you, composer, starter or lead
	Who    string    `json:"who,omitempty"` // the lead's name, the starter's
	Label  string    `json:"label"`
	Stats  wsStats   `json:"stats"`
}

type wsStore struct {
	mu      sync.Mutex
	dir     string
	loaded  bool
	Rev     int       `json:"rev"`    // bumps on every change, commit or move
	Cursor  int       `json:"cursor"` // the version in use; 0 = none yet
	Next    int       `json:"next"`
	Entries []wsEntry `json:"entries"`

	// Viewing is the workspace the person last looked at (and on which kind of screen), so the
	// lead changes that one by default. Kept in memory only: it's where they are, not a version.
	viewing   string
	viewingOn string
	viewingAt time.Time

	// building: new workspaces an agent is making, by lowercase name (next_building.go).
	building map[string]wsBuilding
}

var nextWS = map[string]*wsStore{}
var nextWSMu sync.Mutex

func (s *server) workspaceStore() *wsStore {
	nextWSMu.Lock()
	defer nextWSMu.Unlock()
	dir := filepath.Join(s.dataDir, "next", "workspace")
	if st := nextWS[dir]; st != nil {
		return st
	}
	st := &wsStore{dir: dir}
	nextWS[dir] = st
	return st
}

func (st *wsStore) loadLocked() {
	if st.loaded {
		return
	}
	st.loaded = true
	if b, err := os.ReadFile(filepath.Join(st.dir, "index.json")); err == nil {
		json.Unmarshal(b, st)
	}
}

func (st *wsStore) docPath(v int) string { return filepath.Join(st.dir, "v"+strconv.Itoa(v)+".json") }

func (st *wsStore) saveIndexLocked() error {
	b, _ := json.Marshal(st)
	return writeFileAtomic(filepath.Join(st.dir, "index.json"), b)
}

func (st *wsStore) entryLocked(v int) *wsEntry {
	for i := range st.Entries {
		if st.Entries[i].V == v {
			return &st.Entries[i]
		}
	}
	return nil
}

func (st *wsStore) childrenLocked(v int) []wsEntry {
	var out []wsEntry
	for _, e := range st.Entries {
		if e.Parent == v && e.V != v {
			out = append(out, e)
		}
	}
	return out
}

func (st *wsStore) canUndoLocked() bool {
	e := st.entryLocked(st.Cursor)
	return e != nil && e.Parent != 0 && st.entryLocked(e.Parent) != nil
}

func (st *wsStore) redoTargetLocked() int {
	best := 0
	var at time.Time
	for _, c := range st.childrenLocked(st.Cursor) {
		if best == 0 || c.At.After(at) {
			best, at = c.V, c.At
		}
	}
	return best
}

// lineageLocked is the versions from the first to the one in use, oldest first.
func (st *wsStore) lineageLocked() []int {
	var out []int
	seen := map[int]bool{}
	for v := st.Cursor; v != 0 && !seen[v]; {
		seen[v] = true
		out = append(out, v)
		e := st.entryLocked(v)
		if e == nil {
			break
		}
		v = e.Parent
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func (st *wsStore) readDoc(v int) (json.RawMessage, error) {
	b, err := os.ReadFile(st.docPath(v))
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

// commit stores doc as a new version (a child of the one in use) and makes it current. With
// coalesce, a change with the same label by the same author within a minute and a half of the
// current version, which has no children, replaces it instead (dragging panels about, nudging a
// theme slider).
func (st *wsStore) commit(doc json.RawMessage, by, who, label string, coalesce bool) (wsEntry, error) {
	if len(doc) > wsMaxDoc {
		return wsEntry{}, fmt.Errorf("the workspace is over %d KB", wsMaxDoc>>10)
	}
	stats, err := wsStatsOf(doc)
	if err != nil {
		return wsEntry{}, err
	}
	label = clipText(label, 120)
	st.mu.Lock()
	defer st.mu.Unlock()
	st.loadLocked()
	now := time.Now()
	if cur := st.entryLocked(st.Cursor); coalesce && cur != nil && cur.By == by && cur.Label == label &&
		now.Sub(cur.At) < wsCoalesce && len(st.childrenLocked(cur.V)) == 0 {
		if err := writeFileAtomic(st.docPath(cur.V), doc); err != nil {
			return wsEntry{}, err
		}
		cur.At, cur.Stats, cur.Who = now, stats, who
		st.Rev++
		st.builtLocked(stats.Names)
		return *cur, st.saveIndexLocked()
	}
	if st.Next <= 0 {
		st.Next = 1
		for _, e := range st.Entries {
			st.Next = max(st.Next, e.V+1)
		}
	}
	e := wsEntry{V: st.Next, Parent: st.Cursor, At: now, By: by, Who: who, Label: label, Stats: stats}
	if err := writeFileAtomic(st.docPath(e.V), doc); err != nil {
		return wsEntry{}, err
	}
	st.Next++
	st.Entries = append(st.Entries, e)
	st.Cursor = e.V
	st.Rev++
	st.pruneLocked()
	st.builtLocked(stats.Names)
	return e, st.saveIndexLocked()
}

func (st *wsStore) pruneLocked() {
	for len(st.Entries) > wsMaxEntries {
		i := 0
		if st.Entries[0].V == st.Cursor {
			i = 1
		}
		gone := st.Entries[i]
		st.Entries = append(st.Entries[:i], st.Entries[i+1:]...)
		os.Remove(st.docPath(gone.V))
		for j := range st.Entries { // its children now start the history
			if st.Entries[j].Parent == gone.V {
				st.Entries[j].Parent = 0
			}
		}
	}
}

// move is undo, redo or restore (to any version).
func (st *wsStore) move(op string, v int) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.loadLocked()
	target := 0
	switch op {
	case "undo":
		if !st.canUndoLocked() {
			return errors.New("nothing to undo")
		}
		target = st.entryLocked(st.Cursor).Parent
	case "redo":
		if target = st.redoTargetLocked(); target == 0 {
			return errors.New("nothing to redo")
		}
	case "restore":
		if st.entryLocked(v) == nil {
			return fmt.Errorf("no version %d", v)
		}
		target = v
	default:
		return errors.New("op is undo, redo or restore")
	}
	if target == st.Cursor {
		return nil
	}
	st.Cursor = target
	st.Rev++
	return st.saveIndexLocked()
}

type wsState struct {
	Rev       int             `json:"rev"`
	Unchanged bool            `json:"unchanged,omitempty"`
	Cursor    int             `json:"cursor"`
	CanUndo   bool            `json:"canUndo"`
	CanRedo   bool            `json:"canRedo"`
	Entry     *wsEntry        `json:"entry,omitempty"`
	Doc       json.RawMessage `json:"doc,omitempty"`
	// Building: new workspaces agents are making now (next_building.go); sent even when unchanged.
	Building []wsBuilding `json:"building,omitempty"`
}

func (st *wsStore) state(sinceRev int) (wsState, error) {
	st.mu.Lock()
	st.loadLocked()
	out := wsState{Rev: st.Rev, Cursor: st.Cursor, CanUndo: st.canUndoLocked(), CanRedo: st.redoTargetLocked() != 0, Building: st.buildingLocked(time.Now())}
	if sinceRev > 0 && sinceRev == st.Rev {
		st.mu.Unlock()
		out.Unchanged = true
		return out, nil
	}
	if e := st.entryLocked(st.Cursor); e != nil {
		c := *e
		out.Entry = &c
	}
	cur := st.Cursor
	st.mu.Unlock()
	if cur != 0 {
		doc, err := st.readDoc(cur)
		if err != nil {
			return out, err
		}
		out.Doc = doc
	}
	return out, nil
}

type wsHistory struct {
	Rev     int       `json:"rev"`
	Cursor  int       `json:"cursor"`
	Lineage []int     `json:"lineage"`
	Entries []wsEntry `json:"entries"`
}

func (st *wsStore) history() wsHistory {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.loadLocked()
	return wsHistory{Rev: st.Rev, Cursor: st.Cursor, Lineage: st.lineageLocked(), Entries: append([]wsEntry{}, st.Entries...)}
}

// ---- the document ----

type wsWorkspace struct {
	ID     string `json:"id,omitempty"`
	Name   string `json:"name"`
	Chrome string `json:"chrome,omitempty"` // "app" (default) or "none": no app top bar, the workspace draws its own (wsspec.Chromes)
	// Sources: the live data its specs draw, each at /data/<name> (internal/rux/wsdata, next_validate_sources.go).
	Sources json.RawMessage            `json:"sources,omitempty"`
	Layout  json.RawMessage            `json:"layout"`
	Panels  map[string]json.RawMessage `json:"panels"`
	Theme   json.RawMessage            `json:"theme,omitempty"` // this workspace's own look, over the app theme (which also styles the top bar)
	Adapt   json.RawMessage            `json:"adapt,omitempty"` // designs per device: {"phone"|"tablet"|"desktop"|"tv"|"terminal": {layout?, panels?, theme?}}
	// v2: the workspace as a tree of routes, and overlays every route can open (next_validate_routes.go).
	Routes   json.RawMessage `json:"routes,omitempty"`
	Overlays json.RawMessage `json:"overlays,omitempty"`
}

type wsDoc struct {
	Summary    string                     `json:"summary,omitempty"`
	Theme      json.RawMessage            `json:"theme,omitempty"`
	Workspaces []wsWorkspace              `json:"workspaces"`
	Layouts    map[string]json.RawMessage `json:"layouts,omitempty"`
	// Splits holds each workspace's SplitView sizes and collapsed panes, keyed by workspace id
	// then "panelId/splitId": the browser's arrangement, like Layouts.
	Splits map[string]json.RawMessage `json:"splits,omitempty"`
}

func wsStatsOf(doc json.RawMessage) (wsStats, error) {
	var d wsDoc
	if err := json.Unmarshal(doc, &d); err != nil {
		return wsStats{}, errors.New("the workspace isn't a JSON object with workspaces")
	}
	var st wsStats
	st.Workspaces = len(d.Workspaces)
	for _, w := range d.Workspaces {
		st.Panels += len(w.Panels)
		st.Names = append(st.Names, w.Name)
	}
	var th struct{ Name string }
	json.Unmarshal(d.Theme, &th)
	st.Theme = th.Name
	return st, nil
}

// nextGuideFile is the catalog the web build writes (web/scripts/emit-guide.mjs): the guide
// rux workspace --catalog prints, and the block types the app knows.
type nextGuideFile struct {
	Guide   string                       `json:"guide"`
	Blocks  []string                     `json:"blocks"`
	Icons   []string                     `json:"icons"`
	Schemas map[string]*jsonSchema       `json:"schemas"` // each block's props (next_validate.go)
	Slots   map[string]map[string]string `json:"slots"`   // each block's named slots
	// Gestures are the events any element may bind, whatever its type.
	Gestures []string         `json:"gestures"`
	Data     *wsdata.Manifest `json:"data"`   // the reads and writes sources and the api action use
	Legacy   []wsdata.Preset  `json:"legacy"` // the presets the old fixed blocks became (Fleet, Pulse, AgentMap…)
}

func loadNextGuide() (nextGuideFile, error) {
	var g nextGuideFile
	b, err := fs.ReadFile(webFS, "web/next/guide.json")
	if err != nil {
		return g, errors.New("this rux was built without the /next app's guide")
	}
	return g, json.Unmarshal(b, &g)
}

const layoutShape = `a layout node is "panelId", {"tabs": [...]} or {"split": "row"|"column", "sizes": [...], "children": [...]}`

// layoutRefs lists the panel ids a layout names, checking its shape.
func layoutRefs(raw json.RawMessage, out *[]string, depth int) error {
	if depth > 12 {
		return errors.New("the layout nests too deep")
	}
	var id string
	if json.Unmarshal(raw, &id) == nil {
		*out = append(*out, id)
		return nil
	}
	var n struct {
		Tabs     []string          `json:"tabs"`
		Split    string            `json:"split"`
		Children []json.RawMessage `json:"children"`
	}
	if err := json.Unmarshal(raw, &n); err != nil {
		return errors.New(layoutShape)
	}
	switch {
	case len(n.Tabs) > 0:
		*out = append(*out, n.Tabs...)
	case n.Split == "row" || n.Split == "column":
		if len(n.Children) == 0 {
			return errors.New("a split needs children")
		}
		for _, c := range n.Children {
			if err := layoutRefs(c, out, depth+1); err != nil {
				return err
			}
		}
	default:
		return errors.New(layoutShape)
	}
	return nil
}

// checkAgentWorkspaces reports what's wrong with workspaces an agent wrote, so it can fix them
// itself. The app repairs small things too, but an agent learns more from a precise message.
func checkAgentWorkspaces(ws []wsWorkspace, g *nextGuideFile) []string {
	var probs []string
	if len(ws) == 0 || len(ws) > 12 {
		probs = append(probs, "give 1 to 12 workspaces")
	}
	known := map[string]bool{}
	if g != nil {
		for _, b := range g.Blocks {
			known[b] = true
		}
	}
	for _, w := range ws {
		name := cmpOr(w.Name, "(unnamed)")
		if strings.TrimSpace(w.Name) == "" || len(w.Name) > 40 {
			probs = append(probs, name+": a workspace needs a name of 1-40 characters")
		}
		if w.Chrome != "" && w.Chrome != "app" && w.Chrome != "none" {
			probs = append(probs, fmt.Sprintf(`%s: "chrome" is "app" (the app's top bar, the default) or "none" (the workspace draws its own header), not %q`, name, w.Chrome))
		}
		var refs []string
		if err := layoutRefs(w.Layout, &refs, 0); err != nil {
			probs = append(probs, name+": "+err.Error())
		}
		used := map[string]bool{}
		for _, r := range refs {
			used[r] = true
			if _, ok := w.Panels[r]; !ok {
				probs = append(probs, fmt.Sprintf("%s: the layout names panel %q, which isn't in panels", name, r))
			}
		}
		ids := make([]string, 0, len(w.Panels))
		for id := range w.Panels {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			if !used[id] {
				probs = append(probs, fmt.Sprintf("%s: panel %q isn't in the layout", name, id))
			}
			probs = append(probs, checkPanel(name+"/"+id, w.Panels[id], known, g, "")...)
		}
		probs = append(probs, checkAdapt(name, w, known, g)...)
		probs = append(probs, checkRoutes(name, w, known, g)...) // next_validate_routes.go
		probs = append(probs, checkSources(name, w, g)...)       // next_validate_sources.go
	}
	if len(probs) > 20 {
		probs = append(probs[:20], fmt.Sprintf("…and %d more", len(probs)-20))
	}
	return probs
}

// checkPanel reports what's wrong with one panel: {title, icon, spec: {root, elements}}, each
// element a known block with valid props and existing children. device is the adapt design the
// panel belongs to ("" for the workspace's base panels); TV blocks belong only in "tv".
func checkPanel(where string, raw json.RawMessage, known map[string]bool, g *nextGuideFile, device string) []string {
	var probs []string
	var p struct {
		Title string `json:"title"`
		Spec  struct {
			Root     string                 `json:"root"`
			Elements map[string]specElement `json:"elements"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return []string{where + ": a panel is {title, icon, spec: {root, elements}}"}
	}
	if p.Title == "" {
		probs = append(probs, where+": the panel needs a title")
	}
	if _, ok := p.Spec.Elements[p.Spec.Root]; !ok {
		probs = append(probs, fmt.Sprintf("%s: spec.root %q isn't in spec.elements", where, p.Spec.Root))
	}
	keys := make([]string, 0, len(p.Spec.Elements))
	for k := range p.Spec.Elements {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		el := p.Spec.Elements[key]
		if len(known) > 0 && !known[el.Type] {
			probs = append(probs, fmt.Sprintf("%s: element %q has unknown block type %q (rux workspace --catalog lists them)", where, key, el.Type))
		} else if g != nil {
			probs = append(probs, checkElementProps(where, key, el, g.Schemas)...)
		}
		for _, c := range el.Children {
			if _, ok := p.Spec.Elements[c]; !ok {
				probs = append(probs, fmt.Sprintf("%s: element %q's child %q isn't in elements", where, key, c))
			}
		}
		probs = append(probs, checkSlots(where, key, el, p.Spec.Elements, g)...)
	}
	// The groups' structure checks (registerBlockCheck, next_validate.go).
	return append(probs, runBlockChecks(blockScope{Where: where, Root: p.Spec.Root, Elements: p.Spec.Elements, Device: device})...)
}

// nextDevices are the screens a workspace can have its own design for ("adapt").
var nextDevices = []string{"phone", "tablet", "desktop", "tv", "terminal"}

// checkAdapt checks a workspace's per-device designs: known devices, each {layout?, panels?,
// theme?}, layouts naming panels that exist (the workspace's or the variant's own).
func checkAdapt(name string, w wsWorkspace, known map[string]bool, g *nextGuideFile) []string {
	if len(w.Adapt) == 0 || string(w.Adapt) == "null" {
		return nil
	}
	var adapt map[string]json.RawMessage
	if err := json.Unmarshal(w.Adapt, &adapt); err != nil {
		return []string{name + `: "adapt" is {"phone"|"tablet"|"desktop"|"tv"|"terminal": {layout?, panels?, theme?}}`}
	}
	var probs []string
	devs := make([]string, 0, len(adapt))
	for d := range adapt {
		devs = append(devs, d)
	}
	sort.Strings(devs)
	for _, d := range devs {
		where := name + " › " + d
		if !slices.Contains(nextDevices, d) {
			probs = append(probs, fmt.Sprintf("%s: %q isn't a device; use phone, tablet, desktop, tv or terminal", name, d))
			continue
		}
		var v struct {
			Layout json.RawMessage            `json:"layout"`
			Panels map[string]json.RawMessage `json:"panels"`
			Theme  json.RawMessage            `json:"theme"`
		}
		if err := json.Unmarshal(adapt[d], &v); err != nil {
			probs = append(probs, where+": a device design is {layout?, panels?, theme?}")
			continue
		}
		var keys map[string]json.RawMessage
		json.Unmarshal(adapt[d], &keys)
		for k := range keys {
			if k != "layout" && k != "panels" && k != "theme" {
				probs = append(probs, fmt.Sprintf("%s: unknown key %q (a device design is {layout?, panels?, theme?})", where, k))
			}
		}
		ids := make([]string, 0, len(v.Panels))
		for id := range v.Panels {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			probs = append(probs, checkPanel(where+"/"+id, v.Panels[id], known, g, d)...)
		}
		if len(v.Layout) > 0 && string(v.Layout) != "null" {
			var refs []string
			if err := layoutRefs(v.Layout, &refs, 0); err != nil {
				probs = append(probs, where+": "+err.Error())
			}
			for _, r := range refs {
				_, base := w.Panels[r]
				_, own := v.Panels[r]
				if !base && !own {
					probs = append(probs, fmt.Sprintf("%s: the layout names panel %q, which is in neither the workspace's panels nor this design's", where, r))
				}
			}
		}
	}
	return probs
}

// mergeAgentDoc applies what an agent sent onto the current document: theme, summary and
// workspaces each replace the current ones only when given. A workspace that comes back
// unchanged (same name, layout and panels) keeps its id and the person's arrangement of it.
func mergeAgentDoc(cur wsDoc, in map[string]json.RawMessage, g *nextGuideFile) (wsDoc, []string, error) {
	out := cur
	if t, ok := in["theme"]; ok {
		out.Theme = t
	}
	if sm, ok := in["summary"]; ok {
		json.Unmarshal(sm, &out.Summary)
	}
	if raw, ok := in["workspaces"]; ok {
		// Blocks that are presets now (Fleet, Pulse, AgentMap…) become their sources and plain blocks.
		if g != nil {
			raw = wsdata.ExpandWorkspacesJSON(raw, g.Legacy)
		}
		var ws []wsWorkspace
		if err := json.Unmarshal(raw, &ws); err != nil {
			return out, nil, errors.New(`"workspaces" is a list of {name, layout, panels}`)
		}
		if probs := checkAgentWorkspaces(ws, g); len(probs) > 0 {
			return out, probs, nil
		}
		layouts, splits := map[string]json.RawMessage{}, map[string]json.RawMessage{}
		taken := map[string]bool{}
		for i := range ws {
			ws[i].ID = ""
			for _, c := range cur.Workspaces {
				// Same shape (a new theme is fine): keep the id and the person's arrangement on every device.
				if c.Name == ws[i].Name && !taken[c.ID] && jsonEqual(c.Layout, ws[i].Layout) && jsonEqual(c.Adapt, ws[i].Adapt) && jsonEqual(c.Routes, ws[i].Routes) && jsonEqual(c.Overlays, ws[i].Overlays) && reflect.DeepEqual(normPanels(c.Panels), normPanels(ws[i].Panels)) {
					ws[i].ID = c.ID
					taken[c.ID] = true
					for k, l := range cur.Layouts {
						if k == c.ID || strings.HasPrefix(k, c.ID+"@") {
							layouts[k] = l
						}
					}
					break
				}
			}
			if ws[i].ID == "" {
				ws[i].ID = randHex(4)
			}
			// Split sizes follow a workspace by name even when the agent changed it: they're keyed
			// by panel and split id, so they apply to whatever SplitViews are still there.
			for _, c := range cur.Workspaces {
				if c.Name == ws[i].Name {
					if sp, ok := cur.Splits[c.ID]; ok {
						splits[ws[i].ID] = sp
					}
					break
				}
			}
		}
		out.Workspaces, out.Layouts, out.Splits = ws, layouts, splits
	}
	if len(out.Workspaces) == 0 {
		return out, []string{`there are no workspaces yet: give "workspaces"`}, nil
	}
	return out, nil, nil
}

func jsonEqual(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	return reflect.DeepEqual(x, y)
}

func normPanels(p map[string]json.RawMessage) map[string]any {
	out := map[string]any{}
	for k, v := range p {
		var x any
		json.Unmarshal(v, &x)
		out[k] = x
	}
	return out
}

// ---- HTTP: the app ----

func (s *server) routesNextWorkspace(app *http.ServeMux) {
	app.HandleFunc("GET /api/next/workspace", s.handleWorkspaceGet)
	app.HandleFunc("POST /api/next/workspace", s.handleWorkspaceCommit)
	app.HandleFunc("POST /api/next/workspace/move", s.handleWorkspaceMove)
	app.HandleFunc("GET /api/next/workspace/history", s.handleWorkspaceHistory)
	app.HandleFunc("GET /api/next/workspace/v/{v}", s.handleWorkspaceVersion)
	app.HandleFunc("POST /api/next/workspace/viewing", s.handleWorkspaceViewing)
	app.HandleFunc("POST /api/next/workspace/building", s.handleWorkspaceBuilding)
}

// handleWorkspaceViewing records which workspace the person is looking at, and on what device.
func (s *server) handleWorkspaceViewing(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name   string `json:"name"`
		Device string `json:"device"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || len(req.Name) > 40 {
		httpErr(w, 400, `expected {"name": "...", "device": "..."}`)
		return
	}
	if !slices.Contains(nextDevices, req.Device) {
		req.Device = ""
	}
	st := s.workspaceStore()
	st.mu.Lock()
	st.viewing, st.viewingOn, st.viewingAt = req.Name, req.Device, time.Now()
	st.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) handleWorkspaceGet(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.Atoi(r.URL.Query().Get("rev"))
	out, err := s.workspaceStore().state(since)
	if err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	writeJSONResp(w, 200, out)
}

func (s *server) handleWorkspaceCommit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Doc      json.RawMessage `json:"doc"`
		By       string          `json:"by"`
		Who      string          `json:"who"`
		Label    string          `json:"label"`
		Coalesce bool            `json:"coalesce"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, wsMaxDoc+4096)).Decode(&req); err != nil || len(req.Doc) == 0 {
		httpErr(w, 400, "expected {doc, label}")
		return
	}
	switch req.By {
	case "you", "composer", "starter":
	default:
		req.By = "you"
	}
	st := s.workspaceStore()
	if _, err := st.commit(req.Doc, req.By, clipText(req.Who, 60), cmpOr(req.Label, "Changed the workspace"), req.Coalesce); err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	out, err := st.state(0)
	if err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	out.Doc = nil // the browser has it
	writeJSONResp(w, 200, out)
}

func (s *server) handleWorkspaceMove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Op string `json:"op"`
		V  int    `json:"v"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		httpErr(w, 400, "expected {op, v}")
		return
	}
	st := s.workspaceStore()
	if err := st.move(req.Op, req.V); err != nil {
		httpErr(w, 409, err.Error())
		return
	}
	out, err := st.state(0)
	if err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	writeJSONResp(w, 200, out)
}

func (s *server) handleWorkspaceHistory(w http.ResponseWriter, r *http.Request) {
	writeJSONResp(w, 200, s.workspaceStore().history())
}

func (s *server) handleWorkspaceVersion(w http.ResponseWriter, r *http.Request) {
	v, err := strconv.Atoi(r.PathValue("v"))
	if err != nil || v <= 0 {
		httpErr(w, 400, "bad version")
		return
	}
	doc, err := s.workspaceStore().readDoc(v)
	if err != nil {
		httpErr(w, 404, "no such version")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(doc)
}

// ---- HTTP: rux workspace, from a thread's guest ----

// handleWorkspaceGuest serves rux workspace. Any thread may read the workspace and the catalog;
// only the lead may change it: it's the agent the person talks to about their whole setup.
func (s *server) handleWorkspaceGuest(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.URL.Query().Get("thread"))
	if t == nil {
		http.Error(w, "forbidden", 403)
		return
	}
	t.mu.Lock()
	tok, gone, kind := t.meta.Token, t.meta.Status == "destroyed", t.meta.Kind
	t.mu.Unlock()
	if gone || subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")), []byte(tok)) != 1 {
		http.Error(w, "forbidden", 403)
		return
	}
	st := s.workspaceStore()
	q := r.URL.Query()
	switch r.Method {
	case "GET":
		switch {
		case q.Get("catalog") != "":
			g, err := loadNextGuide()
			if err != nil {
				http.Error(w, err.Error(), 503)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			io.WriteString(w, g.Guide)
		case q.Get("history") != "":
			writeJSONResp(w, 200, st.history())
		case q.Get("design") != "":
			c, ok := s.designStore().get(q.Get("design"))
			if !ok {
				http.Error(w, "no such conversation", 404)
				return
			}
			writeJSONResp(w, 200, c)
		default:
			cur, err := st.state(0)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			var d wsDoc
			if len(cur.Doc) > 0 {
				json.Unmarshal(cur.Doc, &d)
			}
			d.Layouts, d.Splits = nil, nil // the browser's arrangement of panels; agents write layout trees
			for i := range d.Workspaces {
				d.Workspaces[i].ID = ""
			}
			out := map[string]any{"version": cur.Cursor, "entry": cur.Entry, "setup": d}
			st.mu.Lock()
			if st.viewing != "" {
				out["viewing"] = map[string]any{"workspace": st.viewing, "device": st.viewingOn, "since": st.viewingAt.UTC().Format(time.RFC3339)}
			}
			st.mu.Unlock()
			writeJSONResp(w, 200, out)
		}
	case "POST":
		if kind != "lead" {
			http.Error(w, "only the lead agent can change the workspace; ask it (send_message to the lead)", 403)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, wsMaxDoc))
		if err != nil {
			http.Error(w, "too large", 413)
			return
		}
		var req struct {
			Op       string          `json:"op"`
			V        int             `json:"v"`
			Label    string          `json:"label"`
			Setup    json.RawMessage `json:"setup"`
			DryRun   bool            `json:"dryRun"`
			Design   *designReq      `json:"design"`
			Building *buildingReq    `json:"building"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, "expected JSON", 400)
			return
		}
		if req.Building != nil {
			list, err := st.setBuilding(*req.Building, "lead", s.authName())
			if err != nil {
				http.Error(w, err.Error(), errorCode(err))
				return
			}
			writeJSONResp(w, 200, map[string]any{"building": list})
			return
		}
		if req.Design != nil {
			id, err := s.startDesign(*req.Design, s.authName())
			if err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			writeJSONResp(w, 202, map[string]any{"conversation": id})
			return
		}
		if req.Op != "" {
			if err := st.move(req.Op, req.V); err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			cur, _ := st.state(0)
			writeJSONResp(w, 200, map[string]any{"version": cur.Cursor, "entry": cur.Entry})
			return
		}
		var in map[string]json.RawMessage
		if err := json.Unmarshal(req.Setup, &in); err != nil || len(in) == 0 {
			http.Error(w, `expected {"setup": {theme?, workspaces?, summary?}}`, 400)
			return
		}
		cur, err := st.state(0)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		var curDoc wsDoc
		if len(cur.Doc) > 0 {
			json.Unmarshal(cur.Doc, &curDoc)
		}
		var gp *nextGuideFile
		if g, err := loadNextGuide(); err == nil {
			gp = &g
		}
		next, probs, err := mergeAgentDoc(curDoc, in, gp)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if len(probs) > 0 {
			writeJSONResp(w, 422, map[string]any{"problems": probs})
			return
		}
		if req.DryRun {
			writeJSONResp(w, 200, map[string]any{"ok": true, "dryRun": true})
			return
		}
		doc, _ := json.Marshal(next)
		e, err := st.commit(doc, "lead", s.authName(), cmpOr(strings.TrimSpace(req.Label), "Changed the workspace"), false)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSONResp(w, 200, map[string]any{"version": e.V, "entry": e})
	default:
		http.Error(w, "GET or POST", 405)
	}
}
