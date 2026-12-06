package rux

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/quorum"
)

// The authority's side of the quorum (internal/rux/quorum): the Node, its listener, the host
// report, placement and the proxy to the authority that owns a thread.

// quorumOptions are what startQuorum needs beyond the server itself.
type quorumOptions struct {
	Listener  net.Listener         // the quorum listener (default port 7710)
	Advertise string               // where other authorities reach it
	Vault     quorum.VaultProvider // the vault host's secrets (default: this host's rix)
	Logf      func(string, ...any) // default log.Printf
	Tune      func(*quorum.Config) // tests: faster reports, rafts
}

// startQuorum creates the Node, starts it (joining or leading its pack when ~/.rux/quorum.json
// says it's in one; `rux quorum create|join` later bring it up without a restart through the
// admin socket), and serves /quorum/* on the listener.
func (s *server) startQuorum(ctx context.Context, o quorumOptions) error {
	if o.Logf == nil {
		o.Logf = log.Printf
	}
	if o.Vault == nil {
		o.Vault = &hostVault{base: quorum.RixVault{}, local: newLocalVault()}
	}
	cfg := quorum.Config{Dir: s.dataDir, Name: s.authName(), NameNow: s.authName, AdvertiseURL: o.Advertise,
		LocalReport: s.quorumReport, Execute: s.executePlacement, Vault: o.Vault, Logf: o.Logf,
		SSHAgentSocket: rixPackAgent, SSHAgentRelease: rixPackAgentRelease,
		LeaderVault: func() bool { return s.defaultVault() == "leader" }}
	if o.Tune != nil {
		o.Tune(&cfg)
	}
	node, err := quorum.New(cfg)
	if err != nil {
		return err
	}
	s.node = node
	s.SetVaultSource("leader", NewLeaderVault(node))
	if err := node.Start(ctx); err != nil {
		return err
	}
	if o.Listener != nil {
		mux := http.NewServeMux()
		mux.Handle("/quorum/", node.Handler())
		mux.HandleFunc("/quorum/proxy/", s.handleQuorumProxy)
		mux.HandleFunc("/quorum/act/", s.handleQuorumAct)
		mux.HandleFunc("POST /quorum/wake", s.handleQuorumWake)
		mux.HandleFunc("POST /quorum/push", s.handleQuorumPush)
		mux.HandleFunc("POST /quorum/mcp", s.handleQuorumMCP)
		mux.HandleFunc("POST /quorum/schedules", s.handleQuorumSchedules)
		srv := &http.Server{Handler: mux}
		go srv.Serve(o.Listener)
		go func() { <-ctx.Done(); srv.Close() }()
	}
	return nil
}

// quorumReport is the host report this authority pushes to the leader.
func (s *server) quorumReport(ctx context.Context) quorum.Report {
	h := s.localHost()
	rep := quorum.Report{Host: quorum.HostInfo{OS: h.OS, CPUs: h.CPUs, Mem: h.Mem, MemUsed: h.MemUsed, Disk: h.Disk, DiskFree: h.DiskFree, Load: h.Load, GuestsMax: h.GuestsMax, GuestsUsed: h.GuestsUsed, Caps: h.Caps, Update: updateJSON(h.Update)},
		Threads: []json.RawMessage{}, Subagents: []json.RawMessage{}, Started: s.started.UTC().Format(time.RFC3339)}
	for _, g := range s.localGuests() {
		if b, err := json.Marshal(g); err == nil {
			rep.Guests = append(rep.Guests, b)
		}
	}
	for _, n := range s.localNodes() {
		if b, err := json.Marshal(n); err == nil {
			rep.Nodes = append(rep.Nodes, b)
		}
	}
	for _, c := range s.clients.list() {
		if b, err := json.Marshal(c); err == nil {
			rep.Clients = append(rep.Clients, b)
		}
	}
	for _, t := range s.threadSummaries() {
		if b, err := json.Marshal(t); err == nil {
			rep.Threads = append(rep.Threads, b)
		}
	}
	return rep
}

