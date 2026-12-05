// Workspaces as trees of routes (the workspace document v2). A workspace's base layout and panels
// are its "/" route; `routes` adds more ("/t/:thread", "/t/:thread/files", "/new"), each a surface
// (a scene spec, or a layout of panels) with its own backdrop, theme and overlays. A route
// inherits what it doesn't name from its parent ("/t/:thread" is "/t/:thread/files"'s parent),
// and a route presented as a dialog, sheet, drawer or popover opens over the route under it, so
// a modal can still be linked to. Overlays (dialog, sheet, popover, drawer, toast, menu) belong to
// the workspace or route that designs them; only the lead is global (the system layer).
//
// Everything here is pure, so it's tested (routes.test.ts) and mirrored by the server
// (internal/rux/next_validate_routes.go) and the terminal (internal/rux/wsspec/routes.go).

import type { Spec } from "@json-render/core";
import { mergeTheme, type ThemeSpec } from "../ds/theme";
import { forDevice, layoutPanels, type Device, type LayoutNode, type OverlayDef, type OverlayKind, type PanelDef, type Present, type RouteDef, type WorkspaceDef } from "./setup";

export type Params = Record<string, string>;
export const ROOT = "/";

const PARAM = /^:[A-Za-z][A-Za-z0-9]*$/;
const STATIC = /^[a-z0-9][a-z0-9._-]*$/;

/** Whether a route key is a valid pattern: "/" or segments of lowercase words and ":params". */
export function validPattern(p: string): boolean {
  if (p === ROOT) return true;
  if (!p.startsWith("/") || p.endsWith("/")) return false;
  const segs = p.slice(1).split("/");
  const names = segs.filter((s) => s.startsWith(":"));
  return segs.length <= 6 && segs.every((s) => PARAM.test(s) || STATIC.test(s)) && new Set(names).size === names.length;
}

const segments = (p: string) => (p === ROOT ? [] : p.replace(/^\/+|\/+$/g, "").split("/").filter(Boolean));

/** The params a pattern takes, in order ("/t/:thread/files" → ["thread"]). */
export const patternParams = (p: string) => segments(p).filter((s) => s.startsWith(":")).map((s) => s.slice(1));

/** Match a concrete path against a pattern: its params, or null. */
export function matchPattern(pattern: string, path: string): Params | null {
  const ps = segments(pattern), xs = segments(path);
  if (ps.length !== xs.length) return null;
  const out: Params = {};
  for (let i = 0; i < ps.length; i++) {
    if (ps[i].startsWith(":")) { if (!xs[i]) return null; out[ps[i].slice(1)] = decodeURIComponent(xs[i]); }
    else if (ps[i] !== xs[i]) return null;
  }
  return out;
}

/** Every route pattern of a workspace, "/" first. A workspace without routes has only "/". */
export function routePatterns(ws: Pick<WorkspaceDef, "routes">): string[] {
  return [ROOT, ...Object.keys(ws.routes ?? {}).filter((p) => p !== ROOT && validPattern(p))];
}

export const isRouted = (ws: Pick<WorkspaceDef, "routes">) => routePatterns(ws).length > 1;

/** The route a path opens: static segments beat params ("/t/new" before "/t/:thread"). */
export function matchRoute(ws: Pick<WorkspaceDef, "routes">, path: string): { pattern: string; params: Params } | null {
  let best: { pattern: string; params: Params; rank: number } | null = null;
  for (const p of routePatterns(ws)) {
    const params = matchPattern(p, path);
    if (!params) continue;
    const rank = segments(p).reduce((r, s, i) => r + (s.startsWith(":") ? 0 : 2 ** (8 - i)), 0);
    if (!best || rank > best.rank) best = { pattern: p, params, rank };
  }
  return best && { pattern: best.pattern, params: best.params };
}

