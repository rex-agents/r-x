package roxrex

import (
	"os"
	"path/filepath"

	"github.com/rex-agents/r-x/internal/rexbridge"
	"github.com/rex-agents/r-x/internal/rix"
	"github.com/rex-agents/r-x/internal/rox"
	"github.com/rex-agents/r-x/internal/selfupdate"
	"github.com/rex-agents/r-x/internal/sys"
	"github.com/rex-agents/r-x/internal/ui"
)

const rexModule = "rox"

// requireLine is what init.lua needs to load the bridge.
const requireLine = `require("rox") -- rox and rix as Rex actions; managed by rox-rex install`

func rexConfigDir() string { return rexbridge.ConfigDir() }

func rexInit() string { return rexbridge.InitPath() }

// binaryFor finds a program on PATH, as PATH names it (Homebrew's links outlive upgrades; the
// versioned files they point to don't), or else beside this one.
func binaryFor(name string) string {
	if p, err := sys.R.LookPath(name); err == nil {
		return rexbridge.StablePath(p)
	}
	if self, err := os.Executable(); err == nil {
		if sibling := filepath.Join(filepath.Dir(sys.Resolve(self)), name); sys.IsFile(sibling) {
			return sibling
		}
	}
	return ""
}

// bridgePrograms are rox and rix with the paths the Rex server should run, since its PATH may lack them.
func bridgePrograms(version string) []rexbridge.Program {
	roxRoot := rox.RootCommand(version, &selfupdate.Updater{Program: "rox", Version: version})
	rexbridge.AnnotateTree(roxRoot, rexbridge.RoxSpecs)
	rixRoot := rix.RootCommand(version, &selfupdate.Updater{Program: "rix", Version: version})
	rexbridge.AnnotateTree(rixRoot, rexbridge.RixSpecs)
	if p, err := sys.R.LookPath("rex"); err == nil {
		rexbridge.RexBin = rexbridge.StablePath(p)
	}
	return []rexbridge.Program{
		{Name: "rox", Bin: binaryFor("rox"), Category: "Rox", Root: roxRoot},
		{Name: "rix", Bin: binaryFor("rix"), Category: "Rix", Root: rixRoot},
	}
}

// BridgeLua is the generated Lua module.
func BridgeLua(version string) string {
	programs := bridgePrograms(version)
	return rexbridge.Lua(programs, rexbridge.Actions(programs))
}

// InstallBridge writes rox.lua beside init.lua, requires it there, and reloads Rex.
func InstallBridge(version string, reload bool) error {
	ui.Header("install", "")
	programs := bridgePrograms(version)
	actions := rexbridge.Actions(programs)
	counts := map[string]int{}
	for _, a := range actions {
		counts[a.Program]++
	}
	ui.Done("Wrote %d rox and %d rix actions to %s", counts["rox"]+rexbridge.ExtraActions("rox"), counts["rix"]+rexbridge.ExtraActions("rix"), ui.Code(rexbridge.ModulePath(rexModule)))
	if programs[0].Bin == "" {
		ui.Warn("rox isn't on PATH, so its actions fail until it is. Rerun rox-rex install after installing it")
	}
	if programs[1].Bin == "" {
		ui.Warn("rix isn't on PATH, so its actions fail until it is. Rerun rox-rex install after installing it")
	}
	if _, err := rexbridge.WriteModule(rexModule, requireLine, rexbridge.Lua(programs, actions)); err != nil {
		return err
	}
	if !reload {
		ui.Hint("Run " + ui.Code("rex config reload") + " to load the actions")
		return nil
	}
	return rexbridge.Reload()
}

// UninstallBridge removes rox.lua and its require line.
func UninstallBridge() error { return rexbridge.RemoveModule(rexModule) }

// BridgeInstalled reports whether rox-rex install put the actions in place.
func BridgeInstalled() bool { return rexbridge.Installed(rexModule) }

// RefreshBridge rewrites installed actions after an update, so they match the new commands
// and binary paths, and reloads Rex. It never installs them where they weren't.
func RefreshBridge(version string) {
	if !BridgeInstalled() {
		return
	}
	programs := bridgePrograms(version)
	rexbridge.RefreshModule(rexModule, rexbridge.Lua(programs, rexbridge.Actions(programs)))
}