// executePlacement runs a placement the leader chose for this authority: it starts the thread.
// The quorum has already checked the placement's term.
func (s *server) executePlacement(ctx context.Context, p quorum.Placement) (json.RawMessage, error) {
	var req createReq
	if err := json.Unmarshal(p.Payload, &req); err != nil {
		return nil, fmt.Errorf("bad placement payload: %v", err)
	}
	if err := s.placedRequest(&req, p.Requester); err != nil {
		return nil, err
	}
	t, err := s.createThread(req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(s.viewOf(t))
}

// placedRequest keeps a create that another authority placed here to what it may ask of this
// one. The payload is the requester's, so nothing in it reaches past a sandboxed thread of
// its own: no project of this authority's (a local directory, say), no existing guest, no
// thread here as its parent, and this authority's own vault only as its default. It runs on
// the host only where this authority's own zone for the repo's project allows host.
func (s *server) placedRequest(req *createReq, requester string) error {
	req.Kind = ""
	req.Project = "" // createPlaced sends the repo instead; the project here is the repo's
	req.Share = nil
	req.Placement.Authority = s.authName()
	if strings.TrimSpace(req.Guest) != "" {
		return &reqError{403, "a thread placed from another authority can't run in an existing guest here; start it on " + s.authName() + " itself"}
	}
	if req.Vault != "leader" {
		req.Vault = "" // this authority's default
	}
	if req.Parent != "" || req.ParentAuthority != "" {
		// Its parent runs where it was placed from.
		if req.Parent == "" || req.ParentAuthority != requester {
			return &reqError{403, fmt.Sprintf("a thread placed by %s can only have a parent on %s", requester, requester)}
		}
	}
	if req.Placement.Local {
		r, err := normalizeRepo(strings.TrimSpace(req.Repo))
		if err != nil || !slices.Contains(s.projectZone(projectIDFor(r)), "host") {
			return &reqError{403, fmt.Sprintf("authority %s runs a thread placed from %s on the host only when its own zone for the project allows host", s.authName(), requester)}
		}
	}
	return nil
}

// createPlaced starts a thread where the pack puts it: here, or on another authority, which
// the leader chooses unless the request pins one. It returns the thread as /api/threads does.
func (s *server) createPlaced(ctx context.Context, req createReq) (any, error) {
	inPack := s.node != nil && s.node.InPack()
	if inPack && s.dirProjectOwned(req.Project) {
		// A local directory only exists on this authority, so its threads run here.
		if a := strings.TrimSpace(req.Placement.Authority); a != "" && a != s.authName() {
			return nil, &reqError{400, fmt.Sprintf("project %s is a directory on authority %s; it can't be placed on %s", req.Project, s.authName(), a)}
		}
		inPack = false
	}
	if inPack && strings.TrimSpace(req.Guest) != "" {
		// An existing guest is this authority's: a thread in one runs here.
		if a := strings.TrimSpace(req.Placement.Authority); a != "" && a != s.authName() {
			return nil, &reqError{400, fmt.Sprintf("a thread in an existing guest runs on the authority that has the guest; start it on %s", a)}
		}
		inPack = false
	}
	if !inPack || (req.Placement.Local && req.Placement.Authority == "") {
		t, err := s.createThread(req)
		if err != nil {
			return nil, err
		}
		return s.viewOf(t), nil
	}
	// A zoned project's zone travels with the request, since the authority that runs it may not
	// have the project, and the leader only places it on an authority that can run a kind of
	// guest it allows (or the one asked for). The guest size travels too, with the project's
	// defaults apart from the request's own, and the leader places it only on a host big enough.
	pid := req.Project
	if err := s.resolveProject(&req); err != nil {
		return nil, err
	}
	if r, err := normalizeRepo(strings.TrimSpace(req.Repo)); pid == "" && err == nil {
		pid = projectIDFor(r)
	}
	zone, ok := intersectZones(s.projectZone(pid), req.Zone)
	if !ok {
		return nil, &reqError{400, fmt.Sprintf("project %s's zone (%s) shares no guest type with the request's (%s)",
			pid, strings.Join(s.projectZone(pid), ", "), strings.Join(req.Zone, ", "))}
	}
	if err := checkResources(&req, req.Placement.Local); err != nil {
		return nil, err
	}
	s.mu.Lock()
	projectResources(&req, s.projects[pid])
	s.mu.Unlock()
	var kinds []string
	if req.Guest == "" {
		// Fail before placing, with the zone in the message; capabilities are the executor's.
		if _, err := pickRuntime(zone, nil, req.Runtime, req.Placement.Local, pid, ""); err != nil {
			return nil, err
		}
		kinds = placeKinds(zone, req.Runtime, req.Placement.Local)
		if (req.CPUs != 0 || req.Memory != "") && !takesSize(kinds) {
			return nil, &reqError{400, fmt.Sprintf("project %s is %s, and none of those guests take cpus or memory", pid, zoneText(zone))}
		}
	}
	req.Zone = zone
	place := quorum.PlaceRequest{Pinned: req.Placement.Authority, Kinds: kinds, Zoned: len(zone) > 0}
	if req.Guest == "" && sizedKinds(kinds, req.Runtime, req.Placement.Local) {
		place.CPUs, place.Mem = cmp.Or(req.CPUs, req.DefaultCPUs), memoryBytes(cmp.Or(req.Memory, req.DefaultMemory))
	}
	p, err := s.node.Place(ctx, place)
	if err != nil {
		return nil, placementError(err)
	}
	if p.Authority == s.authName() {
		if err := s.node.CheckTerm(p.Term); err != nil {
			return nil, placementError(err)
		}
		req.Placement.Authority = s.authName()
		t, err := s.createThread(req)
		if err != nil {
			return nil, err
		}
		return s.viewOf(t), nil
	}
	req.Placement.Authority = p.Authority
	if req.Accounts == nil && req.Kind != "lead" {
		// The accounts are this authority's project's too, resolved here; {} (not nil) keeps
		// the executing authority from using its own project's.
		req.Accounts = map[string]string{}
		s.mu.Lock()
		if pr := s.projects[pid]; pr != nil {
			req.Accounts = copyAccounts(pr.Accounts)
		}
		s.mu.Unlock()
		if req.Accounts == nil {
			req.Accounts = map[string]string{}
		}
	}
	if req.Skills == nil && pid != "" {
		// So is the skills policy: the authority that runs it may not have the project.
		pol, _ := s.projectSkillPolicy(pid)
		req.Skills = &pol
	}
	// The project id is this authority's; the one that runs the thread may not have it, so it
	// gets the repo resolveProject filled in instead, and adopts (or makes) the repo's project.
	req.Project = ""
	payload, _ := json.Marshal(req)
	res, err := s.node.Execute(ctx, p, payload)
	if err != nil {
		return nil, placementError(err)
	}
	return json.RawMessage(res), nil
}

// resolveProject fills in what a request's project supplies (its repo and branch, model and
// effort), as createThread would, so the request can run on an authority that doesn't have the
// project. A project this authority doesn't have either is an error, unless the request is a
// sub-agent of another authority's thread, which createThread makes the project for from its repo.
func (s *server) resolveProject(req *createReq) error {
	if req.Project == "" {
		return nil
	}
	s.mu.Lock()
	p := s.projects[req.Project]
	var proj project
	if p != nil {
		proj = *p
	}
	s.mu.Unlock()
	if p == nil {
		if req.ParentAuthority == "" {
			return &reqError{404, "no such project"}
		}
		return nil
	}
	req.Repo, req.Branch = strings.TrimSpace(req.Repo), strings.TrimSpace(req.Branch)
	if req.Repo == "" {
		req.Repo = proj.Repo
	}
	if req.Repo == proj.Repo {
		req.Branch = cmp.Or(req.Branch, proj.Branch)
	}
	req.Model, req.Effort = cmp.Or(req.Model, proj.Model), cmp.Or(req.Effort, proj.Effort)
	return nil
}

func placementError(err error) error {
	code := 502
	switch {
	case errors.Is(err, quorum.ErrUnknownAuthority):
		code = 404
	case errors.Is(err, quorum.ErrStaleTerm), errors.Is(err, quorum.ErrIncapable):
		code = 409
	case errors.Is(err, quorum.ErrTooSmall):
		code = 400
	case errors.Is(err, quorum.ErrNoCapacity), errors.Is(err, quorum.ErrNoneOnline), errors.Is(err, quorum.ErrNoLeader):
		code = 503
	}
	return &reqError{code, err.Error()}
}

// ---- proxy to the owning authority ----

var threadPath = regexp.MustCompile(`^/api/threads/([^/]+)(/|$)`)

// federate wraps the web app: a request for a thread this authority doesn't have goes to the
// authority that does (events, events/page, messages, interrupt, sub-agent paths, archive,
// destroy: everything under /api/threads/{id}/), over the quorum link.
func (s *server) federate(app http.Handler) http.Handler {
	app = s.forwardGuest(app)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m := threadPath.FindStringSubmatch(r.URL.Path); m != nil && s.node != nil && s.node.InPack() && s.get(m[1]) == nil {
			if owner := s.ownerOf(r.Context(), m[1]); owner != "" && owner != s.authName() {
				s.proxyTo(owner, w, r)
				return
			}
		}
		app.ServeHTTP(w, r)
	})
}

