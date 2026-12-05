// Whether the homescreen is showing. Home is where the app starts (the void: your agent, the
// composer and ideas); a link that names a workspace, starter, thread or device goes straight to
// the workspaces (&home=1 shows home anyway). The choice lasts for the tab's session, so a reload stays where you were.
import { useSyncExternalStore } from "react";

const KEY = "rux.next.home";

function initial(): boolean {
  if (typeof location === "undefined") return false;
  const p = new URLSearchParams(location.search);
  if (p.has("home")) return p.get("home") !== "0"; // &home=1 (demos, screenshots), &home=0
  if (["starter", "workspace", "thread", "device"].some((k) => p.has(k))) return false;
  try { const s = sessionStorage.getItem(KEY); if (s !== null) return s === "1"; } catch { /* private mode */ }
  return true;
}

let shown = initial();
const subs = new Set<() => void>();

/** Show the homescreen (true) or the workspaces (false). */
export function showHome(on: boolean) {
  if (shown === on) return;
  shown = on;
  try { sessionStorage.setItem(KEY, on ? "1" : "0"); } catch { /* private mode */ }
  subs.forEach((f) => f());
}

export const homeShown = () => shown;
export const useHome = () => useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => shown);
