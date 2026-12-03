package rux

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/selfupdate"
)

const updateLong = `rux, rox, rix and rox-rex ship together, so rux update updates all four, the way they were
installed:

  Homebrew (the rex-agents/tap/r-x cask)   runs brew update, then brew upgrade --cask rex-agents/tap/r-x
  a release archive                        downloads the archive for this OS and CPU, checks its SHA-256
                                           against the release's checksums.txt (and checksums.txt's
                                           signature against the key built into rux; --allow-unsigned
                                           installs a release without one), and swaps each binary
                                           beside rux for its new copy (atomically; the old one is kept
                                           as NAME.old, to roll back with mv rux.old rux)
  a development build                      doesn't update: install a release

A running authority keeps running the old binary until it restarts: rux update offers to
restart it (--restart does without asking).

The authority checks for new releases by itself; RUX_NO_UPDATE_CHECK=1 or "update_check": false
in ~/.rux/authority.json turns that off (rux update still works). See docs/rux/updates.md.`

// updateIO is what rux update talks to; tests replace it.
type updateIO struct {
	in          io.Reader
	out, errOut io.Writer
	interactive bool
	detect      func() selfupdate.Install
	home        string                       // the authority's data directory
	pack        func() (authapi.Pack, error) // the running authority's pack; nil: not running
	restart     func(rux string) error       // stops the local authority and starts it from rux
	brew        func(ctx context.Context, brew string, out io.Writer) error
	install     func(tag, dir string, programs []string, progress func(string)) (selfupdate.ArchiveResult, error)
	// refreshRex rewrites the installed Rex actions (rux.lua, rox.lua) with the new binaries,
	// so they match the new commands and point at binaries that exist.
	refreshRex func(rux, dir string)
}

func defaultUpdateIO() updateIO {
	home := authorityHome()
	return updateIO{in: os.Stdin, out: os.Stdout, errOut: os.Stderr, interactive: isTTY(os.Stdin) && isTTY(os.Stdout),
		detect: func() selfupdate.Install { return selfupdate.Detect(Version) }, home: home,
		pack: func() (authapi.Pack, error) {
			if readPid(home) == 0 {
				return authapi.Pack{}, errors.New("not running")
			}
			return fetchPackFrom(home)
		},
		restart: func(rux string) error {
			if err := stopAuthority(home); err != nil {
				return err
			}
			cmd := exec.Command(rux, "authority", "start")
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			return cmd.Run()
		},
		brew: selfupdate.BrewUpgrade, install: selfupdate.InstallArchive, refreshRex: refreshRexModules}
}

// refreshRexModules runs the new rux and rox-rex to rewrite their Rex actions where they're
// installed (they do nothing where they aren't). The running rux is the old one, so it can't.
func refreshRexModules(rux, dir string) {
	run := func(argv ...string) {
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		_ = cmd.Run()
	}
	run(rux, "rex", "install", "--refresh")
	roxRex := filepath.Join(dir, "rox-rex")
	if p, err := exec.LookPath("rox-rex"); err == nil {
		roxRex = p
	}
	if _, err := os.Stat(roxRex); err == nil {
		run(roxRex, "install", "--refresh")
	}
}

func fetchPackFrom(home string) (authapi.Pack, error) {
	c := socketClient(authorityPath(home, "sock"))
	c.Timeout = 3 * time.Second
	resp, err := c.Get("http://authority/api/pack")
	if err != nil {
		return authapi.Pack{}, err
	}
	defer resp.Body.Close()
	var p authapi.Pack
	err = json.NewDecoder(resp.Body).Decode(&p)
	return p, err
}

func runUpdateCmd(args []string) { os.Exit(runUpdate(args, defaultUpdateIO())) }

