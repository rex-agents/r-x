package rux

import (
	"fmt"
	"net/http"
	"os/exec"
	"time"
)

// Delivery: the server sends each queued message (outbox.go) on a connection, and again every
// resendAfter until the runner acks it, so a message the runner couldn't store isn't lost on a
// live connection. A runner that can't store one says so (a nack with the error), which the
// thread shows. After resendTries sends without an ack the thread is marked: its messages
// aren't being delivered (Health.Undelivered), until they are.

var resendAfter = 30 * time.Second

const resendTries = 5

// noteSentLocked counts a send of a queued message. Hold t.mu.
func (t *thread) noteSentLocked(id string) {
	if t.store.tries == nil {
		t.store.tries = map[string]int{}
	}
	t.store.tries[id]++
	if t.store.tries[id] == resendTries {
		why := ""
		if t.store.nack != "" {
			why = ": " + t.store.nack
		}
		t.appendLocked("rux", 0, ruxEv("rux_undelivered", "id", id, "text",
			fmt.Sprintf("a message hasn't been delivered after %d tries%s. It's kept and sent again; restarting the guest may help", resendTries, why)))
	}
	t.countUndeliveredLocked()
}

// forgetSentLocked drops an acked message's count. Hold t.mu.
func (t *thread) forgetSentLocked(id string) {
	if _, ok := t.store.tries[id]; !ok {
		return
	}
	delete(t.store.tries, id)
	if len(t.store.tries) == 0 {
		t.store.nack = ""
	}
	t.countUndeliveredLocked()
}

func (t *thread) countUndeliveredLocked() {
	n := 0
	for _, c := range t.store.tries {
		if c >= resendTries {
			n++
		}
	}
	if n != t.store.undelivered {
		t.store.undelivered = n
		t.healthEventLocked()
	}
}

// noteNackLocked records a runner's refusal of a message: the thread shows the reason, once
// per reason. Hold t.mu.
func (t *thread) noteNackLocked(id, why string) {
	why = clipText(why, 500)
	if why == t.store.nack {
		return
	}
	t.store.nack = why
	t.appendLocked("rux", 0, ruxEv("rux_error", "text", "the runner couldn't take a message ("+why+"); it will be sent again"))
}

// noteRunnerHealthLocked takes a runner's health report. Hold t.mu.
func (t *thread) noteRunnerHealthLocked(info map[string]string) {
	t.store.runner = parseRunnerHealth(info)
	t.healthEventLocked()
}

// handleRestartGuest is POST /api/threads/{id}/restart: stop the thread's guest and start it
// again, with its runner. It's the way out of a guest whose disk went read-only (a full host
// disk, say), once there's space again.
func (s *server) handleRestartGuest(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	m := t.view()
	switch {
	case s.backend != "rox" || m.Guest == "":
		httpErr(w, 409, "this thread has no guest to restart")
		return
	case m.SharedGuest:
		httpErr(w, 409, "this thread runs in a guest rux didn't start (or its task's), so rux doesn't restart it")
		return
	}
	switch m.Status {
	case "starting":
		// A runner that never connected (the guest couldn't download it, say) leaves the thread
		// starting for good; once the connect wait is over, restarting is the way out.
		if !s.stuckStarting(t) {
			httpErr(w, 409, "the thread is starting; if its runner hasn't connected in "+time.Duration(connectWait.Load()).String()+", restart it then")
			return
		}
	case "provisioning", "destroying", "destroyed", "sleeping", "waking", "lost":
		httpErr(w, 409, "the thread is "+m.Status)
		return
	}
	if err := s.diskAllowsWork(); err != nil {
		httpErr(w, 507, err.Error())
		return
	}
	go s.restartGuest(t, m.Guest)
	writeJSONResp(w, 202, map[string]bool{"ok": true})
}

// restartGuest stops t's guest (dropping its runner's connection) and wakes it.
// stuckStarting reports whether a starting thread's runner has had its connect wait and still
// isn't connected: since it went to starting, or since this authority started when that was
// before (the time isn't stored).
func (s *server) stuckStarting(t *thread) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.meta.Connected || t.meta.Status != "starting" {
		return false
	}
	since := t.startingAt
	if since.IsZero() {
		since = s.started
	}
	return time.Since(since) >= time.Duration(connectWait.Load())
}

func (s *server) restartGuest(t *thread, guest string) {
	t.mu.Lock()
	if t.cancel != nil {
		t.cancel()
	}
	t.setStatusLocked("sleeping")
	t.mu.Unlock()
	t.event(ruxEv("rux_sleep", "text", "restarting guest "+guest))
	out, err := exec.Command(s.roxBin, "stop", guest).CombinedOutput()
	t.mu.Lock()
	if t.meta.Status != "sleeping" {
		t.mu.Unlock()
		return
	}
	if err != nil && guestGone(string(out)) {
		t.markLostLocked()
		t.mu.Unlock()
		return
	}
	if err != nil { // it may be stopped already; starting it says more
		t.appendLocked("rux", 0, ruxEv("rux_error", "text", "stopping the guest: "+outputLine(string(out), err)))
	}
	t.store.runner = runnerHealth{} // the next runner reports afresh
	t.setStatusLocked("asleep")
	t.mu.Unlock()
	s.wakeIfAsleep(t)
}
