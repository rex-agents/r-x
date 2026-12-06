// Workspaces an agent is building. When you ask for a new workspace, the screen goes to it at once
// and draws its loading skeleton (BuildingWorkspace.tsx) until it arrives, then opens it.
//
// Two kinds of build:
//   - the server's (GET /api/next/workspace's "building"): the lead said rux workspace building
//     NAME, or the composer was asked for a workspace by a name that doesn't exist yet
//     (internal/rux/next_building.go). A commit with that workspace ends it.
//   - this screen's own: the app's composer asked for a new workspace from here (agentRun.ts). It's
//     posted to the server too, so other screens list it, and ended when the composer answers.
//
// A screen follows a new build (goes to it) when you're using it: it has focus, or you messaged
// the lead from it in the last ten minutes. A TV never jumps. Builds show as tiles in a Rail of
// workspaces, which open them.

import { useMemo, useSyncExternalStore } from "react";
import { workspaceGlyph } from "../blocks/navModel";
import type { NavItem } from "../blocks/nav";
import { getDevice } from "../app/device";
import { getApp, onServerBuilds, setApp, subscribeApp } from "../app/store";
import { showHome } from "./homeState";

export type Build = { name: string; by: "lead" | "composer" | "you"; who?: string; since: string; local?: boolean };

type State = {
  server: Build[];
  local: Build[];
  /** The build on screen (its key), and what to compare against when it ends. */
  viewing: string | null;
  before: string[];
  /** Builds this screen has already seen, so only new ones are followed. */
  seen: Set<string>;
};

let st: State = { server: [], local: [], viewing: null, before: [], seen: new Set() };
const subs = new Set<() => void>();
const emit = () => subs.forEach((f) => f());
const set = (p: Partial<State>) => { st = { ...st, ...p }; emit(); };

export const buildKey = (name: string) => name.trim().toLowerCase();

/** Every build: the server's and this screen's, once each, oldest first. */
export function builds(): Build[] {
  const out = new Map<string, Build>();
  for (const b of [...st.server, ...st.local]) if (!out.has(buildKey(b.name))) out.set(buildKey(b.name), b);
  return [...out.values()].sort((a, b) => Date.parse(a.since) - Date.parse(b.since));
}

const snapshot = () => st;
const useBuildState = () => useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, snapshot);

export function useBuilds(): Build[] {
  const s = useBuildState();
  return useMemo(() => builds(), [s.server, s.local]); // eslint-disable-line react-hooks/exhaustive-deps
}

/** The build on screen, if one is. */
export function useViewingBuild(): Build | null {
  const s = useBuildState();
  const all = useBuilds();
  return s.viewing ? all.find((b) => buildKey(b.name) === s.viewing) ?? null : null;
}

/** Builds as Rail tiles: a working status, active while on screen; pressing opens it. */
export function useBuildItems(): NavItem[] {
  const all = useBuilds();
  const s = useBuildState();
  return all.map((b) => ({
    id: `building:${buildKey(b.name)}`, label: `${b.name} (building)`, glyph: workspaceGlyph(b.name), status: "working" as const,
    active: s.viewing === buildKey(b.name), onPress: () => openBuild(b.name),
  }));
}

// ---------- going to a build, and leaving it ----------

/** Show the build's skeleton. */
export function openBuild(name: string) {
  set({ viewing: buildKey(name), before: getApp().workspaces.map((w) => w.id) });
  showHome(false);
}

/** Leave the skeleton for the workspace that was on screen. */
export function closeBuild() {
  set({ viewing: null, before: [] });
}

/** The workspace a build became: one by its name, else the newest one that wasn't there before. */
function arrived(name: string, before: string[]): string | undefined {
  const ws = getApp().workspaces;
  const byName = ws.find((w) => buildKey(w.name) === buildKey(name));
  if (byName) return byName.id;
  const fresh = ws.filter((w) => !before.includes(w.id));
  return fresh[fresh.length - 1]?.id;
}

// ---------- the server's list, and this screen's own builds ----------

