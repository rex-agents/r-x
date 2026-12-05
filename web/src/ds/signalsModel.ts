// Signals, the pure part (signals.tsx draws them): the four agent levels, the six statuses and the
// one Decision treatment (docs/design/agentic-os-homescreen/Signals.dc.html). No React here, so
// it's unit-tested (signals.test.ts) and the terminal's port (internal/rux/termui/signals.go)
// can be checked against the same table.
//
// Levels: lead (filled mint dot, terminal ◉), manager (outlined tile per project, ◆), thread
// (its status dot, ●), sub-agent (hollow, ◦).
// Statuses: provisioning, working, idle, waiting (for you), failed, done. Never color alone: each
// has its own shape and word on screens and its own glyph in the terminal.
// Decision: "Decision · <source> · <age>", the question, options numbered 1-9, 0 declines.
// Options may open a PR; nothing ever merges from a decision.

export type AgentLevel = "lead" | "manager" | "thread" | "subagent";
export const AGENT_LEVELS = ["lead", "manager", "thread", "subagent"] as const satisfies readonly AgentLevel[];

export type SignalStatus = "provisioning" | "working" | "idle" | "waiting" | "failed" | "done";
export const SIGNAL_STATUSES = ["provisioning", "working", "idle", "waiting", "failed", "done"] as const satisfies readonly SignalStatus[];

/** The color role a signal draws in: a theme var (--agent, --needs, --danger, --muted). */
export type SignalTone = "agent" | "needs" | "danger" | "muted";

export const LEVEL_LOOK: Record<AgentLevel, { label: string; glyph: string; note: string }> = {
  lead: { label: "Lead", glyph: "◉", note: "all context" },
  manager: { label: "Manager", glyph: "◆", note: "one per project" },
  thread: { label: "Thread", glyph: "●", note: "a guest, a branch, a model and spend" },
  subagent: { label: "Sub-agent", glyph: "◦", note: "races on a task" },
};

export const STATUS_LOOK: Record<SignalStatus, { label: string; word: string; glyph: string; tone: SignalTone }> = {
  provisioning: { label: "Provisioning", word: "provisioning", glyph: "·", tone: "muted" },
  working: { label: "Working", word: "working", glyph: "●", tone: "agent" },
  idle: { label: "Idle", word: "idle", glyph: "○", tone: "muted" },
  waiting: { label: "Waiting for you", word: "waiting", glyph: "?", tone: "needs" },
  failed: { label: "Failed", word: "failed", glyph: "✕", tone: "danger" },
  done: { label: "Done", word: "done", glyph: "✓", tone: "muted" },
};

/** A thread as the API gives it (GET /api/threads, or the pack's summaries), as far as signals need. */
export type SignalThread = {
  status?: string; archived?: boolean; needs_input?: boolean; decision?: unknown;
  kind?: string; parent?: string; name?: string; title?: string; project?: string;
};

const PROVISIONING = new Set(["provisioning", "starting", "waking", "creating", "queued", "pending"]);
const WORKING = new Set(["running", "working", "native", "busy"]);
const WAITING = new Set(["waiting", "blocked"]);
const FAILED = new Set(["failed", "lost", "error"]);
const DONE = new Set(["done", "finished", "complete", "completed", "archived", "destroyed", "destroying", "removed", "stopped", "exited"]);

/** The status a thread shows. A decision or a question waiting outranks what the thread is doing:
 *  it can't go on without the person. Idle is a finished turn (asleep included); unknown is idle. */
export function threadStatus(t: SignalThread): SignalStatus {
  const s = (t.status ?? "").toLowerCase();
  if (t.archived || DONE.has(s)) return "done";
  if (t.decision || t.needs_input || WAITING.has(s)) return "waiting";
  if (FAILED.has(s)) return "failed";
  if (PROVISIONING.has(s)) return "provisioning";
  if (WORKING.has(s)) return "working";
  return "idle";
}

/** A thread's level: kind lead or manager, else a sub-agent when it was started by another
 *  thread (a parent, or a task's named agent), else a thread. */
