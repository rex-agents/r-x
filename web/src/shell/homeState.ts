// Whether the homescreen is showing. The root of /next is always home (the void: your agent, the
// composer and ideas); the address bar says otherwise only by naming a workspace: #/<workspace>
// (router.ts keeps it in step both ways), or a link's ?workspace, ?starter, ?thread or ?device.
// &home=1 shows home anyway (demos, screenshots), &home=0 the workspaces. Nothing is remembered
// beyond the address, so a fresh visit to /next lands in the void.
import { useSyncExternalStore } from "react";
import { parseHash } from "./routes";

/** Home or a workspace, from an address (search and hash). */
export function homeFromAddress(search: string, hash: string): boolean {
  const p = new URLSearchParams(search);
  if (p.has("home")) return p.get("home") !== "0";
  if (parseHash(hash)) return false;
  return !["starter", "workspace", "thread", "device"].some((k) => p.has(k));
}

let shown = typeof location === "undefined" ? false : homeFromAddress(location.search, location.hash);
const subs = new Set<() => void>();

/** Show the homescreen (true) or the workspaces (false). */
export function showHome(on: boolean) {
  if (shown === on) return;
  shown = on;
  subs.forEach((f) => f());
}

export const homeShown = () => shown;
/** Called after each change (router.ts moves the address bar with it). */
export function onHomeChange(f: () => void): () => void { subs.add(f); return () => { subs.delete(f); }; }
export const useHome = () => useSyncExternalStore(onHomeChange, () => shown);
