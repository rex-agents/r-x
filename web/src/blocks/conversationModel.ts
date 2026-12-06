// The conversation's rules, pure (no React, no fetch): who said what, how a run of the agent's
// tool calls reads as ToolLines, where a day separator goes, which sources a turn used, what a
// checklist's rows are. conversation.tsx and conversationParts.tsx draw them; the terminal's
// twin is internal/rux/termui/blocks_conversation.go.

import type { ChatItem } from "../app/api";
import type { SignalStatus } from "../ds/signalsModel";

/** How a conversation is laid out (INVENTORY M1):
 *  - bubbles: iMessage (Messages): status avatars, tailed bubbles, yours in the accent
 *  - channel: Slack (Team): an avatar column, bold name + mono role + time, unbubbled text
 *  - byline: a dot + "Your agent · Just now" over a bordered bubble (the lead panel, AgentKit) */
export type Density = "bubbles" | "channel" | "byline";
export const DENSITIES = ["bubbles", "channel", "byline"] as const satisfies readonly Density[];

/** The composer's shapes (INVENTORY M2). */
export type ComposerVariant = "pill" | "boxed" | "inline" | "panel" | "compact" | "hero";
export const COMPOSER_VARIANTS = ["pill", "boxed", "inline", "panel", "compact", "hero"] as const satisfies readonly ComposerVariant[];

/** The header's shapes (INVENTORY M3). */
export type HeaderVariant = "centered" | "channel" | "project" | "inspector" | "lead";
export const HEADER_VARIANTS = ["centered", "channel", "project", "inspector", "lead"] as const satisfies readonly HeaderVariant[];

/** What an AttachmentCard can be. */
export type AttachmentKind = "pr" | "file" | "link" | "run" | "thread";
export const ATTACHMENT_KINDS = ["pr", "file", "link", "run", "thread"] as const satisfies readonly AttachmentKind[];

/** The ThreadInspector's parts, in their fixed order. */
export const INSPECTOR_SECTIONS = ["started", "plan", "latest", "details", "reply"] as const;
export type InspectorSection = (typeof INSPECTOR_SECTIONS)[number];

/** Each density's usual composer and header, when a block doesn't say. */
export const DENSITY_DEFAULTS: Record<Density, { composer: ComposerVariant; header: HeaderVariant }> = {
  bubbles: { composer: "pill", header: "centered" },
  channel: { composer: "boxed", header: "channel" },
  byline: { composer: "panel", header: "lead" },
};

// ---------- who speaks ----------

/** What the conversation knows of the agent it's with (a thread from GET /api/threads). */
export type Speaker = {
  id?: string; title?: string; name?: string; kind?: string; project?: string; projectName?: string;
  status?: string; parent?: string;
};

/** The agent's short name, the way the artboards write it in mono: "splitview" for "SplitView
 *  component", "tui-next" for "tui-next: component TUI", the project for a manager, "Your agent"
 *  for the lead. */
export function agentName(s: Speaker | undefined): string {
  if (!s) return "agent";
  if (s.kind === "lead") return "Your agent";
  if (s.kind === "manager") return s.projectName || s.project || shortName(s.title) || "manager";
  return s.name || shortName(s.title) || s.id || "agent";
}

function shortName(title: string | undefined): string {
  if (!title) return "";
  const head = title.split(/[:·—–]/)[0].trim();
  const word = (head.includes(" ") ? head.split(/\s+/)[0] : head).toLowerCase().replace(/[^a-z0-9._-]/g, "");
  return word.slice(0, 24);
}

/** The agent's role, in mono after its name in the channel layout: "lead", "project agent",
 *  "thread · r-x". */
export function agentRole(s: Speaker | undefined): string {
  if (!s) return "";
  if (s.kind === "lead") return "lead";
  if (s.kind === "manager") return "project agent";
  const where = s.projectName || s.project;
  return `${s.name ? "sub-agent" : "thread"}${where ? " · " + where : ""}`; // sub-agents are named by their task
}

// ---------- tool lines ----------

/** One tool call as the artboards draw it: "✓ read  ~/Developer/r-x/workspaces  6 files". */
export type ToolLine = {
  key: string;
  /** done ✓, running ⟳ (the live one at the end of a working turn), failed ✕. */
  state: "done" | "running" | "failed";
  verb: string;
  target: string;
};