// ownerOf finds the authority that has a thread, from the pack view.
func (s *server) ownerOf(ctx context.Context, id string) string {
	pack, err := s.packSource().Pack(ctx)
	if err != nil {
		return ""
	}
	for _, a := range pack.Authorities {
		for _, t := range a.Threads {
			if t.ID == id {
				return a.Name
			}
		}
	}
	return ""
}

func (s *server) proxyTo(owner string, w http.ResponseWriter, r *http.Request) {
	prefix, term := "/quorum/proxy", uint64(0)
	if r.Method != http.MethodGet {
		// The owning authority serves other members its threads to read, not to act on: a
		// member's request can't carry its owner's say-so. The pack leader's can (leaderActAllowed,
		// handleQuorumAct): the owner takes it from the leader it follows, in the leader's term.
		if s.node == nil || !leaderActAllowed(r.Method, r.URL.Path) || !s.node.IsLeader() {
			httpErr(w, 403, s.actElsewhere(owner))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		t, err := s.node.LeaderTerm(ctx)
		cancel()
		if err != nil {
			httpErr(w, 503, fmt.Sprintf("this authority couldn't confirm it still leads the pack (%v), so it doesn't act on authority %s's thread; try again", err, owner))
			return
		}
		ctx, cancel = context.WithTimeout(r.Context(), leaderActTimeout)
		defer cancel()
		r = r.WithContext(ctx)
		prefix, term = "/quorum/act", t
	}
	base, ok := s.node.MemberURL(owner)
	if !ok {
		httpErr(w, 502, "no route to authority "+owner)
		return
	}
	target, err := url.Parse(base)
	if err != nil {
		httpErr(w, 502, "bad URL for authority "+owner)
		return
	}
	rp := &httputil.ReverseProxy{
		ModifyResponse: proxiedResponse,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path = prefix + r.URL.Path
			pr.Out.URL.RawPath = ""
			pr.Out.URL.RawQuery = r.URL.RawQuery
			for k := range pr.Out.Header {
				if strings.HasPrefix(k, "Tailscale-") || k == "Cookie" || k == quorum.LeaderTermHeader {
					pr.Out.Header.Del(k)
				}
			}
			for k, v := range s.node.AuthHeader() {
				pr.Out.Header[k] = v
			}
			if term > 0 {
				pr.Out.Header.Set(quorum.LeaderTermHeader, strconv.FormatUint(term, 10))
			}
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("proxy to authority %s: %v", owner, err)
			httpErr(w, 502, "authority "+owner+" isn't reachable")
		},
	}
	rp.ServeHTTP(w, r)
}

