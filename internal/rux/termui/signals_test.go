package termui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

func TestSignalGlyphsAndStatuses(t *testing.T) {
	var glyphs []string
	for _, s := range Statuses {
		glyphs = append(glyphs, s.Glyph())
	}
	// Never color alone: six statuses, six glyphs (web/src/ds/signalsModel.ts has the same table).
	if got := strings.Join(glyphs, " "); got != "· ● ○ ? ✕ ✓" {
		t.Fatalf("status glyphs %q", got)
	}
	var levels []string
	for _, l := range Levels {
		levels = append(levels, l.Glyph())
	}
	if got := strings.Join(levels, " "); got != "◉ ◆ ● ◦" {
		t.Fatalf("level glyphs %q", got)
	}
	for raw, want := range map[string]Status{
		"provisioning": StatusProvisioning, "starting": StatusProvisioning, "running": StatusWorking, "working": StatusWorking,
		"idle": StatusIdle, "asleep": StatusIdle, "waiting": StatusWaiting, "failed": StatusFailed, "lost": StatusFailed,
		"destroyed": StatusDone, "done": StatusDone, "new-thing": StatusIdle,
	} {
		if got := StatusOf(raw); got != want {
			t.Errorf("StatusOf(%q) = %s, want %s", raw, got, want)
		}
	}
	d := &authapi.Decision{ID: "d"}
	for _, c := range []struct {
		t    authapi.ThreadSummary
		want Status
	}{
		{authapi.ThreadSummary{Status: "running", Decision: d}, StatusWaiting},
		{authapi.ThreadSummary{Status: "idle", NeedsInput: true}, StatusWaiting},
		{authapi.ThreadSummary{Status: "idle", NeedsInput: true, Archived: true}, StatusDone},
		{authapi.ThreadSummary{Status: "failed"}, StatusFailed},
	} {
		if got := ThreadStatus(c.t); got != c.want {
			t.Errorf("ThreadStatus(%+v) = %s, want %s", c.t, got, c.want)
		}
	}
	for want, ts := range map[Level]authapi.ThreadSummary{
		LevelLead: {Kind: "lead"}, LevelManager: {Kind: "manager"}, LevelSubAgent: {Parent: "t1"}, LevelThread: {},
	} {
		if got := ThreadLevel(ts); got != want {
			t.Errorf("ThreadLevel = %s, want %s", got, want)
		}
	}
	lipgloss.SetColorProfile(termenv.Ascii)
	c := NewCtx(fixtureData(), nil)
	if got := c.StatusBadge(StatusWaiting); got != "? waiting" {
		t.Errorf("badge %q", got)
	}
	if got := c.AgentMark(LevelLead, StatusIdle) + c.AgentMark(LevelManager, StatusIdle) + c.AgentMark(LevelThread, StatusFailed) + c.AgentMark(LevelSubAgent, StatusWorking); got != "◉◆✕◦" {
		t.Errorf("marks %q", got)
	}
}

func TestSignalThemeRoles(t *testing.T) {
	th := ResolveTheme(nil, true)
	if th.Agent == nil || th.Needs == nil || th.Tone("agent") != th.Agent || th.Tone("needs") != th.Needs {
		t.Fatal("the theme has no agent or needs role")
	}
	if cc, ok := th.Agent.(lipgloss.CompleteColor); !ok || cc.TrueColor != "#3ee0a0" || cc.ANSI != "2" {
		t.Errorf("agent %#v", th.Agent)
	}
	if cc, ok := th.Needs.(lipgloss.CompleteColor); !ok || cc.TrueColor != "#f5b94a" || cc.ANSI != "3" {
		t.Errorf("needs %#v", th.Needs)
	}
	if th.Agent == th.Accent {
		t.Error("the agent hue must be its own role, not the accent")
	}
	// A seed that's too faint for the terminal is lifted to 3:1, keeping its hue.
	light := ResolveTheme(map[string]any{"mode": "light", "colors": map[string]any{"background": "#ffffff", "agent": "#e8fff0"}}, false)
	cc := light.Agent.(lipgloss.CompleteColor)
	if c, _ := parseHex(cc.TrueColor); contrast(c, rgb{0xf8, 0xf8, 0xf8}) < 3 {
		t.Errorf("agent %s isn't lifted to 3:1", cc.TrueColor)
	}
}

