// Package rexbridge makes every rox and rix command a Rex action, so the Rex command
// palette, key bindings and rex do can drive them.
//
// It generates a Lua module from the commands' own definitions, so the actions never drift
// from the CLIs. Each command runs one of three ways:
//
//   - terminal: in a new terminal split beside the pane that asked, so rox's own progress
//     shows and any prompt, such as a secret, is typed there. Rex actions get 30 seconds,
//     so anything slow or interactive runs this way.
//   - json: with rex.exec, returning the command's JSON as the action's result.
//   - text: with rex.exec, returning what the command printed.
//
// Commands mark themselves with Annotate. Positional arguments become named action
// arguments; flags become typed optional ones, with dashes as underscores.
package rexbridge

import (
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Annotation keys a command can set.
const (
	keyArgs    = "rex.args"    // positional args: "name,project?,ports+"
	keyMode    = "rex.mode"    // terminal, json or text
	keyPick    = "rex.pick"    // positional arg filled from a guest picker
	keyChoices = "rex.choices" // "arg=a|b|c;other=x|y"
	keySkip    = "rex.skip"    // leave the command out
	keyTitle   = "rex.title"   // palette title
	keyCustom  = "rex.custom"  // a hand-written action replaces the generated one
	keyConfirm = "rex.confirm" // ask before running it from the palette or a key
	keyPicker  = "rex.picker"  // what the Pick argument picks: guest (default) or thread
	keyExtra   = "rex.extra"   // fixed arguments after the command's path, space-separated
	keyHide    = "rex.hide"    // flags left out of the action, comma-separated
)

// Spec describes how a command becomes an action.
type Spec struct {
	// Args are the positional arguments, in order. "?" marks optional, "+" one or more.
	Args string
	// Mode is terminal (the default), json or text.
	Mode string
	// Pick names the positional argument a guest picker fills when it's missing.
	Pick string
	// Choices list the values of positional arguments, for a picker.
	Choices map[string][]string
	// Title is the palette title, such as "Start a New Guest…".
	Title string
	// Skip leaves the command out.
	Skip bool
	// Custom names a hand-written action in customActions that replaces the generated one. A
	// hidden command (a compatibility alias) still gets its custom action.
	Custom string
	// Confirm is the question asked before running it from the palette or a key binding, for
	// commands that delete or expose something. rex do and the API don't ask.
	Confirm string
	// Picker is what Pick picks: "guest" (the default, from rox ls) or "thread" (from rux agent
	// --list).
	Picker string
	// Extra are fixed arguments after the command's path, such as --follow.
	Extra []string
	// Hide lists flags to leave out of the action, such as one that would block it.
	Hide []string
	// Flags declares flags the command parses by hand, so the action can pass them: "name" for
	// a string, "name:bool" for a switch.
	Flags []string
}

// Annotate records how cmd becomes an action.
func Annotate(cmd *cobra.Command, s Spec) *cobra.Command {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	set := func(k, v string) {
		if v != "" {
			cmd.Annotations[k] = v
		}
	}
	set(keyArgs, s.Args)
	set(keyMode, s.Mode)
	set(keyPick, s.Pick)
	set(keyTitle, s.Title)
	set(keyCustom, s.Custom)
	set(keyConfirm, s.Confirm)
	set(keyPicker, s.Picker)
	set(keyExtra, strings.Join(s.Extra, " "))
	set(keyHide, strings.Join(s.Hide, ","))
	for _, f := range s.Flags {
		name, kind, _ := strings.Cut(f, ":")
		if cmd.Flags().Lookup(name) != nil {
			continue
		}
		if kind == "bool" {
			cmd.Flags().Bool(name, false, "")
		} else {
			cmd.Flags().String(name, "", "")
		}
	}
	if s.Skip {
		cmd.Annotations[keySkip] = "1"
	}
	var parts []string
	for _, k := range sortedKeys(s.Choices) {
		parts = append(parts, k+"="+strings.Join(s.Choices[k], "|"))
	}
	set(keyChoices, strings.Join(parts, ";"))
	return cmd
}

// Program is one CLI to bridge.
type Program struct {
	Name     string // rox or rix
	Bin      string // absolute path, or "" to look it up on PATH
	Category string // palette group
	Root     *cobra.Command
}

// Action is one generated action.
type Action struct {
	Name, Title, Description, Category, Mode, Pick, Custom string
	Confirm, Picker                                        string
	Program                                                string
	Path                                                   []string
	Extra                                                  []string
	Positional                                             []Arg
	Flags                                                  []Arg
	Choices                                                map[string][]string
}

// Arg is a positional argument or a flag.
type Arg struct {
	Name     string // Lua name
	Flag     string // the flag, without dashes
	Type     string // string, integer, boolean or array
	Optional bool
	Many     bool
	Help     string
	// DefaultTrue marks a switch that's on unless turned off, so false is passed as --flag=false.
	DefaultTrue bool
}

// Actions walks the programs' commands into actions.
func Actions(programs []Program) []Action {
	var out []Action
	for _, p := range programs {
		var walk func(c *cobra.Command, path []string)
		walk = func(c *cobra.Command, path []string) {
			for _, sub := range c.Commands() {
				if sub.Name() == "help" || sub.Name() == "completion" || sub.Annotations[keySkip] != "" {
					continue
				}
				// A hidden command is left out, unless a hand-written action stands for it
				// (rox add-remote-host is a hidden alias, and Rox: Add a Guest to the Rex App).
				if sub.Hidden && sub.Annotations[keyCustom] == "" {
					continue
				}
				subPath := append(append([]string{}, path...), sub.Name())
				if sub.Runnable() {
					out = append(out, action(p, sub, subPath))
				}
				walk(sub, subPath)
			}
		}
		walk(p.Root, nil)
	}
	return out
}

func luaName(s string) string { return strings.ReplaceAll(s, "-", "_") }

func action(p Program, c *cobra.Command, path []string) Action {
	a := Action{
		Name:        luaName(p.Name + "_" + strings.Join(path, "_")),
		Description: c.Short,
		Category:    p.Category,
		Mode:        firstNonEmpty(c.Annotations[keyMode], "terminal"),
		Pick:        c.Annotations[keyPick],
		Custom:      c.Annotations[keyCustom],
		Confirm:     c.Annotations[keyConfirm],
		Picker:      firstNonEmpty(c.Annotations[keyPicker], "guest"),
		Program:     p.Name,
		Path:        path,
		Extra:       strings.Fields(c.Annotations[keyExtra]),
		Choices:     map[string][]string{},
	}
	hidden := map[string]bool{}
	for _, f := range strings.Split(c.Annotations[keyHide], ",") {
		hidden[strings.TrimSpace(f)] = true
	}
	a.Title = c.Annotations[keyTitle]
	if a.Title == "" {
		a.Title = p.Name + " " + strings.Join(path, " ")
	}
	for _, part := range strings.Split(c.Annotations[keyArgs], ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		arg := Arg{Type: "string"}
		switch {
		case strings.HasSuffix(part, "?"):
			arg.Optional, part = true, strings.TrimSuffix(part, "?")
		case strings.HasSuffix(part, "+"):
			arg.Many, arg.Type, part = true, "array", strings.TrimSuffix(part, "+")
		case strings.HasSuffix(part, "*"):
			arg.Many, arg.Optional, arg.Type, part = true, true, "array", strings.TrimSuffix(part, "*")
		}
		arg.Name = luaName(part)
		a.Positional = append(a.Positional, arg)
	}
	for _, spec := range strings.Split(c.Annotations[keyChoices], ";") {
		if name, values, ok := strings.Cut(spec, "="); ok {
			a.Choices[luaName(name)] = strings.Split(values, "|")
		}
	}
	taken := map[string]bool{}
	for _, arg := range a.Positional {
		taken[arg.Name] = true
	}
	c.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden || hidden[f.Name] || f.Name == "help" || f.Name == "verbose" || f.Name == "version" {
			return
		}
		// The mode adds --json itself; as an argument it would only print JSON as text.
		if f.Name == "json" && a.Mode == "json" {
			return
		}
		arg := Arg{Name: luaName(f.Name), Flag: f.Name, Optional: true, Help: f.Usage}
		switch f.Value.Type() {
		case "bool":
			arg.Type = "boolean"
			arg.DefaultTrue = f.DefValue == "true"
		case "int", "int64", "uint":
			arg.Type = "integer"
		case "stringArray", "stringSlice":
			arg.Type = "array"
		default:
			arg.Type = "string"
		}
		if taken[arg.Name] {
			arg.Name += "_flag"
		}
		a.Flags = append(a.Flags, arg)
	})
	return a
}

