package rux

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// Each project can have a manager: a long-lived thread (its own guest, with
// the repo checked out) that the user talks to on the project page. It runs
// worker threads in its project through the rux MCP server below, and is told
// automatically when one of its workers finishes a turn or fails.

const wakePrefix = "[rux] "

// assistantText returns the text parts of an assistant event.
func assistantText(ev json.RawMessage) string {
	var e struct {
		Message struct {
			Content []struct{ Type, Text string }
		}
	}
	if json.Unmarshal(ev, &e) != nil {
		return ""
	}
	var parts []string
	for _, c := range e.Message.Content {
		if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
			parts = append(parts, strings.TrimSpace(c.Text))
		}
	}
	return strings.Join(parts, "\n\n")
}

func clipText(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// wakeTextLocked returns the message for the thread's manager when ev is
// worth waking it for: a finished turn, or claude exiting with an error.
func (t *thread) wakeTextLocked(ev json.RawMessage) string {
	var e struct {
		Type, Subtype string
		IsError       bool `json:"is_error"`
		NumTurns      int  `json:"num_turns"`
		Code          int
		Error         string
		Text          string
		DurationMS    int64 `json:"duration_ms"`
	}
	if json.Unmarshal(ev, &e) != nil {
		return ""
	}
	name := fmt.Sprintf("worker %s (%q)", t.meta.ID, t.meta.Title)
	switch {
	case e.Type == "result":
		state := "finished a turn"
		if e.IsError || (e.Subtype != "" && e.Subtype != "success") {
			state = "stopped with " + cmpOr(e.Subtype, "an error")
		}
		last := t.lastText
		if last == "" {
			last = "(no text)"
		}
		extra := ""
		if t.resultNew && t.meta.Result != nil {
			extra = "\n\nIt reported its result: " + clipText(t.meta.Result.Summary, 1000)
			t.resultNew = false
		}
		extra += t.directNotesTextLocked()
		return fmt.Sprintf("%s%s %s after %ds. Its last message:\n\n%s\n\nUse read_thread for the full transcript, or send_message to reply to it. Link it for the user as [%s](rux:thread/%s \"QUOTE\").",
			wakePrefix, name, state, e.DurationMS/1000, clipText(last, 2000), cmpOr(t.meta.Title, t.meta.ID), t.meta.ID) + extra
	case e.Type == "rux_setup_failed":
		return fmt.Sprintf("%s%s failed to start: %s. It hasn't run anything; a new message makes it try the checkout again.", wakePrefix, name, e.Text)
	case e.Type == "rux_exit" && e.Code != 0:
		return fmt.Sprintf("%s%s: claude exited with code %d (%s). A new message will restart it.", wakePrefix, name, e.Code, e.Error)
	}
	return ""
}

// wake sends a message to a manager thread, or keeps it until it connects.
func (s *server) wake(managerID, text string) {
	m := s.get(managerID)
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.meta.Status == "destroyed" || m.meta.Status == "destroying" {
		kind, project := m.meta.Kind, m.meta.Project
		m.mu.Unlock()
		// A replaced manager's workers belong to the project's current manager: tell that one.
		if cur := s.managerFor(project); kind == "manager" && project != "" && cur != nil && cur != m {
			s.wake(cur.meta.ID, text)
		}
		return
	}
	m.mu.Unlock()
	// Kept until the manager's runner acks it, connected or not.
	if _, err := s.enqueueUser(m, wireMsg{T: "user", Text: text}, true); err != nil {
		log.Printf("manager %s: queueing a wake-up: %v", managerID, err)
	}
}

// managerFor returns the project's live manager thread, if any.
func (s *server) managerFor(projectID string) *thread {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *thread
	for _, t := range s.threads {
		if t.meta.Kind == "manager" && t.meta.Project == projectID && t.meta.Status != "destroyed" && t.meta.Status != "destroying" {
			if best == nil || t.meta.Created.After(best.meta.Created) {
				best = t
			}
		}
	}
	return best
}

// adoptWorkers gives a project's current manager the live workers of the managers it replaced:
// a project has one manager, and a worker whose manager's guest is gone would otherwise report
// to nobody (and be shown under a manager that no longer runs). Only this authority's workers of
// this authority's managers move; archived and removed workers keep their history.
func (s *server) adoptWorkers(projectID string) {
	if projectID == "" {
		return
	}
	cur := s.managerFor(projectID)
	if cur == nil {
		return
	}
	me := s.authName()
	gone := map[string]bool{} // the project's earlier managers here, by id
	var workers []*thread
	for _, t := range s.allThreads() {
		t.mu.Lock()
		m := t.meta
		t.mu.Unlock()
		if m.Project != projectID || t == cur {
			continue
		}
		if m.Kind == "manager" {
			gone[m.ID] = true // managerFor picked cur over it: destroyed, or an older one
			continue
		}
		if m.Kind == "" && m.Parent != "" && (m.ParentAuthority == "" || m.ParentAuthority == me) &&
			!m.Archived && m.Status != "destroyed" && m.Status != "destroying" {
			workers = append(workers, t)
		}
	}
	for _, t := range workers {
		t.mu.Lock()
		if gone[t.meta.Parent] {
			log.Printf("manager %s: adopting worker %s from replaced manager %s", cur.meta.ID, t.meta.ID, t.meta.Parent)
			t.meta.Parent = cur.meta.ID
			t.saveMeta()
		}
		t.mu.Unlock()
	}
}

// adoptAllWorkers runs adoptWorkers for every project with a manager, at startup.
func (s *server) adoptAllWorkers() {
	ps := map[string]bool{}
	for _, t := range s.allThreads() {
		t.mu.Lock()
		if t.meta.Kind == "manager" && t.meta.Project != "" {
			ps[t.meta.Project] = true
		}
		t.mu.Unlock()
	}
	for p := range ps {
		s.adoptWorkers(p)
	}
}

// handleManagerMessage is how the user talks to a project's manager. The
// first message starts it (on demand), as a thread of kind "manager".
func (s *server) handleManagerMessage(w http.ResponseWriter, r *http.Request) {
	s.messageOrStart(w, r, "manager", r.PathValue("id"))
}

// leadThread is the authority's live lead thread for today, if any: every local day starts a fresh
// lead session, and earlier days' sessions are kept read-only (days.go).
func (s *server) leadThread() *thread {
	today := dayKey(dayNow())
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *thread
	for _, t := range s.threads {
		if t.meta.Kind == "lead" && t.meta.Status != "destroyed" && t.meta.Status != "destroying" && leadDay(&t.meta) == today {
			if best == nil || t.meta.Created.After(best.meta.Created) {
				best = t
			}
		}
	}
	return best
}

// handleLeadMessage is POST /api/lead {"text"}: a message to the authority's lead agent, the
// agent above every project. The first message starts it, as a thread of kind "lead".
func (s *server) handleLeadMessage(w http.ResponseWriter, r *http.Request) {
	s.messageOrStart(w, r, "lead", "")
}

// messageOrStart sends the user's message to the project's manager (kind "manager") or the
// lead (kind "lead"), starting it with the message if there isn't one.
func (s *server) messageOrStart(w http.ResponseWriter, r *http.Request, kind, pid string) {
	who := "manager"
	if kind == "lead" {
		who = "lead"
	}
	var req struct{ Text, Model, Effort string } // model and effort apply when the message starts it
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Text) == "" {
		httpErr(w, 400, "text is required")
		return
	}
	m := s.managerFor(pid)
	if kind == "lead" {
		m = s.leadThread()
	}
	if m != nil {
		_, err := s.enqueueUser(m, wireMsg{T: "user", Text: req.Text}, false)
		switch {
		case errors.Is(err, errGuestGone):
			httpErr(w, 409, "the "+who+"'s guest is gone: "+err.Error())
		case errors.Is(err, errNoRunner):
			if m.view().Status == "failed" {
				httpErr(w, 409, "the "+who+" failed to start; remove it from the menu and try again")
			} else {
				httpErr(w, 409, "the "+who+" is still starting")
			}
		case err != nil:
			httpErr(w, 500, "saving the message: "+err.Error())
		default:
			writeJSONResp(w, 202, m.view())
		}
		return
	}
	t, err := s.createThread(createReq{Project: pid, Prompt: req.Text, Kind: kind, Model: req.Model, Effort: req.Effort})
	if err != nil {
		httpErr(w, errorCode(err), err.Error())
		return
	}
	writeJSONResp(w, 201, t.view())
}

