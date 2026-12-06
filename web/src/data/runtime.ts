// Workspace data sources, live: the workspace on screen fetches its sources' reads, reshapes them
// (eval.ts) and keeps json-render state current:
//   /data/<name>     the source's value (rows, a group list, an object, a count, or null)
//   /sources/<name>  {status: "loading" | "ready" | "error" | "waiting", error?, updated?}
//   /calls/<write>   the last "api" action's outcome: {status: "pending" | "ok" | "error", error?}
// Reads are shared by URL, so three sources over /api/overview make one request per poll, and
// they only poll while a workspace on screen uses them (and not while the tab is hidden).

import { uiState } from "../app/store";
import { READS, type ReadEndpoint } from "./catalog";
import { applySource, pointer, pollSeconds, readURL, sourceOrder, writeRequest, type ApiParams, type SourceDef } from "./eval";

type Listener = () => void;
type Fetch = {
  url: string; read: string;
  data: unknown; error?: string; updated?: string; loaded: boolean;
  subs: Map<Listener, number>; timer?: number;
};

const fetches = new Map<string, Fetch>();

async function load(f: Fetch) {
  try {
    const r = await fetch(f.url, { headers: { Accept: "application/json" } });
    if (!r.ok) throw new Error(`${r.status} ${(await r.text()).slice(0, 160)}`.trim());
    f.data = await r.json();
    f.error = undefined;
    f.updated = new Date().toISOString();
  } catch (e) {
    f.error = (e as Error).message || "unreachable";
  }
  f.loaded = true;
  f.subs.forEach((_, cb) => cb());
}

function schedule(f: Fetch) {
  clearInterval(f.timer);
  f.timer = undefined;
  if (!f.subs.size) return;
  const every = Math.min(...f.subs.values());
  f.timer = window.setInterval(() => { if (!document.hidden) load(f); }, every * 1000);
}

/** Watch a read's URL; the first watcher (or a hidden tab coming back) loads it at once. */
function watch(url: string, read: string, every: number, cb: Listener): () => void {
  let f = fetches.get(url);
  if (!f) { f = { url, read, data: undefined, loaded: false, subs: new Map() }; fetches.set(url, f); }
  const fresh = f.subs.size === 0;
  f.subs.set(cb, every);
  schedule(f);
  if (fresh) load(f);
  const fx = f;
  return () => { fx.subs.delete(cb); schedule(fx); };
}

const onVisible = () => { if (!document.hidden) for (const f of fetches.values()) if (f.subs.size) load(f); };
if (typeof document !== "undefined") document.addEventListener("visibilitychange", onVisible);

/** Load these reads again now (all of them when names is empty): after a write, or the refresh action. */
export function refreshReads(names: string[] = []) {
  for (const f of fetches.values()) if (f.subs.size && (!names.length || names.includes(f.read))) load(f);
}

const same = (a: unknown, b: unknown) => a === b || JSON.stringify(a) === JSON.stringify(b);

/**
 * Run a workspace's sources until the returned stop is called. State changes (a selection, a
 * search field) re-evaluate params and conditions that read them.
 */
