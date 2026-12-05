package review

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed overlay.js
var overlayJS []byte

// Mode is who a listener lets in.
type Mode int

const (
	// Tailnet is a listener behind tailscale serve: reviewers are whoever Tailscale's
	// Tailscale-User-Login header says, if AllowUser lets them in.
	Tailnet Mode = iota
	// Public is a listener behind tailscale funnel: only sessions claimed from reviewer links.
	// Tailscale headers are ignored, since anyone on the internet could send them.
	Public
	// Local trusts everyone who can reach the listener. For development and tests only.
	Local
	// Render is a Renderer's private listener: one-time shot URLs, and mark.js in place of the
	// overlay.
	Render
)

func (m Mode) String() string {
	return [...]string{"tailnet", "public", "local", "render"}[m]
}

// Review is what the host needs to know about one review.
type Review struct {
	ID    string
	Title string
	// AppPort is the dev server's port where it runs, so the app's absolute
	// http://localhost:AppPort/ URLs can be pointed back at the review host.
	AppPort int
	Round   int
	// Kind is KindWeb (or "") for a dev server, KindSim for an iOS simulator: then the upstream
	// is the rox-simd helper, Device the simulator's udid, and the host serves its device page
	// (sim.go).
	Kind       string
	Device     string
	DeviceName string
	// Where says where the app runs, for error pages: "guest NAME", or "this machine".
	Where string
}

// UpstreamReporter is a Reviews that wants to hear when a request through the upstream
// Upstream gave failed, so it checks (and reopens) its way to the app before the next one.
type UpstreamReporter interface {
	UpstreamFailed(id string, err error)
}

// ProxyTracker is a Reviews that wants to know which reviews have requests running through the
// proxy (so it doesn't tear down a tunnel that carries them). ProxyStarted returns the func to
// call when the request ends.
type ProxyTracker interface {
	ProxyStarted(id string) (done func())
}

// Proxy timeouts: connecting to the upstream (a local tunnel, normally instant), and waiting
// for the app's response headers. The second is long, so slow requests (a 45-second POST, a
// page compiled on first load) pass; it's there so a tunnel whose far end is gone ends in a page
// that says so rather than a tab that loads forever. Once headers arrive nothing is timed, so
// streams (server-sent events, long downloads) last as long as the app keeps them open.
var (
	ProxyDialTimeout   = 10 * time.Second
	ProxyHeaderTimeout = 5 * time.Minute
)

// unreachable is the error page's text for an app the proxy couldn't reach.
func unreachable(rv Review, err error) string {
	where := cmpOrStr(rv.Where, "the agent's guest")
	if !strings.HasPrefix(where, "this ") {
		where = "in " + where
	} else {
		where = "on " + where
	}
	if ne := net.Error(nil); errors.As(err, &ne) && ne.Timeout() && strings.Contains(err.Error(), "awaiting response headers") {
		return fmt.Sprintf("The app on port %d %s sent no response within %s, the review host's limit for one request. This page tries again every few seconds.", rv.AppPort, where, ProxyHeaderTimeout)
	}
	return fmt.Sprintf("Can't reach port %d %s: %v. The agent may be restarting its dev server; this page tries again every few seconds.", rv.AppPort, where, err)
}

// IsSim reports whether the review is of an iOS simulator.
func (r Review) IsSim() bool { return r.Kind == KindSim }

var (
	// ErrNoReview is a review that doesn't exist or has stopped.
	ErrNoReview = errors.New("this review has ended")
	// ErrWaking is returned by Upstream while the app's guest is being woken.
	ErrWaking = errors.New("the app is waking up")
)

// Reviews is the host's owner: rux's authority, or a guest asking it.
type Reviews interface {
	Review(id string) (Review, error)
	// Upstream is where the review's app answers now (it can move when a tunnel does).
	Upstream(ctx context.Context, id string) (*url.URL, error)
	// AddNote stores a note the host checked; the owner sets its ID, Status and Round.
	AddNote(id string, f Feedback) (Feedback, error)
	// Notes are the review's notes, for the overlay to draw.
	Notes(id string) ([]Feedback, error)
}

