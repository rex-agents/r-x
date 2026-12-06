package rux

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// Driving: agents use the person's open rux screens (docs/rux/screen-driving.md). Every rux
// screen (the web app, the terminal UI) holds an SSE stream open to its authority and says what
// it shows; an agent's screen_look and screen_act become commands sent down that stream, and the
// screen acts them out with a visible cursor and posts the result (what's on screen after it).
// The authority only brokers: it picks the screen, queues commands one at a time per screen, and
// gives up on a screen that doesn't answer. Refs, snapshots and the acting itself are the
// screen's.

const (
	driveNoScreen = "No rux screen is open. Ask the person to open rux (the web app or the terminal) — agents can only use a screen they have open."
	driveTookBack = "the person took the screen back"
	driveClosed   = "the screen closed before it answered"
)

// Tunables, changed by tests.
var (
	drivePing    = 15 * time.Second // the stream's keepalive comment
	driveStopFor = 60 * time.Second // how long a screen refuses agents after the person stops them
	driveIdle    = 2 * time.Minute  // an agent that hasn't acted this long no longer counts as driving
)

// driveTimeout is how long a screen has for a command before the authority cancels it: a look is
// quick; typing takes as long as the text (the screen types like a person, up to ~60ms a key).
func driveTimeout(action string, args map[string]any) time.Duration {
	switch action {
	case "look":
		return 10 * time.Second
	case "release":
		return 5 * time.Second
	case "type":
		text, _ := args["text"].(string)
		return 30*time.Second + time.Duration(len([]rune(text)))*60*time.Millisecond
	}
	return 30 * time.Second
}

// driveAgent is who a command comes from; the screen draws its cursor with the name and a colour
// from the id (the lead's is the lead's colour).
type driveAgent struct {
	ID   string `json:"id"`   // THREAD, or THREAD/NAME for a task's agent
	Name string `json:"name"` // the agent's name, else its thread's title
	Kind string `json:"kind"` // lead or helper
}

// driveCommand is what the screen is sent (event: drive).
type driveCommand struct {
	ID        string         `json:"id"`
	Agent     driveAgent     `json:"agent"`
	Action    string         `json:"action"`
	Args      map[string]any `json:"args"`
	TimeoutMs int64          `json:"timeoutMs"`
}

// driveScreen is what a screen shows, as the screen describes it.
type driveScreen struct {
	Client    string `json:"client"`
	Device    string `json:"device"`
	Workspace string `json:"workspace"`
	Route     string `json:"route"`
	Title     string `json:"title"`
	Size      struct {
		W int `json:"w"`
		H int `json:"h"`
	} `json:"size"`
	Focused   string         `json:"focused,omitempty"`
	Elements  []driveElement `json:"elements"`
	Text      string         `json:"text,omitempty"`
	Truncated bool           `json:"truncated,omitempty"`
}

type driveElement struct {
	Ref      string  `json:"ref"`
	Role     string  `json:"role"`
	Name     string  `json:"name"`
	Value    *string `json:"value,omitempty"`
	Checked  *bool   `json:"checked,omitempty"`
	Selected *bool   `json:"selected,omitempty"`
	Expanded *bool   `json:"expanded,omitempty"`
	Disabled bool    `json:"disabled,omitempty"`
	Panel    string  `json:"panel,omitempty"`
	Text     string  `json:"text,omitempty"`
}

// driveResult is the screen's answer (POST /api/next/drive/result).
type driveResult struct {
	ID     string       `json:"id"`
	OK     bool         `json:"ok"`
	Error  string       `json:"error,omitempty"`
	Screen *driveScreen `json:"screen,omitempty"`
}

// driveClientView is a screen in GET /api/next/drive.
type driveClientView struct {
	Client    string    `json:"client"`
	Device    string    `json:"device"`
	Workspace string    `json:"workspace"`
	Route     string    `json:"route"`
	Visible   bool      `json:"visible"`
	Title     string    `json:"title"`
	LastSeen  time.Time `json:"lastSeen"`
	Driving   []string  `json:"driving"`
}

type driveEvent struct {
	name string
	data any
}

