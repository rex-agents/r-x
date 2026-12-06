package rux

// The review host (docs/rux/review.md): an agent runs `rux review` to let people use its dev
// server through a proxy that adds an annotation overlay (internal/review). Reviewers' notes go
// to the thread's review queue; the developer sends the ones they choose to the agent.
//
// The authority hosts every review. A thread on this host (backend "local") is proxied straight
// to its port; a thread in a rox guest through `rox tunnel`, which works for every backend
// because it goes over SSH. Two listeners serve reviews: one rux puts on the tailnet with
// tailscale serve when it starts, and one it funnels to the internet once the developer makes
// the first public reviewer link.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rex-agents/r-x/internal/review"
	"github.com/rex-agents/r-x/internal/rox"
	"github.com/rex-agents/r-x/internal/sim"
)

// reviewFlags are rux serve's review host flags.
type reviewFlags struct {
	on                                       *bool
	listen, publicListen, https, publicHTTPS *string
	allow, browser                           *string
}

func defineReviewFlags(flags *flag.FlagSet) reviewFlags {
	return reviewFlags{
		on:           flags.Bool("review", true, "run the review host, which lets people use and annotate agents' dev servers (rux review)"),
		listen:       flags.String("review-listen", "127.0.0.1:7702", "review host listener that rux serves to the tailnet"),
		publicListen: flags.String("review-public-listen", "127.0.0.1:7703", "review host listener that rux funnels to the internet for reviewer links"),
		https:        flags.String("review-https", "", "tailnet HTTPS ports to try for reviews, comma-separated (default 8443,7443,9443)"),
		publicHTTPS:  flags.String("review-public-https", "", "Funnel HTTPS ports to try for reviewer links: 443, 8443 or 10000 (default 10000,8443,443)"),
		allow:        flags.String("review-allow", "", `tailnet logins that may review, comma-separated, or "tailnet" for anyone on it (default: --allow-user, else anyone on the tailnet)`),
		browser:      flags.String("review-browser", "", `Chromium or Chrome for note screenshots (default: the first found on this machine; "none" for no screenshots)`),
	}
}

func parsePorts(s string, def []int) ([]int, error) {
	if strings.TrimSpace(s) == "" {
		return def, nil
	}
	var out []int
	for _, f := range strings.Split(s, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(f))
		if err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("bad port %q", f)
		}
		out = append(out, n)
	}
	return out, nil
}

// reviewRec is one review, with its notes.
type reviewRec struct {
	ID        string            `json:"id"`
	Thread    string            `json:"thread"`
	Title     string            `json:"title,omitempty"`
	Port      int               `json:"port"`             // the dev server's port where it runs
	Path      string            `json:"path"`             // where reviewers start
	Kind      string            `json:"kind,omitempty"`   // "" (web) or "sim"
	Device    string            `json:"device,omitempty"` // sim: the simulator's udid
	DevName   string            `json:"device_name,omitempty"`
	Placement string            `json:"placement"`       // "host" or "tunnel"
	Guest     string            `json:"guest,omitempty"` // the rox guest, for a tunnel
	Local     int               `json:"local,omitempty"` // the tunnel's port on this machine
	Round     int               `json:"round"`
	Created   time.Time         `json:"created"`
	Stopped   bool              `json:"stopped,omitempty"`
	Notes     []review.Feedback `json:"notes,omitempty"`
}

// listener is one of the review host's listeners and where Tailscale serves it.
type listener struct {
	addr  string // 127.0.0.1:PORT
	https int
	url   string // https://HOST.TAILNET.ts.net:HTTPS/ once served
	err   string // why it isn't served
}

type reviewHub struct {
	s     *server
	path  string
	links *review.Links
	// cookieKey signs the tailnet review cookies (review.LoadKey).
	cookieKey []byte

	mu      sync.Mutex
	recs    []*reviewRec
	tailnet listener
	public  listener
	// candidates are the HTTPS ports to try for each listener.
	tailnetPorts, publicPorts []int
	tunnelMus                 map[string]*sync.Mutex // per guest:port (tunnel)

	// reach is what the hub last learned about reaching each review's app (Upstream).
	reach map[string]*reachState

	// Tests replace these.
	openTunnel  func(guest string, port int) (int, error)
	closeTunnel func(guest string, port int) error
	serveLocal  func(public bool, candidates []int, local int) (int, string, error)
	// probe checks that an HTTP server answers at addr (host:port), through whatever tunnel
	// listens there. A TCP connect isn't enough: an ssh forward accepts connections whether or
	// not its far end is still there, and a port a dead tunnel left can be another program's.
	probe func(ctx context.Context, addr string) error
	// findTunnel reads rox's record of a guest port's tunnel without touching ssh (roxTunnelFind).
	findTunnel func(guest string, port int) (local int, up bool, err error)
	// simdAddr is this Mac's own rox-simd (host-sim reviews), and deleteDevice removes a
	// simulator device the ios-sim action made.
	simdAddr     string
	deleteDevice func(udid string) error
	// render makes a note's screenshot (review.Renderer.Render); nil when there's no browser,
	// and shotsOff says why.
	render   func(ctx context.Context, f review.Feedback, cookies []*http.Cookie) ([]byte, error)
	shotsOff string
}

