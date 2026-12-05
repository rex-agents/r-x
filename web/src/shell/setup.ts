// A Setup is the whole interface as data: a theme plus workspaces, each a tiling layout of
// panels, each panel a json-render spec built from the catalog's blocks. The agent writes one;
// the starters below are hand-written ones (and double as examples in the agent's prompt).

import { z } from "zod";
import type { Spec } from "@json-render/core";
import { themeSpecSchema, type ThemeSpec } from "../ds/theme";
import { homescreenStarter } from "./starterHomescreen";
import { MESSAGES_STARTER } from "./starterMessages";
import { READS } from "../data/catalog";
import type { SourceDef } from "../data/eval";
import { upgradeWorkspaces } from "../data/presets";

export type LayoutNode = string | { tabs: string[] } | { split: "row" | "column"; sizes?: number[]; children: LayoutNode[] };

const layoutNode: z.ZodType<LayoutNode> = z.lazy(() =>
  z.union([
    z.string(),
    z.object({ tabs: z.array(z.string()).min(1) }),
    z.object({ split: z.enum(["row", "column"]), sizes: z.array(z.number()).optional(), children: z.array(layoutNode).min(1) }),
  ]),
);

const elementSchema = z.object({
  type: z.string(),
  props: z.record(z.string(), z.unknown()).default({}),
  children: z.array(z.string()).optional(),
  slots: z.record(z.string(), z.array(z.string())).optional(),
  visible: z.unknown().optional(),
  on: z.unknown().optional(),
  repeat: z.unknown().optional(),
  watch: z.unknown().optional(),
});

export const panelSchema = z.object({
  title: z.string().min(1).max(40),
  icon: z.string().optional(),
  spec: z.object({ root: z.string(), elements: z.record(z.string(), elementSchema) }),
});

/**
 * The kinds of screen a workspace can adapt to. "terminal" is the terminal UI's (rux) design: the web app
 * never detects it, so it renders the desktop (base) design and ignores that variant.
 */
export const DEVICES = ["phone", "tablet", "desktop", "tv", "terminal"] as const;
export type Device = (typeof DEVICES)[number];

/** A workspace's design for one kind of screen: its own layout, extra or replacement panels, theme tweaks. */
export const variantSchema = z.object({
  layout: layoutNode.optional(),
  panels: z.record(z.string(), panelSchema).optional(),
  theme: themeSpecSchema.optional(),
});

// ---------- Routes and overlays (workspace document v2; the logic is in src/shell/routes.ts) ----------

/** What a workspace or route can draw over its surface; each adapts by device (routes.ts ADAPT). */
export const OVERLAY_KINDS = ["dialog", "sheet", "popover", "drawer", "toast", "menu"] as const;
export type OverlayKind = (typeof OVERLAY_KINDS)[number];
/** How a route opens: as a page of its own, or over the route under it (so a modal can be linked to). */
export const PRESENTS = ["page", "dialog", "sheet", "drawer", "popover"] as const;
export type Present = (typeof PRESENTS)[number];

const specSchema = panelSchema.shape.spec;
export const overlaySchema = z.object({
  kind: z.enum(OVERLAY_KINDS),
  title: z.string().min(1).max(40),
  spec: specSchema,
  anchor: z.enum(["center", "top", "bottom", "start", "end"]).optional(),
  size: z.enum(["fit", "wide", "full"]).optional(),
});
export const routeSchema = z.object({
  title: z.string().max(40).optional(),
  present: z.enum(PRESENTS).optional(),
  over: z.string().optional(),
  scene: specSchema.optional(),
  layout: layoutNode.optional(),
  panels: z.record(z.string(), panelSchema).optional(),
  backdrop: specSchema.optional(),
  theme: themeSpecSchema.optional(),
  overlays: z.record(z.string(), overlaySchema).optional(),
});

