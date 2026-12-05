// Workspace data sources, the pure part: building a read's URL, reshaping rows (where, sort,
// limit, groupBy, first, count) and the $computed formatting functions. Same input, same output,
// no React and no fetch, so the terminal's copy (internal/rux/wsdata) is tested against the same
// cases (internal/rux/wsdata/testdata/cases.json, run by eval.test.ts and wsdata_test.go).

import { READS, WRITES, type ReadEndpoint, type WriteEndpoint } from "./catalog";
import { monogram } from "../ds/signalsModel";

/** A condition on one field: a value (equal), a list (one of), or operators. */
export type Cond = unknown;

/** One source of a workspace (setup.ts sourceSchema). */
export type SourceDef = {
  get?: string;
  params?: Record<string, unknown>;
  poll?: number;
  from?: string;
  where?: Record<string, Cond>;
  sort?: string | string[];
  limit?: number;
  groupBy?: string;
  first?: boolean;
  count?: boolean;
  /** Keep the last n values, one each time the source's read loads: [{at, value}] (runtime.ts). */
  history?: number;
};

/** Reads state for {"$state": "/path"} values in params and conditions. */
export type StateGet = (path: string) => unknown;

const isObj = (v: unknown): v is Record<string, unknown> => !!v && typeof v === "object" && !Array.isArray(v);

/** A JSON pointer ("/a/0/b") into v. */
export function pointer(v: unknown, ptr: string | undefined): unknown {
  if (!ptr) return v;
  let cur = v;
  for (const raw of ptr.split("/").slice(1)) {
    if (raw === "") continue;
    const part = raw.replace(/~1/g, "/").replace(/~0/g, "~");
    if (Array.isArray(cur)) { const i = Number(part); cur = Number.isInteger(i) ? cur[i] : undefined; }
    else if (isObj(cur)) cur = cur[part];
    else return undefined;
  }
  return cur;
}

/** A row's field: "status", "usage/usd" or "usage.usd"; a number indexes a list ("load/0"). */
export function field(row: unknown, path: string): unknown {
  let cur = row;
  for (const part of path.split(/[/.]/)) {
    if (part === "") continue;
    if (Array.isArray(cur) && /^\d+$/.test(part)) cur = cur[Number(part)];
    else if (isObj(cur)) cur = cur[part];
    else return undefined;
  }
  return cur;
}

/** {"$state": "/path"} read from state; anything else as it is. */
export function dyn(v: unknown, get: StateGet): unknown {
  if (isObj(v) && typeof v.$state === "string" && Object.keys(v).length === 1) return get(v.$state);
  return v;
}

/** Unset for a condition: a blank search field filters nothing. */
const unset = (v: unknown) => v === undefined || v === null || v === "";

/** The read's URL, or null while a param it needs is unset (the source waits). */
export function readURL(def: SourceDef, get: StateGet): string | null {
  const ep = (READS as Record<string, ReadEndpoint>)[def.get ?? ""];
  if (!ep) return null;
  let missing = false;
  const url = ep.path.replace(/\{(\w+)\}/g, (_m, name: string) => {
    const v = dyn(def.params?.[name], get);
    if (unset(v) || typeof v === "object") { missing = true; return ""; }
    return encodeURIComponent(String(v));
  });
  return missing ? null : url;
}

/** Seconds between polls: the source's, kept to the endpoint's range. */
export function pollSeconds(def: SourceDef): number {
  const ep = (READS as Record<string, ReadEndpoint>)[def.get ?? ""];
  if (!ep) return 0;
  const want = typeof def.poll === "number" && def.poll > 0 ? def.poll : ep.poll;
  return Math.min(Math.max(want, ep.minPoll), 3600);
}

const eq = (a: unknown, b: unknown) => a === b || (a != null && b != null && typeof a === "object" && JSON.stringify(a) === JSON.stringify(b)) || (typeof a === "number" && typeof b === "string" && String(a) === b) || (typeof a === "string" && typeof b === "number" && a === String(b));

function cmp(a: unknown, b: unknown): number {
  if (unset(a) && unset(b)) return 0;
  if (unset(a)) return 1; // unset sorts last
  if (unset(b)) return -1;
  if (typeof a === "number" && typeof b === "number") return a - b;
  if (typeof a === "boolean" && typeof b === "boolean") return Number(a) - Number(b);
  const x = String(a), y = String(b);
  return x < y ? -1 : x > y ? 1 : 0;
}

const OPS = ["eq", "ne", "gt", "gte", "lt", "lte", "in", "contains", "exists"] as const;