type driveClient struct {
	id, device              string
	workspace, route, title string
	visible                 bool
	lastSeen                time.Time // the screen's last word: its stream opening, a state, a result
	changed                 time.Time // when it last opened or changed what it shows: "the screen the person is at"
	streams                 int       // open streams (a reconnecting page may briefly have two)
	out                     chan driveEvent
	queue                   []*drivePending // waiting, FIFO across agents
	inflight                *drivePending
	driving                 map[string]driveDriver // by agent id
}

type driveDriver struct {
	name string
	last time.Time
}

type drivePending struct {
	cmd   driveCommand
	c     *driveClient
	done  chan driveResult
	timer *time.Timer
}

// driveHub is the authority's broker; its zero value is ready.
type driveHub struct {
	mu      sync.Mutex
	clients map[string]*driveClient
	pending map[string]*drivePending
	stopped map[string]time.Time // client -> refusing agents until
	last    map[string]string    // agent id -> the client it last used
	// timeout stands in for driveTimeout in tests.
	timeout func(action string, args map[string]any) time.Duration
}

func (h *driveHub) initLocked() {
	if h.clients == nil {
		h.clients = map[string]*driveClient{}
		h.pending = map[string]*drivePending{}
		h.stopped = map[string]time.Time{}
		h.last = map[string]string{}
	}
}

func driveDevice(d string) string {
	switch d = strings.ToLower(strings.TrimSpace(d)); d {
	case "phone", "tablet", "desktop", "tv", "terminal":
		return d
	}
	return "desktop"
}

// clientLocked returns the client's entry, making one (not connected) if it's new.
func (h *driveHub) clientLocked(id string) *driveClient {
	h.initLocked()
	c := h.clients[id]
	if c == nil {
		c = &driveClient{id: id, device: "desktop", out: make(chan driveEvent, 64), driving: map[string]driveDriver{}}
		h.clients[id] = c
	}
	return c
}

// connect registers a screen's stream.
func (h *driveHub) connect(id, device string) *driveClient {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.clientLocked(id)
	c.device = driveDevice(device)
	c.streams++
	c.lastSeen, c.changed = time.Now(), time.Now()
	return c
}

// disconnect ends a stream; when it was the screen's last, the screen is gone and what it was
// asked to do fails.
func (h *driveHub) disconnect(c *driveClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c.streams--
	if c.streams > 0 {
		return
	}
	h.failAllLocked(c, driveClosed)
	if h.clients[c.id] == c {
		delete(h.clients, c.id)
	}
}

// state records what a screen shows.
func (h *driveHub) state(id, workspace, route, title string, visible bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.clientLocked(id)
	now := time.Now()
	if c.workspace != workspace || c.route != route || c.title != title || (visible && !c.visible) {
		c.changed = now
	}
	c.workspace, c.route, c.title, c.visible, c.lastSeen = workspace, route, title, visible, now
}

// stop is the person taking the screen back.
func (h *driveHub) stop(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.initLocked()
	h.stopped[id] = time.Now().Add(driveStopFor)
	if c := h.clients[id]; c != nil {
		h.failAllLocked(c, driveTookBack)
		c.driving = map[string]driveDriver{}
	}
}

func (h *driveHub) failAllLocked(c *driveClient, why string) {
	q := c.queue
	c.queue = nil
	for _, p := range q {
		h.finishLocked(p, driveResult{ID: p.cmd.ID, Error: why})
	}
	if p := c.inflight; p != nil {
		h.sendLocked(c, driveEvent{"cancel", map[string]string{"id": p.cmd.ID}})
		h.finishLocked(p, driveResult{ID: p.cmd.ID, Error: why})
	}
}

// sendLocked queues an event for the screen's stream; a screen that has stopped reading (64
// events behind) misses it, and its command then times out.
func (h *driveHub) sendLocked(c *driveClient, ev driveEvent) bool {
	select {
	case c.out <- ev:
		return true
	default:
		return false
	}
}

// dispatchLocked sends the screen its next command when it isn't busy with one.
func (h *driveHub) dispatchLocked(c *driveClient) {
	for c.inflight == nil && len(c.queue) > 0 {
		p := c.queue[0]
		c.queue = c.queue[1:]
		if !h.sendLocked(c, driveEvent{"drive", p.cmd}) {
			h.finishLocked(p, driveResult{ID: p.cmd.ID, Error: "the screen isn't taking commands (it's too far behind)"})
			continue
		}
		c.inflight = p
		d := time.Duration(p.cmd.TimeoutMs) * time.Millisecond
		p.timer = time.AfterFunc(d, func() { h.expire(p, d) })
	}
}