/** Fill a pattern's params ("/t/:thread" + {thread: "97"} → "/t/97"); null when one is missing. */
export function fillPath(pattern: string, params: Params): string | null {
  const out: string[] = [];
  for (const s of segments(pattern)) {
    if (!s.startsWith(":")) { out.push(s); continue; }
    const v = params[s.slice(1)];
    if (!v) return null;
    out.push(encodeURIComponent(v));
  }
  return "/" + out.join("/");
}

/** The pattern one level up ("/t/:thread/files" → "/t/:thread"); null for "/". */
export function parentPattern(p: string): string | null {
  if (p === ROOT) return null;
  const s = segments(p);
  return s.length <= 1 ? ROOT : "/" + s.slice(0, -1).join("/");
}

/** The routes a route inherits from, root first, ending with itself (missing levels skipped). */
export function routeChain(ws: Pick<WorkspaceDef, "routes">, pattern: string): string[] {
  const have = new Set(routePatterns(ws));
  const out: string[] = [];
  for (let p: string | null = pattern; p; p = parentPattern(p)) if (have.has(p)) out.unshift(p);
  if (out[0] !== ROOT) out.unshift(ROOT);
  return out;
}

/** How each overlay kind adapts by device (Routes artboard): phone and terminal forms. */
export const ADAPT: Record<OverlayKind, { phone: string; terminal: string }> = {
  dialog: { phone: "centered card", terminal: "centered box" },
  sheet: { phone: "bottom sheet", terminal: "full-screen box" },
  popover: { phone: "sheet", terminal: "inline list" },
  drawer: { phone: "full-height sheet", terminal: "side column" },
  toast: { phone: "top banner", terminal: "status-line message" },
  menu: { phone: "action sheet", terminal: "menu box" },
};

/** The presentation an overlay kind gets on a device (Overlays.tsx draws each). */
export type Presentation = "dialog" | "card" | "sheet" | "bottomSheet" | "fullSheet" | "popover" | "drawer" | "toast" | "banner" | "menu" | "actionSheet";
export function presentationFor(kind: OverlayKind, device: Device): Presentation {
  const phone = device === "phone";
  switch (kind) {
    case "dialog": return phone ? "card" : "dialog";
    case "sheet": return phone ? "bottomSheet" : "sheet";
    case "popover": return phone ? "bottomSheet" : "popover";
    case "drawer": return phone ? "fullSheet" : "drawer";
    case "toast": return phone ? "banner" : "toast";
    case "menu": return phone ? "actionSheet" : "menu";
  }
}

/** A layout's panels in reading order, then any it doesn't name (phones show them as tabs). */
export function layoutPanelOrder(layout: LayoutNode, panels: Record<string, PanelDef>): string[] {
  return [...new Set([...layoutPanels(layout), ...Object.keys(panels)])].filter((p) => panels[p]);
}

/** What a route draws as its main layer: one scene spec, or a layout of panels. */
export type Surface =
  | { kind: "scene"; spec: Spec; from: string }
  | { kind: "panels"; layout: LayoutNode; panels: Record<string, PanelDef>; from: string };

export type Resolved = {
  path: string; pattern: string; params: Params; title: string;
  present: Present;
  /** The surface: for a presented route, the one under it (`under`) shows behind `content`. */
  surface: Surface;
  /** A presented route's own content, drawn as `present` over `under`. */
  content?: { spec: Spec; title: string };
  under?: Resolved;
  overlays: Record<string, OverlayDef>;
  theme?: ThemeSpec;
  backdrop?: Spec;
  chain: string[];
};

const routeOf = (ws: Pick<WorkspaceDef, "routes">, p: string): RouteDef | undefined => ws.routes?.[p];
const titleOf = (ws: WorkspaceDef, p: string) => routeOf(ws, p)?.title || (p === ROOT ? ws.name : segments(p).filter((s) => !s.startsWith(":")).pop() ?? ws.name);

