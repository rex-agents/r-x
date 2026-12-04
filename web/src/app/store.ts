// The app's own state: the theme, the workspaces and their saved layouts, which agent composes
// the interface, and an undo history. It lives in this browser's localStorage (per viewer);
// everything is plain data, so the agent can read it back and rewrite it.

import { useSyncExternalStore } from "react";
import type { SerializedDockview } from "dockview-react";
import { createStateStore } from "@json-render/react";
import type { ThemeSpec } from "../ds/theme";
import { THEME_PRESETS } from "../ds/theme";
import type { Setup, WorkspaceDef } from "../shell/setup";
import { withTransition } from "../ds/motion";

export type AppState = {
  version: 1;
  onboarded: boolean;
  agent: string | null;
  theme: ThemeSpec;
  workspaces: WorkspaceDef[];
  active: string | null;
  layouts: Record<string, SerializedDockview | undefined>; // dockview's own save, per workspace
  summary?: string;
  revealAt?: number; // when the interface last changed wholesale: panels play their entrance
  history: { at: number; label: string; theme: ThemeSpec; workspaces: WorkspaceDef[] }[];
};

const KEY = "rux-next:v1";

const initial: AppState = {
  version: 1, onboarded: false, agent: null, theme: THEME_PRESETS.midnight,
  workspaces: [], active: null, layouts: {}, history: [],
};

function load(): AppState {
  try {
    const raw = localStorage.getItem(KEY);
    if (raw) return { ...initial, ...JSON.parse(raw) };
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
  state = { ...state, ...patch };
  subs.forEach((f) => f());
  save();
}

export const getApp = () => state;
export function useApp<T>(select: (s: AppState) => T): T {
  return useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => select(state));
}

const newId = () => Math.random().toString(36).slice(2, 10);

/** Snapshot the current theme and workspaces so the next change can be undone. */
function checkpoint(label: string) {
  if (!state.workspaces.length) return;
  const h = [{ at: Date.now(), label, theme: state.theme, workspaces: state.workspaces }, ...state.history].slice(0, 15);
  setApp({ history: h });
}

/** Replace the interface with a setup (from the agent or a starter). */
export function applySetup(setup: Setup, label: string, opts: { instant?: boolean } = {}) {
  checkpoint(label);
  const workspaces = setup.workspaces.map((w) => ({ ...w, id: newId() }));
  (opts.instant ? (f: () => void) => f() : withTransition)(() => setApp({
    theme: setup.theme ?? state.theme,
    workspaces, active: workspaces[0]?.id ?? null,
    layouts: {}, summary: setup.summary, onboarded: true, revealAt: Date.now(),
  }));
}

export function undo() {
  const [last, ...rest] = state.history;
  if (!last) return false;
  withTransition(() => setApp({ theme: last.theme, workspaces: last.workspaces, active: last.workspaces[0]?.id ?? null, layouts: {}, history: rest, revealAt: Date.now() }));
  return true;
}

export function setTheme(theme: ThemeSpec, record = false) {
  if (record) { checkpoint("theme"); withTransition(() => setApp({ theme }), "theme"); return; }
  setApp({ theme });
}

export function currentSetup(): Setup {
  return { summary: state.summary, theme: state.theme, workspaces: state.workspaces.map(({ id: _id, ...w }) => w) };
}

export function addPanel(workspaceId: string, panelId: string, def: WorkspaceDef["panels"][string]) {
  setApp((s) => ({
    workspaces: s.workspaces.map((w) => (w.id === workspaceId ? { ...w, panels: { ...w.panels, [panelId]: def } } : w)),
  }));
}

export function removePanel(workspaceId: string, panelId: string) {
  setApp((s) => ({
    workspaces: s.workspaces.map((w) => {
      if (w.id !== workspaceId) return w;
      const { [panelId]: _gone, ...panels } = w.panels;
      return { ...w, panels };
    }),
  }));
}

export function addWorkspace(def: Omit<WorkspaceDef, "id">) {
  const w = { ...def, id: newId() };
  setApp((s) => ({ workspaces: [...s.workspaces, w], active: w.id }));
  return w.id;
}

export function removeWorkspace(id: string) {
  setApp((s) => {
    const workspaces = s.workspaces.filter((w) => w.id !== id);
    const { [id]: _l, ...layouts } = s.layouts;
    return { workspaces, layouts, active: s.active === id ? workspaces[0]?.id ?? null : s.active };
  });
}

export function saveLayout(workspaceId: string, layout: SerializedDockview) {
  state = { ...state, layouts: { ...state.layouts, [workspaceId]: layout } };
  save(); // no re-render: dockview already shows it
}

/** Shared json-render state for every panel, so blocks in different panels can talk:
 *  /selection/thread is the thread the person picked; Chat and ThreadInfo follow it. */
export const uiState = createStateStore({ selection: { thread: null as string | null }, ui: {} });

export const newPanelId = (base: string) => `${base.toLowerCase().replace(/[^a-z0-9]+/g, "-")}-${newId().slice(0, 4)}`;
