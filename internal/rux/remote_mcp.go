package rux

// Remote MCP (docs/rux/remote-mcp.md): the rux MCP server for agents that don't run on this
// machine (Claude in the cloud, claude.ai's connectors, Claude Code or Codex on another computer),
// on a listener of its own that rux puts on the internet with Tailscale Funnel.
//
// Nothing else is served there: only the MCP endpoint, and only to a token minted on this machine
// (rux mcp token create, local-only). A token is scoped like a local session (the lead: every
// project; or one project's manager), expires (30 days by default, 90 at most), is kept only as a
// hash, and can be listed and revoked. Calls are rate limited per token and every tool call is
// audited (~/.rux/mcp-audit.jsonl). Clients that can send headers use Authorization: Bearer TOKEN
// on /mcp; clients that can't (claude.ai's custom connectors) use the token as a secret path,
// /mcp/TOKEN — that URL is the credential, so treat it like one.

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rox"
)

const (
	mcpTokenPrefix   = "ruxmcp_"
	mcpDefaultTTL    = 30 * 24 * time.Hour
	mcpMaxTTL        = 90 * 24 * time.Hour
	mcpRatePerMinute = 240
)

var mcpTokenName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

type remoteMCPFlags struct{ listen, https *string }

func defineRemoteMCPFlags(flags *flag.FlagSet) remoteMCPFlags {
	return remoteMCPFlags{
		listen: flags.String("mcp-public-listen", "127.0.0.1:7704", "listener for remote MCP clients that rux funnels to the internet once a token exists (rux mcp token create)"),
		https:  flags.String("mcp-public-https", "", "Funnel HTTPS ports to try for remote MCP: 443, 8443 or 10000 (default 8443,443,10000)"),
	}
}

// mcpToken is one minted token, as stored: never the token itself, only its hash.
type mcpToken struct {
	Name     string    `json:"name"`
	Hash     string    `json:"hash"`
	Scope    string    `json:"scope"`             // "lead" or "project"
	Project  string    `json:"project,omitempty"` // the project's id, for scope project
	Created  time.Time `json:"created"`
	Expires  time.Time `json:"expires"`
	LastUsed time.Time `json:"last_used,omitzero"`
	LastFrom string    `json:"last_from,omitempty"`
	Calls    int       `json:"calls"`
}

// mcpTokenView is what the local API and the CLI show of a token.
type mcpTokenView struct {
	Name        string    `json:"name"`
	Scope       string    `json:"scope"`
	Project     string    `json:"project,omitempty"`
	ProjectName string    `json:"project_name,omitempty"`
	Created     time.Time `json:"created"`
	Expires     time.Time `json:"expires"`
	LastUsed    time.Time `json:"last_used,omitzero"`
	LastFrom    string    `json:"last_from,omitempty"`
	Calls       int       `json:"calls"`
	Expired     bool      `json:"expired,omitempty"`
}

// mcpMinted is the answer to minting: the only time the token is shown.
type mcpMinted struct {
	mcpTokenView
	Token     string `json:"token"`
	URL       string `json:"url,omitempty"`        // https://host.ts.net:PORT/mcp (send Authorization: Bearer TOKEN)
	SecretURL string `json:"secret_url,omitempty"` // https://host.ts.net:PORT/mcp/TOKEN (for clients that can't send headers)
	FunnelErr string `json:"funnel_error,omitempty"`
}

type remoteMCP struct {
	s     *server
	path  string // mcp-tokens.json
	audit string // mcp-audit.jsonl

	mu       sync.Mutex
	tokens   []*mcpToken
	standins map[string]*thread // by token name: the stand-in lead or manager that scopes the tools
	buckets  map[string]*mcpBucket
	addr     string // the public listener's address
	url      string // its Funnel URL, once served
	err      string // why it isn't, if it isn't
	ports    []int
	funnel   func(public bool, candidates []int, local int) (int, string, error)
	now      func() time.Time
	saveMu   sync.Mutex
}

type mcpBucket struct {
	tokens float64
	at     time.Time
}

