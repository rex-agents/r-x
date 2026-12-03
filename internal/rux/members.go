package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// Multiplayer, the first step: the owner (--allow-user) shares threads with friends, who
// watch them live and leave feedback. A friend never talks to an agent: the agents run on the
// owner's Claude sign-in, which is the owner's alone. Feedback is a rux_feedback event in the
// thread, and "send to agent" is the owner forwarding it as their own message, quoted.
//
// Friends get in by Tailscale: the owner shares the machine with them, and `tailscale serve`
// sets Tailscale-User-Login on their requests. A member's requests go to guestApp, which only
// serves the threads shared with them (read-only) and their feedback.

type member struct {
	Login string    `json:"login"`
	Name  string    `json:"name,omitempty"`
	Added time.Time `json:"added"`
}

func (s *server) membersPath() string { return filepath.Join(s.dataDir, "members.json") }

func (s *server) loadMembers() []member {
	var ms []member
	if b, err := os.ReadFile(s.membersPath()); err == nil {
		json.Unmarshal(b, &ms)
	}
	return ms
}

func (s *server) saveMembers(ms []member) error {
	b, _ := json.MarshalIndent(ms, "", "  ")
	tmp := s.membersPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.membersPath())
}

// memberFor is the member with this login, or nil. The owner isn't a member.
func (s *server) memberFor(login string) *member {
	if login == "" || strings.EqualFold(login, s.allowUser) {
		return nil
	}
	s.membersMu.Lock()
	defer s.membersMu.Unlock()
	for _, m := range s.loadMembers() {
		if strings.EqualFold(m.Login, login) {
			return &m
		}
	}
	return nil
}

func (m *member) display() string {
	if m.Name != "" {
		return m.Name
	}
	name, _, _ := strings.Cut(m.Login, "@")
	return name
}

type guestKey struct{}

// guestOf is the member a request is from, set by userOnly for a friend's request.
func guestOf(r *http.Request) *member {
	m, _ := r.Context().Value(guestKey{}).(*member)
	return m
}

func withGuest(r *http.Request, m *member) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), guestKey{}, m))
}

// sharedWith says t is shared with login.
func sharedWith(t *thread, login string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.ContainsFunc(t.meta.Shared, func(l string) bool { return strings.EqualFold(l, login) })
}

// guestApp is everything a friend can reach: the app's files, the look (theme, persona), the
// threads shared with them, read-only, and feedback on those.
func (s *server) guestApp(static http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", static)
	mux.HandleFunc("GET /api/me", s.handleMe)
	mux.HandleFunc("GET /api/theme", s.handleTheme)
	mux.HandleFunc("GET /api/persona", s.handlePersona)
	mux.HandleFunc("GET /api/shared", s.handleShared)
	mux.HandleFunc("GET /api/github/pr", s.handleFriendPR)
	shared := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			g := guestOf(r)
			t := s.get(r.PathValue("id"))
			if g == nil || t == nil || !sharedWith(t, g.Login) {
				httpErr(w, 404, "this thread isn't shared with you")
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /api/threads/{id}", shared(func(w http.ResponseWriter, r *http.Request) {
		writeJSONResp(w, 200, guestView(s.get(r.PathValue("id"))))
	}))
	mux.HandleFunc("GET /api/threads/{id}/events", shared(s.handleEvents))
	mux.HandleFunc("GET /api/threads/{id}/events/page", shared(s.handleEventsPage))
	mux.HandleFunc("GET /api/threads/{id}/assets/{file}", shared(s.handleAssetGet))
	mux.HandleFunc("GET /api/threads/{id}/events/{ev}/img/{n}", shared(s.handleEventImage))
	mux.HandleFunc("GET /api/threads/{id}/subagents/{sub}/events/{ev}/img/{n}", shared(s.subAgent(s.handleEventImage)))
	mux.HandleFunc("GET /api/threads/{id}/subagents/{sub}/events", shared(s.subAgent(s.handleEvents)))
	mux.HandleFunc("GET /api/threads/{id}/subagents/{sub}/events/page", shared(s.subAgent(s.handleEventsPage)))
	mux.HandleFunc("POST /api/threads/{id}/feedback", shared(s.handleFeedback))
	deny := func(w http.ResponseWriter, r *http.Request) {
		httpErr(w, 403, "guests can only see the threads shared with them")
	}
	for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		mux.HandleFunc(m+" /api/", deny)
	}
	return mux
}

// guestView is what a friend sees of a thread: no guest names, paths or settings.
func guestView(t *thread) map[string]any {
	m := t.view()
	return map[string]any{"id": m.ID, "title": m.Title, "kind": m.Kind, "status": m.Status, "repo": m.Repo, "branch": m.Branch,
		"replied": m.Replied, "updated": m.Updated, "created": m.Created, "guest_view": true}
}

