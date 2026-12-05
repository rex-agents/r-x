// Data views, the pure part (data.tsx draws them): rows for a Table and lanes for a Kanban from any
// data (usually a source, src/data), lines for a LogStream, and source states. No React here, so
// it's unit-tested (dataModel.test.ts). The terminal's twin is internal/rux/termui/blocks_data.go,
// which follows the same rules:
//
//   - statuses are threadStatus (ds/signalsModel.ts); never color alone (a shape and a word)
//   - mint means the agents (done bars, working), amber needs you, red failed

import type { ChatItem } from "../app/api";
import { field } from "../data/eval";
import { SIGNAL_STATUSES, shortAge, threadStatus, type SignalStatus, type SignalThread } from "../ds/signalsModel";

// ---------- Table ----------

export type ColumnKind = "text" | "mono" | "number" | "money" | "bytes" | "status" | "age";
export type TableColumn = { key: string; label: string; kind?: ColumnKind; align?: "left" | "right"; width?: number; optional?: boolean };
export type CellValue = string | number | null | undefined;
/** A row: its cells by column key, and what sorting compares (when it isn't the cell itself); row
 *  is the source row, what a Table's row events and cell template see. */
export type TableRow = { id: string; cells: Record<string, CellValue>; sort?: Record<string, number | string>; status?: SignalStatus; thread?: string; row?: unknown };
export type SortSpec = { key: string; dir: "asc" | "desc" };

/** Status order for sorting: what moves first, what's finished last. */
const STATUS_RANK: Record<SignalStatus, number> = { working: 0, waiting: 1, provisioning: 2, failed: 3, idle: 4, done: 5 };

export function isStatus(v: unknown): v is SignalStatus { return typeof v === "string" && (SIGNAL_STATUSES as readonly string[]).includes(v); }

/** A project as tables show it: its name when known (names, from the projects API), else its id
 *  without an owner prefix ("rex-agents/r-x" → "r-x"). */
