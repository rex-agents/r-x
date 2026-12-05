// Data views, the pure part (data.tsx draws them): rows for a Table, lanes for a Kanban, lines for
// a LogStream, the numbers of a HealthPanel and a ProcessMonitor, and source states. No React
// here, so it's unit-tested (dataModel.test.ts). The terminal's twin is
// internal/rux/termui/blocks_data.go, which follows the same rules:
//
//   - statuses are threadStatus (ds/signalsModel.ts); never color alone (a shape and a word)
//   - lead and manager threads are agents, not jobs: they're left out of tables and boards
//   - a Kanban by status has lanes working, waiting, failed (only when some are), idle, done
//   - mint means the agents (done bars, working), amber needs you, red failed

import type { ChatItem, Guest, Metrics, Overview, Thread } from "../app/api";
import type { ProjectRollup } from "../app/rollup";
import { SIGNAL_STATUSES, shortAge, threadLevel, threadStatus, type SignalStatus, type SignalThread } from "../ds/signalsModel";

// ---------- Table ----------

export type ColumnKind = "text" | "mono" | "number" | "money" | "status" | "age";
export type TableColumn = { key: string; label: string; kind?: ColumnKind; align?: "left" | "right"; width?: number; optional?: boolean };
export type CellValue = string | number | null | undefined;
/** A row: its cells by column key, and what sorting compares (when it isn't the cell itself). */
export type TableRow = { id: string; cells: Record<string, CellValue>; sort?: Record<string, number | string>; status?: SignalStatus; thread?: string };
export type SortSpec = { key: string; dir: "asc" | "desc" };

export const THREAD_COLUMNS: TableColumn[] = [
  { key: "id", label: "ID", kind: "mono", width: 72, optional: true },
  { key: "title", label: "Thread" },
  { key: "project", label: "Project", kind: "mono", width: 110, optional: true },
  { key: "status", label: "Status", kind: "status", width: 120 },
  { key: "age", label: "Age", kind: "age", align: "right", width: 64 },
  { key: "cost", label: "Cost", kind: "money", align: "right", width: 72, optional: true },
];

export const GUEST_COLUMNS: TableColumn[] = [
  { key: "name", label: "Guest", kind: "mono" },
  { key: "thread", label: "Thread" },
  { key: "status", label: "State", kind: "status", width: 120 },
  { key: "cpu", label: "CPU", kind: "number", align: "right", width: 64 },
  { key: "mem", label: "Mem", kind: "mono", align: "right", width: 80, optional: true },
];

/** Status order for sorting: what moves first, what's finished last. */
const STATUS_RANK: Record<SignalStatus, number> = { working: 0, waiting: 1, provisioning: 2, failed: 3, idle: 4, done: 5 };

export function isStatus(v: unknown): v is SignalStatus { return typeof v === "string" && (SIGNAL_STATUSES as readonly string[]).includes(v); }

/** A thread id as a table shows it: short (the last dash-part, up to 8 chars). */
export function shortId(id: string): string { return id.length <= 8 ? id : id.slice(0, 8); }

/** A project as tables show it: its name when known (names, from the projects API), else its id
 *  without an owner prefix ("rex-agents/r-x" → "r-x"). */