/**
 * The app's chrome over a workspace: "app" (the default) draws the top bar (rux, the workspace
 * tabs, the ask field, history and the theme buttons) above it; "none" lets the workspace fill the
 * screen and draw its own header, rail and status bar (a WorkspaceHeader, a Rail). Only the lead
 * stays global either way: the hot corner, ⌘K, the void (⌘⇧H), versions and undo.
 */
export const CHROMES = ["app", "none"] as const;
export type Chrome = (typeof CHROMES)[number];

// ---------- Data sources (src/data): what the workspace's specs draw ----------

/** A source name: its value lands at /data/<name>. */
export const SOURCE_NAME = /^[A-Za-z][A-Za-z0-9_]{0,31}$/;
const where = z.record(z.string().min(1).max(64), z.unknown());
/**
 * One source: a read of the rux API ("get", with path params and a poll in seconds), or another
 * source reshaped ("from"); either can filter, sort, limit, group, take the first or count.
 */
export const sourceSchema = z.object({
  get: z.enum(Object.keys(READS) as [string, ...string[]]).optional().describe("A read (DATA › READS)"),
  params: z.record(z.string(), z.unknown()).optional().describe("The read's path params, e.g. {\"thread\": {\"$state\": \"/selection/thread\"}}"),
  poll: z.number().min(1).max(3600).optional().describe("Seconds between reloads (the read's default otherwise)"),
  from: z.string().regex(SOURCE_NAME).optional().describe("Another source of this workspace to reshape"),
  where: where.optional().describe("field → value | [values] | {eq, ne, gt, gte, lt, lte, in, contains, exists}; values may be {\"$state\": path}; \"*\" searches every field"),
  sort: z.union([z.string(), z.array(z.string()).max(4)]).optional().describe("\"field\" or \"field:desc\" (a list for ties)"),
  limit: z.number().int().min(0).max(1000).optional(),
  groupBy: z.string().optional().describe("A field: the rows become [{key, count, items}]"),
  first: z.boolean().optional().describe("Only the first row (or null)"),
  count: z.boolean().optional().describe("Only how many rows"),
  history: z.number().int().min(1).max(500).optional().describe("Keep the last n values, one per load: the value becomes [{at, value}] (a sparkline's data)"),
}).refine((s) => !!s.get !== !!s.from, { message: "give exactly one of get and from" });

export const workspaceSchema = z.object({
  name: z.string().min(1).max(40),
  sources: z.record(z.string().regex(SOURCE_NAME), sourceSchema).optional(),
  chrome: z.enum(CHROMES).optional(),
  layout: layoutNode,
  panels: z.record(z.string(), panelSchema),
  theme: themeSpecSchema.optional(),
  adapt: z.object({ phone: variantSchema, tablet: variantSchema, desktop: variantSchema, tv: variantSchema, terminal: variantSchema }).partial().optional(),
  routes: z.record(z.string(), routeSchema).optional(),
  overlays: z.record(z.string(), overlaySchema).optional(),
});

/** What an agent's change applies to: the workspace on screen (the default), every workspace, or only the top bar. */
export const SCOPES = ["workspace", "all", "bar"] as const;
export type Scope = (typeof SCOPES)[number];

export const setupSchema = z.object({
  summary: z.string().max(400).optional(),
  scope: z.enum(SCOPES).optional(),
  theme: themeSpecSchema.optional(),
  workspaces: z.array(workspaceSchema).max(12), // empty only for a top-bar change (parseSetup checks)
});

export type PanelDef = { title: string; icon?: string; spec: Spec };
export type Variant = { layout?: LayoutNode; panels?: Record<string, PanelDef>; theme?: ThemeSpec };
/** An overlay: a catalog-block spec drawn over the route as a dialog, sheet, popover, drawer, toast or menu. */
export type OverlayDef = { kind: OverlayKind; title: string; spec: Spec; anchor?: "center" | "top" | "bottom" | "start" | "end"; size?: "fit" | "wide" | "full" };
/**
 * A route ("/t/:thread"): a surface (a scene spec, or a layout of panels) with its own backdrop,
 * theme and overlays. It inherits what it doesn't name from its parent route. A route presented
 * as a dialog, sheet, drawer or popover opens over `over` (default: its parent).
 */
