// Package authtui is rux's client of the authority's HTTP API (see docs/rux/authority.md): GET
// /api/pack, the SSE feed GET /api/pack/stream, threads and their events, the workspaces, the IDE
// endpoints; and `rux agent`'s chat (RunChat), the terminal conversation with the lead, a
// project's manager, a thread or a sub-agent. The terminal UI (bare rux) is package tuinext, on
// this client. It holds no private state paths.
package authtui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/termtext"
)

// Client talks to one authority's HTTP API.
type Client struct {
	Base string
	HTTP *http.Client
	// Device names this machine to the authority (default: the host name).
	Device string
}

// NewClient returns a client for the authority at baseURL.
func NewClient(baseURL string) *Client {
	return &Client{Base: strings.TrimRight(baseURL, "/"), HTTP: &http.Client{Timeout: 15 * time.Second}}
}

func (c *Client) do(method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.Base+path, body)
	if err != nil {
		return err
	}
	c.identify(req)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return &APIError{Method: method, Path: path, Status: termtext.Clean(resp.Status), Body: cleanBody(msg)}
	}
	if out == nil {
		return nil
	}
	// Every string the authority sends is cleaned of terminal control sequences before the TUI
	// or the CLI sees it: agents write titles, messages and results.
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	return json.Unmarshal(termtext.CleanJSON(data), out)
}

// cleanBody is an error answer's body as text to show: its JSON strings and the text itself
// cleaned of terminal control sequences.
func cleanBody(msg []byte) string {
	return termtext.Clean(strings.TrimSpace(string(termtext.CleanJSON(msg))))
}

// APIError is a non-2xx answer from the authority.
type APIError struct{ Method, Path, Status, Body string }

func (e *APIError) Error() string {
	return fmt.Sprintf("%s %s: %s %s", e.Method, e.Path, e.Status, e.Body)
}

// Message is the server's own explanation ({"error": "..."}), else the status.
func (e *APIError) Message() string {
	var b struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(e.Body), &b) == nil && b.Error != "" {
		return b.Error
	}
	return strings.TrimSpace(e.Status + " " + e.Body)
}

// errMessage is err as a short sentence for the screen.
func errMessage(err error) string {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Message()
	}
	return err.Error()
}

// Pack is GET /api/pack.
func (c *Client) Pack() (authapi.Pack, error) {
	var p authapi.Pack
	err := c.do("GET", "/api/pack", nil, &p)
	return p, err
}

// Project is the part of GET /api/projects the TUI shows.
type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Repo string `json:"repo"`
	// Dir is the checkout on the authority's machine, for a project made from a local directory.
	Dir      string `json:"dir,omitempty"`
	Threads  int    `json:"threads"`
	Archived int    `json:"archived_threads"`
	Closed   bool   `json:"archived"` // the project itself is archived
	// Zone is the guest types the project's threads may run on, such as container:docker or macos; empty: any.
	Zone []string `json:"zone,omitempty"`
}

// Projects is GET /api/projects.
func (c *Client) Projects() ([]Project, error) {
	var ps []Project
	err := c.do("GET", "/api/projects", nil, &ps)
	return ps, err
}

// Repo is a GitHub repository from GET /api/repos.
type Repo struct {
	Name        string `json:"name"` // owner/name
	Private     bool   `json:"private"`
	Description string `json:"description"`
}

// Repos is GET /api/repos: the user's GitHub repositories. Enabled is false when the authority
// has no GitHub access; Error says why a listing failed.
func (c *Client) Repos() (repos []Repo, enabled bool, errText string, err error) {
	var out struct {
		Enabled bool   `json:"enabled"`
		Repos   []Repo `json:"repos"`
		Error   string `json:"error"`
	}
	err = c.do("GET", "/api/repos", nil, &out)
	return out.Repos, out.Enabled, out.Error, err
}

// DirEntry is a subdirectory in a FsDirs listing.
type DirEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Git  bool   `json:"git"`
}

// DirListing is GET /api/fs/dirs.
type DirListing struct {
	Path      string     `json:"path"`
	Parent    string     `json:"parent"` // empty at the home directory
	Home      string     `json:"home"`
	Git       bool       `json:"git"` // Path is a git checkout
	Dirs      []DirEntry `json:"dirs"`
	Truncated bool       `json:"truncated"`
}

// FsDirs is GET /api/fs/dirs: the subdirectories of path (empty: the home directory) on the
// authority's machine. Only the local socket and loopback may ask.
func (c *Client) FsDirs(path string, hidden bool) (DirListing, error) {
	q := url.Values{}
	if path != "" {
		q.Set("path", path)
	}
	if hidden {
		q.Set("hidden", "1")
	}
	var out DirListing
	err := c.do("GET", "/api/fs/dirs?"+q.Encode(), nil, &out)
	return out, err
}