// ---- MCP server for managers (streamable HTTP, JSON responses) ----

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func obj(props map[string]any, required ...string) map[string]any {
	o := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		o["required"] = required
	}
	return o
}

var str = func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

// managerTools are every agent's rux tools; drive.go adds the screen tools.
var managerTools = []mcpTool{
	{"list_threads", "List the threads in this project (for the lead: in every project): id, title, status, branch, model, who started it, when it last changed, and the start of its latest message. A task's agents are marked as agents.",
		obj(map[string]any{"include_removed": map[string]any{"type": "boolean", "description": "also list archived threads and threads whose guests were removed"}})},
	{"start_thread", "Start a thread. From a task (a thread the user started), it starts an agent of your task: by default it works in your guest, in a git worktree of your checkout on a branch of its own (workspace and access change that), with its own engine, model and transcript; you're told when it finishes a turn, or wait for it with wait_agents. From a project's manager or the lead, it starts a thread of its own in the project (a worker, not your agent): a sandboxed guest of its own with the project's repo cloned, listed under the project, that you refer to by its thread id; name, role, workspace and access are for a task's agents and don't apply. The result has the link for telling the user. Agents and workers can push branches; only the user merges.",
		obj(map[string]any{"prompt": str("the work, written so a fresh agent with no other context can do it: the goal, where to look, how to know it's done, and what to report (report_result's summary and the fields you want)"), "title": str("a short title, shown to the user (a few words)"), "branch": str("branch to start from, for a guest of its own (default: the project's)"),
			"model": str("model alias such as opus, sonnet, haiku, fable (default: the project's)"), "effort": str("low, medium, high, xhigh or max (default: the project's)"),
			"cpus":      map[string]any{"type": "integer", "minimum": 1, "description": "CPUs for a guest of its own (default: the project's, else rox's; railway guests take none). Asking for a size gives it a guest of its own"},
			"memory":    map[string]any{"type": "string", "pattern": "^[0-9]+[KMGTkmgt]$", "description": "memory for a guest of its own, such as 8G or 512M (default: the project's, else 4G for a container). Asking for a size gives it a guest of its own"},
			"authority": str("run it on this authority (host) of the pack; by default the pack picks the one with the most free capacity (a guest of its own)"),
			"runtime":   str("guest type, for a guest of its own: container, container:apple, container:docker, container:podman, linux, macos, macos:xcode (a macOS guest with Xcode and the iOS Simulator), proxmox (an LXC container on the Proxmox node), proxmox-vm (a Linux VM there), fly or railway (default: a container, or the first type the project's zone allows; get_project shows the zone)"),
			"project":   str("the lead only: the project to start it in (its id, such as owner/repo; list_threads shows them)"),
			"name":      str("a task only: the agent's name in your task, short and unique among your agents (lowercase letters, digits, -), such as scout-1. It's how you, the user and the app refer to it (rux:thread/YOUR_ID/NAME, @NAME). Default: made from the role or title. A manager's or the lead's threads have no name: use their thread ids"),
			"role":      str("a task only: a label shown on the agent's card, such as implementer, researcher, reviewer: display only, it changes nothing about how or where the agent works"),
			"engine":    str("what it runs on: claude-code, codex, or harness (rux's own agent loop, with model as PROVIDER/MODEL such as deepseek/v4). Default: yours. An engine whose CLI your guest lacks is installed there first"),
			"account":   str("the named model account it uses, as PROVIDER@NAME (anthropic@work) or NAME for its engine's provider. Default: yours, else the project's"),
			"workspace": str("where it works. worktree: a git worktree of your checkout (.rux/wt/NAME) on its own branch task/YOUR_BRANCH/NAME, in your guest (commit first: it starts from your branch's last commit). shared: your checkout itself, in your guest (agents taking turns on one tree). none: an empty folder in your guest, no checkout. own-guest: a guest of its own with its own clone. Default: the project's agent_workspace_default, else worktree when you have a guest to share. Agents in your guest share its CPU and memory: the result warns when they may not fit, and nothing is refused for it"),
			"access":    str("write (default) or read: a read agent's editing tools are off and its pushes refused (a worktree or clone of its own is made unwritable). Never inferred from the role"),
			"budget": map[string]any{"type": "object", "description": "what it may spend: usd (estimated at list prices, whatever the account's plan) and/or tokens, which rux enforces (at 100% its model calls are refused until the user raises it; you're told); minutes and turns are shown, not enforced", "properties": map[string]any{
				"usd": map[string]any{"type": "number"}, "tokens": map[string]any{"type": "integer"}, "minutes": map[string]any{"type": "integer"}, "turns": map[string]any{"type": "integer"}}}}, "prompt")},
	{"wait_agents", "Wait until the threads you started (a task's agents, or a manager's or the lead's threads) end their turn or need input, or until the timeout: the fan-in after starting several. Returns each one's state (done, needs_input, failed, asleep, removed, or working on a timeout), its last message and the result it reported.",
		obj(map[string]any{"names": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "the threads to wait for, by thread id (a task's agents by name too); default: every one you started that's still around"},
			"until":     str("all (default): wait for every one; any: return when the first is done or waiting"),
			"timeout_s": map[string]any{"type": "integer", "minimum": 1, "maximum": 1800, "description": "give up after this many seconds (default 600) and say who's still working"}})},
	{"report_result", "Report your result to the thread that started you (your task's orchestrator, or your project's manager or the lead), when your work is done: a summary, plus any fields worth comparing (the ones you were asked for), links, files to share and your branch. The user sees it too; a task's agents' results show side by side. Call it once at the end (calling again replaces it).",
		obj(map[string]any{"summary": str("what you did and how it turned out, in a few sentences"),
			"status": str("a word for how it went, such as done, failed or partial"),
			"fields": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": []string{"string", "number", "boolean"}}, "description": `values worth comparing, by name: {"tests": "41 passed", "confidence": "high", "sources": 6}. Use the names you were asked for; strings, numbers and bools only`},
			"links":  map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{"title": str("what it is"), "url": str("http(s) URL")}, "required": []string{"url"}}, "description": "links worth opening: a PR, a doc, a dashboard"},
			"files":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "files in your workspace to share with your result (paths relative to it), such as a report or a screenshot; up to 20, 25 MB each"},
			"branch": str("the branch your work is on, for display (a PR only ever comes from the branch rux made for you)")}, "summary")},
	{"task_results", "A task's only: your agents' results side by side: each one's summary, the fields it reported, links, shared files, its branch and the diff rux read from git, cost and time; plus the question waiting for the user and the task's PR. The user sees the same in the results view.",
		obj(map[string]any{})},
	{"request_decision", "Ask the user to choose: a question and options, shown as a card in the app (and a notification). It returns at once; you get a message with their answer (or that they declined). Only the user's tap answers it, once. An option may carry an action rux performs safely after the tap: open_pr (a PR from an agent's work: from the task's own branch rux/task-<id> built from the base plus the agent's commit, or from the branch rux made for an agent with a guest of its own; never merged, and refused if the agent's commit changed since you asked), stop_agents (interrupt agents' turns), or none. A new question replaces one that's waiting.",
		obj(map[string]any{"question": str("the question, in a sentence or two"),
			"options": map[string]any{"type": "array", "minItems": 1, "maxItems": 8, "description": "the choices", "items": map[string]any{"type": "object", "properties": map[string]any{
				"id":     str("a short id (lowercase letters, digits, - or _), returned with the answer"),
				"label":  str("what the button says"),
				"detail": str("a line more about it (optional)"),
				"action": map[string]any{"type": "object", "description": `optional: {"type": "open_pr", "agent": NAME}, {"type": "stop_agents", "names": [NAME, …]} or {"type": "none"}`, "properties": map[string]any{
					"type":  str("open_pr, stop_agents or none"),
					"agent": str("open_pr: the agent whose work the PR has"),
					"names": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "stop_agents: the agents to stop"}}}}, "required": []string{"label"}}},
			"default": str("the id of the option you suggest (shown first; it isn't chosen for them)")}, "question", "options")},
	{"send_message", "Send a message to a worker thread, like a reply from the user. It's queued if the worker is mid-turn.",
		obj(map[string]any{"thread_id": str("worker thread id"), "text": str("the message")}, "thread_id", "text")},
	{"read_thread", "Read a worker thread's transcript, condensed: messages, tool calls, errors and shared files. Link it (rux:thread/ID) when you report on it.",
		obj(map[string]any{"thread_id": str("worker thread id"), "max_chars": map[string]any{"type": "integer", "description": "keep only the last this many characters (default 12000)"}}, "thread_id")},
	{"view_file", "View a file a worker shared (a screenshot, log, etc.). Images come back as images.",
		obj(map[string]any{"thread_id": str("worker thread id"), "file": str("the shared file's name, as read_thread lists it")}, "thread_id", "file")},
	{"interrupt_thread", "Stop a worker's current turn.", obj(map[string]any{"thread_id": str("worker thread id")}, "thread_id")},
	{"remove_thread", "Archive a worker thread and remove its guest (its files are deleted; the transcript stays, and the user can unarchive it in the app). Do this once its work is pushed or no longer needed, since each guest uses memory. Archived workers are left out of list_threads and thread_stats unless include_removed is set.",
		obj(map[string]any{"thread_id": str("worker thread id")}, "thread_id")},
	{"thread_stats", "Activity data for this project's worker threads, for answering \"how's it going\" and for charts (render them with rux ui: Timeline, Chart, Table, Stat): per thread its status, turns, busy time, tool calls, when it was working (intervals), and tool calls per hour over the last 24 hours; plus project totals.",
		obj(map[string]any{"include_removed": map[string]any{"type": "boolean", "description": "also include archived threads and threads whose guests were removed"}, "hours": map[string]any{"type": "integer", "description": "how far back the hourly series goes (default 24, max 168)"}})},
	{"get_project", "The project's name, repo, defaults for new threads, and notes.", obj(map[string]any{})},
	{"update_notes", "Replace the project's notes, which every new worker (and you) get in the system prompt. Use them as the project's memory: conventions, how to build and test, decisions. Keep them concise.",
		obj(map[string]any{"notes": str("the full new notes")}, "notes")},
}

