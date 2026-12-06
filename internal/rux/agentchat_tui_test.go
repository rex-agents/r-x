package rux

import (
	"testing"

	"github.com/rex-agents/r-x/internal/rux/authtui"
)

// rux agent opens the terminal UI on the lead, a thread or a manager's thread; a sub-agent, or a
// manager with no thread yet, stays with the classic chat.
func TestTUIThreadOf(t *testing.T) {
	th := func(id, kind, project, status string) threadView {
		var v threadView
		v.ID, v.Kind, v.Project, v.Status = id, kind, project, status
		return v
	}
	ts := []threadView{
		th("old-mgr", "manager", "web", "archived"),
		th("mgr", "manager", "web", "idle"),
		th("w1", "", "web", "running"),
	}
	for _, c := range []struct {
		tg   authtui.Target
		want string
	}{
		{authtui.Target{Lead: true}, "lead"},
		{authtui.Target{Thread: "w1"}, "w1"},
		{authtui.Target{Thread: "w1", Sub: "s1"}, ""},
		{authtui.Target{Project: "web"}, "mgr"},
		{authtui.Target{Project: "api"}, ""},
	} {
		if got := tuiThreadOf(c.tg, ts); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.tg, got, c.want)
		}
	}
}
