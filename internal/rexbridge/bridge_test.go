package rexbridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func tree() *cobra.Command {
	root := &cobra.Command{Use: "rox"}
	up := &cobra.Command{Use: "up", Short: "start a guest", RunE: func(*cobra.Command, []string) error { return nil }}
	up.Flags().Bool("local", false, "copy the checkout")
	up.Flags().StringArray("git-key", nil, "key")
	up.Flags().Int("cpus", 0, "cpus")
	up.Flags().String("secret", "", "")
	_ = up.Flags().MarkHidden("secret")
	funnel := &cobra.Command{Use: "funnel"}
	add := &cobra.Command{Use: "add", RunE: func(*cobra.Command, []string) error { return nil }}
	funnel.AddCommand(add)
	root.AddCommand(up, funnel, &cobra.Command{Use: "hidden", Hidden: true, Run: func(*cobra.Command, []string) {}})
	return root
}

func TestActionsFollowTheCommands(t *testing.T) {
	root := tree()
	AnnotateTree(root, map[string]Spec{"up": {Args: "backend?,command*", Choices: map[string][]string{"backend": {"container"}}}, "funnel add": {Args: "name,port", Pick: "name", Mode: "text"}})
	actions := Actions([]Program{{Name: "rox", Category: "Rox", Root: root}})
	byName := map[string]Action{}
	for _, a := range actions {
		byName[a.Name] = a
	}
	up, funnel := byName["rox_up"], byName["rox_funnel_add"]
	if len(actions) != 2 || up.Name == "" || funnel.Name == "" {
		t.Fatalf("actions %+v", actions)
	}
	flags := map[string]string{}
	for _, f := range up.Flags {
		flags[f.Name] = f.Type
	}
	if flags["local"] != "boolean" || flags["git_key"] != "array" || flags["cpus"] != "integer" || flags["secret"] != "" {
		t.Errorf("flags %v", flags)
	}
	if up.Mode != "terminal" || len(up.Positional) != 2 || !up.Positional[1].Many || !up.Positional[1].Optional {
		t.Errorf("up %+v", up)
	}
	if got := paletteTitle(funnel); got != "Rox: Funnel Add…" {
		t.Errorf("title %q", got)
	}
}

