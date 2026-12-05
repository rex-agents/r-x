// The installed app and its notifications, page side (docs/rux/notifications.md): registers the
// service worker (public/sw.js, served at /sw.js), opens the address a tapped notification
// carries, and tells the authority (POST /api/push/viewing) and the worker which conversations
// are on screen, so you aren't notified about what you're looking at.
//
// Notification addresses (internal/rux/push.go pushRoute): /next/?thread=ID opens that thread's
// conversation, /next/?lead=1 your agent's chat, /next/ the app.

import { useEffect } from "react";

export const APP_PATH = "/next/";
/** The address that opens a thread's conversation (a notification's, a link's). */
export const threadAddress = (id: string) => `${APP_PATH}?thread=${encodeURIComponent(id)}`;
export const LEAD_ADDRESS = `${APP_PATH}?lead=1`;

/** What an address asks for: a thread's conversation, your agent's chat, or just the app. */
export function parseAddress(url: string): { thread?: string; lead?: boolean } {
  let u: URL;
  try { u = new URL(url, "http://x"); } catch { return {}; }
  const thread = u.searchParams.get("thread") || undefined;
  return { thread, lead: u.searchParams.has("lead") || undefined };
}

// ---------- the service worker ----------

/** Registers /sw.js for the whole origin (where push works: a secure context, a real build). */
export function registerServiceWorker(onOpen: (url: string) => void) {
  if (typeof navigator === "undefined" || !("serviceWorker" in navigator) || !isSecureContext || import.meta.env.DEV) return;
  navigator.serviceWorker.register("/sw.js", { scope: "/" }).catch((e) => console.warn("rux: service worker:", e));
  // A tapped notification, with this app already open: go there without reloading.
  navigator.serviceWorker.addEventListener("message", (e) => {
    if (e.data?.type === "open" && typeof e.data.url === "string") onOpen(e.data.url);
  });
  navigator.serviceWorker.addEventListener("controllerchange", () => report(true));
}

// ---------- what's on screen ----------

type Shown = { thread?: string; lead?: boolean };
const shown = new Map<symbol, Shown>();
const tab = Math.random().toString(36).slice(2, 10);
let sent = new Set<string>(); // the view keys this tab last reported visible
let timer: number | undefined;
let started = false;

/** Keys and reports for what's shown now: each conversation once, your agent's chat as the lead. */
function current(): Map<string, Record<string, unknown>> {
  const out = new Map<string, Record<string, unknown>>();
  for (const s of shown.values()) {
    if (s.lead) out.set("lead", { route: LEAD_ADDRESS, thread: s.thread, lead: true });
    else if (s.thread) out.set(s.thread, { route: threadAddress(s.thread), thread: s.thread });
  }
  return out;
}

function post(key: string, body: Record<string, unknown>) {
  fetch("/api/push/viewing", { method: "POST", headers: { "Content-Type": "application/json" }, keepalive: true,
    body: JSON.stringify({ view: `${tab}:${key}`.slice(0, 64), ...body }) }).catch(() => undefined);
}

/** Tells the authority (and the worker) what's on screen; a report lasts 90 s, so it repeats every 45 s. */
function report(force = false) {
  const visible = document.visibilityState === "visible";
  const now = visible ? current() : new Map<string, Record<string, unknown>>();
  for (const key of sent) if (!now.has(key)) post(key, { visible: false });
  for (const [key, body] of now) if (force || !sent.has(key)) post(key, { ...body, visible: true });
  sent = new Set(now.keys());
  const threads = [...now.values()].map((b) => b.thread).filter(Boolean);
  navigator.serviceWorker?.controller?.postMessage({ type: "showing", threads, lead: now.has("lead") });
}

function schedule() {
  clearTimeout(timer);
  timer = window.setTimeout(() => report(), 300);
}

function start() {
  if (started || typeof document === "undefined") return;
  started = true;
  document.addEventListener("visibilitychange", () => report(true));
  addEventListener("pagehide", () => { for (const key of sent) post(key, { visible: false }); sent = new Set(); });
  setInterval(() => { if (sent.size) report(true); }, 45_000);
}

/** While mounted, `thread`'s conversation counts as on screen (lead: it's your agent's chat). */
export function useShowing(thread: string | null | undefined, lead = false) {
  useEffect(() => {
    if (!thread && !lead) return;
    start();
    const k = Symbol();
    shown.set(k, { thread: thread ?? undefined, lead });
    schedule();
    return () => { shown.delete(k); schedule(); };
  }, [thread, lead]);
}
