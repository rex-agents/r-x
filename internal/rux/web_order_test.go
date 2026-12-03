package rux

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// The web app's transcript keeps every message above the replies it prompted, live and after a
// reload. Claude Code takes a message sent mid-turn into the running turn and ends both with one
// result, so the app can't pair results with messages; it once sent the rest of the turn to the
// oldest open one, which put each later message below its reply. This drives the real page in
// headless Chrome (skipped where there's none; GitHub's runners have it).
func TestWebTranscriptOrder(t *testing.T) {
	s, th, _ := testServer(t)
	app, _ := s.routes()
	srv := httptest.NewServer(s.userOnly(app)) // with the web app's request checks, as rux serve has
	t.Cleanup(srv.Close)

	ev := func(format string, args ...any) { th.event(json.RawMessage(fmt.Sprintf(format, args...))) }
	user := func(text string) { ev(`{"type":"rux_user","text":%q,"mid":%q}`, text, "m-"+text) }
	queued := func(text string) { ev(`{"type":"rux_queued","text":%q,"mid":%q}`, text, "m-"+text) }
	tool := func(id string) {
		ev(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":%q,"name":"Bash","input":{"command":"sleep 3"}}]}}`, id)
	}
	toolDone := func(id string) {
		ev(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"content":"done"}]}}`, id)
	}
	reply := func(text string) {
		ev(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":%q}]}}`, text)
	}
	result := func() { ev(`{"type":"result","subtype":"success","duration_ms":3000,"num_turns":2}`) }

	// Before the page opens: a turn with a message folded into it, as Claude Code does.
	user("MSG-1")
	tool("t1")
	queued("MSG-2")
	user("MSG-2")
	toolDone("t1")
	reply("REPLY-1+2")
	result()

	b := startChrome(t)
	b.navigate(srv.URL + "/#/t/t1")
	want := []string{"MSG-1", "MSG-2", "REPLY-1+2"}
	b.waitOrder(want)

	// Live: a turn with a message sent mid-turn; then the next, which must not land in the
	// turn before it; then two sent at once; then one the agent keeps for a turn of its own.
	user("MSG-3")
	tool("t3")
	queued("MSG-4")
	user("MSG-4")
	toolDone("t3")
	reply("REPLY-3+4")
	result()
	user("MSG-5")
	tool("t5")
	toolDone("t5")
	reply("REPLY-5")
	result()
	queued("MSG-6")
	queued("MSG-7")
	user("MSG-6")
	user("MSG-7")
	tool("t6")
	toolDone("t6")
	reply("REPLY-6+7")
	result()
	user("MSG-8")
	tool("t8")
	user("MSG-9")
	toolDone("t8")
	reply("REPLY-8")
	result()
	tool("t9") // the agent's own turn for MSG-9
	toolDone("t9")
	reply("REPLY-9")
	result()
	want = append(want, "MSG-3", "MSG-4", "REPLY-3+4", "MSG-5", "REPLY-5", "MSG-6", "MSG-7", "REPLY-6+7",
		"MSG-8", "MSG-9", "REPLY-8", "REPLY-9")
	b.waitOrder(want)
	if n := b.evalInt(`document.querySelectorAll(".tx .user.queued").length`); n != 0 {
		t.Errorf("%d queued bubbles left after their messages were delivered", n)
	}
	// REPLY-9 is a reply in a turn of its own, not loose in the transcript.
	if b.evalInt(`[...document.querySelectorAll(".tx .turn .amsg .text")].filter(e => e.textContent.trim() === "REPLY-9").length`) != 1 {
		t.Errorf("REPLY-9 isn't a turn's reply")
	}

	// Reloaded, the same order.
	b.navigate("about:blank")
	b.navigate(srv.URL + "/#/t/t1")
	b.waitOrder(want)
}

// browser is headless Chrome driven over the DevTools protocol, enough to load a page and
// evaluate expressions in it.
type browser struct {
	t    *testing.T
	c    *websocket.Conn
	mu   sync.Mutex
	next int
}

func startChrome(t *testing.T) *browser {
	t.Helper()
	bin := os.Getenv("RUX_TEST_CHROME")
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "chrome"} {
		if bin != "" {
			break
		}
		bin, _ = exec.LookPath(name)
	}
	if bin == "" {
		t.Skip("no Chrome or Chromium (set RUX_TEST_CHROME)")
	}
	// A loaded CI runner now and then starts Chrome that never comes up: one more try, then
	// fail with what Chrome said.
	var err error
	for try := 1; try <= 2; try++ {
		var wsURL string
		if wsURL, err = launchChrome(t, bin); err == nil {
			c, _, err := websocket.Dial(context.Background(), wsURL, nil)
			if err != nil {
				t.Fatal(err)
			}
			c.SetReadLimit(64 << 20)
			t.Cleanup(func() { c.CloseNow() })
			return &browser{t: t, c: c}
		}
		t.Logf("starting Chrome (try %d): %v", try, err)
	}
	t.Fatalf("Chrome didn't start: %v", err)
	return nil
}