const VERBS: [RegExp, string][] = [
  [/^read$|^view$|^cat$|read_file|^read_thread$/i, "read"],
  [/^write$|write_file|^create/i, "wrote"],
  [/^(multi)?edit$|notebookedit|str_replace|apply_patch/i, "edited"],
  [/^bash$|^shell$|^exec|^run/i, "ran"],
  [/^grep$|^glob$|^search|^find|^ls$|^list_files/i, "searched"],
  [/^webfetch$|^fetch|^http/i, "fetched"],
  [/^websearch$/i, "searched"],
  [/^task$|^start_thread$|^spawn|^agent$/i, "started"],
  [/^list_threads$|^list/i, "listed"],
  [/^todowrite$/i, "planned"],
];

/** The past-tense verb for a tool name ("Read" → "read", "Bash" → "ran"); MCP prefixes dropped. */
export function toolVerb(name: string): string {
  const n = name.replace(/^mcp__[\w-]+__/, "");
  for (const [re, v] of VERBS) if (re.test(n)) return v;
  return n.replace(/_/g, " ").toLowerCase().slice(0, 24);
}

/** A run of tool calls as ToolLines; the last is "running" while the turn is live. */
export function toolLines(items: { key: string; name: string; summary: string; error?: boolean }[], live: boolean): ToolLine[] {
  return items.map((t, i) => ({
    key: t.key,
    state: t.error ? "failed" : live && i === items.length - 1 ? "running" : "done",
    verb: toolVerb(t.name),
    target: t.summary && t.summary !== t.name ? t.summary : "",
  }));
}

/** "read, edited ×2, ran": what a folded run of tools did. */
export function toolSummary(lines: ToolLine[]): string {
  const counts = new Map<string, number>();
  for (const l of lines) counts.set(l.verb, (counts.get(l.verb) ?? 0) + 1);
  return [...counts].map(([v, n]) => (n > 1 ? `${v} ×${n}` : v)).join(", ");
}

// ---------- sources ----------

/** Where a turn's answer came from, as a source chip: a folder, a file or a service. */
export type Source = { kind: "folder" | "file" | "service"; label: string };

const SERVICE_OF = /^mcp__([a-z0-9-]+)__/i;
const PATHISH = /^(~|\.{0,2}\/|[\w.-]+\/)[\w./~@+*-]*$/;

/** The sources a run of tool calls touched, deduplicated, at most `max`: services from MCP tool
 *  names ("github"), files from read/write/edit targets, folders from searches. Commands aren't
 *  sources. */
export function sourcesOf(tools: { name: string; summary: string }[], max = 3): Source[] {
  const out: Source[] = [];
  const seen = new Set<string>();
  const add = (s: Source) => { const k = s.kind + ":" + s.label; if (!seen.has(k) && out.length < max) { seen.add(k); out.push(s); } };
  for (const t of tools) {
    const svc = SERVICE_OF.exec(t.name);
    if (svc) { add({ kind: "service", label: svc[1].toLowerCase() }); continue; }
    const v = toolVerb(t.name);
    const target = t.summary.trim();
    if (!PATHISH.test(target)) continue;
    if (v === "read" || v === "wrote" || v === "edited") add({ kind: "file", label: target });
    else if (v === "searched") add({ kind: "folder", label: target.replace(/\/[^/]*\*.*$/, "") || target });
  }
  return out;
}

// ---------- the stream ----------

/** One row of the drawn conversation. */
export type Row =
  | { kind: "day"; key: string; day: string; time: string }
  | { kind: "you"; key: string; item: Extract<ChatItem, { kind: "user" }> }
  /** The agent's turn: its text, attachments and tool runs, in order, with the sources it used. */
  | { kind: "agent"; key: string; ts: number; parts: AgentPart[]; sources: Source[]; live: boolean }
  | { kind: "note"; key: string; item: Extract<ChatItem, { kind: "note" }> }
  | { kind: "turn"; key: string; item: Extract<ChatItem, { kind: "turn" }> };

export type AgentPart =
  | { kind: "text"; key: string; text: string }
  | { kind: "tools"; key: string; lines: ToolLine[] }
  | { kind: "ui"; key: string; item: Extract<ChatItem, { kind: "ui" }> }
  | { kind: "asset"; key: string; item: Extract<ChatItem, { kind: "asset" }> };

