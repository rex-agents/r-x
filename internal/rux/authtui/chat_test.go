package authtui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"
)

// drive runs cmd and feeds what it returns back into m, skipping clocks (anything that takes
// longer than a moment, like ticks and the poll).
func drive(m *chatModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				drive(m, c)
			}
			return
		}
		if msg != nil {
			_, next := m.Update(msg)
			drive(m, next)
		}
	case <-time.After(300 * time.Millisecond):
	}
}

func bootChat(t *testing.T, f *fake, tg Target) *chatModel {
	t.Helper()
	m := newChat(NewClient(f.srv.URL), tg, Options{Logo: logo})
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	p, err := m.c.Pack()
	if err != nil {
		t.Fatal(err)
	}
	_, cmd := m.Update(packMsg{p})
	drive(m, cmd)
	return m
}

func chatType(m *chatModel, s string) {
	for _, k := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune(s)}, {Type: tea.KeyEnter}} {
		_, cmd := m.Update(k)
		drive(m, cmd)
	}
}

func chatView(m *chatModel) string { return plain(zone.Scan(m.View())) }

// rux agent PROJECT on a project with no manager: the empty conversation, where the first
// message starts it, then the manager's thread.
func TestChatStartsAMissingManager(t *testing.T) {
	f := newFake(t)
	m := bootChat(t, f, Target{Project: "api", ProjectName: "api"})
	v := chatView(m)
	for _, want := range []string{"api's manager", "has no manager yet", "T-REX", "Tell the manager what to do", "not started"} {
		if !strings.Contains(v, want) {
			t.Errorf("empty manager conversation lacks %q\n%s", want, v)
		}
	}
	chatType(m, "triage the backlog")
	f.mu.Lock()
	got := append([]string(nil), f.managers...)
	f.mu.Unlock()
	if len(got) != 1 || got[0] != "api:triage the backlog" {
		t.Fatalf("managers started: %v", got)
	}
	if m.thread != "m-api" || m.pending != "" {
		t.Errorf("following %q, pending %q", m.thread, m.pending)
	}
}

// rux agent THREAD: the thread's events through chatview, with no tabs for its sub-agents (tab
// does nothing). rux agent THREAD/SUB shows a sub-agent read-only, and esc goes back to the thread.
func TestChatShowsAThreadAndItsSubAgents(t *testing.T) {
	f := newFake(t)
	m := bootChat(t, f, Target{Thread: "t1"})
	v := chatView(m)
	for _, want := range []string{"Looking at the auth handler.", "Read auth.go", "esc to interrupt", "Message this thread"} {
		if !strings.Contains(v, want) {
			t.Errorf("thread view lacks %q\n%s", want, v)
		}
	}
	if strings.Contains(v, "tests") {
		t.Errorf("the thread view shows its sub-agent's tab\n%s", v)
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	drive(m, cmd)
	if m.sub != "" {
		t.Fatalf("tab opened sub-agent %q", m.sub)
	}
	m = bootChat(t, f, Target{Thread: "t1", Sub: "s1"})
	if m.sub != "s1" || !m.chat.Conv().ReadOnly || !strings.Contains(chatView(m), "read only · a sub-agent") {
		t.Fatalf("rux agent t1/s1 isn't the sub-agent read-only: sub %q\n%s", m.sub, chatView(m))
	}
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	drive(m, cmd)
	if m.sub != "" {
		t.Error("esc didn't go back to the thread")
	}
	// esc on the running thread interrupts it.
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	drive(m, cmd)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.stopped) != 1 || f.stopped[0] != "t1" {
		t.Errorf("interrupted %v", f.stopped)
	}
}

// rux --simple: no dock, and enter on a thread says how to chat instead of opening it.
func TestSimpleHasNoChat(t *testing.T) {
	stubOpener(t, "linux") // no Rex, no display: enter only says what to run
	m := boot(t, newFake(t), 170, 45)
	m.opts.Simple = true
	press(m, "v", "down", "down", "down", "down") // the list: fix the login bug (t1)
	if m.docked() {
		t.Fatal("simple mode docks a conversation")
	}
	press(m, "enter")
	if m.tab == tabThread || !strings.Contains(m.flash, "rux agent t1") {
		t.Fatalf("enter: tab %v flash %q", m.tab, m.flash)
	}
	if v := plain(m.View()); strings.Contains(v, "Message this thread") {
		t.Errorf("simple mode shows a prompt:\n%s", v)
	}
}