func newReviewHub(s *server) (*reviewHub, error) {
	dir := filepath.Join(s.dataDir, "reviews")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	links, err := review.OpenLinks(filepath.Join(dir, "links.json"))
	if err != nil {
		return nil, err
	}
	key, err := review.LoadKey(filepath.Join(dir, "cookie.key"))
	if err != nil {
		return nil, err
	}
	h := &reviewHub{s: s, path: filepath.Join(dir, "reviews.json"), links: links, cookieKey: key,
		tailnetPorts: []int{8443, 7443, 9443}, publicPorts: []int{10000, 8443, 443}}
	h.openTunnel = h.roxTunnelAdd
	h.closeTunnel = h.roxTunnelRemove
	h.serveLocal = rox.ServeLocal
	h.simdAddr = net.JoinHostPort("127.0.0.1", strconv.Itoa(sim.DefaultPort))
	h.deleteDevice = deleteSimDevice
	h.reach, h.tunnelMus = map[string]*reachState{}, map[string]*sync.Mutex{}
	h.probe = probeHTTP
	h.findTunnel = h.roxTunnelFind
	if data, err := os.ReadFile(h.path); err == nil {
		if err := json.Unmarshal(data, &h.recs); err != nil {
			return nil, fmt.Errorf("%s: %w", h.path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	// Screenshots being rendered when rux stopped never will be.
	for _, r := range h.recs {
		for i := range r.Notes {
			if r.Notes[i].ShotNote == shotRendering {
				r.Notes[i].ShotNote = "rux restarted before the screenshot was made"
			}
		}
	}
	h.shotsOff = "screenshots are off"
	return h, nil
}

const shotRendering = "rendering"

// setBrowser picks the browser that renders note screenshots: flag's, or the first found.
//
// Screenshots render here, on the authority, rather than in the agent's guest. The authority
// hosts every review and already reaches each app through its tunnel, so one browser serves
// every backend: Linux and macOS guests, containers and cloud guests alike, including guests
// with no browser and no way to install one. The note, the reviewer's app cookies and the
// thread's files are all here too, so nothing has to go back and forth with the guest.
func (h *reviewHub) setBrowser(flag string) {
	switch b := strings.TrimSpace(flag); b {
	case "none", "off", "false":
		h.render, h.shotsOff = nil, "screenshots are off (rux serve --review-browser none)"
	default:
		if b == "" {
			b = review.FindBrowser()
		}
		if b == "" {
			h.render, h.shotsOff = nil, "no screenshots: there's no Chromium or Chrome on the authority (install one, or give rux serve --review-browser PATH)"
			log.Printf("review host: %s", h.shotsOff)
			return
		}
		h.render, h.shotsOff = review.NewRenderer(b, h).Render, ""
		log.Printf("review host: note screenshots with %s", b)
	}
}

// NoteAdded renders a note's screenshot in the background (review.Shots).
func (h *reviewHub) NoteAdded(f review.Feedback, cookies []*http.Cookie) {
	if h.render == nil {
		return
	}
	go h.shoot(f, cookies)
}

func (h *reviewHub) shoot(f review.Feedback, cookies []*http.Cookie) {
	png, err := h.render(context.Background(), f, cookies)
	h.NoteImage(f, png, err)
}

// NoteImage stores a note's screenshot, or why there isn't one (review.ImageShots: the host
// makes sim notes' screenshots from the simulator's stream; shoot hands over web ones).
func (h *reviewHub) NoteImage(f review.Feedback, png []byte, err error) {
	h.mu.Lock()
	r := h.recLocked(f.Review)
	thread := ""
	if r != nil {
		thread = r.Thread
	}
	h.mu.Unlock()
	t := h.s.get(thread)
	if t == nil {
		return
	}
	u := ""
	if err == nil {
		u, err = storeShot(t, f.ID, png)
	}
	note := ""
	if err != nil {
		log.Printf("review %s: screenshot of note %s: %v", f.Review, f.ID, err)
		note = "no screenshot: " + clipText(err.Error(), 200)
	}
	h.mu.Lock()
	if r := h.recLocked(f.Review); r != nil {
		for i := range r.Notes {
			if r.Notes[i].ID == f.ID {
				r.Notes[i].Shot, r.Notes[i].ShotNote = u, note
			}
		}
		h.saveLocked()
	}
	h.mu.Unlock()
	// No URL here: whoever reads the thread's events gets this, and screenshots are the owner's.
	t.event(ruxEv("rux_review_shot", "review", f.Review, "note", f.ID, "error", note))
}

// shotPath is where a note's screenshot is kept. It's not with the thread's shared files
// (assetsDir), which managers can open: a screenshot is made
// with the reviewer's cookies, so it's the owner's alone until they send it (reviewShots).
func shotPath(t *thread, note string) string {
	return filepath.Join(t.dir, "review-shots", note+".png")
}

// storeShot keeps a note's screenshot and returns its owner-only URL (handleReviewShot).
func storeShot(t *thread, note string, png []byte) (string, error) {
	p := shotPath(t, note)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(p, png, 0o600); err != nil {
		return "", err
	}
	return "/api/threads/" + url.PathEscape(t.meta.ID) + "/review-notes/" + url.PathEscape(note) + "/shot", nil
}

// handleReviewShot is GET /api/threads/{id}/review-notes/{nid}/shot: a note's screenshot, for
// the owner.
func (s *server) handleReviewShot(w http.ResponseWriter, r *http.Request) {
	t := s.reviewThread(w, r)
	if t == nil {
		return
	}
	// Only a note of this thread's names a file, never the URL itself.
	h, note := s.reviews, ""
	h.mu.Lock()
	for _, rec := range h.recs {
		if rec.Thread != t.meta.ID {
			continue
		}
		for _, n := range rec.Notes {
			if n.ID == r.PathValue("nid") && n.Shot != "" {
				note = n.ID
			}
		}
	}
	h.mu.Unlock()
	if note == "" {
		http.NotFound(w, r)
		return
	}
	data, err := os.ReadFile(shotPath(t, note))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Write(data)
}

func (h *reviewHub) saveLocked() error {
	data, err := json.MarshalIndent(h.recs, "", "  ")
	if err != nil {
		return err
	}
	tmp := h.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, h.path)
}

func (h *reviewHub) recLocked(id string) *reviewRec {
	for _, r := range h.recs {
		if r.ID == id {
			return r
		}
	}
	return nil
}

// allowFunc is who may review on the tailnet listener.
func (s *server) reviewAllow(flag string) func(string) bool {
	flag = strings.TrimSpace(flag)
	if flag == "" {
		flag = s.allowUser
	}
	if flag == "" || flag == "tailnet" {
		return nil
	}
	var allowed []string
	for _, f := range strings.Split(flag, ",") {
		if f = strings.ToLower(strings.TrimSpace(f)); f != "" {
			allowed = append(allowed, f)
		}
	}
	return func(login string) bool { return slices.Contains(allowed, strings.ToLower(login)) }
}

// start listens on both addresses and puts the tailnet one on Tailscale. The public one goes on
// Funnel once it's needed (ensurePublic). Problems are logged: reviews then say why they have no
// link, and the rest of rux carries on.
func (h *reviewHub) start(o reviewFlags) {
	var err error
	if h.tailnetPorts, err = parsePorts(*o.https, h.tailnetPorts); err != nil {
		log.Fatalf("--review-https: %v", err)
	}
	if h.publicPorts, err = parsePorts(*o.publicHTTPS, h.publicPorts); err != nil {
		log.Fatalf("--review-public-https: %v", err)
	}
	h.setBrowser(*o.browser)
	tailnetHost := &review.Host{Mode: review.Tailnet, Reviews: h, AllowUser: h.s.reviewAllow(*o.allow), Shots: h, Key: h.cookieKey}
	publicHost := &review.Host{Mode: review.Public, Reviews: h, Sessions: h.links, Shots: h}
	tln, err := net.Listen("tcp", *o.listen)
	if err != nil {
		log.Printf("warning: no review host (%v)", err)
		return
	}
	pln, err := net.Listen("tcp", *o.publicListen)
	if err != nil {
		log.Printf("warning: no public review listener (%v); reviewer links won't work", err)
	} else {
		go func() { log.Print(http.Serve(pln, publicHost)) }()
	}
	go func() { log.Print(http.Serve(tln, tailnetHost)) }()
	h.mu.Lock()
	h.tailnet.addr = tln.Addr().String()
	if pln != nil {
		h.public.addr = pln.Addr().String()
	}
	h.mu.Unlock()
	h.ensureTailnet()
	if h.hasLiveLinks() {
		if _, err := h.ensurePublic(); err != nil {
			log.Printf("warning: reviewer links: %v", err)
		}
	}
	log.Printf("review host on %s (tailnet %s)", h.tailnet.addr, cmpOr(h.tailnetURL(), "not served: "+h.tailnetErr()))
}

func (h *reviewHub) tailnetURL() string { h.mu.Lock(); defer h.mu.Unlock(); return h.tailnet.url }
func (h *reviewHub) tailnetErr() string { h.mu.Lock(); defer h.mu.Unlock(); return h.tailnet.err }

func addrPort(addr string) int {
	_, p, _ := net.SplitHostPort(addr)
	n, _ := strconv.Atoi(p)
	return n
}

// ensureTailnet serves the tailnet listener with tailscale serve, once.
func (h *reviewHub) ensureTailnet() {
	h.mu.Lock()
	if h.tailnet.url != "" || h.tailnet.addr == "" {
		h.mu.Unlock()
		return
	}
	addr, ports := h.tailnet.addr, h.tailnetPorts
	h.mu.Unlock()
	https, u, err := h.serveLocal(false, ports, addrPort(addr))
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil {
		h.tailnet.err = err.Error()
		log.Printf("warning: rux couldn't serve the review host on the tailnet: %v", err)
		return
	}
	h.tailnet.https, h.tailnet.url, h.tailnet.err = https, u, ""
}

// ensurePublic funnels the public listener, once, and returns its URL.
func (h *reviewHub) ensurePublic() (string, error) {
	h.mu.Lock()
	if h.public.url != "" {
		defer h.mu.Unlock()
		return h.public.url, nil
	}
	addr, ports := h.public.addr, h.publicPorts
	h.mu.Unlock()
	if addr == "" {
		return "", errors.New("the public review listener isn't running (see rux serve's log)")
	}
	https, u, err := h.serveLocal(true, ports, addrPort(addr))
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil {
		h.public.err = err.Error()
		return "", fmt.Errorf("rux couldn't put reviewer links on the internet with Tailscale Funnel: %w", err)
	}
	h.public.https, h.public.url, h.public.err = https, u, ""
	log.Printf("review host: reviewer links are on %s", u)
	return u, nil
}

func (h *reviewHub) hasLiveLinks() bool {
	for _, l := range h.links.List("") {
		if l.State == "open" || l.State == "claimed" {
			return true
		}
	}
	return false
}

// ---- review.Reviews ----

func (h *reviewHub) Review(id string) (review.Review, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.recLocked(id)
	if r == nil || r.Stopped {
		return review.Review{}, review.ErrNoReview
	}
	return review.Review{ID: r.ID, Title: r.Title, AppPort: r.Port, Round: r.Round, Kind: r.Kind, Device: r.Device, DeviceName: r.DevName,
		Where: r.where()}, nil
}

// where says where a review's app runs, for messages: "guest NAME" or "this machine".
func (r *reviewRec) where() string {
	if r.Placement == placementTunnel {
		return "guest " + cmpOr(r.Guest, "(unknown)")
	}
	return "this machine"
}

// reachState is what the hub knows about reaching one review's app.
type reachState struct {
	valid    bool      // a request got through the current way to the app (cleared when one fails)
	checked  time.Time // when that way was last checked
	reopened time.Time // when Upstream last tore down and reopened the tunnel
	inflight int       // proxied requests running now (review.ProxyTracker)
}

// How long a checked way to the app is trusted before a request checks again (cheaply: rox's
// record of the tunnel, no ssh), how soon a tunnel that was just reopened may be reopened again,
// and how long a probe waits for the app to answer.
var (
	reachTrust   = 30 * time.Second
	reopenPause  = 10 * time.Second
	probeTimeout = 15 * time.Second
)

// UpstreamFailed is told when a proxied request failed (review.UpstreamReporter): the next
// request checks the way to the app properly, and reopens the tunnel if it has to.
func (h *reviewHub) UpstreamFailed(id string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reachOf(id).valid = false
}

// ProxyStarted counts a proxied request until it ends (review.ProxyTracker). A tunnel carrying
// requests is never torn down: that would cut them off.
func (h *reviewHub) ProxyStarted(id string) func() {
	h.mu.Lock()
	h.reachOf(id).inflight++
	h.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			h.mu.Lock()
			h.reachOf(id).inflight--
			h.mu.Unlock()
		})
	}
}

