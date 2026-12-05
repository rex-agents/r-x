// Checking a workspace's data sources and what its specs read from them, when the composer's
// answer is repaired (shell/compose.ts parseSetup). The server repeats these checks
// (internal/rux/next_validate_sources.go) for documents that don't come through the browser.

import { READS, WRITES } from "./catalog";
import { sourceOrder, type SourceDef } from "./eval";

/** Keep the sources that can run: a known read, or a from-source whose input exists (no cycles). */
export function repairSources(sources: Record<string, SourceDef> | undefined, where: string, problems: string[]): Record<string, SourceDef> | undefined {
  if (!sources || !Object.keys(sources).length) return undefined;
  const known: Record<string, SourceDef> = {};
  for (const [name, def] of Object.entries(sources)) {
    if (def.get && !(def.get in READS)) { problems.push(`${where}: source ${name} reads "${def.get}", which isn't a read; removed it`); continue; }
    known[name] = def;
  }
  const ok = new Set(sourceOrder(known));
  const out: Record<string, SourceDef> = {};
  for (const [name, def] of Object.entries(known)) {
    if (!ok.has(name)) { problems.push(`${where}: source ${name} is from "${def.from}", which isn't a source of this workspace (or loops back); removed it`); continue; }
    out[name] = def;
  }
  return Object.keys(out).length ? out : undefined;
}

const REF = /(?:"|\$\{)\/(data|sources)\/([A-Za-z][A-Za-z0-9_]*)/g;

/** The calls of every {"action": "api", "params": {"call": ...}} binding in v. */
function apiCalls(v: unknown, out: string[] = []): string[] {
  if (Array.isArray(v)) for (const x of v) apiCalls(x, out);
  else if (v && typeof v === "object") {
    const o = v as Record<string, unknown>;
    if (o.action === "api") out.push(String((o.params as Record<string, unknown> | undefined)?.call ?? ""));
    for (const x of Object.values(o)) apiCalls(x, out);
  }
  return out;
}

/** What specs read that isn't there: /data/<name> of an undeclared source, an api call rux doesn't allow. */
export function checkDataRefs(specs: { where: string; spec: unknown }[], sources: Record<string, SourceDef> | undefined, problems: string[]) {
  const have = new Set(Object.keys(sources ?? {}));
  for (const { where, spec } of specs) {
    const text = JSON.stringify(spec);
    const missing = new Set<string>();
    for (const m of text.matchAll(REF)) if (!have.has(m[2])) missing.add(`/${m[1]}/${m[2]}`);
    for (const p of missing) problems.push(`${where}: reads ${p}, but the workspace has no source "${p.split("/")[2]}" (add it to "sources")`);
    for (const c of apiCalls(spec)) if (!(c in WRITES)) problems.push(`${where}: api call "${c}" isn't a write rux allows`);
  }
}
