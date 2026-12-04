// The agent tree, two ways. AgentMap is the canvas: the lead, its projects, their managers'
// threads and every worker under them, laid out as a tidy tree you can pan, pinch and zoom; the
// camera glides to whatever you select, and edges into working agents flow. It's a real ARIA tree
// (arrow keys walk it). ThreadTree is the same hierarchy as a compact outline.

import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type PointerEvent as RPE } from "react";
import { Tree, TreeItem, TreeItemContent, Button as AriaButton } from "react-aria-components";
import { useStateBinding } from "@json-render/react";
import { ago, money, statusLabel, threadTone, usePack, useProjects, useThreads, type Thread } from "../app/api";
import { Button, Empty, Row, Spinner, Switch } from "../ds/components";
import { Icon } from "../ds/icons";
import { motionOK } from "../ds/motion";

export type TNode = {
  id: string; kind: "lead" | "project" | "thread"; title: string; sub: string; tone: string;
  working: boolean; thread?: string; children: TNode[]; parent?: TNode; cost?: number; hidden?: number;
};

const isManager = (t: Thread) => t.kind === "manager" || / · manager$/.test(t.title ?? "");
const isWorking = (t: Thread) => t.status === "running" || t.status === "working";

export function useForest(showDone: boolean): TNode | null {
  const { data: threads } = useThreads();
  const { data: pack } = usePack();
  const { data: projects } = useProjects();
  return useMemo(() => {
    if (!threads) return null;
    const all = threads.filter((t) => t.status !== "destroyed" && (showDone || !t.archived));
    const byId = new Map(all.map((t) => [t.id, t]));
    const kids = new Map<string, Thread[]>();
    for (const t of all) if (t.parent && byId.has(t.parent)) (kids.get(t.parent) ?? kids.set(t.parent, []).get(t.parent)!).push(t);
    const node = (t: Thread, parent?: TNode): TNode => {
      const n: TNode = {
        id: t.id, kind: "thread", title: t.title || t.id, thread: t.id, tone: threadTone(t), working: isWorking(t), cost: t.cost, parent,
        sub: `${statusLabel(t)}${t.updated ? " · " + ago(t.updated) : ""}`, children: [],
      };
      n.children = (kids.get(t.id) ?? []).filter((c) => !isManager(c)).sort(byRecent).map((c) => node(c, n));
      return n;
    };
    const working = all.filter(isWorking).length;
    const root: TNode = { id: "lead", kind: "lead", title: pack?.leader ?? "rux", sub: `${working} of ${all.length} threads working`, tone: working ? "accent" : "success", working: working > 0, children: [] };
    const groups = new Map<string, Thread[]>();
    for (const t of all) {
      if (t.parent && byId.has(t.parent) && !isManager(byId.get(t.parent)!)) continue; // under its parent thread
      const p = t.project || "(no project)";
      (groups.get(p) ?? groups.set(p, []).get(p)!).push(t);
    }
    const name = (id: string) => projects?.find((p) => p.id === id)?.name ?? id;
    for (const [pid, ts] of [...groups].sort((a, b) => latest(b[1]) - latest(a[1]))) {
      const mgr = ts.find(isManager);
      const rest = ts.filter((t) => t !== mgr);
      const w = ts.filter(isWorking).length + rest.reduce((a, t) => a + (kids.get(t.id) ?? []).filter(isWorking).length, 0);
      const pn: TNode = {
        id: "p:" + pid, kind: "project", title: name(pid), thread: mgr?.id, parent: root,
        tone: mgr ? threadTone(mgr) : "muted", working: w > 0 || (mgr ? isWorking(mgr) : false),
        sub: `${mgr ? "manager " + statusLabel(mgr) : "no manager"} · ${w}/${rest.length} working`, children: [],
      };
      pn.children = rest.sort(byRecent).map((t) => node(t, pn));
      root.children.push(pn);
    }
    return root;
  }, [threads, pack, projects, showDone]);
}
const stamp = (t: Thread) => Date.parse(t.updated ?? "") || 0;
const byRecent = (a: Thread, b: Thread) => stamp(b) - stamp(a);
const latest = (ts: Thread[]) => Math.max(0, ...ts.map(stamp));