// Host serves reviews on one listener.
type Host struct {
	Mode    Mode
	Reviews Reviews
	// Sessions resolves reviewer links (Public).
	Sessions Sessions
	// AllowUser decides which tailnet logins may review (Tailnet). Nil allows every login.
	AllowUser func(login string) bool
	// LocalName names the reviewer in Local mode.
	LocalName string
	// Shots, when set, is told about each stored note so it can render its screenshot.
	Shots Shots
	// Key signs Tailnet and Local review cookies (LoadKey). Without one the host makes its own,
	// and its cookies last until it stops.
	Key []byte

	render *Renderer // Render mode's jobs
	sims   simState  // frames reviewers are annotating on sim reviews

	once    sync.Once
	proxy   *httputil.ReverseProxy
	limiter *limiter
	key     []byte
}

const (
	reviewCookie  = "rx_review"   // Tailnet and Local: the review ID and login, signed
	sessionCookie = "rx_review_s" // Public: the session secret
	shotCookie    = "rx_review_k" // Render: the shot job's token
)

type ctxKey struct{}

type proxyState struct {
	review   Review
	upstream *url.URL
	cookies  []*http.Cookie // Render: the reviewer's app cookies
}

func (h *Host) init() {
	h.once.Do(func() {
		h.limiter = newLimiter()
		h.key = h.Key
		if len(h.key) == 0 {
			h.key = make([]byte, 32)
			if _, err := rand.Read(h.key); err != nil {
				panic(err)
			}
		}
		// Not http.DefaultTransport: it has no response timeout, so a tunnel whose far end is
		// gone (an ssh forward still listening here) would leave the reviewer's tab loading forever.
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.DialContext = (&net.Dialer{Timeout: ProxyDialTimeout, KeepAlive: 30 * time.Second}).DialContext
		transport.ResponseHeaderTimeout = ProxyHeaderTimeout
		h.proxy = &httputil.ReverseProxy{
			Rewrite:        h.rewrite,
			ModifyResponse: h.modify,
			Transport:      transport,
			ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
				st, _ := r.Context().Value(ctxKey{}).(*proxyState)
				var rv Review
				if st != nil {
					rv = st.review
					if rep, ok := h.Reviews.(UpstreamReporter); ok {
						rep.UpstreamFailed(rv.ID, err)
					}
				}
				log.Printf("review %s: proxying %s: %v", rv.ID, r.URL.Path, err)
				if errors.Is(err, context.Canceled) && r.Context().Err() != nil {
					return // the reviewer went away
				}
				page(w, r, http.StatusBadGateway, "The app isn't answering", unreachable(rv, err), true)
			},
		}
	})
}

// ServeHTTP routes the host's own paths and proxies the rest to the review's app.
func (h *Host) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.init()
	if h.Mode == Public {
		// Funnel doesn't send these, so any that arrive were made up by the visitor.
		for k := range r.Header {
			if strings.HasPrefix(strings.ToLower(k), "tailscale-") {
				r.Header.Del(k)
			}
		}
	}
	if r.Header.Get("Service-Worker") == "script" {
		// All reviews on a listener share its origin, so a worker would reach past its own.
		http.Error(w, "service workers aren't served through a review", http.StatusForbidden)
		return
	}
	p := r.URL.Path
	if h.Mode == Render {
		if h.renderRoute(w, r) {
			return
		}
	}
	switch {
	case p == Prefix+"overlay.js" && h.Mode != Render:
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(overlayJS)
		return
	case strings.HasPrefix(p, Prefix+"t/") && h.Mode != Public:
		h.enter(w, r, strings.TrimPrefix(p, Prefix+"t/"))
		return
	case strings.HasPrefix(p, Prefix+"r/") && h.Mode == Public:
		h.link(w, r, strings.TrimPrefix(p, Prefix+"r/"))
		return
	}
	sess, err := h.session(r)
	if err != nil {
		h.denied(w, r, err)
		return
	}
	switch p {
	case Prefix + "feedback":
		if h.Mode == Render {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "screenshots don't take notes"})
			return
		}
		h.feedback(w, r, sess)
		return
	case Prefix + "cookie.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		prefix, _ := json.Marshal(AppCookiePrefix(sess.Review))
		fmt.Fprintf(w, cookieShim, prefix)
		return
	case Prefix + "me":
		rv, err := h.Reviews.Review(sess.Review)
		if err != nil {
			h.denied(w, r, err)
			return
		}
		writeJSON(w, 200, map[string]any{"review": rv.ID, "title": rv.Title, "round": rv.Round,
			"name": sess.Who.Name, "kind": sess.Who.Kind, "mode": h.Mode.String(),
			"review_kind": cmpOrStr(rv.Kind, KindWeb), "device": rv.DeviceName})
		return
	}
	rv, err := h.Reviews.Review(sess.Review)
	if err != nil {
		h.denied(w, r, err)
		return
	}
	if rv.IsSim() {
		if h.Mode == Render {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		h.simRoute(w, r, sess, rv)
		return
	}
	up, err := h.Reviews.Upstream(r.Context(), rv.ID)
	if errors.Is(err, ErrWaking) {
		page(w, r, http.StatusServiceUnavailable, "Waking the app", "The agent's computer was asleep. This page reloads when the app is ready.", true)
		return
	}
	if err != nil {
		log.Printf("review %s: upstream: %v", rv.ID, err)
		page(w, r, http.StatusBadGateway, "The app isn't available", err.Error(), true)
		return
	}
	st := &proxyState{review: rv, upstream: up}
	if h.Mode == Render {
		st.cookies = sess.cookies
	}
	if foreignPage(r) && (unsafeMethod(r.Method) || websocketUpgrade(r)) {
		// The proxy tells the app the request came from its own origin (rewrite), so a page
		// elsewhere doesn't get to change anything or open a socket through it.
		http.Error(w, "cross-origin request refused", http.StatusForbidden)
		return
	}
	if tr, ok := h.Reviews.(ProxyTracker); ok {
		defer tr.ProxyStarted(rv.ID)()
	}
	ctx := context.WithValue(r.Context(), ctxKey{}, st)
	h.proxy.ServeHTTP(w, r.WithContext(ctx))
}