export type RouteDef = {
  title?: string; present?: Present; over?: string;
  scene?: Spec; layout?: LayoutNode; panels?: Record<string, PanelDef>; backdrop?: Spec;
  theme?: ThemeSpec; overlays?: Record<string, OverlayDef>;
};
export type WorkspaceDef = {
  id: string; name: string; layout: LayoutNode; panels: Record<string, PanelDef>;
  /** Live data its specs draw: each lands at /data/<name> (src/data). */
  sources?: Record<string, SourceDef>;
  /** "none": no app top bar; the workspace fills the screen with its own chrome. Default "app". */
  chrome?: Chrome;
  /** This workspace's own look, over the app theme (which also styles the top bar). */
  theme?: ThemeSpec;
  /** Designs for particular screens; a screen without one uses the base layout and panels. */
  adapt?: Partial<Record<Device, Variant>>;
  /** v2: the workspace as a tree of routes (src/shell/routes.ts). The base layout and panels are the "/" route's. */
  routes?: Record<string, RouteDef>;
  /** v2: overlays every route of this workspace can open (the openOverlay action). */
  overlays?: Record<string, OverlayDef>;
};
export type Setup = { summary?: string; theme?: ThemeSpec; scope?: Scope; workspaces: Omit<WorkspaceDef, "id">[] };

/**
 * What a workspace shows on a device: the variant's layout (or the base one) and its panels. A
 * variant with its own layout shows only the panels that layout names; variant panels replace
 * base panels of the same id.
 */
export function forDevice(ws: WorkspaceDef, device: Device): { layout: LayoutNode; panels: Record<string, PanelDef>; theme?: ThemeSpec; adapted: boolean } {
  const v = device === "terminal" ? undefined : ws.adapt?.[device];
  if (!v) return { layout: ws.layout, panels: ws.panels, adapted: false };
  const all = { ...ws.panels, ...(v.panels ?? {}) };
  if (!v.layout) return { layout: ws.layout, panels: all, theme: v.theme, adapted: true };
  const panels: Record<string, PanelDef> = {};
  for (const id of layoutPanels(v.layout)) if (all[id]) panels[id] = all[id];
  return { layout: v.layout, panels, theme: v.theme, adapted: true };
}

/**
 * The panel a TV shows full screen, with no app chrome (tvOS apps fill the screen): the TV design's
 * one panel when its root is a TVScreen. Null when the TV design is a tiling layout.
 */
export function tvFullScreenPanel(ws: WorkspaceDef): string | null {
  const v = forDevice(ws, "tv");
  if (typeof v.layout !== "string") return null;
  const p = v.panels[v.layout];
  return p && p.spec.elements[p.spec.root]?.type === "TVScreen" ? v.layout : null;
}

/** The blocks that are a workspace's own chrome: with one of them, the app's top bar would be a second header. */
export const CHROME_BLOCKS = new Set(["WorkspaceHeader", "Rail"]);

/** Whether any spec of a workspace (its panels, device designs, routes and overlays) places a WorkspaceHeader or a Rail. */
export function drawsOwnChrome(ws: Pick<WorkspaceDef, "panels" | "adapt" | "routes">): boolean {
  const specs: Spec[] = [];
  const panels = (ps?: Record<string, PanelDef>) => { for (const p of Object.values(ps ?? {})) specs.push(p.spec); };
  panels(ws.panels);
  for (const v of Object.values(ws.adapt ?? {})) panels(v?.panels);
  for (const r of Object.values(ws.routes ?? {})) { panels(r.panels); if (r.scene) specs.push(r.scene); }
  return specs.some((sp) => Object.values(sp?.elements ?? {}).some((e) => CHROME_BLOCKS.has(e.type)));
}

/** The chrome a workspace gets: its own setting, else "app". */
export const chromeOf = (ws: Pick<WorkspaceDef, "chrome"> | undefined): Chrome => (ws?.chrome === "none" ? "none" : "app");

