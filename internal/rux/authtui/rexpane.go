package authtui

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/rex-agents/r-x/internal/sys"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/rex-agents/r-x/internal/rexbridge"
)

// Opening an agent outside the TUI, with rux agent REF (the rux view) or rux agent REF
// --native (its own harness on its session).
//
// In rux --simple, which has no chat, enter on a card (the leader, a project's manager, a
// thread or a sub-agent) opens it this way, and N opens it natively. The first of these that
// works is used:
//
//  1. A Rex pane beside the TUI, when this terminal is one of Rex's (REX_BLOCK).
//  2. A new Rex tab, when the rux Rex actions are installed (rux rex install) and rex runs.
//  3. A new terminal window: on macOS the terminal the TUI runs in ($TERM_PROGRAM: iTerm,
//     Terminal, Ghostty, WezTerm, kitty), else Terminal; on Linux $TERMINAL, then
//     x-terminal-emulator, gnome-terminal, konsole, kitty, alacritty and wezterm. Not over ssh
//     (a window would open on the machine's screen, not yours), nor on Linux with no display.
//  4. None: the footer shows the command to run, and why nothing opened.
//
// In the full TUI, o and O open a Rex pane when in Rex, else o opens the conversation here and
// O runs the native harness in this terminal, with the TUI suspended; ctrl+t in a
// conversation is O.

// Stubs for the tests (lookEnv, runRex and execProc are in shell.go).
var (
	goos         = runtime.GOOS
	lookPath     = exec.LookPath
	rexInstalled = func() bool { return rexbridge.Installed("rux") }
	// startProc runs argv: to the end when wait (osascript, rex), else detached (a terminal).
	startProc = func(argv []string, wait bool) error {
		c := exec.Command(argv[0], argv[1:]...)
		if wait {
			out, err := c.CombinedOutput()
			if err != nil && len(out) > 0 {
				return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
			}
			return err
		}
		c.SysProcAttr = sys.DetachAttr()
		if err := c.Start(); err != nil {
			return err
		}
		go c.Wait()
		return nil
	}
)

// openWay is one way to open a command outside the TUI.
type openWay struct {
	where string   // "a Rex pane", "iTerm", ...: the footer says "opened in WHERE"
	argv  []string // what opens it
	wait  bool     // argv finishes once it's open (rex, osascript); a terminal is left running
}

// openWays are the ways to open argv, best first, and why there are none (or no window).
func openWays(argv []string, label string) (ways []openWay, why string) {
	rex, rexErr := lookPath("rex")
	if blk := lookEnv("REX_BLOCK"); blk != "" && rexErr == nil {
		args := []string{rex, "split"}
		if sess := lookEnv("REX_SESSION"); sess != "" {
			args = append(args, "-s", sess)
		}
		ways = append(ways, openWay{"a Rex pane", append(append(args, "-b", blk, "--split=right", "--label", label, "--"), argv...), true})
	} else if rexErr == nil && rexInstalled() {
		ways = append(ways, openWay{"a Rex tab", append([]string{rex, "run", "--label", label, "--"}, argv...), true})
	}
	term, noWindow := terminalWays(argv)
	return append(ways, term...), noWindow
}

// terminalWays are the ways to open argv in a new terminal window, or why there's no window.
func terminalWays(argv []string) ([]openWay, string) {
	overSSH := lookEnv("SSH_CONNECTION") != "" || lookEnv("SSH_TTY") != ""
	switch goos {
	case "darwin":
		if overSSH {
			return nil, "over ssh, a new window would open on the Mac's own screen"
		}
		return macTerminal(argv), ""
	case "windows":
		return nil, "rux can't open a terminal window on Windows"
	}
	if lookEnv("DISPLAY") == "" && lookEnv("WAYLAND_DISPLAY") == "" {
		if overSSH {
			return nil, "over ssh with no display, there's no window to open"
		}
		return nil, "there's no display to open a window on"
	}
	var ways []openWay
	add := func(name string, form func(bin string) []string) {
		if bin, err := lookPath(name); err == nil {
			ways = append(ways, openWay{filepath.Base(name), append(form(bin), argv...), false})
		}
	}
	if t := lookEnv("TERMINAL"); t != "" {
		fields := strings.Fields(t)
		if bin, err := lookPath(fields[0]); err == nil {
			ways = append(ways, openWay{filepath.Base(fields[0]), append(append(append([]string{bin}, fields[1:]...), "-e"), argv...), false})
		}
	}
	add("x-terminal-emulator", func(b string) []string { return []string{b, "-e"} })
	add("gnome-terminal", func(b string) []string { return []string{b, "--"} })
	add("konsole", func(b string) []string { return []string{b, "-e"} })
	add("kitty", func(b string) []string { return []string{b} })
	add("alacritty", func(b string) []string { return []string{b, "-e"} })
	add("wezterm", func(b string) []string { return []string{b, "start", "--"} })
	if len(ways) == 0 {
		return nil, "no terminal emulator found ($TERMINAL, x-terminal-emulator, gnome-terminal, konsole, kitty, alacritty, wezterm)"
	}
	return ways, ""
}

