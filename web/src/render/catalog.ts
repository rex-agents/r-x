// The catalog: every lego brick the agent may place, with its props as Zod schemas and a note on
// when to use it. json-render validates agent output against this, and the system prompt is
// written from it, so adding a block here teaches the agent about it.

import { defineCatalog } from "@json-render/core";
import { schema } from "@json-render/react/schema";
import { z } from "zod";
import { ICON_NAMES } from "../ds/icons";
import { THEME_PRESETS } from "../ds/theme";
import { WRITES } from "../data/catalog";
import { HIG_BLOCKS } from "./catalogHig";
import { TV_BLOCKS } from "./catalogTv";
import { RECAP_BLOCKS } from "./catalogRecap";
import { DOC_BLOCKS } from "./catalogDocs";
import { SIGNAL_BLOCKS } from "./catalogSignals";
import { NAV_BLOCKS } from "./catalogNav";
import { CONVERSATION_BLOCKS } from "./catalogConversation";
import { DATA_BLOCKS } from "./catalogData";
import { SYSTEM_BLOCKS } from "./catalogSystem";
import { PRIMITIVE_BLOCKS } from "./catalogPrimitives";
import { EVENT_FIELDS, GESTURES } from "./gestureNames";
import { ITEM_EVENTS_NOTE } from "./itemEvents";

/** Where the agent's guide lists a block (describeCatalog). */
export type BlockGroup = "layout" | "content" | "controls" | "rux" | "tv" | "primitives";
/**
 * One catalog entry: its guide section, its props as a zod object, and when to use it; and the
 * named slots a workspace may fill to replace parts of it (slot name -> what goes there; a name
 * in TEMPLATE_SLOTS is drawn once per row with that row as $item). Unfilled slots draw the default.
 */
export type BlockDef = { group: BlockGroup; props: z.ZodType; description: string; slots?: Record<string, string> };

/** Slots drawn once per row: their elements read the row with $item / $index. */
export const TEMPLATE_SLOTS = ["item", "node", "cell", "card", "lane", "message", "tool", "tab", "option", "crumb", "line", "file", "step", "group", "attachment", "day", "note", "turn", "chip", "detail"] as const;

const tone = z.enum(["default", "muted", "accent", "success", "warning", "danger", "info"]);
const gap = z.number().min(0).max(12).optional().describe("Spacing in theme units (0-12)");

