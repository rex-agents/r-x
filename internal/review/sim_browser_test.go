package review

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// browserPage is one headless Chromium tab, driven over the DevTools protocol.
type browserPage struct {
	t   *testing.T
	c   *cdp
	s   string
	ctx context.Context
}

func openBrowser(t *testing.T, w, h int, dpr float64, mobile bool) *browserPage {
	t.Helper()
	bin := FindBrowser()
	if bin == "" {
		t.Skip("no Chromium or Chrome")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	// Not t.TempDir: on macOS, Chrome's helper processes outlive the main one for a moment and
	// keep writing to the profile, so its RemoveAll fails the test with "directory not empty".
	dir, err := os.MkdirTemp("", "review-browser-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { removeAllRetry(dir) })
	args := []string{"--headless=new", "--remote-debugging-port=0", "--user-data-dir=" + filepath.Join(dir, "p"), "--no-first-run",
		"--disable-gpu", "--disable-dev-shm-usage", "--hide-scrollbars", "about:blank"}
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		args = append([]string{"--no-sandbox"}, args...)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	t.Cleanup(func() {
		select { // Browser.close (below) lets Chrome stop its helpers; kill it if it doesn't
		case <-exited:
		case <-time.After(5 * time.Second):
			cmd.Process.Kill()
			<-exited
		}
	})
	wsURL, err := devtoolsURL(ctx, stderr)
	if err != nil {
		t.Skip(err)
	}
	c, err := dialCDP(ctx, wsURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		c.call(cctx, "", "Browser.close", nil, nil)
		c.close()
	})
	var target struct{ TargetID string }
	c.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank"}, &target)
	var att struct{ SessionID string }
	if err := c.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}, &att); err != nil {
		t.Fatal(err)
	}
	p := &browserPage{t: t, c: c, s: att.SessionID, ctx: ctx}
	p.do("Emulation.setDeviceMetricsOverride", map[string]any{"width": w, "height": h, "deviceScaleFactor": dpr, "mobile": mobile})
	p.do("Page.enable", nil)
	return p
}

func (p *browserPage) do(method string, params map[string]any) {
	p.t.Helper()
	if err := p.c.call(p.ctx, p.s, method, params, nil); err != nil {
		p.t.Fatalf("%s: %v", method, err)
	}
}

func (p *browserPage) eval(expr string) any {
	p.t.Helper()
	v, exc := p.try(expr)
	if exc != nil {
		p.t.Fatalf("eval %s: %v", expr, exc)
	}
	return v
}

// try evaluates expr, returning its value or the exception it threw.
func (p *browserPage) try(expr string) (any, any) {
	p.t.Helper()
	var out struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
		ExceptionDetails any `json:"exceptionDetails"`
	}
	if err := p.c.call(p.ctx, p.s, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true, "awaitPromise": true}, &out); err != nil {
		return nil, err // such as the page navigating mid-call
	}
	return out.Result.Value, out.ExceptionDetails
}

func (p *browserPage) waitFor(what, expr string) {
	p.t.Helper()
	var exc any
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		var v any
		// Until the page has loaded, its elements aren't there and expr may throw: keep waiting.
		if v, exc = p.try(expr); exc == nil && v == true {
			return
		}
	}
	p.t.Fatalf("timed out waiting for %s (last exception: %v)", what, exc)
}

// click clicks the device screen at a point in screen pixels (1206x2622 for the fake iPhone).
func (p *browserPage) click(x, y float64) {
	p.t.Helper()
	pos := p.eval(fmt.Sprintf(`(() => { const r = document.getElementById("marks").getBoundingClientRect();
		return [r.left + %f / 1206 * r.width, r.top + %f / 2622 * r.height]; })()`, x, y)).([]any)
	cx, cy := pos[0].(float64), pos[1].(float64)
	for _, typ := range []string{"mouseMoved", "mousePressed", "mouseReleased"} {
		p.do("Input.dispatchMouseEvent", map[string]any{"type": typ, "x": cx, "y": cy, "button": "left", "buttons": 1, "clickCount": 1})
	}
}