func newRemoteMCP(s *server, dir string) *remoteMCP {
	m := &remoteMCP{s: s, path: filepath.Join(dir, "mcp-tokens.json"), audit: filepath.Join(dir, "mcp-audit.jsonl"),
		standins: map[string]*thread{}, buckets: map[string]*mcpBucket{}, ports: []int{8443, 443, 10000}, funnel: rox.ServeLocal, now: time.Now}
	if b, err := os.ReadFile(m.path); err == nil {
		json.Unmarshal(b, &m.tokens)
	}
	return m
}

func (m *remoteMCP) saveLocked() error {
	b, _ := json.MarshalIndent(m.tokens, "", "  ")
	return writeFileAtomic(m.path, b) // 0600
}

// start listens on the public address, and funnels it at once when a live token exists.
func (m *remoteMCP) start(o remoteMCPFlags) {
	var err error
	if m.ports, err = parsePorts(*o.https, m.ports); err != nil {
		log.Fatalf("--mcp-public-https: %v", err)
	}
	ln, err := net.Listen("tcp", *o.listen)
	if err != nil {
		log.Printf("warning: no remote MCP listener (%v); remote MCP clients won't reach rux", err)
		return
	}
	m.mu.Lock()
	m.addr = ln.Addr().String()
	live := m.liveLocked() > 0
	m.mu.Unlock()
	go func() { log.Print(http.Serve(ln, m)) }()
	if live {
		if _, err := m.ensurePublic(); err != nil {
			log.Printf("warning: remote MCP: %v", err)
		}
	}
}

func (m *remoteMCP) liveLocked() int {
	n, now := 0, m.now()
	for _, t := range m.tokens {
		if now.Before(t.Expires) {
			n++
		}
	}
	return n
}

// ensurePublic funnels the public listener, once, and returns its URL.
func (m *remoteMCP) ensurePublic() (string, error) {
	m.mu.Lock()
	if m.url != "" {
		defer m.mu.Unlock()
		return m.url, nil
	}
	addr, ports := m.addr, m.ports
	m.mu.Unlock()
	if addr == "" {
		return "", errors.New("the remote MCP listener isn't running (see rux serve's log)")
	}
	_, u, err := m.funnel(true, ports, addrPort(addr))
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		m.err = err.Error()
		return "", fmt.Errorf("rux couldn't put the MCP server on the internet with Tailscale Funnel: %w", err)
	}
	m.url, m.err = strings.TrimSuffix(u, "/"), ""
	log.Printf("remote MCP: on %s/mcp", m.url)
	return m.url, nil
}

