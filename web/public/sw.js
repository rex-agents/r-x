// rux's service worker (docs/rux/notifications.md), for the /next app. Vite copies it into the
// build as is; rux serve serves it at /sw.js (one registration for the whole origin) and stamps
// the version below with a hash of the embedded app, so each build installs a new worker.
//
// - The app shell is cached: /next/'s page (fresh from the network when it answers within a few
//   seconds) and its hashed assets (they never change), so the app opens offline or on a flaky
//   network.
// - The API and the event streams are never cached: /api/ goes straight to the network.
// - Push: shows the authority's notifications, unless that conversation is on a focused screen,
//   and opens the app at the agent's conversation when one is tapped (src/app/pwa.ts).
const VERSION = "__RUX_SHELL_VERSION__";
const SHELL = "rux-shell-" + VERSION;
const FONTS = "rux-fonts-v1";
const APP = "/next/";

self.addEventListener("install", (e) => {
  // The page, and the scripts and styles it names, so the first offline open works too.
  e.waitUntil((async () => {
    const c = await caches.open(SHELL);
    try {
      const r = await fetch(APP, { cache: "no-cache" });
      if (!r.ok) return;
      const html = await r.clone().text();
      await c.put(APP, r);
      const assets = [...new Set(html.match(/\/next\/assets\/[^"'\s)]+/g) ?? [])];
      await Promise.all(assets.map((a) => fetch(a).then((x) => (x.ok ? c.put(a, x) : null)).catch(() => null)));
    } catch { /* offline while installing: the cache fills as the app loads */ }
  })());
  // No skipWaiting here: an open page keeps the worker it started with until it's reloaded.
});

self.addEventListener("activate", (e) => {
  e.waitUntil((async () => {
    for (const k of await caches.keys()) if (k.startsWith("rux-shell-") && k !== SHELL) await caches.delete(k);
    await self.clients.claim();
  })());
});

// What each page has on screen (src/app/pwa.ts posts it): client id → {threads, lead}.
const showing = new Map();

self.addEventListener("message", (e) => {
  const d = e.data ?? {};
  if (d.type === "skip-waiting") self.skipWaiting();
  if (d.type === "version") e.source?.postMessage({ type: "version", version: VERSION });
  if (d.type === "showing" && e.source?.id) showing.set(e.source.id, { threads: Array.isArray(d.threads) ? d.threads : [], lead: !!d.lead });
});

self.addEventListener("fetch", (e) => {
  const req = e.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.hostname === "fonts.googleapis.com" || url.hostname === "fonts.gstatic.com") { e.respondWith(fonts(req)); return; }
  if (url.origin !== location.origin) return;
  // Network only, never cached: the API, the event streams, the worker itself.
  if (url.pathname.startsWith("/api/") || url.pathname === "/sw.js" || req.headers.get("accept")?.includes("text/event-stream")) return;
  if (url.pathname.startsWith("/next/assets/")) { e.respondWith(asset(req)); return; }
  if (req.mode === "navigate" && url.pathname.startsWith(APP)) e.respondWith(page(req));
});

// page answers from the network when it can (a new build shows at once), and from this
// version's cache when the network fails or takes more than a few seconds.
async function page(req) {
  const cache = await caches.open(SHELL);
  const net = fetch(req).then((r) => { if (r.ok && new URL(req.url).pathname === APP) cache.put(APP, r.clone()); return r; });
  const timeout = new Promise((res) => setTimeout(res, 4000));
  try {
    const r = await Promise.race([net, timeout]);
    if (r) return r;
  } catch {}
  const hit = await cache.match(APP);
  if (hit) return hit;
  return net; // nothing cached: wait for the network after all
}

// asset: a hashed file never changes, so the cache answers first.
async function asset(req) {
  const cache = await caches.open(SHELL);
  const hit = await cache.match(req);
  if (hit) return hit;
  const r = await fetch(req);
  if (r.ok) cache.put(req, r.clone());
  return r;
}

// fonts: cache first, refreshed in the background.
async function fonts(req) {
  const cache = await caches.open(FONTS);
  const hit = await cache.match(req);
  const net = fetch(req).then((r) => { if (r.ok || r.type === "opaque") cache.put(req, r.clone()); return r; }).catch(() => hit);
  return hit || net;
}

// ---- push ----

// target is the address a note opens. Notes carry /next addresses (/next/?thread=ID,
// /next/?lead=1, /next/); an older authority in the pack still sends the classic app's routes.
function target(u) {
  if (typeof u !== "string" || !u) return APP;
  if (u.startsWith(APP)) return u;
  const t = /^#\/t\/([^/?]+)/.exec(u);
  if (t) { try { return APP + "?thread=" + encodeURIComponent(decodeURIComponent(t[1])); } catch { return APP; } }
  if (/^#\/lead(\/|$)/.test(u)) return APP + "?lead=1";
  return APP;
}

self.addEventListener("push", (e) => {
  let n = {};
  try { n = e.data ? e.data.json() : {}; } catch { n = { title: "rux", body: e.data?.text() || "" }; }
  e.waitUntil(show(n));
});

async function show(n) {
  const url = target(n.url);
  const lead = url.includes("lead=1");
  const wins = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
  // The conversation is on a focused screen: let the page know instead of notifying.
  const onScreen = wins.find((c) => {
    const s = showing.get(c.id);
    return c.visibilityState === "visible" && c.focused && s && (lead ? s.lead : !!n.thread && s.threads.includes(n.thread));
  });
  for (const c of wins) c.postMessage({ type: "push", note: n, shown: !onScreen });
  if (onScreen && n.kind !== "test") return;
  const icon = new URL("/icons/icon-192.png", self.location.origin).href;
  await self.registration.showNotification(n.title || "rux", {
    body: n.body || "", tag: n.tag || "rux", renotify: true, icon, badge: icon,
    timestamp: n.ts || Date.now(), requireInteraction: n.kind === "input",
    data: { url, thread: n.thread, project: n.project, kind: n.kind },
  });
}

self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  const url = target(e.notification.data?.url);
  e.waitUntil((async () => {
    const wins = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
    const app = wins.filter((c) => new URL(c.url).pathname.startsWith(APP));
    const win = app.find((c) => c.focused) || app[0];
    if (win) {
      win.postMessage({ type: "open", url }); // the page goes there and keeps its state
      try { await win.focus(); } catch {}
      return;
    }
    await self.clients.openWindow(url);
  })());
});

// A push service rotated the subscription: subscribe again and tell the authority.
self.addEventListener("pushsubscriptionchange", (e) => {
  e.waitUntil((async () => {
    const key = await fetch("/api/push/key").then((r) => r.json()).catch(() => null);
    if (!key?.public_key) return;
    const sub = await self.registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key.public_key });
    if (e.oldSubscription) await fetch("/api/push/subscribe", { method: "DELETE", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ endpoint: e.oldSubscription.endpoint }) }).catch(() => {});
    await fetch("/api/push/subscribe", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ ...sub.toJSON(), user_agent: navigator.userAgent }) });
  })());
});
