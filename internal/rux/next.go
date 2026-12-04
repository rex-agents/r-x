package rux

// The next-generation web app (web/ in the repo, built into web/next) asks the host's agent CLI
// to compose its interface: a theme and workspaces made from the app's catalog of blocks. The app
// writes the system prompt (the catalog's rules) and validates whatever comes back, so this side
// only runs the agent, with no tools, and returns its text.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// composeAgent is an agent CLI on this machine that can compose the interface.
type composeAgent struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Path      string `json:"-"`
}

func composeAgents() []composeAgent {
	agents := []composeAgent{{ID: "claude", Name: "Claude Code"}, {ID: "codex", Name: "Codex"}}
	for i := range agents {
		if p, err := exec.LookPath(agents[i].ID); err == nil {
			agents[i].Available, agents[i].Path = true, p
		}
	}
	return agents
}

// handleNextAgents is GET /api/next/agents: the agent CLIs the setup screen can connect.
func (s *server) handleNextAgents(w http.ResponseWriter, r *http.Request) {
	writeJSONResp(w, 200, map[string]any{"agents": composeAgents()})
}

const (
	maxComposeBody = 512 << 10
	composeTimeout = 4 * time.Minute
)

// handleNextCompose is POST /api/next/compose {agent, system, prompt, model}: run the agent once
// with the app's system prompt and the user's request, and return what it wrote.
func (s *server) handleNextCompose(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Agent, System, Prompt, Model string
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxComposeBody)).Decode(&req); err != nil {
		httpErr(w, 400, "bad request: "+err.Error())
		return
	}
	if strings.TrimSpace(req.Prompt) == "" || strings.TrimSpace(req.System) == "" {
		httpErr(w, 400, "a system prompt and a prompt are both required")
		return
	}
	var agent *composeAgent
	for _, a := range composeAgents() {
		if a.ID == cmpOr(req.Agent, "claude") && a.Available {
			agent = &a
			break
		}
	}
	if agent == nil {
		httpErr(w, 409, "that agent isn't installed on this machine")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), composeTimeout)
	defer cancel()
	text, err := runComposeAgent(ctx, agent, req.System, req.Prompt, req.Model)
	if err != nil {
		httpErr(w, 502, err.Error())
		return
	}
	writeJSONResp(w, 200, map[string]any{"text": text})
}

func runComposeAgent(ctx context.Context, a *composeAgent, system, prompt, model string) (string, error) {
	dir, err := os.MkdirTemp("", "rux-compose-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	var cmd *exec.Cmd
	switch a.ID {
	case "claude":
		sys := filepath.Join(dir, "system.md")
		if err := os.WriteFile(sys, []byte(system), 0o600); err != nil {
			return "", err
		}
		args := []string{"-p", "--tools", "", "--system-prompt-file", sys, "--output-format", "text"}
		if model != "" {
			args = append(args, "--model", model)
		}
		cmd = exec.CommandContext(ctx, a.Path, args...)
		cmd.Stdin = strings.NewReader(prompt)
	case "codex":
		// codex has no separate system prompt flag for exec; send both, clearly divided.
		cmd = exec.CommandContext(ctx, a.Path, "exec", "--skip-git-repo-check", "-")
		cmd.Stdin = strings.NewReader(system + "\n\n---\n\nThe user's request:\n\n" + prompt)
	default:
		return "", errUnknownAgent
	}
	cmd.Dir = dir // an empty directory: nothing for the agent to read
	out, err := cmd.Output()
	if err != nil {
		msg := err.Error()
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			msg = outputLine(string(ee.Stderr), err)
		}
		if ctx.Err() != nil {
			msg = "the agent took too long"
		}
		return "", &composeError{msg}
	}
	return strings.TrimSpace(string(out)), nil
}

type composeError struct{ msg string }

func (e *composeError) Error() string { return e.msg }

var errUnknownAgent = &composeError{"unknown agent"}

// handleNextMetrics is GET /api/next/metrics: the monitor's sampled history as plain series for
// the next app's charts (the monitor itself returns a finished dashboard spec instead).
func (s *server) handleNextMetrics(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	sp := s.activity(now)
	us := s.usage(r.Context(), now)
	type point = map[string]any
	days := make([]point, 0, len(sp.Days))
	for i, n := range sp.Days {
		d := now.AddDate(0, 0, i-len(sp.Days)+1)
		days = append(days, point{"date": d.Format("2006-01-02"), "label": d.Format("Mon 2"), "turns": n})
	}
	hours := make([]point, 0, len(sp.Hours))
	for i, n := range sp.Hours {
		h := now.Truncate(time.Hour).Add(time.Duration(i-len(sp.Hours)+1) * time.Hour)
		hours = append(hours, point{"t": h.UnixMilli(), "label": h.Format("15:04"), "turns": n})
	}
	projects := make([]point, 0, len(sp.Projects))
	for name, n := range sp.Projects {
		projects = append(projects, point{"project": cmpOr(name, "(none)"), "turns": n})
	}
	windows := make([]point, 0, len(us.Windows))
	for _, wd := range us.Windows {
		windows = append(windows, point{"name": wd.Name, "pct": round1(wd.Utilization), "resets": wd.ResetsAt})
	}
	s.mon.mu.Lock()
	hostSeries := make([]point, 0, len(s.mon.hosts))
	for name, hs := range s.mon.hosts {
		labels, data := series(hs, func(x monSample) int64 { return x.T }, now, 6*time.Hour, 72,
			func(x monSample) float64 { return 100 * x.Load / float64(max(x.CPUs, 1)) },
			func(x monSample) float64 {
				if x.Mem == 0 {
					return 0
				}
				return 100 * float64(x.MemUsed) / float64(x.Mem)
			},
			func(x monSample) float64 { return float64(x.Guests) })
		// Drop the buckets from before the first sample, so a fresh authority's chart starts where
		// its data does instead of with hours of made-up zeros.
		if len(hs) > 0 {
			step := (6 * time.Hour).Milliseconds() / 72
			if b0 := int((hs[0].T - now.Add(-6*time.Hour).UnixMilli()) / step); b0 > 0 && b0 < len(labels)-1 {
				labels = labels[b0:]
				for i := range data {
					data[i] = data[i][b0:]
				}
			}
		}
		hostSeries = append(hostSeries, point{"host": name, "labels": labels, "load": data[0], "mem": data[1], "guests": data[2], "samples": len(hs)})
	}
	s.mon.mu.Unlock()
	writeJSONResp(w, 200, map[string]any{
		"at": now.UnixMilli(), "turns_total": sp.Total, "days": days, "hours": hours, "projects": projects,
		"usage": map[string]any{"windows": windows, "note": us.Note}, "hosts": hostSeries,
	})
}