// ---------- layout ----------

const CW = 232, CH = 62, GX = 64, GY = 14;
type Placed = { n: TNode; x: number; y: number; depth: number; collapsed: boolean; hidden: number };

function layout(root: TNode, collapsed: Set<string>) {
  const out: Placed[] = [];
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
  walk(root, 0);
  const W = Math.max(...out.map((p) => p.x + CW)), H = Math.max(CH, row * (CH + GY) - GY);
  return { placed: out, W, H, at: new Map(out.map((p) => [p.n.id, p])) };
}

// ---------- the map ----------

export function AgentMap({ showFinished = false }: { showFinished?: boolean }) {
  const [showDone, setShowDone] = useState(showFinished);
  const root = useForest(showDone);
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set());
  const [sel, setSel] = useStateBinding<string | null>("/selection/thread");
  const [focusId, setFocusId] = useState<string>("lead");
  const view = useRef<HTMLDivElement>(null);
  const [cam, setCam] = useState({ x: 40, y: 40, k: 1 });
  const [glide, setGlide] = useState(false);
  const drag = useRef<{ id: number; x: number; y: number; cx: number; cy: number; moved: boolean } | null>(null);
  const pinch = useRef(new Map<number, { x: number; y: number }>());
  const pinchStart = useRef<{ d: number; k: number } | null>(null);
  const fitted = useRef(false);

  const L = useMemo(() => (root ? layout(root, collapsed) : null), [root, collapsed]);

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
    const hit = L.placed.find((p) => p.n.thread === sel);
    if (hit) { setFocusId(hit.n.id); centerOn(hit.n.id); }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sel, !!L]);

  if (!root || !L) return <Row justify="center" style={{ padding: 32 }}><Spinner label="Loading the agent tree" /></Row>;
  const selNode = L.placed.find((p) => p.n.thread && p.n.thread === sel)?.n;
  const lineage = new Set<string>();
  if (selNode) { for (let n: TNode | undefined = selNode; n; n = n.parent) lineage.add(n.id); const down = (n: TNode) => n.children.forEach((c) => { lineage.add(c.id); down(c); }); down(selNode); }

  const choose = (n: TNode) => { setFocusId(n.id); if (n.thread) setSel(n.thread); else centerOn(n.id); };
  const toggle = (n: TNode) => setCollapsed((s) => { const t = new Set(s); if (t.has(n.id)) t.delete(n.id); else t.add(n.id); return t; });

  const onKey = (e: React.KeyboardEvent) => {
    const p = L.at.get(focusId);
    if (!p) return;
    const n = p.n;
    const sibs = n.parent?.children ?? [n];
    const i = sibs.indexOf(n);
    let next: TNode | undefined;
    switch (e.key) {
      case "ArrowRight": if (p.collapsed) toggle(n); else next = n.children[0]; break;
      case "ArrowLeft": if (n.children.length && !p.collapsed && n.kind !== "lead") toggle(n); else next = n.parent; break;
      case "ArrowDown": next = sibs[i + 1]; break;
      case "ArrowUp": next = sibs[i - 1]; break;
      case "Home": next = root; break;
      case "Enter": case " ": choose(n); break;
      case "+": case "=": toCam(cam.x, cam.y, cam.k * 1.2); break;
      case "-": toCam(cam.x, cam.y, cam.k / 1.2); break;
      case "0": fit(); break;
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
    if (pinch.current.size === 2 && pinchStart.current) {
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
      const mx = e.clientX - r.left, my = e.clientY - r.top;
      setCam((c) => { const k = Math.min(1.6, Math.max(0.3, c.k * Math.exp(-e.deltaY * 0.01))); return { k, x: mx - ((mx - c.x) / c.k) * k, y: my - ((my - c.y) / c.k) * k }; });
    } else setCam((c) => ({ ...c, x: c.x - e.deltaX, y: c.y - e.deltaY }));
  };

  const vw = view.current?.clientWidth ?? 0, vh = view.current?.clientHeight ?? 0;
  const ms = Math.min(160 / L.W, 100 / L.H);

  return (
    <div className="map" ref={view} onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={up} onWheel={wheel}>
      <div className="map-world" data-glide={glide || undefined} style={{ transform: `translate(${cam.x}px, ${cam.y}px) scale(${cam.k})`, width: L.W, height: L.H }}
        role="tree" aria-label="Agent tree: the lead, projects, threads and their workers" onKeyDown={onKey}>
        <svg className="map-edges" width={L.W} height={L.H} aria-hidden="true">
          {L.placed.filter((p) => p.n.parent && !L.at.get(p.n.parent.id)?.collapsed).map((p) => {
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
              data-selected={(n.thread && n.thread === sel) || undefined} data-dim={dim || undefined}
              role="treeitem" aria-level={p.depth + 1} aria-setsize={sibs.length} aria-posinset={sibs.indexOf(n) + 1}
              aria-expanded={n.children.length ? !p.collapsed : undefined} aria-selected={!!(n.thread && n.thread === sel)}
              aria-label={`${n.title}, ${n.sub}${p.hidden ? `, ${p.hidden} hidden` : ""}`}
              tabIndex={n.id === focusId ? 0 : -1}
              style={{ transform: `translate(${p.x}px, ${p.y}px)`, ["--i" as string]: idx }}
              onFocus={() => setFocusId(n.id)}
              onClick={() => choose(n)}>
              <span className="map-dot" aria-hidden="true" />
              <div className="map-text">
                <div className="map-title">{n.kind === "lead" && <Icon name="sparkle" width={14} height={14} />}{n.kind === "project" && <Icon name="folder" width={14} height={14} />}{n.title}</div>
                <div className="map-sub">{n.sub}{n.cost ? ` · ${money(n.cost)}` : ""}</div>
              </div>
              {n.children.length > 0 && n.kind !== "lead" && (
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
        <Switch label="Finished" isSelected={showDone} onChange={setShowDone} />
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

export function ThreadTree({ showFinished = false }: { showFinished?: boolean }) {
  const root = useForest(showFinished);
  const [sel, setSel] = useStateBinding<string | null>("/selection/thread");
  if (!root) return <Row justify="center" style={{ padding: 32 }}><Spinner label="Loading threads" /></Row>;
  if (!root.children.length) return <Empty>No threads yet.</Empty>;
  const item = (n: TNode) => (
    <TreeItem key={n.id} id={n.id} textValue={n.title} className="tree-item" hasChildItems={n.children.length > 0}>
      <TreeItemContent>
        {({ hasChildItems, isExpanded, level }) => (
          <div className="tree-row" data-tone={n.tone} style={{ paddingLeft: 4 + (level - 1) * 18 }}>
            {hasChildItems ? <AriaButton slot="chevron" className="tree-chevron" aria-label={isExpanded ? "Collapse" : "Expand"}><Icon name="chevronDown" width={14} height={14} style={{ transform: isExpanded ? "none" : "rotate(-90deg)" }} /></AriaButton> : <span className="tree-chevron" />}
            <span className="ds-dot" data-pulse={n.working || undefined} aria-hidden="true" />
            <span className="tree-title">{n.title}</span>
            <span className="tree-sub">{n.sub}</span>
          </div>
        )}
      </TreeItemContent>
      {n.children.map(item)}
    </TreeItem>
  );
  const selectedKey = (() => { const f = (n: TNode): string | undefined => (n.thread === sel ? n.id : n.children.map(f).find(Boolean)); return root.children.map(f).find(Boolean); })();
  return (
    <div className="ds-scroll ds-fill" style={{ padding: 8 }}>
      <Tree aria-label="Threads by project" className="tree" selectionMode="single" defaultExpandedKeys={root.children.map((c) => c.id)}
        selectedKeys={selectedKey ? [selectedKey] : []}
        onSelectionChange={(keys) => {
          if (keys === "all") return;
          const id = [...keys][0];
          const find = (n: TNode): TNode | undefined => (n.id === id ? n : n.children.map(find).find(Boolean));
          const n = find(root);
          if (n?.thread) setSel(n.thread);
        }}>
        {root.children.map(item)}
      </Tree>
    </div>
  );
}
