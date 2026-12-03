package review

// Note screenshots. When a reviewer saves a note, the owner (rux's authority) asks a Renderer
// for a picture of the page as the reviewer saw it: the same address, at their viewport size,
// pixel ratio and user agent, scrolled to where they were, with their pin or drawing marked.
//
// The Renderer runs a private review Host on 127.0.0.1 in Render mode. It proxies to the same
// upstream as the reviewer's listener, with the reviewer's own app cookies, and injects mark.js
// instead of the overlay. Headless Chromium, driven over the DevTools protocol, opens a one-time
// URL on it, waits for mark.js to scroll and draw, and captures the viewport.

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

//go:embed mark.js
var markJS []byte

// Shots is told about each note the host stores, so its screenshot can be rendered.
type Shots interface {
	// NoteAdded is called after AddNote, with the reviewer's cookies for the app (the review
	// host's own are removed). It must not block.
	NoteAdded(f Feedback, appCookies []*http.Cookie)
}

// FindBrowser is a Chromium or Chrome binary on this machine, or "".
func FindBrowser() string {
	for _, n := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "chrome"} {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	for _, p := range []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// Renderer renders note screenshots with a headless Chromium.
type Renderer struct {
	// Browser is the Chromium or Chrome binary.
	Browser string
	// Reviews is where each review's app is: the same owner as the reviewers' hosts.
	Reviews Reviews
	// Timeout bounds one render (default 45 s).
	Timeout time.Duration

	// capture is the browser step, replaced by tests.
	capture func(ctx context.Context, pageURL string, vp Viewport, ua string) ([]byte, error)

	once  sync.Once
	base  string
	proxy string // the browser's proxy (shotnet.go)
	err   error
	mu    sync.Mutex
	jobs  map[string]*shotJob
	slots chan struct{}
}

type shotJob struct {
	note    Feedback
	cookies []*http.Cookie
}

// NewRenderer returns a Renderer using browser.
func NewRenderer(browser string, rv Reviews) *Renderer {
	r := &Renderer{Browser: browser, Reviews: rv}
	r.capture = r.chromium
	return r
}

func (r *Renderer) start() error {
	r.once.Do(func() {
		r.jobs = map[string]*shotJob{}
		r.slots = make(chan struct{}, 2) // a browser each; more would starve the machine
		if r.capture == nil {
			r.capture = r.chromium
		}
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			r.err = err
			return
		}
		r.base = "http://" + ln.Addr().String()
		// The browser reaches nothing local but this listener (shotnet.go).
		if r.proxy, r.err = newShotProxy(ln.Addr().String()).start(); r.err != nil {
			ln.Close()
			return
		}
		go http.Serve(ln, &Host{Mode: Render, Reviews: r.Reviews, render: r})
	})
	return r.err
}

func (r *Renderer) job(token string) *shotJob {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.jobs[token]
}

// Render returns a PNG of the note's page as its reviewer saw it, with the note marked.
func (r *Renderer) Render(ctx context.Context, f Feedback, appCookies []*http.Cookie) ([]byte, error) {
	if err := r.start(); err != nil {
		return nil, err
	}
	timeout := r.Timeout
	if timeout == 0 {
		timeout = 45 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	token := Secret()
	r.mu.Lock()
	r.jobs[token] = &shotJob{note: f, cookies: appCookies}
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.jobs, token)
		r.mu.Unlock()
	}()
	next := "/"
	if u, err := url.Parse(f.URL); err == nil && strings.HasPrefix(u.EscapedPath(), "/") {
		next = u.EscapedPath()
		if u.RawQuery != "" {
			next += "?" + u.RawQuery
		}
	}
	page := r.base + Prefix + "shot/" + token + "?next=" + url.QueryEscape(next)
	return r.capture(ctx, page, shotViewport(f.Viewport), f.UA)
}

