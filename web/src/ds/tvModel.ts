// Pure logic for the TV components (no DOM), shared by tv.tsx and tests: the spatial focus
// engine's geometry (which focusable is "next" in a direction), focus memory per group (a shelf
// remembers which card was focused), what Menu/Back does, and the focus effect (lift, shadow and
// parallax, or a plain highlight under reduce motion). After tvOS's focus engine; see
// docs/research/tvos-hig.md.

export type Dir = "up" | "down" | "left" | "right";
export type Rect = { x: number; y: number; w: number; h: number };
/** A focusable as the engine sees it. `group` is its focus group (a shelf, a tab bar, a list);
 *  `clipped` means it's scrolled out of its group's view (a shelf's off-screen cards). */
export type FocusNode = { id: string; rect: Rect; group?: string; clipped?: boolean };

/** Arrow keys and the remote's directional input (D-pad keys some TV browsers send). */
export function keyToDir(key: string): Dir | null {
  switch (key) {
    case "ArrowUp": case "Up": return "up";
    case "ArrowDown": case "Down": return "down";
    case "ArrowLeft": case "Left": return "left";
    case "ArrowRight": case "Right": return "right";
    default: return null;
  }
}

/** Menu/Back: Escape, Backspace, and the Back keys TV browsers send (BrowserBack, GoBack, webOS 461, Tizen 10009). */
export function isBackKey(e: { key: string; keyCode?: number }): boolean {
  return e.key === "Escape" || e.key === "Backspace" || e.key === "BrowserBack" || e.key === "GoBack" || e.keyCode === 461 || e.keyCode === 10009;
}

/** Select/activate: Enter, Space and the remote's centre click (often sent as Enter). */
export function isSelectKey(e: { key: string }): boolean {
  return e.key === "Enter" || e.key === " " || e.key === "Select";
}

const cx = (r: Rect) => r.x + r.w / 2;
const cy = (r: Rect) => r.y + r.h / 2;

/** How far apart two ranges are on one axis (0 when they overlap). */
function gap(a0: number, a1: number, b0: number, b1: number): number {
  return Math.max(0, b0 - a1, a0 - b1);
}

/**
 * The geometrically best focusable in a direction, or null at an edge. A candidate must lie
 * beyond the current one in that direction (past our leading edge); among those the
 * engine prefers the one that overlaps us on the cross axis, then the nearest: distance along the
 * direction plus three times the cross-axis gap, so a card straight below wins over a closer one
 * off to the side, as on tvOS. Left and right never leave a grouped row (tab bar, shelf) for an
 * item that's above or below it. Clipped nodes (scrolled out of a shelf) are only reachable by
 * moving along their own group, so moving down into a shelf lands on a visible card.
 */
export function findNext(from: FocusNode, nodes: FocusNode[], dir: Dir): FocusNode | null {
  const f = from.rect;
  let best: FocusNode | null = null;
  let bestScore = Infinity;
  const horizontal = dir === "left" || dir === "right";
  for (const n of nodes) {
    if (n.id === from.id) continue;
    const r = n.rect;
    if (r.w <= 0 || r.h <= 0) continue;
    if (n.clipped && !(horizontal && n.group && n.group === from.group)) continue;
    // Beyond our leading edge (a quarter of the smaller item's size of slack), not merely past our centre:
    // an item above and to the left isn't "left" of us.
    const tolX = Math.min(f.w, r.w) / 4, tolY = Math.min(f.h, r.h) / 4;
    let along: number, cross: number;
    switch (dir) {
      case "right": if (r.x < f.x + f.w - tolX) continue; along = Math.max(0, r.x - (f.x + f.w)); cross = gap(f.y, f.y + f.h, r.y, r.y + r.h); break;
      case "left": if (r.x + r.w > f.x + tolX) continue; along = Math.max(0, f.x - (r.x + r.w)); cross = gap(f.y, f.y + f.h, r.y, r.y + r.h); break;
      case "down": if (r.y < f.y + f.h - tolY) continue; along = Math.max(0, r.y - (f.y + f.h)); cross = gap(f.x, f.x + f.w, r.x, r.x + r.w); break;
      case "up": if (r.y + r.h > f.y + tolY) continue; along = Math.max(0, f.y - (r.y + r.h)); cross = gap(f.x, f.x + f.w, r.x, r.x + r.w); break;
    }
    // Left and right don't leave a row (a tab bar, a shelf) diagonally: at its end, focus stops.
    if (horizontal && cross > 0 && from.group && n.group !== from.group) continue;
    // Ties (several overlapping candidates at the same distance): the closest centres win.
    const centre = horizontal ? Math.abs(cy(r) - cy(f)) : Math.abs(cx(r) - cx(f));
    const score = along + cross * 3 + centre * 0.01;
    if (score < bestScore) { bestScore = score; best = n; }
  }
  return best;
}

/**
 * The engine's memory: the last focused node in each group, so focus going back into a shelf
 * (or a tab bar) lands where the person left it rather than wherever is geometrically nearest.
 */
