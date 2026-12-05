// SplitView: an Apple-style NavigationSplitView. A sidebar, the content and an optional
// inspector side by side, each with an optional header (title, actions, a collapse toggle,
// segmented tabs). The side panes resize by dragging, double-clicking (reset) or the keyboard on
// the divider (an ARIA window splitter) and collapse with an animated width; a collapsed pane's
// toggle moves into the content header so it stays reachable. In the compact size class (a phone,
// or a container 720 px or narrower) or below an explicit `stackBelow`, the panes become a
// navigation stack: the sidebar is the root list, the content pushes in with a back button (or a
// swipe from the left edge), and the inspector opens as a sheet with medium and large detents.
//
// The sidebar is the theme's sidebar region (data-region="sidebar", libraryTokens.ts): inside it
// the base roles are the region's, and a theme that seeds colors.sidebar (dusk's dark sidebar)
// paints it solid in that tone instead of the vibrancy material.
//
// State is controlled: `saved` and `onSave` carry sizes and collapsed panes, so the workspace can
// persist and sync them. Panes are SplitPane children that find their SplitView through context.
//
// A pane's header regions can be replaced (`parts`; the catalog SplitPane fills them from its
// slots, blocks/split.tsx): header (the whole bar, beside the system's back and collapse toggles,
// which always stay), leading, title, actions, accessory (the tab/segment area) and footer.

import {
  Children, createContext, useCallback, useContext, useEffect, useId, useLayoutEffect, useMemo, useRef, useState,
  type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent, type ReactNode,
} from "react";
import { Dialog, Heading as AriaHeading, Modal, ModalOverlay, Tab, TabList, TabPanel, Tabs as AriaTabs, type Key } from "react-aria-components";
import { Button, MenuButton, type MenuEntry } from "./components";
import { Icon } from "./icons";
import { useDevice } from "../app/device";
import { snapDetent, type Detent } from "./higModel";
import { sizeClassFor, useForcedSizeClass } from "./sizeClass";
import {
  dragTo, effectiveWidth, isEdgeStart, keyTo, mergeSaved, roomFor, shouldStack, sideSpec, swipeBackOutcome,
  type PaneRole, type SideRole, type SideSpec, type SplitSaved,
} from "./splitModel";
import "./splitview.css";

export type PaneAction = {
  icon: string; label: string;
  onPress?: () => void;
  menu?: (MenuEntry & { onAction: () => void })[];
};

export type SplitPaneProps = {
  role?: PaneRole; // defaults by position
  title?: string;
  actions?: PaneAction[];
  tabs?: string[];
  collapsible?: boolean;
  collapsed?: boolean; // initially
  width?: number; minWidth?: number; maxWidth?: number;
  padding?: number;
  /** Regions drawn instead of the defaults (undefined: the default). */
  parts?: PaneParts;
  children?: ReactNode;
};

export type PaneParts = { header?: ReactNode; leading?: ReactNode; title?: ReactNode; actions?: ReactNode; accessory?: ReactNode; footer?: ReactNode };

type PaneMeta = { title?: string; spec?: SideSpec; initiallyCollapsed: boolean; id: string };
type Drag = { role: SideRole; width: number; collapsed: boolean };

type Ctx = {
  stacked: boolean;
  panes: Partial<Record<PaneRole, PaneMeta>>;
  register: (role: PaneRole, meta: PaneMeta) => () => void;
  widthOf: (role: SideRole) => number;
  collapsedOf: (role: SideRole) => boolean;
  setCollapsed: (role: SideRole, collapsed: boolean) => void;
  dragging: Drag | null;
  startDrag: (role: SideRole, e: ReactPointerEvent<HTMLDivElement>) => void;
  onHandleKey: (role: SideRole, e: ReactKeyboardEvent<HTMLDivElement>) => void;
  reset: (role: SideRole) => void;
  room: (role: SideRole) => number;
  // Stack mode
  nav: "root" | "content";
  push: () => void;
  pop: () => void;
  sheetOpen: boolean;
  setSheetOpen: (open: boolean) => void;
  noteSidebarInteraction: () => void;
  swipe: number | null;
  onSwipeStart: (e: ReactPointerEvent<HTMLElement>) => void;
};