export function projectName(p: string | undefined, names?: Record<string, string>): string { return p ? names?.[p] ?? p.replace(/^[^/]+\//, "") : ""; }

/** Job threads (no lead, no managers), filtered. archived threads only with filter "all". */
export function jobThreads(threads: readonly Thread[], o: { filter?: "active" | "all" | "working" | "waiting"; project?: string | null } = {}): Thread[] {
  return threads.filter((t) => {
    const lv = threadLevel(t as SignalThread);
    if (lv === "lead" || lv === "manager" || t.status === "destroyed") return false;
    if (o.project && t.project !== o.project) return false;
    const st = threadStatus(t as SignalThread);
    switch (o.filter ?? "active") {
      case "all": return true;
      case "working": return st === "working";
      case "waiting": return st === "waiting";
      default: return st !== "done";
    }
  });
}

export function threadRows(threads: readonly Thread[], now: number, o: Parameters<typeof jobThreads>[1] & { names?: Record<string, string> } = {}): TableRow[] {
  return jobThreads(threads, o).map((t) => {
    const st = threadStatus(t as SignalThread);
    const up = Date.parse(t.updated ?? "") || 0;
    return {
      id: t.id, thread: t.id, status: st,
      cells: { id: shortId(t.id), title: t.title || t.id, project: projectName(t.project, o.names) || "—", status: st, age: up ? shortAge(up, now) : "—", cost: t.cost ?? null },
      sort: { status: STATUS_RANK[st], age: -up },
    };
  });
}

export function guestRows(ov: Overview | undefined, threads: readonly Thread[] = []): TableRow[] {
  const byId = new Map(threads.map((t) => [t.id, t]));
  return (ov?.guests ?? []).map((g: Guest) => {
    const t = g.thread_id ? byId.get(g.thread_id) : undefined;
    const st: SignalStatus = g.phase !== "running" ? (g.phase === "starting" ? "provisioning" : "idle") : t ? threadStatus(t as SignalThread) : "working";
    return {
      id: g.name, thread: g.thread_id, status: st,
      cells: { name: g.name, thread: g.thread_title || t?.title || "—", status: st, cpu: Math.round(g.cpu ?? 0), mem: g.mem_bytes ? bytesShort(g.mem_bytes) : "—" },
      sort: { status: STATUS_RANK[st], mem: g.mem_bytes ?? 0 },
    };
  });
}

/** Rows from props: each a record by column key. A status column's value must be a status word. */
export function staticRows(columns: readonly TableColumn[], rows: readonly Record<string, CellValue>[]): TableRow[] {
  const sc = columns.find((c) => c.kind === "status");
  return rows.map((r, i) => {
    const st = sc && isStatus(r[sc.key]) ? (r[sc.key] as SignalStatus) : undefined;
    return { id: String(r.id ?? i), cells: r, status: st, sort: sc && st ? { [sc.key]: STATUS_RANK[st] } : undefined };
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

export type KanbanCard = { id: string; title: string; sub: string; status: SignalStatus; thread?: string };
export type KanbanLane = { id: string; title: string; status?: SignalStatus; cards: KanbanCard[] };

const LANE_TITLE: Record<string, string> = { working: "working", waiting: "waiting", failed: "failed", idle: "idle", done: "done" };

/** Threads in lanes by status: working (and provisioning), waiting, failed (only when any), idle,
 *  done (the most recent `doneLimit`, default 5; none when showDone is false). Newest first. */
export function lanesByStatus(threads: readonly Thread[], now: number, o: { project?: string | null; showDone?: boolean; doneLimit?: number; names?: Record<string, string> } = {}): KanbanLane[] {
  const ts = jobThreads(threads, { filter: "all", project: o.project }).sort((a, b) => (Date.parse(b.updated ?? "") || 0) - (Date.parse(a.updated ?? "") || 0));
  const lanes: Record<string, KanbanCard[]> = { working: [], waiting: [], failed: [], idle: [], done: [] };
  for (const t of ts) {
    const st = threadStatus(t as SignalThread);
    const lane = st === "provisioning" ? "working" : st;
    const up = Date.parse(t.updated ?? "") || 0;
    lanes[lane].push({ id: t.id, thread: t.id, title: t.title || t.id, status: st, sub: [projectName(t.project, o.names), up ? shortAge(up, now) : ""].filter(Boolean).join(" · ") });
  }
  lanes.done = o.showDone === false ? [] : lanes.done.slice(0, o.doneLimit ?? 5);
  return ["working", "waiting", "failed", "idle", "done"]
    .filter((k) => k !== "failed" || lanes.failed.length > 0)
    .filter((k) => k !== "done" || o.showDone !== false)
    .map((k) => ({ id: k, title: LANE_TITLE[k], status: k as SignalStatus, cards: lanes[k] }));
}

/** Threads in lanes by project, in the rollup's order; a lane per project with live threads. */
export function lanesByProject(threads: readonly Thread[], rollups: readonly ProjectRollup[], now: number): KanbanLane[] {
  const ts = jobThreads(threads, { filter: "active" });
  return rollups.map((r) => ({
    id: r.id, title: r.name,
    status: (r.waiting ? "waiting" : r.working ? "working" : r.failed ? "failed" : undefined) as SignalStatus | undefined,
    cards: ts.filter((t) => t.project === r.id).map((t) => {
      const up = Date.parse(t.updated ?? "") || 0;
      return { id: t.id, thread: t.id, title: t.title || t.id, status: threadStatus(t as SignalThread), sub: up ? shortAge(up, now) : "" };
    }),
  })).filter((l) => l.cards.length > 0);
}

/** Static lanes from props: cards without a status take their lane's. */
export function staticLanes(lanes: readonly { title: string; status?: string; cards?: readonly { title: string; sub?: string; status?: string; thread?: string }[] }[]): KanbanLane[] {
  return lanes.map((l, i) => {
    const ls = isStatus(l.status) ? l.status : undefined;
    return {
      id: `${i}`, title: l.title, status: ls,
      cards: (l.cards ?? []).map((c, j) => ({ id: `${i}-${j}`, title: c.title, sub: c.sub ?? "", status: isStatus(c.status) ? c.status : ls ?? "idle", thread: c.thread })),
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

// ---------- HealthPanel ----------

export type Tone = "agent" | "needs" | "danger" | "you" | "muted" | "text";
export type HealthStat = { label: string; value: string; tone?: Tone; sub?: string };
export type HealthMeter = { label: string; frac: number; value: string; tone: Tone; spark?: number[] };
export type HealthBar = { label: string; value: number; frac: number; tone: Tone };
export type HealthModel = { stats: HealthStat[]; meters: HealthMeter[]; projects: HealthBar[] };

const clamp = (x: number) => Math.max(0, Math.min(1, Number.isFinite(x) ? x : 0));

/** A meter's tone: the agents' mint, amber over 70%, red over 90% (cpu and tokens). */
export function loadTone(frac: number, base: Tone = "agent"): Tone { return frac > 0.9 ? "danger" : frac > 0.7 ? "needs" : base; }

export function healthModel(o: {
  threads?: readonly Thread[]; overview?: Overview; metrics?: Metrics; live?: readonly { load: number }[]; rollups?: readonly ProjectRollup[];
  stats?: readonly HealthStat[]; show?: { host?: boolean; projects?: boolean };
}): HealthModel {
  const jobs = jobThreads(o.threads ?? [], { filter: "active" });
  const waiting = (o.threads ?? []).filter((t) => !t.archived && threadStatus(t as SignalThread) === "waiting").length;
  const working = jobs.filter((t) => threadStatus(t as SignalThread) === "working").length;
  const failed = jobs.filter((t) => threadStatus(t as SignalThread) === "failed").length;
  const stats: HealthStat[] = [
    ...(o.stats ?? []),
    { label: "working", value: String(working), tone: working ? "agent" : "muted" },
    { label: "needs you", value: String(waiting), tone: waiting ? "needs" : "muted" },
    ...(failed ? [{ label: "failed", value: String(failed), tone: "danger" as Tone }] : []),
  ];
  const meters: HealthMeter[] = [];
  if (o.show?.host !== false && o.overview) {
    const h = o.overview.host;
    const cpu = clamp((h.load?.[0] ?? 0) / Math.max(1, h.cpus || 1));
    const spark = (o.live ?? []).map((p) => p.load);
    meters.push({ label: "cpu", frac: cpu, value: `${Math.round(cpu * 100)}%`, tone: loadTone(cpu), spark: spark.length >= 3 ? spark.slice(-40) : undefined });
    const used = (o.overview.guests ?? []).reduce((a, g) => a + (g.mem_bytes || 0), 0);
    if (h.mem_bytes > 0) { const m = clamp(used / h.mem_bytes); meters.push({ label: "mem", frac: m, value: `${Math.round(m * 100)}%`, tone: m > 0.9 ? "danger" : "you" }); }
  }
  const win = o.metrics?.usage.windows.find((w) => w.name === "five_hour") ?? o.metrics?.usage.windows[0];
  if (o.show?.host !== false && win) { const f = clamp(win.pct / 100); meters.push({ label: "tok", frac: f, value: `${Math.round(win.pct)}% of ${win.name === "five_hour" ? "5-hour" : "window"}`, tone: loadTone(f) }); }
  let projects: HealthBar[] = [];
  if (o.show?.projects !== false && o.rollups?.length) {
    const rs = o.rollups.filter((r) => r.total > 0).sort((a, b) => b.total - a.total).slice(0, 6);
    const top = Math.max(1, ...rs.map((r) => r.total));
    projects = rs.map((r) => ({ label: r.name, value: r.total, frac: r.total / top, tone: r.failed ? "danger" : r.waiting ? "needs" : "agent" }));
  }
  return { stats, meters, projects };
}

// ---------- ProcessMonitor ----------

export type ProcessRow = { id: string; guest: string; agent: string; project: string; status: SignalStatus; cpu: number; mem: number; step: string; thread?: string };
export type ProcessModel = { cpu: number; mem: number; summary: string; rows: ProcessRow[] };

/** Each running guest is an agent's process: its thread's name, project and status, the guest's
 *  cpu and memory, and the thread's current step. The busiest first. */
export function processModel(ov: Overview | undefined, threads: readonly Thread[] = [], names?: Record<string, string>): ProcessModel {
  const byId = new Map(threads.map((t) => [t.id, t]));
  const gs = ov?.guests ?? [];
  const rows: ProcessRow[] = gs.filter((g) => g.phase === "running").map((g) => {
    const t = g.thread_id ? byId.get(g.thread_id) : undefined;
    return {
      id: g.name, guest: g.name, agent: t?.title || g.thread_title || g.name, project: projectName(t?.project, names) || "—",
      status: t ? threadStatus(t as SignalThread) : g.streaming ? "working" : "idle",
      cpu: Math.round(g.cpu ?? 0), mem: g.mem_bytes || 0, step: t?.step || (g.streaming ? "streaming" : "—"), thread: t?.id ?? g.thread_id,
    };
  }).sort((a, b) => b.cpu - a.cpu || a.agent.localeCompare(b.agent));
  const h = ov?.host;
  const cpu = h ? clamp((h.load?.[0] ?? 0) / Math.max(1, h.cpus || 1)) : 0;
  const mem = h && h.mem_bytes > 0 ? clamp(gs.reduce((a, g) => a + (g.mem_bytes || 0), 0) / h.mem_bytes) : 0;
  const waiting = rows.filter((r) => r.status === "waiting").length;
  const summary = [`${rows.length} running`, waiting ? `${waiting} waiting` : "", gs.length > rows.length ? `${gs.length - rows.length} asleep` : ""].filter(Boolean).join(" · ");
  return { cpu, mem, summary, rows };
}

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