// handleMe is GET /api/me: who the web app is talking to, so it knows which app to be.
func (s *server) handleMe(w http.ResponseWriter, r *http.Request) {
	owner, _, _ := strings.Cut(s.allowUser, "@") // the person, not the authority's name
	if g := guestOf(r); g != nil {
		writeJSONResp(w, 200, map[string]any{"role": "guest", "login": g.Login, "name": g.display(), "owner": owner})
		return
	}
	writeJSONResp(w, 200, map[string]any{"role": "owner", "login": r.Header.Get("Tailscale-User-Login"), "owner": owner})
}

// handleShared is GET /api/shared: the threads shared with the friend asking, newest first.
func (s *server) handleShared(w http.ResponseWriter, r *http.Request) {
	g := guestOf(r)
	out := []map[string]any{}
	for _, t := range s.allThreads() {
		if g != nil && sharedWith(t, g.Login) {
			v := guestView(t)
			v["project"] = s.projectName(t.view().Project)
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["updated"].(time.Time).After(out[j]["updated"].(time.Time)) })
	writeJSONResp(w, 200, out)
}

// ---- the owner's side ----

// handleMembers is GET /api/members: the friends, with the threads shared with each.
func (s *server) handleMembers(w http.ResponseWriter, r *http.Request) {
	s.membersMu.Lock()
	ms := s.loadMembers()
	s.membersMu.Unlock()
	type out struct {
		member
		Threads []string `json:"threads"`
	}
	res := []out{}
	for _, m := range ms {
		o := out{member: m, Threads: []string{}}
		for _, t := range s.allThreads() {
			if sharedWith(t, m.Login) {
				o.Threads = append(o.Threads, t.view().ID)
			}
		}
		res = append(res, o)
	}
	writeJSONResp(w, 200, map[string]any{"owner": s.allowUser, "members": res})
}

// handleMemberAdd is POST /api/members {login, name}.
func (s *server) handleMemberAdd(w http.ResponseWriter, r *http.Request) {
	if s.allowUser == "" {
		httpErr(w, 409, "sharing needs rux serve --allow-user (your Tailscale login), so rux can tell you and your friends apart")
		return
	}
	var req member
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req) != nil {
		httpErr(w, 400, "bad JSON")
		return
	}
	req.Login, req.Name = strings.TrimSpace(req.Login), strings.TrimSpace(req.Name)
	if !validLogin(req.Login) {
		httpErr(w, 400, "a Tailscale login looks like name@github or name@example.com")
		return
	}
	if strings.EqualFold(req.Login, s.allowUser) {
		httpErr(w, 400, "that's you")
		return
	}
	s.membersMu.Lock()
	defer s.membersMu.Unlock()
	ms := s.loadMembers()
	i := slices.IndexFunc(ms, func(m member) bool { return strings.EqualFold(m.Login, req.Login) })
	if i >= 0 {
		if req.Name != "" {
			ms[i].Name = clipText(req.Name, 40)
		}
	} else {
		ms = append(ms, member{Login: req.Login, Name: clipText(req.Name, 40), Added: time.Now()})
	}
	if err := s.saveMembers(ms); err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	writeJSONResp(w, 200, map[string]bool{"ok": true})
}

func validLogin(l string) bool {
	if len(l) < 3 || len(l) > 120 || !strings.Contains(l, "@") || strings.ContainsAny(l, " \t\r\n/\\\"'<>") {
		return false
	}
	return true
}

// handleMemberRemove is DELETE /api/members/{login}: they lose every thread too.
func (s *server) handleMemberRemove(w http.ResponseWriter, r *http.Request) {
	login := r.PathValue("login")
	s.membersMu.Lock()
	ms := s.loadMembers()
	ms = slices.DeleteFunc(ms, func(m member) bool { return strings.EqualFold(m.Login, login) })
	err := s.saveMembers(ms)
	s.membersMu.Unlock()
	if err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	for _, t := range s.allThreads() {
		s.setShared(t, login, false)
	}
	writeJSONResp(w, 200, map[string]bool{"ok": true})
}

