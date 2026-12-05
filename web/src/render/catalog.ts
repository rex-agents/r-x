// The catalog: every lego brick the agent may place, with its props as Zod schemas and a note on
// when to use it. json-render validates agent output against this, and the system prompt is
// written from it, so adding a block here teaches the agent about it.

import { defineCatalog } from "@json-render/core";
import { schema } from "@json-render/react/schema";
import { z } from "zod";
import { ICON_NAMES } from "../ds/icons";
import { THEME_PRESETS } from "../ds/theme";
import { HIG_BLOCKS } from "./catalogHig";
import { TV_BLOCKS } from "./catalogTv";
import { RECAP_BLOCKS } from "./catalogRecap";
import { DOC_BLOCKS } from "./catalogDocs";
import { SIGNAL_BLOCKS } from "./catalogSignals";
import { NAV_BLOCKS } from "./catalogNav";
import { CONVERSATION_BLOCKS } from "./catalogConversation";
import { DATA_BLOCKS } from "./catalogData";
import { SYSTEM_BLOCKS } from "./catalogSystem";

/** Where the agent's guide lists a block (describeCatalog). */
export type BlockGroup = "layout" | "content" | "controls" | "rux" | "tv";
/** One catalog entry: its guide section, its props as a zod object, and when to use it. */
export type BlockDef = { group: BlockGroup; props: z.ZodType; description: string };

const tone = z.enum(["default", "muted", "accent", "success", "warning", "danger", "info"]);
const gap = z.number().min(0).max(12).optional().describe("Spacing in theme units (0-12)");

// Action names an element may bind to (ACTIONS below, plus json-render's built-in state actions).
export const ACTION_NAMES = ["selectThread", "openBlock", "applyThemePreset", "askAgent", "navigate", "openOverlay", "closeOverlay", "setState", "pushState", "removeState"] as const;
const actionBinding = z.object({
  action: z.enum(ACTION_NAMES).describe("An action name"),
  params: z.record(z.string(), z.unknown()).optional().describe("The action's params"),
});
const paneAction = z.object({
  icon: z.enum(ICON_NAMES),
  label: z.string().min(1).max(40).describe("Accessible name and tooltip"),
  action: actionBinding.optional().describe("What pressing it does (give action or menu)"),
  menu: z.array(z.object({
    label: z.string().min(1).max(40),
    icon: z.enum(ICON_NAMES).optional(),
    action: actionBinding,
    tone: z.enum(["default", "danger"]).optional(),
    separatorBefore: z.boolean().optional(),
  })).min(1).max(12).optional().describe("Makes it a menu button"),
});
const paneWidth = z.number().min(120).max(800).optional();