/** Whether one field's value passes a condition. */
function passes(v: unknown, cond: Cond, get: StateGet, row: unknown): boolean {
  const c = dyn(cond, get);
  if (unset(c)) return true;
  if (Array.isArray(c)) return c.length === 0 || c.some((x) => eq(v, x));
  if (isObj(c) && OPS.some((op) => op in c)) {
    for (const op of OPS) {
      if (!(op in c)) continue;
      const want = dyn(c[op], get);
      if (unset(want) && op !== "exists") continue;
      switch (op) {
        case "eq": if (!eq(v, want)) return false; break;
        case "ne": if (eq(v, want)) return false; break;
        case "gt": if (unset(v) || cmp(v, want) <= 0) return false; break;
        case "gte": if (unset(v) || cmp(v, want) < 0) return false; break;
        case "lt": if (unset(v) || cmp(v, want) >= 0) return false; break;
        case "lte": if (unset(v) || cmp(v, want) > 0) return false; break;
        case "in": if (Array.isArray(want) && want.length && !want.some((x) => eq(v, x))) return false; break;
        case "contains": {
          const needle = String(want).toLowerCase();
          const hay = v === ANY ? anyText(row) : Array.isArray(v) ? v.map(String).join("\n") : unset(v) ? "" : String(v);
          if (!hay.toLowerCase().includes(needle)) return false;
          break;
        }
        case "exists": if ((want !== false) === unset(v)) return false; break;
      }
    }
    return true;
  }
  return eq(v, c);
}

const ANY = Symbol("any");
/** Every string and number in a row, for a "*" search. */
function anyText(row: unknown): string {
  if (!isObj(row)) return String(row ?? "");
  return Object.values(row).filter((x) => typeof x === "string" || typeof x === "number").join("\n");
}

/** Reshape a source's input: where, sort, limit, groupBy, then first or count. */
export function applySource(input: unknown, def: SourceDef, get: StateGet): unknown {
  if (!Array.isArray(input)) return input === undefined ? null : input;
  let rows = input;
  if (def.where && isObj(def.where)) {
    const conds = Object.entries(def.where);
    rows = rows.filter((r) => conds.every(([f, c]) => passes(f === "*" ? ANY : field(r, f), c, get, r)));
  }
  const sorts = (Array.isArray(def.sort) ? def.sort : def.sort ? [def.sort] : []).map((s) => {
    const [f, dir] = s.split(":");
    return { f, desc: dir === "desc" };
  });
  if (sorts.length) {
    rows = rows.map((r, i) => [r, i] as const).sort(([a, i], [b, j]) => {
      for (const s of sorts) {
        const x = field(a, s.f), y = field(b, s.f);
        let d = cmp(x, y);
        if (d !== 0 && !unset(x) && !unset(y) && s.desc) d = -d;
        if (d !== 0) return d;
      }
      return i - j;
    }).map(([r]) => r);
  }
  if (typeof def.limit === "number" && def.limit >= 0) rows = rows.slice(0, def.limit);
  let out: unknown = rows;
  if (def.groupBy) {
    const groups: { key: string; count: number; items: unknown[] }[] = [];
    const at = new Map<string, number>();
    for (const r of rows) {
      const k = field(r, def.groupBy);
      const key = unset(k) ? "" : String(k);
      if (!at.has(key)) { at.set(key, groups.length); groups.push({ key, count: 0, items: [] }); }
      const g = groups[at.get(key)!];
      g.count++;
      g.items.push(r);
    }
    out = groups;
  }
  if (def.first) return Array.isArray(out) ? out[0] ?? null : out;
  if (def.count) return Array.isArray(out) ? out.length : 0;
  return out;
}

/** The order to compute sources in (a from-source after its input); cycles and unknown inputs are left out. */
export function sourceOrder(defs: Record<string, SourceDef>): string[] {
  const out: string[] = [], done = new Set<string>(), bad = new Set<string>(), path = new Set<string>();
  const visit = (n: string): boolean => {
    if (done.has(n)) return true;
    if (bad.has(n) || path.has(n)) return false; // path: a cycle
    const d = defs[n];
    if (!d) return false;
    path.add(n);
    const ok = d.get ? true : d.from ? visit(d.from) : false;
    path.delete(n);
    if (ok) { done.add(n); out.push(n); } else bad.add(n);
    return ok;
  };
  for (const n of Object.keys(defs).sort()) visit(n);
  return out;
}

// ---------- The api action's request ----------

export type ApiParams = { call?: string; params?: Record<string, unknown>; body?: Record<string, unknown>; refresh?: string[] } & Record<string, unknown>;

