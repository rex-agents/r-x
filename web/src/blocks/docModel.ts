// Pure logic for the documents-and-code blocks (doc.tsx, md.tsx, ide.tsx): a page's outline,
// frontmatter and blocks, its word count and title, which files a Document opens, the light
// syntax tokens of a code fence, which lines an agent changed, and applying a suggested edit.
// Kept apart so it tests without a DOM.

export type Heading = { level: number; text: string; index: number };

/** The page's headings (# to ####) outside code fences and frontmatter, in order; index counts every heading. */
export function outline(text: string): Heading[] {
  const out: Heading[] = [];
  let fence = false;
  const lines = text.replace(/\r\n/g, "\n").split("\n");
  for (const line of lines.slice(frontmatter(text).bodyStart)) {
    if (/^```/.test(line)) { fence = !fence; continue; }
    if (fence) continue;
    const m = /^(#{1,4})\s+(.*?)\s*#*\s*$/.exec(line);
    if (m && m[2]) out.push({ level: m[1].length, text: m[2].replace(/[*_`]|==/g, ""), index: out.length });
  }
  return out;
}

/** Words in the text, markdown markers, frontmatter and code fences' fence lines aside. */
export function wordCount(text: string): number {
  const words = frontmatter(text).body.replace(/^```.*$/gm, " ").replace(/[#>*_`[\]()|=-]+/g, " ").match(/[\p{L}\p{N}][\p{L}\p{N}'’.]*/gu);
  return words?.length ?? 0;
}

/** Files a Document shows as markdown; any other text file shows as plain text. */
export const isMarkdown = (path: string) => /\.(md|markdown|mdx|mdown)$/i.test(path);

/** Whether a Document takes a file the explorer opened: text it can show (not images, archives...). */
export function docTakes(path: string): boolean {
  return !/\.(png|jpe?g|gif|webp|avif|ico|pdf|zip|gz|tgz|tar|mp[34]|mov|wasm|woff2?|ttf|otf|bin|exe|dylib|so|o|a)$/i.test(path);
}

/** "docs/workspaces-dsl.md" -> "Workspaces dsl": the page title when the file has no # heading. */
export function titleFromPath(path: string): string {
  const base = path.slice(path.lastIndexOf("/") + 1).replace(/\.[^.]+$/, "").replace(/[-_]+/g, " ").trim();
  return base ? base[0].toUpperCase() + base.slice(1) : path;
}

/** The breadcrumb above a page's title: its folders, titled ("docs/hig/x.md" -> ["Docs", "Hig"]). */
export function crumbs(path: string): string[] {
  return path.split("/").slice(0, -1).filter((s) => s && s !== ".").map(titleFromPath);
}

// ---------- Frontmatter ----------

export type FrontValue = string | string[];
export type Front = {
  /** key → value, in file order. A `[a, b]` or `- a` list is an array. */
  fields: [string, FrontValue][];
  /** The first line after the frontmatter (0 without one). */
  bodyStart: number;
  /** The text after it. */
  body: string;
};

const unquote = (s: string) => s.trim().replace(/^(["'])(.*)\1$/, "$2");

/** A page's YAML frontmatter (`---` lines around `key: value`, `key: [a, b]`, `key:` + `- a`
 *  items). Only that flat subset: anything else ends it as text. */
export function frontmatter(text: string): Front {
  const lines = text.replace(/\r\n/g, "\n").split("\n");
  if (lines[0]?.trim() !== "---") return { fields: [], bodyStart: 0, body: text };
  const end = lines.findIndex((l, i) => i > 0 && /^(---|\.\.\.)\s*$/.test(l));
  if (end < 0) return { fields: [], bodyStart: 0, body: text };
  const fields: [string, FrontValue][] = [];
  for (const l of lines.slice(1, end)) {
    const item = /^\s+-\s+(.*)$/.exec(l);
    const last = fields[fields.length - 1];
    if (item && last) { last[1] = [...(Array.isArray(last[1]) ? last[1] : last[1] ? [last[1]] : []), unquote(item[1])]; continue; }
    const kv = /^([A-Za-z_][\w -]*):\s*(.*)$/.exec(l);
    if (!kv) continue;
    const v = kv[2].trim();
    const list = /^\[(.*)\]$/.exec(v);
    fields.push([kv[1].trim(), list ? list[1].split(",").map(unquote).filter(Boolean) : unquote(v)]);
  }
  let start = end + 1;
  while (start < lines.length && !lines[start].trim()) start++;
  return { fields, bodyStart: start, body: lines.slice(start).join("\n") };
}

/** One frontmatter field, as a string (lists joined with ", "). */
export function frontField(f: Front, ...keys: string[]): string | undefined {
  for (const k of keys) {
    const hit = f.fields.find(([n]) => n.toLowerCase() === k);
    if (hit) return Array.isArray(hit[1]) ? hit[1].join(", ") : hit[1] || undefined;
  }
  return undefined;
}

/** How a PropertiesCard draws a field: tags as pills, a project as its tile, agents with their
 *  marks, a file as a source chip, a link in the link color, anything else as text. */
export type PropKind = "text" | "tags" | "project" | "agents" | "file" | "link";
export function propKind(key: string, value: FrontValue): PropKind {
  const k = key.toLowerCase();
  if (k === "tags" || k === "tag" || k === "labels") return "tags";
  if (k === "project" || k === "maintainer") return "project";
  if (k === "agents" || k === "agent") return "agents";
  if (k === "file" || k === "path" || k === "source") return "file";
  if (typeof value === "string" && /^https?:\/\//.test(value)) return "link";
  return "text";
}

/** "lead: read + write" -> { name: "lead", detail: "read + write" }. */
export function agentGrant(s: string): { name: string; detail?: string } {
  const m = /^\s*@?([^:]+?)\s*:\s*(.+)$/.exec(s);
  return m ? { name: m[1], detail: m[2].trim() } : { name: s.trim().replace(/^@/, "") };
}

// ---------- Blocks (the writing editor edits one at a time) ----------

export type MdBlock = { start: number; end: number; src: string; kind: "heading" | "list" | "fence" | "quote" | "table" | "para" };

/** The page body's top-level blocks with their line ranges in the whole text (end exclusive):
 *  blank lines separate them, a fence is one block, a heading is its own. */
export function splitBlocks(text: string): MdBlock[] {
  const lines = text.replace(/\r\n/g, "\n").split("\n");
  const out: MdBlock[] = [];
  let i = frontmatter(text).bodyStart;
  const push = (start: number, end: number, kind: MdBlock["kind"]) => out.push({ start, end, src: lines.slice(start, end).join("\n"), kind });
  while (i < lines.length) {
    const l = lines[i];
    if (!l.trim()) { i++; continue; }
    const start = i;
    if (/^```/.test(l)) {
      i++;
      while (i < lines.length && !/^```/.test(lines[i])) i++;
      push(start, Math.min(i + 1, lines.length), "fence"); i++; continue;
    }
    if (/^#{1,6}\s/.test(l)) { push(start, i + 1, "heading"); i++; continue; }
    const kind: MdBlock["kind"] = /^\s*([-*+•]|\d+[.)])\s+/.test(l) ? "list" : /^>/.test(l) ? "quote" : /^\s*\|/.test(l) ? "table" : "para";
    while (i < lines.length && lines[i].trim() && !/^```/.test(lines[i]) && !(i > start && /^#{1,6}\s/.test(lines[i]))) i++;
    push(start, i, kind);
  }
  return out;
}

/** text with lines [start, end) replaced by src. */
export function replaceLines(text: string, start: number, end: number, src: string): string {
  const lines = text.replace(/\r\n/g, "\n").split("\n");
  lines.splice(start, end - start, ...src.split("\n"));
  return lines.join("\n");
}

const TASK = /^(\s*(?:[-*+]|\d+[.)])\s+)\[([ xX])\]/;

/** Ticks or unticks the task list item on line (0-based); text unchanged when it isn't one. */
export function toggleTask(text: string, line: number): string {
  const lines = text.replace(/\r\n/g, "\n").split("\n");
  const m = TASK.exec(lines[line] ?? "");
  if (!m) return text;
  lines[line] = lines[line].replace(TASK, `${m[1]}[${m[2] === " " ? "x" : " "}]`);
  return lines.join("\n");
}

/** Accepting a ghost-text completion: the suggestion continues the page where it ends. */
export function acceptGhost(text: string, ghost: string): string {
  const t = text.replace(/\s+$/, "");
  return t + (/^[\s,.;:!?)]/.test(ghost) ? "" : " ") + ghost.replace(/\s+$/, "") + "\n";
}

/** Which heading the reader is in: the last one whose top is at or above the reading line. */
export function activeHeading(tops: number[], line: number): number {
  let a = tops.length ? 0 : -1;
  tops.forEach((t, i) => { if (t <= line) a = i; });
  return a;
}

// ---------- Suggested edits ----------

/** text with before replaced by after (once): null when before isn't in it any more. */
export function applyEdit(text: string, before: string, after: string): string | null {
  if (!before) return null;
  const i = text.indexOf(before);
  if (i < 0) return null;
  return text.slice(0, i) + after + text.slice(i + before.length);
}

/** A suggested edit's diff lines: the old ones (−) then the new (+), common lines trimmed. */
export function editDiff(before: string, after: string): { sign: "-" | "+" | " "; text: string }[] {
  const a = before.split("\n"), b = after.split("\n");
  let p = 0;
  while (p < a.length && p < b.length && a[p] === b[p]) p++;
  let s = 0;
  while (s < a.length - p && s < b.length - p && a[a.length - 1 - s] === b[b.length - 1 - s]) s++;
  return [
    ...a.slice(0, p).map((text) => ({ sign: " " as const, text })),
    ...a.slice(p, a.length - s).map((text) => ({ sign: "-" as const, text })),
    ...b.slice(p, b.length - s).map((text) => ({ sign: "+" as const, text })),
    ...a.slice(a.length - s).map((text) => ({ sign: " " as const, text })),
  ];
}

// ---------- Agent presence in code ----------

/** The lines (1-based, in after) an agent changed: what differs once the common head and tail
 *  are set aside. Empty when nothing changed. */
export function changedLines(before: string, after: string): number[] {
  if (before === after) return [];
  const a = before.split("\n"), b = after.split("\n");
  let p = 0;
  while (p < a.length && p < b.length && a[p] === b[p]) p++;
  let s = 0;
  while (s < a.length - p && s < b.length - p && a[a.length - 1 - s] === b[b.length - 1 - s]) s++;
  const out: number[] = [];
  for (let i = p; i < b.length - s; i++) out.push(i + 1);
  if (!out.length) out.push(Math.min(p + 1, b.length)); // lines were only removed: mark where
  return out;
}

// ---------- Code tokens (md.tsx's numbered code blocks) ----------

/** A token's role, painted with the theme's --syn-<role>; plain text has none. */
export type SynRole = "keyword" | "string" | "number" | "function" | "type" | "property" | "tag" | "comment" | "punct";
export type Tok = { t: string; role?: SynRole };

const KEYWORDS = new Set((
  "import from export default function const let var return if else for while do switch case break continue new class extends " +
  "type interface enum async await yield try catch finally throw typeof instanceof in of as void delete this super null undefined " +
  "true false func package go defer chan map struct range select fallthrough goto def lambda pass with elif is not and or None True False " +
  "fn pub mut impl use mod match loop where trait self Self static public private protected readonly abstract implements"
).split(" "));
const HASH_COMMENT = new Set(["sh", "bash", "zsh", "shell", "py", "python", "yaml", "yml", "toml", "rb", "ruby", "make", "makefile", "dockerfile", "conf", "ini"]);

/** A line of code as tokens, for any C-like, shell, YAML or JSON code: good enough to read, not a
 *  parser. lang is the fence's info string. */
export function tokenize(line: string, lang = ""): Tok[] {
  const l = lang.toLowerCase();
  const hash = HASH_COMMENT.has(l);
  const json = l === "json" || l === "jsonc" || l === "json5";
  const re = new RegExp([
    hash ? "(#.*$)" : "(\\/\\/.*$|\\/\\*.*?\\*\\/)",
    "(\"(?:[^\"\\\\]|\\\\.)*\"|'(?:[^'\\\\]|\\\\.)*'|`[^`]*`)",
    "(<\\/?[A-Za-z][\\w.]*)",
    "(\\b\\d[\\d_.]*(?:e\\d+)?\\b)",
    "([A-Za-z_$][\\w$]*)",
    "([{}()\\[\\]:;,.=<>+\\-*/!?&|]+)",
  ].join("|"), "g");
  const out: Tok[] = [];
  let last = 0, m: RegExpExecArray | null;
  const push = (t: string, role?: SynRole) => {
    const prev = out[out.length - 1];
    if (prev && prev.role === role) prev.t += t; else out.push(role ? { t, role } : { t });
  };
  while ((m = re.exec(line))) {
    if (m.index > last) push(line.slice(last, m.index));
    const [tok] = m;
    if (m[1]) push(tok, "comment");
    else if (m[2]) push(tok, tok[0] === '"' && /^\s*:/.test(line.slice(re.lastIndex)) && (json || !/\?\s*$/.test(line.slice(0, m.index))) ? "property" : "string");
    else if (m[3]) push(tok, "tag");
    else if (m[4]) push(tok, "number");
    else if (m[5]) {
      if (KEYWORDS.has(tok)) push(tok, /^(true|false|null|undefined|None|True|False)$/.test(tok) ? "number" : "keyword");
      else if (/^[A-Z]/.test(tok)) push(tok, "type");
      else if (/^\s*\(/.test(line.slice(re.lastIndex))) push(tok, "function");
      else if (/^\s*:(?!:)/.test(line.slice(re.lastIndex)) && (l === "yaml" || l === "yml")) push(tok, "property");
      else push(tok);
    } else push(tok, "punct");
    last = re.lastIndex;
    if (tok === "") re.lastIndex++;
  }
  if (last < line.length) push(line.slice(last));
  return out;
}

// ---------- Run logs ----------

export type RunStepStatus = "done" | "running" | "failed" | "pending" | "waiting";
export type RunStep = { text: string; detail?: string; status: RunStepStatus };

/** "3 of 4 passed · 1 running": a run log's summary. */
export function runSummary(steps: RunStep[]): string {
  const n = (s: RunStepStatus) => steps.filter((x) => x.status === s).length;
  return [
    `${n("done")} of ${steps.length} passed`,
    n("failed") && `${n("failed")} failed`, n("running") && `${n("running")} running`, n("waiting") && `${n("waiting")} waiting`,
  ].filter(Boolean).join(" · ");
}
