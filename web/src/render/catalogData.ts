// Catalog group: data views (stream F): Table and Kanban (of any rows, usually a data source),
// DiffView, LogStream, SourcesPanel. Spread into BLOCKS in catalog.ts; each entry renders through
// registryData.tsx (spread into registry.tsx) with blocks/data.tsx, the server checks what its
// schema can't in internal/rux/next_validate_data.go, and the terminal draws it through termui/kit
// in internal/rux/termui/blocks_data.go.
//
// An entry is { group, props, description } (BlockDef in catalog.ts): group is the agent guide's
// section ("layout" | "content" | "controls" | "rux" | "tv"), props a zod object (.describe()
// every prop: it becomes the guide and guide.json's JSON Schema), description says when to use it.

import { z } from "zod";
import type { BlockDef } from "./catalog";
import { ITEM_EVENTS_NOTE } from "./itemEvents";
import { SIGNAL_STATUSES } from "../ds/signalsModel";
import { LOG_LEVELS, SOURCE_STATES } from "../blocks/dataModel";

const title = z.string().min(1).max(60).optional().describe("A title over it (an eyebrow); omit inside a titled pane");
const thread = z.string().min(1).max(80);
const status = z.enum(SIGNAL_STATUSES);
// The slots every data view shares (its Frame): the title row's two ends and the "nothing here" state.
const header = "Replaces the title (the eyebrow and its count) at the top left";
const actions = "Replaces the meta at the top right (the sort and count, the file count and layout switch, the thread's name)";
const empty = "What it shows with nothing to show";

export const DATA_BLOCK_NAMES = ["Table", "Kanban", "DiffView", "LogStream", "SourcesPanel"] as const;