func runUpdate(args []string, io updateIO) int {
	fs := flag.NewFlagSet("rux update", flag.ContinueOnError)
	fs.SetOutput(io.errOut)
	check := fs.Bool("check", false, "")
	yes := fs.Bool("yes", false, "")
	fs.BoolVar(yes, "y", false, "")
	want := fs.String("version", "", "")
	restart := fs.Bool("restart", false, "")
	allowUnsigned := fs.Bool("allow-unsigned", false, "")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *allowUnsigned {
		old := selfupdate.AllowUnsigned
		selfupdate.AllowUnsigned = true
		defer func() { selfupdate.AllowUnsigned = old }()
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(io.errOut, "rux update: unexpected %q (rux update --help)\n", fs.Arg(0))
		return 2
	}
	say := func(format string, a ...any) { fmt.Fprintf(io.out, format+"\n", a...) }
	failf := func(format string, a ...any) int { fmt.Fprintf(io.errOut, "rux update: "+format+"\n", a...); return 1 }

	in := io.detect()
	if in.Method == selfupdate.MethodDev {
		return failf("this rux is a development build (%s), so there's nothing to update it to.\n"+
			"Install a release instead: brew install %s, or an archive from %s", Version, selfupdate.Cask, selfupdate.Releases)
	}

	// The target release.
	tag := strings.TrimSpace(*want)
	var notes string
	if tag != "" {
		if !strings.HasPrefix(tag, "v") {
			tag = "v" + tag
		}
		if v, ok := selfupdate.ParseVersion(tag); !ok || v.Prerelease() {
			return failf("%s isn't a release version (vX.Y.Z)", *want)
		}
		if in.Method == selfupdate.MethodHomebrew {
			return failf("Homebrew installs the tap's current release, not a chosen one. Run %s, or install an archive to pick %s", selfupdate.BrewCommand, tag)
		}
		notes = selfupdate.Releases + "/tag/" + tag
	} else {
		checker := &selfupdate.Checker{CachePath: selfupdate.DefaultCachePath(io.home), UserAgent: "r-x/" + Version}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		rel, err := checker.Latest(ctx, 0)
		cancel()
		if err != nil && rel.Tag == "" {
			return failf("couldn't find the latest release: %v", err)
		}
		if err != nil {
			say("Couldn't ask GitHub (%v); going by the last check, %s.", err, rel.Tag)
		}
		tag, notes = rel.Tag, rel.URL
		if tag == "" {
			say("No release is ready to install yet: the latest one may still be uploading its files. Try again in a few minutes.")
			return 0
		}
	}

	st := selfupdate.StatusFor(Version, in.Method, selfupdate.Release{Tag: tag, URL: notes}, nil)
	behind := packBehind(io)
	if *check {
		switch {
		case st.Available:
			say("r-x %s is out (this is %s, installed with %s).\n  update:        %s\n  release notes: %s", tag, Version, methodName(in.Method), st.Command, st.URL)
		default:
			say("rux %s is the latest release (installed with %s).", Version, methodName(in.Method))
		}
		for _, line := range behind {
			say("%s", line)
		}
		return 0
	}
	if *want == "" && !st.Available {
		say("rux %s is the latest release.", Version)
		for _, line := range behind {
			say("%s", line)
		}
		return 0
	}
	if tag == Version {
		say("rux is already %s.", tag)
		return 0
	}

	if !*yes {
		if !io.interactive {
			return failf("would update rux, rox, rix and rox-rex from %s to %s; run with --yes to go ahead", Version, tag)
		}
		if !confirm(io, fmt.Sprintf("Update rux, rox, rix and rox-rex from %s to %s (%s)?", Version, tag, methodName(in.Method)), true) {
			say("Not updated.")
			return 1
		}
	}

	newRux := filepath.Join(in.Dir, "rux")
	switch in.Method {
	case selfupdate.MethodHomebrew:
		if err := io.brew(context.Background(), in.Brew, io.out); err != nil {
			return failf("%v", err)
		}
		// The cask moved to a new Caskroom directory: the old path may be gone.
		if p, err := exec.LookPath("rux"); err == nil {
			newRux = p
		}
		say("Updated with Homebrew. Release notes: %s", st.URL)
	default:
		res, err := io.install(tag, in.Dir, selfupdate.Programs, func(s string) { say("%s…", s) })
		if err != nil {
			var pe *selfupdate.PermissionError
			if errors.As(err, &pe) {
				return failf("%v", err)
			}
			return failf("%v. Nothing was changed; rux stays at %s", err, Version)
		}
		for _, r := range res.Replaced {
			say("  %-8s %s", r.Program, r.Path)
		}
		for _, s := range res.Skipped {
			say("  %-8s %s left alone: %s. Update it with: %s self-update", s.Program, s.Path, s.Why, s.Program)
		}
		say("Updated to %s (the old binaries are beside them as *.old). Release notes: %s", tag, st.URL)
	}

	if io.refreshRex != nil {
		io.refreshRex(newRux, in.Dir)
	}

	// A running authority keeps the old binary until it restarts.
	if pid := readPid(io.home); pid != 0 {
		do := *restart
		if !do && io.interactive && !*yes {
			do = confirm(io, fmt.Sprintf("The authority (pid %d) still runs %s. Restart it now on %s?", pid, Version, tag), false)
		}
		if do {
			if err := io.restart(newRux); err != nil {
				return failf("restarting the authority: %v. Restart it with: rux authority stop && rux authority start", err)
			}
			say("Restarted the authority on %s.", tag)
		} else {
			say("The authority (pid %d) still runs %s. Restart it to use %s:\n  rux authority stop && rux authority start", pid, Version, tag)
		}
	}
	for _, line := range behind {
		say("%s", line)
	}
	return 0
}

func methodName(m selfupdate.Method) string {
	switch m {
	case selfupdate.MethodHomebrew:
		return "Homebrew"
	case selfupdate.MethodArchive:
		return "a release archive"
	}
	return "a development build"
}

// packBehind lists the pack's other authorities that have an update, with the command each
// needs, run on its own host.
func packBehind(io updateIO) []string {
	if io.pack == nil {
		return nil
	}
	p, err := io.pack()
	if err != nil {
		return nil
	}
	var out []string
	for _, a := range p.Authorities {
		u := a.Host.Update
		if a.Local || u == nil || !u.Available {
			continue
		}
		if len(out) == 0 {
			out = append(out, "Other authorities in the pack with an update (run on each one's host):")
		}
		out = append(out, fmt.Sprintf("  %-14s %s → %s   %s", a.Name, u.Current, u.Latest, u.Command))
	}
	return out
}

func confirm(io updateIO, q string, def bool) bool {
	hint := "[y/N]"
	if def {
		hint = "[Y/n]"
	}
	fmt.Fprintf(io.out, "%s %s ", q, hint)
	line, _ := bufio.NewReader(io.in).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "":
		return def
	case "y", "yes":
		return true
	}
	return false
}
