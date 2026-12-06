// The app's own state: the theme, the workspaces and their saved layouts, which agent composes
// the interface, and which workspace is open. The workspace itself (theme, workspaces, layouts)
// lives on the server with its whole history (/api/next/workspace), so every device sees the
// same one, the lead agent can change it (rux workspace), and every change can be undone, redone
// or restored from the timeline. This browser keeps a copy for an instant start.

import { useSyncExternalStore } from "react";
import type { SerializedDockview } from "dockview-react";
import { createStateStore } from "@json-render/react";
import type { ThemeSpec } from "../ds/theme";
import { THEME_PRESETS } from "../ds/theme";
import { dropFromLayout, type Device, type Scope, type Setup, type WorkspaceDef } from "../shell/setup";
import { withTransition } from "../ds/motion";
import { upgradeWorkspaces } from "../data/presets";

/** Run a state change as a view transition, then record it. The browser runs the change later (in
 *  the transition's callback), so recording must follow it there or the commit sends the old state. */
function changeThenCommit(update: () => void, kind: "setup" | "theme", record: () => void, instant = false) {
  if (instant) { update(); record(); return; }
  withTransition(() => { update(); record(); }, kind);
}
import type { SplitSaved } from "../ds/splitModel";

export type Author = "you" | "composer" | "starter" | "lead";
export type VersionEntry = { v: number; parent: number; at: string; by: Author; who?: string; label: string; stats: { workspaces: number; panels: number; theme?: string; names?: string[] } };
export type SyncState = { rev: number; cursor: number; canUndo: boolean; canRedo: boolean; entry?: VersionEntry; online: boolean };

export type AppState = {
  version: 1;
  onboarded: boolean;
  agent: string | null;
  theme: ThemeSpec;
  workspaces: WorkspaceDef[];
  active: string | null;
  layouts: Record<string, SerializedDockview | undefined>; // dockview's own save, per workspace
  splits: Record<string, Record<string, SplitSaved> | undefined>; // SplitView sizes, collapsed panes and tabs, per workspace then "panelId/splitId"
  summary?: string;
  revealAt?: number; // when the interface last changed wholesale: panels play their entrance
  docRev: number; // bumps when the workspace is replaced (undo, the lead, another device): layouts remount
  sync: SyncState;
  notice?: { at: number; text: string; by: Author; v: number }; // "Your lead changed the workspace"
};

const KEY = "rux-next:v1";

const initial: AppState = {
  version: 1, onboarded: false, agent: null, theme: THEME_PRESETS.midnight,
  workspaces: [], active: null, layouts: {}, splits: {}, docRev: 0,
  sync: { rev: 0, cursor: 0, canUndo: false, canRedo: false, online: false },
};

function load(): AppState {
  try {
    const raw = localStorage.getItem(KEY);
    if (raw) {
      const { history: _old, notice: _n, ...rest } = JSON.parse(raw);
      return { ...initial, ...rest, workspaces: upgradeWorkspaces(rest.workspaces ?? []), sync: { ...initial.sync, ...(rest.sync ?? {}), online: false } };
    }
  } catch { /* private mode or bad data: start fresh */ }
  return initial;
}

let state = load();
const subs = new Set<() => void>();
let saveTimer: number | undefined;

function save() {
  clearTimeout(saveTimer);
  saveTimer = window.setTimeout(() => {
    try { localStorage.setItem(KEY, JSON.stringify(state)); } catch { /* quota or private mode */ }
  }, 150);
}

export function setApp(update: Partial<AppState> | ((s: AppState) => Partial<AppState>)) {
  const patch = typeof update === "function" ? update(state) : update;
  // Legacy blocks (Fleet, Pulse, AgentMap…) arrive from old documents: they become their presets.
  if (patch.workspaces) patch.workspaces = upgradeWorkspaces(patch.workspaces);
  state = { ...state, ...patch };
  subs.forEach((f) => f());
  save();
}

export const getApp = () => state;
/** Call f on every change to the app state; returns the unsubscribe. */
export function subscribeApp(f: () => void): () => void { subs.add(f); return () => { subs.delete(f); }; }

/**
 * Open the workspace with this name (case-insensitive), now or as soon as it exists: a link's
 * &workspace= is read before the server's document has loaded, so it waits for that, keeping the
 * choice through the first sync (which replaces the workspaces), then lets go. Stops after 30 s.
 */