/** The surface a page route shows: its own scene or layout, else the nearest ancestor's, else the base. */
function surfaceOf(ws: WorkspaceDef, chain: string[], device: Device): Surface {
  const base = forDevice(ws, device);
  // Panels a route layout may name: the workspace's (this device's design) and its ancestors' own.
  const pool: Record<string, PanelDef> = { ...base.panels };
  for (const p of chain) Object.assign(pool, routeOf(ws, p)?.panels ?? {});
  for (let i = chain.length - 1; i >= 0; i--) {
    const r = routeOf(ws, chain[i]);
    if (!r || (r.present && r.present !== "page")) continue; // a presented route's scene is its overlay, not a page
    if (r.scene) return { kind: "scene", spec: r.scene, from: chain[i] };
    if (r.layout) {
      const panels: Record<string, PanelDef> = {};
      for (const id of layoutPanels(r.layout)) if (pool[id]) panels[id] = pool[id];
      if (Object.keys(panels).length) return { kind: "panels", layout: r.layout, panels, from: chain[i] };
    }
  }
  return { kind: "panels", layout: base.layout, panels: base.panels, from: ROOT };
}

/**
 * Resolve a path in a workspace: the route it matches, its params, the surface it shows, the route
 * under it when it's presented over one, and what it inherits (overlays, theme, backdrop). An
 * unknown path resolves to "/".
 */
export function resolveRoute(ws: WorkspaceDef, path: string, device: Device, depth = 0): Resolved {
  const m = matchRoute(ws, path) ?? { pattern: ROOT, params: {} };
  const chain = routeChain(ws, m.pattern);
  const own = routeOf(ws, m.pattern);
  const overlays: Record<string, OverlayDef> = { ...(ws.overlays ?? {}) };
  let theme: ThemeSpec | undefined, backdrop: Spec | undefined;
  for (const p of chain) {
    const r = routeOf(ws, p);
    if (!r) continue;
    Object.assign(overlays, r.overlays ?? {});
    if (r.theme) theme = mergeTheme(theme, r.theme);
    if (r.backdrop) backdrop = r.backdrop;
  }
  const present: Present = m.pattern !== ROOT && own?.present && own.present !== "page" && own.scene ? own.present : "page";
  const out: Resolved = {
    path: fillPath(m.pattern, m.params) ?? ROOT, pattern: m.pattern, params: m.params, title: titleOf(ws, m.pattern),
    present, surface: surfaceOf(ws, chain, device), overlays, theme, backdrop, chain,
  };
  if (present !== "page" && own?.scene && depth < 4) {
    // Presented over `over` (or the nearest page route above it), with this route's params.
    let overPattern = own.over && routePatterns(ws).includes(own.over) && own.over !== m.pattern ? own.over : null;
    for (let p = parentPattern(m.pattern); !overPattern && p; p = parentPattern(p)) {
      const r = routeOf(ws, p);
      if (p === ROOT || (r && (!r.present || r.present === "page"))) overPattern = p;
    }
    const underPath = fillPath(overPattern ?? ROOT, m.params) ?? ROOT;
    out.under = resolveRoute(ws, underPath, device, depth + 1);
    out.surface = out.under.surface;
    out.content = { spec: own.scene, title: titleOf(ws, m.pattern) };
    out.overlays = { ...out.under.overlays, ...overlays };
    out.backdrop = backdrop ?? out.under.backdrop;
  }
  return out;
}

/** The path one level up from a resolved route: what Back (and closing a presented route) goes to. */
export function backPath(ws: WorkspaceDef, r: Resolved): string | null {
  if (r.under) return r.under.path;
  for (let p = parentPattern(r.pattern); p; p = parentPattern(p)) {
    if (p === ROOT || routeOf(ws, p)) return fillPath(p, r.params) ?? ROOT;
  }
  return null;
}

/**
 * Resolve a link: "/t/:thread/files" fills its params from the current route's params (and the
 * extra ones given); ".." goes back; a relative "files" is under the current path.
 */
