// The Agents roster (the `rux ui` component Agents, threadui.tsx) and the lead chat's drill stack
// (shell/LeadCorner.tsx), as pure functions: which agents a roster shows for its props, and how
// the stack moves as you press into an agent and back out. No React, so node:test covers it
// (agentsModel.test.ts); the terminal twin is internal/rux/transcript/agents.go.

import { threadLevel, threadStatus, type AgentLevel, type SignalStatus } from "../ds/signalsModel";
import { threadRows, type ListThread } from "./navModel";

/** The roster's props, as an agent writes them (internal/rux/uispec/catalog.go Agents). */
export type AgentsProps = {
  /** A project's name or id: only its agents. */
  project?: unknown;
  /** A thread's id: only the agents it started (its sub-agents). */
  thread?: unknown;
  /** active (default: not finished), all (finished and archived too), working, waiting, failed. */
  status?: unknown;
  /** At most this many rows. */
  max?: unknown;
};

/** One row of the roster: an agent, what it's doing, and how deep it sits. */
export type AgentRow = {
  id: string; title: string; status: SignalStatus; level: AgentLevel; depth: number;
  project: string; doing: string; updated?: string;
};

const s = (v: unknown) => (typeof v === "string" ? v.trim() : "");

/** The agents a roster with props p shows, sub-agents under the thread that started them. */
export function agentsRoster(all: readonly ListThread[], p: AgentsProps, names: Record<string, string> = {}): AgentRow[] {
  const want = s(p.status) || "active";
  const filter = want === "all" || want === "working" || want === "waiting" ? want : "active";
  const proj = s(p.project);
  const projectId = proj ? Object.entries(names).find(([id, n]) => id === proj || n.toLowerCase() === proj.toLowerCase())?.[0] ?? proj : null;
  const parent = s(p.thread);
  let pool = all;
  if (parent) {
    // A thread's sub-agents, and theirs: everything below it.
    const below = new Set<string>([parent]);
    for (let grew = true; grew;) {
      grew = false;
      for (const t of all) if (t.parent && below.has(t.parent) && !below.has(t.id)) { below.add(t.id); grew = true; }
    }
    pool = all.filter((t) => t.id !== parent && below.has(t.id)).map((t) => (t.parent === parent ? { ...t, parent: undefined } : t));
  }
  const byId = new Map(all.map((t) => [t.id, t]));
  let rows = threadRows(pool, { filter, project: projectId, names }).map((r): AgentRow => {
    const t = byId.get(r.id);
    const doing = (r.status === "working" || r.status === "provisioning" ? t?.step || t?.last : t?.last || t?.step) ?? "";
    return { id: r.id, title: r.title, status: r.status, level: parent && t?.parent === parent ? "subagent" : r.level, depth: r.depth, project: r.project, doing: doing.replace(/\s+/g, " ").trim(), updated: r.updated };
  });
  if (want === "failed") rows = rows.filter((r) => r.status === "failed");
  const max = Math.floor(Number(p.max));
  return max > 0 ? rows.slice(0, max) : rows;
}

/** The thread an AgentLink opens: the sub-agent itself (a sub-agent is a thread too), else the thread. */
export function linkTarget(info: { thread?: string; sub?: string } | undefined): string | undefined {
  return info?.sub || info?.thread || undefined;
}

// ---------- the lead chat's drill stack ----------

/** A place in the drill stack: an agent's thread and the label its crumb shows. */
export type DrillEntry = { id: string; title: string; level: AgentLevel; status?: SignalStatus };

/**
 * Press into an agent: it goes on top of the stack. Pressing one already on the stack goes back to
 * it (no loops); pressing the lead goes back to the lead's own conversation (an empty stack).
 */
export function drillInto(stack: readonly DrillEntry[], to: DrillEntry, leadId?: string): DrillEntry[] {
  if (!to.id || to.id === leadId || to.level === "lead") return [];
  const at = stack.findIndex((e) => e.id === to.id);
  if (at >= 0) return stack.slice(0, at + 1);
  return [...stack, to];
}

/** One step back: the agent below the top, or the lead's conversation. */
export const drillBack = (stack: readonly DrillEntry[]): DrillEntry[] => stack.slice(0, -1);

/** A drill entry for thread id, from what the threads list knows of it. */
export function drillEntry(id: string, all: readonly ListThread[] | undefined, title?: string): DrillEntry {
  const t = all?.find((x) => x.id === id);
  return { id, title: title || t?.title || id, level: t ? threadLevel(t) : "thread", status: t ? threadStatus(t) : undefined };
}
