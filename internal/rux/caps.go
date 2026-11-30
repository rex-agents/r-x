package rux

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rox"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// An authority's capabilities are the kinds of guest (zone.go) it can run right now: the
// runtimes and engines installed and working on its machine, and "host" (a thread's runner
// as a plain process, which always works). They're checked at startup, every capsEvery,
// and on demand (POST /api/capabilities), reported to the pack in the host info, and used
// to pick where a zoned project's thread goes and which kind of guest it gets.

const capsEvery = 10 * time.Minute

// capsState is the latest check. Kinds is nil until the first one finishes, which callers
// treat as "unknown": anything goes, as before capabilities existed.
type capsState struct {
	mu      sync.Mutex
	kinds   []string
	missing map[string]string // kind → why it isn't available
	checked time.Time
	running chan struct{} // closed when the check in progress finishes
}

// capProbe runs a command for a capability check; tests replace it.
var capProbe = func(timeout time.Duration, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Run()
}

// capProxmox checks rox's config reaches a Proxmox node that can run backend's guests; tests replace it.
var capProxmox = func(backend string) error { return rox.ProxmoxReady("", backend, 15*time.Second) }

// capLookPath finds a CLI; tests replace it.
var capLookPath = exec.LookPath

// capGOOS and capGOARCH are the machine's, swapped in tests.
var capGOOS, capGOARCH = runtime.GOOS, runtime.GOARCH

// detectCaps checks every kind of guest. tailnet says whether this host is on Tailscale,
// which cloud guests need to reach rux.
func detectCaps(tailnet bool) (kinds []string, missing map[string]string) {
	missing = map[string]string{}
	have := map[string]bool{"host": true}
	var wg sync.WaitGroup
	var mu sync.Mutex
	check := func(ks []string, f func() string) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			why := f()
			mu.Lock()
			defer mu.Unlock()
			for _, k := range ks {
				if why == "" {
					have[k] = true
				} else {
					missing[k] = why
				}
			}
		}()
	}
	mac := capGOOS == "darwin"
	check([]string{"macos", "linux"}, func() string {
		switch {
		case !mac || capGOARCH != "arm64":
			return "Tart VMs need an Apple Silicon Mac"
		case capWhich("tart") == "":
			return "tart isn't installed"
		case capProbe(20*time.Second, "tart", "list") != nil:
			return "tart list failed"
		}
		return ""
	})
	check([]string{"container:apple"}, func() string {
		switch {
		case !mac || capGOARCH != "arm64":
			return "Apple's container needs an Apple Silicon Mac"
		case capWhich("container") == "":
			return "Apple's container CLI isn't installed"
		case capProbe(20*time.Second, "container", "--version") != nil:
			return "container --version failed"
		}
		return ""
	})
	for _, eng := range []string{"docker", "podman"} {
		check([]string{"container:" + eng}, func() string {
			if capWhich(eng) == "" {
				return eng + " isn't installed"
			}
			if capProbe(20*time.Second, eng, "info") != nil {
				return eng + " isn't running (" + eng + " info failed)"
			}
			return ""
		})
	}
	check([]string{"fly"}, func() string {
		cli := cmpOr(capWhich("fly"), capWhich("flyctl"))
		switch {
		case cli == "":
			return "the Fly.io CLI isn't installed"
		case !tailnet:
			return "Fly.io guests reach rux over Tailscale, which isn't running here"
		case os.Getenv("FLY_API_TOKEN") == "" && capProbe(30*time.Second, cli, "auth", "whoami") != nil:
			return "not signed in to Fly.io (fly auth login)"
		}
		return ""
	})
	for _, backend := range []string{"proxmox", "proxmox-vm"} {
		check([]string{backend}, func() string {
			switch {
			case capWhich("ssh-keyscan") == "":
				return "ssh-keyscan isn't installed"
			case !tailnet:
				return "Proxmox guests reach rux over Tailscale, which isn't running here"
			}
			if err := capProxmox(backend); err != nil {
				return "the Proxmox node isn't ready: " + err.Error()
			}
			return ""
		})
	}
	// rox installs and reaches Windows guests, but a thread's runner in one is a prototype that
	// hasn't run on Windows: see docs/research/windows-guests.md. Until it has, rux offers the
	// runtime only to an authority started with RUX_EXPERIMENTAL_WINDOWS=1.
	check([]string{windowsRuntime}, func() string {
		switch {
		case os.Getenv("RUX_EXPERIMENTAL_WINDOWS") != "1":
			return "rux threads in Windows guests are experimental; start rux serve with RUX_EXPERIMENTAL_WINDOWS=1 to try them (see docs/research/windows-guests.md)"
		case capWhich("ssh-keyscan") == "":
			return "ssh-keyscan isn't installed"
		case !tailnet:
			return "Proxmox guests reach rux over Tailscale, which isn't running here"
		}
		if err := capProxmox(windowsRuntime); err != nil {
			return "the Proxmox node isn't ready: " + err.Error()
		}
		return ""
	})
	check([]string{"railway"}, func() string {
		cli := capWhich("railway")
		switch {
		case cli == "":
			return "the Railway CLI isn't installed"
		case !tailnet:
			return "Railway guests reach rux over Tailscale, which isn't running here"
		case os.Getenv("RAILWAY_TOKEN") == "" && os.Getenv("RAILWAY_API_TOKEN") == "" && capProbe(30*time.Second, cli, "whoami") != nil:
			return "not signed in to Railway (railway login)"
		}
		return ""
	})
	wg.Wait()
	for _, k := range allKinds {
		if have[k] {
			kinds = append(kinds, k)
		}
	}
	return kinds, missing
}

