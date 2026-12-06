package rux

// Web Push notifications (docs/rux/notifications.md). The authority keeps a VAPID key and the
// devices that subscribed through its web app, watches its threads' events for the moments the
// user should hear about (an agent needs input, finished, or errored), and sends each device an
// RFC 8291 encrypted push through the device's push service.
//
// In a pack, the authority that owns a thread decides what's worth a notification (it has the
// thread's events) and hands the note to every other authority over the quorum link; each one
// sends it to the devices registered with it. A device registers once, with the authority whose
// web app it uses.

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/webpush"
)

const (
	pushDefaultSubject = "https://github.com/rex-agents/r-x"
	pushMaxDevices     = 50
	pushDebounce       = 2 * time.Second  // a thread's notes within this collapse into one
	pushViewingFresh   = 90 * time.Second // a "viewing" report lasts this long without a heartbeat
	pushOpenedKeep     = 30 * 24 * time.Hour
	pushBodyMax        = 180
	pushFailingDrop    = 7 * 24 * time.Hour // a device whose pushes have all failed this long is dropped
	pushGoneGrace      = time.Minute        // a "gone" this soon after subscribing may be the push service catching up
	pushGoneRetry      = 10 * time.Second   // when a fresh device's "gone" is retried
)

// pushDevice is a stored subscription.
type pushDevice struct {
	ID           string            `json:"id"`
	Endpoint     string            `json:"endpoint"`
	Keys         webpush.Keys      `json:"keys"`
	Label        string            `json:"label"`
	UserAgent    string            `json:"user_agent,omitempty"`
	Prefs        authapi.PushPrefs `json:"prefs"`
	Created      time.Time         `json:"created"`
	LastSent     time.Time         `json:"last_sent,omitzero"`
	LastError    string            `json:"last_error,omitempty"`
	FailingSince time.Time         `json:"failing_since,omitzero"` // the first of the failures since the last delivery
	Subscribed   time.Time         `json:"subscribed,omitzero"`    // the last POST /api/push/subscribe for this endpoint
	GoneOnce     bool              `json:"gone_once,omitempty"`    // the push service said "gone" once, inside the grace after subscribing
}

func (d *pushDevice) public() authapi.PushDevice {
	svc := ""
	if u, err := url.Parse(d.Endpoint); err == nil {
		svc = u.Hostname()
	}
	return authapi.PushDevice{ID: d.ID, Label: d.Label, UserAgent: d.UserAgent, Service: svc, Prefs: d.Prefs,
		Created: d.Created, LastSent: d.LastSent, LastError: d.LastError, FailingSince: d.FailingSince}
}

func pushDeviceID(endpoint string) string {
	h := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(h[:6])
}

type pushFile struct {
	Devices []*pushDevice        `json:"devices"`
	Opened  map[string]time.Time `json:"opened,omitempty"` // threads the user opened or messaged: their turns notify
}

type pushView struct {
	route   string
	project string // the project it shows: its page, one of its threads or agents, its manager
	lead    bool   // it shows the lead
	until   time.Time
}

type pushPending struct {
	note  authapi.PushNote
	timer *time.Timer
}

// pushHub is the authority's push state; s.pushes() makes it on first use.
type pushHub struct {
	dir     string
	mu      sync.Mutex
	key     *ecdsa.PrivateKey
	keyErr  error
	devices []*pushDevice
	opened  map[string]time.Time
	viewing map[string]pushView // a page (its tab, or its device) → what it shows; any fresh one holds back notes about it
	pending map[string]*pushPending
	lastErr map[string]string // thread → its latest rux_error text, for the "failed" note
	client  *http.Client
	delay   time.Duration
	retry   time.Duration          // pushGoneRetry; tests shorten it
	sent    func(authapi.PushNote) // tests: called after a note is delivered locally
	// sending counts notes held for the debounce or a retry, and pushSend calls in flight: all
	// that can still write devices.json (tests wait for it before cleanup).
	sending sync.WaitGroup
}

func (s *server) pushes() *pushHub {
	s.pushOnce.Do(func() {
		h := &pushHub{dir: filepath.Join(s.dataDir, "push"), opened: map[string]time.Time{}, viewing: map[string]pushView{},
			pending: map[string]*pushPending{}, lastErr: map[string]string{}, delay: pushDebounce, retry: pushGoneRetry,
			client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}} // a push service answers itself
		h.key, h.keyErr = loadOrCreateVAPID(h.dir)
		if h.keyErr != nil {
			log.Printf("push: %v", h.keyErr)
		}
		if b, err := os.ReadFile(filepath.Join(h.dir, "devices.json")); err == nil {
			var f pushFile
			if json.Unmarshal(b, &f) == nil {
				h.devices = f.Devices
				for id, t := range f.Opened {
					if time.Since(t) < pushOpenedKeep {
						h.opened[id] = t
					}
				}
			}
		}
		s.push = h
	})
	return s.push
}

