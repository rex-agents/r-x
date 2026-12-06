package authtui

// Agents driving a rux screen (docs/rux/drive.md), the client's side of the wire: the stream of
// commands for this screen, what the screen shows, the results, and the person taking the screen
// back. The terminal UI (tuinext/drive.go) acts on the commands; the authority's broker
// (drive.go in package rux) queues them and answers the agents' screen_look / screen_act tools.

import (
	"context"
	"net/url"
)

// DriveAgent is who sent a command: the lead or a helper thread, by name.
type DriveAgent struct {
	ID   string `json:"id"`   // THREAD or THREAD/SUB
	Name string `json:"name"` // "impl-claude", "lead"
	Kind string `json:"kind"` // lead | helper
}

// DriveArgs are an action's arguments (each action uses some of them).
type DriveArgs struct {
	Ref       string  `json:"ref,omitempty"`
	Text      string  `json:"text,omitempty"`
	Submit    bool    `json:"submit,omitempty"`
	Clear     bool    `json:"clear,omitempty"`
	Key       string  `json:"key,omitempty"`
	DY        float64 `json:"dy,omitempty"`
	Value     string  `json:"value,omitempty"`
	Workspace string  `json:"workspace,omitempty"`
	Route     string  `json:"route,omitempty"`
}

// DriveCommand is one action an agent asks this screen to do (the stream's "drive" event).
type DriveCommand struct {
	ID        string     `json:"id"`
	Agent     DriveAgent `json:"agent"`
	Action    string     `json:"action"` // look click double_click right_click hover type press scroll select navigate release
	Args      DriveArgs  `json:"args"`
	TimeoutMs int        `json:"timeoutMs,omitempty"`
}

// DriveElement is something on the screen an agent can act on, by its ref.
type DriveElement struct {
	Ref      string `json:"ref"`
	Role     string `json:"role"`
	Name     string `json:"name"`
	Value    string `json:"value,omitempty"`
	Checked  *bool  `json:"checked,omitempty"`
	Selected *bool  `json:"selected,omitempty"`
	Expanded *bool  `json:"expanded,omitempty"`
	Disabled *bool  `json:"disabled,omitempty"`
	Panel    string `json:"panel,omitempty"`
	Text     string `json:"text,omitempty"`
}

// DriveSize is the screen's size: columns and rows in a terminal.
type DriveSize struct {
	W int `json:"w"`
	H int `json:"h"`
}

// DriveScreen is what the screen shows, as an agent reads it.
type DriveScreen struct {
	Client    string         `json:"client"`
	Device    string         `json:"device"`
	Workspace string         `json:"workspace"`
	Route     string         `json:"route"`
	Title     string         `json:"title"`
	Size      DriveSize      `json:"size"`
	Focused   string         `json:"focused,omitempty"`
	Elements  []DriveElement `json:"elements"`
	Text      string         `json:"text,omitempty"`
	Truncated bool           `json:"truncated,omitempty"`
}

// DriveState is POST /api/next/drive/state: what this client shows.
type DriveState struct {
	Client    string `json:"client"`
	Workspace string `json:"workspace"`
	Route     string `json:"route"`
	Visible   bool   `json:"visible"`
	Title     string `json:"title"`
}

// DriveResult is POST /api/next/drive/result: how a command went, and the screen after it.
type DriveResult struct {
	ID     string       `json:"id"`
	OK     bool         `json:"ok"`
	Error  string       `json:"error,omitempty"`
	Screen *DriveScreen `json:"screen,omitempty"`
}

// DriveStream follows GET /api/next/drive/stream for this client until ctx ends or the
// connection drops: hello, drive and cancel events.
func (c *Client) DriveStream(ctx context.Context, client, device string, fn func(SSE)) error {
	q := url.Values{"client": {client}, "device": {device}}
	return c.Stream(ctx, "/api/next/drive/stream?"+q.Encode(), fn)
}

// DriveState is POST /api/next/drive/state.
func (c *Client) DriveState(s DriveState) error {
	return c.do("POST", "/api/next/drive/state", s, nil)
}

// DriveResult is POST /api/next/drive/result.
func (c *Client) DriveResult(r DriveResult) error {
	return c.do("POST", "/api/next/drive/result", r, nil)
}

// DriveStop is POST /api/next/drive/stop: the person took the screen back.
func (c *Client) DriveStop(client string) error {
	return c.do("POST", "/api/next/drive/stop", map[string]string{"client": client}, nil)
}