export const DATA_BLOCKS = {
  Table: {
    group: "content",
    props: z.object({
      title,
      rows: z.array(z.unknown()).max(1000).describe('The rows, usually a data source: {"$state": "/data/<source>"}; or rows you write, each {columnKey: value}'),
      columns: z.array(z.object({
        key: z.string().min(1).max(64).describe('The row field it shows ("usage/usd" reads a nested one)'),
        label: z.string().min(1).max(24).describe("Its header (shown in caps)"),
        kind: z.enum(["text", "mono", "number", "money", "bytes", "status", "age"]).optional().describe("status draws a status as its shape + word (running, idle, failed… map to the six signal states); age shows a time as 5m; mono for ids, paths, branches; number, money and bytes right-aligned"),
        align: z.enum(["left", "right"]).optional(),
        optional: z.boolean().optional().describe("Hidden when the table is narrow (a phone)"),
      })).min(1).max(8).optional().describe("The columns (1-8); without them, the first row's fields"),
      sort: z.string().regex(/^[A-Za-z0-9_./-]{1,64}(:(asc|desc))?$/, '"key" or "key:desc"').optional().describe('The starting sort, "status" or "cost:desc"; headers (and s) change it'),
      limit: z.number().int().min(1).max(1000).optional().describe("At most this many rows"),
      select: z.string().max(64).optional().describe('The field selecting a row writes (default: its "thread", else its "id")'),
      selectPath: z.string().regex(/^\//).max(80).optional().describe("Where it writes it (default /selection/thread, which Chat, ThreadInfo and LogStream follow)"),
    }),
    description: 'A dense table of any rows: caps headers over a rule, a status column drawn as shape + word, the selected row tinted. Sortable (click a header, or s); ↑↓ move, ↵ selects. On a phone the optional columns drop. E.g. threads: {"rows": {"$state": "/data/jobs"}, "columns": [{"key": "title", "label": "Thread"}, {"key": "status", "label": "Status", "kind": "status"}, {"key": "updated", "label": "Age", "kind": "age"}, {"key": "cost", "label": "Cost", "kind": "money"}]}. Design cells in the cell slot (one template for every cell; $item.column says which). ' + ITEM_EVENTS_NOTE,
    slots: {
      header, actions, empty,
      cell: "Every cell's content, drawn per cell ($item: {row, column, value}: the source row, the column's key, the raw field); the row keeps selection and keys",
    },
  },
  Kanban: {
    group: "content",
    props: z.object({
      title,
      groups: z.array(z.unknown()).max(12).optional().describe('Lanes from a source with groupBy: {"$state": "/data/<source>"} (each {key, count, items}); the card fields below read its items'),
      laneOrder: z.array(z.string().max(40)).max(12).optional().describe('groups: the lanes in this order (by key), e.g. ["working", "idle", "failed"]; others follow'),
      cardTitle: z.string().max(64).optional().describe("groups: the card title field (default title)"),
      cardSubtitle: z.string().max(64).optional().describe("groups: the muted second line's field"),
      cardStatus: z.string().max(64).optional().describe("groups: the status field (default status); colors and shapes the card"),
      cardId: z.string().max(64).optional().describe("groups: the field selecting a card writes (default id)"),
      selectPath: z.string().regex(/^\//).max(80).optional().describe("Where selecting writes it (default /selection/thread)"),
      lanes: z.array(z.object({
        title: z.string().min(1).max(30),
        status: status.optional().describe("Colors and shapes the lane title; its cards' default status"),
        cards: z.array(z.object({
          title: z.string().min(1).max(80), sub: z.string().max(80).optional().describe("The muted second line"),
          status: status.optional(), thread: thread.optional().describe("Selecting the card selects this thread"),
        })).max(30).optional(),
      })).min(1).max(6).optional().describe("Or lanes you write: 1-6 lanes of cards"),
    }),
    description: 'A board of any rows in lanes: lane titles in their status\'s shape and tone with a count, two-line cards (status shape + title; a muted line). ←→ between lanes, ↑↓ between cards, ↵ selects. On a phone the lanes become a segmented control. E.g. jobs by status: a source {"from": "jobs", "groupBy": "status"} and {"groups": {"$state": "/data/byStatus"}, "laneOrder": ["running", "idle", "failed"], "cardSubtitle": "project"}. Give it a wide panel. Its cards are its rows. ' + ITEM_EVENTS_NOTE,
    slots: {
      header, empty,
      lane: "A lane's title, drawn per lane ($item: {key, title, count, status})",
      card: "A card's content, drawn per card ($item: the card's row: the group's item, or the card you wrote); the card keeps focus and selection",
    },
  },
  DiffView: {
    group: "rux",
    props: z.object({
      title,
      patch: z.string().max(200000).optional().describe("A unified diff (git diff output) to show"),
      src: z.string().regex(/^\/api\/threads\//, "a /api/threads/… URL").max(400).optional().describe("Or a URL of a thread's file holding a unified diff (/api/threads/…)"),
      path: z.string().max(300).optional().describe("Start on this file of the diff"),
      mode: z.enum(["unified", "split"]).optional().describe("unified (default) or split: the two versions side by side (unified on a phone)"),
    }),
    description: "A diff, the way the Code workspace and the terminal show one: the file path with +/− counts, line numbers, removed lines in red and added in the agents' green, unified or side by side. Several files get a file list; ]c / [c jump between changes. Give patch (or src). Wide panel. Its files fire select, itemPress, itemDoubleClick, itemContextMenu, itemLongPress, itemHoverStart and itemHoverEnd, with /event/item the file {name, add, del, status}.",
    slots: {
      header, actions, empty,
      file: "A file in the file list, drawn per file ($item: {name, add, del, status}); shown with several files",
      fileHeader: "The bar over the diff ($item: the file shown, {name, add, del, status})",
      footer: "Replaces the key hints under the diff",
    },
  },
  LogStream: {
    group: "rux",
    props: z.object({
      title,
      source: z.enum(["thread", "static"]).optional().describe("thread (default): a thread's tool calls, words and notes as they happen; static: your lines"),
      thread: thread.optional().describe('thread: a thread id; omit (or "selected") to follow /selection/thread'),
      levels: z.array(z.enum(LOG_LEVELS)).max(3).optional().describe("The levels shown at first (default all); filter chips change it"),
      style: z.enum(["log", "run"]).optional().describe("log (default): time · level · source · text; run: a run's steps as ✓ / ✕ / working + text + muted meta (test output, a build)"),
      follow: z.boolean().optional().describe("Keep to the newest line (default true; scrolling up pauses it)"),
      lines: z.array(z.object({
        time: z.string().max(12).optional(), level: z.enum(LOG_LEVELS).optional(), source: z.string().max(24).optional(),
        text: z.string().min(1).max(300), meta: z.string().max(80).optional().describe("Muted after the text"),
        step: z.enum(["ok", "fail", "run"]).optional().describe("run style: ✓, ✕ or a working arc"),
      })).max(500).optional().describe("static: the lines, oldest first"),
    }),
    description: "A live log in mono: filter chips by level, \"following ● live\", then time, level (info in mint, warn amber, error red), source and text per line. From a thread (its tool calls and words, live) or lines you give; style run draws a run's steps (✓ passes, ✕ failures, an arc for the running one) like a terminal's test output. Fills its panel.",
    slots: {
      header, actions, empty,
      toolbar: "Replaces the filter bar (level chips and following)",
      line: "A line, drawn per line ($item: {time, level, source, text, meta?, step?, agent?})",
    },
  },
  SourcesPanel: {
    group: "rux",
    props: z.object({
      title,
      items: z.array(z.object({
        name: z.string().min(1).max(80).describe('A folder ("~/Developer/r-x") or a service ("github")'),
        kind: z.enum(["folder", "service"]),
        state: z.enum(SOURCE_STATES).describe("watching (folder) / connected (service) are healthy; sign-in needs you (amber); unreachable is muted"),
        detail: z.string().max(60).optional(),
      })).max(30).optional().describe("The sources to show. rux has no source health yet: list them from what you know, or leave out for an empty panel that says so"),
    }),
    description: "The folders (▸) and services (›) agents read, each with a health dot and word: watching, connected, sign in again, unreachable. Folders first. A sidebar or inspector panel; the lead's context made visible.",
    slots: {
      header, actions, empty,
      item: "A source's row, drawn per source ($item: {name, kind, state, detail})",
    },
  },
} as const satisfies Record<string, BlockDef>;
