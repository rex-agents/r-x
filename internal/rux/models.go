package rux

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The model picker lists what Claude Code itself offers this account: it asks
// a short-lived `claude -p` on the host with the stream-json list_models
// control request, and caches the answer.
type claudeModel struct {
	Value       string   `json:"value"`
	Resolved    string   `json:"resolved,omitempty"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Efforts     []string `json:"efforts,omitempty"`
}

var allEfforts = []string{"low", "medium", "high", "xhigh", "max"}

// fallbackModels is used when the host has no working claude to ask.
var fallbackModels = []claudeModel{
	{Value: "default", Name: "Default", Efforts: allEfforts},
	{Value: "opus", Name: "Opus", Efforts: allEfforts},
	{Value: "sonnet", Name: "Sonnet", Efforts: allEfforts},
	{Value: "haiku", Name: "Haiku"},
}

// codexModel is how the picker offers Codex: a thread started on it runs the Codex CLI.
var codexModel = claudeModel{Value: codexEngine, Name: "Codex", Description: "OpenAI Codex CLI in the guest", Efforts: allEfforts}

type modelCache struct {
	claudeBin, dir string

	mu     sync.Mutex
	models []claudeModel
	at     time.Time
	err    error
}

func (c *modelCache) list() ([]claudeModel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.models != nil && time.Since(c.at) < time.Hour {
		return c.models, c.err
	}
	models, err := queryModels(c.claudeBin, c.dir)
	if err != nil || len(models) == 0 {
		if err == nil {
			err = errors.New("claude listed no models")
		}
		// Keep an older good list if there is one; retry in a few minutes.
		if c.models == nil || c.err != nil {
			c.models = fallbackModels
		}
		c.err, c.at = err, time.Now().Add(-time.Hour+5*time.Minute)
		return c.models, err
	}
	c.models, c.err, c.at = models, nil, time.Now()
	return models, nil
}

func queryModels(claudeBin, dir string) ([]claudeModel, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	os.MkdirAll(dir, 0o700)
	cmd := exec.CommandContext(ctx, claudeBin, "-p", "--input-format", "stream-json", "--output-format", "stream-json",
		"--verbose", "--no-session-persistence")
	cmd.Dir = dir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() { stdin.Close(); cmd.Process.Kill(); cmd.Wait() }()
	stdin.Write([]byte(`{"type":"control_request","request_id":"rux-models","request":{"subtype":"list_models"}}` + "\n"))
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		var resp struct {
			Type     string
			Response struct {
				Subtype   string
				RequestID string `json:"request_id"`
				Error     string
				Response  struct {
					Models []struct {
						Value, ResolvedModel, DisplayName, Description string
						SupportsEffort                                 bool
						SupportedEffortLevels                          []string
					}
				}
			}
		}
		if json.Unmarshal(sc.Bytes(), &resp) != nil || resp.Type != "control_response" || resp.Response.RequestID != "rux-models" {
			continue
		}
		if resp.Response.Subtype != "success" {
			return nil, errors.New("list_models: " + resp.Response.Error)
		}
		var out []claudeModel
		for _, m := range resp.Response.Response.Models {
			cm := claudeModel{Value: m.Value, Resolved: m.ResolvedModel, Name: m.DisplayName, Description: m.Description}
			if m.SupportsEffort {
				cm.Efforts = m.SupportedEffortLevels
			}
			out = append(out, cm)
		}
		return out, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, errors.New("claude exited without listing models")
}

// defaultModel is what "default" means: the model Claude Code on this host
// picks for the account. Guests only have a token, and their claude can pick a
// different default (Sonnet instead of Opus), so rux passes this explicitly.
func (s *server) defaultModel() string {
	models, _ := s.models.list()
	resolved := ""
	for _, m := range models {
		if m.Value == "default" {
			resolved = m.Resolved
		}
	}
	if resolved == "" {
		return ""
	}
	for _, m := range models { // prefer the alias (opus) over the full ID
		if m.Value != "default" && m.Resolved == resolved && !strings.HasPrefix(m.Value, "claude-") {
			return m.Value
		}
	}
	return resolved
}

// effectiveModel is the model to run a thread with.
func (s *server) effectiveModel(model string) string {
	if model == "" && s.agent == "codex" {
		return codexEngine
	}
	return cmpOr(model, s.defaultModel())
}

func (s *server) handleModels(w http.ResponseWriter, r *http.Request) {
	if id := r.URL.Query().Get("provider"); id != "" {
		models, errMsg := s.listProvider(r.Context(), id)
		resp := map[string]any{"provider": id, "models": models}
		if errMsg != "" {
			resp["error"] = errMsg
		}
		writeJSONResp(w, 200, resp)
		return
	}
	models, err := s.models.list()
	// "models" (Claude's, then Codex) is what older clients read; "providers" is the three-step picker.
	resp := map[string]any{"models": append(models[:len(models):len(models)], codexModel), "providers": s.modelProviders(models)}
	if err != nil {
		resp["error"] = err.Error()
	}
	writeJSONResp(w, 200, resp)
}

var modelRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\[\]-]{0,63}$`)