// Lua writes the module that defines rox's and rix's actions.
func Lua(programs []Program, actions []Action) string { return LuaWith(header, programs, actions) }

// LuaWith writes a module that defines the actions, under its own header comment.
func LuaWith(head string, programs []Program, actions []Action) string {
	var b strings.Builder
	b.WriteString(head)
	b.WriteString("local BIN = {\n")
	for _, p := range programs {
		fmt.Fprintf(&b, "  %s = %s,\n", p.Name, luaString(firstNonEmpty(p.Bin, p.Name)))
	}
	fmt.Fprintf(&b, "  rex = %s,\n", luaString(firstNonEmpty(RexBin, "rex")))
	b.WriteString("}\n\n")
	b.WriteString(runtime)
	b.WriteString("\n-- The actions, one per command.\n")
	for _, a := range actions {
		b.WriteString(actionLua(a))
	}
	for _, p := range programs {
		if extra, ok := extraActions[p.Name]; ok {
			b.WriteString("\n-- Actions that combine commands.\n")
			b.WriteString(extra)
		}
	}
	return b.String()
}

// extraActions are hand-written actions that no single command stands for, by program.
var extraActions = map[string]string{
	// The most common thing to do with a guest's port: see the dev server in a browser. rox
	// tunnel add keeps the tunnel after it returns, and the app opens the URL.
	"rox": `
rex.action{
  name        = "rox_open_port",
  title       = "Rox: Open a Guest Port in the Browser…",
  description = "Tunnel a port of a guest to this machine and open it in the browser.",
  category    = "Rox",
  keywords    = "rox open port browser tunnel dev server preview url localhost",
  args        = { ["name"] = "string?", ["port"] = "integer?" },
  run = function(ctx, args)
    local asking = interactive[ctx.origin or ""] == true
    local name = args.name
    if name == nil then
      if not asking then fail("rox_open_port needs name") end
      name = pick_guest(ctx, "Open a port of which guest?")
      if name == nil then return nil end
    end
    local port = args.port
    if port == nil then
      if not asking then fail("rox_open_port needs port") end
      local text, why = rex.ui.input{ title = "Which port of " .. name .. "?", placeholder = "3000", confirm = "Open" }
      if text == nil then
        if why == "cancelled" then return nil end
        fail(tostring(why))
      end
      port = tonumber(text)
      if port == nil then fail("Not a port: " .. text) end
    end
    local t = rex.json.decode((run_quick({ BIN.rox, "tunnel", "add", name, tostring(port), "--json" }, nil)))
    if t == nil or t["local"] == nil then fail("rox tunnel add didn't say which port it used here") end
    local url = "http://127.0.0.1:" .. tostring(t["local"])
    if asking then
      local queued = rex.client ~= nil and rex.client.queue ~= nil and pcall(rex.client.queue, "client.url.open", { url = url })
      if not queued then
        -- The app didn't take it: show the URL, which the terminal makes a link.
        open_block(ctx, "rox open port", { "printf", "%s\\n", name .. " port " .. tostring(port) .. ": " .. url }, nil)
      end
    end
    return { name = name, port = port, url = url }
  end,
}
`,
}

