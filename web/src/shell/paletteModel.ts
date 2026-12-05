// The ⌘K palette's rows (INVENTORY.md S3; the Lead artboard's palette, TUIKit 04). Pure, so it's
// tested (paletteModel.test.ts); CommandBar.tsx draws it.
//
// Sections, in order:
//   Ask           with a query: "Ask your agent: “…”" (the lead), then "Design: “…”" (the composer)
//   From your sources  projects (folders) whose name or path matches the query
//   Your agent    (not rows) the lead's last message, when there's no query
//   Go to         the void (⌘⇧H), then each workspace ("you're here" on the current one)
//   Needs you     decisions waiting and failed threads
//   Commands      everything else the shell can do (add a block, themes, undo…), only with a query
// The rows are one list for the arrow keys: ↑↓ move, ↵ runs the active row, ⌃↵ asks the lead.

export type PaletteKind = "ask" | "design" | "source" | "void" | "workspace" | "needs" | "command";

export type PaletteRow = {
  id: string;
  kind: PaletteKind;
  label: string;
  /** The muted line under it (a path, a workspace's panels, what a thread needs). */
  sub?: string;
  /** Right-aligned text: a verb ("open"), "you're here", a shortcut ("⌘⇧H"). */
  trail?: string;
  /** Mono letters for a workspace tile. */
  glyph?: string;
  /** needs: waiting or failed (the mark); command: its icon name. */
  status?: "waiting" | "failed";
  icon?: string;
  /** The trail is a key cap. */
  key?: boolean;
};

export type PaletteSection = { id: string; title?: string; rows: PaletteRow[] };

export type PaletteInput = {
  query: string;
  /** The lead can be asked (there's a lead, or one starts). */
  canAsk: boolean;
  /** The composer agent is connected (Design rows). */
  canDesign: boolean;
  workspaces: { id: string; name: string; glyph: string; sub?: string }[];
  here?: string;
  needs: { id: string; title: string; sub?: string; status: "waiting" | "failed" }[];
  sources: { id: string; name: string; where?: string }[];
  commands: { id: string; label: string; hint?: string; icon?: string }[];
  /** The void's shortcut, as shown ("⌘⇧H"). */
  voidKey: string;
};

/** Whether every word of the query is in the text (case-insensitive). */
export function matches(query: string, ...text: (string | undefined)[]): boolean {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return true;
  const hay = text.filter(Boolean).join(" ").toLowerCase();
  return words.every((w) => hay.includes(w));
}

export function paletteSections(i: PaletteInput): PaletteSection[] {
  const q = i.query.trim();
  const out: PaletteSection[] = [];
  if (q) {
    const ask: PaletteRow[] = [];
    if (i.canAsk) ask.push({ id: "ask", kind: "ask", label: `Ask your agent: “${q}”`, trail: "↵" });
    if (i.canDesign) ask.push({ id: "design", kind: "design", label: `Design: “${q}”`, sub: "the composer changes this workspace", icon: "sparkle" });
    if (ask.length) out.push({ id: "ask", rows: ask });
    const src = i.sources.filter((s) => matches(q, s.name, s.where)).slice(0, 4)
      .map<PaletteRow>((s) => ({ id: "src:" + s.id, kind: "source", label: s.name, sub: s.where, trail: "open" }));
    if (src.length) out.push({ id: "sources", title: "From your sources", rows: src });
  }
  const go: PaletteRow[] = [];
  if (matches(q, "the void", "home")) go.push({ id: "void", kind: "void", label: "The void", sub: "Home · just you and your agent", trail: i.voidKey, key: true });
  for (const w of i.workspaces) {
    if (!matches(q, w.name, w.sub)) continue;
    go.push({ id: "ws:" + w.id, kind: "workspace", label: w.name, sub: w.sub, glyph: w.glyph, trail: w.id === i.here ? "you’re here" : undefined });
  }
  if (go.length) out.push({ id: "goto", title: "Go to", rows: go });
  const needs = i.needs.filter((n) => matches(q, n.title, n.sub))
    .map<PaletteRow>((n) => ({ id: "need:" + n.id, kind: "needs", label: n.status === "waiting" ? `Decision: ${n.title}` : n.title, sub: n.sub, status: n.status }));
  if (needs.length) out.push({ id: "needs", title: "Needs you · decisions and failures", rows: needs });
  if (q) {
    const cmds = i.commands.filter((c) => matches(q, c.label, c.hint)).slice(0, 40)
      .map<PaletteRow>((c) => ({ id: "cmd:" + c.id, kind: "command", label: c.label, sub: c.hint, icon: c.icon }));
    if (cmds.length) out.push({ id: "commands", title: "Commands", rows: cmds });
  }
  return out;
}

/** Every row in order (what ↑↓ walk). */
export const paletteRows = (s: PaletteSection[]): PaletteRow[] => s.flatMap((x) => x.rows);

/** Moving the active row: wraps at both ends. */
export function moveActive(active: number, delta: number, count: number): number {
  if (count <= 0) return 0;
  return (active + delta + count) % count;
}