/**
 * The one panel a workspace with chrome "none" draws as its whole screen (no dockview tab strip):
 * its device design's single panel, when that's all it has. Null for a tiling layout.
 */
export function barePanel(ws: WorkspaceDef, device: Device): string | null {
  if (chromeOf(ws) !== "none") return null;
  const v = forDevice(ws, device);
  return typeof v.layout === "string" && Object.keys(v.panels).length === 1 && v.panels[v.layout] ? v.layout : null;
}

/** A layout without one panel (null when nothing is left). */
export function dropFromLayout(n: LayoutNode, id: string): LayoutNode | null {
  if (typeof n === "string") return n === id ? null : n;
  if ("tabs" in n) { const tabs = n.tabs.filter((t) => t !== id); return tabs.length ? { tabs } : null; }
  const keep = n.children.map((c, i) => [dropFromLayout(c, id), n.sizes?.[i]] as const).filter(([c]) => c !== null);
  if (!keep.length) return null;
  if (keep.length === 1) return keep[0][0];
  return { split: n.split, children: keep.map(([c]) => c!), ...(n.sizes ? { sizes: keep.map(([, sz]) => sz ?? 100 / keep.length) } : {}) };
}

/** Every panel id a layout mentions, in reading order. */
export function layoutPanels(n: LayoutNode): string[] {
  if (typeof n === "string") return [n];
  if ("tabs" in n) return n.tabs;
  return n.children.flatMap(layoutPanels);
}

// ---------- Spec helpers for hand-written setups ----------

let seq = 0;
type El = { type: string; props?: Record<string, unknown>; children?: El[]; on?: unknown; visible?: unknown };
/** Build a flat json-render spec from a nested tree, so hand-written specs stay readable. */
export function spec(root: El): Spec {
  const elements: Spec["elements"] = {};
  const walk = (e: El): string => {
    const key = `${e.type.toLowerCase()}-${++seq}`;
    const children = e.children?.map(walk);
    elements[key] = { type: e.type, props: e.props ?? {}, ...(children ? { children } : {}), ...(e.on ? { on: e.on } : {}), ...(e.visible !== undefined ? { visible: e.visible } : {}) } as Spec["elements"][string];
    return key;
  };
  return { root: walk(root), elements };
}
const block = (type: string, props: Record<string, unknown> = {}) => spec({ type, props });

const nightAlert = {
  type: "TVAlert",
  props: {
    triggerLabel: "Night look", triggerIcon: "moon", title: "Switch to the night look?",
    message: "A darker, dimmer theme for this workspace, for watching in a dark room. Change it back any time with ⌘K.",
    actions: [{ label: "Switch", action: { action: "applyThemePreset", params: { preset: "midnight" } } }, { label: "Not now", role: "cancel" }],
  },
};

