// The IDE endpoints (internal/rux/next_ide.go) and the shared "open file" channel between the
// file explorer and code editors.

import { useSyncExternalStore } from "react";

export type AccessEntry = {
  kind: "host" | "thread"; id: string; title: string; role?: string; project?: string; status?: string;
  backend?: string; guest?: string; work_dir?: string; files: boolean; terminal: boolean; note?: string;
};
export type FileList = { root: string; paths: string[]; truncated: boolean };
export type FileData = { path: string; content: string; size: number; binary?: boolean; too_large?: boolean };

async function req<T>(method: string, path: string, body?: unknown): Promise<T> {
  const r = await fetch(path, {
    method, headers: body ? { "Content-Type": "application/json", Accept: "application/json" } : { Accept: "application/json" },
    body: body ? JSON.stringify(body) : undefined,
  });
  const text = await r.text();
  if (!r.ok) {
    let msg = text;
    try { msg = JSON.parse(text).error ?? text; } catch { /* plain text */ }
    throw new Error((msg || `${r.status}`).trim().slice(0, 300));
  }
  return (text ? JSON.parse(text) : {}) as T;
}

const q = encodeURIComponent;
export const getAccess = () => req<{ entries: AccessEntry[] }>("GET", "/api/next/access").then((r) => r.entries);
export const listFiles = (thread: string) => req<FileList>("GET", `/api/next/files?thread=${q(thread)}`);
export const readFile = (thread: string, path: string) => req<FileData>("GET", `/api/next/file?thread=${q(thread)}&path=${q(path)}`);
export const writeFile = (thread: string, path: string, content: string) => req<{ ok: boolean }>("PUT", "/api/next/file", { thread, path, content });

export function termURL(target: string): string {
  const proto = location.protocol === "https:" ? "wss:" : "ws:";
  return `${proto}//${location.host}/api/next/term?target=${q(target)}`;
}

// ---------- open-file channel ----------

export type OpenRequest = { thread: string; path: string; n: number };
let last: OpenRequest | null = null;
let seq = 0;
const subs = new Set<() => void>();
let editors = 0;

/** Ask the code editors to open a file. Returns false when no editor is mounted. */
export function openFile(thread: string, path: string): boolean {
  last = { thread, path, n: ++seq };
  subs.forEach((f) => f());
  return editors > 0;
}
export const useOpenRequests = () => useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => last);
/** A code editor calls this while mounted, so the explorer knows whether to open one. */
export function registerEditor(): () => void { editors++; return () => { editors--; }; }

// Which file the editor shows, so the explorer can highlight it.
let active: { thread: string; path: string } | null = null;
const activeSubs = new Set<() => void>();
export function setActiveFile(a: { thread: string; path: string } | null) {
  if (a?.thread === active?.thread && a?.path === active?.path) return;
  active = a; activeSubs.forEach((f) => f());
}
export const useActiveFile = () => useSyncExternalStore((f) => { activeSubs.add(f); return () => activeSubs.delete(f); }, () => active);
