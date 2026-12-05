package kit

// The conversation blocks (termui/blocks_conversation.go) drawn with this kit, through termui's
// workspace renderer: the TUIChat artboard's lead chat composed from catalog blocks, at 160×40
// and 80×24.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/termui"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

var convNow = time.Date(2026, 12, 5, 22, 50, 0, 0, time.UTC)

type convData struct{}

func (convData) Threads() []authapi.ThreadSummary {
	return []authapi.ThreadSummary{
		{ID: "lead", Title: "Lead", Kind: "lead", Status: "idle", Model: "opus", Cost: 1.84,
			Decision: &authapi.Decision{ID: "d1", Question: "Trust the new signing certificate for auto-update?", Default: "trust",
				Options: []authapi.DecisionOption{{ID: "trust", Label: "trust it and ship build 412"}, {ID: "diff", Label: "show the diff"}}}},
		{ID: "mgr-rx", Title: "r-x manager", Kind: "manager", Project: "r-x", Status: "idle"},
		{ID: "t-split", Title: "SplitView component", Project: "r-x", Parent: "mgr-rx", Branch: "feat/splitview", Guest: "vm-3", Status: "running",
			Model: "opus", Cost: 0.31, Step: "Bash npm run test:tv", PR: &authapi.TaskPR{PR: 97, Branch: "feat/splitview"}},
		{ID: "t-tui", Title: "tui-next: component TUI", Project: "r-x", Parent: "mgr-rx", Status: "running", Step: "Task critic",
			Agents: []authapi.AgentSummary{{Name: "impl-claude", Status: "running", Step: "Edit focus.go"}, {Name: "impl-codex", Status: "done"}, {Name: "critic", Status: "provisioning"}}},
	}
}
func (convData) Projects() []termui.Project { return []termui.Project{{ID: "r-x", Name: "r-x", Threads: 3, Working: 2}} }
func (convData) Now() time.Time             { return convNow }
func (convData) Chat(id string, w, h int, focused bool) string {
	return strings.Repeat("\n", max(h-1, 0)) + "(the host's chat view)"
}

func (convData) Transcript(id string) (termui.Transcript, bool) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 5, h, m, 0, 0, time.UTC) }
	switch id {
	case "lead":
		return termui.Transcript{Draft: "/approve rox-macos", Entries: []harness.Entry{
			{Kind: "user", Text: "make a new workspace with agent metrics for my tv", At: at(22, 39)},
			{Kind: "text", Text: "I’ll build a TV workspace with big at-a-glance panels and keep your current workspaces as they are.", At: at(22, 39)},
			{Kind: "tool", Tool: "Read", Label: "~/Developer/r-x/workspaces/*.workspace", At: at(22, 39)},
			{Kind: "tool", Tool: "Write", Label: "~/Developer/r-x/workspaces/tv.workspace", At: at(22, 40)},
			{Kind: "tool", Tool: "Bash", Label: "rux workspace --check", IsError: true, At: at(22, 40)},
			{Kind: "text", Text: "Your new TV workspace is after Today and Activity.", At: at(22, 41)},
			{Kind: "user", Text: "what’s blocking the release?", At: at(22, 44)},
			{Kind: "tool", Tool: "mcp__github__list_prs", Label: "rex-agents/r-x", At: at(22, 44)},
			{Kind: "text", Text: "One decision is blocking it.", At: at(22, 44)},
		}}, true
	case "t-split":
		return termui.Transcript{Working: true, Entries: []harness.Entry{
			{Kind: "user", Text: "Does it follow HIG for the TV layout?", At: at(22, 20)},
			{Kind: "tool", Tool: "Read", Label: "docs/hig/tvos-focus.md", At: at(22, 21)},
			{Kind: "text", Text: "Mostly. Focus uses the system lift, but the sidebar rows are too small to hit on tvOS.", At: at(22, 22)},
		}}, true
	}
	return termui.Transcript{}, false
}