// proxiedResponse vets what another authority answers before it goes out on this one's web
// origin: data the web app reads (JSON, event streams, text) as it is; anything else (a
// thread's assets and images) sandboxed as this authority serves its own assets, and as a
// download unless it's an image, audio or video. No cookies or service worker scope.
func proxiedResponse(resp *http.Response) error {
	h := resp.Header
	for _, k := range []string{"Set-Cookie", "Set-Cookie2", "Service-Worker-Allowed", "Clear-Site-Data", "Refresh", "Link",
		"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials", "Access-Control-Allow-Headers", "Access-Control-Allow-Methods"} {
		h.Del(k)
	}
	h.Set("X-Content-Type-Options", "nosniff")
	ctype, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
	switch ctype {
	case "application/json", "text/event-stream", "text/plain":
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		return nil
	}
	h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'unsafe-inline'; sandbox")
	if ctype == "" {
		h.Set("Content-Type", "application/octet-stream")
	}
	if !strings.HasPrefix(ctype, "image/") && !strings.HasPrefix(ctype, "audio/") && !strings.HasPrefix(ctype, "video/") {
		h.Set("Content-Disposition", "attachment")
	}
	return nil
}

// quorumProxyRoutes are what other members may ask for through /quorum/proxy: the reads the
// pack's web app and TUI make of a thread that runs here. Nothing that acts on a thread or a
// guest: a member's request can't carry its owner's say-so.
var quorumProxyRoutes = []*regexp.Regexp{
	regexp.MustCompile(`^/api/threads/[^/]+$`),
	regexp.MustCompile(`^/api/threads/[^/]+/(events|events/page|agents|agents/stream|usage|timeline|results)$`),
	regexp.MustCompile(`^/api/threads/[^/]+/assets/[^/]+$`),
	regexp.MustCompile(`^/api/threads/[^/]+/agents/[^/]+/diff$`),
	regexp.MustCompile(`^/api/threads/[^/]+/events/[^/]+/img/[^/]+$`),
	regexp.MustCompile(`^/api/threads/[^/]+/subagents/[^/]+/(events|events/page)$`),
	regexp.MustCompile(`^/api/threads/[^/]+/subagents/[^/]+/events/[^/]+/img/[^/]+$`),
}

func quorumProxyAllowed(method, path string) bool {
	if method != http.MethodGet {
		return false
	}
	for _, re := range quorumProxyRoutes {
		if re.MatchString(path) {
			return true
		}
	}
	return false
}

// ---- the pack leader acts on a member's thread ----

// leaderActTimeout bounds an action the leader forwards to a thread's authority, so a member
// that's down or unreachable gets a clear error instead of a request that hangs.
var leaderActTimeout = 15 * time.Second

// leaderActRoutes are the actions the pack leader may take, for its user, on a thread another
// member runs: what the web app, the TUI and a manager's or the lead's tools do to a thread.
// Not sharing (it grants a person access on the owner), feedback, reviews, native sessions or
// deleting an archived thread for good: those stay on the owning authority.
var leaderActRoutes = []struct {
	method string
	re     *regexp.Regexp
}{
	{"POST", regexp.MustCompile(`^/api/threads/[^/]+/(messages|interrupt|wake|sleep|restart|budget|decision|archive|destroy|settings|agents/interrupt)$`)},
	{"POST", regexp.MustCompile(`^/api/threads/[^/]+/ui/[^/]+/answer$`)},
	{"PUT", regexp.MustCompile(`^/api/threads/[^/]+/view$`)},
}

func leaderActAllowed(method, path string) bool {
	for _, a := range leaderActRoutes {
		if a.method == method && a.re.MatchString(path) {
			return true
		}
	}
	return false
}

// actElsewhere is the refusal a member that isn't the leader gives for an action on another
// authority's thread.
func (s *server) actElsewhere(owner string) string {
	leader := ""
	if s.node != nil {
		leader, _ = s.node.Leader()
	}
	if leader == "" || leader == owner {
		return fmt.Sprintf("this runs on authority %s, which other authorities of the pack can read but not act on. Open rux on %s to do that", owner, owner)
	}
	return fmt.Sprintf("this runs on authority %s, which other authorities of the pack can read but not act on. Open rux on %s, or on the pack leader %s, to do that", owner, owner, leader)
}

// leaderAct is one action the pack leader took on a thread here, as the audit records it.
type leaderAct struct {
	Time   time.Time `json:"time"`
	Leader string    `json:"leader"` // the member that sent it
	Term   uint64    `json:"term"`
	Thread string    `json:"thread"`
	Action string    `json:"action"` // "POST /api/threads/ID/archive", or "mcp remove_thread"
	As     string    `json:"as,omitempty"`
	Status int       `json:"status,omitempty"` // the HTTP status it got
	Error  string    `json:"error,omitempty"`
}