export function openWorkspaceNamed(name: string): () => void {
  const want = name.toLowerCase();
  const pick = () => {
    const w = state.workspaces.find((x) => x.name.toLowerCase() === want);
    if (w && state.active !== w.id) setApp({ active: w.id });
    return !!w;
  };
  let stop = () => undefined as void;
  const done = () => { stop(); clearTimeout(timer); };
  const timer = window.setTimeout(done, 30_000);
  if (pick() && state.sync.online) { clearTimeout(timer); return () => undefined; }
  stop = subscribeApp(() => { if (pick() && state.sync.online) done(); });
  return done;
}
export function useApp<T>(select: (s: AppState) => T): T {
  return useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => select(state));
}

const newId = () => Math.random().toString(36).slice(2, 10);

// ---------- The server copy and its history ----------

type Doc = { summary?: string; theme?: ThemeSpec; workspaces: WorkspaceDef[]; layouts?: Record<string, SerializedDockview | undefined>; splits?: AppState["splits"] };
/** A workspace an agent is building (internal/rux/next_building.go; shell/building.ts). */
export type ServerBuild = { name: string; by: "lead" | "composer" | "you"; who?: string; since: string };
type ServerState = { rev: number; unchanged?: boolean; cursor: number; canUndo: boolean; canRedo: boolean; entry?: VersionEntry; doc?: Doc; building?: ServerBuild[] };

let onBuilds: ((b: ServerBuild[]) => void) | null = null;
/** Hear the server's list of builds on every poll (shell/building.ts registers; a callback, not an import, to keep the store free of the shell). */
export function onServerBuilds(f: (b: ServerBuild[]) => void) { onBuilds = f; }

const docOf = (s: AppState): Doc => ({ summary: s.summary, theme: s.theme, workspaces: s.workspaces, layouts: s.layouts, splits: s.splits });

let pendingCommit: { label: string; by: Author; who?: string; coalesce: boolean } | null = null;
let commitTimer: number | undefined;
let inflight = 0;

function syncFrom(r: ServerState) {
  onBuilds?.(r.building ?? []);
  setApp((s) => ({ sync: { rev: r.rev, cursor: r.cursor, canUndo: r.canUndo, canRedo: r.canRedo, entry: r.entry ?? s.sync.entry, online: true } }));
}

async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  const r = await fetch(path, { method, headers: body ? { "Content-Type": "application/json" } : undefined, body: body ? JSON.stringify(body) : undefined, credentials: "same-origin" });
  if (!r.ok) throw new Error((await r.text()).trim() || r.statusText);
  return r.json() as Promise<T>;
}

/** Record the current workspace as a version. Quick bursts (drags, sliders) coalesce into one. */
export function commit(label: string, opts: { by?: Author; who?: string; coalesce?: boolean; delay?: number } = {}) {
  if (!state.workspaces.length) return;
  pendingCommit = { label, by: opts.by ?? "you", who: opts.who, coalesce: opts.coalesce ?? false };
  clearTimeout(commitTimer);
  commitTimer = window.setTimeout(flushCommit, opts.delay ?? 0);
}

async function flushCommit() {
  const c = pendingCommit;
  pendingCommit = null;
  if (!c) return;
  inflight++;
  try {
    syncFrom(await api<ServerState>("POST", "/api/next/workspace", { doc: docOf(state), ...c }));
  } catch {
    setApp((s) => ({ sync: { ...s.sync, online: false } }));
  } finally {
    inflight--;
  }
}

/** Show a version from the server: a wholesale change, so panels remount and play in. */
function applyDoc(doc: Doc, opts: { instant?: boolean; kind?: "setup" | "theme" } = {}) {
  const run = opts.instant ? (f: () => void) => f() : (f: () => void) => withTransition(f, opts.kind);
  run(() => setApp((s) => {
    const workspaces = doc.workspaces.map((w) => ({ ...w, id: w.id || newId() }));
    const active = workspaces.some((w) => w.id === s.active) ? s.active : workspaces[0]?.id ?? null;
    // Split sizes are read live by each SplitView, so a change to them alone doesn't remount panels.
    const themeOnly = JSON.stringify(workspaces) === JSON.stringify(s.workspaces) && JSON.stringify(doc.layouts ?? {}) === JSON.stringify(s.layouts);
    return {
      theme: doc.theme ?? s.theme, workspaces, active, layouts: doc.layouts ?? {}, splits: doc.splits ?? {}, summary: doc.summary,
      onboarded: s.onboarded || workspaces.length > 0,
      ...(themeOnly ? {} : { docRev: s.docRev + 1, revealAt: Date.now() }),
    };
  }));
}

