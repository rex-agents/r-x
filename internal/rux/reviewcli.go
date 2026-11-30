package rux

// rux review, the agent's side of the review host (review.go, docs/rux/review.md).

import (
	"bytes"
	"context"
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
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/rex-agents/r-x/internal/sim"
)

const reviewLong = `Let people use your running dev server in their browser and leave notes on it: pins on
elements, drawings and page notes. Notes go to the thread's review queue; the developer
picks the ones that matter and sends them to you as a message. So after starting a review,
end your turn. Don't poll or wait for notes.

  --port N        the dev server's port in this guest
  --url URL       or its URL, e.g. http://localhost:5173/shop (sets the port and path)
  --path /P       the page reviewers start on (default /)
  -t, --title T   what's being reviewed, e.g. "Checkout redesign"
  -- CMD...       start the dev server with CMD (in the background, logged to
                  ~/.rux/review/), wait for it to answer, then review it. Without
                  --port, the port is read from the URL the server prints.

The dev server must listen on 127.0.0.1 (or 0.0.0.0) in this guest; one that listens
only on ::1 can't be reached: start it with --host 127.0.0.1.

  --sim [DEVICE]  review an iOS simulator instead (in a macOS Xcode guest): reviewers see
                  its screen live in their browser, tap, swipe and type on it, and leave
                  notes. DEVICE is a name or udid (default: the booted one); with --port,
                  rox-simd's web port (default 7790).

rux review again   you changed the app: notes you were sent are marked done, and a
                   new round starts with the same link
rux review ls      reviews of this thread, their links and how many notes they have
rux review stop    end a review (its links stop working)`

// reviewEndpoint is the authority's /review URL for this thread, beside RUX_UI_URL.
func reviewEndpoint(path string) (string, string, error) {
	ui, tok, err := uiEndpoint()
	if err != nil {
		return "", "", err
	}
	u, err := url.Parse(ui)
	if err != nil {
		return "", "", err
	}
	u.Path = "/review" + path
	return u.String(), tok, nil
}

func reviewRequest(method, path string, body any, out any) error {
	endpoint, tok, err := reviewEndpoint(path)
	if err != nil {
		return err
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, endpoint, rd)
	req.Header.Set("Authorization", "Bearer "+tok)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: 3 * time.Minute}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return errors.New(strings.TrimSpace(string(b)))
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

func reviewFail(err error) {
	fmt.Fprintln(os.Stderr, "rux review:", err)
	os.Exit(1)
}

func runReview(args []string) {
	if len(args) > 0 {
		switch args[0] {
		case "ls", "list":
			reviewList()
			return
		case "stop":
			reviewStop(args[1:])
			return
		case "again":
			reviewAgain(args[1:])
			return
		case "-h", "--help", "help":
			fmt.Println(usageLine("review") + "\n\n" + reviewLong)
			return
		}
	}
	usage := usageLine("review")
	port, path, title, rawURL := 0, "", "", ""
	simReview, simDevice := false, ""
	var cmd []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		next := func() string {
			i++
			if i >= len(args) {
				usageExit(usage)
			}
			return args[i]
		}
		switch a {
		case "--port", "-p":
			n, err := strconv.Atoi(next())
			if err != nil || n < 1 || n > 65535 {
				reviewFail(errors.New("--port needs a port number"))
			}
			port = n
		case "--url":
			rawURL = next()
		case "--path":
			path = next()
		case "--title", "-t":
			title = next()
		case "--sim":
			simReview = true
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				simDevice = args[i]
			}
		case "--":
			cmd = args[i+1:]
			i = len(args)
		default:
			usageExit(usage)
		}
	}
	if simReview {
		if rawURL != "" || len(cmd) > 0 || path != "" {
			usageExit(usage + "\n(--sim doesn't take --url, --path or -- CMD)")
		}
		reviewSimulator(simDevice, port, title)
		return
	}
	if rawURL != "" {
		p, pth, err := parseDevURL(rawURL)
		if err != nil {
			reviewFail(err)
		}
		if port == 0 {
			port = p
		}
		path = cmpOr(path, pth)
	}
	if len(cmd) > 0 {
		p, err := startDevServer(cmd, port)
		if err != nil {
			reviewFail(err)
		}
		port = p
	}
	if port == 0 {
		usageExit(usage + "\n(give --port, --url or -- CMD)")
	}
	if err := checkListening(port); err != nil {
		reviewFail(err)
	}
	var v reviewView
	if err := reviewRequest("POST", "", map[string]any{"port": port, "path": cmpOr(path, "/"), "title": title}, &v); err != nil {
		reviewFail(err)
	}
	fmt.Printf("review %s of port %d", v.ID, port)
	if v.Title != "" {
		fmt.Printf(" (%q)", v.Title)
	}
	fmt.Println()
	if v.URL != "" {
		fmt.Printf("link (your tailnet): %s\n", v.URL)
	} else {
		fmt.Printf("no tailnet link yet: %s\n", v.URLError)
	}
	fmt.Println("The review is shown in the thread, where the developer can open it and share it with others.")
	fmt.Println("Notes go to the developer's review queue; the ones they choose arrive as a message from them. End your turn now.")
}

