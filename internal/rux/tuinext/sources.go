package tuinext

// A workspace's data sources in the terminal (internal/rux/wsdata; the web app's twin is
// web/src/data/runtime.ts). The workspace on screen reads its sources' endpoints, each on its own
// poll; the renderer reshapes them into /data and /sources every frame (termui/sources.go, through
// dataAdapter.Read). /calls/<write> holds the last "api" action's outcome.
// Reads are shared by URL. The "api" action calls an allowed write (twice within 5s for one that
// asks first), then reloads the reads it changes; "refresh" reloads them now.

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/rex-agents/r-x/internal/rux/termui"
	"github.com/rex-agents/r-x/internal/rux/wsdata"
)

type fetched struct {
	read     string
	data     any
	err      string
	at       time.Time
	loaded   bool
	inflight bool
}

type (
	sourceMsg struct {
		url  string
		data any
		err  error
	}
	callMsg struct {
		call      string
		refreshes []string
		err       error
	}
)

func init() { updateHooks = append(updateHooks, sourcesUpdate) }

func sourcesUpdate(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case sourceMsg:
		f := m.src[msg.url]
		if f == nil {
			return true, nil
		}
		f.inflight, f.loaded, f.at = false, true, time.Now()
		if msg.err != nil {
			f.err = errText(msg.err)
		} else {
			f.data, f.err = msg.data, ""
		}
		return true, nil
	case callMsg:
		if msg.err != nil {
			m.ctx.State.Set("/calls/"+msg.call, map[string]any{"status": "error", "error": errText(msg.err)})
			return true, tea.Batch(m.pollSources(msg.refreshes), func() tea.Msg { return flashMsg(msg.call + ": " + errText(msg.err)) })
		}
		m.ctx.State.Set("/calls/"+msg.call, map[string]any{"status": "ok", "at": time.Now().UTC().Format(time.RFC3339)})
		return true, m.pollSources(msg.refreshes)
	}
	return false, nil
}

func (m *Model) manifest() *wsdata.Manifest {
	if m.ctx.Guide == nil {
		return nil
	}
	return m.ctx.Guide.Data
}

// pollSources starts the reads of the workspace on screen that are due; reads named in force
// (or every read, for an empty non-nil list) load now whatever their poll.
func (m *Model) pollSources(force []string) tea.Cmd {
	man, w := m.manifest(), m.workspace()
	if man == nil || len(w.Sources) == 0 {
		return nil
	}
	if m.src == nil {
		m.src = map[string]*fetched{}
	}
	forced := func(read string) bool {
		if force == nil {
			return false
		}
		if len(force) == 0 {
			return true
		}
		for _, r := range force {
			if r == read {
				return true
			}
		}
		return false
	}
	var cmds []tea.Cmd
	now := time.Now()
	for _, name := range wsdata.Order(w.Sources) {
		s := w.Sources[name]
		if s.Get == "" {
			continue
		}
		u, ok := man.ReadURL(s, m.ctx.State.Get)
		if !ok {
			continue
		}
		f := m.src[u]
		if f == nil {
			f = &fetched{read: s.Get}
			m.src[u] = f
		}
		every := time.Duration(man.PollSeconds(s) * float64(time.Second))
		if f.inflight || (f.loaded && now.Sub(f.at) < every && !forced(s.Get)) {
			continue
		}
		f.inflight = true
		url := u
		cmds = append(cmds, func() tea.Msg {
			var out any
			err := m.api.GetJSON(url, &out)
			return sourceMsg{url, out, err}
		})
	}
	return tea.Batch(cmds...)
}

// dataAction runs an "api" or "refresh" action.
func (m *Model) dataAction(a termui.Action) tea.Cmd {
	if a.Name == "refresh" {
		reads := []string{}
		if l, ok := a.Params["reads"].([]any); ok {
			for _, r := range l {
				if s, ok := r.(string); ok {
					reads = append(reads, s)
				}
			}
		}
		return m.pollSources(reads)
	}
	req, err := m.manifest().WriteRequest(a.Params)
	if err != nil {
		return func() tea.Msg { return flashMsg(err.Error()) }
	}
	call, _ := a.Params["call"].(string)
	if req.Write.Confirm {
		key := req.Method + " " + req.URL
		if m.confirmKey != key || time.Since(m.confirmAt) > 5*time.Second {
			m.confirmKey, m.confirmAt = key, time.Now()
			return func() tea.Msg { return flashMsg(req.Write.Description + " Press it again to confirm.") }
		}
		m.confirmKey = ""
	}
	refreshes := append(append([]string{}, req.Write.Refreshes...), strs(a.Params["refresh"])...)
	m.ctx.State.Set("/calls/"+call, map[string]any{"status": "pending"})
	return func() tea.Msg {
		return callMsg{call, refreshes, m.api.Call(req.Method, req.URL, req.Body)}
	}
}

func strs(v any) []string {
	l, _ := v.([]any)
	var out []string
	for _, x := range l {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
