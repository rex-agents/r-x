package rux

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

// A runner tells the server how its guest's disk is doing: a "health" message when it
// connects, every runnerHeartbeat, and as soon as a write fails. It carries the free space and
// size of the volume holding the runner's state, whether that volume is read-only, and the
// writes that are failing (the inbox, the event log). The server shows a problem on the thread
// (Health.Runner) with a way to restart the guest. A message the runner can't store is nacked
// with the error rather than left unanswered.

// runnerHeartbeat is how often a runner reports its guest's disk.
var runnerHeartbeat = time.Minute

// guestLowFree is the free space under which a guest's disk counts as nearly full.
const guestLowFree = 1 << 30

// errNoAck: a message with no id was taken into memory only; there's nothing to ack.
var errNoAck = errors.New("message has no id")

// runnerHealth is a runner's latest report.
type runnerHealth struct {
	Free, Total uint64
	ReadOnly    bool
	Err         string // the writes failing in the guest, "" if none
	At          time.Time
}

// problem says what's wrong, or "".
func (h runnerHealth) problem() string {
	var bits []string
	if h.ReadOnly {
		bits = append(bits, "the guest's disk is read-only")
	}
	if h.Err != "" && !(h.ReadOnly && strings.Contains(h.Err, "read-only") && !strings.Contains(h.Err, ";")) {
		bits = append(bits, h.Err) // a lone "read-only" failure says no more than the line above
	}
	if h.Total > 0 && h.Free < guestLowFree {
		bits = append(bits, "the guest has "+fmtBytes(int64(h.Free))+" free")
	}
	return strings.Join(bits, "; ")
}

func (h runnerHealth) info() map[string]string {
	m := map[string]string{"free": strconv.FormatUint(h.Free, 10), "total": strconv.FormatUint(h.Total, 10)}
	if h.ReadOnly {
		m["read_only"] = "1"
	}
	if h.Err != "" {
		m["error"] = h.Err
	}
	return m
}

func parseRunnerHealth(info map[string]string) runnerHealth {
	h := runnerHealth{ReadOnly: info["read_only"] == "1", Err: clipText(info["error"], 500), At: time.Now()}
	h.Free, _ = strconv.ParseUint(info["free"], 10, 64)
	h.Total, _ = strconv.ParseUint(info["total"], 10, 64)
	return h
}

// noteWrite records how a write to one of the runner's files went, and reports a change to
// the server at once.
func (r *runner) noteWrite(what string, err error) {
	if r.setWriteErr(what, err) {
		select {
		case r.healthKick <- struct{}{}:
		default:
		}
	}
}

// setWriteErr records a write's error (nil: it worked), and reports whether that changed.
func (r *runner) setWriteErr(what string, err error) bool {
	r.hmu.Lock()
	old := r.werr[what]
	if err != nil {
		if r.werr == nil {
			r.werr = map[string]string{}
		}
		r.werr[what] = "storing " + what + ": " + diskErrText(err)
	} else {
		delete(r.werr, what)
	}
	changed := old != r.werr[what]
	r.hmu.Unlock()
	return changed
}

// health reads the guest's disk where the runner keeps its state.
func (r *runner) health() runnerHealth {
	h := runnerHealth{At: time.Now()}
	var st syscall.Statfs_t
	if syscall.Statfs(r.stateDir, &st) == nil {
		h.Total, h.Free = st.Blocks*uint64(st.Bsize), st.Bavail*uint64(st.Bsize)
		h.ReadOnly = uint64(st.Flags)&1 != 0 // ST_RDONLY on Linux, MNT_RDONLY on macOS
	}
	// A probe catches a volume that refuses writes without the flag (an overlay over a
	// read-only disk); the fault seam stands in for it in tests.
	probe := filepath.Join(r.stateDir, ".write-probe")
	err := writeDurable(probe, nil, 0o600)
	if err == nil {
		os.Remove(probe)
	} else if errors.Is(err, syscall.EROFS) {
		h.ReadOnly, err = true, nil // reported as such
	}
	r.setWriteErr("files", err)
	r.hmu.Lock()
	var errs []string
	for _, e := range r.werr {
		errs = append(errs, e)
	}
	r.hmu.Unlock()
	sort.Strings(errs)
	h.Err = strings.Join(errs, "; ")
	return h
}

// heartbeat sends the guest's health on a connection: now, every runnerHeartbeat, and when a
// write starts or stops failing.
func (r *runner) heartbeat(ctx context.Context, c *websocket.Conn) {
	t := time.NewTicker(runnerHeartbeat)
	defer t.Stop()
	for {
		if writeJSON(ctx, c, wireMsg{T: "health", Info: r.health().info()}) != nil {
			return
		}
		select {
		case <-t.C:
		case <-r.healthKick:
		case <-ctx.Done():
			return
		}
	}
}