func (h *reviewHub) reachOf(id string) *reachState {
	st := h.reach[id]
	if st == nil {
		st = &reachState{}
		h.reach[id] = st
	}
	return st
}

// What a probe can find out. errAppDown: the connection was closed or refused at once, which
// through a live ssh forward means nothing listens on the port in the guest (reopening the tunnel
// won't help). errNoAnswer: the connection was taken but nothing answered, which is a dead
// tunnel or an app too busy to answer (a single-threaded dev server in a long request).
var (
	errAppDown  = errors.New("nothing answers there (is the dev server running, and listening on 127.0.0.1 or 0.0.0.0?)")
	errNoAnswer = errors.New("no answer")
)

// probeHTTP checks that an HTTP server answers at addr. Any response counts, an error page or
// a 404 included: it's the server answering that matters, not what it says.
func probeHTTP(ctx context.Context, addr string) error {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/__rux_review_probe", nil)
	req.Header.Set("User-Agent", "rux-review-probe")
	tr := &http.Transport{DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext, DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		var ne net.Error
		switch {
		case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
			return fmt.Errorf("%w: it took the connection but sent no HTTP response within %s", errNoAnswer, probeTimeout)
		case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) ||
			errors.Is(err, syscall.ECONNREFUSED) || strings.Contains(err.Error(), "connection reset"):
			return errAppDown
		}
		return err
	}
	resp.Body.Close()
	return nil
}