func (p *browserPage) shot(name string) {
	p.t.Helper()
	dir := os.Getenv("REVIEW_SIM_SHOTS")
	if dir == "" {
		return
	}
	var out struct{ Data string }
	if err := p.c.call(p.ctx, p.s, "Page.captureScreenshot", map[string]any{"format": "png"}, &out); err != nil {
		p.t.Fatal(err)
	}
	b, _ := base64.StdEncoding.DecodeString(out.Data)
	os.WriteFile(filepath.Join(dir, name), b, 0o644)
}

// The device page in a real browser against the fake helper: frames are painted, a click is a
// tap on the device, and a pin becomes a note with the frame it was left on. Set
// REVIEW_SIM_SHOTS=DIR to keep screenshots of each step.
func TestSimPageInBrowser(t *testing.T) {
	for _, tc := range []struct {
		name   string
		w, h   int
		dpr    float64
		mobile bool
	}{{"mobile", 390, 844, 2, true}, {"desktop", 1280, 860, 1, false}} {
		t.Run(tc.name, func(t *testing.T) {
			fake, _, shots, srv := simHost(t, Local)
			fake.Animate(300 * time.Millisecond)
			p := openBrowser(t, tc.w, tc.h, tc.dpr, tc.mobile)
			p.do("Page.navigate", map[string]any{"url": srv.URL + Prefix + "t/rv"})
			// A frame is painted: the home screen's dark blue.
			p.waitFor("a frame", `(() => { const c = document.getElementById("screen"); if (c.width === 390) return false;
				const d = c.getContext("2d").getImageData(5, Math.round(c.height / 2), 1, 1).data; return d[2] > 60 && d[0] < 60; })()`)
			p.waitFor("live status", `document.getElementById("status").textContent.startsWith("live")`)
			p.shot("sim-" + tc.name + "-1-home.png")

			// Tap Settings on the home screen.
			p.click(190, 370)
			p.waitFor("Settings on screen", `(() => { const c = document.getElementById("screen");
				const d = c.getContext("2d").getImageData(5, Math.round(c.height / 2), 1, 1).data; return d[0] > 200; })()`)
			var touches []string
			for _, in := range fake.Inputs() {
				if in.Op == "touch" {
					touches = append(touches, in.Fields["phase"].(string))
				}
			}
			if strings.Join(touches, ",") != "down,up" {
				t.Fatalf("touches %v", touches)
			}

			// Pin a comment on General.
			p.eval(`document.getElementById("m-pin").click()`)
			p.click(603, 986)
			p.waitFor("the composer", `!document.getElementById("composer").hidden`)
			p.eval(`document.getElementById("comment").value = "Say what's inside General"`)
			p.shot("sim-" + tc.name + "-2-pin.png")
			p.eval(`document.getElementById("c-save").click()`)
			var got shotResult
			select {
			case got = <-shots.got:
			case <-time.After(15 * time.Second):
				t.Fatal("no note")
			}
			if got.err != nil || got.f.Kind != "pin" || got.f.Comment != "Say what's inside General" || got.f.Point == nil ||
				got.f.Point.X < 590 || got.f.Point.X > 616 || got.f.Point.Y < 973 || got.f.Point.Y > 999 {
				t.Fatalf("note: %+v %v", got.f, got.err)
			}
			if s := got.f.Sim; !s.Seen || s.Element == nil || s.Element.Label != "General" {
				t.Fatalf("sim: %+v", s)
			}
			img, err := png.Decode(bytes.NewReader(got.png))
			if err != nil {
				t.Fatal(err)
			}
			if dir := os.Getenv("REVIEW_SIM_SHOTS"); dir != "" {
				os.WriteFile(filepath.Join(dir, "sim-"+tc.name+"-3-note-screenshot.png"), got.png, 0o644)
			}
			_ = img
			p.waitFor("the composer to close", `document.getElementById("composer").hidden`)
			p.eval(`document.getElementById("b-notes").click()`)
			p.waitFor("the notes list", `document.getElementById("list").textContent.includes("Say what")`)
			p.shot("sim-" + tc.name + "-4-notes.png")
		})
	}
}

// removeAllRetry removes dir, retrying for a few seconds while processes that just exited (a
// browser's helpers) finish writing into it.
func removeAllRetry(dir string) {
	for i := 0; i < 20; i++ {
		if os.RemoveAll(dir) == nil {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
}