const convDoc = `{"workspaces":[{"name":"Lead","layout":{"split":"row","sizes":[62,38],"children":["chat","side"]},"panels":{
  "chat":{"title":"lead","spec":{"root":"c","elements":{"c":{"type":"Conversation","props":{"thread":"lead","showTools":true}}}}},
  "side":{"title":"splitview","spec":{"root":"s","elements":{
    "s":{"type":"Stack","props":{"gap":2},"children":["h","pr","plan","todo","pill","cmp"]},
    "h":{"type":"ConversationHeader","props":{"variant":"inspector","subject":"t-split"}},
    "pr":{"type":"AttachmentCard","props":{"kind":"pr","thread":"t-split"}},
    "plan":{"type":"Checklist","props":{"source":"plan","thread":"t-tui"}},
    "todo":{"type":"Checklist","props":{"title":"Before we ship","variant":"checkbox","markdown":"- [x] Changelog reviewed\n- [ ] Signing certificate trusted"}},
    "pill":{"type":"StatusPill","props":{"agent":"lead","caption":"drafting release notes"}},
    "cmp":{"type":"Composer","props":{"target":"lead","placeholder":"Ask your agent…"}}}}}}}]}`

const threadDoc = `{"workspaces":[{"name":"Thread","layout":{"split":"row","sizes":[60,40],"children":["chat","insp"]},"panels":{
  "chat":{"title":"SplitView component","spec":{"root":"c","elements":{"c":{"type":"Chat","props":{"threadId":"t-split"}}}}},
  "insp":{"title":"thread","spec":{"root":"i","elements":{"i":{"type":"ThreadInspector","props":{"thread":"t-tui","sections":["started","plan","details","reply"]}}}}}}}]}`

func convFrame(t *testing.T, doc string, w, h int) string {
	t.Helper()
	var d wsspec.Doc
	if err := json.Unmarshal([]byte(doc), &d); err != nil {
		t.Fatal(err)
	}
	c := termui.NewCtx(convData{}, nil)
	c.Workspace(d.Theme, d.Workspaces[0], w, h, true)
	c.SettleFocus()
	lines := c.Workspace(d.Theme, d.Workspaces[0], w, h, true)
	if len(lines) != h {
		t.Fatalf("%dx%d: %d lines", w, h, len(lines))
	}
	if len(c.Problems) > 0 {
		t.Errorf("%dx%d: %v", w, h, c.Problems)
	}
	return plain(t, lines, w)
}

func TestConversationBlocks(t *testing.T) {
	for _, sz := range [][2]int{{160, 40}, {80, 24}} {
		for name, doc := range map[string]string{"conversation": convDoc, "chat-inspector": threadDoc} {
			got := convFrame(t, doc, sz[0], sz[1])
			golden(t, fmt.Sprintf("%s-%dx%d", name, sz[0], sz[1]), got)
		}
	}
}

// The kit's conversation reads like TUIChat: the speaker header over the text, tool lines with
// their glyphs, the decision inside the lead's message, the composer with what's typed.
func TestConversationLooksLikeTUIChat(t *testing.T) {
	got := convFrame(t, convDoc, 160, 40)
	for _, want := range []string{
		"22:39  Y you", "◉ lead", "✓ read   ~/Developer/r-x/workspaces/*.workspace", "✕ ran    rux workspace --check",
		"Trust the new signing certificate for auto-update?", "/approve rox-macos",
		"Pull request #97", "✓ impl-codex", "[x] Changelog reviewed", "? Your agent · drafting release notes",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	// Hidden tools become sources, and a working thread ends with its step.
	chat := convFrame(t, threadDoc, 160, 40)
	for _, want := range []string{"Mostly. Focus uses the system lift", "running npm run test:tv…", "Plan", "impl-claude"} {
		if !strings.Contains(chat, want) {
			t.Errorf("missing %q in:\n%s", want, chat)
		}
	}
	if strings.Contains(chat, "(the host's chat view)") {
		t.Error("Chat fell back to the host's view although the kit and a transcript are there")
	}
	if w := ansi.StringWidth(strings.Split(chat, "\n")[0]); w > 160 {
		t.Errorf("first line is %d wide", w)
	}
}