export const BLOCKS = {
  // ----- Layout -----
  Stack: {
    group: "layout",
    props: z.object({ gap, padding: gap, align: z.enum(["start", "center", "end", "stretch"]).optional(), scroll: z.boolean().optional() }),
    description: "Vertical stack of children. The usual root of a panel. Use padding 3-4 at the root.",
  },
  Row: {
    group: "layout",
    props: z.object({ gap, justify: z.enum(["start", "center", "end", "between"]).optional(), wrap: z.boolean().optional() }),
    description: "Horizontal row of children that wraps on narrow screens.",
  },
  Grid: {
    group: "layout",
    props: z.object({ minWidth: z.number().min(80).max(600).optional().describe("Minimum column width in px; columns auto-fit"), gap }),
    description: "Responsive grid; columns fit the width automatically. Good for metrics and cards.",
  },
  Card: {
    group: "layout",
    props: z.object({ variant: z.enum(["raised", "flat", "outline", "accent"]).optional(), title: z.string().optional().describe("Accessible name for the card region"), padding: gap }),
    description: "A surface grouping related content.",
  },
  Tabs: {
    group: "layout",
    props: z.object({ labels: z.array(z.string()).min(2).max(6).describe("One label per child, in order"), label: z.string().describe("Accessible name for the tab list") }),
    description: "Tabs; child N is the content of labels[N]. Use when a panel has distinct views.",
  },
  Divider: { group: "layout", props: z.object({}), description: "A horizontal rule." },
  SplitView: {
    group: "layout",
    props: z.object({
      id: z.string().regex(/^[A-Za-z0-9_-]{1,32}$/, "letters, digits, - and _ (1-32)").optional().describe("Names this split within its panel; give one when a panel has two SplitViews. Sizes and collapsed panes are saved per workspace, panel and id"),
      label: z.string().max(60).optional().describe("Accessible name for the whole split"),
      contentMinWidth: z.number().min(200).max(1200).optional().describe("The content pane never gets narrower than this (px, default 320)"),
      stackBelow: z.number().min(0).max(1200).optional().describe("Below this width (px) the panes become a navigation stack: sidebar list, content pushed with a back button (or an edge swipe), inspector as a sheet with detents. Unset: stack in the compact size class (a phone, or the SplitView 720 px or narrower). 0 = never"),
    }),
    description: "Apple-style split view (like Mail, Finder, Xcode): 2-3 SplitPane children side by side, a sidebar, the content, and an optional inspector. Side panes resize by dragging the divider (double-click resets, arrow keys on it), collapse with a toggle that stays reachable in the content header, and remember their sizes in the workspace. Make it the root of its own panel. Children must be SplitPane elements, in order sidebar, content, inspector.",
  },
  SplitPane: {
    group: "layout",
    props: z.object({
      role: z.enum(["sidebar", "content", "inspector"]).optional().describe("Defaults by position: 2 panes = sidebar, content; 3 = sidebar, content, inspector"),
      title: z.string().max(60).optional().describe("Header title, left-aligned"),
      actions: z.array(paneAction).max(4).optional().describe("Header icon buttons or menus, right-aligned"),
      tabs: z.array(z.string().min(1).max(24)).min(2).max(5).optional().describe("Segmented tabs in the header; child N is tab N's content"),
      collapsible: z.boolean().optional().describe("Sidebar/inspector only (default true): a toggle hides the pane"),
      collapsed: z.boolean().optional().describe("Sidebar/inspector only: start collapsed"),
      width: paneWidth.describe("Sidebar/inspector only: starting width in px (defaults 240 / 280)"),
      minWidth: paneWidth.describe("Sidebar/inspector only (defaults 180 / 220)"),
      maxWidth: paneWidth.describe("Sidebar/inspector only (defaults 420 / 480)"),
      padding: gap,
    }),
    description: "One pane of a SplitView, with an optional header: title, actions [{icon, label, action: {action, params}} or {icon, label, menu: [{label, icon?, action, tone?}]}] and tabs. Children are its content (live blocks fill it); with tabs, child N is tab N.",
  },

  // ----- Content -----
  Heading: {
    group: "content",
    props: z.object({ text: z.string(), level: z.union([z.literal(1), z.literal(2), z.literal(3), z.literal(4)]).optional() }),
    description: "A heading. Level 2 for panel titles, 3 for sections. Keep heading levels in order.",
  },
  Text: {
    group: "content",
    props: z.object({ text: z.string(), tone: tone.optional(), size: z.enum(["sm", "md", "lg"]).optional() }),
    description: "A paragraph of text. Supports **bold**, `code` and links (markdown).",
  },
  Eyebrow: { group: "content", props: z.object({ text: z.string() }), description: "A small uppercase label above a heading." },
  Badge: { group: "content", props: z.object({ text: z.string(), tone: tone.optional(), dot: z.boolean().optional() }), description: "A small status label." },
  Metric: {
    group: "content",
    props: z.object({ label: z.string(), value: z.union([z.string(), z.number()]), delta: z.string().optional(), tone: tone.optional() }),
    description: "A big number with a label. Values can bind to state with {\"$state\": \"/path\"}.",
  },
  Callout: {
    group: "content",
    props: z.object({ title: z.string().optional(), text: z.string(), tone: z.enum(["info", "success", "warning", "danger", "accent"]).optional() }),
    description: "A highlighted note: tips, warnings, a welcome message.",
  },
  KeyValue: {
    group: "content",
    props: z.object({ items: z.array(z.object({ label: z.string(), value: z.string() })).max(20) }),
    description: "A list of label/value pairs.",
  },
  Button: {
    group: "content",
    props: z.object({
      label: z.string(), variant: z.enum(["default", "primary", "tinted", "ghost", "danger"]).optional(), icon: z.enum(ICON_NAMES).optional(),
      // HIG additions (ui-next-hig): sizes, roles and shortcuts.
      size: z.enum(["sm", "md", "lg"]).optional(), role: z.enum(["destructive", "cancel"]).optional().describe("destructive is red; cancel is a lighter weight"),
      shortcut: z.string().regex(/^((mod|shift|alt)\+)*([a-z0-9]|enter|escape)$/i, 'like "mod+s"').optional().describe('Keyboard shortcut, e.g. "mod+s" (⌘ on Apple devices, Ctrl elsewhere)'),
    }),
    description: "A button. primary = the one prominent action, tinted = secondary emphasis, ghost = borderless. Wire it with on.press to an action, e.g. {\"press\": {\"action\": \"openBlock\", \"params\": {\"block\": \"NewThread\"}}}.",
  },

  // ----- Live rux blocks -----
  ThreadList: {
    group: "rux",
    props: z.object({
      filter: z.enum(["active", "all", "working", "waiting"]).optional().describe("active = not archived; working = agent busy; waiting = waiting for the user"),
      project: z.string().optional().describe("Only this project's threads (project id)"),
      compact: z.boolean().optional().describe("One line per thread"),
      title: z.string().optional(),
    }),
    description: "Live list of agent threads with status. Selecting one sets /selection/thread, which Chat and ThreadInfo follow. Fills its panel; give it its own panel.",
  },
  Chat: {
    group: "rux",
    props: z.object({ threadId: z.string().optional().describe("Omit to follow /selection/thread"), showTools: z.boolean().optional().describe("Show the agent's tool calls (default true)") }),
    description: "Live conversation with a thread's agent, with a composer to send messages. Fills its panel; give it its own panel, usually the biggest.",
  },
  ThreadInfo: { group: "rux", props: z.object({ threadId: z.string().optional() }), description: "Details of the selected thread: status, repo, branch, guest, spend, prompt." },
  NewThread: { group: "rux", props: z.object({ project: z.string().optional() }), description: "Form to start a new agent thread." },
  Fleet: { group: "rux", props: z.object({ title: z.string().optional() }), description: "Counts of working / waiting / asleep / failed threads and a list of live ones." },
  HostMonitor: { group: "rux", props: z.object({ showGuests: z.boolean().optional() }), description: "The host machine's load and every VM guest with CPU and memory." },
  Usage: { group: "rux", props: z.object({}), description: "Agent spend in total, today, and the most expensive threads." },
  Projects: { group: "rux", props: z.object({}), description: "The projects (repos) agents work in, with thread counts." },
  ThemeStudio: { group: "rux", props: z.object({}), description: "Live theme editor: colors, fonts, type scale, radius, density, with contrast checks. Lets the person fine-tune what you chose." },
  AskUI: { group: "rux", props: z.object({ placeholder: z.string().optional() }), description: "A prompt box to ask the agent to change this interface. Nice in a welcome or settings panel." },
  BlockGallery: { group: "rux", props: z.object({}), description: "A showcase of every design-system block. For exploring what's possible." },
  AgentMap: {
    group: "rux",
    props: z.object({ showFinished: z.boolean().optional().describe("Include archived threads") }),
    description: "THE TREE VIEW: a live, pannable/zoomable map of the lead, projects, threads and their worker sub-agents as connected cards. Working agents pulse and their edges flow; selecting a card sets /selection/thread and the camera glides to it. Spectacular as a big panel beside Chat. Fills its panel.",
  },
  ThreadTree: { group: "rux", props: z.object({ showFinished: z.boolean().optional() }), description: "The same hierarchy as a compact, collapsible outline tree. A denser alternative to ThreadList. Fills its panel." },
  Pulse: { group: "rux", props: z.object({}), description: "Live stat tiles with moving sparklines: agents working, waiting for you, host load, guests running. Great at the top of a dashboard." },
  ActivityChart: {
    group: "rux",
    props: z.object({ range: z.enum(["14d", "24h"]).optional().describe("Two weeks by day, or the last 24 hours by hour"), kind: z.enum(["bar", "area", "heat"]).optional() }),
    description: "Chart of agent turns over time (bar, area, or a heat strip).",
  },
  ProjectActivity: { group: "rux", props: z.object({}), description: "Ranked bars of agent turns by project." },
  HostCharts: { group: "rux", props: z.object({ host: z.string().optional() }), description: "Each host's CPU load and memory over the last 6 hours (area chart), plus guests running." },
  SubscriptionUsage: { group: "rux", props: z.object({}), description: "Rings showing how much of the Claude subscription's limits (5-hour, weekly) are used and when they reset." },
  FileExplorer: { group: "rux", props: z.object({ thread: z.string().optional().describe("thread id; omitted = the selected thread") }), description: "A file tree of the selected thread's workspace (its guest's checkout). Opening a file shows it in the CodeEditor block. Fills its panel; pair it with CodeEditor." },
  CodeEditor: { group: "rux", props: z.object({ thread: z.string().optional(), path: z.string().optional() }), description: "A code editor (syntax highlighting, search, save with Cmd-S) for files in the selected thread's workspace, with tabs for open files. Wide panel; pair it with FileExplorer for an IDE." },
  Terminal: { group: "rux", props: z.object({ target: z.enum(["thread", "host"]).optional().describe("thread = a shell in the selected thread's guest (default); host = a shell on the host computer") }), description: "A live terminal: a shell inside the selected thread's guest, or on the host. Needs a wide or tall panel." },
  Access: { group: "rux", props: z.object({}), description: "The access registry: the host and every thread's guest, with buttons to open a terminal or browse files in each." },
  WorkspaceHistory: { group: "rux", props: z.object({}), description: "The timeline of every change to this workspace setup (by you, the composer or your lead agent) with undo, redo and restore to any point." },
  LeadChat: { group: "rux", props: z.object({}), description: "The conversation with your lead agent, which can also reconfigure this workspace when you ask it to. Medium or large panel." },
  AgentSession: {
    group: "rux",
    props: z.object({
      agent: z.string().regex(/^(lead|new|project\/[^/\s]+|thread\/[^/\s]+)$/).describe('Who to talk to: "lead", "project/NAME" (that project\'s manager), "thread/ID", or "new" (starts a thread with the first message)'),
      prompt: z.string().max(4000).optional().describe('For "new": the first message, prefilled in the composer'),
      model: z.string().max(80).optional().describe('For "new": the model to start it with'),
      project: z.string().max(80).optional().describe('For "new": the project (id) to start it in'),
      widgets: z.union([z.boolean(), z.string().max(400)]).optional().describe("true, or the blocks to use: the agent is told it may answer with json-render widgets, drawn inline"),
    }),
    description: "A full agent session (Claude Code style): the conversation with one agent and a composer. The main panel of an agent app; pair it with side panels (ThreadList, ThreadInfo, files). Fills its panel; give it the biggest area.",
  },
  Chart: {
    group: "content",
    props: z.object({
      kind: z.enum(["line", "area", "bar", "rank", "heat"]).optional(),
      title: z.string().optional(), subtitle: z.string().optional(),
      labels: z.array(z.string()).describe("X-axis labels (or category names for rank)"),
      series: z.array(z.object({ name: z.string(), data: z.array(z.number()) })).max(8).describe("Line/area take up to 8 series; bar/rank/heat use the first"),
      unit: z.string().optional().describe('"%", "$", or a word'),
      height: z.number().min(80).max(400).optional(),
    }),
    description: "A chart of data you provide (or bind with $state). Use for small custom dashboards; prefer the live chart blocks for rux data.",
  },

  // ----- HIG components (src/render/catalogHig.ts) -----
  ...HIG_BLOCKS,

  // ----- TV components (src/render/catalogTv.ts): only in a workspace's adapt.tv design -----
  ...TV_BLOCKS,
  // ----- The daily brief (src/render/catalogRecap.ts) -----
  ...RECAP_BLOCKS,
  // ----- Documents: wiki pages and notes (src/render/catalogDocs.ts) -----
  ...DOC_BLOCKS,
  // ----- Signals: agent marks, statuses, the Decision (src/render/catalogSignals.ts) -----
  ...SIGNAL_BLOCKS,
  // ----- The design library's groups, one file per stream (see web/README.md, Library conventions) -----
  ...NAV_BLOCKS,          // navigation and lists (src/render/catalogNav.ts)
  ...CONVERSATION_BLOCKS, // conversation (src/render/catalogConversation.ts)
  ...DATA_BLOCKS,         // data views (src/render/catalogData.ts)
  ...SYSTEM_BLOCKS,       // the system layer and overlays (src/render/catalogSystem.ts)
} as const;

