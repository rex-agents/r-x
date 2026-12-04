// Turn a workspace's layout tree into dockview's serialized layout, so a whole agent-designed
// workspace loads in one fromJSON call with the right splits, sizes and tab groups.
import type { SerializedDockview } from "dockview-react";
import type { LayoutNode, WorkspaceDef } from "./setup";

type Split = Extract<LayoutNode, { split: string }>;
type GridObj = { type: "leaf" | "branch"; data: unknown; size?: number };

const W = 1200, H = 800;

/** Flatten splits nested in the same direction (dockview alternates direction by depth). */
function normalize(n: LayoutNode): LayoutNode {
  if (typeof n === "string" || "tabs" in n) return n;
  const kids: LayoutNode[] = [], sizes: number[] = [];
  const base = n.sizes && n.sizes.length === n.children.length ? n.sizes : n.children.map(() => 100 / n.children.length);
  const total = base.reduce((a, b) => a + b, 0) || 1;
  n.children.forEach((c0, i) => {
    const c = normalize(c0);
    const share = (base[i] / total) * 100;
    if (typeof c !== "string" && "split" in c && c.split === n.split) {
      const cs = c.sizes ?? c.children.map(() => 100 / c.children.length);
      const ct = cs.reduce((a, b) => a + b, 0) || 1;
      c.children.forEach((cc, j) => { kids.push(cc); sizes.push((cs[j] / ct) * share); });
    } else { kids.push(c); sizes.push(share); }
  });
  return kids.length === 1 ? kids[0] : { split: n.split, children: kids, sizes };
}

export function toDockview(ws: WorkspaceDef): SerializedDockview {
  let groupSeq = 0;
  const panels: SerializedDockview["panels"] = {};
  const leaf = (views: string[], size: number): GridObj => {
    for (const v of views) panels[v] = { id: v, contentComponent: "spec", title: ws.panels[v]?.title ?? v, params: { panelId: v, workspaceId: ws.id } };
    return { type: "leaf", data: { views, activeView: views[0], id: `g${++groupSeq}` }, size };
  };
  // `extent` is this node's length along its parent's split direction.
  const build = (n: LayoutNode, size: number, cross: number, along: "row" | "column"): GridObj => {
    if (typeof n === "string") return leaf([n], size);
    if ("tabs" in n) return leaf(n.tabs, size);
    const s = n as Split;
    // A split in the same direction as its parent can't be expressed at this depth; wrap it.
    const total = (s.sizes ?? []).reduce((a, b) => a + b, 0) || 100;
    const sizes = s.sizes && s.sizes.length === s.children.length ? s.sizes : s.children.map(() => total / s.children.length);
    const length = cross; // children lie along the cross axis of the parent
    const data = s.children.map((c, i) => build(c, (sizes[i] / total) * length, size, s.split));
    void along;
    return { type: "branch", data, size };
  };
  const root0 = normalize(ws.layout);
  let root: GridObj, orientation: "HORIZONTAL" | "VERTICAL";
  if (typeof root0 === "string" || "tabs" in root0) {
    orientation = "HORIZONTAL";
    root = { type: "branch", data: [build(root0, W, H, "row")], size: H };
  } else {
    orientation = root0.split === "row" ? "HORIZONTAL" : "VERTICAL";
    const total = (root0.sizes ?? []).reduce((a, b) => a + b, 0) || 100;
    const sizes = root0.sizes ?? root0.children.map(() => total / root0.children.length);
    const len = orientation === "HORIZONTAL" ? W : H, cross = orientation === "HORIZONTAL" ? H : W;
    root = { type: "branch", size: cross, data: root0.children.map((c, i) => build(c, (sizes[i] / total) * len, cross, root0.split)) };
  }
  return {
    grid: { root: root as SerializedDockview["grid"]["root"], width: W, height: H, orientation: orientation as SerializedDockview["grid"]["orientation"] },
    panels,
    activeGroup: "g1",
  };
}
