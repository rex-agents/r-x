package rexbridge

import "strings"

// RuxSpecs say how each rux command becomes an action, by its path in rux's command registry
// (cli.go). Every command there needs one (a Skip covers a command's subcommands), so a new
// command is bridged on purpose; the tests walk the registry to check.
var RuxSpecs = map[string]Spec{
	// rux agent is the rux view, and --native the agent's own harness: the pickers that open
	// either in a pane live in customActions["rux_open"].
	"agent":    {Args: "ref?", Custom: "rux_open"},
	"tui":      {Title: "Rux: Open the Terminal UI"},
	"ws":       {Skip: true}, // the TUI (rux_tui) switches workspaces itself
	"tui-next": {Skip: true}, // rux tui's old name
	// rux parses these flags by hand, so they're declared here for the actions to pass them.
	"claude": {Args: "prompt*", Flags: []string{"lead:bool", "project", "model"}, Title: "Rux: Claude Code as the Lead or This Project's Manager"},
	"codex":  {Args: "prompt*", Flags: []string{"lead:bool", "project", "model"}, Title: "Rux: Codex as the Lead or This Project's Manager"},

	"thread ls":    {Mode: "text", Title: "Rux: List Threads"},
	"thread start": {Args: "prompt+", Title: "Rux: Start a Thread"},
	"thread archive": {Args: "threads+", Pick: "threads", Picker: "thread", Mode: "text", Title: "Rux: Archive a Thread",
		Confirm: "Archive this thread? Its guest and files are removed."},
	"thread open": {Skip: true}, // rux_open opens threads

	"schedule ls":     {Mode: "text", Title: "Rux: List Schedules"},
	"schedule add":    {Mode: "text", Title: "Rux: Add a Schedule (--cron, then --action NAME or --prompt TEXT)"},
	"schedule edit":   {Args: "schedule", Mode: "text", Title: "Rux: Change a Schedule"},
	"schedule pause":  {Args: "schedule", Mode: "text", Title: "Rux: Pause a Schedule"},
	"schedule resume": {Args: "schedule", Mode: "text", Title: "Rux: Resume a Schedule"},
	"schedule run":    {Args: "schedule", Mode: "text", Title: "Rux: Run a Schedule Now"},
	"schedule rm":     {Args: "schedule", Mode: "text", Title: "Rux: Remove a Schedule", Confirm: "Remove this schedule?"},
	"thread usage":    {Args: "thread", Pick: "thread", Picker: "thread", Mode: "text", Title: "Rux: A Thread's Usage and Spend"},
	"thread budget":   {Args: "thread,options*", Pick: "thread", Picker: "thread", Mode: "text", Title: "Rux: Show or Set a Thread's Budget (--usd N, --tokens N, --task)"},

	// --foreground would hold the action until it's killed; rux serve is the foreground authority.
	"authority start":  {Mode: "text", Hide: []string{"foreground"}, Title: "Rux: Start the Authority"},
	"authority stop":   {Mode: "text", Title: "Rux: Stop the Authority"},
	"authority status": {Mode: "text", Title: "Rux: Authority Status"},
	"authority caps":   {Mode: "text", Title: "Rux: Guest Types This Machine Can Run"},
	"authority skills": {Args: "choices*", Mode: "text", Title: "Rux: Show or Choose the Default Skills"},
	"authority logs":   {Extra: []string{"--follow"}, Title: "Rux: Follow the Authority's Log"},
	// Display settings and notification devices are easier in the TUI's and web app's settings.
	"authority tree":         {Skip: true},
	"authority view":         {Skip: true},
	"authority push devices": {Skip: true},
	"authority push test":    {Args: "device?", Mode: "text", Title: "Rux: Send a Test Notification"},
	"authority push revoke":  {Skip: true},
	"authority push contact": {Skip: true},

	"project ls":        {Mode: "text", Title: "Rux: List Projects"},
	"project zone":      {Args: "project?,types*", Flags: []string{"clear:bool"}, Mode: "text", Title: "Rux: Show or Set a Project's Zone"},
	"project accounts":  {Args: "project?,choices*", Flags: []string{"clear:bool"}, Mode: "text", Title: "Rux: Show or Choose a Project's Model Accounts"},
	"project workspace": {Args: "project?,choices*", Mode: "text", Title: "Rux: Show or Set Where a Project's Agents Work"},
	"project budget":    {Args: "project?,options*", Mode: "text", Title: "Rux: Show or Set a Project's Default Task Limit (--usd N, --tokens N)"},
	"project skills":    {Args: "project?,choices*", Mode: "text", Title: "Rux: Show or Choose a Project's Skills"},

	// Use a Theme Preset picks from the presets, so showing them is its own action no more.
	"theme show":    {Skip: true}, // rux theme
	"theme presets": {Skip: true},
	"theme use":     {Args: "preset", Choices: map[string][]string{"preset": themePresets}, Mode: "text", Title: "Rux: Use a Theme Preset"},
	"theme set":     {Args: "tokens+", Mode: "text", Title: "Rux: Set Theme Colors"},
	"theme reset":   {Mode: "text", Title: "Rux: Reset the Theme"},

	"version": {Skip: true}, // rux update shows the version it updates from
	// In a terminal: it asks before updating, and streams brew's output.
	"update": {Title: "Rux: Update rux, rox, rix and rox-rex"},

	// Interactive or with many forms; run them in a terminal.
	"quorum": {Skip: true},
	// The bridge's own commands would only rewrite the module from inside it.
	"rex": {Skip: true},
	// Deprecated: the Rex-pane lead and its tools.
	"lead": {Skip: true}, "view": {Skip: true}, "skill": {Skip: true},
	// Used by agents in guests and by rux itself, not by people in Rex.
	"runner": {Skip: true}, "serve": {Skip: true}, "headless": {Skip: true}, "codex-bridge": {Skip: true}, "hook": {Skip: true},
	"git-credential": {Skip: true}, "statusline": {Skip: true}, "__attach": {Skip: true}, "__ios-sim": {Skip: true},
	"share": {Skip: true}, "screenshot": {Skip: true}, "ui": {Skip: true}, "workspace": {Skip: true}, "diff": {Skip: true}, "review": {Skip: true}, "sim": {Skip: true},
	"action": {Skip: true}, "sandbox": {Skip: true}, "help": {Skip: true},
	// rux agent's deprecated Rex-pane subcommands.
	"agent spawn": {Skip: true}, "agent ls": {Skip: true}, "agent list": {Skip: true}, "agent read": {Skip: true},
	"agent send": {Skip: true}, "agent wait": {Skip: true}, "agent focus": {Skip: true}, "agent stop": {Skip: true},
	"agent pane": {Skip: true}, "agent type": {Skip: true},
}

