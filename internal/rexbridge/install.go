package rexbridge

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/sys"
	"github.com/rex-agents/r-x/internal/ui"
)

// A module is a generated Lua file beside Rex's init.lua (rox.lua for rox and rix, rux.lua for
// rux), loaded by a require line in init.lua that names who manages it.

// ConfigDir is Rex's config directory: REX_CONFIG's, else ~/.config/rex.
func ConfigDir() string {
	if p := os.Getenv("REX_CONFIG"); p != "" {
		return filepath.Dir(sys.Expand(p))
	}
	return filepath.Join(sys.XDG("XDG_CONFIG_HOME", ".config"), "rex")
}

// InitPath is Rex's init.lua.
func InitPath() string {
	if p := os.Getenv("REX_CONFIG"); p != "" {
		return sys.Expand(p)
	}
	return filepath.Join(ConfigDir(), "init.lua")
}

// StablePath is a program's path as PATH names it, made absolute but with symlinks kept, for
// the modules to run. Homebrew links /opt/homebrew/bin/rux to a versioned file that an upgrade
// removes; the link stays.
func StablePath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// ModulePath is where module name's Lua goes.
func ModulePath(name string) string { return filepath.Join(ConfigDir(), name+".lua") }

// Installed reports whether module name is in place.
func Installed(name string) bool { return sys.IsFile(ModulePath(name)) }

func requireOf(name string) string { return `require("` + name + `")` }

// WriteModule writes module name and loads it from init.lua with line, once. It returns the
// module's path.
func WriteModule(name, line, lua string) (string, error) {
	module := ModulePath(name)
	if err := sys.WriteAtomic(module, []byte(lua), 0o644, false); err != nil {
		return "", err
	}
	init := InitPath()
	data, err := os.ReadFile(init)
	if err != nil && !os.IsNotExist(err) {
		return module, err
	}
	if strings.Contains(string(data), requireOf(name)) {
		ui.Skip("%s already loads it", init)
		return module, nil
	}
	text := string(data)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	text += "\n" + line + "\n"
	if err := sys.WriteAtomic(init, []byte(text), 0o644, true); err != nil {
		return module, err
	}
	ui.Done("Loaded it from %s", ui.Code(init))
	return module, nil
}

// RemoveModule removes module name and its require line.
func RemoveModule(name string) error {
	module := ModulePath(name)
	if err := os.Remove(module); err == nil {
		ui.Done("Removed %s", ui.Code(module))
	}
	init := InitPath()
	data, err := os.ReadFile(init)
	if err == nil && strings.Contains(string(data), requireOf(name)) {
		var kept []string
		for _, line := range strings.Split(string(data), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), requireOf(name)) {
				kept = append(kept, line)
			}
		}
		if err := sys.WriteAtomic(init, []byte(strings.Join(kept, "\n")), 0o644, true); err != nil {
			return err
		}
		ui.Done("Stopped loading it from %s", ui.Code(init))
	}
	ui.Hint("Run " + ui.Code("rex config reload") + " to unload the actions")
	return nil
}

// Reload checks Rex's config and reloads it.
func Reload() error {
	return ui.Run("Reloading Rex's config", "Reloaded Rex's config", func(*ui.Step) error {
		if result, err := sys.Try(sys.Cmd{Argv: []string{"rex", "config", "check"}, Timeout: 30 * time.Second}); err == nil && result.Code != 0 {
			return &sys.ExitError{Argv: []string{"rex"}, Result: result, Message: "rex config check found a problem, so Rex wasn't reloaded"}
		}
		_, err := sys.Run(sys.Cmd{Argv: []string{"rex", "config", "reload"}, Timeout: 30 * time.Second})
		return err
	})
}

// RefreshModule rewrites an installed module whose Lua changed, after an update, and reloads
// Rex. It never installs one that isn't there.
func RefreshModule(name, lua string) {
	if !Installed(name) {
		return
	}
	module := ModulePath(name)
	if current, err := os.ReadFile(module); err == nil && string(current) == lua {
		return
	}
	if err := sys.WriteAtomic(module, []byte(lua), 0o644, false); err != nil {
		ui.Warn("Could not update the Rex actions in %s: %v", module, err)
		return
	}
	if _, err := sys.Run(sys.Cmd{Argv: []string{"rex", "config", "reload"}, Timeout: 30 * time.Second}); err != nil {
		ui.Done("Updated the Rex actions %s", ui.Muted("· run rex config reload to load them"))
		return
	}
	ui.Done("Updated the Rex actions and reloaded Rex")
}
