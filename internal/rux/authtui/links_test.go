package authtui

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// linkFake is the fake with a manager conversation that points at its work: a worker's news (an
// automatic link), then a reply linking the worker with a quote, its sub-agent, an archived
// thread and one that's gone.
func linkFake(t *testing.T) *fake {
	f := newFake(t)
	f.events = map[string][]string{"m-web": {
		`{"id":1,"ts":1,"ev":{"type":"rux_user","text":"how is the login fix going?"}}`,
		`{"id":2,"ts":2,"ev":{"type":"rux_user","text":"[rux] worker t1 (\"fix the login bug\") finished a turn after 720s. Its last message:\n\nPushed fix/login.\n\nUse read_thread for the full transcript."}}`,
		`{"id":3,"ts":3,"ev":{"type":"assistant","message":{"content":[{"type":"text","text":"Here's what the worker did, go take a look: [fix the login bug](rux:thread/t1 \"Looking at the auth handler\"). Its tests ran in [tests](rux:thread/t1/s1); the spike is [old thing](rux:thread/t4), and [the docs pass](rux:thread/zzz) is gone."}]}}}`,
		`{"id":4,"ts":4,"ev":{"type":"result","duration_ms":1000,"num_turns":1}}`,
	}}
	f.links = map[string]authapi.AgentLink{
		"thread/t1":    {Ref: "thread/t1", State: "ok", Kind: "worker", Thread: "t1", Title: "fix the login bug", Project: "web", ProjectName: "web app", Status: "idle"},
		"thread/t1/s1": {Ref: "thread/t1/s1", State: "ok", Kind: "sub-agent", Thread: "t1", Sub: "s1", Title: "tests", Project: "web", ProjectName: "web app", Status: "idle"},
		"thread/t4":    {Ref: "thread/t4", State: "archived", Kind: "worker", Thread: "t4", Title: "old thing", Project: "api", ProjectName: "api", Status: "archived"},
	}
	return f
}

// rux agent on a manager: the links are cards; ctrl+g walks them from the newest, enter opens
// one, esc comes back; missing and archived ones say so instead of opening.
func TestChatAgentLinks(t *testing.T) {
	f := linkFake(t)
	m := bootChat(t, f, Target{Thread: "m-web"})
	v := chatView(m)
	for _, want := range []string{"▸ thread", "fix the login bug", "↳ sub-agent", "tests", "archived", "not found", "web app", "open ›", "│ Looking at the auth handler", "finished a turn after 720s"} {
		if !strings.Contains(v, want) {
			t.Errorf("manager conversation lacks %q\n%s", want, v)
		}
	}
	if strings.Contains(v, "rux:thread") {
		t.Errorf("the link's URL shows:\n%s", v)
	}
	if n := len(m.chat.Links()); n != 5 {
		t.Fatalf("%d links, want 5 (the worker's news, then four in the reply)", n)
	}
	key := func(k tea.KeyMsg) { _, cmd := m.Update(k); drive(m, cmd) }
	ctrlG, enter, esc := tea.KeyMsg{Type: tea.KeyCtrlG}, tea.KeyMsg{Type: tea.KeyEnter}, tea.KeyMsg{Type: tea.KeyEsc}

	key(ctrlG) // the newest: the missing one
	if m.chat.LinkSel() != 4 {
		t.Fatalf("ctrl+g focused %d\n%s", m.chat.LinkSel(), chatView(m))
	}
	key(enter)
	if m.thread != "m-web" || !strings.Contains(chatView(m), "wasn't found") {
		t.Errorf("a missing link opened %q", m.thread)
	}
	key(ctrlG) // archived
	key(enter)
	if m.thread != "m-web" || !strings.Contains(chatView(m), "archived") {
		t.Errorf("an archived link opened %q", m.thread)
	}
	key(ctrlG) // the sub-agent
	key(enter)
	if m.thread != "t1" || m.sub != "s1" || !strings.Contains(chatView(m), "run the tests for s1") {
		t.Fatalf("the sub-agent link opened %q/%q\n%s", m.thread, m.sub, chatView(m))
	}
	key(esc)
	if m.thread != "m-web" || m.sub != "" || !strings.Contains(chatView(m), "Here's what the worker did") {
		t.Fatalf("esc went to %q/%q", m.thread, m.sub)
	}
	if m.chat.LinkSel() != 2 {
		t.Errorf("back, link %d is focused; want the one opened (2)", m.chat.LinkSel())
	}
	key(ctrlG) // the worker, with its quote
	if m.chat.LinkSel() != 1 {
		t.Fatalf("focused %d", m.chat.LinkSel())
	}
	key(enter)
	v = chatView(m)
	if m.thread != "t1" || m.sub != "" || !strings.Contains(v, "▌ ") || !strings.Contains(v, "Looking at the auth handler") {
		t.Fatalf("the worker link opened %q, unmarked:\n%s", m.thread, v)
	}
	if os.Getenv("LINK_DUMP") != "" {
		os.WriteFile(os.Getenv("LINK_DUMP")+".worker.txt", []byte(v), 0o644)
	}
	key(esc)
	if m.thread != "m-web" {
		t.Errorf("esc went to %q", m.thread)
	}
}

// The authority TUI: a link opens over the conversation, esc comes back, tab leaves both.
func TestTUIAgentLinks(t *testing.T) {
	f := linkFake(t)
	m := boot(t, f, 120, 45)
	runCmd(m, m.openConv("m-web", ""))
	runCmd(m, nil)
	press(m, "ctrl+g", "esc") // nudge: the cards are drawn, the links asked about; esc lets go
	v := plain(zone.Scan(m.View()))
	for _, want := range []string{"▸ thread", "↳ sub-agent", "not found", "archived", "ctrl+g"} {
		if !strings.Contains(v, want) {
			t.Errorf("TUI conversation lacks %q\n%s", want, v)
		}
	}
	if os.Getenv("LINK_DUMP") != "" { // the whole conversation, for a look
		m.Update(tea.WindowSizeMsg{Width: 110, Height: 62})
		m.Update(tea.KeyMsg{Type: tea.KeyHome})
		os.WriteFile(os.Getenv("LINK_DUMP")+".manager.txt", []byte(plain(zone.Scan(m.View()))), 0o644)
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 45})
	}
	press(m, "ctrl+g", "ctrl+g", "enter") // the newest is missing, then the archived one: enter does nothing
	if m.convID != "m-web" {
		t.Fatalf("an archived link opened %q", m.convID)
	}
	press(m, "ctrl+g", "enter")
	if m.convID != "t1" || m.convSub != "s1" {
		t.Fatalf("opened %q/%q", m.convID, m.convSub)
	}
	if v := plain(zone.Scan(m.View())); !strings.Contains(v, "back to the manager") {
		t.Errorf("the footer doesn't say where esc goes:\n%s", v)
	}
	press(m, "esc")
	if m.convID != "m-web" || m.convSub != "" || m.tab != tabThread {
		t.Fatalf("esc went to %q/%q (tab %v)", m.convID, m.convSub, m.tab)
	}
	if m.chat.LinkSel() != 2 {
		t.Errorf("back on the manager, link %d is focused; want the one opened (2)", m.chat.LinkSel())
	}
	press(m, "enter") // the sub-agent again
	if m.convID != "t1" {
		t.Fatalf("opened %q", m.convID)
	}
	press(m, "tab")
	if m.tab != tabPack || len(m.linkBack) != 0 {
		t.Errorf("tab left tab %v with %d stops", m.tab, len(m.linkBack))
	}
}