// vapidFile is ~/.rux/push/vapid.json (0600): the authority's VAPID key pair, made once.
type vapidFile struct {
	Private string    `json:"private"` // base64url P-256 scalar
	Public  string    `json:"public"`  // base64url uncompressed point
	Created time.Time `json:"created"`
}

func loadOrCreateVAPID(dir string) (*ecdsa.PrivateKey, error) {
	path := filepath.Join(dir, "vapid.json")
	if b, err := os.ReadFile(path); err == nil {
		var f vapidFile
		if err := json.Unmarshal(b, &f); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		k, err := webpush.DecodePrivate(f.Private)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		os.Chmod(path, 0o600)
		return k, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	k, err := webpush.GenerateKey()
	if err != nil {
		return nil, err
	}
	priv, err := webpush.EncodePrivate(k)
	if err != nil {
		return nil, err
	}
	b, _ := json.MarshalIndent(vapidFile{Private: priv, Public: webpush.PublicKey(k), Created: time.Now().UTC()}, "", "  ")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := writeFile0600(path, append(b, '\n')); err != nil {
		return nil, err
	}
	return k, nil
}

// writeFile0600 writes a private file atomically.
func writeFile0600(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// saveLocked writes devices.json. Hold h.mu.
func (h *pushHub) saveLocked() {
	opened := map[string]time.Time{}
	for id, t := range h.opened {
		if time.Since(t) < pushOpenedKeep {
			opened[id] = t
		}
	}
	b, _ := json.MarshalIndent(pushFile{Devices: h.devices, Opened: opened}, "", "  ")
	if err := os.MkdirAll(h.dir, 0o700); err != nil {
		log.Printf("push: %v", err)
		return
	}
	if err := writeFile0600(filepath.Join(h.dir, "devices.json"), append(b, '\n')); err != nil {
		log.Printf("push: saving devices: %v", err)
	}
}

func (h *pushHub) find(id string) *pushDevice {
	for _, d := range h.devices {
		if d.ID == id {
			return d
		}
	}
	return nil
}

// markOpened records that the user opened or messaged a thread, so its finished turns notify.
func (h *pushHub) markOpened(thread string) {
	if thread == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if t, ok := h.opened[thread]; ok && time.Since(t) < time.Hour {
		return // fresh enough; don't rewrite the file on every heartbeat
	}
	h.opened[thread] = time.Now()
	h.saveLocked()
}

// ---- what notifies ----

// The /next app's addresses a notification opens (web/src/app/pwa.ts reads them): the lead's
// chat, or a thread's conversation (a manager's included; a thread's review queue is in its
// conversation). The service worker maps an older pack member's #/ routes onto these.
const (
	pushAppURL  = "/next/"
	pushLeadURL = pushAppURL + "?lead=1"
)

// pushThreadURL is the address that opens thread id's conversation.
func pushThreadURL(id string) string { return pushAppURL + "?thread=" + url.QueryEscape(id) }

// pushRoute is the address that shows a thread's conversation.
func pushRoute(m *threadMeta) string {
	switch publicKind(m) {
	case "lead", authapi.LeadPastKind:
		return pushLeadURL
	}
	return pushThreadURL(m.ID)
}

// pushDirectMeta says whether the user talks to this agent directly: the lead, a project's
// manager, or a thread nobody else started. A thread another started (a task's agent, a
// manager's or the lead's worker) reports to that thread, which tells the user.
func pushDirectMeta(m *threadMeta) bool {
	switch publicKind(m) {
	case "lead", "manager":
		return true
	case authapi.LeadPastKind:
		return false
	}
	return m.Parent == ""
}

// pushEvent is the part of an event the triggers read.
type pushEvent struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	IsError bool   `json:"is_error"`
	Result  string `json:"result"`
	Status  string `json:"status"`
	Ask     bool   `json:"ask"`
	Title   string `json:"title"`
	Text    string `json:"text"`
	Code    int    `json:"code"`
	Error   string `json:"error"`
	By      string `json:"by"`
	Level   int    `json:"level"`  // rux_budget
	Raised  bool   `json:"raised"` // rux_budget
}

// pushNoteFor is the note an event of thread m is worth, or nil. lastText is the agent's latest
// message, lastErr the thread's latest rux_error text. It covers every thread: whether a
// finished turn reaches a device is decided at delivery (pushWanted), where the device's
// authority adds the threads its user opened.
func pushNoteFor(m *threadMeta, ev json.RawMessage, lastText, lastErr string) *authapi.PushNote {
	if !pushCheap(ev) {
		return nil
	}
	var e pushEvent
	if json.Unmarshal(ev, &e) != nil {
		return nil
	}
	if publicKind(m) == authapi.LeadPastKind || m.Archived {
		return nil
	}
	n := &authapi.PushNote{Thread: m.ID, Project: m.Project, URL: pushRoute(m), Tag: "rux-" + m.ID, Direct: pushDirectMeta(m)}
	switch e.Type {
	case "rux_ui":
		if !e.Ask {
			return nil
		}
		n.Kind = authapi.PushInput
		if e.Title == "action" {
			n.Body = "an action is waiting for your approval"
		} else {
			n.Body = cmpOr(e.Title, cmpOr(lastText, "a question is waiting for you"))
		}
	case "result":
		final := cmpOr(strings.TrimSpace(e.Result), lastText)
		switch {
		case e.IsError || (e.Subtype != "" && e.Subtype != "success"):
			n.Kind, n.Body = authapi.PushError, cmpOr(final, "stopped with "+cmpOr(e.Subtype, "an error"))
			if !n.Direct {
				return nil // the parent is woken with it, and deals with it
			}
		case n.Direct && endsWithQuestion(final):
			n.Kind, n.Body = authapi.PushInput, final
		default:
			n.Kind, n.Body = authapi.PushFinished, cmpOr(final, "finished a turn")
		}
	case "rux_review_note":
		// A reviewer left a note: it waits in the review queue for the developer.
		n.Kind, n.Body = authapi.PushInput, "review note from "+cmpOr(e.Text, "a reviewer")
		n.Direct = true // the queue is in the thread's conversation, where its URL opens
	case "rux_budget":
		// A budget crossed 80% (news) or 100% (the agent is stopped until the user raises it).
		if e.Raised || e.Level < budgetWarn {
			return nil
		}
		n.Kind, n.Body, n.Direct = authapi.PushFinished, e.Text, true
		if e.Level >= 100 {
			n.Kind = authapi.PushInput
		}
	case "rux_decision":
		// The task's orchestrator asks the user to choose (request_decision).
		n.Kind, n.Body, n.Direct = authapi.PushInput, e.Text, true
	case "rux_status":
		if e.Status != "failed" && e.Status != "lost" {
			return nil
		}
		n.Kind = authapi.PushError
		n.Body = cmpOr(lastErr, map[string]string{"failed": "its guest failed", "lost": "its guest is gone"}[e.Status])
	case "rux_exit":
		if e.Code == 0 || !n.Direct {
			return nil
		}
		n.Kind, n.Body = authapi.PushError, fmt.Sprintf("the agent exited with code %d %s", e.Code, e.Error)
	default:
		return nil
	}
	n.Body = pushBody(n.Body)
	return n
}

// pushCheap skips the JSON decode for the many events that can't notify.
func pushCheap(ev []byte) bool {
	for _, t := range pushTypes {
		if bytes.Contains(ev, t) {
			return true
		}
	}
	return false
}

var pushTypes = [][]byte{[]byte(`"type":"rux_ui"`), []byte(`"type":"result"`), []byte(`"type":"rux_status"`), []byte(`"type":"rux_exit"`),
	[]byte(`"type":"rux_error"`), []byte(`"type":"rux_setup_failed"`), []byte(`"type":"rux_guest_lost"`),
	[]byte(`"type":"rux_review_note"`), []byte(`"type":"rux_decision"`), []byte(`"type":"rux_budget"`)}

var questionTail = regexp.MustCompile(`\?[\s*_)"'”’]*$`)

// endsWithQuestion: the agent ended its turn by asking the user something.
func endsWithQuestion(s string) bool { return questionTail.MatchString(strings.TrimSpace(s)) }

var secretRe = regexp.MustCompile(`(?i)\b(sk-ant-[a-z0-9_-]{8,}|sk-[a-z0-9_-]{16,}|gh[pousr]_[a-z0-9]{20,}|github_pat_[a-z0-9_]{20,}|xox[abprs]-[a-z0-9-]{10,}|AKIA[0-9A-Z]{16}|eyJ[a-z0-9_-]{10,}\.[a-z0-9_-]{10,}\.[a-z0-9_-]{10,})|(bearer|token|password|secret|api[_-]?key)(\s*[:=]\s*|\s+)\S{8,}|\b[a-f0-9]{32,}\b|\b[a-z0-9+/_-]{40,}={0,2}`)

// pushBody is a notification body: one paragraph, no markdown furniture, secrets masked,
// clipped. A push service sees only ciphertext, but a lock screen shows the text.
func pushBody(s string) string {
	s = regexp.MustCompile("(?s)```.*?(```|$)").ReplaceAllString(s, " ")
	s = secretRe.ReplaceAllString(s, "•••")
	s = strings.NewReplacer("**", "", "__", "", "`", "", "#", "").Replace(s)
	s = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`).ReplaceAllString(s, "$1") // links read as their text
	s = strings.Join(strings.Fields(s), " ")
	return clipText(s, pushBodyMax)
}

// pushTitle names the agent and what happened.
func pushTitle(kind, agent string) string {
	switch kind {
	case authapi.PushInput:
		return agent + " needs your input"
	case authapi.PushFinished:
		return agent + " finished"
	case authapi.PushError:
		return agent + " failed"
	}
	return agent
}

func pushPriority(kind string) int {
	return map[string]int{authapi.PushFinished: 1, authapi.PushError: 2, authapi.PushInput: 3}[kind]
}

// pushWanted says whether a device gets a note: the device's toggles and projects, a finished
// turn only for agents the user talks to (or opened), and not while the user is looking at what
// it's about on any of their devices (seen: pushSeen of a fresh, visible page).
func pushWanted(d *pushDevice, n authapi.PushNote, opened bool, seen bool) bool {
	switch n.Kind {
	case authapi.PushInput:
		if !d.Prefs.Input {
			return false
		}
	case authapi.PushFinished:
		if !d.Prefs.Finished || !(n.Direct || opened) {
			return false
		}
	case authapi.PushError:
		if !d.Prefs.Errors {
			return false
		}
	case authapi.PushTest:
		return true
	default:
		return false
	}
	if len(d.Prefs.Projects) > 0 && !pushLeadNote(n) && !slices.Contains(d.Prefs.Projects, n.Project) {
		return false
	}
	return !seen
}

// pushLeadNote: the note is the lead's (its turns, its questions). An older pack member's
// notes name the lead by its #/lead route.
func pushLeadNote(n authapi.PushNote) bool {
	return n.URL == pushLeadURL || n.URL == "#/lead" || strings.HasPrefix(n.URL, "#/lead/")
}

// pushSeen says whether a page showing v shows what note n is about: the lead's notes while it
// shows the lead; a project's (its threads, workers, manager, decisions, results) while it shows
// any route of that project; anything else while it shows the note's own route.
func pushSeen(v pushView, n authapi.PushNote) bool {
	if pushLeadNote(n) {
		return v.lead || v.route == n.URL
	}
	if n.Project != "" && v.project == n.Project {
		return true
	}
	return v.route != "" && v.route == n.URL
}

// pushSeenLocked says whether any page has a fresh report of showing what n is about. Every
// device is the authority's one user, so a laptop looking at a project quiets the phone too.
// Hold h.mu.
func (h *pushHub) pushSeenLocked(n authapi.PushNote, now time.Time) bool {
	for _, v := range h.viewing {
		if now.Before(v.until) && pushSeen(v, n) {
			return true
		}
	}
	return false
}

var (
	pushThreadRoute  = regexp.MustCompile(`^#/t/([^/]+)`)
	pushProjectRoute = regexp.MustCompile(`^#/p/([^/]+)`)
)

// pushViewOf is what a page showing route shows, from what the page said (project, lead) and
// what the route names. The /next app reports each conversation on screen by its notification
// address: /next/?thread=ID, or /next/?lead=1 for the lead's chat. The classic app's routes
// (#/lead, #/p/ID[/…], #/t/ID[/…]) still count while its tabs are open.
func (s *server) pushViewOf(route, project string, lead bool) pushView {
	v := pushView{route: route, project: project, lead: lead || route == "#/lead" || strings.HasPrefix(route, "#/lead/")}
	if m := pushProjectRoute.FindStringSubmatch(route); m != nil && v.project == "" {
		v.project, _ = url.PathUnescape(m[1])
	}
	id := ""
	if m := pushThreadRoute.FindStringSubmatch(route); m != nil {
		id, _ = url.PathUnescape(m[1])
	} else if strings.HasPrefix(route, pushAppURL+"?") {
		q, _ := url.ParseQuery(strings.TrimPrefix(route, pushAppURL+"?"))
		id, v.lead = q.Get("thread"), v.lead || q.Has("lead")
	}
	if id != "" {
		if t := s.get(id); t != nil {
			meta := t.view()
			switch {
			case meta.Kind == "lead":
				v.lead = true
			case v.project == "":
				v.project = meta.Project
			}
		}
	}
	if v.lead {
		v.project = "" // the lead's turns, not every project's
	}
	return v
}

// ---- watching threads ----

// pushObserve looks at a thread's new event; called from thread.onEvent with t.mu held.
func (s *server) pushObserve(t *thread, line []byte) {
	var se struct {
		Src string          `json:"src"`
		Ev  json.RawMessage `json:"ev"`
	}
	if !pushCheap(line) || json.Unmarshal(line, &se) != nil {
		return
	}
	if se.Src != "rux" && bytes.Contains(se.Ev, []byte(`"type":"rux_decision"`)) {
		return // only rux asks the user's decisions; a runner's forged one is nothing
	}
	h := s.pushes()
	var e pushEvent
	json.Unmarshal(se.Ev, &e)
	switch e.Type {
	case "rux_error", "rux_setup_failed", "rux_guest_lost":
		h.mu.Lock()
		h.lastErr[t.meta.ID] = e.Text
		h.mu.Unlock()
		return
	case "rux_status":
		if e.Status == "running" || e.Status == "starting" || e.Status == "provisioning" {
			h.mu.Lock()
			delete(h.lastErr, t.meta.ID)
			h.mu.Unlock()
		}
	}
	h.mu.Lock()
	lastErr := h.lastErr[t.meta.ID]
	h.mu.Unlock()
	m := t.meta
	n := pushNoteFor(&m, se.Ev, t.lastText, lastErr)
	if n == nil {
		return
	}
	n.Authority = s.authName()
	h.queue(*n, func(n authapi.PushNote) { s.pushFlush(n, m) })
}

// queue holds a thread's note for the debounce, merging a burst into its most important note
// (input over error over finished; a later note of the same weight replaces the earlier).
func (h *pushHub) queue(n authapi.PushNote, flush func(authapi.PushNote)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if p := h.pending[n.Thread]; p != nil {
		if pushPriority(n.Kind) >= pushPriority(p.note.Kind) {
			p.note = n
		}
		return
	}
	p := &pushPending{note: n}
	h.pending[n.Thread] = p
	h.sending.Add(1)
	p.timer = time.AfterFunc(h.delay, func() {
		defer h.sending.Done()
		h.mu.Lock()
		note := p.note
		delete(h.pending, n.Thread)
		h.mu.Unlock()
		flush(note)
	})
}

// pushFlush names the note, sends it to this authority's devices and hands it to the pack.
func (s *server) pushFlush(n authapi.PushNote, m threadMeta) {
	agent := cmpOr(m.Title, m.ID)
	switch publicKind(&m) {
	case "lead":
		agent = s.authName()
	case "manager":
		agent = cmpOr(s.projectName(m.Project), agent) + " manager"
	}
	n.ProjectName = s.projectName(m.Project)
	n.Title = pushTitle(n.Kind, agent)
	n.TS = time.Now().UnixMilli()
	s.pushDeliver(n)
	s.pushForward(n)
}

// pushForward hands a note about one of this authority's threads to every other authority in
// the pack, which send it to their own devices.
func (s *server) pushForward(n authapi.PushNote) {
	if s.node == nil || !s.node.InPack() {
		return
	}
	for _, name := range s.node.MemberNames() {
		if name == s.authName() {
			continue
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if err := s.quorumCall(ctx, name, "/quorum/push", n, nil); err != nil {
				log.Printf("push: handing a note to %s: %v", name, err)
			}
		}()
	}
}

// handleQuorumPush takes a note from another authority in the pack, for this one's devices.
func (s *server) handleQuorumPush(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.node.Authenticate(r); !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var n authapi.PushNote
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&n) != nil || n.Kind == "" || n.Kind == authapi.PushTest {
		httpErr(w, 400, "bad note")
		return
	}
	n.Body = pushBody(n.Body)
	go s.pushDeliver(n)
	writeJSONResp(w, 200, map[string]bool{"ok": true})
}