export function threadLevel(t: SignalThread): AgentLevel {
  if (t.kind === "lead") return "lead";
  if (t.kind === "manager") return "manager";
  if (t.parent || t.name) return "subagent";
  return "thread";
}

/** The daily brief's states (blocks/recapModel.ts RecapState) as signal statuses. */
export function recapStatus(state: string): SignalStatus {
  switch (state) {
    case "decision": case "question": return "waiting";
    case "failed": return "failed";
    case "stuck": case "starting": return "provisioning";
    case "working": return "working";
    case "asleep": return "idle";
  }
  return "done";
}

/** A manager tile's two letters: "rox-macos" → "rm", "r-x" → "rx", "Home" → "ho". A domain drops
 *  its TLD, and a long one-word domain takes its first and middle letters (the run-together
 *  name's second part): "chrisdmacrae.com" → "cm". (termui.Monogram is the same rule.) */
export function monogram(name: string | undefined): string {
  const raw = (name ?? "").trim().toLowerCase();
  const words = raw.split(/[^a-z0-9]+/).filter(Boolean);
  const domain = /\.[a-z]{2,6}$/.test(raw) && words.length > 1;
  if (domain) words.pop();
  if (!words.length) return "··";
  if (words.length === 1) {
    const w = words[0];
    return domain && w.length >= 8 ? w[0] + w[Math.floor(w.length / 2)] : w.slice(0, 2);
  }
  return words[0][0] + words[1][0];
}

// ---------- Decision ----------

/** authapi.DecisionOption: one answer; action.type open_pr opens a PR (never merges). */
export type DecisionOptionData = {
  id: string; label: string; detail?: string; does?: string;
  action?: { type?: string } | null;
};
/** authapi.Decision: a question waiting for the person's answer (request_decision). */
export type DecisionData = {
  id: string; question: string; options: DecisionOptionData[]; default?: string; created?: string;
};

export type DecisionOptionView = {
  key: string;           // "1".."9"
  id: string; label: string; detail?: string;
  suggested: boolean;    // the option the asker suggests
  opensPR: boolean;
};
export type DecisionView = {
  header: string;        // "Decision · rox-macos manager · 3d"
  source?: string; age?: string;
  question: string;
  options: DecisionOptionView[];
  decline: { key: "0"; label: string };
  hidden: number;        // options past the ninth: they can't be numbered, so they don't show
};

export const DECISION_FOOTNOTE = "Options can open a PR. Nothing ever merges from a decision.";

/** "now", "5m", "3h", "3d", "2w": how long a decision has waited. */
export function shortAge(iso: string | number | undefined, now: number): string {
  const at = typeof iso === "number" ? iso : iso ? Date.parse(iso) : NaN;
  if (!Number.isFinite(at)) return "";
  const m = Math.floor(Math.max(0, now - at) / 60_000);
  if (m < 1) return "now";
  if (m < 60) return `${m}m`;
  if (m < 1440) return `${Math.floor(m / 60)}h`;
  if (m < 14 * 1440) return `${Math.floor(m / 1440)}d`;
  return `${Math.floor(m / (7 * 1440))}w`;
}

/** Where a decision comes from, as its header names it: "lead", "rox-macos manager", or the thread's title. */
export function decisionSource(t: SignalThread | undefined, projectNames?: Record<string, string>): string {
  if (!t) return "";
  const project = t.project ? (projectNames?.[t.project] ?? t.project) : "";
  if (t.kind === "lead") return "lead";
  if (t.kind === "manager") return project ? `${project} manager` : "manager";
  return (t.title ?? "").replace(/\s+/g, " ").trim() || project;
}

