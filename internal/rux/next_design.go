package rux

// The design conversation: a client-neutral, server-side way to ask the composer to change the
// /next workspace, used by the terminal UI (rux) and open to the web app and to agents
// (rux workspace design). A client posts a request; the server runs the compose agent in the
// background with the catalog's own brief (guide.json's guide), repairs and validates what comes
// back (wsspec, the same checks as the browser), applies it within its scope and commits it as a
// new version by "composer", so it shows up live everywhere and can be undone. The client polls
// the conversation for the agent's turn. Earlier turns go with each request, so "make it darker"
// follows "make me a review workspace".
//
// Locking: designStore.mu guards the conversations; it's never held while running the agent or
// calling into the workspace store.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

const (
	designMaxConvs = 50
	designMaxTurns = 100
	designHistory  = 6 // earlier turns sent with a request
)

// designTurn is one turn: the person's request, or the composer's answer.
type designTurn struct {
	Role     string    `json:"role"` // user or agent
	Text     string    `json:"text"`
	At       time.Time `json:"at"`
	Problems []string  `json:"problems,omitempty"` // what the server repaired in the answer
	Version  int       `json:"version,omitempty"`  // the workspace version it made
	Error    string    `json:"error,omitempty"`
	Scope    string    `json:"scope,omitempty"`
}

// designClient says where the person is, so the composer can design for it.
type designClient struct {
	Kind   string `json:"kind,omitempty"` // terminal or web
	Device string `json:"device,omitempty"`
	Cols   int    `json:"cols,omitempty"`
	Rows   int    `json:"rows,omitempty"`
}

type designConv struct {
	ID        string       `json:"id"`
	Title     string       `json:"title"`
	Status    string       `json:"status"` // idle or composing
	Phase     string       `json:"phase,omitempty"`
	Workspace string       `json:"workspace,omitempty"`
	Created   time.Time    `json:"created"`
	Updated   time.Time    `json:"updated"`
	Turns     []designTurn `json:"turns"`
}

type designStore struct {
	mu     sync.Mutex
	dir    string
	loaded bool
	convs  map[string]*designConv
}

var (
	designStores   = map[string]*designStore{}
	designStoresMu sync.Mutex
	// designRun runs the compose agent (a variable so tests can fake it).
	designRun = func(ctx context.Context, agent, system, prompt, model string) (string, error) {
		for _, a := range composeAgents() {
			if a.ID == cmpOr(agent, "claude") && a.Available {
				return runComposeAgent(ctx, &a, system, prompt, model)
			}
		}
		for _, a := range composeAgents() {
			if agent == "" && a.Available {
				return runComposeAgent(ctx, &a, system, prompt, model)
			}
		}
		return "", errors.New("no compose agent (claude or codex) is installed on the authority's machine")
	}
	// designGuide reads the catalog guide (a variable so tests can supply one).
	designGuide = func() (*wsspec.Guide, error) {
		b, err := fs.ReadFile(webFS, "web/next/guide.json")
		if err != nil {
			return nil, errors.New("this rux was built without the /next app's guide")
		}
		return wsspec.ParseGuide(b)
	}
)

func (s *server) designStore() *designStore {
	designStoresMu.Lock()
	defer designStoresMu.Unlock()
	dir := filepath.Join(s.dataDir, "next", "design")
	if st := designStores[dir]; st != nil {
		return st
	}
	st := &designStore{dir: dir, convs: map[string]*designConv{}}
	designStores[dir] = st
	return st
}

func (st *designStore) loadLocked() {
	if st.loaded {
		return
	}
	st.loaded = true
	ents, _ := os.ReadDir(st.dir)
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(st.dir, e.Name()))
		if err != nil {
			continue
		}
		var c designConv
		if json.Unmarshal(b, &c) == nil && c.ID != "" {
			c.Status, c.Phase = "idle", "" // a run in flight when rux stopped is gone
			st.convs[c.ID] = &c
		}
	}
}

func (st *designStore) saveLocked(c *designConv) {
	if st.dir == "" {
		return
	}
	os.MkdirAll(st.dir, 0o700)
	b, _ := json.Marshal(c)
	writeFileAtomic(filepath.Join(st.dir, c.ID+".json"), b)
	// Keep the newest conversations only.
	if len(st.convs) > designMaxConvs {
		all := make([]*designConv, 0, len(st.convs))
		for _, x := range st.convs {
			all = append(all, x)
		}
		sort.Slice(all, func(i, j int) bool { return all[i].Updated.After(all[j].Updated) })
		for _, x := range all[designMaxConvs:] {
			if x.Status == "composing" {
				continue
			}
			delete(st.convs, x.ID)
			os.Remove(filepath.Join(st.dir, x.ID+".json"))
		}
	}
}