// CreateProject is POST /api/projects: the project for a GitHub repo (owner/name or a URL), or,
// with dir, for a git checkout on the authority's machine.
func (c *Client) CreateProject(repo, dir string) (Project, error) {
	var p Project
	body := map[string]string{}
	if dir != "" {
		body["dir"] = dir
	} else {
		body["repo"] = repo
	}
	err := c.do("POST", "/api/projects", body, &p)
	return p, err
}

// Threads is GET /api/threads?authority=NAME (empty name: the whole pack).
func (c *Client) Threads(authority string) ([]authapi.ThreadSummary, error) {
	var ts []authapi.ThreadSummary
	path := "/api/threads"
	if authority != "" {
		path += "?authority=" + url.QueryEscape(authority)
	}
	err := c.do("GET", path, nil, &ts)
	return ts, err
}

// StoredEvent is one entry of a thread's event log.
type StoredEvent struct {
	ID int64           `json:"id"`
	TS int64           `json:"ts"`
	Ev json.RawMessage `json:"ev"`
}

// ThreadEvents is GET /api/threads/{id}/events/page: the latest events of a thread.
func (c *Client) ThreadEvents(id string, min int) ([]StoredEvent, error) {
	var out struct {
		Events []StoredEvent `json:"events"`
	}
	err := c.do("GET", fmt.Sprintf("/api/threads/%s/events/page?min=%d", url.PathEscape(id), min), nil, &out)
	return out.Events, err
}

// Send is POST /api/threads/{id}/messages.
func (c *Client) Send(id, text string) error { return c.SendFiles(id, text, nil) }

// Attachment limits, as the authority has them (rux attachments.go): checked here first, so a
// file that's too big says so before it's uploaded.
const (
	maxSendFiles     = 10
	maxSendFileBytes = 25 << 20
	maxSendTotal     = 50 << 20
)

// SendFiles is POST /api/threads/{id}/messages with the files at paths attached.
func (c *Client) SendFiles(id, text string, paths []string) error {
	if len(paths) > maxSendFiles {
		return fmt.Errorf("at most %d files per message", maxSendFiles)
	}
	type file struct {
		Name string `json:"name"`
		Mime string `json:"mime"`
		Data []byte `json:"data"` // base64 in JSON
	}
	var files []file
	total := 0
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			return err
		}
		if st.Size() > maxSendFileBytes {
			return fmt.Errorf("%s is %d MB; each attachment must be under 25 MB", filepath.Base(p), st.Size()>>20)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if total += len(b); total > maxSendTotal {
			return errors.New("the attachments are over 50 MB together")
		}
		files = append(files, file{Name: filepath.Base(p), Mime: mime.TypeByExtension(strings.ToLower(filepath.Ext(p))), Data: b})
	}
	return c.do("POST", "/api/threads/"+url.PathEscape(id)+"/messages", map[string]any{"text": text, "files": files}, nil)
}

// CreateReq is the body of POST /api/threads.
type CreateReq struct {
	Project   string            `json:"project,omitempty"`
	Prompt    string            `json:"prompt"`
	Placement authapi.Placement `json:"placement"`
	Vault     string            `json:"vault,omitempty"`
	CPUs      int               `json:"cpus,omitempty"`   // the guest's CPUs; 0: the project's default
	Memory    string            `json:"memory,omitempty"` // the guest's memory, such as 8G; "": the project's default
}

// CreateThread is POST /api/threads. The response is a thread; only its id is used.
func (c *Client) CreateThread(r CreateReq) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.do("POST", "/api/threads", r, &out)
	return out.ID, err
}

// SSE is one server-sent event.
type SSE struct{ Name, Data string }

// Stream follows an SSE endpoint until ctx ends or the connection drops, calling fn per event.
func (c *Client) Stream(ctx context.Context, path string, fn func(SSE)) error {
	req, err := http.NewRequestWithContext(ctx, "GET", c.Base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	c.identify(req)
	hc := &http.Client{} // no overall timeout: the stream is long-lived
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("GET %s: %s", path, termtext.Clean(resp.Status))
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	var ev SSE
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if ev.Data != "" {
				fn(SSE{Name: termtext.Clean(ev.Name), Data: termtext.CleanData(ev.Data)})
			}
			ev = SSE{}
		case strings.HasPrefix(line, "event:"):
			ev.Name = strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "data:"):
			d := strings.TrimPrefix(line[5:], " ")
			if ev.Data != "" {
				ev.Data += "\n"
			}
			ev.Data += d
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return io.EOF
}