export function resolveLink(ws: WorkspaceDef, current: Resolved, to: string, extra: Params = {}): string | null {
  if (to === "..") return backPath(ws, current);
  const abs = to.startsWith("/") ? to : (current.path === ROOT ? "" : current.path) + "/" + to;
  return fillPath(abs, { ...current.params, ...extra });
}

/**
 * Where selecting something (a thread, a project) takes a routed workspace: the current route
 * with that param changed, or the first route that takes just that param. Null when the
 * workspace has no route for it (the selection then only sets shared state, as in v1).
 */
export function pathForSelection(ws: Pick<WorkspaceDef, "routes">, current: { pattern: string; params: Params }, key: string, value: string): string | null {
  if (patternParams(current.pattern).includes(key)) {
    if (current.params[key] === value) return null;
    return fillPath(current.pattern, { ...current.params, [key]: value });
  }
  const pages = routePatterns(ws).filter((p) => { const r = ws.routes?.[p]; return !r?.present || r.present === "page"; });
  const target = pages.filter((p) => { const ps = patternParams(p); return ps.length === 1 && ps[0] === key; }).sort((a, b) => segments(a).length - segments(b).length)[0];
  return target ? fillPath(target, { [key]: value }) : null;
}

/** Route params that mirror shared state: the route's :thread is the selected thread, and so on. */
export const PARAM_STATE: Record<string, string> = { thread: "/selection/thread", project: "/selection/project" };

// ---------- Repair (compose.ts parseSetup) ----------

type Repairers = {
  spec: (s: Spec, where: string) => Spec | null;
  layout: (n: LayoutNode, have: Set<string>) => LayoutNode | null;
};

function repairOverlays(src: Record<string, OverlayDef> | undefined, where: string, fix: Repairers, problems: string[]): Record<string, OverlayDef> | undefined {
  if (!src) return undefined;
  const out: Record<string, OverlayDef> = {};
  for (const [id, o] of Object.entries(src)) {
    const s = fix.spec(o.spec, `${where} › ${o.title}`);
    if (s) out[id] = { ...o, spec: s };
    else problems.push(`${where}: overlay "${id}" had nothing valid left; removed it`);
  }
  return Object.keys(out).length ? out : undefined;
}

/**
 * Repair a workspace's routes and overlays the way panels are repaired: bad patterns dropped,
 * specs cleaned (unknown blocks and bad props removed), layouts kept to panels that exist, a
 * presented route without a scene opened as a page. Returns the fields to keep.
 */
export function repairRoutes(w: Pick<WorkspaceDef, "name" | "routes" | "overlays" | "panels">, fix: Repairers, problems: string[]): Pick<WorkspaceDef, "routes" | "overlays"> {
  const out: Pick<WorkspaceDef, "routes" | "overlays"> = {};
  const overlays = repairOverlays(w.overlays, w.name, fix, problems);
  if (overlays) out.overlays = overlays;
  if (!w.routes) return out;
  const patterns = Object.keys(w.routes).filter((p) => {
    if (validPattern(p)) return true;
    problems.push(`${w.name}: "${p}" isn't a route path (like "/", "/new" or "/t/:thread"); removed it`);
    return false;
  });
  const routes: Record<string, RouteDef> = {};
  for (const p of patterns) {
    const r = w.routes[p], where = `${w.name} › ${p}`;
    const nr: RouteDef = { ...(r.title ? { title: r.title } : {}), ...(r.theme ? { theme: r.theme } : {}) };
    const panels: Record<string, PanelDef> = {};
    for (const [id, pd] of Object.entries(r.panels ?? {})) {
      const s = fix.spec(pd.spec, `${where} › ${pd.title}`);
      if (s) panels[id] = { ...pd, spec: s };
    }
    if (Object.keys(panels).length) nr.panels = panels;
    const scene = r.scene ? fix.spec(r.scene, `${where} › scene`) : null;
    if (scene) nr.scene = scene;
    const backdrop = r.backdrop ? fix.spec(r.backdrop, `${where} › backdrop`) : null;
    if (backdrop) nr.backdrop = backdrop;
    if (r.layout) {
      if (scene) problems.push(`${where}: a route shows a scene or a layout, not both; kept the scene`);
      else {
        // A route's layout may name the workspace's panels, its own, and its ancestors'.
        const have = new Set([...Object.keys(w.panels), ...Object.keys(panels)]);
        for (let q = parentPattern(p); q; q = parentPattern(q)) for (const id of Object.keys(w.routes[q]?.panels ?? {})) have.add(id);
        const l = fix.layout(r.layout, have);
        if (l) nr.layout = l; else problems.push(`${where}: its layout named no panels that exist; it shows its parent's`);
      }
    }
    if (r.present && r.present !== "page") {
      if (p === ROOT) problems.push(`${where}: "/" is always a page`);
      else if (!scene) problems.push(`${where}: a ${r.present} route needs a scene (what the ${r.present} shows); opened it as a page`);
      else nr.present = r.present;
    }
    if (r.over) {
      if (patterns.includes(r.over) || r.over === ROOT) { if (r.over !== p) nr.over = r.over; }
      else problems.push(`${where}: over names "${r.over}", which isn't a route; it opens over its parent`);
    }
    const ov = repairOverlays(r.overlays, where, fix, problems);
    if (ov) nr.overlays = ov;
    routes[p] = nr;
  }
  if (Object.keys(routes).length) out.routes = routes;
  return out;
}