export const ACTIONS = {
  selectThread: { params: z.object({ threadId: z.string() }), description: "Select a thread so Chat and ThreadInfo show it." },
  openBlock: {
    params: z.object({ block: z.string().describe("A block name from the catalog"), title: z.string().optional(), props: z.record(z.string(), z.unknown()).optional() }),
    description: "Open a block in a new panel in the current workspace.",
  },
  applyThemePreset: {
    params: z.object({ preset: z.enum(Object.keys(THEME_PRESETS) as [string, ...string[]]), scope: z.enum(["workspace", "app"]).optional().describe("workspace (default) = the workspace on screen; app = the top bar and every workspace") }),
    description: "Switch to a built-in theme: the workspace on screen by default, or the whole app.",
  },
  askAgent: { params: z.object({ prompt: z.string() }), description: "Ask the UI agent to change the interface with this request." },
  navigate: {
    params: z.object({ to: z.string().describe('A route path of this workspace, e.g. "/t/:thread/files" (params fill from the current route), or ".." to go back') }),
    description: "Go to a route of this workspace (see ROUTES AND OVERLAYS).",
  },
  openOverlay: { params: z.object({ id: z.string().describe("An overlay id of this workspace or route") }), description: "Open one of this workspace's overlays (a dialog, sheet, popover, drawer, toast or menu)." },
  closeOverlay: { params: z.object({ id: z.string().optional() }), description: "Close an overlay (the top one without an id); closing a route shown as a dialog or sheet goes back." },
} as const;