func (s *server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", 405)
		return
	}
	mgr := s.threadForToken(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if mgr == nil {
		http.Error(w, "forbidden", 403)
		return
	}
	s.serveMCP(w, r, mgr)
}

// serveMCP answers one MCP request for mgr: a thread, or a local session's stand-in.
func (s *server) serveMCP(w http.ResponseWriter, r *http.Request, mgr *thread) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", 405)
		return
	}
	var req rpcReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
		writeJSONResp(w, 400, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "parse error"}})
		return
	}
	if len(req.ID) == 0 { // a notification
		w.WriteHeader(202)
		return
	}
	reply := func(result any) {
		writeJSONResp(w, 200, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(req.Params, &p)
		reply(map[string]any{
			"protocolVersion": cmpOr(p.ProtocolVersion, "2025-06-18"),
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "rux", "version": "0.1"},
			"instructions":    "Tools for managing the worker threads in this rux project.",
		})
	case "ping":
		reply(map[string]any{})
	case "tools/list":
		reply(map[string]any{"tools": managerTools})
	case "tools/call":
		var p struct {
			Name      string
			Arguments json.RawMessage
		}
		json.Unmarshal(req.Params, &p)
		content, err := s.callManagerToolCtx(r.Context(), mgr, p.Name, p.Arguments)
		if err != nil {
			reply(map[string]any{"content": []any{map[string]any{"type": "text", "text": err.Error()}}, "isError": true})
			return
		}
		reply(map[string]any{"content": content})
	default:
		writeJSONResp(w, 200, map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32601, "message": "method not found: " + req.Method}})
	}
}

func (s *server) threadByToken(tok string) *thread {
	if tok == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.threads {
		if subtle.ConstantTimeCompare([]byte(t.meta.Token), []byte(tok)) == 1 {
			return t
		}
	}
	return nil
}