// expire gives up on a command the screen didn't answer in time.
func (h *driveHub) expire(p *drivePending, d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pending[p.cmd.ID] != p {
		return
	}
	h.sendLocked(p.c, driveEvent{"cancel", map[string]string{"id": p.cmd.ID}})
	h.finishLocked(p, driveResult{ID: p.cmd.ID, Error: fmt.Sprintf("the screen didn't finish %s within %s; it was cancelled (look again to see where it got to)", p.cmd.Action, d.Round(time.Millisecond))})
}

// finishLocked ends a command, once: it answers the agent and frees the screen for the next.
func (h *driveHub) finishLocked(p *drivePending, res driveResult) {
	if h.pending[p.cmd.ID] != p {
		return
	}
	delete(h.pending, p.cmd.ID)
	if p.timer != nil {
		p.timer.Stop()
	}
	c := p.c
	if c.inflight == p {
		c.inflight = nil
	} else {
		for i, q := range c.queue {
			if q == p {
				c.queue = append(c.queue[:i:i], c.queue[i+1:]...)
				break
			}
		}
	}
	p.done <- res
	h.dispatchLocked(c)
}

// result is a screen's answer to a command.
func (h *driveHub) result(res driveResult) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.pending[res.ID]
	if p == nil || p.c.inflight != p {
		return false
	}
	p.c.lastSeen = time.Now()
	h.finishLocked(p, res)
	return true
}

// pickLocked chooses the screen for an agent's command: the one it names (a client id or a
// device), else the one the agent last used, else the screen the person is most likely at.
func (h *driveHub) pickLocked(agent driveAgent, screen string) (*driveClient, error) {
	h.initLocked()
	var open []*driveClient
	for _, c := range h.clients {
		if c.streams > 0 {
			open = append(open, c)
		}
	}
	if len(open) == 0 {
		return nil, errors.New(driveNoScreen)
	}
	sort.Slice(open, func(i, j int) bool { return driveBefore(open[i], open[j]) })
	if screen = strings.TrimSpace(screen); screen != "" {
		if c := h.clients[screen]; c != nil && c.streams > 0 {
			return c, nil
		}
		want := strings.ToLower(screen)
		for _, c := range open {
			if c.device == want || (want == "web" && c.device != "terminal") {
				return c, nil
			}
		}
		return nil, fmt.Errorf("there's no open screen %q (screens lists them: name one by its client id or device)", screen)
	}
	if c := h.clients[h.last[agent.ID]]; c != nil && c.streams > 0 {
		return c, nil
	}
	return open[0], nil
}

// driveBefore orders screens by how likely the person is at them: visible first, then the one
// that most recently opened or changed, then a web app over a terminal.
func driveBefore(a, b *driveClient) bool {
	if a.visible != b.visible {
		return a.visible
	}
	if !a.changed.Equal(b.changed) {
		return a.changed.After(b.changed)
	}
	if (a.device == "terminal") != (b.device == "terminal") {
		return b.device == "terminal"
	}
	return a.id < b.id
}

// do runs one command on a screen and waits for its answer.
func (h *driveHub) do(ctx context.Context, agent driveAgent, screen, action string, args map[string]any) (*driveScreen, error) {
	if args == nil {
		args = map[string]any{}
	}
	h.mu.Lock()
	c, err := h.pickLocked(agent, screen)
	if err != nil {
		h.mu.Unlock()
		return nil, err
	}
	p, err := h.enqueueLocked(c, agent, action, args)
	h.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return h.wait(ctx, p)
}