/** The sample TV dashboard (agent fleet status): a tab bar, live stat tiles, shelves of thread cards, glanceable charts and an alert. */
export const TV_DASHBOARD: Spec = spec({
  type: "TVScreen", props: { label: "Agent fleet" },
  children: [{
    type: "TVTabBar",
    props: { label: "Fleet", tabs: [{ label: "Overview", icon: "house" }, { label: "Threads", icon: "threads" }, { label: "Hosts", icon: "server" }] },
    children: [
      {
        type: "TVSection", props: {},
        children: [
          {
            type: "TVSection", props: { columns: 4 },
            children: [
              { type: "TVStatTile", props: { label: "Working", live: "working", icon: "bolt", tone: "success" } },
              { type: "TVStatTile", props: { label: "Waiting for you", live: "waiting", icon: "bell", tone: "warning" } },
              { type: "TVStatTile", props: { label: "Active threads", live: "threads", icon: "threads", tone: "accent" } },
              { type: "TVStatTile", props: { label: "Guests running", live: "guests", icon: "server", tone: "info" } },
            ],
          },
          { type: "TVShelf", props: { title: "Working now", source: "threads", filter: "working", empty: "No agents are working right now" } },
          { type: "TVShelf", props: { title: "Waiting for you", source: "threads", filter: "waiting", empty: "Nobody's waiting on you" } },
          {
            type: "TVSection", props: { title: "Activity", columns: 2 },
            children: [
              { type: "TVChart", props: { title: "Turns per day", source: "turns14d", kind: "bar", tone: "accent" } },
              { type: "TVChart", props: { title: "Last 24 hours", source: "turns24h", kind: "area", tone: "success" } },
            ],
          },
          { type: "TVSection", props: { title: "This screen", columns: 1 }, children: [nightAlert] },
        ],
      },
      { type: "TVList", props: { title: "Every active thread", source: "threads", filter: "active", limit: 12 } },
      {
        type: "TVSection", props: {},
        children: [
          { type: "TVHero", props: { eyebrow: "Fleet", title: "Hosts and guests", summary: "Load on the host and the VM guests your agents run in, sampled live.", icon: "server", tone: "info" } },
          {
            type: "TVSection", props: { columns: 2 },
            children: [
              { type: "TVChart", props: { title: "Host load", source: "load", kind: "line", tone: "info" } },
              { type: "TVStatTile", props: { label: "Host load", live: "load", icon: "activity", tone: "info" } },
            ],
          },
        ],
      },
    ],
  }],
});

