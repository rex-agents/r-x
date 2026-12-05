package rux

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/authtui"
	"github.com/rex-agents/r-x/internal/termtext"
)

// rux agent REF's other ways to open an agent (the lead, a project's manager, a thread or a
// sub-agent). Without flags it's the rux view, the conversation in this terminal (agentchat.go).
//
//   - --native: the agent's own harness (Claude Code, Codex) running interactively on the
//     agent's real session, in its guest (rox shell GUEST -- ...) or on its host. The runner
//     hands the session off first and takes it back when the harness exits (see native.go).
//   - --pane: either, in a new Rex pane beside this one.
//   - --list [--json]: the agents it takes, for the Rex pickers (rux rex install).
//
// openAgent is one agent rux agent takes, as rux agent --list --json prints it.
type openAgent struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"` // lead, manager, worker or subagent
	Title     string `json:"title"`
	Project   string `json:"project,omitempty"` // the project's name
	Status    string `json:"status"`
	Authority string `json:"authority"`
	Guest     string `json:"guest,omitempty"`
	Host      bool   `json:"host,omitempty"` // runs unsandboxed on its authority's host
	Parent    string `json:"parent,omitempty"`
	Archived  bool   `json:"archived,omitempty"`
}

// packAgents is every thread of the pack as an agent: the lead first, then each project in
// name order (scratch last) with its manager, then its threads, each followed by its sub-agents.
func packAgents(pack authapi.Pack, projects []authtui.Project, archived bool) []openAgent {
	names := map[string]string{}
	for _, p := range projects {
		names[p.ID] = p.Name
	}
	all := map[string]authapi.ThreadSummary{}
	var order []string
	for _, a := range pack.Authorities {
		for _, t := range a.Threads {
			if t.Authority == "" {
				t.Authority = a.Name
			}
			if _, dup := all[t.ID]; !dup {
				order = append(order, t.ID)
			}
			all[t.ID] = t
		}
	}
	children := map[string][]string{}
	for _, id := range order {
		if p := all[id].Parent; p != "" {
			if _, ok := all[p]; ok {
				children[p] = append(children[p], id)
			}
		}
	}
	isBoss := func(id string) bool { k := all[id].Kind; return k == "manager" || k == "lead" }
	kindOf := func(t authapi.ThreadSummary) string {
		switch {
		case t.Kind == "lead" || t.Kind == "manager":
			return t.Kind
		case t.Parent == "" || t.Worker || isBoss(t.Parent):
			return "worker"
		}
		if _, ok := all[t.Parent]; !ok {
			return "worker"
		}
		return "subagent"
	}
	var out []openAgent
	done := map[string]bool{}
	var add func(id string)
	add = func(id string) {
		if done[id] {
			return
		}
		done[id] = true
		t := all[id]
		gone := t.Archived || t.Status == "archived"
		if !gone || archived {
			out = append(out, openAgent{
				ID: t.ID, Kind: kindOf(t), Title: cmpOr(t.Title, t.ID), Project: cmpOr(names[t.Project], t.Project),
				Status: t.Status, Authority: t.Authority, Guest: t.Guest, Host: t.Placement.Local, Parent: t.Parent, Archived: gone,
			})
		}
		for _, c := range children[id] {
			if !isBoss(c) && kindOf(all[c]) == "subagent" {
				add(c)
			}
		}
	}
	for _, id := range order {
		if all[id].Kind == "lead" {
			add(id)
		}
	}
	project := func(id string) string { return cmpOr(names[all[id].Project], all[id].Project) }
	var ps []string
	seen := map[string]bool{}
	for _, id := range order {
		if p := project(id); !seen[p] {
			seen[p] = true
			ps = append(ps, p)
		}
	}
	last := func(p string) bool { return p == "" || p == "scratch" } // threads with no project
	sort.SliceStable(ps, func(i, j int) bool {
		if last(ps[i]) != last(ps[j]) {
			return last(ps[j])
		}
		return ps[i] < ps[j]
	})
	for _, p := range ps {
		for _, id := range order {
			if project(id) == p && all[id].Kind == "manager" {
				add(id)
			}
		}
		for _, id := range order {
			if project(id) == p && kindOf(all[id]) == "worker" {
				add(id)
			}
		}
	}
	for _, id := range order { // sub-agents whose parent we never reached
		add(id)
	}
	return out
}

// agentOpts are rux agent's flags.
type agentOpts struct {
	native, force, list, asJSON, pane, archived *bool
	split, authority                            *string
}

