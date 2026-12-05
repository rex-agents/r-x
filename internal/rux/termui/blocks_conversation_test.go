package termui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

func TestConversationNames(t *testing.T) {
	for in, want := range map[string]string{"Read": "read", "Bash": "ran", "MultiEdit": "edited", "mcp__github__list_prs": "listed", "frob_widget": "frob widget"} {
		if got := ToolVerb(in); got != want {
			t.Errorf("ToolVerb(%q) = %q, want %q", in, got, want)
		}
	}
	for _, c := range []struct {
		t    authapi.ThreadSummary
		want string
	}{
		{authapi.ThreadSummary{Title: "SplitView component"}, "splitview"},
		{authapi.ThreadSummary{Title: "tui-next: component TUI"}, "tui-next"},
		{authapi.ThreadSummary{Kind: "lead"}, "lead"},
		{authapi.ThreadSummary{Kind: "manager", Project: "rex-agents/r-x"}, "r-x"},
		{authapi.ThreadSummary{Name: "critic", Title: "Critic"}, "critic"},
	} {
		if got := AgentName(c.t); got != c.want {
			t.Errorf("AgentName(%+v) = %q, want %q", c.t, got, c.want)
		}
	}
	if s, ok := sourceOf("mcp__linear__get_issue", "RX-112"); !ok || !s.Service || s.Name != "linear" {
		t.Errorf("an MCP tool's source: %+v %v", s, ok)
	}
	if s, ok := sourceOf("Grep", "src/**/*.tsx"); !ok || s.Name != "src" {
		t.Errorf("a search's folder: %+v %v", s, ok)
	}
	if _, ok := sourceOf("Bash", "npm test"); ok {
		t.Error("a command became a source")
	}
	if got := stepText("Bash go test ./..."); got != "running go test ./..." {
		t.Errorf("stepText = %q", got)
	}
}

// Without the kit (termui alone) or a host transcript, a Chat is still the host's chat view and
// the other conversation blocks draw their plain forms, every line its width.
func TestConversationBlocksWithoutTheKit(t *testing.T) {
	saved := kitPainter
	kitPainter = nil
	defer func() { kitPainter = saved }()
	var doc wsspec.Workspace
	if err := json.Unmarshal([]byte(`{"name":"W","layout":"p","panels":{"p":{"title":"p","spec":{"root":"s","elements":{
	  "s":{"type":"Stack","props":{},"children":["c","h","a","l","pill","cmp"]},
	  "c":{"type":"Chat","props":{"threadId":"t1"}},
	  "h":{"type":"ConversationHeader","props":{"subject":"t1"}},
	  "a":{"type":"AttachmentCard","props":{"title":"Release notes","subtitle":"week 49","href":"https://example.com"}},
	  "l":{"type":"Checklist","props":{"markdown":"- [x] One\n- [~] Two\n- [ ] Three"}},
	  "pill":{"type":"StatusPill","props":{"agent":"lead"}},
	  "cmp":{"type":"Composer","props":{"target":"lead"}}}}}}}`), &doc); err != nil {
		t.Fatal(err)
	}
	c := NewCtx(fixtureData(), nil)
	lines := c.Workspace(nil, doc, 100, 40, true)
	out := ansi.Strip(strings.Join(lines, "\n"))
	for _, want := range []string{"agent: tests pass", "◉ lead › ◆ rx r-x", "Release notes", "✓ One", "⠋ Two", "○ Three", "Your agent", "Message your agent…"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	for i, l := range lines {
		if ansi.StringWidth(l) != 100 {
			t.Fatalf("line %d is %d wide", i, ansi.StringWidth(l))
		}
	}
}
