// Catalog group: primitives. The small pieces every composite block is drawn from, exposed so a
// workspace can build its own row, node, card, header or popup in a block's slots (slots.tsx), or
// anywhere else. React: render/registryPrimitives.tsx; terminal: internal/rux/termui/blocks_primitives.go.

import { z } from "zod";
import { ICON_NAMES } from "../ds/icons";
import { REGIONS } from "../ds/libraryTokens";
import type { BlockDef } from "./catalog";

const tone = z.enum(["default", "muted", "accent", "success", "warning", "danger", "info"]);
const size = (min: number, max: number, d: string) => z.number().min(min).max(max).optional().describe(d);
const status = z.string().max(40).describe('A status: provisioning, working, idle, waiting, failed, done, or a thread status (running, asleep, error…) mapped to one');

export const PRIMITIVE_BLOCK_NAMES = [
  "Icon", "StatusShape", "GlyphTile", "CountBadge", "PresenceDot", "Avatar", "Chip", "Kbd", "Spinner", "Sparkline",
  "Markdown", "Image", "HighlightText", "SectionHeader", "Empty", "Spacer", "Box", "Region", "ScrollArea", "Pressable", "Popover", "List",
] as const;

export const PRIMITIVE_BLOCKS = {
  Icon: {
    group: "primitives",
    props: z.object({ name: z.enum(ICON_NAMES), size: size(8, 64, "Pixels (16)"), tone: tone.optional(), label: z.string().max(60).optional().describe("Read to screen readers; without one it's decorative") }),
    description: "An icon from the icon set.",
  },
  StatusShape: {
    group: "primitives",
    props: z.object({ status, size: size(6, 40, "Pixels (12)"), label: z.boolean().optional().describe("Also show the status word") }),
    description: "A status drawn as a shape, never color alone: dashed ring provisioning, turning arc working, ring idle, amber dot waiting, ✕ failed, ✓ done.",
  },
  GlyphTile: {
    group: "primitives",
    props: z.object({
      glyph: z.string().max(3).describe('Two letters ("rx"); use {"$computed": "monogram"} for a name'),
      size: size(14, 96, "Pixels (28)"),
      variant: z.enum(["workspace", "manager", "new", "tinted"]).optional(),
      active: z.boolean().optional(),
      status: status.optional(),
      badge: z.number().int().min(0).max(999).optional().describe("An amber count in the corner"),
      label: z.string().max(60).optional(),
    }),
    description: "A rounded letter tile: a workspace, project or manager agent.",
  },
  CountBadge: {
    group: "primitives",
    props: z.object({ count: z.number().int().min(0).max(9999).optional().describe("Leave out for a dot"), tone: z.enum(["needs", "agent", "muted", "danger"]).optional(), ping: z.boolean().optional().describe("Pulses once (new)"), label: z.string().max(60).optional() }),
    description: "An amber count or dot: how many wait on the person.",
  },
  PresenceDot: {
    group: "primitives",
    props: z.object({ kind: z.enum(["lead", "helper"]).optional(), state: z.enum(["ready", "listening", "thinking", "working", "needs", "asleep"]).optional(), size: size(6, 40, "Pixels (12)"), label: z.string().max(60).optional() }),
    description: "The lead's filled mint dot in its state (breathing when thinking), or a helper's hollow dot.",
  },
  Avatar: {
    group: "primitives",
    props: z.object({ name: z.string().max(60).optional().describe("Initials come from it"), src: z.string().max(2000).optional().describe("An image URL"), size: size(16, 96, "Pixels (28)"), tone: tone.optional(), shape: z.enum(["circle", "rounded"]).optional() }),
    description: "A person or agent as a circle: an image, else initials.",
  },
  Chip: {
    group: "primitives",
    props: z.object({
      kind: z.enum(["tag", "thread", "pr", "source", "mention"]),
      label: z.string().min(1).max(80),
      status: status.optional().describe("thread: its status shape"),
      source: z.enum(["folder", "file", "service"]).optional(),
      health: z.enum(["ok", "needs", "off"]).optional(),
      href: z.string().max(2000).optional(),
    }),
    description: "A small inline object: a tag, a thread with its status, a PR, a source with its health, a mention.",
  },
  Kbd: {
    group: "primitives",
    props: z.object({ keys: z.string().min(1).max(30).describe('"⌘K", "Enter"') }),
    description: "A key cap.",
  },
  Spinner: { group: "primitives", props: z.object({ label: z.string().max(60).optional() }), description: "An activity spinner." },
  Sparkline: {
    group: "primitives",
    props: z.object({ data: z.array(z.number()).max(500).describe('Numbers, e.g. {"$state": "/data/turns"} with a source that keeps history, or {"$computed": "pluck"}'), height: size(12, 200, "Pixels (32)"), width: size(24, 800, "Pixels (fills)") }),
    description: "A tiny line of a series, no axes.",
  },
  Markdown: {
    group: "primitives",
    props: z.object({ text: z.string().max(20000), size: z.enum(["sm", "md", "lg"]).optional(), clamp: z.number().int().min(1).max(20).optional().describe("Show at most this many lines") }),
    description: "Markdown text: paragraphs, lists, code, tables, links.",
  },
  Image: {
    group: "primitives",
    props: z.object({ src: z.string().min(1).max(4000), alt: z.string().max(200).describe('What it shows; "" if decorative'), fit: z.enum(["cover", "contain"]).optional(), width: size(8, 4000, "Pixels"), height: size(8, 4000, "Pixels"), radius: z.enum(["none", "sm", "md", "lg", "pill"]).optional(), zoom: z.boolean().optional().describe("Opens full size on press") }),
    description: "An image.",
  },
  HighlightText: {
    group: "primitives",
    props: z.object({ text: z.string().max(400), query: z.string().max(100).optional().describe('What to mark, e.g. {"$state": "/nav/query"}'), mono: z.boolean().optional() }),
    description: "One line of text with the parts matching a query marked.",
  },
  SectionHeader: {
    group: "primitives",
    props: z.object({ text: z.string().min(1).max(60), count: z.number().int().min(0).optional() }),
    slots: { actions: "Buttons or a MenuButton at the trailing end" },
    description: "An eyebrow section header (uppercase, muted) with an optional count.",
  },
  Empty: {
    group: "primitives",
    props: z.object({ title: z.string().max(80).optional(), text: z.string().max(300).optional(), icon: z.enum(ICON_NAMES).optional() }),
    slots: { actions: "Buttons under the text" },
    description: "An empty state: an icon, a short title, a line of text and actions.",
  },
  Spacer: {
    group: "primitives",
    props: z.object({ size: z.number().min(0).max(12).optional().describe("Fixed space in theme units; leave out to push the next items to the end of a Row") }),
    description: "Space: fixed, or as much as there is (pushes what follows to the end).",
  },
  Box: {
    group: "primitives",
    props: z.object({
      padding: z.number().min(0).max(12).optional(), paddingX: z.number().min(0).max(12).optional(), paddingY: z.number().min(0).max(12).optional(),
      material: z.enum(["none", "card", "glass", "popover", "sunken", "accent", "tint"]).optional().describe("Its surface (none)"),
      radius: z.enum(["none", "sm", "md", "lg", "pill", "bubble"]).optional(),
      border: z.boolean().optional(), tone: tone.optional().describe("Tints text and a tint material"),
      direction: z.enum(["column", "row"]).optional().describe("How its children flow (column)"),
      gap: z.number().min(0).max(12).optional(), align: z.enum(["start", "center", "end", "stretch", "baseline"]).optional(), justify: z.enum(["start", "center", "end", "between"]).optional(),
      grow: z.boolean().optional().describe("Takes the space left in its parent"), width: size(0, 4000, "Pixels"), height: size(0, 4000, "Pixels"), minWidth: size(0, 4000, "Pixels"), maxWidth: size(0, 4000, "Pixels"),
      wrap: z.boolean().optional(), truncate: z.boolean().optional().describe("Clip overflowing text with …"),
    }),
    description: "A box: padding, a surface, a radius and a border, laying its children out in a column or row. The general container for hand-built rows, cards and headers.",
  },
  Region: {
    group: "primitives",
    props: z.object({ region: z.enum(REGIONS), label: z.string().max(60).optional() }),
    description: "Paints its children in one of the theme's regions (sidebar, rail, chrome…), as the built-in sidebars and headers are; blocks inside take the region's colors.",
  },
  ScrollArea: {
    group: "primitives",
    props: z.object({ direction: z.enum(["vertical", "horizontal", "both"]).optional(), maxHeight: size(40, 4000, "Pixels; leave out to fill"), label: z.string().max(60).optional() }),
    description: "Scrolls its children when they don't fit.",
  },
  Pressable: {
    group: "primitives",
    props: z.object({
      label: z.string().max(100).optional().describe("Its accessible name, if its contents don't say it"),
      selected: z.boolean().optional(), current: z.boolean().optional().describe("The current page or item (aria-current)"), disabled: z.boolean().optional(),
      href: z.string().max(2000).optional().describe("Makes it a link"), variant: z.enum(["plain", "row", "card", "tile"]).optional().describe("plain: no look; row, card, tile: hover and selection tones and a focus ring"),
    }),
    description: "Makes its children one button (or link): bind on.press, doubleClick, longPress, contextMenu… Use it for hand-built rows, tiles, cards and nodes.",
  },
  Popover: {
    group: "primitives",
    props: z.object({
      openOn: z.enum(["hover", "press", "longPress", "contextMenu", "focus", "state"]).optional().describe("hover (default): a hover card that also opens on keyboard focus; state: only when open is true"),
      open: z.boolean().optional().describe('Bind with {"$bindState": "/ui/pop"} to open it from actions'),
      placement: z.enum(["top", "bottom", "start", "end", "top start", "bottom start", "top end", "bottom end"]).optional(),
      delay: z.number().min(0).max(3000).optional().describe("Milliseconds before a hover opens it (400)"),
      width: size(120, 640, "Pixels (280)"), label: z.string().max(80).optional(),
    }),
    slots: { content: "What it shows: any blocks (Text, KeyValue, Buttons…)" },
    description: "Its children are the anchor; the content slot floats beside it when hovered, pressed, long-pressed or right-clicked. E.g. explain an agent when its mark is hovered.",
  },
  List: {
    group: "primitives",
    props: z.object({
      rows: z.unknown().describe('Rows to list: {"$state": "/data/threads"}'),
      id: z.string().max(64).optional().describe("The id field (id)"), text: z.string().max(64).optional().describe("The field typing jumps by (title)"),
      label: z.string().min(1).max(60), selectionMode: z.enum(["none", "single", "multiple"]).optional(),
      value: z.unknown().optional().describe('The selected id (ids for multiple): bind {"$bindState": "/selection/thread"}'),
      layout: z.enum(["stack", "grid"]).optional(), minItemWidth: size(80, 600, "Pixels, grid"), gap: z.number().min(0).max(12).optional(),
    }),
    slots: { item: "One row: build it from primitives; $item is the row", empty: "Shown when there are no rows" },
    description: 'A keyboard list of any rows whose look is yours: ↑↓ (and ←→ in a grid), typing jumps, Enter fires on.action, selection bound to state. The row template goes in the item slot: {"slots": {"item": ["row"]}}. /event/item is the row on select and action.',
  },
} satisfies Record<string, BlockDef>;