// macTerminal opens argv in the terminal the TUI runs in, falling back to Terminal.
func macTerminal(argv []string) []openWay {
	line := shellLine(argv)
	terminal := openWay{"Terminal", osascript(`tell application "Terminal"`, "activate", `do script "`+appleString(line)+`"`, "end tell"), true}
	var first []openWay
	switch tp := lookEnv("TERM_PROGRAM"); {
	case tp == "iTerm.app":
		first = append(first, openWay{"iTerm", osascript(`tell application "iTerm"`, "activate",
			`create window with default profile command "`+appleString(line)+`"`, "end tell"), true})
	case strings.EqualFold(tp, "ghostty"):
		first = append(first, openWay{"Ghostty", append([]string{"open", "-na", "Ghostty", "--args", "-e"}, argv...), true})
	case tp == "WezTerm":
		if bin, err := lookPath("wezterm"); err == nil {
			first = append(first, openWay{"WezTerm", append([]string{bin, "start", "--"}, argv...), false})
		} else {
			first = append(first, openWay{"WezTerm", append([]string{"open", "-na", "WezTerm", "--args", "start", "--"}, argv...), true})
		}
	case lookEnv("KITTY_WINDOW_ID") != "" || tp == "kitty":
		if bin, err := lookPath("kitty"); err == nil {
			first = append(first, openWay{"kitty", append([]string{bin}, argv...), false})
		} else {
			first = append(first, openWay{"kitty", append([]string{"open", "-na", "kitty", "--args"}, argv...), true})
		}
	}
	return append(first, terminal)
}

func osascript(lines ...string) []string {
	argv := []string{"osascript"}
	for _, l := range lines {
		argv = append(argv, "-e", l)
	}
	return argv
}

// appleString escapes s for an AppleScript string literal.
func appleString(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

// shellLine is argv as one sh command line.
func shellLine(argv []string) string {
	q := make([]string, len(argv))
	for i, a := range argv {
		if a != "" && strings.Trim(a, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:=@+,") == "" {
			q[i] = a
		} else {
			q[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(q, " ")
}

type openedMsg struct{ flash string }

// agentCommand is the rux agent command line that opens ref.
func (m *Model) agentCommand(ref string, native bool) []string {
	argv := []string{cmpOr(m.opts.Self, "rux"), "agent", ref, "--authority", m.c.Base}
	if native {
		argv = append(argv, "--native")
	}
	return argv
}

// openOutside opens ref (rux agent REF) outside the TUI: the first of openWays that works.
// What happened, or the command and why nothing opened, goes in the footer.
func (m *Model) openOutside(ref string, native bool) tea.Cmd {
	argv := m.agentCommand(ref, native)
	label := ref + map[bool]string{true: " · native", false: " · rux"}[native]
	shown := "rux agent " + ref + map[bool]string{true: " --native", false: ""}[native]
	m.flash = "opening " + label + "…"
	return func() tea.Msg {
		ways, why := openWays(argv, label)
		var errs []string
		for _, w := range ways {
			if err := startProc(w.argv, w.wait); err != nil {
				errs = append(errs, w.where+": "+err.Error())
				continue
			}
			return openedMsg{"opened " + label + " in " + w.where}
		}
		if len(errs) > 0 {
			why = strings.Join(errs, "; ")
		}
		if why == "" {
			why = "nowhere to open it"
		}
		return openedMsg{shown + " opens it · " + why}
	}
}

// simpleRef is what rux agent takes for card n: the thread, THREAD/SUB, lead, or the project
// (its manager); "" for a card that's no agent (scratch).
func (m *Model) simpleRef(n *node) string {
	switch {
	case n == nil:
		return ""
	case n.th != nil:
		return n.th.ID
	case n.sub != nil:
		if t := m.selected(colThread); t != nil && t.th != nil {
			return t.th.ID + "/" + n.sub.ID
		}
		return ""
	case n.kind == colLeader:
		return "lead"
	case n.kind == colProject && !n.scratch:
		return n.project
	}
	return ""
}

// agentTarget is the thread the selected card stands for: a thread, a project's manager, the
// lead, or a sub-agent (which is a thread of its own).
func (m *Model) agentTarget() string {
	n := m.current()
	switch {
	case n == nil:
		return ""
	case n.th != nil:
		return n.th.ID
	case n.sub != nil:
		return n.sub.ID
	}
	return ""
}

// openAgentPane is o and O in the full TUI (and ctrl+t in a conversation): a Rex pane in Rex;
// elsewhere o opens the conversation here, and O the native harness in this terminal.
func (m *Model) openAgentPane(id string, native bool) tea.Cmd {
	argv := m.agentCommand(id, native)
	label := id + map[bool]string{true: " · native", false: " · rux"}[native]
	if lookEnv("REX_BLOCK") != "" {
		m.flash = "opening " + label + " in a Rex pane"
		return m.shellCmd(argv, label)
	}
	if !native {
		return m.openThread(id)
	}
	m.flash = ""
	return execProc(exec.Command(argv[0], argv[1:]...), func(err error) tea.Msg { return shellDoneMsg{err} })
}

// simpleOpen is enter (or N, native) on a card in rux --simple.
func (m *Model) simpleOpen(native bool) tea.Cmd {
	n := m.current()
	ref := m.simpleRef(n)
	if ref == "" {
		if n != nil && n.scratch {
			m.flash = "scratch has no agent of its own: pick one of its threads"
		}
		return m.wantPreview()
	}
	return tea.Batch(m.openOutside(ref, native), m.wantPreview())
}