/** A gap this long starts a new day separator even on the same day (iMessage does an hour). */
export const SEPARATOR_GAP_MS = 60 * 60_000;

/** The day word for a time: Today, Yesterday, a weekday this week, else a date. */
export function dayWord(ts: number, now: number): string {
  const d = new Date(ts), n = new Date(now);
  const startOf = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const days = Math.round((startOf(n) - startOf(d)) / 86_400_000);
  if (days <= 0) return "Today";
  if (days === 1) return "Yesterday";
  if (days < 7) return d.toLocaleDateString(undefined, { weekday: "long" });
  return d.toLocaleDateString(undefined, { month: "short", day: "numeric", ...(d.getFullYear() !== n.getFullYear() ? { year: "numeric" } : {}) });
}

export const clock = (ts: number) => new Date(ts).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });

/** Folds chat items into rows: a day separator before the first message and after an hour's
 *  quiet, your messages, and the agent's consecutive items gathered into one turn (text, tool
 *  runs, attachments) with the sources its tools used. `live` marks the last turn while the agent
 *  works. Turn results (cost/time) are kept only when `showTurns`. */
export function buildRows(items: ChatItem[], opts: { now: number; live: boolean; showTools: boolean; showTurns?: boolean; separators?: boolean }): Row[] {
  const rows: Row[] = [];
  let last = -Infinity;
  let agent: Extract<Row, { kind: "agent" }> | null = null;
  let tools: { name: string; summary: string }[] = [];
  const close = () => {
    if (!agent) return; // tools seen before the turn's first text carry into it
    agent.sources = sourcesOf(tools); agent = null; tools = [];
  };
  const sep = (ts: number, key: string) => {
    const newDay = new Date(ts).toDateString() !== new Date(last).toDateString();
    if (opts.separators !== false && (ts - last >= SEPARATOR_GAP_MS || newDay)) {
      close();
      rows.push({ kind: "day", key: "d" + key, day: dayWord(ts, opts.now), time: clock(ts) });
    }
    last = ts;
  };
  for (const it of items) {
    switch (it.kind) {
      case "user":
        sep(it.ts, it.key); close();
        rows.push({ kind: "you", key: it.key, item: it });
        break;
      case "assistant": case "tool": case "ui": case "asset": {
        if (it.kind === "tool" && !opts.showTools) { tools.push({ name: it.name, summary: it.summary }); break; }
        sep(it.ts, it.key);
        if (!agent) { agent = { kind: "agent", key: "a" + it.key, ts: it.ts, parts: [], sources: [], live: false }; rows.push(agent); }
        const a: Extract<Row, { kind: "agent" }> = agent;
        if (it.kind === "assistant") a.parts.push({ kind: "text", key: it.key, text: it.text });
        else if (it.kind === "tool") {
          tools.push({ name: it.name, summary: it.summary });
          const prev = a.parts[a.parts.length - 1];
          const line = { key: it.key, name: it.name, summary: it.summary, error: it.error };
          if (prev?.kind === "tools") prev.lines.push(toolLines([line], false)[0]);
          else a.parts.push({ kind: "tools", key: "g" + it.key, lines: toolLines([line], false) });
        } else if (it.kind === "ui") a.parts.push({ kind: "ui", key: it.key, item: it });
        else a.parts.push({ kind: "asset", key: it.key, item: it });
        break;
      }
      case "note":
        close();
        rows.push({ kind: "note", key: it.key, item: it });
        break;
      case "turn":
        close();
        if (opts.showTurns) rows.push({ kind: "turn", key: it.key, item: it });
        break;
    }
  }
  close();
  // The live turn: the last agent row (if nothing of yours came after it), its last tool running.
  const tail = rows[rows.length - 1];
  if (opts.live && tail?.kind === "agent") {
    tail.live = true;
    const p = tail.parts[tail.parts.length - 1];
    if (p?.kind === "tools") p.lines[p.lines.length - 1] = { ...p.lines[p.lines.length - 1], state: p.lines[p.lines.length - 1].state === "failed" ? "failed" : "running" };
  }
  return rows;
}