export function runSources(defs: Record<string, SourceDef> | undefined): () => void {
  const sources = defs ?? {};
  const order = sourceOrder(sources);
  const live = new Map<string, { url: string; off: () => void }>();
  const get = (p: string) => uiState.get(p);
  let busy = false, again = false, stopped = false;
  // history: each source's samples, and the load (the read's "updated") the last one came from.
  const hist = new Map<string, { stamp: unknown; samples: { at: string; value: unknown }[] }>();

  const compute = () => {
    if (stopped) return;
    if (busy) { again = true; return; }
    busy = true;
    try {
      do {
        again = false;
        // Reads whose URL changed (a param follows state) move to the new one.
        for (const name of order) {
          const def = sources[name];
          if (!def.get) continue;
          const url = readURL(def, get);
          const cur = live.get(name);
          if (cur?.url === url) continue;
          cur?.off();
          live.delete(name);
          if (url) live.set(name, { url, off: watch(url, def.get, pollSeconds(def), compute) });
        }
        const values: Record<string, unknown> = {};
        const statuses: Record<string, Record<string, unknown>> = {};
        const stamps: Record<string, unknown> = {};
        const updates: Record<string, unknown> = {};
        for (const name of order) {
          const def = sources[name];
          let base: unknown, status: Record<string, unknown>;
          if (def.get) {
            const l = live.get(name), f = l && fetches.get(l.url);
            const ep = (READS as Record<string, ReadEndpoint>)[def.get];
            if (!f) { base = undefined; status = { status: "waiting" }; }
            else if (!f.loaded) { base = undefined; status = { status: "loading" }; }
            else {
              base = f.data === undefined ? undefined : pointer(f.data, ep.at);
              status = f.error ? { status: "error", error: f.error, updated: f.updated } : { status: "ready", updated: f.updated };
              stamps[name] = f.updated;
            }
          } else {
            base = values[def.from!];
            status = statuses[def.from!] ?? { status: "loading" };
            stamps[name] = stamps[def.from!];
          }
          statuses[name] = status;
          values[name] = base === undefined ? null : applySource(base, def, get);
          if (def.history) {
            const h = hist.get(name) ?? { stamp: undefined, samples: [] };
            if (values[name] !== null && stamps[name] && stamps[name] !== h.stamp) {
              h.stamp = stamps[name];
              h.samples = [...h.samples, { at: String(stamps[name]), value: values[name] }].slice(-def.history);
            }
            hist.set(name, h);
            values[name] = h.samples;
          }
          if (!same(get(`/data/${name}`), values[name])) updates[`/data/${name}`] = values[name];
          if (!same(get(`/sources/${name}`), status)) updates[`/sources/${name}`] = status;
        }
        if (Object.keys(updates).length) uiState.update(updates);
      } while (again && !stopped);
    } finally {
      busy = false;
    }
  };

  const unsub = uiState.subscribe(compute);
  compute();
  return () => {
    stopped = true;
    unsub();
    for (const l of live.values()) l.off();
    live.clear();
  };
}

// ---------- The api and refresh actions ----------

/**
 * json-render hands a top-level {"$item": "id"} action param over as the item's state path
 * ("/data/busy/2/id"); this reads the value there instead. Nested values arrive resolved.
 */
function deref(v: unknown): unknown {
  if (typeof v === "string" && v.startsWith("/data/")) {
    const at = uiState.get(v);
    if (at !== undefined) return at;
  }
  return v;
}

/** The "api" action: call an allowed write, then refresh what it changes. */
export async function callWrite(p: ApiParams | undefined) {
  if (!p) return;
  const req = writeRequest(p, deref);
  const at = `/calls/${p.call ?? "unknown"}`;
  if ("error" in req) { uiState.set(at, { status: "error", error: req.error }); return; }
  if (req.ep.confirm && !window.confirm(`${req.ep.description}\n\nAre you sure?`)) return;
  uiState.set(at, { status: "pending" });
  try {
    const r = await fetch(req.url, { method: req.method, headers: { "Content-Type": "application/json" }, body: req.body ? JSON.stringify(req.body) : undefined });
    if (!r.ok) {
      const text = await r.text();
      let msg = text;
      try { msg = JSON.parse(text).error ?? text; } catch { /* plain text */ }
      throw new Error(msg.slice(0, 300) || String(r.status));
    }
    uiState.set(at, { status: "ok", at: new Date().toISOString() });
  } catch (e) {
    uiState.set(at, { status: "error", error: (e as Error).message });
  }
  refreshReads([...req.ep.refreshes, ...(Array.isArray(p.refresh) ? p.refresh.map(String) : [])]);
}

/** The "refresh" action: load reads again now ({"reads": ["threads"]}; none: every one on screen). */
export async function refreshAction(p?: { reads?: unknown }) {
  refreshReads(Array.isArray(p?.reads) ? p.reads.map(String) : []);
}

export { deref as derefItemPath };
export type { ApiParams };