func TestLuaQuotesKeywordsAndStrings(t *testing.T) {
	root := tree()
	AnnotateTree(root, map[string]Spec{"up": {Title: `Say "hi"`}})
	programs := []Program{{Name: "rox", Bin: "/opt/rox", Category: "Rox", Root: root}}
	lua := Lua(programs, Actions(programs))
	for _, want := range []string{`["local"] = "boolean?"`, `title       = "Say \"hi\"…"`, `rox = "/opt/rox"`, `local function bridge(`} {
		if !strings.Contains(lua, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(lua, "\n    local = ") {
		t.Error("a Lua keyword is a bare key")
	}
}

func TestCustomActionReplacesGenerated(t *testing.T) {
	root := &cobra.Command{Use: "rox"}
	root.AddCommand(&cobra.Command{Use: "add-remote-host", RunE: func(*cobra.Command, []string) error { return nil }})
	AnnotateTree(root, map[string]Spec{"add-remote-host": {Args: "name", Pick: "name", Custom: "add_remote_host"}})
	programs := []Program{{Name: "rox", Category: "Rox", Root: root}}
	lua := Lua(programs, Actions(programs))
	if strings.Count(lua, `name        = "rox_add_remote_host"`) != 1 || !strings.Contains(lua, `rex.client.queue, "client.host.add"`) {
		t.Errorf("custom action missing or doubled:\n%s", lua)
	}
}

// TestSpecsShapeTheActions covers what the specs add to a command: confirmations, the thread
// picker, fixed extra arguments, hidden flags, declared flags, switches that are on by default,
// and hidden commands that a custom action stands for.
func TestSpecsShapeTheActions(t *testing.T) {
	root := tree()
	logs := &cobra.Command{Use: "logs", RunE: func(*cobra.Command, []string) error { return nil }}
	logs.Flags().Bool("foreground", false, "never returns")
	logs.Flags().Bool("json", false, "")
	logs.Flags().Bool("review", true, "on by default")
	root.AddCommand(logs, &cobra.Command{Use: "secret-host", Hidden: true, RunE: func(*cobra.Command, []string) error { return nil }})
	AnnotateTree(root, map[string]Spec{
		"up":          {Confirm: "Really?", Flags: []string{"project", "lead:bool"}},
		"funnel add":  {Args: "thread", Pick: "thread", Picker: "thread"},
		"logs":        {Extra: []string{"--follow"}, Hide: []string{"foreground"}, Mode: "json"},
		"secret-host": {Custom: "add_remote_host"},
	})
	programs := []Program{{Name: "rox", Category: "Rox", Root: root}}
	actions := Actions(programs)
	byName := map[string]Action{}
	for _, a := range actions {
		byName[a.Name] = a
	}
	up, funnel, logsAction := byName["rox_up"], byName["rox_funnel_add"], byName["rox_logs"]
	if up.Confirm != "Really?" || funnel.Picker != "thread" || up.Picker != "guest" {
		t.Errorf("confirm %q, pickers %q %q", up.Confirm, funnel.Picker, up.Picker)
	}
	flags := map[string]Arg{}
	for _, f := range append(up.Flags, logsAction.Flags...) {
		flags[f.Name] = f
	}
	if flags["project"].Type != "string" || flags["lead"].Type != "boolean" {
		t.Errorf("declared flags %+v", flags)
	}
	if _, ok := flags["foreground"]; ok {
		t.Error("a hidden flag is offered")
	}
	if _, ok := flags["json"]; ok {
		t.Error("a json action offers --json, which it always passes")
	}
	if !flags["review"].DefaultTrue || flags["lead"].DefaultTrue {
		t.Errorf("defaults %+v", flags)
	}
	if strings.Join(logsAction.Extra, " ") != "--follow" {
		t.Errorf("extra %v", logsAction.Extra)
	}
	if byName["rox_secret_host"].Name == "" {
		t.Error("a hidden command with a custom action isn't generated")
	}
	if byName["rox_hidden"].Name != "" {
		t.Error("a hidden command is generated")
	}
	lua := Lua(programs, actions)
	for _, want := range []string{`confirm = "Really?"`, `picker = "thread"`, `extra = { "--follow" }`,
		`flag = "review", type = "boolean", default_true = true`, `"--" .. f.flag .. "=false"`, `id = DEFAULT`} {
		if !strings.Contains(lua, want) {
			t.Errorf("Lua lacks %s", want)
		}
	}
}

// TestRuntimeUsesWhatRexProvides pins the runtime to Rex's API: the pane's directory from the
// block's process, a session when there's no pane, splits that stay open, stderr kept, and
// the URL opened by the app.
func TestRuntimeUsesWhatRexProvides(t *testing.T) {
	programs := []Program{{Name: "rox", Category: "Rox", Root: tree()}}
	lua := Lua(programs, Actions(programs))
	for _, want := range []string{
		`rex.call, "block.method", { session_id = ctx.session_id, block_id = ctx.block_id, method = "process" }`,
		`p.foreground.cwd`,
		`rex.call("session.create"`,
		`on_completion = false`,
		`return r.stdout, r.stderr or ""`,
		`name        = "rox_open_port"`,
		`"client.url.open"`,
	} {
		if !strings.Contains(lua, want) {
			t.Errorf("runtime lacks %s", want)
		}
	}
	if strings.Contains(lua, "terminal.pwd") {
		t.Error("the runtime reads a pane directory Rex doesn't provide")
	}
}

func TestStablePathKeepsLinks(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "Cellar", "rux")
	os.MkdirAll(filepath.Dir(target), 0o755)
	os.WriteFile(target, []byte("#!/bin/sh\n"), 0o755)
	link := filepath.Join(dir, "rux")
	if err := os.Symlink(target, link); err != nil {
		t.Skip(err)
	}
	if got := StablePath(link); got != link {
		t.Errorf("StablePath(%s) = %s", link, got)
	}
}

func TestExtraActionsAreCounted(t *testing.T) {
	if ExtraActions("rox") != 1 || ExtraActions("rix") != 0 {
		t.Errorf("extra actions: rox %d, rix %d", ExtraActions("rox"), ExtraActions("rix"))
	}
}
