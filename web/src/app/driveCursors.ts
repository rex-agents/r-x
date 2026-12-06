// The agents' cursors on this screen: where each is, whether it's typing or just clicked, and the
// line announced to screen readers. app/driveAct.ts moves them; shell/AgentCursors.tsx draws them.

import { useSyncExternalStore } from "react";
import { bendOf, CURSOR_IDLE_MS, curvePoint, moveDuration, type DriveAgent, type Point } from "./driveModel";

export type Cursor = {
  agent: DriveAgent;
  x: number; y: number;
  /** What it's typing right now (the bubble), or undefined. */
  typing?: string;
  /** Bumps on each click: the layer plays a ripple for each new value. */
  press: number; pressKind?: "click" | "right";
  pressed: boolean;
  last: number;
  leaving: boolean;
};

type State = { cursors: Cursor[]; said: { text: string; n: number } };
let state: State = { cursors: [], said: { text: "", n: 0 } };
const subs = new Set<() => void>();
const emit = () => subs.forEach((f) => f());
const subscribe = (f: () => void) => { subs.add(f); return () => { subs.delete(f); }; };

export const getCursors = () => state.cursors;
export const useCursors = () => useSyncExternalStore(subscribe, () => state.cursors);
export const useAnnouncement = () => useSyncExternalStore(subscribe, () => state.said);
/** The agents driving now (cursors not fading out). */
export const useDrivingCount = () => useSyncExternalStore(subscribe, () => state.cursors.filter((c) => !c.leaving).length);

const reduced = () => typeof matchMedia !== "undefined" && (matchMedia("(prefers-reduced-motion: reduce)").matches || document.documentElement.dataset.motion === "none");
const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

function update(id: string, patch: Partial<Cursor> | ((c: Cursor) => Partial<Cursor>)) {
  state = { ...state, cursors: state.cursors.map((c) => (c.agent.id === id ? { ...c, ...(typeof patch === "function" ? patch(c) : patch) } : c)) };
  emit();
}

const fades = new Map<string, number>();
function scheduleFade(id: string, ms = CURSOR_IDLE_MS) {
  clearTimeout(fades.get(id));
  fades.set(id, window.setTimeout(() => leave(id), ms));
}

/** The agent's cursor, created where it would enter from (near the top centre) the first time. */
export function cursorFor(agent: DriveAgent): Cursor {
  const had = state.cursors.find((c) => c.agent.id === agent.id);
  if (had) {
    if (had.leaving || had.agent.name !== agent.name) update(agent.id, { leaving: false, agent });
    scheduleFade(agent.id);
    return state.cursors.find((c) => c.agent.id === agent.id)!;
  }
  const n = state.cursors.length;
  const c: Cursor = { agent, x: innerWidth * (0.5 + 0.08 * (n % 3)), y: Math.min(160, innerHeight * 0.2), press: 0, pressed: false, last: Date.now(), leaving: false };
  state = { ...state, cursors: [...state.cursors, c] };
  emit();
  scheduleFade(agent.id);
  return c;
}

/** Glide the agent's cursor to a point along its curve; resolves on arrival. */
export async function moveCursor(agent: DriveAgent, to: Point, signal?: AbortSignal): Promise<void> {
  const from = cursorFor(agent);
  const a = { x: from.x, y: from.y };
  if (reduced() || Math.hypot(to.x - a.x, to.y - a.y) < 2) { update(agent.id, { x: to.x, y: to.y, last: Date.now() }); return; }
  const dur = moveDuration(a, to), bend = bendOf(agent.id), t0 = performance.now();
  await new Promise<void>((resolve) => {
    const step = (now: number) => {
      const t = Math.min(1, (now - t0) / dur);
      const p = curvePoint(a, to, t, bend);
      update(agent.id, { x: p.x, y: p.y, last: Date.now() });
      if (t < 1 && !signal?.aborted) requestAnimationFrame(step); else resolve();
    };
    requestAnimationFrame(step);
  });
  scheduleFade(agent.id);
}

/** The press: the arrow dips and a ripple spreads (the event dispatch happens between down and up). */
export function pressDown(agent: DriveAgent, kind: "click" | "right" = "click") {
  update(agent.id, (c) => ({ pressed: true, press: c.press + 1, pressKind: kind, last: Date.now() }));
}
export async function pressUp(agent: DriveAgent) {
  await sleep(reduced() ? 0 : 90);
  update(agent.id, { pressed: false });
  scheduleFade(agent.id);
}

export function setTyping(agent: DriveAgent, text: string | undefined) {
  update(agent.id, { typing: text, last: Date.now() });
  scheduleFade(agent.id);
}

/** Fade the cursor out (release, idle, stop), then drop it. */
export function leave(id: string) {
  clearTimeout(fades.get(id));
  if (!state.cursors.some((c) => c.agent.id === id && !c.leaving)) return;
  update(id, { leaving: true, typing: undefined, pressed: false });
  fades.set(id, window.setTimeout(() => {
    state = { ...state, cursors: state.cursors.filter((c) => c.agent.id !== id || !c.leaving) };
    emit();
  }, 600));
}
export const leaveAll = () => state.cursors.forEach((c) => leave(c.agent.id));

export function say(text: string | null) {
  if (!text) return;
  state = { ...state, said: { text, n: state.said.n + 1 } };
  emit();
}
