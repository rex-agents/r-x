// The lead's system layer, as pure functions (unit-tested in leadModel.test.ts): the hot corner's
// pointer proximity, light leak and dwell; the touch swipe; and what the lead's presence shows
// (its state, what needs you, the decision waiting, the version line). LeadCorner.tsx renders it.
//
// The hot corner (docs/design/agentic-os-homescreen/Lead.dc.html): nothing lives in the
// bottom-right corner but a soft light leak. It brightens as the pointer comes within RADIUS px of
// the corner (in 0.1 steps, so moving the pointer rarely re-renders), and pushing into the very
// corner (within SLOP px) for DWELL ms opens your agent. After it opens, the corner is disarmed
// until the pointer leaves it, so closing the popup with the pointer still there doesn't reopen it.

import type { PresenceState } from "../ds/presence";
import { recapState, type RecapThread } from "../blocks/recapModel";

export const CORNER = { radius: 240, slop: 3, dwellMs: 150, step: 0.1 } as const;
export type CornerOptions = { radius: number; slop: number; dwellMs: number; step: number };

/** Distance from (x, y) to the bottom-right corner of a w × h viewport. */
export function cornerDistance(x: number, y: number, w: number, h: number): number {
  return Math.hypot(Math.max(0, w - x), Math.max(0, h - y));
}

/** How close the pointer is to the corner: 0 (RADIUS or more away) to 1 (in it), in STEP steps. */
export function cornerProximity(x: number, y: number, w: number, h: number, o: Pick<CornerOptions, "radius" | "step"> = CORNER): number {
  const raw = Math.max(0, Math.min(1, 1 - cornerDistance(x, y, w, h) / o.radius));
  const steps = Math.round(raw / o.step);
  return Math.round(steps * o.step * 1000) / 1000;
}

/** The pointer is pushed into the very corner. */
export function inHotCorner(x: number, y: number, w: number, h: number, slop: number = CORNER.slop): boolean {
  return w - x <= slop && h - y <= slop;
}

/** The light leak at proximity p (1 while the popup is open): its size in px and its opacity. */
export function leakGeometry(p: number): { size: number; opacity: number } {
  const k = Math.max(0, Math.min(1, p));
  return { size: Math.round(200 + 160 * k), opacity: Math.round((0.45 + 0.55 * k) * 100) / 100 };
}

export type CornerTracker = { prox: number; dwellAt: number | null; armed: boolean };
export const CORNER_IDLE: CornerTracker = { prox: 0, dwellAt: null, armed: true };

/** One pointer sample at time t. dwellAt is when the corner opens if the pointer stays in it. */
export function trackCorner(s: CornerTracker, p: { x: number; y: number; w: number; h: number; t: number }, o: CornerOptions = CORNER): CornerTracker {
  const prox = cornerProximity(p.x, p.y, p.w, p.h, o);
  if (!inHotCorner(p.x, p.y, p.w, p.h, o.slop)) return { prox, dwellAt: null, armed: true };
  if (!s.armed) return { prox, dwellAt: null, armed: false };
  return { prox, dwellAt: s.dwellAt ?? p.t + o.dwellMs, armed: true };
}

/** The pointer has dwelt in the corner long enough to open your agent. */
export const shouldOpen = (s: CornerTracker, now: number) => s.armed && s.dwellAt !== null && now >= s.dwellAt;

/** Opened (or closed with the pointer still in the corner): wait for the pointer to leave first. */
export const disarm = (s: CornerTracker): CornerTracker => ({ ...s, dwellAt: null, armed: false });

/** The pointer left the window: no glow, ready again. */
export const leaveWindow = (): CornerTracker => CORNER_IDLE;

// ---------- Touch ----------

/** The touch target in the corner (44 px, the minimum touch size). */
export const TOUCH_TARGET = 44;

/** A swipe that opens your agent: it starts in the corner target and travels up at least 32 px,
 *  more up than sideways. (A tap, travel under 10 px, opens it too; the button handles that.) */
export function isSwipeUp(start: { x: number; y: number }, end: { x: number; y: number }, min = 32): boolean {
  const dy = start.y - end.y, dx = Math.abs(end.x - start.x);
  return dy >= min && dy > dx;
}

// ---------- What the presence shows ----------

/** A thread as GET /api/threads gives it, with the fields the lead layer reads. */
export type LeadThread = RecapThread & {
  connected?: boolean;
  decision?: { id?: string; question?: string; options?: { id: string; label: string; detail?: string; does?: string }[]; default?: string; created?: string } | null;
  repo?: string; branch?: string; guest?: string;
};