/** What the composer is told about routes and overlays (compose.ts systemPrompt). */
export const ROUTES_GUIDE = `ROUTES AND OVERLAYS (the workspace as a tree of routes; use them for app-like workspaces with sub-pages, like Messages or a project browser; plain workspaces don't need them):
A workspace may add "routes": { "<path>": Route } and "overlays": { "<id>": Overlay }. Its "layout" and "panels" are still required: they are the "/" route.
- A path is "/" or segments of lowercase words and :params, e.g. "/t/:thread", "/t/:thread/files", "/new", "/p/:project". :thread is the selected thread (/selection/thread) and :project the project; both are in state at /route/params/<name>. Picking a thread (a ThreadList, a Graph node or selectThread) goes to the first route that takes just :thread; only a new pick moves the route, and leaving a :thread route for one without it (Back, "..") clears the selection.
- Route = { "title"?: string, "scene"?: Spec, "layout"?: LayoutNode, "panels"?: { "<panelId>": Panel }, "present"?: "page" | "dialog" | "sheet" | "drawer" | "popover", "over"?: "<path>", "backdrop"?: Spec, "theme"?: ThemeSpec, "overlays"?: { "<id>": Overlay } }.
  "scene" is the route's whole surface as ONE spec (a SplitView is a good scene); or give a "layout" of tiled panels (the workspace's, this route's own, or a parent route's). Not both.
  A route inherits what it doesn't name from its parent ("/t/:thread" for "/t/:thread/files"): surface, backdrop, theme and overlays.
  "present" other than "page" opens the route's scene over "over" (default: its parent) as a dialog, sheet, drawer or popover, and it still has an address to link to. Such a route needs a scene. "/" is always a page.
- Overlay = { "kind": "dialog" | "sheet" | "popover" | "drawer" | "toast" | "menu", "title": string, "spec": Spec, "anchor"?: "center" | "top" | "bottom" | "start" | "end", "size"?: "fit" | "wide" | "full" }. Overlays belong to the workspace (every route) or to one route (it and its children). dialog = a short task or question; sheet = a bigger task; popover = small choices next to what was pressed; drawer = filters or an inspector from an edge (anchor start or end); toast = brief news; menu = a few actions (Buttons, variant ghost).
- Actions: {"action": "navigate", "params": {"to": "/t/:thread/files"}} goes to a route (its :params fill from the current route; ".." goes back or closes a presented route); {"action": "openOverlay", "params": {"id": "filters"}} opens an overlay; {"action": "closeOverlay"} closes the top one. SplitPane header actions and Buttons are the usual triggers.
- Every device adapts: phones stack routes with a back button and show overlays as sheets (dialogs as centered cards, toasts as top banners, menus as action sheets); the terminal draws dialogs as centered boxes, sheets full-screen, drawers as a side column, popovers as an inline list and toasts in the status line.`;

