// The rux API, as hooks. One poller per resource is shared by every block that uses it, so ten
// panels showing threads still make one request every few seconds.

import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";

export type Thread = {
  id: string; title: string; status: string; connected: boolean; project?: string; parent?: string;
  guest?: string; repo?: string; branch?: string; cost?: number; created?: string; updated?: string;
  archived?: boolean; kind?: string; prompt?: string; depth?: number; step?: string;
};
export type Project = { id: string; name: string; repo?: string; notes?: string };
export type Guest = { name: string; phase: string; cpu: number; mem_bytes: number; mem_limit: number; procs: number; thread_id?: string; thread_title?: string; status?: string; connected?: boolean; streaming?: boolean };
export type Overview = { at: number; host: { name: string; cpus: number; mem_bytes: number; load: number[] }; guests: Guest[] };

async function getJSON<T>(path: string): Promise<T> {
  const r = await fetch(path, { headers: { Accept: "application/json" } });
  if (!r.ok) throw new Error(`${path}: ${r.status} ${(await r.text()).slice(0, 200)}`);
  return r.json();
}

export async function postJSON<T = unknown>(path: string, body: unknown): Promise<T> {
  const r = await fetch(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  const text = await r.text();
  if (!r.ok) {
    let msg = text;
    try { msg = JSON.parse(text).error ?? text; } catch { /* plain text */ }
    throw new Error(msg.slice(0, 400) || `${r.status}`);
  }
  return (text ? JSON.parse(text) : {}) as T;
}

type Resource<T> = { data: T | undefined; error: string | undefined; loading: boolean };

/** A polled resource shared by all subscribers; it only polls while someone is watching. */
function resource<T>(path: string, everyMs: number) {
  let state: Resource<T> = { data: undefined, error: undefined, loading: true };
  const subs = new Set<() => void>();
  let timer: number | undefined;
  const set = (s: Partial<Resource<T>>) => { state = { ...state, ...s }; subs.forEach((f) => f()); };
  const load = async () => {
    try { set({ data: await getJSON<T>(path), error: undefined, loading: false }); }
    catch (e) { set({ error: (e as Error).message, loading: false }); }
  };
  const tick = () => { if (!document.hidden) load(); };
  return {
    subscribe(f: () => void) {
      subs.add(f);
      if (subs.size === 1) { load(); timer = window.setInterval(tick, everyMs); document.addEventListener("visibilitychange", tick); }
      return () => {
        subs.delete(f);
        if (!subs.size) { clearInterval(timer); document.removeEventListener("visibilitychange", tick); }
      };
    },
    get: () => state,
    refresh: load,
  };
}

const threadsRes = resource<Thread[]>("/api/threads", 4000);
const overviewRes = resource<Overview>("/api/overview", 5000);
const projectsRes = resource<Project[]>("/api/projects", 30000);

export const refreshThreads = () => threadsRes.refresh();
export const useThreads = () => useSyncExternalStore(threadsRes.subscribe, threadsRes.get);
export const useOverview = () => useSyncExternalStore(overviewRes.subscribe, overviewRes.get);
export const useProjects = () => useSyncExternalStore(projectsRes.subscribe, projectsRes.get);

export function useThread(id: string | null | undefined): Thread | undefined {
  const { data } = useThreads();
  return useMemo(() => data?.find((t) => t.id === id), [data, id]);
}

export function threadTone(t: Pick<Thread, "status" | "connected">): "success" | "warning" | "danger" | "muted" | "accent" | "info" {
  switch (t.status) {
    case "running": case "working": return "accent";
    case "idle": return t.connected ? "success" : "muted";
    case "asleep": case "sleeping": return "muted";
    case "waking": case "starting": case "provisioning": return "info";
    case "failed": case "lost": return "danger";
    default: return "muted";
  }
}

export function statusLabel(t: Pick<Thread, "status" | "connected">): string {
  if (t.status === "idle") return t.connected ? "waiting for you" : "idle";
  if (t.status === "running") return "working";
  return t.status;
}

// ---------- Conversation ----------

export type ChatItem =
  | { kind: "user"; key: string; text: string; ts: number; pending?: boolean }
  | { kind: "assistant"; key: string; text: string; ts: number }
  | { kind: "tool"; key: string; name: string; summary: string; ts: number; error?: boolean }
  | { kind: "note"; key: string; text: string; ts: number; tone?: "muted" | "danger" | "success" }
  | { kind: "turn"; key: string; ts: number; cost?: number; ms?: number };

type StoredEvent = { id: number; ts: number; src: string; ev: any };

function toolSummary(name: string, input: any): string {
  if (!input || typeof input !== "object") return "";
  const v = input.description ?? input.command ?? input.file_path ?? input.path ?? input.pattern ?? input.url ?? input.prompt ?? input.query ?? "";
  return String(v).split("\n")[0].slice(0, 160) || name;
}

/** Fold raw thread events into chat items. Pure: same events in, same items out. */
export function foldEvents(events: StoredEvent[]): { items: ChatItem[]; status?: string } {
  const items: ChatItem[] = [];
  const seenUser = new Set<string>();
  let status: string | undefined;
  for (const se of events) {
    const ev = se.ev ?? {};
    const k = String(se.id);
    switch (ev.type) {
      case "rux_queued":
        if (ev.mid && !seenUser.has(ev.mid) && ev.text) items.push({ kind: "user", key: "q" + ev.mid, text: ev.text, ts: se.ts, pending: true });
        break;
      case "rux_user": {
        if (!ev.text || String(ev.text).startsWith("[rux]")) break;
        seenUser.add(ev.mid);
        const i = items.findIndex((x) => x.key === "q" + ev.mid);
        if (i >= 0) items.splice(i, 1);
        items.push({ kind: "user", key: k, text: ev.text, ts: se.ts });
        break;
      }
      case "assistant":
        for (const [n, c] of (ev.message?.content ?? []).entries()) {
          if (c.type === "text" && c.text?.trim()) items.push({ kind: "assistant", key: `${k}.${n}`, text: c.text, ts: se.ts });
          else if (c.type === "tool_use") items.push({ kind: "tool", key: `${k}.${n}`, name: c.name, summary: toolSummary(c.name, c.input), ts: se.ts });
        }
        break;
      case "result":
        items.push({ kind: "turn", key: k, ts: se.ts, cost: ev.total_cost_usd, ms: ev.duration_ms });
        break;
      case "rux_error":
        items.push({ kind: "note", key: k, text: ev.text ?? "error", ts: se.ts, tone: "danger" });
        break;
      case "rux_asleep":
        items.push({ kind: "note", key: k, text: "Asleep. The next message wakes it.", ts: se.ts });
        break;
      case "rux_wake":
        items.push({ kind: "note", key: k, text: "Waking up…", ts: se.ts });
        break;
      case "rux_status":
        status = ev.status ?? status;
        break;
    }
  }
  return { items, status };
}

/** A thread's conversation: the latest page, then live over SSE. */
export function useConversation(id: string | null | undefined) {
  const [events, setEvents] = useState<StoredEvent[]>([]);
  const [state, setState] = useState<"idle" | "loading" | "live" | "error">("idle");
  const [error, setError] = useState<string>();
  const lastId = useRef(0);

  useEffect(() => {
    setEvents([]); lastId.current = 0; setError(undefined);
    if (!id) { setState("idle"); return; }
    let es: EventSource | undefined;
    let cancelled = false;
    let buffer: StoredEvent[] = [];
    let raf = 0;
    const flush = () => { raf = 0; const b = buffer; buffer = []; setEvents((prev) => prev.concat(b)); };
    setState("loading");
    getJSON<{ events: StoredEvent[] }>(`/api/threads/${encodeURIComponent(id)}/events/page?min=400`)
      .then((pg) => {
        if (cancelled) return;
        setEvents(pg.events);
        lastId.current = pg.events.at(-1)?.id ?? 0;
        if (import.meta.env.DEV && location.hash === "#nolive") { setState("live"); return; } // headless checks
        es = new EventSource(`/api/threads/${encodeURIComponent(id)}/events?slim=1&after=${lastId.current}`);
        es.onmessage = (m) => {
          try {
            const se = JSON.parse(m.data) as StoredEvent;
            if (se.id <= lastId.current) return;
            lastId.current = se.id;
            buffer.push(se);
            if (!raf) raf = requestAnimationFrame(flush);
          } catch { /* a keepalive */ }
        };
        es.addEventListener("caughtup", () => setState("live"));
        es.onerror = () => setState((s) => (s === "live" ? "loading" : s));
      })
      .catch((e) => { if (!cancelled) { setError((e as Error).message); setState("error"); } });
    return () => { cancelled = true; es?.close(); if (raf) cancelAnimationFrame(raf); };
  }, [id]);

  const folded = useMemo(() => foldEvents(events), [events]);
  return { ...folded, state, error };
}

export async function sendMessage(id: string, text: string) {
  await postJSON(`/api/threads/${encodeURIComponent(id)}/messages`, { text });
  refreshThreads();
}

export async function interruptThread(id: string) {
  await postJSON(`/api/threads/${encodeURIComponent(id)}/interrupt`, {});
}

export async function createThread(req: { prompt: string; project?: string; title?: string }): Promise<{ id?: string }> {
  const r = await postJSON<{ id?: string }>("/api/threads", req);
  refreshThreads();
  return r;
}

// ---------- The compose agent ----------

export type ComposeAgent = { id: string; name: string; available: boolean };

export const listAgents = () => getJSON<{ agents: ComposeAgent[] }>("/api/next/agents").then((r) => r.agents);

export const composeWithAgent = (req: { agent: string; system: string; prompt: string; model?: string }) =>
  postJSON<{ text: string }>("/api/next/compose", req).then((r) => r.text);

export function money(n: number | undefined): string {
  if (!n) return "$0";
  return n >= 100 ? `$${n.toFixed(0)}` : `$${n.toFixed(2)}`;
}

export function ago(iso: string | number | undefined): string {
  if (!iso) return "";
  const t = typeof iso === "number" ? iso : Date.parse(iso);
  if (!t || t < 0) return "";
  const s = Math.max(0, (Date.now() - t) / 1000);
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

export function bytes(n: number): string {
  if (!n) return "0";
  const u = ["B", "KB", "MB", "GB", "TB"];
  const i = Math.min(u.length - 1, Math.floor(Math.log(n) / Math.log(1024)));
  return `${(n / 1024 ** i).toFixed(i >= 3 ? 1 : 0)} ${u[i]}`;
}

// ---------- Metrics and live history ----------

export type Metrics = {
  at: number; turns_total: number;
  days: { date: string; label: string; turns: number }[];
  hours: { t: number; label: string; turns: number }[];
  projects: { project: string; turns: number }[];
  usage: { windows: { name: string; pct: number; resets: string }[]; note?: string };
  hosts: { host: string; labels: string[]; load: number[]; mem: number[]; guests: number[]; samples: number }[];
};
export type Pack = { leader: string; authorities: { name: string; status: string; host?: { cpus?: number; load?: number; guests_used?: number; guests_max?: number } }[] };

const metricsRes = resource<Metrics>("/api/next/metrics", 30000);
const packRes = resource<Pack>("/api/pack", 15000);
export const useMetrics = () => useSyncExternalStore(metricsRes.subscribe, metricsRes.get);
export const usePack = () => useSyncExternalStore(packRes.subscribe, packRes.get);

/** Live samples taken in this browser from the pollers above, for sparklines that move. */
type LivePoint = { t: number; working: number; waiting: number; load: number; guests: number };
let live: LivePoint[] = (() => { try { return JSON.parse(sessionStorage.getItem("rux-next:live") ?? "[]"); } catch { return []; } })();
const liveSubs = new Set<() => void>();
function sample() {
  const ts = threadsRes.get().data, ov = overviewRes.get().data;
  if (!ts && !ov) return;
  const last = live[live.length - 1];
  const p: LivePoint = {
    t: Date.now(),
    working: ts ? ts.filter((t) => !t.archived && (t.status === "running" || t.status === "working")).length : last?.working ?? 0,
    waiting: ts ? ts.filter((t) => !t.archived && t.status === "idle" && t.connected).length : last?.waiting ?? 0,
    load: ov ? Math.round((ov.host.load?.[0] ?? 0) * 10) / 10 : last?.load ?? 0,
    guests: ov ? ov.guests.filter((g) => g.phase === "running").length : last?.guests ?? 0,
  };
  if (last && p.t - last.t < 4000) live[live.length - 1] = p; else live = [...live, p].slice(-180);
  try { sessionStorage.setItem("rux-next:live", JSON.stringify(live)); } catch { /* fine */ }
  liveSubs.forEach((f) => f());
}
/** Start sampling (the App does, once): it keeps both pollers warm while rux is open. */
let sampling = false;
export function startLiveSampler() {
  if (sampling) return;
  sampling = true;
  threadsRes.subscribe(sample);
  overviewRes.subscribe(sample);
}
export const useLive = () => useSyncExternalStore((f) => { liveSubs.add(f); return () => liveSubs.delete(f); }, () => live);
