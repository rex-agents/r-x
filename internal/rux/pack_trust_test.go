package rux

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/quorum"
)

// A create another authority placed here gets a sandboxed thread of its own: no project, guest
// or parent of this authority's, no host run its own zone doesn't allow, and this authority's
// vault only as its default.
func TestPlacedRequestStaysInItsLane(t *testing.T) {
	s, log := zonedServer(t) // acme/app, unzoned
	_ = log
	ok := func(req createReq) createReq {
		t.Helper()
		if err := s.placedRequest(&req, "b"); err != nil {
			t.Fatalf("%+v: %v", req, err)
		}
		return req
	}
	refused := func(what string, req createReq) {
		t.Helper()
		if err := s.placedRequest(&req, "b"); err == nil || errorCode(err) != 403 {
			t.Errorf("%s: %v", what, err)
		}
	}
	got := ok(createReq{Repo: "acme/app", Prompt: "x", Project: "dir-project", Kind: "manager", Vault: "local", Placement: authapi.Placement{Authority: "elsewhere"}})
	if got.Project != "" || got.Kind != "" || got.Vault != "" || got.Placement.Authority != s.authName() {
		t.Errorf("kept: %+v", got)
	}
	if got := ok(createReq{Repo: "acme/app", Prompt: "x", Vault: "leader"}); got.Vault != "leader" {
		t.Errorf("the vault host's vault: %q", got.Vault)
	}
	ok(createReq{Repo: "acme/app", Prompt: "x", Parent: "p1", ParentAuthority: "b"})
	refused("an existing guest", createReq{Repo: "acme/app", Prompt: "x", Guest: "someone-elses"})
	refused("a parent here", createReq{Repo: "acme/app", Prompt: "x", Parent: "p1"})
	refused("a parent on a third authority", createReq{Repo: "acme/app", Prompt: "x", Parent: "p1", ParentAuthority: "c"})
	refused("on the host, unzoned", createReq{Repo: "acme/app", Prompt: "x", Placement: authapi.Placement{Local: true}, Zone: []string{"host"}})
	refused("on the host, no repo", createReq{Prompt: "x", Placement: authapi.Placement{Local: true}})

	// Allowed only where this authority's own zone for the project has host.
	repo, _ := normalizeRepo("acme/app")
	s.mu.Lock()
	s.projects[projectIDFor(repo)].Zone = []string{"container", "host"}
	s.mu.Unlock()
	ok(createReq{Repo: "acme/app", Prompt: "x", Placement: authapi.Placement{Local: true}})

	// Through executePlacement: the payload's widening fields don't get through.
	s.mu.Lock()
	s.projects[projectIDFor(repo)].Zone = nil
	s.mu.Unlock()
	payload, _ := json.Marshal(createReq{Repo: "acme/app", Prompt: "x", Placement: authapi.Placement{Local: true}, Zone: []string{"host"}})
	if _, err := s.executePlacement(t.Context(), quorum.Placement{Authority: s.authName(), Requester: "b", Payload: payload}); err == nil {
		t.Error("a placed create ran on the host of an unzoned project")
	}
}

// What another authority answers goes out on this one's origin only as data, or sandboxed.
func TestProxiedResponse(t *testing.T) {
	check := func(ctype string, wantAttach bool) {
		t.Helper()
		resp := &http.Response{Header: http.Header{"Content-Type": {ctype}, "Set-Cookie": {"a=b"}, "Service-Worker-Allowed": {"/"}}}
		if err := proxiedResponse(resp); err != nil {
			t.Fatal(err)
		}
		h := resp.Header
		if h.Get("Set-Cookie") != "" || h.Get("Service-Worker-Allowed") != "" || h.Get("X-Content-Type-Options") != "nosniff" ||
			!strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
			t.Errorf("%s: %v", ctype, h)
		}
		if got := strings.HasPrefix(h.Get("Content-Disposition"), "attachment"); got != wantAttach {
			t.Errorf("%s: attachment %v", ctype, got)
		}
	}
	check("application/json", false)
	check("text/event-stream", false)
	check("image/png", false)
	check("image/svg+xml", false)
	check("text/html; charset=utf-8", true)
	check("application/javascript", true)
	check("", true)
}

func TestQuorumProxyRoutes(t *testing.T) {
	for _, c := range []struct {
		method, path string
		ok           bool
	}{
		{"GET", "/api/threads/x/events", true},
		{"GET", "/api/threads/x/events/page", true},
		{"GET", "/api/threads/x/assets/001-a.png", true},
		{"GET", "/api/threads/x/subagents/y/events/page", true},
		{"GET", "/api/threads/x", true},
		{"POST", "/api/threads/x/messages", false},
		{"POST", "/api/threads/x/budget", false},
		{"POST", "/api/threads/x/pick", false},
		{"PUT", "/api/threads/x/share", false},
		{"POST", "/api/threads/x/ui/1/answer", false},
		{"POST", "/api/guests/g/down", false},
		{"GET", "/api/threads/x/reviews", false},
		{"GET", "/api/guests/g", false},
	} {
		if got := quorumProxyAllowed(c.method, c.path); got != c.ok {
			t.Errorf("%s %s: %v", c.method, c.path, got)
		}
	}
	// What the pack leader may do to a member's thread, for its user (authority_leader_test.go).
	for _, c := range []struct {
		method, path string
		ok           bool
	}{
		{"POST", "/api/threads/x/messages", true},
		{"POST", "/api/threads/x/interrupt", true},
		{"POST", "/api/threads/x/archive", true},
		{"POST", "/api/threads/x/budget", true},
		{"POST", "/api/threads/x/decision", true},
		{"POST", "/api/threads/x/ui/1/answer", true},
		{"PUT", "/api/threads/x/view", true},
		{"GET", "/api/threads/x/messages", false},
		{"PUT", "/api/threads/x/share", false},
		{"DELETE", "/api/threads/x", false},
		{"POST", "/api/threads/x/feedback", false},
		{"POST", "/api/threads/x/native", false},
		{"POST", "/api/threads/x/messages/extra", false},
		{"POST", "/api/guests/g/down", false},
		{"POST", "/api/threads", false},
	} {
		if got := leaderActAllowed(c.method, c.path); got != c.ok {
			t.Errorf("leader %s %s: %v", c.method, c.path, got)
		}
	}
	// The owner's own app refuses to send writes on to another authority when it isn't the leader.
	s := &server{}
	w := httptest.NewRecorder()
	s.proxyTo("b", w, httptest.NewRequest("POST", "/api/threads/x/messages", nil))
	if w.Code == http.StatusOK {
		t.Errorf("a write went on to another authority: %d", w.Code)
	}
}

// A sub-agent another authority reports for one of this authority's threads is listed only if
// the thread started it there.
func TestLinkSubagentsVetsClaims(t *testing.T) {
	p := authapi.Pack{Authorities: []authapi.AuthorityInfo{
		{Name: "a", Threads: []authapi.ThreadSummary{{ID: "t1"}}},
		{Name: "b", Threads: []authapi.ThreadSummary{{ID: "k1", Parent: "t1", ParentAuthority: "a"}, {ID: "k2", Parent: "t1", ParentAuthority: "a"}}},
	}}
	linkSubagents(&p, func(pa, parent, child, ca string) bool {
		return pa == "a" && parent == "t1" && child == "k1" && ca == "b"
	})
	got := p.Authorities[0].Threads[0].SubAgents
	if len(got) != 1 || got[0].ID != "k1" {
		t.Fatalf("subagents: %+v", got)
	}
}