func (st *designStore) get(id string) (designConv, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.loadLocked()
	c, ok := st.convs[id]
	if !ok {
		return designConv{}, false
	}
	out := *c
	out.Turns = append([]designTurn{}, c.Turns...)
	return out, true
}

// designReq is a request to the composer.
type designReq struct {
	Conversation string       `json:"conversation"`
	Prompt       string       `json:"prompt"`
	Workspace    string       `json:"workspace"` // the workspace on screen (name or id)
	Client       designClient `json:"client"`
	Agent        string       `json:"agent"`
	Model        string       `json:"model"`
}

var errDesignBusy = errors.New("the composer is still working on this conversation's last request")

// start appends the request to its conversation (a new one when it names none) and runs the
// composer in the background. It returns the conversation's id.
func (s *server) startDesign(req designReq, by string) (string, error) {
	req.Prompt = strings.TrimSpace(req.Prompt)
	if req.Prompt == "" {
		return "", errors.New("say what to change")
	}
	if len(req.Prompt) > 8000 {
		return "", errors.New("the request is over 8000 characters")
	}
	st := s.designStore()
	st.mu.Lock()
	st.loadLocked()
	now := time.Now()
	c := st.convs[req.Conversation]
	if req.Conversation != "" && c == nil {
		st.mu.Unlock()
		return "", fmt.Errorf("no conversation %q", req.Conversation)
	}
	if c == nil {
		c = &designConv{ID: randHex(6), Title: clipText(req.Prompt, 60), Created: now}
		st.convs[c.ID] = c
	}
	if c.Status == "composing" {
		st.mu.Unlock()
		return "", errDesignBusy
	}
	if len(c.Turns) >= designMaxTurns {
		c.Turns = c.Turns[len(c.Turns)-designMaxTurns+2:]
	}
	history := append([]designTurn{}, c.Turns...)
	c.Turns = append(c.Turns, designTurn{Role: "user", Text: req.Prompt, At: now})
	c.Status, c.Phase, c.Updated = "composing", "composing", now
	if req.Workspace != "" {
		c.Workspace = req.Workspace
	}
	id := c.ID
	st.saveLocked(c)
	st.mu.Unlock()
	// A workspace asked for by a name it doesn't have yet is being built: screens go to it and
	// show its skeleton until the composer's answer lands (next_building.go).
	ws := s.workspaceStore()
	building := ""
	if name := strings.TrimSpace(req.Workspace); name != "" && len(name) <= 40 && !ws.hasWorkspace(name) {
		building = name
		ws.markBuilding(name, "composer", "")
	}
	go func() {
		s.runDesign(id, req, history, by)
		if building != "" {
			ws.doneBuilding(building) // made (the commit already ended it) or not
		}
	}()
	return id, nil
}

func (st *designStore) finish(id string, t designTurn) {
	st.mu.Lock()
	defer st.mu.Unlock()
	c := st.convs[id]
	if c == nil {
		return
	}
	t.At = time.Now()
	c.Turns = append(c.Turns, t)
	c.Status, c.Phase, c.Updated = "idle", "", t.At
	st.saveLocked(c)
}

func (st *designStore) phase(id, p string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if c := st.convs[id]; c != nil {
		c.Phase = p
	}
}

// designNote is what the composer is told about the conversation and the person's screen.
func designNote(req designReq, history []designTurn) string {
	var b strings.Builder
	switch req.Client.Kind {
	case "terminal":
		size := "wide (the desktop design applies)"
		switch {
		case req.Client.Cols < 100 || req.Client.Rows < 24:
			size = "compact (their phone design applies: panels become tabs, SplitViews stack)"
		case req.Client.Cols < 160:
			size = "medium (the tablet design applies)"
		}
		fmt.Fprintf(&b, "The person is in rux's terminal UI, %d×%d character cells: %s. Every block renders as text there: layouts, lists, Chat, charts (as braille and block characters) and controls work; a Graph (map or outline) shows as an outline tree; FileExplorer, CodeEditor, Terminal, Access, ThemeStudio and BlockGallery show only as a card pointing to the web app, so prefer other blocks for this person. Fonts and type sizes don't apply; colors, density, radius and borders do. Splits narrower than 28 columns become tabs.\n", req.Client.Cols, req.Client.Rows, size)
	case "web":
		if req.Client.Device != "" {
			fmt.Fprintf(&b, "The person is using the web app on a %s.\n", req.Client.Device)
		}
	}
	if len(history) > 0 {
		if len(history) > designHistory {
			history = history[len(history)-designHistory:]
		}
		b.WriteString("This continues a conversation about their interface; the earlier turns, oldest first:\n")
		for _, t := range history {
			text := t.Text
			if t.Error != "" {
				text = "(failed: " + t.Error + ")"
			}
			fmt.Fprintf(&b, "- %s: %s\n", map[string]string{"user": "They asked", "agent": "You answered"}[t.Role], clipText(text, 400))
		}
	}
	return strings.TrimSpace(b.String())
}

