package rux

import (
	"time"
)

// The watchdog finds threads whose status went stale: one that says running or idle while its
// runner is away (meta.json couldn't be saved when its guest stopped, say) would otherwise wait
// forever, since only asleep and lost threads take a message and wake. At startup, and every
// 2 minutes for threads whose runner has been away that long, it asks rox about their guests:
// a stopped guest makes the thread asleep (the next message starts it), a guest rox no longer
// has makes it lost (the next message starts a new one), and a running one is left alone (its
// runner may still connect). A message or /wake for such a thread asks at once.

// watchdogAfter is how long a runner is away before the watchdog asks about its guest.
var watchdogAfter = 2 * time.Minute

// staleStatus: statuses that mean a connected runner, wrong for a thread without one.
func staleStatus(st string) bool { return st == "running" || st == "idle" || st == "native" }

// watchable reports whether the watchdog may move t: a guest rux started, its runner away for
// at least away. Hold t.mu.
func (t *thread) watchableLocked(backend string, away time.Duration) bool {
	m := &t.meta
	if backend != "rox" || m.Backend != "rox" || m.Guest == "" || m.SharedGuest || t.send != nil || !staleStatus(m.Status) {
		return false
	}
	return t.store.away.IsZero() || time.Since(t.store.away) >= away
}

// roxGuestPhases is rox ls: each guest's phase (ready, stopped, …) by name.
func (s *server) roxGuestPhases() (map[string]string, error) {
	if s.guestPhases != nil {
		return s.guestPhases()
	}
	var out struct {
		Guests []roxGuest `json:"guests"`
	}
	if err := runJSON(30*time.Second, &out, s.roxBin, "ls", "--json", "--all-projects"); err != nil {
		return nil, err
	}
	m := make(map[string]string, len(out.Guests))
	for _, g := range out.Guests {
		m[g.Name] = g.Phase
	}
	return m, nil
}

// reconcileGuests moves stale threads whose runner has been away for at least away.
func (s *server) reconcileGuests(away time.Duration) {
	if s.backend != "rox" {
		return
	}
	var todo []*thread
	for _, t := range s.allThreads() {
		t.mu.Lock()
		if t.watchableLocked(s.backend, away) {
			todo = append(todo, t)
		}
		t.mu.Unlock()
	}
	if len(todo) == 0 {
		return
	}
	phases, err := s.roxGuestPhases()
	if err != nil {
		return // rox can't say: leave them as they are
	}
	for _, t := range todo {
		s.applyGuestPhase(t, phases, away)
	}
}

// applyGuestPhase moves t by its guest's phase, and returns its status after.
func (s *server) applyGuestPhase(t *thread, phases map[string]string, away time.Duration) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.watchableLocked(s.backend, away) {
		return t.meta.Status
	}
	phase, ok := phases[t.meta.Guest]
	switch {
	case !ok:
		t.markLostLocked()
	case phase == "stopped":
		t.appendLocked("rux", 0, ruxEv("rux_sleep", "text", "guest "+t.meta.Guest+" is stopped and its runner isn't connected, so the thread is asleep: the next message starts it"))
		t.setStatusLocked("asleep")
	}
	return t.meta.Status
}

// reconcileNow asks rox about t's guest now (a message or /wake for it), and starts it again:
// asleep, it wakes; lost, a new guest starts. With force, a guest that's running with no runner
// is started again too (rox start, then the runner). It reports whether it did any of these.
func (s *server) reconcileNow(t *thread, force bool) bool {
	phases, err := s.roxGuestPhases()
	if err != nil && !force {
		return false
	}
	st := t.view().Status
	if err == nil {
		st = s.applyGuestPhase(t, phases, 0)
		switch st {
		case "asleep":
			return s.wakeIfAsleep(t)
		case "lost":
			s.reprovision(t)
			return true
		}
	}
	if !force {
		return false
	}
	t.mu.Lock()
	ok := t.watchableLocked(s.backend, 0)
	if ok {
		t.setStatusLocked("asleep")
	}
	t.mu.Unlock()
	return ok && s.wakeIfAsleep(t)
}

// retryStorage tries again the writes that failed for any thread (storage.go).
func (s *server) retryStorage() {
	for _, t := range s.allThreads() {
		t.mu.Lock()
		t.retryStorageLocked()
		t.mu.Unlock()
	}
}