// ---------- Addresses: #/<workspace>/<route path> ----------

export const slug = (name: string) => name.trim().toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");

/** The hash that addresses a route of a workspace ("Messages", "/t/97/files" → "#/messages/t/97/files"). */
export function formatHash(wsName: string, path: string): string {
  return "#/" + slug(wsName) + (path === ROOT ? "" : path);
}

/** Read a route address from a hash; null for other hashes (#nolive, #dev-setup). */
export function parseHash(hash: string): { workspace: string; path: string } | null {
  const m = /^#\/([a-z0-9-]+)(\/[^?#]*)?$/.exec(hash);
  if (!m) return null;
  const path = (m[2] ?? "").replace(/\/+$/, "") || ROOT;
  return { workspace: m[1], path };
}

/** The workspace an address names: by slug, then by name in any case. */
export function findWorkspaceBySlug<W extends { name: string }>(workspaces: W[], s: string): W | undefined {
  return workspaces.find((w) => slug(w.name) === s) ?? workspaces.find((w) => w.name.toLowerCase() === s.toLowerCase());
}

// ---------- Decisions: this workspace's own, or the lead's system layer ----------

/** The specs a surface draws (a scene, or each panel's). */
function surfaceSpecs(s: Surface): Spec[] {
  return s.kind === "scene" ? [s.spec] : Object.values(s.panels).map((p) => p.spec);
}

/**
 * Whether a route's surface already draws a thread's waiting decision in place: a Chat on that
 * thread (threadId omitted follows the selection), a Conversation on it that doesn't hide it
 * (decision "none"), a Decision on it (thread omitted or
 * "selected" follows the selection) or an AgentSession on "thread/<id>". `followed` is the
 * thread the selection (or the route's :thread) points at.
 */
export function surfaceShowsDecision(s: Surface, threadId: string, followed: string | null | undefined): boolean {
  const follows = followed === threadId;
  for (const spec of surfaceSpecs(s)) {
    for (const el of Object.values(spec.elements ?? {})) {
      const p = (el.props ?? {}) as Record<string, unknown>;
      if (el.type === "Chat" && (p.threadId ? p.threadId === threadId : follows)) return true;
      // Conversation draws the decision in its stream (or pinned) unless told "none".
      if (el.type === "Conversation" && p.decision !== "none" && (!p.thread || p.thread === "selected" ? follows : p.thread === threadId)) return true;
      if (el.type === "Decision" && !p.question && (!p.thread || p.thread === "selected" ? follows : p.thread === threadId)) return true;
      if (el.type === "AgentSession" && p.agent === `thread/${threadId}`) return true;
    }
  }
  return false;
}

/**
 * Who shows an agent's decision, exactly one of three (never two at once):
 * - "inline": the route's surface already draws it (a Chat or Decision on that thread), so
 *   nothing more opens: a dialog over the same conversation would show it twice;
 * - "workspace": the workspace's own dialog, when it comes from a thread this route is about
 *   (its :thread, the selected thread, or one the route shows) but nothing on screen draws it;
 * - "system": otherwise the lead's system layer (the hot corner), which is global.
 */
export function decisionOwner(r: Pick<Resolved, "params"> & Partial<Pick<Resolved, "surface">>, threadId: string, opts: { selected?: string | null; shown?: Iterable<string> } = {}): "inline" | "workspace" | "system" {
  const followed = r.params.thread ?? opts.selected ?? null;
  const ours = r.params.thread === threadId || (!!opts.selected && opts.selected === threadId) || [...(opts.shown ?? [])].includes(threadId);
  if (!ours) return "system";
  if (r.surface && surfaceShowsDecision(r.surface, threadId, followed)) return "inline";
  return "workspace";
}

