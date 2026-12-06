package kit

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// The fixtures are the artboards' own data (docs/design/agentic-os-homescreen/TUI*.dc.html).

func plain(t *testing.T, lines []string, w int) string {
	t.Helper()
	for i, l := range lines {
		if lw := ansi.StringWidth(l); lw != w {
			t.Fatalf("line %d is %d wide, not %d: %q", i, lw, w, ansi.Strip(l))
		}
		lines[i] = strings.TrimRight(ansi.Strip(l), " ")
	}
	return strings.Join(lines, "\n") + "\n"
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name+".txt")
	if *update {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/rux/termui/kit -update)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs from the golden file (go test -update to accept):\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

var s = DefaultStyle()

func fixtureVoid() Void {
	return Void{
		Host: "jarvis", Version: "v79", Presence: "Awake", Detail: "watching 3 folders, 4 services", Short: "3 folders, 4 services",
		Focused: true,
		Suggestions: []Suggestion{
			{"What changed in my folders today?", ""}, {"Review the 3 open PRs in r-x", "Code"}, {"Why did the docs build fail?", "Messages"},
			{"Summarize RX-112 from Linear", "Team"}, {"Update the docs for PR #97", "Wiki"}, {"Turn today’s notes into tasks", "Notebook"},
			{"Add a folder as a new project", ""}, {"Connect an MCP server", ""}, {"Show threads waiting on me", ""},
		},
		Spaces: []Space{
			{Name: "Messages", Glyph: "MS", Desc: "Threads and projects, Messages style"}, {Name: "Team", Glyph: "TM", Desc: "Projects as channels, threads as jobs"},
			{Name: "Code", Glyph: "CD", Desc: "r-x and ui-next in an editor"}, {Name: "Wiki", Glyph: "WK", Desc: "Docs folders your project agents keep"},
			{Name: "Notebook", Glyph: "NB", Desc: "Markdown in ~/Notes"}, {Name: "Living Room", Glyph: "LR", Desc: "TV, served from jarvis"},
		},
		Bodies: []Body{
			{Role: RoleManager, Tag: "rx"}, {Role: RoleThread, Status: "working", Name: "splitview"}, {Role: RoleManager, Tag: "hl"},
			{Role: RoleThread, Status: "working"}, {Role: RoleManager, Tag: "cm"},
		},
		Notices: []Notice{{Status: "waiting", Label: "1 decision", Detail: "rox-macos manager", Key: "ctrl+k"}, {Status: "failed", Label: "docs build failed"}},
	}
}

func TestVoid(t *testing.T) {
	v := fixtureVoid()
	golden(t, "void-160x40", plain(t, v.Render(s, 160, 40), 160))
	golden(t, "void-80x24", plain(t, v.Render(s, 80, 24), 80))
	golden(t, "void-120x30", plain(t, v.Render(s, 120, 30), 120))

	at := v
	at.Value = "@co"
	golden(t, "void-at-80x24", plain(t, at.Render(s, 80, 24), 80))
	at.Value, at.Active = "@", 2
	golden(t, "void-at-160x40", plain(t, at.Render(s, 160, 40), 160))
	at.Value = "fix the @zz"
	golden(t, "void-at-new-80x24", plain(t, at.Render(s, 80, 24), 80))

	chip := v
	chip.Chip = "Code"
	out := ansi.Strip(strings.Join(chip.Render(s, 80, 24), "\n"))
	if !strings.Contains(out, "Ready in Code") || !strings.Contains(out, "@Code") || !strings.Contains(out, "Ask Code…") {
		t.Errorf("a chip shows in the presence line and the composer:\n%s", out)
	}
}

func TestVoidQuery(t *testing.T) {
	v := Void{Spaces: fixtureVoid().Spaces}
	for _, c := range []struct {
		value, q string
		open     bool
		n        int
		rest     string
	}{
		{"", "", false, 6, ""},
		{"@", "", true, 6, ""},
		{"@co", "co", true, 1, ""},
		{"ask @w", "w", true, 1, "ask "},
		{"mail@x.com", "", false, 6, "mail@x.com"},
		{"@zz", "zz", true, 0, ""},
	} {
		v.Value = c.value
		q, open := v.Query()
		if q != c.q || open != c.open || (open && len(v.Matches()) != c.n) || (open && v.WithoutQuery() != c.rest) {
			t.Errorf("%q: query %q open %v matches %d rest %q", c.value, q, open, len(v.Matches()), v.WithoutQuery())
		}
	}
	for name, want := range map[string]string{"Messages": "MS", "Team": "TM", "Code": "CD", "Wiki": "WK", "Living Room": "LR", "Today": "TD"} {
		if g := Glyph(name); g != want {
			t.Errorf("Glyph(%q) = %q, want %q", name, g, want)
		}
	}
}

