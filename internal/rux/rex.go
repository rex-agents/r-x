package rux

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rex-agents/r-x/internal/rexbridge"
	"github.com/rex-agents/r-x/internal/sys"
	"github.com/rex-agents/r-x/internal/ui"
)

// rux rex install writes rux.lua beside Rex's init.lua and loads it from there, as rox-rex
// install does for rox and rix: Rex actions for rux's commands, and pickers that open any rux
// agent in a Rex pane (a split running rux agent). It's rux's own command rather than part of rox-rex because
// the actions run rux and change with it: rux has to know where it's installed, and rewrites
// them when it updates. rox-rex keeps to rox's hooks, and either can be installed alone.

const ruxRexModule = "rux"

const ruxRequireLine = `require("rux") -- rux agents in Rex panes, and rux as Rex actions; managed by rux rex install`

// ruxBridgeTree is rux's command registry (cli.go) as cobra commands, for the bridge: those
// with a RuxSpecs entry become actions, with their flags.
func ruxBridgeTree() *cobra.Command {
	root := &cobra.Command{Use: "rux"}
	var walk func(c *command, into *cobra.Command, path []string)
	walk = func(c *command, into *cobra.Command, path []string) {
		for _, s := range c.subs {
			p := append(append([]string{}, path...), s.name)
			spec, ok := rexbridge.RuxSpecs[strings.Join(p, " ")]
			if ok && spec.Skip {
				continue
			}
			cc := &cobra.Command{Use: s.name, Short: s.summary}
			if ok { // a command with a spec becomes an action; the rest only hold subcommands
				cc.RunE = func(*cobra.Command, []string) error { return nil }
			}
			if s.flags != nil {
				fs := flag.NewFlagSet(s.name, flag.ContinueOnError)
				s.flags(fs)
				fs.VisitAll(func(f *flag.Flag) {
					if b, isBool := f.Value.(interface{ IsBoolFlag() bool }); isBool && b.IsBoolFlag() {
						// The default matters: a switch that's on (--review) is turned off with =false.
						cc.Flags().Bool(f.Name, f.DefValue == "true", f.Usage)
					} else {
						cc.Flags().String(f.Name, "", f.Usage)
					}
				})
			}
			walk(s, cc, p)
			if cc.Runnable() || cc.HasSubCommands() {
				into.AddCommand(cc)
			}
		}
	}
	walk(rootCmd, root, nil)
	rexbridge.AnnotateTree(root, rexbridge.RuxSpecs)
	return root
}

func ruxBridgePrograms() []rexbridge.Program {
	if p, err := sys.R.LookPath("rex"); err == nil {
		rexbridge.RexBin = rexbridge.StablePath(p)
	}
	return []rexbridge.Program{{Name: "rux", Bin: ruxBridgeBin(), Category: "Rux", Root: ruxBridgeTree()}}
}

// ruxBridgeBin is the rux the actions run: the one on PATH as PATH names it when that's this
// rux, since Homebrew's /opt/homebrew/bin/rux outlives an upgrade while the versioned file it
// points to doesn't; else this rux's own path.
func ruxBridgeBin() string {
	self := selfExe()
	if p, err := sys.R.LookPath("rux"); err == nil && sys.Resolve(p) == sys.Resolve(self) {
		return rexbridge.StablePath(p)
	}
	return self
}

// RuxBridgeLua is rux.lua.
func RuxBridgeLua() string {
	programs := ruxBridgePrograms()
	return rexbridge.LuaWith(rexbridge.RuxHeader, programs, rexbridge.Actions(programs))
}

// RefreshRexBridge rewrites rux.lua after an update, if it's installed.
func RefreshRexBridge() { rexbridge.RefreshModule(ruxRexModule, RuxBridgeLua()) }

const rexUsage = `Usage: rux rex install [--no-reload] | uninstall | lua

  install     write rux.lua beside Rex's init.lua, load it from there, and reload Rex
  uninstall   remove rux.lua and its line in init.lua
  lua         print rux.lua

The actions open any rux agent in a Rex pane (Rux: Open an Agent…), as rux shows it or in
its own harness, and run rux's commands. See docs/rux/rex.md.
`

func runRex(args []string) {
	ui.SetProgram("rux")
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, rexUsage)
		os.Exit(2)
	}
	var err error
	switch args[0] {
	case "install":
		if slices.Contains(args[1:], "--refresh") {
			// After an update (rux update runs it with the new rux): rewrite rux.lua if it's
			// installed, so the actions match the new commands.
			RefreshRexBridge()
			return
		}
		noReload := slices.Contains(args[1:], "--no-reload") || slices.Contains(args[1:], "-no-reload")
		err = installRexBridge(!noReload)
	case "uninstall":
		err = rexbridge.RemoveModule(ruxRexModule)
	case "lua":
		fmt.Print(RuxBridgeLua())
	case "-h", "--help", "help":
		fmt.Print(rexUsage)
	default:
		fmt.Fprint(os.Stderr, rexUsage)
		os.Exit(2)
	}
	if err != nil {
		ui.Failure(err)
		os.Exit(1)
	}
}

func installRexBridge(reload bool) error {
	ui.Header("rex install", "")
	programs := ruxBridgePrograms()
	actions := rexbridge.Actions(programs)
	module, err := rexbridge.WriteModule(ruxRexModule, ruxRequireLine, rexbridge.LuaWith(rexbridge.RuxHeader, programs, actions))
	if err != nil {
		return err
	}
	// rux agent's one spec is the six agent pickers.
	ui.Done("Wrote %d rux actions, 6 of them agent pickers, to %s", len(actions)+5, ui.Code(module))
	if filepath.Base(programs[0].Bin) != "rux" {
		ui.Warn("The actions run %s; install rux on PATH and rerun rux rex install if that moves", programs[0].Bin)
	}
	if !reload {
		ui.Hint("Run " + ui.Code("rex config reload") + " to load the actions")
		return nil
	}
	return rexbridge.Reload()
}
