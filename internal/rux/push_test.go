package rux

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/webpush"
)

// fakePushService is a push service with one subscription per device: it decrypts what it
// gets with the device's keys, as a browser would, and answers with status.
type fakePushService struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	status int
	keys   map[string]*ecdh.PrivateKey
	auth   map[string][]byte
	got    chan pushDelivery
}

type pushDelivery struct {
	device  string
	note    authapi.PushNote
	urgency string
	ttl     string
	sub     string // the VAPID JWT's contact
}

func newFakePushService(t *testing.T) *fakePushService {
	pushLoopbackOK = true
	f := &fakePushService{t: t, status: 201, keys: map[string]*ecdh.PrivateKey{}, auth: map[string][]byte{}, got: make(chan pushDelivery, 32)}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dev := strings.TrimPrefix(r.URL.Path, "/push/")
		f.mu.Lock()
		k, a, st := f.keys[dev], f.auth[dev], f.status
		f.mu.Unlock()
		if !strings.HasPrefix(r.Header.Get("Authorization"), "vapid t=") {
			http.Error(w, "no vapid", 401)
			return
		}
		body, _ := io.ReadAll(r.Body)
		pt, err := webpush.Decrypt(body, k, a)
		if err != nil {
			t.Errorf("push service can't decrypt for %s: %v", dev, err)
			w.WriteHeader(400)
			return
		}
		var n authapi.PushNote
		json.Unmarshal(pt, &n)
		w.WriteHeader(st)
		if st/100 == 2 {
			f.got <- pushDelivery{dev, n, r.Header.Get("Urgency"), r.Header.Get("TTL"), jwtSub(r.Header.Get("Authorization"))}
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// device makes a browser subscription for name: what PushSubscription.toJSON() gives.
func (f *fakePushService) device(name string) map[string]any {
	k, _ := ecdh.P256().GenerateKey(rand.Reader)
	a := make([]byte, 16)
	rand.Read(a)
	f.mu.Lock()
	f.keys[name], f.auth[name] = k, a
	f.mu.Unlock()
	b64 := base64.RawURLEncoding.EncodeToString
	return map[string]any{"endpoint": f.srv.URL + "/push/" + name, "keys": map[string]string{"p256dh": b64(k.PublicKey().Bytes()), "auth": b64(a)}, "label": name}
}

func (f *fakePushService) wait(t *testing.T) pushDelivery {
	t.Helper()
	select {
	case d := <-f.got:
		return d
	case <-time.After(10 * time.Second):
		t.Fatal("no push arrived")
	}
	return pushDelivery{}
}

func (f *fakePushService) none(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case got := <-f.got:
		t.Fatalf("unexpected push to %s: %+v", got.device, got.note)
	case <-time.After(d):
	}
}

func pushServer(t *testing.T) (*server, *httptest.Server) {
	t.Helper()
	s := dirServer(t)
	s.pushes().delay = 50 * time.Millisecond
	app, _ := s.routes()
	srv := httptest.NewServer(app)
	// Before the data dir goes: a send still saving devices.json after the device got its note.
	t.Cleanup(func() { srv.Close(); s.pushes().sending.Wait() })
	return s, srv
}

func pcall(t *testing.T, method, url string, body any, out any) int {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, rd)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		reflect.ValueOf(out).Elem().SetZero() // json merges into what's there; omitted fields would linger
		json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

func TestVAPIDKeyIsMadeOnceAndKeptPrivate(t *testing.T) {
	dir := t.TempDir()
	k1, err := loadOrCreateVAPID(filepath.Join(dir, "push"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dir, "push", "vapid.json"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("vapid.json: %v, mode %v", err, st.Mode())
	}
	if d, _ := os.Stat(filepath.Join(dir, "push")); d.Mode().Perm() != 0o700 {
		t.Errorf("push dir mode %v", d.Mode())
	}
	k2, err := loadOrCreateVAPID(filepath.Join(dir, "push"))
	if err != nil || !k1.Equal(k2) {
		t.Fatal("a second load made a new key")
	}
	s, srv := pushServer(t)
	s.dataDir = dir
	var key authapi.PushKey
	if pcall(t, "GET", srv.URL+"/api/push/key", nil, &key) != 200 || key.PublicKey != webpush.PublicKey(s.pushes().key) {
		t.Fatalf("key = %+v", key)
	}
}

func TestPushSubscriptionAPI(t *testing.T) {
	s, srv := pushServer(t)
	ps := newFakePushService(t)
	phone := ps.device("phone")

	// Bad subscriptions are refused.
	if c := pcall(t, "POST", srv.URL+"/api/push/subscribe", map[string]any{"endpoint": "http://example.com/x", "keys": phone["keys"]}, nil); c != 400 {
		t.Errorf("plain http endpoint: %d", c)
	}
	if c := pcall(t, "POST", srv.URL+"/api/push/subscribe", map[string]any{"endpoint": phone["endpoint"], "keys": map[string]string{"p256dh": "AAAA", "auth": "BBBB"}}, nil); c != 400 {
		t.Errorf("bad keys: %d", c)
	}

	var dev authapi.PushDevice
	if c := pcall(t, "POST", srv.URL+"/api/push/subscribe", phone, &dev); c != 200 || dev.ID == "" || dev.Label != "phone" || !dev.Prefs.Input || !dev.Prefs.Finished || !dev.Prefs.Errors {
		t.Fatalf("subscribe: %d %+v", c, dev)
	}
	// Subscribing again is the same device.
	pcall(t, "POST", srv.URL+"/api/push/subscribe", phone, nil)
	var list []authapi.PushDevice
	pcall(t, "GET", srv.URL+"/api/push/devices?endpoint="+phone["endpoint"].(string), nil, &list)
	if len(list) != 1 || !list[0].This || list[0].Service != "127.0.0.1" {
		t.Fatalf("devices = %+v", list)
	}
	raw, _ := json.Marshal(list)
	if bytes.Contains(raw, []byte("/push/phone")) || bytes.Contains(raw, []byte("p256dh")) {
		t.Errorf("devices leak the endpoint or keys: %s", raw)
	}
	// Preferences are the device's.
	if c := pcall(t, "PATCH", srv.URL+"/api/push/devices/"+dev.ID, map[string]any{"prefs": map[string]any{"input": true, "finished": false, "errors": true, "projects": []string{"p1"}}}, &dev); c != 200 || dev.Prefs.Finished || len(dev.Prefs.Projects) != 1 {
		t.Fatalf("patch: %d %+v", c, dev)
	}
	// The file is private and survives a restart.
	st, _ := os.Stat(filepath.Join(s.dataDir, "push", "devices.json"))
	if st.Mode().Perm() != 0o600 {
		t.Errorf("devices.json mode %v", st.Mode())
	}
	s2 := &server{dataDir: s.dataDir}
	if h := s2.pushes(); len(h.devices) != 1 || h.devices[0].Prefs.Finished {
		t.Fatalf("reloaded devices = %+v", h.devices)
	}

	// The test notification goes through the push service, encrypted for the device.
	var res []authapi.PushResult
	if c := pcall(t, "POST", srv.URL+"/api/push/test", map[string]string{"id": dev.ID}, &res); c != 200 || len(res) != 1 || res[0].Error != "" {
		t.Fatalf("test: %d %+v", c, res)
	}
	got := ps.wait(t)
	if got.device != "phone" || got.note.Kind != authapi.PushTest || got.note.URL != pushLeadURL {
		t.Fatalf("test push = %+v", got)
	}

	// Unsubscribing by endpoint, and revoking by id.
	if c := pcall(t, "DELETE", srv.URL+"/api/push/subscribe", map[string]any{"endpoint": phone["endpoint"]}, nil); c != 204 {
		t.Errorf("unsubscribe: %d", c)
	}
	pcall(t, "POST", srv.URL+"/api/push/subscribe", phone, &dev)
	if c := pcall(t, "DELETE", srv.URL+"/api/push/devices/"+dev.ID, nil, nil); c != 204 {
		t.Errorf("revoke: %d", c)
	}
	if c := pcall(t, "DELETE", srv.URL+"/api/push/devices/"+dev.ID, nil, nil); c != 404 {
		t.Errorf("revoke twice: %d", c)
	}
}

func TestPushDropsGoneSubscriptions(t *testing.T) {
	s, srv := pushServer(t)
	ps := newFakePushService(t)
	var a, b authapi.PushDevice
	pcall(t, "POST", srv.URL+"/api/push/subscribe", ps.device("old"), &a)
	pcall(t, "POST", srv.URL+"/api/push/subscribe", ps.device("new"), &b)
	backdate(s, a.ID, 2*time.Minute) // out of the grace a fresh subscription gets
	ps.mu.Lock()
	ps.status = 410
	ps.mu.Unlock()
	var res []authapi.PushResult
	pcall(t, "POST", srv.URL+"/api/push/test", map[string]string{"id": a.ID}, &res)
	if len(res) != 1 || !res[0].Gone {
		t.Fatalf("410: %+v", res)
	}
	var list []authapi.PushDevice
	pcall(t, "GET", srv.URL+"/api/push/devices", nil, &list)
	if len(list) != 1 || list[0].ID != b.ID {
		t.Fatalf("after 410, devices = %+v", list)
	}
	// A 500 keeps the device, with the error.
	ps.mu.Lock()
	ps.status = 500
	ps.mu.Unlock()
	pcall(t, "POST", srv.URL+"/api/push/test", nil, &res)
	pcall(t, "GET", srv.URL+"/api/push/devices", nil, &list)
	if len(list) != 1 || list[0].LastError == "" {
		t.Fatalf("after 500, devices = %+v", list)
	}
}

func ev(kv ...any) json.RawMessage { return ruxEv(kv[0].(string), kv[1:]...) }

func TestPushTriggers(t *testing.T) {
	lead := &threadMeta{ID: "L", Kind: "lead", Day: dayKey(dayNow())}
	past := &threadMeta{ID: "P", Kind: "lead", Day: "2020-01-01"}
	mgr := &threadMeta{ID: "M", Kind: "manager", Project: "p1"}
	mine := &threadMeta{ID: "T", Title: "fix the login bug", Project: "p1"}
	worker := &threadMeta{ID: "W", Title: "worker", Project: "p1", Parent: "M"}
	result := func(text string) json.RawMessage {
		return json.RawMessage(`{"type":"result","subtype":"success","is_error":false,"result":` + strings.TrimSpace(string(pjson(text))) + `}`)
	}
	cases := []struct {
		name     string
		m        *threadMeta
		ev       json.RawMessage
		lastErr  string
		kind     string // "" for no note
		direct   bool
		url      string
		bodyPart string
	}{
		{"a question card", worker, ev("rux_ui", "ui", "u1", "title", "Which database?", "ask", true), "", authapi.PushInput, false, "/next/?thread=W", "Which database?"},
		{"a card that isn't a question", worker, ev("rux_ui", "ui", "u1", "title", "chart", "ask", false), "", "", false, "", ""},
		{"an action to approve", mine, ev("rux_ui", "ui", "u2", "title", "action", "ask", true), "", authapi.PushInput, true, "/next/?thread=T", "approval"},
		{"the lead finishes", lead, result("Pushed the branch."), "", authapi.PushFinished, true, "/next/?lead=1", "Pushed the branch."},
		{"the lead asks at the end of its turn", lead, result("Shall I merge it?"), "", authapi.PushInput, true, "/next/?lead=1", "merge"},
		{"a manager finishes", mgr, result("All three workers are done."), "", authapi.PushFinished, true, "/next/?thread=M", "workers"},
		{"a thread the user started", mine, result("Fixed."), "", authapi.PushFinished, true, "/next/?thread=T", "Fixed"},
		{"a worker finishes: noted, not direct", worker, result("Done, should I go on?"), "", authapi.PushFinished, false, "/next/?thread=W", "Done"},
		{"a worker's error result goes to its manager", worker, json.RawMessage(`{"type":"result","subtype":"error_max_turns","is_error":true}`), "", "", false, "", ""},
		{"a direct agent's error result", mine, json.RawMessage(`{"type":"result","subtype":"error_during_execution","is_error":true}`), "", authapi.PushError, true, "/next/?thread=T", "error_during_execution"},
		{"a worker's guest fails", worker, ev("rux_status", "status", "failed"), "rox up failed: exit status 2", authapi.PushError, false, "/next/?thread=W", "rox up failed"},
		{"a lost guest", mine, ev("rux_status", "status", "lost"), "", authapi.PushError, true, "/next/?thread=T", "gone"},
		{"running isn't news", mine, ev("rux_status", "status", "running"), "", "", false, "", ""},
		{"the agent crashes", mgr, ev("rux_exit", "code", 1, "error", "signal: killed"), "", authapi.PushError, true, "/next/?thread=M", "code 1"},
		{"a clean exit", mgr, ev("rux_exit", "code", 0), "", "", false, "", ""},
		{"an earlier day's lead is quiet", past, result("ok"), "", "", false, "", ""},
		{"assistant text", lead, json.RawMessage(`{"type":"assistant","message":{"content":[{"type":"text","text":"hi?"}]}}`), "", "", false, "", ""},
	}
	for _, c := range cases {
		n := pushNoteFor(c.m, c.ev, "", c.lastErr)
		if c.kind == "" {
			if n != nil {
				t.Errorf("%s: got %+v, want no note", c.name, n)
			}
			continue
		}
		if n == nil {
			t.Errorf("%s: no note", c.name)
			continue
		}
		if n.Kind != c.kind || n.Direct != c.direct || n.URL != c.url || !strings.Contains(n.Body, c.bodyPart) || n.Tag != "rux-"+c.m.ID {
			t.Errorf("%s: got %+v", c.name, n)
		}
	}
}

func pjson(v any) []byte { b, _ := json.Marshal(v); return b }

func TestPushBodyIsShortAndHasNoSecrets(t *testing.T) {
	b := pushBody("Set **ANTHROPIC_API_KEY** to sk-ant-api03-abcdefghijklmnop and token: ghp_abcdefghijklmnopqrstuvwxyz0123 then see [the PR](https://github.com/x/y/pull/1).\n\n```\nsecret stuff\n```\n" + strings.Repeat("more words ", 40))
	for _, bad := range []string{"sk-ant", "ghp_", "secret stuff", "**", "https://", "\n"} {
		if strings.Contains(b, bad) {
			t.Errorf("body has %q: %s", bad, b)
		}
	}
	if !strings.Contains(b, "the PR") || len([]rune(b)) > pushBodyMax+1 {
		t.Errorf("body = %q", b)
	}
}

func TestPushWanted(t *testing.T) {
	all := &pushDevice{Prefs: authapi.DefaultPushPrefs()}
	p1 := &pushDevice{Prefs: authapi.PushPrefs{Input: true, Finished: true, Errors: true, Projects: []string{"p1"}}}
	quiet := &pushDevice{Prefs: authapi.PushPrefs{Input: true}}
	fin := authapi.PushNote{Kind: authapi.PushFinished, URL: "/next/?thread=T", Project: "p2", Direct: true}
	wfin := authapi.PushNote{Kind: authapi.PushFinished, URL: "/next/?thread=W", Project: "p1"}
	in := authapi.PushNote{Kind: authapi.PushInput, URL: "/next/?thread=W", Project: "p1"}
	leadFin := authapi.PushNote{Kind: authapi.PushFinished, URL: pushLeadURL, Direct: true}
	for _, c := range []struct {
		name   string
		d      *pushDevice
		n      authapi.PushNote
		opened bool
		seen   bool
		want   bool
	}{
		{"a direct agent finishes", all, fin, false, false, true},
		{"a worker finishes: its manager hears, not the user", all, wfin, false, false, false},
		{"a worker the user opened finishes", all, wfin, true, false, true},
		{"a worker needs input", all, in, false, false, true},
		{"finished is off", quiet, fin, false, false, false},
		{"input is on", quiet, in, false, false, true},
		{"another project", p1, fin, false, false, false},
		{"the lead is in every project", p1, leadFin, false, false, true},
		{"the lead by an older member's route", p1, authapi.PushNote{Kind: authapi.PushFinished, URL: "#/lead", Direct: true}, false, false, true},
		{"the user is looking at it", all, fin, false, true, false},
		{"the user is looking at it: input waits too", all, in, false, true, false},
	} {
		if got := pushWanted(c.d, c.n, c.opened, c.seen); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestPushSeen(t *testing.T) {
	task := authapi.PushNote{Kind: authapi.PushFinished, URL: "/next/?thread=T", Project: "p1", Thread: "T"}
	worker := authapi.PushNote{Kind: authapi.PushInput, URL: "/next/?thread=W", Project: "p1", Thread: "W"}
	manager := authapi.PushNote{Kind: authapi.PushFinished, URL: "/next/?thread=M", Project: "p1", Thread: "M"}
	decision := authapi.PushNote{Kind: authapi.PushInput, URL: "#/t/T/results", Project: "p1", Thread: "T"} // an older member's
	lead := authapi.PushNote{Kind: authapi.PushInput, URL: "/next/?lead=1", Thread: "L"}
	oldLead := authapi.PushNote{Kind: authapi.PushInput, URL: "#/lead", Thread: "L"}
	scratch := authapi.PushNote{Kind: authapi.PushFinished, URL: "/next/?thread=S", Thread: "S"}
	onP1 := pushView{route: "#/p/p1", project: "p1"}
	onOther := pushView{route: "/next/?thread=X", project: "p1"}
	onP2 := pushView{route: "/next/?thread=Y", project: "p2"}
	onLead := pushView{route: "/next/?thread=L", lead: true}
	for _, c := range []struct {
		name string
		v    pushView
		n    authapi.PushNote
		want bool
	}{
		{"the project page, a task in it", onP1, task, true},
		{"the project page, its manager", onP1, manager, true},
		{"another thread of the project, a worker in it", onOther, worker, true},
		{"another thread of the project, a decision in it", onOther, decision, true},
		{"another project", onP2, task, false},
		{"another project, its manager", onP2, manager, false},
		{"a project, the lead", onP1, lead, false},
		{"the lead, the lead", onLead, lead, true},
		{"the lead's chat", pushView{route: "/next/?lead=1", lead: true}, lead, true},
		{"the lead, an older member's lead note", onLead, oldLead, true},
		{"the lead by its classic route", pushView{route: "#/lead", lead: true}, lead, true},
		{"the lead, a project", onLead, task, false},
		{"a scratch thread on screen", pushView{route: "/next/?thread=S"}, scratch, true},
		{"another scratch thread", pushView{route: "/next/?thread=S2"}, scratch, false},
		{"a page on that very route", pushView{route: "/next/?thread=T"}, task, true},
		{"a page on another route", pushView{route: "/next/?thread=X"}, task, false},
	} {
		if got := pushSeen(c.v, c.n); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// What the user looks at, on any of their devices, holds back the notes about it on all of them;
// a hidden or stale page doesn't.
func TestPushHeldWhileLooking(t *testing.T) {
	s, srv := pushServer(t)
	ps := newFakePushService(t)
	phone, laptop := ps.device("phone"), ps.device("laptop")
	for _, d := range []map[string]any{phone, laptop} {
		if c := pcall(t, "POST", srv.URL+"/api/push/subscribe", d, nil); c != 200 {
			t.Fatalf("subscribe: %d", c)
		}
	}
	for _, m := range []*threadMeta{
		{ID: "T", Title: "task", Project: "p1", Status: "running"},
		{ID: "U", Title: "other task", Project: "p1", Status: "running"},
		{ID: "L", Kind: "lead", Status: "running"},
	} {
		th, err := openThread(filepath.Join(s.dataDir, "threads", m.ID), m)
		if err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		s.threads[m.ID] = th
		s.mu.Unlock()
	}
	view := func(body map[string]any) {
		t.Helper()
		if c := pcall(t, "POST", srv.URL+"/api/push/viewing", body, nil); c != 204 {
			t.Fatalf("viewing: %d", c)
		}
	}
	hidden := func(body map[string]any) map[string]any {
		b := maps.Clone(body)
		b["visible"] = false
		return b
	}
	// deliver says which devices a note reaches.
	deliver := func(n authapi.PushNote) []string {
		t.Helper()
		var got []string
		for _, r := range s.pushDeliver(n) {
			got = append(got, r.Label)
			ps.wait(t)
		}
		slices.Sort(got)
		return got
	}
	both := []string{"laptop", "phone"}
	task := authapi.PushNote{Kind: authapi.PushInput, URL: "/next/?thread=T", Project: "p1", Thread: "T", Tag: "rux-T"}
	worker := authapi.PushNote{Kind: authapi.PushError, URL: "/next/?thread=W", Project: "p1", Thread: "W", Tag: "rux-W"}
	manager := authapi.PushNote{Kind: authapi.PushFinished, URL: "/next/?thread=M", Project: "p1", Thread: "M", Tag: "rux-M", Direct: true}
	other := authapi.PushNote{Kind: authapi.PushInput, URL: "/next/?thread=Q", Project: "p2", Thread: "Q", Tag: "rux-Q"}
	lead := authapi.PushNote{Kind: authapi.PushInput, URL: "/next/?lead=1", Thread: "L", Tag: "rux-L"}
	check := func(what string, n authapi.PushNote, want []string) {
		t.Helper()
		if got := deliver(n); !slices.Equal(got, want) {
			t.Errorf("%s: reached %v, want %v", what, got, want)
		}
	}

	// Nothing on screen: everything notifies.
	check("nothing on screen", task, both)

	// The laptop shows another thread of p1 (a page that says which project): nothing about p1
	// reaches either device, while another project's note still does.
	onU := map[string]any{"view": "tab1", "endpoint": laptop["endpoint"], "route": "/next/?thread=U", "thread": "U", "project": "p1", "visible": true}
	view(onU)
	check("same project, another thread: the task", task, nil)
	check("same project, another thread: a worker", worker, nil)
	check("same project, another thread: the manager", manager, nil)
	check("same project: the lead", lead, both)
	check("another project", other, both)
	view(hidden(onU))
	check("the laptop's tab went to the background", task, both)

	// A page with no push subscription (a desktop browser) counts too, by its tab; a classic
	// app's page, by its route.
	onP1 := map[string]any{"view": "tab2", "route": "#/p/p1/settings", "visible": true}
	view(onP1)
	check("the project page on an unsubscribed browser", task, nil)
	view(hidden(onP1))

	// A page that sends only a route (and its endpoint): the thread's project comes from the
	// authority's own record, for /next's address and the classic app's route alike.
	bare := map[string]any{"view": "tab4", "route": "/next/?thread=U", "visible": true}
	view(bare)
	check("a bare /next report on another thread of p1", task, nil)
	view(hidden(bare))
	old := map[string]any{"endpoint": phone["endpoint"], "route": "#/t/U", "thread": "U", "visible": true}
	view(old)
	check("an older page on another thread of p1", task, nil)
	view(hidden(old))
	check("the older page went to the background", task, both)

	// The lead's chat (or the lead's thread shown as a conversation): the lead's notes wait, a
	// project's don't.
	chat := map[string]any{"view": "tab5", "route": "/next/?lead=1", "lead": true, "visible": true}
	view(chat)
	check("the lead's chat: the lead", lead, nil)
	check("the lead's chat: a project", task, both)
	view(hidden(chat))
	onLead := map[string]any{"view": "tab3", "route": "/next/?thread=L", "thread": "L", "visible": true}
	view(onLead)
	check("looking at the lead: the lead", lead, nil)
	check("looking at the lead: a project", task, both)
	view(hidden(onLead))
	check("the lead went to the background", lead, both)

	// A report older than pushViewingFresh is stale.
	view(onU)
	s.pushes().mu.Lock()
	for k, v := range s.pushes().viewing {
		v.until = time.Now().Add(-time.Second)
		s.pushes().viewing[k] = v
	}
	s.pushes().mu.Unlock()
	check("a stale report", task, both)
}

func TestPushDebounceKeepsTheMostImportant(t *testing.T) {
	h := &pushHub{pending: map[string]*pushPending{}, delay: 80 * time.Millisecond}
	out := make(chan authapi.PushNote, 4)
	flush := func(n authapi.PushNote) { out <- n }
	h.queue(authapi.PushNote{Thread: "T", Kind: authapi.PushFinished, Body: "1"}, flush)
	h.queue(authapi.PushNote{Thread: "T", Kind: authapi.PushInput, Body: "2"}, flush)
	h.queue(authapi.PushNote{Thread: "T", Kind: authapi.PushFinished, Body: "3"}, flush)
	h.queue(authapi.PushNote{Thread: "U", Kind: authapi.PushFinished, Body: "4"}, flush)
	got := map[string]string{}
	for range 2 {
		select {
		case n := <-out:
			got[n.Thread] = n.Body
		case <-time.After(5 * time.Second):
			t.Fatal("no flush")
		}
	}
	if got["T"] != "2" || got["U"] != "4" {
		t.Fatalf("flushed %v", got)
	}
	select {
	case n := <-out:
		t.Fatalf("a third flush: %+v", n)
	case <-time.After(200 * time.Millisecond):
	}
}

// A thread's events reach a subscribed device: its finished turn, named; not while the device
// shows that conversation.
func TestPushFromThreadEvents(t *testing.T) {
	s, srv := pushServer(t)
	s.projects["p1"] = &project{ID: "p1", Name: "r-x"}
	ps := newFakePushService(t)
	phone := ps.device("phone")
	var dev authapi.PushDevice
	pcall(t, "POST", srv.URL+"/api/push/subscribe", phone, &dev)

	th, err := openThread(filepath.Join(s.dataDir, "threads", "T"), &threadMeta{ID: "T", Title: "fix the login bug", Project: "p1", Status: "running"})
	if err != nil {
		t.Fatal(err)
	}
	s.threads["T"] = th
	s.attach(th)
	emit := func(ev json.RawMessage) {
		th.mu.Lock()
		th.appendLocked("runner", 0, ev)
		th.statusFromEventLocked(ev)
		th.mu.Unlock()
	}
	emit(json.RawMessage(`{"type":"assistant","message":{"content":[{"type":"text","text":"Pushed fix/login; tests pass."}]}}`))
	emit(json.RawMessage(`{"type":"result","subtype":"success","is_error":false}`))
	got := ps.wait(t)
	if got.note.Title != "fix the login bug finished" || got.note.Body != "Pushed fix/login; tests pass." || got.note.URL != "/next/?thread=T" ||
		got.note.ProjectName != "r-x" || got.note.Tag != "rux-T" || got.urgency != "normal" {
		t.Fatalf("push = %+v", got)
	}

	// A question card is urgent.
	emit(ev("rux_ui", "ui", "u1", "title", "Which database?", "ask", true))
	if got = ps.wait(t); got.note.Kind != authapi.PushInput || got.note.Title != "fix the login bug needs your input" || got.urgency != "high" {
		t.Fatalf("push = %+v", got)
	}

	// The phone shows the conversation: nothing.
	pcall(t, "POST", srv.URL+"/api/push/viewing", map[string]any{"endpoint": phone["endpoint"], "route": "/next/?thread=T", "thread": "T", "visible": true}, nil)
	emit(json.RawMessage(`{"type":"result","subtype":"success","is_error":false,"result":"again"}`))
	ps.none(t, 400*time.Millisecond)
	// It went to the background: notify again.
	pcall(t, "POST", srv.URL+"/api/push/viewing", map[string]any{"endpoint": phone["endpoint"], "route": "/next/?thread=T", "visible": false}, nil)
	emit(json.RawMessage(`{"type":"result","subtype":"success","is_error":false,"result":"and again"}`))
	if got = ps.wait(t); got.note.Body != "and again" {
		t.Fatalf("push = %+v", got)
	}

	// A guest failure, with the rox up error.
	emit(ev("rux_error", "text", "rox up failed: exit status 2"))
	th.mu.Lock()
	th.setStatusLocked("failed")
	th.mu.Unlock()
	if got = ps.wait(t); got.note.Kind != authapi.PushError || got.note.Title != "fix the login bug failed" || !strings.Contains(got.note.Body, "exit status 2") {
		t.Fatalf("push = %+v", got)
	}
}

// In a pack, a device registered with one authority hears about threads on another: the owner
// decides and hands the note over the quorum link.
func TestPushPackRouting(t *testing.T) {
	a := newTestAuthority(t, "a", nil)
	b := newTestAuthority(t, "b", nil)
	if err := a.s.node.Create(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "a leads", 10*time.Second, func() bool { return a.s.node.IsLeader() })
	waitUntil(t, "invite", 10*time.Second, func() bool { _, _, err := a.s.node.Invite(); return err == nil })
	code, _, _ := a.s.node.Invite()
	if err := b.s.node.Join(context.Background(), a.qURL, code); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "b knows a", 15*time.Second, func() bool { _, ok := b.s.node.MemberURL("a"); return ok })
	for _, x := range []*testAuthority{a, b} {
		x.s.pushes().delay = 20 * time.Millisecond
	}
	ps := newFakePushService(t)
	var dev authapi.PushDevice
	if c := pcall(t, "POST", a.app.URL+"/api/push/subscribe", ps.device("phone"), &dev); c != 200 {
		t.Fatalf("subscribe on a: %d", c)
	}

	// A thread on b (a manager's, so it's direct) finishes.
	th, err := openThread(filepath.Join(b.s.dataDir, "threads", "B1"), &threadMeta{ID: "B1", Kind: "manager", Project: "pb", Status: "running"})
	if err != nil {
		t.Fatal(err)
	}
	b.s.mu.Lock()
	b.s.threads["B1"] = th
	b.s.projects["pb"] = &project{ID: "pb", Name: "web"}
	b.s.mu.Unlock()
	b.s.attach(th)
	th.mu.Lock()
	th.appendLocked("runner", 0, json.RawMessage(`{"type":"result","subtype":"success","is_error":false,"result":"The site is up."}`))
	th.mu.Unlock()
	got := ps.wait(t)
	if got.note.Authority != "b" || got.note.Title != "web manager finished" || got.note.URL != "/next/?thread=B1" || got.note.Body != "The site is up." {
		t.Fatalf("push = %+v", got)
	}
	ps.none(t, 300*time.Millisecond) // once, from a only: b has no devices

	// A worker on b that the user opened through a's app: a knows it was opened, so it notifies.
	w, _ := openThread(filepath.Join(b.s.dataDir, "threads", "W1"), &threadMeta{ID: "W1", Title: "worker", Project: "pb", Parent: "B1", Status: "running"})
	b.s.mu.Lock()
	b.s.threads["W1"] = w
	b.s.mu.Unlock()
	b.s.attach(w)
	finish := func() {
		w.mu.Lock()
		w.appendLocked("runner", 0, json.RawMessage(`{"type":"result","subtype":"success","is_error":false,"result":"done"}`))
		w.mu.Unlock()
	}
	finish()
	ps.none(t, 400*time.Millisecond) // a worker's turn is its manager's business
	pcall(t, "POST", a.app.URL+"/api/push/viewing", map[string]any{"route": "/next/?thread=W1", "thread": "W1", "visible": true}, nil)
	finish()
	if got = ps.wait(t); got.note.Thread != "W1" || got.note.Direct {
		t.Fatalf("push = %+v", got)
	}
}

// jwtSub reads the sub claim of a "vapid t=JWT, k=KEY" header (the signature is checked in
// internal/webpush's tests).
func jwtSub(h string) string {
	jwt, _, _ := strings.Cut(strings.TrimPrefix(h, "vapid t="), ", k=")
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return ""
	}
	b, _ := webpush.B64(parts[1])
	var c struct{ Sub string }
	json.Unmarshal(b, &c)
	return c.Sub
}

// The contact is an authority setting: checked, kept in authority.json beside the name, and
// in every push's JWT from then on.
func TestPushContactSetting(t *testing.T) {
	s, srv := pushServer(t)
	os.WriteFile(authorityPath(s.dataDir, "json"), []byte(`{"name": "jarvis", "vault": "local"}`), 0o600)
	ps := newFakePushService(t)
	var dev authapi.PushDevice
	pcall(t, "POST", srv.URL+"/api/push/subscribe", ps.device("phone"), &dev)

	var info authapi.PushContact
	if pcall(t, "GET", srv.URL+"/api/push/contact", nil, &info); info.Contact != pushDefaultSubject || !info.Default {
		t.Fatalf("default contact = %+v", info)
	}
	pcall(t, "POST", srv.URL+"/api/push/test", nil, nil)
	if got := ps.wait(t); got.sub != pushDefaultSubject {
		t.Errorf("sub = %q, want the default", got.sub)
	}
	for _, bad := range []string{"bob", "mailto:bob", "mailto:bob@localhost", "http://example.com", "ftp://x.y"} {
		if c := pcall(t, "PUT", srv.URL+"/api/push/contact", map[string]string{"contact": bad}, nil); c != 400 {
			t.Errorf("%q: %d, want 400", bad, c)
		}
	}
	// A bare address becomes a mailto:.
	if c := pcall(t, "PUT", srv.URL+"/api/push/contact", map[string]string{"contact": "ops@example.com"}, &info); c != 200 || info.Contact != "mailto:ops@example.com" || info.Default {
		t.Fatalf("set: %d %+v", c, info)
	}
	cfg := loadAuthorityConfig(s.dataDir)
	if cfg.PushContact != "mailto:ops@example.com" || cfg.Vault != "local" {
		t.Fatalf("authority.json = %+v", cfg)
	}
	pcall(t, "POST", srv.URL+"/api/push/test", nil, nil)
	if got := ps.wait(t); got.sub != "mailto:ops@example.com" {
		t.Errorf("sub = %q after setting it", got.sub)
	}
	if c := pcall(t, "PUT", srv.URL+"/api/push/contact", map[string]string{"contact": "https://example.com/rux"}, &info); c != 200 || info.Contact != "https://example.com/rux" {
		t.Fatalf("https contact: %d %+v", c, info)
	}
	// Reset: the key goes from authority.json; the others stay.
	pcall(t, "PUT", srv.URL+"/api/push/contact", map[string]string{"contact": ""}, &info)
	b, _ := os.ReadFile(authorityPath(s.dataDir, "json"))
	if !info.Default || bytes.Contains(b, []byte("push_contact")) || !bytes.Contains(b, []byte("jarvis")) {
		t.Fatalf("after reset: %+v, %s", info, b)
	}
}

// A device whose push service keeps failing without saying it's gone is dropped once it has
// failed for a week; a delivery in between starts the clock again.
func TestPushDropsDevicesFailingForAWeek(t *testing.T) {
	s, srv := pushServer(t)
	ps := newFakePushService(t)
	var dev authapi.PushDevice
	pcall(t, "POST", srv.URL+"/api/push/subscribe", ps.device("phone"), &dev)
	ps.mu.Lock()
	ps.status = 503
	ps.mu.Unlock()
	var res []authapi.PushResult
	pcall(t, "POST", srv.URL+"/api/push/test", nil, &res)
	var list []authapi.PushDevice
	pcall(t, "GET", srv.URL+"/api/push/devices", nil, &list)
	if len(list) != 1 || list[0].FailingSince.IsZero() || res[0].Gone {
		t.Fatalf("first failure: %+v %+v", list, res)
	}
	first := list[0].FailingSince
	pcall(t, "POST", srv.URL+"/api/push/test", nil, nil)
	if pcall(t, "GET", srv.URL+"/api/push/devices", nil, &list); !list[0].FailingSince.Equal(first) {
		t.Errorf("a second failure moved the clock: %v → %v", first, list[0].FailingSince)
	}

	// Six days of failures: kept.
	h := s.pushes()
	setFailing := func(d time.Duration) {
		h.mu.Lock()
		h.find(dev.ID).FailingSince = time.Now().Add(-d)
		h.mu.Unlock()
	}
	setFailing(6 * 24 * time.Hour)
	pcall(t, "POST", srv.URL+"/api/push/test", nil, &res)
	if pcall(t, "GET", srv.URL+"/api/push/devices", nil, &list); len(list) != 1 {
		t.Fatal("dropped after six days")
	}
	// A delivery clears it.
	ps.mu.Lock()
	ps.status = 201
	ps.mu.Unlock()
	pcall(t, "POST", srv.URL+"/api/push/test", nil, nil)
	ps.wait(t)
	if pcall(t, "GET", srv.URL+"/api/push/devices", nil, &list); !list[0].FailingSince.IsZero() || list[0].LastError != "" {
		t.Fatalf("after a delivery: %+v", list[0])
	}
	// Eight days of failures: dropped, and reported like a gone subscription.
	ps.mu.Lock()
	ps.status = 503
	ps.mu.Unlock()
	setFailing(8 * 24 * time.Hour)
	pcall(t, "POST", srv.URL+"/api/push/test", nil, &res)
	if len(res) != 1 || !res[0].Gone {
		t.Fatalf("after a week: %+v", res)
	}
	if pcall(t, "GET", srv.URL+"/api/push/devices", nil, &list); len(list) != 0 {
		t.Fatalf("still registered after a week of failures: %+v", list)
	}
	if b, _ := os.ReadFile(filepath.Join(s.dataDir, "push", "devices.json")); bytes.Contains(b, []byte(dev.ID)) {
		t.Error("devices.json still has the device")
	}
}

// backdate moves a device's subscription time into the past.
func backdate(s *server, id string, d time.Duration) {
	h := s.pushes()
	h.mu.Lock()
	h.find(id).Subscribed = time.Now().Add(-d)
	h.mu.Unlock()
}

func (f *fakePushService) setStatus(st int) {
	f.mu.Lock()
	f.status = st
	f.mu.Unlock()
}

// A push service can say "gone" about a subscription made seconds ago (FCM has). A device in its
// first minute is kept, marked, and tried again ~10s later: delivered, it's fine; gone again,
// it's dropped.
func TestPushKeepsAFreshDeviceThatLooksGone(t *testing.T) {
	s, srv := pushServer(t)
	s.pushes().retry = 200 * time.Millisecond
	ps := newFakePushService(t)
	var dev authapi.PushDevice
	pcall(t, "POST", srv.URL+"/api/push/subscribe", ps.device("phone"), &dev)

	// Gone at first, then the push service catches up: the retry delivers.
	ps.setStatus(410)
	var res []authapi.PushResult
	pcall(t, "POST", srv.URL+"/api/push/test", map[string]string{"id": dev.ID}, &res)
	if len(res) != 1 || res[0].Gone || !strings.Contains(res[0].Error, "trying again") {
		t.Fatalf("first gone: %+v", res)
	}
	var list []authapi.PushDevice
	if pcall(t, "GET", srv.URL+"/api/push/devices", nil, &list); len(list) != 1 || !strings.Contains(list[0].LastError, "trying again") {
		t.Fatalf("kept with the error marked: %+v", list)
	}
	ps.setStatus(201)
	if got := ps.wait(t); got.note.Kind != authapi.PushTest {
		t.Fatalf("retry = %+v", got)
	}
	waitUntil(t, "the error clears", 5*time.Second, func() bool {
		pcall(t, "GET", srv.URL+"/api/push/devices", nil, &list)
		return len(list) == 1 && list[0].LastError == "" && list[0].FailingSince.IsZero()
	})
	ps.none(t, 400*time.Millisecond) // once: a delivered retry isn't retried

	// Still inside the minute, but delivered since: a new "gone" is again only a first one.
	// Gone on the retry too: dropped.
	ps.setStatus(410)
	pcall(t, "POST", srv.URL+"/api/push/test", map[string]string{"id": dev.ID}, &res)
	if res[0].Gone {
		t.Fatalf("dropped on the first gone: %+v", res)
	}
	waitUntil(t, "the retry drops it", 5*time.Second, func() bool {
		pcall(t, "GET", srv.URL+"/api/push/devices", nil, &list)
		return len(list) == 0
	})

	// A device that subscribed over a minute ago is dropped on the first gone, as before.
	var old authapi.PushDevice
	pcall(t, "POST", srv.URL+"/api/push/subscribe", ps.device("old"), &old)
	backdate(s, old.ID, 2*time.Minute)
	pcall(t, "POST", srv.URL+"/api/push/test", map[string]string{"id": old.ID}, &res)
	if len(res) != 1 || !res[0].Gone {
		t.Fatalf("an older device's gone: %+v", res)
	}

	// Subscribing again (enable on the same phone) starts a fresh grace.
	var again authapi.PushDevice
	phone := ps.device("again")
	pcall(t, "POST", srv.URL+"/api/push/subscribe", phone, &again)
	backdate(s, again.ID, 2*time.Minute)
	pcall(t, "POST", srv.URL+"/api/push/subscribe", phone, &again)
	pcall(t, "POST", srv.URL+"/api/push/test", map[string]string{"id": again.ID}, &res)
	if res[0].Gone {
		t.Fatalf("a re-subscribed device has no grace: %+v", res)
	}
}
