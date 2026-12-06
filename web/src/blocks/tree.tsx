// The Graph block, two looks over any rows with an id and a parent (blocks/graphModel.ts builds the
// tree; which fields mean what is the block's props). The map is a canvas: a tidy tree you can
// pan, pinch and zoom, the camera gliding to whatever you select, edges into working nodes
// flowing; it's a real ARIA tree (arrow keys walk it). The outline is the same tree as a compact,
// collapsible list. Selecting a node writes its id to a state path (/selection/thread by default),
// so agents map onto Chat and ThreadInfo, and anything else onto whatever reads that path.

import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type PointerEvent as RPE } from "react";
import { Tree, TreeItem, TreeItemContent, Button as AriaButton } from "react-aria-components";
import { useStateBinding } from "@json-render/react";
import { useTemplate } from "../render/slots";
import { itemProps, useItemEvents, type BlockEvents } from "../render/itemEvents";
import { Button, Empty, Row, Spinner } from "../ds/components";
import { Icon } from "../ds/icons";
import { motionOK } from "../ds/motion";
import { graphModel, type GraphFields, type TNode } from "./graphModel";

export type GraphProps = GraphFields & {
  nodes: unknown; look?: "map" | "outline"; selectPath?: string; label?: string; empty?: string; nodeWidth?: number; nodeHeight?: number;
  /** The element's events (registry.tsx): the item events (render/itemEvents.ts). */
  events?: GraphEvents;
};
export type GraphEvents = BlockEvents;

function useGraph(p: GraphProps) {
  const root = useMemo(() => graphModel(p.nodes, p), [p.nodes, p.id, p.parent, p.title, p.subtitle, p.status, p.time, p.group, p.groupLabels, p.root, p.rootSubtitle]); // eslint-disable-line react-hooks/exhaustive-deps
  const [sel, setSel] = useStateBinding<string | null>(p.selectPath || "/selection/thread");
  return { root, sel, setSel };
}

/** The Graph block: the map (default) or the outline. */
export function GraphBlock(p: GraphProps) {
  return p.look === "outline" ? <GraphOutline {...p} /> : <GraphMap {...p} />;
}

// ---------- layout ----------

const GX = 64, GY = 14;
type Placed = { n: TNode; x: number; y: number; depth: number; collapsed: boolean; hidden: number };

function layout(root: TNode, collapsed: Set<string>, CW: number, CH: number) {
  const out: Placed[] = [];
  const shown = !!root.title; // an untitled root isn't drawn: its children are the tops
  let row = 0;
  const count = (n: TNode): number => n.children.reduce((a, c) => a + 1 + count(c), 0);
  const walk = (n: TNode, depth: number): number => {
    const shut = collapsed.has(n.id) && n.children.length > 0;
    let y: number;
    if (!n.children.length || shut) { y = row * (CH + GY); row++; }
    else { const ys = n.children.map((c) => walk(c, depth + 1)); y = (ys[0] + ys[ys.length - 1]) / 2; }
    out.push({ n, x: depth * (CW + GX), y, depth, collapsed: shut, hidden: shut ? count(n) : 0 });
    return y;
  };
  walk(root, shown ? 0 : -1);
  const placed = shown ? out : out.filter((p) => p.n !== root);
  const W = Math.max(CW, ...placed.map((p) => p.x + CW)), H = Math.max(CH, row * (CH + GY) - GY);
  return { placed, W, H, at: new Map(placed.map((p) => [p.n.id, p])), shown };
}

// ---------- the map ----------

