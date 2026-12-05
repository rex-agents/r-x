// The router for the active workspace: which route each workspace is on, which of its overlays
// are open, and the address bar (#/<workspace>/<route path>, so a route, including a dialog or
// sheet that is a route, can be linked to and shared). Route params mirror shared state both
// ways: /t/97 selects thread 97, and picking a thread in a ThreadList goes to /t/<id>. Only a
// new pick moves the route; Back from /t/97 to a route without :thread clears the selection.
// The pure rules live in routes.ts; this module holds the state and talks to the browser.

import { useSyncExternalStore } from "react";
import { getApp, setApp, uiState } from "../app/store";
import { getDevice } from "../app/device";
import type { WorkspaceDef } from "./setup";
import { homeFromAddress, homeShown, onHomeChange, showHome } from "./homeState";
import {
  backPath, decisionOwner, findWorkspaceBySlug, formatHash, isRouted, matchRoute, PARAM_STATE, parseHash, pathForSelection, resolveLink, resolveRoute, ROOT, type Resolved,
} from "./routes";

export type OpenOverlay = { id: string; anchor?: { x: number; y: number; width: number; height: number } };
/** A decision a thread is waiting on (its id and the decision's), shown by this workspace or handed to the lead's system layer. */
export type DecisionRequest = { threadId: string; decisionId: string };
type RouterState = { paths: Record<string, string>; open: OpenOverlay[]; decision: DecisionRequest | null };

let state: RouterState = { paths: {}, open: [], decision: null };
const subs = new Set<() => void>();
const set = (patch: Partial<RouterState>) => { state = { ...state, ...patch }; subs.forEach((f) => f()); };

export const getRouter = () => state;
export function useRouter<T>(select: (s: RouterState) => T): T {
  return useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => select(state));
}

const activeWs = (): WorkspaceDef | undefined => { const a = getApp(); return a.workspaces.find((w) => w.id === a.active) ?? a.workspaces[0]; };
export const pathOf = (wsId: string) => state.paths[wsId] ?? ROOT;
const current = (ws: WorkspaceDef): Resolved => resolveRoute(ws, pathOf(ws.id), getDevice().device);

// ---------- Moving ----------

function writeHash(ws: WorkspaceDef, path: string, replace: boolean) {
  if (typeof location === "undefined" || homeShown()) return; // home is the root: no workspace in the address
  const h = formatHash(ws.name, path);
  if (location.hash === h) return;
  if (replace) history.replaceState(history.state, "", location.pathname + location.search + h);
  else history.pushState(history.state, "", location.pathname + location.search + h);
}

/** Go to a route of the active workspace ("/t/:thread/files", "..", "files"); overlays close. */
export function navigate(to: string, opts: { replace?: boolean; params?: Record<string, string> } = {}) {
  const ws = activeWs();
  if (!ws) return;
  const next = resolveLink(ws, current(ws), to, opts.params);
  if (!next) return;
  go(ws, next, opts.replace ?? false);
}

function go(ws: WorkspaceDef, path: string, replace: boolean) {
  const m = matchRoute(ws, path);
  const p = m ? path : ROOT;
  set({ paths: { ...state.paths, [ws.id]: p }, open: [] });
  writeHash(ws, p, replace);
  syncParams(ws);
}

/** Open one of the route's overlays, anchored to what was just pressed. */
export function openOverlay(id: string) {
  const ws = activeWs();
  if (!ws || !current(ws).overlays[id]) return;
  set({ open: [...state.open.filter((o) => o.id !== id), { id, anchor: pressedRect() }] });
}

/** Close an overlay (the top one without an id). Closing a presented route goes back. */
export function closeOverlay(id?: string) {
  if (state.decision && (!id || id === "decision")) { set({ decision: null }); return; }
  if (state.open.length) { set({ open: id ? state.open.filter((o) => o.id !== id) : state.open.slice(0, -1) }); return; }
  const ws = activeWs();
  if (!id && ws) { const r = current(ws); if (r.under) navigate(".."); }
}

/** Back one level: an open overlay, else the presented route, else the parent route. */
export function back() {
  const ws = activeWs();
  if (state.decision || state.open.length) { closeOverlay(); return; }
  if (!ws) return;
  const to = backPath(ws, current(ws));
  if (to) go(ws, to, false);
}

// ---------- Params ↔ shared state ----------

// The selection values the router last saw, so only a new pick moves the route, never one that
// is merely still set (the bounce: Back to "/" with a thread selected went straight back to it).
const seen: Record<string, unknown> = {};
// Each workspace's params at its last sync, to tell when a route leaves a param behind.
const lastParams: Record<string, Record<string, string>> = {};

/**
 * The route's params go to shared state (/route, and :thread to /selection/thread). Leaving a
 * route for one without its param (Back from /t/97 to /) clears that selection, so the list
 * shows nothing picked and picking the same thread again opens it again.
 */
function syncParams(ws: WorkspaceDef) {
  const r = current(ws);
  const before = lastParams[ws.id] ?? {};
  lastParams[ws.id] = r.params;
  for (const [k, at] of Object.entries(PARAM_STATE)) {
    const v = r.params[k];
    if (v !== undefined) { seen[k] = v; if (uiState.get(at) !== v) uiState.set(at, v); }
    else if (before[k] !== undefined && uiState.get(at) === before[k]) { seen[k] = null; uiState.set(at, null); }
  }
  uiState.set("/route", { path: r.path, pattern: r.pattern, params: r.params });
}

