// Just enough of a browser for unit tests that import components (node:test has no DOM): modules
// such as app/device.ts read the window and mark the document when they load. Import it first.
const g = globalThis as Record<string, unknown>;
if (typeof g.window === "undefined") {
  const noop = () => undefined;
  const el = () => ({ dataset: {}, style: { setProperty: noop, removeProperty: noop }, setAttribute: noop, removeAttribute: noop, classList: { add: noop, remove: noop, toggle: noop, contains: () => false }, addEventListener: noop, removeEventListener: noop, appendChild: noop });
  const mq = (q: string) => ({ matches: false, media: q, addEventListener: noop, removeEventListener: noop, addListener: noop, removeListener: noop });
  const store = new Map<string, string>();
  g.localStorage = { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => void store.set(k, String(v)), removeItem: (k: string) => void store.delete(k), clear: () => store.clear() };
  g.sessionStorage = g.localStorage;
  g.matchMedia = mq;
  if (typeof g.navigator === "undefined") g.navigator = { userAgent: "node", platform: "node", maxTouchPoints: 0, language: "en" }; // Node < 21 has none
  g.HTMLElement ??= class { focus() {} blur() {} };
  g.document = { documentElement: el(), body: el(), head: el(), hidden: false, createElement: el, addEventListener: noop, removeEventListener: noop, querySelector: () => null };
  g.window = Object.assign(g, { innerWidth: 1280, innerHeight: 800, screen: { width: 1280, height: 800 }, devicePixelRatio: 1, addEventListener: noop, removeEventListener: noop, setTimeout, clearTimeout, setInterval, clearInterval, matchMedia: mq });
}
export {};