func capWhich(name string) string {
	p, err := capLookPath(name)
	if err != nil {
		return ""
	}
	return p
}

// refreshCaps checks the machine again, waiting for a check already running instead of
// starting a second.
func (s *server) refreshCaps() {
	c := &s.caps
	c.mu.Lock()
	if c.running != nil {
		ch := c.running
		c.mu.Unlock()
		<-ch
		return
	}
	ch := make(chan struct{})
	c.running = ch
	c.mu.Unlock()
	kinds, missing := detectCapsFn(hostTailnetName() != "")
	c.mu.Lock()
	c.kinds, c.missing, c.checked, c.running = kinds, missing, time.Now(), nil
	c.mu.Unlock()
	close(ch)
}

// detectCapsFn is detectCaps, swapped in tests.
var detectCapsFn = detectCaps

func (s *server) capsLoop() {
	for {
		s.refreshCaps()
		time.Sleep(capsEvery)
	}
}

// capKinds is the latest check's kinds; nil before the first check.
func (s *server) capKinds() []string {
	s.caps.mu.Lock()
	defer s.caps.mu.Unlock()
	return slices.Clone(s.caps.kinds)
}

func (s *server) capsInfo() authapi.Capabilities {
	c := &s.caps
	c.mu.Lock()
	defer c.mu.Unlock()
	out := authapi.Capabilities{Authority: s.authName(), Kinds: slices.Clone(c.kinds), Missing: map[string]string{}, Checking: c.running != nil}
	for k, v := range c.missing {
		out.Missing[k] = v
	}
	if !c.checked.IsZero() {
		out.Checked = c.checked.UTC().Format(time.RFC3339)
	}
	if out.Kinds == nil {
		out.Kinds = []string{}
	}
	return out
}

// handleCapabilities is GET /api/capabilities: what this authority can run, and why not the rest.
func (s *server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	writeJSONResp(w, 200, s.capsInfo())
}

// handleCapabilitiesRefresh is POST /api/capabilities: check again now, and return the result.
func (s *server) handleCapabilitiesRefresh(w http.ResponseWriter, r *http.Request) {
	s.refreshCaps()
	writeJSONResp(w, 200, s.capsInfo())
}

// capsText is kinds for a message.
func capsText(kinds []string) string {
	if len(kinds) == 0 {
		return "nothing"
	}
	return strings.Join(kinds, ", ")
}