// pushDeliver sends a note to every device here that wants it.
func (s *server) pushDeliver(n authapi.PushNote) []authapi.PushResult {
	h := s.pushes()
	h.mu.Lock()
	var to []*pushDevice
	_, opened := h.opened[n.Thread]
	seen := h.pushSeenLocked(n, time.Now())
	for _, d := range h.devices {
		if pushWanted(d, n, opened, seen) {
			to = append(to, d)
		}
	}
	h.mu.Unlock()
	res := s.pushSend(n, to)
	if h.sent != nil {
		h.sent(n)
	}
	return res
}

// pushSend posts a note to devices, drops the ones whose subscription is gone, and records how
// it went.
func (s *server) pushSend(n authapi.PushNote, to []*pushDevice) []authapi.PushResult {
	h := s.pushes()
	if h.key == nil || len(to) == 0 {
		return nil
	}
	h.sending.Add(1)
	defer h.sending.Done()
	payload, _ := json.Marshal(n)
	o := webpush.Options{Key: h.key, Subject: s.pushContact(), Urgency: webpush.UrgencyNormal, TTL: 4 * time.Hour, Topic: n.Thread, Client: h.client}
	if n.Kind == authapi.PushInput || n.Kind == authapi.PushError {
		o.Urgency, o.TTL = webpush.UrgencyHigh, 24*time.Hour
	}
	res := make([]authapi.PushResult, len(to))
	var wg sync.WaitGroup
	for i, d := range to {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if !pushEndpointOK(d.Endpoint) { // saved before endpoints were limited to push services
				res[i] = authapi.PushResult{ID: d.ID, Label: d.Label, Error: "not a browser push service; subscribe again"}
				return
			}
			code, err := webpush.Send(ctx, webpush.Subscription{Endpoint: d.Endpoint, Keys: d.Keys}, payload, o)
			res[i] = authapi.PushResult{ID: d.ID, Label: d.Label, Status: code}
			if err != nil {
				res[i].Error, res[i].Gone = err.Error(), errors.Is(err, webpush.ErrGone)
			}
		})
	}
	wg.Wait()
	h.mu.Lock()
	var retry []string
	for i, r := range res {
		if r.Gone {
			if d := h.find(r.ID); d != nil && !d.GoneOnce && time.Since(d.Subscribed) < pushGoneGrace {
				// Just subscribed: the push service may not know the subscription yet (FCM has
				// answered 410 to a seconds-old one). Keep it, say so, and try once more soon;
				// a second "gone" drops it.
				d.GoneOnce, d.LastError = true, r.Error+" (just subscribed: trying again)"
				if d.FailingSince.IsZero() {
					d.FailingSince = time.Now().UTC()
				}
				res[i].Gone, res[i].Error = false, d.LastError
				log.Printf("push: %s (%s) subscribed %s ago and is gone already; retrying in %s", r.ID, r.Label, time.Since(d.Subscribed).Round(time.Second), h.retry)
				retry = append(retry, r.ID)
				continue
			}
			log.Printf("push: %s (%s) is gone from its push service; dropping it", r.ID, r.Label)
			h.devices = slices.DeleteFunc(h.devices, func(d *pushDevice) bool { return d.ID == r.ID })
			delete(h.viewing, r.ID)
			continue
		}
		d := h.find(r.ID)
		if d == nil {
			continue
		}
		d.LastError = r.Error
		if r.Error == "" {
			d.LastSent, d.FailingSince, d.GoneOnce = time.Now().UTC(), time.Time{}, false
			continue
		}
		log.Printf("push: to %s (%s): %s", r.ID, r.Label, r.Error)
		if d.FailingSince.IsZero() {
			d.FailingSince = time.Now().UTC()
		} else if time.Since(d.FailingSince) > pushFailingDrop {
			// A push service that never says the subscription is gone, but never takes a message
			// either: after a week, give up on the device.
			log.Printf("push: %s (%s) has failed since %s; dropping it", r.ID, r.Label, d.FailingSince.Format(time.RFC3339))
			h.devices = slices.DeleteFunc(h.devices, func(x *pushDevice) bool { return x.ID == r.ID })
			delete(h.viewing, r.ID)
			res[i].Gone = true
		}
	}
	h.saveLocked()
	h.mu.Unlock()
	for _, id := range retry {
		h.sending.Add(1)
		time.AfterFunc(h.retry, func() {
			defer h.sending.Done()
			h.mu.Lock()
			d := h.find(id)
			h.mu.Unlock()
			if d != nil {
				s.pushSend(n, []*pushDevice{d})
			}
		})
	}
	return res
}