// Upstream is where the review's app answers now. For an app in a guest, that's its rox
// tunnel (see tunnel for how it's checked and reopened).
func (h *reviewHub) Upstream(ctx context.Context, id string) (*url.URL, error) {
	h.mu.Lock()
	r := h.recLocked(id)
	if r == nil || r.Stopped {
		h.mu.Unlock()
		return nil, review.ErrNoReview
	}
	rec := *r
	h.mu.Unlock()
	switch rec.Placement {
	case placementHost:
		addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(rec.Port))
		if err := h.checkHost(ctx, id, addr); err != nil {
			return nil, fmt.Errorf("can't reach port %d on this machine: %w", rec.Port, err)
		}
		return &url.URL{Scheme: "http", Host: addr}, nil
	case placementHostSim:
		return &url.URL{Scheme: "http", Host: h.simdAddr}, nil
	}
	t := h.s.get(rec.Thread)
	if t == nil {
		return nil, review.ErrNoReview
	}
	t.mu.Lock()
	status := t.meta.Status
	t.mu.Unlock()
	switch {
	case status == "destroyed" || status == "destroying":
		return nil, review.ErrNoReview
	case asleepStatus(status):
		go h.s.wakeIfAsleep(t)
		return nil, review.ErrWaking
	case status == "lost":
		return nil, errors.New("the agent's computer is gone; the developer can restart the thread")
	case status == "provisioning" || status == "starting":
		return nil, review.ErrWaking
	}
	local, err := h.tunnel(ctx, rec.ID)
	if err != nil {
		return nil, err
	}
	return &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(local))}, nil
}

// checkHost checks an app on this machine: with a request the first time and after a failure,
// else with a connect (there's no tunnel in between, so a connect means the app is there). A busy
// app that doesn't answer a probe while requests run is let through, for the proxy to wait on.
func (h *reviewHub) checkHost(ctx context.Context, id, addr string) error {
	h.mu.Lock()
	st := h.reachOf(id)
	valid, fresh, busy := st.valid, time.Since(st.checked) < reachTrust, st.inflight > 0
	h.mu.Unlock()
	if valid && fresh {
		return nil
	}
	var err error
	if valid {
		var c net.Conn
		if c, err = net.DialTimeout("tcp", addr, 2*time.Second); err == nil {
			c.Close()
		} else {
			err = errAppDown
		}
	} else if err = h.probe(ctx, addr); errors.Is(err, errNoAnswer) && busy {
		return nil
	}
	h.mu.Lock()
	st.valid, st.checked = err == nil, time.Now()
	h.mu.Unlock()
	return err
}

// tunnel returns the local port of a review's rox tunnel, checked to reach the app. The local
// port alone proves nothing: an ssh forward accepts connections whether or not its far end is
// there, and the port a dead tunnel left can be another program's.
//
//   - First, and after a proxied request failed: rox is asked for the tunnel (rox tunnel add,
//     which reopens a dead ssh, on a new local port if the old one was taken) and a request is
//     sent through it.
//   - Then, every reachTrust: rox's record is read (rox tunnel ls, no ssh): a tunnel that moved
//     or whose ssh is gone is checked again as above.
//   - A tunnel that takes the probe's connection but doesn't answer is torn down and reopened,
//     but never while requests run through it: the app may just be busy with them.
func (h *reviewHub) tunnel(ctx context.Context, id string) (int, error) {
	h.mu.Lock()
	r := h.recLocked(id)
	if r == nil {
		h.mu.Unlock()
		return 0, review.ErrNoReview
	}
	// One check or reopen at a time per guest port (reviews of it share its tunnel), so one
	// guest that's slow to answer doesn't hold up every other review.
	key := r.Guest + ":" + strconv.Itoa(r.Port)
	mu := h.tunnelMus[key]
	if mu == nil {
		mu = &sync.Mutex{}
		h.tunnelMus[key] = mu
	}
	h.mu.Unlock()
	mu.Lock()
	defer mu.Unlock()
	h.mu.Lock()
	if r = h.recLocked(id); r == nil {
		h.mu.Unlock()
		return 0, review.ErrNoReview
	}
	guest, port, old := r.Guest, r.Port, r.Local
	st := h.reachOf(id)
	valid, fresh := st.valid && old != 0, time.Since(st.checked) < reachTrust
	h.mu.Unlock()
	if valid && fresh {
		return old, nil
	}
	setLocal := func(local int) {
		h.mu.Lock()
		defer h.mu.Unlock()
		if r := h.recLocked(id); r != nil && r.Local != local {
			r.Local = local
			h.saveLocked()
		}
	}
	if valid && h.findTunnel != nil {
		if local, up, err := h.findTunnel(guest, port); err == nil && up && local == old {
			h.mu.Lock()
			st.checked = time.Now()
			h.mu.Unlock()
			return old, nil
		}
	}
	fail := func(err error) (int, error) {
		return 0, fmt.Errorf("can't reach port %d in guest %s: %w", port, guest, err)
	}
	// check asks rox for the tunnel and sends a request through it.
	check := func() (int, error) {
		local, err := h.openTunnel(guest, port)
		if err != nil {
			return 0, fmt.Errorf("rox tunnel add: %w", err)
		}
		setLocal(local)
		err = h.probe(ctx, net.JoinHostPort("127.0.0.1", strconv.Itoa(local)))
		h.mu.Lock()
		st.valid, st.checked = err == nil, time.Now()
		h.mu.Unlock()
		return local, err
	}
	local, err := check()
	if err == nil {
		return local, nil
	}
	h.mu.Lock()
	busy, recent := st.inflight > 0, time.Since(st.reopened) < reopenPause
	h.mu.Unlock()
	switch {
	case !errors.Is(err, errNoAnswer):
		return fail(err) // the tunnel works and nothing listens behind it, or rox couldn't open it
	case busy:
		// Requests are running through this tunnel: the app is likely busy with them, and
		// tearing the tunnel down would cut them off. Let this one through to wait its turn.
		log.Printf("review %s: port %d in %s didn't answer a check while requests run through its tunnel; keeping it", id, port, guest)
		return local, nil
	case recent:
		return fail(err)
	}
	// The tunnel's ssh may be up but its connection dead (the guest restarted or moved), which
	// rox can't tell: remove the tunnel and open a new one.
	log.Printf("review %s: port %d in %s doesn't answer through its tunnel (%v); reopening it", id, port, guest, err)
	if cerr := h.closeTunnel(guest, port); cerr != nil {
		log.Printf("review %s: removing its tunnel: %v", id, cerr)
	}
	h.mu.Lock()
	st.reopened = time.Now()
	h.mu.Unlock()
	if local, err = check(); err != nil {
		return fail(err)
	}
	return local, nil
}

