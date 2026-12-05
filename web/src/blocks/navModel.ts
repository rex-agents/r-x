// Pure rules for the navigation and list blocks (nav.tsx, threadList.tsx, files.tsx): which
// threads a list shows and how each row reads, the agent path of a thread, option matching and
// tree rows. No React, so node:test covers it (navModel.test.ts); the terminal twins in
// internal/rux/termui/blocks_nav.go and blocks_live.go follow the same rules.

import { monogram, threadLevel, threadStatus, type AgentLevel, type SignalStatus, type SignalThread } from "../ds/signalsModel";

/** A thread as the lists read it (api.ts Thread plus the fields GET /api/threads may carry). */
export type ListThread = SignalThread & {
  id: string; title: string; status: string; project?: string; parent?: string; branch?: string; guest?: string;
  cost?: number; updated?: string; step?: string; prompt?: string; last?: string; unread?: number; archived?: boolean;
  subagents?: unknown[];
};

export type ThreadVariant = "rich" | "flat" | "dense" | "cards" | "list";
export type ThreadFilter = "active" | "all" | "working" | "waiting";

/** One row of a thread list. */
export type ThreadRow = {
  id: string;
  title: string;
  status: SignalStatus;
  level: AgentLevel;
  /** 0 for a thread, 1 for a sub-agent nested under its task. */
  depth: number;
  /** The project tile's two letters ("rx"), "" without a project. */
  glyph: string;
  /** The project's display name ("r-x"). */
  project: string;
  /** The mono meta line: "r-x · feat/splitview · $0.31", "sub-agent · guest vm-4". */
  meta: string;
  /** The last message, else what it's doing, else its prompt. */
  preview: string;
  /** ISO time of the last activity. */
  updated?: string;
  unread: number;
};

const LIVE = new Set<SignalStatus>(["provisioning", "working", "idle", "waiting", "failed"]);

/** Does a thread pass a list filter? active = not finished; working = busy; waiting = needs you. */
export function passes(t: ListThread, filter: ThreadFilter): boolean {
  if (t.status === "destroyed") return false;
  const s = threadStatus(t);
  switch (filter) {
    case "all": return true;
    case "working": return s === "working" || s === "provisioning";
    case "waiting": return s === "waiting";
  }
  return !t.archived && LIVE.has(s);
}

const money = (n?: number) => (n && n >= 0.005 ? `$${n.toFixed(2)}` : "");

/** The row's mono meta line. */
export function metaLine(t: ListThread, projectName: string, subCount: number, sub = false): string {
  if (sub) return ["sub-agent", t.guest ? `guest ${t.guest}` : ""].filter(Boolean).join(" · ");
  if (subCount > 0) return [projectName, "task", `${subCount} sub-agent${subCount === 1 ? "" : "s"}`].filter(Boolean).join(" · ");
  const branch = t.branch && t.branch !== "main" && t.branch !== "master" ? t.branch : "";
  const parts = [projectName, branch, money(t.cost)].filter(Boolean);
  if (parts.length < 2 && t.guest) parts.push(`guest ${t.guest}`);
  return parts.join(" · ");
}

export type ThreadRowOptions = {
  filter?: ThreadFilter;
  project?: string | null;
  query?: string;
  /** Nest sub-agents under their task (true, the default) or leave them out (false). "flat"
   *  puts every thread at the top level (the legacy list). */
  nest?: boolean | "flat";
  /** Project id → display name. */
  names?: Record<string, string>;
};

/**
 * The rows a thread list shows, most recent first, sub-agents under their task. The lead is never
 * a row (it has its own: PinnedStrip, SidebarSection source lead); a project's manager is a row
 * only while it waits on you (a decision it asks).
 */