export function decisionView(d: DecisionData, o: { source?: string; age?: string; now?: number; declineLabel?: string } = {}): DecisionView {
  const age = o.age ?? (o.now !== undefined ? shortAge(d.created, o.now) : "");
  const source = o.source?.trim() || undefined;
  const options = (d.options ?? []).slice(0, 9).map((op, i) => ({
    key: String(i + 1), id: op.id, label: op.label, detail: op.detail || op.does || undefined,
    suggested: !!d.default && op.id === d.default,
    opensPR: op.action?.type === "open_pr",
  }));
  return {
    header: ["Decision", source, age || undefined].filter(Boolean).join(" · "),
    source, age: age || undefined,
    question: d.question,
    options,
    decline: { key: "0", label: o.declineLabel?.trim() || "Not now" },
    hidden: Math.max(0, (d.options?.length ?? 0) - 9),
  };
}

export type DecisionAnswer = { option: string; index: number } | { decline: true };

/** The answer a key gives: "1"-"9" picks that option (when there is one), "0" declines. */
export function decisionKey(key: string, v: Pick<DecisionView, "options">): DecisionAnswer | null {
  if (key === "0") return { decline: true };
  if (!/^[1-9]$/.test(key)) return null;
  const i = Number(key) - 1;
  const op = v.options[i];
  return op ? { option: op.id, index: i } : null;
}

/** The body of POST /api/threads/{id}/decision for an answer. */
export function decisionBody(decisionId: string, a: DecisionAnswer): { id: string; option?: string; decline?: boolean } {
  return "decline" in a ? { id: decisionId, decline: true } : { id: decisionId, option: a.option };
}

/** What a permission decision asks to run (the permission variant draws it above the options). */
export type PermissionAsk = {
  /** The tool, e.g. "proxmox.node.reboot". */
  tool: string;
  /** Its arguments, in order. */
  args?: { name: string; value: string }[];
  /** What it does, in plain words ("This restarts a machine on your network."). */
  risk?: string;
};

/** The permission variant's default options: 1 allow once, 2 always (0 is Deny). */
export const PERMISSION_OPTIONS = [{ id: "once", label: "Allow once" }, { id: "always", label: "Always allow" }];

/** The static decision a catalog Decision block's props describe, or null when it's live (a
 *  thread's). A permission with a tool may leave out the question ("<source> wants to call a
 *  tool") and the options (1 Allow once, 2 Always allow; 0 Deny). */
export function staticDecision(props: {
  question?: string | null; source?: string | null; variant?: string | null; tool?: string | null; risk?: string | null;
  args?: { name: string; value: string }[] | null; options?: { label: string; detail?: string | null }[] | null; declineLabel?: string | null;
}): { decision: DecisionData; labels: string[]; permission?: PermissionAsk; declineLabel?: string } | null {
  const permission = props.variant === "permission" && props.tool
    ? { tool: props.tool, risk: props.risk ?? undefined, args: (props.args ?? []).map((a) => ({ name: a.name, value: a.value })) }
    : undefined;
  const question = props.question || (permission ? `${props.source || "An agent"} wants to call a tool` : "");
  if (!question) return null;
  const given = props.options ?? [];
  const opts = given.length ? given.map((o) => ({ label: o.label, detail: o.detail ?? undefined })) : permission ? PERMISSION_OPTIONS.map((o) => ({ label: o.label, detail: undefined })) : [];
  return {
    decision: { id: "static", question, options: opts.map((o, i) => ({ id: String(i + 1), label: o.label, detail: o.detail })) },
    labels: opts.map((o) => o.label),
    permission,
    declineLabel: props.declineLabel || (props.variant === "permission" ? "Deny" : undefined),
  };
}

/** The decision a live Decision block shows: the given thread's, the selected one's, or with
 *  "next" the oldest decision waiting anywhere (answer it and the next one shows). */
export function pickDecisionThread<T extends SignalThread & { id: string; decision?: DecisionData | null }>(
  threads: T[] | undefined, which: string | undefined, selected: string | null | undefined,
): T | undefined {
  const all = (threads ?? []).filter((t) => t.decision && !t.archived);
  if (which === "next") {
    const at = (t: T) => { const x = Date.parse(t.decision?.created ?? ""); return Number.isFinite(x) ? x : Infinity; };
    return [...all].sort((a, b) => at(a) - at(b))[0];
  }
  const id = !which || which === "selected" ? selected : which;
  return id ? all.find((t) => t.id === id) : undefined;
}