export function projectName(p: string | undefined, names?: Record<string, string>): string { return p ? names?.[p] ?? p.replace(/^[^/]+\//, "") : ""; }

/** Rows of any data: each cell is the column's field ("usage/usd" nests). A status column maps any
 *  status word to a signal status (running → working, asleep → idle…); an age column shows a time
 *  as 5m and sorts newest first. Selecting a row writes its `select` field (default thread, else id). */
export function staticRows(columns: readonly TableColumn[], rows: readonly unknown[], now = Date.now(), select?: string): TableRow[] {
  return rows.filter((r) => r && typeof r === "object").map((raw, i) => {
    const r = raw as Record<string, unknown>;
    const cells: Record<string, CellValue> = {}, sort: Record<string, number | string> = {};
    let status: SignalStatus | undefined;
    for (const c of columns) {
      const v = field(r, c.key);
      if (c.kind === "status") {
        const st = isStatus(v) ? v : v === undefined || v === null || v === "" ? undefined : threadStatus({ status: String(v) } as SignalThread);
        cells[c.key] = st;
        if (st) { sort[c.key] = STATUS_RANK[st]; status ??= st; }
      } else if (c.kind === "age") {
        const t = typeof v === "number" ? v : Date.parse(String(v ?? ""));
        cells[c.key] = t > 0 ? shortAge(t, now) : null;
        if (t > 0) sort[c.key] = -t;
      } else if (c.kind === "bytes") {
        cells[c.key] = typeof v === "number" ? bytesShort(v) : null;
        if (typeof v === "number") sort[c.key] = v;
      } else cells[c.key] = v === undefined || v === null ? null : typeof v === "object" ? JSON.stringify(v) : (v as string | number);
    }
    const sel = select ? field(r, select) : r.thread ?? r.id;
    return { id: String(r.id ?? i), cells, status, sort, thread: sel === undefined || sel === null ? undefined : String(sel), row: raw };
  });
}

export function parseSort(s: string | SortSpec | undefined | null): SortSpec | undefined {
  if (!s) return undefined;
  if (typeof s !== "string") return s;
  const [key, dir] = s.split(":");
  return { key, dir: dir === "desc" ? "desc" : "asc" };
}

/** Sorted copy: numbers numerically, text by locale, blanks last; stable. */
export function sortRows(rows: readonly TableRow[], sort: SortSpec | undefined): TableRow[] {
  if (!sort) return [...rows];
  const val = (r: TableRow) => r.sort?.[sort.key] ?? r.cells[sort.key];
  const m = sort.dir === "desc" ? -1 : 1;
  return rows.map((r, i) => ({ r, i })).sort((a, b) => {
    const x = val(a.r), y = val(b.r);
    const bx = x === null || x === undefined || x === "", by = y === null || y === undefined || y === "";
    if (bx || by) return bx === by ? a.i - b.i : bx ? 1 : -1;
    const c = typeof x === "number" && typeof y === "number" ? x - y : String(x).localeCompare(String(y), undefined, { numeric: true });
    return c ? c * m : a.i - b.i;
  }).map((e) => e.r);
}

/** The next sort when a column is chosen: asc, then desc, then the same column asc again. */
export function nextSort(cur: SortSpec | undefined, key: string): SortSpec {
  return cur?.key === key && cur.dir === "asc" ? { key, dir: "desc" } : { key, dir: "asc" };
}

export function formatCell(v: CellValue, kind: ColumnKind | undefined): string {
  if (v === null || v === undefined || v === "") return "—";
  if (kind === "money" && typeof v === "number") return `$${v.toFixed(2)}`;
  if (kind === "number" && typeof v === "number") return v.toLocaleString("en-US");
  return String(v);
}

export function bytesShort(n: number): string {
  if (!(n > 0)) return "0";
  const u = ["B", "K", "M", "G", "T"];
  const i = Math.min(u.length - 1, Math.floor(Math.log(n) / Math.log(1024)));
  const v = n / 1024 ** i;
  return `${i >= 3 ? v.toFixed(1) : Math.round(v)}${u[i]}`;
}

// ---------- Kanban ----------

/** row is the card's source row (a group's item, or the card you wrote): a card template's $item. */
export type KanbanCard = { id: string; title: string; sub: string; status: SignalStatus; thread?: string; row?: unknown };
/** key is the group's key (or the lane's title, for lanes you write). */
export type KanbanLane = { id: string; key: string; title: string; status?: SignalStatus; cards: KanbanCard[] };

/** What a lane template sees as $item (blocks_data.go laneItem, the same shape). */
export function laneItem(l: KanbanLane) { return { key: l.key, title: l.title, count: l.cards.length, status: l.status ?? "" }; }

/** Lanes from a groupBy source ({key, count, items}): one lane per group (laneOrder first), each item
 *  a card read through the field names given. A lane whose key is a status word takes its look. */
export function groupLanes(groups: unknown, f: { order?: readonly string[]; title?: string; subtitle?: string; status?: string; id?: string } = {}): KanbanLane[] {
  if (!Array.isArray(groups)) return [];
  const gs = groups.filter((g) => g && typeof g === "object") as { key?: unknown; items?: unknown }[];
  const rank = (k: string) => { const i = f.order?.indexOf(k) ?? -1; return i < 0 ? Infinity : i; };
  const sorted = gs.map((g, i) => ({ g, i, k: String(g.key ?? "") })).sort((a, b) => rank(a.k) - rank(b.k) || a.i - b.i);
  return sorted.map(({ g, k }, li) => {
    const ls = k ? (isStatus(k) ? k : threadStatus({ status: k } as SignalThread)) : undefined;
    const items = Array.isArray(g.items) ? g.items : [];
    return {
      id: `${li}:${k}`, key: k, title: k || "(none)", status: ls,
      cards: items.map((it, ci) => {
        const sv = field(it, f.status || "status");
        const st = sv === undefined || sv === null || sv === "" ? ls ?? "idle" : isStatus(sv) ? sv : threadStatus({ status: String(sv) } as SignalThread);
        const idv = field(it, f.id || "id");
        return { id: `${li}-${ci}`, title: String(field(it, f.title || "title") ?? idv ?? ""), sub: f.subtitle ? String(field(it, f.subtitle) ?? "") : "", status: st, thread: idv === undefined || idv === null ? undefined : String(idv), row: it };
      }),
    };
  });
}

/** Static lanes from props: cards without a status take their lane's. */
export function staticLanes(lanes: readonly { title: string; status?: string; cards?: readonly { title: string; sub?: string; status?: string; thread?: string }[] }[]): KanbanLane[] {
  return lanes.map((l, i) => {
    const ls = isStatus(l.status) ? l.status : undefined;
    return {
      id: `${i}`, key: l.title, title: l.title, status: ls,
      cards: (l.cards ?? []).map((c, j) => ({ id: `${i}-${j}`, title: c.title, sub: c.sub ?? "", status: isStatus(c.status) ? c.status : ls ?? "idle", thread: c.thread, row: c })),
    };
  });
}

/** Where focus goes on a board for an arrow key: [lane, card]. Lanes with no cards are skipped
 *  left and right; the card index clamps to the lane's length. */
export function boardMove(lanes: readonly KanbanLane[], at: [number, number], key: string): [number, number] {
  let [l, c] = at;
  const has = (i: number) => (lanes[i]?.cards.length ?? 0) > 0;
  switch (key) {
    case "ArrowUp": return [l, Math.max(0, c - 1)];
    case "ArrowDown": return [l, Math.min((lanes[l]?.cards.length ?? 1) - 1, c + 1)];
    case "ArrowLeft": for (let i = l - 1; i >= 0; i--) if (has(i)) return [i, Math.min(c, lanes[i].cards.length - 1)]; return at;
    case "ArrowRight": for (let i = l + 1; i < lanes.length; i++) if (has(i)) return [i, Math.min(c, lanes[i].cards.length - 1)]; return at;
  }
  return [l, c];
}

// ---------- LogStream ----------

export type LogLevel = "info" | "warn" | "error";
export const LOG_LEVELS = ["info", "warn", "error"] as const satisfies readonly LogLevel[];
export type LogLine = {
  id: string; time: string; level: LogLevel; source: string; text: string;
  /** Muted text after it (a run step's "phone, tablet"). */
  meta?: string;
  /** A run step: ok ✓, fail ✕, run (working). */
  step?: "ok" | "fail" | "run";
  /** The source is an agent speaking (drawn in the agents' color). */
  agent?: boolean;
};

/** What a line template sees as $item: the line without its key (blocks_data.go logItem). */
export function logItem(l: LogLine): Record<string, unknown> {
  const { id: _id, ...rest } = l; // eslint-disable-line @typescript-eslint/no-unused-vars
  return Object.fromEntries(Object.entries(rest).filter(([, v]) => v !== undefined && v !== false));
}

export function clock(ts: number): string {
  const d = new Date(ts);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
}

/** A thread's conversation as log lines: tool calls (info, or error when they failed), the
 *  agent's words (info, first line), notes (warn/error by tone). Your messages and turn ends
 *  aren't log lines. */
export function threadLogLines(items: readonly ChatItem[], source: string): LogLine[] {
  const out: LogLine[] = [];
  for (const it of items) {
    switch (it.kind) {
      case "tool": out.push({ id: it.key, time: clock(it.ts), level: it.error ? "error" : "info", source, text: [it.name, it.summary && it.summary !== it.name ? it.summary : ""].filter(Boolean).join(" ") }); break;
      case "assistant": { const first = it.text.split("\n").find((l) => l.trim()) ?? ""; if (first) out.push({ id: it.key, time: clock(it.ts), level: "info", source, text: first.trim(), agent: true }); break; }
      case "note": out.push({ id: it.key, time: clock(it.ts), level: it.tone === "danger" ? "error" : it.tone === "muted" ? "info" : "warn", source, text: it.text }); break;
    }
  }
  return out;
}

export function staticLogLines(lines: readonly { time?: string; level?: string; source?: string; text: string; meta?: string; step?: string }[]): LogLine[] {
  return lines.map((l, i) => ({
    id: String(i), time: l.time ?? "", level: (LOG_LEVELS as readonly string[]).includes(l.level ?? "") ? (l.level as LogLevel) : l.step === "fail" ? "error" : "info",
    source: l.source ?? "", text: l.text, meta: l.meta, step: l.step === "ok" || l.step === "fail" || l.step === "run" ? l.step : undefined,
    agent: l.source === "lead",
  }));
}

/** Lines at or above the levels shown; `levels` empty or missing shows all. */
export function filterLines(lines: readonly LogLine[], levels?: readonly LogLevel[] | null, query?: string): LogLine[] {
  const on = levels?.length ? new Set(levels) : null;
  const q = query?.trim().toLowerCase();
  return lines.filter((l) => (!on || on.has(l.level)) && (!q || `${l.source} ${l.text}`.toLowerCase().includes(q)));
}

export type Tone = "agent" | "needs" | "danger" | "you" | "muted" | "text";

// ---------- SourcesPanel ----------

export type SourceState = "watching" | "connected" | "sign-in" | "unreachable";
export const SOURCE_STATES = ["watching", "connected", "sign-in", "unreachable"] as const satisfies readonly SourceState[];
export type SourceItem = { name: string; kind: "folder" | "service"; state: SourceState; detail?: string };

export const SOURCE_LOOK: Record<SourceState, { word: string; tone: Tone; health: "ok" | "needs" | "off" }> = {
  watching: { word: "watching", tone: "agent", health: "ok" },
  connected: { word: "connected", tone: "agent", health: "ok" },
  "sign-in": { word: "sign in again", tone: "needs", health: "needs" },
  unreachable: { word: "unreachable", tone: "muted", health: "off" },
};

export function sourcesSummary(items: readonly SourceItem[]): string {
  const f = items.filter((i) => i.kind === "folder").length, s = items.length - f;
  return `${f} folder${f === 1 ? "" : "s"} · ${s} service${s === 1 ? "" : "s"}`;
}

/** Folders first, then services, each in the order given. */
export function orderSources(items: readonly SourceItem[]): SourceItem[] {
  return [...items.filter((i) => i.kind === "folder"), ...items.filter((i) => i.kind === "service")];
}

// ---------- DiffView ----------

export type DiffLineT = { t: "add" | "del" | "ctx"; o?: number; n?: number; text: string };
export type SplitRow = { left?: DiffLineT; right?: DiffLineT };

/** A hunk's lines side by side: context on both sides; a run of removals beside the additions
 *  that follow it. */
export function splitRows(lines: readonly DiffLineT[]): SplitRow[] {
  const out: SplitRow[] = [];
  for (let i = 0; i < lines.length;) {
    if (lines[i].t === "ctx") { out.push({ left: lines[i], right: lines[i] }); i++; continue; }
    const dels: DiffLineT[] = [], adds: DiffLineT[] = [];
    while (i < lines.length && lines[i].t === "del") dels.push(lines[i++]);
    while (i < lines.length && lines[i].t === "add") adds.push(lines[i++]);
    for (let j = 0; j < Math.max(dels.length, adds.length); j++) out.push({ left: dels[j], right: adds[j] });
  }
  return out;
}