// roxTunnelFind reads rox's record of a guest port's tunnel: its local port, and whether its
// ssh is up (rox tunnel ls --json; an older rox doesn't say, which counts as up).
func (h *reviewHub) roxTunnelFind(guest string, port int) (int, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, cmpOr(h.s.roxBin, "rox"), "tunnel", "ls", guest, "--json").Output()
	if err != nil {
		return 0, false, err
	}
	var j struct {
		Tunnels []rox.TunnelJSON `json:"tunnels"`
	}
	if err := json.Unmarshal(out, &j); err != nil {
		return 0, false, err
	}
	for _, t := range j.Tunnels {
		if t.Port == port {
			return t.Local, t.Up == nil || *t.Up, nil
		}
	}
	return 0, false, nil
}

func (h *reviewHub) roxTunnelAdd(guest string, port int) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, cmpOr(h.s.roxBin, "rox"), "tunnel", "add", guest, strconv.Itoa(port), "--json").Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return 0, errors.New(strings.TrimSpace(lastLine(string(ee.Stderr))))
		}
		return 0, err
	}
	var j rox.TunnelJSON
	if err := json.Unmarshal(out, &j); err != nil || j.Local == 0 {
		return 0, fmt.Errorf("rox tunnel add printed %q", strings.TrimSpace(string(out)))
	}
	return j.Local, nil
}

func (h *reviewHub) roxTunnelRemove(guest string, port int) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return exec.CommandContext(ctx, cmpOr(h.s.roxBin, "rox"), "tunnel", "remove", guest, strconv.Itoa(port)).Run()
}

func (h *reviewHub) AddNote(id string, f review.Feedback) (review.Feedback, error) {
	h.mu.Lock()
	r := h.recLocked(id)
	if r == nil || r.Stopped {
		h.mu.Unlock()
		return review.Feedback{}, review.ErrNoReview
	}
	if len(r.Notes) >= review.MaxNotes {
		h.mu.Unlock()
		return review.Feedback{}, errors.New("this review has too many notes")
	}
	f.ID, f.Status, f.Round = "n-"+randHex(4), review.StatusNew, r.Round
	if h.render != nil || f.Sim != nil {
		f.ShotNote = shotRendering // sim notes' screenshots need no browser (review.ImageShots)
	}
	r.Notes = append(r.Notes, f)
	thread, title, first := r.Thread, r.Title, firstWaitingLocked(r, f.ID)
	err := h.saveLocked()
	h.mu.Unlock()
	if err != nil {
		return review.Feedback{}, err
	}
	if t := h.s.get(thread); t != nil {
		t.event(ruxEv("rux_review_note", "review", id, "review_title", title, "note", f.ID, "kind", f.Kind,
			"reviewer", f.Reviewer.Name, "verified", f.Reviewer.Verified(), "url", f.URL,
			"text", clipText(cmpOr(f.Reviewer.Name, "A reviewer")+": "+cmpOr(f.Comment, "(a drawing)"), 300)))
		if first {
			postQueueUI(t, id) // the queue was empty: show it where the conversation is now
		}
	}
	return f, nil
}

func (h *reviewHub) Notes(id string) ([]review.Feedback, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.recLocked(id)
	if r == nil {
		return nil, review.ErrNoReview
	}
	return slices.Clone(r.Notes), nil
}

// ---- views ----

// reviewView is a review as the app and rux review ls show it.
type reviewView struct {
	ID        string            `json:"id"`
	Thread    string            `json:"thread"`
	Title     string            `json:"title,omitempty"`
	Port      int               `json:"port"`
	Path      string            `json:"path"`
	Kind      string            `json:"kind"`
	Device    string            `json:"device,omitempty"`
	DevName   string            `json:"device_name,omitempty"`
	Placement string            `json:"placement"`
	Round     int               `json:"round"`
	Created   time.Time         `json:"created"`
	Stopped   bool              `json:"stopped,omitempty"`
	URL       string            `json:"url,omitempty"` // the tailnet link, once served
	URLError  string            `json:"url_error,omitempty"`
	Links     []review.LinkView `json:"links"`
	Counts    map[string]int    `json:"counts"`
}

func (h *reviewHub) viewLocked(r *reviewRec) reviewView {
	v := reviewView{ID: r.ID, Thread: r.Thread, Title: r.Title, Port: r.Port, Path: r.Path, Placement: r.Placement,
		Kind: cmpOr(r.Kind, review.KindWeb), Device: r.Device, DevName: r.DevName,
		Round: r.Round, Created: r.Created, Stopped: r.Stopped, Links: h.links.List(r.ID), Counts: map[string]int{}}
	for _, n := range r.Notes {
		v.Counts[n.Status]++
	}
	if h.tailnet.url != "" && !r.Stopped {
		v.URL = strings.TrimSuffix(h.tailnet.url, "/") + review.Prefix + "t/" + r.ID
		if r.Path != "" && r.Path != "/" {
			v.URL += "?next=" + url.QueryEscape(r.Path)
		}
	} else if !r.Stopped {
		v.URLError = cmpOr(h.tailnet.err, "the review host isn't on the tailnet yet")
	}
	return v
}

func (h *reviewHub) threadViews(thread string) []reviewView {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := []reviewView{}
	for _, r := range h.recs {
		if r.Thread == thread {
			out = append(out, h.viewLocked(r))
		}
	}
	return out
}

// ---- the agent's side: the guest listener ----

