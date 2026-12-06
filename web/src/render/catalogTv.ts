// TV blocks for the catalog (group "tv"): a 10-foot, remote-driven UI after the tvOS HIG
// (docs/research/tvos-hig.md), rendered by src/ds/tv.tsx. They belong only in a workspace's
// adapt.tv design, whose panel root is a TVScreen (the focus engine). Spread into BLOCKS in
// catalog.ts; the server checks their structure in internal/rux/next_validate_tv.go.

import { z } from "zod";
import { ICON_NAMES } from "../ds/icons";
import { ITEM_EVENTS_NOTE } from "./itemEvents";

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

const glyph = z.string().min(1).max(3).describe("The project's monogram, 2 letters (\"rx\" for r-x)");
const cardStyle = z.enum(["lockup", "tile", "agent", "project-pill", "project-tile", "create"]);

/** Block names in the TV group: they belong only in adapt.tv designs. */
export const TV_BLOCK_NAMES = ["TVScreen", "TVTabBar", "TVSection", "TVShelf", "TVCard", "TVStatTile", "TVChart", "TVList", "TVButtonRow", "TVButton", "TVAlert", "TVHero", "TVVoiceHint"] as const;

// Slot content draws inside the TV shells (a card, a row, a tab, a button) that the remote's focus
// engine reaches; elements put there are what the item shows, not separate focus stops.
const HEADER_ITEM = "($item: {title, caption}; caption follows the focused card)";

/** Blocks too dense for a TV (text entry, small controls, editors); never inside a TVScreen. */
export const NOT_ON_TV = ["TextField", "SearchField", "Slider", "Toggle", "Stepper", "DatePicker", "Picker", "MenuButton", "SegmentedControl", "Chat", "CodeEditor", "Terminal", "FileExplorer", "Document", "NewThread", "ThemeStudio", "AskUI", "SplitView"] as const;