// Action names an element may bind to (ACTIONS below, plus json-render's built-in state actions).
export const ACTION_NAMES = ["selectThread", "openBlock", "applyThemePreset", "askAgent", "navigate", "openOverlay", "closeOverlay", "api", "refresh", "setState", "pushState", "removeState"] as const;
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
    slots: {
      header: "A header row above the content: a SectionHeader, a Label, Text with a Badge",
      actions: "At the header row's end: Buttons, a MenuButton",
      footer: "Under the content, over a rule: a SourceChip, Text, Buttons",
    },
    description: "A surface grouping related content.",
  },
  Tabs: {
    group: "layout",
    props: z.object({ labels: z.array(z.string()).min(2).max(6).describe("One label per child, in order"), label: z.string().describe("Accessible name for the tab list") }),
    slots: {
      tab: "Each tab's label (inside the tab, which keeps selection and arrow keys): Text with a CountBadge; $item is {label, index, selected}",
      trailing: "At the end of the tab row: a Button, a SearchField",
    },
    description: "Tabs; child N is the content of labels[N]. Use when a panel has distinct views. Its tabs fire select, itemPress, itemDoubleClick, itemContextMenu, itemLongPress, itemHoverStart and itemHoverEnd, with /event/item the tab.",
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
    description: "One pane of a SplitView, with an optional header: title, actions [{icon, label, action: {action, params}} or {icon, label, menu: [{label, icon?, action, tone?}]}] and tabs. Children are its content (live blocks fill it); with tabs, child N is tab N. Its slots replace the header's parts; the back button and the collapse toggles always stay.",
    slots: {
      header: "The whole header bar instead of leading, title, tabs and actions (the system's back and collapse toggles stay beside it)",
      leading: "Before the title (an icon, an avatar)",
      title: "The title instead of the title text",
      actions: "The right-hand buttons instead of actions",
      accessory: "The tab/segment area: beside the tabs, or alone where tabs would sit (a filter, a segmented control)",
      footer: "A strip under the pane's content (a status line, a composer)",
    },
  },

  // ----- Content -----
  Heading: {
    group: "content",
    props: z.object({ text: z.string(), level: z.union([z.literal(1), z.literal(2), z.literal(3), z.literal(4)]).optional() }),
    description: "A heading. Level 2 for panel titles, 3 for sections. Keep heading levels in order.",
  },
  Text: {
    group: "content",
    props: z.object({
      text: z.string(), tone: tone.optional(), size: z.enum(["xs", "sm", "md", "lg"]).optional(),
      weight: z.enum(["regular", "medium", "bold"]).optional(), mono: z.boolean().optional(), truncate: z.boolean().optional().describe("One line, clipped with …"),
      align: z.enum(["start", "center", "end"]).optional(),
    }),
    description: "Text. Supports **bold**, `code` and links (markdown). truncate and mono for row titles and details.",
  },
  Eyebrow: { group: "content", props: z.object({ text: z.string() }), description: "A small uppercase label above a heading." },
  Badge: { group: "content", props: z.object({ text: z.string(), tone: tone.optional(), dot: z.boolean().optional() }), description: "A small status label." },
  Metric: {
    group: "content",
    props: z.object({ label: z.string(), value: z.union([z.string(), z.number()]), delta: z.string().optional(), tone: tone.optional(),
      trend: z.array(z.number()).optional().describe('A sparkline under the number: e.g. {"$computed": "pluck", "args": {"value": {"$state": "/data/working"}, "field": "value"}} of a source with "history"') }),
    slots: {
      leading: "Before the number: an Icon, a GlyphTile",
      title: "In place of the label: Text, a Label",
      footer: "In place of the delta and the sparkline: a Sparkline, Text, a Badge",
      accessory: "At the end of the number's row: a StatusShape, a MenuButton",
    },
    description: "A big number with a label, and optionally a sparkline. Values can bind to state with {\"$state\": \"/path\"}.",
  },
  Callout: {
    group: "content",
    props: z.object({ title: z.string().optional(), text: z.string(), tone: z.enum(["info", "success", "warning", "danger", "accent"]).optional() }),
    slots: {
      leading: "Beside the note, at its start: an Icon, an AgentMark",
      title: "In place of the title: Text, a Label",
      body: "In place of the text: Markdown, Text, a KeyValue",
      actions: "Under the text: Buttons",
    },
    description: "A highlighted note: tips, warnings, a welcome message.",
  },
  KeyValue: {
    group: "content",
    props: z.object({ items: z.array(z.object({ label: z.string(), value: z.string() })).max(20) }),
    slots: { item: "Each pair, drawn your way (a Row of Text and a Badge); $item is {label, value}" },
    description: "A list of label/value pairs.",
  },
  Button: {
    group: "content",
    props: z.object({
      label: z.string(),
      variant: z.enum(["default", "primary", "tinted", "ghost", "danger", "inverted", "needs"]).optional()
        .describe("primary = the one prominent action; tinted = secondary emphasis; ghost = borderless; inverted = the text color as the fill (the void's primary); needs = an amber tint for something waiting on the person"),
      shape: z.enum(["rounded", "pill", "round", "control"]).optional()
        .describe("rounded (default): the theme radius; pill: fully round ends; round: a circle (icon-only: send, +, close; give icon, label is its name); control: the theme's controls shape (pill or rounded), for composer and option buttons"),
      icon: z.enum(ICON_NAMES).optional(),
      // HIG additions (ui-next-hig): sizes, roles and shortcuts.
      size: z.enum(["sm", "md", "lg"]).optional(), role: z.enum(["destructive", "cancel"]).optional().describe("destructive is red; cancel is a lighter weight"),
      shortcut: z.string().regex(/^((mod|shift|alt)\+)*([a-z0-9]|enter|escape)$/i, 'like "mod+s"').optional().describe('Keyboard shortcut, e.g. "mod+s" (⌘ on Apple devices, Ctrl elsewhere)'),
    }),
    description: "A button. primary = the one prominent action, tinted = secondary emphasis, ghost = borderless, inverted = the void's high-contrast primary, needs = amber for what waits on the person. shape pill for rounded-end buttons, round for icon-only circles. Wire it with on.press to an action, e.g. {\"press\": {\"action\": \"openBlock\", \"params\": {\"block\": \"NewThread\"}}}.",
  },

  // ----- Live rux blocks -----
  // ThreadList, TreeList and FileExplorer are in catalogNav.ts; Chat, LeadChat and AgentSession in catalogConversation.ts.
  ThreadInfo: {
    group: "rux", props: z.object({ threadId: z.string().optional() }),
    slots: {
      header: "In place of the title; $item is the thread ({id, title, status, project, branch, cost …})",
      item: "Each detail row; $item is {label, value} (Status's value is the status word)",
      footer: "In place of the prompt card; $item is the thread",
      empty: "Shown when no thread is picked: an Empty",
    },
    description: "Details of the selected thread: status, repo, branch, guest, spend, prompt.",
  },
  NewThread: {
    group: "rux", props: z.object({ project: z.string().optional() }),
    slots: {
      header: "In place of the heading and subtitle",
      actions: "In place of Cancel and Start thread (in a sheet: its footer bar): your own Buttons",
      footer: "Under the form: a note, a SourceChip",
    },
    description: "Form to start a new agent thread.",
  },
  ThemeStudio: {
    group: "rux", props: z.object({}),
    slots: { header: "In place of the theme's name: a Heading, a Label", actions: "In place of Undo: Buttons" },
    description: "Live theme editor: colors, fonts, type scale, radius, density, with contrast checks. Lets the person fine-tune what you chose.",
  },
  AskUI: {
    group: "rux", props: z.object({ placeholder: z.string().optional() }),
    slots: {
      header: "Above the prompt box: a Heading, an AgentMark and Text",
      footer: "In place of the status line: Text",
      actions: "In place of the Change it button: Buttons",
    },
    description: "A prompt box to ask the agent to change this interface. Nice in a welcome or settings panel.",
  },
  BlockGallery: { group: "rux", props: z.object({}), description: "A showcase of every design-system block. For exploring what's possible." },
  Access: {
    group: "rux", props: z.object({}),
    description: "The access registry: the host and every thread's guest, with buttons to open a terminal or browse files in each. " + ITEM_EVENTS_NOTE,
    slots: {
      item: "One entry's icon, title and line, drawn per row inside the row's button ($item: {kind, id, title, role, project, status, backend, guest, files, terminal, note})",
      actions: "An entry's buttons at the row's end, drawn per row like item ($item: the entry)",
      empty: "What it shows with nothing to reach",
    },
  },
  WorkspaceHistory: {
    group: "rux", props: z.object({}),
    description: "The timeline of every change to this workspace setup (by you, the composer or your lead agent) with undo, redo and restore to any point. Its versions fire itemPress, itemDoubleClick, itemContextMenu, itemLongPress, itemHoverStart and itemHoverEnd, with /event/item the version.",
    slots: {
      toolbar: "The undo and redo buttons and the version count",
      item: "One version's text beside its author mark, drawn per row; Restore stays ($item: {v, label, by, who, at, current})",
      empty: "What it shows before the first version",
    },
  },
  Chart: {
    group: "content",
    props: z.object({
      kind: z.enum(["line", "area", "bar", "rank", "heat"]).optional(),
      title: z.string().optional(), subtitle: z.string().optional(),
      rows: z.array(z.unknown()).optional().describe('Rows to chart, usually a data source: {"$state": "/data/<source>"}; x and y name their fields'),
      x: z.string().max(64).optional().describe("rows: the field for the x-axis labels (or rank's categories)"),
      y: z.union([z.string().max(64), z.array(z.object({ field: z.string().max(64), name: z.string().max(40).optional() })).max(8)]).optional()
        .describe('rows: the field to plot, or up to 8 series [{"field": "load", "name": "CPU"}]'),
      labels: z.array(z.string()).optional().describe("Without rows: the x-axis labels"),
      series: z.array(z.object({ name: z.string(), data: z.array(z.number()) })).max(8).optional().describe("Without rows: the series. Line/area take up to 8; bar/rank/heat use the first"),
      unit: z.string().optional().describe('"%", "$", or a word'),
      max: z.number().optional().describe("The y-axis top (100 for percentages)"),
      height: z.number().min(80).max(400).optional(),
    }),
    description: 'A chart of any data: give rows (a data source) with x and y, e.g. {"kind": "bar", "rows": {"$state": "/data/days"}, "x": "label", "y": "turns"}, or labels and series yourself. kind: line, area, bar, rank (ranked bars, x = the categories), heat (a strip).',
    slots: {
      header: "Replaces the title and subtitle over the plot",
      actions: "Beside the Data toggle at the top right",
      footer: "Under the plot (a note, a source, a link)",
      empty: "What it shows with no data",
    },
  },
  Graph: {
    group: "content",
    props: z.object({
      nodes: z.array(z.unknown()).describe('The rows, usually a data source: {"$state": "/data/<source>"}. Each row is a node; its parent field links it to another'),
      look: z.enum(["map", "outline"]).optional().describe("map (default): a pannable, zoomable canvas of connected cards whose edges flow into working nodes; outline: a compact collapsible tree"),
      id: z.string().min(1).max(64).optional().describe("The id field (default id)"),
      parent: z.string().min(1).max(64).optional().describe("The parent id field (default parent): a row whose parent is another row hangs under it"),
      title: z.string().min(1).max(64).optional().describe("The title field (default title)"),
      subtitle: z.string().min(1).max(64).optional().describe("The subtitle field (default: the status)"),
      status: z.string().min(1).max(64).optional().describe("The status field (default status): colors the node; running/working ones pulse and their edges flow"),
      time: z.string().min(1).max(64).optional().describe("A time field: shown as “5m ago” and sorts siblings newest first"),
      group: z.string().min(1).max(64).optional().describe("Group the top nodes by this field (e.g. project), one card per value"),
      groupLabels: z.array(z.unknown()).optional().describe('Rows {id, name} naming the groups, e.g. {"$state": "/data/projects"}'),
      root: z.string().max(60).optional().describe("A root card everything hangs from (e.g. your lead's name); omit for a forest"),
      rootSubtitle: z.string().max(80).optional(),
      selectPath: z.string().regex(/^\//).max(80).optional().describe("Where selecting a node writes its id (default /selection/thread, which Chat and ThreadInfo follow)"),
      label: z.string().max(60).optional().describe("Accessible name"),
      empty: z.string().max(80).optional().describe("What it says with no rows"),
      nodeWidth: z.number().min(60).max(600).optional().describe("map: each node's width in pixels (232); give room for a node template"),
      nodeHeight: z.number().min(24).max(400).optional().describe("map: each node's height in pixels (62)"),
    }),
    description: 'A graph of any rows that link to a parent: agents and their sub-agents, projects, files, hosts and guests. {"type": "Graph", "props": {"nodes": {"$state": "/data/threads"}, "group": "project", "groupLabels": {"$state": "/data/projects"}, "time": "updated", "root": "Your lead"}} is the agent tree. Spectacular as a big panel beside Chat. Fills its panel. Its nodes fire select, itemPress, itemDoubleClick (also Enter), itemContextMenu (also Shift+F10), itemLongPress, itemHoverStart and itemHoverEnd, with /event/item the node’s row: {"on": {"itemDoubleClick": {"action": "navigate", "params": {"to": {"$template": "/t/${/event/item/id}"}}}}}. Design the node yourself in the node slot.',
    slots: {
      node: "One node's card, drawn per row ($item is the source row); the card keeps selection, focus and folding",
      group: "A group or root node ($item: {id, title, subtitle, kind, working, count})",
    },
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
  ...PRIMITIVE_BLOCKS,    // the pieces blocks are drawn from, for slots and hand-built UI (src/render/catalogPrimitives.ts)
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
  // Data (src/data): writes to the rux API and reloading sources. See DATA in the guide.
  api: {
    params: z.object({
      call: z.enum(Object.keys(WRITES) as [string, ...string[]]).describe("The write (DATA › WRITES)"),
      body: z.record(z.string(), z.unknown()).optional().describe("Its body fields; they may also be given beside call"),
      refresh: z.array(z.string()).optional().describe("More reads to reload after it (the ones it changes reload anyway)"),
    }).catchall(z.unknown()),
    description: "Call a rux API write (DATA › WRITES), e.g. {\"call\": \"interrupt\", \"thread\": {\"$item\": \"id\"}}; its path params (thread, guest) and body fields go beside call. /calls/<call> holds its outcome (status pending|ok|error, error).",
  },
  refresh: {
    params: z.object({ reads: z.array(z.string()).optional().describe("Reads to reload (DATA › READS); none: every source on screen") }),
    description: "Reload data sources now.",
  },
} as const;

export type BlockName = keyof typeof BLOCKS;

export const catalog = defineCatalog(schema, {
  components: Object.fromEntries(Object.entries(BLOCKS).map(([k, v]) => [k, { props: v.props, description: v.description, slots: Object.keys((v as BlockDef).slots ?? {}) }])) as unknown as {
    [K in BlockName]: { props: (typeof BLOCKS)[K]["props"]; description: string; slots: string[] };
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

/** Every block's slots (name -> what goes there), for the guide and the server (guide.json). */
export function blockSlots(): Record<string, Record<string, string>> {
  return Object.fromEntries(Object.entries(BLOCKS).flatMap(([name, def]) => ((def as BlockDef).slots ? [[name, (def as BlockDef).slots!]] : [])));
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
    const slots = (def as BlockDef).slots;
    const sl = slots ? `\n  slots: ${Object.entries(slots).map(([k, v]) => `${k}${(TEMPLATE_SLOTS as readonly string[]).includes(k) ? " (per row, $item)" : ""}: ${v}`).join("; ")}` : "";
    (groups[def.group] ??= []).push(`- ${name} { ${props.join("; ")} }\n  ${def.description}${sl}`);
  }
  const actions = Object.entries(ACTIONS).map(([n, a]) => `- ${n}: ${a.description}`).join("\n");
  return [
    "LAYOUT BLOCKS (take children):\n" + groups.layout.join("\n"),
    "PRIMITIVES (the pieces every block is drawn from: build your own rows, nodes, cards, headers and popups from these, in a block's slots or anywhere):\n" + groups.primitives.join("\n"),
    "CONTENT BLOCKS:\n" + groups.content.join("\n"),
    "CONTROLS (bind value with {\"$bindState\": \"/path\"}; they adapt to phone, tablet and desktop):\n" + groups.controls.join("\n"),
    "LIVE RUX BLOCKS (connected to real data; most fill their panel):\n" + groups.rux.join("\n"),
    "TV BLOCKS (ONLY inside a workspace's adapt.tv design, never in base panels or other devices; a TV panel's root is a TVScreen; no other dense controls in a TVScreen):\n" + groups.tv.join("\n"),
    "ACTIONS (for on.press etc.; also built in: setState {statePath, value}, pushState {statePath, value}, removeState {statePath, index}):\n" + actions,
    "GESTURES (any element, any type, may bind these in \"on\"; /event holds what happened while its actions run, read it with {\"$state\": \"/event/item/id\"}):\n" +
      Object.entries(GESTURES).map(([g, d]) => `- ${g}: ${d.description}${d.keys ? ` Keys: ${d.keys}.` : ""}${d.web ? " Web only." : ""}`).join("\n") +
      `\n/event fields: ${EVENT_FIELDS}.`,
  ].join("\n\n");
}