// ---- HTTP ----

func (s *server) handlePushKey(w http.ResponseWriter, r *http.Request) {
	h := s.pushes()
	if h.key == nil {
		httpErr(w, 503, fmt.Sprintf("no VAPID key: %v", h.keyErr))
		return
	}
	writeJSONResp(w, 200, authapi.PushKey{PublicKey: webpush.PublicKey(h.key)})
}

// pushServiceHosts are the browsers' push services: FCM (Chrome, Android, most Chromium
// browsers), Mozilla's autopush (Firefox), Apple's web push (Safari) and WNS (Edge on Windows).
// A subscription's endpoint must be one of them, or a subdomain of the ones listed with a
// leading dot, so rux only ever posts notifications to a push service.
var pushServiceHosts = []string{
	"fcm.googleapis.com", "android.googleapis.com",
	"push.services.mozilla.com", ".push.services.mozilla.com",
	".push.apple.com",
	".notify.windows.com",
}

// pushLoopbackOK lets tests use a push service on loopback.
var pushLoopbackOK bool

// pushEndpointOK accepts an https endpoint on port 443 of a known push service.
func pushEndpointOK(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || u.User != nil || len(endpoint) > 2048 {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if pushLoopbackOK && (u.Scheme == "http" || u.Scheme == "https") {
		if ip := net.ParseIP(host); host == "localhost" || ip != nil && ip.IsLoopback() {
			return true
		}
	}
	if u.Scheme != "https" || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	for _, h := range pushServiceHosts {
		if host == h || strings.HasPrefix(h, ".") && strings.HasSuffix(host, h) && len(host) > len(h) {
			return true
		}
	}
	return false
}

func (s *server) handlePushSubscribe(w http.ResponseWriter, r *http.Request) {
	var req authapi.PushSubscribe
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req) != nil {
		httpErr(w, 400, "bad JSON")
		return
	}
	if !pushEndpointOK(req.Endpoint) {
		httpErr(w, 400, "endpoint must be an https URL of a browser push service")
		return
	}
	keys := webpush.Keys{P256dh: req.Keys.P256dh, Auth: req.Keys.Auth}
	if p, err := webpush.B64(keys.P256dh); err != nil || len(p) != 65 {
		httpErr(w, 400, "keys.p256dh must be a base64url P-256 point")
		return
	}
	if a, err := webpush.B64(keys.Auth); err != nil || len(a) != 16 {
		httpErr(w, 400, "keys.auth must be 16 bytes, base64url")
		return
	}
	ua := clipText(cmpOr(req.UserAgent, r.UserAgent()), 300)
	label := clipText(strings.TrimSpace(cmpOr(req.Label, pushLabel(ua))), 60)
	h := s.pushes()
	h.mu.Lock()
	defer h.mu.Unlock()
	id := pushDeviceID(req.Endpoint)
	d := h.find(id)
	if d == nil {
		if len(h.devices) >= pushMaxDevices {
			httpErr(w, 409, fmt.Sprintf("%d devices are registered already; revoke one first", pushMaxDevices))
			return
		}
		d = &pushDevice{ID: id, Endpoint: req.Endpoint, Prefs: authapi.DefaultPushPrefs(), Created: time.Now().UTC()}
		h.devices = append(h.devices, d)
	}
	d.Keys, d.Label, d.UserAgent, d.LastError = keys, label, ua, ""
	d.Subscribed, d.GoneOnce, d.FailingSince = time.Now().UTC(), false, time.Time{}
	if req.Prefs != nil {
		d.Prefs = *req.Prefs
	}
	h.saveLocked()
	writeJSONResp(w, 200, d.public())
}