/** What the WorkingLine says: the thread's step, made readable ("Bash npm test" → "Running npm
 *  test…"), or a tool's description when the step is one, or "Working…". */
export function workingText(step: string | undefined, fallback = "Working…"): string {
  const s = (step ?? "").trim();
  if (!s) return fallback;
  if (/…$/.test(s)) return s;
  const m = /^(\w+)\s+(.+)$/.exec(s);
  if (m) {
    const verb = toolVerb(m[1]);
    const ing: Record<string, string> = { read: "Reading", wrote: "Writing", edited: "Editing", ran: "Running", searched: "Searching", fetched: "Fetching", started: "Starting", listed: "Listing" };
    if (ing[verb]) return `${ing[verb]} ${m[2]}…`;
  }
  return s + "…";
}

// ---------- checklists ----------

export type CheckState = "done" | "active" | "pending" | "failed";
export const CHECK_STATES = ["done", "active", "pending", "failed"] as const satisfies readonly CheckState[];
export type CheckItem = { label: string; state: CheckState; owner?: string; detail?: string };

/** Markdown task-list lines ("- [ ] …", "- [x] …", "* [~] …" for in progress) as checklist
 *  rows; other lines are ignored. */
export function parseChecklist(md: string): CheckItem[] {
  const out: CheckItem[] = [];
  for (const line of md.split("\n")) {
    const m = /^\s*(?:[-*+]|\d+[.)])\s+\[([ xX~!>-])\]\s+(.+?)\s*$/.exec(line);
    if (!m) continue;
    const mark = m[1];
    const state: CheckState = mark === "x" || mark === "X" ? "done" : mark === "~" || mark === ">" ? "active" : mark === "!" ? "failed" : "pending";
    let label = m[2], owner: string | undefined;
    const o = /\s+@([\w.-]+)$/.exec(label);
    if (o) { owner = o[1]; label = label.slice(0, o.index); }
    out.push({ label, state, ...(owner ? { owner } : {}) });
  }
  return out;
}

/** The status an agent's row in a plan takes from a raw thread status. */
export function checkStateOf(status: string | undefined): CheckState {
  switch ((status ?? "").toLowerCase()) {
    case "done": case "archived": case "merged": case "completed": return "done";
    case "failed": case "lost": case "error": return "failed";
    case "running": case "working": return "active";
  }
  return "pending";
}

/** A thread's plan from what the API has: its sub-agents (one row each, by status), else its
 *  current step as the one active row. Empty when there's nothing to show (the API has no plan
 *  steps yet; INVENTORY §3.11). */
export function planOf(t: { status?: string; step?: string; agents?: { name?: string; title?: string; status?: string; step?: string }[]; subagents?: { name?: string; status?: string }[] } | undefined): CheckItem[] {
  if (!t) return [];
  const agents: { name?: string; title?: string; status?: string; step?: string }[] = t.agents?.length ? t.agents : t.subagents ?? [];
  if (agents.length) return agents.map((a) => ({ label: a.name || a.title || "agent", state: checkStateOf(a.status), ...(a.step ? { detail: workingText(a.step, "").replace(/…$/, "") } : {}) }));
  if (t.step) return [{ label: workingText(t.step, "").replace(/…$/, ""), state: checkStateOf(t.status) === "done" ? "done" : "active" }];
  return [];
}

/** "2 of 4 done". */
export function checklistSummary(items: CheckItem[]): string {
  const done = items.filter((i) => i.state === "done").length;
  return `${done} of ${items.length} done`;
}

// ---------- header chips ----------

export type HeaderThread = Speaker & {
  repo?: string; branch?: string; guest?: string; model?: string; cost?: number; step?: string;
  task_pr?: { pr?: number; url?: string; repo?: string } | null;
};

/** The chips under a thread's header, from the thread: its folder (project dir, else the repo
 *  name), its PR on github, its branch and guest, its model and spend. */