func agentFlags(fs *flag.FlagSet) agentOpts {
	return agentOpts{
		native:    fs.Bool("native", false, "the agent's own harness (Claude Code, Codex) on its session, in its guest or on its host"),
		force:     fs.Bool("force", false, "with --native: interrupt a turn in progress rather than refuse"),
		pane:      fs.Bool("pane", false, "open it in a new Rex pane beside this one (or a new Rex tab outside Rex)"),
		split:     fs.String("split", "right", "with --pane: right, left, above or below"),
		list:      fs.Bool("list", false, "list the agents rux agent takes: the lead, managers, threads and sub-agents"),
		asJSON:    fs.Bool("json", false, "with --list: as JSON"),
		archived:  fs.Bool("archived", false, "with --list: include archived threads"),
		authority: fs.String("authority", "", "the authority's URL (default: RUX_AUTHORITY_URL, else the local authority)"),
	}
}

// agentListing is rux agent --list: the pack's agents, from the authority.
func agentListing(o agentOpts) {
	base, err := ensureAuthority()
	if err != nil {
		fail("rux agent: %v", err)
	}
	c := authtui.NewClient(base)
	pack, err := c.Pack()
	if err != nil {
		fail("rux agent: reading the pack: %v", err)
	}
	projects, _ := c.Projects()
	printAgents(packAgents(pack, projects, *o.archived), *o.asJSON)
}

func printAgents(agents []openAgent, asJSON bool) {
	if asJSON {
		if agents == nil {
			agents = []openAgent{}
		}
		b, _ := json.MarshalIndent(map[string]any{"agents": agents}, "", "  ")
		fmt.Println(string(b))
		return
	}
	if len(agents) == 0 {
		fmt.Println("No agents yet. rux thread start PROMPT starts a thread.")
		return
	}
	w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tKIND\tPROJECT\tSTATUS\tWHERE\tTITLE")
	for _, a := range agents {
		where := a.Authority
		switch {
		case a.Host:
			where += " · host"
		case a.Guest != "":
			where += " · " + a.Guest
		}
		title := a.Title
		if a.Kind == "subagent" {
			title = "└ " + title
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", a.ID, a.Kind, cmpOr(a.Project, "-"), a.Status, where, trunc(title, 60))
	}
	w.Flush()
}

func trunc(s string, n int) string {
	s = termtext.Clean(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// agentArgv is the rux agent command line that opens ref, for a pane or window that doesn't
// share this process's environment.
func agentArgv(self, ref string, native, force bool, authority string) []string {
	argv := []string{cmpOr(self, "rux"), "agent", ref}
	if native {
		argv = append(argv, "--native")
		if force {
			argv = append(argv, "--force")
		}
	}
	if authority != "" {
		argv = append(argv, "--authority", authority)
	}
	return argv
}

// rexCommand runs rex; tests replace it.
var rexCommand = func(args ...string) ([]byte, error) { return exec.Command("rex", args...).Output() }

// openInPane opens rux agent REF in a new Rex pane: a split beside this pane in Rex, or a
// new tab when this terminal isn't one of Rex's.
func openInPane(ref string, o agentOpts) error {
	argv := agentArgv(selfExe(), ref, *o.native, *o.force, os.Getenv("RUX_AUTHORITY_URL"))
	label := ref + map[bool]string{true: " · native", false: " · rux"}[*o.native]
	out, err := rexCommand(paneArgs(os.Getenv("REX_BLOCK"), *o.split, label, argv)...)
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return fmt.Errorf("rex: %s", strings.TrimSpace(string(ee.Stderr)))
		}
		return fmt.Errorf("rex: %v (is Rex installed and running?)", err)
	}
	var res struct {
		BlockIDs []string `json:"block_ids"`
	}
	json.Unmarshal(out, &res)
	if len(res.BlockIDs) > 0 {
		fmt.Println(res.BlockIDs[0])
	}
	return nil
}

// paneArgs is the rex command line that opens argv in a pane labelled label.
func paneArgs(block, split, label string, argv []string) []string {
	if block != "" {
		return append([]string{"split", "-b", block, "--split=" + split, "--label", label, "--json", "--"}, argv...)
	}
	return append([]string{"run", "--label", label, "--json", "--"}, argv...)
}

// nativeThreadID is the thread whose session tg's native harness attaches to: the thread, the
// sub-agent (a thread of its own), or the lead's or a manager's thread once it has one.
func nativeThreadID(tg authtui.Target, ts []threadView) (string, error) {
	switch {
	case tg.Sub != "":
		return tg.Sub, nil
	case tg.Thread != "":
		return tg.Thread, nil
	}
	for _, t := range ts {
		if t.Archived || t.Status == "destroyed" {
			continue
		}
		if tg.Lead && t.Kind == "lead" || tg.Project != "" && t.Kind == "manager" && t.Project == tg.Project {
			return t.ID, nil
		}
	}
	if tg.Lead {
		return "", errors.New("there's no lead yet, so no session to open; start it with rux agent lead")
	}
	return "", fmt.Errorf("%s has no manager yet, so no session to open; start it with rux agent %s", cmpOr(tg.ProjectName, tg.Project), cmpOr(tg.ProjectName, tg.Project))
}

// openNative hands thread id's session to its native harness and runs it here, then hands it
// back. It returns the harness's exit status.
func openNative(c *authtui.Client, pack authapi.Pack, id string, force bool) int {
	fmt.Fprintf(os.Stderr, "\x1b[2mrux · handing %s to its native harness…\x1b[0m\n", id)
	h, err := c.Native(id, force)
	if err != nil {
		if h.State == "busy" {
			fail("%s is in the middle of a turn. Wait for it, or use --force, which interrupts the turn", id)
		}
		fail("%v", err)
	}
	argv, err := nativeArgv(h, attachIsLocal(pack, c.Base, h.Authority), memberURL(pack, h.Authority))
	if err != nil {
		c.NativeRelease(id)
		fail("%v", err)
	}
	// The line is the runner's words: cleaned of control sequences, inside rux's own dim style.
	fmt.Fprintf(os.Stderr, "\x1b[2mrux · %s\x1b[0m\n", termtext.Clean(h.Harness+" session "+cmpOr(h.Session, "(new)")+" · "+strings.Join(argv, " ")))
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	signal.Ignore(os.Interrupt) // ctrl+c belongs to the harness
	code := 0
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			fmt.Fprintf(os.Stderr, "rux: %v\n", err)
			code = 1
		}
	}
	// The runner notices the harness is gone by itself; this makes the handback immediate.
	if r, err := c.NativeRelease(id); err != nil && r.State != "attached" {
		fmt.Fprintf(os.Stderr, "rux: handing the session back: %v\n", err)
	} else if r.Imported > 0 {
		fmt.Fprintf(os.Stderr, "\x1b[2mrux · %d native messages added to the thread\x1b[0m\n", r.Imported)
	}
	return code
}

