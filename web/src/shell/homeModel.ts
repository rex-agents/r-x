// The homescreen's pure logic: the @workspace autocomplete (what's being typed, what matches,
// the keyboard), the ideas you can scroll and how they fade, and the line under "Your agent".
// No React and no DOM, so it's unit tested (homeModel.test.ts).

/** A workspace as the autocomplete shows it. */
export type HomeWorkspace = { id: string; name: string; glyph: string; desc: string };

/** Two letters for a workspace tile: initials of a multi-word name ("Living Room" LR), else the
 *  first letter and the next consonant ("Messages" MS, "Code" CD). */
export function glyphOf(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean);
  if (!words.length) return "··";
  if (words.length > 1) return (words[0][0] + words[1][0]).toUpperCase();
  const w = words[0];
  const next = [...w.slice(1)].find((c) => /[bcdfghjklmnpqrstvwxz]/i.test(c)) ?? w[1] ?? "";
  return (w[0] + next).toUpperCase();
}

/** The @query being typed at the end of the composer, or null when there isn't one.
 *  "@co" and "fix it @co" open the autocomplete; "a@b" (an email) doesn't. */
export function atQuery(value: string): string | null {
  const m = value.match(/(^|\s)@(\S*)$/);
  return m ? m[2] : null;
}

/** The composer's text without the trailing @query (after a pick, or esc). */
export const dropAtQuery = (value: string) => value.replace(/(^|\s)@\S*$/, "$1");

export type WorkspaceMatch = HomeWorkspace & { pre: string; hit: string; post: string };

/** Workspaces whose name contains the query (case-insensitive), with the matched part split out
 *  for highlighting. Names that start with the query come first, then the rest in their order. */
export function matchWorkspaces(list: HomeWorkspace[], query: string): WorkspaceMatch[] {
  const q = query.toLowerCase();
  const hits = list
    .map((w, i) => ({ w, i, at: w.name.toLowerCase().indexOf(q) }))
    .filter((x) => x.at >= 0)
    .sort((a, b) => (a.at === 0 ? 0 : 1) - (b.at === 0 ? 0 : 1) || a.i - b.i);
  return hits.map(({ w, at }) => ({ ...w, pre: w.name.slice(0, at), hit: w.name.slice(at, at + q.length), post: w.name.slice(at + q.length) }));
}

/**
 * The autocomplete's keyboard. Rows are the matches plus "New workspace from DSL…" last, so
 * `count` is matches + 1. ↑↓ move (wrapping), ↵ or tab picks, esc closes. Returns null for keys
 * the composer should handle itself.
 */
export type AutoKeyAction = { kind: "move"; active: number } | { kind: "pick"; index: number } | { kind: "close" };
export function autocompleteKey(key: string, active: number, count: number): AutoKeyAction | null {
  if (count <= 0) return key === "Escape" ? { kind: "close" } : null;
  const a = Math.min(Math.max(active, 0), count - 1);
  switch (key) {
    case "ArrowDown": return { kind: "move", active: (a + 1) % count };
    case "ArrowUp": return { kind: "move", active: (a - 1 + count) % count };
    case "Home": return { kind: "move", active: 0 };
    case "End": return { kind: "move", active: count - 1 };
    case "Enter": case "Tab": return { kind: "pick", index: a };
    case "Escape": return { kind: "close" };
    default: return null;
  }
}

/** An idea on the homescreen: a prompt, sometimes aimed at a workspace, or a ready-made starter to apply. */
export type Idea = { text: string; ws?: string; starter?: string };

/** Ideas that suit any setup. */
const GENERAL: Idea[] = [
  { text: "How are things going across my projects?" },
  { text: "What changed in my folders today?" },
  { text: "Add a folder as a new project" },
  { text: "Connect an MCP server" },
  { text: "What’s running on my host?" },
  { text: "Make my workspace calmer: a light theme with bigger text" },
];

/** Ideas a workspace suggests by what's in it: the first block type found picks the idea. */
const BY_BLOCK: [string, (ws: string) => string][] = [
  ["CodeEditor", () => "Review the open pull requests"],
  ["Terminal", () => "Put a terminal under the editor"],
  ["Chat", () => "Catch me up on the latest conversation"],
  ["ThreadList", () => "Which threads finished overnight?"],
  ["Graph", () => "Who’s working on what right now?"],
  ["Gauge", () => "Is anything on the host running hot?"],
  ["Chart", () => "What were my agents busiest with this week?"],
  ["WorkspaceHistory", (ws) => `What changed in ${ws} this week?`],
];