func fixtureLead() Lead {
	dec := &Decision{Source: "rox-macos manager", Age: "3d", Decline: "not now", Decision: &authapi.Decision{ID: "d1", Question: "Trust the new signing certificate for auto-update?",
		Options: []authapi.DecisionOption{{ID: "a", Label: "trust it and ship build 412"}, {ID: "b", Label: "show the diff"}}}}
	return Lead{
		Tabs: []string{"Today", "Activity", "TV", "Wiki"}, Active: 0, Presence: "watching 3 folders, 4 services", Host: "jarvis", Version: "v89",
		Chat: Chat{Messages: []Message{
			{Role: "you", Name: "you", Initial: "C", At: "22:39", Text: "make a new workspace with agent metrics for my tv"},
			{Role: RoleLead, Name: "lead", At: "22:39", Text: "I’ll build a TV workspace with big at-a-glance panels and keep your current workspaces as they are.", Items: []Item{
				{Kind: "blank"},
				{Kind: "tool", Status: "done", Verb: "read", Target: "~/Developer/r-x/workspaces/*.workspace", Note: "6 files"},
				{Kind: "tool", Status: "done", Verb: "wrote", Target: "~/Developer/r-x/workspaces/tv.workspace", Note: "+84", NoteTone: "good"},
				{Kind: "tool", Status: "waiting", Verb: "check", Target: "layout names panel \"lead\", which isn’t defined"},
				{Kind: "tool", Status: "done", Verb: "fixed", Target: "pointed it at lead-chat", Note: "+1 −1", NoteTone: "good"},
				{Kind: "blank"},
				{Kind: "text", Text: "Your new TV workspace is after Today and Activity. It uses the standard components for now:"},
				{Kind: "bullet", Text: "top strip: agents working, waiting on you, host load"},
				{Kind: "bullet", Text: "left: the live map of your lead, projects and threads"},
				{Kind: "bullet", Text: "middle: running threads with your usage below"},
				{Kind: "bullet", Text: "right: the last 24 hours, ranked by project"},
				{Kind: "blank"},
				{Kind: "sources", Chips: []Chip{{Name: "~/Developer/r-x"}, {Name: "github", Service: true}}},
			}},
			{Role: "you", Name: "you", Initial: "C", At: "22:44", Text: "what’s blocking the release?"},
			{Role: RoleLead, Name: "lead", At: "22:44", Text: "One decision is blocking it.", Aside: "(rox-macos manager · 3d)", Items: []Item{{Kind: "decision", Decision: dec}}},
		}},
		Composer: Composer{Value: "/approve rox-macos", Focused: true, Below: []string{s.Completions([]string{"/approve", "/open", "/threads", "/tv", "@r-x", "@home-lab"})}},
		Threads: []ThreadRow{
			{"working", "SplitView component", "r-x", "12m"}, {"working", "tui-next: renderer", "r-x", "2h"},
			{"waiting", "auto-update trust", "rox-macos", "3d"}, {"waiting", "Proxmox nodes", "home-lab", "3d"},
			{"idle", "Green theme", "cm", "5h"}, {"failed", "Rebuild docs site", "rex/docs", "2h"}, {"done", "HIG component audit", "r-x", "1d"},
		},
		Health: &Health{
			Stats:    []Stat{{Label: "tests", Value: "98.4%", Tone: "good", Sub: "?1.2"}, {Label: "open PRs", Value: "3"}, {Label: "needs you", Value: "2", Tone: "warn"}},
			Meters:   []Bar{{Label: "cpu", Spark: []float64{2, 3, 3, 5, 7, 6, 4, 3, 2, 3, 5, 6, 7, 7, 5, 3, 2, 2, 3, 4, 5, 6, 5, 3, 2, 3, 4, 5, 6}, Value: "31%"}, {Label: "mem", Frac: .62, Tone: "accent", Value: "62%"}, {Label: "tok", Frac: .41, Value: "41% of daily"}},
			Projects: []Bar{{Label: "r-x", Frac: .8, Value: "4"}, {Label: "home-lab", Frac: .2, Tone: "warn", Value: "1"}, {Label: "rox-macos", Frac: .2, Tone: "warn", Value: "1"}},
		},
		Sources: []Source{
			{Name: "~/Developer/r-x", State: "watching"}, {Name: "~/Notes", State: "watching"}, {Name: "github", Service: true, State: "connected"},
			{Name: "linear", Service: true, State: "sign in again", Tone: "warn"}, {Name: "truenas", Service: true, State: "unreachable", Tone: "muted"},
		},
		Needs: 2, Tokens: "48k tok",
	}
}