func (h *driveHub) enqueueLocked(c *driveClient, agent driveAgent, action string, args map[string]any) (*drivePending, error) {
	if until, ok := h.stopped[c.id]; ok {
		if time.Now().Before(until) {
			return nil, errors.New(driveTookBack)
		}
		delete(h.stopped, c.id)
	}
	tf := h.timeout
	if tf == nil {
		tf = driveTimeout
	}
	p := &drivePending{c: c, done: make(chan driveResult, 1), cmd: driveCommand{
		ID: "d-" + newToken(6), Agent: agent, Action: action, Args: args, TimeoutMs: tf(action, args).Milliseconds()}}
	h.pending[p.cmd.ID] = p
	if action == "release" {
		delete(c.driving, agent.ID)
		if h.last[agent.ID] == c.id {
			delete(h.last, agent.ID)
		}
	} else {
		h.last[agent.ID] = c.id
		c.driving[agent.ID] = driveDriver{name: agent.Name, last: time.Now()}
	}
	c.queue = append(c.queue, p)
	h.dispatchLocked(c)
	return p, nil
}

func (h *driveHub) wait(ctx context.Context, p *drivePending) (*driveScreen, error) {
	select {
	case res := <-p.done:
		if !res.OK {
			return nil, errors.New(cmpOr(res.Error, "the screen couldn't do it"))
		}
		return res.Screen, nil
	case <-ctx.Done():
		h.mu.Lock()
		if h.pending[p.cmd.ID] == p && p.c.inflight == p {
			h.sendLocked(p.c, driveEvent{"cancel", map[string]string{"id": p.cmd.ID}})
		}
		h.finishLocked(p, driveResult{ID: p.cmd.ID, Error: "cancelled"})
		h.mu.Unlock()
		return nil, ctx.Err()
	}
}

// release ends an agent's driving: on the screen it names, else every screen it's driving.
func (h *driveHub) release(ctx context.Context, agent driveAgent, screen string) (int, error) {
	h.mu.Lock()
	var cs []*driveClient
	if screen != "" {
		c, err := h.pickLocked(agent, screen)
		if err != nil {
			h.mu.Unlock()
			return 0, err
		}
		cs = append(cs, c)
	} else {
		for _, c := range h.clients {
			if _, ok := c.driving[agent.ID]; ok && c.streams > 0 {
				cs = append(cs, c)
			}
		}
	}
	var ps []*drivePending
	for _, c := range cs {
		if p, err := h.enqueueLocked(c, agent, "release", map[string]any{}); err == nil {
			ps = append(ps, p)
		}
	}
	h.mu.Unlock()
	for _, p := range ps {
		h.wait(ctx, p) // the cursor fading is the screen's business: its answer doesn't matter
	}
	return len(cs), nil
}

// list is the open screens, the one the person is most likely at first.
func (h *driveHub) list() []driveClientView {
	h.mu.Lock()
	defer h.mu.Unlock()
	var open []*driveClient
	for _, c := range h.clients {
		if c.streams > 0 {
			open = append(open, c)
		} else if time.Since(c.lastSeen) > driveIdle {
			delete(h.clients, c.id) // a state for a stream that never opened
		}
	}
	sort.Slice(open, func(i, j int) bool { return driveBefore(open[i], open[j]) })
	out := []driveClientView{}
	for _, c := range open {
		v := driveClientView{Client: c.id, Device: c.device, Workspace: c.workspace, Route: c.route, Visible: c.visible,
			Title: c.title, LastSeen: c.lastSeen, Driving: []string{}}
		var ds []driveDriver
		for id, d := range c.driving {
			if time.Since(d.last) > driveIdle {
				delete(c.driving, id)
				continue
			}
			ds = append(ds, d)
		}
		sort.Slice(ds, func(i, j int) bool { return ds[i].last.Before(ds[j].last) })
		for _, d := range ds {
			v.Driving = append(v.Driving, d.name)
		}
		out = append(out, v)
	}
	return out
}

// ---- HTTP: the screens' side ----

func (s *server) routesDrive(app *http.ServeMux) {
	app.HandleFunc("GET /api/next/drive", s.handleDriveList)
	app.HandleFunc("GET /api/next/drive/stream", s.handleDriveStream)
	app.HandleFunc("POST /api/next/drive/state", s.handleDriveState)
	app.HandleFunc("POST /api/next/drive/result", s.handleDriveResult)
	app.HandleFunc("POST /api/next/drive/stop", s.handleDriveStop)
}

func driveClientID(id string) (string, bool) {
	id = strings.TrimSpace(id)
	return id, id != "" && len(id) <= 128
}