export function headerChips(t: HeaderThread | undefined, dir?: string, money?: (n?: number) => string): { kind: "folder" | "file" | "service" | "plain"; label: string; health?: "ok" | "needs" | "off" }[] {
  if (!t) return [];
  const out: { kind: "folder" | "file" | "service" | "plain"; label: string; health?: "ok" | "needs" | "off" }[] = [];
  const repoName = t.repo ? t.repo.replace(/\.git$/, "").split("/").pop() : undefined;
  if (dir || repoName) out.push({ kind: "folder", label: dir || `~/${repoName}`, health: "ok" });
  if (t.task_pr?.pr) out.push({ kind: "service", label: `github · PR #${t.task_pr.pr}`, health: "ok" });
  if (t.branch) out.push({ kind: "folder", label: t.guest ? `${t.branch} · guest ${t.guest}` : t.branch });
  const spend = t.cost ? (money ? money(t.cost) : `$${t.cost.toFixed(2)}`) : "";
  if (t.model || spend) out.push({ kind: "plain", label: [t.model, spend].filter(Boolean).join(" · ") });
  return out;
}

/** The status shape a header or avatar shows for a thread's raw status. */
export function shapeOf(status: string | undefined, fallback: SignalStatus = "idle"): SignalStatus {
  switch ((status ?? "").toLowerCase()) {
    case "running": case "working": return "working";
    case "starting": case "provisioning": return "provisioning";
    case "waiting": case "needs_input": return "waiting";
    case "failed": case "lost": return "failed";
    case "done": case "archived": return "done";
    case "idle": case "asleep": return "idle";
  }
  return fallback;
}

// ---------- what a conversation's slots see as $item ----------
// The terminal builds the same shapes (internal/rux/termui/blocks_conversation.go, convItems).

/** A message, for the message template: yours or the agent's turn. text is the turn's text parts
 *  joined; tools and sources are its tool lines and the chips under it. */
export type MessageItem = {
  key: string; from: "you" | "agent"; name: string; role: string; text: string; ts: number; time: string;
  pending: boolean; live: boolean; sources: Source[]; tools: { verb: string; target: string; state: ToolLine["state"] }[];
  files: { name: string; url?: string }[];
};

/** The $item a message template draws: a "you" or "agent" row as a plain object. */
export function messageItem(r: Extract<Row, { kind: "you" | "agent" }>, speaker: Speaker | undefined): MessageItem {
  if (r.kind === "you") {
    const it = r.item;
    return {
      key: r.key, from: "you", name: "You", role: "you", text: it.text, ts: it.ts, time: clock(it.ts), pending: !!it.pending, live: false,
      sources: [], tools: [], files: (it.files ?? []).map((f) => (f.url ? { name: f.name, url: f.url } : { name: f.name })),
    };
  }
  const text = r.parts.flatMap((p) => (p.kind === "text" ? [p.text] : [])).join("\n\n");
  const tools = r.parts.flatMap((p) => (p.kind === "tools" ? p.lines.map((l) => ({ verb: l.verb, target: l.target, state: l.state })) : []));
  return {
    key: r.key, from: "agent", name: agentName(speaker), role: agentRole(speaker), text, ts: r.ts, time: clock(r.ts), pending: false, live: r.live,
    sources: r.sources, tools, files: [],
  };
}

/** A thing the agent sent, for the attachment template: a PR or agent link it drew (kind pr or
 *  thread), or a file it shared (image, video or file). */
export type AttachmentItem = { key: string; kind: string; title: string; url: string; name: string; mime: string };

const ATTACH_KIND: Record<string, string> = { PullRequest: "pr", AgentLink: "thread" };

export function attachmentItem(p: Extract<AgentPart, { kind: "ui" | "asset" }>): AttachmentItem {
  if (p.kind === "asset") {
    const it = p.item;
    const kind = it.inline && it.mime?.startsWith("image/") ? "image" : it.inline && it.mime?.startsWith("video/") ? "video" : "file";
    return { key: p.key, kind, title: it.caption || it.name, url: it.url ?? "", name: it.name, mime: it.mime ?? "" };
  }
  const els = p.item.spec?.elements ?? {};
  const root = els[p.item.spec?.root as string];
  const props = (root?.props ?? {}) as Record<string, unknown>;
  const str = (v: unknown) => (typeof v === "string" ? v : "");
  return {
    key: p.key, kind: ATTACH_KIND[root?.type ?? ""] ?? "ui", title: p.item.title || str(props.title) || str(props.label) || root?.type || "",
    url: str(props.url) || str(props.href), name: "", mime: "",
  };
}
