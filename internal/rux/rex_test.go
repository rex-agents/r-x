package rux

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/rexbridge"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

func isolateRex(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("REX_CONFIG", "")
	t.Setenv("PATH", "") // no rex to reload, no rux on PATH
	return dir
}

// TestEveryRuxCommandHasARexSpec walks the command registry: every command, hidden and
// deprecated ones too, needs a RuxSpecs entry, which may be a Skip (it covers the command's
// subcommands). A group is covered by its subcommands' entries.
func TestEveryRuxCommandHasARexSpec(t *testing.T) {
	isolateRex(t)
	var walk func(c *command, path []string, skipped bool)
	n := 0
	walk = func(c *command, path []string, skipped bool) {
		for _, s := range c.subs {
			p := append(append([]string{}, path...), s.name)
			key := strings.Join(p, " ")
			spec, ok := rexbridge.RuxSpecs[key]
			n++
			if !ok && !skipped && len(s.subs) == 0 {
				t.Errorf("rux %s has no Rex spec in rexbridge.RuxSpecs (bridge it, or mark it Skip)", key)
			}
			walk(s, p, skipped || (ok && spec.Skip))
		}
	}
	walk(rootCmd, nil, false)
	if n < 40 {
		t.Fatalf("walked only %d commands", n)
	}
	for key := range rexbridge.RuxSpecs {
		if lookupCommand(strings.Fields(key)...) == nil {
			t.Errorf("RuxSpecs has %q, which isn't a rux command", key)
		}
	}
	if missing := rexbridge.Missing(ruxBridgeTree(), rexbridge.RuxSpecs); len(missing) > 0 {
		t.Errorf("bridged rux commands without a spec: %v", missing)
	}
	lua := RuxBridgeLua()
	for _, name := range []string{`"rux_open"`, `"rux_open_view"`, `"rux_open_native"`, `"rux_open_lead"`, `"rux_open_manager"`,
		`"rux_open_thread"`, `"rux_tui"`, `"rux_authority_status"`, `"rux_project_zone"`,
		`"rux_thread_ls"`, `"rux_thread_start"`, `"rux_claude"`, `"rux_theme_use"`, `"rux_authority_logs"`} {
		if !strings.Contains(lua, name) {
			t.Errorf("no action %s", name)
		}
	}
	for _, gone := range []string{`"rux_runner"`, `"rux_rex_install"`, `"rux_share"`, `"rux___attach"`, `"rux_agent_spawn"`,
		`"rux_serve"`, `"rux_lead"`, `"rux_thread_open"`, `"rux_quorum_join"`, `"rux_agent"`,
		`"rux_open_subagent"`, `"rux_theme_presets"`, `"rux_version"`, `"rux_authority_tree"`, `"rux_push_devices"`} {
		if strings.Contains(lua, gone) {
			t.Errorf("action %s shouldn't exist", gone)
		}
	}
	if !strings.Contains(lua, `BIN.rux, "agent", "--list", "--json"`) || !strings.Contains(lua, `BIN.rux, "agent", tostring(id)`) {
		t.Error("the pickers don't run rux agent")
	}
	if !strings.Contains(lua, `["simple"] = "boolean?"`) {
		t.Error("rux_tui has no simple flag")
	}
	if strings.Count(lua, `name = name, title = title`) != 1 || strings.Count(lua, "open_action(\"rux_open") != 6 {
		t.Error("the agent pickers are missing or doubled")
	}
}

// TestRuxActionsDeclareTheirFlags checks the specs for flags the registry doesn't declare or
// parses by hand, switches that are on by default, the thread pickers and confirmations.
func TestRuxActionsDeclareTheirFlags(t *testing.T) {
	isolateRex(t)
	lua := RuxBridgeLua()
	section := func(name string) string {
		i := strings.Index(lua, `name        = "`+name+`"`)
		if i < 0 {
			t.Fatalf("no action %s", name)
		}
		return lua[i : i+strings.Index(lua[i:], "\n}\n")]
	}
	for _, c := range []struct{ action, want string }{
		{"rux_claude", `["lead"] = "boolean?"`},
		{"rux_codex", `["project"] = "string?"`},
		{"rux_project_zone", `["clear"] = "boolean?"`},
		{"rux_project_accounts", `["clear"] = "boolean?"`},
		{"rux_authority_logs", `extra = { "--follow" }`},
		{"rux_thread_archive", `picker = "thread"`},
		{"rux_thread_archive", `confirm = "Archive this thread?`},
		{"rux_thread_usage", `picker = "thread"`},
		{"rux_authority_start", `flag = "review", type = "boolean", default_true = true`},
	} {
		if !strings.Contains(section(c.action), c.want) {
			t.Errorf("%s lacks %s:\n%s", c.action, c.want, section(c.action))
		}
	}
	if strings.Contains(section("rux_authority_start"), `["foreground"]`) {
		t.Error("rux_authority_start offers --foreground, which never returns")
	}
}

func TestRexThemeChoicesAreThePresets(t *testing.T) {
	var names []string
	for _, p := range authapi.ThemePresets {
		names = append(names, p.Name)
	}
	if got := rexbridge.ThemePresets(); strings.Join(got, ",") != strings.Join(names, ",") {
		t.Errorf("rux_theme_use offers %v, the presets are %v", got, names)
	}
}

func TestRuxRexInstallEditsInitOnceBesideRox(t *testing.T) {
	isolateRex(t)
	init := rexbridge.InitPath()
	os.MkdirAll(filepath.Dir(init), 0o755)
	os.WriteFile(init, []byte(`require("rox") -- rox and rix as Rex actions; managed by rox-rex install`), 0o644)
	for i := 0; i < 2; i++ {
		if err := installRexBridge(false); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(init)
	if strings.Count(string(data), `require("rux")`) != 1 || !strings.HasPrefix(string(data), `require("rox")`) {
		t.Errorf("init.lua:\n%s", data)
	}
	lua, _ := os.ReadFile(rexbridge.ModulePath("rux"))
	if !strings.Contains(string(lua), `rux = "`) || !strings.Contains(string(lua), "local function bridge(") {
		t.Errorf("rux.lua lacks the runtime:\n%.400s", lua)
	}
	if err := rexbridge.RemoveModule("rux"); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(init)
	if strings.Contains(string(data), `require("rux")`) || !strings.Contains(string(data), `require("rox")`) || rexbridge.Installed("rux") {
		t.Errorf("uninstall left:\n%s", data)
	}
}
