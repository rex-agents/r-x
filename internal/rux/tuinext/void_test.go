package tuinext

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

func home(t *testing.T, api *fakeAPI, w, h int) *Model {
	t.Helper()
	lipgloss.SetColorProfile(termenv.Ascii)
	zone.NewGlobal()
	m := New(api, Options{Void: true})
	run(m, tea.WindowSizeMsg{Width: w, Height: h})
	run(m, m.fetchData()())
	return m
}

func typeText(m *Model, s string) {
	for _, r := range s {
		if r == ' ' {
			run(m, tea.KeyMsg{Type: tea.KeySpace})
			continue
		}
		run(m, key(string(r)))
	}
}

func TestVoidIsHome(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {160, 40}} {
		m := home(t, &fakeAPI{}, size[0], size[1])
		out := screen(m)
		for _, want := range []string{"rux  next", "Your agent", "Ask anything, or type @ for a workspace", "What changed in my folders today?", "⏎ ask"} {
			if !strings.Contains(out, want) {
				t.Fatalf("%dx%d: the void lacks %q:\n%s", size[0], size[1], want, out)
			}
		}
		if lines := strings.Split(out, "\n"); len(lines) != size[1] {
			t.Fatalf("%dx%d: %d lines", size[0], size[1], len(lines))
		}
	}
}

func TestVoidAsksTheLead(t *testing.T) {
	api := &fakeAPI{}
	m := home(t, api, 80, 24)
	typeText(m, "hello there")
	if out := screen(m); !strings.Contains(out, "hello there") || !strings.Contains(out, "Listening…") {
		t.Fatalf("typing shows in the composer:\n%s", out)
	}
	run(m, key("enter"))
	if len(api.sent) != 1 || api.sent[0] != "lead:hello there" {
		t.Fatalf("no lead yet: the message starts it: %v", api.sent)
	}
	if homeOf(m).show != showLead || m.leadThread() != "lead1" {
		t.Fatalf("sending opens the lead chat on the new lead: show %d lead %q", homeOf(m).show, m.leadThread())
	}
	if out := screen(m); !strings.Contains(out, "‹ esc  lead") {
		t.Fatalf("the lead chat at 80×24:\n%s", out)
	}
	// With a lead, the next message goes to it.
	typeText(m, "and now")
	run(m, key("enter"))
	if api.sent[len(api.sent)-1] != "lead1:and now" {
		t.Fatalf("the second message goes to the lead: %v", api.sent)
	}
	run(m, key("esc"))
	if homeOf(m).show != showVoid {
		t.Fatal("esc with an empty composer goes back to the void")
	}
	// 1-9 run a suggestion.
	run(m, key("1"))
	if api.sent[len(api.sent)-1] != "lead1:What changed in my folders today?" {
		t.Fatalf("1 runs the first suggestion: %v", api.sent)
	}
}

func TestVoidPicksAWorkspace(t *testing.T) {
	api := &fakeAPI{}
	m := home(t, api, 80, 24)
	typeText(m, "@pro")
	out := screen(m)
	if !strings.Contains(out, "Workspaces") || !strings.Contains(out, "Projects") || strings.Contains(out, "Monitor") || !strings.Contains(out, "pick a workspace") {
		t.Fatalf("@ lists the workspaces that match:\n%s", out)
	}
	run(m, key("enter"))
	if h := homeOf(m); h.chip != "Projects" || h.value != "" {
		t.Fatalf("enter picks it for the message: chip %q value %q", h.chip, h.value)
	}
	if out := screen(m); !strings.Contains(out, "Ready in Projects") || !strings.Contains(out, "Ask Projects…") {
		t.Fatalf("the chip shows:\n%s", out)
	}
	run(m, key("enter")) // nothing typed: open it
	if homeOf(m).show != showWorkspaces || m.workspace().Name != "Projects" {
		t.Fatalf("enter with a chip and no text opens the workspace: show %d ws %q", homeOf(m).show, m.workspace().Name)
	}
	run(m, tea.KeyMsg{Type: tea.KeyCtrlH})
	if homeOf(m).show != showVoid {
		t.Fatal("ctrl+h comes back to the void")
	}
	// esc closes the list and keeps what was typed before the @.
	typeText(m, "ask @x")
	run(m, key("esc"))
	if h := homeOf(m); h.value != "ask " {
		t.Fatalf("esc drops the @query: %q", h.value)
	}
}

func TestVoidMakesANewWorkspace(t *testing.T) {
	api := &fakeAPI{}
	m := home(t, api, 120, 30)
	typeText(m, "@Garden")
	if out := screen(m); !strings.Contains(out, "No workspace matches “Garden”") || !strings.Contains(out, "New workspace “Garden”") {
		t.Fatalf("no match offers a new workspace:\n%s", out)
	}
	run(m, key("enter"))
	if len(api.commits) != 1 || api.commits[0] != "New workspace Garden" {
		t.Fatalf("enter makes it: %v", api.commits)
	}
	if homeOf(m).show != showWorkspaces || m.workspace().Name != "Garden" || !m.panel {
		t.Fatalf("and opens it with the design chat: show %d ws %q panel %v", homeOf(m).show, m.workspace().Name, m.panel)
	}
}

func TestLeadChatAnswersADecision(t *testing.T) {
	api := &fakeAPI{threads: []authapi.ThreadSummary{
		{ID: "lead1", Kind: "lead", Title: "jarvis", Status: "waiting",
			Decision: &authapi.Decision{ID: "d1", Question: "Trust the new signing certificate?", Options: []authapi.DecisionOption{{ID: "a", Label: "trust it"}, {ID: "b", Label: "show the diff"}}}},
		{ID: "t1", Title: "SplitView component", Project: "r-x", Status: "working", Updated: "2026-12-05T11:00:00Z"},
		{ID: "t2", Title: "Rebuild docs site", Project: "rex/docs", Status: "failed", Updated: "2026-12-05T10:00:00Z"},
	}}
	m := home(t, api, 160, 40)
	out := screen(m)
	for _, want := range []string{"1 decision · lead · ctrl+k", "Rebuild docs site failed", "◉ jarvis", "Why did Rebuild docs site fail?"} {
		if !strings.Contains(out, want) {
			t.Fatalf("the void lacks %q:\n%s", want, out)
		}
	}
	// ctrl+k is the palette; what needs you comes first, the lead's question first of all.
	run(m, tea.KeyMsg{Type: tea.KeyCtrlK})
	if out := screen(m); !strings.Contains(out, "NEEDS YOU") || !strings.Contains(out, "Decision: Trust the new signing certificate?") || !strings.Contains(out, "The void") {
		t.Fatalf("the palette:\n%s", out)
	}
	run(m, key("enter"))
	if homeOf(m).show != showLead {
		t.Fatal("enter on the lead's question opens the lead chat")
	}
	m.w = 176
	out = screen(m)
	for _, want := range []string{"╭─ lead", "Trust the new signing certificate?", "1  trust it", "0  not now", "threads 2", "SplitView component", "health", "1–9 answer"} {
		if !strings.Contains(out, want) {
			t.Fatalf("the lead chat lacks %q:\n%s", want, out)
		}
	}
	run(m, key("1"))
	if len(api.sent) != 1 || api.sent[0] != "decide:lead1:d1:a" {
		t.Fatalf("1 answers the lead's question: %v", api.sent)
	}
}

func TestWorkspacesByDefault(t *testing.T) {
	m := New(&fakeAPI{}, Options{})
	if homeOf(m).show != showWorkspaces {
		t.Fatal("without Options.Void tui-next opens the workspaces")
	}
}
