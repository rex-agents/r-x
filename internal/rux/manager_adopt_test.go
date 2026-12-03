package rux

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A project has one manager: a new one takes over the live workers of the managers it replaced
// (here or at startup), and a wake-up for a replaced manager goes to the current one instead of
// being dropped. Archived workers, other projects' and other authorities' keep their parent.
func TestManagerAdoptsWorkers(t *testing.T) {
	s, _, _ := testServer(t)
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	add := func(id, kind, project, status, parent, parentAuth string, archived bool, created time.Time) *thread {
		th, err := openThread(filepath.Join(s.dataDir, "threads", id), &threadMeta{ID: id, Token: id + "-tok", Status: status, Kind: kind,
			Project: project, Parent: parent, ParentAuthority: parentAuth, Archived: archived, Backend: "rox", Created: created})
		if err != nil {
			t.Fatal(err)
		}
		s.threads[id] = th
		return th
	}
	add("m-old", "manager", "p", "destroyed", "", "", false, base)
	live := add("w-live", "", "p", "running", "m-old", "", false, base.Add(time.Hour))
	arch := add("w-arch", "", "p", "destroyed", "m-old", "", true, base.Add(time.Hour))
	remote := add("w-remote", "", "p", "idle", "m-old", "friday", false, base.Add(time.Hour))
	other := add("w-other", "", "q", "idle", "m-q", "", false, base.Add(time.Hour))
	cur := add("m-new", "manager", "p", "idle", "", "", false, base.Add(2*time.Hour))

	// Before adoption, a wake-up for the replaced manager reaches the current one.
	s.wake("m-old", wakePrefix+"worker w-live finished")
	cur.mu.Lock()
	n := len(cur.outbox)
	cur.mu.Unlock()
	if n != 1 || !strings.Contains(cur.outbox[0].Msg.Text, "w-live finished") {
		t.Fatalf("the current manager's outbox: %+v", cur.outbox)
	}

	s.adoptAllWorkers()
	for th, want := range map[*thread]string{live: "m-new", arch: "m-old", remote: "m-old", other: "m-q"} {
		if th.meta.Parent != want {
			t.Errorf("%s's parent %q, want %q", th.meta.ID, th.meta.Parent, want)
		}
	}
	// Saved: a restart keeps it.
	re, err := openThread(live.dir, nil)
	if err != nil || re.meta.Parent != "m-new" {
		t.Fatalf("reloaded parent %q (%v)", re.meta.Parent, err)
	}
}
