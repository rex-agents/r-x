// The homescreen starter's examples as a stored workspace document, for the Go side
// (scripts/emit-examples.mjs → internal/rux/termui/testdata/homescreen.json). Element keys are
// renamed in reading order ("conversation-3") so the file doesn't depend on module load order.

import type { Spec } from "@json-render/core";
import { STARTERS } from "./setup";

/** A spec with its element keys renamed in depth-first order. */
function rekey(sp: Spec): Spec {
  const names = new Map<string, string>();
  let n = 0;
  const visit = (k: string) => {
    const el = sp.elements[k];
    if (!el || names.has(k)) return;
    names.set(k, `${el.type.toLowerCase()}-${++n}`);
    for (const c of el.children ?? []) visit(c);
  };
  visit(sp.root);
  for (const k of Object.keys(sp.elements)) visit(k);
  const elements: Spec["elements"] = {};
  for (const [k, el] of Object.entries(sp.elements)) elements[names.get(k)!] = { ...el, ...(el.children ? { children: el.children.map((c) => names.get(c) ?? c) } : {}) };
  return { root: names.get(sp.root)!, elements };
}

/** Every spec in a JSON value (anything with root and elements), rekeyed. */
function walk(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(walk);
  if (!v || typeof v !== "object") return v;
  const o = v as Record<string, unknown>;
  if (typeof o.root === "string" && o.elements && typeof o.elements === "object") return rekey(o as unknown as Spec);
  return Object.fromEntries(Object.entries(o).map(([k, x]) => [k, walk(x)]));
}

const slug = (name: string) => name.toLowerCase().replace(/[^a-z0-9]+/g, "-");

export function examplesDoc(): { summary?: string; workspaces: Record<string, unknown>[] } {
  const s = STARTERS.find((x) => x.id === "homescreen")!.setup;
  return walk({ summary: s.summary, workspaces: s.workspaces.map((w) => ({ id: slug(w.name), ...w })) }) as never;
}
