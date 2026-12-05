package rux

import (
	"fmt"
	"io/fs"
	"os"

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
func runNextTUI() {
	url, err := ensureAuthority()
	if err != nil {
		fmt.Fprintf(os.Stderr, "rux: %v\n", err)
		os.Exit(1)
	}
	guide, _ := fs.ReadFile(webFS, "web/next/guide.json")
	if err := tuinext.Run(url, tuinext.Options{Guide: guide}); err != nil {
		fmt.Fprintf(os.Stderr, "rux: %v\n", err)
		os.Exit(1)
	}
}