func TestLead(t *testing.T) {
	l := fixtureLead()
	golden(t, "lead-176x39", plain(t, l.Render(s, 176, 39), 176))
	golden(t, "lead-120x30", plain(t, l.Render(s, 120, 30), 120))

	c := fixtureLead()
	c.Tabs, c.Active, c.Needs = []string{"Today", "Lead", "TV", "Wiki"}, 1, 1
	dec := &Decision{Source: "rox-macos manager", Age: "3d", Decline: "not now", Decision: &authapi.Decision{ID: "d1", Question: "Trust the new signing certificate for auto-update?",
		Options: []authapi.DecisionOption{{ID: "a", Label: "trust it and ship build 412"}, {ID: "b", Label: "show the certificate diff"}}}}
	c.Chat.Messages = []Message{
		{Role: "you", Name: "you", Initial: "C", Text: "what’s blocking the release?"},
		{Role: RoleLead, Name: "lead", Text: "One decision is blocking it.", Items: []Item{{Kind: "decision", Decision: dec}}},
	}
	c.Activity = []Activity{{Status: "working", Name: "splitview", Text: "testing at 1920×1080", Spinner: "⠋", Detail: "r-x · $0.31"}, {Status: "failed", Name: "docs site", Text: "failed in the build step", Detail: "rex/docs"}}
	c.Composer = Composer{Value: "1", Focused: true}
	c.Deciding = true
	golden(t, "lead-80x24", plain(t, c.Render(s, 80, 24), 80))
}

