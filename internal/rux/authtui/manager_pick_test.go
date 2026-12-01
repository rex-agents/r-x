package authtui

import (
	"testing"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// A project's manager in the pack view is the live one: a destroyed manager on another
// authority (sorted after this one) used to win, so the TUI opened a dead thread while the web
// app showed the live manager.
func TestProjectManagerIsTheLiveOne(t *testing.T) {
	mgr := func(id, auth, status, created string) authapi.ThreadSummary {
		return authapi.ThreadSummary{ID: id, Project: "r-x", Kind: "manager", Status: status, Authority: auth, Created: created}
	}
	pack := func(friday, jarvis []authapi.ThreadSummary, fridayLocal bool) authapi.Pack {
		return authapi.Pack{Authorities: []authapi.AuthorityInfo{
			{Name: "friday", Local: fridayLocal, Threads: friday},
			{Name: "jarvis", Local: !fridayLocal, Threads: jarvis},
		}}
	}
	pick := func(p authapi.Pack) string {
		m := &Model{pack: p}
		for _, g := range m.groups() {
			if g.id == "r-x" {
				if g.mgr == nil {
					return ""
				}
				return g.mgr.ID
			}
		}
		return "no group"
	}
	live := mgr("live", "friday", "idle", "2026-12-01T10:00:00Z")
	dead := mgr("dead", "jarvis", "destroyed", "2026-11-28T01:09:00Z")
	if got := pick(pack([]authapi.ThreadSummary{live}, []authapi.ThreadSummary{dead}, true)); got != "live" {
		t.Errorf("a destroyed manager later in pack order: got %q, want live", got)
	}
	// Seen from jarvis, the dead one is local; it still isn't the manager.
	if got := pick(pack([]authapi.ThreadSummary{live}, []authapi.ThreadSummary{dead}, false)); got != "live" {
		t.Errorf("a destroyed local manager: got %q, want live", got)
	}
	// Two live managers for one project id (repo ids are shared across the pack): this
	// authority's, then the newest, never pack order.
	other := mgr("other", "jarvis", "idle", "2026-12-01T11:00:00Z")
	if got := pick(pack([]authapi.ThreadSummary{live}, []authapi.ThreadSummary{other}, true)); got != "live" {
		t.Errorf("local vs remote: got %q, want live (local)", got)
	}
	remoteOld, remoteNew := mgr("old", "friday", "idle", "2026-11-01T00:00:00Z"), mgr("new", "jarvis", "idle", "2026-12-01T00:00:00Z")
	p := authapi.Pack{Authorities: []authapi.AuthorityInfo{{Name: "local", Local: true}, {Name: "friday", Threads: []authapi.ThreadSummary{remoteOld}}, {Name: "jarvis", Threads: []authapi.ThreadSummary{remoteNew}}}}
	if got := pick(p); got != "new" {
		t.Errorf("two remote managers: got %q, want the newest", got)
	}
	// Only a dead manager: the project has none, so the TUI offers to start one.
	if got := pick(pack(nil, []authapi.ThreadSummary{dead}, true)); got != "" {
		t.Errorf("only a destroyed manager: got %q, want none", got)
	}
}

// rux agent PROJECT follows the project's manager when it's replaced while open.
func TestChatFollowsAReplacedManager(t *testing.T) {
	m := newChat(NewClient("http://127.0.0.1:1"), Target{Project: "r-x"}, Options{Logo: logo})
	m.havePack = true
	m.pack = authapi.Pack{Authorities: []authapi.AuthorityInfo{{Name: "jarvis", Local: true, Threads: []authapi.ThreadSummary{
		{ID: "old", Project: "r-x", Kind: "manager", Status: "idle", Authority: "jarvis"}}}}}
	m.liveTarget() // sanity: resolves without a client
	m.thread = "old"
	m.pack.Authorities[0].Threads[0].Status = "destroyed"
	m.pack.Authorities = append(m.pack.Authorities, authapi.AuthorityInfo{Name: "friday", Threads: []authapi.ThreadSummary{
		{ID: "new", Project: "r-x", Kind: "manager", Status: "idle", Authority: "friday"}}})
	if next := m.liveTarget(); next == nil || next.ID != "new" {
		t.Fatalf("live target: %+v", next)
	}
	if cmd := m.resolve(); cmd == nil || m.thread != "new" {
		t.Fatalf("after the manager was replaced, thread = %q (cmd %v), want new", m.thread, cmd != nil)
	}
}