// renderRoute serves Render mode's own paths: /__review/shot/TOKEN starts a shot job's browser
// session and sends it to the note's page; /__review/mark.js is the marker with the job's note.
func (h *Host) renderRoute(w http.ResponseWriter, r *http.Request) bool {
	p := r.URL.Path
	switch {
	case strings.HasPrefix(p, Prefix+"shot/"):
		token := strings.TrimPrefix(p, Prefix+"shot/")
		if h.render == nil || h.render.job(token) == nil {
			http.Error(w, "no such shot", http.StatusNotFound)
			return true
		}
		http.SetCookie(w, &http.Cookie{Name: shotCookie, Value: token, Path: "/", HttpOnly: true})
		http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), http.StatusSeeOther)
		return true
	case p == Prefix+"mark.js":
		sess, err := h.session(r)
		if err != nil {
			http.Error(w, "no shot", http.StatusUnauthorized)
			return true
		}
		note, _ := json.Marshal(sess.note)
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprintf(w, "window.__reviewNote = %s;\n", note)
		w.Write(markJS)
		return true
	}
	return false
}

// tailnetWho is the Tailscale identity of a request, or an error saying why there isn't one.
func (h *Host) tailnetWho(r *http.Request) (Identity, error) {
	if h.Mode == Local {
		return Identity{Kind: "local", Name: firstNonEmpty(h.LocalName, "Local reviewer")}, nil
	}
	login := r.Header.Get("Tailscale-User-Login")
	if login == "" {
		return Identity{}, errors.New("open this review through your tailnet")
	}
	if h.AllowUser != nil && !h.AllowUser(login) {
		return Identity{}, fmt.Errorf("%s isn't allowed to review here", login)
	}
	return Identity{Kind: "tailnet", Login: login, Name: firstNonEmpty(r.Header.Get("Tailscale-User-Name"), login)}, nil
}

// enter starts a tailnet (or local) review session: /__review/t/ID.
func (h *Host) enter(w http.ResponseWriter, r *http.Request, id string) {
	who, err := h.tailnetWho(r)
	if err != nil {
		h.denied(w, r, err)
		return
	}
	if _, err := h.Reviews.Review(id); err != nil {
		h.denied(w, r, err)
		return
	}
	value := h.signReview(id, who.Login, time.Now().Add(reviewCookieTTL))
	http.SetCookie(w, &http.Cookie{Name: reviewCookie, Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: secure(r), MaxAge: int(reviewCookieTTL / time.Second)})
	http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), http.StatusSeeOther)
}

