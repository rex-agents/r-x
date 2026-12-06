// The host every catalog block renders through (registry.tsx wraps them all):
//   1. its named slots go into SlotsContext (slots.tsx), so the block can draw them;
//   2. the gestures the element binds in "on" (gestureNames.ts) work on it, whatever its type.
// With no gesture bound it adds nothing to the DOM. With some, a display:contents wrapper listens:
// it has no box, so layout is unchanged. Before an action runs, /event holds what happened (and
// the row, when the element is drawn per row), so params read it with $state.
// Pointer-only gestures have keyboard equivalents (GESTURES[...].keys); the terminal maps its own.

import { createElement, useCallback, useEffect, useRef, type ReactNode } from "react";
import { useRepeatScope, useStateStore } from "@json-render/react";
import { GESTURE_NAMES } from "./gestureNames";
import { SlotsProvider, type Slots } from "./slots";

/** Blocks that are buttons: they fire press themselves, so the host doesn't add another. */
export const NATIVE_PRESS = new Set([
  "Button", "ListRow", "Collection", "AttachmentCard", "StatusPill", "Pressable",
  "TVTabBar", "TVShelf", "TVCard", "TVStatTile", "TVList", "TVButtonRow", "TVButton", "TVHero",
]);

type Handle = { emit: () => void; bound: boolean; shouldPreventDefault: boolean };
export type HostCtx = {
  props: Record<string, unknown>;
  children?: ReactNode;
  slots?: Slots;
  emit: (event: string) => void;
  on: (event: string) => Handle;
  bindings?: Record<string, string>;
  loading?: boolean;
};

type Detail = Record<string, unknown>;
type DropFn = (drag: unknown, d: Detail) => void;
const drops = new WeakMap<Element, DropFn>();
let dragging: { item: unknown } | null = null;

const INTERACTIVE = "button,a[href],input,textarea,select,[role=button],[role=option],[role=menuitem],[role=tab],[role=link],[contenteditable=true]";
const LONG_MS = 500;
const SLOP = 6;

/** Wraps a registry component so it gets the host. */
export function withHost<C extends HostCtx>(type: string, fn: (ctx: C) => ReactNode) {
  const Hosted = (ctx: C) => createElement(Host as (p: { ctx: C; fn: (c: C) => ReactNode; type: string }) => ReactNode, { ctx, fn, type });
  return Hosted;
}

function Host<C extends HostCtx>({ ctx, fn, type }: { ctx: C; fn: (c: C) => ReactNode; type: string }) {
  const bound = new Set(GESTURE_NAMES.filter((g) => !(g === "press" && NATIVE_PRESS.has(type)) && ctx.on(g).bound));
  const handlers = useGestures(bound, ctx);
  // The block renders inside its slots' provider, so hooks it calls directly (useSlot) see them.
  const content = <SlotsProvider slots={ctx.slots}>{createElement(Inner as (p: { ctx: C; fn: (c: C) => ReactNode }) => ReactNode, { ctx, fn })}</SlotsProvider>;
  if (bound.size === 0) return content;
  return <div style={{ display: "contents" }} data-gestures={[...bound].join(" ")} {...handlers}>{content}</div>;
}

function Inner<C extends HostCtx>({ ctx, fn }: { ctx: C; fn: (c: C) => ReactNode }) {
  return <>{fn(ctx)}</>;
}

