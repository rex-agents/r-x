package rux

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Local sessions: rux claude and rux codex run an agent on the user's own machine as the
// authority's lead, or as a project's manager, with the same rux MCP tools a lead or manager
// thread has. A thread's runner authenticates to /mcp on the guest listener with its thread's
// token; a local session has no thread, so it asks the authority for a token of its own:
//
//	POST   /api/local/sessions {project?, lead?, dir?, repo?, client?} mints one, and says who
//	                                         the session is (scope, name, system prompt)
//	POST   /api/local/mcp                    the MCP server, with Authorization: Bearer TOKEN
//	DELETE /api/local/sessions               revokes the bearer's token, when the session ends
//
// All three answer only requests from this machine (localOnly: the unix socket, or loopback
// without proxy headers), so the tailnet web app can't mint or use one. Tokens live in memory
// only, are never valid on the guest listener, and lapse after localSessionIdle without use or
// when the authority restarts.

const localSessionIdle = 12 * time.Hour

type localSessions struct {
	mu sync.Mutex
	m  map[string]*localSession // by token
}

type localSession struct {
	t    *thread // a stand-in lead or manager: never stored or run, it scopes the MCP tools
	used time.Time
}

// localSessionReq is what rux claude and rux codex send to start a session.
type localSessionReq struct {
	Project string `json:"project,omitempty"` // a project id or name; "" picks one from dir and repo
	Lead    bool   `json:"lead,omitempty"`    // the lead, whatever the directory
	Dir     string `json:"dir,omitempty"`     // the session's working directory
	Repo    string `json:"repo,omitempty"`    // its checkout's origin remote
	Client  string `json:"client,omitempty"`  // "rux claude" or "rux codex", for the prompt
}

// localSessionView is the authority's answer: the token and who the session is.
type localSessionView struct {
	Token        string   `json:"token"`
	ID           string   `json:"id"`
	Kind         string   `json:"kind"` // "lead" or "manager"
	Project      string   `json:"project,omitempty"`
	ProjectName  string   `json:"project_name,omitempty"`
	Name         string   `json:"name,omitempty"` // the authority's name: its host's
	MCPPath      string   `json:"mcp_path"`
	SystemPrompt string   `json:"system_prompt"`
	Tools        []string `json:"tools"` // the MCP tools' names
}

func newToken(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// localSessionFor returns the session a token belongs to, renewing it, or nil.
func (s *server) localSessionFor(tok string) *thread {
	if tok == "" {
		return nil
	}
	ls := &s.local
	ls.mu.Lock()
	defer ls.mu.Unlock()
	now := time.Now()
	var found *localSession
	for k, v := range ls.m {
		if now.Sub(v.used) > localSessionIdle {
			delete(ls.m, k)
			continue
		}
		if subtle.ConstantTimeCompare([]byte(k), []byte(tok)) == 1 {
			found = v
		}
	}
	if found == nil {
		return nil
	}
	found.used = now
	return found.t
}

// localProjectFor picks the project a local session in dir (with origin repo) manages: one
// whose directory holds dir (the deepest), else one with the same repo. Called with s.mu held.
func (s *server) localProjectForLocked(dir, repo string) *project {
	var best *project
	if dir != "" {
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			dir = r
		}
		for _, p := range s.projects {
			if p.Archived || p.Dir == "" || (p.Authority != "" && p.Authority != s.authName()) || !underDir(p.Dir, dir) {
				continue
			}
			if best == nil || len(p.Dir) > len(best.Dir) {
				best = p
			}
		}
		if best != nil {
			return best
		}
	}
	if repo, err := normalizeRepo(strings.TrimSpace(repo)); err == nil {
		for _, p := range s.projects {
			if !p.Archived && p.Repo != "" && strings.EqualFold(p.Repo, repo) && (best == nil || p.Created.Before(best.Created)) {
				best = p
			}
		}
	}
	return best
}

// handleLocalSessionCreate is POST /api/local/sessions.
func (s *server) handleLocalSessionCreate(w http.ResponseWriter, r *http.Request) {
	if !localOnly(r) {
		httpErr(w, 403, "local sessions can only be started from this machine")
		return
	}
	var req localSessionReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		httpErr(w, 400, "bad request: "+err.Error())
		return
	}
	var proj project
	kind := "lead"
	s.mu.Lock()
	if !req.Lead {
		var p *project
		if want := strings.TrimSpace(req.Project); want != "" {
			p = s.projects[want]
			for _, q := range s.projects {
				if p == nil && !q.Archived && strings.EqualFold(q.Name, want) {
					p = q
				}
			}
			if p == nil {
				s.mu.Unlock()
				httpErr(w, 404, "there's no project "+want+" (rux project ls lists them)")
				return
			}
		} else {
			p = s.localProjectForLocked(req.Dir, req.Repo)
		}
		if p != nil {
			proj, kind = *p, "manager"
		}
	}
	s.mu.Unlock()

	id := "local-" + newToken(4)
	t := &thread{meta: threadMeta{ID: id, Title: "local " + kind, Kind: kind, Project: proj.ID, Status: "running", Connected: true}}
	tok := newToken(32)
	s.local.mu.Lock()
	if s.local.m == nil {
		s.local.m = map[string]*localSession{}
	}
	s.local.m[tok] = &localSession{t: t, used: time.Now()}
	s.local.mu.Unlock()

	name := s.authName()
	prompt := agentPrompt{Role: kind, Project: cmpOr(proj.Name, proj.ID), Authority: name, Notes: proj.Notes, Local: true, Client: req.Client}
	tools := make([]string, len(managerTools))
	for i, tl := range managerTools {
		tools[i] = tl.Name
	}
	writeJSONResp(w, 201, localSessionView{Token: tok, ID: id, Kind: kind, Project: proj.ID, ProjectName: cmpOr(proj.Name, proj.ID),
		Name: name, MCPPath: "/api/local/mcp", SystemPrompt: prompt.String(), Tools: tools})
}

// handleLocalSessionDelete is DELETE /api/local/sessions: the bearer's session ends.
func (s *server) handleLocalSessionDelete(w http.ResponseWriter, r *http.Request) {
	if !localOnly(r) {
		httpErr(w, 403, "local sessions can only be ended from this machine")
		return
	}
	tok := clientToken(r)
	s.local.mu.Lock()
	_, ok := s.local.m[tok]
	delete(s.local.m, tok)
	s.local.mu.Unlock()
	if !ok {
		httpErr(w, 404, "no such session")
		return
	}
	w.WriteHeader(204)
}

// handleLocalMCP is POST /api/local/mcp: the rux MCP server for a local session.
func (s *server) handleLocalMCP(w http.ResponseWriter, r *http.Request) {
	if !localOnly(r) {
		http.Error(w, "forbidden: local sessions' MCP is only served to this machine", 403)
		return
	}
	mgr := s.localSessionFor(clientToken(r))
	if mgr == nil {
		http.Error(w, "forbidden", 403)
		return
	}
	s.serveMCP(w, r, mgr)
}