// chromeStderr keeps what Chrome writes to stderr and spots the line where it says its
// DevTools endpoint is up.
type chromeStderr struct {
	mu    sync.Mutex
	buf   []byte
	ready chan string // the browser's DevTools URL, once
	sent  bool
}

var devToolsRe = regexp.MustCompile(`DevTools listening on (ws://\S+)`)

func (w *chromeStderr) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) < 64<<10 {
		w.buf = append(w.buf, p...)
	}
	if m := devToolsRe.FindSubmatch(w.buf); m != nil && !w.sent {
		w.sent = true
		w.ready <- string(m[1])
	}
	return len(p), nil
}

func (w *chromeStderr) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.TrimSpace(string(w.buf))
}

// launchChrome starts headless Chrome and returns the DevTools URL of its page. Chrome says
// where DevTools listens on stderr; it exiting, or saying nothing for 20s, is an error carrying
// its stderr. The process goes when the test ends.
func launchChrome(t *testing.T, bin string) (string, error) {
	// Not t.TempDir: Chrome's helpers can still be writing to it when the test ends.
	dir, err := os.MkdirTemp("", "rux-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	ctx, cancel := context.WithCancel(context.Background())
	stderr := &chromeStderr{ready: make(chan string, 1)}
	cmd := exec.CommandContext(ctx, bin, "--headless=new", "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage",
		"--no-first-run", "--no-default-browser-check", "--remote-debugging-port=0", "--user-data-dir="+dir, "about:blank")
	cmd.Stderr = stderr
	cmd.WaitDelay = 5 * time.Second // Chrome's helpers can hold stderr open after it's gone
	if err := cmd.Start(); err != nil {
		cancel()
		t.Skipf("starting %s: %v", bin, err)
	}
	exited := make(chan struct{}) // closed once Chrome is gone, with waitErr set
	var waitErr error
	go func() { waitErr = cmd.Wait(); close(exited) }()
	t.Cleanup(func() { cancel(); <-exited })
	stop := func(err error) (string, error) { cancel(); <-exited; return "", err }

	var browserURL string
	select {
	case browserURL = <-stderr.ready:
	case <-exited:
		return "", fmt.Errorf("%s exited (%v): %s", bin, waitErr, stderr)
	case <-time.After(20 * time.Second):
		return stop(fmt.Errorf("%s said nothing of DevTools in 20s: %s", bin, stderr))
	}
	u, err := url.Parse(browserURL)
	if err != nil {
		return stop(fmt.Errorf("DevTools URL %q: %v", browserURL, err))
	}
	// The page target (about:blank) can show up a moment after DevTools does.
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		var targets []struct{ Type, WebSocketDebuggerURL string }
		if resp, err := http.Get("http://" + u.Host + "/json/list"); err == nil {
			json.NewDecoder(resp.Body).Decode(&targets)
			resp.Body.Close()
		}
		for _, tg := range targets {
			if tg.Type == "page" {
				return tg.WebSocketDebuggerURL, nil
			}
		}
	}
	return stop(fmt.Errorf("no page in Chrome: %s", stderr))
}

// call sends a DevTools command and returns its result.
func (b *browser) call(method string, params any) json.RawMessage {
	b.t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.next++
	id := b.next
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	msg, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err := b.c.Write(ctx, websocket.MessageText, msg); err != nil {
		b.t.Fatal(err)
	}
	for {
		_, data, err := b.c.Read(ctx)
		if err != nil {
			b.t.Fatalf("%s: %v", method, err)
		}
		var r struct {
			ID     int
			Result json.RawMessage
			Error  *struct{ Message string }
		}
		if json.Unmarshal(data, &r) != nil || r.ID != id {
			continue // an event, or another reply
		}
		if r.Error != nil {
			b.t.Fatalf("%s: %s", method, r.Error.Message)
		}
		return r.Result
	}
}

func (b *browser) navigate(url string) {
	b.t.Helper()
	b.call("Page.navigate", map[string]any{"url": url})
}

func (b *browser) eval(expr string, v any) {
	b.t.Helper()
	var r struct {
		Result struct{ Value json.RawMessage }
	}
	json.Unmarshal(b.call("Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true}), &r)
	json.Unmarshal(r.Result.Value, v)
}

func (b *browser) evalInt(expr string) int {
	b.t.Helper()
	var n int
	b.eval(expr, &n)
	return n
}

// order is the transcript as you read it: your messages and the agent's replies, top to bottom.
func (b *browser) order() []string {
	var got []string
	b.eval(`[...document.querySelectorAll(".tx .ub, .tx .text")].map(e => e.textContent.trim())`, &got)
	return got
}

// waitOrder waits for the transcript to read want, and fails with what it reads instead.
func (b *browser) waitOrder(want []string) {
	b.t.Helper()
	var got []string
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if got = b.order(); strings.Join(got, " | ") == strings.Join(want, " | ") {
			return
		}
		if len(got) >= len(want) && got[len(got)-1] == want[len(want)-1] {
			break // all there, in the wrong order
		}
	}
	b.t.Fatalf("transcript reads\n  %s\nwant\n  %s", strings.Join(got, " | "), strings.Join(want, " | "))
}
