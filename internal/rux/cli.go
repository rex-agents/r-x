package rux

import (
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// The rux command line is a tree of commands. Main dispatches through it: the registry
// answers help (rux help X, rux X --help, rux X -h, rux X help, rux X Y --help) and unknown
// subcommands itself, so each command's run only sees real work.

// command is a rux command or subcommand.
type command struct {
	name     string
	aliases  []string
	group    string // top-level commands: the heading rux help lists it under
	synopsis string // its line in the parent's list (default: rux NAME and the subcommands)
	summary  string // one line
	usage    string // usage lines, one per form
	long     string // what follows the usage in its help
	subs     []*command

	hidden      bool   // left out of rux help (rux help --all shows it)
	replacement string // deprecated: what to use instead; it still runs, after a notice on stderr

	// args: it takes positional arguments besides its subcommands (rux agent THREAD), so an
	// unknown first argument is passed on rather than refused.
	args bool
	// help is how much of the command line is checked for -h/--help: helpAll (default)
	// everything before "--", helpFirst only the first argument (rux action NAME --help is
	// the action's own help), helpNone nothing (internal commands with their own flags).
	help helpMode
	// flags defines its flags on fs, for its help (and for run to parse, when it uses them).
	flags func(fs *flag.FlagSet)
	// run does the work. A subcommand without one runs its parent's run with the
	// subcommand's name first, as the command line had it.
	run func(args []string)
	// runCode is run for a command that returns its exit code instead of exiting.
	runCode func(args []string) int

	parent *command
}

type helpMode int

const (
	helpAll helpMode = iota
	helpFirst
	helpNone
)

// Groups in rux help, in order.
const (
	groupTalk    = "Talk to agents"
	groupThreads = "Threads & projects"
	groupPack    = "Authority & pack"
	groupTools   = "Tools for agents in a thread"
	groupOther   = "Other"
)

var helpGroups = []string{groupTalk, groupThreads, groupPack, groupTools, groupOther}

// rootCmd is bare rux, with every command below it. It's built in init (not as the
// variable's initializer) because the run funcs refer back to it for their help.
var rootCmd *command

func (c *command) path() string {
	if c.parent == nil {
		return "rux"
	}
	if c.parent.parent == nil {
		return "rux " + c.name
	}
	return c.parent.path() + " " + c.name
}

func (c *command) matches(name string) bool {
	return c.name == name || slices.Contains(c.aliases, name)
}

// sub is c's subcommand called name (or an alias of it), or nil.
func (c *command) sub(name string) *command {
	for _, s := range c.subs {
		if s.matches(name) {
			return s
		}
	}
	return nil
}

// lookupCommand finds a command by its path below rux, such as ("thread", "start").
func lookupCommand(path ...string) *command {
	c := rootCmd
	for _, p := range path {
		if c = c.sub(p); c == nil {
			return nil
		}
	}
	return c
}

func isHelpFlag(a string) bool { return a == "-h" || a == "--help" || a == "-help" }

// dispatch runs c with the arguments after its name and returns the exit code.
func (c *command) dispatch(args []string) int {
	if c.replacement != "" {
		fmt.Fprintf(os.Stderr, "rux: `%s` is deprecated and goes away in the next release; use `%s`.\n", c.path(), c.replacement)
	}
	if len(args) > 0 {
		if s := c.sub(args[0]); s != nil {
			return s.dispatch(args[1:])
		}
	}
	if c.help != helpNone && len(args) > 0 {
		if args[0] == "help" {
			return c.helpPath(args[1:])
		}
		for _, a := range args {
			if a == "--" {
				break
			}
			if isHelpFlag(a) {
				c.writeHelp(os.Stdout)
				return 0
			}
			if c.help == helpFirst {
				break
			}
		}
	}
	if len(c.subs) > 0 && !c.args && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		fmt.Fprintf(os.Stderr, "%s: there's no command %q.\n\n", c.path(), args[0])
		c.writeHelp(os.Stderr)
		return 2
	}
	switch {
	case c.runCode != nil:
		return c.runCode(args)
	case c.run != nil:
		c.run(args)
	case c.parent != nil && c.parent.run != nil:
		c.parent.run(append([]string{c.name}, args...))
	default:
		c.writeHelp(os.Stderr)
		return 2
	}
	return 0
}

// helpPath prints the help of the command at path below c: rux help thread start, rux
// thread help start. An unknown command prints c's help to stderr and returns 2.
func (c *command) helpPath(path []string) int {
	all := false
	path = slices.DeleteFunc(slices.Clone(path), func(a string) bool {
		if a == "--all" || a == "-a" {
			all = true
			return true
		}
		return isHelpFlag(a)
	})
	t := c
	for _, p := range path {
		s := t.sub(p)
		if s == nil {
			fmt.Fprintf(os.Stderr, "%s: there's no command %q.\n\n", t.path(), p)
			t.writeHelp(os.Stderr)
			return 2
		}
		t = s
	}
	if t == rootCmd {
		writeRootHelp(os.Stdout, all)
	} else {
		t.writeHelp(os.Stdout)
	}
	return 0
}

