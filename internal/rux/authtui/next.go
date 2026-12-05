package authtui

// The /next workspace and design conversation API (internal/rux/next_workspace.go,
// next_design.go), for the terminal UI (internal/rux/tuinext).

import (
	"encoding/json"
	"net/url"
	"strconv"
	"time"
)

// WorkspaceState is GET /api/next/workspace: the version in use and its document.
type WorkspaceState struct {
	Rev       int             `json:"rev"`
	Unchanged bool            `json:"unchanged"`
	Cursor    int             `json:"cursor"`
	CanUndo   bool            `json:"canUndo"`
	CanRedo   bool            `json:"canRedo"`
	Entry     *WorkspaceEntry `json:"entry"`
	Doc       json.RawMessage `json:"doc"`
}

// WorkspaceEntry is one version of the workspace.
type WorkspaceEntry struct {
	V     int       `json:"v"`
	At    time.Time `json:"at"`
	By    string    `json:"by"`
	Who   string    `json:"who"`
	Label string    `json:"label"`
}

// Workspace is GET /api/next/workspace?rev=N (Unchanged when the revision is still rev).
func (c *Client) Workspace(rev int) (WorkspaceState, error) {
	var out WorkspaceState
	path := "/api/next/workspace"
	if rev > 0 {
		path += "?rev=" + strconv.Itoa(rev)
	}
	return out, c.do("GET", path, nil, &out)
}

// CommitWorkspace is POST /api/next/workspace: a new version of the document.
func (c *Client) CommitWorkspace(doc json.RawMessage, label string) (WorkspaceState, error) {
	var out WorkspaceState
	return out, c.do("POST", "/api/next/workspace", map[string]any{"doc": doc, "label": label, "by": "you"}, &out)
}

// MoveWorkspace is POST /api/next/workspace/move: undo, redo, or restore version v.
func (c *Client) MoveWorkspace(op string, v int) (WorkspaceState, error) {
	var out WorkspaceState
	return out, c.do("POST", "/api/next/workspace/move", map[string]any{"op": op, "v": v}, &out)
}

// WorkspaceViewing is POST /api/next/workspace/viewing: the workspace on screen, so the lead
// changes that one by default.
func (c *Client) WorkspaceViewing(name, device string) error {
	return c.do("POST", "/api/next/workspace/viewing", map[string]any{"name": name, "device": device}, nil)
}

// DesignTurn is one turn of a design conversation.
type DesignTurn struct {
	Role     string    `json:"role"`
	Text     string    `json:"text"`
	At       time.Time `json:"at"`
	Problems []string  `json:"problems"`
	Version  int       `json:"version"`
	Error    string    `json:"error"`
	Scope    string    `json:"scope"`
}

// DesignConv is a design conversation with the composer.
type DesignConv struct {
	ID     string       `json:"id"`
	Title  string       `json:"title"`
	Status string       `json:"status"` // idle or composing
	Phase  string       `json:"phase"`
	Turns  []DesignTurn `json:"turns"`
}

// DesignClient says where the person is.
type DesignClient struct {
	Kind string `json:"kind"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

// Design is POST /api/next/design: ask the composer for a change; it answers with the
// conversation's id at once and works in the background.
func (c *Client) Design(conversation, prompt, workspace string, client DesignClient) (string, error) {
	var out struct {
		Conversation string `json:"conversation"`
	}
	err := c.do("POST", "/api/next/design", map[string]any{"conversation": conversation, "prompt": prompt, "workspace": workspace, "client": client}, &out)
	return out.Conversation, err
}

// DesignConversation is GET /api/next/design/{id}.
func (c *Client) DesignConversation(id string) (DesignConv, error) {
	var out DesignConv
	return out, c.do("GET", "/api/next/design/"+url.PathEscape(id), nil, &out)
}

// GetJSON is a GET of any authority API path, decoded into out.
func (c *Client) GetJSON(path string, out any) error { return c.do("GET", path, nil, out) }

// Call is a write to an authority API path (a workspace's "api" action, internal/rux/wsdata),
// with an optional JSON body; the answer is ignored.
func (c *Client) Call(method, path string, body map[string]any) error {
	if body == nil {
		return c.do(method, path, nil, nil)
	}
	return c.do(method, path, body, nil)
}
