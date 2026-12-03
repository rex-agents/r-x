// Package sim talks to rox-simd, the iOS Simulator helper that runs in macOS Xcode guests
// (docs/research/rox-simd-spec.md): its JSON-lines Unix socket for agents (rux sim), the types
// it returns, and the binary frame format of its WebSocket stream. Refs and diffs of the
// screen as text (refs.go) are rux's, not the helper's.
//
// Field names the spec leaves open are read leniently (see Device.UnmarshalJSON); they are
// listed in docs/rux/sim.md under "Protocol assumptions".
package sim

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DefaultPort is where rox-simd serves HTTP and WebSocket in the guest (127.0.0.1 only).
const DefaultPort = 7790

// SocketPath is the helper's Unix socket for the current user: ~/.rox-simd/sock.
func SocketPath() string {
	if p := os.Getenv("ROX_SIMD_SOCK"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".rox-simd", "sock")
}

// Error codes the helper returns.
const (
	CodeNotFound    = "not_found"
	CodeNotBooted   = "not_booted"
	CodeBooting     = "booting"
	CodeUnsupported = "unsupported"
	CodeBadRequest  = "bad_request"
	CodeTimeout     = "timeout"
	CodeInternal    = "internal"
)

// Error is a helper's {"ok":false,"error":{code,message}}.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	if e.Message == "" {
		return e.Code
	}
	return e.Message
}

// IsCode reports whether err is a helper error with code.
func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

// ErrNoHelper is returned when nothing listens on the socket.
var ErrNoHelper = errors.New("rox-simd isn't running")

// Size is a screen size in pixels.
type Size struct {
	W int `json:"w"`
	H int `json:"h"`
}

// Rect is a frame in screen pixels.
type Rect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// Center is the middle of the rect, rounded to whole pixels.
func (r Rect) Center() (int, int) {
	return int(r.X + r.W/2 + 0.5), int(r.Y + r.H/2 + 0.5)
}

// Contains reports whether the point is inside the rect.
func (r Rect) Contains(x, y float64) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}

// Device is one simulator. On the wire its size is top-level "w"/"h": the device type's
// portrait pixels.
type Device struct {
	UDID    string  `json:"udid"`
	Name    string  `json:"name"`
	Runtime string  `json:"runtime"`
	State   string  `json:"state"`
	Size    Size    `json:"-"`
	Scale   float64 `json:"scale"`
}

// MarshalJSON writes the size as "w"/"h", as rox-simd does.
func (d Device) MarshalJSON() ([]byte, error) {
	type plain Device
	return json.Marshal(struct {
		plain
		W int `json:"w"`
		H int `json:"h"`
	}{plain(d), d.Size.W, d.Size.H})
}