// shotViewport is the reviewer's viewport, kept to sizes a screenshot can sensibly be.
func shotViewport(v Viewport) Viewport {
	if v.W <= 0 || v.H <= 0 {
		v.W, v.H = 1280, 800
	}
	v.W, v.H = min(max(v.W, 240), 2560), min(max(v.H, 240), 2400)
	if v.DPR < 1 {
		v.DPR = 1
	}
	v.DPR = min(v.DPR, 2) // a 3x phone screenshot is large and no clearer to read
	return v
}

var mobileUA = regexp.MustCompile(`Mobi|Android|iPhone|iPad`)

// chromium starts a headless browser, opens pageURL in it at vp, waits for mark.js and
// captures the viewport.
func (r *Renderer) chromium(ctx context.Context, pageURL string, vp Viewport, ua string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "rux-shot-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	args := []string{"--headless=new", "--remote-debugging-port=0", "--user-data-dir=" + filepath.Join(dir, "profile"),
		"--no-first-run", "--no-default-browser-check", "--disable-gpu", "--disable-dev-shm-usage", "--hide-scrollbars",
		"--mute-audio", "--disable-extensions", "--disable-background-networking", "--disable-sync", "--password-store=basic"}
	if r.proxy == "" {
		return nil, errors.New("screenshots need the renderer's proxy")
	}
	args = append(append(args, chromiumProxyArgs(r.proxy)...), "about:blank")
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		// Chromium won't start its sandbox as root. The page is the agent's app, which the
		// developer opens in their own browser anyway, but outside root the sandbox stays on.
		args = append([]string{"--no-sandbox"}, args...)
	}
	cmd := exec.CommandContext(ctx, r.Browser, args...)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
	}()
	wsURL, err := devtoolsURL(ctx, stderr)
	if err != nil {
		return nil, err
	}
	c, err := dialCDP(ctx, wsURL)
	if err != nil {
		return nil, err
	}
	defer c.close()

	var target struct {
		TargetID string `json:"targetId"`
	}
	if err := c.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank"}, &target); err != nil {
		return nil, err
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := c.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}, &attached); err != nil {
		return nil, err
	}
	s := attached.SessionID
	if err := c.call(ctx, s, "Emulation.setDeviceMetricsOverride", map[string]any{"width": vp.W, "height": vp.H,
		"deviceScaleFactor": vp.DPR, "mobile": mobileUA.MatchString(ua)}, nil); err != nil {
		return nil, err
	}
	if ua != "" {
		if err := c.call(ctx, s, "Emulation.setUserAgentOverride", map[string]any{"userAgent": ua}, nil); err != nil {
			return nil, err
		}
	}
	if err := c.call(ctx, s, "Page.enable", nil, nil); err != nil {
		return nil, err
	}
	loaded := c.await(s, "Page.loadEventFired")
	var nav struct {
		ErrorText string `json:"errorText"`
	}
	if err := c.call(ctx, s, "Page.navigate", map[string]any{"url": pageURL}, &nav); err != nil {
		return nil, err
	}
	if nav.ErrorText != "" {
		return nil, fmt.Errorf("loading the page: %s", nav.ErrorText)
	}
	// Pages that never finish loading (a long poll, a stuck image) still get their picture.
	select {
	case <-loaded:
	case <-time.After(20 * time.Second):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// mark.js waits for the element, scrolls and draws, then resolves this.
	var ev struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
	}
	c.call(ctx, s, "Runtime.evaluate", map[string]any{
		"expression":   `Promise.race([window.__reviewMark || Promise.resolve("no mark"), new Promise(r => setTimeout(() => r("timeout"), 8000))])`,
		"awaitPromise": true, "returnByValue": true}, &ev)
	var shot struct {
		Data string `json:"data"`
	}
	if err := c.call(ctx, s, "Page.captureScreenshot", map[string]any{"format": "png"}, &shot); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(shot.Data)
}

