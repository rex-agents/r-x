package authtui

import (
	"os"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// Every chat in the TUI types in the same composer (transcript.Composer): who it's for on the
// top border, the hint row with harness · model · effort and the send key on the bottom one.

func TestComposerTodayAndPastPanes(t *testing.T) {
	m, _ := bootDaily(t, 160, 50)
	v := plain(m.View())
	for _, want := range []string{"╭─ jarvis · today's lead", "│ ❯ talk to your lead agent…", "claude code · default · effort default · tab to type ─╯"} {
		if !strings.Contains(v, want) {
			t.Errorf("the Today composer lacks %q\n%s", want, v)
		}
	}
	press(m, "tab")
	if v := plain(m.View()); !strings.Contains(v, "effort default · enter send ↑ ─╯") {
		t.Errorf("the focused Today composer doesn't say enter sends:\n%s", v)
	}

	p, _ := bootDaily(t, 160, 50)
	selectRow(t, p, "day:2026-11-27")
	v = plain(p.View())
	for _, want := range []string{"│ ❯ ask jarvis about yesterday…", "claude code · default · effort default · tab to type ─╯"} {
		if !strings.Contains(v, want) {
			t.Errorf("the past day's composer lacks %q\n%s", want, v)
		}
	}
}

func TestComposerNewThreadForm(t *testing.T) {
	m, _ := bootDaily(t, 160, 50)
	press(m, "n")
	if m.form == nil {
		t.Fatal("n didn't open the new thread form")
	}
	v := plain(m.View())
	for _, want := range []string{"╭─ new thread · ", "what should the thread do?", "claude code · default · effort default · enter run ↑ ─╯", "placement", "authority"} {
		if !strings.Contains(v, want) {
			t.Errorf("the new thread form lacks %q\n%s", want, v)
		}
	}
}

// TestComposerDump writes docs/design/daily-view/tui-composers.txt: each place a message is
// typed, at 120 columns (the day panes need a docked list, so 140).
//
//	COMPOSER_DUMP=$PWD/docs/design/daily-view/tui-composers.txt go test ./internal/rux/authtui -run TestComposerDump
func TestComposerDump(t *testing.T) {
	p := os.Getenv("COMPOSER_DUMP")
	if p == "" {
		t.Skip("COMPOSER_DUMP names the file")
	}
	var b strings.Builder
	write := func(title, view string) {
		b.WriteString("==== " + title + " ====\n")
		for _, l := range strings.Split(view, "\n") {
			b.WriteString(strings.TrimRight(l, " ") + "\n")
		}
		b.WriteString("\n")
	}
	tail := func(view string, n int) string { // the bottom of a view, where its composer is
		ls := strings.Split(strings.TrimRight(view, "\n"), "\n")
		return strings.Join(ls[max(len(ls)-n, 0):], "\n")
	}
	f := newFake(t)
	f.mu.Lock()
	for i := range f.pack.Authorities {
		for j := range f.pack.Authorities[i].Threads {
			if th := &f.pack.Authorities[i].Threads[j]; th.ID == "t1" {
				th.Model, th.Effort = "opus", "high"
			}
		}
	}
	a := &f.pack.Authorities[0]
	a.Threads = append(a.Threads, authapi.ThreadSummary{ID: "lead-old", Title: "lead", Status: "idle", Authority: a.Name, Kind: authapi.LeadPastKind})
	f.mu.Unlock()
	write("1. a thread's conversation (rux agent THREAD, and the TUI's conversation), 120 columns", tail(chatView(bootChat(t, f, Target{Thread: "t1"})), 12))
	m := bootChat(t, f, Target{Thread: "t1", Sub: "s1"})
	write("2. a sub-agent's conversation: read-only, the composer locked", tail(chatView(m), 6))
	write("3. an earlier day's lead session: read-only, the composer locked", tail(chatView(bootChat(t, f, Target{Thread: "lead-old"})), 6))
	write("4. a project's manager before it starts (rux agent PROJECT)", tail(chatView(bootChat(t, f, Target{Project: "api"})), 6))
	write("5. the lead before today's session starts (rux agent lead)", tail(chatView(bootChat(t, f, Target{Lead: true})), 6))
	d, _ := bootDaily(t, 120, 40)
	press(d, "n")
	write("6. n: the new thread form, 120 columns", plain(d.View()))
	d, _ = bootDaily(t, 140, 50)
	press(d, "tab")
	write("7. the Today pane's composer, focused (140 columns: the pane needs the docked list)", plain(d.View()))
	d, _ = bootDaily(t, 140, 50)
	selectRow(t, d, "day:2026-11-27")
	write("8. a past day's \"ask jarvis\" composer (140 columns)", plain(d.View()))
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestComposerConversations(t *testing.T) {
	f := newFake(t)
	f.mu.Lock()
	for i := range f.pack.Authorities {
		for j := range f.pack.Authorities[i].Threads {
			if th := &f.pack.Authorities[i].Threads[j]; th.ID == "t1" {
				th.Model, th.Effort = "opus", "high"
			}
		}
	}
	a := &f.pack.Authorities[0]
	a.Threads = append(a.Threads, authapi.ThreadSummary{ID: "lead-old", Title: "lead", Status: "idle", Authority: a.Name, Kind: authapi.LeadPastKind})
	f.mu.Unlock()

	// A thread: its model and effort on the hint row, where it runs at the top right.
	m := bootChat(t, f, Target{Thread: "t1"})
	v := chatView(m)
	for _, want := range []string{"Message this thread", "claude code · opus · effort high · enter send ↑ ─╯"} {
		if !strings.Contains(v, want) {
			t.Errorf("the thread's composer lacks %q\n%s", want, v)
		}
	}

	// An earlier day's lead: the composer stays, locked, saying why.
	old := bootChat(t, f, Target{Thread: "lead-old"})
	v = chatView(old)
	for _, want := range []string{"read only · an earlier day's lead session", "read only ─╯"} {
		if !strings.Contains(v, want) {
			t.Errorf("the past lead's composer lacks %q\n%s", want, v)
		}
	}
	if strings.Contains(v, "enter send") {
		t.Errorf("a read-only composer offers to send:\n%s", v)
	}
}
