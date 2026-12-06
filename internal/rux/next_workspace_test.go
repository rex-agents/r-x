package rux

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func wsDocJSON(t *testing.T, theme string, names ...string) json.RawMessage {
	t.Helper()
	d := wsDoc{Theme: json.RawMessage(`{"name":"` + theme + `"}`)}
	for _, n := range names {
		d.Workspaces = append(d.Workspaces, wsWorkspace{ID: strings.ToLower(n), Name: n, Layout: json.RawMessage(`"p"`),
			Panels: map[string]json.RawMessage{"p": json.RawMessage(`{"title":"Chat","spec":{"root":"c","elements":{"c":{"type":"Chat","props":{}}}}}`)}})
	}
	b, _ := json.Marshal(d)
	return b
}

func TestNextWorkspaceUndoRedoBranchesAndRestore(t *testing.T) {
	st := &wsStore{dir: t.TempDir()}
	v1, _ := st.commit(wsDocJSON(t, "Midnight", "A"), "starter", "", "Command center", false)
	v2, _ := st.commit(wsDocJSON(t, "Paper", "A"), "you", "", "Theme: Paper", false)
	if err := st.move("undo", 0); err != nil {
		t.Fatal(err)
	}
	if s, _ := st.state(0); s.Cursor != v1.V || !s.CanRedo || s.CanUndo {
		t.Fatalf("after undo: %+v", s)
	}
	if err := st.move("redo", 0); err != nil {
		t.Fatal(err)
	}
	if s, _ := st.state(0); s.Cursor != v2.V {
		t.Fatalf("redo went to %d, want %d", s.Cursor, v2.V)
	}
	// A change after an undo branches; the undone version stays in the history.
	st.move("undo", 0)
	v3, _ := st.commit(wsDocJSON(t, "Terminal", "A", "B"), "lead", "overlord", "Added B", false)
	h := st.history()
	if len(h.Entries) != 3 || v3.Parent != v1.V || len(h.Lineage) != 2 || h.Lineage[1] != v3.V {
		t.Fatalf("history after branching: %+v", h)
	}
	if err := st.move("restore", v2.V); err != nil {
		t.Fatal(err)
	}
	s, _ := st.state(0)
	var d wsDoc
	json.Unmarshal(s.Doc, &d)
	if s.Cursor != v2.V || !strings.Contains(string(d.Theme), "Paper") {
		t.Fatalf("restore: cursor %d theme %s", s.Cursor, d.Theme)
	}
	if st.move("restore", 99) == nil {
		t.Fatal("restored a version that doesn't exist")
	}
	// It survives a restart.
	again := &wsStore{dir: st.dir}
	if s2, _ := again.state(0); s2.Cursor != v2.V || len(again.history().Entries) != 3 {
		t.Fatalf("reloaded: %+v", s2)
	}
}

func TestNextWorkspaceCoalescesBursts(t *testing.T) {
	st := &wsStore{dir: t.TempDir()}
	st.commit(wsDocJSON(t, "Midnight", "A"), "starter", "", "Start", false)
	a, _ := st.commit(wsDocJSON(t, "Midnight", "A"), "you", "", "Rearranged panels", true)
	b, _ := st.commit(wsDocJSON(t, "Midnight", "A", "B"), "you", "", "Rearranged panels", true)
	if a.V != b.V || len(st.history().Entries) != 2 || b.Stats.Workspaces != 2 {
		t.Fatalf("a drag burst should be one version: %d %d %+v", a.V, b.V, st.history().Entries)
	}
	if c, _ := st.commit(wsDocJSON(t, "Paper", "A", "B"), "you", "", "Theme: Paper", true); c.V == b.V {
		t.Fatal("a different change coalesced")
	}
}