func secure(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func (h *Host) session(r *http.Request) (Session, error) {
	if h.Mode == Render {
		c, err := r.Cookie(shotCookie)
		if err != nil || h.render == nil {
			return Session{}, ErrNoSession
		}
		j := h.render.job(c.Value)
		if j == nil {
			return Session{}, ErrNoSession
		}
		return Session{Review: j.note.Review, Who: Identity{Kind: "render"}, note: j.note, cookies: j.cookies}, nil
	}
	if h.Mode == Public {
		c, err := r.Cookie(sessionCookie)
		if err != nil || h.Sessions == nil {
			return Session{}, ErrNoSession
		}
		return h.Sessions.Session(c.Value)
	}
	who, err := h.tailnetWho(r)
	if err != nil {
		return Session{}, err
	}
	c, err := r.Cookie(reviewCookie)
	if err != nil || c.Value == "" {
		return Session{}, ErrNoSession
	}
	id, ok := h.checkReview(c.Value, who.Login, time.Now())
	if !ok {
		return Session{}, ErrNoSession
	}
	return Session{Review: id, Who: who}, nil
}

func (h *Host) denied(w http.ResponseWriter, r *http.Request, err error) {
	msg := err.Error()
	if errors.Is(err, ErrNoSession) {
		msg = "Open this page with the review link you were sent."
	}
	if strings.HasPrefix(r.URL.Path, Prefix) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": msg})
		return
	}
	page(w, r, http.StatusUnauthorized, "Can't open this review", msg, false)
}