// auditLeaderAct appends an action the leader took, or tried, to quorum-leader-acts.jsonl in the
// data dir, and logs it.
func (s *server) auditLeaderAct(a leaderAct) {
	a.Time = time.Now().UTC()
	log.Printf("pack leader %s (term %d): %s on thread %s: %d %s", a.Leader, a.Term, a.Action, a.Thread, a.Status, a.Error)
	s.actsMu.Lock()
	defer s.actsMu.Unlock()
	f, err := os.OpenFile(filepath.Join(s.dataDir, "quorum-leader-acts.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		log.Printf("audit of the pack leader's actions: %v", err)
		return
	}
	defer f.Close()
	b, _ := json.Marshal(a)
	f.Write(append(b, '\n'))
}

// leaderFrom authenticates a request for the pack leader's user: the leader's own member
// credential, and the term it leads in, as this authority's raft sees it.
func (s *server) leaderFrom(r *http.Request) (from string, term uint64, code int, err error) {
	from, ok := s.node.Authenticate(r)
	if !ok {
		return "", 0, 401, errors.New("unauthorized")
	}
	term, perr := strconv.ParseUint(r.Header.Get(quorum.LeaderTermHeader), 10, 64)
	if perr != nil || term == 0 {
		return from, 0, 403, fmt.Errorf("authority %s lets other authorities read its threads; only the pack leader acts on them, in its term", s.authName())
	}
	if err := s.node.CheckLeader(from, term); err != nil {
		return from, term, 403, fmt.Errorf("authority %s takes actions on its threads only from the current pack leader: %v", s.authName(), err)
	}
	return from, term, 0, nil
}

// statusRecorder notes the status a handler answered with.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *statusRecorder) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusRecorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusRecorder) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// handleQuorumAct carries out an action the pack leader sends for its user on one of this
// authority's threads: authenticated with the leader's own member credential, in the term it
// leads in, on a route leaderActRoutes allows, for a thread that runs here. Each is audited.
func (s *server) handleQuorumAct(w http.ResponseWriter, r *http.Request) {
	if s.node == nil {
		http.NotFound(w, r)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/quorum/act")
	m := threadPath.FindStringSubmatch(path)
	from, term, code, err := s.leaderFrom(r)
	if code == 401 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	act := leaderAct{Leader: from, Term: term, Action: r.Method + " " + path}
	if m != nil {
		act.Thread = m[1]
	}
	if err == nil && (m == nil || !leaderActAllowed(r.Method, path)) {
		code, err = 403, fmt.Errorf("authority %s doesn't take that action from the pack leader; open rux on %s to do it", s.authName(), s.authName())
	}
	if err == nil && s.get(m[1]) == nil {
		code, err = 404, errors.New("no such thread on authority "+s.authName())
	}
	if err != nil {
		act.Status, act.Error = code, err.Error()
		s.auditLeaderAct(act)
		httpErr(w, code, err.Error())
		return
	}
	r2 := r.Clone(r.Context())
	r2.URL.Path, r2.URL.RawPath = path, ""
	r2.RequestURI = ""
	r2.Header.Del("Authorization")
	r2.Header.Del(quorum.LeaderTermHeader)
	rec := &statusRecorder{ResponseWriter: w}
	s.inner.ServeHTTP(rec, r2)
	act.Status = cmp.Or(rec.status, 200)
	s.auditLeaderAct(act)
}

// handleQuorumProxy serves a member's proxied read of one of this authority's threads.
func (s *server) handleQuorumProxy(w http.ResponseWriter, r *http.Request) {
	if s.node == nil {
		http.NotFound(w, r)
		return
	}
	if _, ok := s.node.Authenticate(r); !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/quorum/proxy")
	if !quorumProxyAllowed(r.Method, path) {
		httpErr(w, 403, fmt.Sprintf("authority %s lets other authorities read its threads, not act on them. Open rux on %s to do that", s.authName(), s.authName()))
		return
	}
	r2 := r.Clone(r.Context())
	r2.URL.Path, r2.URL.RawPath = path, ""
	r2.RequestURI = ""
	r2.Header.Del("Authorization")
	s.inner.ServeHTTP(w, r2)
}

// ---- the pack view in a quorum ----

// quorumPack is the quorum's pack view plus this authority's own thread events, which don't
// pass through the leader. A client opens another authority's thread through the proxy.
type quorumPack struct {
	s *server
	*quorum.PackAdapter
}

// Pack is the quorum's pack with sub-agents linked to their parents across authorities.
func (p *quorumPack) Pack(ctx context.Context) (authapi.Pack, error) {
	pk, err := p.PackAdapter.Pack(ctx)
	p.mergeClients(&pk)
	linkSubagents(&pk, p.s.claimedChild)
	return pk, err
}

// mergeClients puts this authority's own live clients into the pack's, replacing what the
// leader last heard of them, so a client shows up the moment it connects.
func (p *quorumPack) mergeClients(pk *authapi.Pack) {
	mine := p.s.clients.list()
	have := map[string]bool{}
	for _, c := range mine {
		have[c.ID] = true
	}
	out := make([]authapi.ClientInfo, 0, len(pk.Clients)+len(mine))
	for _, c := range pk.Clients {
		if !have[c.ID] {
			out = append(out, c)
		}
	}
	pk.Clients = append(out, mine...)
}

func (p *quorumPack) Threads(ctx context.Context, authority string) ([]authapi.ThreadSummary, error) {
	pk, err := p.Pack(ctx)
	var out []authapi.ThreadSummary
	for _, a := range pk.Authorities {
		if authority == "" || a.Name == authority {
			out = append(out, a.Threads...)
		}
	}
	return out, err
}

func (p *quorumPack) Subscribe(ctx context.Context) (<-chan authapi.PackEvent, error) {
	qc, err := p.PackAdapter.Subscribe(ctx)
	if err != nil {
		return nil, err
	}
	hub, cancel := p.s.hub.subscribe()
	out := make(chan authapi.PackEvent, 256)
	send := func(e authapi.PackEvent) {
		select {
		case out <- e:
		default: // a slow client resyncs on the next snapshot
		}
	}
	go func() {
		defer close(out)
		defer cancel()
		// Other authorities' thread status changes, seen as differences between pack views.
		// Their conversation events stay on their own authority; clients open a thread to read them.
		known := map[string]string{}
		diff := func() {
			pk, err := p.Pack(ctx)
			if err != nil {
				return
			}
			first := len(known) == 0
			for _, a := range pk.Authorities {
				if a.Name == p.s.authName() {
					continue
				}
				for _, t := range a.Threads {
					if old, ok := known[t.ID]; (!ok && !first) || (ok && old != t.Status) {
						send(authapi.PackEvent{Type: authapi.EventThreadStatus, Data: t})
					}
					known[t.ID] = t.Status
				}
			}
		}
		lastClients := ""
		clientsDiff := func() {
			pk, err := p.Pack(ctx)
			if err != nil {
				return
			}
			if k := clientKey(pk.Clients); k != lastClients {
				if lastClients != "" || len(pk.Clients) > 0 {
					send(authapi.PackEvent{Type: authapi.EventPackClients, Data: pk.Clients})
				}
				lastClients = k
			}
		}
		clientsDiff()
		cw, stopCW := p.s.clients.watch()
		defer stopCW()
		diff()
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				diff()
				clientsDiff()
			case <-cw:
				clientsDiff()
			case e, ok := <-qc:
				if !ok {
					return
				}
				if pk, isPack := e.Data.(authapi.Pack); isPack {
					p.mergeClients(&pk)
					linkSubagents(&pk, p.s.claimedChild)
					e.Data = pk
				}
				send(e)
			case e, ok := <-hub:
				if !ok {
					return
				}
				send(e)
			}
		}
	}()
	return out, nil
}

