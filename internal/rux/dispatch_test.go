package rux

import (
	"bytes"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

// runMain runs Main with args and returns what it printed and its exit code.
func runMain(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	defer func(a []string) { os.Args = a }(os.Args) // Main rewrites os.Args
	t.Setenv("NO_COLOR", "1")
	oldOut, oldErr := os.Stdout, os.Stderr
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	var bufs [2]bytes.Buffer
	var wg sync.WaitGroup
	var ws [2]*os.File
	for i := range bufs {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		ws[i] = w
		wg.Add(1)
		go func() { defer wg.Done(); io.Copy(&bufs[i], r); r.Close() }()
	}
	os.Stdout, os.Stderr = ws[0], ws[1]
	code = Main("test", args)
	ws[0].Close()
	ws[1].Close()
	wg.Wait()
	return bufs[0].String(), bufs[1].String(), code
}

// stubEntryPoints replaces the TUI, rux agent and Rex-pane entry points for the test.
func stubEntryPoints(t *testing.T) (got *string, gotArgs *[]string) {
	sTUI, sSimple, sChat, sCmd := tuiFn, simpleTUIFn, agentChatFn, agentCmdFn
	t.Cleanup(func() { tuiFn, simpleTUIFn, agentChatFn, agentCmdFn = sTUI, sSimple, sChat, sCmd })
	var g string
	var ga []string
	tuiFn = func() { g, ga = "tui", nil }
	simpleTUIFn = func() { g, ga = "simple", nil }
	agentChatFn = func(a []string) { g, ga = "chat", a }
	agentCmdFn = func(a []string) { g, ga = "agentcmd", a }
	return &g, &ga
}

// TestMainDispatch checks which entry point each command line reaches.
func TestMainDispatch(t *testing.T) {
	got, gotArgs := stubEntryPoints(t)
	cases := []struct {
		args       []string
		want       string
		rest       []string
		deprecated bool
	}{
		{nil, "tui", nil, false},
		{[]string{"--simple"}, "simple", nil, false},
		{[]string{"agent"}, "chat", []string{}, false},
		{[]string{"agent", "api"}, "chat", []string{"api"}, false},
		{[]string{"agent", "t-1/s-1"}, "chat", []string{"t-1/s-1"}, false},
		{[]string{"agent", "spawn", "--name", "a", "do it"}, "agentcmd", []string{"spawn", "--name", "a", "do it"}, true},
		{[]string{"agent", "ls", "--json"}, "agentcmd", []string{"ls", "--json"}, true},
		{[]string{"agent", "send", "x", "hi"}, "agentcmd", []string{"send", "x", "hi"}, true},
		{[]string{"agent", "spawn", "--help"}, "agentcmd", []string{"spawn", "--help"}, true}, // its own help
	}
	for _, c := range cases {
		*got, *gotArgs = "", nil
		_, stderr, code := runMain(t, c.args...)
		if code != 0 || *got != c.want || (c.rest != nil && !reflect.DeepEqual(*gotArgs, c.rest)) {
			t.Errorf("rux %q → %s %q (exit %d), want %s %q", c.args, *got, *gotArgs, code, c.want, c.rest)
		}
		if dep := strings.Contains(stderr, "deprecated"); dep != c.deprecated {
			t.Errorf("rux %q: deprecation notice %v, want %v (stderr %q)", c.args, dep, c.deprecated, stderr)
		}
	}
}

// TestTUISwitch: RUX_TUI=next makes bare rux open tui-next; rux --classic always opens the
// classic TUI.
func TestTUISwitch(t *testing.T) {
	got, _ := stubEntryPoints(t)
	sNext := nextTUIFn
	t.Cleanup(func() { nextTUIFn = sNext })
	nextTUIFn = func(a []string) { *got = "next" }
	t.Setenv("RUX_TUI", "next")
	for args, want := range map[string]string{"": "next", "--classic": "tui", "--next": "next"} {
		*got = ""
		var a []string
		if args != "" {
			a = []string{args}
		}
		if _, _, code := runMain(t, a...); code != 0 || *got != want {
			t.Errorf("RUX_TUI=next rux %q → %q, want %q", args, *got, want)
		}
	}
}

// TestHarnessRoutesGone: rux PROMPT and rux --model were the harness; now they're unknown commands.
func TestHarnessRoutesGone(t *testing.T) {
	got, _ := stubEntryPoints(t)
	for _, args := range [][]string{{"fix", "the", "bug"}, {"--model", "codex", "go"}, {"fix"}} {
		*got = ""
		stdout, stderr, code := runMain(t, args...)
		if code != 2 || *got != "" || stdout != "" || !strings.Contains(stderr, "unknown command") || !strings.Contains(stderr, "Talk to agents:") {
			t.Errorf("rux %q → %q exit %d, stdout %q, stderr %.80q", args, *got, code, stdout, stderr)
		}
	}
}

// TestHelpRouting: rux help X, rux X --help, rux X -h and rux X help all print X's help.
func TestHelpRouting(t *testing.T) {
	stubEntryPoints(t)
	for _, c := range rootCmd.subs {
		if c.hidden || c.name == "help" {
			continue
		}
		forms := [][]string{{"help", c.name}, {c.name, "--help"}, {c.name, "-h"}, {c.name, "help"}}
		for _, args := range forms {
			stdout, stderr, code := runMain(t, args...)
			if code != 0 || !strings.HasPrefix(stdout, c.path()+" · "+c.summary) || stderr != "" {
				t.Errorf("rux %q: exit %d, stdout %.60q, stderr %.60q", args, code, stdout, stderr)
			}
		}
		for _, s := range c.subs {
			if s.hidden {
				continue
			}
			for _, args := range [][]string{{c.name, s.name, "--help"}, {c.name, s.name, "-h"}, {"help", c.name, s.name}, {c.name, "help", s.name}} {
				stdout, _, code := runMain(t, args...)
				if code != 0 || !strings.HasPrefix(stdout, s.path()+" · ") {
					t.Errorf("rux %q: exit %d, stdout %.60q", args, code, stdout)
				}
			}
		}
	}
	// Flags show in a subcommand's help.
	for args, want := range map[string][]string{
		"thread start --help": {"-prompt-file", "-project", "-title", "-runtime", "-branch", "-model"},
		"thread ls -h":        {"-all", "-json", "-project"},
		"authority start -h":  {"-foreground", "-listen", "-sleep-after"},
		"theme --help":        {"accent"}, // the tokens
		"project zone --help": {"--clear", "container:docker"},
		"help thread":         {"ls", "open", "start", "archive"},
	} {
		stdout, _, _ := runMain(t, strings.Fields(args)...)
		for _, w := range want {
			if !strings.Contains(stdout, w) {
				t.Errorf("rux %s: no %q in\n%s", args, w, stdout)
			}
		}
	}
}

func TestUnknownSubcommand(t *testing.T) {
	stubEntryPoints(t)
	for _, args := range [][]string{{"thread", "bogus"}, {"project", "bogus"}, {"authority", "bogus"}, {"theme", "bogus"}, {"help", "bogus"}, {"help", "thread", "bogus"}} {
		stdout, stderr, code := runMain(t, args...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, `there's no command "bogus"`) {
			t.Errorf("rux %q: exit %d, stdout %.60q, stderr %.80q", args, code, stdout, stderr)
		}
	}
	// The parent's help follows the error.
	if _, stderr, _ := runMain(t, "thread", "bogus"); !strings.Contains(stderr, "rux thread · ") {
		t.Errorf("rux thread bogus: no thread help in %q", stderr)
	}
}

func TestRootHelp(t *testing.T) {
	for _, args := range [][]string{{"help"}, {"--help"}, {"-h"}} {
		stdout, _, code := runMain(t, args...)
		if code != 0 {
			t.Errorf("rux %q: exit %d", args, code)
		}
		for _, g := range helpGroups {
			if !strings.Contains(stdout, "\n"+g+":\n") {
				t.Errorf("rux %q: no group %q", args, g)
			}
		}
		for _, w := range []string{"rux --simple", "rux agent [PROJECT|THREAD|THREAD/SUB]", "rux claude", "rux codex", "rux thread ls|open|start|archive"} {
			if !strings.Contains(stdout, w) {
				t.Errorf("rux %q: no %q", args, w)
			}
		}
		for _, hidden := range []string{"rux runner", "rux lead", "rux skill", "rux view", "rux statusline", "rux git-credential", "spawn"} {
			if strings.Contains(stdout, hidden) {
				t.Errorf("rux %q lists hidden %q", args, hidden)
			}
		}
	}
	stdout, _, _ := runMain(t, "help", "--all")
	for _, w := range []string{"rux lead", "rux runner", "rux agent spawn", "deprecated: use rux thread start"} {
		if !strings.Contains(stdout, w) {
			t.Errorf("rux help --all: no %q", w)
		}
	}
}

// TestRegistry: every visible command has a summary and one of the groups.
func TestRegistry(t *testing.T) {
	var walk func(c *command)
	walk = func(c *command) {
		for _, s := range c.subs {
			if s.summary == "" {
				t.Errorf("%s has no summary", s.path())
			}
			if c == rootCmd && !s.hidden && !slices.Contains(helpGroups, s.group) {
				t.Errorf("%s is in group %q", s.path(), s.group)
			}
			if s.parent != c {
				t.Errorf("%s isn't linked to its parent", s.path())
			}
			// A command runs its own run, or its parent's with its name first (cli.go's dispatch, one
			// level only); with neither it can only print its help, as rux authority push contact once did.
			if len(s.subs) == 0 && s.run == nil && s.runCode == nil && (c == rootCmd || c.run == nil) {
				t.Errorf("%s has no run, and neither has %s", s.path(), c.path())
			}
			walk(s)
		}
	}
	walk(rootCmd)
}

// TestHelpPassThrough: rux action NAME --help is the action's own help, and a deprecated
// command still runs, after a notice.
func TestHelpPassThrough(t *testing.T) {
	var got []string
	for _, name := range []string{"action", "lead"} {
		c := lookupCommand(name)
		save := c.run
		t.Cleanup(func() { c.run = save })
		c.run = func(a []string) { got = a }
	}
	got = nil
	if stdout, _, _ := runMain(t, "action", "build", "--help"); stdout != "" || !reflect.DeepEqual(got, []string{"build", "--help"}) {
		t.Errorf("rux action build --help → %q, stdout %q", got, stdout)
	}
	got = nil
	if stdout, _, _ := runMain(t, "action", "--help"); got != nil || !strings.HasPrefix(stdout, "rux action · ") {
		t.Errorf("rux action --help → %q, stdout %.40q", got, stdout)
	}
	got = nil
	if _, stderr, _ := runMain(t, "lead", "hi"); !reflect.DeepEqual(got, []string{"hi"}) || !strings.Contains(stderr, "use `rux claude`") {
		t.Errorf("rux lead hi → %q, stderr %q", got, stderr)
	}
	got = nil
	if _, _, code := runMain(t, "tool"); code != 0 || got == nil {
		t.Errorf("rux tool (alias of action) didn't run it: %q", got)
	}
}
