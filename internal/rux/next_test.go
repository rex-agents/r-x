package rux

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeAgent puts a `claude` on PATH that records its arguments and echoes its stdin back.
func fakeAgent(t *testing.T) (argsFile string) {
	t.Helper()
	dir := t.TempDir()
	argsFile = filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + argsFile + "\nprintf 'got: '\ncat\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	return argsFile
}

func postCompose(t *testing.T, s *server, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	s.handleNextCompose(w, httptest.NewRequest("POST", "/api/next/compose", bytes.NewReader(b)))
	return w
}

func TestNextAgentsReportsWhatsInstalled(t *testing.T) {
	fakeAgent(t)
	w := httptest.NewRecorder()
	(&server{}).handleNextAgents(w, httptest.NewRequest("GET", "/api/next/agents", nil))
	var got struct{ Agents []composeAgent }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	avail := map[string]bool{}
	for _, a := range got.Agents {
		avail[a.ID] = a.Available
	}
	if !avail["claude"] || avail["codex"] {
		t.Fatalf("want claude available and codex not, got %v", avail)
	}
	if strings.Contains(w.Body.String(), "/") {
		t.Fatalf("the response leaks a path: %s", w.Body.String())
	}
}

func TestNextComposeRunsTheAgentWithoutTools(t *testing.T) {
	args := fakeAgent(t)
	w := postCompose(t, &server{}, map[string]string{"agent": "claude", "system": "be a designer", "prompt": "make it calm"})
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var got struct{ Text string }
	json.Unmarshal(w.Body.Bytes(), &got)
	if got.Text != "got: make it calm" {
		t.Fatalf("text = %q", got.Text)
	}
	a, _ := os.ReadFile(args)
	lines := strings.Split(string(a), "\n")
	tools := -1
	for i, l := range lines {
		if l == "--tools" {
			tools = i
		}
	}
	if tools < 0 || lines[tools+1] != "" {
		t.Fatalf("want --tools \"\" (no tools), got args %q", lines)
	}
	if !strings.Contains(string(a), "--system-prompt-file") {
		t.Fatalf("want the system prompt passed as a file, got %q", lines)
	}
}

func TestNextComposeRejectsBadRequests(t *testing.T) {
	fakeAgent(t)
	s := &server{}
	if w := postCompose(t, s, map[string]string{"system": "x"}); w.Code != 400 {
		t.Fatalf("no prompt: status %d", w.Code)
	}
	if w := postCompose(t, s, map[string]string{"agent": "codex", "system": "x", "prompt": "y"}); w.Code != 409 {
		t.Fatalf("missing agent: status %d", w.Code)
	}
}

func TestNextAppIsEmbedded(t *testing.T) {
	static, _ := fs.Sub(webFS, "web")
	b, err := fs.ReadFile(static, "next/index.html")
	if err != nil {
		t.Fatalf("the next app isn't built into web/next: %v", err)
	}
	if !bytes.Contains(b, []byte(`src="/next/assets/`)) {
		t.Fatalf("next/index.html doesn't load its assets from /next/: %s", b)
	}
	// It must load under the app's CSP: no inline scripts.
	if bytes.Contains(b, []byte("<script>")) {
		t.Fatal("next/index.html has an inline script, which the CSP blocks")
	}
	_ = http.StatusOK
}