// ---- the vault host's secrets ----

// hostVault is the vault host's provider: rix as quorum.RixVault reads it, and for the model
// credentials the local vault's order (rix secret, rix auth files, this process's environment).
type hostVault struct {
	base  quorum.VaultProvider
	local *localVault
}

func (h *hostVault) Get(ctx context.Context, name string) (quorum.Secret, error) {
	s, err := h.base.Get(ctx, name)
	if err == nil || !errors.Is(err, quorum.ErrSecretMissing) {
		return s, err
	}
	provider := map[string]string{"ANTHROPIC_API_KEY": "anthropic", "CLAUDE_CODE_OAUTH_TOKEN": "anthropic", "OPENAI_API_KEY": "openai"}[name]
	if provider == "" {
		return s, err
	}
	if v := h.local.env(name); v != "" {
		return quorum.Secret{Name: name, Value: v}, nil
	}
	return s, err
}

// ---- the vault host's Git agents for members' guests ----

// packAgentName is the rix guest name the vault host keeps a member guest's Git agent under.
// rix keys an agent's socket directory by the name's last dash-separated part, so the member's
// dashes (and anything else that isn't a letter, digit or dot, since the name is a path in rix's
// state) become underscores: the guest's own id, then @member, stays unique. The quorum has
// already checked the guest's name.
func packAgentName(member, guest string) string {
	m := []byte(member)
	for i, c := range m {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.') {
			m[i] = '_'
		}
	}
	return guest + "@" + strings.ReplaceAll(string(m), "..", "__")
}

// rixPackAgent starts (or finds) the vault host's Git agent for a member's guest, with this
// host's Git keys, and returns its socket. Keys with a passphrase rix can't unlock without a
// terminal make it fail with rix's message, which says what to run.
func rixPackAgent(member, guest string) (string, error) {
	var out struct {
		Socket string `json:"socket"`
	}
	if err := rixJSON(&out, "git-agent", "start", packAgentName(member, guest), "--json"); err != nil {
		return "", err
	}
	if out.Socket == "" {
		return "", errors.New("rix started no Git agent")
	}
	return out.Socket, nil
}

// rixPackAgentRelease stops that agent and forgets the guest.
func rixPackAgentRelease(member, guest string) {
	var out map[string]any
	if err := rixJSON(&out, "git-agent", "stop", packAgentName(member, guest), "--forget", "--json"); err != nil {
		log.Printf("quorum: stopping the Git agent for %s's guest %s: %v", member, guest, err)
	}
}

// wakeParent sends a message to the thread that started a sub-agent: here, or on the authority
// the parent runs on, over the quorum link.
func (s *server) wakeParent(parent, authority, text string) {
	if authority == "" || authority == s.authName() || s.node == nil {
		s.wake(parent, text)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var out map[string]any
		if err := s.quorumCall(ctx, authority, "/quorum/wake", map[string]string{"thread": parent, "text": text}, &out); err != nil {
			log.Printf("waking %s on %s: %v", parent, authority, err)
		}
	}()
}

// quorumCall posts JSON to another authority's endpoint on the quorum listener.
func (s *server) quorumCall(ctx context.Context, authority, path string, in, out any) error {
	return s.quorumCallHeader(ctx, authority, path, in, out, nil)
}

// quorumCallHeader is quorumCall with extra request headers.
func (s *server) quorumCallHeader(ctx context.Context, authority, path string, in, out any, hdr http.Header) error {
	base, ok := s.node.MemberURL(authority)
	if !ok {
		return fmt.Errorf("no route to authority %s", authority)
	}
	body, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(base, "/")+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header[k] = v
	}
	for k, v := range s.node.AuthHeader() {
		req.Header[k] = v
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode/100 != 2 {
		var e struct{ Error string }
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(data)))
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// handleQuorumWake delivers a wake-up from a sub-agent's authority to a thread here: only to
// a thread that started a sub-agent there.
func (s *server) handleQuorumWake(w http.ResponseWriter, r *http.Request) {
	from, ok := s.node.Authenticate(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var req struct{ Thread, Text string }
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req) != nil {
		httpErr(w, 400, "bad request")
		return
	}
	t := s.get(req.Thread)
	if t == nil || !s.hasRemoteAgentOn(t, from) {
		httpErr(w, 404, "no such thread with a sub-agent on "+from)
		return
	}
	s.wake(req.Thread, req.Text)
	writeJSONResp(w, 200, map[string]bool{"ok": true})
}