func (s *server) runDesign(id string, req designReq, history []designTurn, by string) {
	st := s.designStore()
	fail := func(err error) { st.finish(id, designTurn{Role: "agent", Error: err.Error()}) }
	g, err := designGuide()
	if err != nil {
		fail(err)
		return
	}
	ws := s.workspaceStore()
	cur, err := ws.state(0)
	if err != nil {
		fail(err)
		return
	}
	var doc wsspec.Doc
	if len(cur.Doc) > 0 {
		json.Unmarshal(cur.Doc, &doc)
	}
	active := req.Workspace
	for _, w := range doc.Workspaces {
		if w.ID == active {
			active = w.Name
		}
	}
	note := designNote(req, history)
	if active != "" && !hasWorkspace(doc, active) && len(doc.Workspaces) > 0 {
		note += fmt.Sprintf("\nThe workspace %q doesn't exist yet: create it, named exactly that, with scope \"workspace\"; keep the others as they are.", active)
	}
	base := wsspec.ComposePrompt(req.Prompt, &doc, active, note)
	ctx, cancel := context.WithTimeout(context.Background(), composeTimeout)
	defer cancel()
	text, err := designRun(ctx, req.Agent, g.Guide, base, req.Model)
	if err != nil {
		fail(err)
		return
	}
	setup, problems, err := wsspec.ParseSetup(text, g)
	if err != nil {
		st.phase(id, "repairing")
		retry := base + "\n\nYour previous answer couldn't be used:\n" + err.Error() + "\n\nReturn the corrected JSON object only."
		if text, err = designRun(ctx, req.Agent, g.Guide, retry, req.Model); err != nil {
			fail(err)
			return
		}
		if setup, problems, err = wsspec.ParseSetup(text, g); err != nil {
			fail(err)
			return
		}
	}
	// Apply onto the version in use now: the person may have changed something meanwhile.
	if cur, err = ws.state(0); err != nil {
		fail(err)
		return
	}
	doc = wsspec.Doc{}
	if len(cur.Doc) > 0 {
		json.Unmarshal(cur.Doc, &doc)
	}
	next, changed := wsspec.ApplyComposed(doc, setup, req.Workspace, func() string { return randHex(4) })
	turn := designTurn{Role: "agent", Text: cmpOr(setup.Summary, "Done."), Problems: problems, Scope: cmpOr(setup.Scope, "workspace")}
	if !changed {
		turn.Text = cmpOr(setup.Summary, "Nothing to change.")
		st.finish(id, turn)
		return
	}
	b, _ := json.Marshal(next)
	e, err := ws.commit(b, "composer", by, clipText(req.Prompt, 120), false)
	if err != nil {
		fail(err)
		return
	}
	turn.Version = e.V
	st.finish(id, turn)
}

// ---- HTTP ----

func (s *server) routesNextDesign(app *http.ServeMux) {
	app.HandleFunc("POST /api/next/design", s.handleDesignStart)
	app.HandleFunc("GET /api/next/design", s.handleDesignList)
	app.HandleFunc("GET /api/next/design/{id}", s.handleDesignGet)
}

// handleDesignStart is POST /api/next/design {conversation?, prompt, workspace?, client?, agent?,
// model?}: 202 {conversation}. Poll GET /api/next/design/{id} until its status is idle.
func (s *server) handleDesignStart(w http.ResponseWriter, r *http.Request) {
	var req designReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		httpErr(w, 400, "expected {prompt, conversation?, workspace?, client?}")
		return
	}
	by := "design chat"
	if req.Client.Kind == "terminal" {
		by = "terminal design chat"
	}
	id, err := s.startDesign(req, by)
	switch {
	case errors.Is(err, errDesignBusy):
		httpErr(w, 409, err.Error())
	case err != nil:
		httpErr(w, 400, err.Error())
	default:
		writeJSONResp(w, 202, map[string]any{"conversation": id})
	}
}

func (s *server) handleDesignGet(w http.ResponseWriter, r *http.Request) {
	c, ok := s.designStore().get(r.PathValue("id"))
	if !ok {
		httpErr(w, 404, "no such conversation")
		return
	}
	writeJSONResp(w, 200, c)
}

// handleDesignList is GET /api/next/design: the conversations, newest first, without turns.
func (s *server) handleDesignList(w http.ResponseWriter, r *http.Request) {
	st := s.designStore()
	st.mu.Lock()
	st.loadLocked()
	out := make([]designConv, 0, len(st.convs))
	for _, c := range st.convs {
		x := *c
		x.Turns = nil
		out = append(out, x)
	}
	st.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	writeJSONResp(w, 200, map[string]any{"conversations": out})
}

func hasWorkspace(d wsspec.Doc, name string) bool {
	for _, w := range d.Workspaces {
		if w.Name == name || w.ID == name {
			return true
		}
	}
	return false
}
