package authtui

import (
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// withUpdates marks nuc as behind (a Homebrew install) and mac as current.
func withUpdates(f *fake) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pack.Authorities[0].Host.Update = &authapi.UpdateStatus{Current: "v0.10.0", Latest: "v0.10.0", Method: "archive"}
	f.pack.Authorities[1].Host.Update = &authapi.UpdateStatus{Current: "v0.9.0", Latest: "v0.10.0", Available: true, Method: "homebrew",
		Command: "brew upgrade --cask rex-agents/tap/r-x", URL: "https://github.com/rex-agents/r-x/releases/tag/v0.10.0"}
}

// rux agent shows the same line above the conversation.
func TestUpdateNoticeInChat(t *testing.T) {
	if os.Getenv("RUX_TEST_TUI_DUMP") != "" {
		lipgloss.SetColorProfile(termenv.TrueColor)
	}
	f := newFake(t)
	withUpdates(f)
	m := bootChat(t, f, Target{Thread: "t1"})
	v := chatView(m)
	if !strings.Contains(v, "↑ r-x v0.10.0 is out (nuc runs v0.9.0): brew upgrade --cask rex-agents/tap/r-x") {
		t.Errorf("no notice in the chat:\n%s", v)
	}
	if p := os.Getenv("RUX_TEST_TUI_DUMP"); p != "" {
		os.WriteFile(p+"/tui-agent.txt", []byte(zone.Scan(m.View())), 0o644)
	}
}
