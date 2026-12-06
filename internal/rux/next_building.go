package rux

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// Workspaces being built. While an agent makes a new workspace (the lead with rux workspace
// building NAME, then rux workspace set; the composer asked for a workspace that doesn't exist
// yet), the store lists its name here, and the app's screens go to it and draw a loading
// skeleton until it arrives (web/src/shell/building.ts). A commit that contains a workspace by
// that name ends it; so does the agent saying it's done, or wsBuildingTTL passing. It's kept in
// memory only: it's what's happening now, not a version.

const wsBuildingTTL = 15 * time.Minute

// wsBuilding is a workspace an agent is making.
type wsBuilding struct {
	Name  string    `json:"name"`
	By    string    `json:"by"`            // lead, composer or you
	Who   string    `json:"who,omitempty"` // the lead's name
	Since time.Time `json:"since"`
}

func buildingKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// markBuilding says an agent is making the workspace name.
func (st *wsStore) markBuilding(name, by, who string) wsBuilding {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.building == nil {
		st.building = map[string]wsBuilding{}
	}
	b := wsBuilding{Name: strings.TrimSpace(name), By: by, Who: who, Since: time.Now()}
	if old, ok := st.building[buildingKey(name)]; ok {
		b.Since = old.Since
	}
	st.building[buildingKey(name)] = b
	return b
}

// doneBuilding ends the build of name, made or not.
func (st *wsStore) doneBuilding(name string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	delete(st.building, buildingKey(name))
}

// buildingLocked lists the builds under way, oldest first, dropping stale ones.
func (st *wsStore) buildingLocked(now time.Time) []wsBuilding {
	var out []wsBuilding
	for k, b := range st.building {
		if now.Sub(b.Since) > wsBuildingTTL {
			delete(st.building, k)
			continue
		}
		out = append(out, b)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Since.Before(out[j-1].Since); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// builtLocked ends the builds of the workspaces a committed document has.
func (st *wsStore) builtLocked(names []string) {
	for _, n := range names {
		delete(st.building, buildingKey(n))
	}
}

// hasWorkspace reports whether the workspace in use has one named (or with the id) name.
func (st *wsStore) hasWorkspace(name string) bool {
	cur, err := st.state(0)
	if err != nil || len(cur.Doc) == 0 {
		return false
	}
	var d wsDoc
	json.Unmarshal(cur.Doc, &d)
	for _, w := range d.Workspaces {
		if strings.EqualFold(w.Name, strings.TrimSpace(name)) || w.ID == name {
			return true
		}
	}
	return false
}

// buildingReq is {"name", "done"}: the body of POST /api/next/workspace/building, and the
// "building" of the lead's POST /workspace.
type buildingReq struct {
	Name string `json:"name"`
	Done bool   `json:"done"`
}

// setBuilding applies req for by, answering what's being built now.
func (st *wsStore) setBuilding(req buildingReq, by, who string) ([]wsBuilding, error) {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 40 {
		return nil, &reqError{400, "say which workspace (its name, at most 40 characters)"}
	}
	if req.Done {
		st.doneBuilding(req.Name)
	} else {
		st.markBuilding(req.Name, by, who)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.buildingLocked(time.Now()), nil
}

// handleWorkspaceBuilding is POST /api/next/workspace/building: the web app's composer making a
// new workspace (by "composer"), so other screens show it too.
func (s *server) handleWorkspaceBuilding(w http.ResponseWriter, r *http.Request) {
	var req buildingReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		httpErr(w, 400, `expected {"name": "...", "done": false}`)
		return
	}
	list, err := s.workspaceStore().setBuilding(req, "composer", "")
	if err != nil {
		httpErr(w, errorCode(err), err.Error())
		return
	}
	writeJSONResp(w, 200, map[string]any{"building": list})
}
