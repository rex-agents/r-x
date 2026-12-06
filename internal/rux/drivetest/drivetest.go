// Package drivetest is a fake rux screen for tests of screen driving (docs/rux/screen-driving.md):
// it opens the authority's drive stream like the web app or the terminal UI does, answers each
// command with a handler, and posts the results. Use it against an httptest server that serves
// the authority's /api/next/drive routes, or point a real screen's tests at it to check the wire.
package drivetest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Agent, Command, Screen, Element and Result are the wire format, as the spec has them.
type Agent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type Command struct {
	ID        string         `json:"id"`
	Agent     Agent          `json:"agent"`
	Action    string         `json:"action"`
	Args      map[string]any `json:"args"`
	TimeoutMs int64          `json:"timeoutMs"`
}

type Size struct {
	W int `json:"w"`
	H int `json:"h"`
}

type Screen struct {
	Client    string    `json:"client"`
	Device    string    `json:"device"`
	Workspace string    `json:"workspace"`
	Route     string    `json:"route"`
	Title     string    `json:"title"`
	Size      Size      `json:"size"`
	Focused   string    `json:"focused,omitempty"`
	Elements  []Element `json:"elements"`
	Text      string    `json:"text,omitempty"`
	Truncated bool      `json:"truncated,omitempty"`
}

type Element struct {
	Ref      string  `json:"ref"`
	Role     string  `json:"role"`
	Name     string  `json:"name"`
	Value    *string `json:"value,omitempty"`
	Checked  *bool   `json:"checked,omitempty"`
	Selected *bool   `json:"selected,omitempty"`
	Expanded *bool   `json:"expanded,omitempty"`
	Disabled bool    `json:"disabled,omitempty"`
	Panel    string  `json:"panel,omitempty"`
	Text     string  `json:"text,omitempty"`
}

type Result struct {
	ID     string  `json:"id"`
	OK     bool    `json:"ok"`
	Error  string  `json:"error,omitempty"`
	Screen *Screen `json:"screen,omitempty"`
}

// Handler answers a command. It runs on a goroutine of its own per command, so one that blocks
// (to test a timeout) doesn't stop the client reading cancels; ctx ends when the authority
// cancels the command. Return nil to post no result.
type Handler func(ctx context.Context, cmd Command) *Result

// Client is a connected fake screen.
type Client struct {
	ID, Device string
	Base       string       // the authority's URL, such as an httptest server's
	HTTP       *http.Client // default http.DefaultClient
	// Header is added to every request (an owner cookie or bearer token, if the server wants one).
	Header http.Header

	Commands chan Command // every command received, in order (buffered; extra ones are dropped)
	Cancels  chan string  // the ids of cancelled commands
	Pings    chan struct{}

	handle Handler
	cancel context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
	inCtx  map[string]context.CancelFunc
	err    error
}

// Connect opens the stream and returns once the authority said hello. Close it when done.
func Connect(ctx context.Context, base, id, device string, h Handler) (*Client, error) {
	c := &Client{ID: id, Device: device, Base: strings.TrimRight(base, "/"), handle: h,
		Commands: make(chan Command, 256), Cancels: make(chan string, 256), Pings: make(chan struct{}, 256),
		done: make(chan struct{}), inCtx: map[string]context.CancelFunc{}}
	return c, c.start(ctx)
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) start(ctx context.Context) error {
	sctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	u := c.Base + "/api/next/drive/stream?client=" + url.QueryEscape(c.ID) + "&device=" + url.QueryEscape(c.Device)
	req, _ := http.NewRequestWithContext(sctx, "GET", u, nil)
	for k, v := range c.Header {
		req.Header[k] = v
	}
	resp, err := c.client().Do(req)
	if err != nil {
		cancel()
		return err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		cancel()
		return fmt.Errorf("drive stream: %s", resp.Status)
	}
	hello := make(chan error, 1)
	go c.read(resp, hello)
	select {
	case err := <-hello:
		if err != nil {
			cancel()
		}
		return err
	case <-ctx.Done():
		cancel()
		return ctx.Err()
	}
}