var devtoolsLine = regexp.MustCompile(`DevTools listening on (ws://\S+)`)

// devtoolsURL reads the browser's DevTools WebSocket URL from its stderr.
func devtoolsURL(ctx context.Context, stderr io.Reader) (string, error) {
	found := make(chan string, 1)
	var tail []string
	var mu sync.Mutex
	go func() {
		sc := bufio.NewScanner(stderr)
		sent := false
		for sc.Scan() {
			if !sent {
				if m := devtoolsLine.FindStringSubmatch(sc.Text()); m != nil {
					found <- m[1]
					sent = true
					continue
				}
				mu.Lock()
				tail = append(tail, sc.Text())
				if len(tail) > 8 {
					tail = tail[1:]
				}
				mu.Unlock()
			}
		}
		if !sent {
			close(found)
		}
	}()
	select {
	case u, ok := <-found:
		if ok {
			return u, nil
		}
		mu.Lock()
		defer mu.Unlock()
		return "", fmt.Errorf("the browser exited: %s", strings.Join(tail, " | "))
	case <-time.After(20 * time.Second):
		return "", errors.New("the browser didn't start within 20 s")
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// cdp is a minimal Chrome DevTools Protocol client: calls and one-shot event waits.
type cdp struct {
	c       *websocket.Conn
	mu      sync.Mutex
	next    int
	calls   map[int]chan cdpMsg
	waits   map[string]chan struct{}
	readErr error
	done    chan struct{}
}

type cdpMsg struct {
	ID        int             `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Params    any             `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func dialCDP(ctx context.Context, u string) (*cdp, error) {
	ws, _, err := websocket.Dial(ctx, u, nil)
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(64 << 20) // screenshots arrive as base64 in one message
	c := &cdp{c: ws, calls: map[int]chan cdpMsg{}, waits: map[string]chan struct{}{}, done: make(chan struct{})}
	go c.read()
	return c, nil
}

func (c *cdp) read() {
	defer close(c.done)
	for {
		_, data, err := c.c.Read(context.Background())
		if err != nil {
			c.mu.Lock()
			c.readErr = err
			for id, ch := range c.calls {
				close(ch)
				delete(c.calls, id)
			}
			c.mu.Unlock()
			return
		}
		var m cdpMsg
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		c.mu.Lock()
		if m.ID != 0 {
			if ch := c.calls[m.ID]; ch != nil {
				ch <- m
				delete(c.calls, m.ID)
			}
		} else if ch := c.waits[m.SessionID+" "+m.Method]; ch != nil {
			close(ch)
			delete(c.waits, m.SessionID+" "+m.Method)
		}
		c.mu.Unlock()
	}
}

// await returns a channel closed when the session next sends the event.
func (c *cdp) await(session, method string) <-chan struct{} {
	ch := make(chan struct{})
	c.mu.Lock()
	c.waits[session+" "+method] = ch
	c.mu.Unlock()
	return ch
}

func (c *cdp) call(ctx context.Context, session, method string, params any, out any) error {
	c.mu.Lock()
	if c.readErr != nil {
		c.mu.Unlock()
		return c.readErr
	}
	c.next++
	id := c.next
	ch := make(chan cdpMsg, 1)
	c.calls[id] = ch
	c.mu.Unlock()
	if params == nil {
		params = map[string]any{}
	}
	data, _ := json.Marshal(cdpMsg{ID: id, Method: method, SessionID: session, Params: params})
	if err := c.c.Write(ctx, websocket.MessageText, data); err != nil {
		return err
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return fmt.Errorf("%s: the browser went away", method)
		}
		if m.Error != nil {
			return fmt.Errorf("%s: %s", method, m.Error.Message)
		}
		if out != nil {
			return json.Unmarshal(m.Result, out)
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("%s: %w", method, ctx.Err())
	}
}

func (c *cdp) close() { c.c.Close(websocket.StatusNormalClosure, "") }