/** The request an "api" action makes, or why it can't. Pure, for tests. */
export function writeRequest(p: ApiParams, read: (v: unknown) => unknown = (v) => v): { method: string; url: string; body?: Record<string, unknown>; ep: WriteEndpoint } | { error: string } {
  const ep = (WRITES as Record<string, WriteEndpoint>)[p.call ?? ""];
  if (!ep) return { error: `${p.call || "(no call)"} isn't a write rux allows` };
  let missing = "";
  const url = ep.path.replace(/\{(\w+)\}/g, (_m, name: string) => {
    const v = read(p.params?.[name] ?? p[name]);
    if (v === undefined || v === null || v === "" || typeof v === "object") { missing ||= name; return ""; }
    return encodeURIComponent(String(v));
  });
  if (missing) return { error: `${p.call} needs ${missing}` };
  let body: Record<string, unknown> | undefined;
  if (ep.body) {
    body = {};
    for (const k of Object.keys(ep.body)) {
      const v = read(p.body?.[k] ?? p[k]);
      if (v !== undefined && v !== null) body[k] = v;
    }
  }
  return { method: ep.method, url, body, ep };
}

// ---------- $computed functions ----------

const num = (v: unknown): number | null => {
  const n = typeof v === "number" ? v : typeof v === "string" && v.trim() !== "" ? Number(v) : NaN;
  return Number.isFinite(n) ? n : null;
};

/** "5m ago" from an ISO time or unix ms, against now (ms). */
export function agoText(v: unknown, now: number): string {
  const t = typeof v === "number" ? v : typeof v === "string" ? Date.parse(v) : NaN;
  if (!Number.isFinite(t) || t <= 0) return "";
  const s = Math.max(0, (now - t) / 1000);
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

export function statusTone(status: unknown, connected?: unknown): string {
  switch (String(status ?? "")) {
    case "running": case "working": return "accent";
    case "idle": return connected === false ? "muted" : "success";
    case "waiting": return "warning";
    case "done": case "ok": case "online": return "success";
    case "waking": case "starting": case "provisioning": return "info";
    case "failed": case "lost": case "down": case "error": return "danger";
    default: return "muted";
  }
}

const group3 = (s: string) => s.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
/** |n| to d places, a tie rounding up (as the Go side does). */
const fixed = (n: number, d: number) => (d === 0 ? String(Math.floor(Math.abs(n) + 0.5)) : Math.abs(n).toFixed(d));
/** A minus sign, unless the digits are all zeros. */
const withSign = (n: number, s: string) => (n < 0 && /[1-9]/.test(s) ? "-" + s : s);

/** The functions ($computed) by name; now is injectable for tests. */
export function makeFunctions(now: () => number = Date.now): Record<string, (a: Record<string, unknown>) => unknown> {
  return {
    ago: (a) => agoText(a.value, now()),
    money: (a) => {
      const n = num(a.value);
      if (n === null) return "";
      if (n === 0) return "$0";
      return withSign(n, Math.abs(n) >= 100 ? `$${group3(fixed(n, 0))}` : `$${fixed(n, 2)}`);
    },
    number: (a) => {
      const n = num(a.value);
      if (n === null) return "";
      const d = Math.min(Math.max(Math.trunc(num(a.digits) ?? 0), 0), 6);
      const [i, f] = fixed(n, d).split(".");
      return withSign(n, group3(i) + (f ? "." + f : ""));
    },
    bytes: (a) => {
      const n = num(a.value);
      if (n === null) return "";
      if (n <= 0) return "0 B";
      const u = ["B", "KB", "MB", "GB", "TB"];
      const i = Math.max(0, Math.min(u.length - 1, Math.floor(Math.log(n) / Math.log(1024))));
      return `${fixed(n / 1024 ** i, i >= 3 ? 1 : 0)} ${u[i]}`;
    },
    percent: (a) => {
      const n = num(a.value), of = num(a.of);
      if (n === null) return "";
      const p = of !== null ? (of === 0 ? 0 : (n / of) * 100) : n;
      return `${Math.floor(p + 0.5)}%`;
    },
    count: (a) => (Array.isArray(a.value) ? a.value.length : 0),
    tone: (a) => statusTone(a.value, a.connected),
    statusLabel: (a) => {
      const s = String(a.value ?? "");
      if (s === "idle") return a.connected === false ? "idle" : "waiting for you";
      if (s === "running") return "working";
      return s;
    },
    join: (a) => (Array.isArray(a.value) ? a.value.map((x) => String(x ?? "")).join(typeof a.sep === "string" ? a.sep : ", ") : String(a.value ?? "")),
    upper: (a) => String(a.value ?? "").toUpperCase(),
    monogram: (a) => monogram(String(a.value ?? "")),
    last: (a) => { const l = Array.isArray(a.value) ? a.value : []; const v = l[l.length - 1]; return typeof a.field === "string" ? field(v, a.field) ?? null : v ?? null; },
    pluck: (a) => (Array.isArray(a.value) && typeof a.field === "string" ? a.value.map((r) => field(r, a.field as string) ?? null) : []),
    sum: (a) => (Array.isArray(a.value) ? a.value.reduce((t: number, r) => t + (num(typeof a.field === "string" ? field(r, a.field) : r) ?? 0), 0) : 0),
  };
}
