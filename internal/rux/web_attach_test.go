package rux

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The web app attaches any file: picked files show in the composer's strip (a thumbnail for
// an image, a chip with type, name and size for the rest), go to the runner with the message,
// and show in the sent message as chips that open the shared copy. Headless Chrome, skipped
// where there's none. RUX_TEST_SHOTS=DIR saves screenshots of the composer and the sent
// message, on a computer and a phone.
func TestWebAttachFiles(t *testing.T) {
	s, th, rsrv := testServer(t)
	s.name, th.meta.Title = "friday", "Tidy the release notes" // past the first-run setup
	app, _ := s.routes()
	srv := httptest.NewServer(s.userOnly(app)) // with the web app's request checks, as rux serve has
	t.Cleanup(srv.Close)
	fr := dialRunner(t, rsrv, true)
	fr.take(t, 1) // the thread's prompt

	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 160, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 160; x++ {
			img.Set(x, y, color.RGBA{uint8(60 + x/2), uint8(120 + y), 200, 255})
		}
	}
	var pngb bytes.Buffer
	png.Encode(&pngb, img)
	files := map[string][]byte{"notes.txt": []byte("hello from a text file\n"), "report.pdf": testPDF, "mockup.png": pngb.Bytes()}
	var paths []string
	for _, n := range []string{"notes.txt", "report.pdf", "mockup.png"} {
		p := filepath.Join(dir, n)
		os.WriteFile(p, files[n], 0o644)
		paths = append(paths, p)
	}

	b := startChrome(t)
	shots := os.Getenv("RUX_TEST_SHOTS")
	shot := func(name string) {
		if shots == "" {
			return
		}
		var r struct{ Data string }
		json.Unmarshal(b.call("Page.captureScreenshot", map[string]any{"format": "png"}), &r)
		data, _ := base64.StdEncoding.DecodeString(r.Data)
		os.WriteFile(filepath.Join(shots, name+".png"), data, 0o644)
	}
	wait := func(what, expr string) {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			var ok bool
			if b.eval(expr, &ok); ok {
				return
			}
		}
		t.Fatalf("waiting for %s (%s)", what, expr)
	}
	attach := func() {
		t.Helper()
		wait("the composer", `!!document.querySelector("#ftr input[type=file]")`)
		var accept string
		b.eval(`document.querySelector("#ftr input[type=file]").accept`, &accept)
		if accept != "" {
			t.Errorf("the picker only takes %q", accept)
		}
		var doc struct{ Root struct{ NodeID int } }
		json.Unmarshal(b.call("DOM.getDocument", map[string]any{}), &doc)
		var q struct{ NodeID int }
		json.Unmarshal(b.call("DOM.querySelector", map[string]any{"nodeId": doc.Root.NodeID, "selector": "#ftr input[type=file]"}), &q)
		b.call("DOM.setFileInputFiles", map[string]any{"nodeId": q.NodeID, "files": paths})
		wait("the strip", `document.querySelectorAll("#ftr .attach-strip .th").length === 3 && !document.querySelector("#ftr .attach-strip .busy")`)
		var chips []string
		b.eval(`[...document.querySelectorAll("#ftr .attach-strip .fchip")].map(e => e.textContent)`, &chips)
		if strings.Join(chips, "|") != fmt.Sprintf("txtnotes.txt23 B|pdfreport.pdf%d B", len(testPDF)) {
			t.Errorf("chips %q", chips)
		}
		if n := b.evalInt(`document.querySelectorAll("#ftr .attach-strip img").length`); n != 1 {
			t.Errorf("%d thumbnails", n)
		}
	}

	viewport := func(w, h int, mobile bool) {
		b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": w, "height": h, "deviceScaleFactor": map[bool]float64{true: 2, false: 1}[mobile], "mobile": mobile})
	}
	viewport(1280, 800, false)
	b.navigate(srv.URL + "/?panel&bar&work-panel#/t/t1")
	attach()
	b.eval(`document.querySelector("#ftr .ProseMirror").focus()`, nil)
	b.call("Input.insertText", map[string]any{"text": "Here are the notes, the report and the mockup."})
	shot("composer")
	b.eval(`document.querySelector("#ftr .sendup").click()`, nil)
	got := fr.take(t, 1)[0]
	if got.Text != "Here are the notes, the report and the mockup." || len(got.Files) != 3 {
		t.Fatalf("the runner got %q with %d files", got.Text, len(got.Files))
	}
	for i, want := range [][2]string{{"notes.txt", "text/plain"}, {"report.pdf", "application/pdf"}, {"mockup.png", "image/png"}} {
		if f := got.Files[i]; f.Name != want[0] || f.Mime != want[1] || !bytes.Equal(f.Data, files[want[0]]) {
			t.Errorf("file %d: %s %s %d bytes", i, f.Name, f.Mime, len(f.Data))
		}
	}
	wait("the strip to empty", `document.querySelector("#ftr .attach-strip").hidden`)

	// The runner hands it to the agent and announces it, as sendUser does.
	urls, others := attachmentRefs(got.Files)
	th.event(ruxEv("rux_user", "text", got.Text, "images", urls, "files", others, "mid", got.ID))
	th.event(json.RawMessage(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Got them: I'll read the report first."}]}}`))
	th.event(json.RawMessage(`{"type":"result","subtype":"success","duration_ms":1000,"num_turns":1}`))
	wait("the sent message's files", `document.querySelectorAll(".tx .ubub .files a.fchip").length === 2 && document.querySelectorAll(".tx .ubub .imgs img").length === 1`)
	var hrefs []string
	b.eval(`[...document.querySelectorAll(".tx .ubub .files a.fchip")].map(a => a.getAttribute("href"))`, &hrefs)
	resp, err := http.Get(srv.URL + hrefs[0])
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != string(files["notes.txt"]) {
		t.Errorf("GET %s: %d %q", hrefs[0], resp.StatusCode, body)
	}
	shot("sent")

	// On a phone: the same, in the bar.
	viewport(390, 844, true)
	b.navigate("about:blank")
	b.navigate(srv.URL + "/#/t/t1")
	wait("the sent message", `document.querySelectorAll(".tx .ubub .files a.fchip").length === 2`)
	attach()
	shot("mobile")

	if hold := os.Getenv("RUX_TEST_HOLD"); hold != "" { // keep the server up to look at it
		d, _ := time.ParseDuration(hold)
		t.Logf("serving %s/#/t/t1 for %s", srv.URL, d)
		time.Sleep(d)
	}
}