export type BlockName = keyof typeof BLOCKS;

export const catalog = defineCatalog(schema, {
  components: Object.fromEntries(Object.entries(BLOCKS).map(([k, v]) => [k, { props: v.props, description: v.description }])) as {
    [K in BlockName]: { props: (typeof BLOCKS)[K]["props"]; description: string };
  },
  actions: Object.fromEntries(Object.entries(ACTIONS).map(([k, v]) => [k, { params: v.params, description: v.description }])) as {
    [K in keyof typeof ACTIONS]: { params: (typeof ACTIONS)[K]["params"]; description: string };
  },
});

type JS = Record<string, unknown>;
/** A short type for the agent: enums as "a"|"b", objects as {k, k?}, arrays as [T]. */
function typeOf(sch: JS, depth: number): string {
  if (sch.enum) return (sch.enum as unknown[]).length > 8 && depth > 0 ? "icon" : (sch.enum as unknown[]).map((x) => JSON.stringify(x)).join("|");
  if (sch.anyOf) return (sch.anyOf as JS[]).map((x) => (x.const !== undefined ? JSON.stringify(x.const) : typeOf(x, depth))).join("|");
  if (sch.type === "array" && sch.items && depth < 2) return `[${typeOf(sch.items as JS, depth + 1)}]`;
  if (sch.type === "object" && sch.properties && depth < 2) {
    const req = (sch.required as string[] | undefined) ?? [];
    return `{${Object.keys(sch.properties as JS).map((k) => k + (req.includes(k) ? "" : "?")).join(", ")}}`;
  }
  return String(sch.type ?? "any");
}

