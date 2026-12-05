package authtui

import (
	"testing"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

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
