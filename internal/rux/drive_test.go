package rux

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/drivetest"
)

// driveServer is an authority with only the drive routes, and its lead thread.
func driveServer(t *testing.T) (*server, *httptest.Server, *thread) {
	t.Helper()
	s := &server{threads: map[string]*thread{}, name: "test"}
	mux := http.NewServeMux()
	s.routesDrive(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	lead := &thread{meta: threadMeta{ID: "lead1", Title: "lead", Kind: "lead"}}
	s.threads[lead.meta.ID] = lead
	return s, srv, lead
}

// fakeScreen connects a fake screen and says what it shows.
func fakeScreen(t *testing.T, srv *httptest.Server, id, device, workspace string, visible bool, h drivetest.Handler) *drivetest.Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := drivetest.Connect(ctx, srv.URL, id, device, h)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	if err := c.State(workspace, "/", workspace+" title", visible); err != nil {
		t.Fatal(err)
	}
	return c
}

func strp(s string) *string { return &s }
func boolp(b bool) *bool    { return &b }

// inbox is a screen: two buttons and a search field, every command answered with it.
func inbox(c **drivetest.Client) drivetest.Handler {
	return drivetest.Static(func() *drivetest.Screen {
		sc := (*c).Screen("Messages", "/t/97",
			drivetest.Element{Ref: "e1", Role: "textbox", Name: "Search", Value: strp("rux")},
			drivetest.Element{Ref: "e2", Role: "button", Name: "Archive", Disabled: true, Panel: "Threads"},
			drivetest.Element{Ref: "e3", Role: "switch", Name: "Mute", Checked: boolp(false)})
		sc.Focused = "e1"
		sc.Title = "Inbox"
		sc.Text = "# Messages\nhello from the thread"
		return sc
	})
}

func driveCall(t *testing.T, s *server, th *thread, name string, args map[string]any) (string, error) {
	t.Helper()
	raw, _ := json.Marshal(args)
	out, err := s.callManagerToolCtx(context.Background(), th, name, raw)
	if err != nil {
		return "", err
	}
	return out[0].(map[string]any)["text"].(string), nil
}