// listLine is c's line in a list of commands: its synopsis and summary.
func (c *command) listLine() string {
	if c.synopsis != "" {
		return c.synopsis
	}
	var names []string
	for _, s := range c.subs {
		if !s.hidden {
			names = append(names, s.name)
		}
	}
	if len(names) == 0 {
		return c.path()
	}
	return c.path() + " " + strings.Join(names, "|")
}

// writeHelp prints c's help: summary, usage, details, subcommands and flags.
func (c *command) writeHelp(w io.Writer) {
	if c == rootCmd {
		writeRootHelp(w, false)
		return
	}
	b, d := styles(w)
	fmt.Fprintf(w, "%s %s\n", b(c.path()), d("· "+c.summary))
	if c.replacement != "" {
		fmt.Fprintf(w, "\nDeprecated, and gone in the next release: use %s.\n", c.replacement)
	}
	usage := c.usage
	if usage == "" && len(c.subs) > 0 {
		usage = c.path() + " COMMAND [ARGS]"
	}
	if usage != "" {
		fmt.Fprintf(w, "\n%s\n", b("Usage:"))
		for _, l := range strings.Split(strings.TrimRight(usage, "\n"), "\n") {
			fmt.Fprintf(w, "  %s\n", l)
		}
	}
	if len(c.aliases) > 0 {
		fmt.Fprintf(w, "\n%s %s\n", b("Aliases:"), strings.Join(c.aliases, ", "))
	}
	if c.long != "" {
		fmt.Fprintf(w, "\n%s\n", strings.TrimRight(c.long, "\n"))
	}
	var subs []*command
	for _, s := range c.subs {
		if !s.hidden {
			subs = append(subs, s)
		}
	}
	if len(subs) > 0 {
		fmt.Fprintf(w, "\n%s\n", b("Commands:"))
		width := 0
		for _, s := range subs {
			width = max(width, len(s.name))
		}
		for _, s := range subs {
			fmt.Fprintf(w, "  %-*s  %s\n", width, s.name, d(s.summary))
		}
		fmt.Fprintf(w, "\n%s\n", d("Run "+c.path()+" COMMAND --help for a command's flags."))
	}
	if c.flags != nil {
		fs := flag.NewFlagSet(c.path(), flag.ContinueOnError)
		c.flags(fs)
		fmt.Fprintf(w, "\n%s\n", b("Flags:"))
		fs.SetOutput(w)
		fs.PrintDefaults()
	}
}

// writeRootHelp is rux help: the visible commands by group, or every command with all.
func writeRootHelp(w io.Writer, all bool) {
	b, d := styles(w)
	type line struct{ use, what string }
	groups := map[string][]line{}
	order := slices.Clone(helpGroups)
	add := func(g string, l line) {
		if _, ok := groups[g]; !ok && !slices.Contains(order, g) {
			order = append(order, g)
		}
		groups[g] = append(groups[g], l)
	}
	add(groupTalk, line{"rux", rootCmd.summary})
	for _, c := range rootCmd.subs {
		if !c.hidden {
			add(c.group, line{c.listLine(), c.summary})
		} else if all {
			what := c.summary
			if c.replacement != "" {
				what = "deprecated: use " + c.replacement
			}
			add("Hidden: internal and deprecated", line{c.listLine(), what})
		}
		if all {
			for _, s := range c.subs {
				if s.hidden && !c.hidden && s.replacement != "" {
					add("Hidden: internal and deprecated", line{s.path(), "deprecated: use " + s.replacement})
				}
			}
		}
	}
	width := 0
	for _, ls := range groups {
		for _, l := range ls {
			width = max(width, len(l.use))
		}
	}
	width = min(width, 38)
	fmt.Fprintf(w, "%s %s\n", b("rux"), d(Version+" · agents in sandboxed guests, on your authority and its pack"))
	for _, g := range order {
		if len(groups[g]) == 0 {
			continue
		}
		fmt.Fprintf(w, "\n%s\n", b(g+":"))
		for _, l := range groups[g] {
			if len(l.use) > width {
				fmt.Fprintf(w, "  %s\n  %-*s  %s\n", l.use, width, "", d(l.what))
			} else {
				fmt.Fprintf(w, "  %-*s  %s\n", width, l.use, d(l.what))
			}
		}
	}
	more := ""
	if !all {
		more = "; " + b("rux help --all") + " lists hidden and deprecated commands too"
	}
	fmt.Fprintf(w, "\nRun %s or %s for a command's usage and flags%s.\n", b("rux help COMMAND"), b("rux COMMAND --help"), more)
	fmt.Fprintf(w, "Credentials come from rix: %s\n", b("rix secret set ANTHROPIC_API_KEY")+d(", rix auth claude, rix auth github"))
}