// read parses the SSE stream: event/data lines, a blank line ends an event, ":" lines are pings.
func (c *Client) read(resp *http.Response, hello chan error) {
	defer close(c.done)
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	var event, data string
	said := false
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, ":"):
			select {
			case c.Pings <- struct{}{}:
			default:
			}
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "data:"):
			data += strings.TrimSpace(line[5:])
		case line == "":
			switch event {
			case "hello":
				if !said {
					said = true
					hello <- nil
				}
			case "drive":
				var cmd Command
				if json.Unmarshal([]byte(data), &cmd) == nil {
					c.run(cmd)
				}
			case "cancel":
				var v struct{ ID string }
				if json.Unmarshal([]byte(data), &v) == nil {
					c.mu.Lock()
					if f := c.inCtx[v.ID]; f != nil {
						f()
					}
					c.mu.Unlock()
					select {
					case c.Cancels <- v.ID:
					default:
					}
				}
			}
			event, data = "", ""
		}
	}
	if !said {
		hello <- fmt.Errorf("drive stream ended before hello: %v", sc.Err())
	}
	c.mu.Lock()
	c.err = sc.Err()
	c.mu.Unlock()
}

func (c *Client) run(cmd Command) {
	select {
	case c.Commands <- cmd:
	default:
	}
	if c.handle == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.mu.Lock()
	c.inCtx[cmd.ID] = cancel
	c.mu.Unlock()
	go func() {
		defer func() {
			c.mu.Lock()
			delete(c.inCtx, cmd.ID)
			c.mu.Unlock()
			cancel()
		}()
		if res := c.handle(ctx, cmd); res != nil && ctx.Err() == nil {
			res.ID = cmd.ID
			c.Post(res)
		}
	}()
}

// Post sends a result (the handler's are sent for you).
func (c *Client) Post(res *Result) (int, error) {
	return c.post("/api/next/drive/result", res)
}

// State says what the screen shows.
func (c *Client) State(workspace, route, title string, visible bool) error {
	code, err := c.post("/api/next/drive/state", map[string]any{"client": c.ID, "workspace": workspace, "route": route, "title": title, "visible": visible})
	if err == nil && code != 200 {
		err = fmt.Errorf("drive state: %d", code)
	}
	return err
}

// Stop is the person taking the screen back.
func (c *Client) Stop() error {
	code, err := c.post("/api/next/drive/stop", map[string]any{"client": c.ID})
	if err == nil && code != 200 {
		err = fmt.Errorf("drive stop: %d", code)
	}
	return err
}

func (c *Client) post(path string, body any) (int, error) {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", c.Base+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range c.Header {
		req.Header[k] = v
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}

// Close ends the stream (the screen closes) and waits for the reader to stop.
func (c *Client) Close() {
	c.cancel()
	select {
	case <-c.done:
	case <-time.After(5 * time.Second):
	}
}

// Next waits for the next command, or fails after d.
func (c *Client) Next(d time.Duration) (Command, bool) {
	select {
	case cmd := <-c.Commands:
		return cmd, true
	case <-time.After(d):
		return Command{}, false
	}
}

// Screen builds a screen of this client with the given elements, a convenience for handlers.
func (c *Client) Screen(workspace, route string, els ...Element) *Screen {
	return &Screen{Client: c.ID, Device: c.Device, Workspace: workspace, Route: route, Size: Size{1280, 800}, Elements: els}
}

// Static answers every command with the same screen (release with none): the simplest screen.
func Static(screen func() *Screen) Handler {
	return func(ctx context.Context, cmd Command) *Result {
		if cmd.Action == "release" {
			return &Result{OK: true}
		}
		return &Result{OK: true, Screen: screen()}
	}
}