export function threadRows(all: readonly ListThread[], o: ThreadRowOptions = {}): ThreadRow[] {
  const filter = o.filter ?? "active";
  const nest = o.nest ?? true;
  const names = o.names ?? {};
  const q = (o.query ?? "").trim().toLowerCase();
  const byId = new Map(all.map((t) => [t.id, t]));
  const isSub = (t: ListThread) => {
    if (!t.parent) return false;
    const p = byId.get(t.parent);
    return !!p && threadLevel(p) !== "manager" && threadLevel(p) !== "lead";
  };
  const shown = (t: ListThread) => {
    const level = threadLevel(t);
    if (level === "lead") return false;
    if (level === "manager" && threadStatus(t) !== "waiting") return false;
    if (!passes(t, filter)) return false;
    if (o.project && t.project !== o.project) return false;
    return true;
  };
  const matches = (t: ListThread) => !q || [t.title, names[t.project ?? ""], t.project, t.branch].some((x) => x?.toLowerCase().includes(q));
  const newest = (a: ListThread, b: ListThread) => (Date.parse(b.updated ?? "") || 0) - (Date.parse(a.updated ?? "") || 0);
  const subsOf = new Map<string, ListThread[]>();
  for (const t of all) if (isSub(t) && shown(t)) subsOf.set(t.parent!, [...(subsOf.get(t.parent!) ?? []), t]);
  const row = (t: ListThread, depth: number): ThreadRow => {
    const pname = t.project ? names[t.project] ?? t.project : "";
    const subs = subsOf.get(t.id)?.length ?? (Array.isArray(t.subagents) ? t.subagents.length : 0);
    return {
      id: t.id, title: t.title || t.id, status: threadStatus(t), level: threadLevel(t) === "manager" ? "manager" : isSub(t) ? "subagent" : "thread", depth,
      glyph: pname ? monogram(pname) : "", project: pname,
      meta: metaLine(t, pname, isSub(t) ? 0 : subs, isSub(t)),
      preview: (t.last || t.step || t.prompt || "").replace(/\s+/g, " ").trim(),
      updated: t.updated, unread: t.unread ?? 0,
    };
  };
  if (nest === "flat") return all.filter((t) => shown(t) && matches(t)).sort(newest).map((t) => row(t, 0));
  const out: ThreadRow[] = [];
  const tops = all.filter((t) => shown(t) && !isSub(t)).sort(newest);
  for (const t of tops) {
    const subs = nest ? (subsOf.get(t.id) ?? []).slice().sort(newest) : [];
    const keptSubs = subs.filter(matches);
    if (!matches(t) && keptSubs.length === 0) continue;
    out.push(row(t, 0));
    for (const s of q && !matches(t) ? keptSubs : subs) out.push(row(s, 1));
  }
  return out;
}

/** "10:46 PM" today, "Yesterday", a weekday within the week, else "Dec 1". */
export function clockTime(iso: string | undefined, now = Date.now()): string {
  const t = iso ? Date.parse(iso) : NaN;
  if (!Number.isFinite(t)) return "";
  const d = new Date(t), n = new Date(now);
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const days = Math.round((day(n) - day(d)) / 86_400_000);
  if (days <= 0) return d.toLocaleTimeString("en-US", { hour: "numeric", minute: "2-digit" });
  if (days === 1) return "Yesterday";
  if (days < 7) return d.toLocaleDateString("en-US", { weekday: "long" });
  return d.toLocaleDateString("en-US", { month: "short", day: "numeric" });
}

/** The variant a list shows: phones get flat rows when the composer asked for rich ones. */
export function variantFor(asked: ThreadVariant | undefined, legacyCompact: boolean | undefined, compactSize: boolean): ThreadVariant {
  const v = asked ?? (legacyCompact ? "dense" : "list");
  return compactSize && v === "rich" ? "flat" : v;
}

/** A workspace's two capitals: the first letter and the next consonant ("Messages" → MS, "Team"
 *  → TM, "Code" → CD, "Wiki" → WK), or two words' initials ("Living Room" → LR). */
export function workspaceGlyph(name: string): string {
  const words = name.trim().split(/[^A-Za-z0-9]+/).filter(Boolean);
  if (words.length >= 2) return (words[0][0] + words[1][0]).toUpperCase();
  const w = words[0] ?? "";
  if (!w) return "··";
  const next = w.slice(1).match(/[b-df-hj-np-tv-z0-9]/i)?.[0] ?? w[1] ?? "";
  return (w[0] + next).toUpperCase();
}

// ---------- AgentPath ----------

