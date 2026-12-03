package rux

import (
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Where a thread runs: a new guest from one of rox's runtimes, or an existing rox guest.
//
// Local runtimes (Apple container, Tart VMs) reach the runner listener on the host's own
// network. Fly.io, Railway and Proxmox guests reach it over the tailnet, so rux starts them with
// Tailscale and tells their runner the host's tailnet name.

var runtimes = map[string]bool{"container": true, "linux": true, "macos": true, "proxmox": true, "proxmox-vm": true, "fly": true, "railway": true}

var guestNameOK = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// remoteRuntime guests run off this machine and reach rux over the tailnet: Fly.io and Railway,
// and Proxmox VE guests (an LXC container or a VM on a node rox drives through its API).
func remoteRuntime(r string) bool {
	return r == "fly" || r == "railway" || r == "proxmox" || r == "proxmox-vm"
}

// Tailnet ranges, which guests on Fly or Railway connect from.
var tailnetCIDRs = []string{"100.64.0.0/10", "fd7a:115c:a1e0::/48"}

var (
	tailnetOnce sync.Once
	tailnetName string
)

// hostTailnetName is this Mac's MagicDNS name, or "" without Tailscale.
func hostTailnetName() string {
	tailnetOnce.Do(func() {
		var st struct {
			Self struct {
				DNSName      string
				TailscaleIPs []string
			}
		}
		if runJSON(5*time.Second, &st, tailscaleBin(), "status", "--json") != nil {
			return
		}
		tailnetName = strings.TrimSuffix(st.Self.DNSName, ".")
		if tailnetName == "" && len(st.Self.TailscaleIPs) > 0 {
			tailnetName = st.Self.TailscaleIPs[0]
		}
	})
	return tailnetName
}

// advertiseFor is the host:port a guest of runtime uses to reach the runner listener: the
// tailnet name for remote runtimes; for Tart's, the host's vmnet address (their runners try
// their default gateway first; see guestnet.go); else --advertise or Apple container's gateway.
func (s *server) advertiseFor(runtime string) string {
	_, port, _ := net.SplitHostPort(s.advertise)
	if remoteRuntime(runtime) {
		if name := hostTailnetName(); name != "" {
			return net.JoinHostPort(name, port)
		}
	}
	if tartRuntime(runtime) && s.nets != nil && !s.nets.fixedAddr {
		if ip := s.nets.tartAddr(); ip != "" {
			return net.JoinHostPort(ip, port)
		}
	}
	return s.advertise
}

// allowTailnet lets guests on the tailnet reach the runner listener. Every request
// there still needs its thread's token, except the runner binary download.
func (s *server) allowTailnet() {
	if hostTailnetName() == "" {
		return
	}
	for _, c := range tailnetCIDRs {
		if _, n, err := net.ParseCIDR(c); err == nil {
			s.guestNets = append(s.guestNets, n)
		}
	}
}

// provisionShared runs a thread's runner in an existing guest, in a folder of its own.
func (s *server) provisionShared(t *thread, m threadMeta) {
	fail := func(text string) {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.appendLocked("rux", 0, ruxEv("rux_error", "text", text))
		t.setStatusLocked("failed")
	}
	t.event(ruxEv("rux_guest", "name", m.Guest))
	var record struct {
		Phase   string `json:"phase"`
		Backend string `json:"backend"`
		Engine  string `json:"engine"`
	}
	if err := runJSON(30*time.Second, &record, s.roxBin, "inspect", m.Guest, "--json"); err != nil {
		fail(fmt.Sprintf("couldn't find guest %s: %v", m.Guest, err))
		return
	}
	if m.GuestKind == "" {
		t.mu.Lock()
		t.meta.GuestKind = guestKind(record.Backend, record.Engine)
		t.saveMeta()
		t.mu.Unlock()
	}
	if record.Phase != "ready" {
		if err := s.runLogged(t, s.roxBin, []string{"start", m.Guest}, nil); err != nil {
			fail(fmt.Sprintf("couldn't start guest %s: %v", m.Guest, err))
			return
		}
	}
	agent, agentName := s.agentOf(m.Model), "Claude Code"
	if agent == "codex" {
		agentName = "Codex"
	}
	agentBin := "command -v " + agent
	if m.Engine == "harness" {
		agentBin = "true" // rux's own loop, in the runner's binary
	}
	if out, err := exec.Command(s.roxBin, "exec", m.Guest, "--", "sh", "-lc", agentBin).CombinedOutput(); err != nil {
		if m.Placement != "shared" || m.Engine == "harness" {
			fail(fmt.Sprintf("%s has no %s (%s). Pick a guest started with agents %s, or start a new one.",
				m.Guest, agentName, outputLine(string(out), err), agent))
			return
		}
		// A task's agent whose engine the task's guest lacks: install it there, as rox would.
		if err := s.installAgentCLI(t, m.Guest, agent); err != nil {
			fail(fmt.Sprintf("the task's guest %s has no %s, and installing it failed: %v. Start the agent with workspace own-guest instead.", m.Guest, agentName, err))
			return
		}
	}
	if m.Repo != "" && m.LocalDir == "" && m.Placement != "shared" { // a task's checkout already ran its .rox.sh
		// A branch with .rox.json or .rox.sh is added the way rox add adds it, in a folder of
		// the thread's own; its .rox.sh runs there. The guest already has its agent.
		if files := s.threadRoxFiles(t, m); files.found() {
			name := "rux-" + m.ID
			add := []string{"add", m.Guest, "--project", name, "--repo", m.Repo, "--clone-here", "--hook-output", "--no-git-agent", "--no-agents"}
			if m.Branch != "" {
				add = append(add, "--branch", m.Branch)
			}
			hookFail := false
			if err := s.runLogged(t, s.roxBin, add, func(line string) { hookFail = hookFail || hookFailed(line) }); err != nil {
				if hookFail {
					fail(hookFailure(m))
				} else {
					fail("rox add failed: " + err.Error())
				}
				return
			}
			m.Checkout = "$HOME/" + roxProjectID(name)
			t.mu.Lock()
			t.meta.Checkout = m.Checkout
			t.saveMeta()
			t.mu.Unlock()
		}
	}
	script := s.runnerScript(&m, record.Backend, runnerLog(&m))
	t.event(ruxEv("rux_setup", "text", "starting the runner in "+m.Guest))
	if out, err := exec.Command(s.roxBin, "exec", m.Guest, "--", "sh", "-c", script).CombinedOutput(); err != nil {
		fail("couldn't start the runner: " + outputLine(string(out), err))
		return
	}
	t.mu.Lock()
	if !t.meta.Connected {
		t.setStatusLocked("starting")
	}
	t.mu.Unlock()
	s.watchConnect(t)
}

// stopSharedRunner ends a thread's runner, and so its claude, leaving the guest running.
func (s *server) stopSharedRunner(t *thread) {
	m := t.view()
	if m.Guest == "" {
		return
	}
	pattern := "[r]ux-runner runner .*--thread " + m.ID + "( |$)"
	out, err := exec.Command(s.roxBin, "exec", m.Guest, "--", "pkill", "-f", pattern).CombinedOutput()
	if err != nil && !strings.Contains(err.Error(), "exit status 1") { // 1: nothing matched
		t.event(ruxEv("rux_error", "text", "couldn't stop the runner in "+m.Guest+": "+outputLine(string(out), err)))
		return
	}
	t.event(ruxEv("rux_setup", "text", "stopped this thread's runner; "+m.Guest+" keeps running"))
}
