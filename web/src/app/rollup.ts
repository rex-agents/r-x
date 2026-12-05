// The project rollup: per project, how many of its threads are in each status, so a sidebar
// section, the pinned strip, TV project pills and tiles can show "2 waiting" without each
// counting threads its own way. Derived client-side from the live threads and projects; the
// terminal's twin is internal/rux/termui/rollup.go (ProjectRollups), with the same rules:
//
//   - archived and destroyed threads don't count; nor do lead threads (the lead is global)
//   - a project's manager thread is its agent (`manager`), not one of its threads
//   - every status is threadStatus (ds/signalsModel.ts): a decision or question is "waiting"
//   - projects come in the projects API's order (all of them, even with no threads), then
//     projects only threads name, by id
//   - threads without a project aren't in any rollup

import { useMemo } from "react";
import { useProjects, useThreads, type Project, type Thread } from "./api";
import { SIGNAL_STATUSES, threadLevel, threadStatus, type SignalStatus, type SignalThread } from "../ds/signalsModel";

export type ProjectRollup = {
  /** The project id (Thread.project). */
  id: string;
  /** Its display name (the project's name, else the id). */
  name: string;
  /** Threads counted (live, not the manager). */
  total: number;
  /** Threads per status; every status is present (0 when none). */
  counts: Record<SignalStatus, number>;
  /** Shorthands: counts.waiting, counts.working, counts.failed. */
  waiting: number;
  working: number;
  failed: number;
  /** The project's manager thread, when it has one. */
  manager?: Thread;
  /** The latest activity among its threads and manager (ISO time), for sorting. */
  updated?: string;
};

const zero = () => Object.fromEntries(SIGNAL_STATUSES.map((s) => [s, 0])) as Record<SignalStatus, number>;

/** The rollups, one per project (pure; useProjectRollup is the live hook). */
export function projectRollups(threads: readonly Thread[], projects: readonly Project[] = []): ProjectRollup[] {
  const by = new Map<string, ProjectRollup>();
  const get = (id: string, name?: string) => {
    let r = by.get(id);
    if (!r) { r = { id, name: name || id, total: 0, counts: zero(), waiting: 0, working: 0, failed: 0 }; by.set(id, r); }
    return r;
  };
  for (const p of projects) get(p.id, p.name);
  for (const t of threads) {
    if (!t.project || t.archived || t.status === "destroyed") continue;
    const level = threadLevel(t as SignalThread);
    if (level === "lead") continue;
    const r = get(t.project);
    if (t.updated && (!r.updated || Date.parse(t.updated) > Date.parse(r.updated))) r.updated = t.updated;
    if (level === "manager") { r.manager ??= t; continue; }
    r.counts[threadStatus(t as SignalThread)]++;
    r.total++;
  }
  const known = new Set(projects.map((p) => p.id));
  const out = [...by.values()];
  const extra = out.filter((r) => !known.has(r.id)).sort((a, b) => a.id.localeCompare(b.id));
  return [...out.filter((r) => known.has(r.id)), ...extra].map((r) => ({ ...r, waiting: r.counts.waiting, working: r.counts.working, failed: r.counts.failed }));
}

/** The live project rollup: `rollups` in project order, `byId` for lookups, and the threads'
 *  loading and error state. Re-derived when threads or projects change. */
export function useProjectRollup(): { rollups: ProjectRollup[]; byId: Record<string, ProjectRollup>; loading: boolean; error?: string } {
  const threads = useThreads();
  const projects = useProjects();
  return useMemo(() => {
    const rollups = projectRollups(threads.data ?? [], projects.data ?? []);
    return { rollups, byId: Object.fromEntries(rollups.map((r) => [r.id, r])), loading: threads.loading && !threads.data, error: threads.error ?? undefined };
  }, [threads.data, threads.loading, threads.error, projects.data]);
}