func textContent(s string) []any { return []any{map[string]any{"type": "text", "text": s}} }

// worker returns a worker thread in the manager's project.
func (s *server) worker(mgr *thread, id string) (*thread, error) {
	t := s.get(id)
	if t == nil {
		t = s.agentOfTask(mgr, id) // an agent by its name
	}
	if t == nil || !s.inScope(mgr, t) {
		return nil, fmt.Errorf("no worker thread %q in this project", id)
	}
	return t, nil
}

func (s *server) callManagerTool(mgr *thread, name string, raw json.RawMessage) ([]any, error) {
	return s.callManagerToolCtx(context.Background(), mgr, name, raw)
}

func (s *server) callManagerToolCtx(ctx context.Context, mgr *thread, name string, raw json.RawMessage) ([]any, error) {
	if driveTools[name] { // the person's screens (drive.go)
		return s.callDriveTool(ctx, mgr, name, raw)
	}
	if name == scheduleToolName { // the lead's crons (schedules.go)
		return s.callScheduleTool(ctx, mgr, raw)
	}
	var a struct {
		ThreadID       string `json:"thread_id"`
		Text, Prompt   string
		Title          string
		Branch, Model  string
		Effort, File   string
		Notes          *string
		MaxChars       int  `json:"max_chars"`
		IncludeRemoved bool `json:"include_removed"`
		Hours          int
		Authority      string
		Runtime        string
		CPUs           int `json:"cpus"`
		Memory         string
		Project        string
		Name, Role     string
		Engine         string
		Account        string
		Placement      string
		Access         string
		Budget         *authapi.Budget
		Names          []string
		Until          string
		TimeoutS       int `json:"timeout_s"`
		Workspace      string
		Summary        string
		Status         string
		Fields         authapi.Fields
		Links          []authapi.ResultLink
		Files          []string
		Question       string
		Options        []authapi.DecisionOption
		Default        string
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, fmt.Errorf("bad arguments: %v", err)
		}
	}
	pid := mgr.meta.Project
	lead := mgr.meta.Kind == "lead"
	if lead { // the lead works across projects: the project comes with the call
		pid = strings.TrimSpace(a.Project)
	}
	if a.ThreadID != "" && s.get(a.ThreadID) == nil {
		if c := s.agentOfTask(mgr, a.ThreadID); c != nil {
			a.ThreadID = c.meta.ID // an agent by its name
		}
	}
	if remoteTools[name] && a.ThreadID != "" && s.get(a.ThreadID) == nil {
		if owner := s.remoteChild(context.Background(), mgr, a.ThreadID); owner != "" {
			return s.callRemoteTool(owner, mgr, name, raw, a.ThreadID) // a sub-agent on another authority
		}
		if owner, err := s.remoteInScope(mgr, a.ThreadID); owner != "" || err != nil {
			if err != nil {
				return nil, err
			}
			return s.callLeaderTool(owner, mgr, name, raw, a.ThreadID) // the pack leader's manager or lead
		}
	}
	switch name {
	case "list_threads":
		s.mu.Lock()
		var ts []*thread
		for _, t := range s.threads {
			if s.inScope(mgr, t) {
				ts = append(ts, t)
			}
		}
		s.mu.Unlock()
		sort.Slice(ts, func(i, j int) bool { return ts[i].meta.Updated.After(ts[j].meta.Updated) })
		var b strings.Builder
		for _, t := range ts {
			t.mu.Lock()
			m, last := t.meta, t.lastText
			if last == "" {
				last = t.lastAssistantTextLocked()
			}
			spent := usageText(s.usageViewLocked(t, time.Now()), m.Budget)
			t.mu.Unlock()
			if (m.Status == "destroyed" || m.Archived) && !a.IncludeRemoved {
				continue
			}
			status := m.Status
			if !m.Connected && (status == "idle" || status == "running") {
				status += " (runner offline)"
			}
			if status == "destroyed" {
				status = "removed"
			}
			who := "started by the user"
			if m.Parent == mgr.meta.ID {
				who = "started by you"
			}
			if lead {
				who = "project " + cmpOr(m.Project, "(none)") + " · " + who
				if m.Kind == "manager" {
					who = "project " + m.Project + " · the project's manager"
				}
			}
			size := ""
			if r := resourcesText(m.CPUs, m.Memory); r != "" {
				size = " · " + r
			}
			if a := s.threadAccount(&m); a != "" {
				size = " · account " + a + size
			}
			if m.Name != "" && s.isAgent(&m) {
				role := ""
				if m.Role != "" {
					role = " (" + m.Role + ")"
				}
				who = "agent " + m.Name + role + " · engine " + engineName(&m) + " · " + who
			}
			fmt.Fprintf(&b, "- %s %q · %s · branch %s · model %s%s · %s · updated %s ago\n", m.ID, m.Title, status,
				cmpOr(m.Branch, "default"), cmpOr(m.Model, "default"), size, who, time.Since(m.Updated).Round(time.Second))
			if last != "" {
				fmt.Fprintf(&b, "  latest: %s\n", strings.ReplaceAll(clipText(last, 300), "\n", " "))
			}
			if m.Result != nil {
				fmt.Fprintf(&b, "  result (%s): %s\n", cmpOr(m.Result.Status, "reported"), strings.ReplaceAll(clipText(m.Result.Summary, 300), "\n", " "))
			}
			if f := s.zoneFlagOf(&m); f != "" {
				fmt.Fprintf(&b, "  outside the zone: %s (the user may want it removed and restarted inside the zone)\n", f)
			}
			if spent != "" {
				fmt.Fprintf(&b, "  %s\n", spent)
			}
		}
		for _, kid := range s.remoteChildren(context.Background())[mgr.meta.ID] {
			fmt.Fprintf(&b, "- %s %q · %s · on authority %s · started by you\n", kid.ID, kid.Name, kid.Status, kid.Authority)
		}
		if b.Len() == 0 {
			return textContent("No worker threads in this project yet."), nil
		}
		return textContent(b.String()), nil

	case "start_thread":
		req := createReq{Project: pid, Prompt: a.Prompt, Title: a.Title, Branch: a.Branch, Model: a.Model, Effort: a.Effort,
			Parent: mgr.meta.ID, ParentAuthority: s.authName(), Depth: s.depth(mgr) + 1, Vault: mgr.meta.Vault, CPUs: a.CPUs, Memory: a.Memory,
			Placement: authapi.Placement{Authority: strings.TrimSpace(a.Authority)}, Runtime: a.Runtime, Budget: a.Budget}
		workspace := strings.TrimSpace(a.Workspace)
		switch strings.TrimSpace(a.Placement) { // the placement of earlier builds
		case "":
		case "shared":
			workspace = cmpOr(workspace, authapi.WorkspaceWorktree)
		case "own":
			workspace = cmpOr(workspace, authapi.WorkspaceOwnGuest)
		default:
			return nil, errors.New(workspaceHelp)
		}
		switch workspace {
		case "", authapi.WorkspaceWorktree, authapi.WorkspaceShared, authapi.WorkspaceNone, authapi.WorkspaceOwnGuest:
		default:
			return nil, errors.New(workspaceHelp)
		}
		switch strings.TrimSpace(a.Access) {
		case "", authapi.AccessWrite:
		case authapi.AccessRead:
			req.ReadOnly = true
		default:
			return nil, fmt.Errorf(`access is "write" (the default) or "read" (its editing tools are off and its pushes refused)`)
		}
		// A task starts agents, which have names and roles. A manager or the lead starts threads of
		// their own in the project (workers): no name, no role, and never its agents.
		task := !bossKind(mgr.meta.Kind)
		if !task && workspace != "" && workspace != authapi.WorkspaceOwnGuest {
			return nil, fmt.Errorf("workspace %s is for a task's agents: a manager's or the lead's threads get guests of their own", workspace)
		}
		if task {
			n, err := s.agentNameFor(mgr, a.Name, a.Role, cmpOr(a.Title, a.Prompt))
			if err != nil {
				return nil, err
			}
			req.Name, req.Role = n, clipText(strings.TrimSpace(a.Role), 32)
		} else {
			req.Worker = true
		}
		engine := strings.TrimSpace(a.Engine)
		switch engine {
		case "", "claude-code", "codex", "harness":
		default:
			return nil, fmt.Errorf(`engine is "claude-code", "codex" or "harness" (with model PROVIDER/MODEL)`)
		}
		// The repo and defaults travel with the request, since another authority may not have the project.
		s.mu.Lock()
		if p := s.projects[pid]; p != nil {
			req.Repo = p.Repo
			if req.Repo == p.Repo {
				req.Branch = cmpOr(req.Branch, p.Branch)
			}
			if engine == "" { // the project's model is for its default engine
				req.Model = cmpOr(req.Model, p.Model)
			}
			req.Effort = cmpOr(req.Effort, p.Effort)
		} else {
			// A placed thread on an authority without the project keeps to the zone it was placed with.
			req.Zone = mgr.meta.Zone
		}
		s.mu.Unlock()
		if lead && pid == "" {
			return nil, fmt.Errorf("say which project to start it in (project: its id; list_threads shows them)")
		}
		if task {
			// A project agent's sub-agents run the same engine, and can start sub-agents of their own.
			if s.depth(mgr) >= maxAgentDepth {
				return nil, fmt.Errorf("sub-agents can be nested %d deep, and this is the deepest", maxAgentDepth)
			}
			// …and use its accounts, as pinned when it started; {} for the defaults.
			req.Accounts = copyAccounts(mgr.meta.Accounts)
			if req.Accounts == nil {
				req.Accounts = map[string]string{}
			}
			// The task's engine and model are its agents' unless they ask for others.
			if engine == "" && mgr.meta.Engine == "harness" {
				req.Engine, req.Model = "harness", cmpOr(a.Model, mgr.meta.Model)
			} else if engine == "" && a.Model == "" && mgr.meta.Model != "" {
				req.Model = mgr.meta.Model
			}
		}
		switch engine {
		case "claude-code":
			req.Engine = ""
			if s.agentOf(req.Model) == "codex" {
				req.Model = ""
			}
		case "codex":
			req.Engine, req.Provider = "", "codex"
		case "harness":
			req.Engine = "harness"
		}
		if acct := strings.TrimSpace(a.Account); acct != "" {
			if err := s.pinAgentAccount(&req, acct); err != nil {
				return nil, err
			}
		}
		// Where it works: its workspace, in your guest unless it's own-guest (worktree.go).
		note := ""
		if task {
			share, why, err := s.planWorkspace(ctx, mgr, workspace, &req)
			if err != nil {
				return nil, err
			}
			req.Share, note = share, why
			if share != nil {
				req.Guest, req.Placement = mgr.view().Guest, authapi.Placement{Authority: s.authName()}
			}
			// The task's PRs are pinned to its repo and base as they are now (decision.go).
			s.ensurePin(ctx, mgr)
			if req.Share == nil && !req.ReadOnly {
				req.WorkBranch = agentWorkBranch(mgr.meta.ID, req.Name) // its own guest checks it out
			}
		}
		var view any
		var err error
		if req.Share != nil {
			var t *thread
			if t, err = s.createThread(req); err == nil {
				view = s.viewOf(t)
			}
		} else {
			view, err = s.createPlaced(ctx, req)
		}
		if err != nil {
			return nil, err
		}
		var v struct{ ID, Title, Authority, Name, Model, Engine string }
		b, _ := json.Marshal(view)
		json.Unmarshal(b, &v)
		if v.ID != "" && v.Authority != "" && v.Authority != s.authName() {
			s.noteRemoteAgent(mgr, v.ID, v.Authority)
		}
		if req.Name != "" && task {
			mgr.event(ruxEv("rux_agent", "op", "spawn", "name", req.Name, "id", v.ID, "role", req.Role, "title", v.Title))
		}
		if req.Name != "" && req.Share != nil {
			sh := req.Share
			var where string
			switch sh.Mode {
			case authapi.WorkspaceShared:
				where = fmt.Sprintf("in your guest, working in your checkout %s itself (on %s)", sh.Worktree, sh.Base)
			case authapi.WorkspaceNone:
				where = fmt.Sprintf("in your guest, in an empty folder %s (no checkout)", sh.Worktree)
			default:
				where = fmt.Sprintf("in your guest, in the worktree %s on branch %s (from %s's last commit); you can read its work there (git diff %s...%s)", sh.Worktree, sh.Branch, sh.Base, sh.Base, sh.Branch)
				if req.ReadOnly {
					where = fmt.Sprintf("in your guest, in a detached worktree %s of %s", sh.Worktree, sh.Base)
				}
			}
			if req.ReadOnly {
				where += ", with read access (no editing tools, no pushes)"
			}
			if note != "" {
				note = " " + note
			}
			return textContent(fmt.Sprintf("Started agent %s (thread %s, %q) %s.%s It starts in a few seconds; you'll get a message when it finishes a turn, or wait for it with wait_agents. Refer to it by its name in send_message, read_thread and wait_agents. Link it for the user as [%s](rux:thread/%s/%s).",
				req.Name, v.ID, v.Title, where, note, req.Name, mgr.meta.ID, req.Name)), nil
		}
		if task {
			if note != "" {
				note = " " + note
			}
			return textContent(fmt.Sprintf("Started agent %s (thread %s, %q) on %s.%s Its guest takes a minute or two to come up; you'll get a message when it finishes a turn, or wait for it with wait_agents. Refer to it by its name in send_message, read_thread and wait_agents. Link it for the user as [%s](rux:thread/%s/%s).", req.Name, v.ID, v.Title, cmpOr(v.Authority, s.authName()), note, req.Name, mgr.meta.ID, req.Name)), nil
		}
		// A manager's or the lead's thread: a thread of its own in the project, not an agent.
		ignored := ""
		if strings.TrimSpace(a.Name) != "" || strings.TrimSpace(a.Role) != "" {
			ignored = " (name and role are for a task's agents, so they were left out: it's a thread of its own)"
		}
		return textContent(fmt.Sprintf("Started thread %s (%q) on %s%s. Its guest takes a minute or two to come up; you'll get a message when it finishes a turn, or wait for it with wait_agents. Refer to it by its thread id %s in send_message, read_thread and wait_agents. Link it for the user as [%s](rux:thread/%s).",
			v.ID, v.Title, cmpOr(v.Authority, s.authName()), ignored, v.ID, cmpOr(v.Title, v.ID), v.ID)), nil

	case "wait_agents":
		timeout := 600 * time.Second
		if a.TimeoutS > 0 {
			timeout = time.Duration(min(a.TimeoutS, 1800)) * time.Second
		}
		if a.Until != "" && a.Until != "all" && a.Until != "any" {
			return nil, fmt.Errorf(`until is "all" or "any"`)
		}
		out, err := s.waitAgents(ctx, mgr, a.Names, a.Until == "any", timeout)
		if err != nil {
			return nil, err
		}
		return textContent(out), nil

	case "task_results":
		if bossKind(mgr.meta.Kind) {
			return nil, errors.New(`task_results is for a task's orchestrator. The threads you start are threads of their own, not your agents: their results come with their "[rux]" messages, in list_threads and in read_thread`)
		}
		out := resultsText(s.taskResults(mgr))
		if ts := s.rosterOf(mgr).Spend; ts != nil {
			out += "\n" + taskSpendText(ts)
		}
		return textContent(out), nil

	case "request_decision":
		if mgr.meta.Kind != "" || mgr.meta.Parent != "" || mgr.authority != "" {
			return nil, fmt.Errorf("request_decision is for a task's orchestrator (a thread the user started); ask in your reply instead")
		}
		d, err := s.requestDecision(ctx, mgr, decisionReq{Question: a.Question, Options: a.Options, Default: a.Default})
		if err != nil {
			return nil, err
		}
		return textContent("Asked the user (decision " + d.ID + "):\n" + decisionText(d) + fmt.Sprintf("Nothing happens until they tap an option in the app ([the task](rux:thread/%s)); you'll get a message with their answer. Don't ask again meanwhile, and never merge.", mgr.meta.ID)), nil

	case "report_result":
		if mgr.meta.Parent == "" && mgr.authority == "" {
			return nil, fmt.Errorf("report_result is for an agent that another thread started; you weren't started by one, so tell the user instead")
		}
		if strings.TrimSpace(a.Summary) == "" {
			return nil, errors.New("summary is required")
		}
		fields, err := authapi.CleanFields(a.Fields)
		if err != nil {
			return nil, err
		}
		res := authapi.AgentResult{Summary: a.Summary, Status: clipText(strings.TrimSpace(a.Status), 40), Fields: fields, Branch: clipText(strings.TrimSpace(a.Branch), 200)}
		if len(a.Links) > authapi.MaxLinks {
			return nil, fmt.Errorf("at most %d links", authapi.MaxLinks)
		}
		for _, l := range a.Links {
			u := strings.TrimSpace(l.URL)
			if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "rux:") {
				return nil, fmt.Errorf("link %q: an http(s) or rux: URL", u)
			}
			res.Links = append(res.Links, authapi.ResultLink{Title: clipText(cmpOr(strings.TrimSpace(l.Title), u), 200), URL: clipText(u, 2000)})
		}
		if len(a.Files) > authapi.MaxFiles {
			return nil, fmt.Errorf("at most %d files", authapi.MaxFiles)
		}
		res.Files = s.shareResultFiles(ctx, mgr, clipList(a.Files, authapi.MaxFiles, 500))
		if err := s.reportResult(mgr, res); err != nil {
			return nil, err
		}
		go s.noteWork(context.Background(), mgr) // its commit and diff size, for the results
		out := "Reported. The orchestrator and the user see it."
		if s.isWorker(&mgr.meta) {
			out = "Reported. The thread that started you and the user see it."
		}
		for _, f := range res.Files {
			if f.Error != "" {
				out += "\nCouldn't share " + f.Path + ": " + f.Error
			}
		}
		return textContent(out), nil

	case "send_message", "interrupt_thread":
		t, err := s.worker(mgr, a.ThreadID)
		if err != nil {
			return nil, err
		}
		if name == "send_message" {
			if strings.TrimSpace(a.Text) == "" {
				return nil, fmt.Errorf("text is required")
			}
			waking, err := s.enqueueUser(t, wireMsg{T: "user", Text: a.Text}, false)
			if errors.Is(err, errGuestGone) {
				return nil, fmt.Errorf("worker %s: %v", a.ThreadID, err)
			}
			if errors.Is(err, errNoRunner) {
				return nil, fmt.Errorf("worker %s isn't connected (status %s)", a.ThreadID, t.view().Status)
			}
			if err != nil {
				return nil, err
			}
			if waking {
				return textContent(fmt.Sprintf("Worker %s was asleep; its guest is starting, and it gets the message when it's up (about a minute).", a.ThreadID)), nil
			}
			return textContent("Sent."), nil
		}
		t.mu.Lock()
		send, status := t.send, t.meta.Status
		if send != nil {
			select {
			case send <- wireMsg{T: "interrupt"}:
				t.mu.Unlock()
				return textContent("Interrupted."), nil
			default:
			}
		}
		t.mu.Unlock()
		if send == nil && asleepStatus(status) {
			return textContent(fmt.Sprintf("Worker %s is asleep (its guest is stopped), so there's nothing to interrupt.", a.ThreadID)), nil
		}
		if send == nil {
			return nil, fmt.Errorf("worker %s isn't connected (status %s)", a.ThreadID, t.view().Status)
		}
		return nil, fmt.Errorf("worker %s is busy; try again", a.ThreadID)

	case "read_thread":
		t, err := s.worker(mgr, a.ThreadID)
		if err != nil {
			return nil, err
		}
		max := a.MaxChars
		if max <= 0 {
			max = 12000
		}
		txt := t.condensed(max)
		t.mu.Lock()
		spent := usageText(s.usageViewLocked(t, time.Now()), t.meta.Budget)
		t.mu.Unlock()
		if head, rest, ok := strings.Cut(txt, "\n"); ok && spent != "" {
			txt = head + "\n" + spent + "\n" + rest
		}
		return textContent(txt + fmt.Sprintf("\n\nLink it for the user as [%s](rux:thread/%s \"the part worth reading\").", cmpOr(t.view().Title, a.ThreadID), t.view().ID)), nil

	case "view_file":
		t, err := s.worker(mgr, a.ThreadID)
		if err != nil {
			return nil, err
		}
		file := filepath.Base(a.File)
		if file != a.File || strings.HasPrefix(file, ".") {
			return nil, fmt.Errorf("bad file name")
		}
		b, err := os.ReadFile(filepath.Join(t.assetsDir(), file))
		if err != nil {
			return nil, fmt.Errorf("no shared file %q in %s", file, a.ThreadID)
		}
		ctype, _ := assetType(file)
		switch {
		case strings.HasPrefix(ctype, "image/") && ctype != "image/svg+xml":
			if len(b) > 5<<20 {
				return nil, fmt.Errorf("image is too large to view (%d MB)", len(b)>>20)
			}
			return []any{map[string]any{"type": "image", "data": base64.StdEncoding.EncodeToString(b), "mimeType": ctype}}, nil
		case strings.HasPrefix(ctype, "text/") || ctype == "image/svg+xml":
			return textContent(clipText(string(b), 30000)), nil
		}
		return nil, fmt.Errorf("%s is %s; only images and text can be viewed", file, ctype)

	case "remove_thread":
		t, err := s.worker(mgr, a.ThreadID)
		if err != nil {
			return nil, err
		}
		// Archive it, as the app does: it leaves the project's lists and its guest is
		// removed. The transcript stays, and the user can unarchive it.
		v := t.view()
		gone := v.Status == "destroyed" || v.Status == "destroying"
		if v.Archived && gone {
			return textContent("Already archived."), nil
		}
		s.archiveThread(t)
		if gone {
			return textContent("Archived (its guest was already removed)."), nil
		}
		return textContent("Archived; removing its guest."), nil

	case "thread_stats":
		hours := a.Hours
		if hours <= 0 {
			hours = 24
		}
		hours = min(hours, 168)
		s.mu.Lock()
		var ts []*thread
		for _, t := range s.threads {
			if s.inScope(mgr, t) {
				ts = append(ts, t)
			}
		}
		s.mu.Unlock()
		now := time.Now()
		start := now.Truncate(time.Hour).Add(-time.Duration(hours-1) * time.Hour)
		type interval struct {
			Start time.Time `json:"start"`
			End   time.Time `json:"end"`
		}
		type stat struct {
			ID         string     `json:"id"`
			Title      string     `json:"title"`
			Status     string     `json:"status"`
			StartedBy  string     `json:"started_by"`
			Model      string     `json:"model"`
			Branch     string     `json:"branch"`
			Created    time.Time  `json:"created"`
			Updated    time.Time  `json:"updated"`
			Turns      int        `json:"turns"`
			CostUSD    float64    `json:"-"` // not reported: on a subscription it's a misleading API-price estimate
			BusySec    int64      `json:"busy_seconds"`
			ToolCalls  int        `json:"tool_calls"`
			Errors     int        `json:"errors"`
			Shared     int        `json:"shared_files"`
			Working    []interval `json:"working"`
			HourlyTool []int      `json:"tool_calls_per_hour"`
		}
		var out []stat
		tot := struct {
			Threads, Active, Turns, ToolCalls int
			CostUSD                           float64 `json:"-"`
			HourlyTool                        []int
		}{HourlyTool: make([]int, hours)}
		for _, t := range ts {
			t.mu.Lock()
			m := t.meta
			lines := make([][]byte, len(t.events))
			copy(lines, t.events)
			t.mu.Unlock()
			if (m.Status == "destroyed" || m.Archived) && !a.IncludeRemoved {
				continue
			}
			st := stat{ID: m.ID, Title: m.Title, Status: m.Status, Model: s.effectiveModel(m.Model), Branch: m.Branch,
				Created: m.Created, Updated: m.Updated, HourlyTool: make([]int, hours), StartedBy: "user"}
			if st.Status == "destroyed" {
				st.Status = "removed"
			}
			if m.Parent == mgr.meta.ID {
				st.StartedBy = "you"
			}
			var open *time.Time
			for _, l := range lines {
				var se storedEvent
				if json.Unmarshal(l, &se) != nil {
					continue
				}
				ts := time.UnixMilli(se.TS)
				var e struct {
					Type     string
					NumTurns int     `json:"num_turns"`
					Cost     float64 `json:"total_cost_usd"`
					Dur      int64   `json:"duration_ms"`
					Message  struct{ Content json.RawMessage }
				}
				if json.Unmarshal(se.Ev, &e) != nil {
					continue
				}
				switch e.Type {
				case "rux_user":
					if open == nil {
						open = &ts
					}
				case "result":
					st.Turns++
					st.CostUSD += e.Cost
					st.BusySec += e.Dur / 1000
					if open != nil {
						st.Working = append(st.Working, interval{*open, ts})
						open = nil
					}
				case "rux_error":
					st.Errors++
				case "rux_asset":
					st.Shared++
				case "assistant":
					n := bytes.Count(e.Message.Content, []byte(`"type":"tool_use"`))
					st.ToolCalls += n
					if h := int(ts.Sub(start) / time.Hour); n > 0 && h >= 0 && h < hours {
						st.HourlyTool[h] += n
						tot.HourlyTool[h] += n
					}
				}
			}
			if open != nil {
				st.Working = append(st.Working, interval{*open, now}) // still working
			}
			if len(st.Working) > 50 {
				st.Working = st.Working[len(st.Working)-50:]
			}
			tot.Threads++
			if m.Status == "running" || m.Status == "provisioning" || m.Status == "starting" {
				tot.Active++
			}
			tot.Turns += st.Turns
			tot.ToolCalls += st.ToolCalls
			tot.CostUSD += st.CostUSD
			out = append(out, st)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
		b, _ := json.MarshalIndent(map[string]any{"now": now, "hourly_series_start": start, "hours": hours,
			"totals": tot, "threads": out}, "", " ")
		return textContent(string(b)), nil

	case "get_project":
		s.mu.Lock()
		p := s.projects[pid]
		var cp project
		if p != nil {
			cp = *p
		}
		s.mu.Unlock()
		return textContent(fmt.Sprintf("name: %s\nrepo: %s\ndefault branch: %s\ndefault model: %s\ndefault effort: %s\ndefault guest size: %s\nzone (guest types threads may run on): %s\nnotes:\n%s",
			cp.Name, cmpOr(cp.Repo, "(none: blank workspaces)"), cmpOr(cp.Branch, "the repo's default"), cmpOr(cp.Model, "default"),
			cmpOr(cp.Effort, "default"), cmpOr(resourcesText(cp.CPUs, cp.Memory), "default"), cmpOr(strings.Join(cp.Zone, ", "), "any"), cmpOr(cp.Notes, "(none)"))), nil

	case "update_notes":
		if a.Notes == nil {
			return nil, fmt.Errorf("notes is required")
		}
		if len(*a.Notes) > 20000 {
			return nil, fmt.Errorf("notes are limited to 20,000 characters")
		}
		s.mu.Lock()
		p := s.projects[pid]
		if p != nil {
			p.Notes, p.Updated = *a.Notes, time.Now()
			s.saveProjectLocked(p)
		}
		s.mu.Unlock()
		return textContent("Notes updated. New workers get them; running ones pick them up when claude next restarts."), nil
	}
	return nil, fmt.Errorf("unknown tool %q", name)
}