export class FocusMemory {
  private last = new Map<string, string>();
  remember(n: FocusNode) { if (n.group) this.last.set(n.group, n.id); }
  recall(group: string): string | undefined { return this.last.get(group); }
  forget(id: string) { for (const [g, v] of this.last) if (v === id) this.last.delete(g); }
}

/**
 * One directional move: the geometric target, redirected to the remembered node when focus
 * enters a different group that remembers one (and it's still there and not clipped).
 */
export function move(from: FocusNode, nodes: FocusNode[], dir: Dir, memory?: FocusMemory): FocusNode | null {
  const target = findNext(from, nodes, dir);
  if (!target || !memory || !target.group || target.group === from.group) return target;
  const id = memory.recall(target.group);
  const remembered = id ? nodes.find((n) => n.id === id && !n.clipped) : undefined;
  return remembered ?? target;
}

/** Where focus starts: the node marked preferred (autofocus), else the top-left one in reading order. */
export function initialFocus(nodes: FocusNode[], preferred?: string): FocusNode | null {
  if (preferred) { const p = nodes.find((n) => n.id === preferred); if (p) return p; }
  const visible = nodes.filter((n) => !n.clipped && n.rect.w > 0 && n.rect.h > 0);
  const pool = visible.length ? visible : nodes;
  // Rows first (a few px of slack so slightly misaligned items share a row), then left to right.
  return [...pool].sort((a, b) => (Math.abs(a.rect.y - b.rect.y) > 8 ? a.rect.y - b.rect.y : a.rect.x - b.rect.x))[0] ?? null;
}

/**
 * What Menu/Back does, as on tvOS: in a modal (an alert), it dismisses it; in content, focus goes
 * up to the tab bar (on its selected tab); on the tab bar, nothing in the app handles it, so it's
 * left to the platform (the browser or TV's own Back).
 */
export type BackResult = { kind: "dismiss" } | { kind: "focus"; id: string } | { kind: "none" };
export function backTarget(opts: { inModal: boolean; currentGroup?: string; tabBarGroup?: string; selectedTabId?: string }): BackResult {
  if (opts.inModal) return { kind: "dismiss" };
  if (opts.tabBarGroup && opts.selectedTabId && opts.currentGroup !== opts.tabBarGroup) return { kind: "focus", id: opts.selectedTabId };
  return { kind: "none" };
}

/** The focused look: lift (scale), a soft shadow, and a parallax tilt that follows the input. */
export type FocusEffect = { scale: number; tiltX: number; tiltY: number; shine: boolean; shadow: "none" | "lifted"; transition: boolean };

/**
 * The effect for a card. Focused: scaled up (lift) with a shadow, tilted a few degrees toward
 * where the input is (`pointer` is -1..1 on each axis, from a pointer or a remote's touch surface,
 * or the direction focus arrived from), with a moving sheen. Under reduce motion there's no
 * parallax, no sheen and no animation: a plain, slightly larger, highlighted card instead.
 */
export function focusEffect(o: { focused: boolean; reducedMotion: boolean; pointer?: { x: number; y: number }; size?: "small" | "medium" | "large" }): FocusEffect {
  if (!o.focused) return { scale: 1, tiltX: 0, tiltY: 0, shine: false, shadow: "none", transition: !o.reducedMotion };
  // Bigger cards lift less, so the scaled card stays within the shelf's spacing.
  const lift = o.size === "large" ? 1.05 : o.size === "small" ? 1.1 : 1.08;
  if (o.reducedMotion) return { scale: 1.04, tiltX: 0, tiltY: 0, shine: false, shadow: "lifted", transition: false };
  const p = o.pointer ?? { x: 0, y: 0 };
  const clamp = (v: number) => Math.max(-1, Math.min(1, v));
  const MAX = 6; // degrees: subtle, as tvOS's parallax is
  return { scale: lift, tiltX: Math.round(-clamp(p.y) * MAX * 10) / 10, tiltY: Math.round(clamp(p.x) * MAX * 10) / 10, shine: true, shadow: "lifted", transition: true };
}

/** The tilt focus arrives with: the card leans away from the side focus came from, then settles. */
export function arrivalPointer(dir: Dir | null): { x: number; y: number } {
  switch (dir) {
    case "right": return { x: 0.6, y: 0 };
    case "left": return { x: -0.6, y: 0 };
    case "down": return { x: 0, y: 0.6 };
    case "up": return { x: 0, y: -0.6 };
    default: return { x: 0, y: 0 };
  }
}

export type TvAlertAction = { label: string; role?: "default" | "cancel" | "destructive"; onPress?: () => void };

/** tvOS alert order: the default button on top, destructive next, Cancel at the bottom; at most three. */
export function orderTvAlertActions<T extends TvAlertAction>(actions: T[]): T[] {
  const list = (actions.length ? actions : [{ label: "OK" } as T]).slice(0, 3);
  const rank = (a: T) => (a.role === "cancel" ? 2 : a.role === "destructive" ? 1 : 0);
  return list.map((a, i) => [a, i] as const).sort((p, q) => rank(p[0]) - rank(q[0]) || p[1] - q[1]).map(([a]) => a);
}