/** Today's lead: the newest thread of kind "lead" that isn't destroyed (history.tsx's leadOf). */
export function leadThread<T extends LeadThread>(threads: readonly T[] | null | undefined): T | undefined {
  const ms = (s?: string) => Date.parse(s ?? "") || 0;
  return (threads ?? []).filter((t) => t.kind === "lead" && t.status !== "destroyed")
    .sort((a, b) => ms(b.created ?? b.updated) - ms(a.created ?? a.updated))[0];
}

export type Needs<T extends LeadThread = LeadThread> = { waiting: T[]; failed: T[]; total: number; label: string };

/** What needs you: decisions and questions waiting, and failed threads (recapState's rules). */
export function needsOf<T extends LeadThread>(threads: readonly T[] | null | undefined, now: number): Needs<T> {
  const waiting: T[] = [], failed: T[] = [];
  for (const t of threads ?? []) {
    const s = recapState(t, now);
    if (s === "decision" || s === "question") waiting.push(t);
    else if (s === "failed") failed.push(t);
  }
  const parts = [waiting.length ? `${waiting.length} waiting` : "", failed.length ? `${failed.length} failed` : ""].filter(Boolean);
  return { waiting, failed, total: waiting.length + failed.length, label: parts.join(" · ") };
}

/** The decision to show first: the one that has waited longest, with options to answer. */
export function firstDecision<T extends LeadThread>(threads: readonly T[] | null | undefined): T | undefined {
  const ms = (s?: string) => Date.parse(s ?? "") || 0;
  return (threads ?? []).filter((t) => !t.archived && t.decision?.question && t.decision.options?.length)
    .sort((a, b) => ms(a.decision?.created ?? a.updated) - ms(b.decision?.created ?? b.updated))[0];
}

/** A number key on a decision: 1-9 pick an option, 0 declines (nothing merges either way). */
export function decisionKey(key: string, options: readonly { id: string }[]): { option: string } | { decline: true } | null {
  if (key === "0") return { decline: true };
  if (!/^[1-9]$/.test(key)) return null;
  const o = options[Number(key) - 1];
  return o ? { option: o.id } : null;
}

const WORKING = new Set(["running", "working", "native"]);
const STARTING = new Set(["provisioning", "starting", "waking"]);

/**
 * The lead's presence state (AgentKit.dc.html): needs you (amber) wins; then the lead itself
 * thinking (its turn is running, or it's starting); working (it's idle but agents it started are
 * at work); ready; asleep (no lead today, or it's asleep). Listening is the popup's, while you type.
 */
export function leadPresence(lead: LeadThread | undefined, threads: readonly LeadThread[] | null | undefined, now: number): { state: PresenceState; caption: string } {
  const needs = needsOf(threads, now);
  if (needs.total) return { state: "needs", caption: needs.waiting.length ? "Needs you" : "Something failed" };
  if (!lead) return { state: "asleep", caption: "Starts with your first message" };
  if (lead.status === "failed" || lead.status === "lost") return { state: "needs", caption: "Your agent stopped" };
  if (lead.status === "asleep" || lead.status === "sleeping") return { state: "asleep", caption: "Asleep. A message wakes it" };
  if (WORKING.has(lead.status) || STARTING.has(lead.status)) return { state: "thinking", caption: lead.step?.trim() || (STARTING.has(lead.status) ? "Waking up" : "Thinking") };
  const busy = (threads ?? []).filter((t) => t.id !== lead.id && !t.archived && WORKING.has(t.status)).length;
  if (busy) return { state: "working", caption: `${busy} agent${busy === 1 ? "" : "s"} working` };
  return { state: "ready", caption: "Ready" };
}

/** The footer's version line: "v79 · composer". */
export function versionLine(entry: { v: number; by: string; who?: string } | undefined): string {
  if (!entry) return "";
  const by = entry.by === "lead" ? entry.who || "your agent" : entry.by === "you" ? "you" : entry.by;
  return `v${entry.v} · ${by}`;
}

/** The latest message to show as a notification: new since the last one seen, and not empty. */
export function freshMessage(prev: { id: string; last: string } | null, lead: LeadThread | undefined): { id: string; last: string } | null {
  const last = lead?.last?.trim();
  if (!lead || !last) return null;
  if (!prev || prev.id !== lead.id) return null; // first sight (or a new day's lead): nothing new yet
  return prev.last === last ? null : { id: lead.id, last };
}