// themePresets are rux's built-in themes (authapi.ThemePresets; a rux test keeps them in step).
var themePresets = []string{"rux", "ash", "matrix", "ember", "ocean", "paper"}

// ThemePresets is themePresets, for that test.
func ThemePresets() []string { return append([]string(nil), themePresets...) }

// RuxHeader opens rux.lua.
const RuxHeader = `-- rux as Rex actions. Generated by "rux rex lua"; rerun "rux rex install" after
-- updating rux, rather than editing this file.
--
-- Open any rux agent (the lead, a project's manager, a thread or a sub-agent) in a Rex pane,
-- as rux shows it (its conversation, live) or in its own harness (Claude Code or Codex,
-- interactive, on the agent's real session in its guest):
--
--   rex do rux_open                         -- pick an agent, then how to open it
--   rex do rux_open agent=lead
--   rex do rux_open_native agent=web        -- the web project's manager, in Claude Code
--   rex do rux_open_view agent=20261129-005112-e14664   -- a thread's conversation
--
-- authority=URL picks the authority (default: the local one, as rux agent does).
--
-- The other actions are rux commands, named rux_COMMAND: rux_tui, rux_authority_status, ...
-- Flags are arguments with dashes as underscores. From the palette or a key, every action
-- runs in a terminal split beside the pane, so you see what rux prints; from rex do, quick
-- ones return their output instead.

`