const BY_NAME: Record<Author, string> = { you: "You", composer: "The composer", starter: "A starter", lead: "Your lead" };

let polling = false;
/** Start following the server's copy: once on boot, then every few seconds. */
export function startWorkspaceSync() {
  if (polling) return () => undefined;
  polling = true;
  let stopped = false;
  let first = true;
  const tick = async () => {
    if (stopped) return;
    if (!pendingCommit && !inflight) {
      try {
        const r = await api<ServerState>("GET", `/api/next/workspace${first ? "" : `?rev=${state.sync.rev}`}`);
        if (pendingCommit || inflight) { /* a local change raced it: the next tick catches up */ }
        else if (first && r.cursor === 0) {
          syncFrom(r);
          if (state.workspaces.length) commit("Brought over from this browser"); // the first device seeds it
        } else if (!r.unchanged && r.doc && (first || r.rev !== state.sync.rev)) {
          const remote = !first && r.entry && r.cursor !== state.sync.cursor;
          const kind = r.entry && r.entry.label.toLowerCase().includes("theme") ? "theme" : "setup";
          applyDoc(r.doc, { instant: first, kind });
          syncFrom(r);
          if (remote && r.entry) setApp({ notice: { at: Date.now(), text: r.entry.label, by: r.entry.by, v: r.entry.v } });
        } else syncFrom(r);
        first = false;
      } catch {
        setApp((s) => ({ sync: { ...s.sync, online: false } }));
      }
    }
    if (!stopped) window.setTimeout(tick, document.hidden ? 10000 : 2500);
  };
  tick();
  return () => { stopped = true; polling = false; };
}

/**
 * Send any pending local change, then fetch the server's version now (after the composer
 * committed one) instead of waiting for the next poll.
 */
export async function syncNow() {
  clearTimeout(commitTimer);
  if (pendingCommit) await flushCommit();
  inflight++;
  try {
    const r = await api<ServerState>("GET", `/api/next/workspace?rev=${state.sync.rev}`);
    if (!r.unchanged && r.doc && r.rev !== state.sync.rev) applyDoc(r.doc, { kind: r.entry && r.entry.label.toLowerCase().includes("theme") ? "theme" : "setup" });
    syncFrom(r);
  } catch {
    setApp((s) => ({ sync: { ...s.sync, online: false } }));
  } finally {
    inflight--;
  }
}

/** Undo, redo, or jump to any version in the timeline. */
export async function moveTo(op: "undo" | "redo" | "restore", v = 0) {
  clearTimeout(commitTimer);
  if (pendingCommit) await flushCommit();
  inflight++;
  try {
    const r = await api<ServerState>("POST", "/api/next/workspace/move", { op, v });
    if (r.doc) applyDoc(r.doc);
    syncFrom(r);
    return true;
  } catch {
    return false;
  } finally {
    inflight--;
  }
}
export const undo = () => moveTo("undo");
export const redo = () => moveTo("redo");
export const authorName = (e: { by: Author; who?: string }) => (e.by === "lead" && e.who ? e.who : BY_NAME[e.by] ?? e.by);

// ---------- Changes ----------

/** Replace the interface with a setup (from the agent or a starter). */
export function applySetup(setup: Setup, label: string, opts: { instant?: boolean; by?: Author } = {}) {
  const workspaces = setup.workspaces.map((w) => ({ ...w, id: newId() }));
  changeThenCommit(() => setApp((s) => ({
    theme: setup.theme ?? s.theme,
    workspaces, active: workspaces[0]?.id ?? null,
    layouts: {}, splits: {}, summary: setup.summary, onboarded: true, revealAt: Date.now(), docRev: s.docRev + 1,
  })), "setup", () => commit(label, { by: opts.by ?? "composer" }), opts.instant);
}

/**
 * Apply what the composer returned, within its scope:
 * - "workspace" (the default): only the workspace on screen changes; a top-level theme becomes that
 *   workspace's own theme, so the top bar and the other workspaces keep their look. New workspaces
 *   (names that don't exist yet) are added.
 * - "all": the whole interface is replaced, as at setup.
 * - "bar": only the app theme changes; workspaces that followed it keep their current look.
 */
