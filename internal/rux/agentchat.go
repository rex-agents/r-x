package rux

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"

	"github.com/rex-agents/r-x/internal/rux/authtui"
)

// `rux agent [REF]` is a conversation with an authority thread, in this terminal (see
// docs/rux/rux-agent.md). With no REF: this checkout's project manager, or the authority's
// lead outside a project. REF is a project (its manager), a thread, THREAD/SUB or a sub-agent
// (read-only), by id or name; "lead" is the lead. The authority starts first if it isn't
// running; a lead or manager that doesn't exist yet starts with the first message.

const agentChatUsage = `usage: rux agent [REF]

  rux agent                 this checkout's project manager, or the authority's lead outside a project
  rux agent lead            the authority's lead agent
  rux agent PROJECT         a project's manager (project id or name)
  rux agent THREAD          a thread (id or title)
  rux agent TASK/NAME       one of a task's agents (a thread of its own)
  rux agent THREAD/SUB      a sub-agent of a thread, read-only (or the sub-agent's id alone)

  rux agent REF --native    the agent's own harness (Claude Code, Codex) on its session, in its guest;
                            rux holds its messages until you exit (--force interrupts a turn)
  rux agent REF --pane      open it (or --native) in a new Rex pane beside this one
  rux agent --list [--json] the agents: the lead, managers, threads and sub-agents

The authority starts if it isn't running. A lead or manager that doesn't exist yet starts with
your first message. rux agent spawn|ls|read|send|wait|focus|stop are the Rex-pane commands.
`

// runAgentChatCmd is `rux agent [REF] [--native [--force]] [--pane] [--list]`.
func runAgentChatCmd(args []string) {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		fmt.Print(agentChatUsage)
		return
	}
	fs := flag.NewFlagSet("rux agent", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	o := agentFlags(fs)
	var pos []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			fmt.Fprintf(os.Stderr, "rux agent: %v.\n"+
				"Open the conversation, then type your message (the in-process harness, and its --model and prompt arguments, are gone).\n\n%s", err, agentChatUsage)
			os.Exit(2)
		}
		if rest = fs.Args(); len(rest) == 0 {
			break
		}
		pos, rest = append(pos, rest[0]), rest[1:]
	}
	if *o.authority != "" {
		os.Setenv("RUX_AUTHORITY_URL", *o.authority)
	}
	if *o.list {
		agentListing(o)
		return
	}
	if len(pos) > 1 {
		fmt.Fprintf(os.Stderr, "rux agent: takes one thread, project or sub-agent, or nothing; got %q.\n"+
			"Open the conversation, then type your message (the in-process harness, and its --model and prompt arguments, are gone).\n\n%s",
			strings.Join(pos, " "), agentChatUsage)
		os.Exit(2)
	}
	ref := ""
	if len(pos) == 1 {
		ref = pos[0]
	}
	switch {
	case *o.pane:
		if ref == "" {
			ref = "lead"
			if p, ok, _ := cwdProject(); ok && p.ID != scratchID {
				ref = p.ID
			}
		}
		if err := openInPane(ref, o); err != nil {
			fail("rux agent: %v", err)
		}
	case *o.native:
		os.Exit(runAgentNative(ref, *o.force))
	default:
		runAgentChat(ref)
	}
}

// runAgentNative is rux agent REF --native: the agent's own harness on its session, here.
func runAgentNative(ref string, force bool) int {
	url, err := ensureAuthority()
	if err != nil {
		fail("rux agent: %v", err)
	}
	ts, err := listThreads(true)
	if err != nil {
		fail("rux agent: %v", err)
	}
	ps, err := listProjects(false)
	if err != nil {
		fail("rux agent: %v", err)
	}
	wd, _ := os.Getwd()
	tg, err := resolveAgentRef(ref, wd, ts, ps)
	if err != nil {
		fail("rux agent: %v", err)
	}
	id, err := nativeThreadID(tg, ts)
	if err != nil {
		fail("rux agent: %v", err)
	}
	c := authtui.NewClient(url)
	pack, err := c.Pack()
	if err != nil {
		fail("rux agent: reading the pack: %v", err)
	}
	return openNative(c, pack, id, force)
}

