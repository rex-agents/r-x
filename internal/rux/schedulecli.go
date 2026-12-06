package rux

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// rux schedule: crons on an authority (schedules.go, docs/rux/schedules.md).

const scheduleLong = `A schedule runs a rux action on the authority's host for a project, or starts a thread in a
project with a fixed prompt, at the times its cron names (the host's local time):

  "*/15 * * * *"     every 15 minutes          "0 9 * * mon-fri"   9:00 on weekdays
  @hourly @daily @weekly @monthly              @every 6h           every 6 hours

The pack leader keeps and fires schedules unless --authority names another member. An action
runs in the project manager's thread (else the lead's), whose agent is told how it ended; its
approval rules still apply. A schedule whose last thread is still working, or whose last action
run hasn't ended, skips its turn. The lead can manage schedules too (its schedules tool).`

func scheduleCommand() *command {
	addFlags := func(fs *flag.FlagSet) {
		fs.String("cron", "", "when it fires: five cron fields, @daily-style, or @every DURATION")
		fs.String("project", "", "the project (id or name; default: this directory's)")
		fs.String("name", "", "a short name, unique on the authority")
		fs.String("action", "", "run this rux action on the host")
		fs.String("arg", "", "an action argument, NAME=VALUE (repeat it)")
		fs.String("prompt", "", "start a thread with this prompt")
		fs.String("title", "", "the threads' title (default: the name)")
		fs.String("model", "", "the threads' model (default: the project's)")
		fs.String("effort", "", "the threads' effort (default: the project's)")
		fs.String("authority", "", "the authority that keeps it (default: the pack leader)")
	}
	editFlags := func(fs *flag.FlagSet) {
		addFlags(fs)
		fs.String("clear", "", "edit: empty these fields, comma-separated (name, title, model, effort, args)")
		fs.String("drop-arg", "", "edit: remove this action argument (repeat it)")
	}
	ref := func(name, summary string) *command {
		return &command{name: name, args: true, summary: summary, usage: "rux schedule " + name + " ID|NAME [--authority NAME]"}
	}
	return &command{name: "schedule", aliases: []string{"schedules", "cron"}, group: groupThreads,
		summary: "crons on the authority: run an action on the host, or start a thread with a prompt",
		long:    scheduleLong,
		run:     runSchedule,
		subs: []*command{
			{name: "ls", aliases: []string{"list"}, summary: "the schedules, when each fires next and how its last run went",
				usage: "rux schedule ls [--json] [--authority NAME]"},
			{name: "add", args: true, summary: "add a schedule",
				usage: `rux schedule add --cron CRON [--project P] --action NAME [--arg NAME=VALUE]... [--name N]
rux schedule add --cron CRON [--project P] --prompt TEXT [--title T] [--model M] [--effort E] [--name N]`,
				long: scheduleLong, flags: addFlags},
			{name: "edit", aliases: []string{"set", "change"}, args: true, summary: "change a schedule: only the flags given change",
				usage: `rux schedule edit ID|NAME [--cron CRON] [--name N] [--project P] [--prompt TEXT] [--title T] [--model M] [--effort E]
rux schedule edit ID|NAME [--action NAME] [--arg NAME=VALUE]... [--drop-arg NAME]...
rux schedule edit ID|NAME --clear title,model`,
				long:  "--arg sets one argument and keeps the others; --drop-arg removes one. --action switches the schedule\nto that action, and --prompt switches it to a thread. --clear empties name, title, model, effort or args.",
				flags: editFlags},
			ref("pause", "stop it firing, until resume"),
			ref("resume", "fire it again"),
			ref("run", "fire it now (it keeps its schedule)"),
			{name: "rm", aliases: []string{"remove", "delete"}, args: true, summary: "remove a schedule",
				usage: "rux schedule rm ID|NAME [--authority NAME]"},
		}}
}

// argList is --arg NAME=VALUE, repeated.
type argList map[string]string

func (a argList) String() string { return "" }
func (a argList) Set(v string) error {
	k, val, ok := strings.Cut(v, "=")
	if !ok || strings.TrimSpace(k) == "" {
		return fmt.Errorf("--arg is NAME=VALUE")
	}
	a[strings.TrimPrefix(strings.TrimSpace(k), "--")] = val
	return nil
}

type scheduleFlags struct {
	fs                                                        *flag.FlagSet
	cron, project, name, action, prompt, title, model, effort *string
	authority, clear                                          *string
	asJSON                                                    *bool
	args                                                      argList
	drop                                                      dropList
	pos                                                       []string
}

// dropList is --drop-arg NAME, repeated.
type dropList struct{ names *[]string }

func (d dropList) String() string { return "" }
func (d dropList) Set(v string) error {
	*d.names = append(*d.names, strings.TrimPrefix(strings.TrimSpace(v), "--"))
	return nil
}

// parseScheduleFlags parses flags anywhere among the positional arguments.
func parseScheduleFlags(args []string) (*scheduleFlags, error) {
	f := &scheduleFlags{fs: flag.NewFlagSet("rux schedule", flag.ContinueOnError), args: argList{}, drop: dropList{new([]string)}}
	f.fs.SetOutput(io.Discard)
	f.cron, f.project, f.name = f.fs.String("cron", "", ""), f.fs.String("project", "", ""), f.fs.String("name", "", "")
	f.action, f.prompt, f.title = f.fs.String("action", "", ""), f.fs.String("prompt", "", ""), f.fs.String("title", "", "")
	f.model, f.effort, f.authority = f.fs.String("model", "", ""), f.fs.String("effort", "", ""), f.fs.String("authority", "", "")
	f.asJSON = f.fs.Bool("json", false, "")
	f.clear = f.fs.String("clear", "", "")
	f.fs.Var(f.args, "arg", "")
	f.fs.Var(f.drop, "drop-arg", "")
	rest := args
	for {
		if err := f.fs.Parse(rest); err != nil {
			return nil, err
		}
		if rest = f.fs.Args(); len(rest) == 0 {
			return f, nil
		}
		f.pos, rest = append(f.pos, rest[0]), rest[1:]
	}
}