/** The server's list, from every workspace poll (app/store.ts). */
export function noteServerBuilds(list: Build[] | undefined) {
  const next = list ?? [];
  if (JSON.stringify(next) === JSON.stringify(st.server)) return;
  set({ server: next });
  settle();
}

/** Start a build on this screen (the composer, asked for a new workspace here): shown at once, and
 *  posted so other screens list it. Returns the function that ends it. */
export function beginLocalBuild(name: string): () => void {
  const b: Build = { name, by: "composer", since: new Date().toISOString(), local: true };
  st.seen.add(buildKey(name)); // this screen opens it itself
  set({ local: [...st.local.filter((x) => buildKey(x.name) !== buildKey(name)), b] });
  openBuild(name);
  void post({ name });
  return () => {
    set({ local: st.local.filter((x) => x !== b) });
    void post({ name, done: true });
    settle();
  };
}

async function post(body: { name: string; done?: boolean }) {
  try {
    await fetch("/api/next/workspace/building", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body), credentials: "same-origin" });
  } catch { /* offline: this screen still shows it */ }
}

// ---------- following ----------

let askedLeadAt = 0;
/** This screen messaged the lead: it follows the lead's builds for a while, focused or not. */
export function noteAskedLead() { askedLeadAt = Date.now(); }

const FOLLOW_FOR = 10 * 60_000;

function follows(): boolean {
  if (getDevice().device === "tv") return false;
  return Date.now() - askedLeadAt < FOLLOW_FOR || (typeof document !== "undefined" && typeof document.hasFocus === "function" && document.hasFocus());
}

/** Go to new builds this screen should follow; when the one on screen ends, open what it made. */
function settle() {
  const all = builds();
  const keys = new Set(all.map((b) => buildKey(b.name)));
  for (const b of all) {
    const k = buildKey(b.name);
    if (st.seen.has(k)) continue;
    st.seen.add(k);
    if (!st.viewing && follows()) openBuild(b.name);
  }
  for (const k of [...st.seen]) if (!keys.has(k)) st.seen.delete(k);
  if (st.viewing && !keys.has(st.viewing)) {
    const id = arrived(st.viewing, st.before);
    closeBuild();
    if (id) setApp({ active: id });
  }
}

/** A workspace by the build's name can arrive (the server's poll) a moment before the build ends:
 *  open it then. Returns the unsubscribe. */
export function startBuildFollower(): () => void {
  return subscribeApp(() => {
    if (!st.viewing) return;
    const ws = getApp().workspaces.find((w) => buildKey(w.name) === st.viewing);
    if (ws && !st.local.some((b) => buildKey(b.name) === st.viewing)) {
      closeBuild();
      setApp({ active: ws.id });
    }
  });
}

// ---------- asking for a new workspace ----------

/** Whether a request to the composer asks for a new workspace (rather than a change to this one). */
export function wantsNewWorkspace(prompt: string): boolean {
  return /\b(?:new|another|second|extra)\b[^.?!\n]{0,30}\b(?:work)?space\b/i.test(prompt)
    || /\b(?:create|make|build|add|set up|design|give me)\s+(?:me\s+|us\s+)?(?:a|an)\b[^.?!\n]{0,40}\bworkspace\b/i.test(prompt);
}

/** The new workspace's name, when the request says it ("a workspace called Review", "a "Review" workspace"). */
export function newWorkspaceName(prompt: string): string | undefined {
  const m = prompt.match(/\b(?:called|named)\s+["“']?([^"”'.,!?\n]{1,40}?)["”']?(?:[.,!?\n]|\s+(?:with|that|for|which|to)\b|$)/i)
    ?? prompt.match(/["“]([^"”]{1,40})["”]\s+workspace/i);
  return m?.[1]?.trim() || undefined;
}

onServerBuilds(noteServerBuilds);

/** For tests: forget everything. */
export function resetBuilds() { st = { server: [], local: [], viewing: null, before: [], seen: new Set() }; askedLeadAt = 0; emit(); }
/** For tests: the state. */
export const buildState = () => st;