// pushLabel names a device from its user agent: "iPhone · Safari", "Android · Chrome".
func pushLabel(ua string) string {
	osName := "device"
	for _, o := range [][2]string{{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"}, {"Mac OS X", "Mac"}, {"Macintosh", "Mac"}, {"Windows", "Windows"}, {"Linux", "Linux"}, {"CrOS", "ChromeOS"}} {
		if strings.Contains(ua, o[0]) {
			osName = o[1]
			break
		}
	}
	browser := ""
	for _, b := range [][2]string{{"Edg/", "Edge"}, {"Firefox/", "Firefox"}, {"CriOS", "Chrome"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"}} {
		if strings.Contains(ua, b[0]) {
			browser = b[1]
			break
		}
	}
	if browser == "" {
		return osName
	}
	return osName + " · " + browser
}

func (s *server) handlePushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	var req struct{ Endpoint string }
	json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
	if req.Endpoint == "" {
		req.Endpoint = r.URL.Query().Get("endpoint")
	}
	if !s.pushRevoke(pushDeviceID(req.Endpoint)) {
		httpErr(w, 404, "no such subscription")
		return
	}
	w.WriteHeader(204)
}

func (s *server) pushRevoke(id string) bool {
	h := s.pushes()
	h.mu.Lock()
	defer h.mu.Unlock()
	n := len(h.devices)
	h.devices = slices.DeleteFunc(h.devices, func(d *pushDevice) bool { return d.ID == id })
	delete(h.viewing, id)
	if len(h.devices) == n {
		return false
	}
	h.saveLocked()
	return true
}

func (s *server) handlePushDevices(w http.ResponseWriter, r *http.Request) {
	h := s.pushes()
	this := ""
	if e := r.URL.Query().Get("endpoint"); e != "" {
		this = pushDeviceID(e)
	}
	h.mu.Lock()
	out := []authapi.PushDevice{}
	for _, d := range h.devices {
		p := d.public()
		p.This = p.ID == this
		out = append(out, p)
	}
	h.mu.Unlock()
	writeJSONResp(w, 200, out)
}

func (s *server) handlePushDevicePatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Label *string
		Prefs *authapi.PushPrefs
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req) != nil {
		httpErr(w, 400, "bad JSON")
		return
	}
	h := s.pushes()
	h.mu.Lock()
	defer h.mu.Unlock()
	d := h.find(r.PathValue("id"))
	if d == nil {
		httpErr(w, 404, "no such device")
		return
	}
	if req.Label != nil {
		d.Label = clipText(strings.TrimSpace(*req.Label), 60)
	}
	if req.Prefs != nil {
		d.Prefs = *req.Prefs
	}
	h.saveLocked()
	writeJSONResp(w, 200, d.public())
}