func TestDriveLookAndAct(t *testing.T) {
	s, srv, lead := driveServer(t)
	var c *drivetest.Client
	c = fakeScreen(t, srv, "web-1", "desktop", "Messages", true, inbox(&c))

	got, err := driveCall(t, s, lead, "screen_look", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := `screen: web desktop · workspace Messages · route /t/97 · title "Inbox" · client web-1
focused: e1
e1 textbox "Search" = "rux"
e2 button "Archive" [disabled] in Threads
e3 switch "Mute" [unchecked]

text:
# Messages
hello from the thread`
	if got != want {
		t.Errorf("screen_look:\n%s\nwant:\n%s", got, want)
	}
	cmd, _ := c.Next(time.Second)
	if cmd.Action != "look" || cmd.Agent != (drivetest.Agent{ID: "lead1", Name: "lead", Kind: "lead"}) || cmd.TimeoutMs != 10000 || cmd.Args == nil || !strings.HasPrefix(cmd.ID, "d-") {
		t.Errorf("look command: %+v", cmd)
	}

	got, err = driveCall(t, s, lead, "screen_act", map[string]any{"action": "type", "ref": "e1", "text": "hi", "submit": true, "clear": false})
	if err != nil || !strings.HasPrefix(got, "done\n\nscreen: web desktop") {
		t.Errorf("screen_act: %q %v", got, err)
	}
	cmd, _ = c.Next(time.Second)
	if cmd.Action != "type" || cmd.Args["ref"] != "e1" || cmd.Args["text"] != "hi" || cmd.Args["submit"] != true || cmd.Args["clear"] != nil || cmd.TimeoutMs != 30120 {
		t.Errorf("type command: %+v", cmd)
	}
	if _, err := driveCall(t, s, lead, "screen_act", map[string]any{"action": "scroll", "dy": 400}); err != nil {
		t.Fatal(err)
	}
	if cmd, _ = c.Next(time.Second); cmd.Args["dy"] != float64(400) {
		t.Errorf("scroll command: %+v", cmd)
	}
	if _, err := driveCall(t, s, lead, "screen_act", map[string]any{"action": "navigate", "workspace": "Review"}); err != nil {
		t.Fatal(err)
	}
	if cmd, _ = c.Next(time.Second); cmd.Action != "navigate" || cmd.Args["workspace"] != "Review" || cmd.Args["route"] != nil {
		t.Errorf("navigate command: %+v", cmd)
	}

	for _, bad := range []map[string]any{{"action": "click"}, {"action": "type"}, {"action": "press"}, {"action": "scroll"},
		{"action": "select", "ref": "e3"}, {"action": "navigate"}, {"action": "fly"}} {
		if _, err := driveCall(t, s, lead, "screen_act", bad); err == nil {
			t.Errorf("%v: no error", bad)
		}
	}

	ls, _ := driveCall(t, s, lead, "screens", nil)
	if !strings.Contains(ls, "- web-1 · web desktop · workspace Messages · route / · visible") || !strings.Contains(ls, "in use by lead") {
		t.Errorf("screens: %s", ls)
	}

	if got, err := driveCall(t, s, lead, "screen_act", map[string]any{"action": "release"}); got != "released" || err != nil {
		t.Errorf("release: %q %v", got, err)
	}
	if cmd, _ = c.Next(time.Second); cmd.Action != "release" || cmd.TimeoutMs != 5000 {
		t.Errorf("release command: %+v", cmd)
	}
	if l := s.drive.list(); len(l) != 1 || len(l[0].Driving) != 0 {
		t.Errorf("after release: %+v", l)
	}
	if got, _ := driveCall(t, s, lead, "screen_act", map[string]any{"action": "release"}); !strings.Contains(got, "weren't using") {
		t.Errorf("second release: %q", got)
	}
}

func TestDriveListEndpoint(t *testing.T) {
	_, srv, _ := driveServer(t)
	var c *drivetest.Client
	c = fakeScreen(t, srv, "tui-1", "terminal", "Home", true, inbox(&c))
	resp, err := http.Get(srv.URL + "/api/next/drive")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got []map[string]any
	json.NewDecoder(resp.Body).Decode(&got)
	if len(got) != 1 || got[0]["client"] != "tui-1" || got[0]["device"] != "terminal" || got[0]["workspace"] != "Home" ||
		got[0]["route"] != "/" || got[0]["visible"] != true || got[0]["title"] != "Home title" || got[0]["lastSeen"] == nil {
		t.Errorf("GET /api/next/drive: %v", got)
	}
	if d, ok := got[0]["driving"].([]any); !ok || len(d) != 0 {
		t.Errorf("driving should be an empty list: %v", got[0]["driving"])
	}
}

func TestDriveNoScreen(t *testing.T) {
	s, srv, lead := driveServer(t)
	if _, err := driveCall(t, s, lead, "screen_look", nil); err == nil || err.Error() != driveNoScreen {
		t.Errorf("no screen: %v", err)
	}
	if got, _ := driveCall(t, s, lead, "screens", nil); got != driveNoScreen {
		t.Errorf("screens with none: %q", got)
	}
	// A state from a screen whose stream isn't open doesn't make a screen.
	resp, _ := http.Post(srv.URL+"/api/next/drive/state", "application/json", strings.NewReader(`{"client":"x","workspace":"W","visible":true}`))
	resp.Body.Close()
	if _, err := driveCall(t, s, lead, "screen_look", nil); err == nil || err.Error() != driveNoScreen {
		t.Errorf("state without a stream: %v", err)
	}
	resp, _ = http.Get(srv.URL + "/api/next/drive/stream")
	if resp.StatusCode != 400 {
		t.Errorf("stream without a client: %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestDriveScreenSelection(t *testing.T) {
	s, srv, lead := driveServer(t)
	helper := &thread{meta: threadMeta{ID: "w1", Title: "fix the login bug", Parent: "lead1", Worker: true}}
	s.threads["w1"] = helper
	var web, tui, phone *drivetest.Client
	web = fakeScreen(t, srv, "web-1", "desktop", "Web", true, inbox(&web))
	tui = fakeScreen(t, srv, "tui-1", "terminal", "Term", true, inbox(&tui))
	phone = fakeScreen(t, srv, "phone-1", "phone", "Phone", false, inbox(&phone)) // hidden, though newest

	which := func(th *thread, screen string) string {
		t.Helper()
		args := map[string]any{}
		if screen != "" {
			args["screen"] = screen
		}
		if _, err := driveCall(t, s, th, "screen_look", args); err != nil {
			t.Fatalf("look %q: %v", screen, err)
		}
		for _, c := range []*drivetest.Client{web, tui, phone} {
			select {
			case <-c.Commands:
				return c.ID
			default:
			}
		}
		return ""
	}
	if got := which(lead, ""); got != "tui-1" {
		t.Errorf("default: %s, want the visible screen that changed last", got)
	}
	web.State("Web", "/t/1", "Web title", true) // the person moved to the web app
	if got := which(helper, ""); got != "web-1" {
		t.Errorf("after the web app changed: %s", got)
	}
	if got := which(lead, ""); got != "tui-1" {
		t.Errorf("an agent keeps the screen it used last: %s", got)
	}
	if got := which(lead, "phone"); got != "phone-1" {
		t.Errorf("by device: %s", got)
	}
	if got := which(lead, ""); got != "phone-1" {
		t.Errorf("then that one is its last: %s", got)
	}
	if got := which(helper, "tui-1"); got != "tui-1" {
		t.Errorf("by client id: %s", got)
	}
	if got := which(helper, "web"); got != "web-1" {
		t.Errorf("web: %s", got)
	}
	if _, err := driveCall(t, s, lead, "screen_look", map[string]any{"screen": "tv"}); err == nil || !strings.Contains(err.Error(), `no open screen "tv"`) {
		t.Errorf("unknown screen: %v", err)
	}
	phone.Close() // its last screen closed: back to the default
	waitFor(t, "phone gone", func() bool { return len(s.drive.list()) == 2 })
	if got := which(lead, ""); got != "web-1" {
		t.Errorf("after its screen closed: %s", got)
	}

	// A tie goes to the web app.
	now := time.Now()
	a := &driveClient{id: "b", device: "terminal", visible: true, changed: now}
	b := &driveClient{id: "a2", device: "desktop", visible: true, changed: now}
	if !driveBefore(b, a) || driveBefore(a, b) {
		t.Errorf("a tie should go to the web app")
	}
}

func TestDriveFIFOAcrossAgents(t *testing.T) {
	s, srv, lead := driveServer(t)
	helper := &thread{meta: threadMeta{ID: "w1", Title: "impl", Parent: "lead1", Worker: true}}
	s.threads["w1"] = helper
	gate := make(chan struct{})
	var mu sync.Mutex
	busy, overlap := 0, false
	var c *drivetest.Client
	c = fakeScreen(t, srv, "web-1", "desktop", "W", true, func(ctx context.Context, cmd drivetest.Command) *drivetest.Result {
		mu.Lock()
		busy++
		overlap = overlap || busy > 1
		mu.Unlock()
		<-gate
		mu.Lock()
		busy--
		mu.Unlock()
		return &drivetest.Result{OK: true, Screen: c.Screen("W", "/")}
	})
	var wg sync.WaitGroup
	run := func(th *thread, ref string) {
		defer wg.Done()
		if _, err := driveCall(t, s, th, "screen_act", map[string]any{"action": "click", "ref": ref}); err != nil {
			t.Error(err)
		}
	}
	wg.Add(3)
	go run(lead, "e1")
	first, _ := c.Next(time.Second)
	go run(helper, "e2")
	waitFor(t, "queued", func() bool {
		s.drive.mu.Lock()
		defer s.drive.mu.Unlock()
		return len(s.drive.clients["web-1"].queue) == 1
	})
	go run(lead, "e3")
	waitFor(t, "queued", func() bool {
		s.drive.mu.Lock()
		defer s.drive.mu.Unlock()
		return len(s.drive.clients["web-1"].queue) == 2
	})
	if _, early := c.Next(50 * time.Millisecond); early {
		t.Fatal("a second command was sent while the first was in flight")
	}
	var order []string
	order = append(order, first.Agent.Name+":"+first.Args["ref"].(string))
	for i := 0; i < 2; i++ {
		gate <- struct{}{}
		cmd, ok := c.Next(time.Second)
		if !ok {
			t.Fatal("no next command")
		}
		order = append(order, cmd.Agent.Name+":"+cmd.Args["ref"].(string))
	}
	gate <- struct{}{}
	wg.Wait()
	if strings.Join(order, " ") != "lead:e1 impl:e2 lead:e3" || overlap {
		t.Errorf("order %v, overlap %v", order, overlap)
	}
	if l := s.drive.list(); strings.Join(l[0].Driving, ",") != "impl,lead" {
		t.Errorf("driving: %v", l[0].Driving)
	}
}

func TestDriveTimeoutCancels(t *testing.T) {
	s, srv, lead := driveServer(t)
	s.drive.timeout = func(string, map[string]any) time.Duration { return 150 * time.Millisecond }
	var slow atomic.Bool
	slow.Store(true)
	var c *drivetest.Client
	c = fakeScreen(t, srv, "web-1", "desktop", "W", true, func(ctx context.Context, cmd drivetest.Command) *drivetest.Result {
		if slow.Load() {
			<-ctx.Done() // stuck until the authority cancels
			return nil
		}
		return &drivetest.Result{OK: true, Screen: c.Screen("W", "/")}
	})
	_, err := driveCall(t, s, lead, "screen_act", map[string]any{"action": "press", "key": "Enter"})
	if err == nil || !strings.Contains(err.Error(), "didn't finish press within 150ms") {
		t.Fatalf("timeout: %v", err)
	}
	cmd, _ := c.Next(time.Second)
	select {
	case id := <-c.Cancels:
		if id != cmd.ID {
			t.Errorf("cancelled %s, sent %s", id, cmd.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("no cancel event")
	}
	// A late answer is refused, and the screen is free for the next command.
	if code, _ := c.Post(&drivetest.Result{ID: cmd.ID, OK: true}); code != 404 {
		t.Errorf("late result: %d", code)
	}
	slow.Store(false)
	if _, err := driveCall(t, s, lead, "screen_look", nil); err != nil {
		t.Errorf("after a timeout: %v", err)
	}
}

func TestDriveStop(t *testing.T) {
	s, srv, lead := driveServer(t)
	saved := driveStopFor
	driveStopFor = 300 * time.Millisecond
	t.Cleanup(func() { driveStopFor = saved })
	var c *drivetest.Client
	c = fakeScreen(t, srv, "web-1", "desktop", "W", true, func(ctx context.Context, cmd drivetest.Command) *drivetest.Result {
		if cmd.Action == "hover" {
			<-ctx.Done()
			return nil
		}
		return &drivetest.Result{OK: true, Screen: c.Screen("W", "/")}
	})
	errs := make(chan error, 2)
	go func() {
		_, err := driveCall(t, s, lead, "screen_act", map[string]any{"action": "hover", "ref": "e1"})
		errs <- err
	}()
	c.Next(time.Second)
	go func() { _, err := driveCall(t, s, lead, "screen_look", nil); errs <- err }()
	waitFor(t, "queued", func() bool {
		s.drive.mu.Lock()
		defer s.drive.mu.Unlock()
		return len(s.drive.clients["web-1"].queue) == 1
	})
	if err := c.Stop(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := <-errs; err == nil || err.Error() != driveTookBack {
			t.Errorf("in flight or queued after stop: %v", err)
		}
	}
	if _, err := driveCall(t, s, lead, "screen_look", nil); err == nil || err.Error() != driveTookBack {
		t.Errorf("new command after stop: %v", err)
	}
	if l := s.drive.list(); len(l[0].Driving) != 0 {
		t.Errorf("driving after stop: %v", l[0].Driving)
	}
	time.Sleep(driveStopFor)
	if _, err := driveCall(t, s, lead, "screen_look", nil); err != nil {
		t.Errorf("after the stop ran out: %v", err)
	}
}

func TestDriveScreenErrorsPassThrough(t *testing.T) {
	s, srv, lead := driveServer(t)
	fakeScreen(t, srv, "web-1", "desktop", "W", true, func(ctx context.Context, cmd drivetest.Command) *drivetest.Result {
		return &drivetest.Result{OK: false, Error: "stale ref " + cmd.Args["ref"].(string) + ": look again"}
	})
	if _, err := driveCall(t, s, lead, "screen_act", map[string]any{"action": "click", "ref": "e9"}); err == nil || err.Error() != "stale ref e9: look again" {
		t.Errorf("stale ref: %v", err)
	}
}

func TestDriveScreenCloses(t *testing.T) {
	s, srv, lead := driveServer(t)
	c := fakeScreen(t, srv, "web-1", "desktop", "W", true, func(ctx context.Context, cmd drivetest.Command) *drivetest.Result {
		<-ctx.Done()
		return nil
	})
	errs := make(chan error, 1)
	go func() { _, err := driveCall(t, s, lead, "screen_look", nil); errs <- err }()
	c.Next(time.Second)
	c.Close()
	select {
	case err := <-errs:
		if err == nil || err.Error() != driveClosed {
			t.Errorf("closed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the command outlived its screen")
	}
}

func TestDriveCallerGivesUp(t *testing.T) {
	s, srv, lead := driveServer(t)
	c := fakeScreen(t, srv, "web-1", "desktop", "W", true, func(ctx context.Context, cmd drivetest.Command) *drivetest.Result {
		<-ctx.Done()
		return nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	errs := make(chan error, 1)
	go func() {
		_, err := s.callManagerToolCtx(ctx, lead, "screen_look", nil)
		errs <- err
	}()
	cmd, _ := c.Next(time.Second)
	cancel()
	if err := <-errs; !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled call: %v", err)
	}
	select {
	case id := <-c.Cancels:
		if id != cmd.ID {
			t.Errorf("cancel %s for %s", id, cmd.ID)
		}
	case <-time.After(time.Second):
		t.Error("the screen wasn't told")
	}
}

func TestDrivePing(t *testing.T) {
	saved := drivePing
	drivePing = 30 * time.Millisecond
	t.Cleanup(func() { drivePing = saved })
	_, srv, _ := driveServer(t)
	c := fakeScreen(t, srv, "web-1", "desktop", "W", true, nil)
	select {
	case <-c.Pings:
	case <-time.After(2 * time.Second):
		t.Error("no ping")
	}
}

func TestDriveAgentIdentity(t *testing.T) {
	s, _, lead := driveServer(t)
	task := &thread{meta: threadMeta{ID: "task1", Title: "the task"}}
	agent := &thread{meta: threadMeta{ID: "a1", Title: "anything", Parent: "task1", Name: "impl-claude"}}
	worker := &thread{meta: threadMeta{ID: "w1", Title: "Tidy the inbox and archive everything older than a week", Parent: "lead1", Worker: true}}
	local := &thread{meta: threadMeta{ID: "local-ab", Title: "local lead", Kind: "lead"}}
	for _, th := range []*thread{task, agent, worker} {
		s.threads[th.meta.ID] = th
	}
	for th, want := range map[*thread]driveAgent{
		lead:   {ID: "lead1", Name: "lead", Kind: "lead"},
		local:  {ID: "local-ab", Name: "local lead", Kind: "lead"},
		agent:  {ID: "task1/impl-claude", Name: "impl-claude", Kind: "helper"},
		worker: {ID: "w1", Name: "Tidy the inbox and arch…", Kind: "helper"},
		task:   {ID: "task1", Name: "the task", Kind: "helper"},
	} {
		if got := s.driveAgentFor(th); got != want {
			t.Errorf("%s: %+v, want %+v", th.meta.ID, got, want)
		}
	}
	if n := len([]rune(s.driveAgentFor(worker).Name)); n > 24 {
		t.Errorf("name is %d runes", n)
	}
}

func TestDriveToolsListed(t *testing.T) {
	have := map[string]bool{}
	for _, tl := range managerTools {
		have[tl.Name] = true
	}
	for _, n := range []string{"screen_look", "screen_act", "screens"} {
		if !have[n] {
			t.Errorf("managerTools lacks %s", n)
		}
	}
}