// handleReviewStart is POST /review?thread=ID {port, path, title}: start (or update) a review of
// the thread's dev server.
func (s *server) handleReviewStart(w http.ResponseWriter, r *http.Request) {
	t := s.guestThread(w, r)
	if t == nil {
		return
	}
	if s.reviews == nil {
		http.Error(w, "the review host is off on this authority (rux serve --review=false)", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		Port  int    `json:"port"`
		Path  string `json:"path"`
		Title string `json:"title"`
		// An iOS simulator review: kind "sim", the simulator's udid and name; port is rox-simd's.
		Kind       string `json:"kind"`
		Device     string `json:"device"`
		DeviceName string `json:"device_name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		http.Error(w, "expected {\"port\": N}", http.StatusBadRequest)
		return
	}
	var dev *simTarget
	switch req.Kind {
	case "", review.KindWeb:
	case review.KindSim:
		if !udidRe.MatchString(req.Device) {
			http.Error(w, "a sim review needs the simulator's udid (rux review --sim)", http.StatusBadRequest)
			return
		}
		if req.Port == 0 {
			req.Port = sim.DefaultPort
		}
		dev = &simTarget{udid: req.Device, name: clipText(strings.TrimSpace(req.DeviceName), 80)}
	default:
		http.Error(w, "kind must be web or sim", http.StatusBadRequest)
		return
	}
	if req.Port < 1 || req.Port > 65535 {
		http.Error(w, "port must be 1-65535", http.StatusBadRequest)
		return
	}
	req.Path = cmpOr(strings.TrimSpace(req.Path), "/")
	if !strings.HasPrefix(req.Path, "/") || strings.HasPrefix(req.Path, "//") {
		http.Error(w, "path must start with /", http.StatusBadRequest)
		return
	}
	v, err := s.reviews.startReview(t, req.Port, req.Path, clipText(strings.TrimSpace(req.Title), 120), dev)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSONResp(w, http.StatusCreated, v)
}

// simTarget is the simulator a sim review shows.
type simTarget struct{ udid, name string }

// udidRe is what a simulator udid looks like (simctl's are UUIDs); it goes into the helper's
// URL paths, so nothing else is let through.
var udidRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)

// Where a review's app runs, as the authority reaches it (reviewRec.Placement).
const (
	placementHost    = "host"     // on this machine, at 127.0.0.1:PORT (a thread with no guest)
	placementTunnel  = "tunnel"   // in the thread's rox guest, through rox tunnel
	placementHostSim = "host-sim" // this Mac's own rox-simd, for the ios-sim action (review_hostsim.go)
)

// startReview starts or updates a review the agent asked for. Its placement follows the
// thread: a tunnel into its guest, or this machine for a thread without one.
func (h *reviewHub) startReview(t *thread, port int, path, title string, dev *simTarget) (reviewView, error) {
	m := t.view()
	placement, guest := placementTunnel, m.Guest
	if m.Backend != "rox" || m.Guest == "" {
		placement, guest = placementHost, ""
	}
	return h.startReviewAt(t, placement, guest, port, path, title, dev)
}

func (h *reviewHub) startReviewAt(t *thread, placement, guest string, port int, path, title string, dev *simTarget) (reviewView, error) {
	m := t.view()
	kind := ""
	if dev != nil {
		kind, path = review.KindSim, "/"
	}
	h.mu.Lock()
	var rec *reviewRec
	for _, r := range h.recs {
		if r.Thread == m.ID && r.Port == port && !r.Stopped && r.Kind == kind && r.Placement == placement && (dev == nil || r.Device == dev.udid) {
			rec = r
		}
	}
	isNew := rec == nil
	if isNew {
		rec = &reviewRec{ID: "rv-" + randHex(16), Thread: m.ID, Port: port, Placement: placement, Guest: guest, Created: time.Now().UTC(), Kind: kind}
		if dev != nil {
			rec.Device = dev.udid
		}
		h.recs = append(h.recs, rec)
	}
	rec.Path = path
	if dev != nil {
		rec.DevName = cmpOr(dev.name, rec.DevName)
	}
	if title != "" || isNew {
		def := cmpOr(m.Title, m.ID)
		if dev != nil {
			def = cmpOr(dev.name, "iOS simulator") + " · " + def
		}
		rec.Title = cmpOr(title, def)
	}
	err := h.saveLocked()
	h.mu.Unlock()
	if err != nil {
		return reviewView{}, err
	}
	if placement != placementHostSim {
		// Fail now, while the agent is there to read why, rather than on the reviewer's screen:
		// check that a request from here, through the tunnel for a guest, gets an answer.
		h.mu.Lock()
		h.reachOf(rec.ID).valid = false
		h.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		_, err := h.Upstream(ctx, rec.ID)
		cancel()
		if err != nil && !errors.Is(err, review.ErrWaking) {
			return reviewView{}, fmt.Errorf("%w. The review host on the authority must reach it before reviewers can; no link was made", err)
		}
	}
	if dev != nil {
		if err := h.checkSim(rec.ID, dev.udid); err != nil {
			return reviewView{}, err
		}
	}
	h.ensureTailnet()
	h.mu.Lock()
	v := h.viewLocked(rec)
	h.mu.Unlock()
	state := "updated"
	if isNew {
		state = "started"
	}
	t.event(ruxEv("rux_review", "review", v.ID, "state", state, "title", v.Title, "port", port, "url", v.URL, "round", v.Round,
		"kind", v.Kind, "device_name", v.DevName))
	if isNew {
		postQueueUI(t, v.ID) // review_ui.go
	}
	return v, nil
}

// checkSim asks the review's rox-simd, through its tunnel, whether it knows the simulator.
func (h *reviewHub) checkSim(id, udid string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	up, err := h.Upstream(ctx, id)
	if err != nil {
		return err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, up.String()+"/devices", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("rox-simd doesn't answer on port %d in the guest (%v); run rux sim doctor", addrPort(up.Host), err)
	}
	defer resp.Body.Close()
	var out struct {
		Devices []sim.Device `json:"devices"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out) != nil {
		return fmt.Errorf("rox-simd's GET /devices answered %s; run rux sim doctor", resp.Status)
	}
	for _, d := range out.Devices {
		if d.UDID == udid {
			if !d.Booted() {
				return fmt.Errorf("%s is %s: boot it with rux sim boot first", d.Name, strings.ToLower(cmpOr(d.State, "not booted")))
			}
			return nil
		}
	}
	return fmt.Errorf("rox-simd has no simulator %s (rux sim devices lists them)", udid)
}

// handleReviewList is GET /review?thread=ID.
func (s *server) handleReviewList(w http.ResponseWriter, r *http.Request) {
	t := s.guestThread(w, r)
	if t == nil {
		return
	}
	if s.reviews == nil {
		writeJSONResp(w, 200, []reviewView{})
		return
	}
	writeJSONResp(w, 200, s.reviews.threadViews(t.meta.ID))
}

// threadReview finds a review of thread t, or answers 404.
func (h *reviewHub) threadReview(w http.ResponseWriter, t *thread, id string) *reviewRec {
	h.mu.Lock()
	defer h.mu.Unlock()
	if r := h.recLocked(id); r != nil && r.Thread == t.meta.ID {
		return r
	}
	http.Error(w, "no such review in this thread", http.StatusNotFound)
	return nil
}

// handleReviewStop is DELETE /review/{rid}?thread=ID (the agent) and
// DELETE /api/threads/{id}/reviews/{rid} (the developer).
func (s *server) handleReviewStop(w http.ResponseWriter, r *http.Request) {
	t := s.reviewThread(w, r)
	if t == nil {
		return
	}
	if s.reviews.threadReview(w, t, r.PathValue("rid")) == nil {
		return
	}
	if err := s.reviews.stop(t, r.PathValue("rid")); err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	writeJSONResp(w, 200, map[string]bool{"ok": true})
}

func (h *reviewHub) stop(t *thread, id string) error {
	h.mu.Lock()
	r := h.recLocked(id)
	if r == nil || r.Stopped {
		h.mu.Unlock()
		return nil
	}
	r.Stopped = true
	guest, port, placement, udid := r.Guest, r.Port, r.Placement, r.Device
	shared, devShared := false, false
	for _, o := range h.recs {
		if o != r && !o.Stopped && o.Guest == guest && o.Port == port {
			shared = true
		}
		if o != r && !o.Stopped && o.Placement == placementHostSim && o.Device == udid {
			devShared = true
		}
	}
	err := h.saveLocked()
	h.mu.Unlock()
	if err != nil {
		return err
	}
	h.links.RevokeReview(id)
	if placement == placementTunnel && !shared {
		if err := h.closeTunnel(guest, port); err != nil {
			log.Printf("review %s: removing its tunnel: %v", id, err)
		}
	}
	if placement == placementHostSim && !devShared {
		// The ios-sim action made this device for the thread; nothing else uses it.
		if err := h.deleteDevice(udid); err != nil {
			log.Printf("review %s: deleting simulator %s: %v", id, udid, err)
		}
	}
	t.event(ruxEv("rux_review", "review", id, "state", "stopped"))
	return nil
}

// handleReviewAgain is POST /review/{rid}/again?thread=ID: the agent made changes. Notes sent to
// it are marked done, and a new round starts.
func (s *server) handleReviewAgain(w http.ResponseWriter, r *http.Request) {
	t := s.reviewThread(w, r)
	if t == nil {
		return
	}
	h := s.reviews
	rec := h.threadReview(w, t, r.PathValue("rid"))
	if rec == nil {
		return
	}
	h.mu.Lock()
	if rec.Stopped {
		h.mu.Unlock()
		http.Error(w, "the review has stopped; start a new one with rux review", http.StatusConflict)
		return
	}
	rec.Round++
	var done []string
	for i := range rec.Notes {
		if rec.Notes[i].Status == review.StatusSent {
			rec.Notes[i].Status = review.StatusDone
			done = append(done, rec.Notes[i].ID)
		}
	}
	err := h.saveLocked()
	v := h.viewLocked(rec)
	h.mu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if len(done) > 0 {
		t.event(ruxEv("rux_review_status", "review", rec.ID, "notes", done, "status", review.StatusDone))
	}
	t.event(ruxEv("rux_review", "review", rec.ID, "state", "again", "title", v.Title, "url", v.URL, "round", v.Round))
	writeJSONResp(w, 200, v)
}

// ---- the developer's side: the app API ----

// reviewThread is the thread of an app or guest review request: the app's path {id}, or the
// guest's ?thread= with its token.
func (s *server) reviewThread(w http.ResponseWriter, r *http.Request) *thread {
	var t *thread
	if id := r.PathValue("id"); id != "" {
		if t = s.get(id); t == nil {
			httpErr(w, 404, "no such thread")
			return nil
		}
	} else if t = s.guestThread(w, r); t == nil {
		return nil
	}
	if s.reviews == nil {
		httpErr(w, http.StatusServiceUnavailable, "the review host is off on this authority")
		return nil
	}
	return t
}

// handleThreadReviews is GET /api/threads/{id}/reviews: the thread's reviews and their notes
// (the queue).
func (s *server) handleThreadReviews(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	out := struct {
		Reviews []reviewView      `json:"reviews"`
		Notes   []review.Feedback `json:"notes"`
		Public  string            `json:"public,omitempty"`
		// ShotsOff says why notes get no screenshots, when they don't.
		ShotsOff string `json:"shots_off,omitempty"`
	}{Reviews: []reviewView{}, Notes: []review.Feedback{}}
	if s.reviews == nil {
		writeJSONResp(w, 200, out)
		return
	}
	out.Reviews = s.reviews.threadViews(t.meta.ID)
	h := s.reviews
	h.mu.Lock()
	for _, rec := range h.recs {
		if rec.Thread == t.meta.ID {
			out.Notes = append(out.Notes, rec.Notes...)
		}
	}
	out.Public = h.public.url
	if h.render == nil {
		out.ShotsOff = h.shotsOff
	}
	h.mu.Unlock()
	writeJSONResp(w, 200, out)
}

// handleReviewNoteStatus is PATCH /api/threads/{id}/review-notes/{nid} {status}.
func (s *server) handleReviewNoteStatus(w http.ResponseWriter, r *http.Request) {
	t := s.reviewThread(w, r)
	if t == nil {
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req) != nil {
		httpErr(w, 400, "bad JSON")
		return
	}
	switch req.Status {
	case review.StatusNew, review.StatusDismissed, review.StatusDone:
	default:
		httpErr(w, 400, "status must be new, dismissed or done (send notes with /review-notes/send)")
		return
	}
	rid, err := s.reviews.setStatus(t.meta.ID, []string{r.PathValue("nid")}, req.Status)
	if err != nil {
		httpErr(w, 404, err.Error())
		return
	}
	t.event(ruxEv("rux_review_status", "review", rid, "notes", []string{r.PathValue("nid")}, "status", req.Status))
	writeJSONResp(w, 200, map[string]bool{"ok": true})
}

// setStatus sets notes of a thread's reviews to status, returning their review (the last one).
func (h *reviewHub) setStatus(thread string, ids []string, status string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	found, rid := 0, ""
	for _, rec := range h.recs {
		if rec.Thread != thread {
			continue
		}
		for i := range rec.Notes {
			if slices.Contains(ids, rec.Notes[i].ID) {
				rec.Notes[i].Status = status
				found++
				rid = rec.ID
			}
		}
	}
	if found != len(ids) {
		return "", errors.New("no such note in this thread")
	}
	return rid, h.saveLocked()
}

// handleReviewSend is POST /api/threads/{id}/review-notes/send {notes, text}: the developer
// sends the notes they chose to the agent, as one message with their own words first.
func (s *server) handleReviewSend(w http.ResponseWriter, r *http.Request) {
	t := s.reviewThread(w, r)
	if t == nil {
		return
	}
	var req struct {
		Notes []string `json:"notes"`
		Text  string   `json:"text"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req) != nil || len(req.Notes) == 0 {
		httpErr(w, 400, `expected {"notes": [ids], "text": "..."}`)
		return
	}
	h := s.reviews
	h.mu.Lock()
	var picked []review.Feedback
	title := ""
	for _, id := range req.Notes {
		for _, rec := range h.recs {
			if rec.Thread != t.meta.ID {
				continue
			}
			for _, n := range rec.Notes {
				if n.ID == id {
					picked = append(picked, n)
					title = rec.Title
				}
			}
		}
	}
	h.mu.Unlock()
	if len(picked) != len(req.Notes) {
		httpErr(w, 404, "no such note in this thread")
		return
	}
	files := s.reviewShots(t, picked)
	text := review.Batch(title, picked, req.Text)
	waking, err := s.enqueueUser(t, wireMsg{T: "user", Text: text, Files: files}, false)
	if err != nil {
		httpErr(w, http.StatusConflict, err.Error())
		return
	}
	rid, err := h.setStatus(t.meta.ID, req.Notes, review.StatusSent)
	if err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	t.event(ruxEv("rux_review_status", "review", rid, "notes", req.Notes, "status", review.StatusSent))
	writeJSONResp(w, 202, map[string]any{"ok": true, "waking": waking})
}

// maxShotsPerSend is how many screenshots go with one message, like the app's own limit on a
// message's images.
const maxShotsPerSend = 10

// reviewShots loads the notes' screenshots to attach to their message, in order. Each is copied
// to the thread's shared files, since the message shows it to everyone who sees the thread. A
// note whose screenshot is missing, too big, or past the limit has its Shot cleared, so
// review.Batch numbers only the images that are attached.
//
// Copies get unguessable names, so if the send fails, nobody can find one: only the message's
// events have its URL. They aren't removed: they count towards the thread's shared-files quota
// like any other.
func (s *server) reviewShots(t *thread, notes []review.Feedback) []attachment {
	var files []attachment
	for i := range notes {
		u := notes[i].Shot
		notes[i].Shot = ""
		if u == "" || len(files) >= maxShotsPerSend {
			continue
		}
		data, err := os.ReadFile(shotPath(t, notes[i].ID))
		if err != nil || len(data) > 5<<20 {
			continue
		}
		name := "review-" + notes[i].ID + "-" + randHex(16) + ".png"
		sent, err := s.storeAssetBytes(t, data, name)
		if err != nil {
			log.Printf("review: attaching the screenshot of note %s: %v", notes[i].ID, err)
			continue
		}
		notes[i].Shot = u
		files = append(files, attachment{Name: name, Mime: "image/png", Data: data, URL: sent})
	}
	return files
}

// handleReviewLinkCreate is POST /api/threads/{id}/reviews/{rid}/links {name, days, devices}: a
// reviewer link for someone outside the tailnet. Only the developer can make one; it's shown
// once.
func (s *server) handleReviewLinkCreate(w http.ResponseWriter, r *http.Request) {
	t := s.reviewThread(w, r)
	if t == nil {
		return
	}
	h := s.reviews
	rec := h.threadReview(w, t, r.PathValue("rid"))
	if rec == nil {
		return
	}
	var req struct {
		Name    string `json:"name"`
		Days    int    `json:"days"`
		Devices int    `json:"devices"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req) != nil {
		httpErr(w, 400, "bad JSON")
		return
	}
	if req.Days == 0 {
		req.Days = 7
	}
	if req.Devices == 0 {
		req.Devices = 1
	}
	h.mu.Lock()
	stopped := rec.Stopped
	h.mu.Unlock()
	if stopped {
		httpErr(w, http.StatusConflict, "the review has stopped")
		return
	}
	base, err := h.ensurePublic()
	if err != nil {
		httpErr(w, http.StatusBadGateway, err.Error())
		return
	}
	v, token, err := h.links.Create(rec.ID, t.meta.ID, req.Name, time.Duration(req.Days)*24*time.Hour, req.Devices)
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	t.event(ruxEv("rux_review_link", "review", rec.ID, "link", v.ID, "name", v.Name, "state", "created", "expires", v.Expires))
	writeJSONResp(w, 201, map[string]any{"link": v, "url": strings.TrimSuffix(base, "/") + review.Prefix + "r/" + token})
}

// handleReviewLinkRevoke is DELETE /api/threads/{id}/reviews/{rid}/links/{lid}.
func (s *server) handleReviewLinkRevoke(w http.ResponseWriter, r *http.Request) {
	t := s.reviewThread(w, r)
	if t == nil {
		return
	}
	rec := s.reviews.threadReview(w, t, r.PathValue("rid"))
	if rec == nil {
		return
	}
	l, ok := s.reviews.links.Get(r.PathValue("lid"))
	if !ok || l.Review != rec.ID {
		httpErr(w, 404, "no such link")
		return
	}
	if err := s.reviews.links.Revoke(l.ID); err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	t.event(ruxEv("rux_review_link", "review", rec.ID, "link", l.ID, "name", l.Name, "state", "revoked"))
	writeJSONResp(w, 200, map[string]bool{"ok": true})
}