// runAgentChat opens the conversation ref names ("": by this directory). It's the seam
// `rux thread open` calls (openThreadFn).
func runAgentChat(ref string) {
	firstRunSetup()
	url, err := ensureAuthority()
	if err != nil {
		fail("rux agent: %v", err)
	}
	var ts []threadView
	if ref != "" && !strings.EqualFold(ref, "lead") {
		if ts, err = listThreads(true); err != nil {
			fail("rux agent: %v", err)
		}
	}
	ps, err := listProjects(false)
	if err != nil {
		fail("rux agent: %v", err)
	}
	wd, _ := os.Getwd()
	tg, err := resolveAgentRef(ref, wd, ts, ps)
	if err != nil {
		fail("rux agent: %v", err)
	}
	if err := authtui.RunChat(url, tg, authtui.Options{Logo: trexLogo, Mascot: mascotLogo, Run: kittyRun}); err != nil {
		fail("rux agent: %v", err)
	}
}

// resolveAgentRef turns `rux agent`'s argument into what to talk to. "" is wd's project's
// manager, else the lead; "lead" is the lead; THREAD/SUB a sub-agent. Otherwise an exact
// thread id wins, then a project (its manager), then a thread by id prefix or title, then a
// sub-agent by id.
func resolveAgentRef(ref, wd string, ts []threadView, ps []projectView) (authtui.Target, error) {
	ref = strings.TrimSpace(ref)
	manager := func(p projectView) authtui.Target {
		return authtui.Target{Project: p.ID, ProjectName: cmpOr(p.Name, p.ID)}
	}
	switch {
	case ref == "":
		if p, ok := projectForDir(wd, ps); ok && p.ID != scratchID {
			return manager(p), nil
		}
		return authtui.Target{Lead: true}, nil
	case strings.EqualFold(ref, "lead"):
		return authtui.Target{Lead: true}, nil
	case strings.Contains(ref, "/"):
		// TASK/NAME is one of a task's agents (a thread of its own, so not read-only).
		if task, name, _ := strings.Cut(ref, "/"); task != "" {
			if t, err := resolveThread(task, ts); err == nil {
				for _, a := range t.Agents {
					if a.Name == name || a.ID == name {
						return authtui.Target{Thread: a.ID}, nil
					}
				}
			}
		}
		t, sub, err := resolveThreadRef(ref, ts)
		if err != nil {
			return authtui.Target{}, err
		}
		return authtui.Target{Thread: t.ID, Sub: sub}, nil
	}
	for _, t := range ts {
		if t.ID == ref {
			return authtui.Target{Thread: t.ID}, nil
		}
	}
	if p, err := resolveProject(ref, ps); err == nil {
		return manager(p), nil
	}
	t, terr := resolveThread(ref, ts)
	if terr == nil {
		return authtui.Target{Thread: t.ID}, nil
	}
	for _, t := range ts {
		for _, s := range t.SubAgents {
			if s.ID == ref {
				return authtui.Target{Thread: t.ID, Sub: s.ID}, nil
			}
		}
	}
	if re, ok := terr.(*refError); ok && len(re.candidates) > 0 {
		return authtui.Target{}, terr
	}
	return authtui.Target{}, fmt.Errorf("no thread, project or sub-agent %q (rux thread ls and rux project ls list them)", ref)
}

// runSimpleTUI is `rux --simple`: the authority TUI with no chat (nav, monitor and settings).
func runSimpleTUI() {
	url, err := ensureAuthority()
	if err != nil {
		fail("rux: %v", err)
	}
	if err := authtui.Run(url, authtui.Options{Logo: trexLogo, Mascot: mascotLogo, Simple: true, Self: selfExe()}); err != nil {
		fail("rux: %v", err)
	}
}

// kittyRun runs a program that hears shift+enter (as authtui.ShiftEnterMsg) where the terminal
// reports it.
func kittyRun(m tea.Model, opts ...tea.ProgramOption) (tea.Model, error) {
	var kk kittyKeys
	_, run := kk.run(m, opts...)
	return run()
}

// firstRunSetup shows the first-run screen (name the authority, describe its mascot) when a
// person is at the keyboard and the authority has no name yet.
func firstRunSetup() {
	if !needsSetup(authorityHome(), term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))) {
		return
	}
	url, err := ensureAuthority()
	if err != nil {
		return
	}
	_, _, _ = authtui.RunSetup(url, authtui.Options{Logo: trexLogo, Mascot: mascotLogo})
}