/** Every block's props as JSON Schema, for the server to check what an agent writes (guide.json). */
export function blockSchemas(): Record<string, unknown> {
  return Object.fromEntries(Object.entries(BLOCKS).map(([name, def]) => {
    const { $schema: _s, ...js } = z.toJSONSchema(def.props, { unrepresentable: "any" }) as JS;
    return [name, js];
  }));
}

/** A compact reference of the catalog for the agent: name, purpose, props as JSON Schema. */
export function describeCatalog(): string {
  const groups: Record<string, string[]> = {};
  for (const [name, def] of Object.entries(BLOCKS)) {
    const js = z.toJSONSchema(def.props, { unrepresentable: "any" }) as { properties?: Record<string, unknown>; required?: string[] };
    const props = Object.entries(js.properties ?? {}).map(([p, s]) => {
      const sch = s as Record<string, unknown>;
      const t = typeOf(sch, 0);
      const req = js.required?.includes(p) ? "" : "?";
      return `${p}${req}: ${t}${sch.description ? ` (${sch.description})` : ""}`;
    });
    (groups[def.group] ??= []).push(`- ${name} { ${props.join("; ")} }\n  ${def.description}`);
  }
  const actions = Object.entries(ACTIONS).map(([n, a]) => `- ${n}: ${a.description}`).join("\n");
  return [
    "LAYOUT BLOCKS (take children):\n" + groups.layout.join("\n"),
    "CONTENT BLOCKS:\n" + groups.content.join("\n"),
    "CONTROLS (bind value with {\"$bindState\": \"/path\"}; they adapt to phone, tablet and desktop):\n" + groups.controls.join("\n"),
    "LIVE RUX BLOCKS (connected to real data; most fill their panel):\n" + groups.rux.join("\n"),
    "TV BLOCKS (ONLY inside a workspace's adapt.tv design, never in base panels or other devices; a TV panel's root is a TVScreen; no other dense controls in a TVScreen):\n" + groups.tv.join("\n"),
    "ACTIONS (for on.press etc.; setState/pushState/removeState are also built in):\n" + actions,
  ].join("\n\n");
}