export type Crumb = { level: AgentLevel; label: string; status?: SignalStatus; glyph?: string; id?: string };

/** A thread's place in the hierarchy: lead › project › (task ›) thread. */
export function agentPath(t: ListThread | undefined, all: readonly ListThread[], names: Record<string, string> = {}, leadLabel = "Lead"): Crumb[] {
  const lead = all.find((x) => threadLevel(x) === "lead");
  const out: Crumb[] = [{ level: "lead", label: leadLabel, id: lead?.id }];
  if (!t || threadLevel(t) === "lead") return out;
  if (t.project) {
    const name = names[t.project] ?? t.project;
    const mgr = all.find((x) => x.project === t.project && threadLevel(x) === "manager");
    out.push({ level: "manager", label: name, glyph: monogram(name), id: mgr?.id });
  }
  if (threadLevel(t) === "manager") return out;
  const chain: ListThread[] = [];
  let cur: ListThread | undefined = t;
  const seen = new Set<string>();
  while (cur && !seen.has(cur.id) && threadLevel(cur) !== "manager" && threadLevel(cur) !== "lead") {
    seen.add(cur.id);
    chain.unshift(cur);
    cur = cur.parent ? all.find((x) => x.id === cur!.parent) : undefined;
  }
  for (const c of chain) out.push({ level: c === chain[0] ? "thread" : "subagent", label: c.title || c.id, status: threadStatus(c), id: c.id });
  return out;
}

// ---------- OptionList ----------

export type OptionItem = { id: string; label: string; detail?: string; glyph?: string; status?: SignalStatus };

/** Where q matches label (case-insensitive), as [before, match, after]; null when it doesn't. */
export function matchParts(label: string, q: string): [string, string, string] | null {
  if (!q) return [label, "", ""];
  const i = label.toLowerCase().indexOf(q.toLowerCase());
  return i < 0 ? null : [label.slice(0, i), label.slice(i, i + q.length), label.slice(i + q.length)];
}

/** The options matching q: label matches first (prefix before infix), then detail matches. */
export function filterOptions<T extends OptionItem>(items: readonly T[], q: string): T[] {
  const s = q.trim().toLowerCase();
  if (!s) return [...items];
  const rank = (it: T) => {
    const l = it.label.toLowerCase();
    if (l.startsWith(s)) return 0;
    if (l.includes(s)) return 1;
    if ((it.detail ?? "").toLowerCase().includes(s)) return 2;
    return 3;
  };
  return items.map((it, i) => ({ it, i, r: rank(it) })).filter((x) => x.r < 3).sort((a, b) => a.r - b.r || a.i - b.i).map((x) => x.it);
}

/** The next cursor for an arrow key over n options (wrapping), or the same for other keys. */
export function moveCursor(cur: number, key: string, n: number): number {
  if (n <= 0) return 0;
  if (key === "ArrowDown") return (cur + 1) % n;
  if (key === "ArrowUp") return (cur - 1 + n) % n;
  if (key === "Home") return 0;
  if (key === "End") return n - 1;
  return Math.min(Math.max(cur, 0), n - 1);
}

// ---------- TreeList ----------

/** A node of a hand-written tree (TreeList items). */
export type TreeItem = {
  id?: string; label: string; glyph?: string; icon?: string;
  /** M (changed), A (added), D (deleted), or a status: an agent editing it (working) / waiting. */
  marker?: string; status?: SignalStatus; active?: boolean;
  children?: TreeItem[];
};

/** A visible tree row. */
export type TreeRow = { id: string; label: string; depth: number; folder: boolean; open: boolean; group: boolean; item: TreeItem };

/** Ids for hand-written items: their id, else the labels' path ("Daily/2026-12-05"). */
export function itemId(it: TreeItem, parent = ""): string { return it.id ?? (parent ? `${parent}/${it.label}` : it.label); }

/** The rows of a tree, descending into open folders. Top-level items with a glyph are group
 *  headers (a project), always open unless closed explicitly. */