func runSchedule(args []string) {
	if len(args) == 0 {
		args = []string{"ls"}
	}
	sub := args[0]
	f, err := parseScheduleFlags(args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "rux schedule %s: %v\n", sub, err)
		helpExit("schedule", sub)
	}
	call := func(op authapi.ScheduleOp, out any) {
		op.Authority = *f.authority
		if err := callAuthority("POST", "/api/schedules", op, out); err != nil {
			fail("rux schedule %s: %v", sub, err)
		}
	}
	one := func() string {
		if len(f.pos) != 1 {
			helpExit("schedule", sub)
		}
		return f.pos[0]
	}
	switch sub {
	case "ls", "list":
		var list []authapi.Schedule
		call(authapi.ScheduleOp{Op: "list"}, &list)
		if *f.asJSON {
			b, _ := json.MarshalIndent(map[string]any{"schedules": list}, "", "  ")
			fmt.Println(string(b))
			return
		}
		printSchedules(list)
	case "add", "edit", "set", "change":
		sc := f.schedule()
		op := authapi.ScheduleOp{Op: "add", Schedule: &sc}
		if sub != "add" {
			sub = "edit"
			op.Op, op.ID, op.DropArgs = "update", one(), *f.drop.names
			for _, c := range strings.Split(*f.clear, ",") {
				if c = strings.TrimSpace(c); c != "" {
					op.Clear = append(op.Clear, c)
				}
			}
		} else {
			if len(f.pos) > 0 || *f.clear != "" || len(*f.drop.names) > 0 {
				helpExit("schedule", sub)
			}
			if sc.Project == "" {
				sc.Project = cwdProjectID()
			}
		}
		var out authapi.Schedule
		call(op, &out)
		verb := map[string]string{"add": "Added", "edit": "Changed"}[sub]
		fmt.Printf("%s %s on %s: %s, next %s\n", verb, scheduleLabel(out), out.Authority, out.Cron, whenText(out.Next))
	case "pause", "resume", "rm", "remove", "delete":
		op := map[string]string{"pause": "pause", "resume": "resume", "rm": "remove", "remove": "remove", "delete": "remove"}[sub]
		var out authapi.Schedule
		call(authapi.ScheduleOp{Op: op, ID: one()}, &out)
		fmt.Printf("%s %s on %s\n", map[string]string{"pause": "Paused", "resume": "Resumed", "remove": "Removed"}[op], scheduleLabel(out), out.Authority)
	case "run":
		var out authapi.ScheduleRun
		call(authapi.ScheduleOp{Op: "run", ID: one()}, &out)
		fmt.Println(runText(&out))
		if out.State == "failed" {
			os.Exit(1)
		}
	default:
		helpExit("schedule")
	}
}

// schedule is the schedule the flags describe; its kind follows from --action or --prompt.
func (f *scheduleFlags) schedule() authapi.Schedule {
	sc := authapi.Schedule{Name: *f.name, Cron: *f.cron, Project: *f.project, Action: *f.action,
		Prompt: *f.prompt, Title: *f.title, Model: *f.model, Effort: *f.effort}
	if len(f.args) > 0 {
		sc.Args = map[string]string(f.args)
	}
	switch {
	case sc.Action != "" && sc.Prompt != "":
		fail("rux schedule: --action or --prompt, not both")
	case sc.Action != "":
		sc.Kind = authapi.ScheduleAction
	case sc.Prompt != "":
		sc.Kind = authapi.ScheduleThread
	}
	return sc
}

// cwdProjectID is this directory's project, if it has one.
func cwdProjectID() string {
	if p, ok, _ := cwdProject(); ok && p.ID != scratchID {
		return p.ID
	}
	return ""
}

func scheduleLabel(sc authapi.Schedule) string {
	if sc.Name != "" {
		return fmt.Sprintf("%s (%s)", sc.Name, sc.ID)
	}
	return sc.ID
}

func whenText(t time.Time) string {
	if t.IsZero() {
		return "never (paused)"
	}
	return t.Local().Format("Mon Jan 2 15:04")
}

func runText(r *authapi.ScheduleRun) string {
	if r == nil {
		return "-"
	}
	s := r.At.Local().Format("Jan 2 15:04") + " " + r.State
	switch {
	case r.Run != "":
		s += " run " + r.Run + " in " + r.Thread
	case r.Thread != "":
		s += " thread " + r.Thread
	}
	if r.Detail != "" {
		s += ": " + r.Detail
	}
	return s
}

func printSchedules(list []authapi.Schedule) {
	if len(list) == 0 {
		fmt.Println("No schedules. Add one: rux schedule add --cron \"0 9 * * mon-fri\" --prompt \"…\"")
		return
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tCRON\tPROJECT\tDOES\tNEXT\tLAST")
	for _, sc := range list {
		does := "thread: " + trunc(sc.Prompt, 40)
		if sc.Kind == authapi.ScheduleAction {
			does = "action " + sc.Action
			for k, v := range sc.Args {
				does += fmt.Sprintf(" --%s %s", k, v)
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", sc.ID, cmpOr(sc.Name, "-"), sc.Cron, sc.Project, does, whenText(sc.Next), trunc(runText(sc.Last), 60))
	}
	w.Flush()
}