func actionLua(a Action) string {
	if body, ok := customActions[a.Custom]; ok {
		return body
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\nrex.action{\n  name        = %s,\n  title       = %s,\n  description = %s,\n  category    = %s,\n  keywords    = %s,\n",
		luaString(a.Name), luaString(paletteTitle(a)), luaString(a.Description), luaString(a.Category),
		luaString(strings.Join(append([]string{a.Program}, a.Path...), " ")+" guest workspace"))
	b.WriteString("  args        = {\n")
	for _, arg := range a.Positional {
		optional := arg.Optional || (a.Pick == arg.Name) || len(a.Choices[arg.Name]) > 0
		fmt.Fprintf(&b, "    [%s] = %s,\n", luaString(arg.Name), luaString(arg.Type+map[bool]string{true: "?", false: ""}[optional]))
	}
	for _, arg := range a.Flags {
		fmt.Fprintf(&b, "    [%s] = %s,\n", luaString(arg.Name), luaString(arg.Type+"?"))
	}
	b.WriteString("    [\"cwd_dir\"] = \"string?\",\n  },\n")
	b.WriteString("  run = function(ctx, args)\n    return bridge(ctx, args, {\n")
	fmt.Fprintf(&b, "      program = %s,\n      path = %s,\n      extra = %s,\n      mode = %s,\n      pick = %s,\n      picker = %s,\n      confirm = %s,\n",
		luaString(a.Program), luaList(a.Path), luaList(a.Extra), luaString(a.Mode), luaString(a.Pick), luaString(a.Picker), luaString(a.Confirm))
	b.WriteString("      positional = {\n")
	for _, arg := range a.Positional {
		fmt.Fprintf(&b, "        { name = %s, optional = %t, many = %t, choices = %s },\n",
			luaString(arg.Name), arg.Optional, arg.Many, luaList(a.Choices[arg.Name]))
	}
	b.WriteString("      },\n      flags = {\n")
	for _, arg := range a.Flags {
		fmt.Fprintf(&b, "        { name = %s, flag = %s, type = %s, default_true = %t },\n", luaString(arg.Name), luaString(arg.Flag), luaString(arg.Type), arg.DefaultTrue)
	}
	b.WriteString("      },\n    })\n  end,\n}\n")
	return b.String()
}

// paletteTitle reads well in the palette: "Rox: Up…" for a command that asks or opens a pane.
func paletteTitle(a Action) string {
	title := a.Title
	if strings.HasPrefix(title, a.Program+" ") {
		words := strings.Fields(strings.TrimPrefix(title, a.Program+" "))
		for i, w := range words {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
		title = strings.ToUpper(a.Program[:1]) + a.Program[1:] + ": " + strings.Join(words, " ")
	}
	if (a.Mode == "terminal" || a.Pick != "") && !strings.HasSuffix(title, "…") {
		title += "…"
	}
	return title
}

func luaString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	return `"` + r.Replace(s) + `"`
}

func luaList(items []string) string {
	if len(items) == 0 {
		return "{}"
	}
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = luaString(s)
	}
	return "{ " + strings.Join(quoted, ", ") + " }"
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

const header = `-- rox and rix as Rex actions. Generated by "rox-rex lua"; updates rewrite it, and
-- "rox-rex install" writes it again, so don't edit this file.
--
-- Most rox and rix commands are actions named PROGRAM_COMMAND, such as rox_up,
-- rox_funnel_add or rix_auth. Find them in the command palette under Rox and Rix,
-- bind them with rex.bind, or run them with rex do:
--
--   rex do rox_up backend=container
--   rex do rox_ls
--   rex do rox_shell name=rv-web-3f2a9c1b7d4e
--   rex do rix_status
--
-- Flags are arguments with dashes as underscores: rex do rox_up no_prebuild=true.
-- Repeatable flags and lists take JSON arrays: rex do rox_forward --args '{"name":"…","ports":["3000"]}'.
-- From the palette or a key, every action runs in a terminal split beside the pane, so
-- you see what the command prints. From rex do, slow or interactive commands open that
-- split too (a new session when there's no pane), and quick ones return their output.
-- cwd_dir sets the directory a command runs in; it defaults to the pane's.

`

// runtime is the Lua shared by every action.
const runtime = `local function trim(s) return (s or ""):gsub("%s+$", "") end

local function fail(msg) error(msg, 0) end

-- Commands get the rox the actions run, since a split's login shell may not have it on PATH.
local ENV = { ROX_BIN = BIN.rox }

-- The directory of the pane that asked, so rox and rux find the project checkout there: the
-- working directory of the program in the pane's terminal (Rex's block list has no directory).
local function pane_cwd(ctx)
  if ctx.block_id == nil or ctx.session_id == nil then return nil end
  local ok, p = pcall(rex.call, "block.method", { session_id = ctx.session_id, block_id = ctx.block_id, method = "process" })
  if ok and type(p) == "table" and type(p.foreground) == "table" and (p.foreground.cwd or "") ~= "" then
    return p.foreground.cwd
  end
  return nil
end

-- run_quick runs a command that answers within the 25 seconds an action gets, and returns
-- its stdout and stderr. rox and rix print their messages on stderr.
local function run_quick(argv, cwd)
  local env = { NO_COLOR = "1" }
  for k, v in pairs(ENV) do env[k] = v end
  local r, err = rex.exec(argv, { timeout = 25, cwd = cwd, env = env })
  if r == nil then fail(err) end
  if r.timed_out then fail(table.concat(argv, " ") .. " took too long for an action. Run it in a terminal.") end
  if not r.ok then
    local msg = trim(r.stderr) ~= "" and trim(r.stderr) or trim(r.stdout)
    fail(msg ~= "" and msg or (argv[1] .. " exited with status " .. tostring(r.code)))
  end
  return r.stdout, r.stderr or ""
end

-- open_block runs argv in a terminal: a split beside the pane that asked, a new window in its
-- session without one, or a new Rex session when there's no session at all (rex do from a plain
-- shell). The terminal stays open after the command ends, so its output can be read.
local function open_block(ctx, label, argv, cwd)
  local block = rex.layout.block{
    flavor  = "com.superlogical.terminal.shell",
    label   = label,
    options = { command = argv, cwd = cwd, env = ENV, exit = { on_completion = false } },
  }
  local result, err
  if ctx.block_id ~= nil then
    result, err = rex.session.new_split{ anchor_id = ctx.block_id, direction = "vertical", side = "after",
      ratio = 0.55, focus = true, layout = block }
  elseif ctx.session_id ~= nil then
    result, err = rex.session.new_window{ session_id = ctx.session_id, layout = block }
  else
    local created, why = rex.call("session.create", { label = label, initial_windows = { { layout = block } } })
    if created == nil then fail("Could not open a terminal for " .. label .. ": " .. tostring(why)) end
    local window = (created.initial_windows or {})[1] or {}
    rex.log("info", label .. " is running in a new Rex session, " .. tostring(created.session_id) .. ": open it from the Rex app, or rex attach.")
    return { session_id = created.session_id, block_id = window.block_ids and window.block_ids[1], command = argv }
  end
  if result == nil then fail("Could not open a terminal for " .. label .. ": " .. tostring(err)) end
  return { block_id = result.block_ids and result.block_ids[1], window_id = result.window_id, command = argv }
end

-- confirm asks before something that deletes or exposes; true to go ahead.
local function confirm(question, label)
  local id, why = rex.ui.pick{ title = question, items = {
    { id = "yes", title = label, subtitle = "go ahead" },
    { id = "no",  title = "Cancel" },
  } }
  if id == nil and why ~= "cancelled" then fail(question .. ": " .. tostring(why)) end
  return id == "yes"
end

-- Guests for the picker, from rox ls --json.
local function pick_guest(ctx, title)
  local out = run_quick({ BIN.rox, "ls", "--json", "--all-projects" }, nil)
  local list = rex.json.decode(out)
  local items = {}
  for _, g in ipairs((list and list.guests) or {}) do
    local where = { g.backend, g.phase }
    if g.projects and g.projects ~= "-" then table.insert(where, g.projects) end
    table.insert(items, { id = g.name, title = g.name, subtitle = table.concat(where, " · "), icon = "server",
      detail = g.tailnet ~= "" and g.tailnet or nil })
  end
  if #items == 0 then fail("No rox guests on this machine. Start one with rox up.") end
  local id, why = rex.ui.pick{ title = title, placeholder = "Filter guests", items = items }
  if id == nil then
    if why == "cancelled" then return nil end
    fail(title .. ": " .. tostring(why))
  end
  return id
end

-- Threads for the picker, from rux agent --list --json.
local function pick_thread(title)
  local out = run_quick({ BIN.rux, "agent", "--list", "--json" }, nil)
  local list = rex.json.decode(out)
  local items = {}
  for _, a in ipairs((list and list.agents) or {}) do
    if a.kind == "worker" then
      table.insert(items, { id = a.id, title = a.title or a.id,
        subtitle = table.concat({ a.project or "", a.status or "" }, " · "), icon = "terminal", detail = a.id })
    end
  end
  if #items == 0 then fail("No threads. Start one with Rux: Start a Thread.") end
  local id, why = rex.ui.pick{ title = title, placeholder = "Filter threads", items = items }
  if id == nil then
    if why == "cancelled" then return nil end
    fail(title .. ": " .. tostring(why))
  end
  return id
end

-- Rex needs every item to have an id, so "Default" (leave the argument out) has this one.
local DEFAULT = "__default"

local function pick_choice(title, choices, optional)
  local items = {}
  if optional then table.insert(items, { id = DEFAULT, title = "Default", subtitle = "let the command decide" }) end
  for _, c in ipairs(choices) do table.insert(items, { id = c, title = c }) end
  local id, why = rex.ui.pick{ title = title, items = items }
  if id == nil then
    if why == "cancelled" then return nil end
    fail(title .. ": " .. tostring(why))
  end
  return id
end

local interactive = { key = true, palette = true }

local function as_list(v)
  if v == nil then return {} end
  if type(v) == "table" then return v end
  return { tostring(v) }
end

-- bridge turns an action's arguments into a command line and runs it.
local function bridge(ctx, args, spec)
  local argv = { BIN[spec.program] }
  for _, word in ipairs(spec.path) do table.insert(argv, word) end
  for _, word in ipairs(spec.extra or {}) do table.insert(argv, word) end
  local asking = interactive[ctx.origin or ""] == true
  local label = spec.program .. " " .. table.concat(spec.path, " ")
  local rest = {}
  for _, p in ipairs(spec.positional) do
    local v = args[p.name]
    if v == nil and asking and spec.pick == p.name then
      if spec.picker == "thread" then
        v = pick_thread(label .. ": which thread?")
      else
        v = pick_guest(ctx, label .. ": which guest?")
      end
      if v == nil then return nil end
      if p.many then v = { v } end
    elseif v == nil and asking and #p.choices > 0 then
      v = pick_choice(label .. ": " .. p.name, p.choices, p.optional)
      if v == nil then return nil end
      if v == DEFAULT then v = nil end
    elseif v == nil and asking and not p.optional then
      local text, why = rex.ui.input{ title = label .. ": " .. p.name, placeholder = p.name, confirm = "Run " .. label }
      if text == nil then
        if why == "cancelled" then return nil end
        fail(tostring(why))
      end
      if p.many then
        v = {}
        for word in text:gmatch("%S+") do table.insert(v, word) end
      else
        v = text
      end
    end
    if v == nil and not p.optional then fail(label .. " needs " .. p.name) end
    if p.many then
      for _, item in ipairs(as_list(v)) do table.insert(rest, tostring(item)) end
    elseif v ~= nil and v ~= "" then
      table.insert(argv, tostring(v))
    end
  end
  for _, f in ipairs(spec.flags) do
    local v = args[f.name]
    if v ~= nil then
      if f.type == "boolean" then
        if v then
          table.insert(argv, "--" .. f.flag)
        elseif f.default_true then
          table.insert(argv, "--" .. f.flag .. "=false") -- a switch that's on unless turned off
        end
      elseif f.type == "array" then
        for _, item in ipairs(as_list(v)) do table.insert(argv, "--" .. f.flag .. "=" .. tostring(item)) end
      else
        table.insert(argv, "--" .. f.flag .. "=" .. tostring(v))
      end
    end
  end
  -- Variadic arguments go last; a command after -- is passed through as written.
  if #rest > 0 then
    local last = spec.positional[#spec.positional]
    if last and (last.name == "command") then table.insert(argv, "--") end
    for _, item in ipairs(rest) do table.insert(argv, item) end
  end

  if asking and spec.confirm ~= "" and not confirm(spec.confirm, label) then return nil end

  local cwd = args.cwd_dir or pane_cwd(ctx)
  -- From the palette or a key, quick commands run in a split too: the app doesn't show what an
  -- action returns, so their output (and rox's messages, on stderr) would never be seen.
  if spec.mode ~= "terminal" and not asking then
    if spec.mode == "json" then
      table.insert(argv, "--json")
      local out = run_quick(argv, cwd)
      local value, err = rex.json.decode(out)
      if value == nil then fail("Could not read " .. label .. "'s JSON: " .. tostring(err)) end
      return value
    end
    local out, errout = run_quick(argv, cwd)
    out = trim(out) ~= "" and trim(out) or trim(errout)
    if out == "" then return true end
    return { output = out }
  end
  return open_block(ctx, label, argv, cwd)
end
`

// RexBin is the rex the actions run to reach the app, since the server's PATH may lack it.
var RexBin = ""

// customActions are hand-written actions for commands that work better from inside Rex.
var customActions = map[string]string{
	// The Rex app keeps its own host list, and its Add Remote Host dialog takes no arguments,
	// so the action copies the guest's address and opens the dialog for it to be pasted.
	// From the app's palette or a key binding it queues the dialog on the app that asked,
	// which needs no Remote Control. From rex do there's no app to queue on, so it asks this
	// machine's app with rex -C, which the app refuses while Remote Control is off; the
	// action then says so, and the address is still on the clipboard.
	"add_remote_host": `
-- The connected Rex app on this machine, from rex client ls.
local function local_app()
  local r = rex.exec({ BIN.rex, "--autostart=false", "--timeout", "5s", "client", "ls", "--json" }, { timeout = 8 })
  if r == nil or not r.ok then return nil end
  local listing = rex.json.decode(r.stdout)
  for _, c in ipairs((listing and listing.clients) or {}) do
    local info, principal = c.info or {}, c.principal or {}
    if info.kind == "app" and c.connection_state == "connected" and principal.transport == "unix" then
      return { id = c.client_id, label = info.label or c.label or "" }
    end
  end
  return nil
end

-- Whether app is already connected to the Rex server at address.
local function app_connected(app, address)
  local r = rex.exec({ BIN.rex, "--autostart=false", "--timeout", "5s", "-S", address, "client", "ls", "--json" }, { timeout = 8 })
  if r == nil or not r.ok then return false end
  local listing = rex.json.decode(r.stdout)
  for _, c in ipairs((listing and listing.clients) or {}) do
    local info = c.info or {}
    if info.kind == "app" and c.connection_state == "connected" and (app.label == "" or info.label == app.label) then
      return true
    end
  end
  return false
end

rex.action{
  name        = "rox_add_remote_host",
  title       = "Rox: Add a Guest to the Rex App…",
  description = "Copy a guest's address and open Add Remote Host in this app, to paste it.",
  category    = "Rox",
  keywords    = "rox add remote host guest sidebar app connect tailnet",
  args        = { ["name"] = "string?" },
  run = function(ctx, args)
    local asking = interactive[ctx.origin or ""] == true
    local name = args.name
    if name == nil then
      if not asking then fail("rox_add_remote_host needs name") end
      name = pick_guest(ctx, "Add which guest to the Rex app?")
      if name == nil then return nil end
    end
    -- rox inspect finds guests on other Rex hosts too.
    local record, err = rex.json.decode((run_quick({ BIN.rox, "inspect", name, "--json" }, nil)))
    if record == nil then fail("Could not read " .. name .. ": " .. tostring(err)) end
    local address = record.tailnet
    local here_only = false
    if address == nil or address == "" then
      address, here_only = record.endpoint, true
    end
    if address == nil or address == "" or (here_only and address:sub(1, 7) ~= "unix://") then
      fail(name .. " isn't on the tailnet, so only its own host can reach it. Run rox add-remote-host " .. name .. " there")
    end

    local app = local_app()
    if app == nil then
      fail("Open the Rex app on this machine, then run this again. " .. name .. "'s address is " .. address)
    end
    if app_connected(app, address) then
      rex.log("info", name .. " is already in the Rex app.")
      return { name = name, address = address, already = true }
    end

    local copied = rex.exec({ "pbcopy" }, { stdin = address, timeout = 5 })
    copied = copied ~= nil and copied.ok
    local how = copied and ("Copied " .. address .. ". Paste it") or ("Enter " .. address)

    if asking then
      -- The app that asked performs this once the action returns.
      local queued, why = pcall(rex.client.queue, "client.host.add", {})
      if not queued then
        fail("Couldn't open Add Remote Host: " .. tostring(why) .. ". " .. how .. " into Add Remote Host yourself")
      end
    else
      local r = rex.exec({ BIN.rex, "--autostart=false", "--timeout", "8s", "-C", app.id, "do", "client.host.add" }, { timeout = 12 })
      if r == nil or not r.ok then
        local why = r and trim(r.stderr ~= "" and r.stderr or r.stdout) or "rex didn't run"
        fail("The Rex app didn't open Add Remote Host (" .. why .. "). Turn on Remote Control in the app, " ..
          "or run Rox: Add a Guest to the Rex App from its palette. " .. how .. " into Add Remote Host yourself")
      end
    end
    rex.log("info", how .. " into Add Remote Host to add " .. name .. ".")
    if here_only then
      rex.log("warn", name .. " isn't on the tailnet, so only this machine's app can reach it.")
    end
    return { name = name, address = address, copied = copied, opened = true }
  end,
}
`,
}

// ExtraActions is how many hand-written actions program has beyond its commands'.
func ExtraActions(program string) int {
	return strings.Count(extraActions[program], "\nrex.action{")
}