// validSettings normalizes a model and effort; empty means Claude's default.
func validSettings(model, effort string) (string, string, error) {
	model, effort = strings.TrimSpace(model), strings.TrimSpace(effort)
	if model == "default" {
		model = ""
	}
	// codex/MODEL and claude-code/MODEL are the harness's names for the agent CLIs.
	bare := model
	if _, m, ok := agentCLI(model); ok {
		bare = cmpOr(m, "x")
	}
	if model != "" && (!modelRe.MatchString(bare) || strings.HasSuffix(model, "/")) {
		return "", "", errors.New("invalid model")
	}
	if effort != "" {
		ok := false
		for _, e := range allEfforts {
			ok = ok || e == effort
		}
		if !ok {
			return "", "", errors.New("invalid effort")
		}
	}
	return model, effort, nil
}

// handleSettings changes a thread's model and effort. They're kept in the
// thread and sent to the runner now if it's connected, or when it next is.
func (s *server) handleSettings(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	var req struct{ Model, Effort string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpErr(w, 400, "bad JSON")
		return
	}
	t.mu.Lock()
	pid := t.meta.Project
	t.mu.Unlock()
	ps := s.projectSettingsOf(pid) // before the thread's lock (projectSettings)
	t.mu.Lock()
	defer t.mu.Unlock()
	var model, effort string
	var err error
	if t.meta.Engine == "harness" { // provider/MODEL on the API provider the thread was started on
		name, bare, serr := splitModel(req.Model)
		if cur, _, _ := splitModel(t.meta.Model); serr != nil || name != cur {
			httpErr(w, 400, "a thread keeps its provider ("+cur+"); pick one of its models")
			return
		}
		_, effort, err = validHarnessSettings(bare, req.Effort)
		model = req.Model
	} else {
		model, effort, err = validSettings(req.Model, req.Effort)
	}
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	if was, now := s.agentOf(t.meta.Model), s.agentOf(model); was != now {
		httpErr(w, 400, "a thread keeps its agent ("+was+"); start a new thread to use "+now)
		return
	}
	if model == t.meta.Model && effort == t.meta.Effort {
		writeJSONResp(w, 200, map[string]bool{"ok": true})
		return
	}
	t.meta.Model, t.meta.Effort = model, effort
	t.saveMeta()
	t.appendLocked("rux", 0, ruxEv("rux_settings", "model", model, "effort", effort))
	if t.send != nil {
		select {
		case t.send <- s.settingsMsg(&t.meta, ps):
		default:
		}
	}
	writeJSONResp(w, 200, map[string]bool{"ok": true})
}

// projectSettings is the project's part of settingsMsg. It takes s.mu, so get it before taking a
// thread's lock: s.mu comes first everywhere (summaryOf holds it while locking each thread), and
// taking it under a thread's lock deadlocked the whole server when a runner reconnected while
// the thread list was being read.
type projectSettings struct{ name, notes string }

func (s *server) projectSettingsOf(id string) projectSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.projects[id]; p != nil {
		return projectSettings{p.Name, p.Notes}
	}
	return projectSettings{}
}

// settingsMsg is what the runner needs to start claude the way the thread and its project say.
// Safe to call with the thread's lock held: it takes no lock of the server's (ps comes from
// projectSettingsOf, called before the thread's lock).
func (s *server) settingsMsg(m *threadMeta, ps projectSettings) wireMsg {
	info := map[string]string{"model": s.threadModel(m), "effort": m.Effort, "notes": ps.notes, "project": ps.name, "authority": s.personaName()}
	if m.Engine == "harness" {
		// The guest has no harness.json: the authority says what API the provider speaks.
		if name, _, err := splitModel(m.Model); err == nil {
			if kind, ok := servedProvider(loadHarnessConfig(), name); ok {
				info["model_kind"] = kind
			}
		}
	}
	return wireMsg{T: "settings", Info: info}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// agentOf is the agent CLI, claude or codex, a model setting runs on in this server.
func (s *server) agentOf(model string) string {
	if model == "" {
		return cmpOr(s.agent, "claude")
	}
	cli, _ := agentFor(model)
	return cli
}

// harnessModelRe is a harness-engine model as its provider names it: Ollama's qwen3-coder:30b,
// OpenRouter's anthropic/claude-sonnet-4.5, an MLX folder name.
var harnessModelRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+\[\]-]{0,127}$`)

// validHarnessSettings checks a harness-engine thread's bare model (after PROVIDER/) and effort.
func validHarnessSettings(bare, effort string) (string, string, error) {
	if !harnessModelRe.MatchString(bare) || strings.HasSuffix(bare, "/") || strings.Contains(bare, "..") {
		return "", "", errors.New("invalid model")
	}
	_, effort, err := validSettings("", effort)
	return bare, effort, err
}
