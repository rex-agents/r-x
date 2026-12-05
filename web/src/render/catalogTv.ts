// TV blocks for the catalog (group "tv"): a 10-foot, remote-driven UI after the tvOS HIG
// (docs/research/tvos-hig.md), rendered by src/ds/tv.tsx. They belong only in a workspace's
// adapt.tv design, whose panel root is a TVScreen (the focus engine). Spread into BLOCKS in
// catalog.ts; the server checks their structure in internal/rux/next_validate_tv.go.

import { z } from "zod";
import { ICON_NAMES } from "../ds/icons";

// Kept local (not imported from catalog.ts) to avoid an import cycle; the same shape as there.
const TV_ACTIONS = ["selectThread", "openBlock", "applyThemePreset", "askAgent", "setState", "pushState", "removeState"] as const;
const binding = z.object({
  action: z.enum(TV_ACTIONS).describe("An action name"),
  params: z.record(z.string(), z.unknown()).optional().describe("The action's params"),
}).describe("What selecting it does: {action, params}");
const icon = z.enum(ICON_NAMES);
const tone = z.enum(["default", "accent", "success", "warning", "danger", "info"]);
const text = (max: number) => z.string().min(1).max(max);
const threadFilter = z.enum(["active", "working", "waiting", "all"]).optional()
  .describe("active = not archived; working = agent busy; waiting = waiting for the person");

/** Block names in the TV group: they belong only in adapt.tv designs. */
export const TV_BLOCK_NAMES = ["TVScreen", "TVTabBar", "TVSection", "TVShelf", "TVCard", "TVStatTile", "TVChart", "TVList", "TVButtonRow", "TVAlert", "TVHero"] as const;

/** Blocks too dense for a TV (text entry, small controls, editors); never inside a TVScreen. */
export const NOT_ON_TV = ["TextField", "SearchField", "Slider", "Toggle", "Stepper", "DatePicker", "Picker", "MenuButton", "SegmentedControl", "Chat", "CodeEditor", "Terminal", "FileExplorer", "Document", "NewThread", "ThemeStudio", "AskUI", "SplitView"] as const;