const STARTERS_AS_WRITTEN: { id: string; name: string; description: string; setup: Setup }[] = [
  {
    id: "command-center",
    name: "Command center",
    description: "Threads on the left, the conversation in the middle, fleet and hosts on the right.",
    setup: {
      summary: "A three-column command center: pick a thread, talk to it, and watch the fleet.",
      workspaces: [{
        name: "Command center",
        layout: { split: "row", sizes: [24, 50, 26], children: [{ tabs: ["threads", "tree"] }, "chat", { split: "column", sizes: [40, 60], children: ["pulse", { tabs: ["lead", "fleet", "host"] }] }] },
        panels: {
          threads: { title: "Threads", icon: "threads", spec: block("ThreadList", { filter: "active" }) },
          tree: { title: "Tree", icon: "layout", spec: block("ThreadTree", {}) },
          chat: { title: "Conversation", icon: "chat", spec: block("Chat", {}) },
          pulse: { title: "Pulse", icon: "activity", spec: block("Pulse", {}) },
          lead: { title: "Lead", icon: "crown", spec: block("LeadChat", {}) },
          fleet: { title: "Fleet", icon: "activity", spec: block("Fleet", {}) },
          host: { title: "Host", icon: "server", spec: block("HostMonitor", {}) },
        },
      }, {
        name: "Browse",
        layout: "browse",
        panels: {
          browse: {
            title: "Browse", icon: "sidebarLeft",
            spec: spec({
              type: "SplitView", props: { id: "browse", label: "Threads, conversation and details" },
              children: [
                {
                  type: "SplitPane",
                  props: { title: "Threads", tabs: ["List", "Tree"], actions: [{ icon: "plus", label: "New thread", action: { action: "openBlock", params: { block: "NewThread", title: "New thread" } } }] },
                  children: [{ type: "ThreadList", props: { filter: "active", compact: true } }, { type: "ThreadTree", props: {} }],
                },
                {
                  type: "SplitPane",
                  props: {
                    title: "Conversation",
                    actions: [{ icon: "dots", label: "More", menu: [
                      { label: "Open the agent map", icon: "layout", action: { action: "openBlock", params: { block: "AgentMap", title: "Agent map" } } },
                      { label: "Workspace history", icon: "history", action: { action: "openBlock", params: { block: "WorkspaceHistory", title: "History" } } },
                    ] }],
                  },
                  children: [{ type: "Chat", props: {} }],
                },
                { type: "SplitPane", props: { title: "Details", tabs: ["Info", "Files"], width: 300 }, children: [{ type: "ThreadInfo", props: {} }, { type: "FileExplorer", props: {} }] },
              ],
            }),
          },
        },
      }, {
        // The daily brief: a live ThreadRecap sidebar drives the conversation and its details.
        name: "Today",
        layout: "today",
        panels: {
          today: {
            title: "Today", icon: "calendar",
            spec: spec({
              type: "SplitView", props: { id: "today", label: "Daily brief, conversation and details" },
              children: [
                {
                  type: "SplitPane",
                  props: { title: "Today", width: 340, minWidth: 260, maxWidth: 460, actions: [{ icon: "plus", label: "New thread", action: { action: "openBlock", params: { block: "NewThread", title: "New thread" } } }] },
                  children: [{ type: "ThreadRecap", props: { days: 2 } }],
                },
                { type: "SplitPane", props: { title: "Conversation" }, children: [{ type: "Chat", props: {} }] },
                { type: "SplitPane", props: { title: "Details", width: 300, collapsed: true }, children: [{ type: "ThreadInfo", props: {} }] },
              ],
            }),
          },
        },
      }, {
        name: "Map",
        layout: { split: "row", sizes: [62, 38], children: ["map", { split: "column", sizes: [62, 38], children: ["chat", "info"] }] },
        panels: {
          map: { title: "Agent map", icon: "layout", spec: block("AgentMap", {}) },
          chat: { title: "Conversation", icon: "chat", spec: block("Chat", { showTools: false }) },
          info: { title: "Details", icon: "dots", spec: block("ThreadInfo", {}) },
        },
      }, {
        name: "Insights",
        layout: { split: "column", sizes: [26, 74], children: ["pulse", { split: "row", children: [{ split: "column", children: ["activity", "projects"] }, { split: "column", children: ["hosts", "usage"] }] }] },
        panels: {
          pulse: { title: "Pulse", icon: "activity", spec: block("Pulse", {}) },
          activity: { title: "Activity", icon: "activity", spec: block("ActivityChart", { range: "14d" }) },
          projects: { title: "Projects", icon: "folder", spec: block("ProjectActivity", {}) },
          hosts: { title: "Hosts", icon: "server", spec: block("HostCharts", {}) },
          usage: { title: "Limits", icon: "bolt", spec: block("SubscriptionUsage", {}) },
        },
      }, {
        name: "IDE",
        layout: { split: "row", sizes: [20, 80], children: [{ tabs: ["files", "threads"] }, { split: "column", sizes: [66, 34], children: ["editor", { tabs: ["term", "chat"] }] }] },
        panels: {
          files: { title: "Files", icon: "folder", spec: block("FileExplorer", {}) },
          threads: { title: "Threads", icon: "threads", spec: block("ThreadList", { filter: "active", compact: true }) },
          editor: { title: "Editor", icon: "code", spec: block("CodeEditor", {}) },
          term: { title: "Terminal", icon: "terminal", spec: block("Terminal", { target: "thread" }) },
          chat: { title: "Conversation", icon: "chat", spec: block("Chat", { showTools: false }) },
        },
      }, {
        name: "Studio",
        layout: { split: "row", sizes: [56, 44], children: ["gallery", { split: "column", sizes: [58, 42], children: ["studio", "history"] }] },
        panels: {
          gallery: { title: "Blocks", icon: "grid", spec: block("BlockGallery", {}) },
          studio: { title: "Theme", icon: "palette", spec: block("ThemeStudio", {}) },
          history: { title: "History", icon: "history", spec: block("WorkspaceHistory", {}) },
        },
      }, {
        // A TV dashboard: on a TV it's one full-screen TVScreen driven by the remote (adapt.tv);
        // elsewhere the same live data as ordinary panels.
        name: "TV",
        layout: { split: "row", sizes: [60, 40], children: ["map", { split: "column", children: ["pulse", "fleet"] }] },
        panels: {
          map: { title: "Agent map", icon: "layout", spec: block("AgentMap", {}) },
          pulse: { title: "Pulse", icon: "activity", spec: block("Pulse", {}) },
          fleet: { title: "Fleet", icon: "activity", spec: block("Fleet", {}) },
        },
        adapt: { tv: { layout: "tv", panels: { tv: { title: "Fleet on TV", icon: "window", spec: TV_DASHBOARD } } } },
      }, {
        // Every component at full width, with a size-class switcher (HIG gallery).
        name: "Gallery",
        layout: "gallery",
        panels: { gallery: { title: "Gallery", icon: "grid", spec: block("BlockGallery", {}) } },
      }],
    },
  },
  {
    id: "focus",
    name: "Focus",
    description: "One big conversation with a slim thread rail. Calm, few distractions.",
    setup: {
      summary: "A focused layout: a slim thread rail and one large conversation.",
      theme: { name: "Parchment", mode: "light", colors: { background: "#f6f3ee", text: "#1d1b18", accent: "#b4441c" }, fonts: { sans: "Source Serif 4", display: "Fraunces", mono: "IBM Plex Mono" }, type: { size: 16, scale: 1.25, lineHeight: 1.6 }, shape: { radius: 4, gap: 8 }, density: "comfortable", elevation: 0.2 },
      workspaces: [{
        name: "Focus",
        layout: { split: "row", sizes: [22, 78], children: ["threads", "chat"] },
        panels: {
          threads: { title: "Threads", icon: "threads", spec: block("ThreadList", { filter: "active", compact: true }) },
          chat: { title: "Conversation", icon: "chat", spec: block("Chat", {}) },
        },
      }],
    },
  },
  {
    id: "ops",
    name: "Fleet ops",
    description: "Dense monitoring: every guest, host load, spend, and a thread list.",
    setup: {
      summary: "A dense operations view of hosts, guests, spend and threads.",
      theme: { name: "Terminal", mode: "dark", colors: { background: "#050805", text: "#c8f7c5", accent: "#4ce06b" }, fonts: { sans: "JetBrains Mono", display: "Space Mono", mono: "JetBrains Mono" }, type: { size: 14, scale: 1.12, headingCase: "uppercase" }, shape: { radius: 0, gap: 2 }, density: "compact", elevation: 0, motion: "none" },
      workspaces: [{
        name: "Ops",
        layout: { split: "column", sizes: [30, 70], children: [{ split: "row", children: ["summary", "spend"] }, { split: "row", sizes: [60, 40], children: ["host", { tabs: ["threads", "chat"] }] }] },
        panels: {
          summary: { title: "Pulse", icon: "activity", spec: block("Pulse", {}) },
          spend: { title: "Turns", icon: "activity", spec: block("ActivityChart", { range: "24h", kind: "area" }) },
          host: { title: "Host and guests", icon: "server", spec: block("HostMonitor", { showGuests: true }) },
          threads: { title: "Threads", icon: "threads", spec: block("ThreadList", { filter: "all" }) },
          chat: { title: "Conversation", icon: "chat", spec: block("Chat", {}) },
        },
      }],
    },
  },
  // The homescreen canvas's workspaces, a theme preset each (starterHomescreen.ts).
  homescreenStarter(),
  MESSAGES_STARTER, // a workspace as routes (starterMessages.ts)
];

/** The starters, their legacy blocks (Fleet, Pulse, AgentMap…) as the presets they are now (data/presets.ts). */
export const STARTERS = STARTERS_AS_WRITTEN.map((s) => ({ ...s, setup: { ...s.setup, workspaces: upgradeWorkspaces(s.setup.workspaces) } }));

export const SUGGESTIONS = [
  "A calm, warm, editorial setup for long conversations with my agents. Big readable text.",
  "A dense mission-control dashboard: every host and guest, spend, and threads, terminal vibes.",
  "Make it feel like a premium code editor: dark, crisp, Geist, tight radius, threads + chat + fleet.",
  "High contrast and huge touch targets. I mostly use this on my phone.",
  "Playful and soft: rounded everything, lively motion, a welcome card with quick actions.",
  "A proper IDE: file tree, a big editor, a terminal into the selected agent's VM, and the conversation beside it.",
];