// handleShare is PUT /api/threads/{id}/share {login, shared}.
func (s *server) handleShare(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	var req struct {
		Login  string `json:"login"`
		Shared bool   `json:"shared"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req) != nil {
		httpErr(w, 400, "bad JSON")
		return
	}
	if req.Shared && s.memberFor(req.Login) == nil {
		httpErr(w, 400, "add them as a friend first")
		return
	}
	s.setShared(t, req.Login, req.Shared)
	writeJSONResp(w, 200, map[string]any{"shared": t.view().Shared})
}

func (s *server) setShared(t *thread, login string, on bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	has := slices.ContainsFunc(t.meta.Shared, func(l string) bool { return strings.EqualFold(l, login) })
	switch {
	case on && !has:
		t.meta.Shared = append(t.meta.Shared, login)
	case !on && has:
		t.meta.Shared = slices.DeleteFunc(t.meta.Shared, func(l string) bool { return strings.EqualFold(l, login) })
	default:
		return
	}
	t.saveMeta()
	if t.onStatus != nil {
		t.onStatus()
	}
}

// ---- feedback ----

// handleFeedback is POST /api/threads/{id}/feedback {text, ref}: a friend's note on the
// thread, optionally about one of its events (ref, an event id). It goes in the thread as a
// rux_feedback event, which the agent never sees.
func (s *server) handleFeedback(w http.ResponseWriter, r *http.Request) {
	g := guestOf(r)
	t := s.get(r.PathValue("id"))
	if g == nil || t == nil {
		httpErr(w, 403, "only a friend leaves feedback")
		return
	}
	var req struct {
		Text string `json:"text"`
		Ref  int64  `json:"ref"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req) != nil || strings.TrimSpace(req.Text) == "" {
		httpErr(w, 400, "text is required")
		return
	}
	fid := "fb-" + randHex(4)
	ev := []any{"rux_feedback", "fid", fid, "login", g.Login, "name", g.display(), "text", clipText(strings.TrimSpace(req.Text), 8000)}
	if req.Ref > 0 {
		ev = append(ev, "ref", req.Ref, "about", s.eventGist(t, req.Ref))
	}
	t.event(ruxEv(ev[0].(string), ev[1:]...))
	writeJSONResp(w, 201, map[string]string{"fid": fid})
}

// handleFeedbackSend is POST /api/threads/{id}/feedback/{fid}/send {text}: the owner forwards
// a friend's note to the agent as their own message (text, if given, is the owner's edit).
func (s *server) handleFeedbackSend(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req)
	fid := r.PathValue("fid")
	fb, sent := s.findFeedback(t, fid)
	if fb == nil {
		httpErr(w, 404, "no such feedback")
		return
	}
	if sent {
		httpErr(w, 409, "already sent")
		return
	}
	text := cmpOr(strings.TrimSpace(req.Text), fb.Text)
	var b strings.Builder
	fmt.Fprintf(&b, "Feedback from %s", cmpOr(fb.Name, fb.Login))
	if fb.About != "" {
		fmt.Fprintf(&b, ", about %s", fb.About)
	}
	b.WriteString(":\n\n")
	for _, l := range strings.Split(text, "\n") {
		b.WriteString("> " + l + "\n")
	}
	if _, err := s.enqueueUser(t, wireMsg{T: "user", Text: strings.TrimRight(b.String(), "\n")}, false); err != nil {
		httpErr(w, 409, err.Error())
		return
	}
	t.event(ruxEv("rux_feedback_sent", "fid", fid))
	writeJSONResp(w, 202, map[string]bool{"ok": true})
}

type feedbackEv struct {
	Type, Fid, Login, Name, Text, About string
}

// findFeedback is the rux_feedback event fid in t, and whether it was sent already.
func (s *server) findFeedback(t *thread, fid string) (*feedbackEv, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var fb *feedbackEv
	sent := false
	note := func(l []byte) bool {
		if !bytes.Contains(l, []byte(fid)) {
			return true
		}
		var se storedEvent
		if json.Unmarshal(l, &se) != nil {
			return true
		}
		var e feedbackEv
		if json.Unmarshal(se.Ev, &e) != nil || e.Fid != fid {
			return true
		}
		switch e.Type {
		case "rux_feedback":
			fb = &e
		case "rux_feedback_sent":
			sent = true
		}
		return true
	}
	for _, l := range t.events {
		note(l)
	}
	if fb == nil && t.evBase > 0 { // an older note: the log has it
		t.diskReaderLocked().scan(note)
	}
	return fb, sent
}

// eventGist is a short description of event id in t, for a note about it: the start of a
// reply, a shared file's name, or a UI block's title.
func (s *server) eventGist(t *thread, id int64) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	line := t.eventLocked(id)
	if line == nil {
		return ""
	}
	var se storedEvent
	if json.Unmarshal(line, &se) != nil {
		return ""
	}
	var e struct {
		Type, Name, Caption, Title, Text string
		Message                          struct {
			Content []struct{ Type, Text string }
		}
	}
	json.Unmarshal(se.Ev, &e)
	quote := func(s string) string {
		s = strings.Join(strings.Fields(s), " ")
		return "“" + clipText(s, 160) + "”"
	}
	switch e.Type {
	case "assistant":
		for _, c := range e.Message.Content {
			if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
				return "your message " + quote(c.Text)
			}
		}
	case "rux_asset":
		return "the file " + cmpOr(e.Caption, e.Name)
	case "rux_ui":
		return "the UI " + quote(cmpOr(e.Title, "block"))
	case "rux_user":
		return "the message " + quote(e.Text)
	}
	return ""
}
