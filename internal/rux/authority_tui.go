package rux

import (
	"fmt"
	"golang.org/x/term"
	"io/fs"
	"os"
	"strings"

	"github.com/rex-agents/r-x/internal/rux/tuinext"
)

// runTUI is bare rux (and rux tui ARGS): make sure the local authority runs, then draw the web
// app's workspaces in the terminal (internal/rux/tuinext). It's only a client of the authority's
// HTTP API.
func runTUI(args []string) {
	var o tuinext.Options
	list := false
	create, prompt := "", ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--list":
			list = true
		case a == "--workspace" || a == "-w":
			if i++; i >= len(args) {
				usageExit(usageLine("tui"))
			}
			o.Workspace = args[i]
		case a == "--new":
			if i++; i >= len(args) {
				usageExit(usageLine("tui"))
			}
			create = args[i]
			prompt = strings.Join(args[i+1:], " ") // the rest describes it
			i = len(args)
		case a == "--file" || a == "-f":
			if i++; i >= len(args) {
				usageExit(usageLine("tui"))
			}
			o.File = args[i]
		case a == "--paint":
			o.Paint = true
		case a == "-h" || a == "--help":
			fmt.Println(usageLine("tui"))
			return
		case strings.HasPrefix(a, "-"):
			usageExit(usageLine("tui"))
		case strings.HasPrefix(a, "/"): // a route of the workspace: rux ws Messages /t/97/files
			o.Route = a
		default:
			o.Workspace = strings.TrimSpace(strings.Join([]string{o.Workspace, a}, " "))
		}
	}
	// Bare rux opens on the void, the lead's home.
	o.Void = o.Workspace == "" && o.File == "" && o.Route == ""
	url, err := ensureAuthority() // live blocks need it, even for a workspace from a file
	if err != nil {
		fmt.Fprintf(os.Stderr, "rux: %v\n", err)
		os.Exit(1)
	}
	o.Guide, _ = fs.ReadFile(webFS, "web/next/guide.json")
	if create != "" {
		if prompt != "" {
			fmt.Fprintf(os.Stderr, "Asking the composer to design %s…\n", create)
		}
		cols, rows := termSize()
		text, err := tuinext.Create(url, create, prompt, cols, rows)
		if err != nil {
			fmt.Fprintf(os.Stderr, "rux: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(text)
		fmt.Printf("Open it: rux ws %s\n", create)
		return
	}
	if list {
		names, err := tuinext.List(url, o.File)
		if err != nil {
			fmt.Fprintf(os.Stderr, "rux: %v\n", err)
			os.Exit(1)
		}
		for _, n := range names {
			fmt.Println(n)
		}
		return
	}
	runNextTUI(url, o)
}

// runNextTUI opens the terminal UI on the authority at url (o.Guide filled in here).
func runNextTUI(url string, o tuinext.Options) {
	if o.Guide == nil {
		o.Guide, _ = fs.ReadFile(webFS, "web/next/guide.json")
	}
	if err := tuinext.Run(url, o); err != nil {
		fmt.Fprintf(os.Stderr, "rux: %v\n", err)
		os.Exit(1)
	}
}

// termSize is the terminal's size, for the composer (80×24 when it isn't a terminal).
func termSize() (int, int) {
	if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
		return w, h
	}
	return 80, 24
}

// runWS is rux ws: named workspaces as apps. rux ws lists them, rux ws NAME opens one on its
// own, rux ws new NAME [DESCRIPTION] makes one (the composer designs it from the description).
func runWS(args []string) {
	switch {
	case len(args) == 0 || args[0] == "ls" || args[0] == "list":
		runTUI(append([]string{"--list"}, args[min(len(args), 1):]...))
	case args[0] == "new":
		if len(args) < 2 {
			usageExit(usageLine("ws"))
		}
		runTUI(append([]string{"--new"}, args[1:]...))
	default:
		runTUI(args)
	}
}