// handleDriveStream is GET /api/next/drive/stream?client=CID&device=DEV: the screen's command feed.
func (s *server) handleDriveStream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		httpErr(w, 500, "streaming unsupported")
		return
	}
	id, ok := driveClientID(r.URL.Query().Get("client"))
	if !ok {
		httpErr(w, 400, "client is required")
		return
	}
	c := s.drive.connect(id, r.URL.Query().Get("device"))
	defer s.drive.disconnect(c)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	send := func(name string, data any) {
		b, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
		fl.Flush()
	}
	send("hello", map[string]string{"client": id})
	ping := time.NewTicker(drivePing)
	defer ping.Stop()
	for {
		select {
		case ev := <-c.out:
			send(ev.name, ev.data)
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

// handleDriveState is POST /api/next/drive/state: what a screen shows.
func (s *server) handleDriveState(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Client, Workspace, Route, Title string
		Visible                         bool
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		httpErr(w, 400, "bad state: "+err.Error())
		return
	}
	id, ok := driveClientID(req.Client)
	if !ok {
		httpErr(w, 400, "client is required")
		return
	}
	s.drive.state(id, req.Workspace, req.Route, clipText(req.Title, 200), req.Visible)
	writeJSONResp(w, 200, map[string]bool{"ok": true})
}

// handleDriveResult is POST /api/next/drive/result: a screen's answer to a command.
func (s *server) handleDriveResult(w http.ResponseWriter, r *http.Request) {
	var res driveResult
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&res); err != nil {
		httpErr(w, 400, "bad result: "+err.Error())
		return
	}
	if !s.drive.result(res) {
		httpErr(w, 404, "no command "+res.ID+" is waiting (it was cancelled or timed out)")
		return
	}
	writeJSONResp(w, 200, map[string]bool{"ok": true})
}

// handleDriveStop is POST /api/next/drive/stop {"client"}: the person takes the screen back.
func (s *server) handleDriveStop(w http.ResponseWriter, r *http.Request) {
	var req struct{ Client string }
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req)
	id, ok := driveClientID(req.Client)
	if !ok {
		httpErr(w, 400, "client is required")
		return
	}
	s.drive.stop(id)
	writeJSONResp(w, 200, map[string]bool{"ok": true})
}

// handleDriveList is GET /api/next/drive: the open screens.
func (s *server) handleDriveList(w http.ResponseWriter, r *http.Request) {
	writeJSONResp(w, 200, s.drive.list())
}

// ---- the agents' side: the screen_look, screen_act and screens tools ----

var driveToolDefs = []mcpTool{
	{"screen_look", "See what's on one of the person's open rux screens (the web app or the terminal UI): its workspace and route, every visible control as a ref (e12 button \"Archive\"), and the visible text. Use it before screen_act, and when the person asks you to look at what they have open. Refs last until that screen's next look or action.",
		obj(map[string]any{"screen": str("which screen: a client id or a device (desktop, phone, tablet, tv, terminal, web), as screens lists them. Default: the one you used last, else the one the person is at")})},
	{"screen_act", "Act on the person's open rux screen like a person would, with your own visible cursor: click, type, press a key, scroll, pick an option, or open a workspace or route. Returns what's on screen after it (as screen_look). One step at a time: act, read the result, then the next step. Release when you're done.",
		obj(map[string]any{
			"action":    str("click, double_click, right_click, hover (ref); type (text, optional ref, submit, clear); press (key); scroll (dy, optional ref); select (ref, value); navigate (workspace and/or route); release (you're done: your cursor goes away)"),
			"ref":       str("the element, as the last screen_look or screen_act showed it (e12)"),
			"text":      str("type: the text to type"),
			"submit":    map[string]any{"type": "boolean", "description": "type: press Enter after the text"},
			"clear":     map[string]any{"type": "boolean", "description": "type: clear the field first"},
			"key":       str("press: Enter, Escape, Tab, shift+Tab, ArrowDown, PageDown, mod+k (mod is ⌘ on a Mac, ctrl elsewhere), a single character…"),
			"dy":        map[string]any{"type": "integer", "description": "scroll: how far, positive is down (pixels on the web, lines in the terminal)"},
			"value":     str("select: the option's label or value"),
			"workspace": str("navigate: the workspace to open, by name"),
			"route":     str("navigate: the route to open in it, such as /t/THREAD_ID"),
			"screen":    str("which screen (a client id or a device), as for screen_look"),
		}, "action")},
	{"screens", "List the person's open rux screens: each one's client id, device, workspace, route, whether it's visible, and which agents are using it.",
		obj(map[string]any{})},
}