// parseDevURL reads a dev server URL's port and path.
func parseDevURL(raw string) (int, string, error) {
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Port() == "" {
		return 0, "", fmt.Errorf("can't read a port from %q", raw)
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil {
		return 0, "", fmt.Errorf("can't read a port from %q", raw)
	}
	path := u.EscapedPath()
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	return p, cmpOr(path, "/"), nil
}

// devURLRe finds the local URL dev servers print when they're ready (Vite, Next, CRA, Rails…).
var devURLRe = regexp.MustCompile(`https?://(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1?\]):(\d{2,5})`)

// startDevServer runs cmd in the background, in its own session so it outlives this command,
// logging to ~/.rux/review/. It waits for the port to answer (reading it from the log when port
// is 0) and returns it.
func startDevServer(cmd []string, port int) (int, error) {
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".rux", "review")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	logPath := filepath.Join(dir, time.Now().Format("20060102-150405")+".log")
	logf, err := os.Create(logPath)
	if err != nil {
		return 0, err
	}
	c := exec.Command("sh", "-c", `exec "$@"`, "sh")
	c.Args = append(c.Args, cmd...)
	c.Stdout, c.Stderr, c.Stdin = logf, logf, nil
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return 0, err
	}
	logf.Close()
	exited := make(chan error, 1)
	go func() { exited <- c.Wait() }()
	fmt.Printf("started %s (pid %d), logging to %s\n", strings.Join(cmd, " "), c.Process.Pid, logPath)
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-exited:
			return 0, fmt.Errorf("the dev server exited (%v). Its log:\n%s", err, logTail(logPath, 20))
		case <-time.After(500 * time.Millisecond):
		}
		p := port
		if p == 0 {
			if b, err := os.ReadFile(logPath); err == nil {
				if m := devURLRe.FindSubmatch(b); m != nil {
					p, _ = strconv.Atoi(string(m[1]))
				}
			}
		}
		if p != 0 && answersHTTP(p) {
			return p, nil
		}
	}
	return 0, fmt.Errorf("the dev server didn't answer within 90 s%s. Its log:\n%s",
		map[bool]string{true: " (and printed no http://localhost:PORT URL; pass --port)", false: ""}[port == 0], logTail(logPath, 20))
}

func answersHTTP(port int) bool {
	c := &http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return true
}

// checkListening makes sure the review host will be able to reach the port.
func checkListening(port int) error {
	if c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 2*time.Second); err == nil {
		c.Close()
		return nil
	}
	if c, err := net.DialTimeout("tcp", "[::1]:"+strconv.Itoa(port), 2*time.Second); err == nil {
		c.Close()
		return fmt.Errorf("port %d listens only on ::1, which the review host can't reach. Start the dev server on 127.0.0.1 (e.g. vite --host 127.0.0.1)", port)
	}
	return fmt.Errorf("nothing listens on port %d. Start the dev server first, or give rux review -- CMD", port)
}

func logTail(path string, n int) string {
	b, _ := os.ReadFile(path)
	return tailLines(string(b), n)
}