func hashMCPToken(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

// mint makes a token for name, scoped to the lead or one project, valid for ttl.
func (m *remoteMCP) mint(name string, lead bool, projectArg string, ttl time.Duration) (mcpMinted, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if !mcpTokenName.MatchString(name) {
		return mcpMinted{}, errors.New("a token's name is 1-40 lowercase letters, digits and -, starting with a letter or digit (say claude-cloud)")
	}
	if ttl <= 0 {
		ttl = mcpDefaultTTL
	}
	if ttl > mcpMaxTTL {
		return mcpMinted{}, fmt.Errorf("a token lasts at most %d days", int(mcpMaxTTL.Hours()/24))
	}
	scope, pid := "lead", ""
	if !lead && strings.TrimSpace(projectArg) != "" {
		p := m.s.projectByIDOrName(projectArg)
		if p == nil {
			return mcpMinted{}, fmt.Errorf("there's no project %s (rux project ls lists them)", projectArg)
		}
		scope, pid = "project", p.ID
	}
	tok := mcpTokenPrefix + newToken(32)
	now := m.now()
	t := &mcpToken{Name: name, Hash: hashMCPToken(tok), Scope: scope, Project: pid, Created: now, Expires: now.Add(ttl)}
	m.mu.Lock()
	if slices.ContainsFunc(m.tokens, func(x *mcpToken) bool { return x.Name == name }) {
		m.mu.Unlock()
		return mcpMinted{}, fmt.Errorf("there's already a token called %s: revoke it first (rux mcp token revoke %s)", name, name)
	}
	m.tokens = append(m.tokens, t)
	err := m.saveLocked()
	view := m.viewLocked(t)
	m.mu.Unlock()
	if err != nil {
		return mcpMinted{}, err
	}
	out := mcpMinted{mcpTokenView: view, Token: tok}
	if u, err := m.ensurePublic(); err != nil {
		out.FunnelErr = err.Error()
	} else {
		out.URL, out.SecretURL = u+"/mcp", u+"/mcp/"+tok
	}
	return out, nil
}

func (m *remoteMCP) viewLocked(t *mcpToken) mcpTokenView {
	v := mcpTokenView{Name: t.Name, Scope: t.Scope, Project: t.Project, Created: t.Created, Expires: t.Expires, LastUsed: t.LastUsed,
		LastFrom: t.LastFrom, Calls: t.Calls, Expired: !m.now().Before(t.Expires)}
	if t.Project != "" {
		if p := m.s.projectByIDOrName(t.Project); p != nil {
			v.ProjectName = cmpOr(p.Name, p.ID)
		}
	}
	return v
}

func (m *remoteMCP) list() (views []mcpTokenView, url, funnelErr string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tokens {
		views = append(views, m.viewLocked(t))
	}
	return views, m.url, m.err
}

func (m *remoteMCP) revoke(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.tokens, func(t *mcpToken) bool { return t.Name == name })
	if i < 0 {
		return fmt.Errorf("there's no token called %s (rux mcp token ls)", name)
	}
	m.tokens = slices.Delete(m.tokens, i, i+1)
	delete(m.standins, name)
	delete(m.buckets, name)
	return m.saveLocked()
}

// find is the live token tok names, comparing hashes in constant time.
func (m *remoteMCP) findLocked(tok string) (*mcpToken, string) {
	if !strings.HasPrefix(tok, mcpTokenPrefix) {
		return nil, "unknown token"
	}
	h := []byte(hashMCPToken(tok))
	var hit *mcpToken
	for _, t := range m.tokens {
		if subtle.ConstantTimeCompare(h, []byte(t.Hash)) == 1 {
			hit = t
		}
	}
	switch {
	case hit == nil:
		return nil, "unknown or revoked token"
	case !m.now().Before(hit.Expires):
		return nil, "this token expired on " + hit.Expires.Format("2006-01-02") + ": mint a new one with rux mcp token create"
	}
	return hit, ""
}

// allowLocked takes one call from t's bucket (mcpRatePerMinute a minute, bursting to that).
func (m *remoteMCP) allowLocked(name string) (bool, time.Duration) {
	now := m.now()
	b := m.buckets[name]
	if b == nil {
		b = &mcpBucket{tokens: mcpRatePerMinute, at: now}
		m.buckets[name] = b
	}
	b.tokens = min(float64(mcpRatePerMinute), b.tokens+now.Sub(b.at).Minutes()*mcpRatePerMinute)
	b.at = now
	if b.tokens < 1 {
		return false, time.Duration((1-b.tokens)/mcpRatePerMinute*float64(time.Minute)) + time.Second
	}
	b.tokens--
	return true, 0
}

// standinLocked is the stand-in lead or manager that scopes t's tools: never stored or run.
func (m *remoteMCP) standinLocked(t *mcpToken) *thread {
	if th := m.standins[t.Name]; th != nil {
		return th
	}
	kind := "lead"
	if t.Scope == "project" {
		kind = "manager"
	}
	th := &thread{meta: threadMeta{ID: "remote-" + t.Name, Title: t.Name, Kind: kind, Project: t.Project, Status: "running", Connected: true}}
	m.standins[t.Name] = th
	return th
}

