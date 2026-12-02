package rux

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

var testPDF = []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n")

// blocksOf is the content of a user line the runner wrote to the agent.
func blocksOf(t *testing.T, line []byte) []map[string]any {
	t.Helper()
	var m struct {
		Message struct {
			Content []map[string]any `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(line, &m); err != nil {
		t.Fatalf("%v: %s", err, line)
	}
	return m.Message.Content
}

// Every attachment is saved and named in the message; Claude Code also gets images as image
// blocks (as before) and PDFs as document blocks, and the runner announces the files.
func TestSendUserAttachments(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "w")
	os.MkdirAll(work, 0o755)
	r := newTestRunner(t, "", work)
	in := filepath.Join(root, "stdin")
	r.claudeBin = filepath.Join(root, "claude")
	os.WriteFile(r.claudeBin, []byte("#!/bin/sh\nwhile read l; do printf '%s\\n' \"$l\" >> "+in+"; echo '{\"type\":\"result\",\"subtype\":\"success\"}'; done\n"), 0o755)
	close(r.ready)
	img := testPNG(t)
	files := []attachment{
		{Name: "shot.png", Mime: "image/png", Data: img, URL: "/a/000-shot.png"},
		{Name: "report.pdf", Mime: "application/pdf", Data: testPDF, URL: "/a/001-report.pdf"},
		{Name: "app.log", Mime: "text/plain", Data: []byte("line 1\nline 2\n"), URL: "/a/002-app.log"},
		{Name: "app.log", Mime: "text/plain", Data: []byte("another log"), URL: "/a/003-app.log"},
	}
	if err := r.sendUser("m1", "look at these", files...); err != nil {
		t.Fatal(err)
	}
	waitOutbox(t, "the line", func() bool { b, _ := os.ReadFile(in); return len(b) > 0 })
	line, _ := os.ReadFile(in)
	blocks := blocksOf(t, bytes.TrimSpace(line))
	if len(blocks) != 3 || blocks[0]["type"] != "image" || blocks[1]["type"] != "document" || blocks[2]["type"] != "text" {
		t.Fatalf("blocks: %v", blocks)
	}
	src := blocks[0]["source"].(map[string]any)
	if src["media_type"] != "image/png" || src["data"] != base64.StdEncoding.EncodeToString(img) {
		t.Errorf("image block: %v", src)
	}
	if d := blocks[1]["source"].(map[string]any); d["media_type"] != "application/pdf" || blocks[1]["title"] != "report.pdf" {
		t.Errorf("document block: %v", blocks[1])
	}
	text := blocks[2]["text"].(string)
	dir := filepath.Join(r.stateDir, "attachments", "m1")
	for _, want := range []string{"look at these", "attached 4 files",
		filepath.Join(dir, "shot.png") + ": shot.png (image/png, ", "as an image",
		filepath.Join(dir, "report.pdf") + ": report.pdf (application/pdf, ", "as a document",
		filepath.Join(dir, "app.log") + ": app.log (text/plain, 14 B)",
		filepath.Join(dir, "app-2.log") + ": app.log (text/plain, 11 B)"} {
		if !strings.Contains(text, want) {
			t.Errorf("the note has no %q:\n%s", want, text)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "app-2.log")); string(b) != "another log" {
		t.Errorf("app-2.log = %q", b)
	}
	if strings.Count(text, "as an image") != 1 || strings.Contains(text, "app.log (text/plain, 14 B; shown") {
		t.Errorf("only the image and the PDF go inline:\n%s", text)
	}
	r.mu.Lock()
	var ev map[string]any
	for _, l := range r.lines {
		var w struct{ Ev json.RawMessage }
		json.Unmarshal(l, &w)
		if strings.Contains(string(w.Ev), `"rux_user"`) {
			json.Unmarshal(w.Ev, &ev)
		}
	}
	r.mu.Unlock()
	if ev == nil {
		t.Fatal("no rux_user")
	}
	if imgs, _ := ev["images"].([]any); len(imgs) != 1 || imgs[0] != "/a/000-shot.png" {
		t.Errorf("images: %v", ev["images"])
	}
	fs, _ := ev["files"].([]any)
	if len(fs) != 3 {
		t.Fatalf("files: %v", ev["files"])
	}
	if f := fs[0].(map[string]any); f["name"] != "report.pdf" || f["mime"] != "application/pdf" || f["url"] != "/a/001-report.pdf" || f["size"] != float64(len(testPDF)) {
		t.Errorf("file ref: %v", f)
	}
}

// Codex and the rux harness take the text only: nothing is inlined, the paths are the attachment.
// A file that only claims to be an image, or a PDF too big to inline, goes by path too.
func TestUserContentNoInline(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "m")
	files := []attachment{{Name: "a.png", Mime: "image/png", Data: testPNG(t)}, {Name: "b.pdf", Mime: "application/pdf", Data: testPDF}}
	c := userContent(dir, "hi", files, false)
	if len(c) != 1 || !strings.Contains(c[0].(map[string]any)["text"].(string), filepath.Join(dir, "b.pdf")) {
		t.Fatalf("no inline: %v", c)
	}
	big := append(append([]byte{}, testPDF...), make([]byte, maxInlinePDF)...)
	c = userContent(dir, "", []attachment{{Name: "fake.png", Mime: "image/png", Data: []byte("not a png")}, {Name: "big.pdf", Mime: "application/pdf", Data: big}}, true)
	if len(c) != 1 {
		t.Fatalf("a fake image and a big PDF went inline: %d blocks", len(c))
	}
	if txt := c[0].(map[string]any)["text"].(string); !strings.HasPrefix(txt, "(The user attached 2 files") || strings.Contains(txt, "shown to you") {
		t.Errorf("note: %s", txt)
	}
	// The same file again (a retried message) is the one copy, not a -2.
	userContent(dir, "", files[1:], false)
	if _, err := os.Stat(filepath.Join(dir, "b-2.pdf")); err == nil {
		t.Error("a retry saved the file twice")
	}
}

func TestCheckAttachments(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	type f = struct{ Name, Mime, Data string }
	got, err := checkAttachments([]f{
		{Name: "../../etc/passwd", Mime: "", Data: b64([]byte("root:x"))},
		{Name: "a b/c?.csv", Mime: "", Data: b64([]byte("a,b\n"))},
		{Name: "", Mime: "image/png", Data: b64(testPNG(t))},
		{Name: "x.zip", Mime: "application/zip", Data: b64([]byte("PK\x03\x04"))},
		{Name: "noext", Mime: "", Data: b64(testPDF)},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := [][2]string{{"passwd", "text/plain"}, {"c-.csv", ""}, {"image.png", "image/png"}, {"x.zip", "application/zip"}, {"noext", "application/pdf"}}
	for i, w := range want {
		if got[i].Name != w[0] || (w[1] != "" && got[i].Mime != w[1]) { // "": the system's mime table decides
			t.Errorf("%d: %q %q, want %v", i, got[i].Name, got[i].Mime, w)
		}
	}
	for _, c := range []struct {
		in   []f
		want string
	}{
		{make([]f, maxAttachments+1), "at most 10"},
		{[]f{{Name: "a", Data: "%%%"}}, "bad data for a"},
		{[]f{{Name: "e"}}, "e is empty"},
		{[]f{{Name: "big.bin", Data: b64(make([]byte, maxAttachmentBytes+1))}}, "big.bin is 25.0 MB; each attachment must be under 25.0 MB"},
		{[]f{{Name: "1", Data: b64(make([]byte, 20<<20))}, {Name: "2", Data: b64(make([]byte, 20<<20))}, {Name: "3", Data: b64(make([]byte, 20<<20))}}, "over 50.0 MB together"},
	} {
		if _, err := checkAttachments(c.in); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("want %q, got %v", c.want, err)
		}
	}
}

// POST /api/threads/{id}/messages takes any file (files, or the older images), keeps a copy in
// the thread's shared files, queues it with the message, and shows it while queued.
func TestMessageUploadFiles(t *testing.T) {
	s, th, _ := testServer(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /runner", s.handleRunner)
	mux.HandleFunc("POST /api/threads/{id}/messages", s.handleMessage)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	fr := dialRunner(t, srv, true)
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	body := map[string]any{"text": "see attached",
		"images": []map[string]string{{"name": "s.png", "mime": "image/png", "data": b64(testPNG(t))}},
		"files":  []map[string]string{{"name": "../notes.txt", "mime": "text/plain", "data": b64([]byte("hello"))}, {"name": "r.pdf", "mime": "application/pdf", "data": b64(testPDF)}}}
	var out map[string]any
	if code := call(t, "POST", srv.URL+"/api/threads/t1/messages", body, &out); code != 202 {
		t.Fatalf("code %d %v", code, out)
	}
	got := fr.take(t, 2)[1]
	if got.Text != "see attached" || len(got.Files) != 3 {
		t.Fatalf("got %+v", got)
	}
	if f := got.Files[1]; f.Name != "notes.txt" || f.Mime != "text/plain" || string(f.Data) != "hello" || !strings.Contains(f.URL, "/assets/") || !strings.HasSuffix(f.URL, "-notes.txt") {
		t.Errorf("file: %+v", f)
	}
	if ents, _ := os.ReadDir(th.assetsDir()); len(ents) != 3 {
		t.Errorf("shared files: %d", len(ents))
	}
	th.mu.Lock()
	var queued map[string]any
	for _, l := range th.events {
		var w struct{ Ev json.RawMessage }
		json.Unmarshal(l, &w)
		if strings.Contains(string(w.Ev), `"rux_queued"`) {
			json.Unmarshal(w.Ev, &queued)
		}
	}
	th.mu.Unlock()
	if fs, _ := queued["files"].([]any); len(fs) != 2 || len(queued["images"].([]any)) != 1 {
		t.Errorf("rux_queued: %v", queued)
	}

	var e struct{ Error string }
	if code := call(t, "POST", srv.URL+"/api/threads/t1/messages", map[string]any{"files": []map[string]string{{"name": "e.txt", "data": ""}}}, &e); code != 400 || !strings.Contains(e.Error, "empty") {
		t.Errorf("empty file: %d %q", code, e.Error)
	}
	huge := strings.Repeat("A", maxMessageBody+10)
	if code := call(t, "POST", srv.URL+"/api/threads/t1/messages", map[string]any{"files": []map[string]string{{"name": "h", "data": huge}}}, &e); code != 413 || !strings.Contains(e.Error, "50.0 MB") {
		t.Errorf("huge body: %d %q", code, e.Error)
	}
}