/** A new selection made by a block (a ThreadList, a Graph, selectThread) moves the route to it. */
function onSelection() {
  const picked: [string, string][] = [];
  for (const [key, at] of Object.entries(PARAM_STATE)) {
    const v = uiState.get(at);
    if (v === seen[key]) continue;
    seen[key] = v;
    if (typeof v === "string" && v) picked.push([key, v]);
  }
  const ws = activeWs();
  if (!picked.length || !ws || !isRouted(ws)) return;
  const r = current(ws);
  for (const [key, v] of picked) {
    if (r.params[key] === v) continue;
    const to = pathForSelection(ws, r, key, v);
    if (to) { go(ws, to, false); return; }
  }
}

// ---------- The address bar ----------

let lastActive: string | null = null;

let hashPending = true; // the address the page opened with, until its workspace has loaded
function fromHash() {
  const h = parseHash(location.hash);
  if (!h) { hashPending = false; return; }
  const a = getApp();
  const ws = findWorkspaceBySlug(a.workspaces, h.workspace);
  if (!ws) return;
  hashPending = false;
  lastActive = ws.id;
  if (a.active !== ws.id) setApp({ active: ws.id });
  if (pathOf(ws.id) !== h.path || state.open.length) {
    set({ paths: { ...state.paths, [ws.id]: matchRoute(ws, h.path) ? h.path : ROOT }, open: [] });
  }
  syncParams(ws);
}

/** The workspaces or the active one changed (a tab, the lead, the server): show its route in the address bar. */
export function onActiveWorkspace() {
  if (hashPending) fromHash();
  const ws = activeWs();
  if (!ws || ws.id === lastActive) return;
  lastActive = ws.id;
  if (state.open.length || state.decision) set({ open: [], decision: null });
  writeHash(ws, pathOf(ws.id), true);
  if (isRouted(ws)) syncParams(ws);
}

/** Home showed or hid: the root address for home, #/<workspace>[/route] for a workspace (a new history entry, so Back returns). */
function syncAddress() {
  if (typeof location === "undefined") return;
  if (homeShown()) {
    if (parseHash(location.hash)) history.pushState(history.state, "", location.pathname + location.search);
    return;
  }
  const ws = activeWs();
  if (ws) writeHash(ws, pathOf(ws.id), false);
}

/** The address changed (Back, Forward, a typed hash): its workspace first, then home or not. */
function onAddress() {
  fromHash();
  showHome(homeFromAddress(location.search, location.hash));
}

// ---------- Anchors: popovers and menus open next to what was pressed ----------

let pressed: { rect: OpenOverlay["anchor"]; at: number } | null = null;
function rectOf(el: Element | null): OpenOverlay["anchor"] {
  if (!el) return undefined;
  const r = el.getBoundingClientRect();
  return { x: r.left, y: r.top, width: r.width, height: r.height };
}
function pressedRect(): OpenOverlay["anchor"] {
  if (pressed && Date.now() - pressed.at < 1500) return pressed.rect;
  return typeof document !== "undefined" ? rectOf(document.activeElement) : undefined;
}

// ---------- Decisions: the seam to the lead's system layer ----------

/** What the lead's system layer (the hot corner, LeadCorner.tsx) does with decisions that aren't this workspace's. */
export type SystemLayer = { presentDecision: (d: DecisionRequest) => void };
let systemLayer: SystemLayer | null = null;
/** The system layer registers itself here (RouteView.tsx registers openLead). */
export function setSystemLayer(l: SystemLayer | null) { systemLayer = l; }

/**
 * Show an agent's decision where it belongs, in one place only: nowhere new when the route
 * already draws it inline (its conversation), as this workspace's own dialog when the thread is
 * the one this route is about, otherwise through the lead's system layer. Returns where it went.
 */
export function presentDecision(d: DecisionRequest, shown?: Iterable<string>): "inline" | "workspace" | "system" {
  const ws = activeWs();
  const owner = ws ? decisionOwner(current(ws), d.threadId, { selected: uiState.get("/selection/thread") as string | null, shown }) : "system";
  if (owner === "workspace") set({ decision: d });
  else if (owner === "system") systemLayer?.presentDecision(d);
  return owner;
}

// ---------- Start ----------

let started = false;
/** Follow the address bar and the shared selection. Called once by the app. */
export function startRouter() {
  if (started) return () => undefined;
  started = true;
  const onDown = (e: PointerEvent) => {
    const el = (e.target as Element | null)?.closest?.("button, a, [role=button], [role=menuitem], [role=row], [role=option]") ?? null;
    pressed = { rect: rectOf(el) ?? { x: e.clientX, y: e.clientY, width: 1, height: 1 }, at: Date.now() };
  };
  document.addEventListener("pointerdown", onDown, true);
  window.addEventListener("hashchange", onAddress);
  window.addEventListener("popstate", onAddress);
  const offSel = uiState.subscribe(onSelection);
  const offHome = onHomeChange(syncAddress);
  fromHash();
  onActiveWorkspace();
  return () => {
    started = false;
    document.removeEventListener("pointerdown", onDown, true);
    window.removeEventListener("hashchange", onAddress);
    window.removeEventListener("popstate", onAddress);
    offSel();
    offHome();
  };
}