func (s *server) handlePushDeviceDelete(w http.ResponseWriter, r *http.Request) {
	if !s.pushRevoke(r.PathValue("id")) {
		httpErr(w, 404, "no such device")
		return
	}
	w.WriteHeader(204)
}

// handlePushTest sends a test notification now, to one device (id or endpoint) or all of them.
func (s *server) handlePushTest(w http.ResponseWriter, r *http.Request) {
	var req struct{ ID, Endpoint string }
	json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
	if req.ID == "" && req.Endpoint != "" {
		req.ID = pushDeviceID(req.Endpoint)
	}
	h := s.pushes()
	h.mu.Lock()
	var to []*pushDevice
	for _, d := range h.devices {
		if req.ID == "" || d.ID == req.ID {
			to = append(to, d)
		}
	}
	h.mu.Unlock()
	if len(to) == 0 {
		httpErr(w, 404, "no registered device")
		return
	}
	n := authapi.PushNote{Kind: authapi.PushTest, Title: s.authName(), Body: "Notifications work on this device. Tap to open the app.",
		Tag: "rux-test", URL: pushLeadURL, Authority: s.authName(), TS: time.Now().UnixMilli()}
	writeJSONResp(w, 200, s.pushSend(n, to))
}

// pushViewsMax bounds the pages the authority remembers at once.
const pushViewsMax = 256

