package rux

// Host-sim reviews (docs/rux/actions.md#ios-sim): the ios-sim action runs a guest's iOS app in
// this Mac's own iOS Simulator and shows it as a sim review, without the thread leaving its
// guest. Only the review's upstream is the Mac: this machine's rox-simd (simdAddr), limited to the
// one simulator device the action made for the thread. Auth, links, the owner's approval of
// notes and the device page's input limits are the same as any sim review's.
//
// Only an action run can start one, by calling back on loopback with its run token
// (handleHostSim). The token is in the run's environment on the host and nowhere else, works only
// while the run lasts, and names the run's own thread, so a guest can't start a host-sim review,
// nor point one at another thread or another device.

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// hostCallbackURL is where actions running on this machine reach the authority: the runner
// listener on loopback.
func (s *server) hostCallbackURL() string {
	_, port, _ := net.SplitHostPort(s.advertise)
	return "http://" + net.JoinHostPort("127.0.0.1", cmpOr(port, "7701"))
}

// simdAddr is this Mac's own rox-simd, which host-sim reviews show.
func (s *server) simdAddr() string {
	if s.reviews != nil && s.reviews.simdAddr != "" {
		return s.reviews.simdAddr
	}
	return "127.0.0.1:7790"
}

// handleHostSim is POST /tools/runs/{run}/host-sim {action: start|stop, device, device_name,
// title}, from an ios-sim run on this machine: start (or update) its thread's host-sim review of
// the simulator device, or stop the thread's host-sim reviews (which deletes their devices).
func (s *server) handleHostSim(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	s.tools.mu.Lock()
	run := s.tools.runs[r.PathValue("run")]
	s.tools.mu.Unlock()
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if run == nil || run.token == "" || subtle.ConstantTimeCompare([]byte(tok), []byte(run.token)) != 1 || run.Tool != iosSimTool {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	run.mu.Lock()
	ended := run.ended
	run.mu.Unlock()
	if ended {
		http.Error(w, "forbidden: the run has ended", http.StatusForbidden)
		return
	}
	t := s.get(run.Thread)
	if t == nil || t.view().Status == "destroyed" || t.view().Status == "destroying" {
		http.Error(w, "the run's thread is gone", http.StatusGone)
		return
	}
	if s.reviews == nil {
		http.Error(w, "the review host is off on this authority (rux serve --review=false)", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		Action     string `json:"action"`
		Device     string `json:"device"`
		DeviceName string `json:"device_name"`
		Title      string `json:"title"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req); err != nil {
		http.Error(w, "bad JSON", http.StatusBadRequest)
		return
	}
	switch req.Action {
	case "start":
		if !udidRe.MatchString(req.Device) {
			http.Error(w, "device must be the simulator's udid", http.StatusBadRequest)
			return
		}
		v, err := s.reviews.startHostSim(t, req.Device, clipText(strings.TrimSpace(req.DeviceName), 80), clipText(strings.TrimSpace(req.Title), 120))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSONResp(w, http.StatusCreated, v)
	case "stop":
		writeJSONResp(w, 200, map[string]any{"stopped": s.reviews.stopHostSims(t)})
	default:
		http.Error(w, "action must be start or stop", http.StatusBadRequest)
	}
}

// startHostSim starts or updates thread t's review of simulator udid on this Mac's rox-simd. A
// thread has one: an earlier host-sim review of another device is stopped (deleting it).
func (h *reviewHub) startHostSim(t *thread, udid, name, title string) (reviewView, error) {
	h.mu.Lock()
	var old []string
	for _, r := range h.recs {
		if r.Thread == t.meta.ID && r.Placement == placementHostSim && !r.Stopped && r.Device != udid {
			old = append(old, r.ID)
		}
	}
	h.mu.Unlock()
	for _, id := range old {
		h.stop(t, id)
	}
	return h.startReviewAt(t, placementHostSim, "", addrPort(h.simdAddr), "/", title, &simTarget{udid: udid, name: name})
}

// stopHostSims stops thread t's host-sim reviews, deleting their simulator devices. Archiving
// or destroying the thread does it too. It returns the reviews it stopped.
func (h *reviewHub) stopHostSims(t *thread) []string {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	var ids []string
	for _, r := range h.recs {
		if r.Thread == t.meta.ID && r.Placement == placementHostSim && !r.Stopped {
			ids = append(ids, r.ID)
		}
	}
	h.mu.Unlock()
	for _, id := range ids {
		if err := h.stop(t, id); err != nil {
			log.Printf("review %s: %v", id, err)
		}
	}
	return ids
}

// deleteSimDevice shuts down and deletes a simulator device on this Mac.
func deleteSimDevice(udid string) error {
	if !udidRe.MatchString(udid) {
		return errors.New("bad udid")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	exec.CommandContext(ctx, "xcrun", "simctl", "shutdown", udid).Run()
	out, err := exec.CommandContext(ctx, "xcrun", "simctl", "delete", udid).CombinedOutput()
	if err != nil && !strings.Contains(string(out), "Invalid device") {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