const SplitCtx = createContext<Ctx | null>(null);
/** A pane's position among the SplitView's children, for its default role. */
const SlotCtx = createContext<{ index: number; count: number }>({ index: 0, count: 1 });

/** 2 panes = sidebar, content; 3 = sidebar, content, inspector; 1 = content. */
export function defaultRole(index: number, count: number): PaneRole {
  if (count <= 1) return "content";
  return index === 0 ? "sidebar" : index === 1 ? "content" : "inspector";
}

const ROLE_NAMES: Record<PaneRole, string> = { sidebar: "sidebar", content: "content", inspector: "inspector" };

export function SplitView({ label, saved, onSave, contentMinWidth = 320, stackBelow, onSelectionSignal, children }: {
  label?: string;
  saved?: SplitSaved;
  /** Called with the next saved state and a label for the history ("Resized the sidebar"). */
  onSave?: (next: SplitSaved, label: string, opts: { coalesce: boolean }) => void;
  contentMinWidth?: number;
  /** Stack below this width (px; 0 = never). Unset: stack in the compact size class. */
  stackBelow?: number;
  /** Subscribe to app selection changes: in stack mode, picking something in the sidebar pushes the content. */
  onSelectionSignal?: (cb: () => void) => () => void;
  children?: ReactNode;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const [panes, setPanes] = useState<Partial<Record<PaneRole, PaneMeta>>>({});
  const [dragging, setDragging] = useState<Drag | null>(null);
  const [nav, setNav] = useState<"root" | "content">("root");
  const [sheetOpen, setSheetOpen] = useState(false);
  const lastSidebarInput = useRef(0);
  const savedRef = useRef(saved);
  savedRef.current = saved;

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    setWidth(el.getBoundingClientRect().width);
    const ro = new ResizeObserver(([e]) => setWidth(e.contentRect.width));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const forced = useForcedSizeClass();
  const { device } = useDevice();
  const stacked = shouldStack(width, stackBelow, (forced ?? sizeClassFor(width, device)) === "compact");
  const [swipe, setSwipe] = useState<number | null>(null); // edge swipe back: how far the content has moved

  const register = useCallback((role: PaneRole, meta: PaneMeta) => {
    setPanes((p) => (JSON.stringify(p[role]) === JSON.stringify(meta) ? p : { ...p, [role]: meta }));
    return () => setPanes((p) => { const { [role]: _gone, ...rest } = p; return rest; });
  }, []);

  const collapsedOf = useCallback((role: SideRole) => {
    const m = panes[role];
    if (!m?.spec) return false;
    if (dragging?.role === role) return dragging.collapsed;
    return savedRef.current?.[role]?.collapsed ?? m.initiallyCollapsed;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [panes, dragging, saved]);

  const room = useCallback((role: SideRole) => {
    const spec = panes[role]?.spec;
    if (!spec) return 0;
    const otherRole: SideRole = role === "sidebar" ? "inspector" : "sidebar";
    const os = panes[otherRole]?.spec;
    const otherCollapsed = os ? (savedRef.current?.[otherRole]?.collapsed ?? panes[otherRole]!.initiallyCollapsed) : true;
    const other = os && !otherCollapsed ? effectiveWidth(os, savedRef.current?.[otherRole]?.width, os.max) : 0;
    return roomFor(spec, width, other, contentMinWidth);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [panes, width, contentMinWidth, saved]);

  const widthOf = useCallback((role: SideRole) => {
    const spec = panes[role]?.spec;
    if (!spec) return 0;
    if (dragging?.role === role) return dragging.width;
    return effectiveWidth(spec, savedRef.current?.[role]?.width, room(role));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [panes, dragging, room, saved]);

  const save = useCallback((role: SideRole, change: { width?: number; collapsed?: boolean }, what: string, coalesce: boolean) => {
    const m = panes[role];
    if (!m?.spec || !onSave) return;
    const next = mergeSaved(savedRef.current, role, m.spec, change, m.initiallyCollapsed);
    onSave(next, what, { coalesce });
  }, [panes, onSave]);

  const nameOf = (role: SideRole) => (panes[role]?.title ? `${panes[role]!.title} ${ROLE_NAMES[role]}` : `the ${ROLE_NAMES[role]}`);

  const setCollapsed = useCallback((role: SideRole, collapsed: boolean) => {
    save(role, { collapsed }, `${collapsed ? "Collapsed" : "Showed"} ${nameOf(role)}`, false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [save, panes]);

  const startDrag = useCallback((role: SideRole, e: ReactPointerEvent<HTMLDivElement>) => {
    const spec = panes[role]?.spec;
    if (!spec || e.button !== 0) return;
    e.preventDefault();
    const handle = e.currentTarget;
    handle.setPointerCapture(e.pointerId);
    const startX = e.clientX;
    const wasCollapsed = collapsedOf(role);
    const startW = wasCollapsed ? 0 : widthOf(role);
    const r = room(role);
    let cur: Drag = { role, width: widthOf(role), collapsed: wasCollapsed };
    setDragging(cur);
    const move = (ev: PointerEvent) => {
      const dx = ev.clientX - startX;
      const out = dragTo(role, spec, startW, dx, r);
      // A collapsed pane only reopens once the drag pulls it past its minimum.
      if (wasCollapsed && (role === "sidebar" ? dx : -dx) < spec.min * 0.6) cur = { role, width: cur.width, collapsed: true };
      else cur = { role, width: out.collapsed ? cur.width : out.width, collapsed: out.collapsed };
      setDragging(cur);
    };
    const up = () => {
      handle.removeEventListener("pointermove", move);
      handle.removeEventListener("pointerup", up);
      handle.removeEventListener("pointercancel", up);
      setDragging(null);
      const changedCollapse = cur.collapsed !== wasCollapsed;
      save(role, cur.collapsed ? { collapsed: true } : { width: cur.width, collapsed: false },
        changedCollapse ? `${cur.collapsed ? "Collapsed" : "Showed"} ${nameOf(role)}` : `Resized ${nameOf(role)}`, !changedCollapse);
    };
    handle.addEventListener("pointermove", move);
    handle.addEventListener("pointerup", up);
    handle.addEventListener("pointercancel", up);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [panes, collapsedOf, widthOf, room, save]);

  const onHandleKey = useCallback((role: SideRole, e: ReactKeyboardEvent<HTMLDivElement>) => {
    const spec = panes[role]?.spec;
    if (!spec) return;
    const collapsed = collapsedOf(role);
    const out = keyTo(role, spec, widthOf(role), collapsed, e.key, e.shiftKey, room(role));
    if (!out) return;
    e.preventDefault();
    const changedCollapse = out.collapsed !== collapsed;
    save(role, out.collapsed ? { collapsed: true } : { width: out.width, collapsed: false },
      changedCollapse ? `${out.collapsed ? "Collapsed" : "Showed"} ${nameOf(role)}` : `Resized ${nameOf(role)}`, !changedCollapse);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [panes, collapsedOf, widthOf, room, save]);

  const reset = useCallback((role: SideRole) => {
    const spec = panes[role]?.spec;
    if (!spec) return;
    save(role, { width: spec.width, collapsed: false }, `Reset ${nameOf(role)}`, false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [panes, save]);

  // Stack mode: picking something in the sidebar (a selection change right after you touched it)
  // pushes the content, like a list in an iPhone app.
  useEffect(() => {
    if (!stacked || !onSelectionSignal || !panes.sidebar) return;
    return onSelectionSignal(() => {
      if (Date.now() - lastSidebarInput.current < 1200) setNav("content");
    });
  }, [stacked, onSelectionSignal, panes.sidebar]);
  useEffect(() => { if (!stacked) { setNav("root"); setSheetOpen(false); setSwipe(null); } }, [stacked]);

  // A touch that starts at the left edge while the content is pushed is ours: cancel the browser's
  // own edge gesture (history back), which would otherwise take it first.
  const canSwipe = stacked && !!panes.sidebar && nav === "content";
  useEffect(() => {
    const el = ref.current;
    if (!el || !canSwipe) return;
    const f = (e: TouchEvent) => {
      if (e.touches.length === 1 && isEdgeStart(e.touches[0].clientX, el.getBoundingClientRect().left)) e.preventDefault();
    };
    el.addEventListener("touchstart", f, { passive: false });
    return () => el.removeEventListener("touchstart", f);
  }, [canSwipe]);

  // Swipe from the left edge to go back (stack mode, content shown): the content follows the
  // finger over the list and either completes the pop or springs back.
  const onSwipeStart = useCallback((e: ReactPointerEvent<HTMLElement>) => {
    const el = ref.current;
    if (!el || e.pointerType === "mouse" || !e.isPrimary) return;
    const box = el.getBoundingClientRect();
    if (!isEdgeStart(e.clientX, box.left)) return;
    const target = e.currentTarget;
    const x0 = e.clientX, y0 = e.clientY;
    let last = { x: x0, t: performance.now() }, v = 0, dx = 0, live = false;
    const move = (ev: PointerEvent) => {
      if (ev.pointerId !== e.pointerId) return;
      const ddx = ev.clientX - x0, ddy = ev.clientY - y0;
      if (!live) {
        if (Math.abs(ddy) > 10 && Math.abs(ddy) > Math.abs(ddx)) return end(); // a vertical scroll
        if (ddx < 8) return;
        live = true;
        try { target.setPointerCapture(ev.pointerId); } catch { /* already released */ }
      }
      const now = performance.now();
      v = (ev.clientX - last.x) / Math.max(1, now - last.t);
      last = { x: ev.clientX, t: now };
      dx = Math.max(0, ddx);
      setSwipe(dx);
    };
    const up = () => {
      if (live && swipeBackOutcome(dx, box.width, v) === "back") setNav("root");
      end();
    };
    const end = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", end);
      setSwipe(null);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", end);
  }, []);

  const ctx = useMemo<Ctx>(() => ({
    stacked, panes, register, widthOf, collapsedOf, setCollapsed, dragging, startDrag, onHandleKey, reset, room,
    nav: panes.sidebar ? nav : "content",
    push: () => setNav("content"), pop: () => setNav("root"),
    sheetOpen, setSheetOpen,
    noteSidebarInteraction: () => { lastSidebarInput.current = Date.now(); },
    swipe, onSwipeStart,
  }), [stacked, panes, register, widthOf, collapsedOf, setCollapsed, dragging, startDrag, onHandleKey, reset, room, nav, sheetOpen, swipe, onSwipeStart]);

  return (
    <SplitCtx.Provider value={ctx}>
      <div ref={ref} className="ds-split" role="group" aria-label={label}
        data-stacked={stacked || undefined} data-swiping={swipe !== null || undefined} data-dragging={dragging ? dragging.role : undefined} data-measured={width > 0 || undefined}>
        {Children.toArray(children).map((ch, i, all) => <SlotCtx.Provider key={i} value={{ index: i, count: all.length }}>{ch}</SlotCtx.Provider>)}
      </div>
    </SplitCtx.Provider>
  );
}

/** The divider between a side pane and the content: a 1px line with a wider, invisible grip. */
function ResizeHandle({ role, paneId, label }: { role: SideRole; paneId: string; label: string }) {
  const c = useContext(SplitCtx)!;
  const spec = c.panes[role]?.spec;
  if (!spec) return null;
  const collapsed = c.collapsedOf(role);
  const w = c.widthOf(role);
  const hi = Math.min(spec.max, c.room(role));
  return (
    <div className="ds-split-handle" data-side={role} role="separator" aria-orientation="vertical"
      aria-label={`Resize ${label}`} aria-controls={paneId} tabIndex={0}
      aria-valuemin={spec.collapsible ? 0 : spec.min} aria-valuemax={hi} aria-valuenow={collapsed ? 0 : Math.round(w)}
      aria-valuetext={collapsed ? `${label} collapsed` : `${Math.round(w)} pixels`}
      data-active={c.dragging?.role === role || undefined}
      title="Drag to resize · double-click to reset"
      onPointerDown={(e) => c.startDrag(role, e)}
      onDoubleClick={() => c.reset(role)}
      onKeyDown={(e) => c.onHandleKey(role, e)} />
  );
}

function PaneHeader({ role, title, actions, tabs, collapsible, tabsLabel, parts = {} }: {
  role: PaneRole; title?: string; actions?: PaneAction[]; tabs?: string[]; collapsible: boolean; tabsLabel: string; parts?: PaneParts;
}) {
  const c = useContext(SplitCtx)!;
  const lead: ReactNode[] = [], trail: ReactNode[] = [];
  const sidebarTitle = c.panes.sidebar?.title;
  if (c.stacked) {
    if (role === "content" && c.panes.sidebar) lead.push(
      <button key="back" type="button" className="ds-split-back" onClick={c.pop} aria-label={`Back to ${sidebarTitle ?? "the list"}`}>
        <Icon name="chevronLeft" /><span>{sidebarTitle ?? "Back"}</span>
      </button>);
    if (role === "content" && c.panes.inspector) trail.push(
      <Button key="insp" size="sm" variant="ghost" icon="sidebarRight" label={`Show ${c.panes.inspector.title ?? "inspector"}`} onPress={() => c.setSheetOpen(true)} />);
    // A sidebar with no title is its own header (a Sidebar block): picking a row pushes the
    // content, so it needs no push button and no empty bar.
    if (role === "sidebar" && title) trail.push(
      <Button key="push" size="sm" variant="ghost" icon="chevronRight" label={`Open ${c.panes.content?.title ?? "content"}`} onPress={c.push} />);
  } else {
    if (role === "content") {
      if (c.panes.sidebar?.spec?.collapsible && c.collapsedOf("sidebar")) lead.push(
        <Button key="sb" size="sm" variant="ghost" icon="sidebarLeft" label={`Show ${c.panes.sidebar.title ?? "sidebar"}`} onPress={() => c.setCollapsed("sidebar", false)} />);
      if (c.panes.inspector?.spec?.collapsible && c.collapsedOf("inspector")) trail.push(
        <Button key="in" size="sm" variant="ghost" icon="sidebarRight" label={`Show ${c.panes.inspector.title ?? "inspector"}`} onPress={() => c.setCollapsed("inspector", false)} />);
    } else if (collapsible) {
      trail.push(<Button key="col" size="sm" variant="ghost" icon={role === "sidebar" ? "sidebarLeft" : "sidebarRight"}
        label={`Hide ${title ?? ROLE_NAMES[role]}`} onPress={() => c.setCollapsed(role, true)} />);
    }
  }
  const { header, leading, title: titleSlot, actions: actionsSlot, accessory } = parts;
  const acts = actionsSlot !== undefined ? [actionsSlot] : (actions ?? []).map((a, i) => a.menu?.length
    ? <MenuButton key={`a${i}`} label={a.label} icon={a.icon} items={a.menu} onAction={(id) => a.menu!.find((m) => m.id === id)?.onAction()} />
    : <Button key={`a${i}`} size="sm" variant="ghost" icon={a.icon} label={a.label} onPress={a.onPress} />);
  const titled = !!title || titleSlot !== undefined;
  // Inline tabs sit in the content header's middle (or in a side header that has no title);
  // otherwise, and on phones where the back button needs the room, they take a second row. An
  // accessory goes where the tabs go (beside them when there are both); with a header slot the
  // bar is the workspace's, so tabs and accessory take the second row.
  const segmented = !!tabs || accessory !== undefined;
  const inline = segmented && header === undefined && ((role === "content" && !c.stacked) || !titled);
  const seg = tabs && (
    <TabList className="ds-segmented" aria-label={tabsLabel}>
      {tabs.map((t, i) => <Tab key={i} id={String(i)} className="ds-segment">{t}</Tab>)}
    </TabList>
  );
  const segArea = accessory !== undefined ? <>{seg}{accessory}</> : seg;
  if (!titled && !acts.length && !segmented && !lead.length && !trail.length && header === undefined && leading === undefined) return null;
  return (
    <div className="ds-split-header" data-role={role}>
      <div className="ds-split-bar">
        {lead}
        {header !== undefined ? <div className="ds-split-custom">{header}</div> : <>
          {leading}
          {titleSlot !== undefined ? titleSlot : title && <AriaHeading level={2} className="ds-split-title">{title}</AriaHeading>}
          {inline ? <div className="ds-split-segwrap" data-center={role === "content" && titled || undefined}>{segArea}</div> : <span className="ds-split-spacer" />}
          {acts.length > 0 && <div className="ds-split-actions">{acts}</div>}
        </>}
        {trail}
      </div>
      {segmented && !inline && <div className="ds-split-scope">{segArea}</div>}
    </div>
  );
}

const DETENT_HEIGHT: Record<Detent, number> = { medium: 0.5, large: 0.92 };

/**
 * The phone inspector's sheet body: medium and large detents. Drag the grabber to resize (it
 * snaps to the nearer detent, or dismisses when pulled low), or press it to switch detents.
 */
function InspectorSheet({ label, close, children }: { label: string; close: () => void; children: ReactNode }) {
  const detents: Detent[] = ["medium", "large"];
  const [detent, setDetent] = useState<Detent>("medium");
  const [drag, setDrag] = useState<number | null>(null);
  const start = useRef<{ y: number; h: number } | null>(null);
  const moved = useRef(false);
  const frac = DETENT_HEIGHT[detent];
  const onDown = (e: ReactPointerEvent<HTMLButtonElement>) => {
    e.currentTarget.setPointerCapture(e.pointerId);
    start.current = { y: e.clientY, h: frac * window.innerHeight };
    moved.current = false;
  };
  const onMove = (e: ReactPointerEvent<HTMLButtonElement>) => {
    if (!start.current) return;
    const dy = e.clientY - start.current.y;
    if (Math.abs(dy) > 4) moved.current = true;
    if (moved.current) setDrag(Math.max(0, Math.min(window.innerHeight * 0.96, start.current.h - dy)));
  };
  const onUp = () => {
    if (start.current && drag !== null) {
      const to = snapDetent(drag / window.innerHeight, detents);
      if (to === "dismiss") close(); else setDetent(to);
    }
    start.current = null;
    setDrag(null);
  };
  const grow = detent === "medium";
  return (
    <div className="ds-sheet-body" style={{ height: drag ?? `${frac * 100}dvh` }} data-detent={detent} data-dragging={drag !== null || undefined}>
      <button type="button" className="ds-sheet-grabber" aria-label={grow ? `Expand ${label}` : `Shrink ${label}`}
        onClick={() => { if (!moved.current) setDetent(grow ? "large" : "medium"); }}
        onPointerDown={onDown} onPointerMove={onMove} onPointerUp={onUp} onPointerCancel={onUp}><span /></button>
      <div className="ds-sheet-close"><Button size="sm" variant="ghost" icon="close" label={`Close ${label}`} onPress={close} /></div>
      {children}
    </div>
  );
}

export function SplitPane({ role: roleProp, title, actions, tabs, collapsible: collapsibleProp, collapsed: initiallyCollapsed = false, width, minWidth, maxWidth, padding, parts, children }: SplitPaneProps) {
  const c = useContext(SplitCtx);
  const slot = useContext(SlotCtx);
  const role = roleProp ?? defaultRole(slot.index, slot.count);
  const id = useId();
  const side = role === "content" ? null : role;
  const spec = useMemo(() => (side ? sideSpec(side, { width, minWidth, maxWidth, collapsible: collapsibleProp }) : undefined), [side, width, minWidth, maxWidth, collapsibleProp]);
  const register = c?.register;
  useLayoutEffect(() => register?.(role, { title, spec, initiallyCollapsed, id }), [register, role, title, spec, initiallyCollapsed, id]);
  const [tab, setTab] = useState("0");
  const kids = useMemo(() => (Array.isArray(children) ? children : [children]).flat(), [children]);
  const footer = parts?.footer;
  if (!c) return <div className="ds-split-pane" data-role={role}>{children}</div>; // outside a SplitView: just the content

  const label = title ?? ROLE_NAMES[role];
  const collapsible = !!spec?.collapsible;
  const bodyStyle: CSSProperties = { padding: padding ? `calc(var(--u) * ${padding})` : undefined };
  const body = tabs
    ? tabs.map((_, i) => <TabPanel key={i} id={String(i)} className="ds-split-body" style={bodyStyle}>{kids[i] ?? null}</TabPanel>)
    : <div className="ds-split-body" style={bodyStyle}>{children}</div>;
  const inner = (
    <>
      <PaneHeader role={role} title={title} actions={actions} tabs={tabs} collapsible={collapsible} tabsLabel={`${label} views`} parts={parts} />
      {body}
      {footer !== undefined && <div className="ds-split-footer">{footer}</div>}
    </>
  );
  const withTabs = tabs
    ? <AriaTabs className="ds-split-tabs" selectedKey={tab} onSelectionChange={(k: Key) => setTab(String(k))}>{inner}</AriaTabs>
    : inner;

  // ----- Stacked (phone width) -----
  if (c.stacked) {
    if (role === "inspector") {
      return (
        <ModalOverlay className="ds-sheet-overlay" isOpen={c.sheetOpen} onOpenChange={c.setSheetOpen} isDismissable>
          <Modal className="ds-sheet">
            <Dialog className="ds-sheet-dialog" aria-label={label}>
              <InspectorSheet label={label} close={() => c.setSheetOpen(false)}>
                <div className="ds-split-pane" data-role="inspector" id={id}>{withTabs}</div>
              </InspectorSheet>
            </Dialog>
          </Modal>
        </ModalOverlay>
      );
    }
    const shown = role === "sidebar" ? c.nav === "root" : c.nav === "content";
    const canSwipe = role === "content" && !!c.panes.sidebar && shown;
    return (
      <section className="ds-split-pane" data-role={role} data-region={role === "sidebar" ? "sidebar" : undefined} id={id} aria-label={label} hidden={!shown} data-pushed={role === "content" && c.panes.sidebar ? true : undefined}
        style={canSwipe && c.swipe !== null ? { transform: `translateX(${c.swipe}px)` } : undefined}
        onPointerDown={canSwipe ? c.onSwipeStart : undefined}
        onPointerDownCapture={role === "sidebar" ? c.noteSidebarInteraction : undefined}
        onPointerUpCapture={role === "sidebar" ? c.noteSidebarInteraction : undefined}
        onKeyDownCapture={role === "sidebar" ? (e) => { if (e.key === "Enter" || e.key === " ") c.noteSidebarInteraction(); } : undefined}>
        {withTabs}
      </section>
    );
  }

  // ----- Side by side -----
  if (!side) return <section className="ds-split-pane" data-role="content" id={id} aria-label={label}>{withTabs}</section>;
  const collapsed = c.collapsedOf(side);
  const w = c.widthOf(side);
  return (
    <>
      <section className="ds-split-pane" data-role={side} data-region={side === "sidebar" ? "sidebar" : undefined} id={id} aria-label={label} data-collapsed={collapsed || undefined}
        style={{ width: collapsed ? 0 : w }} inert={collapsed || undefined}>
        <div className="ds-split-inner" style={{ width: w }}>{withTabs}</div>
      </section>
      <ResizeHandle role={side} paneId={id} label={label} />
    </>
  );
}
