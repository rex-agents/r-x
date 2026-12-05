// ThreadRecap's grouping: real threads from every authority of the pack into the daily brief's
// sections ("Needs you", "Today", one per earlier day). Pure, so it's unit-tested
// (recapModel.test.ts) and the block (recap.tsx) only fetches and renders.
//
// Rules:
// - Which threads: worker threads (kind ""), from every authority. Managers, leads and past leads
//   aren't threads in the brief, and a task's agents (threads with a task name) roll up into their
//   task, as the daily view counts them.
// - Needs you: a decision waiting (request_decision), a question waiting (needs_input: rux ui --ask,
//   or a turn that ended with a question), failed or lost threads, and threads stuck starting:
//   provisioning, starting or waking with no activity for STUCK_MS (10 minutes; a guest that boots
//   reports progress well within that). Archived threads never need you. Waiting threads are shown
//   whatever their age (an agent is blocked on you); failed and stuck ones only within the window.
// - Today and earlier days: each other thread goes in the day of its last activity, in the
//   authority's time zone (the daily view's days), when that day is in the window (`days`, today
//   included). Today lists working threads first (with a running indicator), then starting ones,
//   then the rest; each group newest activity first. Earlier days are newest first.
// - showFinished false: only threads still at work (working, starting) besides Needs you.
// - Each thread shows once, in the first section that takes it. Sections show `limit` rows, then
//   "N more" (which expands the section).

export type RecapThread = {
  id: string; title?: string; project?: string; status: string; archived?: boolean;
  kind?: string; name?: string; parent?: string; authority?: string;
  created?: string; updated?: string; needs_input?: boolean; last?: string; step?: string;
  decision?: { question?: string } | null;
  pr?: { pr?: number } | null; task_pr?: { pr?: number } | null; // ThreadSummary.pr; the local view's task_pr
};

export type RecapState = "decision" | "question" | "failed" | "stuck" | "working" | "starting" | "done" | "asleep" | "archived";
export type RecapTone = "default" | "accent" | "success" | "warning" | "danger" | "info";

export type RecapRow = {
  id: string; title: string; subtitle?: string; value: string;
  icon: string; tone: RecapTone; state: RecapState; running: boolean;
};
export type RecapSection = { id: string; header: string; rows: RecapRow[]; more: number; total: number };

export type RecapOptions = {
  now: number;
  tz?: string;              // the authority's IANA zone (GET /api/days); default the browser's
  today?: string;           // the authority's today, YYYY-MM-DD; default from now in tz
  days?: number;            // day sections, today included (default 2)
  project?: string;         // a project id or name
  showFinished?: boolean;   // default true
  limit?: number;           // rows per section before "N more" (default 6)
  expanded?: ReadonlySet<string>; // section ids showing every row
  projectNames?: Record<string, string>; // project id -> name
  localAuthority?: string;  // threads elsewhere name their authority in the subtitle
};

/** How long a thread may sit in provisioning, starting or waking without activity before it counts as stuck. */
export const STUCK_MS = 10 * 60_000;
export const DEFAULT_DAYS = 2;
export const DEFAULT_LIMIT = 6;

const STARTING = new Set(["provisioning", "starting", "waking"]);
const WORKING = new Set(["running", "working", "native"]);

const ms = (iso?: string) => { const t = iso ? Date.parse(iso) : NaN; return Number.isFinite(t) ? t : 0; };

export function recapState(t: RecapThread, now: number): RecapState {
  const gone = t.archived || t.status === "archived" || t.status === "destroyed" || t.status === "destroying";
  if (gone) return "archived";
  if (t.decision) return "decision";
  if (t.needs_input) return "question";
  if (t.status === "failed" || t.status === "lost") return "failed";
  if (STARTING.has(t.status)) return now - ms(t.updated) > STUCK_MS ? "stuck" : "starting";
  if (WORKING.has(t.status)) return "working";
  if (t.status === "asleep" || t.status === "sleeping") return "asleep";
  return "done";
}

const NEEDS: RecapState[] = ["decision", "question", "failed", "stuck"];
const WAITING = new Set<RecapState>(["decision", "question"]);
const AT_WORK = new Set<RecapState>(["working", "starting"]);

const LOOK: Record<RecapState, { icon: string; tone: RecapTone; label: string }> = {
  decision: { icon: "bell", tone: "warning", label: "Decision" },
  question: { icon: "chat", tone: "warning", label: "Waiting" },
  failed: { icon: "close", tone: "danger", label: "Failed" },
  stuck: { icon: "clock", tone: "warning", label: "Stuck" },
  working: { icon: "bolt", tone: "accent", label: "Working" },
  starting: { icon: "refresh", tone: "info", label: "Starting" },
  done: { icon: "check", tone: "success", label: "Done" },
  asleep: { icon: "moon", tone: "default", label: "Asleep" },
  archived: { icon: "tray", tone: "default", label: "Archived" },
};

function duration(msLeft: number): string {
  const m = Math.max(1, Math.floor(msLeft / 60_000));
  return m < 60 ? `${m}m` : m < 1440 ? `${Math.floor(m / 60)}h` : `${Math.floor(m / 1440)}d`;
}

const oneLine = (s?: string) => (s ?? "").replace(/\s+/g, " ").trim();