export function applyComposed(setup: Setup, scope: Scope, label: string) {
  const cur = state.workspaces.find((w) => w.id === state.active) ?? state.workspaces[0];
  if ((scope === "all" || !cur) && !setup.workspaces.length) { if (setup.theme) setAppTheme(setup.theme, true); return; } // a whole-app restyle
  if (scope === "all" || !cur) { applySetup(setup, label); return; }
  if (scope === "bar") {
    if (!setup.theme) return;
    const theme = setup.theme;
    changeThenCommit(() => setApp((s) => ({ theme, workspaces: s.workspaces.map((w) => (w.theme ? w : { ...w, theme: s.theme })) })), "theme", () => commit(label, { by: "composer" }));
    return;
  }
  const mine = setup.workspaces.find((w) => w.name === cur.name) ?? setup.workspaces.find((w) => !state.workspaces.some((x) => x.name === w.name)) ?? setup.workspaces[0];
  const added = setup.workspaces.filter((w) => w !== mine && !state.workspaces.some((x) => x.name === w.name)).map((w) => ({ ...w, id: newId() }));
  const next: WorkspaceDef | null = mine ? { ...mine, id: cur.id, theme: mine.theme ?? setup.theme ?? cur.theme } : setup.theme ? { ...cur, theme: setup.theme } : null;
  if (!next && !added.length) return;
  const reshaped = !!next && JSON.stringify([next.layout, next.panels, next.adapt, next.routes, next.overlays]) !== JSON.stringify([cur.layout, cur.panels, cur.adapt, cur.routes, cur.overlays]);
  changeThenCommit(() => setApp((s) => ({
    workspaces: [...s.workspaces.map((w) => (w.id === cur.id && next ? next : w)), ...added],
    // A reshaped workspace starts from its new layout tree on every device.
    layouts: reshaped ? Object.fromEntries(Object.entries(s.layouts).filter(([k]) => k !== cur.id && !k.startsWith(cur.id + "@"))) : s.layouts,
    summary: setup.summary ?? s.summary, revealAt: Date.now(), docRev: s.docRev + (reshaped || added.length ? 1 : 0),
  })), reshaped ? "setup" : "theme", () => commit(label, { by: "composer" }));
}

/** Restyle one workspace (or, with undefined, go back to the app theme). The top bar stays as it is. */
export function setWorkspaceTheme(workspaceId: string, theme: ThemeSpec | undefined, record = false) {
  const name = state.workspaces.find((w) => w.id === workspaceId)?.name ?? "workspace";
  const apply = () => setApp((s) => ({ workspaces: s.workspaces.map((w) => (w.id === workspaceId ? { ...w, theme } : w)) }));
  if (record) { changeThenCommit(apply, "theme", () => commit(theme ? `${name} theme: ${theme.name ?? "custom"}` : `${name} follows the app theme`)); return; }
  apply();
  commit(`Adjusted ${name}'s theme`, { coalesce: true, delay: 1200 });
}

/** Restyle the whole app: the top bar and every workspace, which drop their own themes. */
export function setAppTheme(theme: ThemeSpec, record = false) {
  const apply = () => setApp((s) => ({ theme, workspaces: s.workspaces.some((w) => w.theme) ? s.workspaces.map(({ theme: _t, ...w }) => w) : s.workspaces }));
  if (record) { changeThenCommit(apply, "theme", () => commit(`Theme: ${theme.name ?? "custom"}`)); return; }
  apply();
  commit("Adjusted the theme", { coalesce: true, delay: 1200 });
}

export function setTheme(theme: ThemeSpec, record = false) {
  if (record) { changeThenCommit(() => setApp({ theme }), "theme", () => commit(`Theme: ${theme.name ?? "custom"}`)); return; }
  setApp({ theme });
  commit("Adjusted the theme", { coalesce: true, delay: 1200 });
}

export function currentSetup(): Setup {
  return { summary: state.summary, theme: state.theme, workspaces: state.workspaces.map(({ id: _id, ...w }) => w) };
}