// link is the public listener's reviewer link: GET shows a page with one button, and its POST
// to /claim claims the link for this browser. Link previews fetch the page but don't press it.
func (h *Host) link(w http.ResponseWriter, r *http.Request, rest string) {
	if !h.limiter.allow("link:"+clientIP(r), 20, time.Minute) {
		page(w, r, http.StatusTooManyRequests, "Slow down", "Too many tries. Wait a minute and open the link again.", false)
		return
	}
	token, claim := strings.CutSuffix(rest, "/claim")
	if h.Sessions == nil || token == "" || strings.Contains(token, "/") {
		page(w, r, http.StatusNotFound, "Can't open this review", ErrNoLink.Error(), false)
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	if claim {
		if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			http.Error(w, "use the button on the review page", http.StatusMethodNotAllowed)
			return
		}
		cookie, _, err := h.Sessions.Claim(token, r.UserAgent())
		if err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
			return
		}
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: cookie, Path: "/", HttpOnly: true, Secure: secure(r),
			SameSite: http.SameSiteLaxMode, MaxAge: 90 * 24 * 3600})
		writeJSON(w, http.StatusOK, map[string]string{"next": "/"})
		return
	}
	view, err := h.Sessions.Peek(token)
	if err == nil {
		// This browser already holds the link.
		if s, serr := h.session(r); serr == nil && s.Who.Link == view.ID {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if view.State == "used" {
			err = ErrLinkUsed
		}
	}
	if err != nil {
		page(w, r, http.StatusForbidden, "Can't open this review", err.Error()+". Ask whoever sent it for a new one.", false)
		return
	}
	title := ""
	if rv, rerr := h.Reviews.Review(view.Review); rerr == nil {
		title = rv.Title
	} else {
		page(w, r, http.StatusGone, "Can't open this review", rerr.Error(), false)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	claimPage.Execute(w, map[string]any{"Name": view.Name, "Title": title, "Devices": view.MaxDevices})
}

var claimPage = template.Must(template.New("claim").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>Review{{if .Title}}: {{.Title}}{{end}}</title>
<style>body{font:17px/1.45 system-ui,-apple-system,sans-serif;margin:0;display:grid;place-items:center;min-height:100vh;background:#f6f7f9;color:#111827}
main{max-width:420px;padding:28px;background:#fff;border-radius:16px;box-shadow:0 8px 30px #0001;margin:16px}
h1{font-size:22px;margin:0 0 8px}p{color:#4b5563}button{font:inherit;width:100%;padding:12px;border:0;border-radius:10px;background:#f43f5e;color:#fff;margin-top:12px}
.err{color:#b91c1c}</style></head><body><main>
<h1>Hi {{.Name}}</h1>
<p>You've been asked to review {{if .Title}}<b>{{.Title}}</b>{{else}}an app{{end}}. You'll use it like a normal website, and can pin comments on anything or draw on the page.</p>
<p>This link works on {{if eq .Devices 1}}one device{{else}}{{.Devices}} devices{{end}}: the one you open it on now.</p>
<button id="go">Open the review</button><p class="err" id="err"></p>
<script>
document.getElementById("go").onclick = async () => {
  const r = await fetch(location.pathname + "/claim", {method: "POST", headers: {"Content-Type": "application/json"}, body: "{}"});
  const out = await r.json().catch(() => ({}));
  if (r.ok) location.replace(out.next || "/"); else document.getElementById("err").textContent = (out.error || "Something went wrong") + ". Ask for a new link.";
};
</script></main></body></html>`))

var messagePage = template.Must(template.New("msg").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
{{if .Retry}}<meta http-equiv="refresh" content="4">{{end}}<title>{{.Title}}</title>
<style>body{font:17px/1.45 system-ui,-apple-system,sans-serif;margin:0;display:grid;place-items:center;min-height:100vh;background:#f6f7f9;color:#111827}
main{max-width:420px;padding:28px;background:#fff;border-radius:16px;box-shadow:0 8px 30px #0001;margin:16px}h1{font-size:22px;margin:0 0 8px}p{color:#4b5563}</style>
</head><body><main><h1>{{.Title}}</h1><p>{{.Text}}</p></main></body></html>`))

// page answers with a small HTML page for browsers and plain text otherwise.
func page(w http.ResponseWriter, r *http.Request, code int, title, text string, retry bool) {
	w.Header().Set("Cache-Control", "no-store")
	if !strings.Contains(r.Header.Get("Accept"), "text/html") {
		http.Error(w, title+": "+text, code)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	messagePage.Execute(w, map[string]any{"Title": title, "Text": text, "Retry": retry})
}

func (h *Host) feedback(w http.ResponseWriter, r *http.Request, sess Session) {
	switch r.Method {
	case http.MethodGet:
		notes, err := h.Reviews.Notes(sess.Review)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		// Reviewers see each other's notes, but only names: no logins, browsers or dismissed notes.
		out := []Feedback{}
		for _, n := range notes {
			if n.Status == StatusDismissed {
				continue
			}
			n.Reviewer = Identity{Kind: n.Reviewer.Kind, Name: n.Reviewer.Name}
			n.UA, n.Shot, n.ShotNote = "", "", ""
			out = append(out, n)
		}
		writeJSON(w, http.StatusOK, out)
	case http.MethodPost:
		// The overlay sends JSON from our own origin. Requiring the header stops a cross-site
		// form post (a simple request) from leaving notes.
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "send JSON"})
			return
		}
		key := sess.Review + "|" + sess.Who.Kind + "|" + sess.Who.Login + sess.Who.Link
		if !h.limiter.allow("note:"+key, 30, time.Minute) {
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many notes at once; wait a minute"})
			return
		}
		var f Feedback
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxFeedback)).Decode(&f); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad note: " + err.Error()})
			return
		}
		if err := f.clean(); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if notes, err := h.Reviews.Notes(sess.Review); err == nil && len(notes) >= MaxNotes {
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "this review has too many notes"})
			return
		}
		rv, err := h.Reviews.Review(sess.Review)
		if err != nil {
			h.denied(w, r, err)
			return
		}
		var hold *simHold
		if rv.IsSim() {
			hold = h.simNote(sess, rv, &f)
		} else {
			f.Frame = 0
		}
		f.Review, f.Reviewer, f.At, f.UA = sess.Review, sess.Who, time.Now().UTC(), cut(r.UserAgent(), 200)
		stored, err := h.Reviews.AddNote(sess.Review, f)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		if is, ok := h.Shots.(ImageShots); ok && rv.IsSim() {
			go func() {
				png, err := h.simShot(rv, hold, stored)
				is.NoteImage(stored, png, err)
			}()
		} else if h.Shots != nil && !rv.IsSim() {
			h.Shots.NoteAdded(stored, appCookies(r, sess.Review))
		}
		writeJSON(w, http.StatusCreated, map[string]any{"id": stored.ID, "status": stored.Status})
	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

