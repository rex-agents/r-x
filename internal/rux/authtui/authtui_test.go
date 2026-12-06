package authtui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

type fake struct {
	mu         sync.Mutex
	pack       authapi.Pack
	created    []map[string]any
	sent       []string
	sentFiles  []string            // "id:name:mime:data" of the files sent with messages
	stopped    []string            // threads interrupted
	woken      []string            // threads woken
	guestCalls []string            // "name:action?query" of guest actions
	managers   []string            // "project:text" of started managers
	made       []map[string]string // POST /api/projects bodies
	fsPaths    []string            // GET /api/fs/dirs queries (path + hidden)
	headers    []http.Header       // of each pack stream request
	prefs      authapi.Prefs       // GET/PUT /api/prefs
	days       *authapi.Days       // GET /api/days; nil answers 404, as an older authority does
	recaps     map[string]authapi.Recap
	dayAsks    []string                     // dates GET /api/days/{date} was asked for
	leads      []string                     // POST /api/lead texts
	events     map[string][]string          // a thread's own events for GET /api/threads/{id}/events/page; else the default ones
	links      map[string]authapi.AgentLink // GET /api/links answers; missing refs are "missing"
	linkAsks   []string
	prs        map[string]authapi.PullRequest // GET /api/github/pr answers by "owner/repo#N"; others plain
	prAsks     []string
	sse        chan string
	srv        *httptest.Server
}

func fixture() authapi.Pack {
	mk := func(id, proj, title, st, auth, upd string, local bool, subs ...authapi.SubAgentSummary) authapi.ThreadSummary {
		return authapi.ThreadSummary{ID: id, Project: proj, Title: title, Status: st, Authority: auth, Guest: "g-" + id,
			Placement: authapi.Placement{Local: local}, SubAgents: subs, Cost: 0.42, Updated: upd}
	}
	mgr := mk("m-web", "web", "web app · manager", "running", "mac", "2026-11-27T09:00:00Z", false)
	mgr.Kind = "manager"
	mgr.Cost = 1
	worker := func(t authapi.ThreadSummary) authapi.ThreadSummary {
		t.Parent, t.ParentAuthority = "m-web", "mac"
		return t
	}
	mb := int64(1 << 20)
	return authapi.Pack{Leader: "mac", Term: 3, VaultHost: "mac", VaultOK: true,
		Clients: []authapi.ClientInfo{
			{ID: "c1", Kind: "tui", Device: "laptop", Authority: "mac", Since: "2026-11-27T09:00:00Z", LastSeen: "2026-11-27T09:59:58Z"},
			{ID: "c2", Kind: "web", Device: "phone", Authority: "nuc", Since: "2026-11-27T09:30:00Z", LastSeen: "2026-11-27T09:59:00Z"},
		},
		Authorities: []authapi.AuthorityInfo{
			{Name: "mac", URL: "http://mac:7700", Status: "up", Local: true, Started: "2026-11-27T08:00:00Z",
				Host: authapi.HostInfo{OS: "darwin", CPUs: 10, Mem: 32 << 30, Load: 1.5, GuestsMax: 6, GuestsUsed: 2},
				Guests: []authapi.GuestInfo{
					{Name: "g-t1", Phase: "running", Backend: "container", CPU: 35, MemBytes: 1200 * mb, MemLimit: 4096 * mb, Thread: "t1"},
					{Name: "g-t2", Phase: "stopped", Backend: "container", MemLimit: 4096 * mb, Thread: "t2"},
					{Name: "spare", Phase: "running", Backend: "container", CPU: 1, MemBytes: 100 * mb},
				},
				Threads: []authapi.ThreadSummary{
					mgr,
					worker(mk("t1", "web", "fix the login bug", "running", "mac", "2026-11-27T12:00:00Z", false,
						authapi.SubAgentSummary{ID: "s1", Name: "tests", Status: "running", Guest: "g-s1"},
						authapi.SubAgentSummary{ID: "s2", Name: "lint", Status: "idle"})),
					worker(mk("t2", "web", "add dark mode", "idle", "mac", "2026-11-27T10:00:00Z", false)),
					mk("t6", "web", "hand started", "idle", "mac", "2026-11-27T11:00:00Z", false),
					mk("t3", "api", "rate limiter", "idle", "mac", "2026-11-27T10:00:00Z", true),
					mk("t4", "api", "old thing", "archived", "mac", "2026-11-27T10:00:00Z", false),
					mk("t7", "", "quick question", "idle", "mac", "2026-11-27T10:00:00Z", false),
				}},
			{Name: "nuc", URL: "http://nuc:7700", Status: "up", Started: "2026-11-27T09:30:00Z",
				Host:   authapi.HostInfo{OS: "linux", CPUs: 8, Load: 0.2, GuestsMax: 4, GuestsUsed: 1},
				Guests: []authapi.GuestInfo{{Name: "g-t5", Phase: "running", Backend: "linux", CPU: 80, MemBytes: 2048 * mb, MemLimit: 4096 * mb, Thread: "t5"}},
				Threads: []authapi.ThreadSummary{
					worker(mk("t5", "web", "docs pass", "running", "nuc", "2026-11-27T08:00:00Z", false)),
				}},
		}}
}