// mcpFrom is where a request came from: Funnel's forwarded address, else the peer.
func mcpFrom(r *http.Request) string {
	if f := r.Header.Get("X-Forwarded-For"); f != "" {
		return strings.TrimSpace(strings.Split(f, ",")[0])
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

// ServeHTTP is the public listener: the MCP endpoint and nothing else.
func (m *remoteMCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	path := strings.TrimSuffix(r.URL.Path, "/")
	tok := ""
	switch {
	case path == "/mcp":
		tok = strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	case strings.HasPrefix(path, "/mcp/"):
		tok = strings.TrimPrefix(path, "/mcp/")
	default:
		http.NotFound(w, r)
		return
	}
	// A browser page must not be able to call it (DNS rebinding, a page posting to the URL):
	// MCP clients don't send Origin.
	if r.Header.Get("Origin") != "" {
		http.Error(w, "forbidden: browsers can't call the rux MCP server", 403)
		return
	}
	m.mu.Lock()
	t, why := m.findLocked(tok)
	if t == nil {
		m.mu.Unlock()
		w.Header().Set("WWW-Authenticate", `Bearer realm="rux"`)
		http.Error(w, "unauthorized: "+why, 401)
		return
	}
	ok, wait := m.allowLocked(t.Name)
	if !ok {
		m.mu.Unlock()
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())))
		http.Error(w, "too many requests: at most "+strconv.Itoa(mcpRatePerMinute)+" a minute per token", 429)
		return
	}
	mgr := m.standinLocked(t)
	name := t.Name
	m.mu.Unlock()

	switch r.Method {
	case http.MethodPost:
	case http.MethodDelete: // a client ending its session: there's no server state to drop
		w.WriteHeader(204)
		return
	default: // no server-initiated stream (Streamable HTTP allows 405 for GET)
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "method not allowed", 405)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		http.Error(w, "request too large", 413)
		return
	}
	var req struct {
		Method string `json:"method"`
		Params struct {
			Name string `json:"name"`
		} `json:"params"`
	}
	json.Unmarshal(body, &req)
	from := mcpFrom(r)
	m.mu.Lock()
	if cur := slices.IndexFunc(m.tokens, func(x *mcpToken) bool { return x.Name == name }); cur >= 0 {
		x := m.tokens[cur]
		x.LastUsed, x.LastFrom = m.now(), from
		if req.Method == "tools/call" {
			x.Calls++
		}
		m.saveLocked()
	}
	m.mu.Unlock()
	if req.Method == "tools/call" {
		m.auditCall(name, req.Params.Name, from, body)
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	m.s.serveMCP(w, r, mgr)
}

// auditCall appends one line per tool call: when, which token, which tool, from where, its
// arguments (clipped).
func (m *remoteMCP) auditCall(token, tool, from string, body []byte) {
	var req struct {
		Params struct {
			Arguments json.RawMessage `json:"arguments"`
		} `json:"params"`
	}
	json.Unmarshal(body, &req)
	args := string(req.Params.Arguments)
	if len(args) > 2000 {
		args = args[:2000] + "…"
	}
	line, _ := json.Marshal(map[string]any{"at": m.now().UTC().Format(time.RFC3339), "token": token, "tool": tool, "from": from, "args": args})
	m.saveMu.Lock()
	defer m.saveMu.Unlock()
	f, err := os.OpenFile(m.audit, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		log.Printf("remote MCP: audit: %v", err)
		return
	}
	defer f.Close()
	f.Write(append(line, '\n'))
}

// ---- the local API the CLI uses (local-only, like /api/local/sessions) ----

func (s *server) routesRemoteMCP(app *http.ServeMux) {
	app.HandleFunc("GET /api/mcp/tokens", s.handleMCPTokens)
	app.HandleFunc("POST /api/mcp/tokens", s.handleMCPTokenCreate)
	app.HandleFunc("DELETE /api/mcp/tokens/{name}", s.handleMCPTokenRevoke)
}

func (s *server) remoteMCPOrErr(w http.ResponseWriter, r *http.Request) *remoteMCP {
	if !localOnly(r) {
		httpErr(w, 403, "MCP tokens are only managed from this machine (rux mcp token)")
		return nil
	}
	if s.remoteMCP == nil {
		httpErr(w, 503, "remote MCP isn't running on this authority")
		return nil
	}
	return s.remoteMCP
}