function useGestures(bound: Set<string>, ctx: HostCtx) {
  const store = useStateStore();
  const scope = useRepeatScope();
  const st = useRef({
    down: null as null | { x: number; y: number; t: number; id: number; type: string },
    timer: 0 as unknown as ReturnType<typeof setTimeout>,
    longFired: false, dragged: false, suppressClick: false,
    touches: new Map<number, { x: number; y: number }>(), pinch0: 0, lastScale: 1,
    node: null as HTMLElement | null, modality: "mouse" as string,
  });
  const live = useRef({ bound, ctx, scope, store });
  live.current = { bound, ctx, scope, store };

  const fire = useCallback((name: string, d: Detail = {}) => {
    const { bound, ctx, scope, store } = live.current;
    if (!bound.has(name)) return false;
    const ev: Detail = { type: name, pointer: st.current.modality, ...d };
    if (scope) { ev.item = scope.item; ev.index = scope.index; }
    store.set("/event", ev);
    ctx.emit(name);
    return true;
  }, []);

  // Ctrl/Cmd+wheel (a trackpad pinch arrives as Ctrl+wheel) must be non-passive to stop page zoom.
  const ref = useCallback((el: HTMLDivElement | null) => {
    const s = st.current;
    if (s.node) s.node.removeEventListener("wheel", onWheel);
    s.node = el;
    if (el) el.addEventListener("wheel", onWheel, { passive: false });
    function onWheel(e: WheelEvent) {
      const b = live.current.bound;
      if (!(e.ctrlKey || e.metaKey) || !(b.has("zoom") || b.has("pinch"))) return;
      e.preventDefault();
      const scale = Math.exp(-e.deltaY / 100);
      const d = { x: e.pageX, y: e.pageY, scale };
      if (e.ctrlKey && !e.metaKey) fire("pinch", d);
      fire("zoom", d);
    }
  }, [fire]);

  // Drop targets register while bound.
  useEffect(() => {
    const el = st.current.node;
    if (!el || !bound.has("drop")) return;
    el.setAttribute("data-drop", "");
    drops.set(el, (drag, d) => fire("drop", { ...d, drag }));
    return () => { el.removeAttribute("data-drop"); drops.delete(el); };
  });

  // Touch-driven gestures need the browser to leave the pointer alone.
  useEffect(() => {
    const first = st.current.node?.firstElementChild as HTMLElement | null | undefined;
    if (!first) return;
    const needs = ["dragStart", "drag", "dragEnd", "pinch", "swipeLeft", "swipeRight", "swipeUp", "swipeDown"].some((g) => bound.has(g));
    if (needs) first.style.touchAction = bound.has("swipeUp") || bound.has("swipeDown") || bound.has("pinch") || bound.has("drag") || bound.has("dragStart") ? "none" : "pan-y";
  });

  const fromInteractive = (e: { target: EventTarget; currentTarget: EventTarget }) => {
    const t = e.target as Element | null;
    const hit = t?.closest?.(INTERACTIVE);
    return !!hit && hit !== e.currentTarget && (e.currentTarget as Element).contains(hit);
  };

  return {
    ref,
    onClick: (e: React.MouseEvent) => {
      const s = st.current;
      if (s.suppressClick) { s.suppressClick = false; e.stopPropagation(); return; }
      if (e.detail > 1) return;
      if (bound.has("press") && !fromInteractive(e)) fire("press", { x: e.pageX, y: e.pageY });
    },
    onDoubleClick: (e: React.MouseEvent) => {
      if (fire("doubleClick", { x: e.pageX, y: e.pageY })) e.preventDefault();
    },
    onContextMenu: (e: React.MouseEvent) => {
      if (fire("contextMenu", { x: e.pageX, y: e.pageY })) e.preventDefault();
      else if (st.current.longFired) e.preventDefault();
    },
    onPointerEnter: (e: React.PointerEvent) => {
      st.current.modality = e.pointerType;
      if (e.pointerType !== "touch") fire("hoverStart", { x: e.pageX, y: e.pageY });
    },
    onPointerLeave: (e: React.PointerEvent) => {
      if (e.pointerType !== "touch") fire("hoverEnd", { x: e.pageX, y: e.pageY });
    },
    onFocus: (e: React.FocusEvent) => {
      if ((e.currentTarget as Element).contains(e.relatedTarget as Node | null)) return;
      fire("focus");
      if ((e.target as Element).matches?.(":focus-visible")) { st.current.modality = "keyboard"; fire("hoverStart"); }
    },
    onBlur: (e: React.FocusEvent) => {
      if ((e.currentTarget as Element).contains(e.relatedTarget as Node | null)) return;
      fire("blur");
      if (st.current.modality === "keyboard") fire("hoverEnd");
    },
    onKeyDown: (e: React.KeyboardEvent) => {
      const s = st.current;
      s.modality = "keyboard";
      if ((e.key === "F10" && e.shiftKey) || e.key === "ContextMenu") {
        const r = (e.target as Element).getBoundingClientRect?.();
        const at = r ? { x: r.left + window.scrollX + r.width / 2, y: r.bottom + window.scrollY } : {};
        if (fire("contextMenu", { ...at, key: e.key }) || fire("longPress", { ...at, key: e.key })) { e.preventDefault(); e.stopPropagation(); }
        return;
      }
      if (e.key === "Enter" && !e.repeat && !bound.has("press") && !fromInteractive(e)) {
        if (fire("doubleClick", { key: "Enter" })) { e.preventDefault(); return; }
      }
      if ((e.ctrlKey || e.metaKey || e.altKey) || !bound.has("zoom")) return;
      const scale = e.key === "+" || e.key === "=" ? 1.25 : e.key === "-" ? 0.8 : e.key === "0" ? 0 : null;
      if (scale !== null && !(e.target as Element).matches?.("input,textarea,[contenteditable=true]")) {
        e.preventDefault();
        fire("zoom", { key: e.key, scale });
      }
    },
    onPointerDown: (e: React.PointerEvent) => {
      const s = st.current;
      s.modality = e.pointerType;
      s.touches.set(e.pointerId, { x: e.clientX, y: e.clientY });
      if (s.touches.size === 2) {
        clearTimeout(s.timer);
        s.down = null;
        const [a, b] = [...s.touches.values()];
        s.pinch0 = Math.hypot(a.x - b.x, a.y - b.y) || 1;
        s.lastScale = 1;
        return;
      }
      if (e.button !== 0) return;
      s.down = { x: e.clientX, y: e.clientY, t: performance.now(), id: e.pointerId, type: e.pointerType };
      s.longFired = false;
      s.dragged = false;
      if (bound.has("longPress")) {
        const { pageX, pageY } = e;
        s.timer = setTimeout(() => {
          if (!s.down || s.dragged) return;
          s.longFired = fire("longPress", { x: pageX, y: pageY });
          if (s.longFired) s.suppressClick = true;
        }, LONG_MS);
      }
    },
    onPointerMove: (e: React.PointerEvent) => {
      const s = st.current;
      if (s.touches.has(e.pointerId)) s.touches.set(e.pointerId, { x: e.clientX, y: e.clientY });
      if (s.touches.size === 2 && s.pinch0) {
        const [a, b] = [...s.touches.values()];
        const scale = Math.hypot(a.x - b.x, a.y - b.y) / s.pinch0;
        if (Math.abs(scale - s.lastScale) > 0.02) {
          const step = scale / s.lastScale;
          s.lastScale = scale;
          const d = { x: (a.x + b.x) / 2 + window.scrollX, y: (a.y + b.y) / 2 + window.scrollY };
          fire("pinch", { ...d, scale });
          fire("zoom", { ...d, scale: step });
        }
        return;
      }
      const d0 = s.down;
      if (!d0 || d0.id !== e.pointerId) return;
      const dx = e.clientX - d0.x, dy = e.clientY - d0.y;
      if (!s.dragged && Math.hypot(dx, dy) > SLOP) {
        clearTimeout(s.timer);
        if (bound.has("dragStart") || bound.has("drag") || bound.has("dragEnd")) {
          s.dragged = true;
          (e.target as Element).setPointerCapture?.(e.pointerId);
          dragging = { item: live.current.scope?.item };
          fire("dragStart", { x: e.pageX, y: e.pageY, dx, dy });
        }
      } else if (s.dragged) {
        fire("drag", { x: e.pageX, y: e.pageY, dx, dy });
      }
    },
    onPointerUp: (e: React.PointerEvent) => end(e, false),
    onPointerCancel: (e: React.PointerEvent) => end(e, true),
  };

  function end(e: React.PointerEvent, cancelled: boolean) {
    const s = st.current;
    s.touches.delete(e.pointerId);
    if (s.touches.size < 2) s.pinch0 = 0;
    clearTimeout(s.timer);
    const d0 = s.down;
    s.down = null;
    if (!d0 || d0.id !== e.pointerId) return;
    const dx = e.clientX - d0.x, dy = e.clientY - d0.y;
    const at = { x: e.pageX, y: e.pageY, dx, dy };
    if (s.dragged) {
      s.suppressClick = true;
      const drag = dragging;
      dragging = null;
      fire("dragEnd", at);
      if (!cancelled) {
        const hit = document.elementFromPoint(e.clientX, e.clientY)?.closest("[data-drop]");
        const onDrop = hit && hit !== s.node ? drops.get(hit) : undefined;
        onDrop?.(drag?.item, at);
      }
      return;
    }
    if (cancelled || d0.type === "mouse") return;
    const fast = performance.now() - d0.t < 600;
    const ax = Math.abs(dx), ay = Math.abs(dy);
    if (!fast || Math.max(ax, ay) < 40) return;
    const name = ax > ay ? (dx < 0 ? "swipeLeft" : "swipeRight") : (dy < 0 ? "swipeUp" : "swipeDown");
    if (fire(name, at)) s.suppressClick = true;
  }
}