func reviewList() {
	var vs []reviewView
	if err := reviewRequest("GET", "", nil, &vs); err != nil {
		reviewFail(err)
	}
	if len(vs) == 0 {
		fmt.Println("no reviews; start one with rux review --port N")
		return
	}
	for _, v := range vs {
		state := fmt.Sprintf("round %d", v.Round+1)
		if v.Stopped {
			state = "stopped"
		}
		what := fmt.Sprintf("port %d", v.Port)
		if v.Kind == "sim" {
			what = "simulator " + cmpOr(v.DevName, v.Device)
		}
		fmt.Printf("%s  %s  %s  %q  notes: %d new, %d sent, %d done  links: %d\n", v.ID, what, state, v.Title,
			v.Counts["new"], v.Counts["sent"], v.Counts["done"], len(v.Links))
		if v.URL != "" {
			fmt.Printf("    %s\n", v.URL)
		}
	}
}

// pickReview is the review a stop or again means: the one named, or the only live one.
func pickReview(args []string) string {
	if len(args) > 1 {
		usageExit(usageLine("review"))
	}
	if len(args) == 1 {
		return args[0]
	}
	var vs []reviewView
	if err := reviewRequest("GET", "", nil, &vs); err != nil {
		reviewFail(err)
	}
	var live []string
	for _, v := range vs {
		if !v.Stopped {
			live = append(live, v.ID)
		}
	}
	switch len(live) {
	case 0:
		reviewFail(errors.New("no review is running"))
	case 1:
		return live[0]
	}
	reviewFail(fmt.Errorf("more than one review is running (%s); name one", strings.Join(live, ", ")))
	return ""
}

func reviewStop(args []string) {
	id := pickReview(args)
	if err := reviewRequest("DELETE", "/"+url.PathEscape(id), nil, nil); err != nil {
		reviewFail(err)
	}
	fmt.Printf("stopped review %s; its links no longer work\n", id)
}

func reviewAgain(args []string) {
	id := pickReview(args)
	var v reviewView
	if err := reviewRequest("POST", "/"+url.PathEscape(id)+"/again", nil, &v); err != nil {
		reviewFail(err)
	}
	fmt.Printf("review %s is on round %d; notes you were sent are marked done, and reviewers see them checked off. End your turn: new notes come from the developer.\n", v.ID, v.Round+1)
}

// reviewSimulator is rux review --sim: a review of an iOS simulator through rox-simd.
func reviewSimulator(device string, port int, title string) {
	v, err := startSimReview(device, port, title)
	if err != nil {
		reviewFail(err)
	}
	fmt.Printf("review %s of %s (iOS simulator)", v.ID, cmpOr(v.DevName, v.Device))
	if v.Title != "" {
		fmt.Printf(" (%q)", v.Title)
	}
	fmt.Println()
	if v.URL != "" {
		fmt.Printf("link (your tailnet): %s\n", v.URL)
	} else {
		fmt.Printf("no tailnet link yet: %s\n", v.URLError)
	}
	fmt.Println("Reviewers see the simulator's screen live and can tap and type on it, so leave the app on the screen you want reviewed.")
	fmt.Println("Notes go to the developer's review queue; the ones they choose arrive as a message from them. End your turn now.")
}

func startSimReview(device string, port int, title string) (reviewView, error) {
	c, err := sim.Dial("")
	if err != nil {
		return reviewView{}, simExplain(err, device)
	}
	defer c.Close()
	sc := &simCmd{out: io.Discard, c: c, ctx: context.Background(), device: cmpOr(device, os.Getenv("RUX_SIM_DEVICE"))}
	dev, err := sc.pick(true)
	if err != nil {
		return reviewView{}, simExplain(err, sc.device)
	}
	if port == 0 {
		port = sim.DefaultPort
	}
	if err := checkListening(port); err != nil {
		return reviewView{}, fmt.Errorf("rox-simd's web port %d isn't listening in this guest, so reviewers can't see the screen. Run rux sim doctor", port)
	}
	var v reviewView
	err = reviewRequest("POST", "", map[string]any{"kind": "sim", "device": dev.UDID, "device_name": dev.Name, "port": port, "title": title}, &v)
	return v, err
}