func TestDecisionCard(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	c := NewCtx(fixtureData(), nil)
	d := &authapi.Decision{ID: "d1", Question: "Trust the new signing certificate for auto-update?", Default: "ship",
		Created: now.Add(-72 * 60 * 60 * 1e9).Format("2006-01-02T15:04:05Z07:00"),
		Options: []authapi.DecisionOption{{ID: "ship", Label: "Trust it and ship build 412", Action: &authapi.DecisionAction{Type: "open_pr"}}, {ID: "diff", Label: "Show me the certificate diff"}}}
	got := strings.Join(c.Decision(DecisionCard{Decision: d, Source: "rox-macos manager", Age: DecisionAge(d, now)}, 70), "\n")
	// TUIKit 08: blank lines between the head, the question, the options and the footnote.
	want := strings.Join([]string{
		"? Decision · rox-macos manager · 3d",
		"",
		"Trust the new signing certificate for auto-update?",
		"",
		"   1  Trust it and ship build 412 (suggested) · opens a PR",
		"   2  Show me the certificate diff",
		"   0  Not now",
		"",
		"opening a PR is safe · nothing merges",
	}, "\n")
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	for k, want := range map[string][3]any{"1": {"ship", false, true}, "2": {"diff", false, true}, "0": {"", true, true}, "3": {"", false, false}, "x": {"", false, false}} {
		o, dec, ok := DecisionKey(k, d)
		if o != want[0] || dec != want[1] || ok != want[2] {
			t.Errorf("key %s: %q %v %v", k, o, dec, ok)
		}
	}
	if s := DecisionSource(authapi.ThreadSummary{Kind: "manager", Project: "r-x"}, c.Data.Projects()); s != "r-x manager" {
		t.Errorf("source %q", s)
	}
	// Every variant but row draws the body under the question.
	for _, v := range DecisionVariants {
		lines := c.Decision(DecisionCard{Decision: d, Source: "rox-macos manager", Age: DecisionAge(d, now), Variant: v, Body: []string{"- old", "+ new"}}, 70)
		out := ansi.Strip(strings.Join(lines, "\n"))
		if v != "row" && !strings.Contains(out, "auto-update?\n- old\n+ new") && !strings.Contains(out, "- old") {
			t.Errorf("variant %s lacks its body:\n%s", v, out)
		}
	}
}

// The Decision variants (INVENTORY S4) at a card's width and at 80×24's.
func TestDecisionVariants(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	c := NewCtx(fixtureData(), nil)
	d := &authapi.Decision{ID: "d1", Question: "Trust the new signing certificate for auto-update?",
		Options: []authapi.DecisionOption{{ID: "ship", Label: "Trust it and ship build 412"}, {ID: "diff", Label: "Show me the certificate diff"}}}
	short := &authapi.Decision{ID: "d2", Question: "Trust the signing certificate?",
		Options: []authapi.DecisionOption{{ID: "a", Label: "trust"}, {ID: "b", Label: "diff"}}}
	perm := &authapi.Decision{ID: "p", Question: PermissionQuestion("home-lab manager"),
		Options: []authapi.DecisionOption{{ID: "1", Label: "Allow once"}, {ID: "2", Label: "Always allow"}}}
	var b strings.Builder
	for _, w := range []int{60, 40} {
		for _, tc := range []struct {
			name string
			dc   DecisionCard
		}{
			{"card", DecisionCard{Decision: d, Source: "rox-macos manager", Age: "3d"}},
			{"inline", DecisionCard{Decision: short, Source: "rox-macos manager", Age: "3d", Variant: "inline"}},
			{"row", DecisionCard{Decision: d, Source: "rox-macos", Variant: "row"}},
			{"permission", DecisionCard{Decision: perm, Source: "home-lab manager", Variant: "permission", Decline: "Deny",
				Tool: "proxmox.node.reboot", Args: []DecisionArg{{"node", "pve-2"}, {"delay", "300s"}}, Risk: "This restarts a machine on your network."}},
			{"tv", DecisionCard{Decision: d, Source: "rox-macos manager", Age: "3d", Variant: "tv"}},
			{"answered row", DecisionCard{Decision: short, Variant: "row", Answered: "Answered: trust."}},
		} {
			lines := c.Decision(tc.dc, w)
			fmt.Fprintf(&b, "── %s · %d ──\n", tc.name, w)
			for _, l := range lines {
				if lw := ansi.StringWidth(l); lw > w {
					t.Errorf("%s at %d: a line is %d wide: %q", tc.name, w, lw, ansi.Strip(l))
				}
				b.WriteString(strings.TrimRight(ansi.Strip(l), " ") + "\n")
			}
			if tc.name == "row" && len(lines) != 1 {
				t.Errorf("a row is one line: %q", lines)
			}
		}
	}
	golden(t, "decision-variants", b.String())
}

