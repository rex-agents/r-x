// rux's service worker (docs/rux/notifications.md). rux serve stamps the version below with a
// hash of the embedded app, so each build installs a new worker with its own cache.
//
// - The app shell (the page, ui.js, the composer's editor, the icon, the manifest, the fonts) is
//   cached, so the app opens offline or on a flaky network and shows "reconnecting" until the
//   authority answers.
// - The API and the event streams are never cached: /api/ goes straight to the network.
// - A new worker waits until the page says "reload" (the page shows "new version, reload").
// - Push: shows the authority's notifications, unless this conversation is on screen, and opens
//   the app at the agent's conversation when one is tapped.
const VERSION = "__RUX_SHELL_VERSION__";
const SHELL = "rux-shell-" + VERSION;
const FONTS = "rux-fonts-v1";
const SHELL_FILES = ["./", "ui.js", "vendor/prosemirror.js", "icon.svg", "manifest.json", "mascot.png", "icons/icon-192.png", "icons/icon-512.png", "icons/maskable-512.png", "apple-touch-icon.png"];

self.addEventListener("install", (e) => {
  e.waitUntil(caches.open(SHELL).then((c) => Promise.all(SHELL_FILES.map((f) =>
    fetch(f, { cache: "no-cache" }).then((r) => r.ok ? c.put(f, r) : null).catch(() => null)))));
  // No skipWaiting here: an open page keeps the worker it started with until the user reloads.
});

self.addEventListener("activate", (e) => {
  e.waitUntil((async () => {
    for (const k of await caches.keys()) if (k.startsWith("rux-shell-") && k !== SHELL) await caches.delete(k);
    await self.clients.claim();
  })());
});

self.addEventListener("message", (e) => {
  if (e.data?.type === "skip-waiting") self.skipWaiting();
  if (e.data?.type === "version") e.source?.postMessage({ type: "version", version: VERSION });
});

const scopePath = new URL(self.registration.scope).pathname;

self.addEventListener("fetch", (e) => {
  const req = e.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.hostname === "fonts.googleapis.com" || url.hostname === "fonts.gstatic.com") { e.respondWith(fonts(req)); return; }
  if (url.origin !== location.origin) return;
  const path = url.pathname.slice(scopePath.length);
  // Network only, never cached: the API, the event streams, thread assets, the worker itself.
  if (path.startsWith("api/") || path === "sw.js" || req.headers.get("accept")?.includes("text/event-stream")) return;
  // The next-generation app under next/ has its own build and caching; leave it to the network.
  if (path.startsWith("next/")) return;
  if (req.mode === "navigate") { e.respondWith(shell(req, "./")); return; }
  if (SHELL_FILES.includes(path)) e.respondWith(shell(req, path));
});

// shell answers from the network when it can (so a fresh theme or mascot shows), and from this
// version's cache when the network fails or takes more than a few seconds.
async function shell(req, key) {
  const cache = await caches.open(SHELL);
  const net = fetch(req).then((r) => { if (r.ok && key !== "./") cache.put(key, r.clone()); return r; });
  const timeout = new Promise((res) => setTimeout(res, 4000));
  try {
    const r = await Promise.race([net, timeout]);
    if (r) return r;
  } catch {}
  const hit = await cache.match(key);
  if (hit) return hit;
  return net; // nothing cached: wait for the network after all
}

// fonts: cache first, refreshed in the background.
async function fonts(req) {
  const cache = await caches.open(FONTS);
  const hit = await cache.match(req);
  const net = fetch(req).then((r) => { if (r.ok || r.type === "opaque") cache.put(req, r.clone()); return r; }).catch(() => hit);
  return hit || net;
}

// ---- push ----

self.addEventListener("push", (e) => {
  let n = {};
  try { n = e.data ? e.data.json() : {}; } catch { n = { title: "Work", body: e.data?.text() || "" }; }
  e.waitUntil(show(n));
});

async function show(n) {
  const wins = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
  // The conversation is on screen: let the page know instead of notifying.
  const route = n.url || "#/";
  const onScreen = wins.find((c) => c.visibilityState === "visible" && c.focused && new URL(c.url).hash === route);
  for (const c of wins) c.postMessage({ type: "push", note: n, shown: !onScreen });
  if (onScreen && n.kind !== "test") return;
  const icon = new URL("icons/icon-192.png", self.registration.scope).href;
  await self.registration.showNotification(n.title || "Work", {
    body: n.body || "", tag: n.tag || "rux", renotify: true, icon, badge: icon,
    timestamp: n.ts || Date.now(), requireInteraction: n.kind === "input",
    data: { url: route, thread: n.thread, project: n.project, kind: n.kind },
  });
}

self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  const route = e.notification.data?.url || "#/";
  const target = new URL(self.registration.scope);
  target.hash = route;
  e.waitUntil((async () => {
    const wins = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
    const win = wins.find((c) => c.focused) || wins[0];
    if (win) {
      win.postMessage({ type: "open", url: route }); // the page routes there (keeps its state)
      try { await win.focus(); } catch {}
      return;
    }
    await self.clients.openWindow(target.href);
  })());
});

// A push service rotated the subscription: subscribe again and tell the authority.
self.addEventListener("pushsubscriptionchange", (e) => {
  e.waitUntil((async () => {
    const key = await fetch("api/push/key").then((r) => r.json()).catch(() => null);
    if (!key?.public_key) return;
    const sub = await self.registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key.public_key });
    if (e.oldSubscription) await fetch("api/push/subscribe", { method: "DELETE", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ endpoint: e.oldSubscription.endpoint }) }).catch(() => {});
    await fetch("api/push/subscribe", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ ...sub.toJSON(), user_agent: navigator.userAgent }) });
  })());
});