// SubAgentEvents is GET /api/threads/{id}/subagents/{sub}/events/page: a sub-agent's conversation
// (read-only).
func (c *Client) SubAgentEvents(id, sub string, min int) ([]StoredEvent, error) {
	var out struct {
		Events []StoredEvent `json:"events"`
	}
	err := c.do("GET", fmt.Sprintf("/api/threads/%s/subagents/%s/events/page?min=%d", url.PathEscape(id), url.PathEscape(sub), min), nil, &out)
	return out.Events, err
}

// Wake is POST /api/threads/{id}/wake: it starts an asleep thread's guest.
func (c *Client) Wake(id string) error {
	return c.do("POST", "/api/threads/"+url.PathEscape(id)+"/wake", nil, nil)
}

// Interrupt is POST /api/threads/{id}/interrupt: it ends the thread's current turn.
func (c *Client) Interrupt(id string) error {
	return c.do("POST", "/api/threads/"+url.PathEscape(id)+"/interrupt", nil, nil)
}

// InterruptAgents is POST /api/threads/{task}/agents/interrupt: it ends the named agents'
// turns (none named: the task's and every agent's).
func (c *Client) InterruptAgents(task string, names []string) error {
	return c.do("POST", "/api/threads/"+url.PathEscape(task)+"/agents/interrupt", map[string]any{"names": names}, nil)
}

// StartManager is POST /api/projects/{id}/manager: it starts the project's manager with its
// first instruction. The response is the manager thread; only its id is used.
func (c *Client) StartManager(project, text string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.do("POST", "/api/projects/"+url.PathEscape(project)+"/manager", map[string]string{"text": text}, &out)
	return out.ID, err
}

// StartLead is POST /api/lead: it starts the authority's lead agent with its first message.
func (c *Client) StartLead(text string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.do("POST", "/api/lead", map[string]string{"text": text}, &out)
	return out.ID, err
}

// identify tells the authority what this client is, so the pack's monitor lists it as a TUI on
// this machine.
func (c *Client) identify(req *http.Request) {
	req.Header.Set("X-Rux-Client", "tui")
	if c.Device == "" {
		c.Device, _ = os.Hostname()
	}
	req.Header.Set("X-Rux-Device", c.Device)
}

// GuestAction is POST /api/guests/{name}/{sleep|wake|down}. authority names the host the guest is
// on ("" for the one attached); force downs a guest whose thread is mid-turn.
func (c *Client) GuestAction(authority, name, action string, force bool) error {
	q := url.Values{}
	if authority != "" {
		q.Set("authority", authority)
	}
	if force {
		q.Set("force", "1")
	}
	p := "/api/guests/" + url.PathEscape(name) + "/" + action
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	return c.do("POST", p, nil, nil)
}

// Native is POST /api/threads/{id}/native: the runner hands the thread's session to its native
// harness and says how to attach. A thread that is busy (mid-turn, unless force) or has no
// native harness answers with the reason in State and Error, and a non-nil error.
func (c *Client) Native(id string, force bool) (authapi.NativeHandoff, error) {
	return c.native("/api/threads/"+url.PathEscape(id)+"/native", map[string]bool{"force": force})
}

// NativeRelease is POST /api/threads/{id}/native/release: hand the session back to rux now,
// unless a native harness still has it.
func (c *Client) NativeRelease(id string) (authapi.NativeHandoff, error) {
	return c.native("/api/threads/"+url.PathEscape(id)+"/native/release", nil)
}

func (c *Client) native(path string, in any) (authapi.NativeHandoff, error) {
	var out authapi.NativeHandoff
	slow := *c // the runner may finish a turn first
	hc := *c.HTTP
	hc.Timeout = 2 * time.Minute
	slow.HTTP = &hc
	err := slow.do("POST", path, in, &out)
	var ae *APIError
	if errors.As(err, &ae) {
		json.Unmarshal([]byte(ae.Body), &out)
		if out.Error != "" {
			return out, errors.New(out.Error)
		}
		return out, errors.New(ae.Message())
	}
	return out, err
}

// Decide is POST /api/threads/{task}/decision: the user's answer to the question the task's
// orchestrator asked (option's action, such as open_pr, runs), or with decline none of them.
func (c *Client) Decide(task, id, option string, decline bool) (authapi.DecisionOutcome, error) {
	var out authapi.DecisionOutcome
	err := c.do("POST", "/api/threads/"+url.PathEscape(task)+"/decision", map[string]any{"id": id, "option": option, "decline": decline}, &out)
	return out, err
}