export function treeRows(items: readonly TreeItem[], isOpen: (id: string, dflt: boolean) => boolean): TreeRow[] {
  const out: TreeRow[] = [];
  const walk = (its: readonly TreeItem[], depth: number, parent: string) => {
    for (const it of its) {
      const id = itemId(it, parent);
      const folder = !!it.children?.length;
      const group = depth === 0 && !!it.glyph && folder;
      const open = folder && isOpen(id, group || depth === 0);
      out.push({ id, label: it.label, depth, folder, open, group, item: it });
      if (open) walk(it.children!, depth + 1, id);
    }
  };
  walk(items, 0, "");
  return out;
}

/** Paths as a tree of items (folders first, then files, by name), for the files source. */
export function pathsToItems(paths: readonly string[], marks: Record<string, Pick<TreeItem, "marker" | "status">> = {}): TreeItem[] {
  type N = { dirs: Map<string, N>; files: string[] };
  const root: N = { dirs: new Map(), files: [] };
  for (const p of paths) {
    const parts = p.split("/");
    let d = root;
    for (const seg of parts.slice(0, -1)) {
      if (!d.dirs.has(seg)) d.dirs.set(seg, { dirs: new Map(), files: [] });
      d = d.dirs.get(seg)!;
    }
    d.files.push(parts[parts.length - 1]);
  }
  const cmp = (a: string, b: string) => a.localeCompare(b, undefined, { numeric: true });
  const build = (d: N, prefix: string): TreeItem[] => [
    ...[...d.dirs.keys()].sort(cmp).map((name) => ({ id: prefix + name + "/", label: name, children: build(d.dirs.get(name)!, prefix + name + "/") })),
    ...d.files.sort(cmp).map((name) => ({ id: prefix + name, label: name, ...marks[prefix + name] })),
  ];
  return build(root, "");
}

// ---------- $item: what a nav block's per-row slot and item events see ----------
// Plain data (no handlers), the same shapes as the terminal's (internal/rux/termui/blocks_nav.go
// navRowItem, tabItem, crumbItem, optionItem, treeItem; blocks_threadrows.go threadItem).

/** A Rail tile or SidebarSection row: the item and whether it's the selected one. */
export type NavRowItem = { id: string; label: string; glyph?: string; icon?: string; status?: SignalStatus; badge: number; detail?: string; active: boolean; selected: boolean };
export function navRowItem(it: { id: string; label: string; glyph?: string; icon?: string; status?: SignalStatus; badge?: number; detail?: string; active?: boolean }, selected = !!it.active): NavRowItem {
  return { id: it.id, label: it.label, glyph: it.glyph, icon: it.icon, status: it.status, badge: it.badge ?? 0, detail: it.detail, active: !!it.active, selected };
}

/** A TabStrip tab: its place and whether it's the open one. */
export function tabItem(t: { id: string; label: string; dirty?: boolean; agent?: boolean }, index: number, active: boolean) {
  return { id: t.id, label: t.label, dirty: !!t.dirty, agent: !!t.agent, active, index };
}

/** An AgentPath crumb: its place and whether it's the last (where you are). */
export function crumbItem(c: Crumb, index: number, last: boolean) {
  return { level: c.level, label: c.label, status: c.status, glyph: c.glyph, id: c.id, index, last };
}

/** An OptionList row: the option, whether it's picked, and its label split around the query. */
export function optionItem(it: OptionItem, query: string, selected: boolean) {
  const [before, match, after] = matchParts(it.label, query) ?? [it.label, "", ""];
  return { id: it.id, label: it.label, detail: it.detail, glyph: it.glyph, status: it.status, selected, before, match, after };
}

/** A TreeList row: where it sits (depth, folder, open, group), its marks, whether it's selected. */
export function treeItem(r: TreeRow, selected: boolean) {
  return {
    id: r.id, label: r.label, depth: r.depth, folder: r.folder, open: r.open, group: r.group,
    glyph: r.item.glyph, icon: r.item.icon, marker: r.item.marker, status: r.item.status, active: !!r.item.active, selected,
  };
}

/** A ThreadList row: the row, its clock time and whether it's the selected thread. */
export function threadItem(r: ThreadRow, selected: boolean, now = Date.now()) {
  return { ...r, time: clockTime(r.updated, now), selected };
}