// UnmarshalJSON reads the size as top-level "w"/"h" (the wire format), or as "size":{"w","h"}.
func (d *Device) UnmarshalJSON(b []byte) error {
	type plain Device
	var v struct {
		plain
		W      int   `json:"w"`
		H      int   `json:"h"`
		Sz     *Size `json:"size"`
		Width  int   `json:"width"`
		Height int   `json:"height"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*d = Device(v.plain)
	d.Size = Size{W: max(v.W, v.Width), H: max(v.H, v.Height)}
	if v.Sz != nil && d.Size.W == 0 {
		d.Size = *v.Sz
	}
	return nil
}

// Booted reports whether the device is booted.
func (d Device) Booted() bool { return d.State == "Booted" || d.State == "booted" }

// App is an installed app, or the frontmost one.
type App struct {
	Bundle string `json:"bundle"`
	Name   string `json:"name"`
	// Type is "user" or "system" (apps), and PID the process (snapshot, launch).
	Type string `json:"type,omitempty"`
	PID  int    `json:"pid,omitempty"`
}

// User reports whether the user installed the app.
func (a App) User() bool { return a.Type == "user" }

// Element is one accessibility element on screen.
type Element struct {
	Role       string `json:"role"`
	Label      string `json:"label,omitempty"`
	Value      string `json:"value,omitempty"`
	Identifier string `json:"identifier,omitempty"`
	Enabled    *bool  `json:"enabled,omitempty"`
	Selected   bool   `json:"selected,omitempty"`
	Frame      Rect   `json:"frame"`
	Depth      int    `json:"depth"`
	// Ref is rux's (@e1), not the helper's: set by Refs.
	Ref string `json:"ref,omitempty"`
}

// IsEnabled is true unless the helper said the element is disabled.
func (e Element) IsEnabled() bool { return e.Enabled == nil || *e.Enabled }

// Snapshot is the frontmost app's screen as text.
type Snapshot struct {
	App         App       `json:"app"`
	Size        Size      `json:"size"`
	Orientation string    `json:"orientation,omitempty"`
	Elements    []Element `json:"elements"`
}

// Hello is the stream's first text message, and "size" on a change.
type Hello struct {
	Type string `json:"type"`
	W    int    `json:"w"`
	H    int    `json:"h"`
	// FrameW and FrameH are the encoded frames' size, after max_width. Input is in W, H.
	FrameW      int     `json:"frame_w,omitempty"`
	FrameH      int     `json:"frame_h,omitempty"`
	Scale       float64 `json:"scale,omitempty"`
	Orientation string  `json:"orientation,omitempty"`
	Format      string  `json:"format,omitempty"`
}

// Frame types in the stream's binary messages.
const (
	FrameJPEG = 1
	FrameH264 = 2
)

// FrameHeader is one byte of type and 8 bytes of big-endian timestamp in µs.
const FrameHeader = 9

// ParseFrame splits a binary stream message into its type, timestamp (µs) and payload.
func ParseFrame(b []byte) (typ byte, ts uint64, payload []byte, err error) {
	if len(b) < FrameHeader {
		return 0, 0, nil, fmt.Errorf("frame of %d bytes is shorter than its header", len(b))
	}
	return b[0], binary.BigEndian.Uint64(b[1:9]), b[9:], nil
}

// EncodeFrame is a binary stream message.
func EncodeFrame(typ byte, ts uint64, payload []byte) []byte {
	out := make([]byte, FrameHeader+len(payload))
	out[0] = typ
	binary.BigEndian.PutUint64(out[1:9], ts)
	copy(out[9:], payload)
	return out
}

// Client is a connection to the helper's Unix socket. It's safe for concurrent use; requests go
// one at a time.
type Client struct {
	Path string
	// Timeout bounds each request, unless its context has an earlier deadline (default 60 s).
	Timeout time.Duration

	mu   sync.Mutex
	conn net.Conn
	rd   *bufio.Reader
	next int
}

// Dial connects to the helper at path (SocketPath() when empty).
func Dial(path string) (*Client, error) {
	if path == "" {
		path = SocketPath()
	}
	c := &Client{Path: path}
	if err := c.connect(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Client) connect() error {
	conn, err := net.DialTimeout("unix", c.Path, 3*time.Second)
	if err != nil {
		if _, serr := os.Stat(c.Path); serr != nil {
			return fmt.Errorf("%w: there's no socket at %s", ErrNoHelper, c.Path)
		}
		return fmt.Errorf("%w: %s doesn't answer (%v)", ErrNoHelper, c.Path, err)
	}
	c.conn, c.rd = conn, bufio.NewReaderSize(conn, 1<<16)
	return nil
}

// Close closes the connection.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn = nil
	return err
}

// Do sends one request (op plus fields) and decodes the response into out (may be nil). A
// response with ok false is an *Error.
func (c *Client) Do(ctx context.Context, op string, fields map[string]any, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		if err := c.connect(); err != nil {
			return err
		}
	}
	c.next++
	req := map[string]any{}
	for k, v := range fields {
		req[k] = v
	}
	req["id"], req["op"] = c.next, op
	line, err := json.Marshal(req)
	if err != nil {
		return err
	}
	timeout := c.Timeout
	if timeout == 0 {
		timeout = 60 * time.Second
	}
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	c.conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { c.conn.SetDeadline(time.Now()) })
	defer stop()
	fail := func(err error) error {
		c.conn.Close()
		c.conn = nil
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return &Error{Code: CodeTimeout, Message: fmt.Sprintf("rox-simd didn't answer %s within %s", op, timeout)}
		}
		return fmt.Errorf("rox-simd: %s: %w", op, err)
	}
	if _, err := c.conn.Write(append(line, '\n')); err != nil {
		return fail(err)
	}
	for {
		resp, err := c.rd.ReadBytes('\n')
		if err != nil {
			return fail(err)
		}
		var head struct {
			ID    any    `json:"id"`
			OK    bool   `json:"ok"`
			Error *Error `json:"error"`
		}
		if err := json.Unmarshal(resp, &head); err != nil {
			return fail(fmt.Errorf("bad response %q", truncate(string(resp), 200)))
		}
		if n, ok := head.ID.(float64); ok && int(n) != c.next {
			continue // an answer to a request we gave up on
		}
		if !head.OK {
			if head.Error == nil {
				head.Error = &Error{Code: CodeInternal, Message: "rox-simd said no without saying why"}
			}
			return head.Error
		}
		if out != nil {
			return json.Unmarshal(resp, out)
		}
		return nil
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// Devices lists the simulators.
func (c *Client) Devices(ctx context.Context) ([]Device, error) {
	var out struct {
		Devices []Device `json:"devices"`
	}
	err := c.Do(ctx, "devices", nil, &out)
	return out.Devices, err
}

// Snapshot is the frontmost app's accessibility elements.
func (c *Client) Snapshot(ctx context.Context, udid string, interactiveOnly bool) (Snapshot, error) {
	var out Snapshot
	f := map[string]any{"udid": udid}
	if interactiveOnly {
		f["interactive_only"] = true
	}
	err := c.Do(ctx, "snapshot", f, &out)
	return out, err
}

// TokenPath is the file rox-simd's launch token is in for the current user: ~/.rox-simd/token,
// or ROX_SIMD_TOKEN_FILE. rox-simd's launchd agent writes a fresh one at every start.
func TokenPath() string {
	if p := os.Getenv("ROX_SIMD_TOKEN_FILE"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".rox-simd", "token")
}

// MinTokenLen is the shortest launch token rox-simd accepts.
const MinTokenLen = 32

// ReadToken reads the current user's rox-simd launch token. It's read again for each use,
// since a restarted helper has a new one.
func ReadToken() (string, error) {
	b, err := os.ReadFile(TokenPath())
	if err != nil {
		return "", fmt.Errorf("rox-simd's launch token: %w", err)
	}
	return ParseToken(string(b))
}

// ParseToken checks a launch token as read from its file.
func ParseToken(s string) (string, error) {
	t := strings.TrimSpace(s)
	if len(t) < MinTokenLen || strings.ContainsFunc(t, func(r rune) bool { return r <= ' ' || r >= 0x7f }) {
		return "", errors.New("rox-simd's launch token is missing or malformed; restart rox-simd (rux sim doctor)")
	}
	return t, nil
}

// Authorize adds rox-simd's launch token to a request's headers. rox-simd answers 401 to HTTP
// requests and WebSockets without it.
func Authorize(h http.Header, token string) {
	h.Set("Authorization", "Bearer "+token)
}