func (t *thread) lastAssistantTextLocked() string {
	for i := len(t.events) - 1; i >= 0 && i >= len(t.events)-400; i-- {
		var se storedEvent
		if json.Unmarshal(t.events[i], &se) != nil || !bytes.Contains(se.Ev, []byte(`"assistant"`)) {
			continue
		}
		if txt := assistantText(se.Ev); txt != "" {
			return txt
		}
	}
	return ""
}

// condensed renders a thread's transcript as plain text for a manager.
func (t *thread) condensed(max int) string {
	t.mu.Lock()
	lines := make([][]byte, len(t.events))
	copy(lines, t.events)
	m := t.meta
	t.mu.Unlock()
	var b strings.Builder
	fmt.Fprintf(&b, "thread %s %q · status %s · branch %s", m.ID, m.Title, m.Status, cmpOr(m.Branch, "default"))
	if r := resourcesText(m.CPUs, m.Memory); r != "" {
		fmt.Fprintf(&b, " · %s", r)
	}
	if a := accountsText(m.Accounts); a != "" {
		fmt.Fprintf(&b, " · accounts %s", a)
	}
	if m.Name != "" {
		fmt.Fprintf(&b, " · agent %s", m.Name)
		if m.Role != "" {
			fmt.Fprintf(&b, " (%s)", m.Role)
		}
	}
	if m.Budget != nil {
		fmt.Fprintf(&b, " · budget %s", budgetText(m.Budget))
	}
	if r := m.Result; r != nil {
		fmt.Fprintf(&b, "\nresult (%s): %s", cmpOr(r.Status, "reported"), r.Summary)
		for _, f := range r.Fields {
			fmt.Fprintf(&b, "\n  %s: %s", f.Key, authapi.FieldText(f.Value))
		}
		for _, l := range r.Links {
			fmt.Fprintf(&b, "\n  link: %s %s", l.Title, l.URL)
		}
		for _, f := range r.Files {
			if f.File != "" {
				fmt.Fprintf(&b, "\n  shared file: %s (%s)", f.File, f.Path)
			}
		}
		if r.Branch != "" {
			fmt.Fprintf(&b, "\n  branch: %s", r.Branch)
		}
	}
	b.WriteString("\n\n")
	tools := map[string]string{}
	for _, l := range lines {
		var se storedEvent
		if json.Unmarshal(l, &se) != nil {
			continue
		}
		var e struct {
			Type, Subtype, Text, Name, Caption, File, Branch, Dir string
			NumTurns                                              int     `json:"num_turns"`
			Cost                                                  float64 `json:"total_cost_usd"`
			Message                                               struct {
				Content json.RawMessage
			}
		}
		if json.Unmarshal(se.Ev, &e) != nil {
			continue
		}
		switch e.Type {
		case "rux_user":
			if strings.HasPrefix(e.Text, wakePrefix) {
				fmt.Fprintf(&b, "RUX: %s\n\n", clipText(e.Text, 500))
			} else {
				fmt.Fprintf(&b, "USER: %s\n\n", e.Text)
			}
		case "rux_imported": // reported by the guest, not queued by rux (a turn typed in a native session)
			fmt.Fprintf(&b, "IMPORTED FROM THE GUEST (not from the user): %s\n\n", clipText(e.Text, 2000))
		case "rux_checkout":
			fmt.Fprintf(&b, "(workspace %s on branch %s)\n", e.Dir, e.Branch)
		case "rux_error":
			fmt.Fprintf(&b, "ERROR: %s\n", e.Text)
		case "rux_agent":
			var g struct{ Op, Name, To, Text string }
			json.Unmarshal(se.Ev, &g)
			switch g.Op {
			case "spawn":
				fmt.Fprintf(&b, "(started agent %s)\n", g.Name)
			case "message":
				fmt.Fprintf(&b, "(the user messaged agent %s directly: %s)\n", g.To, clipText(g.Text, 500))
			case "result":
				fmt.Fprintf(&b, "(agent %s reported its result: %s)\n", g.Name, clipText(g.Text, 500))
			}
		case "rux_decision", "rux_decision_answer", "rux_pr":
			if se.Src != "rux" {
				break // only rux writes these
			}
			var g struct{ Text string }
			json.Unmarshal(se.Ev, &g)
			fmt.Fprintf(&b, "(%s)\n", g.Text)
		case "rux_asset":
			fmt.Fprintf(&b, "[shared file %s: %s]\n", e.File, e.Caption)
		case "result":
			fmt.Fprintf(&b, "(turn done: %d turns)\n\n", e.NumTurns)
		case "assistant":
			var parts []struct {
				Type, Text, Name, ID string
				Input                map[string]any
			}
			json.Unmarshal(e.Message.Content, &parts)
			for _, p := range parts {
				switch p.Type {
				case "text":
					if strings.TrimSpace(p.Text) != "" {
						fmt.Fprintf(&b, "ASSISTANT: %s\n\n", strings.TrimSpace(p.Text))
					}
				case "tool_use":
					arg := ""
					for _, k := range []string{"command", "file_path", "pattern", "url", "query", "description"} {
						if v, ok := p.Input[k].(string); ok {
							arg = v
							break
						}
					}
					tools[p.ID] = p.Name
					fmt.Fprintf(&b, "  [%s] %s\n", p.Name, clipText(strings.ReplaceAll(arg, "\n", " "), 200))
				}
			}
		case "user":
			var parts []struct {
				Type      string
				ToolUseID string `json:"tool_use_id"`
				IsError   bool   `json:"is_error"`
				Content   json.RawMessage
			}
			json.Unmarshal(e.Message.Content, &parts)
			for _, p := range parts {
				if p.Type == "tool_result" && p.IsError {
					var txt string
					if json.Unmarshal(p.Content, &txt) != nil {
						txt = string(p.Content)
					}
					fmt.Fprintf(&b, "  [%s failed] %s\n", tools[p.ToolUseID], clipText(strings.ReplaceAll(txt, "\n", " "), 300))
				}
			}
		}
	}
	out := b.String()
	if len(out) > max {
		out = "…(earlier transcript omitted)\n" + out[len(out)-max:]
	}
	return out
}