var driveTools = map[string]bool{"screen_look": true, "screen_act": true, "screens": true}

// The screen tools are every agent's: the lead's, managers', workers' and task agents', and local
// sessions' (they list managerTools).
func init() { managerTools = append(managerTools, driveToolDefs...) }

// driveAgentFor is the agent a thread drives as: a task's agent by its name, anything else by its
// thread's title.
func (s *server) driveAgentFor(t *thread) driveAgent {
	t.mu.Lock()
	m := t.meta
	t.mu.Unlock()
	a := driveAgent{ID: m.ID, Name: m.Title, Kind: "helper"}
	if m.Kind == "lead" {
		a.Kind = "lead"
	}
	if m.Name != "" && s.isAgent(&m) {
		a.ID, a.Name = m.Parent+"/"+m.Name, m.Name
	}
	a.Name = strings.Join(strings.Fields(a.Name), " ")
	if r := []rune(a.Name); len(r) > 24 {
		a.Name = strings.TrimSpace(string(r[:23])) + "…"
	}
	a.Name = cmpOr(a.Name, m.ID)
	return a
}

var driveActions = map[string]bool{"click": true, "double_click": true, "right_click": true, "hover": true, "type": true,
	"press": true, "scroll": true, "select": true, "navigate": true, "release": true, "look": true}

// driveArgs checks a screen_act call and makes the command's args from it.
func driveArgs(action string, raw map[string]json.RawMessage) (map[string]any, error) {
	get := func(k string) string {
		var v string
		json.Unmarshal(raw[k], &v)
		return v
	}
	args := map[string]any{}
	if ref := strings.TrimSpace(get("ref")); ref != "" {
		args["ref"] = ref
	}
	need := func(k string) error {
		if strings.TrimSpace(get(k)) == "" {
			return fmt.Errorf("%s needs %s", action, k)
		}
		args[k] = get(k)
		return nil
	}
	flag := func(k string) {
		var b bool
		if json.Unmarshal(raw[k], &b) == nil && b {
			args[k] = true
		}
	}
	switch action {
	case "click", "double_click", "right_click", "hover":
		if args["ref"] == nil {
			return nil, fmt.Errorf("%s needs ref (an element from screen_look, such as e12)", action)
		}
	case "type":
		if get("text") == "" {
			return nil, errors.New("type needs text")
		}
		args["text"] = get("text")
		flag("submit")
		flag("clear")
	case "press":
		if err := need("key"); err != nil {
			return nil, err
		}
	case "scroll":
		var dy float64
		if json.Unmarshal(raw["dy"], &dy) != nil || dy == 0 {
			return nil, errors.New("scroll needs dy (positive is down)")
		}
		args["dy"] = dy
	case "select":
		if args["ref"] == nil {
			return nil, errors.New("select needs ref")
		}
		if err := need("value"); err != nil {
			return nil, err
		}
	case "navigate":
		for _, k := range []string{"workspace", "route"} {
			if v := strings.TrimSpace(get(k)); v != "" {
				args[k] = v
			}
		}
		if len(args) == 0 {
			return nil, errors.New("navigate needs workspace or route")
		}
	case "look", "release":
		return map[string]any{}, nil
	default:
		return nil, fmt.Errorf("unknown action %q: use click, double_click, right_click, hover, type, press, scroll, select, navigate or release", action)
	}
	return args, nil
}