func newFake(t testing.TB) *fake {
	f := &fake{pack: fixture(), sse: make(chan string, 16)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/pack", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		json.NewEncoder(w).Encode(f.pack)
	})
	mux.HandleFunc("GET /api/projects", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"web","name":"web app","repo":"acme/web"},{"id":"api","name":"api","repo":"acme/api"}]`)
	})
	mux.HandleFunc("GET /api/repos", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"enabled":true,"repos":[{"name":"acme/web","private":true,"description":"the site"},{"name":"acme/api"},{"name":"acme/newrepo","description":"fresh"},{"name":"zed/webhooks"}]}`)
	})
	mux.HandleFunc("POST /api/projects", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]string
		json.NewDecoder(r.Body).Decode(&b)
		f.mu.Lock()
		f.made = append(f.made, b)
		f.mu.Unlock()
		if d := b["dir"]; d != "" {
			if d == "/home/u/docs" || d == "/home/u" {
				w.WriteHeader(400)
				fmt.Fprintf(w, `{"error":"%s is not a git repository; run git init and commit first"}`, d)
				return
			}
			base := d[strings.LastIndex(d, "/")+1:]
			fmt.Fprintf(w, `{"id":"%s","name":"%s","dir":"%s","repo":"https://github.com/acme/%s.git"}`, base, base, d, base)
			return
		}
		id := strings.ReplaceAll(strings.TrimSuffix(b["repo"], ".git"), "/", "-")
		fmt.Fprintf(w, `{"id":"%s","name":"%s","repo":"%s"}`, id, b["repo"], b["repo"])
	})
	mux.HandleFunc("GET /api/fs/dirs", func(w http.ResponseWriter, r *http.Request) {
		p, hidden := r.URL.Query().Get("path"), r.URL.Query().Get("hidden") == "1"
		f.mu.Lock()
		f.fsPaths = append(f.fsPaths, p+"|"+r.URL.Query().Get("hidden"))
		f.mu.Unlock()
		tree := map[string][]string{
			"":              {"code", "docs", ".config", "notes"},
			"/home/u":       {"code", "docs", ".config", "notes"},
			"/home/u/code":  {"app*", "lib*", "misc"},
			"/home/u/docs":  {},
			"/home/u/notes": {"a"},
		}
		names, ok := tree[p]
		if !ok {
			w.WriteHeader(404)
			fmt.Fprintf(w, `{"error":"%s doesn't exist"}`, p)
			return
		}
		dir := cmpOr(p, "/home/u")
		parent := ""
		if dir != "/home/u" {
			parent = dir[:strings.LastIndex(dir, "/")]
		}
		var ents []string
		for _, n := range names {
			if strings.HasPrefix(n, ".") && !hidden {
				continue
			}
			ents = append(ents, fmt.Sprintf(`{"name":"%s","path":"%s/%s","git":%v}`, strings.TrimSuffix(n, "*"), dir, strings.TrimSuffix(n, "*"), strings.HasSuffix(n, "*")))
		}
		fmt.Fprintf(w, `{"path":"%s","parent":"%s","home":"/home/u","git":false,"dirs":[%s]}`, dir, parent, strings.Join(ents, ","))
	})
	mux.HandleFunc("GET /api/pack/stream", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.headers = append(f.headers, r.Header.Clone())
		f.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(authapi.PackEvent{Type: authapi.EventPack, Data: f.pack})
		fmt.Fprintf(w, "event: pack\ndata: %s\n\n", b)
		w.(http.Flusher).Flush()
		for {
			select {
			case s := <-f.sse:
				io.WriteString(w, s)
				w.(http.Flusher).Flush()
			case <-r.Context().Done():
				return
			}
		}
	})
	mux.HandleFunc("GET /api/threads/{id}/events/page", func(w http.ResponseWriter, r *http.Request) {
		if evs, ok := f.events[r.PathValue("id")]; ok {
			fmt.Fprintf(w, `{"start":1,"events":[%s]}`, strings.Join(evs, ","))
			return
		}
		evs := []string{
			`{"id":1,"ts":1,"ev":{"type":"rux_user","text":"fix the login bug"}}`,
			`{"id":2,"ts":2,"ev":{"type":"assistant","message":{"content":[{"type":"text","text":"Looking at the **auth handler**."},{"type":"tool_use","id":"tu1","name":"Read","input":{"file_path":"auth.go"}}]}}}`,
			`{"id":3,"ts":3,"ev":{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu1","content":"package auth\nfunc Login() {}"}]}}}`,
			`{"id":4,"ts":4,"ev":{"type":"assistant","message":{"content":[{"type":"tool_use","id":"tu2","name":"Bash","input":{"command":"go test ./..."}}]}}}`,
			`{"id":5,"ts":5,"ev":{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu2","is_error":true,"content":"FAIL: login_test.go"}]}}}`,
			`{"id":6,"ts":6,"ev":{"type":"rux_error","text":"runner lost the guest"}}`,
			`{"id":7,"ts":7,"ev":{"type":"rux_asset","name":"shot.png","caption":"screenshot"}}`,
			`{"id":8,"ts":8,"ev":{"type":"result","duration_ms":12000,"num_turns":3,"total_cost_usd":0.42}}`,
		}
		fmt.Fprintf(w, `{"start":1,"events":[%s]}`, strings.Join(evs, ","))
	})
	mux.HandleFunc("GET /api/threads/{id}/subagents/{sub}/events/page", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"start":1,"events":[{"id":1,"ts":1,"ev":{"type":"rux_user","text":"run the tests for %s"}},{"id":2,"ts":2,"ev":{"type":"assistant","message":{"content":[{"type":"text","text":"All green."}]}}}]}`, r.PathValue("sub"))
	})
	mux.HandleFunc("GET /api/github/pr", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		k := r.URL.Query().Get("repo") + "#" + r.URL.Query().Get("number")
		f.prAsks = append(f.prAsks, k+" "+r.URL.Query().Get("refresh"))
		pr, ok := f.prs[k]
		if !ok {
			n, _ := strconv.Atoi(r.URL.Query().Get("number"))
			pr = authapi.PullRequest{Repo: r.URL.Query().Get("repo"), Number: n, URL: "https://github.com/" + k, Error: "no GitHub credential on the authority"}
		}
		json.NewEncoder(w).Encode(pr)
	})
	mux.HandleFunc("GET /api/links", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		out := []authapi.AgentLink{}
		for _, ref := range r.URL.Query()["ref"] {
			f.linkAsks = append(f.linkAsks, ref)
			l, ok := f.links[ref]
			if !ok {
				l = authapi.AgentLink{Ref: ref, State: authapi.LinkMissing}
			}
			out = append(out, l)
		}
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("POST /api/threads/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Text  string
			Files []struct {
				Name, Mime string
				Data       []byte
			}
		}
		json.NewDecoder(r.Body).Decode(&b)
		f.mu.Lock()
		f.sent = append(f.sent, r.PathValue("id")+":"+b.Text)
		for _, x := range b.Files {
			f.sentFiles = append(f.sentFiles, r.PathValue("id")+":"+x.Name+":"+x.Mime+":"+string(x.Data))
		}
		f.mu.Unlock()
	})
	mux.HandleFunc("POST /api/guests/{name}/{action}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.guestCalls = append(f.guestCalls, r.PathValue("name")+":"+r.PathValue("action")+"?"+r.URL.RawQuery)
		f.mu.Unlock()
	})
	mux.HandleFunc("POST /api/threads/{id}/wake", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.woken = append(f.woken, r.PathValue("id"))
		f.mu.Unlock()
	})
	mux.HandleFunc("POST /api/threads/{id}/interrupt", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.stopped = append(f.stopped, r.PathValue("id"))
		f.mu.Unlock()
	})
	mux.HandleFunc("POST /api/threads/{id}/agents/interrupt", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Names []string }
		json.NewDecoder(r.Body).Decode(&b)
		f.mu.Lock()
		f.stopped = append(f.stopped, r.PathValue("id")+"/agents:"+strings.Join(b.Names, ","))
		f.mu.Unlock()
	})
	mux.HandleFunc("POST /api/threads/{id}/decision", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ID, Option string
			Decline    bool
		}
		json.NewDecoder(r.Body).Decode(&b)
		f.mu.Lock()
		f.stopped = append(f.stopped, fmt.Sprintf("%s/decision:%s:%s:%v", r.PathValue("id"), b.ID, b.Option, b.Decline))
		f.mu.Unlock()
		if b.Decline {
			fmt.Fprintf(w, `{"id":%q,"question":"q","declined":true}`, b.ID)
			return
		}
		fmt.Fprintf(w, `{"id":%q,"question":"q","option":%q,"label":"impl-codex's","action":"open_pr","result":"PR #12 from rux/t-task/impl-codex (not merged)"}`, b.ID, b.Option)
	})
	mux.HandleFunc("GET /api/monitor", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"at":1,"spec":{"root":"s","elements":{"s":{"type":"Stack","children":["a","b"]},"a":{"type":"Stat","props":{"label":"hosts up","value":"2/2"}},"b":{"type":"Meter","props":{"label":"5-hour","value":23,"max":100}}}}}`))
	})
	mux.HandleFunc("POST /api/projects/{id}/manager", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Text string }
		json.NewDecoder(r.Body).Decode(&b)
		f.mu.Lock()
		f.managers = append(f.managers, r.PathValue("id")+":"+b.Text)
		f.mu.Unlock()
		w.WriteHeader(201)
		fmt.Fprint(w, `{"id":"m-api"}`)
	})
	mux.HandleFunc("POST /api/threads", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		f.mu.Lock()
		f.created = append(f.created, b)
		f.mu.Unlock()
		fmt.Fprint(w, `{"id":"t9"}`)
	})
	mux.HandleFunc("GET /api/prefs", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		json.NewEncoder(w).Encode(f.prefs.Normalize())
	})
	mux.HandleFunc("PUT /api/prefs", func(w http.ResponseWriter, r *http.Request) {
		var u authapi.PrefsUpdate
		json.NewDecoder(r.Body).Decode(&u)
		f.mu.Lock()
		defer f.mu.Unlock()
		p, err := f.prefs.Apply(u)
		if err != nil {
			w.WriteHeader(400)
			fmt.Fprintf(w, `{"error":%q}`, err.Error())
			return
		}
		f.prefs = p
		json.NewEncoder(w).Encode(p)
	})
	mux.HandleFunc("GET /api/days", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.days == nil {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(f.days)
	})
	mux.HandleFunc("GET /api/days/{date}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		date := r.PathValue("date")
		f.dayAsks = append(f.dayAsks, date)
		if f.days == nil {
			http.NotFound(w, r)
			return
		}
		for _, d := range f.days.Days {
			if d.Date == date {
				rc, ok := f.recaps[date]
				if !ok {
					rc = authapi.Recap{Status: authapi.RecapPending}
				}
				d.Recap = &rc
				json.NewEncoder(w).Encode(d)
				return
			}
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("POST /api/lead", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Text string }
		json.NewDecoder(r.Body).Decode(&b)
		f.mu.Lock()
		f.leads = append(f.leads, b.Text)
		f.mu.Unlock()
		w.WriteHeader(201)
		fmt.Fprint(w, `{"id":"lead-today"}`)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// logo stands in for rux's 15-line logo.
func logo(phase float64) string {
	return strings.Repeat("<<<<<<<<<<<<<<<< T-REX >>>>>>>>>>>>>>>>\n", 14) + "last"
}

func plain(s string) string { return ansi.Strip(s) }

func TestClientIdentifiesItself(t *testing.T) {
	f := newFake(t)
	c := NewClient(f.srv.URL)
	c.Device = "my-laptop"
	got := make(chan SSE, 1)
	go c.Stream(t.Context(), "/api/pack/stream", func(e SSE) { got <- e })
	<-got
	f.mu.Lock()
	defer f.mu.Unlock()
	if h := f.headers[0]; h.Get("X-Rux-Client") != "tui" || h.Get("X-Rux-Device") != "my-laptop" {
		t.Errorf("headers %v", h)
	}
}

func TestStreamOverHTTP(t *testing.T) {
	f := newFake(t)
	c := NewClient(f.srv.URL)
	got := make(chan SSE, 4)
	go c.Stream(t.Context(), "/api/pack/stream", func(e SSE) { got <- e })
	if e := <-got; e.Name != "pack" || !strings.Contains(e.Data, `"leader":"mac"`) {
		t.Fatalf("first event %+v", e)
	}
	f.sse <- "event: pack.delta\ndata: {\"type\":\"pack.delta\",\"data\":{\"name\":\"mac\"}}\n\n"
	if e := <-got; e.Name != "pack.delta" {
		t.Fatalf("second event %+v", e)
	}
}