/** Add a panel. While a device's own layout is showing, it joins that design rather than the base one. */
export function addPanel(workspaceId: string, panelId: string, def: WorkspaceDef["panels"][string], device?: Device) {
  setApp((s) => ({
    workspaces: s.workspaces.map((w) => {
      if (w.id !== workspaceId) return w;
      const v = device ? w.adapt?.[device] : undefined;
      if (device && v?.layout) {
        return { ...w, adapt: { ...w.adapt, [device]: { ...v, panels: { ...(v.panels ?? {}), [panelId]: def }, layout: { split: "row" as const, children: [v.layout, panelId] } } } };
      }
      return { ...w, panels: { ...w.panels, [panelId]: def } };
    }),
  }));
  commit(`Added ${def.title}`, { delay: 600 }); // after dockview places it and saves the layout
}

/** Close a panel. In a device's own design it leaves only that design. */
export function removePanel(workspaceId: string, panelId: string, device?: Device) {
  const ws = state.workspaces.find((w) => w.id === workspaceId);
  const v = device ? ws?.adapt?.[device] : undefined;
  const title = v?.panels?.[panelId]?.title ?? ws?.panels[panelId]?.title;
  if (!ws || !title) return;
  setApp((s) => ({
    workspaces: s.workspaces.map((w) => {
      if (w.id !== workspaceId) return w;
      if (device && v && (v.layout || v.panels?.[panelId])) {
        const { [panelId]: _g, ...vp } = v.panels ?? {};
        const layout = v.layout ? dropFromLayout(v.layout, panelId) ?? undefined : undefined;
        return { ...w, adapt: { ...w.adapt, [device]: { ...v, panels: vp, ...(v.layout ? { layout } : {}) } } };
      }
      const { [panelId]: _gone, ...panels } = w.panels;
      return { ...w, panels };
    }),
  }));
  commit(`Closed ${title}`, { delay: 600 });
}

export function addWorkspace(def: Omit<WorkspaceDef, "id">) {
  const w = { ...def, id: newId() };
  setApp((s) => ({ workspaces: [...s.workspaces, w], active: w.id }));
  commit(`New workspace: ${def.name}`);
  return w.id;
}

export function removeWorkspace(id: string) {
  const name = state.workspaces.find((w) => w.id === id)?.name ?? "workspace";
  setApp((s) => {
    const workspaces = s.workspaces.filter((w) => w.id !== id);
    const layouts = Object.fromEntries(Object.entries(s.layouts).filter(([k]) => k !== id && !k.startsWith(id + "@")));
    const { [id]: _s, ...splits } = s.splits ?? {};
    return { workspaces, layouts, splits, active: s.active === id ? workspaces[0]?.id ?? null : s.active };
  });
  commit(`Removed ${name}`);
}

export function saveLayout(workspaceId: string, layout: SerializedDockview) {
  const before = state.layouts[workspaceId];
  state = { ...state, layouts: { ...state.layouts, [workspaceId]: layout } };
  save(); // no re-render: dockview already shows it
  if (before && JSON.stringify(before) !== JSON.stringify(layout) && !pendingCommit) commit("Rearranged panels", { coalesce: true, delay: 1500 });
  else if (pendingCommit) commit(pendingCommit.label, { ...pendingCommit, delay: 600 }); // carry the new layout along
}

/**
 * Save one SplitView's state (sizes, collapsed panes, tabs) into the workspace, so it syncs to
 * other devices and joins the undo history like any other layout change. Drags and key presses
 * coalesce into one version; collapsing or switching a tab records its own.
 */
export function saveSplit(workspaceId: string, key: string, next: SplitSaved, label: string, opts: { coalesce?: boolean } = {}) {
  const ws = state.splits?.[workspaceId] ?? {};
  if (JSON.stringify(ws[key] ?? {}) === JSON.stringify(next)) return;
  const nextWs = { ...ws };
  if (Object.keys(next).length) nextWs[key] = next; else delete nextWs[key];
  setApp((s) => ({ splits: { ...(s.splits ?? {}), [workspaceId]: nextWs } }));
  commit(label, opts.coalesce ? { coalesce: true, delay: 1200 } : { delay: 300 });
}

/** Shared json-render state for every panel, so blocks in different panels can talk:
 *  /selection/thread is the thread the person picked; Chat and ThreadInfo follow it. */
export const uiState = createStateStore({ selection: { thread: null as string | null }, ui: {} });

export const newPanelId = (base: string) => `${base.toLowerCase().replace(/[^a-z0-9]+/g, "-")}-${newId().slice(0, 4)}`;
