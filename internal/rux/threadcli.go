package rux

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/rex-agents/r-x/internal/rux/transcript"
	"github.com/rex-agents/r-x/internal/termtext"
)

// rux thread: the local authority's threads, over its HTTP API (/api/threads).

func threadCommand() *command {
	return &command{name: "thread", aliases: []string{"threads"}, group: groupThreads,
		synopsis: "rux thread ls|open|start|archive|usage|budget",
		summary:  "list, open, start and archive the authority's threads",
		long: `THREAD is a thread's id, a unique prefix of it, or its title (ignoring case). PROJECT is a
project's id or name, or owner/name for a repo's; the default is this checkout's.
These talk to the authority on this machine (started if it isn't running); from inside a
thread, use the rux MCP tools instead.`,
		subs: []*command{
			{name: "ls", aliases: []string{"list"}, summary: "the threads: id, title, project, status, where they run, last update",
				usage: "rux thread ls [--project PROJECT] [--all] [--json]",
				flags: func(fs *flag.FlagSet) { threadLsFlags(fs) },
				run:   runThreadLs},
			{name: "open", args: true, summary: "open a thread's conversation",
				usage: "rux thread open THREAD[/SUB]",
				long:  "The same as rux agent THREAD: chat with the thread, or with one of its sub-agents.",
				run:   runThreadOpen},
			{name: "start", aliases: []string{"new"}, args: true, summary: "start a thread in a project, and print its id",
				usage: "rux thread start [--project PROJECT] [FLAGS] PROMPT...\nrux thread start [--project PROJECT] [FLAGS] --prompt-file FILE\nrux thread start [--project PROJECT] [FLAGS] -     (the prompt from stdin)",
				long: `The project is --project, or else this directory's: the local-directory project of this
checkout, or the project of its origin remote (made if the authority doesn't have it yet).
Flags come before the prompt; use -- before a prompt that starts with a dash.`,
				flags: func(fs *flag.FlagSet) { threadStartFlags(fs) },
				run:   runThreadStart},
			{name: "archive", args: true, summary: "archive threads, removing their guests",
				usage: "rux thread archive THREAD...",
				run:   runThreadArchive},
			{name: "usage", aliases: []string{"spend"}, args: true, summary: "what a thread's model calls used and cost (est.), its budget and its task's",
				usage: "rux thread usage THREAD [--json]",
				long:  "Tokens are metered at the authority's model proxy for every engine; the cost is estimated at list\nprices (billed with an API key; covered by the plan on a Claude subscription or ChatGPT sign-in).",
				run:   runThreadUsage},
			{name: "budget", args: true, summary: "show or set an agent's budget, or (--task) its task's limit",
				usage: "rux thread budget THREAD                      the budget and spend\nrux thread budget THREAD --usd N [--tokens N]  set it (0 removes one); raising it lets refused calls through\nrux thread budget THREAD --task --usd N        the task's limit: its orchestrator and agents together",
				long:  "At 80% of a budget you're told; at 100% the model proxy refuses the agent's calls until you raise\nit. Dollars are estimated at list prices, whatever the account's plan; tokens count every kind.",
				run:   runThreadBudget},
		}}
}

// threadCLIGuard refuses rux thread inside a thread, whose agent has the MCP tools instead.
func threadCLIGuard() {
	if _, _, _, inThread := guestSettingsBase(); inThread {
		fail("rux thread: inside a thread, use the rux MCP tools (list_threads, start_thread, ...)")
	}
}

// ---- ls ----

type threadLsOpts struct {
	project     *string
	all, asJSON *bool
}

func threadLsFlags(fs *flag.FlagSet) threadLsOpts {
	return threadLsOpts{
		project: fs.String("project", "", "only this project's threads (id or name)"),
		all:     fs.Bool("all", false, "include archived threads"),
		asJSON:  fs.Bool("json", false, "print the threads as JSON (as GET /api/threads)"),
	}
}

