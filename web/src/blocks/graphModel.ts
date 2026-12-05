// The Graph block's model (blocks/tree.tsx draws it): any rows with an id and a parent become a
// tree, optionally grouped under a field (threads by project) and hung from one root node. Which
// fields mean what is the block's props, so the same view maps agents, projects, files, hosts or
// anything a data source holds. Pure, for tests; the terminal's twin is termui/blocks_graph.go.

import { agoText, field, statusTone } from "../data/eval";

export type TNode = {
  id: string; kind: "root" | "group" | "item"; title: string; sub: string; tone: string;
  working: boolean; key?: string; children: TNode[]; parent?: TNode;
  /** What a template slot sees as $item: the source row for an item; {id, title, subtitle, kind,
   *  working, count} for a group or the root. */
  row?: unknown;
};

export type GraphFields = {
  id?: string; parent?: string; title?: string; subtitle?: string; status?: string; time?: string;
  group?: string;
  /** Rows naming the groups: {id, name}. */
  groupLabels?: unknown;
  root?: string; rootSubtitle?: string;
};

const WORKING = new Set(["running", "working"]);
const str = (v: unknown) => (v === undefined || v === null ? "" : String(v));
const stamp = (v: unknown) => (typeof v === "number" ? v : Date.parse(str(v)) || 0);

/** The tree of rows. now is for "5m ago". */
export function graphModel(rows: unknown, f: GraphFields, now = Date.now()): TNode | null {
  if (!Array.isArray(rows)) return null;
  const F = { id: f.id || "id", parent: f.parent || "parent", title: f.title || "title", status: f.status || "status" };
  const items = rows.filter((r) => r && typeof r === "object" && str(field(r, F.id)) !== "");
  const byId = new Map(items.map((r) => [str(field(r, F.id)), r]));
  const kids = new Map<string, unknown[]>();
  for (const r of items) {
    const p = str(field(r, F.parent));
    if (p && byId.has(p) && p !== str(field(r, F.id))) (kids.get(p) ?? kids.set(p, []).get(p)!).push(r);
  }
  const recent = (a: unknown, b: unknown) => (f.time ? stamp(field(b, f.time)) - stamp(field(a, f.time)) : 0);
  const working = (r: unknown) => WORKING.has(str(field(r, F.status)));
  const seen = new Set<string>();
  const node = (r: unknown, parent?: TNode): TNode => {
    const id = str(field(r, F.id));
    seen.add(id);
    const status = str(field(r, F.status));
    const sub = [f.subtitle ? str(field(r, f.subtitle)) : status, f.time ? agoText(field(r, f.time), now) : ""].filter(Boolean).join(" · ");
    const n: TNode = { id, key: id, kind: "item", title: str(field(r, F.title)) || id, sub, tone: statusTone(status, field(r, "connected")), working: working(r), parent, children: [], row: r };
    n.children = (kids.get(id) ?? []).filter((c) => !seen.has(str(field(c, F.id)))).sort(recent).map((c) => node(c, n));
    return n;
  };
  const tops = items.filter((r) => { const p = str(field(r, F.parent)); return !p || !byId.has(p) || p === str(field(r, F.id)); }).sort(recent);
  const total = items.length, busy = items.filter(working).length;
  const root: TNode = { id: "\u0000root", kind: "root", title: f.root || "", sub: f.rootSubtitle ?? `${busy} of ${total} working`, tone: busy ? "accent" : "success", working: busy > 0, children: [] };
  if (f.group) {
    const names = new Map<string, string>();
    if (Array.isArray(f.groupLabels)) for (const g of f.groupLabels) names.set(str(field(g, "id")), str(field(g, "name")));
    const groups = new Map<string, unknown[]>();
    for (const r of tops) { const g = str(field(r, f.group)); (groups.get(g) ?? groups.set(g, []).get(g)!).push(r); }
    for (const [g, rs] of groups) {
      const gn: TNode = { id: "\u0000g:" + g, kind: "group", title: names.get(g) || g || "(none)", sub: "", tone: "muted", working: false, parent: root, children: [] };
      gn.children = rs.map((r) => node(r, gn));
      const all = (n: TNode): TNode[] => n.children.flatMap((c) => [c, ...all(c)]);
      const w = all(gn).filter((n) => n.working).length;
      gn.working = w > 0;
      gn.tone = w ? "accent" : "muted";
      gn.sub = `${w}/${all(gn).length} working`;
      gn.row = { id: g, title: gn.title, subtitle: gn.sub, kind: "group", working: gn.working, count: all(gn).length };
      root.children.push(gn);
    }
  } else root.children = tops.map((r) => node(r, root));
  root.row = { id: "root", title: root.title, subtitle: root.sub, kind: "root", working: root.working, count: total };
  return root;
}