func TestNextWorkspaceMergeKeepsUnchangedWorkspaces(t *testing.T) {
	var cur wsDoc
	json.Unmarshal(wsDocJSON(t, "Midnight", "A", "B"), &cur)
	cur.Layouts = map[string]json.RawMessage{"a": json.RawMessage(`{"grid":1}`), "b": json.RawMessage(`{"grid":2}`)}
	// Only a theme: workspaces and their arrangement stay.
	next, probs, err := mergeAgentDoc(cur, map[string]json.RawMessage{"theme": json.RawMessage(`{"name":"Paper"}`)}, nil)
	if err != nil || len(probs) > 0 || len(next.Workspaces) != 2 || len(next.Layouts) != 2 || !strings.Contains(string(next.Theme), "Paper") {
		t.Fatalf("theme only: %v %v %+v", err, probs, next)
	}
	// Workspaces as the agent reads them (no ids): A unchanged keeps its id and layout; B changed gets a new one.
	in := `[{"name":"A","layout":"p","panels":{"p":{"title":"Chat","spec":{"root":"c","elements":{"c":{"type":"Chat","props":{}}}}}}},
	         {"name":"B","layout":{"split":"row","children":["p","q"]},"panels":{"p":{"title":"Chat","spec":{"root":"c","elements":{"c":{"type":"Chat","props":{}}}}},"q":{"title":"Map","spec":{"root":"m","elements":{"m":{"type":"AgentMap","props":{}}}}}}}]`
	next, probs, err = mergeAgentDoc(cur, map[string]json.RawMessage{"workspaces": json.RawMessage(in)}, &nextGuideFile{Blocks: []string{"Chat", "AgentMap"}})
	if err != nil || len(probs) > 0 {
		t.Fatal(err, probs)
	}
	if next.Workspaces[0].ID != "a" || string(next.Layouts["a"]) != `{"grid":1}` || next.Workspaces[1].ID == "b" || next.Layouts["b"] != nil {
		t.Fatalf("ids/layouts: %+v %v", next.Workspaces, next.Layouts)
	}
}

func TestNextWorkspaceReportsAgentMistakes(t *testing.T) {
	in := `[{"name":"X","layout":{"split":"row","children":["p","ghost"]},"panels":{"p":{"title":"","spec":{"root":"nope","elements":{"c":{"type":"Bogus","children":["missing"]}}}},"extra":{"title":"E","spec":{"root":"e","elements":{"e":{"type":"Chat"}}}}}}]`
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": json.RawMessage(in)}, &nextGuideFile{Blocks: []string{"Chat"}})
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{`panel "ghost"`, `"extra" isn't in the layout`, "needs a title", `spec.root "nope"`, `unknown block type "Bogus"`, `child "missing"`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
}

func TestNextWorkspaceGuestOnlyLeadWrites(t *testing.T) {
	dir := dataTempDir(t)
	s := &server{threads: map[string]*thread{}, dataDir: dir}
	mk := func(id, kind string) {
		th, err := openThread(filepath.Join(dir, "threads", id), &threadMeta{ID: id, Token: "tok-" + id, Status: "idle", Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		s.threads[id] = th
	}
	mk("lead1", "lead")
	mk("w1", "")
	s.workspaceStore().commit(wsDocJSON(t, "Midnight", "A"), "starter", "", "Start", false)
	call := func(id, tok, method, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/workspace?thread="+id, bytes.NewReader([]byte(body)))
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		s.handleWorkspaceGuest(w, r)
		return w
	}
	if w := call("w1", "wrong", "GET", ""); w.Code != 403 {
		t.Fatalf("bad token: %d", w.Code)
	}
	if w := call("w1", "tok-w1", "GET", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"A"`) || strings.Contains(w.Body.String(), `"id"`) {
		t.Fatalf("worker read: %d %s", w.Code, w.Body)
	}
	set := `{"setup":{"theme":{"name":"Paper"}},"label":"Calmer theme"}`
	if w := call("w1", "tok-w1", "POST", set); w.Code != 403 {
		t.Fatalf("a worker changed the workspace: %d", w.Code)
	}
	if w := call("lead1", "tok-lead1", "POST", set); w.Code != http.StatusOK {
		t.Fatalf("lead write: %d %s", w.Code, w.Body)
	}
	cur, _ := s.workspaceStore().state(0)
	if cur.Entry == nil || cur.Entry.By != "lead" || cur.Entry.Label != "Calmer theme" || cur.Entry.Stats.Theme != "Paper" {
		t.Fatalf("entry: %+v", cur.Entry)
	}
	if w := call("lead1", "tok-lead1", "POST", `{"op":"undo"}`); w.Code != 200 {
		t.Fatalf("lead undo: %d %s", w.Code, w.Body)
	}
	if w := call("lead1", "tok-lead1", "POST", `{"setup":{"workspaces":[]}}`); w.Code != 422 {
		t.Fatalf("empty workspaces should be refused with problems: %d %s", w.Code, w.Body)
	}
}
