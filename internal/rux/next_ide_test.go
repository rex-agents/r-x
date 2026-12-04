package rux

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestNextIDERelPath(t *testing.T) {
	for _, p := range []string{"", "/etc/passwd", "../x", "a/../../x", "a/..", "a\x00b", `a\b`, "."} {
		if _, err := ideRelPath(p); err == nil {
			t.Errorf("ideRelPath(%q) accepted", p)
		}
	}
	for in, want := range map[string]string{"a.go": "a.go", "src/x/y.ts": "src/x/y.ts", "./a//b.txt": "a/b.txt"} {
		if got, err := ideRelPath(in); err != nil || got != want {
			t.Errorf("ideRelPath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestNextIDEBinary(t *testing.T) {
	if isBinary([]byte("hello\nworld ✓")) {
		t.Error("text seen as binary")
	}
	if !isBinary([]byte{'a', 0, 'b'}) || !isBinary([]byte{0xff, 0xfe, 0x41}) {
		t.Error("binary seen as text")
	}
	big := []byte(strings.Repeat("a", 7999) + "✓✓") // a character cut at byte 8000
	if isBinary(big) {
		t.Error("a cut character made text binary")
	}
	if f := ideFileOf("x", make([]byte, ideMaxFile+1)); !f.TooLarge || f.Content != "" {
		t.Errorf("too large file: %+v", f)
	}
}

// ideTestServer is a server with one local-backend thread whose workspace is root/work.
func ideTestServer(t *testing.T) (*server, string) {
	t.Helper()
	tdir := t.TempDir()
	work := filepath.Join(tdir, "work")
	os.MkdirAll(filepath.Join(work, "src"), 0o755)
	os.MkdirAll(filepath.Join(work, "node_modules", "dep"), 0o755)
	os.WriteFile(filepath.Join(work, "README.md"), []byte("# hi\n"), 0o644)
	os.WriteFile(filepath.Join(work, "src", "main.go"), []byte("package main\n"), 0o644)
	os.WriteFile(filepath.Join(work, "node_modules", "dep", "x.js"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(work, "logo.png"), []byte{0x89, 'P', 'N', 'G', 0, 0}, 0o644)
	outside := filepath.Join(tdir, "secret.txt")
	os.WriteFile(outside, []byte("nope"), 0o644)
	os.Symlink(outside, filepath.Join(work, "escape.txt"))
	s := &server{threads: map[string]*thread{}, projects: map[string]*project{}}
	th := &thread{dir: tdir}
	th.meta = threadMeta{ID: "t1", Title: "Test", Backend: "local", Status: "idle", WorkDir: work}
	s.threads["t1"] = th
	return s, work
}

func ideDo(t *testing.T, h http.HandlerFunc, method, url, body string) (int, map[string]any) {
	t.Helper()
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	w := httptest.NewRecorder()
	h(w, r)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestNextIDELocalFiles(t *testing.T) {
	s, work := ideTestServer(t)

	code, out := ideDo(t, s.handleNextFiles, "GET", "/api/next/files?thread=t1", "")
	if code != 200 {
		t.Fatalf("list: %d %v", code, out)
	}
	got := map[string]bool{}
	for _, p := range out["paths"].([]any) {
		got[p.(string)] = true
	}
	if !got["README.md"] || !got["src/main.go"] || got["node_modules/dep/x.js"] {
		t.Errorf("listing = %v", got)
	}

	code, out = ideDo(t, s.handleNextFileGet, "GET", "/api/next/file?thread=t1&path=src/main.go", "")
	if code != 200 || out["content"] != "package main\n" {
		t.Errorf("read: %d %v", code, out)
	}
	if code, out = ideDo(t, s.handleNextFileGet, "GET", "/api/next/file?thread=t1&path=logo.png", ""); code != 200 || out["binary"] != true {
		t.Errorf("binary read: %d %v", code, out)
	}
	for _, p := range []string{"escape.txt", "../secret.txt", "src", "missing.txt"} {
		if code, out = ideDo(t, s.handleNextFileGet, "GET", "/api/next/file?thread=t1&path="+p, ""); code == 200 {
			t.Errorf("read %s allowed: %v", p, out)
		}
	}
	if code, _ = ideDo(t, s.handleNextFileGet, "GET", "/api/next/file?thread=nope&path=a", ""); code != 404 {
		t.Errorf("unknown thread: %d", code)
	}

	put := func(p, content string) int {
		b, _ := json.Marshal(map[string]string{"thread": "t1", "path": p, "content": content})
		c, _ := ideDo(t, s.handleNextFilePut, "PUT", "/api/next/file", string(b))
		return c
	}
	if c := put("src/main.go", "package main // edited\n"); c != 200 {
		t.Errorf("write: %d", c)
	}
	if b, _ := os.ReadFile(filepath.Join(work, "src", "main.go")); string(b) != "package main // edited\n" {
		t.Errorf("written = %q", b)
	}
	if c := put("src/new.go", "package main\n"); c != 200 {
		t.Errorf("new file: %d", c)
	}
	for _, p := range []string{"escape.txt", "../secret.txt", "/tmp/x", "nodir/x.go", "src"} {
		if c := put(p, "x"); c == 200 {
			t.Errorf("write %s allowed", p)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(filepath.Dir(work), "secret.txt")); string(b) != "nope" {
		t.Errorf("the file outside changed: %q", b)
	}
}

func TestNextIDEAccess(t *testing.T) {
	s, _ := ideTestServer(t)
	code, out := ideDo(t, s.handleNextAccess, "GET", "/api/next/access", "")
	es, _ := out["entries"].([]any)
	if code != 200 || len(es) != 2 {
		t.Fatalf("access: %d %v", code, out)
	}
	if h := es[0].(map[string]any); h["kind"] != "host" || h["terminal"] != true {
		t.Errorf("host entry = %v", h)
	}
	if th := es[1].(map[string]any); th["id"] != "t1" || th["files"] != true {
		t.Errorf("thread entry = %v", th)
	}
}

func TestNextIDETermRejectsCrossOrigin(t *testing.T) {
	s := &server{threads: map[string]*thread{}}
	srv := httptest.NewServer(http.HandlerFunc(s.handleNextTerm))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/api/next/term?target=host", nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	req.Header.Set("Origin", "https://evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-origin terminal: status %d, want 403", resp.StatusCode)
	}
	if code, _ := ideDo(t, s.handleNextTerm, "GET", "/api/next/term?target=thread:nope", ""); code != 400 {
		t.Errorf("unknown thread: %d", code)
	}
}

func TestNextIDETermRoundTrip(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	s := &server{threads: map[string]*thread{}}
	srv := httptest.NewServer(http.HandlerFunc(s.handleNextTerm))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/next/term?target=host", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	c.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":80,"rows":24}`))
	c.Write(ctx, websocket.MessageBinary, []byte("echo rux-$((40+2)); exit 3\n"))
	var out strings.Builder
	var exit map[string]any
	for exit == nil {
		typ, b, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("read: %v (output %q)", err, out.String())
		}
		if typ == websocket.MessageBinary {
			out.Write(b)
			continue
		}
		var m map[string]any
		json.Unmarshal(b, &m)
		if m["type"] == "exit" {
			exit = m
		}
	}
	if !strings.Contains(out.String(), "rux-42") {
		t.Errorf("output %q", out.String())
	}
	if exit["code"] != float64(3) {
		t.Errorf("exit = %v", exit)
	}
}