// noteRemoteAgent records that parent started sub-agent id on authority.
func (s *server) noteRemoteAgent(parent *thread, id, authority string) {
	parent.mu.Lock()
	defer parent.mu.Unlock()
	if parent.meta.RemoteAgents == nil {
		parent.meta.RemoteAgents = map[string]string{}
	}
	parent.meta.RemoteAgents[id] = authority
	parent.saveMeta()
}

// remoteAgentOn reports whether parent started sub-agent id on authority.
func (s *server) remoteAgentOn(parent *thread, id, authority string) bool {
	if parent == nil {
		return false
	}
	parent.mu.Lock()
	defer parent.mu.Unlock()
	return parent.meta.RemoteAgents[id] == authority && authority != ""
}

// hasRemoteAgentOn reports whether parent started any sub-agent on authority.
func (s *server) hasRemoteAgentOn(parent *thread, authority string) bool {
	parent.mu.Lock()
	defer parent.mu.Unlock()
	for _, a := range parent.meta.RemoteAgents {
		if a == authority {
			return true
		}
	}
	return false
}

// remoteTools are the MCP tools that act on one thread by id, so they can reach a sub-agent
// that runs on another authority.
var remoteTools = map[string]bool{"send_message": true, "read_thread": true, "view_file": true, "interrupt_thread": true, "remove_thread": true}

// handleQuorumMCP runs one of those tools for a thread on another authority: for a parent on
// this authority's sub-agent of that parent; or, from the pack leader in its term, for its
// project's manager or its lead (as) on a thread here in that one's scope, audited.
func (s *server) handleQuorumMCP(w http.ResponseWriter, r *http.Request) {
	from, ok := s.node.Authenticate(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var req struct {
		Parent    string
		Name      string
		Arguments json.RawMessage
		ThreadID  string `json:"thread_id"`
		As        string // "manager" or "lead": the leader's manager or lead, not a parent
		Project   string // the manager's project
	}
	if json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req) != nil || !remoteTools[req.Name] {
		httpErr(w, 400, "bad request")
		return
	}
	child := s.get(req.ThreadID)
	var parent *thread
	if req.As != "" {
		_, term, code, err := s.leaderFrom(r)
		act := leaderAct{Leader: from, Term: term, Thread: req.ThreadID, Action: "mcp " + req.Name, As: strings.TrimSpace(req.As + " " + req.Project)}
		if err == nil && req.As != "manager" && req.As != "lead" {
			code, err = 400, errors.New("bad request")
		}
		if err == nil && child == nil {
			code, err = 404, errors.New("no such thread on authority "+s.authName())
		}
		if err != nil {
			act.Status, act.Error = code, err.Error()
			s.auditLeaderAct(act)
			if code == 401 {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			httpErr(w, code, err.Error())
			return
		}
		// The boss lives on the leader: act for it with a stand-in that has its kind and project,
		// so the tool's own scope check (inScope) applies here as it does there.
		parent = &thread{meta: threadMeta{ID: req.Parent, Kind: req.As, Project: req.Project}, authority: from}
		content, err := s.callManagerTool(parent, req.Name, req.Arguments)
		act.Status = 200
		if err != nil {
			act.Error = err.Error()
		}
		s.auditLeaderAct(act)
		if err != nil {
			writeJSONResp(w, 200, map[string]any{"error": err.Error()})
			return
		}
		writeJSONResp(w, 200, map[string]any{"content": content})
		return
	}
	if child == nil || child.meta.Parent != req.Parent || child.meta.ParentAuthority != from {
		httpErr(w, 404, "no such sub-agent")
		return
	}
	// The parent lives elsewhere: act for it with a stand-in that only has its id.
	parent = &thread{meta: threadMeta{ID: req.Parent, Project: child.meta.Project}, authority: from}
	content, err := s.callManagerTool(parent, req.Name, req.Arguments)
	if err != nil {
		writeJSONResp(w, 200, map[string]any{"error": err.Error()})
		return
	}
	writeJSONResp(w, 200, map[string]any{"content": content})
}

// remoteToolTimeout bounds a tool call on another authority: one that's down or unreachable gets
// a clear error rather than a call that hangs.
var remoteToolTimeout = 15 * time.Second

// callRemoteTool runs a tool on a sub-agent's authority.
func (s *server) callRemoteTool(owner string, parent *thread, name string, raw json.RawMessage, id string) ([]any, error) {
	return s.remoteTool(owner, map[string]any{"parent": parent.meta.ID, "name": name, "arguments": raw, "thread_id": id}, 0)
}

// callLeaderTool runs a tool of this authority's manager or lead on a thread another member
// runs, in its scope. Only the pack leader does: the owner checks the term it sends.
func (s *server) callLeaderTool(owner string, boss *thread, name string, raw json.RawMessage, id string) ([]any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	term, err := s.node.LeaderTerm(ctx)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("thread %s runs on authority %s, and this authority couldn't confirm it still leads the pack (%v); try again", id, owner, err)
	}
	return s.remoteTool(owner, map[string]any{"parent": boss.meta.ID, "name": name, "arguments": raw, "thread_id": id,
		"as": boss.meta.Kind, "project": boss.meta.Project}, term)
}

