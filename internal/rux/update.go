package rux

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/selfupdate"
)

// Update checks: every authority asks GitHub for the latest r-x release when it starts and
// every 6–12 hours after (a random time in that window, so a pack's members don't ask
// together), and reports what it found in its host info (HostInfo.Update), which reaches the
// leader in the quorum report and every client in /api/pack. The answer and its ETag are
// cached in ~/.rux/release-check.json, so a restart doesn't ask again and an unchanged answer
// costs nothing against GitHub's rate limit. Offline, the last answer stands and nothing is
// logged. RUX_NO_UPDATE_CHECK=1, or "update_check": false in authority.json, turns it off.
// See docs/rux/updates.md.

const (
	updateEvery  = 6 * time.Hour
	updateJitter = 6 * time.Hour
	// updateStartAge: a check younger than this, cached by an earlier run, stands at startup.
	updateStartAge = time.Hour
)

type updateState struct {
	mu      sync.Mutex
	status  *authapi.UpdateStatus
	install *selfupdate.Install
	checker *selfupdate.Checker
}

// updateChecksOff reports whether update checks are turned off on this authority.
func (s *server) updateChecksOff() bool {
	if selfupdate.ChecksDisabled() {
		return true
	}
	c := loadAuthorityConfig(s.dataDir)
	return c.UpdateCheck != nil && !*c.UpdateCheck
}

// updateDetectFn works out how rux was installed; swapped in tests.
var updateDetectFn = func() selfupdate.Install { return selfupdate.Detect(Version) }

func (s *server) updateInit() {
	u := &s.update
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.install == nil {
		in := updateDetectFn()
		u.install = &in
	}
	if u.checker == nil {
		u.checker = &selfupdate.Checker{CachePath: selfupdate.DefaultCachePath(s.dataDir), UserAgent: "r-x/" + Version}
	}
}

// refreshUpdate sets the status from the cache, or asks GitHub when the cache is older than
// maxAge (0: always ask, unless rate limited).
func (s *server) refreshUpdate(ctx context.Context, maxAge time.Duration, ask bool) *authapi.UpdateStatus {
	s.updateInit()
	u := &s.update
	u.mu.Lock()
	in, checker := *u.install, u.checker
	u.mu.Unlock()
	var rel selfupdate.Release
	var err error
	off := s.updateChecksOff()
	switch {
	case in.Method == selfupdate.MethodDev:
		// Nothing to compare a development build against.
	case off || !ask:
		rel, err = checker.Cached()
	default:
		rel, err = checker.Latest(ctx, maxAge)
	}
	st := selfupdate.StatusFor(Version, in.Method, rel, err)
	out := &authapi.UpdateStatus{Current: st.Current, Latest: st.Latest, Available: st.Available, Method: string(st.Method),
		Command: st.Command, URL: st.URL, Error: st.Error, Disabled: off}
	if !st.Checked.IsZero() {
		out.Checked = st.Checked.UTC().Format(time.RFC3339)
	}
	if off {
		// Checks are off: no stale nag from an old cache either.
		out.Available, out.Command, out.Error = false, "", ""
	}
	u.mu.Lock()
	prev := u.status
	u.status = out
	u.mu.Unlock()
	if out.Available && (prev == nil || prev.Latest != out.Latest) {
		log.Printf("r-x %s is out (this authority runs %s). Update with: %s", out.Latest, out.Current, out.Command)
	}
	return out
}

// updateStatus is the latest status, for HostInfo; nil until the first look at the cache.
func (s *server) updateStatus() *authapi.UpdateStatus {
	s.update.mu.Lock()
	defer s.update.mu.Unlock()
	if s.update.status == nil {
		return nil
	}
	st := *s.update.status
	return &st
}

// updateLoop checks at startup, then every 6–12 hours.
func (s *server) updateLoop() {
	s.refreshUpdate(context.Background(), 0, false) // the cached answer, at once
	time.Sleep(5 * time.Second)                     // let startup settle first
	ctx := context.Background()
	s.refreshUpdate(ctx, updateStartAge, true)
	for {
		time.Sleep(updateEvery + rand.N(updateJitter))
		// A little under updateEvery, so a check `rux update --check` made recently counts.
		s.refreshUpdate(ctx, updateEvery-time.Hour, true)
	}
}

// handleUpdate is GET /api/update: this authority's version and update status, from the
// last check. POST /api/update checks GitHub now (unless checks are off) and returns it.
func (s *server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var st *authapi.UpdateStatus
	if r.Method == http.MethodPost {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		st = s.refreshUpdate(ctx, 0, true)
	} else if st = s.updateStatus(); st == nil {
		st = s.refreshUpdate(r.Context(), 0, false)
	}
	writeJSONResp(w, 200, st)
}

// updateJSON is st for the quorum report, which carries it opaquely.
func updateJSON(st *authapi.UpdateStatus) json.RawMessage {
	if st == nil {
		return nil
	}
	b, _ := json.Marshal(st)
	return b
}

// updateRow is a host card's line about its r-x version in the monitor: the update and the
// command for it on that host, or the version it runs. nil for an authority too old to say.
func updateRow(u *authapi.UpdateStatus, now time.Time) any {
	if u == nil {
		return nil
	}
	if u.Available {
		text := fmt.Sprintf("r-x %s → **%s** · run `%s` on this host", u.Current, u.Latest, u.Command)
		if u.URL != "" {
			text += fmt.Sprintf(" · [release notes](%s)", u.URL)
		}
		return el("Stack", P{"direction": "horizontal", "gap": 1, "wrap": true, "align": "center"},
			el("Badge", P{"text": "update", "tone": "warn"}), el("Text", P{"text": text}))
	}
	text := "r-x " + u.Current
	switch {
	case u.Method == string(selfupdate.MethodDev):
		text += " · development build"
	case u.Disabled:
		text += " · update checks off"
	case u.Latest != "":
		text += " · up to date"
		if t, err := time.Parse(time.RFC3339, u.Checked); err == nil {
			text += " · checked " + monUptime(now.Sub(t)) + " ago"
		}
	case u.Error != "":
		text += " · couldn't check for updates"
	}
	return el("Text", P{"text": text, "tone": "faint"})
}