// ruxOpenLua defines the agent pickers. They read rux agent --list --json and run rux agent in a
// split beside the pane that asked (rux agent --native does the handoff for the native harness).
const ruxOpenLua = `
local kinds = {
  lead     = { label = "lead",      icon = "crown" },
  manager  = { label = "manager",   icon = "person.2" },
  worker   = { label = "thread",    icon = "terminal" },
  subagent = { label = "sub-agent", icon = "arrow.turn.down.right" },
}

local function rux_agents(authority)
  local argv = { BIN.rux, "agent", "--list", "--json" }
  if authority then table.insert(argv, "--authority=" .. authority) end
  local out = run_quick(argv, nil)
  local list, err = rex.json.decode(out)
  if list == nil then fail("Could not read rux agent --list: " .. tostring(err)) end
  return list.agents or {}
end

-- pick_agent asks for an agent of one of kinds (all when nil).
local function pick_agent(title, only, authority)
  local items = {}
  for _, a in ipairs(rux_agents(authority)) do
    if only == nil or only[a.kind] then
      local k = kinds[a.kind] or { label = a.kind, icon = "terminal" }
      local what = k.label
      if a.kind == "manager" then what = (a.project or "") .. " manager" end
      local where = a.authority or ""
      if a.host then where = where .. " · host" elseif a.guest and a.guest ~= "" then where = where .. " · " .. a.guest end
      local parts = { what }
      if a.project and a.project ~= "" and a.kind ~= "manager" then table.insert(parts, a.project) end
      table.insert(parts, a.status or "")
      table.insert(parts, where)
      table.insert(items, { id = a.id, title = (a.kind == "subagent" and "└ " or "") .. (a.title or a.id),
        subtitle = table.concat(parts, " · "), icon = k.icon, detail = a.id })
    end
  end
  if #items == 0 then
    if only and only.manager then
      fail("No project has a manager yet. Open one by name: rex do rux_open_manager agent=PROJECT, then send it a message.")
    end
    fail("No rux agents to open. Start a thread from rux or the web app.")
  end
  local id, why = rex.ui.pick{ title = title, placeholder = "Filter agents", items = items }
  if id == nil then
    if why == "cancelled" then return nil end
    fail(title .. ": " .. tostring(why))
  end
  return id
end

local function pick_mode()
  local id, why = rex.ui.pick{ title = "Open it how?", items = {
    { id = "rux",    title = "rux view",       subtitle = "its conversation in rux's terminal UI, live; read and send", icon = "bubble.left.and.bubble.right" },
    { id = "native", title = "Native harness", subtitle = "Claude Code or Codex on its session, interactive; rux holds its messages meanwhile", icon = "terminal" },
  } }
  if id == nil then
    if why == "cancelled" then return nil end
    fail("rux agent: " .. tostring(why))
  end
  return id == "native"
end

-- open_agent runs rux agent in a split beside the pane that asked.
local function open_agent(ctx, args, spec)
  local asking = interactive[ctx.origin or ""] == true
  local id = args.agent or spec.agent
  if id == nil then
    if not asking then fail(spec.name .. " needs agent: a thread ID, lead, or a project's name") end
    id = pick_agent(spec.title, spec.only, args.authority)
    if id == nil then return nil end
  end
  local native = spec.native
  if native == nil then native = args.native end
  if native == nil then
    if asking then
      native = pick_mode()
      if native == nil then return nil end
    else
      native = false
    end
  end
  local argv = { BIN.rux, "agent", tostring(id) }
  if args.authority then table.insert(argv, "--authority=" .. args.authority) end
  if native then
    table.insert(argv, "--native")
    if args.force then table.insert(argv, "--force") end
  end
  local label = tostring(id) .. (native and " · native" or " · rux")
  local opened = open_block(ctx, label, argv, args.cwd_dir or pane_cwd(ctx))
  opened.agent, opened.native = id, native
  return opened
end

local open_args = { ["agent"] = "string?", ["authority"] = "string?", ["native"] = "boolean?", ["force"] = "boolean?", ["cwd_dir"] = "string?" }

local function open_action(name, title, description, spec)
  spec.name, spec.title = name, title
  rex.action{
    name = name, title = title, description = description, category = "Rux",
    keywords = "rux open agent thread lead manager sub-agent pane claude codex native harness conversation",
    args = open_args,
    run = function(ctx, args) return open_agent(ctx, args, spec) end,
  }
end

open_action("rux_open", "Rux: Open an Agent…",
  "Pick the lead, a project's manager, a thread or a sub-agent, then open it in a pane: as rux shows it, or in its own harness.", {})
open_action("rux_open_view", "Rux: Open an Agent's Conversation…",
  "An agent's conversation as rux shows it, live, in a pane: read it and send messages.", { native = false })
open_action("rux_open_native", "Rux: Open an Agent in Its Own Harness…",
  "An agent's Claude Code or Codex, interactive on its real session in its guest. rux holds its messages until you exit.", { native = true })
open_action("rux_open_lead", "Rux: Open the Lead…", "The authority's lead agent, in a pane.", { agent = "lead" })
open_action("rux_open_manager", "Rux: Open a Project's Manager…", "A project's manager, in a pane.", { only = { manager = true } })
open_action("rux_open_thread", "Rux: Open a Thread…", "A worker thread, in a pane.", { only = { worker = true } })
`

func init() {
	customActions["rux_open"] = ruxOpenLua
}

// RuxSpec is the spec for a rux command path, such as "authority status".
func RuxSpec(path ...string) (Spec, bool) {
	s, ok := RuxSpecs[strings.Join(path, " ")]
	return s, ok
}
