package rux

import (
	"bytes"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A workspace being built shows in every state answer, unchanged ones included, until a commit
// adds a workspace by that name, the agent says it's done, or it goes stale.
func TestWorkspaceBuilding(t *testing.T) {
	st := &wsStore{dir: t.TempDir()}
	st.commit(wsDocJSON(t, "Midnight", "A"), "starter", "", "Start", false)
	st.markBuilding("Review", "lead", "friday")
	st.markBuilding("Ops", "composer", "")
	s0, _ := st.state(0)
	if len(s0.Building) != 2 || s0.Building[0].Name != "Review" || s0.Building[0].By != "lead" || s0.Building[0].Who != "friday" {
		t.Fatalf("building: %+v", s0.Building)
	}
	if s, _ := st.state(s0.Rev); !s.Unchanged || len(s.Building) != 2 {
		t.Fatalf("an unchanged answer still says what's building: %+v", s)
	}
	st.commit(wsDocJSON(t, "Midnight", "A", "review"), "lead", "friday", "Review workspace", false)
	if s, _ := st.state(0); len(s.Building) != 1 || s.Building[0].Name != "Ops" {
		t.Fatalf("the commit with Review ends its build (names match without case): %+v", s.Building)
	}
	st.doneBuilding("ops")
	if s, _ := st.state(0); len(s.Building) != 0 {
		t.Fatalf("done: %+v", s.Building)
	}
	st.markBuilding("Old", "lead", "")
	st.mu.Lock()
	b := st.building["old"]
	b.Since = time.Now().Add(-wsBuildingTTL - time.Minute)
	st.building["old"] = b
	st.mu.Unlock()
	if s, _ := st.state(0); len(s.Building) != 0 {
		t.Fatalf("a stale build drops: %+v", s.Building)
	}
	if !st.hasWorkspace("REVIEW") || st.hasWorkspace("nope") {
		t.Fatal("hasWorkspace")
	}
	if _, err := st.setBuilding(buildingReq{Name: " "}, "lead", ""); err == nil {
		t.Fatal("a build needs a name")
	}
}

// Only the lead says it's building (rux workspace building NAME).
func TestWorkspaceBuildingFromTheLead(t *testing.T) {
	dir := dataTempDir(t)
	s := &server{threads: map[string]*thread{}, dataDir: dir}
	for id, kind := range map[string]string{"lead1": "lead", "w1": ""} {
		th, err := openThread(filepath.Join(dir, "threads", id), &threadMeta{ID: id, Token: "tok-" + id, Status: "idle", Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		s.threads[id] = th
	}
	call := func(id, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/workspace?thread="+id, bytes.NewReader([]byte(body)))
		r.Header.Set("Authorization", "Bearer tok-"+id)
		w := httptest.NewRecorder()
		s.handleWorkspaceGuest(w, r)
		return w
	}
	if w := call("w1", `{"building":{"name":"Review"}}`); w.Code != 403 {
		t.Fatalf("a worker: %d", w.Code)
	}
	if w := call("lead1", `{"building":{"name":"Review"}}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"Review","by":"lead"`) {
		t.Fatalf("the lead: %d %s", w.Code, w.Body)
	}
	if w := call("lead1", `{"building":{"name":"Review","done":true}}`); w.Code != 200 || strings.Contains(w.Body.String(), "Review") {
		t.Fatalf("done: %d %s", w.Code, w.Body)
	}
}