// remoteInScope finds a thread another member runs that boss (a project's manager or the lead)
// manages: the same scope inScope gives it here. On the pack leader it's the authority to call;
// on another member, an error that says where to act on it instead.
func (s *server) remoteInScope(boss *thread, id string) (owner string, err error) {
	kind := boss.view().Kind
	if (kind != "manager" && kind != "lead") || s.node == nil || !s.node.InPack() {
		return "", nil
	}
	pack, perr := s.packSource().Pack(context.Background())
	if perr != nil {
		return "", nil
	}
	for _, a := range pack.Authorities {
		if a.Name == s.authName() {
			continue
		}
		for _, t := range a.Threads {
			if t.ID != id {
				continue
			}
			in := t.Kind != "lead" && t.Kind != authapi.LeadPastKind
			if kind == "manager" {
				in = t.Kind == "" && t.Project == boss.view().Project
			}
			if !in {
				return "", nil
			}
			if !s.node.IsLeader() {
				leader, _ := s.node.Leader()
				return "", fmt.Errorf("thread %s runs on authority %s. Only %s, or the pack leader (%s), acts on another authority's threads; ask the user to act on it there",
					id, a.Name, a.Name, cmpOr(leader, "none right now"))
			}
			return a.Name, nil
		}
	}
	return "", nil
}

// remoteTool posts a tool call to owner's /quorum/mcp, with the leader's term when it's set.
func (s *server) remoteTool(owner string, in map[string]any, term uint64) ([]any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), remoteToolTimeout)
	defer cancel()
	var out struct {
		Content []any
		Error   string
	}
	var hdr http.Header
	if term > 0 {
		hdr = http.Header{quorum.LeaderTermHeader: {strconv.FormatUint(term, 10)}}
	}
	if err := s.quorumCallHeader(ctx, owner, "/quorum/mcp", in, &out, hdr); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			base, _ := s.node.MemberURL(owner)
			return nil, fmt.Errorf("authority %s didn't answer within %s at its quorum address %s: it may be down, or unreachable from %s", owner, remoteToolTimeout, base, s.authName())
		}
		return nil, fmt.Errorf("authority %s: %v", owner, err)
	}
	if out.Error != "" {
		return nil, errors.New(out.Error)
	}
	return out.Content, nil
}

// ---- sub-agents across the pack ----

// linkSubagents adds each sub-agent to its parent's subagents, wherever either runs. keep, when
// set, vets a sub-agent another authority reports for a parent.
func linkSubagents(p *authapi.Pack, keep func(parentAuthority, parent, child, childAuthority string) bool) {
	type key struct{ authority, id string }
	kids := map[key][]authapi.SubAgentSummary{}
	agents := map[key][]authapi.AgentSummary{}
	for _, a := range p.Authorities {
		for _, t := range a.Threads {
			if t.Parent != "" {
				k := key{cmpOr(t.ParentAuthority, a.Name), t.Parent}
				if keep != nil && k.authority != a.Name && !keep(k.authority, t.Parent, t.ID, a.Name) {
					continue
				}
				kids[k] = append(kids[k], authapi.SubAgentSummary{ID: t.ID, Name: t.Title, Status: t.Status, Guest: t.Guest, Authority: a.Name})
				agents[k] = append(agents[k], agentFromSummary(t, a.Name))
			}
		}
	}
	for i := range p.Authorities {
		a := &p.Authorities[i]
		for j := range a.Threads {
			t := &a.Threads[j]
			have := map[string]bool{}
			for _, sa := range t.SubAgents {
				have[sa.ID] = true
			}
			for _, sa := range kids[key{a.Name, t.ID}] {
				if !have[sa.ID] {
					t.SubAgents = append(t.SubAgents, sa)
				}
			}
			if t.SubAgents == nil {
				t.SubAgents = []authapi.SubAgentSummary{}
			}
			// A task's agents on other authorities join its roster too.
			haveAgent := map[string]bool{}
			for _, ag := range t.Agents {
				haveAgent[ag.ID] = true
			}
			added := false
			for _, ag := range agents[key{a.Name, t.ID}] {
				if !haveAgent[ag.ID] {
					t.Agents, added = append(t.Agents, ag), true
				}
			}
			if added {
				sortAgents(t.Agents)
			}
		}
	}
}

// remoteChildren are the sub-agents of this authority's threads that run on other authorities.
func (s *server) remoteChildren(ctx context.Context) map[string][]authapi.SubAgentSummary {
	if s.node == nil || !s.node.InPack() {
		return nil
	}
	p, err := s.packSource().Pack(ctx)
	if err != nil {
		return nil
	}
	out := map[string][]authapi.SubAgentSummary{}
	for _, a := range p.Authorities {
		if a.Name == s.authName() {
			continue
		}
		for _, t := range a.Threads {
			if t.Parent != "" && cmpOr(t.ParentAuthority, a.Name) == s.authName() && s.remoteAgentOn(s.get(t.Parent), t.ID, a.Name) {
				out[t.Parent] = append(out[t.Parent], authapi.SubAgentSummary{ID: t.ID, Name: t.Title, Status: t.Status, Guest: t.Guest, Authority: a.Name})
			}
		}
	}
	return out
}

// remoteChild finds a sub-agent of parent that runs on another authority.
func (s *server) remoteChild(ctx context.Context, parent *thread, id string) (owner string) {
	for _, kid := range s.remoteChildren(ctx)[parent.meta.ID] {
		if kid.ID == id {
			return kid.Authority
		}
	}
	return ""
}

// claimedChild vets a sub-agent that authority childAuthority reports for a parent: one of this
// authority's threads only lists it if it started it there. Other authorities' parents are
// theirs to vouch for.
func (s *server) claimedChild(parentAuthority, parent, child, childAuthority string) bool {
	if parentAuthority != s.authName() {
		return true
	}
	return s.remoteAgentOn(s.get(parent), child, childAuthority)
}