// handlePushViewing is the page telling the authority what it shows, so the user isn't told
// about what they're looking at (pushSeen). Opening a thread also makes its turns notify. A
// page names itself by its tab ("view") or its push subscription ("endpoint"); one that sends
// neither can't take its report back, so it isn't kept.
func (s *server) handlePushViewing(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Endpoint, Route, Thread, Project, View string
		Visible, Lead                          bool
	}
	if json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req) != nil {
		httpErr(w, 400, "bad JSON")
		return
	}
	h := s.pushes()
	if req.Visible && req.Thread != "" {
		h.markOpened(req.Thread)
	}
	key := ""
	if req.View != "" {
		key = "view:" + clipText(req.View, 64)
	} else if req.Endpoint != "" {
		key = pushDeviceID(req.Endpoint)
	}
	if key != "" {
		var v pushView
		if req.Visible && req.Route != "" {
			v = s.pushViewOf(req.Route, req.Project, req.Lead) // before h.mu: it reads the thread
		}
		now := time.Now()
		h.mu.Lock()
		for k, old := range h.viewing {
			if now.After(old.until) {
				delete(h.viewing, k)
			}
		}
		_, known := h.viewing[key]
		if req.Visible && req.Route != "" && (known || len(h.viewing) < pushViewsMax) {
			v.until = now.Add(pushViewingFresh)
			h.viewing[key] = v
		} else {
			delete(h.viewing, key)
		}
		h.mu.Unlock()
	}
	w.WriteHeader(204)
}