function GraphMap(props: GraphProps) {
  const { root, sel, setSel } = useGraph(props);
  const CW = props.nodeWidth ?? 232, CH = props.nodeHeight ?? 62;
  const nodeTpl = useTemplate("node"), groupTpl = useTemplate("group");
  const fireItem = useItemEvents(props.events);
  const fire = (name: string, n: TNode, e?: { pageX: number; pageY: number }) => fireItem(name as "select", n.row, e, { kind: n.kind });
  // A binding that prevents default takes a zoom or pinch over from the map's own.
  const ownZoom = !(props.events?.on("zoom").shouldPreventDefault || props.events?.on("pinch").shouldPreventDefault);
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set());
  const [focusId, setFocusId] = useState<string>("");
  const view = useRef<HTMLDivElement>(null);
  const [cam, setCam] = useState({ x: 40, y: 40, k: 1 });
  const [glide, setGlide] = useState(false);
  const drag = useRef<{ id: number; x: number; y: number; cx: number; cy: number; moved: boolean } | null>(null);
  const pinch = useRef(new Map<number, { x: number; y: number }>());
  const pinchStart = useRef<{ d: number; k: number } | null>(null);
  const fitted = useRef(false);

  const L = useMemo(() => (root ? layout(root, collapsed, CW, CH) : null), [root, collapsed, CW, CH]);

  const toCam = useCallback((x: number, y: number, k: number, animate = true) => {
    setGlide(animate && motionOK());
    setCam({ x, y, k: Math.min(1.6, Math.max(0.3, k)) });
  }, []);
  const centerOn = useCallback((id: string, k?: number) => {
    const p = L?.at.get(id), v = view.current;
    if (!p || !v) return;
    const kk = k ?? Math.max(cam.k, 0.8);
    toCam(v.clientWidth / 2 - (p.x + CW / 2) * kk, v.clientHeight / 2 - (p.y + CH / 2) * kk, kk);
  }, [L, cam.k, toCam]);
  const fit = useCallback(() => {
    const v = view.current;
    if (!L || !v) return;
    const k = Math.min(1, (v.clientWidth - 48) / L.W, (v.clientHeight - 48) / L.H);
    const kk = Math.max(0.3, k);
    toCam((v.clientWidth - L.W * kk) / 2, Math.max(24, (v.clientHeight - L.H * kk) / 2), kk);
  }, [L, toCam]);

  useLayoutEffect(() => { if (L && !fitted.current && view.current?.clientWidth) { fitted.current = true; fit(); } }, [L, fit]);
  // Follow the selection: the world moves so the selected card comes to the middle.
  useEffect(() => {
    if (!sel || !L) return;
    const hit = L.placed.find((p) => p.n.key === sel);
    if (hit) { setFocusId(hit.n.id); centerOn(hit.n.id); }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sel, !!L]);

  if (!root || !L) return <Row justify="center" style={{ padding: 32 }}><Spinner label="Loading" /></Row>;
  if (!L.placed.length) return <Empty>{props.empty ?? "Nothing to show yet."}</Empty>;
  const selNode = L.placed.find((p) => p.n.key && p.n.key === sel)?.n;
  const focus = L.at.has(focusId) ? focusId : L.placed[0].n.id;
  const lineage = new Set<string>();
  if (selNode) { for (let n: TNode | undefined = selNode; n; n = n.parent) lineage.add(n.id); const down = (n: TNode) => n.children.forEach((c) => { lineage.add(c.id); down(c); }); down(selNode); }

  const choose = (n: TNode) => { setFocusId(n.id); if (n.key) { setSel(n.key); fire("select", n); } else centerOn(n.id); };
  const toggle = (n: TNode) => setCollapsed((s) => { const t = new Set(s); if (t.has(n.id)) t.delete(n.id); else t.add(n.id); return t; });

  const onKey = (e: React.KeyboardEvent) => {
    const p = L.at.get(focus);
    if (!p) return;
    const n = p.n;
    const up = n.parent && L.at.has(n.parent.id) ? n.parent : undefined;
    const sibs = n.parent?.children ?? [n];
    const i = sibs.indexOf(n);
    let next: TNode | undefined;
    switch (e.key) {
      case "ArrowRight": if (p.collapsed) toggle(n); else next = n.children[0]; break;
      case "ArrowLeft": if (n.children.length && !p.collapsed && n.kind !== "root") toggle(n); else next = up; break;
      case "ArrowDown": next = sibs[i + 1]; break;
      case "ArrowUp": next = sibs[i - 1]; break;
      case "Home": next = L.placed[0].n; break;
      case "Enter": choose(n); fire("itemDoubleClick", n); break;
      case " ": choose(n); fire("itemPress", n); break;
      case "ContextMenu": fire("itemContextMenu", n); break;
      case "F10": if (!e.shiftKey || !fire("itemContextMenu", n)) return; break;
      case "+": case "=": if (ownZoom) toCam(cam.x, cam.y, cam.k * 1.2); else return; break;
      case "-": if (ownZoom) toCam(cam.x, cam.y, cam.k / 1.2); else return; break;
      case "0": if (ownZoom) fit(); else return; break;
      default: return;
    }
    e.preventDefault();
    if (next) { setFocusId(next.id); centerOn(next.id, cam.k); requestAnimationFrame(() => view.current?.querySelector<HTMLElement>(`[data-node="${CSS.escape(next!.id)}"]`)?.focus({ preventScroll: true })); }
  };

  const down = (e: RPE<HTMLDivElement>) => {
    pinch.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (pinch.current.size === 2) {
      const [a, b] = [...pinch.current.values()];
      pinchStart.current = { d: Math.hypot(a.x - b.x, a.y - b.y), k: cam.k };
      drag.current = null;
      return;
    }
    if ((e.target as HTMLElement).closest(".map-card, .map-controls, .map-mini")) return;
    drag.current = { id: e.pointerId, x: e.clientX, y: e.clientY, cx: cam.x, cy: cam.y, moved: false };
    e.currentTarget.setPointerCapture(e.pointerId);
  };
  const move = (e: RPE<HTMLDivElement>) => {
    if (pinch.current.has(e.pointerId)) pinch.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (pinch.current.size === 2 && pinchStart.current && ownZoom) {
      const [a, b] = [...pinch.current.values()];
      const r = view.current!.getBoundingClientRect();
      const mx = (a.x + b.x) / 2 - r.left, my = (a.y + b.y) / 2 - r.top;
      const k = Math.min(1.6, Math.max(0.3, pinchStart.current.k * (Math.hypot(a.x - b.x, a.y - b.y) / pinchStart.current.d)));
      setGlide(false);
      setCam((c) => ({ k, x: mx - ((mx - c.x) / c.k) * k, y: my - ((my - c.y) / c.k) * k }));
      return;
    }
    const d = drag.current;
    if (!d || d.id !== e.pointerId) return;
    if (Math.abs(e.clientX - d.x) + Math.abs(e.clientY - d.y) > 3) d.moved = true;
    setGlide(false);
    setCam((c) => ({ ...c, x: d.cx + e.clientX - d.x, y: d.cy + e.clientY - d.y }));
  };
  const up = (e: RPE<HTMLDivElement>) => { pinch.current.delete(e.pointerId); if (pinch.current.size < 2) pinchStart.current = null; if (drag.current?.id === e.pointerId) drag.current = null; };
  const wheel = (e: React.WheelEvent) => {
    const r = view.current!.getBoundingClientRect();
    setGlide(false);
    if (e.ctrlKey || e.metaKey) {
      if (!ownZoom) return;
      const mx = e.clientX - r.left, my = e.clientY - r.top;
      setCam((c) => { const k = Math.min(1.6, Math.max(0.3, c.k * Math.exp(-e.deltaY * 0.01))); return { k, x: mx - ((mx - c.x) / c.k) * k, y: my - ((my - c.y) / c.k) * k }; });
    } else setCam((c) => ({ ...c, x: c.x - e.deltaX, y: c.y - e.deltaY }));
  };

  const vw = view.current?.clientWidth ?? 0, vh = view.current?.clientHeight ?? 0;
  const ms = Math.min(160 / L.W, 100 / L.H);

  return (
    <div className="map" ref={view} onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={up} onWheel={wheel}>
      <div className="map-world" data-glide={glide || undefined} style={{ transform: `translate(${cam.x}px, ${cam.y}px) scale(${cam.k})`, width: L.W, height: L.H }}
        role="tree" aria-label={props.label || "Graph"} onKeyDown={onKey}>
        <svg className="map-edges" width={L.W} height={L.H} aria-hidden="true">
          {L.placed.filter((p) => p.n.parent && L.at.has(p.n.parent.id) && !L.at.get(p.n.parent.id)?.collapsed).map((p) => {
            const a = L.at.get(p.n.parent!.id)!;
            const x1 = a.x + CW, y1 = a.y + CH / 2, x2 = p.x, y2 = p.y + CH / 2, mx = (x1 + x2) / 2;
            const d = `M${x1},${y1}C${mx},${y1} ${mx},${y2} ${x2},${y2}`;
            const on = selNode ? lineage.has(p.n.id) && lineage.has(a.n.id) : false;
            return (
              <g key={p.n.id} data-dim={selNode && !on ? true : undefined}>
                <path d={d} className="map-edge" data-on={on || undefined} />
                {p.n.working && <path d={d} className="map-flow" />}
              </g>
            );
          })}
        </svg>
        {L.placed.map((p, idx) => {
          const n = p.n, sibs = n.parent?.children ?? [n];
          const dim = selNode && !lineage.has(n.id);
          return (
            <div key={n.id} data-node={n.id} className="map-card" data-kind={n.kind} data-tone={n.tone} data-working={n.working || undefined}
              data-selected={(n.key && n.key === sel) || undefined} data-dim={dim || undefined}
              role="treeitem" aria-level={p.depth + 1} aria-setsize={sibs.length} aria-posinset={sibs.indexOf(n) + 1}
              aria-expanded={n.children.length ? !p.collapsed : undefined} aria-selected={!!(n.key && n.key === sel)}
              aria-label={`${n.title}, ${n.sub}${p.hidden ? `, ${p.hidden} hidden` : ""}`}
              tabIndex={n.id === focus ? 0 : -1}
              style={{ transform: `translate(${p.x}px, ${p.y}px)`, ["--i" as string]: idx, width: CW, height: CH }}
              data-template={(n.kind === "item" ? nodeTpl : groupTpl) ? true : undefined}
              onFocus={() => setFocusId(n.id)}
              {...itemProps(fireItem, n.row, { kind: n.kind })}
              onClick={(e) => { if (e.detail > 1) return; choose(n); fire("itemPress", n, e); }}>
              {(() => {
                const tpl = n.kind === "item" ? nodeTpl : groupTpl;
                if (tpl) return <div className="map-slot">{tpl(n.row, idx, n.id)}</div>;
                return <>
                  <span className="map-dot" aria-hidden="true" />
                  <div className="map-text">
                    <div className="map-title">{n.kind === "root" && <Icon name="sparkle" width={14} height={14} />}{n.kind === "group" && <Icon name="folder" width={14} height={14} />}{n.title}</div>
                    <div className="map-sub">{n.sub}</div>
                  </div>
                </>;
              })()}
              {n.children.length > 0 && n.kind !== "root" && (
                <button type="button" className="map-fold" tabIndex={-1} aria-hidden="true" onClick={(e) => { e.stopPropagation(); toggle(n); }}>
                  {p.collapsed ? `+${p.hidden}` : "–"}
                </button>
              )}
            </div>
          );
        })}
      </div>

      <div className="map-controls" role="toolbar" aria-label="Map controls">
        <Button size="sm" variant="ghost" icon="plus" label="Zoom in" onPress={() => toCam(cam.x, cam.y, cam.k * 1.2)} />
        <Button size="sm" variant="ghost" label="Zoom out" onPress={() => toCam(cam.x, cam.y, cam.k / 1.2)}><span aria-hidden="true" style={{ fontWeight: 700 }}>–</span></Button>
        <Button size="sm" variant="ghost" icon="grid" label="Fit everything" onPress={fit} />
      </div>

      {L.W * cam.k > vw || L.H * cam.k > vh ? (
        <svg className="map-mini" width={L.W * ms + 8} height={L.H * ms + 8} aria-hidden="true"
          onPointerDown={(e) => { const r = e.currentTarget.getBoundingClientRect(); const wx = (e.clientX - r.left - 4) / ms, wy = (e.clientY - r.top - 4) / ms; toCam(vw / 2 - wx * cam.k, vh / 2 - wy * cam.k, cam.k); }}>
          {L.placed.map((p) => <rect key={p.n.id} x={4 + p.x * ms} y={4 + p.y * ms} width={Math.max(2, CW * ms)} height={Math.max(2, CH * ms)} rx={1} className="map-mini-node" data-tone={p.n.tone} />)}
          <rect x={4 + (-cam.x / cam.k) * ms} y={4 + (-cam.y / cam.k) * ms} width={(vw / cam.k) * ms} height={(vh / cam.k) * ms} className="map-mini-view" />
        </svg>
      ) : null}
    </div>
  );
}

