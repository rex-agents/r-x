package rux

import (
	"testing"
	"time"
)

// settingsMsg runs under a thread's lock, so it must not take s.mu: summaryOf holds s.mu while
// locking each thread, and the other order deadlocked the whole server.
func TestSettingsMsgTakesNoServerLock(t *testing.T) {
	s := &server{projects: map[string]*project{}}
	s.mu.Lock()
	defer s.mu.Unlock()
	done := make(chan wireMsg, 1)
	go func() {
		done <- s.settingsMsg(&threadMeta{Engine: "harness", Model: "omlx/x", Project: "p"}, projectSettings{"Proj", "notes"})
	}()
	select {
	case m := <-done:
		if m.Info["project"] != "Proj" || m.Info["notes"] != "notes" {
			t.Fatalf("info = %v", m.Info)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("settingsMsg blocked on the server's lock")
	}
}
