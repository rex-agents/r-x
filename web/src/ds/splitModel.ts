// The SplitView's sizing rules, kept free of React so they're easy to test (scripts/test.mjs).
// A side pane (sidebar or inspector) has a width within [min, max]; dragging it well past its
// minimum collapses it, as in macOS; the content pane always keeps contentMin.

export type SideRole = "sidebar" | "inspector";
export type PaneRole = SideRole | "content";

/** What's saved per SplitView in the workspace (AppState.splits): only what the person changed. */
export type SplitSaved = {
  sidebar?: { width?: number; collapsed?: boolean };
  inspector?: { width?: number; collapsed?: boolean };
  tabs?: Partial<Record<PaneRole, string>>;
};

export type SideSpec = { width: number; min: number; max: number; collapsible: boolean };

export const DEFAULTS: Record<SideRole, SideSpec> = {
  sidebar: { width: 240, min: 180, max: 420, collapsible: true },
  inspector: { width: 280, min: 220, max: 480, collapsible: true },
};

/** Past this far below the minimum, a drag collapses the pane. */
export const COLLAPSE_PULL = 72;
/** One arrow-key step on a resize handle, and the Shift step. */
export const KEY_STEP = 8, KEY_STEP_BIG = 40;

export function sideSpec(role: SideRole, p: { width?: number; minWidth?: number; maxWidth?: number; collapsible?: boolean }): SideSpec {
  const d = DEFAULTS[role];
  const min = Math.max(120, p.minWidth ?? d.min);
  const max = Math.max(min, p.maxWidth ?? d.max);
  return { min, max, width: clamp(p.width ?? d.width, min, max), collapsible: p.collapsible ?? d.collapsible };
}

export const clamp = (x: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, x));

/**
 * The most a side pane may take so the content keeps contentMin, given the container and the
 * other side pane's current width (0 when collapsed or absent). Never below the pane's minimum.
 */
export function roomFor(spec: SideSpec, container: number, other: number, contentMin: number): number {
  if (!container) return spec.max;
  return Math.max(spec.min, Math.min(spec.max, container - other - contentMin));
}

/** The width a side pane shows: its saved width (or default), clamped to its limits and the room. */
export function effectiveWidth(spec: SideSpec, saved: number | undefined, room: number): number {
  return clamp(saved ?? spec.width, spec.min, Math.min(spec.max, room));
}

/**
 * A drag from startWidth by dx pixels (positive = rightwards). The sidebar grows rightwards, the
 * inspector leftwards. Pulling well past the minimum collapses a collapsible pane; dragging a
 * collapsed one back out reopens it.
 */
export function dragTo(role: SideRole, spec: SideSpec, startWidth: number, dx: number, room: number): { width: number; collapsed: boolean } {
  const raw = startWidth + (role === "sidebar" ? dx : -dx);
  if (spec.collapsible && raw < spec.min - COLLAPSE_PULL) return { width: startWidth || spec.width, collapsed: true };
  return { width: clamp(raw, spec.min, Math.min(spec.max, room)), collapsed: false };
}

/**
 * A key press on a resize handle (WAI-ARIA window splitter): arrows move the divider, Home/End
 * jump to the limits, Enter collapses or restores. Returns null for keys it doesn't handle.
 * Arrows move the divider itself, so ArrowRight widens the sidebar and narrows the inspector.
 */
export function keyTo(role: SideRole, spec: SideSpec, width: number, collapsed: boolean, key: string, shift: boolean, room: number): { width: number; collapsed: boolean } | null {
  const hi = Math.min(spec.max, room);
  const step = shift ? KEY_STEP_BIG : KEY_STEP;
  const grow = role === "sidebar" ? "ArrowRight" : "ArrowLeft";
  const shrink = role === "sidebar" ? "ArrowLeft" : "ArrowRight";
  switch (key) {
    case grow: return { width: clamp((collapsed ? spec.min : width) + (collapsed ? 0 : step), spec.min, hi), collapsed: false };
    case shrink:
      if (collapsed) return null;
      if (width <= spec.min && spec.collapsible) return { width, collapsed: true };
      return { width: clamp(width - step, spec.min, hi), collapsed: false };
    case "Home": return { width: role === "sidebar" ? spec.min : hi, collapsed: false };
    case "End": return { width: role === "sidebar" ? hi : spec.min, collapsed: false };
    case "Enter": return spec.collapsible ? { width, collapsed: !collapsed } : null;
    default: return null;
  }
}

/** Merge a change into the saved state, dropping values equal to the spec's defaults. */
export function mergeSaved(saved: SplitSaved | undefined, role: SideRole, spec: SideSpec, change: { width?: number; collapsed?: boolean }, initiallyCollapsed = false): SplitSaved {
  const cur = { ...(saved?.[role] ?? {}), ...change };
  const next: { width?: number; collapsed?: boolean } = {};
  if (cur.width !== undefined && Math.round(cur.width) !== spec.width) next.width = Math.round(cur.width);
  if (cur.collapsed !== undefined && cur.collapsed !== initiallyCollapsed) next.collapsed = cur.collapsed;
  const out: SplitSaved = { ...(saved ?? {}) };
  if (Object.keys(next).length) out[role] = next; else delete out[role];
  return out;
}

/** Stable key for one SplitView instance within a workspace: its panel and its id prop. */
export const splitKey = (panelId: string, id: string | undefined) => `${panelId}/${id || "split"}`;

// ----- Phone stack: swipe from the left edge to go back -----

/** A swipe back must start this close to the stack's left edge (px), like iOS. */
export const EDGE_ZONE = 24;

/** Whether a touch at clientX starts an edge swipe in a stack whose left edge is at `left`. */
export function isEdgeStart(clientX: number, left: number): boolean {
  return clientX - left >= 0 && clientX - left <= EDGE_ZONE;
}

/**
 * Where an edge swipe ends: back when it travelled a third of the width, or flicked right
 * (velocity in px/ms) past a short distance; otherwise it springs back.
 */
export function swipeBackOutcome(dx: number, width: number, velocity: number): "back" | "stay" {
  if (dx <= 0 || width <= 0) return "stay";
  if (dx >= width / 3) return "back";
  return velocity > 0.5 && dx > 30 ? "back" : "stay";
}

/** Whether a SplitView stacks: below an explicit `stackBelow`, else when its size class is compact. */
export function shouldStack(width: number, stackBelow: number | undefined, compact: boolean): boolean {
  if (width <= 0) return false;
  if (stackBelow !== undefined) return width < stackBelow;
  return compact;
}
