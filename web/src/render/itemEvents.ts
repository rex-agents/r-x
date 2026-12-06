// Per-row events for blocks that draw rows, nodes, cards or tabs of their own (Graph, Table,
// Kanban, ThreadList, SidebarSection …). The element binds them in "on"; while its actions run,
// /event/item is the row (what a template slot sees as $item). One vocabulary everywhere:
//   select           the row became the selection
//   itemPress        a click, tap, Enter or Space on a row
//   itemDoubleClick  a double click (and Enter, where Enter doesn't already select)
//   itemContextMenu  a right click, Shift+F10 or the Menu key
//   itemLongPress    holding a touch or pointer on a row
//   itemHoverStart / itemHoverEnd   the pointer (or keyboard focus) moving onto / off a row
// The terminal's twin is internal/rux/termui/items.go.

import { useCallback, useRef, type SyntheticEvent } from "react";
import { useStateStore } from "@json-render/react";

type Handle = { emit: () => void; bound: boolean; shouldPreventDefault: boolean };
/** A block's events, as the registry passes them: {emit, on} from the json-render context. */
export type BlockEvents = { emit: (e: string) => void; on: (e: string) => Handle };

export const ITEM_EVENTS = ["select", "itemPress", "itemDoubleClick", "itemContextMenu", "itemLongPress", "itemHoverStart", "itemHoverEnd"] as const;
export type ItemEvent = (typeof ITEM_EVENTS)[number];

/** For a block's catalog description. */
export const ITEM_EVENTS_NOTE = "Its rows fire select, itemPress, itemDoubleClick, itemContextMenu, itemLongPress, itemHoverStart and itemHoverEnd, with /event/item the row.";

export type FireItem = (name: ItemEvent, row: unknown, e?: { pageX?: number; pageY?: number }, extra?: Record<string, unknown>) => boolean;

/** fire(name, row): writes /event and fires the element's binding; false when it isn't bound. */
export function useItemEvents(ev: BlockEvents | undefined): FireItem {
  const store = useStateStore();
  const live = useRef(ev);
  live.current = ev;
  return useCallback((name, row, e, extra) => {
    const h = live.current?.on(name);
    if (!h?.bound) return false;
    store.set("/event", { type: name, item: row, x: e?.pageX, y: e?.pageY, ...extra });
    live.current!.emit(name);
    return true;
  }, [store]);
}

/** Whether any of the per-row events is bound (to skip work when none is). */
export function anyItemEvent(ev: BlockEvents | undefined): boolean {
  return !!ev && ITEM_EVENTS.some((n) => ev.on(n).bound);
}

const timers = new WeakMap<EventTarget, ReturnType<typeof setTimeout>>();

/** DOM props for one row's element: double click, context menu, long press and hover. Its own
 *  press and selection stay the block's (they call fire("itemPress"/"select") themselves). */
export function itemProps(fire: FireItem, row: unknown, extra?: Record<string, unknown>) {
  return {
    onDoubleClick: (e: React.MouseEvent) => { if (fire("itemDoubleClick", row, e, extra)) e.stopPropagation(); },
    onContextMenu: (e: React.MouseEvent) => { if (fire("itemContextMenu", row, e, extra)) e.preventDefault(); },
    onPointerEnter: (e: React.PointerEvent) => { if (e.pointerType !== "touch") fire("itemHoverStart", row, e, extra); },
    onPointerLeave: (e: React.PointerEvent) => { if (e.pointerType !== "touch") fire("itemHoverEnd", row, e, extra); },
    onPointerDown: (e: React.PointerEvent) => {
      const t = e.currentTarget, { pageX, pageY } = e;
      clearTimeout(timers.get(t));
      timers.set(t, setTimeout(() => fire("itemLongPress", row, { pageX, pageY }, extra), 500));
    },
    onPointerUp: (e: SyntheticEvent) => clearTimeout(timers.get(e.currentTarget)),
    onPointerCancel: (e: SyntheticEvent) => clearTimeout(timers.get(e.currentTarget)),
    onPointerMove: (e: React.PointerEvent) => { if (Math.abs(e.movementX) + Math.abs(e.movementY) > 4) clearTimeout(timers.get(e.currentTarget)); },
    onKeyDown: (e: React.KeyboardEvent) => {
      if ((e.key === "F10" && e.shiftKey) || e.key === "ContextMenu") { if (fire("itemContextMenu", row, undefined, extra)) { e.preventDefault(); e.stopPropagation(); } }
    },
  };
}