// nativeArgv is what attaches to a handed-off session from this machine: rox shell into the
// guest (on another rox host with -S), the attach itself for a thread on this host, or ssh to
// the host of another authority for a host thread there.
func nativeArgv(h authapi.NativeHandoff, local bool, authURL string) ([]string, error) {
	if len(h.Attach) == 0 {
		return nil, errors.New("the runner didn't say how to attach")
	}
	if h.Backend == "local" {
		if local {
			return h.Attach, nil
		}
		u, err := url.Parse(authURL)
		if err != nil || isLoopbackHost(u.Hostname()) {
			return nil, fmt.Errorf("%s runs on %s's host, which has no address to ssh to; run rux agent there", h.Thread, h.Authority)
		}
		return append([]string{"ssh", "-t", u.Hostname(), "--"}, quoteAll(h.Attach)...), nil
	}
	if h.Guest == "" {
		return nil, fmt.Errorf("%s has no guest yet", h.Thread)
	}
	argv := []string{"rox", "shell"}
	if !local {
		argv = append(argv, "-S", h.Authority)
	}
	return append(append(argv, h.Guest, "--"), h.Attach...), nil
}

func quoteAll(argv []string) []string {
	out := make([]string, len(argv))
	for i, a := range argv {
		out[i] = shQuote(a)
	}
	return out
}

func isLoopbackHost(h string) bool {
	return h == "" || h == "localhost" || h == "::1" || strings.HasPrefix(h, "127.")
}

// attachIsLocal reports whether the authority that runs the thread is the one on this machine.
func attachIsLocal(pack authapi.Pack, base, authority string) bool {
	u, err := url.Parse(base)
	onThis := err == nil && (u.Scheme == "unix" || isLoopbackHost(u.Hostname()) || strings.HasPrefix(base, "/"))
	if len(pack.Authorities) == 0 {
		return onThis
	}
	for _, a := range pack.Authorities {
		if a.Name == authority {
			return a.Local && onThis
		}
	}
	return false
}

func memberURL(pack authapi.Pack, name string) string {
	for _, a := range pack.Authorities {
		if a.Name == name {
			return a.URL
		}
	}
	return ""
}