/**
 * The ideas to scroll: what needs you first (threads waiting), then one per workspace from what
 * it holds (aimed at it), then general ones. No duplicates; at most `max`.
 */
export function homeIdeas(input: { workspaces: { name: string; blocks: string[] }[]; waiting: number }, max = 12): Idea[] {
  const out: Idea[] = [];
  if (input.waiting > 0) out.push({ text: input.waiting === 1 ? "Show the thread waiting on me" : `Show the ${input.waiting} threads waiting on me` });
  const general = [...GENERAL];
  for (const w of input.workspaces) {
    const rule = BY_BLOCK.find(([b]) => w.blocks.includes(b));
    if (rule) out.push({ text: rule[1](w.name), ws: w.name });
    // Interleave so the first screenful mixes both kinds.
    const g = general.shift();
    if (g) out.push(g);
  }
  out.push(...general);
  const seen = new Set<string>();
  return out.filter((i) => (seen.has(i.text) ? false : (seen.add(i.text), true))).slice(0, max);
}

/** Row height of the idea list, px. */
/**
 * The first run's ideas, before there's any workspace: setups to describe to the composer, then the
 * ready-made starters, for anyone who'd rather not use an agent (or has none).
 */
export function firstRunIdeas(suggestions: string[], starters: { id: string; name: string }[], canCompose: boolean): Idea[] {
  const pick = starters.map((s) => ({ text: `Start from the ${s.name} setup`, starter: s.id }));
  return canCompose ? [...suggestions.map((text) => ({ text })), ...pick] : pick;
}

export const IDEA_ROW = 50;

/**
 * How an idea looks at a scroll position: the one at the top is full size; those below shrink,
 * fade and (past the second) blur, like a wheel; those scrolled past fade out faster.
 */
export function ideaStyle(index: number, scrollTop: number): { scale: number; opacity: number; blur: number } {
  const d = (index * IDEA_ROW - scrollTop) / IDEA_ROW;
  let scale: number, opacity: number, blur: number;
  if (d >= 0) {
    scale = Math.max(0.3, 1 - 0.1 * d);
    opacity = Math.max(0, 1 - 0.15 * d);
    blur = Math.min(2.5, Math.max(0, d - 2) * 0.5);
  } else {
    scale = Math.max(0.3, 1 + 0.12 * d);
    opacity = Math.max(0, 1 + 1.6 * d);
    blur = Math.min(2.5, -d * 1.5);
  }
  return { scale, opacity, blur };
}

/** What the composer is doing, for the line under "Your agent". */
export type PresenceInput = {
  open: boolean; // the @autocomplete is showing
  text: string; // what's typed
  chip?: string; // the workspace picked
  awake: boolean; // today's lead is running
  projects: number;
  working: number;
  waiting: number;
  sent?: "sending" | "sent" | "error";
  /** The first run (or starting over): the composer designs a workspace instead of messaging the lead. */
  design?: { agent?: string; composing?: boolean; error?: boolean; noAgent?: boolean };
};

const plural = (n: number, one: string, many = one + "s") => `${n} ${n === 1 ? one : many}`;

/** The line under "Your agent": what it's doing, or listening to you while you type. */
export function presenceLine(p: PresenceInput): string {
  if (p.design) {
    const d = p.design;
    if (d.composing) return "Composing your workspace…";
    if (p.text.trim()) return "Listening…";
    if (d.error) return "That didn’t work · try again, or start from a setup";
    if (d.noAgent) return "No agent to design with · install Claude Code or Codex, or start from a setup";
    return `${d.agent ? `Ready · designing with ${d.agent}` : "Waking up…"} · describe the workspace you want`;
  }
  if (p.open) return "Listening · pick a workspace";
  if (p.sent === "sending") return "Sending…";
  if (p.text.trim()) return p.chip ? `Listening · in ${p.chip}` : "Listening…";
  if (p.sent === "sent") return "On it · it’ll answer in your conversation";
  if (p.sent === "error") return "Couldn’t reach your agent · try again";
  if (p.chip) return `Ready in ${p.chip}`;
  const parts = [plural(p.projects, "project")];
  if (p.working) parts.push(`${p.working} working`);
  if (p.waiting) parts.push(`${p.waiting} waiting for you`);
  return `${p.awake ? "Awake" : "Resting"} · ${parts.join(", ")}`;
}

/** The message the lead gets: the text, plus which workspace it's about when one is picked. */
export function leadMessage(text: string, workspace?: string): string {
  const t = text.trim();
  return workspace ? `${t}\n\n(About my “${workspace}” workspace.)` : t;
}