export const TV_BLOCKS = {
  TVScreen: {
    group: "tv",
    props: z.object({
      label: text(60).describe("Accessible name for the screen"),
      title: z.string().max(60).optional().describe("The place's name (\"Living Room\"): the lockup at the top left of the header (beside a glass TVTabBar), or a title when there's no tab bar"),
      subtitle: z.string().max(40).optional().describe("A mono note after the title (\"on jarvis\": the host)"),
      eyebrow: z.string().max(40).optional().describe("A small uppercase line above the title (no tab bar only)"),
      focusStyle: z.enum(["lift", "ring"]).optional().describe("How focus looks: lift (tvOS: cards rise 1.1× with a shadow, tilt and sheen; pill buttons) or ring (Fire TV: a solid ring and a small grow; rounded buttons). Omit to follow the theme's tvFocus (cinema lifts, ember rings)"),
      backdrop: z.enum(["glow", "orbit", "none"]).optional().describe("glow (default): a soft accent glow from the top; orbit: a halo that takes the focused item's tone (mint working, amber needs you), an orbit ring with the agent's dot and a fade (pair it with a TVHero variant focus); none: flat"),
    }),
    description: "THE ROOT of every TV panel: a full-screen 1920×1080 canvas with overscan-safe insets and the remote's focus engine (arrow keys move focus between items spatially, Select activates, Back returns to the tab bar or closes an alert). Children stack top to bottom: usually a TVTabBar, or TVHero / TVSection / TVShelf rows. The header row also holds your lead agent's TV bar (\"● Your agent · 1 waiting\") at the right: the system draws it, don't add one.",
    slots: {
      header: "The header's left side instead of eyebrow, title and subtitle (no tab bar only; the lead's bar stays at the right)",
      headerEnd: "Beside the lead's bar at the header's right (no tab bar only)",
      backdrop: "Drawn behind the canvas instead of the orbit art (decoration; never focusable)",
    },
  },
  TVTabBar: {
    group: "tv",
    props: z.object({
      label: text(60).describe("Accessible name for the tabs"),
      tabs: z.array(z.object({ label: text(20), icon: icon.optional(), badge: z.union([z.string().max(4), z.number()]).optional() })).min(2).max(7)
        .describe("One per child, in order; child N is tab N's content. Glass tabs read best as words alone; in the bar, give a search tab icon \"search\""),
      variant: z.enum(["glass", "bar"]).optional().describe("glass (default, tvOS): a translucent pill centred at the top, the screen's title as a lockup on the left; bar (Fire TV): your avatar, then text tabs on the left with a dot on the current one, actions at the far right"),
      avatar: z.string().min(1).max(2).optional().describe("bar only: your initial, in a ring of your color"),
      actions: z.array(z.object({ icon, label: text(24), action: binding.optional() })).max(2).optional().describe("bar only: 1-2 icon buttons at the far right (settings)"),
    }),
    description: "The top tab bar, with the screen's lockup and your agent's bar in the same header row. Moving focus along it switches tabs; Down enters the tab's content; Back returns here. Each child is one tab's content (a TVSection, TVShelf, TVList... or a layout of them). 2-7 short tabs. Its tabs fire select (the tab became current), itemPress, itemDoubleClick, itemContextMenu, itemLongPress, itemHoverStart and itemHoverEnd (focus is hover on a TV), with /event/item the tab.",
    slots: {
      leading: "The left of the header row instead of the lockup (glass) or the avatar (bar)",
      trailing: "The right of the header row instead of the bar's actions (the lead's bar stays)",
      tab: "One tab's inside ($item: {id, index, label, icon, badge, selected}); the tab keeps focus and selection",
    },
  },
  TVSection: {
    group: "tv",
    props: z.object({
      title: z.string().max(60).optional().describe("Row title, in the TV headline style (30, bold)"),
      caption: z.string().max(80).optional().describe("A muted line beside the title that follows focus: while a card inside is focused it says what that card is (\"r-x · 2 threads working\"), else this"),
      columns: z.number().int().min(1).max(6).optional().describe("Equal columns on the tvOS grid (40-unit gutters), default 1"),
      gap: z.enum(["normal", "tight"]).optional().describe("Space between rows: normal (60), or tight (34) for a home tab that should fit one screen (hero, shelf, pills)"),
    }),
    description: "A titled row on the TV grid, laying its children out in 1-6 equal columns: 4 TVStatTiles, 2 TVCharts, a TVChart beside a TVList, a TVButtonRow. With columns 1 it stacks a tab's rows.",
    slots: { header: `The row's head instead of title and caption ${HEADER_ITEM}` },
  },
  TVShelf: {
    group: "tv",
    props: z.object({
      title: z.string().max(60).optional(),
      caption: z.string().max(80).optional().describe("A muted line beside the title that follows focus (the focused card's \"title · activity\"), else this (\"Each tile is a project agent\")"),
      source: z.enum(["threads", "projects"]).optional().describe("Live cards: threads (agent threads; selecting one selects it) or projects (one card per project agent with its rollup: working, waiting, failed); omit to use TVCard children"),
      cardStyle: cardStyle.optional().describe("How live cards look. threads: agent (default: glyph tile, mono project, status shape, title, activity line, progress edge), lockup or tile. projects: project-pill (default: tvOS pills with a needs dot) or project-tile (Fire TV tinted tiles)"),
      filter: threadFilter,
      project: z.string().max(80).optional().describe("Only this project's threads (with source threads)"),
      limit: z.number().int().min(1).max(30).optional().describe("Most cards to show (live sources, default 12)"),
      cardSize: z.enum(["small", "medium", "large"]).optional().describe("lockup/tile: small 260, medium 410 (default), large 560 units wide. agent: medium 420×236 with an activity line, small 400×225 compact (Fire TV), large 560"),
      create: z.boolean().optional().describe("source projects: end with a \"New project\" card"),
      createLabel: z.string().max(24).optional().describe("The create card's label (default \"New project\")"),
      createAction: binding.optional().describe("What the create card does (default: opens Projects)"),
      empty: z.string().max(80).optional().describe("What it says when there's nothing to show"),
    }),
    description: `A horizontal shelf (a Top Shelf-style row) of focusable cards that scrolls sideways as focus moves, bleeding to the screen's edges. It remembers the last focused card. Children are TVCard elements, or set source \"threads\" (agent cards) or \"projects\" (project pills or tiles, from the live project rollup). Its cards feed a TVHero variant focus on the same screen. ${ITEM_EVENTS_NOTE} (Live cards; focus is hover on a TV; selecting a card selects its thread.)`,
    slots: {
      header: `The shelf's head instead of title and caption ${HEADER_ITEM}`,
      item: "A live card's inside ($item: threads {id, threadId, kind, title, project, glyph, status, statusWord, line, caption}; projects the same with {working, waiting, failed, total}, threadId the manager); the card keeps its size, focus, lift and hero feature",
      empty: "What an empty shelf shows",
      create: "The create card's inside (source projects with create)",
    },
  },
  TVCard: {
    group: "tv",
    props: z.object({
      title: text(60), subtitle: z.string().max(80).optional(),
      icon: icon.optional().describe("lockup/tile: the art, this icon on a tone gradient; create: the icon (default plus)"),
      tone: tone.optional(),
      badge: z.string().max(12).optional().describe("A short label on the art (\"LIVE\", \"3\")"),
      status: z.string().max(24).optional().describe("agent and project styles: one of provisioning, working, idle, waiting, failed, done (drawn as its shape, with the word for readers). lockup/tile: a short status before the subtitle"),
      progress: z.number().min(0).max(1).optional().describe("0-1: a progress bar on the art (agent: the bottom edge)"),
      size: z.enum(["small", "medium", "large"]).optional(),
      style: cardStyle.optional().describe("lockup (default): title under the art; tile: title on the art; agent: a thread card; project-pill / project-tile: a project agent; create: the \"New project\" tile"),
      glyph: glyph.optional().describe("agent and project styles: the project's monogram"),
      project: z.string().max(40).optional().describe("agent: the project's name, in mono at the top"),
      line: z.string().max(80).optional().describe("agent: the activity line (\"Making sidebar rows 66pt on tvOS\")"),
      tint: z.number().int().min(1).max(4).optional().describe("project-tile: its tint, 1-4 (green, amber, blue, purple)"),
      caption: z.string().max(80).optional().describe("What the shelf's caption says while this card is focused"),
      description: z.string().max(200).optional().describe("agent and project styles: what a TVHero variant focus says about it"),
      autofocus: z.boolean().optional().describe("Start focus here (one per screen)"),
      action: binding.optional(),
    }),
    description: "A focusable card for a TVShelf (or TVSection). Styles: lockup and tile (icon art), agent (a thread), project-pill and project-tile (a project agent), create. On focus it lifts with a sheen, or rings, per the screen's focusStyle (a highlight under reduce motion). A status is always a shape plus a word, never color alone. Wire action or on.press.",
    slots: {
      art: "lockup/tile: the art's inside (icon, badge); agent: the top line (glyph, project); project styles: the glyph",
      body: "The text: lockup: under the art; agent: title and activity line; project and create: the name",
      overlay: "On top: tile: the title on the art; agent and project-tile: the corner status",
      footer: "The bottom edge instead of the progress bar",
    },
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
    slots: { label: "The label line (icon and label)", value: "The big number", footer: "The line under it instead of delta", trend: "Instead of the sparkline" },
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
    slots: { header: "The head instead of title, latest value and summary (the chart's spoken summary stays)" },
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
    description: `A TV-sized list: big rows (at least 66 units) with an icon, title, subtitle and value; the focused row turns bright and lifts. Up to 12 rows; no dense tables. ${ITEM_EVENTS_NOTE} (Focus is hover on a TV; select fires for live thread rows.)`,
    slots: {
      header: "The head instead of the title",
      item: "One row's inside ($item: the item as given, or a live thread {id, threadId, title, subtitle, value, icon, tone, status}); the row keeps focus, lift and press",
      empty: "What an empty list shows",
    },
  },
  TVButtonRow: {
    group: "tv",
    props: z.object({
      label: text(60).describe("Accessible name for the group"),
      buttons: z.array(z.object({
        label: text(32), icon: icon.optional(),
        role: z.enum(["default", "primary", "destructive"]).optional().describe("At most two primary buttons"),
        waveform: z.boolean().optional().describe("A moving audio waveform before the label (\"Listen to brief\")"),
        agent: z.boolean().optional().describe("Your agent's mint dot before the label (\"Ask your agent\")"),
        action: binding.optional(),
      })).min(1).max(5).optional().describe("Its buttons; or give TVButton children (drawn after these)"),
    }),
    description: "A row of 1-5 large TV buttons: pills under the lift focus style, rounded under the ring (where the primary fills with the accent); bright when focused. Give buttons, or TVButton children to design each one.",
  },
  TVButton: {
    group: "tv",
    props: z.object({
      label: text(32).describe("Its text, and its name for readers when the content slot draws it"),
      icon: icon.optional(),
      role: z.enum(["default", "primary", "destructive"]).optional(),
      waveform: z.boolean().optional().describe("A moving audio waveform before the label"),
      agent: z.boolean().optional().describe("Your agent's mint dot before the label"),
      autofocus: z.boolean().optional().describe("Start focus here (one per screen)"),
      action: binding.optional(),
    }),
    description: "One large TV button, focusable by the remote: in a TVButtonRow, or in a TVHero's or TVAlert's actions/trigger slot. Wire action or on.press.",
    slots: { content: "The button's inside instead of icon and label (it stays the focusable button)" },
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
    slots: {
      body: "Drawn instead of the message (the title stays: it names the alert)",
      trigger: "The trigger button's inside (it stays the button that presents the alert; Back still cancels)",
    },
  },
  TVHero: {
    group: "tv",
    props: z.object({
      variant: z.enum(["banner", "focus"]).optional().describe("banner (default): a featured panel; focus: follows focus, showing the focused agent card"),
      eyebrow: z.string().max(60).optional().describe("banner: a short accent line above the title (\"From your lead agent · on jarvis\")"),
      title: z.string().min(1).max(60).optional().describe("banner: required. focus: shown until a card is focused"),
      summary: z.string().max(200).optional().describe("banner: one or two sentences (or set source brief)"),
      source: z.enum(["brief"]).optional().describe("banner: brief writes the summary from your threads (\"Two threads are running, one is ready for review, and two need you.\")"),
      icon: icon.optional().describe("banner: large art on the right; omit for the orbit art (your agent's dot with project glyphs around it)"),
      tone: tone.optional().describe("banner: its tint and eyebrow color (default accent)"),
      pages: z.number().int().min(2).max(8).optional().describe("banner: pager dots, when it's one of several"),
      askAction: binding.optional().describe("focus: what \"Ask your agent\" does (default: opens your agent's conversation)"),
    }),
    description: "A hero at the top of a TV screen. banner (Fire TV): a rounded panel with an accent eyebrow, a 76-unit title, a summary and children under the text (one TVButtonRow, e.g. \"Listen to brief\" with waveform and \"Review the 2 that need you\"), orbit art and pager dots. focus (tvOS): no panel and no children; it shows whichever agent card (thread or project, from the shelves on the screen) is focused: glyph and eyebrow, an 84-unit title, its status shape and word with the activity line, a description, and buttons for the item (\"Open thread\", \"Decide now\" when waiting, \"Open project\") and \"Ask your agent\". One focus hero per screen; use backdrop orbit with it.",
    slots: {
      art: "banner: the right-hand art instead of the orbit or icon",
      body: "banner: the text instead of eyebrow, title and summary",
      actions: "banner: the buttons under the text instead of its children (TVButtons). focus: the buttons for the focused card ($item: its feature {kind, glyph, eyebrow, title, status, statusWord, line, desc, action, threadId}); use TVButtons",
      pager: "banner: instead of the pager dots",
      feature: "focus: the text for the focused card ($item: its feature, as in actions; until one is focused {title, desc} from the hero's props)",
    },
  },
  TVVoiceHint: {
    group: "tv",
    props: z.object({
      label: z.string().min(1).max(60).optional().describe("Default \"Hold to talk to your agent\""),
      placement: z.enum(["corner", "inline"]).optional().describe("corner (default): pinned to the bottom right of the screen; inline: at the right end of the next row's title line (put it just before that shelf)"),
    }),
    description: "A quiet hint that the remote's voice button talks to your agent: a microphone in a ring and one line. Never focusable; at most one per screen.",
  },
} as const;
