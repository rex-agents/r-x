package rux

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/rex-agents/r-x/internal/rux/authtui"
	"github.com/rex-agents/r-x/internal/rux/tuinext"
)

// End to end: the authority's broker, the real terminal UI connected to it over HTTP, and an
// agent's screen_look / screen_act tool calls. The agent reads the workspace on screen, presses a
// button by its ref, and sees the result the button's action drew.
func TestDriveEndToEndTerminal(t *testing.T) {
	s, th, _ := testServer(t)
	mux := http.NewServeMux()
	s.routesDrive(mux)
	mux.HandleFunc("GET /api/next/workspace", s.handleWorkspaceGet)
	mux.HandleFunc("POST /api/next/workspace", s.handleWorkspaceCommit)
	mux.HandleFunc("POST /api/next/workspace/viewing", s.handleWorkspaceViewing)
	srv := httptest.NewServer(mux)
	// The terminal's drive stream stays open: drop it, or Close waits for it.
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })

	doc := `{"workspaces":[{"name":"Ship","layout":"p","panels":{"p":{"title":"Release","spec":{"root":"s","elements":{
	  "s":{"type":"Stack","children":["said","go"]},
	  "said":{"type":"Text","props":{"text":{"$template":"shipped: ${/ui/shipped}"}}},
	  "go":{"type":"Button","props":{"label":"Ship it"},"on":{"press":{"action":"setState","params":{"statePath":"/ui/shipped","value":"yes"}}}}}}}}}]}`
	body, _ := json.Marshal(map[string]any{"doc": json.RawMessage(doc), "label": "test"})
	if r, err := http.Post(srv.URL+"/api/next/workspace", "application/json", strings.NewReader(string(body))); err != nil || r.StatusCode >= 300 {
		t.Fatalf("commit: %v %v", err, r)
	}

	zone.NewGlobal() // tuinext.Run does this; the frame marks its click zones
	m := tuinext.New(authtui.NewClient(srv.URL), tuinext.Options{Workspace: "Ship"})
	p := tea.NewProgram(m, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer())
	done := make(chan struct{})
	go func() { p.Run(); close(done) }()
	t.Cleanup(func() { p.Quit(); <-done })
	p.Send(tea.WindowSizeMsg{Width: 120, Height: 30})

	call := func(tool, args string) string {
		t.Helper()
		out, err := s.callManagerTool(th, tool, json.RawMessage(args))
		if err != nil {
			t.Fatalf("%s %s: %v", tool, args, err)
		}
		b, _ := json.Marshal(out)
		var parts []struct{ Text string }
		json.Unmarshal(b, &parts)
		var sb strings.Builder
		for _, x := range parts {
			sb.WriteString(x.Text)
		}
		return sb.String()
	}
	// The terminal connects and reports its workspace; then it's the default screen.
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(call("screens", `{}`), "workspace Ship") {
		if time.Now().After(deadline) {
			t.Fatalf("the terminal never connected: %s", call("screens", `{}`))
		}
		time.Sleep(100 * time.Millisecond)
	}
	look := call("screen_look", `{}`)
	m1 := regexp.MustCompile(`(?m)^(e\d+) button "Ship it"`).FindStringSubmatch(look)
	if m1 == nil || !strings.Contains(look, "screen: terminal") {
		t.Fatalf("look:\n%s", look)
	}
	after := call("screen_act", `{"action":"click","ref":"`+m1[1]+`"}`)
	if !strings.HasPrefix(after, "done") || !strings.Contains(after, "shipped: yes") {
		t.Fatalf("after the click:\n%s", after)
	}
	if got := call("screen_act", `{"action":"release"}`); !strings.Contains(got, "released") {
		t.Fatalf("release: %s", got)
	}
}
