package rux

import (
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/rex-agents/r-x/internal/rux/authtui"
	"github.com/rex-agents/r-x/internal/rux/tuinext"
)

// runAuthorityTUI is bare `rux`: make sure the local authority runs, then open the authority
// TUI on it. The TUI is only a client of the authority's HTTP API.
func runAuthorityTUI() {
	url, err := ensureAuthority()
	if err != nil {
		fmt.Fprintf(os.Stderr, "rux: %v\n", err)
		os.Exit(1)
	}
	if err := authtui.Run(url, authtui.Options{Logo: trexLogo, Mascot: mascotLogo, Self: selfExe()}); err != nil {
		fmt.Fprintf(os.Stderr, "rux: %v\n", err)
		os.Exit(1)
	}
}

// runNextTUI is rux tui-next (rux --next): the authority's /next workspaces drawn in the
// terminal (internal/rux/tuinext), on the same API as bare rux.
func runNextTUI(args []string) {
	var o tuinext.Options
	list := false
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--list":
			list = true
		case a == "--file" || a == "-f":
			if i++; i >= len(args) {
				usageExit(usageLine("tui-next"))
			}
			o.File = args[i]
		case a == "--paint":
			o.Paint = true
		case a == "-h" || a == "--help":
			fmt.Println(usageLine("tui-next"))
			return
		case strings.HasPrefix(a, "-"):
			usageExit(usageLine("tui-next"))
		default:
			o.Workspace = strings.TrimSpace(strings.Join([]string{o.Workspace, a}, " "))
		}
	}
	url, err := ensureAuthority() // live blocks need it, even for a workspace from a file
	if err != nil {
		fmt.Fprintf(os.Stderr, "rux: %v\n", err)
		os.Exit(1)
	}
	o.Guide, _ = fs.ReadFile(webFS, "web/next/guide.json")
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
	if err := tuinext.Run(url, o); err != nil {
		fmt.Fprintf(os.Stderr, "rux: %v\n", err)
		os.Exit(1)
	}
}
