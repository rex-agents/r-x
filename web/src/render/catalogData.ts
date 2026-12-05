// Catalog group: data views (stream F): Table, Kanban, DiffView, LogStream, HealthPanel,
// ProcessMonitor, SourcesPanel. Spread into BLOCKS in catalog.ts; each entry renders through
// registryData.tsx (spread into registry.tsx) with blocks/data.tsx, the server checks what its
// schema can't in internal/rux/next_validate_data.go, and the terminal draws it through termui/kit
// in internal/rux/termui/blocks_data.go.
//
// An entry is { group, props, description } (BlockDef in catalog.ts): group is the agent guide's
// section ("layout" | "content" | "controls" | "rux" | "tv"), props a zod object (.describe()
// every prop: it becomes the guide and guide.json's JSON Schema), description says when to use it.

import { z } from "zod";
import type { BlockDef } from "./catalog";
import { SIGNAL_STATUSES } from "../ds/signalsModel";
import { LOG_LEVELS, SOURCE_STATES } from "../blocks/dataModel";

const title = z.string().min(1).max(60).optional().describe("A title over it (an eyebrow); omit inside a titled pane");
const thread = z.string().min(1).max(80);
const status = z.enum(SIGNAL_STATUSES);
const key = z.string().regex(/^[A-Za-z0-9_-]{1,32}$/, "letters, digits, - and _");
const cell = z.union([z.string().max(200), z.number(), z.null()]);

export const DATA_BLOCK_NAMES = ["Table", "Kanban", "DiffView", "LogStream", "HealthPanel", "ProcessMonitor", "SourcesPanel"] as const;

export const DATA_BLOCKS = {
  Table: {
    group: "rux",
    props: z.object({
      title,
      source: z.enum(["threads", "guests", "static"]).optional().describe("threads (default): live job threads (ID, thread, project, status, age, cost); guests: the host's VM guests (guest, thread, state, cpu, mem); static: your columns and rows"),
      filter: z.enum(["active", "all", "working", "waiting"]).optional().describe("threads: which (default active; all includes finished)"),
      project: z.string().max(80).optional().describe("threads: only this project's (project id)"),
      columns: z.array(z.object({
        key: key.describe("The row field it shows"),
        label: z.string().min(1).max(24).describe("Its header (shown in caps)"),
        kind: z.enum(["text", "mono", "number", "money", "status", "age"]).optional().describe("status draws a status word as its shape + word (the value must be provisioning|working|idle|waiting|failed|done); mono for ids, paths, branches; number/money right-aligned"),
        align: z.enum(["left", "right"]).optional(),
        optional: z.boolean().optional().describe("Hidden when the table is narrow (a phone)"),
      })).min(1).max(8).optional().describe("static: the columns (1-8). For threads/guests, the columns to keep, by key"),
      rows: z.array(z.record(z.string(), cell)).max(200).optional().describe('static: the rows, each {columnKey: value}; an "id" field names the row; a "thread" field makes selecting it select that thread'),
      sort: z.string().regex(/^[A-Za-z0-9_-]{1,32}(:(asc|desc))?$/, '"key" or "key:desc"').optional().describe('The starting sort, "status" or "cost:desc"; headers (and s) change it'),
      limit: z.number().int().min(1).max(200).optional().describe("At most this many rows"),
    }),
    description: "A dense table: caps headers over a rule, rows with a status column drawn as shape + word, the selected row tinted. Live threads (selecting a row sets /selection/thread, which Chat, DiffView and LogStream follow), the host's guests, or static columns and rows you give. Sortable (click a header, or s); ↑↓ move, ↵ selects. On a phone the optional columns drop. Use for scanning many things at once; for a few, a ThreadList reads better.",
  },
  Kanban: {
    group: "rux",
    props: z.object({
      title,
      group: z.enum(["status", "project"]).optional().describe("status (default): lanes working, waiting, failed (only when some), idle, done; project: a lane per project with live threads"),
      source: z.enum(["threads", "static"]).optional().describe("threads (default): live job threads (no lead, no managers); static: your lanes"),
      project: z.string().max(80).optional().describe("threads by status: only this project's"),
      showDone: z.boolean().optional().describe("threads by status: the done lane (default true; its 5 latest)"),
      lanes: z.array(z.object({
        title: z.string().min(1).max(30),
        status: status.optional().describe("Colors and shapes the lane title; its cards' default status"),
        cards: z.array(z.object({
          title: z.string().min(1).max(80), sub: z.string().max(80).optional().describe("The muted second line: project · age"),
          status: status.optional(), thread: thread.optional().describe("Selecting the card selects this thread"),
        })).max(30).optional(),
      })).min(1).max(6).optional().describe("static: 1-6 lanes of cards"),
    }),
    description: "A board: lanes by status (title in its status's shape and tone, with a count) holding two-line cards (status shape + title; project · age). Waiting cards carry the amber border. ←→ between lanes, ↑↓ between cards, ↵ selects the thread (/selection/thread). On a phone the lanes become a segmented control. Use to see where every job stands; give it a wide panel.",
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
    description: "A diff, the way the Code workspace and the terminal show one: the file path with +/− counts, line numbers, removed lines in red and added in the agents' green, unified or side by side. Several files get a file list; ]c / [c jump between changes. Give patch (or src). Wide panel.",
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
  },
  HealthPanel: {
    group: "rux",
    props: z.object({
      title,
      stats: z.array(z.object({
        label: z.string().min(1).max(20), value: z.string().min(1).max(16),
        tone: z.enum(["agent", "needs", "danger", "you", "muted", "text"]).optional().describe("agent = good (mint), needs = amber, danger = red"),
        sub: z.string().max(24).optional(),
      })).max(4).optional().describe('Numbers rux doesn\'t know yet, first in the line: [{label:"tests", value:"98.4%", tone:"agent"}, {label:"open PRs", value:"3"}]'),
      showHost: z.boolean().optional().describe("The host's cpu (with a sparkline), memory and the token window meters (default true)"),
      showProjects: z.boolean().optional().describe("Threads by project as bars, amber where one waits (default true)"),
    }),
    description: "At-a-glance health: a line of numbers (working, needs you, failed, plus any you add), the host's cpu/mem/token meters, and threads by project as bars (mint, amber where something waits, red where one failed). The lead chat's right column; good in a sidebar or inspector.",
  },
  ProcessMonitor: {
    group: "rux",
    props: z.object({
      title,
      showAsleep: z.boolean().optional().describe("Also list guests that aren't running"),
    }),
    description: "Like top, for agents: the host's cpu and memory meters and a summary, then one row per running guest: guest, agent (its thread), project, state (shape + word), cpu, mem and its current step. Busiest first; selecting a row selects its thread. Wide panel.",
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
  },
} as const satisfies Record<string, BlockDef>;