func (s *server) handleMCPTokens(w http.ResponseWriter, r *http.Request) {
	m := s.remoteMCPOrErr(w, r)
	if m == nil {
		return
	}
	views, u, ferr := m.list()
	if views == nil {
		views = []mcpTokenView{}
	}
	out := map[string]any{"tokens": views, "funnel_error": ferr}
	if u != "" {
		out["url"] = u + "/mcp"
	}
	writeJSONResp(w, 200, out)
}

func (s *server) handleMCPTokenCreate(w http.ResponseWriter, r *http.Request) {
	m := s.remoteMCPOrErr(w, r)
	if m == nil {
		return
	}
	var req struct {
		Name    string `json:"name"`
		Lead    bool   `json:"lead"`
		Project string `json:"project"`
		TTL     string `json:"ttl"` // 30d, 12h
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req); err != nil {
		httpErr(w, 400, `expected {"name", "project"?, "ttl"?}`)
		return
	}
	ttl, err := parseTTL(req.TTL)
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	out, err := m.mint(req.Name, req.Lead || req.Project == "", req.Project, ttl)
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	writeJSONResp(w, 201, out)
}

func (s *server) handleMCPTokenRevoke(w http.ResponseWriter, r *http.Request) {
	m := s.remoteMCPOrErr(w, r)
	if m == nil {
		return
	}
	if err := m.revoke(r.PathValue("name")); err != nil {
		httpErr(w, 404, err.Error())
		return
	}
	w.WriteHeader(204)
}

// parseTTL reads 30d, 12h or 90m; "" is the default.
func parseTTL(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	if n, ok := strings.CutSuffix(s, "d"); ok {
		d, err := strconv.Atoi(n)
		if err != nil || d < 1 {
			return 0, fmt.Errorf("bad ttl %q: say 30d, 12h or 90m", s)
		}
		return time.Duration(d) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < time.Minute {
		return 0, fmt.Errorf("bad ttl %q: say 30d, 12h or 90m", s)
	}
	return d, nil
}

// projectByIDOrName is the project with this id, else a live one with this name (any case).
func (s *server) projectByIDOrName(want string) *project {
	want = strings.TrimSpace(want)
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.projects[want]; p != nil {
		return p
	}
	for _, q := range s.projects {
		if !q.Archived && strings.EqualFold(q.Name, want) {
			return q
		}
	}
	return nil
}

// mcpInstructions is what the MCP handshake tells a client about the server. A remote client (a
// token's stand-in) gets the rux-mcp skill's guidance — what rux is, its scope, the tools and how
// to behave — so clients without skills (ChatGPT, claude.ai without the uploaded skill) have it
// too. The skill's setup sections (getting a token, connecting) are left out: it's connected.
func (s *server) mcpInstructions(mgr *thread) string {
	if !strings.HasPrefix(mgr.meta.ID, "remote-") {
		return "Tools for managing the worker threads in this rux project."
	}
	scope := "This connection is the person's rux lead: it reaches every project."
	if mgr.meta.Kind == "manager" {
		name := mgr.meta.Project
		if p := s.projectByIDOrName(mgr.meta.Project); p != nil {
			name = cmpOr(p.Name, p.ID)
		}
		scope = "This connection is the manager of the rux project " + name + ": it reaches that project's threads only."
	}
	return scope + " Your actions show under the name \"" + mgr.meta.Title + "\" (your cursor on their screens, the audit log).\n\n" + remoteMCPGuide()
}

// remoteMCPGuide is the rux-mcp skill without its front matter and setup sections.
func remoteMCPGuide() string {
	b, err := skillFS.ReadFile("skills/rux-mcp/SKILL.md")
	if err != nil {
		return ""
	}
	text := string(b)
	if strings.HasPrefix(text, "---\n") {
		if _, body, ok := strings.Cut(text[4:], "\n---\n"); ok {
			text = body
		}
	}
	var out []string
	skip := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "## ") {
			skip = strings.HasPrefix(line, "## 1.") || strings.HasPrefix(line, "## 2.")
		}
		if !skip {
			out = append(out, line)
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