// styles are bold and dim for a terminal, nothing otherwise or with NO_COLOR.
func styles(w io.Writer) (bold, dim func(string) string) {
	if os.Getenv("NO_COLOR") != "" || !isTTY(w) {
		id := func(s string) string { return s }
		return id, id
	}
	return func(s string) string { return "\x1b[1m" + s + "\x1b[0m" }, func(s string) string { return "\x1b[2m" + s + "\x1b[0m" }
}

// helpExit prints the help of the command at path to stderr and exits 2: for a command's
// run to call when its arguments don't make sense.
func helpExit(path ...string) {
	if c := lookupCommand(path...); c != nil {
		c.writeHelp(os.Stderr)
	}
	os.Exit(2)
}

// usageLine is the first usage line of the command at path, for one-line errors.
func usageLine(path ...string) string {
	c := lookupCommand(path...)
	if c == nil {
		return "usage: rux " + strings.Join(path, " ")
	}
	first, _, _ := strings.Cut(c.usage, "\n")
	return "usage: " + first + " (" + c.path() + " --help for more)"
}

// newFlagSet is a flag set for c's flags whose usage is c's help. Parse errors exit 2.
func (c *command) newFlagSet() *flag.FlagSet {
	fs := flag.NewFlagSet(c.path(), flag.ExitOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr)
		c.writeHelp(os.Stderr)
	}
	return fs
}