// callDriveTool runs screen_look, screen_act and screens for an agent's thread.
func (s *server) callDriveTool(ctx context.Context, t *thread, name string, raw json.RawMessage) ([]any, error) {
	var a map[string]json.RawMessage
	if len(raw) > 0 && json.Unmarshal(raw, &a) != nil {
		return nil, errors.New("bad arguments")
	}
	var screen, action string
	json.Unmarshal(a["screen"], &screen)
	json.Unmarshal(a["action"], &action)
	agent := s.driveAgentFor(t)
	switch name {
	case "screens":
		return textContent(driveScreensText(s.drive.list())), nil
	case "screen_look":
		action = "look"
	}
	action = strings.ToLower(strings.TrimSpace(action))
	if action == "release" {
		n, err := s.drive.release(ctx, agent, screen)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return textContent("released (you weren't using a screen)"), nil
		}
		return textContent("released"), nil
	}
	args, err := driveArgs(action, a)
	if err != nil {
		return nil, err
	}
	sc, err := s.drive.do(ctx, agent, screen, action, args)
	if err != nil {
		return nil, err
	}
	if name == "screen_look" {
		return textContent(driveScreenText(sc)), nil
	}
	return textContent("done\n\n" + driveScreenText(sc)), nil
}

// driveScreenText is a Screen for an agent to read: a header, one line per element, the text.
func driveScreenText(sc *driveScreen) string {
	if sc == nil {
		return "(the screen didn't say what it shows: look again)"
	}
	var b strings.Builder
	kind := "web " + sc.Device
	if sc.Device == "terminal" {
		kind = "terminal"
	}
	fmt.Fprintf(&b, "screen: %s · workspace %s · route %s", kind, cmpOr(sc.Workspace, "(none)"), cmpOr(sc.Route, "/"))
	if sc.Title != "" {
		fmt.Fprintf(&b, " · title %q", sc.Title)
	}
	if sc.Client != "" {
		fmt.Fprintf(&b, " · client %s", sc.Client)
	}
	b.WriteString("\n")
	if sc.Focused != "" {
		fmt.Fprintf(&b, "focused: %s\n", sc.Focused)
	}
	if len(sc.Elements) == 0 {
		b.WriteString("(no controls on screen)\n")
	}
	for _, e := range sc.Elements {
		b.WriteString(driveElementText(e))
		b.WriteString("\n")
	}
	if strings.TrimSpace(sc.Text) != "" {
		b.WriteString("\ntext:\n")
		b.WriteString(strings.TrimSpace(sc.Text))
		b.WriteString("\n")
	}
	if sc.Truncated {
		b.WriteString("(truncated: scroll or navigate to see more)\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// driveElementText is one element: e12 button "Archive" = "value" [checked, disabled] in Graph: text
func driveElementText(e driveElement) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s %q", e.Ref, cmpOr(e.Role, "element"), e.Name)
	if e.Value != nil {
		fmt.Fprintf(&b, " = %q", clipText(*e.Value, 200))
	}
	var flags []string
	tri := func(p *bool, yes, no string) {
		if p != nil {
			if *p {
				flags = append(flags, yes)
			} else if no != "" {
				flags = append(flags, no)
			}
		}
	}
	tri(e.Checked, "checked", "unchecked")
	tri(e.Selected, "selected", "")
	tri(e.Expanded, "expanded", "collapsed")
	if e.Disabled {
		flags = append(flags, "disabled")
	}
	if len(flags) > 0 {
		b.WriteString(" [" + strings.Join(flags, ", ") + "]")
	}
	if e.Panel != "" {
		fmt.Fprintf(&b, " in %s", e.Panel)
	}
	if t := strings.Join(strings.Fields(e.Text), " "); t != "" && t != e.Name {
		b.WriteString(": " + clipText(t, 120))
	}
	return b.String()
}

// driveScreensText is the screens tool's answer.
func driveScreensText(cs []driveClientView) string {
	if len(cs) == 0 {
		return driveNoScreen
	}
	var b strings.Builder
	for i, c := range cs {
		kind := "web " + c.Device
		if c.Device == "terminal" {
			kind = "terminal"
		}
		vis := "visible"
		if !c.Visible {
			vis = "hidden"
		}
		fmt.Fprintf(&b, "- %s · %s · workspace %s · route %s · %s · seen %s ago", c.Client, kind,
			cmpOr(c.Workspace, "(none)"), cmpOr(c.Route, "/"), vis, time.Since(c.LastSeen).Round(time.Second))
		if len(c.Driving) > 0 {
			b.WriteString(" · in use by " + strings.Join(c.Driving, ", "))
		}
		if i == 0 {
			b.WriteString(" · the default")
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