// appHost is the host the app believes it's served at.
func appHost(st *proxyState) string {
	if st.review.AppPort > 0 {
		return "localhost:" + strconv.Itoa(st.review.AppPort)
	}
	return st.upstream.Host
}

func (h *Host) rewrite(pr *httputil.ProxyRequest) {
	st := pr.In.Context().Value(ctxKey{}).(*proxyState)
	pr.SetURL(st.upstream)
	pr.SetXForwarded()
	pr.Out.Host = appHost(st)
	// The overlay is injected into HTML, which needs it uncompressed.
	pr.Out.Header.Set("Accept-Encoding", "identity")
	for k := range pr.Out.Header {
		if strings.HasPrefix(strings.ToLower(k), "tailscale-") {
			pr.Out.Header.Del(k)
		}
	}
	// The app gets its own review's cookies, under their own names, and nothing else the browser
	// holds for this hostname: not the review host's, other reviews' or other services'.
	cookies := appCookies(pr.In, st.review.ID)
	pr.Out.Header.Del("Cookie")
	held := map[string]bool{}
	for _, c := range cookies {
		held[c.Name] = true
		pr.Out.AddCookie(c)
	}
	// A screenshot sees the app as its reviewer did: logged in, same cart.
	for _, c := range st.cookies {
		if !held[c.Name] {
			pr.Out.AddCookie(c)
		}
	}
	// Dev servers that check Origin (WebSocket HMR, CSRF) see their own when the request came
	// from the review host's own pages. Any other Origin passes unchanged, for the app to judge
	// (ServeHTTP has refused such requests that change things).
	if o := pr.Out.Header.Get("Origin"); o != "" && ownOrigin(o, pr.In.Host) {
		pr.Out.Header.Set("Origin", "http://"+appHost(st))
	}
	pr.Out.Header.Del("Referer")
}

// ownOrigin reports whether origin is the review host itself, as host (the request's Host)
// reached it: the same name and port.
func ownOrigin(origin, host string) bool {
	u, err := url.Parse(origin)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.Path == "" &&
		strings.EqualFold(u.Host, host)
}

// foreignPage reports whether a browser made r for a page on another origin, a page on
// another port of the same name included: its Sec-Fetch-Site says so, or, from browsers
// that don't send that, its Origin isn't the review host's own.
func foreignPage(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
	default:
		return true
	}
	o := r.Header.Get("Origin")
	return o != "" && !ownOrigin(o, r.Host)
}

func unsafeMethod(m string) bool {
	return m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions
}

func websocketUpgrade(r *http.Request) bool {
	for _, v := range r.Header.Values("Upgrade") {
		for _, p := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(p), "websocket") {
				return true
			}
		}
	}
	return false
}

// localURL matches the app's absolute URLs to itself, which would leave the review host.
func localURL(port int) *regexp.Regexp {
	return regexp.MustCompile(`https?://(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1\]):` + strconv.Itoa(port) + `/?`)
}

func (h *Host) modify(resp *http.Response) error {
	st, _ := resp.Request.Context().Value(ctxKey{}).(*proxyState)
	if st == nil {
		return nil
	}
	filterResponseHeaders(resp.Header, st.review.ID)
	var local []*regexp.Regexp
	if st.review.AppPort > 0 {
		local = append(local, localURL(st.review.AppPort))
	}
	if p := st.upstream.Port(); p != "" {
		if n, _ := strconv.Atoi(p); n > 0 && n != st.review.AppPort {
			local = append(local, localURL(n))
		}
	}
	if loc := resp.Header.Get("Location"); loc != "" {
		for _, re := range local {
			loc = re.ReplaceAllString(loc, "/")
		}
		resp.Header.Set("Location", loc)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "text/html") || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotModified {
		return nil
	}
	if enc := resp.Header.Get("Content-Encoding"); enc != "" && enc != "identity" {
		return nil // upstream ignored Accept-Encoding: identity; leave the page alone
	}
	const maxHTML = 16 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxHTML+1))
	resp.Body.Close()
	if err != nil {
		return err
	}
	if len(body) <= maxHTML {
		for _, re := range local {
			body = re.ReplaceAll(body, []byte("/"))
		}
		nonce := Secret()
		script := "overlay.js"
		if h.Mode == Render {
			script = "mark.js"
		}
		body = injectScript(body, script, nonce)
		body = injectHead(body, []byte(`<script src="`+Prefix+`cookie.js" nonce="`+nonce+`" data-review-host></script>`))
		if policies := resp.Header.Values("Content-Security-Policy"); len(policies) > 0 {
			resp.Header.Del("Content-Security-Policy")
			for _, p := range policies {
				resp.Header.Add("Content-Security-Policy", PatchCSP(p, nonce))
			}
		}
		resp.Header.Del("ETag") // the bytes are no longer upstream's
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	return nil
}