export const TV_BLOCKS = {
  TVScreen: {
    group: "tv",
    props: z.object({
      label: text(60).describe("Accessible name for the screen"),
      title: z.string().max(60).optional().describe("A title at the top-left (omit when a TVTabBar leads)"),
      eyebrow: z.string().max(40).optional().describe("A small uppercase line above the title"),
    }),
    description: "THE ROOT of every TV panel: a full-screen 1920×1080 canvas with overscan-safe insets and the remote's focus engine (arrow keys move focus between items spatially, Select activates, Back returns to the tab bar or closes an alert). Children stack top to bottom: usually a TVTabBar, or TVHero / TVSection / TVShelf rows.",
  },
  TVTabBar: {
    group: "tv",
    props: z.object({
      label: text(60).describe("Accessible name for the tabs"),
      tabs: z.array(z.object({ label: text(20), icon: icon.optional(), badge: z.union([z.string().max(4), z.number()]).optional() })).min(2).max(7)
        .describe("One per child, in order; child N is tab N's content"),
    }),
    description: "The tvOS top tab bar: translucent, centred at the top. Moving focus along it switches tabs; Down enters the tab's content; Back returns here. Each child is one tab's content (a TVSection, TVShelf, TVList... or a layout of them). 2-7 short tabs.",
  },
  TVSection: {
    group: "tv",
    props: z.object({
      title: z.string().max(60).optional().describe("Row title, in the TV headline style"),
      columns: z.number().int().min(1).max(6).optional().describe("Equal columns on the tvOS grid (40-unit gutters), default 1"),
    }),
    description: "A titled row on the TV grid, laying its children out in 1-6 equal columns: 4 TVStatTiles, 2 TVCharts, a TVChart beside a TVList, a TVButtonRow.",
  },
  TVShelf: {
    group: "tv",
    props: z.object({
      title: z.string().max(60).optional(),
      source: z.enum(["threads"]).optional().describe("Fill with live agent threads as cards (selecting one selects the thread); omit to use TVCard children"),
      filter: threadFilter,
      project: z.string().max(80).optional().describe("Only this project's threads (with source threads)"),
      limit: z.number().int().min(1).max(30).optional().describe("Most cards to show (with source threads, default 12)"),
      cardSize: z.enum(["small", "medium", "large"]).optional().describe("small 260, medium 410 (default), large 560 units wide, the tvOS grid's 6, 4 and 3 columns"),
      empty: z.string().max(80).optional().describe("What it says when there's nothing to show"),
    }),
    description: "A horizontal shelf (a Top Shelf-style row) of focusable cards that scrolls sideways as focus moves, bleeding to the screen's edges. It remembers the last focused card. Children are TVCard elements, or set source \"threads\" for live agent cards.",
  },
  TVCard: {
    group: "tv",
    props: z.object({
      title: text(60), subtitle: z.string().max(80).optional(),
      icon: icon.optional().describe("The card's art: this icon on a tone gradient"),
      tone: tone.optional(),
      badge: z.string().max(12).optional().describe("A short label on the art (\"LIVE\", \"3\")"),
      status: z.string().max(24).optional().describe("A short status before the subtitle, in the tone's color"),
      progress: z.number().min(0).max(1).optional().describe("0-1: a progress bar on the art"),
      size: z.enum(["small", "medium", "large"]).optional(),
      style: z.enum(["lockup", "tile"]).optional().describe("lockup (default): title under the art, moving with it; tile: title on the art"),
      autofocus: z.boolean().optional().describe("Start focus here (one per screen)"),
      action: binding.optional(),
    }),
    description: "A focusable card or lockup for a TVShelf (or TVSection). On focus it lifts, casts a shadow and tilts with a subtle parallax sheen (a highlight under reduce motion). Wire action or on.press.",
  },
  TVStatTile: {
    group: "tv",
    props: z.object({
      label: text(40),
      value: z.union([z.string().max(12), z.number()]).optional().describe("The big number; omit with live"),
      live: z.enum(["working", "waiting", "threads", "guests", "load"]).optional().describe("Live value with a moving trend: agents working, waiting for the person, active threads, guests running, host load"),
      unit: z.string().max(6).optional(), delta: z.string().max(40).optional().describe("A short note under the number (\"+3 since 9am\")"),
      tone: tone.optional(), icon: icon.optional(),
      trend: z.array(z.number()).max(60).optional().describe("A sparkline (live tiles draw their own)"),
      action: binding.optional().describe("Makes the tile focusable and selectable"),
    }),
    description: "A big, glanceable number for a TV dashboard, readable from across the room. Put 3-4 in a TVSection with columns 3-4. Focusable only with an action.",
  },
  TVChart: {
    group: "tv",
    props: z.object({
      title: text(60),
      kind: z.enum(["bar", "line", "area"]).optional(),
      source: z.enum(["turns14d", "turns24h", "load"]).optional().describe("Live data: agent turns per day (14 days) or per hour (24 h), or host load; omit to give labels and data"),
      labels: z.array(z.string().max(12)).max(24).optional().describe("One per data point"),
      data: z.array(z.number()).max(24).optional().describe("One series, at most 24 points"),
      unit: z.string().max(6).optional(), tone: tone.optional(),
      summary: z.string().max(80).optional().describe("One line under the title"),
    }),
    description: "A glanceable chart: one series, thick marks, the latest value as a big number and only the first and last labels. For trends seen from a sofa, not analysis.",
  },
  TVList: {
    group: "tv",
    props: z.object({
      title: z.string().max(60).optional(),
      source: z.enum(["threads"]).optional().describe("Live agent threads as rows (selecting one selects the thread)"),
      filter: threadFilter,
      limit: z.number().int().min(1).max(12).optional(),
      items: z.array(z.object({
        id: text(40), title: text(60), subtitle: z.string().max(80).optional(), value: z.string().max(16).optional(),
        icon: icon.optional(), tone: tone.optional(), action: binding.optional(),
      })).max(12).optional().describe("The rows (or set source)"),
      empty: z.string().max(80).optional(),
    }),
    description: "A TV-sized list: big rows (at least 66 units) with an icon, title, subtitle and value; the focused row turns bright and lifts. Up to 12 rows; no dense tables.",
  },
  TVButtonRow: {
    group: "tv",
    props: z.object({
      label: text(60).describe("Accessible name for the group"),
      buttons: z.array(z.object({
        label: text(24), icon: icon.optional(),
        role: z.enum(["default", "primary", "destructive"]).optional().describe("At most two primary buttons"),
        action: binding.optional(),
      })).min(1).max(5),
    }),
    description: "A row of 1-5 large TV buttons (translucent at rest, bright and lifted when focused).",
  },
  TVAlert: {
    group: "tv",
    props: z.object({
      title: text(80), message: z.string().max(240).optional(),
      actions: z.array(z.object({ label: text(24), role: z.enum(["default", "cancel", "destructive"]).optional(), action: binding.optional() })).min(1).max(3)
        .describe("1-3 buttons, stacked: default first, Cancel last; at most one cancel"),
      triggerLabel: z.string().min(1).max(30).optional().describe("A TV button that presents the alert"),
      triggerIcon: icon.optional(),
      triggerRole: z.enum(["default", "primary", "destructive"]).optional(),
      open: z.boolean().optional().describe("Or present it from state: bind with {\"$bindState\": \"/tv/alert\"} and set that path from another action"),
    }),
    description: "A TV alert: a centred card over the dimmed screen with a short title, an optional message and 1-3 stacked buttons. Focus starts on the default button and stays inside; Back cancels. Give triggerLabel (its own button) or bind open.",
  },
  TVHero: {
    group: "tv",
    props: z.object({
      eyebrow: z.string().max(40).optional(), title: text(60), summary: z.string().max(200).optional(),
      icon: icon.optional().describe("Large art on the right"), tone: tone.optional(),
    }),
    description: "A full-width hero at the top of a TV screen: eyebrow, a big title and a one-line summary on a tone gradient. Children (usually one TVButtonRow or TVAlert) sit under the text.",
  },
} as const;