func runThreadLs(args []string) {
	threadCLIGuard()
	c := lookupCommand("thread", "ls")
	fs := c.newFlagSet()
	o := threadLsFlags(fs)
	if pos := parseInterspersed(fs, args); len(pos) > 0 {
		fmt.Fprintf(os.Stderr, "rux thread ls: unexpected %q\n\n", pos[0])
		helpExit("thread", "ls")
	}
	if err := threadLs(os.Stdout, *o.project, *o.all, *o.asJSON); err != nil {
		fail("rux thread ls: %v", err)
	}
}

func threadLs(w io.Writer, projectRef string, all, asJSON bool) error {
	ts, err := listThreads(all)
	if err != nil {
		return err
	}
	if projectRef != "" {
		p, err := findProject(projectRef)
		if err != nil {
			return err
		}
		kept := ts[:0]
		for _, t := range ts {
			if t.Project == p.ID {
				kept = append(kept, t)
			}
		}
		ts = kept
	}
	if asJSON {
		if ts == nil {
			ts = []threadView{}
		}
		b, _ := json.MarshalIndent(ts, "", "  ")
		fmt.Fprintln(w, string(b))
		return nil
	}
	if len(ts) == 0 {
		fmt.Fprintln(w, "No threads. rux thread start PROMPT starts one.")
		return nil
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tTITLE\tPROJECT\tSTATUS\tWHERE\tUPDATED")
	now := time.Now()
	for _, t := range ts {
		title := t.Title
		if t.Kind != "" {
			title = "[" + t.Kind + "] " + title
		}
		status := t.Status
		if t.Archived {
			status = "archived"
		}
		if t.ZoneFlag != "" {
			status += " ⚑"
		}
		guest := t.Guest
		if guest == "" && t.Backend == "local" {
			guest = "host"
		}
		where := t.Authority
		if guest != "" {
			where = strings.TrimPrefix(where+"/"+guest, "/")
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, clip(title, 48), t.Project, status, cmpOr(where, "-"), ago(now, t.Updated))
	}
	return tw.Flush()
}

func clip(s string, n int) string {
	s = strings.ReplaceAll(termtext.Clean(s), "\n", " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// ago is how long before now t was, briefly: 5s, 3m, 2h, 4d, or the date.
func ago(now, t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", max(0, int(d.Seconds())))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 14*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
	return t.Local().Format("2006-01-02")
}

// ---- open ----

// openThreadFn opens a thread's conversation (THREAD or THREAD/SUB, as resolved ids): rux agent
// with it, the chat (runAgentChat). A variable so tests can replace it.
var openThreadFn = func(ref string) { agentChatFn([]string{ref}) } // runAgentChat, through the seam tests stub

func runThreadOpen(args []string) {
	threadCLIGuard()
	if len(args) != 1 {
		helpExit("thread", "open")
	}
	ref, err := threadOpenRef(args[0])
	if err != nil {
		fail("rux thread open: %v", err)
	}
	openThreadFn(ref)
}

// threadOpenRef resolves THREAD or THREAD/SUB to ids, as openThreadFn takes them.
func threadOpenRef(ref string) (string, error) {
	ts, err := listThreads(true)
	if err != nil {
		return "", err
	}
	t, sub, err := resolveThreadRef(ref, ts)
	if err != nil {
		return "", err
	}
	if sub != "" {
		return t.ID + "/" + sub, nil
	}
	return t.ID, nil
}

// ---- start ----

type threadStartOpts struct {
	project, title, model, effort, runtime, branch, promptFile *string
	asJSON                                                     *bool
}

func threadStartFlags(fs *flag.FlagSet) threadStartOpts {
	return threadStartOpts{
		project:    fs.String("project", "", "the project (id or name; default: this directory's)"),
		title:      fs.String("title", "", "the thread's title (default: the prompt's first line)"),
		model:      fs.String("model", "", "the model, such as claude-code/opus or codex (default: the project's)"),
		effort:     fs.String("effort", "", "low, medium, high, xhigh or max (default: the project's)"),
		runtime:    fs.String("runtime", "", "the guest type: container[:ENGINE], linux, macos, macos:xcode, proxmox, proxmox-vm, fly, railway (default: the zone's)"),
		branch:     fs.String("branch", "", "the branch to start from (default: the project's)"),
		promptFile: fs.String("prompt-file", "", "read the prompt from this file (- for stdin)"),
		asJSON:     fs.Bool("json", false, "print the new thread as JSON instead of its id"),
	}
}

func runThreadStart(args []string) {
	threadCLIGuard()
	c := lookupCommand("thread", "start")
	fs := c.newFlagSet()
	o := threadStartFlags(fs)
	fs.Parse(args)
	prompt, err := threadPrompt(fs.Args(), *o.promptFile, os.Stdin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "rux thread start: %v\n\n", err)
		helpExit("thread", "start")
	}
	req, err := threadStartReq(*o.project, prompt)
	if err != nil {
		fail("rux thread start: %v", err)
	}
	req.Title, req.Model, req.Effort, req.Runtime, req.Branch = *o.title, *o.model, *o.effort, *o.runtime, *o.branch
	var t threadView
	if err := callAuthority("POST", "/api/threads", req, &t); err != nil {
		fail("rux thread start: %v", err)
	}
	if *o.asJSON {
		b, _ := json.MarshalIndent(t, "", "  ")
		fmt.Println(string(b))
		return
	}
	fmt.Println(t.ID)
	fmt.Fprintf(os.Stderr, "%s Started %s in %s. rux thread open %s to talk to it.\n",
		transcript.StAccent.Render("◆"), transcript.StBold.Render(cmpOr(t.Title, t.ID)), t.Project, t.ID)
}

// threadPrompt is the prompt from the arguments, a file, or stdin (a lone "-" or --prompt-file -).
func threadPrompt(args []string, file string, stdin io.Reader) (string, error) {
	var b []byte
	var err error
	switch {
	case file != "" && len(args) > 0:
		return "", errors.New("give the prompt as arguments or --prompt-file, not both")
	case file == "-" || (file == "" && len(args) == 1 && args[0] == "-"):
		b, err = io.ReadAll(stdin)
	case file != "":
		b, err = os.ReadFile(file)
	default:
		b = []byte(strings.Join(args, " "))
	}
	if err != nil {
		return "", err
	}
	p := strings.TrimSpace(string(b))
	if p == "" {
		return "", errors.New("the prompt is empty")
	}
	return p, nil
}

// threadStartReq is the create request's project (or repo) and prompt: projectRef's, else the
// working directory's project, else its origin remote's repo, for the authority to make a
// project for.
func threadStartReq(projectRef, prompt string) (createReq, error) {
	req := createReq{Prompt: prompt}
	if projectRef != "" {
		p, err := findProject(projectRef)
		if err != nil {
			return req, err
		}
		req.Project = p.ID
		return req, nil
	}
	p, ok, err := cwdProject()
	if err != nil {
		return req, err
	}
	if ok {
		req.Project = p.ID
		return req, nil
	}
	out, err := exec.Command("git", "remote", "get-url", "origin").Output()
	if err == nil {
		if repo, err := normalizeRepo(strings.TrimSpace(string(out))); err == nil {
			req.Repo = repo
			return req, nil
		}
	}
	return req, errors.New("name a project with --project (rux project ls lists them); this directory isn't a project's checkout")
}

// ---- archive ----

func runThreadArchive(args []string) {
	threadCLIGuard()
	if len(args) == 0 {
		helpExit("thread", "archive")
	}
	if err := threadArchive(os.Stdout, args); err != nil {
		fail("rux thread archive: %v", err)
	}
}

// threadArchive resolves every ref first, so a typo archives nothing, then archives them.
func threadArchive(w io.Writer, refs []string) error {
	ts, err := listThreads(true)
	if err != nil {
		return err
	}
	var ids []threadView
	for _, r := range refs {
		t, err := resolveThread(r, ts)
		if err != nil {
			return err
		}
		ids = append(ids, t)
	}
	for _, t := range ids {
		if err := callAuthority("POST", threadAPIPath(t.ID, "/archive"), map[string]bool{"archived": true}, nil); err != nil {
			return fmt.Errorf("%s: %v", t.ID, err)
		}
		fmt.Fprintf(w, "archived %s  %s\n", t.ID, t.Title)
	}
	return nil
}
