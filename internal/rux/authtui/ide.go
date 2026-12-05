package authtui

// The authority's IDE endpoints (next_ide.go): a thread's workspace files, one file to read or
// write, and a shell over a websocket. File contents come back raw (not cleaned of control
// sequences, so saving doesn't change them); the terminal renderer cleans what it draws.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/rex-agents/r-x/internal/termtext"
)

// IDEFiles is GET /api/next/files: the workspace's files, as paths relative to Root.
type IDEFiles struct {
	Root      string   `json:"root"`
	Paths     []string `json:"paths"`
	Truncated bool     `json:"truncated"`
}

// IDEFile is GET /api/next/file.
type IDEFile struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	Size     int    `json:"size"`
	Binary   bool   `json:"binary,omitempty"`
	TooLarge bool   `json:"too_large,omitempty"`
}

// IDEFiles lists a thread's workspace files.
func (c *Client) IDEFiles(thread string) (IDEFiles, error) {
	var out IDEFiles
	err := c.do("GET", "/api/next/files?thread="+url.QueryEscape(thread), nil, &out)
	return out, err
}

// IDEFile reads one file of a thread's workspace, its content as stored.
func (c *Client) IDEFile(thread, path string) (IDEFile, error) {
	var out IDEFile
	q := url.Values{"thread": {thread}, "path": {path}}
	req, err := http.NewRequest("GET", c.Base+"/api/next/file?"+q.Encode(), nil)
	if err != nil {
		return out, err
	}
	c.identify(req)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return out, &APIError{Method: "GET", Path: "/api/next/file", Status: termtext.Clean(resp.Status), Body: cleanBody(msg)}
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out)
	out.Path = termtext.Clean(out.Path)
	return out, err
}

// IDESaveFile writes one file of a thread's workspace.
func (c *Client) IDESaveFile(thread, path, content string) error {
	return c.do("PUT", "/api/next/file", map[string]string{"thread": thread, "path": path, "content": content}, nil)
}

// TermConn is a shell on the authority (GET /api/next/term): binary messages are the pty's
// bytes both ways, text messages are control ({"type":"resize"}, and hello/exit/error back).
type TermConn struct {
	c      *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.Mutex
}

// TermEvent is a control message from the authority: hello (with the label), exit (with the
// code) or error (with the text).
type TermEvent struct {
	Type  string `json:"type"`
	Label string `json:"label,omitempty"`
	Code  int    `json:"code,omitempty"`
	Text  string `json:"text,omitempty"`
}

// DialTerm opens a shell: target is "host" or "thread:ID".
func (c *Client) DialTerm(target string) (*TermConn, error) {
	u := c.Base + "/api/next/term?target=" + url.QueryEscape(target)
	switch {
	case strings.HasPrefix(u, "https://"):
		u = "wss://" + strings.TrimPrefix(u, "https://")
	case strings.HasPrefix(u, "http://"):
		u = "ws://" + strings.TrimPrefix(u, "http://")
	}
	hc := &http.Client{} // the websocket library wants no client timeout: it lives as long as the shell
	if c.HTTP != nil {
		hc.Transport = c.HTTP.Transport
	}
	if c.Device == "" {
		c.identify(&http.Request{Header: http.Header{}})
	}
	h := http.Header{"X-Rux-Client": {"tui"}, "X-Rux-Device": {c.Device}}
	ctx, cancel := context.WithCancel(context.Background())
	dctx, dcancel := context.WithTimeout(ctx, 20*time.Second)
	defer dcancel()
	ws, resp, err := websocket.Dial(dctx, u, &websocket.DialOptions{HTTPClient: hc, HTTPHeader: h})
	if err != nil {
		cancel()
		if resp != nil && resp.Body != nil {
			msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			if len(bytes.TrimSpace(msg)) > 0 {
				return nil, fmt.Errorf("terminal: %s", cleanBody(msg))
			}
		}
		return nil, err
	}
	ws.SetReadLimit(1 << 20)
	return &TermConn{c: ws, ctx: ctx, cancel: cancel}, nil
}

// Read waits for the next message: pty output (ev nil) or a control event.
func (t *TermConn) Read() (out []byte, ev *TermEvent, err error) {
	typ, data, err := t.c.Read(t.ctx)
	if err != nil {
		return nil, nil, err
	}
	if typ == websocket.MessageBinary {
		return data, nil, nil
	}
	var e TermEvent
	if json.Unmarshal(data, &e) != nil {
		return nil, &TermEvent{Type: "unknown"}, nil
	}
	e.Label, e.Text = termtext.Clean(e.Label), termtext.Clean(e.Text)
	return nil, &e, nil
}

// Write sends keys to the shell.
func (t *TermConn) Write(b []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.c.Write(t.ctx, websocket.MessageBinary, b)
}

// Resize sets the pty's size.
func (t *TermConn) Resize(cols, rows int) error {
	b, _ := json.Marshal(map[string]any{"type": "resize", "cols": cols, "rows": rows})
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.c.Write(t.ctx, websocket.MessageText, b)
}

// Close hangs up.
func (t *TermConn) Close() error {
	defer t.cancel()
	return t.c.Close(websocket.StatusNormalClosure, "closed")
}
