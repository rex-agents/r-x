// rux runs Claude Code agents in sandboxed Rox guests, driven from a mobile web app.
//
//	rux                - the authority TUI: the pack's hosts, projects, threads and sub-agents (starts the local authority)
//	rux agent [REF]    - chat with the lead, a project's manager, or a thread or sub-agent
//	rux claude / codex - Claude Code or Codex on this machine as the lead or a project's manager
//	rux thread         - list, open, start and archive the authority's threads
//	rux authority      - the daemon: web app, thread store, launches guests
//	rux runner         - runs inside a guest: owns the claude process and dials home
//	rux share / rux screenshot - used by agents in a guest to show the user files and pages
//
// The commands and their help are in cli.go; rux help lists them.
package rux

import (
	"fmt"
	"io"
	"os"
)

// Version is this build's release, such as v0.2.0, or "development".
var Version = "development"

// Main runs rux with args, the command line without the program name, and returns the exit
// code (commands that fail mostly exit themselves).
func Main(version string, args []string) int {
	Version = version
	os.Args = append([]string{"rux"}, args...)
	switch {
	case len(args) == 0:
		// RUX_TUI=next opens tui-next as bare rux (rux --classic still opens this TUI); the
		// default stays the classic TUI until tui-next has all of its screens.
		if os.Getenv("RUX_TUI") == "next" {
			nextTUIFn(nil)
		} else {
			tuiFn()
		}
		return 0
	case isHelpFlag(args[0]):
		return rootCmd.helpPath(args[1:])
	case rootCmd.sub(args[0]) == nil:
		// rux PROMPT and rux --model ... were the harness, which is gone: rux agent replaces it.
		fmt.Fprintf(os.Stderr, "rux: unknown command %q. To talk to an agent, use rux agent or rux claude.\n\n", args[0])
		writeRootHelp(os.Stderr, false)
		return 2
	}
	return rootCmd.dispatch(args)
}

// help lists the rux commands.
func help(w io.Writer) { writeRootHelp(w, false) }

func isTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// The entry points Main dispatches to, as variables so tests can observe the routing.
var (
	tuiFn       = runAuthorityTUI
	simpleTUIFn = runSimpleTUI
	nextTUIFn   = runNextTUI
	agentChatFn = runAgentChatCmd
	agentCmdFn  = runAgentCmd
)