export function recapRow(t: RecapThread, now: number, o: Pick<RecapOptions, "projectNames" | "localAuthority"> = {}): RecapRow {
  const state = recapState(t, now);
  const look = LOOK[state];
  const pr = t.pr?.pr ?? t.task_pr?.pr;
  let value = look.label;
  if (state === "stuck") value = `Stuck ${duration(now - ms(t.updated))}`;
  else if (state === "failed" && t.status === "lost") value = "Lost";
  if (pr) value = `#${pr}`;
  const project = t.project ? (o.projectNames?.[t.project] ?? t.project) : "";
  const where = t.authority && o.localAuthority && t.authority !== o.localAuthority ? t.authority : "";
  const snippet = oneLine(state === "decision" ? (t.decision?.question || t.last) : t.last) || (state === "working" ? oneLine(t.step) : "");
  const subtitle = [project, where, snippet].filter(Boolean).join(" · ") || undefined;
  return { id: t.id, title: oneLine(t.title) || t.id, subtitle, value, icon: look.icon, tone: look.tone, state, running: state === "working" };
}

/** The day (YYYY-MM-DD) of a time in a zone; the browser's zone when tz is missing or unknown. */
export function dayKey(at: number, tz?: string): string {
  const d = new Date(at);
  try {
    const parts = new Intl.DateTimeFormat("en-CA", { timeZone: tz || undefined, year: "numeric", month: "2-digit", day: "2-digit" }).formatToParts(d);
    const get = (k: string) => parts.find((p) => p.type === k)?.value ?? "";
    return `${get("year")}-${get("month")}-${get("day")}`;
  } catch {
    return tz ? dayKey(at) : `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
  }
}

/** The date n days before a YYYY-MM-DD date. */
export function daysBefore(date: string, n: number): string {
  const [y, m, d] = date.split("-").map(Number);
  return new Date(Date.UTC(y, m - 1, d - n)).toISOString().slice(0, 10);
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
/** "Dec 4", with the year when it isn't today's. */
export function shortDate(date: string, today: string): string {
  const [y, m, d] = date.split("-").map(Number);
  return `${MONTHS[m - 1]} ${d}${date.slice(0, 4) !== today.slice(0, 4) ? `, ${y}` : ""}`;
}

/** A section's header: "Today", "Yesterday · Dec 4", then the date ("Dec 3"). */
export function dayHeader(date: string, today: string): string {
  if (date === today) return "Today";
  if (date === daysBefore(today, 1)) return `Yesterday · ${shortDate(date, today)}`;
  return shortDate(date, today);
}

export function matchesProject(t: RecapThread, project: string | undefined, names?: Record<string, string>): boolean {
  if (!project) return true;
  const want = project.trim().toLowerCase();
  return !!t.project && (t.project.toLowerCase() === want || names?.[t.project]?.toLowerCase() === want);
}

export function buildRecap(threads: RecapThread[], o: RecapOptions): RecapSection[] {
  const { now } = o;
  const today = o.today || dayKey(now, o.tz);
  const nDays = Math.max(1, Math.min(14, Math.floor(o.days ?? DEFAULT_DAYS)));
  const window = new Set(Array.from({ length: nDays }, (_, i) => daysBefore(today, i)));
  const showFinished = o.showFinished ?? true;
  const limit = Math.max(1, o.limit ?? DEFAULT_LIMIT);

  const needs: { t: RecapThread; s: RecapState }[] = [];
  const byDay = new Map<string, { t: RecapThread; s: RecapState }[]>();
  const seen = new Set<string>();
  for (const t of threads) {
    if (!t?.id || seen.has(t.id)) continue;
    seen.add(t.id);
    if (t.kind || t.name) continue; // managers, leads; a task's agents
    if (!matchesProject(t, o.project, o.projectNames)) continue;
    const s = recapState(t, now);
    const at = ms(t.updated) || ms(t.created);
    const day = at ? dayKey(at, o.tz) : today;
    if (NEEDS.includes(s) && (WAITING.has(s) || window.has(day))) { needs.push({ t, s }); continue; }
    if (!window.has(day)) continue;
    if (!showFinished && !AT_WORK.has(s)) continue;
    const list = byDay.get(day) ?? [];
    list.push({ t, s });
    byDay.set(day, list);
  }

  const newest = (a: { t: RecapThread }, b: { t: RecapThread }) => ms(b.t.updated) - ms(a.t.updated);
  const section = (id: string, header: string, items: { t: RecapThread }[]): RecapSection => {
    const all = items.map((x) => recapRow(x.t, now, o));
    const shown = o.expanded?.has(id) ? all : all.slice(0, limit);
    return { id, header, rows: shown, more: all.length - shown.length, total: all.length };
  };

  const out: RecapSection[] = [];
  if (needs.length) {
    needs.sort((a, b) => NEEDS.indexOf(a.s) - NEEDS.indexOf(b.s) || newest(a, b));
    out.push(section("needs", "Needs you", needs));
  }
  const rank = (s: RecapState) => (s === "working" ? 0 : s === "starting" ? 1 : 2);
  const todays = (byDay.get(today) ?? []).sort((a, b) => rank(a.s) - rank(b.s) || newest(a, b));
  out.push(section("today", "Today", todays)); // always there, so an empty day says so
  for (let i = 1; i < nDays; i++) {
    const date = daysBefore(today, i);
    const items = byDay.get(date);
    if (items?.length) out.push(section(`day:${date}`, dayHeader(date, today), items.sort(newest)));
  }
  return out;
}