// parseInterspersed parses fs from args, allowing flags after positional arguments
// (rux thread archive A B --json), and returns the positional ones. "--" ends the flags.
func parseInterspersed(fs *flag.FlagSet, args []string) []string {
	var pos []string
	for {
		fs.Parse(args)
		args = fs.Args()
		if len(args) == 0 {
			return pos
		}
		if args[0] == "--" {
			return append(pos, args[1:]...)
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func deprecatedAgentSub(name, replacement string) *command {
	return &command{name: name, hidden: true, replacement: replacement, summary: "a Rex-pane sub-agent command", help: helpNone,
		run: func(args []string) { agentCmdFn(append([]string{name}, args...)) }}
}

func init() {
	themeTokens := ""
	for _, t := range authapi.ThemeTokens {
		themeTokens += fmt.Sprintf("  %-8s %s\n", t.Name, t.Description)
	}
	internal := func(name, summary string, run func([]string)) *command {
		return &command{name: name, summary: summary, hidden: true, help: helpNone, group: groupOther, run: run}
	}

	rootCmd = &command{
		summary: "the terminal UI: the lead's home and your workspaces (starts the local authority)",
		usage:   "rux",
		long:    "Opens on the void, the lead's home; your workspaces are a switch away (rux ws NAME opens one on its own). The same workspaces as the web app, drawn in the terminal. docs/rux/tui-next.md.",
		subs: []*command{
			// Talk to agents
			{name: "ws", group: groupTalk, synopsis: "rux ws [NAME | new NAME [DESCRIPTION]]",
				summary: "named workspaces as terminal apps: list them, open one on its own, make one",
				usage:   "rux ws\nrux ws NAME [/ROUTE] [--paint]\nrux ws new NAME [DESCRIPTION]",
				long:    "rux ws lists the workspaces. rux ws NAME opens that workspace full-screen on its own, as an app: no workspace switcher, and the design chat (ctrl+e) changes only it. /ROUTE opens one of its routes (rux ws Messages /t/97/files). rux ws new NAME makes a workspace called NAME: with a DESCRIPTION the composer designs it (rux ws waits and prints its answer); without, a starter to design with ctrl+e. The same as rux tui -w NAME, --list and --new. docs/rux/tui-next.md.",
				run:     func(a []string) { runWS(a) }, args: true},
			{name: "tui", hidden: true, group: groupOther, synopsis: "rux tui",
				summary: "the terminal UI, as bare rux (Rex actions need a command), with its options",
				usage:   "rux tui [WORKSPACE | -w WORKSPACE] [--file PATH] [--paint]\nrux tui --list\nrux tui --new NAME [DESCRIPTION]",
				long:    "Renders the same workspaces as the web app with terminal components. WORKSPACE opens only that workspace, as an app of its own; --file runs a workspace document from a file (reloaded when it changes); --list lists the workspaces. ctrl+e opens the design chat: ask the composer to change the workspace; ctrl+z / ctrl+y undo and redo. docs/rux/tui-next.md.",
				run:     func(a []string) { tuiFn(a) }, args: true},
			{name: "tui-next", hidden: true, replacement: "rux tui", group: groupOther, help: helpNone,
				summary: "the terminal UI's old name", run: func(a []string) { tuiFn(a) }, args: true},
			{name: "agent", group: groupTalk, synopsis: "rux agent [PROJECT|THREAD|THREAD/SUB]", args: true,
				summary: "chat with the lead, a project's manager, or a thread or sub-agent",
				usage:   "rux agent [PROJECT|THREAD|THREAD/SUB] [--native [--force]] [--pane]\nrux agent --list [--json]",
				long: `With no argument: the lead outside a project directory, or this directory's project manager
inside one. PROJECT is a project's id or name: chat with its manager. THREAD is a thread's id
(or a unique prefix of it, or its title), and THREAD/SUB one of its sub-agents.

--native opens the agent's own harness (Claude Code or Codex) on its session instead, in its
guest (rox shell) or on its host: rux hands the session off, holds the thread's messages, and
takes it back when you exit. --pane opens either in a new Rex pane. See docs/rux/rex.md.`,
				flags: func(fs *flag.FlagSet) { agentFlags(fs) },
				run:   func(args []string) { agentChatFn(args) },
				subs: []*command{
					deprecatedAgentSub("spawn", "rux thread start"),
					deprecatedAgentSub("ls", "rux thread ls"),
					deprecatedAgentSub("list", "rux thread ls"),
					deprecatedAgentSub("read", "rux thread open"),
					deprecatedAgentSub("send", "rux agent THREAD"),
					deprecatedAgentSub("wait", "rux thread ls"),
					deprecatedAgentSub("focus", "rux thread open"),
					deprecatedAgentSub("stop", "rux thread archive"),
					deprecatedAgentSub("pane", "rux agent"),
					deprecatedAgentSub("type", "rux agent THREAD"),
				}},
			{name: "claude", group: groupTalk, synopsis: "rux claude [PROMPT]", args: true,
				summary: "Claude Code on this machine as the authority's lead, or this directory's project manager",
				usage:   "rux claude [--model MODEL] [--project ID | --lead] [PROMPT]",
				long:    "In a project directory, Claude Code is the project's manager; elsewhere it's the lead.\n\nFlags:\n  --model MODEL   the model\n  --project ID    be this project's manager (id or name; default: this directory's project)\n  --lead          be the lead, even in a project's checkout",
				run:     func(args []string) { runLocalAgent("claude", args) }},
			{name: "codex", group: groupTalk, synopsis: "rux codex [PROMPT]", args: true,
				summary: "Codex on this machine as the authority's lead, or this directory's project manager",
				usage:   "rux codex [--model MODEL] [--project ID | --lead] [PROMPT]",
				long:    "In a project directory, Codex is the project's manager; elsewhere it's the lead.\n\nFlags:\n  --model MODEL   the model\n  --project ID    be this project's manager (id or name; default: this directory's project)\n  --lead          be the lead, even in a project's checkout",
				run:     func(args []string) { runLocalAgent("codex", args) }},

			// Threads & projects
			threadCommand(),
			{name: "project", aliases: []string{"projects"}, group: groupThreads,
				summary: "the authority's projects, and the guest types their threads may run on",
				long:    projectLong,
				run:     runProject,
				subs: []*command{
					{name: "ls", aliases: []string{"list"}, summary: "the authority's projects and their zones",
						usage: "rux project ls"},
					{name: "zone", args: true, summary: "show or set the guest types a project's threads may run on",
						usage: `rux project zone [PROJECT]              the guest types PROJECT's threads may run on
rux project zone [PROJECT] TYPE...      zone PROJECT to these types (replacing its zone)
rux project zone [PROJECT] --clear      unzone it: threads run on any type again
rux project zone [PROJECT] --json       the project as JSON (GET /api/projects/ID)`,
						long: projectLong},
					{name: "accounts", args: true, summary: "show or choose the named model accounts a project's new threads use",
						usage: `rux project accounts [PROJECT]                       the accounts PROJECT's new threads use
rux project accounts [PROJECT] PROVIDER=ACCOUNT...    choose them, such as anthropic=work (=default: back to the default)
rux project accounts [PROJECT] --clear                every provider uses its default account again
rux project accounts [PROJECT] --json                 the project as JSON`,
						long: "Named accounts come from rix (rix auth claude --account NAME, rix secret set KEY --account NAME;\nrix account ls lists them). A thread pins its project's accounts when it starts: changing them\naffects new threads only. Sub-agents use their parent's."},
					{name: "workspace", args: true, summary: "where a project's task agents work by default",
						usage: `rux project workspace [PROJECT]                                  the setting
rux project workspace [PROJECT] auto|worktree|shared|own-guest   set it
rux project workspace [PROJECT] --json                           as JSON`,
						long: "A task's agents work where start_thread's workspace says; this is the default when it doesn't.\nauto (the default): a git worktree and branch of the task's checkout, in the task's guest, when\nthe task has one to share, else a guest of its own. worktree, shared (the task's checkout itself)\nand own-guest make that the default. Memory is advisory: rux warns when agents may not fit, and\ninstalls a missing agent CLI into the task's guest rather than starting another guest."},
					{name: "budget", args: true, summary: "show or set the default spend limit of a project's tasks",
						usage: `rux project budget [PROJECT]                     the default task limit
rux project budget [PROJECT] --usd N [--tokens N] set it (0 removes one), such as --usd 10 or --tokens 5M
rux project budget [PROJECT] --json               as JSON`,
						long: "A task (a thread and the agents it starts) may spend this much, in dollars estimated at list\nprices and/or tokens, unless it has its own limit (rux thread budget THREAD --task). At 80% you're\ntold; at 100% the model proxy refuses the task's model calls until you raise it."},
					{name: "skills", args: true, summary: "show or choose the skills a project's guests get",
						usage: `rux project skills [PROJECT]                  the skills PROJECT's guests get, and its guests' sync status
rux project skills [PROJECT] --choose         choose for this project (starting from what goes in now)
rux project skills [PROJECT] on|off NAME...   switch skills on or off (choosing for this project)
rux project skills [PROJECT] --all            every skill, as rix always synced
rux project skills [PROJECT] --default        follow the authority's default (rux authority skills)
rux project skills [PROJECT] --json           as JSON (GET /api/skills?project=ID)`,
						long: skillsLong},
				}},

			// Authority & pack
			{name: "authority", group: groupPack, synopsis: "rux authority start|stop|status|logs|tree|caps|push",
				summary: "the daemon on this machine: web app, threads in rox guests, model proxy",
				long: `With no command: status. rux serve is a hidden alias of rux authority start --foreground.
` + authorityFiles,
				run: runAuthority,
				subs: []*command{
					{name: "start", summary: "start the authority (in the background, unless --foreground)",
						usage: "rux authority start [--foreground] [FLAGS]",
						flags: func(fs *flag.FlagSet) {
							fs.Bool("foreground", false, "run in this terminal instead of in the background")
							defineServeFlags(fs, &server{})
						}},
					{name: "stop", summary: "stop it", usage: "rux authority stop"},
					{name: "status", summary: "whether it's running, where, and its name (the host's)", usage: "rux authority status"},
					{name: "logs", summary: "its log", usage: "rux authority logs [-f|--follow]"},
					{name: "tree", args: true, summary: "how the WORK tree is drawn (web app and TUI): every branch open, or only the selected one",
						usage: "rux authority tree                the current setting\nrux authority tree all|focused    set it; open screens redraw now",
						long:  "Stored on the authority (GET/PUT /api/prefs, ~/.rux/prefs.json). It was the classic TUI's and the old web app's; no screen reads it now."},
					{name: "view", args: true, summary: "what the list shows (web app and TUI): today and earlier days, or everything for all time",
						usage: "rux authority view                the current setting\nrux authority view daily|all      set it; open screens redraw now",
						long:  "Stored on the authority (GET/PUT /api/prefs, ~/.rux/prefs.json). It was the classic TUI's and the old web app's; no screen reads it now."},
					{name: "skills", args: true, summary: "the default list of skills that projects without their own choice give their guests",
						usage: "rux authority skills                     the default, and every skill there is\nrux authority skills --all|--choose      all on, or only the chosen\nrux authority skills on|off NAME...      switch skills on or off in the list (choosing)\nrux authority skills --json              as JSON (GET /api/skills)",
						long:  skillsLong},
					{name: "caps", aliases: []string{"capabilities"}, summary: "the guest types this machine can run, and why not the rest",
						usage: "rux authority caps [--refresh] [--json]",
						long:  "--refresh checks again (POST /api/capabilities); --json prints the result as JSON."},
					{name: "push", aliases: []string{"notifications"}, summary: "the devices that get Web Push notifications: list, test, revoke",
						long: "A device turns notifications on in the rux app: ask your lead to turn on notifications there, and it shows the setup (this device, every device, a test). See docs/rux/notifications.md.",
						run:  authorityPush,
						subs: []*command{
							{name: "devices", aliases: []string{"ls", "list"}, summary: "the registered devices, their choices and last delivery", usage: "rux authority push devices [--json]"},
							{name: "test", args: true, summary: "send a test notification to one device, or every one", usage: "rux authority push test [DEVICE]"},
							{name: "revoke", args: true, summary: "stop notifying a device and forget it", usage: "rux authority push revoke DEVICE"},
							{name: "contact", args: true, summary: "the contact push services see (Apple wants a mailto:)",
								usage: "rux authority push contact                     the current one\nrux authority push contact mailto:you@example.com   set it (or an https: URL)\nrux authority push contact --reset             back to the default",
								long:  "Stored in ~/.rux/authority.json as push_contact, and used for every push from then on."},
						}},
				}},
			{name: "mcp", group: groupPack, synopsis: "rux mcp token create|ls|revoke, rux mcp skill",
				summary: "the MCP server for agents elsewhere (Claude in the cloud, claude.ai, Codex): tokens, and the skill that teaches them",
				long:    "rux puts the rux MCP server (the lead's and managers' tools, screens included) on the internet with Tailscale Funnel once the first token exists. Tokens are minted only on this machine, scoped to the lead or one project, expire, and are audited (~/.rux/mcp-audit.jsonl). docs/rux/remote-mcp.md.",
				run:     runMCPCmd,
				subs: []*command{
					{name: "token", summary: "mint, list and revoke tokens for remote MCP clients",
						run: func(a []string) { runMCPCmd(append([]string{"token"}, a...)) },
						subs: []*command{
							{name: "create", args: true, summary: "mint a token (shown once) and print the URLs and client setup",
								usage: "rux mcp token create NAME [--project P] [--ttl 30d] [--json]",
								long:  "Without --project the token is the lead's: every project. --ttl is how long it lasts (default 30d, at most 90d). It prints the URL (with Authorization: Bearer TOKEN), the secret URL (/mcp/TOKEN, for clients that can't send headers, such as claude.ai's connectors) and how to add it to Claude Code, Codex and claude.ai."},
							{name: "ls", summary: "the tokens: scope, expiry, last use", usage: "rux mcp token ls [--json]"},
							{name: "revoke", args: true, summary: "refuse a token from now on", usage: "rux mcp token revoke NAME"},
						}},
					{name: "skill", summary: "the skill that teaches Claude Code, Codex and other agents to use it",
						usage: "rux mcp skill               print it (SKILL.md)\nrux mcp skill --install     install it for Claude Code and Codex (~/.claude/skills, ~/.codex/skills)\nrux mcp skill --claude | --codex   install it for one"},
				}},
			{name: "quorum", group: groupPack, synopsis: "rux quorum create|invite|join|leave|status|promote|policy",
				summary: "join authorities into a pack (see docs/rux/quorum.md)",
				usage:   "rux quorum [--url URL] COMMAND",
				long: `--url URL  this authority's quorum URL (default: its tailnet address, port 7710)
With the authority running these go through its admin socket (~/.rux/quorum.sock); create,
join and status also work without it.`,
				run: runQuorum,
				subs: []*command{
					{name: "create", summary: "make this authority the leader and vault host of a new pack", usage: "rux quorum create"},
					{name: "invite", summary: "print a one-time join code (10 minutes)", usage: "rux quorum invite"},
					{name: "join", args: true, summary: "join the pack whose leader is HOST (name or URL, port 7710)", usage: "rux quorum join HOST CODE"},
					{name: "leave", summary: "leave the pack", usage: "rux quorum leave [--force]",
						long: "--force forgets the pack here only, when the authority isn't running to tell it."},
					{name: "status", summary: "members, leader, term, vault host, degraded states", usage: "rux quorum status"},
					{name: "promote", args: true, summary: "make HOST the leader (run on the leader, or on HOST when there is none)", usage: "rux quorum promote HOST"},
					{name: "vault-host", args: true, summary: "move the vault host (run on the vault host, or on the leader when it is gone)", usage: "rux quorum vault-host HOST"},
					{name: "policy", args: true, summary: "show or change the vault policy",
						usage: "rux quorum policy [show]\nrux quorum policy allow MEMBER SECRET...   let MEMBER read SECRET... (run on the vault host)\nrux quorum policy deny MEMBER SECRET..."},
				}},
			{name: "theme", group: groupPack, synopsis: "rux theme [presets|use PRESET|set TOKEN=#hex...|reset]",
				summary: "show or change how every rux screen looks (the web app and the terminal UI); works from a thread too",
				usage:   "rux theme [--json]                 the current theme, token by token (--json: GET /api/theme)",
				long: `The theme colors the web app and the terminal UIs, on every screen at once. It works on the
authority's host and from inside a thread, so an agent can change it. Tokens:
` + themeTokens,
				run: runTheme,
				subs: []*command{
					{name: "show", hidden: true, summary: "the current theme", usage: "rux theme show"},
					{name: "presets", summary: "the built-in themes", usage: "rux theme presets"},
					{name: "use", args: true, summary: "switch to a preset (overrides are dropped, except those given)",
						usage: "rux theme use PRESET [TOKEN=#hex...]"},
					{name: "set", args: true, summary: "override tokens on the current preset (TOKEN= drops one)",
						usage: "rux theme set TOKEN=#hex...", long: "Tokens:\n" + themeTokens},
					{name: "reset", summary: "back to the default theme", usage: "rux theme reset"},
				}},

			// Tools for agents in a thread
			{name: "share", group: groupTools, synopsis: "rux share FILE... [--caption TEXT]", args: true,
				summary: "show files in the thread (images and videos inline)",
				usage:   "rux share FILE... [--caption TEXT]",
				long:    "-c, --caption TEXT   a caption shown with each file",
				run:     runShare},
			{name: "screenshot", group: groupTools, synopsis: "rux screenshot URL [--mobile]", args: true,
				summary: "screenshot a page with headless Chromium and share it in the thread",
				usage:   "rux screenshot URL|FILE [--mobile] [--width W] [--height H] [--wait MS] [--out FILE] [--caption TEXT] [--no-share]",
				long: `--mobile          a phone-sized viewport
--width W         viewport width (default 1280)
--height H        viewport height (default 800); taller captures more of the page
--wait MS         wait this long after load (default 3000)
-o, --out FILE    also save the PNG here
-c, --caption T   a caption in the thread
--no-share        only save it (with --out), don't share it
The first run installs Chromium, which takes about a minute.`,
				run: runScreenshot},
			{name: "ui", group: groupTools, synopsis: "rux ui FILE|- [--ask]", args: true,
				summary: "show a rich UI (charts, tables, forms) in the thread",
				usage:   "rux ui FILE|- [--ask] [--title TEXT]\nrux ui --catalog     the spec format and every component\nrux ui --schema      the spec format as JSON Schema",
				long: `--ask          it's a question: the user's answer arrives as your next message, so end your turn
-t, --title T  a title for it`,
				run: runUI},
			{name: "workspace", group: groupTools, synopsis: "rux workspace [set FILE|- [--dry-run] | design PROMPT | history | undo | redo | restore N]", args: true,
				summary: "read or change the user's rux app workspace (the lead changes it)",
				usage:   "rux workspace                       the current setup (theme and workspaces) as JSON\nrux workspace --catalog             the blocks, theme dials, layout format and UX rules\nrux workspace set FILE|- [-m TEXT] [--dry-run]  change it: {theme?, workspaces?, summary?}; what you leave out stays (--dry-run only checks it)\nrux workspace design PROMPT [-w WORKSPACE] [--no-wait]  ask the app's composer to make the change, as the person would\nrux workspace history               every version (who, when, what)\nrux workspace undo|redo|restore N   move through the history",
				long:    `-m, --label T  what you changed, in a few words; the user sees it in the app's timeline and can undo it`,
				run:     runWorkspace},
			{name: "review", group: groupTools, synopsis: "rux review --port N | -- CMD", args: true, help: helpFirst,
				summary: "let people use your dev server and leave notes; the developer sends you the ones that matter",
				usage:   "rux review [--port N | --url URL] [--path /P] [--title T] [-- CMD...]\nrux review --sim [DEVICE] [--title T]\nrux review again [ID]\nrux review ls\nrux review stop [ID]",
				long:    reviewLong,
				run:     runReview},
			{name: "sim", group: groupTools, synopsis: "rux sim snapshot|tap|text|screenshot|…", args: true, help: helpFirst,
				summary: "drive iOS simulators in a macOS Xcode guest: read the screen as text, tap, type, screenshot",
				usage:   "rux sim [-d DEVICE] [-s] COMMAND [ARGS]",
				long:    simLong,
				run:     runSim},
			{name: "diff", group: groupTools, synopsis: "rux diff [GIT DIFF ARGS]", args: true,
				summary: "show a diff in the thread (default: uncommitted changes, new files included)",
				usage:   "rux diff [GIT DIFF ARGS] [--title TEXT]",
				long:    "-t, --title T  a title for it\nAny other arguments go to git diff, such as origin/main...HEAD.",
				run:     runDiff},
			{name: "action", aliases: []string{"tool"}, group: groupTools, synopsis: "rux action [NAME [--ARG VALUE]...]", args: true, help: helpFirst,
				summary: "run an action the user turned on for this project, on their Mac (with secrets from rix)",
				usage:   "rux action                               list the actions\nrux action NAME --help                   an action's arguments\nrux action NAME [ARG] [--ARG VALUE]... [--wait SECONDS]\nrux action status RUN",
				long:    "If a run needs approval or takes long, rux action returns early and the result arrives as a\n\"[rux]\" message.",
				run:     runTool},
			{name: "sandbox", group: groupTools, synopsis: "rux sandbox DIR -- CMD", args: true,
				summary: "run CMD with no network and writes only in DIR (macOS)",
				usage:   "rux sandbox DIR [--read PATH]... -- CMD [ARGS...]",
				long:    "--read PATH  also let CMD read PATH (repeatable); nothing else in your home folder is readable",
				run:     runSandbox},

			// Other
			{name: "rex", group: groupOther, synopsis: "rux rex install|uninstall|lua",
				summary: "rux as Rex actions: open any agent in a Rex pane, as rux shows it or in its own harness",
				long:    "The actions are in Rex's palette under Rux (Rux: Open an Agent…), and run with rex do. See docs/rux/rex.md.",
				run:     runRex,
				subs: []*command{
					{name: "install", summary: "write rux.lua beside Rex's init.lua, load it from there, and reload Rex",
						usage: "rux rex install [--no-reload]"},
					{name: "uninstall", summary: "remove rux.lua and its line in init.lua", usage: "rux rex uninstall"},
					{name: "lua", summary: "print rux.lua", usage: "rux rex lua"},
				}},
			{name: "update", group: groupOther, synopsis: "rux update [--check] [--yes] [--version vX.Y.Z]",
				summary: "update rux, rox, rix and rox-rex to the latest release (with Homebrew, or from the release archive)",
				usage:   "rux update [--check] [-y|--yes] [--version vX.Y.Z] [--restart] [--allow-unsigned]",
				long:    updateLong,
				flags: func(fs *flag.FlagSet) {
					fs.Bool("check", false, "only say whether a newer release is out (here and on the pack's other authorities)")
					fs.Bool("yes", false, "don't ask before updating")
					fs.String("version", "", "install this release (archive installs only)")
					fs.Bool("restart", false, "restart the local authority afterwards without asking")
					fs.Bool("allow-unsigned", false, "install a release whose checksums.txt has no valid signature (one from before releases were signed)")
				},
				run: runUpdateCmd},
			{name: "version", aliases: []string{"--version"}, group: groupOther, summary: "print the version", usage: "rux version",
				run: func([]string) { fmt.Println("rux", Version) }},
			{name: "help", group: groupOther, synopsis: "rux help [COMMAND...] [--all]", args: true,
				summary: "this help, or a command's", usage: "rux help [COMMAND [SUBCOMMAND]] [--all]",
				long: "--all also lists hidden and deprecated commands.", help: helpNone},

			// Deprecated: the Rex-pane lead and its tools.
			{name: "lead", hidden: true, replacement: "rux claude", args: true, help: helpNone, group: groupTalk,
				summary: "Claude Code as the lead", run: func(args []string) { runLocalAgent("claude", args) }},
			{name: "view", hidden: true, replacement: "rux agent", args: true, help: helpNone, group: groupTalk,
				summary: "the harness's agent viewer, replaced by rux agent", run: func(args []string) { agentChatFn(args) }},
			{name: "skill", hidden: true, replacement: "rux claude", args: true, help: helpNone, group: groupTalk,
				summary: "install the rux skill for Rex-pane orchestration", run: func(args []string) { runSkill(args) }},

			// Used by rux itself.
			internal("serve", "the authority in the foreground (rux authority start --foreground)", func(a []string) { runServe(a) }),
			internal("runner", "the process in each guest that runs a thread", func(a []string) { runRunner(a) }),
			internal("git-credential", "the Git credential helper guests use", func(a []string) { runGitCredential(a) }),
			internal("hook", "rox's hook in rix's place, relaying Git keys from the pack's vault host", func(a []string) { runGitHook(a) }),
			internal("codex-bridge", "Codex's bridge to a thread", func(a []string) { runCodexBridge(a) }),
			internal("headless", "an agent without a UI, in stream-json", func(a []string) { runHeadless(a) }),
			internal("__attach", "a thread's native harness on its handed-off session (rux agent --native)", func(a []string) { runAttach(a) }),
			internal("__ios-sim", "the ios-sim action's run, on the Mac (docs/rux/actions.md)", func(a []string) { runIOSSim(a) }),
			internal("statusline", "Claude Code's status line", func(a []string) { runStatusLine(a) }),
		},
	}
	// rux help is answered by the registry.
	rootCmd.sub("help").runCode = rootCmd.helpPath
	var link func(c *command)
	link = func(c *command) {
		for _, s := range c.subs {
			s.parent = c
			link(s)
		}
	}
	link(rootCmd)
}

const authorityFiles = `Files, in the data directory (default ~/.rux, or $RUX_HOME):
  authority.pid, authority.url, authority.sock (the HTTP API on a unix socket),
  authority.log (its output in the background), authority.json (its vault and other settings),
  skills.json (the default skills list; rux authority skills).
The authority is named after this machine: renaming the machine renames it.`

const projectLong = `PROJECT is a project id or name (rux project ls); the default is this checkout's, from its
origin remote. TYPE is one of: macos, linux (Tart VMs; macos covers macos:xcode), macos:xcode (a
macOS VM from the Xcode template, for the iOS Simulator), container (any engine), container:apple,
container:docker, container:podman, proxmox (an LXC container on a Proxmox VE node), proxmox-vm (a
Linux VM there), fly, railway, or host: no guest, the thread runs unsandboxed on the authority's
machine (placement.local). host is off unless a zone lists it, unzoned too.
Threads that don't name a runtime get one the zone allows and their authority can run (rux
authority caps). Threads already running keep their guests; those outside a new zone are
flagged, and listed here.`