// A static permission names a tool, and answers 1 once, 2 always, 0 deny.
func TestPermissionDecisionBlock(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	c := NewCtx(fixtureData(), nil)
	ws := signalDoc(t, `{"root":{"type":"Decision","props":{"variant":"permission","source":"home-lab manager","tool":"proxmox.node.reboot",
	  "args":[{"name":"node","value":"pve-2"}],"risk":"This restarts a machine."},"on":{"answer":{"action":"askAgent","params":{"prompt":"ok"}}}}}`)
	out := ansi.Strip(strings.Join(c.Workspace(nil, ws, 80, 20, true), "\n"))
	for _, want := range []string{"╭─ permission", "◆ hl home-lab wants to call a tool", "proxmox.node.reboot", "node: pve-2", "This restarts a machine.", "1  allow once   2  always allow   0  deny"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	c.Focus = c.Focusables()[0]
	ok, acts := c.Key("2")
	if !ok || len(acts) != 1 || acts[0].Name != "askAgent" {
		t.Fatalf("2 always: %v %v", ok, acts)
	}
	if out := ansi.Strip(strings.Join(c.Workspace(nil, ws, 80, 20, true), "\n")); !strings.Contains(out, "answered: Always allow") {
		t.Errorf("answered:\n%s", out)
	}
}

// signalDoc is a one-panel workspace with the given elements, rooted at "root".
func signalDoc(t *testing.T, els string) wsspec.Workspace {
	t.Helper()
	var d wsspec.Doc
	if err := json.Unmarshal([]byte(`{"workspaces":[{"name":"W","layout":"p","panels":{"p":{"title":"P","spec":{"root":"root","elements":`+els+`}}}}]}`), &d); err != nil {
		t.Fatal(err)
	}
	return d.Workspaces[0]
}

func TestSignalBlocks(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	data := fixtureData()
	data.threads = append(data.threads, authapi.ThreadSummary{ID: "m1", Kind: "manager", Project: "r-x", Status: "idle",
		Decision: &authapi.Decision{ID: "d9", Question: "Ship it?", Created: now.Format("2006-01-02T15:04:05Z07:00"), Options: []authapi.DecisionOption{{ID: "y", Label: "Yes"}}}})
	c := NewCtx(data, nil)
	ws := signalDoc(t, `{
	  "root": {"type":"Stack","children":["badge","mark","live","static"]},
	  "badge": {"type":"StatusBadge","props":{"status":"failed"}},
	  "mark": {"type":"AgentMark","props":{"level":"manager","label":"rox-macos","detail":"2 threads"}},
	  "live": {"type":"Decision","props":{"thread":"next"}},
	  "static": {"type":"Decision","props":{"question":"Pick a window","source":"home-lab","age":"1h",
	     "options":[{"label":"Tonight","action":{"action":"askAgent","params":{"prompt":"reboot tonight"}}},{"label":"Sunday"}]},
	     "on":{"decline":{"action":"setState","params":{"path":"/declined","value":true}}}}
	}`)
	out := ansi.Strip(strings.Join(c.Workspace(nil, ws, 120, 40, true), "\n"))
	for _, want := range []string{"✕ failed", "◆ rox-macos  2 threads", "? Decision · r-x manager · now", "Ship it?", "? Decision · home-lab · 1h", "   1  Tonight", "   0  Not now"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// Decisions take focus, and while focused digits are theirs (not workspace switches).
	var live, static string
	for _, f := range c.Focusables() {
		switch {
		case strings.HasSuffix(f, "live"):
			live = f
		case strings.HasSuffix(f, "static"):
			static = f
		}
	}
	if live == "" || static == "" {
		t.Fatalf("focusables %v", c.Focusables())
	}
	c.Focus = live
	if !c.Typing() {
		t.Error("a focused Decision should take digits")
	}
	if ok, acts := c.Key("2"); ok || len(acts) > 0 {
		t.Errorf("2 has no option here: %v %v", ok, acts)
	}
	ok, acts := c.Key("1")
	if !ok || len(acts) != 1 || acts[0].Name != "answerDecision" || acts[0].Params["thread"] != "m1" || acts[0].Params["id"] != "d9" || acts[0].Params["option"] != "y" {
		t.Fatalf("live answer: %v %v", ok, acts)
	}
	c.Focus = static
	ok, acts = c.Key("1")
	if !ok || len(acts) != 1 || acts[0].Name != "askAgent" || acts[0].Params["prompt"] != "reboot tonight" {
		t.Fatalf("static answer: %v %v", ok, acts)
	}
	out = ansi.Strip(strings.Join(c.Workspace(nil, ws, 120, 40, true), "\n"))
	if !strings.Contains(out, "answered: Tonight") {
		t.Errorf("the static decision should show its answer:\n%s", out)
	}
	if ok, _ := c.Key("0"); ok {
		t.Error("an answered decision takes no more keys")
	}
}

func TestStaticDecisionDeclines(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	c := NewCtx(fixtureData(), nil)
	ws := signalDoc(t, `{"root":{"type":"Decision","props":{"question":"Now?","options":[{"label":"Yes"}]},
	  "on":{"decline":{"action":"askAgent","params":{"prompt":"later"}}}}}`)
	c.Workspace(nil, ws, 80, 20, true)
	c.Focus = c.Focusables()[0]
	ok, acts := c.Key("0")
	if !ok || len(acts) != 1 || acts[0].Name != "askAgent" {
		t.Fatalf("decline: %v %v", ok, acts)
	}
}

func TestMonogramDomains(t *testing.T) {
	for in, want := range map[string]string{"chrisdmacrae.com": "CM", "rux.dev": "RU", "my-site.io": "MS", "rox-macos": "RM", "r-x": "RX", "home-lab": "HL"} {
		if got := Monogram(in); got != want {
			t.Errorf("Monogram(%q) = %q, want %q", in, got, want)
		}
	}
}