var bodyClose = regexp.MustCompile(`(?i)</body\s*>`)

func injectScript(body []byte, script, nonce string) []byte {
	tag := []byte(`<script src="` + Prefix + script + `" nonce="` + nonce + `" defer data-review-host></script>`)
	all := bodyClose.FindAllIndex(body, -1)
	if len(all) == 0 {
		return append(body, tag...)
	}
	at := all[len(all)-1][0]
	out := make([]byte, 0, len(body)+len(tag))
	out = append(out, body[:at]...)
	out = append(out, tag...)
	return append(out, body[at:]...)
}

// PatchCSP lets the overlay run under a page's Content-Security-Policy, changing as little as
// it can: the overlay is a same-origin script that fetches same-origin JSON. script-src (or
// default-src, when it stands in for it) gets 'self', or the nonce when the policy uses
// 'strict-dynamic' (which ignores 'self'). connect-src gets 'self'. Adding a nonce where a policy
// relies on 'unsafe-inline' would turn that off, so it's only added alongside 'strict-dynamic'.
func PatchCSP(policy, nonce string) string {
	type directive struct {
		name   string
		values []string
	}
	var ds []directive
	index := map[string]int{}
	for _, part := range strings.Split(policy, ";") {
		f := strings.Fields(part)
		if len(f) == 0 {
			continue
		}
		name := strings.ToLower(f[0])
		if _, dup := index[name]; dup {
			continue // browsers ignore repeats
		}
		index[name] = len(ds)
		ds = append(ds, directive{name, f[1:]})
	}
	has := func(vs []string, v string) bool {
		for _, x := range vs {
			if strings.EqualFold(x, v) {
				return true
			}
		}
		return false
	}
	allowSelf := func(vs []string, script bool) []string {
		if has(vs, "*") {
			return vs
		}
		if script && has(vs, "'strict-dynamic'") {
			return append(vs, "'nonce-"+nonce+"'")
		}
		if has(vs, "'none'") {
			out := []string{}
			for _, v := range vs {
				if !strings.EqualFold(v, "'none'") {
					out = append(out, v)
				}
			}
			vs = out
		}
		if !has(vs, "'self'") {
			vs = append(vs, "'self'")
		}
		return vs
	}
	fallback, hasDefault := index["default-src"]
	for _, name := range []string{"script-src", "script-src-elem", "connect-src"} {
		script := name != "connect-src"
		if i, ok := index[name]; ok {
			ds[i].values = allowSelf(ds[i].values, script)
		} else if hasDefault && name != "script-src-elem" {
			vs := append([]string{}, ds[fallback].values...)
			index[name] = len(ds)
			ds = append(ds, directive{name, allowSelf(vs, script)})
		}
	}
	parts := make([]string, len(ds))
	for i, d := range ds {
		parts[i] = strings.TrimSpace(d.name + " " + strings.Join(d.values, " "))
	}
	return strings.Join(parts, "; ")
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func cmpOrStr(a, b string) string { return firstNonEmpty(a, b) }

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// clientIP is the visitor's address. Behind Tailscale the connection is from loopback and
// X-Forwarded-For holds the visitor.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first, _, _ := strings.Cut(xff, ",")
			return strings.TrimSpace(first)
		}
	}
	return host
}

// limiter counts events per key in fixed windows.
type limiter struct {
	mu   sync.Mutex
	hits map[string]*window
}

type window struct {
	start time.Time
	n     int
}

func newLimiter() *limiter { return &limiter{hits: map[string]*window{}} }

func (l *limiter) allow(key string, n int, per time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.hits) > 10000 {
		l.hits = map[string]*window{}
	}
	w := l.hits[key]
	if w == nil || now.Sub(w.start) >= per {
		w = &window{start: now}
		l.hits[key] = w
	}
	w.n++
	return w.n <= n
}