// ---------- the outline ----------

function GraphOutline(props: GraphProps) {
  const { root, sel, setSel } = useGraph(props);
  const nodeTpl = useTemplate("node"), groupTpl = useTemplate("group");
  const fireItem = useItemEvents(props.events);
  const fire = (name: string, n: TNode, e?: { pageX: number; pageY: number }) => fireItem(name as "select", n.row, e, { kind: n.kind });
  if (!root) return <Row justify="center" style={{ padding: 32 }}><Spinner label="Loading" /></Row>;
  const tops = root.title ? [root] : root.children;
  if (!tops.length) return <Empty>{props.empty ?? "Nothing to show yet."}</Empty>;
  const item = (n: TNode) => (
    <TreeItem key={n.id} id={n.id} textValue={n.title} className="tree-item" hasChildItems={n.children.length > 0}>
      <TreeItemContent>
        {({ hasChildItems, isExpanded, level }) => (
          <div className="tree-row" data-tone={n.tone} style={{ paddingLeft: 4 + (level - 1) * 18 }}
            {...itemProps(fireItem, n.row, { kind: n.kind })}>
            {hasChildItems ? <AriaButton slot="chevron" className="tree-chevron" aria-label={isExpanded ? "Collapse" : "Expand"}><Icon name="chevronDown" width={14} height={14} style={{ transform: isExpanded ? "none" : "rotate(-90deg)" }} /></AriaButton> : <span className="tree-chevron" />}
            {(n.kind === "item" ? nodeTpl : groupTpl)
              ? <span className="tree-slot">{(n.kind === "item" ? nodeTpl : groupTpl)!(n.row, 0, n.id)}</span>
              : <>
                <span className="ds-dot" data-pulse={n.working || undefined} aria-hidden="true" />
                <span className="tree-title">{n.title}</span>
                <span className="tree-sub">{n.sub}</span>
              </>}
          </div>
        )}
      </TreeItemContent>
      {n.children.map(item)}
    </TreeItem>
  );
  const selectedKey = (() => { const f = (n: TNode): string | undefined => (n.key === sel ? n.id : n.children.map(f).find(Boolean)); return tops.map(f).find(Boolean); })();
  return (
    <div className="ds-scroll ds-fill" style={{ padding: 8 }}>
      <Tree aria-label={props.label || "Graph"} className="tree" selectionMode="single" defaultExpandedKeys={tops.flatMap((c) => [c.id, ...(root.title ? c.children.map((g) => g.id) : [])])}
        selectedKeys={selectedKey ? [selectedKey] : []}
        onSelectionChange={(keys) => {
          if (keys === "all") return;
          const id = [...keys][0];
          const find = (n: TNode): TNode | undefined => (n.id === id ? n : n.children.map(find).find(Boolean));
          const n = tops.map(find).find(Boolean);
          if (n?.key) { setSel(n.key); fire("select", n); }
        }}>
        {tops.map(item)}
      </Tree>
    </div>
  );
}