// TestKit draws the 27 components with the artboard's data.
func TestKit(t *testing.T) {
	const wide, narrow = 108, 50
	var out []string
	add := func(n int, title string, w int, lines []string) {
		out = append(out, "", "── "+title+" ──")
		out = append(out, strings.Split(strings.TrimSuffix(plain(t, lines, w), "\n"), "\n")...)
	}
	// 1 Agent chat
	chat := Chat{MarkW: 2, NameW: 8, Messages: []Message{
		{Role: "you", Name: "you", Initial: "C", Text: "what’s blocking the release?"},
		{Role: RoleLead, Name: "lead", Status: "working", Text: "Two things need you:", Items: []Item{
			{Kind: "row", Status: "waiting", Cols: []string{"rox-macos", "approve a signing change", s.Muted("~/Developer/rox-macos")}, Widths: []int{13, 34}},
			{Kind: "row", Status: "waiting", Cols: []string{"home-lab", "pick a reboot window for 2 nodes", s.Muted("proxmox ") + s.Warn("●")}, Widths: []int{13, 34}},
			{Kind: "text", Text: "Everything else is moving. splitview is on its tvOS pass."},
		}},
		{Role: RoleManager, Name: "r-x", Tag: "rx", Text: "PR #97 is green on phone, tablet and desktop.", Source: "github · PR #97"},
	}}
	head := []string{Spread(s.Mark(RoleLead, "", "")+" "+s.Strong("lead")+"  "+s.Muted("· watching 3 folders, 4 services"), s.Muted("● jarvis"), wide), s.Rule(wide)}
	thread := Chat{MarkW: 2, NameW: 8, Messages: []Message{{Role: RoleThread, Status: "working", Name: "splitview", Quiet: true, Text: "running tests at 1920×1080", Spinner: "⠋"}}}
	l1 := append(head, chat.Render(s, wide)...)
	l1 = append(l1, thread.Render(s, wide)...)
	l1 = append(l1, Fit("", wide))
	l1 = append(l1, Composer{Value: "approve the signing change and open the diff first", Focused: true}.Render(s, wide)...)
	l1 = append(l1, Fit(s.Completions([]string{"/approve", "/open", "/threads", "@r-x", "@home-lab", "⇥ complete", "⏎ send", "esc back"}), wide))
	add(1, "Agent chat", wide, l1)
	// 2 Wizard
	add(2, "Wizard", narrow, Wizard{Title: "New project", Steps: []string{"Folders", "Services", "Agent", "Review"}, Step: 1,
		Question: "Which services can this project agent use?", Options: []Option{{Label: "github", Detail: "connected", On: true}, {Label: "linear", Detail: "needs sign-in", On: true}, {Label: "truenas", Detail: "connected"}, {Label: "proxmox", Detail: "connected"}},
		Tones: []string{"", "warn"}, LabelW: 14, Hints: []string{"↑↓ move", "space toggle", "⏎ next", "← back", "esc cancel"}}.Render(s, narrow))
	// 3 Dashboard
	add(3, "Dashboard", wide, Dashboard{
		Stats: []Stat{{"threads", "4 running", "goodbold", "1 done today"}, {"needs you", "2", "warn", "oldest 3d"}, {"open PRs", "3", "strong", "r-x · ui-next"}, {"tests", "98.4%", "good", "? 1.2 since Mon"}},
		Left:  Bars{Title: "threads by project", Bars: []Bar{{Label: "r-x", Frac: .8, Value: "4"}, {Label: "home-lab", Frac: .2, Tone: "warn", Value: "1"}, {Label: "chrisdmacrae.com", Frac: .2, Value: "1"}, {Label: "rox-macos", Frac: .2, Tone: "warn", Value: "1"}}, BarW: 24},
		Right: Bars{Right: "jarvis", LabelW: 6, BarW: 25, Bars: []Bar{{Label: "cpu", Spark: []float64{2, 3, 3, 5, 7, 6, 4, 3, 2, 3, 5, 6, 7, 7, 5, 3, 2, 2, 3, 4, 5, 6, 5, 3, 2}, Value: "31%"}, {Label: "mem", Frac: .62, Tone: "accent", Value: "62%"}, {Label: "disk", Frac: .72, Tone: "accent", Value: "72%"}, {Label: "gpu", Frac: .18, Tone: "accent", Value: "18%"}}},
	}.Render(s, wide))
	// 4 Command palette
	add(4, "Command palette", narrow, Palette{Query: "spl", Total: 212, Items: []PaletteItem{{"SplitView.tsx", "~/Developer/r-x"}, {"SplitView component", "thread · r-x"}, {"PR #97 · SplitView", "github"}, {"/split  pane right", "command"}}}.Render(s, narrow))
	// 6 Select
	add(6, "Select", narrow, Select{Title: "Open which workspace?", Cursor: 1, LabelW: 14, Hints: []string{"↑↓ move", "⏎ select", "type to filter"},
		Options: []Option{{Label: "Messages", Detail: "threads and projects"}, {Label: "Code", Detail: "r-x in an editor"}, {Label: "Wiki", Detail: "docs folders"}, {Label: "Notebook", Detail: "~/Notes"}, {Label: "Living Room", Detail: "tv · jarvis"}}}.Render(s, narrow))
	// 7 Diff viewer
	add(7, "Diff viewer", wide, Diff{Path: "docs/workspaces.md", Summary: "1 change · +2 −1 · uncommitted", Left: "main", Right: "working tree",
		L:     []DiffLine{{"12", "## Breakpoints", false}, {"13", "", false}, {"14", "Layouts are fluid in each range.", false}, {"15", "On tv, rows keep the desktop", true}, {"", "height.", true}, {"16", "", false}, {"17", "| phone   | < 600px  |", false}},
		R:     []DiffLine{{"12", "## Breakpoints", false}, {"13", "", false}, {"14", "Layouts are fluid in each range.", false}, {"15", "On tv, every focusable row", true}, {"16", "grows to 66pt and lifts.", true}, {"17", "", false}, {"18", "| phone   | < 600px  |", false}},
		Hints: []string{"]c next change", "[c previous", "s stage", "w write", "q quit"}}.Render(s, wide))
	// 8 Decision (PLACEHOLDER(signals))
	add(8, "Decision", narrow, s.Decision(Decision{Source: "rox-macos manager", Age: "3d", Decision: &authapi.Decision{ID: "d1", Question: "Trust the new signing certificate for auto-update?",
		Options: []authapi.DecisionOption{{ID: "a", Label: "Trust it and ship build 412"}, {ID: "b", Label: "Show me the certificate diff"}}}}, narrow))
	// 9 Table
	cols := []Column{{"ID", 6, false}, {"THREAD", 29, false}, {"PROJECT", 18, false}, {"STATUS", 14, false}, {"AGE", 6, false}, {"TOKENS", 9, false}, {"COST", 0, false}}
	row := func(id, title, proj, st, label, age, tok, cost string) []Cell {
		return []Cell{{Text: id}, {Text: title}, {Text: proj, Tone: "muted"}, {Text: label, Status: st}, {Text: age}, {Text: tok}, {Text: cost}}
	}
	add(9, "Table", wide, Table{Columns: cols, Indent: 2, Cursor: 0, Footer: "sort: status ▾   s sort  / filter  ⏎ open  x stop", FooterR: "6 of 6", Rows: [][]Cell{
		row("t-97", "SplitView component", "r-x", "working", "working", "12m", "48.2k", "$0.31"),
		row("t-98", "tui-next: component TUI", "r-x", "working", "working", "2h", "210k", "$1.40"),
		row("t-12", "Decide: auto-update trust", "rox-macos", "waiting", "waiting", "3d", "9.1k", "$0.06"),
		row("t-41", "Green theme", "chrisdmacrae.com", "idle", "idle", "5h", "33k", "$0.22"),
		row("t-07", "Stuck: Proxmox nodes", "home-lab", "waiting", "waiting", "3d", "4.0k", "$0.03"),
		row("t-96", "HIG component audit", "r-x", "done", "done", "1d", "120k", "$0.80"),
	}}.Render(s, wide))
	// 10 Multi-select
	add(10, "Multi-select", narrow, MultiSelect{Title: "Which threads should I stop?", Cursor: 1, LabelW: 25, Hints: []string{"space toggle", "a all", "n none", "⏎ confirm"},
		Options: []Option{{Label: "tui-next: component TUI", Detail: "r-x", Status: "working", On: true}, {Label: "SplitView component", Detail: "r-x", Status: "working", On: true}, {Label: "Green theme", Detail: "cm", Status: "idle"}, {Label: "Stuck: Proxmox nodes", Detail: "home-lab", Status: "waiting"}}}.Render(s, narrow))
	// 11 Log stream
	add(11, "Log stream", wide, Logs{Filters: []string{"project:r-x", "level:≥info"}, Following: true, Lines: []LogLine{
		{"22:41:02", "info", "splitview", "ran `pnpm test SplitView --breakpoints tv`", false},
		{"22:41:09", "info", "splitview", "✓ collapses to a sheet below 900px", false},
		{"22:41:11", "warn", "splitview", "row height 44 < 66 at breakpoint tv", false},
		{"22:41:12", "info", "lead", "read ~/Developer/r-x/packages/hig/panes.tsx", true},
		{"22:41:20", "error", "tui-next", "renderer.ts:88 focus ring overflows cell", false},
	}}.Render(s, wide))
	// 12 Progress
	add(12, "Progress", narrow, Progress{Title: "Syncing project sources", Footer: "indexing 1,204 of 1,870 files · 12s left", Steps: []Step{
		{"~/Developer/r-x", 1, "done", ""}, {"~/Developer/ui-next", .64, "", ""}, {"github", .35, "", "accent"}, {"linear", 0, "wait", ""},
	}}.Render(s, narrow))
	// 13 Kanban
	add(13, "Kanban", wide, Kanban{Hints: []string{"←→ column", "↑↓ card", "⏎ open", "m move", "n new thread"}, Lanes: []Lane{
		{"working", "working", []Card{{"working", "SplitView component", "r-x · 12m"}, {"working", "tui-next renderer", "r-x · 2h"}}},
		{"waiting", "waiting", []Card{{"waiting", "auto-update trust", "rox-macos · 3d"}, {"waiting", "Proxmox nodes", "home-lab · 3d"}}},
		{"idle", "idle", []Card{{"idle", "Green theme", "chrisdmacrae.com"}}},
		{"done", "done", []Card{{"done", "HIG component audit", "r-x · yesterday"}}},
	}}.Render(s, wide))
	// 14 Agent states
	add(14, "Agent states", narrow, s.RenderLegend(narrow))
	// 15 Process monitor
	pcols := []Column{{"PID", 5, false}, {"AGENT", 13, false}, {"PROJECT", 11, false}, {"STATE", 11, false}, {"CPU", 6, false}, {"MEM", 7, false}, {"TOKENS/s", 10, false}, {"TOOL", 0, false}}
	prow := func(pid, agent, proj, st, label, cpu, mem, tok, tool string) []Cell {
		return []Cell{{Text: pid}, {Text: agent}, {Text: proj}, {Text: label, Status: st}, {Text: cpu}, {Text: mem}, {Text: tok}, {Text: tool}}
	}
	add(15, "Process monitor", wide, Top{CPU: .31, Mem: .62, Summary: "4 threads · 2 waiting", Hints: []string{"F5 tree", "F6 sort", "F9 stop", "⏎ attach", "space pause"},
		Table: Table{Columns: pcols, Indent: 2, Rows: [][]Cell{
			prow("4102", "splitview", "r-x", "working", "run", "12%", "210M", "38", "pnpm test --breakpoints tv"),
			prow("3981", "lead", "—", "working", "idle", "1%", "90M", "0", "—"),
			prow("2210", "auto-update", "rox-macos", "waiting", "wait", "0%", "40M", "0", "waiting on approval"),
		}}}.Render(s, wide))
	// 16 Permission
	add(16, "Permission", narrow, Permission{Role: RoleManager, Tag: "hl", Who: "home-lab", Tool: "proxmox.node.reboot", Args: []Arg{{"node", "pve-2"}, {"delay", "300s"}}, Warning: "This restarts a machine on your network."}.Render(s, narrow))
	// 17 Text input
	add(17, "Text input", narrow, Input{Label: "Name this project", Value: "home lab", Focused: true, Problem: "use lowercase and dashes, like home-lab", Suggestion: "home-lab"}.Render(s, narrow))
	// 18 Tabs
	add(18, "Tabs", narrow, Tabs{Labels: []string{"Today", "Activity", "TV", "Wiki"}, Rule: true}.Render(s, narrow))
	// 19 Toast
	add(19, "Toast", 38, Toast{Role: RoleLead, Who: "lead", When: "just now", Text: "SplitView passed at all four breakpoints. Merge after #96?", Actions: []Arg{{"m", "merge"}, {"o", "open"}, {"esc", "dismiss"}}}.Render(s, 38))
	// 20 Help
	add(20, "Help", narrow, Help{Groups: []KeyGroup{
		{"global", []Arg{{"ctrl+k", "palette"}, {"ctrl+h", "the void"}, {"?", "this help"}, {"q", "back / quit"}}},
		{"threads", []Arg{{"⏎", "open"}, {"x", "stop"}, {"a", "approve"}, {"/", "filter"}}},
		{"panes", []Arg{{"ctrl+w v", "split right"}, {"ctrl+w s", "split below"}, {"ctrl+w o", "only this"}}},
		{"agent", []Arg{{"@", "mention"}, {"/", "command"}, {"!", "shell"}}},
	}}.Render(s, narrow))
	// 21 Agent tree
	add(21, "Agent tree", narrow, AgentTree{Root: TreeNode{Role: RoleLead, Name: "lead", Detail: "jarvis", Kids: []TreeNode{
		{Role: RoleManager, Name: "r-x manager", Detail: "r-x · github", Kids: []TreeNode{
			{Role: RoleThread, Status: "working", Name: "splitview", Detail: "working"},
			{Role: RoleThread, Status: "working", Name: "tui-next renderer", Detail: "working", Kids: []TreeNode{
				{Role: RoleSubAgent, Status: "working", Name: "impl-claude", Detail: "working"}, {Role: RoleSubAgent, Status: "waiting", Name: "critic", Detail: "waiting"}}},
		}},
		{Role: RoleManager, Name: "rox-macos manager", Kids: []TreeNode{{Role: RoleThread, Status: "waiting", Name: "auto-update trust", Detail: "wait", DetailTone: "warn"}}},
		{Role: RoleManager, Name: "home-lab manager", Detail: "proxmox", Kids: []TreeNode{{Role: RoleThread, Status: "failed", Name: "proxmox nodes", Detail: "failed", DetailTone: "bad"}}},
	}}}.Render(s, narrow))
	// 23 Form
	add(23, "Form", narrow, Form{Title: "Connect a service", Kind: "MCP server", Buttons: []string{"connect", "test", "cancel"}, Hint: "⇥ next field", Fields: []Field{
		{Label: "name", Value: "linear"}, {Label: "command", Value: "npx @linear/mcp"}, {Label: "scope", Kind: "radio", Value: "r-x", Options: []string{"r-x", "all projects"}},
		{Label: "tools", Kind: "checks", Options: []string{"read", "comment", "write"}, On: []bool{true, true, false}}, {Label: "token", Kind: "secret", Value: "xxxxxxxxxxxx", Note: "from keychain"},
	}}.Render(s, narrow))
	// 24 Markdown
	add(24, "Markdown", narrow, s.Markdown("# Workspaces DSL\n\nA workspace is a **routing paradigm**, a set of HIG components and a `token theme`.\n\n## Example\n```\nworkspace \"Messages\" {\n  route split(list, detail)\n}\n```\n\n- maintained by ◆ r-x", narrow))
	// 25 Heatmap
	add(25, "Heatmap", narrow, Heatmap{Title: "Agent activity", Range: "last 12 weeks", Rows: []string{"Mon", "Wed", "Fri", "Sun"}, Summary: "412 threads · 38 days",
		Values: [][]float64{{.2, .2, 0, .7, .5, .5, .2, 0, 0, 0, .5, .5, .2, 1, 1, 0, .2, .5, .5, .2}, {.2, 1, .2, 1, 0, .2, .2, 0, 1, .7, 1, .2, 1, .2, .2, .2, .2, .2, .7, 1}}}.Render(s, narrow))
	// 26 Sources
	add(26, "Sources", narrow, Sources{Title: "Sources", Hints: []string{"a add folder", "c connect service", "⏎ details", "r retry"}, Items: []Source{
		{Name: "~/Developer/r-x", State: "watching"}, {Name: "~/Notes", State: "watching"}, {Name: "github", Service: true, State: "connected"},
		{Name: "linear", Service: true, State: "sign in again", Tone: "warn"}, {Name: "truenas", Service: true, State: "unreachable", Tone: "muted"},
	}}.Render(s, narrow))
	// 27 Status line
	add(27, "Status line", wide, []string{StatusLine{Mode: "NORMAL", Path: []PathPart{{Name: "lead"}, {Role: RoleManager, Tag: "r-x"}, {Role: RoleThread, Status: "working", Name: "splitview"}},
		Branch: "feat/splitview ±2", Folder: "~/Developer/r-x", Needs: 2, Tokens: "48k tok", Host: "jarvis"}.Render(s, wide)})
	golden(t, "kit", strings.Join(out, "\n")+"\n")
}

// TestColors checks the roles reach the terminal: the lead's green, warnings, the selection fill.
func TestColors(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	st := NewStyle(DefaultStyle().T)
	if st.sel == nil {
		t.Fatal("the default theme has a selection fill")
	}
	if got := st.Sel("x"); !strings.Contains(got, "48;2;") {
		t.Errorf("Sel draws a background: %q", got)
	}
	if st.Mark(RoleLead, "", "") == st.Mark(RoleThread, "failed", "") {
		t.Error("the lead and a failed thread look the same")
	}
}

func TestMain(m *testing.M) {
	lipgloss.SetColorProfile(termenv.Ascii)
	os.Exit(m.Run())
}

// A tool call whose command spans lines (a heredoc) is still one row: extra lines would push the
// frame's top off the screen.
func TestToolRowIsOneLine(t *testing.T) {
	it := Item{Kind: "tool", Status: "done", Verb: "bash", Target: "python3 - <<'EOF'\nimport re\ndef sub():"}
	lines := it.render(Style{}, 60)
	if len(lines) != 1 || strings.Contains(lines[0], "\n") || !strings.Contains(ansi.Strip(lines[0]), "python3 - <<'EOF' import re") {
		t.Fatalf("one line: %q", lines)
	}
}
